#!/usr/bin/env python3
"""
RTX PRO 6000 (96GB) 方案 B 全常驻高速视觉清洗服务端 (fast_vision_server.py)

监听 0.0.0.0:6006，全面兼容 distiller_tool.py / dynamic_distiller.py 的 /health, /tasks/status, /edit 协议，
并直接复用 MiniMax-H3-Image 内置 32B Qwen3-VL 提供零额外显存、免 API 费的 /vlm 与 /vlm_batch 端点。

全常驻架构（约 82.0 GiB / 95.0 GiB 显存，零 CPU Offload）：
1. MiniMax-H3-Image (6步蒸馏扩散): text_encoder(Qwen3-VL NF4) + transformer/vae(BF16) -> ~5s/张出图
2. pose_mannequin : 768x1024 纯白底黑线球形关节素体人台直出 + 门禁去灰后处理 + 2K 放大
3. obj_blueprint  : BiRefNet(FP16) 精确定位主品包围盒 -> 2x超采样纯白底三维占位线框 (<0.1s)
4. env_edit       : YOLO11x-seg + BiRefNet(FP16) + RapidOCR + 投影延伸掩码 -> 小掩码(<=12%)走 LaMa (<0.15s)，中大掩码走 MiniMax-H3-Image 并羽化回贴原图 2K 背景
"""

from __future__ import annotations

import asyncio
import copy
import io
import json
import math
import os
import queue
import re
import threading
import time
import traceback
from collections import deque
from concurrent.futures import Future
from pathlib import Path
from typing import Any, List, Optional

# 强制缓存与离线路径全部落盘至 /root/autodl-tmp，防止占满 30GB 系统盘
os.environ.setdefault("HF_HOME", "/root/autodl-tmp/.cache/hf")
os.environ.setdefault("TORCH_HOME", "/root/autodl-tmp/.cache/torch")
os.environ.setdefault("MODELSCOPE_CACHE", "/root/autodl-tmp/.cache/modelscope")
os.environ.setdefault("YOLO_CONFIG_DIR", "/root/autodl-tmp/.cache/ultralytics")
os.environ.setdefault("PYTORCH_CUDA_ALLOC_CONF", "expandable_segments:True")
os.environ.setdefault("HF_HUB_OFFLINE", "1")
os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")

import cv2
import numpy as np
import torch

cv2.setNumThreads(1)
torch.set_num_threads(4)

from diffusers import MiniMaxH3ImageTransformer2DModel, ModularPipeline
from diffusers.modular_pipelines.minimax_h3_image.encoders import (
    MiniMaxH3ImageEditTextEncoderStep,
    MiniMaxH3ImageTextEncoderStep,
)
from fastapi import FastAPI, File, Form, HTTPException, UploadFile
from fastapi.responses import Response
from PIL import Image, ImageDraw, ImageFilter
from rapidocr_onnxruntime import RapidOCR
from torchvision import transforms
from transformers import (
    AutoModelForImageSegmentation,
    BitsAndBytesConfig,
    Qwen3VLForConditionalGeneration,
)
from ultralytics import YOLO

WORK_DIR = Path("/root/autodl-tmp/fast_distill")
MODELS_DIR = WORK_DIR / "models"
H3_MODEL_PATH = Path("/root/autodl-tmp/models/MiniMax-H3-Image")

# COCO 80 类需要抹除的人物与随身道具杂物（保留 13 bench, 56 chair, 60 dining table）
YOLO_REMOVE_CLASS_IDS = {
    0, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 41, 67, 73
}

# ============================================================================
# 与 dynamic_distiller.py 100% 对齐的双层像素纯度门禁
# ============================================================================

def _compute_sharpness(img: Image.Image) -> float:
    gray = np.asarray(img.convert("L").resize((240, 320), Image.Resampling.BILINEAR), dtype=np.float32)
    lap = (
        -4.0 * gray[1:-1, 1:-1]
        + gray[:-2, 1:-1]
        + gray[2:, 1:-1]
        + gray[1:-1, :-2]
        + gray[1:-1, 2:]
    )
    return float(lap.var())


def _detect_collage(img: Image.Image) -> bool:
    gray = np.asarray(img.convert("L").resize((240, 320), Image.Resampling.BILINEAR), dtype=np.float32)
    dx = np.abs(np.diff(gray, axis=1))
    dy = np.abs(np.diff(gray, axis=0))
    row_mean_dx = dx.mean(axis=1)
    col_mean_dy = dy.mean(axis=0)
    # 明显连续横竖分格白/黑线
    for r in range(40, 280):
        if row_mean_dx[r] < 2.2 and (gray[r, :] > 246).mean() > 0.92:
            return True
    for c in range(30, 210):
        if col_mean_dy[c] < 2.2 and (gray[:, c] > 246).mean() > 0.92:
            return True
    # 中心横竖强梯度硬边界
    mid_y_jump = float(np.abs(gray[159, :] - gray[160, :]).mean())
    mid_x_jump = float(np.abs(gray[:, 119] - gray[:, 120]).mean())
    if mid_y_jump > 34.0 and float((np.abs(gray[159, :] - gray[160, :]) > 18).mean()) > 0.72:
        return True
    if mid_x_jump > 34.0 and float((np.abs(gray[:, 119] - gray[:, 120]) > 18).mean()) > 0.72:
        return True
    return False


def _check_pose_limb_watertightness_srv(raw_bytes: bytes, *, is_object: bool = False, is_headless: bool = False) -> tuple[bool, str]:
    """服务端双侧下肢水密漫水检测：拦截缺线未闭合残次线稿，立即触发内部重绘。"""
    if is_object or is_headless:
        return True, "ok"
    try:
        with Image.open(io.BytesIO(raw_bytes)) as im:
            arr = np.asarray(im.convert("L"), dtype=np.uint8)
    except Exception as exc:
        return False, f"wt_decode_err:{exc}"
    h, w = arr.shape
    if h < 120 or w < 90:
        return True, "ok"
    wall = arr < 240
    w_dil = wall.copy()
    w_dil[1:, :] |= wall[:-1, :]
    w_dil[:-1, :] |= wall[1:, :]
    w_dil[:, 1:] |= wall[:, :-1]
    w_dil[:, :-1] |= wall[:, 1:]
    if h >= 320 and w >= 240:
        sh, sw = h // 2, w // 2
        w2 = w_dil[: sh * 2, : sw * 2].reshape(sh, 2, sw, 2).any(axis=(1, 3))
    else:
        sh, sw = h, w
        w2 = w_dil
    ext = np.zeros((sh, sw), dtype=bool)
    ext[0, :] = ~w2[0, :]
    ext[-1, :] = ~w2[-1, :]
    ext[:, 0] = ~w2[:, 0]
    ext[:, -1] = ~w2[:, -1]
    for _ in range(max(sh, sw)):
        nxt = ext.copy()
        nxt[1:, :] |= ext[:-1, :]
        nxt[:-1, :] |= ext[1:, :]
        nxt[:, 1:] |= ext[:, :-1]
        nxt[:, :-1] |= ext[:, 1:]
        nxt &= ~w2
        if np.array_equal(nxt, ext):
            break
        ext = nxt
    interior = (~w2) & (~ext)
    ys, xs = np.where(w2)
    if len(ys) < 50:
        return True, "ok"
    y1, y2 = int(ys.min()), int(ys.max())
    bh = y2 - y1
    if bh < int(sh * 0.27):
        return True, "ok"
    ly1, ly2 = y1 + int(bh * 0.52), y1 + int(bh * 0.88)
    mx = int(round((int(xs.min()) + int(xs.max())) * 0.5))
    l_wall = int(w2[ly1:ly2, :mx].sum())
    r_wall = int(w2[ly1:ly2, mx:].sum())
    l_int = int(interior[ly1:ly2, :mx].sum())
    r_int = int(interior[ly1:ly2, mx:].sum())
    l_rat = l_int / max(1, l_wall)
    r_rat = r_int / max(1, r_wall)
    min_wall = max(25, int(sh * 0.075))
    if not ((l_wall < min_wall or l_rat >= 0.36) and (r_wall < min_wall or r_rat >= 0.36)):
        return False, f"broken_limb_outline:L={l_rat:.2f},R={r_rat:.2f}"
    return True, "ok"


def check_pose_wireframe_purity(
    raw_bytes: bytes,
    is_object: bool = False,
    is_headless: bool = False,
) -> tuple[bool, str]:
    try:
        with Image.open(io.BytesIO(raw_bytes)) as cand_im:
            arr = np.asarray(cand_im.convert("RGB").resize((240, 320), Image.Resampling.BILINEAR), dtype=np.float32)
    except Exception as exc:
        return False, f"decode_err:{exc}"
    chroma = arr.max(axis=2) - arr.min(axis=2)
    colored_ratio = float((chroma > 14).mean())
    if colored_ratio > 0.002:
        return False, f"colored_leak:{colored_ratio:.4f}"
    gray = arr.mean(axis=2)
    white_ratio = float((gray >= 238).mean())
    min_white = 0.74 if is_object else 0.85
    if white_ratio < min_white:
        return False, f"low_white_bg:{white_ratio:.3f}"
    ink_ratio = float((gray < 200).mean())
    if ink_ratio < 0.004:
        return False, f"blank_canvas:{ink_ratio:.4f}"
    max_ink = 0.165 if is_object else 0.088
    if ink_ratio > max_ink:
        return False, f"overdense_ink:{ink_ratio:.3f}"
    mid_gray_ratio = float(((gray > 75) & (gray < 220)).mean())
    max_mid_gray = 0.175 if is_object else 0.068
    if mid_gray_ratio > max_mid_gray:
        return False, f"heavy_shading:{mid_gray_ratio:.3f}"
    gray_u8_small = Image.fromarray(np.clip(gray, 0, 255).astype(np.uint8), mode="L")
    eroded = np.asarray(gray_u8_small.filter(ImageFilter.MaxFilter(3)), dtype=np.float32)
    solid_blob_ratio = float((eroded <= 85).mean())
    if solid_blob_ratio > 0.0045:
        return False, f"heavy_black_blob:{solid_blob_ratio:.4f}"
    if not is_object:
        ink_mask = gray < 200
        if float(ink_mask.mean(axis=1).max()) > 0.80:
            return False, "horizon_or_env_line_leak"
        if float(ink_mask.mean(axis=0).max()) > 0.85:
            return False, "vertical_split_line_leak"
        if not is_headless:
            h_s, w_s = gray.shape[:2]
            ink_2 = gray < 215
            tot_2 = int(ink_2.sum())
            if tot_2 >= 180:
                c_rat = ink_2.mean(axis=0)
                zcols = [c for c in range(int(w_s * 0.35), int(w_s * 0.65)) if float(c_rat[c]) <= 0.004]
                if len(zcols) >= 3:
                    sc = zcols[len(zcols) // 2]
                    if int(ink_2[:, :sc].sum()) >= tot_2 * 0.25 and int(ink_2[:, sc:].sum()) >= tot_2 * 0.25:
                        return False, "dual_mannequin_split"
    if is_headless or is_object:
        tlr_border = np.concatenate([gray[:8, :].ravel(), gray[:, :6].ravel(), gray[:, -6:].ravel()])
        max_border = 0.16 if is_object else 0.14
        if float((tlr_border < 230).mean()) > max_border:
            return False, "headless_border_clutter"
    else:
        four_borders = np.concatenate([gray[:8, :].ravel(), gray[-8:, :].ravel(), gray[:, :8].ravel(), gray[:, -8:].ravel()])
        four_nonwhite = float((four_borders < 230).mean())
        if four_nonwhite > 0.025:
            return False, f"border_clutter:{four_nonwhite:.3f}"
    if (not is_object) and (not is_headless):
        wt_ok, wt_reason = _check_pose_limb_watertightness_srv(raw_bytes, is_object=is_object, is_headless=is_headless)
        if not wt_ok:
            return False, wt_reason
    return True, "ok"


def check_env_sheet_purity(
    raw_bytes: bytes,
    expect_indoor: bool | None = None,
    lighting_tag: str = "",
) -> tuple[bool, str]:
    try:
        with Image.open(io.BytesIO(raw_bytes)) as cand_im:
            if _detect_collage(cand_im):
                return False, "env_collage_grid"
            if _compute_sharpness(cand_im) < 12.0:
                return False, "env_blurry_blank"
            rgb = np.asarray(cand_im.convert("RGB").resize((240, 320), Image.Resampling.BILINEAR), dtype=np.float32)
            gray = 0.299 * rgb[:, :, 0] + 0.587 * rgb[:, :, 1] + 0.114 * rgb[:, :, 2]
    except Exception as exc:
        return False, f"decode_err:{exc}"
    for strip, name in ((gray[:10, :], "top_white_bar"), (gray[-10:, :], "bottom_white_bar"), (gray[:, :10], "left_white_bar"), (gray[:, -10:], "right_white_bar")):
        if float((strip > 246).mean()) > 0.92:
            return False, name
    grad = float(np.abs(np.diff(gray, axis=1)).mean() + np.abs(np.diff(gray, axis=0)).mean())
    top_grad = float(np.abs(np.diff(gray[:160, :], axis=1)).mean() + np.abs(np.diff(gray[:160, :], axis=0)).mean())
    bot_grad = float(np.abs(np.diff(gray[160:, :], axis=1)).mean() + np.abs(np.diff(gray[160:, :], axis=0)).mean())
    if grad < 4.2 or (top_grad < 2.0 and bot_grad < 4.2):
        return False, f"env_pure_bokeh_smear(grad={grad:.2f})"
    top_luma = float(gray[:120, :].mean())
    bot_luma = float(gray[200:, :].mean())
    if lighting_tag != "night_trail" and top_luma < 36.0:
        return False, f"env_dark_void_top(topL={top_luma:.1f})"
    center_white = float((gray[70:230, 50:190] > 236).mean())
    center_grad = float(np.abs(np.diff(gray[70:230, 50:190], axis=1)).mean() + np.abs(np.diff(gray[70:230, 50:190], axis=0)).mean())
    if center_white > 0.42 and center_grad < 3.2:
        return False, f"env_whiteout_inpaint_halo(cw={center_white:.2f})"
    sat = float((rgb.max(axis=2) - rgb.min(axis=2)).mean())
    if expect_indoor is False and sat < 19.0 and bot_luma > top_luma + 15.0 and top_grad < 4.8:
        return False, f"env_hallucinated_indoor_wall(sat={sat:.1f})"
    return True, "ok"


# ============================================================================
# 静物三维几何包围盒渲染器
# ============================================================================

def draw_object_geometric_blueprint(
    bbox_norm: tuple[float, float, float, float],
    shot_scale: str,
    width: int = 1536,
    height: int = 2048,
) -> Image.Image:
    sw, sh = width * 2, height * 2
    im = Image.new("RGB", (sw, sh), (255, 255, 255))
    dr = ImageDraw.Draw(im)

    x1n, y1n, x2n, y2n = bbox_norm
    bw = max(0.20, min(0.68, x2n - x1n))
    bh = max(0.20, min(0.64, y2n - y1n))
    cx = max(0.28, min(0.72, (x1n + x2n) * 0.5))
    cy = max(0.30, min(0.70, (y1n + y2n) * 0.5))

    x1, x2 = int((cx - bw * 0.5) * sw), int((cx + bw * 0.5) * sw)
    y1, y2 = int((cy - bh * 0.5) * sh), int((cy + bh * 0.5) * sh)

    ink = (24, 24, 24)
    gray = (72, 72, 72)
    light_gray = (128, 128, 128)

    def _dashed(p0: tuple[int, int], p1: tuple[int, int], fill: tuple[int, int, int], w_px: int = 7, dash: int = 44) -> None:
        dx, dy = p1[0] - p0[0], p1[1] - p0[1]
        dist = math.hypot(dx, dy)
        steps = max(1, int(dist / (dash * 1.8)))
        for s in range(steps):
            t0, t1 = s / steps, min(1.0, (s + 0.55) / steps)
            dr.line(
                [(int(p0[0] + dx * t0), int(p0[1] + dy * t0)), (int(p0[0] + dx * t1), int(p0[1] + dy * t1))],
                fill=fill,
                width=w_px,
            )

    horizon_y = min(sh - 260, int(y2 + sh * 0.04))
    dr.line([(int(sw * 0.14), horizon_y), (int(sw * 0.86), horizon_y)], fill=gray, width=7)

    ox = int(max(110, (x2 - x1) * (0.26 if "SIDE" in shot_scale else 0.18)))
    oy = int(max(84, (y2 - y1) * 0.14))
    if x2 + ox > sw - 220:
        ox = -ox

    dr.rectangle((x1, y1, x2, y2), outline=ink, width=10)
    bx1, by1, bx2, by2 = x1 + ox, y1 - oy, x2 + ox, y2 - oy
    if ox > 0:
        for seg in (((x1, y1), (bx1, by1)), ((x2, y1), (bx2, by1)), ((bx1, by1), (bx2, by1)), ((bx2, by1), (bx2, by2)), ((x2, y2), (bx2, by2))):
            dr.line(list(seg), fill=ink, width=9)
        for seg in (((x1, y2), (bx1, by2)), ((bx1, by1), (bx1, by2)), ((bx1, by2), (bx2, by2))):
            _dashed(seg[0], seg[1], gray, w_px=6)
    else:
        for seg in (((x1, y1), (bx1, by1)), ((x2, y1), (bx2, by1)), ((bx1, by1), (bx2, by1)), ((bx1, by1), (bx1, by2)), ((x1, y2), (bx1, by2))):
            dr.line(list(seg), fill=ink, width=9)
        for seg in (((x2, y2), (bx2, by2)), ((bx2, by1), (bx2, by2)), ((bx1, by2), (bx2, by2))):
            _dashed(seg[0], seg[1], gray, w_px=6)

    _dashed((int(cx * sw), y1 + 32), (int(cx * sw), y2 - 32), light_gray, w_px=5, dash=36)
    _dashed((x1 + 32, int(cy * sh)), (x2 - 32, int(cy * sh)), light_gray, w_px=5, dash=36)
    return im.resize((width, height), Image.Resampling.LANCZOS)


# ============================================================================
# 服务端引擎主体
# ============================================================================

class _ThreadLocalScheduler:
    """线程隔离 Scheduler 包装器：让多路 CUDA Stream 并发执行 DiT 扩散互不干扰时间步状态。"""

    def __init__(self, base_scheduler: Any) -> None:
        object.__setattr__(self, "_base", base_scheduler)
        object.__setattr__(self, "_tls", threading.local())

    def _get(self) -> Any:
        tls = object.__getattribute__(self, "_tls")
        inst = getattr(tls, "inst", None)
        if inst is None:
            inst = copy.deepcopy(object.__getattribute__(self, "_base"))
            tls.inst = inst
        return inst

    def reset_thread(self) -> None:
        tls = object.__getattribute__(self, "_tls")
        tls.inst = copy.deepcopy(object.__getattribute__(self, "_base"))

    @property
    def __class__(self) -> type:
        return object.__getattribute__(self, "_base").__class__

    def __getattr__(self, name: str) -> Any:
        return getattr(self._get(), name)

    def __setattr__(self, name: str, value: Any) -> None:
        setattr(self._get(), name, value)


_TE_LOCK_BOX: list[threading.RLock] = []
_ORIG_TE_CALL = MiniMaxH3ImageTextEncoderStep.__call__
_ORIG_EDIT_TE_CALL = MiniMaxH3ImageEditTextEncoderStep.__call__


def _locked_te_call(self: Any, components: Any, state: Any) -> Any:
    if _TE_LOCK_BOX:
        with _TE_LOCK_BOX[0]:
            return _ORIG_TE_CALL(self, components, state)
    return _ORIG_TE_CALL(self, components, state)


def _locked_edit_te_call(self: Any, components: Any, state: Any) -> Any:
    if _TE_LOCK_BOX:
        with _TE_LOCK_BOX[0]:
            return _ORIG_EDIT_TE_CALL(self, components, state)
    return _ORIG_EDIT_TE_CALL(self, components, state)


MiniMaxH3ImageTextEncoderStep.__call__ = _locked_te_call
MiniMaxH3ImageEditTextEncoderStep.__call__ = _locked_edit_te_call


class Pro6000VisionEngine:
    def __init__(self) -> None:
        self.te_lock = threading.RLock()
        _TE_LOCK_BOX[:] = [self.te_lock]
        self.dit_sem = threading.Semaphore(max(1, int(os.environ.get("FAST_VISION_DIT_STREAMS", "2"))))
        self.biref_lock = threading.Lock()
        self.lama_lock = threading.Lock()
        self.gpu_lock = self.dit_sem
        self.ocr_lock = threading.Lock()
        self.tls_scheduler: _ThreadLocalScheduler | None = None
        self._vlm_q: queue.Queue[tuple[str, list[Image.Image], int, Future[str]]] = queue.Queue()
        self._vlm_worker_started = False

        self.yolo_seg: YOLO | None = None
        self.yolo_pose: YOLO | None = None
        self.biref: Any = None
        self.ocr: RapidOCR | None = None
        self.lama: Any = None
        self.h3_pipe: Any = None
        self.h3_mode: str = "bf16"
        self.vlm_enabled: bool = False

        self.biref_tf = transforms.Compose([
            transforms.Resize((1024, 1024)),
            transforms.ToTensor(),
            transforms.Normalize([0.485, 0.456, 0.406], [0.229, 0.224, 0.225]),
        ])

        self.stats_lock = threading.Lock()
        self.completed_total = 0
        self.inflight = 0
        self.events: deque[dict[str, Any]] = deque(maxlen=40)
        self.event_seq = 0

    def record_event(self, kind: str, detail: str, elapsed: float = 0.0) -> None:
        with self.stats_lock:
            self.event_seq += 1
            self.events.append({
                "seq": self.event_seq,
                "ts": time.time(),
                "kind": kind,
                "detail": detail,
                "elapsed_sec": round(elapsed, 3),
            })

    def load_all(self) -> None:
        import gc

        t0 = time.time()
        print("[INIT] Loading YOLO11x-seg & YOLO11x-pose...", flush=True)
        self.yolo_seg = YOLO(str(MODELS_DIR / "yolo11" / "yolo11x-seg.pt"))
        self.yolo_pose = YOLO(str(MODELS_DIR / "yolo11" / "yolo11x-pose.pt"))

        print("[INIT] Loading BiRefNet (float16)...", flush=True)
        self.biref = AutoModelForImageSegmentation.from_pretrained(
            str(MODELS_DIR / "BiRefNet"), trust_remote_code=True, local_files_only=True
        ).to("cuda", dtype=torch.float16).eval()

        print("[INIT] Loading RapidOCR...", flush=True)
        self.ocr = RapidOCR()

        print("[INIT] Loading LaMa (big-lama.pt)...", flush=True)
        self.lama = torch.jit.load(str(MODELS_DIR / "big-lama.pt"), map_location="cuda")
        self.lama.eval()

        print("[INIT] Loading MiniMax-H3-Image (NF4 TextEncoder + BF16 Transformer, zero offload)...", flush=True)
        te_q = BitsAndBytesConfig(
            load_in_4bit=True,
            bnb_4bit_quant_type="nf4",
            bnb_4bit_compute_dtype=torch.bfloat16,
            bnb_4bit_use_double_quant=True,
            llm_int8_skip_modules=["visual", "lm_head"],
        )
        text_encoder = Qwen3VLForConditionalGeneration.from_pretrained(
            str(H3_MODEL_PATH),
            subfolder="text_encoder",
            quantization_config=te_q,
            torch_dtype=torch.bfloat16,
            device_map={"": 0},
            local_files_only=True,
        ).eval()

        pipe = ModularPipeline.from_pretrained(str(H3_MODEL_PATH))
        try:
            pipe.load_components(
                names=["image_processor", "tokenizer", "processor", "vae", "scheduler", "transformer"],
                dtype=torch.bfloat16,
            )
            pipe.update_components(text_encoder=text_encoder)
            pipe.vae.to("cuda")
            pipe.transformer.to("cuda")
            self.h3_mode = "te_nf4_tr_bf16"
        except torch.OutOfMemoryError as exc:
            print(f"[WARN] BF16 transformer OOM ({exc}), falling back to NF4 transformer...", flush=True)
            if hasattr(pipe, "transformer"):
                del pipe.transformer
            gc.collect()
            torch.cuda.empty_cache()
            pipe.load_components(
                names=["image_processor", "tokenizer", "processor", "vae", "scheduler"],
                dtype=torch.bfloat16,
            )
            tr_q = BitsAndBytesConfig(
                load_in_4bit=True,
                bnb_4bit_quant_type="nf4",
                bnb_4bit_compute_dtype=torch.bfloat16,
                bnb_4bit_use_double_quant=True,
                llm_int8_skip_modules=["pdd_proj_out", "norm_out", "time_proj", "proj_in", "context_embedder"],
            )
            tr = MiniMaxH3ImageTransformer2DModel.from_pretrained(
                str(H3_MODEL_PATH),
                subfolder="transformer_diffusers",
                quantization_config=tr_q,
                torch_dtype=torch.bfloat16,
                device_map={"": 0},
                local_files_only=True,
            )
            pipe.update_components(text_encoder=text_encoder, transformer=tr)
            pipe.vae.to("cuda")
            self.h3_mode = "te_nf4_tr_nf4"

        if hasattr(pipe, "set_progress_bar_config"):
            pipe.set_progress_bar_config(disable=True)
        self.tls_scheduler = _ThreadLocalScheduler(pipe.scheduler)
        pipe.scheduler = self.tls_scheduler
        self.h3_pipe = pipe
        self.vlm_enabled = bool(getattr(pipe, "text_encoder", None) is not None and getattr(pipe, "processor", None) is not None)
        if self.vlm_enabled and not self._vlm_worker_started:
            self._vlm_worker_started = True
            t_vlm = threading.Thread(target=self._vlm_batch_worker, daemon=True, name="vlm-microbatch")
            t_vlm.start()

        # Warmup BiRefNet + LaMa
        with torch.inference_mode():
            _ = self.biref(torch.zeros(1, 3, 1024, 1024, device="cuda", dtype=torch.float16))[-1]
            _ = self.lama(torch.zeros(1, 3, 1024, 768, device="cuda"), torch.zeros(1, 1, 1024, 768, device="cuda"))

        vram_gib = torch.cuda.memory_allocated() / 1024**3
        print(f"[READY] PRO 6000 resident engine ({self.h3_mode}) ready in {time.time() - t0:.1f}s! VRAM={vram_gib:.2f} GiB, vlm={self.vlm_enabled}", flush=True)

    def _run_birefnet(self, pil_rgb: Image.Image, target_wh: tuple[int, int]) -> np.ndarray:
        inp = self.biref_tf(pil_rgb).unsqueeze(0).to("cuda", dtype=torch.float16)
        with torch.no_grad():
            preds = self.biref(inp)[-1].sigmoid().float().cpu()[0, 0].numpy()
        return cv2.resize(preds, target_wh, interpolation=cv2.INTER_LINEAR)

    def _run_h3_stream(self, **kwargs: Any) -> Image.Image:
        assert self.h3_pipe is not None
        import gc
        for oom_try in range(2):
            stream = torch.cuda.Stream() if torch.cuda.is_available() else None
            try:
                with self.dit_sem, torch.inference_mode():
                    if self.tls_scheduler is not None:
                        self.tls_scheduler.reset_thread()
                    if stream is not None:
                        with torch.cuda.stream(stream):
                            out_img = self.h3_pipe(**kwargs)[0]
                        stream.synchronize()
                    else:
                        out_img = self.h3_pipe(**kwargs)[0]
                return out_img
            except RuntimeError as exc:
                if oom_try == 0 and "out of memory" in str(exc).lower():
                    print("[H3_OOM_RETRY] Clearing CUDA cache and retrying after brief backoff...", flush=True)
                    gc.collect()
                    if torch.cuda.is_available():
                        torch.cuda.empty_cache()
                    time.sleep(1.2)
                    continue
                raise
        raise RuntimeError("H3 inference exhausted OOM retries.")

    def _classify_stilllife_kind(self, ref_im: Image.Image) -> tuple[str, str]:
        """用常驻 Qwen3-VL 快速识别静物实拍构图态：handheld（手持） / tabletop_props（桌面含陪衬物） / mounted_solo（单品固定/挂载）。"""
        if not self.vlm_enabled or self.h3_pipe is None:
            return "tabletop_props", ""
        try:
            small = ref_im.convert("RGB").resize((384, 512), Image.Resampling.BILINEAR)
            raw = self.run_vlm_chat(
                "Classify this product photo into ONE mode strictly as JSON "
                '{"kind":"handheld|tabletop_props|mounted_solo","desc":"<=14 English words"}:\n'
                "- handheld: a human hand/fingers/wrist is holding or displaying the product.\n"
                "- tabletop_props: the product rests on a table/desk/box/rock/floor WITH adjacent items (box, calendar, cup, cables, parts) or clear tabletop surface.\n"
                "- mounted_solo: mounted on bike bar/rack or isolated solo product.",
                [small],
                max_new_tokens=56,
            ).strip()
            lb, rb = raw.find("{"), raw.rfind("}")
            if lb != -1 and rb > lb:
                obj = json.loads(raw[lb : rb + 1])
                k = str(obj.get("kind") or "").strip().lower()
                if k in ("handheld", "tabletop_props", "mounted_solo"):
                    return k, str(obj.get("desc") or "").strip()
        except Exception as exc:
            print(f"[STILLLIFE_CLS_SKIP] {exc}", flush=True)
        return "tabletop_props", ""

    def run_obj_blueprint(self, pil_rgb: Image.Image, shot_scale: str, width: int, height: int, seed: int = 42) -> bytes:
        assert self.h3_pipe is not None
        ref_1024 = pil_rgb.convert("RGB").resize((1024, 1376), Image.Resampling.LANCZOS)
        sl_kind, sl_desc = self._classify_stilllife_kind(ref_1024)
        desc_clause = f" Composition summary: {sl_desc}." if (sl_desc and "<Picture 1>" not in sl_desc) else ""

        if sl_kind == "handheld" or shot_scale == "OBJ_HAND":
            base_prompt = (
                "Redraw <Picture 1> into a pure monochrome minimalist industrial CAD line drawing "
                "(#181818 uniform crisp ~3px black ink outlines ONLY on 100% solid #FFFFFF pure white background). "
                "STRICTLY preserve the exact human hand, fingers, thumb, and wrist holding the object: "
                "redraw the hand and forearm as a bare, smooth, featureless industrial ball-jointed mannequin hand "
                "(with small clean oval/spherical joint rings at wrist and finger knuckles; ZERO skin wrinkles, ZERO shirt cuffs/sleeves, ZERO watches), "
                "gripping a simplified unbranded geometric contour wireframe matching the held object's EXACT shape, cylinder/box proportion, tilt angle, and finger occlusion in <Picture 1>."
                f"{desc_clause} "
                "ZERO brand logos/text, ZERO room background clutter, ZERO color, ZERO gray shading."
            )
        elif sl_kind == "mounted_solo":
            base_prompt = (
                "Redraw <Picture 1> into a pure monochrome minimalist industrial spatial layout & CAD line drawing "
                "(#181818 uniform crisp ~3px black ink outlines ONLY on 100% solid #FFFFFF pure white background). "
                "Draw the hero product at its exact position, scale, and tilt as a clean unbranded simplified 3D outline contour, "
                "plus clean simplified structural outline lines of its supporting mount/handlebar/rock/surface contact."
                f"{desc_clause} "
                "ZERO brand names/logos/text, ZERO color, ZERO gray shading, ZERO background scenery noise."
            )
        else:
            base_prompt = (
                "Redraw <Picture 1> into a pure monochrome minimalist industrial spatial layout & CAD line drawing "
                "(#181818 uniform crisp ~3px black ink outlines ONLY on 100% solid #FFFFFF pure white background). "
                "Strictly copy the exact camera perspective, supporting table/desk edge or flat surface plane lines, "
                "the primary hero object rendered as an unbranded simplified 3D geometric contour resting naturally on the surface, "
                "AND ALL nearby secondary props on the table (such as packaging boxes, desk calendar, cables, spare parts, bags, mats, cups, or stands) "
                "rendered as clean unbranded simplified outline wireframes at their exact relative positions, sizes, and spacing!"
                f"{desc_clause} "
                "Strictly NO brand names, NO printed text/labels, NO sticker artwork, NO color, NO gray shading, NO messy distant room clutter."
            )

        cur_prompt = base_prompt
        last_bytes = b""
        for attempt in range(2):
            gen = torch.Generator().manual_seed(int(seed) + attempt)
            out = self._run_h3_stream(
                prompt=cur_prompt,
                image=ref_1024,
                width=1024,
                height=1376,
                min_generation_area=1024,
                generator=gen,
                output="images",
            )
            cand_bytes = self._postprocess_mannequin_png(out, width, height, is_headless=True, tighten=True, is_stilllife=True)
            last_bytes = cand_bytes
            ok, reason = check_pose_wireframe_purity(cand_bytes, is_object=True, is_headless=True)
            if not ok:
                print(f"[OBJ_LINEART_RETRY] kind={sl_kind} attempt={attempt} failed: {reason}", flush=True)
                cur_prompt = f"{base_prompt} CRITICAL FIX: previous draft failed [{reason}]; strictly output crisp #181818 ink lines on pure #FFFFFF white paper with ZERO shading or gray background."
                continue
            return cand_bytes
        return last_bytes

    def _postprocess_mannequin_png(
        self,
        h3_img: Image.Image,
        width: int,
        height: int,
        is_headless: bool,
        tighten: bool = False,
        is_stilllife: bool = False,
    ) -> bytes:
        # 保持细腻抗锯齿清晰尺寸（默认 768x1024；若客户端显式要求更高且 <=1152x1536 则尊重）
        out_w, out_h = (width, height) if (width <= 1152 and height <= 1536) else (768, 1024)
        gray_im = h3_img.convert("L").resize((out_w, out_h), Image.Resampling.LANCZOS)
        gray_f = np.asarray(gray_im, dtype=np.float32)
        sw_bg, sh_bg = max(48, out_w // 4), max(64, out_h // 4)
        bg_small = (
            gray_im.resize((sw_bg, sh_bg), Image.Resampling.BILINEAR)
            .filter(ImageFilter.MaxFilter(7))
            .filter(ImageFilter.BoxBlur(2))
        )
        bg_local = np.asarray(bg_small.resize((out_w, out_h), Image.Resampling.BILINEAR), dtype=np.float32)
        ink_raw = np.maximum(np.maximum(0.0, bg_local - gray_f), np.maximum(0.0, 248.0 - gray_f))
        if is_stilllife:
            # 静物台面/手持阴影洗白门限：过滤纸面浅灰阴影（gray >= 216 -> 0 墨），只保留真实深色结构线
            strong = ink_raw >= 38.0
            weak = ink_raw >= 14.0
        else:
            strong = ink_raw >= (20.0 if tighten else 17.5)
            weak = ink_raw >= 4.5
        conn = strong.copy()
        if bool(conn.any()):
            for _ in range(6):
                dil = conn.copy()
                dil[1:, :] |= conn[:-1, :]
                dil[:-1, :] |= conn[1:, :]
                dil[:, 1:] |= conn[:, :-1]
                dil[:, :-1] |= conn[:, 1:]
                dil[1:, 1:] |= conn[:-1, :-1]
                dil[1:, :-1] |= conn[:-1, 1:]
                dil[:-1, 1:] |= conn[1:, :-1]
                dil[:-1, :-1] |= conn[1:, 1:]
                nxt = dil & weak
                if np.array_equal(nxt, conn):
                    break
                conn = nxt
        ink = np.where(conn, ink_raw, 0.0).astype(np.float32)

        if not is_headless:
            pad = max(24, int(round(min(out_w, out_h) * 0.025)))
            ink[:pad, :] = 0.0
            ink[:, :pad] = 0.0
            ink[:, -pad:] = 0.0
            fg_bot = np.where((ink >= 18.0).sum(axis=1) >= 2)[0]
            if len(fg_bot) == 0 or int(fg_bot[-1]) < int(out_h * 0.955):
                ink[-pad:, :] = 0.0

        active = ink >= 12.0
        scale_ref = max(68.0, min(220.0, float(np.percentile(ink[active], 90)))) if int(active.sum()) >= 80 else 140.0
        alpha = np.clip(ink / scale_ref, 0.0, 1.0) ** 0.82
        arr = np.clip(np.round(255.0 - alpha * (255.0 - 24.0)), 24.0, 255.0).astype(np.uint8)

        # 直出无 EXIF 4:4:4 q=95 JPEG，彻底消除放大糊粗、膨胀锯齿与客户端二次重编开销
        buf = io.BytesIO()
        Image.fromarray(arr, mode="L").convert("RGB").save(buf, format="JPEG", quality=95, subsampling=0, optimize=True)
        return buf.getvalue()

    def _vlm_verify_pair(
        self,
        orig_rgb: Image.Image,
        cand_png_bytes: bytes,
        check_prompt: str,
    ) -> tuple[bool, str]:
        """复用常驻 Qwen3-VL 进行 ~0.8s 左右并排动作/场景一致性质检。"""
        if not self.vlm_enabled or self.h3_pipe is None:
            return True, ""
        try:
            left = orig_rgb.convert("RGB").resize((384, 512), Image.Resampling.BILINEAR)
            with Image.open(io.BytesIO(cand_png_bytes)) as cm:
                right = cm.convert("RGB").resize((384, 512), Image.Resampling.BILINEAR)
            pair_im = Image.new("RGB", (780, 512), (255, 255, 255))
            pair_im.paste(left, (0, 0))
            pair_im.paste(right, (396, 0))
            raw_txt = self.run_vlm_chat(check_prompt, [pair_im], max_new_tokens=120).strip()
            lb = raw_txt.find("{")
            rb = raw_txt.rfind("}")
            if lb != -1 and rb > lb:
                obj = json.loads(raw_txt[lb : rb + 1])
                if isinstance(obj, dict) and "pass" in obj:
                    return bool(obj.get("pass")), str(obj.get("fix") or "").strip()
        except Exception as exc:
            print(f"[VLM_VERIFY_SKIP] {exc}", flush=True)
        return True, ""

    @staticmethod
    def _build_pose_prompt(prompt: str, gender: str, shot_scale: str, is_headless: bool) -> str:
        raw_p = (prompt or "").strip()
        if len(raw_p) >= 80 and "<Picture 1>" in raw_p and "mannequin" in raw_p.lower():
            if "NEVER replace <Picture 1>" not in raw_p:
                return (
                    f"{raw_p} CRITICAL: Copy <Picture 1>'s exact seated/jumping/walking/crouching limb angles, "
                    "facing orientation (front/side/back), and frame crop; NEVER substitute a default upright standing pose."
                )
            return raw_p
        if is_headless or shot_scale in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL"):
            if shot_scale == "HAND_DETAIL":
                part = "bare smooth featureless industrial ABS ball-jointed mannequin hands and forearms ONLY"
            else:
                part = "bare smooth featureless industrial ABS ball-jointed mannequin lower legs, ankles, and smooth featureless wedge feet ONLY"
            return (
                "Redraw <Picture 1> into a pure monochrome minimalist smooth industrial ball-jointed mannequin close-up CAD line drawing "
                "(#181818 uniform crisp ~3px outlines on 100% solid #FFFFFF white background). "
                f"Depict ONLY ONE {part}, and strictly copy the exact cropped limb/ankle/foot positions, joint bend angles, leg overlap, camera angle, and frame crop of <Picture 1>; "
                "do NOT zoom out or invent a head or torso outside <Picture 1>'s frame. "
                "Uniform crisp #181818 outlines only, ZERO shoes, ZERO shoelaces, ZERO socks, ZERO pants, ZERO clothes, ZERO gray shading, ZERO background."
            )
        framing_map = {
            "FULL_BODY": "exact full-body posture, seated/jumping/walking/standing stance, and margins of <Picture 1>",
            "THREE_QUARTER": "exact three-quarter thigh/knee crop and limb posture of <Picture 1> (do NOT zoom out or invent cropped lower legs)",
            "CHEST_HALF": "exact upper-body framing and posture of <Picture 1>",
        }
        framing_clause = framing_map.get(shot_scale, "exact pose, stance, and framing of <Picture 1>")
        if gender == "male":
            anat_desc = (
                "masculine broad-shouldered straight-waisted minimalist smooth industrial ball-jointed mannequin "
                "(flat chest shell, straight rectangular torso, narrow straight male hips, broader flat shoulders; "
                "ZERO hourglass waist, ZERO hip flare, ZERO chest/abs muscle anatomy lines)"
            )
        else:
            anat_desc = (
                "feminine slender minimalist smooth industrial ball-jointed mannequin "
                "(smooth featureless contoured chest-and-pelvis shell with natural waist taper; "
                "STRICTLY same plain industrial BJD construction as male model, ZERO realistic breasts/cleavage, ZERO bodysuit seam lines, ZERO croquis sketch strokes)"
            )
        style_lead = (
            "Redraw the person in <Picture 1> into a pure monochrome minimalist smooth industrial ball-jointed mannequin CAD line drawing "
            "(#181818 uniform crisp ~3px outlines ONLY on 100% solid #FFFFFF white background), "
        )
        return (
            f"{style_lead}"
            f"using a {anat_desc}. "
            f"STRICTLY ONE SINGLE MANNEQUIN ONLY (NEVER draw front-and-back dual views or two side-by-side figures). "
            f"Strictly copy the {framing_clause}: exact raised/spread/bent arm angles, exact seated/spread/kicked/bent knee and leg positions, exact torso lean, exact facing direction (front, 3/4, side, or back view), and exact head tilt; "
            "NEVER replace <Picture 1>'s pose with a generic upright standing pose! "
            "Bald smooth featureless egg-shaped mannequin head aligned to <Picture 1>'s head angle with thin perpendicular facial crosshair lines if front/side view (or clean smooth back-of-head if back view), "
            "spherical joint rings at shoulders, elbows, wrists, hips, knees, and ankles, articulated five-finger hands, smooth featureless wedge feet if visible. "
            "100% CLOSED UNBROKEN LIMB CONTOURS MANDATORY: Draw BOTH inner and outer boundary lines of every thigh, knee, calf, ankle, foot, upper arm, forearm, and torso continuously from joint ring to joint ring; NEVER leave open 'lost-edge' gaps on bright/sunlit sides. "
            "Strictly NO clothes, NO jackets, NO pants, NO zippers, NO shoes/laces, NO hair, NO hat, NO glasses, NO backpack, NO straps, NO trekking poles, NO phones/cups, NO fences/benches, NO background, NO gray shading."
        )

    def run_pose_mannequin(
        self,
        pil_rgb: Image.Image,
        prompt: str,
        gender: str,
        shot_scale: str,
        is_headless: bool,
        seed: int,
        width: int,
        height: int,
    ) -> bytes:
        assert self.h3_pipe is not None
        # 1024x1376 与 before_encoder reference_min_short_edge=1024 精确对齐 (1:1 RoPE 潜空间网格 64x86)
        ref_1024 = pil_rgb.convert("RGB").resize((1024, 1376), Image.Resampling.LANCZOS)
        ref_arr_chk = np.asarray(ref_1024, dtype=np.float32)
        gray_ref = ref_arr_chk.mean(axis=2)
        is_already_lineart = float((gray_ref > 245.0).mean()) > 0.85
        # 复用常驻 BiRefNet 对浅色衣裤与亮沙地/天空低反差边界做柔和轮廓增强，从源头防受光侧缺线（白底线稿自修复模式跳过）
        if getattr(self, "biref", None) is not None and (not is_headless) and (not is_already_lineart):
            try:
                with self.biref_lock:
                    bprob = self._run_birefnet(ref_1024, (1024, 1376))
                fg_u8 = (bprob >= 0.50).astype(np.uint8) * 255
                edge_band = cv2.morphologyEx(fg_u8, cv2.MORPH_GRADIENT, np.ones((3, 3), np.uint8)) > 0
                if int(edge_band.sum()) > 100:
                    local_max = cv2.dilate(gray_ref, np.ones((9, 9), np.uint8))
                    local_min = cv2.erode(gray_ref, np.ones((9, 9), np.uint8))
                    low_contrast = (local_max - local_min) < 22.0
                    reinforce = edge_band & low_contrast
                    if bool(reinforce.any()):
                        ref_arr_chk[reinforce] *= 0.76
                        ref_1024 = Image.fromarray(np.clip(ref_arr_chk, 0, 255).astype(np.uint8), mode="RGB")
            except Exception:
                pass
        base_prompt = self._build_pose_prompt(prompt, gender, shot_scale, is_headless)
        if self.vlm_enabled and not is_headless:
            try:
                small_ref = ref_1024.resize((384, 512), Image.Resampling.BILINEAR)
                pose_hint = self.run_vlm_chat(
                    "Describe ONLY the main person's body posture in <24 English words of pure geometry: "
                    "seated vs standing vs jumping/crouching, front/side/back view, torso lean, arm angles, and leg/knee positions. "
                    "NEVER mention clothes, hats, shoes, bags, or background.",
                    [small_ref],
                    max_new_tokens=32,
                ).strip()
                if pose_hint:
                    base_prompt = f"{base_prompt} Exact posture lock of <Picture 1>: {pose_hint}."
            except Exception as exc:
                print(f"[POSE_HINT_SKIP] {exc}", flush=True)
        cur_prompt = base_prompt
        last_bytes = b""
        for attempt in range(2):
            gen = torch.Generator().manual_seed(int(seed) + attempt)
            out = self._run_h3_stream(
                prompt=cur_prompt,
                image=ref_1024,
                width=1024,
                height=1376,
                min_generation_area=1024,
                generator=gen,
                output="images",
            )
            cand_bytes = self._postprocess_mannequin_png(out, width, height, is_headless=is_headless, tighten=(attempt > 0))
            last_bytes = cand_bytes
            ok, reason = check_pose_wireframe_purity(cand_bytes, is_object=False, is_headless=is_headless)
            if not ok:
                print(f"[POSE_RETRY] attempt={attempt} pixel gate failed: {reason}", flush=True)
                cur_prompt = f"{base_prompt} CRITICAL FIX: previous draft failed [{reason}]; strictly output pure #000000 ink lines on solid #FFFFFF background with clean margins."
                continue
            return cand_bytes
        return last_bytes

    def _build_env_mask_and_prep(self, pil_rgb: Image.Image) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
        """构建 768x1024 原图 + 2K 原图 + 组合人/物/文字/投影掩码。"""
        rgb_orig = pil_rgb.convert("RGB")
        # 若原图四周已有白边条，先做轻微 2.5% 内裁防止 *_white_bar 触发
        ow, oh = rgb_orig.size
        arr_chk = np.asarray(rgb_orig.resize((240, 320), Image.Resampling.BILINEAR), dtype=np.float32).mean(axis=2)
        if any(float((s > 242).mean()) > 0.88 for s in (arr_chk[:10, :], arr_chk[-10:, :], arr_chk[:, :10], arr_chk[:, -10:])):
            dx, dy = int(ow * 0.03), int(oh * 0.03)
            rgb_orig = rgb_orig.crop((dx, dy, ow - dx, oh - dy))

        iw, ih = 768, 1024
        rgb_768 = np.asarray(rgb_orig.resize((iw, ih), Image.Resampling.LANCZOS), dtype=np.uint8)
        rgb_2k = np.asarray(rgb_orig.resize((1536, 2048), Image.Resampling.LANCZOS), dtype=np.uint8)

        # 1. OCR 文字/贴纸掩码
        ocr_mask = np.zeros((ih, iw), dtype=np.uint8)
        try:
            small_ocr = cv2.resize(rgb_768, (512, 680), interpolation=cv2.INTER_AREA)
            with self.ocr_lock:
                ocr_res, _ = self.ocr(small_ocr, use_det=True, use_cls=False, use_rec=False)
            if ocr_res:
                sx, sy = iw / 512.0, ih / 680.0
                for poly_raw in ocr_res:
                    pts = np.asarray(poly_raw, dtype=np.float32)
                    pts[:, 0] *= sx
                    pts[:, 1] *= sy
                    cv2.fillPoly(ocr_mask, [pts.astype(np.int32)], 255)
                if np.any(ocr_mask > 0):
                    ocr_mask = cv2.dilate(ocr_mask, cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (17, 17)), iterations=1)
        except Exception:
            pass

        # 2. YOLO11x-seg + BiRefNet
        with self.biref_lock:
            yres = self.yolo_seg.predict(rgb_768, imgsz=640, conf=0.25, verbose=False)[0]
            bprob = self._run_birefnet(Image.fromarray(rgb_768), (iw, ih))

        yolo_mask = np.zeros((ih, iw), dtype=np.uint8)
        if yres.masks is not None and yres.boxes is not None:
            cls_ids = yres.boxes.cls.detach().cpu().numpy().astype(int).tolist()
            masks_data = yres.masks.data.detach().cpu().numpy()
            for k, cid in enumerate(cls_ids):
                if cid in YOLO_REMOVE_CLASS_IDS:
                    m = cv2.resize((masks_data[k] > 0.42).astype(np.uint8) * 255, (iw, ih), interpolation=cv2.INTER_NEAREST)
                    yolo_mask = np.maximum(yolo_mask, m)

        yolo_ratio = float(np.mean(yolo_mask > 0))
        biref_05 = (bprob >= 0.48).astype(np.uint8) * 255
        biref_ratio = float(np.mean(biref_05 > 0))

        if biref_ratio > 0.68 and yolo_ratio > 0.04:
            num_labels, labels = cv2.connectedComponents((biref_05 > 0).astype(np.uint8))
            keep_mask = np.zeros((ih, iw), dtype=np.uint8)
            for lb in range(1, num_labels):
                comp = (labels == lb)
                if np.any(comp & (yolo_mask > 0)):
                    keep_mask[comp] = 255
            biref_mask = keep_mask
        elif yolo_ratio < 0.01 and biref_ratio > 0.72:
            biref_mask = (bprob >= 0.75).astype(np.uint8) * 255
        else:
            biref_mask = biref_05

        subj_mask = np.maximum(yolo_mask, biref_mask)

        # 3. 阴影延伸检测：捕获紧邻人物周侧与脚底/墙面的投影暗斑，根除墙面残影鬼影
        merged = np.maximum(subj_mask, ocr_mask)
        if np.any(subj_mask > 0):
            # 向下延伸覆盖脚底阴影
            shift_down = np.zeros_like(subj_mask)
            shift_down[22:, :] = subj_mask[:-22, :]
            merged = np.maximum(merged, shift_down)

            # 水平/斜向邻域暗影检测
            k_shadow = cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (91, 91))
            halo_zone = cv2.dilate(subj_mask, k_shadow, iterations=1)
            ring_zone = (halo_zone > 0) & (subj_mask == 0)
            if np.any(ring_zone):
                gray = cv2.cvtColor(rgb_768, cv2.COLOR_RGB2GRAY).astype(np.float32)
                outer_zone = cv2.dilate(halo_zone, cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (65, 65)), iterations=1) & (halo_zone == 0)
                if np.sum(outer_zone) > 200:
                    bg_med = float(np.median(gray[outer_zone]))
                    dark_cand = np.zeros((ih, iw), dtype=np.uint8)
                    # 只纳入 y >= 0.15*H 的明显局部投影暗区
                    yy = np.arange(ih)[:, None] >= int(ih * 0.15)
                    dark_cand[ring_zone & yy & (gray < bg_med - 18.0)] = 255
                    # 仅保留与人物邻接的较大阴影连通块
                    if np.any(dark_cand > 0):
                        num_l, lbls = cv2.connectedComponents(((subj_mask > 0) | (dark_cand > 0)).astype(np.uint8))
                        for lb in range(1, num_l):
                            comp = (lbls == lb)
                            if np.any(comp & (subj_mask > 0)):
                                merged[comp] = 255

        k_dil = cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (31, 31))
        merged = cv2.dilate(merged, k_dil, iterations=1)
        if float(np.mean(merged > 0)) > 0.85 and yolo_ratio > 0.01:
            merged = cv2.dilate(np.maximum(yolo_mask, ocr_mask), k_dil, iterations=1)

        return rgb_768, rgb_2k, merged

    def run_env_edit(
        self,
        pil_rgb: Image.Image,
        prompt: str,
        expect_indoor: bool | None,
        lighting_tag: str,
        seed: int,
        width: int,
        height: int,
        stilllife_mode: str = "",
    ) -> bytes:
        assert self.h3_pipe is not None
        rgb_768, rgb_2k, mask_768 = self._build_env_mask_and_prep(pil_rgb)
        mask_ratio = float(np.mean(mask_768 > 127))

        def _encode_env_jpeg(im_rgb: Image.Image) -> bytes:
            b_io = io.BytesIO()
            im_rgb.save(b_io, format="JPEG", quality=96, subsampling=0, optimize=True)
            return b_io.getvalue()

        sm_req = (stilllife_mode or "").strip().lower()
        if not sm_req:
            if "[STILLLIFE_TABLETOP]" in (prompt or ""):
                sm_req = "tabletop_props"
            elif "[STILLLIFE_HANDHELD]" in (prompt or ""):
                sm_req = "handheld"

        if not sm_req and mask_ratio < 0.002:
            out_im = Image.fromarray(rgb_2k, mode="RGB").resize((width, height), Image.Resampling.LANCZOS)
            return _encode_env_jpeg(out_im)

        def _composite_back(inpainted_768_rgb: np.ndarray, cur_mask_768: np.ndarray) -> bytes:
            inp_2k = cv2.resize(inpainted_768_rgb, (1536, 2048), interpolation=cv2.INTER_LANCZOS4)
            m_2k = cv2.resize(cur_mask_768, (1536, 2048), interpolation=cv2.INTER_NEAREST)
            alpha = cv2.GaussianBlur((m_2k > 127).astype(np.float32), (31, 31), 0)[:, :, None]
            comp = np.clip(inp_2k.astype(np.float32) * alpha + rgb_2k.astype(np.float32) * (1.0 - alpha), 0, 255).astype(np.uint8)
            im_out = Image.fromarray(comp, mode="RGB")
            if (width, height) != (1536, 2048):
                im_out = im_out.resize((width, height), Image.Resampling.LANCZOS)
            return _encode_env_jpeg(im_out)

        # 仅超小角落文字/水印贴纸掩码 (<= 0.04 且非静物拆物重构) 走 LaMa，人物/肢体/静物商品擦除走 1152x1536 H3
        if (not sm_req) and mask_ratio <= 0.04:
            img_t = torch.from_numpy(rgb_768.astype(np.float32) / 255.0).permute(2, 0, 1).unsqueeze(0).to("cuda")
            mk_t = torch.from_numpy((mask_768 > 127).astype(np.float32)).unsqueeze(0).unsqueeze(0).to("cuda")
            with self.lama_lock, torch.inference_mode():
                out_t = self.lama(img_t, mk_t)
            inp_np = np.clip(out_t[0].permute(1, 2, 0).detach().cpu().numpy() * 255.0, 0, 255).astype(np.uint8)
            cand_bytes = _composite_back(inp_np, mask_768)
            ok, reason = check_env_sheet_purity(cand_bytes, expect_indoor=expect_indoor, lighting_tag=lighting_tag)
            if ok:
                return cand_bytes
            print(f"[ENV_LAMA_FALLBACK] ratio={mask_ratio:.3f} reason={reason} -> upgrading to MiniMax-H3-Image", flush=True)

        # 与 <Picture 1> 一致性对齐：先做白边检测内裁再缩放到 1152x1536（1024<=1152<=2048，潜空间 72x96 与 target 1:1 重合）
        rgb_orig = pil_rgb.convert("RGB")
        ow, oh = rgb_orig.size
        arr_chk = np.asarray(rgb_orig.resize((240, 320), Image.Resampling.BILINEAR), dtype=np.float32).mean(axis=2)
        if any(float((s > 242).mean()) > 0.88 for s in (arr_chk[:10, :], arr_chk[-10:, :], arr_chk[:, :10], arr_chk[:, -10:])):
            dx, dy = int(ow * 0.03), int(oh * 0.03)
            rgb_orig = rgb_orig.crop((dx, dy, ow - dx, oh - dy))
        ref_1152 = rgb_orig.resize((1152, 1536), Image.Resampling.LANCZOS)

        if sm_req == "auto":
            sm_kind, _ = self._classify_stilllife_kind(ref_1152)
            sm_req = sm_kind

        raw_p = re.sub(r"\[STILLLIFE_(?:TABLETOP|HANDHELD)\]", "", (prompt or "")).strip()
        if sm_req == "handheld":
            base_env_prompt = (
                "Edit <Picture 1> to COMPLETELY REMOVE the human hand, fingers, wrist, forearm, and the product held in the hand. "
                "Seamlessly reconstruct ONLY the authentic behind-the-hand background (wall, fence, sky, floor, or blurred interior/room) matching the exact lighting, blur depth, color, and perspective of <Picture 1>. "
                "STRICTLY DO NOT invent or add any new table, cardboard boxes, calendars, cups, or extra props that do not cover the background in <Picture 1>. "
                "Single continuous 3:4 full-frame empty photograph, ZERO white border strips."
            )
            vlm_env_qc = (
                "Left image = original handheld photo; Right image = cleaned background with hand and product removed. "
                "Check STRICTLY: "
                "(1) HAND & PRODUCT REMOVED: Are the human hand, fingers, wrist, and held product completely removed? "
                "(2) AUTHENTIC BACKDROP & NO HALLUCINATION: Does the right image show ONLY the natural behind-the-hand background from <Picture 1>, with ZERO invented boxes/calendars/cups/text? "
                'Return strict JSON ONLY: {"pass": true|false, "fix": "short English repair instruction if false"}.'
            )
        elif sm_req == "tabletop_props":
            base_env_prompt = (
                "Edit <Picture 1> into a realistic clean tabletop placement background matching the exact lighting, camera perspective, table/desk surface, and background room of <Picture 1>. "
                "COMPLETELY REMOVE the foreground primary hero product and any human hand/fingers/shadow holding it, seamlessly reconstructing the bare table surface spot underneath. "
                "KEEP the supporting table/desk surface and subtle plain non-hero ambient items (such as blank desk mat, plain notebook cover, lamp, cup, or mount), "
                "AND STRICTLY scrub/blank out ALL brand names, model codes, barcodes, readable text, and printed product illustrations on any packaging box or calendar card into clean unprinted solid matte cardboard/paper surfaces. "
                "Single continuous 3:4 full-frame realistic photograph, ZERO text/brands, ZERO white border strips."
            )
            vlm_env_qc = (
                "Left image = original tabletop still-life photo; Right image = cleaned tabletop placement background. "
                "Check STRICTLY: "
                "(1) HERO REMOVED: Are the foreground primary hero product and any hands completely removed leaving an open spot on the table? "
                "(2) ZERO BRANDS/TEXT/PICTURES: Are ALL brand logos, model numbers, barcodes, readable letters, and printed product illustrations on boxes/cards erased or replaced by clean blank unprinted paper/cardboard? "
                "(3) NATURAL TABLE & PLAIN PROPS: Are the table surface and plain ambient items preserved cleanly without smear patches? "
                'Return strict JSON ONLY: {"pass": true|false, "fix": "short English repair instruction if false"}.'
            )
        else:
            scene_desc = "pure empty minimalist indoor room background" if expect_indoor is True else "pure empty architectural/outdoor background photograph"
            if len(raw_p) >= 80 and "<Picture 1>" in raw_p:
                base_env_prompt = (
                    f"{raw_p} Strictly preserve <Picture 1>'s exact wall/ground/rail materials and colors unchanged, "
                    "and keep all architectural lines, fences/rails, sign frames, and ground surfaces straight, continuous, and undeformed."
                )
            else:
                base_env_prompt = (
                    f"Clean and de-clutter <Picture 1> into a {scene_desc} matching the exact lighting, color temperature, wall/ground materials, and camera perspective of <Picture 1>. "
                    "COMPLETELY REMOVE all people, faces, hands, legs, shoes, clothes, bags, trekking poles, products, text watermarks, and cast shadows, "
                    "seamlessly reconstructing ONLY the occluded spots while keeping every original wall, fence/rail, signboard, building, tree, and pavement "
                    "identical in color, surface material (do NOT re-skin concrete/plaster walls into wood), and continuous straight geometry. "
                    "Single continuous 3:4 full-frame empty photograph, ZERO white border strips."
                )

            vlm_env_qc = (
                "Left image = original photo with person/hand/object; Right image = cleaned empty background photo. "
                "Check ALL 3 rules strictly: "
                "(1) SUBJECT REMOVED: Are ALL people, limbs, hands, garments, shoes, backpacks, and foreground shadows completely removed in the right image? "
                "(2) GEOMETRY INTACT: Are fences/rails, wall lines, sign boards, trees, and ground pavement smooth, straight, continuous, and free of warped/broken/notched gaps or ghost patches? "
                "(3) MATERIAL FIDELITY: Does the background wall, fence, and ground retain the SAME surface material and color as the left photo (reject if concrete/plaster wall changed to wood slats or different texture)? "
                'Return strict JSON ONLY: {"pass": true|false, "fix": "short specific English repair instruction if false"}.'
            )

        cur_env_prompt = base_env_prompt
        last_bytes = b""
        for attempt in range(2):
            gen = torch.Generator().manual_seed(int(seed) + attempt)
            out_h3 = self._run_h3_stream(
                prompt=cur_env_prompt,
                image=ref_1152,
                width=1152,
                height=1536,
                min_generation_area=1024,
                generator=gen,
                output="images",
            )
            out_full = out_h3.convert("RGB").resize((width, height), Image.Resampling.LANCZOS)
            cand_bytes = _encode_env_jpeg(out_full)
            last_bytes = cand_bytes
            ok, reason = check_env_sheet_purity(cand_bytes, expect_indoor=expect_indoor, lighting_tag=lighting_tag)
            if not ok:
                print(f"[ENV_H3_RETRY] attempt={attempt} pixel gate failed: {reason}", flush=True)
                cur_env_prompt = f"{base_env_prompt} CRITICAL FIX ({reason}): remove remaining clutter and white borders cleanly."
                continue
            if self.vlm_enabled and attempt < 1:
                v_ok, v_fix = self._vlm_verify_pair(pil_rgb, cand_bytes, vlm_env_qc)
                if not v_ok:
                    print(f"[ENV_H3_RETRY] attempt={attempt} vlm_qc failed: {v_fix}", flush=True)
                    cur_env_prompt = f"{base_env_prompt} CRITICAL STRUCTURE/CLEANUP FIX: {v_fix or 'completely remove subject and keep wooden rails/walls straight and continuous'}."
                    continue
            return cand_bytes
        return last_bytes

    def _run_vlm_single(self, prompt: str, small_imgs: list[Image.Image], max_new_tokens: int = 512) -> str:
        proc = self.h3_pipe.processor
        te = self.h3_pipe.text_encoder
        content: list[dict[str, Any]] = [{"type": "image", "image": im} for im in small_imgs]
        content.append({"type": "text", "text": prompt})
        messages = [{"role": "user", "content": content}]
        with self.te_lock, torch.inference_mode():
            inputs = proc.apply_chat_template(
                messages, tokenize=True, add_generation_prompt=True, return_dict=True, return_tensors="pt"
            ).to("cuda")
            generated_ids = te.generate(**inputs, max_new_tokens=max_new_tokens, do_sample=False)
        trimmed = [out_ids[len(in_ids):] for in_ids, out_ids in zip(inputs.input_ids, generated_ids)]
        return proc.batch_decode(trimmed, skip_special_tokens=True, clean_up_tokenization_spaces=False)[0].strip()

    def _vlm_batch_worker(self) -> None:
        pending: list[tuple[str, list[Image.Image], int, Future[str]]] = []
        while True:
            try:
                first = pending.pop(0) if pending else self._vlm_q.get()
                collected = [first]
                deadline = time.time() + 0.04
                while len(collected) + len(pending) < 6:
                    while pending and len(collected) < 6:
                        collected.append(pending.pop(0))
                    rem = deadline - time.time()
                    if rem <= 0 or len(collected) >= 6:
                        break
                    try:
                        collected.append(self._vlm_q.get(timeout=rem))
                    except queue.Empty:
                        break

                bucket = first[2] <= 64
                batch: list[tuple[str, list[Image.Image], int, Future[str]]] = []
                for item in collected:
                    if (item[2] <= 64) == bucket and len(batch) < 6:
                        batch.append(item)
                    else:
                        pending.append(item)

                if len(batch) == 1:
                    p, imgs, max_tok, fut = batch[0]
                    try:
                        fut.set_result(self._run_vlm_single(p, imgs, max_tok))
                    except Exception as exc:
                        fut.set_exception(exc)
                    continue

                proc = self.h3_pipe.processor
                te = self.h3_pipe.text_encoder
                max_tok = max(it[2] for it in batch)
                convs = []
                flat_imgs: list[Image.Image] = []
                for p, imgs, _, _ in batch:
                    content: list[dict[str, Any]] = [{"type": "image", "image": im} for im in imgs]
                    content.append({"type": "text", "text": p})
                    convs.append([{"role": "user", "content": content}])
                    flat_imgs.extend(imgs)
                try:
                    with self.te_lock, torch.inference_mode():
                        tok = getattr(proc, "tokenizer", None)
                        if tok is not None:
                            tok.padding_side = "left"
                        chat_texts = [
                            proc.apply_chat_template(c, tokenize=False, add_generation_prompt=True)
                            for c in convs
                        ]
                        inputs = proc(
                            text=chat_texts,
                            images=flat_imgs,
                            padding=True,
                            return_tensors="pt",
                        ).to("cuda")
                        generated_ids = te.generate(**inputs, max_new_tokens=max_tok, do_sample=False)
                    trimmed = [out_ids[len(in_ids):] for in_ids, out_ids in zip(inputs.input_ids, generated_ids)]
                    texts = proc.batch_decode(trimmed, skip_special_tokens=True, clean_up_tokenization_spaces=False)
                    for (_, _, _, fut), txt in zip(batch, texts):
                        fut.set_result(str(txt).strip())
                except Exception as batch_exc:
                    print(f"[VLM-BATCH] Fallback to single due to {type(batch_exc).__name__}: {batch_exc}", flush=True)
                    for p, imgs, it_tok, fut in batch:
                        try:
                            fut.set_result(self._run_vlm_single(p, imgs, it_tok))
                        except Exception as exc:
                            fut.set_exception(exc)
            except Exception as outer_exc:
                print(f"[VLM-WORKER] Unexpected error: {outer_exc}", flush=True)

    def run_vlm_chat(self, prompt: str, images: list[Image.Image], max_new_tokens: int = 512) -> str:
        if not self.vlm_enabled or self.h3_pipe is None:
            raise HTTPException(status_code=503, detail="Local VLM is not enabled on this server.")
        small_imgs: list[Image.Image] = []
        for im in images:
            c = im.convert("RGB")
            c.thumbnail((896, 896), Image.Resampling.LANCZOS)
            small_imgs.append(c)
        if not self._vlm_worker_started:
            return self._run_vlm_single(prompt, small_imgs, max_new_tokens)
        fut: Future[str] = Future()
        self._vlm_q.put((prompt, small_imgs, int(max_new_tokens), fut))
        return fut.result()


engine = Pro6000VisionEngine()
app = FastAPI(title="Fast Vision Pro6000 Distiller Server", version="5.2.0")


@app.on_event("startup")
def _startup() -> None:
    engine.load_all()


@app.get("/health")
def health() -> dict[str, Any]:
    return {
        "status": "ok",
        "version": app.version,
        "engine": "fast_vision_pro6000",
        "h3_mode": engine.h3_mode,
        "gpu": torch.cuda.get_device_name(0) if torch.cuda.is_available() else "cpu",
        "vram_used_mib": round(torch.cuda.memory_allocated() / 1024**2, 1) if torch.cuda.is_available() else 0.0,
        "vram_total_mib": round(torch.cuda.get_device_properties(0).total_memory / 1024**2, 1) if torch.cuda.is_available() else 0.0,
        "vlm_enabled": engine.vlm_enabled,
        "vlm_model": "Qwen3-VL-H3-NF4" if engine.vlm_enabled else "",
    }


@app.get("/tasks/status")
def tasks_status() -> dict[str, Any]:
    with engine.stats_lock:
        evs = list(engine.events)
        done_cnt = engine.completed_total
        inflight = engine.inflight
    return {
        "status": "ok",
        "engine": "fast_vision_pro6000",
        "gpu": torch.cuda.get_device_name(0) if torch.cuda.is_available() else "cpu",
        "current_vram_mib": round(torch.cuda.memory_allocated() / 1024**2, 1) if torch.cuda.is_available() else 0.0,
        "total_vram_mib": round(torch.cuda.get_device_properties(0).total_memory / 1024**2, 1) if torch.cuda.is_available() else 0.0,
        "queued_jobs": inflight,
        "completed_jobs": done_cnt,
        "events": evs,
    }


def _infer_mode_and_flags(
    prompt: str,
    mode: str | None,
    gender: str | None,
    shot_scale: str | None,
    is_headless: str | None,
    expect_indoor: str | None,
) -> tuple[str, str, str, bool, bool | None]:
    low_p = (prompt or "").lower()
    m = (mode or "").strip().lower()
    if not m:
        if "placeholder blueprint" in low_p or "rectangular prism" in low_p or "obj_blueprint" in low_p:
            m = "obj_blueprint"
        elif "empty architectural/outdoor background" in low_p or "clean and de-clutter" in low_p or "env_edit" in low_p:
            m = "env_edit"
        else:
            m = "pose_mannequin"

    g = (gender or "").strip().lower()
    if g not in ("male", "female"):
        g = "male" if ("male anatomical" in low_p or "gender: male" in low_p) else "female"

    sc = (shot_scale or "FULL_BODY").strip().upper()
    hl = str(is_headless or "").strip().lower() in ("1", "true", "yes")
    if not hl and ("headless" in low_p or sc in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL")):
        hl = True

    ei: bool | None = None
    if expect_indoor is not None and str(expect_indoor).strip() != "":
        ei = str(expect_indoor).strip().lower() in ("1", "true", "yes")
    return m, g, sc, hl, ei


@app.post("/edit")
async def edit(
    prompt: str = Form(""),
    image: Optional[UploadFile] = File(default=None),
    images: Optional[List[UploadFile]] = File(default=None),
    width: int = Form(1536),
    height: int = Form(2048),
    seed: int = Form(42),
    mode: Optional[str] = Form(default=None),
    gender: Optional[str] = Form(default=None),
    shot_scale: Optional[str] = Form(default=None),
    is_headless: Optional[str] = Form(default=None),
    expect_indoor: Optional[str] = Form(default=None),
    lighting_tag: Optional[str] = Form(default=""),
    stilllife_mode: Optional[str] = Form(default=""),
):
    t0 = time.time()
    uploads: List[UploadFile] = []
    if image is not None:
        uploads.append(image)
    if images:
        uploads.extend([u for u in images if u is not None])
    if not uploads:
        raise HTTPException(status_code=400, detail="At least one reference image is required.")

    raw_bytes = await uploads[0].read()
    if not raw_bytes:
        raise HTTPException(status_code=400, detail="Uploaded image file is empty.")

    with Image.open(io.BytesIO(raw_bytes)) as im_in:
        pil_rgb = im_in.convert("RGB")

    eff_mode, eff_gender, eff_scale, eff_hl, eff_indoor = _infer_mode_and_flags(
        prompt, mode, gender, shot_scale, is_headless, expect_indoor
    )

    with engine.stats_lock:
        engine.inflight += 1
    try:
        if eff_mode == "obj_blueprint":
            out_bytes = await asyncio.to_thread(engine.run_obj_blueprint, pil_rgb, eff_scale, width, height, seed)
        elif eff_mode == "env_edit":
            out_bytes = await asyncio.to_thread(
                engine.run_env_edit, pil_rgb, prompt, eff_indoor, str(lighting_tag or ""), seed, width, height, str(stilllife_mode or "")
            )
        else:
            out_bytes = await asyncio.to_thread(engine.run_pose_mannequin, pil_rgb, prompt, eff_gender, eff_scale, eff_hl, seed, width, height)

        elapsed = time.time() - t0
        with engine.stats_lock:
            engine.completed_total += 1
        engine.record_event(eff_mode, f"gender={eff_gender} scale={eff_scale}", elapsed)
        resp_media = "image/jpeg" if out_bytes[:2] == b"\xff\xd8" else "image/png"
        return Response(
            content=out_bytes,
            media_type=resp_media,
            headers={
                "X-Engine": "fast_vision_pro6000",
                "X-Mode": eff_mode,
                "X-Inference-Time": f"{elapsed:.2f}s",
                "X-Payload-KB": f"{len(out_bytes) / 1024:.1f}",
            },
        )
    except Exception as exc:
        traceback.print_exc()
        raise HTTPException(status_code=500, detail=f"{type(exc).__name__}: {exc}") from exc
    finally:
        with engine.stats_lock:
            engine.inflight = max(0, engine.inflight - 1)


@app.post("/vlm")
async def vlm(
    prompt: str = Form(...),
    image: Optional[UploadFile] = File(default=None),
    images: Optional[List[UploadFile]] = File(default=None),
) -> dict[str, Any]:
    uploads: List[UploadFile] = []
    if image is not None:
        uploads.append(image)
    if images:
        uploads.extend([u for u in images if u is not None])
    pil_imgs: list[Image.Image] = []
    for u in uploads:
        b = await u.read()
        if b:
            with Image.open(io.BytesIO(b)) as im:
                pil_imgs.append(im.convert("RGB"))
    if not pil_imgs:
        raise HTTPException(status_code=400, detail="Missing image.")
    txt = await asyncio.to_thread(engine.run_vlm_chat, prompt, pil_imgs)
    return {"text": txt}


@app.post("/vlm_batch")
async def vlm_batch(
    prompts: Optional[str] = Form(default=None),
    prompt: Optional[str] = Form(default=None),
    images: Optional[List[UploadFile]] = File(default=None),
) -> dict[str, Any]:
    p_text = (prompts or prompt or "").strip()
    if not p_text or not images:
        raise HTTPException(status_code=400, detail="Missing prompt or images.")
    per_image_prompts: list[str] | None = None
    if p_text.startswith("["):
        try:
            parsed = json.loads(p_text)
            if isinstance(parsed, list):
                per_image_prompts = [str(x) for x in parsed]
        except Exception:
            per_image_prompts = None

    parsed_items: list[tuple[int, str, Image.Image]] = []
    texts: list[str] = [""] * len(images)
    for idx, u in enumerate(images):
        b = await u.read()
        if not b:
            continue
        cur_prompt = (
            per_image_prompts[idx]
            if (per_image_prompts is not None and idx < len(per_image_prompts))
            else (per_image_prompts[-1] if per_image_prompts else p_text)
        )
        with Image.open(io.BytesIO(b)) as im:
            parsed_items.append((idx, cur_prompt, im.convert("RGB")))
    if parsed_items:
        results = await asyncio.gather(
            *(asyncio.to_thread(engine.run_vlm_chat, cur_p, [im_rgb]) for _, cur_p, im_rgb in parsed_items)
        )
        for (idx, _, _), txt in zip(parsed_items, results):
            texts[idx] = txt
    return {"texts": texts}
