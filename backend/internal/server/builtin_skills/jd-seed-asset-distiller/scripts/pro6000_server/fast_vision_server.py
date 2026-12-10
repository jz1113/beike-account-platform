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
import contextlib
import copy
import functools
import gc
import hmac
import io
import json
import math
import os
import queue
import re
import tempfile
import threading
import time
import traceback
from collections import deque
from concurrent.futures import Future
from pathlib import Path
from typing import Any, List, Optional

# 自适应根目录：AutoDL 优先 /root/autodl-tmp，Colab / 通用云主机回退 /content（亦可通过 FAST_VISION_ROOT 显式覆盖）
_DEFAULT_ROOT = os.environ.get("FAST_VISION_ROOT", "").strip() or (
    "/root/autodl-tmp" if os.path.isdir("/root/autodl-tmp") else "/content"
)
_IS_AUTODL = _DEFAULT_ROOT == "/root/autodl-tmp" and os.path.isdir("/root/autodl-tmp")

os.environ.setdefault("HF_HOME", f"{_DEFAULT_ROOT}/.cache/hf")
os.environ.setdefault("TORCH_HOME", f"{_DEFAULT_ROOT}/.cache/torch")
os.environ.setdefault("MODELSCOPE_CACHE", f"{_DEFAULT_ROOT}/.cache/modelscope")
os.environ.setdefault("YOLO_CONFIG_DIR", f"{_DEFAULT_ROOT}/.cache/ultralytics")
os.environ.setdefault("PYTORCH_CUDA_ALLOC_CONF", "expandable_segments:True")
if _IS_AUTODL and os.environ.get("FAST_VISION_ONLINE", "").strip() != "1":
    os.environ.setdefault("HF_HUB_OFFLINE", "1")
    os.environ.setdefault("TRANSFORMERS_OFFLINE", "1")
_LOCAL_FILES_ONLY = os.environ.get("HF_HUB_OFFLINE", "0").strip() == "1"

try:
    import cv2  # type: ignore
    cv2.setNumThreads(1)
except ImportError:
    cv2 = None  # type: ignore

import numpy as np

try:
    import torch  # type: ignore
    torch.set_num_threads(min(16, max(4, (os.cpu_count() or 8) // 4)))
except ImportError:
    torch = None  # type: ignore

try:
    import torch_musa  # type: ignore  # noqa: F401
except ImportError:
    pass

try:
    import torch_npu  # type: ignore  # noqa: F401
except ImportError:
    pass


def _detect_accel_backend() -> tuple[str, str, Any]:
    if torch is None:
        return "cpu", "cpu", None
    musa_mod = getattr(torch, "musa", None)
    if musa_mod is not None:
        try:
            if musa_mod.is_available():
                return "musa", "musa", musa_mod
        except Exception:
            pass
    npu_mod = getattr(torch, "npu", None)
    if npu_mod is not None:
        try:
            if npu_mod.is_available():
                return "npu", "npu", npu_mod
        except Exception:
            pass
    try:
        if torch.cuda.is_available():
            return "cuda", "cuda", torch.cuda
    except Exception:
        pass
    return "cpu", "cpu", None


ACCEL_TYPE, ACCEL_DEVICE, ACCEL_MOD = _detect_accel_backend()
if ACCEL_TYPE == "cuda" and torch is not None:
    torch.backends.cuda.matmul.allow_tf32 = True
    torch.backends.cudnn.allow_tf32 = True
    torch.backends.cudnn.benchmark = True

# 屏蔽部分 MUSA/NPU 镜像中 ABI 失配的 flashinfer 残余扩展，避免 diffusers.quantizers.bfl.utils 误触发 ImportError
if ACCEL_TYPE != "cuda":
    try:
        import flashinfer  # type: ignore  # noqa: F401
    except Exception:
        import sys as _sys
        _sys.modules["flashinfer"] = None  # type: ignore


def _accel_available() -> bool:
    return ACCEL_MOD is not None and ACCEL_TYPE != "cpu"


def _accel_device_name() -> str:
    if not _accel_available():
        return "cpu"
    try:
        return str(ACCEL_MOD.get_device_name(0))
    except Exception:
        return ACCEL_TYPE


def _accel_total_vram_gib() -> float:
    if not _accel_available():
        return 0.0
    try:
        return float(ACCEL_MOD.get_device_properties(0).total_memory) / 1024**3
    except Exception:
        return 0.0


def _accel_used_vram_mib() -> float:
    if not _accel_available():
        return 0.0
    try:
        return round(float(ACCEL_MOD.memory_allocated()) / 1024**2, 1)
    except Exception:
        return 0.0


def _accel_total_vram_mib() -> float:
    if not _accel_available():
        return 0.0
    try:
        return round(float(ACCEL_MOD.get_device_properties(0).total_memory) / 1024**2, 1)
    except Exception:
        return 0.0


def _accel_empty_cache() -> None:
    if _accel_available() and hasattr(ACCEL_MOD, "empty_cache"):
        try:
            ACCEL_MOD.empty_cache()
        except Exception:
            pass


def _accel_new_stream() -> Any:
    if _accel_available() and hasattr(ACCEL_MOD, "Stream"):
        try:
            return ACCEL_MOD.Stream()
        except Exception:
            return None
    return None


def _accel_stream_ctx(stream: Any) -> Any:
    if stream is not None and ACCEL_MOD is not None and hasattr(ACCEL_MOD, "stream"):
        return ACCEL_MOD.stream(stream)
    return contextlib.nullcontext()


def _select_qwen_residency_policy(total_vram_gib: float, accel_type: str, env_nf4: str = "") -> tuple[bool, int]:
    """返回 (use_qwen_nf4, default_dit_streams)。非 CUDA 后端不支持 bitsandbytes；>=45GB 启用多流并发与 FP8/BF16 常驻，<45GB（32GB 5090 / 24GB 4090）默认单流防爆显存。"""
    explicit_nf4 = env_nf4.strip() == "1"
    use_nf4 = (accel_type == "cuda") and ((0 < total_vram_gib < 26.5) or explicit_nf4)
    if 0 < total_vram_gib < 45.0:
        return use_nf4, 1
    if explicit_nf4:
        return True, 2
    if 0 < total_vram_gib < 60.0:
        return False, 2
    if total_vram_gib >= 89.0:
        return False, 5
    if 0 < total_vram_gib < 70.0:
        return False, 3
    return False, 4


def _supports_cuda_fp8() -> bool:
    """检查当前环境是否支持 sm_89+（Ada/Hopper/Blackwell）原生 torchao FP8 加速。"""
    if ACCEL_TYPE != "cuda" or torch is None:
        return False
    if os.environ.get("FAST_VISION_FP8", "auto").strip().lower() in ("0", "off", "false"):
        return False
    try:
        cap = torch.cuda.get_device_capability(0)
        if tuple(cap) < (8, 9):
            return False
        import torchao.quantization  # type: ignore  # noqa: F401
        return True
    except Exception:
        return False


def _apply_torchao_fp8(module: Any, label: str, skip_keywords: tuple[str, ...] = ()) -> str:
    """对模块中维度满足 16 倍数对齐的 Linear 层执行 torchao FP8 量化，消除 bnb NF4 非对齐慢速路径。"""
    if module is None or torch is None:
        return "none"
    try:
        from torchao.quantization import (  # type: ignore
            float8_dynamic_activation_float8_weight,
            float8_weight_only,
            quantize_,
        )
    except Exception as exc:
        print(f"[WARN] torchao unavailable for {label} ({exc}), keeping BF16", flush=True)
        return "bf16"

    fp8_mode = os.environ.get("FAST_VISION_FP8_MODE", "weight_only").strip().lower()
    q_cfg = (
        float8_dynamic_activation_float8_weight()
        if fp8_mode == "dynamic"
        else float8_weight_only()
    )

    def _filter_fn(m: Any, fqn: str) -> bool:
        if not isinstance(m, torch.nn.Linear):
            return False
        if (m.in_features % 16 != 0) or (m.out_features % 16 != 0):
            return False
        return not any(k in fqn for k in skip_keywords)

    t_q = time.time()
    quantize_(module, q_cfg, filter_fn=_filter_fn)
    tag = "fp8_dyn" if fp8_mode == "dynamic" else "fp8_wo"
    print(f"[FP8] Quantized {label} ({tag}) in {time.time() - t_q:.2f}s", flush=True)
    return tag

from PIL import Image, ImageDraw, ImageFilter

try:
    from fastapi import FastAPI, File, Form, Header, HTTPException, UploadFile
    from fastapi.responses import Response
except ImportError:
    class HTTPException(Exception):  # type: ignore
        def __init__(self, status_code: int = 500, detail: str = "") -> None:
            super().__init__(detail)
            self.status_code = status_code
            self.detail = detail

    class _DummyFastAPI:  # type: ignore
        def __init__(self, *args: Any, **kwargs: Any) -> None:
            self.version = str(kwargs.get("version", "6.3.0"))

        def on_event(self, *args: Any, **kwargs: Any) -> Any:
            return lambda fn: fn

        def get(self, *args: Any, **kwargs: Any) -> Any:
            return lambda fn: fn

        def post(self, *args: Any, **kwargs: Any) -> Any:
            return lambda fn: fn

    FastAPI = _DummyFastAPI  # type: ignore
    Response = Any  # type: ignore
    UploadFile = Any  # type: ignore

    def File(*args: Any, **kwargs: Any) -> Any:  # type: ignore
        return None

    def Form(*args: Any, **kwargs: Any) -> Any:  # type: ignore
        return None

    def Header(*args: Any, **kwargs: Any) -> Any:  # type: ignore
        return None

try:
    from rapidocr_onnxruntime import RapidOCR
except ImportError:
    RapidOCR = Any  # type: ignore

try:
    import torchvision  # type: ignore
    from torchvision import transforms
    if ACCEL_TYPE != "cuda" and torch is not None:
        try:
            import torchvision.ops as _tv_ops  # type: ignore
            import torchvision.ops.boxes as _tv_boxes  # type: ignore
            import torchvision.ops.deform_conv as _tv_deform  # type: ignore

            _orig_tv_nms = _tv_boxes.nms

            def _accel_safe_nms(boxes: Any, scores: Any, iou_threshold: float) -> Any:
                if hasattr(boxes, "device") and boxes.device.type != "cpu":
                    return _orig_tv_nms(boxes.float().cpu(), scores.float().cpu(), float(iou_threshold)).to(boxes.device)
                return _orig_tv_nms(boxes, scores, iou_threshold)

            _orig_tv_dc2d = _tv_deform.deform_conv2d

            def _accel_safe_deform_conv2d(
                input: Any,
                offset: Any,
                weight: Any,
                bias: Any = None,
                stride: Any = (1, 1),
                padding: Any = (0, 0),
                dilation: Any = (1, 1),
                mask: Any = None,
            ) -> Any:
                if hasattr(input, "device") and input.device.type != "cpu":
                    dev, dt = input.device, input.dtype
                    out = _orig_tv_dc2d(
                        input.float().cpu(),
                        offset.float().cpu(),
                        weight.float().cpu(),
                        bias.float().cpu() if bias is not None else None,
                        stride=stride,
                        padding=padding,
                        dilation=dilation,
                        mask=mask.float().cpu() if mask is not None else None,
                    )
                    return out.to(device=dev, dtype=dt)
                return _orig_tv_dc2d(input, offset, weight, bias=bias, stride=stride, padding=padding, dilation=dilation, mask=mask)

            _tv_boxes.nms = _accel_safe_nms
            _tv_ops.nms = _accel_safe_nms
            _tv_deform.deform_conv2d = _accel_safe_deform_conv2d
            _tv_ops.deform_conv2d = _accel_safe_deform_conv2d
        except Exception:
            pass
except ImportError:
    transforms = None  # type: ignore

try:
    from transformers import (
        AutoModelForImageSegmentation,
        BitsAndBytesConfig,
        Qwen3VLForConditionalGeneration,
    )
except ImportError:
    AutoModelForImageSegmentation = BitsAndBytesConfig = Qwen3VLForConditionalGeneration = None  # type: ignore

try:
    from ultralytics import YOLO
except ImportError:
    YOLO = Any  # type: ignore


class UnrecoverableAssetError(RuntimeError):
    """不可恢复废片异常（映射到 HTTP 406，客户端直接跳过不重试）。"""

WORK_DIR = Path(os.environ.get("FAST_VISION_WORK_DIR", f"{_DEFAULT_ROOT}/fast_distill"))
MODELS_DIR = Path(os.environ.get("FAST_VISION_MODELS_DIR", str(WORK_DIR / "models")))
H3_MODEL_PATH = Path(os.environ.get("MINIMAX_H3_MODEL_PATH", f"{_DEFAULT_ROOT}/models/MiniMax-H3-Image"))
FAST_VISION_MODEL_BACKEND = os.environ.get("FAST_VISION_MODEL_BACKEND", "auto").strip().lower()
_RAW_QWEN_PATH = os.environ.get("QWEN_IMAGE_MODEL_PATH", "").strip()
if _RAW_QWEN_PATH:
    QWEN_IMAGE_MODEL_PATH = Path(_RAW_QWEN_PATH)
elif Path(f"{_DEFAULT_ROOT}/models/Qwen-Image-2.1-Turbo").is_dir():
    QWEN_IMAGE_MODEL_PATH = Path(f"{_DEFAULT_ROOT}/models/Qwen-Image-2.1-Turbo")
elif Path(f"{_DEFAULT_ROOT}/models/Qwen-Image-2.1").is_dir():
    QWEN_IMAGE_MODEL_PATH = Path(f"{_DEFAULT_ROOT}/models/Qwen-Image-2.1")
else:
    QWEN_IMAGE_MODEL_PATH = Path(f"{_DEFAULT_ROOT}/models/Qwen-Image-2.1-Turbo")

def _is_ready_scene_dir(p: Path) -> bool:
    return (p / "model_index.json").is_file() and not any(p.glob("*/*.incomplete")) and not any(p.glob("*/*.aria2"))


FAST_VISION_SCENE_BACKEND = os.environ.get("FAST_VISION_SCENE_BACKEND", "auto").strip().lower()
_RAW_SCENE_PATH = os.environ.get("FLUX2_KLEIN_MODEL_PATH", "").strip()
if _RAW_SCENE_PATH:
    FLUX2_KLEIN_MODEL_PATH = Path(_RAW_SCENE_PATH)
elif _is_ready_scene_dir(Path(f"{_DEFAULT_ROOT}/models/FLUX.2-klein-9B")):
    FLUX2_KLEIN_MODEL_PATH = Path(f"{_DEFAULT_ROOT}/models/FLUX.2-klein-9B")
elif _is_ready_scene_dir(Path(f"{_DEFAULT_ROOT}/models/FLUX.2-klein-4B")):
    FLUX2_KLEIN_MODEL_PATH = Path(f"{_DEFAULT_ROOT}/models/FLUX.2-klein-4B")
else:
    FLUX2_KLEIN_MODEL_PATH = Path(f"{_DEFAULT_ROOT}/models/FLUX.2-klein-9B")

MULTI_ANGLE_LORA_PATH = Path(
    os.environ.get("QWEN21_MULTI_ANGLE_LORA_PATH", f"{_DEFAULT_ROOT}/models/loras/qwen21_multiple_angles_v2.safetensors")
)

FLUX2_ENV_PROMPT_HANDHELD = (
    "Seamlessly refine the inpainted central region of the image so the behind-the-hand background "
    "(wall, fence, sky, floor, or blurred room) matches the exact lighting, blur depth, color, and perspective "
    "of the surrounding photograph. Remove any remaining hand, fingers, product, or smudge; ZERO invented objects, ZERO text, ZERO white borders."
)
FLUX2_ENV_PROMPT_TABLETOP = (
    "Seamlessly restore the clean tabletop or floor surface matching the exact lighting, camera perspective, "
    "and existing table or ground texture of the photograph. Completely remove any foreground product, human hand, "
    "shadows, branded packaging boxes, logos, and text; keep the background realistic with ZERO white borders."
)
FLUX2_ENV_PROMPT_INDOOR = (
    "Seamlessly refine the inpainted indoor room background photograph matching the exact lighting, wall and floor materials, "
    "color temperature, and straight architectural perspective. Completely remove any people, limbs, garments, shoes, bags, "
    "projected shadows, and text watermarks; keep a pure empty indoor photograph with ZERO white borders."
)
FLUX2_ENV_PROMPT_OUTDOOR = (
    "Seamlessly refine the inpainted outdoor architectural or street background photograph matching the exact lighting, "
    "pavement, wall, rail, foliage textures, and straight continuous geometry. Completely remove any people, limbs, garments, "
    "shoes, bags, cast shadows, and text watermarks; keep a pure empty outdoor photograph with ZERO white borders."
)
FLUX2_ENV_RETRY_SUFFIX = (
    " Completely eliminate any remaining foreground person or product silhouette, "
    "ghost shadow, smudge patch, or white border while keeping background geometry straight and continuous."
)

# COCO 80 类需要抹除的人物、随身道具与前景电子/桌面单品（保留 13 bench, 56 chair, 57 couch, 58 potted plant, 60 dining table）
YOLO_REMOVE_CLASS_IDS = {
    0, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40,
    41, 62, 63, 64, 65, 66, 67, 73, 74, 76, 77, 78, 79,
}
# 绝对禁止残留在空镜中的强前景对象（人、包、行李箱、滑板、球拍、电子设备等）
YOLO_STRICT_REMNANT_IDS = {0, 24, 25, 26, 28, 36, 38, 63, 64, 66, 67, 73}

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
    """服务端双侧上下分段逐行水密漫水检测：拦截大腿/小腿外轮廓断裂，兼顾底边裁切构图防误杀。"""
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
    ys_raw, xs_raw = np.where(w2)
    if len(ys_raw) < 50:
        return True, "ok"
    # 底边裁切（如合理 7 分/坐姿贴底裁切）仅封堵底边横截口，不掩盖左右外侧轮廓缺口
    w2_sealed = w2.copy()
    if int(ys_raw.max()) >= sh - 4:
        bot_cols = np.where(w2[-4:, :])[1]
        if len(bot_cols) >= 2:
            w2_sealed[-1, int(bot_cols.min()) : int(bot_cols.max()) + 1] = True
    ext = np.zeros((sh, sw), dtype=bool)
    ext[0, :] = ~w2_sealed[0, :]
    ext[-1, :] = ~w2_sealed[-1, :]
    ext[:, 0] = ~w2_sealed[:, 0]
    ext[:, -1] = ~w2_sealed[:, -1]
    for _ in range(max(sh, sw)):
        nxt = ext.copy()
        nxt[1:, :] |= ext[:-1, :]
        nxt[:-1, :] |= ext[1:, :]
        nxt[:, 1:] |= ext[:, :-1]
        nxt[:, :-1] |= ext[:, 1:]
        nxt &= ~w2_sealed
        if np.array_equal(nxt, ext):
            break
        ext = nxt
    interior = (~w2_sealed) & (~ext)
    y1, y2 = int(ys_raw.min()), int(ys_raw.max())
    bh = y2 - y1
    if bh < int(sh * 0.27):
        return True, "ok"
    mx = int(round((int(xs_raw.min()) + int(xs_raw.max())) * 0.5))
    min_band_wall = max(20, int(sh * 0.05))
    min_active_rows = max(6, int(bh * 0.08))
    for bname, f0, f1 in (("thigh", 0.48, 0.68), ("calf", 0.70, 0.90)):
        ry1, ry2 = y1 + int(bh * f0), y1 + int(bh * f1)
        if ry2 <= ry1 + 2:
            continue
        for side, col_slice in (("L", slice(0, mx)), ("R", slice(mx, sw))):
            wb = w2_sealed[ry1:ry2, col_slice]
            ib = interior[ry1:ry2, col_slice]
            w_sum = int(wb.sum())
            i_sum = int(ib.sum())
            w_rows = wb.sum(axis=1) >= 1
            i_rows = ib.sum(axis=1) >= 2
            active_r = int(w_rows.sum())
            if w_sum < min_band_wall or active_r < min_active_rows:
                continue
            rat = i_sum / max(1, w_sum)
            cov = int((w_rows & i_rows).sum()) / max(1, active_r)
            if rat < 0.35 or cov < 0.52:
                return False, f"broken_limb_{bname}_{side}:rat={rat:.2f},cov={cov:.2f}"
    # 扩展覆盖躯干/上肢外轮廓水密性检测（全宽检查防侧倾误杀，精准拦截亮面肩胸/躯干缺边）
    if bh >= int(sh * 0.30):
        ry1, ry2 = y1 + int(bh * 0.22), y1 + int(bh * 0.45)
        if ry2 > ry1 + 4:
            wb = w2_sealed[ry1:ry2, :]
            ib = interior[ry1:ry2, :]
            w_sum = int(wb.sum())
            i_sum = int(ib.sum())
            w_rows = wb.sum(axis=1) >= 2
            i_rows = ib.sum(axis=1) >= 3
            active_r = int(w_rows.sum())
            if w_sum >= max(24, int(sh * 0.06)) and active_r >= max(8, int(bh * 0.10)):
                rat = i_sum / max(1, w_sum)
                cov = int((w_rows & i_rows).sum()) / max(1, active_r)
                if rat < 0.30 or cov < 0.48:
                    return False, f"broken_torso_upper:rat={rat:.2f},cov={cov:.2f}"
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
    raw_bytes_or_img: bytes | Image.Image,
    expect_indoor: bool | None = None,
    lighting_tag: str = "",
) -> tuple[bool, str]:
    try:
        if isinstance(raw_bytes_or_img, Image.Image):
            cand_im = raw_bytes_or_img
            if _detect_collage(cand_im):
                return False, "env_collage_grid"
            if _compute_sharpness(cand_im) < 12.0:
                return False, "env_blurry_blank"
            rgb = np.asarray(cand_im.convert("RGB").resize((240, 320), Image.Resampling.BILINEAR), dtype=np.float32)
            gray = 0.299 * rgb[:, :, 0] + 0.587 * rgb[:, :, 1] + 0.114 * rgb[:, :, 2]
        else:
            with Image.open(io.BytesIO(raw_bytes_or_img)) as cand_im:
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


def _precheck_unmasked_env_bokeh(
    rgb_768: np.ndarray,
    mask_768: np.ndarray,
    lighting_tag: str = "",
) -> tuple[bool, str]:
    """1ms 预检未遮挡背景区域是否天生纯散景糊底，提前拦截避免无意义 DiT 推理。"""
    unmasked_ratio = float(np.mean(mask_768 <= 127))
    if unmasked_ratio < 0.45:
        return True, "ok"
    gray = np.asarray(
        Image.fromarray(rgb_768, mode="RGB").convert("L").resize((240, 320), Image.Resampling.BILINEAR),
        dtype=np.float32,
    )
    m_small = np.asarray(
        Image.fromarray(mask_768, mode="L").resize((240, 320), Image.Resampling.NEAREST),
        dtype=np.uint8,
    )
    bg = m_small <= 127
    dx_mask = bg[:, 1:] & bg[:, :-1]
    dy_mask = bg[1:, :] & bg[:-1, :]
    n_pairs = int(dx_mask.sum()) + int(dy_mask.sum())
    if n_pairs < 2000:
        return True, "ok"
    mean_dx = float(np.abs(gray[:, 1:] - gray[:, :-1])[dx_mask].mean()) if bool(dx_mask.any()) else 0.0
    mean_dy = float(np.abs(gray[1:, :] - gray[:-1, :])[dy_mask].mean()) if bool(dy_mask.any()) else 0.0
    bg_grad = mean_dx + mean_dy
    if bg_grad < 2.6:
        return False, f"precheck_pure_bokeh_bg(grad={bg_grad:.2f})"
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
_H3_TE_PATCHED = False


def _ensure_h3_te_locked() -> None:
    """按需对 MiniMax-H3-Image TextEncoder 步骤加锁，避免新版 diffusers 无该模块时阻碍 Qwen-Image-2.1 启动。"""
    global _H3_TE_PATCHED
    if _H3_TE_PATCHED:
        return
    try:
        from diffusers.modular_pipelines.minimax_h3_image.encoders import (
            MiniMaxH3ImageEditTextEncoderStep,
            MiniMaxH3ImageTextEncoderStep,
        )
    except ImportError as exc:
        print(f"[WARN] MiniMax-H3 encoder patch skipped: {exc}", flush=True)
        return

    orig_te_call = MiniMaxH3ImageTextEncoderStep.__call__
    orig_edit_te_call = MiniMaxH3ImageEditTextEncoderStep.__call__

    def _locked_te_call(self: Any, components: Any, state: Any) -> Any:
        if _TE_LOCK_BOX:
            with _TE_LOCK_BOX[0]:
                return orig_te_call(self, components, state)
        return orig_te_call(self, components, state)

    def _locked_edit_te_call(self: Any, components: Any, state: Any) -> Any:
        if _TE_LOCK_BOX:
            with _TE_LOCK_BOX[0]:
                return orig_edit_te_call(self, components, state)
        return orig_edit_te_call(self, components, state)

    MiniMaxH3ImageTextEncoderStep.__call__ = _locked_te_call
    MiniMaxH3ImageEditTextEncoderStep.__call__ = _locked_edit_te_call
    _H3_TE_PATCHED = True


class Pro6000VisionEngine:
    def __init__(self) -> None:
        self.te_lock = threading.RLock()
        _TE_LOCK_BOX[:] = [self.te_lock]
        self.backend: str = "minimax_h3"
        init_vram_gib = _accel_total_vram_gib()
        is_sub45_init = 0 < init_vram_gib < 45.0
        self.dit_streams: int = max(1, int(os.environ.get("FAST_VISION_DIT_STREAMS", "1" if is_sub45_init else "2")))
        self.dit_sem = threading.Semaphore(self.dit_streams)
        self.vae_sem = threading.Semaphore(max(1, int(os.environ.get("FAST_VISION_VAE_CONCURRENCY", "1" if is_sub45_init else "2"))))
        self.biref_lock = threading.RLock()
        self.yolo_lock = threading.Lock()
        self.lama_lock = threading.Lock()
        self.gpu_lock = self.dit_sem
        self.ocr_lock = threading.Semaphore(max(1, int(os.environ.get("FAST_VISION_OCR_CONCURRENCY", "2"))))
        self.tls_scheduler: _ThreadLocalScheduler | None = None
        self._vlm_q: queue.Queue[tuple[str, list[Image.Image], int, Future[str]]] = queue.Queue()
        self._vlm_worker_started = False

        self.yolo_seg: YOLO | None = None
        self.yolo_pose: YOLO | None = None
        self.yolo_device: Any = torch.device(ACCEL_DEVICE, 0) if (torch is not None and _accel_available()) else "cpu"
        self.biref: Any = None
        self.biref_device: str = ACCEL_DEVICE
        self.biref_dtype: Any = torch.float16 if torch is not None else None
        self.ocr: RapidOCR | None = None
        self.lama: Any = None
        self.lama_device: str = ACCEL_DEVICE
        self.h3_pipe: Any = None
        self.h3_mode: str = "bf16"
        self.qwen_steps: int = 6
        self.qwen_pose_steps: int = 6
        self.qwen_retry_steps: int = 8
        self.vlm_enabled: bool = False

        self.scene_backend: str = ""
        self.scene_pipe: Any = None
        self.scene_tls_scheduler: _ThreadLocalScheduler | None = None
        self.flux2_steps: int = int(os.environ.get("FLUX2_KLEIN_STEPS", "6"))
        self.flux2_retry_steps: int = int(os.environ.get("FLUX2_KLEIN_RETRY_STEPS", "6"))
        self.scene_dit_streams: int = max(1, int(os.environ.get("FAST_VISION_SCENE_STREAMS", "1" if is_sub45_init else "3")))
        self.scene_dit_sem = threading.Semaphore(self.scene_dit_streams)
        self.scene_te_lock = threading.RLock()
        self.scene_prompt_cache: dict[str, Any] = {}
        self.scene_co_resident: bool = False
        self._phase_cond = threading.Condition(threading.Lock())
        self._active_gpu_phase: str = "pose"
        self._active_phase_readers: int = 0
        self._phase_switching: bool = False
        self._low_vram_call_seq: int = 0

        self.biref_res: int = max(512, int(os.environ.get("FAST_VISION_BIREF_RES", "768" if (ACCEL_TYPE != "cuda" or _accel_total_vram_gib() < 45.0) else "1024")))
        self.biref_tf = (
            transforms.Compose([
                transforms.Resize((self.biref_res, self.biref_res)),
                transforms.ToTensor(),
                transforms.Normalize([0.485, 0.456, 0.406], [0.229, 0.224, 0.225]),
            ])
            if transforms is not None
            else None
        )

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
        total_vram_gib = _accel_total_vram_gib()
        if ACCEL_TYPE == "cuda" and torch is not None:
            torch.backends.cuda.matmul.allow_tf32 = True
            torch.backends.cudnn.allow_tf32 = True
        if _accel_available() and "FAST_VISION_VAE_CONCURRENCY" not in os.environ:
            if total_vram_gib >= 45.0:
                self.vae_sem = threading.Semaphore(4)
            elif 0 < total_vram_gib < 45.0:
                self.vae_sem = threading.Semaphore(1)
        print(f"[INIT] Accelerator={ACCEL_TYPE} ({_accel_device_name()}, vram={total_vram_gib:.1f}GiB)", flush=True)

        print("[INIT] Loading YOLO11x-seg & YOLO11x-pose...", flush=True)
        self.yolo_seg = YOLO(str(MODELS_DIR / "yolo11" / "yolo11x-seg.pt"))
        self.yolo_pose = YOLO(str(MODELS_DIR / "yolo11" / "yolo11x-pose.pt"))
        probe_yolo_dev: Any = torch.device(ACCEL_DEVICE, 0) if (torch is not None and _accel_available()) else "cpu"
        try:
            _probe_img = np.zeros((320, 320, 3), dtype=np.uint8)
            _ = self.yolo_seg.predict(_probe_img, imgsz=320, device=probe_yolo_dev, verbose=False)
            _ = self.yolo_pose.predict(_probe_img, imgsz=320, device=probe_yolo_dev, verbose=False)
            self.yolo_device = probe_yolo_dev
        except Exception as yolo_exc:
            print(f"[WARN] YOLO on {probe_yolo_dev} unavailable ({yolo_exc}), falling back to CPU...", flush=True)
            self.yolo_device = "cpu"
        print(f"[INIT] YOLO device={self.yolo_device}", flush=True)

        print("[INIT] Loading BiRefNet...", flush=True)
        biref_base = AutoModelForImageSegmentation.from_pretrained(
            str(MODELS_DIR / "BiRefNet"), trust_remote_code=True, local_files_only=_LOCAL_FILES_ONLY
        )
        biref_ready = False
        biref_dev_env = os.environ.get("FAST_VISION_BIREF_DEVICE", "").strip().lower()
        force_biref_cpu = (biref_dev_env == "cpu") if biref_dev_env else (0 < total_vram_gib < 36.0)
        biref_cands = (
            (("cpu", torch.float32),)
            if force_biref_cpu
            else (
                (ACCEL_DEVICE, torch.float16),
                (ACCEL_DEVICE, torch.bfloat16),
                (ACCEL_DEVICE, torch.float32),
                ("cpu", torch.float32),
            )
        )
        for try_dev, try_dt in biref_cands:
            if try_dev != "cpu" and not _accel_available():
                continue
            try:
                cand = biref_base.to(try_dev, dtype=try_dt).eval()
                with torch.inference_mode():
                    _ = cand(torch.zeros(1, 3, 512, 512, device=try_dev, dtype=try_dt))[-1]
                self.biref = cand
                self.biref_device = try_dev
                self.biref_dtype = try_dt
                biref_ready = True
                break
            except Exception as br_exc:
                print(f"[WARN] BiRefNet on {try_dev}/{try_dt} failed ({br_exc})", flush=True)
        if not biref_ready:
            raise RuntimeError("BiRefNet failed on all candidate devices/dtypes")
        print(f"[INIT] BiRefNet device={self.biref_device}, dtype={self.biref_dtype}", flush=True)

        print("[INIT] Loading RapidOCR...", flush=True)
        self.ocr = RapidOCR()

        print("[INIT] Loading LaMa (big-lama.pt)...", flush=True)
        lama_ready = False
        for try_dev in ([ACCEL_DEVICE, "cpu"] if _accel_available() else ["cpu"]):
            try:
                cand_lama = torch.jit.load(str(MODELS_DIR / "big-lama.pt"), map_location=try_dev)
                cand_lama.eval()
                with torch.inference_mode():
                    _ = cand_lama(
                        torch.zeros(1, 3, 256, 256, device=try_dev),
                        torch.zeros(1, 1, 256, 256, device=try_dev),
                    )
                self.lama = cand_lama
                self.lama_device = try_dev
                lama_ready = True
                break
            except Exception as lama_exc:
                print(f"[WARN] LaMa on {try_dev} failed ({lama_exc}), trying fallback...", flush=True)
        if not lama_ready:
            raise RuntimeError("LaMa failed to load on accelerator and CPU")
        print(f"[INIT] LaMa device={self.lama_device}", flush=True)

        use_qwen21 = (
            FAST_VISION_MODEL_BACKEND == "qwen_image_21"
            or (FAST_VISION_MODEL_BACKEND == "auto" and QWEN_IMAGE_MODEL_PATH.is_dir())
        )
        if use_qwen21:
            try:
                from diffusers import QwenImage21Pipeline
            except ImportError as exc:
                if FAST_VISION_MODEL_BACKEND == "qwen_image_21":
                    raise RuntimeError(
                        "当前 diffusers 未包含 QwenImage21Pipeline，请先运行 setup_qwen_image21_pro6000.sh 升级 diffusers/transformers"
                    ) from exc
                print(f"[WARN] QwenImage21Pipeline unavailable ({exc}), falling back to MiniMax-H3-Image...", flush=True)
                use_qwen21 = False

        if use_qwen21:
            if not QWEN_IMAGE_MODEL_PATH.is_dir():
                raise FileNotFoundError(f"未找到 Qwen-Image-2.1 权重目录: {QWEN_IMAGE_MODEL_PATH}")
            is_turbo = "turbo" in QWEN_IMAGE_MODEL_PATH.name.lower()
            self.backend = "qwen_image_21"
            self.qwen_steps = int(os.environ.get("QWEN_IMAGE_STEPS", "6" if is_turbo else "28"))
            self.qwen_pose_steps = int(os.environ.get("QWEN_IMAGE_POSE_STEPS", "6" if is_turbo else "24"))
            self.qwen_retry_steps = int(os.environ.get("QWEN_IMAGE_RETRY_STEPS", "8" if is_turbo else "28"))
            use_qwen_nf4, default_streams = _select_qwen_residency_policy(
                total_vram_gib,
                ACCEL_TYPE,
                os.environ.get("FAST_VISION_QWEN_NF4", ""),
            )
            use_cuda_fp8 = (not use_qwen_nf4) and (0 < total_vram_gib < 48.0) and _supports_cuda_fp8()
            if (not use_qwen_nf4) and (not use_cuda_fp8) and (ACCEL_TYPE == "cuda") and (0 < total_vram_gib < 45.0):
                # 无 torchao 时 32GB 卡回退至 NF4 防止 BF16 OOM
                use_qwen_nf4 = True
            is_low_vram_24g = 0 < total_vram_gib < 26.5
            if "FAST_VISION_DIT_STREAMS" not in os.environ:
                self.dit_streams = default_streams
                self.dit_sem = threading.Semaphore(self.dit_streams)
                self.gpu_lock = self.dit_sem

            mode_tag = "FP8-WO" if use_cuda_fp8 else ("NF4-TE+BF16" if use_qwen_nf4 else "BF16")
            print(
                f"[INIT] Loading Qwen-Image-2.1 ({QWEN_IMAGE_MODEL_PATH.name}, {ACCEL_TYPE}/{mode_tag}, steps={self.qwen_steps}/pose={self.qwen_pose_steps}, streams={self.dit_streams}, vram={total_vram_gib:.1f}GiB)...",
                flush=True,
            )
            te_q_mode = "bf16"
            tr_q_mode = "bf16"
            if use_cuda_fp8:
                text_encoder = Qwen3VLForConditionalGeneration.from_pretrained(
                    str(QWEN_IMAGE_MODEL_PATH),
                    subfolder="text_encoder",
                    torch_dtype=torch.bfloat16,
                    low_cpu_mem_usage=True,
                    local_files_only=_LOCAL_FILES_ONLY,
                ).eval()
                te_q_mode = _apply_torchao_fp8(text_encoder, "qwen3_vl_te", ("visual", "lm_head"))
                text_encoder.to(ACCEL_DEVICE)
                pipe = QwenImage21Pipeline.from_pretrained(
                    str(QWEN_IMAGE_MODEL_PATH),
                    text_encoder=text_encoder,
                    torch_dtype=torch.bfloat16,
                    low_cpu_mem_usage=True,
                    local_files_only=_LOCAL_FILES_ONLY,
                )
                if getattr(pipe, "transformer", None) is not None:
                    tr_q_mode = _apply_torchao_fp8(
                        pipe.transformer,
                        "qwen21_transformer",
                        ("proj_out", "norm_out", "time_text_embed", "img_in", "txt_in"),
                    )
                    pipe.transformer.to(ACCEL_DEVICE)
                if getattr(pipe, "vae", None) is not None:
                    pipe.vae.to(ACCEL_DEVICE)
            elif use_qwen_nf4:
                te_q = BitsAndBytesConfig(
                    load_in_4bit=True,
                    bnb_4bit_quant_type="nf4",
                    bnb_4bit_compute_dtype=torch.bfloat16,
                    bnb_4bit_use_double_quant=True,
                    llm_int8_skip_modules=["visual", "lm_head"],
                )
                text_encoder = Qwen3VLForConditionalGeneration.from_pretrained(
                    str(QWEN_IMAGE_MODEL_PATH),
                    subfolder="text_encoder",
                    quantization_config=te_q,
                    torch_dtype=torch.bfloat16,
                    device_map={"": 0},
                    local_files_only=_LOCAL_FILES_ONLY,
                ).eval()
                pipe = QwenImage21Pipeline.from_pretrained(
                    str(QWEN_IMAGE_MODEL_PATH),
                    text_encoder=text_encoder,
                    torch_dtype=torch.bfloat16,
                    local_files_only=_LOCAL_FILES_ONLY,
                )
                try:
                    for comp_name in ("transformer", "vae"):
                        comp = getattr(pipe, comp_name, None)
                        if comp is not None and hasattr(comp, "to"):
                            comp.to(ACCEL_DEVICE)
                except Exception as oom_exc:
                    if "out of memory" not in str(oom_exc).lower():
                        raise
                    print(f"[WARN] Low-VRAM NF4 resident OOM ({oom_exc}), enabling model_cpu_offload fallback...", flush=True)
                    _accel_empty_cache()
                    pipe.enable_model_cpu_offload()
            else:
                pipe = QwenImage21Pipeline.from_pretrained(
                    str(QWEN_IMAGE_MODEL_PATH),
                    torch_dtype=torch.bfloat16,
                    local_files_only=_LOCAL_FILES_ONLY,
                ).to(ACCEL_DEVICE)
            if getattr(pipe, "vae", None) is not None:
                raw_vae_tiling = os.environ.get("FAST_VISION_VAE_TILING", "").strip()
                use_vae_tiling = (
                    raw_vae_tiling == "1"
                    or (raw_vae_tiling != "0" and (0 < total_vram_gib < 45.0))
                )
                if use_vae_tiling and hasattr(pipe.vae, "enable_tiling"):
                    pipe.vae.enable_tiling()
                elif hasattr(pipe.vae, "disable_tiling"):
                    pipe.vae.disable_tiling()
                if is_low_vram_24g and hasattr(pipe.vae, "enable_slicing"):
                    pipe.vae.enable_slicing()
                qwen_vae_lock = threading.RLock()
                orig_vae_encode = pipe.vae.encode
                orig_vae_decode = pipe.vae.decode

                @functools.wraps(orig_vae_encode)
                def _locked_vae_encode(*args: Any, **kwargs: Any) -> Any:
                    with qwen_vae_lock:
                        try:
                            return orig_vae_encode(*args, **kwargs)
                        except RuntimeError as v_exc:
                            if "out of memory" in str(v_exc).lower() and hasattr(pipe.vae, "enable_tiling"):
                                _accel_empty_cache()
                                pipe.vae.enable_tiling()
                                return orig_vae_encode(*args, **kwargs)
                            raise

                @functools.wraps(orig_vae_decode)
                def _locked_vae_decode(*args: Any, **kwargs: Any) -> Any:
                    with qwen_vae_lock:
                        try:
                            return orig_vae_decode(*args, **kwargs)
                        except RuntimeError as v_exc:
                            if "out of memory" in str(v_exc).lower() and hasattr(pipe.vae, "enable_tiling"):
                                _accel_empty_cache()
                                pipe.vae.enable_tiling()
                                return orig_vae_decode(*args, **kwargs)
                            raise

                pipe.vae.encode = _locked_vae_encode
                pipe.vae.decode = _locked_vae_decode
            if os.environ.get("FAST_VISION_COMPILE", "").strip() == "1" and getattr(pipe, "transformer", None) is not None:
                try:
                    pipe.transformer = torch.compile(pipe.transformer, mode="reduce-overhead", dynamic=True)
                    print("[INIT] Enabled torch.compile on Qwen-Image-2.1 transformer.", flush=True)
                except Exception as comp_exc:
                    print(f"[WARN] torch.compile skipped: {comp_exc}", flush=True)
            if getattr(pipe, "text_encoder", None) is not None:
                orig_te_forward = pipe.text_encoder.forward
                te_lock = self.te_lock

                @functools.wraps(orig_te_forward)
                def _locked_te_forward(*args: Any, **kwargs: Any) -> Any:
                    with te_lock:
                        return orig_te_forward(*args, **kwargs)

                pipe.text_encoder.forward = _locked_te_forward
            if use_cuda_fp8 and (te_q_mode != "bf16" or tr_q_mode != "bf16"):
                self.h3_mode = "qwen21_turbo_fp8" if is_turbo else "qwen21_base_fp8"
            elif use_qwen_nf4:
                self.h3_mode = "qwen21_turbo_nf4" if is_turbo else "qwen21_base_nf4"
            else:
                self.h3_mode = "qwen21_turbo_bf16" if is_turbo else "qwen21_base_bf16"
        else:
            _ensure_h3_te_locked()
            from diffusers import MiniMaxH3ImageTransformer2DModel, ModularPipeline

            self.backend = "minimax_h3"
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
                pipe.vae.to(ACCEL_DEVICE)
                pipe.transformer.to(ACCEL_DEVICE)
                self.h3_mode = "te_nf4_tr_bf16"
            except Exception as exc:
                if "out of memory" not in str(exc).lower():
                    raise
                print(f"[WARN] BF16 transformer OOM ({exc}), falling back to NF4 transformer...", flush=True)
                if hasattr(pipe, "transformer"):
                    del pipe.transformer
                gc.collect()
                _accel_empty_cache()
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
                pipe.vae.to(ACCEL_DEVICE)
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

        # 可选加载专职场景擦除高速模型 FLUX.2-klein-9B / 4B（原生 4 步，TextEncoder 预编码后常驻 CPU 零占显存）
        # <48GB 卡（如 32GB RTX 5090 6/8 卡机）在 auto 模式下默认复用已常驻的 Qwen-Image-2.1-Turbo 跑空镜：
        # 既大幅提升大面积遮挡的建筑透视与材质修复质量，又彻底免除 phase-swap 与 8 卡 64~80GB 宿主机内存占用；
        # >=48GB 卡自动用 FLUX.2-klein-9B，或可通过 FAST_VISION_SCENE_BACKEND=flux2_klein_4b/9b 显式指定。
        _flux2_is_9b_dir = "9b" in FLUX2_KLEIN_MODEL_PATH.name.lower()
        _auto_prefer_qwen_scene = (
            self.backend == "qwen_image_21"
            and (0 < total_vram_gib < 48.0)
            and (not _flux2_is_9b_dir)
        )
        want_flux2_scene = (
            FAST_VISION_SCENE_BACKEND in ("flux2_klein", "flux2_klein_4b", "flux2_klein_9b")
            or (
                FAST_VISION_SCENE_BACKEND == "auto"
                and (not _auto_prefer_qwen_scene)
                and (FLUX2_KLEIN_MODEL_PATH / "model_index.json").is_file()
            )
        )
        if want_flux2_scene:
            if not (FLUX2_KLEIN_MODEL_PATH / "model_index.json").is_file():
                raise FileNotFoundError(f"未找到 FLUX.2-klein 权重目录: {FLUX2_KLEIN_MODEL_PATH}")
            import gc
            from diffusers import Flux2KleinPipeline

            is_flux2_9b = "9b" in FLUX2_KLEIN_MODEL_PATH.name.lower()
            scene_tag_name = "FLUX.2-klein-9B" if is_flux2_9b else "FLUX.2-klein-4B"
            print(f"[INIT] Loading {scene_tag_name} scene engine from {FLUX2_KLEIN_MODEL_PATH} ...", flush=True)

            # 在初始化期把 8 条固定空镜指令预编码并持久化到磁盘；已命中缓存时直接免加载 15.3G TE 权重，加速 4/8 卡并机启动
            base_presets = (
                FLUX2_ENV_PROMPT_HANDHELD,
                FLUX2_ENV_PROMPT_TABLETOP,
                FLUX2_ENV_PROMPT_INDOOR,
                FLUX2_ENV_PROMPT_OUTDOOR,
            )
            preset_prompts = base_presets + tuple(f"{p}{FLUX2_ENV_RETRY_SUFFIX}" for p in base_presets)
            embed_cache_file = FLUX2_KLEIN_MODEL_PATH / ".preset_prompt_embeds_v2.pt"
            loaded_from_disk = False
            if embed_cache_file.is_file():
                try:
                    disk_cache = torch.load(str(embed_cache_file), map_location="cpu", weights_only=True)
                    if isinstance(disk_cache, dict) and all(
                        pt in disk_cache and isinstance(disk_cache[pt], torch.Tensor)
                        for pt in preset_prompts
                    ):
                        for pt in preset_prompts:
                            self.scene_prompt_cache[pt] = disk_cache[pt].detach().to("cpu", dtype=torch.bfloat16)
                        loaded_from_disk = True
                except Exception as cache_exc:
                    print(f"[WARN] Failed loading FLUX2 prompt cache ({cache_exc}), recomputing...", flush=True)

            spipe = None
            keep_scene_te = os.environ.get("FAST_VISION_KEEP_SCENE_TE", "0").strip() == "1"
            if loaded_from_disk and (not keep_scene_te):
                try:
                    spipe = Flux2KleinPipeline.from_pretrained(
                        str(FLUX2_KLEIN_MODEL_PATH),
                        text_encoder=None,
                        torch_dtype=torch.bfloat16,
                        local_files_only=_LOCAL_FILES_ONLY,
                    )
                except Exception:
                    spipe = None
            if spipe is None:
                spipe = Flux2KleinPipeline.from_pretrained(
                    str(FLUX2_KLEIN_MODEL_PATH),
                    torch_dtype=torch.bfloat16,
                    local_files_only=_LOCAL_FILES_ONLY,
                )
            if hasattr(spipe, "set_progress_bar_config"):
                spipe.set_progress_bar_config(disable=True)

            if not loaded_from_disk and getattr(spipe, "text_encoder", None) is not None:
                with torch.inference_mode():
                    spipe.text_encoder.eval()
                    spipe.text_encoder.to("cpu")
                    for pt in preset_prompts:
                        p_emb = spipe._get_qwen3_prompt_embeds(
                            text_encoder=spipe.text_encoder,
                            tokenizer=spipe.tokenizer,
                            prompt=[pt],
                            device="cpu",
                            max_sequence_length=512,
                            hidden_states_layers=(9, 18, 27),
                        )
                        self.scene_prompt_cache[pt] = p_emb.detach().to("cpu", dtype=torch.bfloat16)
                try:
                    tmp_cache = FLUX2_KLEIN_MODEL_PATH / f".preset_prompt_embeds_v2.pt.tmp.{os.getpid()}"
                    torch.save(dict(self.scene_prompt_cache), str(tmp_cache))
                    os.replace(str(tmp_cache), str(embed_cache_file))
                except OSError:
                    pass

            if (not keep_scene_te) and getattr(spipe, "text_encoder", None) is not None:
                spipe.text_encoder = None
                gc.collect()

            if getattr(spipe, "vae", None) is not None:
                raw_scene_vae_tiling = os.environ.get("FAST_VISION_VAE_TILING", "").strip()
                use_scene_vae_tiling = (
                    raw_scene_vae_tiling == "1"
                    or (raw_scene_vae_tiling != "0" and (0 < total_vram_gib < 45.0))
                )
                if use_scene_vae_tiling and hasattr(spipe.vae, "enable_tiling"):
                    spipe.vae.enable_tiling()
                elif hasattr(spipe.vae, "disable_tiling"):
                    spipe.vae.disable_tiling()
                scene_vae_lock = threading.RLock()
                orig_svae_enc = spipe.vae.encode
                orig_svae_dec = spipe.vae.decode

                @functools.wraps(orig_svae_enc)
                def _locked_svae_enc(*args: Any, **kwargs: Any) -> Any:
                    with scene_vae_lock:
                        try:
                            return orig_svae_enc(*args, **kwargs)
                        except RuntimeError as v_exc:
                            if "out of memory" in str(v_exc).lower() and hasattr(spipe.vae, "enable_tiling"):
                                _accel_empty_cache()
                                spipe.vae.enable_tiling()
                                return orig_svae_enc(*args, **kwargs)
                            raise

                @functools.wraps(orig_svae_dec)
                def _locked_svae_dec(*args: Any, **kwargs: Any) -> Any:
                    with scene_vae_lock:
                        try:
                            return orig_svae_dec(*args, **kwargs)
                        except RuntimeError as v_exc:
                            if "out of memory" in str(v_exc).lower() and hasattr(spipe.vae, "enable_tiling"):
                                _accel_empty_cache()
                                spipe.vae.enable_tiling()
                                return orig_svae_dec(*args, **kwargs)
                            raise

                spipe.vae.encode = _locked_svae_enc
                spipe.vae.decode = _locked_svae_dec

            scene_tr_fp8 = False
            if (0 < total_vram_gib < 48.0) and _supports_cuda_fp8() and getattr(spipe, "transformer", None) is not None:
                sc_q_tag = _apply_torchao_fp8(
                    spipe.transformer,
                    scene_tag_name,
                    ("proj_out", "norm_out", "time_text_embed", "x_embedder", "context_embedder"),
                )
                scene_tr_fp8 = sc_q_tag != "bf16"

            self.scene_tls_scheduler = _ThreadLocalScheduler(spipe.scheduler)
            spipe.scheduler = self.scene_tls_scheduler
            co_res_min_vram = 72.0 if is_flux2_9b else 62.0
            used_gib_now = _accel_used_vram_mib() / 1024.0
            est_scene_gib = (4.3 if scene_tr_fp8 else 8.3) if (not is_flux2_9b) else (8.8 if scene_tr_fp8 else 17.2)
            headroom_gib = total_vram_gib - used_gib_now - est_scene_gib
            can_fit_co_res = headroom_gib >= 3.2
            raw_phase_swap = os.environ.get("FAST_VISION_SCENE_PHASE_SWAP", "").strip()
            if raw_phase_swap == "1":
                phase_swap_enabled = True
            elif raw_phase_swap == "0":
                phase_swap_enabled = False
            else:
                phase_swap_enabled = (0 < total_vram_gib < 45.0)
            want_co_resident = (
                _accel_available()
                and (not phase_swap_enabled)
                and (total_vram_gib >= co_res_min_vram or can_fit_co_res)
            )
            self.scene_co_resident = False
            if want_co_resident:
                try:
                    spipe.transformer.to(ACCEL_DEVICE)
                    if getattr(spipe, "vae", None) is not None:
                        spipe.vae.to(ACCEL_DEVICE, dtype=torch.bfloat16)
                    self.scene_co_resident = True
                except RuntimeError as co_exc:
                    if "out of memory" not in str(co_exc).lower():
                        raise
                    print(f"[WARN] {scene_tag_name} co-resident OOM ({co_exc}), falling back to phase swap...", flush=True)
                    spipe.transformer.to("cpu")
                    if getattr(spipe, "vae", None) is not None:
                        spipe.vae.to("cpu")
                    gc.collect()
                    _accel_empty_cache()
                    self.scene_co_resident = False
            if "FAST_VISION_SCENE_STREAMS" not in os.environ:
                if 0 < total_vram_gib < 45.0:
                    self.scene_dit_streams = 1
                elif is_flux2_9b:
                    self.scene_dit_streams = 3 if total_vram_gib < 72.0 else 4
                else:
                    self.scene_dit_streams = 4
                self.scene_dit_sem = threading.Semaphore(self.scene_dit_streams)
            self.scene_pipe = spipe
            self.scene_backend = "flux2_klein_9b" if is_flux2_9b else "flux2_klein_4b"
            print(
                f"[INIT] {scene_tag_name} ready (co_resident={self.scene_co_resident}, fp8={scene_tr_fp8}, scene_streams={self.scene_dit_streams}, cached_prompts={len(self.scene_prompt_cache)}).",
                flush=True,
            )

        # Warmup BiRefNet + LaMa
        with torch.inference_mode():
            _ = self.biref(torch.zeros(1, 3, self.biref_res, self.biref_res, device=self.biref_device, dtype=self.biref_dtype))[-1]
            _ = self.lama(
                torch.zeros(1, 3, 1024, 768, device=self.lama_device),
                torch.zeros(1, 1, 1024, 768, device=self.lama_device),
            )

        vram_gib = _accel_used_vram_mib() / 1024.0
        print(f"[READY] Resident engine ({ACCEL_TYPE}/{self.h3_mode}, scene={self.scene_backend or self.backend}) ready in {time.time() - t0:.1f}s! VRAM={vram_gib:.2f} GiB, vlm={self.vlm_enabled}", flush=True)

    def _run_birefnet(self, pil_rgb: Image.Image, target_wh: tuple[int, int]) -> np.ndarray:
        low_vram = 0 < _accel_total_vram_gib() < 26.5
        with self.biref_lock:
            use_gpu_locks = low_vram and (self.biref_device != "cpu")
            sem_pose = self.dit_sem if use_gpu_locks else contextlib.nullcontext()
            sem_scene = self.scene_dit_sem if use_gpu_locks else contextlib.nullcontext()
            if self.biref_device == "cpu":
                try:
                    torch.set_num_threads(min(6, max(1, int(os.environ.get("OMP_NUM_THREADS") or 6))))
                except Exception:
                    pass
            try:
                with sem_pose, sem_scene, torch.inference_mode():
                    inp = self.biref_tf(pil_rgb).unsqueeze(0).to(self.biref_device, dtype=self.biref_dtype)
                    preds = self.biref(inp)[-1].sigmoid().float().cpu()[0, 0].numpy()
                    del inp
            except RuntimeError as exc:
                if "out of memory" not in str(exc).lower() or self.biref_device == "cpu":
                    raise
                print(f"[WARN] BiRefNet CUDA OOM ({exc}), falling back permanently to CPU...", flush=True)
                gc.collect()
                _accel_empty_cache()
                self.biref = self.biref.to("cpu", dtype=torch.float32).eval()
                self.biref_device = "cpu"
                self.biref_dtype = torch.float32
                try:
                    torch.set_num_threads(min(6, max(1, int(os.environ.get("OMP_NUM_THREADS") or 6))))
                except Exception:
                    pass
                gc.collect()
                _accel_empty_cache()
                with torch.inference_mode():
                    inp = self.biref_tf(pil_rgb).unsqueeze(0).to("cpu", dtype=torch.float32)
                    preds = self.biref(inp)[-1].sigmoid().float().cpu()[0, 0].numpy()
                    del inp
        return cv2.resize(preds, target_wh, interpolation=cv2.INTER_LINEAR)

    def _adapt_edit_prompt(self, prompt: str) -> str:
        """适配不同底模的参考图引用语法（Qwen-Image-2.1 使用 image 1；MiniMax-H3 使用 <Picture 1>）。"""
        txt = str(prompt or "")
        if self.backend == "qwen_image_21":
            txt = re.sub(r"<Picture\s+(\d+)>", r"image \1", txt, flags=re.IGNORECASE)
        return txt

    @staticmethod
    def _flatten_rgba_white(img: Image.Image) -> Image.Image:
        """若 64 通道 RGBA VAE 返回透明底图像，先铺纯白 #FFFFFF 再转 RGB，防止透明区域变黑。"""
        if img.mode == "RGBA":
            bg = Image.new("RGBA", img.size, (255, 255, 255, 255))
            return Image.alpha_composite(bg, img).convert("RGB")
        if img.mode != "RGB":
            return img.convert("RGB")
        return img

    @contextlib.contextmanager
    def _gpu_phase_guard(self, target_phase: str) -> Any:
        """在 32~48GB 卡上，仅当阶段切换（pose <-> scene）时整块迁移 DiT/VAE 驻留，同阶段内全并发零搬移。"""
        if self.scene_pipe is None or self.scene_co_resident or not _accel_available():
            yield
            return
        with self._phase_cond:
            while self._phase_switching or (self._active_gpu_phase != target_phase and self._active_phase_readers > 0):
                self._phase_cond.wait()
            if self._active_gpu_phase != target_phase:
                self._phase_switching = True
                try:
                    is_low_vram_9b = (0 < _accel_total_vram_gib() < 29.0) and ("9b" in (self.scene_backend or ""))
                    if target_phase == "scene":
                        if getattr(self.h3_pipe, "transformer", None) is not None:
                            self.h3_pipe.transformer.to("cpu")
                        if getattr(self.h3_pipe, "vae", None) is not None:
                            self.h3_pipe.vae.to("cpu")
                        if is_low_vram_9b and getattr(self.h3_pipe, "text_encoder", None) is not None:
                            self.h3_pipe.text_encoder.to("cpu")
                        gc.collect()
                        _accel_empty_cache()
                        self.scene_pipe.transformer.to(ACCEL_DEVICE, dtype=torch.bfloat16)
                        if getattr(self.scene_pipe, "vae", None) is not None:
                            self.scene_pipe.vae.to(ACCEL_DEVICE, dtype=torch.bfloat16)
                    else:
                        if getattr(self.scene_pipe, "transformer", None) is not None:
                            self.scene_pipe.transformer.to("cpu")
                        if getattr(self.scene_pipe, "vae", None) is not None:
                            self.scene_pipe.vae.to("cpu")
                        gc.collect()
                        _accel_empty_cache()
                        if is_low_vram_9b and getattr(self.h3_pipe, "text_encoder", None) is not None:
                            self.h3_pipe.text_encoder.to(ACCEL_DEVICE)
                        if getattr(self.h3_pipe, "vae", None) is not None:
                            self.h3_pipe.vae.to(ACCEL_DEVICE)
                        if getattr(self.h3_pipe, "transformer", None) is not None:
                            self.h3_pipe.transformer.to(ACCEL_DEVICE, dtype=torch.bfloat16)
                    self._active_gpu_phase = target_phase
                finally:
                    self._phase_switching = False
                    self._phase_cond.notify_all()
            self._active_phase_readers += 1
        try:
            yield
        finally:
            with self._phase_cond:
                self._active_phase_readers = max(0, self._active_phase_readers - 1)
                self._phase_cond.notify_all()

    def _get_flux2_prompt_embeds(self, prompt_txt: str) -> Any:
        assert self.scene_pipe is not None
        cached = self.scene_prompt_cache.get(prompt_txt)
        if cached is not None:
            return cached.to(ACCEL_DEVICE if _accel_available() else "cpu", dtype=torch.bfloat16)
        with self.scene_te_lock, torch.inference_mode():
            cached = self.scene_prompt_cache.get(prompt_txt)
            if cached is None:
                if getattr(self.scene_pipe, "text_encoder", None) is None:
                    fallback_key = FLUX2_ENV_PROMPT_OUTDOOR if FLUX2_ENV_PROMPT_OUTDOOR in self.scene_prompt_cache else next(iter(self.scene_prompt_cache))
                    cached = self.scene_prompt_cache[fallback_key]
                else:
                    p_emb = self.scene_pipe._get_qwen3_prompt_embeds(
                        text_encoder=self.scene_pipe.text_encoder,
                        tokenizer=self.scene_pipe.tokenizer,
                        prompt=[prompt_txt],
                        device="cpu",
                        max_sequence_length=512,
                        hidden_states_layers=(9, 18, 27),
                    )
                    cached = p_emb.detach().to("cpu", dtype=torch.bfloat16)
                    if len(self.scene_prompt_cache) < 64:
                        self.scene_prompt_cache[prompt_txt] = cached
        return cached.to(ACCEL_DEVICE if _accel_available() else "cpu", dtype=torch.bfloat16)

    def _run_scene_flux2_stream(
        self,
        prompt_txt: str,
        image: Image.Image,
        width: int,
        height: int,
        steps: int,
        generator: Any,
    ) -> Image.Image:
        assert self.scene_pipe is not None
        import gc
        w16 = max(256, int(round(width / 16)) * 16)
        h16 = max(256, int(round(height / 16)) * 16)
        ref_im = image.convert("RGB")
        if ref_im.size != (w16, h16):
            ref_im = ref_im.resize((w16, h16), Image.Resampling.LANCZOS)
        p_emb = self._get_flux2_prompt_embeds(prompt_txt)
        low_vram = 0 < _accel_total_vram_gib() < 26.5
        for oom_try in range(2):
            stream = _accel_new_stream() if self.scene_dit_streams > 1 else None
            oom_hit = False
            try:
                with self._gpu_phase_guard("scene"), self.scene_dit_sem, torch.inference_mode():
                    if self.scene_tls_scheduler is not None:
                        self.scene_tls_scheduler.reset_thread()
                    call_kw = {
                        "image": [ref_im],
                        "prompt": None,
                        "prompt_embeds": p_emb,
                        "width": w16,
                        "height": h16,
                        "num_inference_steps": max(2, int(steps)),
                        "guidance_scale": 1.0,
                        "generator": generator,
                        "output_type": "pil",
                    }
                    if stream is not None:
                        with _accel_stream_ctx(stream):
                            res = self.scene_pipe(**call_kw)
                        stream.synchronize()
                    else:
                        res = self.scene_pipe(**call_kw)
                    out_img = res.images[0] if hasattr(res, "images") else res[0]
                    del res
                if low_vram:
                    self._low_vram_call_seq += 1
                    if self._low_vram_call_seq % 12 == 0:
                        _accel_empty_cache()
                return out_img.convert("RGB")
            except RuntimeError as exc:
                if oom_try == 0 and "out of memory" in str(exc).lower():
                    oom_hit = True
                else:
                    raise
            if oom_hit:
                # 必须在 except 块之外清理缓存，确保 exc.__traceback__ 强引用的 GPU 激活张量已彻底释放
                print(f"[FLUX2_SCENE_OOM_RETRY] Clearing {ACCEL_TYPE} cache and retrying...", flush=True)
                gc.collect()
                _accel_empty_cache()
                time.sleep(0.8)
                continue
        raise RuntimeError("flux2_klein_4b scene inference exhausted OOM retries.")

    def _run_dit_stream(self, flatten_white: bool = True, **kwargs: Any) -> Image.Image:
        assert self.h3_pipe is not None
        import gc
        call_kwargs = dict(kwargs)
        if "prompt" in call_kwargs:
            call_kwargs["prompt"] = self._adapt_edit_prompt(str(call_kwargs["prompt"]))
        if self.backend == "qwen_image_21":
            call_kwargs.pop("min_generation_area", None)
            call_kwargs.pop("output", None)
            call_kwargs.setdefault("num_inference_steps", self.qwen_steps)
            call_kwargs.setdefault("true_cfg_scale", 1.0)
            call_kwargs.setdefault("output_type", "pil")
            call_kwargs.setdefault("use_kv_cache", True)

        low_vram = 0 < _accel_total_vram_gib() < 26.5
        for oom_try in range(2):
            stream = _accel_new_stream() if self.dit_streams > 1 else None
            oom_hit = False
            try:
                with self._gpu_phase_guard("pose"), self.dit_sem, torch.inference_mode():
                    if self.tls_scheduler is not None:
                        self.tls_scheduler.reset_thread()
                    if stream is not None:
                        with _accel_stream_ctx(stream):
                            res = self.h3_pipe(**call_kwargs)
                        stream.synchronize()
                    else:
                        res = self.h3_pipe(**call_kwargs)
                    out_img = res.images[0] if hasattr(res, "images") else res[0]
                    del res
                if low_vram:
                    self._low_vram_call_seq += 1
                    if self._low_vram_call_seq % 12 == 0:
                        _accel_empty_cache()
                if flatten_white:
                    return self._flatten_rgba_white(out_img)
                return out_img.convert("RGB")
            except RuntimeError as exc:
                if oom_try == 0 and "out of memory" in str(exc).lower():
                    oom_hit = True
                else:
                    raise
            if oom_hit:
                # 必须在 except 块之外清理缓存，确保 exc.__traceback__ 强引用的 GPU 激活张量已彻底释放
                print(f"[{self.backend.upper()}_OOM_RETRY] Clearing {ACCEL_TYPE} cache and retrying after brief backoff...", flush=True)
                gc.collect()
                _accel_empty_cache()
                time.sleep(1.2)
                continue
        raise RuntimeError(f"{self.backend} inference exhausted OOM retries.")

    def _run_h3_stream(self, **kwargs: Any) -> Image.Image:
        return self._run_dit_stream(**kwargs)

    def _classify_stilllife_fast_cv(self, pil_rgb: Image.Image, shot_scale: str = "") -> str:
        """零 VLM 毫秒级静物构图判定：借助常驻 YOLO 判断是否为手持展示。"""
        if str(shot_scale or "").strip().upper() == "OBJ_HAND":
            return "handheld"
        try:
            rgb_640 = np.asarray(pil_rgb.convert("RGB").resize((480, 640), Image.Resampling.BILINEAR), dtype=np.uint8)
            with self.yolo_lock:
                if self.yolo_pose is not None:
                    pres = self.yolo_pose.predict(rgb_640, imgsz=480, conf=0.25, device=self.yolo_device, verbose=False)[0]
                    if pres.keypoints is not None and getattr(pres.keypoints, "conf", None) is not None:
                        kconf = pres.keypoints.conf.detach().cpu().numpy()
                        if kconf.ndim == 2 and kconf.shape[1] >= 11:
                            # 手腕 (9,10) 或肘部 (7,8) 置信度高即判为手持
                            wrist_max = float(np.max(kconf[:, 7:11])) if kconf.shape[0] > 0 else 0.0
                            if wrist_max > 0.35:
                                return "handheld"
                if self.yolo_seg is not None:
                    sres = self.yolo_seg.predict(rgb_640, imgsz=480, conf=0.25, device=self.yolo_device, verbose=False)[0]
                    if sres.masks is not None and sres.boxes is not None:
                        cids = sres.boxes.cls.detach().cpu().numpy().astype(int).tolist()
                        mdata = sres.masks.data.detach().cpu().numpy()
                        person_area = 0.0
                        for k, cid in enumerate(cids):
                            if cid == 0:
                                person_area += float(np.mean(mdata[k] > 0.4))
                        if 0.015 <= person_area <= 0.45:
                            return "handheld"
        except Exception:
            pass
        return "tabletop_props"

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

    def run_obj_blueprint(
        self,
        pil_rgb: Image.Image,
        shot_scale: str,
        width: int,
        height: int,
        seed: int = 42,
        skip_vlm: bool = False,
    ) -> bytes:
        assert self.h3_pipe is not None
        gen_w, gen_h = (
            ((1024, 1344) if (768 < width <= 1152 and 1024 < height <= 1536) else (768, 1024))
            if self.backend == "qwen_image_21"
            else (1024, 1376)
        )
        ref_in = pil_rgb.convert("RGB").resize((gen_w, gen_h), Image.Resampling.LANCZOS)
        if skip_vlm:
            sl_kind = self._classify_stilllife_fast_cv(ref_in, shot_scale)
            sl_desc = ""
        else:
            sl_kind, sl_desc = self._classify_stilllife_kind(ref_in)
        desc_clause = f" Composition summary: {sl_desc}." if (sl_desc and "<Picture 1>" not in sl_desc) else ""

        if sl_kind == "handheld" or shot_scale == "OBJ_HAND":
            if self.backend == "qwen_image_21":
                base_prompt = (
                    "将图1重绘为纯白底(#FFFFFF)极简工业级黑白线稿（仅保留#181818细腻黑色轮廓线，无灰阶阴影、无背景杂物）。"
                    "严格还原图1中人手五指与手腕握持/托举/操作物品的精确姿态与遮挡关系，手部重绘为光滑无皮肤纹理的球形关节人偶手"
                    "（仅在手腕与指节处保留细小关节环，去除衣袖/手表）；"
                    "核心去标铁律：手中物品保留真实几何外轮廓与比例角度，但必须将表面所有品牌Logo（对勾Swoosh/三道杠/字母标/苹果标）与文字100%彻底抹除为空白光滑素面（严禁描出Logo轮廓线），若带电子屏幕则屏幕内部完全留白净面。"
                )
            else:
                base_prompt = (
                    "Redraw <Picture 1> into a pure monochrome minimalist industrial CAD line drawing "
                    "(#181818 uniform crisp ~3px black ink outlines ONLY on 100% solid #FFFFFF pure white background). "
                    "STRICTLY preserve the exact human hand, fingers, thumb, and wrist holding the object: "
                    "redraw the hand and forearm as a bare, smooth, featureless industrial ball-jointed mannequin hand "
                    "(with small clean oval/spherical joint rings at wrist and finger knuckles; ZERO skin wrinkles, ZERO shirt cuffs/sleeves, ZERO watches), "
                    "gripping a simplified unbranded geometric contour wireframe matching the held object's EXACT shape, cylinder/box proportion, tilt angle, and finger occlusion in <Picture 1>."
                    f"{desc_clause} "
                    "ZERO brand logos/text (remove swoosh, stripes, letters, brand marks), blank white screen interior, ZERO room background clutter, ZERO color, ZERO gray shading."
                )
        elif sl_kind == "mounted_solo":
            if self.backend == "qwen_image_21":
                base_prompt = (
                    "将图1重绘为纯白底(#FFFFFF)极简工业黑白线稿（仅#181818均匀细黑轮廓线，无阴影、无杂乱背景）。"
                    "核心去标铁律：精确保留图1主商品整体外轮廓、摆放朝向与支撑接触线，但必须将表面所有品牌Logo（耐克对勾Swoosh/阿迪三道杠/N字标/字母印花/金属铭牌）与文字100%抹除重绘为空白光滑素面（严禁描出Logo轮廓线）；若带屏幕则屏幕内部留白。"
                )
            else:
                base_prompt = (
                    "Redraw <Picture 1> into a pure monochrome minimalist industrial spatial layout & CAD line drawing "
                    "(#181818 uniform crisp ~3px black ink outlines ONLY on 100% solid #FFFFFF pure white background). "
                    "Draw the hero product at its exact position, scale, and tilt as a clean unbranded simplified 3D outline contour, "
                    "plus clean simplified structural outline lines of its supporting mount/handlebar/rock/surface contact."
                    f"{desc_clause} "
                    "ZERO brand names/logos/text, ZERO color, ZERO gray shading, ZERO background scenery noise."
                )
        else:
            if self.backend == "qwen_image_21":
                base_prompt = (
                    "将图1重绘为纯白底(#FFFFFF)极简工业透视构图线稿（仅#181818细腻黑色轮廓线，绝对无灰阶阴影与背景杂物）。"
                    "核心去标铁律：必须将鞋身侧面的耐克对勾(Swoosh)、阿迪三道杠、N字标、品牌字母印花、徽章贴标及背景盒面上的所有Logo文字100%彻底抹除，将原本贴有品牌标志的鞋侧/包面/机身重绘为空白光滑的无标素面（严禁描出对勾或品牌条纹的轮廓线）！"
                    "仅保留商品整体真实外轮廓、鞋头/鞋带/鞋舌/鞋底大块分界线、摆放透视角度及桌面/纯白无字方盒外框线；若含电子屏幕则屏幕内部完全留白。"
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
                    "Strictly NO brand names/logos (remove swoosh/stripes/icons), NO printed text/labels, blank screen interiors, NO color, NO gray shading, NO messy distant room clutter."
                )

        cur_prompt = base_prompt
        last_bytes = b""
        last_reason = "unknown"
        skip_logo_vlm = os.environ.get("FAST_VISION_SKIP_OBJ_LOGO_VLM", "0").strip() == "1"
        logo_qc_prompt = (
            "检查这张黑白线稿中是否仍画有可识别的品牌商标图案或品牌文字（例如鞋身侧面的耐克Swoosh对勾轮廓、阿迪三道杠、N字标、苹果标、品牌英文字母或汉字商标）？"
            '若完全无品牌标志输出 pass=true；若仍有残留输出 pass=false 并指出具体位置。仅返回严格JSON：{"pass": true, "fix": ""}'
        )
        for attempt in range(3):
            gen = torch.Generator().manual_seed(int(seed) + attempt)
            stream_kwargs: dict[str, Any] = {}
            if self.backend == "qwen_image_21":
                stream_kwargs["num_inference_steps"] = self.qwen_pose_steps if attempt == 0 else self.qwen_retry_steps
            out = self._run_h3_stream(
                prompt=cur_prompt,
                image=ref_in,
                width=gen_w,
                height=gen_h,
                min_generation_area=min(gen_w, 1024),
                generator=gen,
                output="images",
                **stream_kwargs,
            )
            cand_bytes = self._postprocess_mannequin_png(out, width, height, is_headless=True, tighten=True, is_stilllife=True)
            last_bytes = cand_bytes
            ok, reason = check_pose_wireframe_purity(cand_bytes, is_object=True, is_headless=True)
            if not ok:
                last_reason = reason
                print(f"[OBJ_LINEART_RETRY] kind={sl_kind} attempt={attempt} failed: {reason}", flush=True)
                cur_prompt = f"{base_prompt} 关键修正({reason})：保持纯白底#FFFFFF与细腻均匀#181818黑线，零灰底阴影。"
                continue
            if self.vlm_enabled and (not skip_logo_vlm) and (not skip_vlm):
                try:
                    with Image.open(io.BytesIO(cand_bytes)) as lim:
                        raw_lqc = self.run_vlm_chat(logo_qc_prompt, [lim.convert("RGB")], max_new_tokens=96).strip()
                    lb_q, rb_q = raw_lqc.find("{"), raw_lqc.rfind("}")
                    if lb_q != -1 and rb_q > lb_q:
                        l_obj = json.loads(raw_lqc[lb_q : rb_q + 1])
                        if isinstance(l_obj, dict) and l_obj.get("pass") is False:
                            l_fix = str(l_obj.get("fix") or "残留品牌商标轮廓").strip()
                            last_reason = f"logo:{l_fix}"
                            print(f"[OBJ_LOGO_RETRY] kind={sl_kind} attempt={attempt} residual={l_fix}", flush=True)
                            cur_prompt = (
                                f"{base_prompt} 强制去标复修：上一版仍残留【{l_fix}】，"
                                "请将该区域原本的品牌对勾/三道杠/字母Logo彻底擦除，重绘为空白光滑的无标素面。"
                            )
                            continue
                except Exception as exc:
                    print(f"[OBJ_LOGO_VLM_SKIP] {exc}", flush=True)
            return cand_bytes
        if os.environ.get("FAST_VISION_STRICT_406", "1").strip() != "0":
            err_prefix = "obj_logo_remnant" if str(last_reason).startswith("logo:") else "obj_gate_exhausted_3x"
            raise UnrecoverableAssetError(f"{err_prefix}:{last_reason}")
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
            # 人像去脏收紧门限：阻断 RGB 248~251 极浅灰晕被滞后膨胀吸成脏边，同时保留真实细轮廓线的连贯接续
            strong = ink_raw >= (28.0 if tighten else 24.0)
            weak = ink_raw >= (11.5 if tighten else 10.0)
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

        # 孤立飞墨噪点剔除：清除散落在白底上的细小脏点与孤立灰斑，保留完整闭合结构线与关节环
        if cv2 is not None and bool((ink >= 12.0).any()):
            n_cc, cc_labels, cc_stats, _ = cv2.connectedComponentsWithStats((ink >= 12.0).astype(np.uint8), connectivity=8)
            if n_cc > 1:
                min_px = 6 if out_w <= 800 else 10
                soft_px = 14 if out_w <= 800 else 22
                dirty_mask = np.zeros(ink.shape, dtype=bool)
                for lb in range(1, n_cc):
                    area = int(cc_stats[lb, cv2.CC_STAT_AREA])
                    if area < min_px:
                        dirty_mask |= (cc_labels == lb)
                    elif area < soft_px:
                        comp_m = cc_labels == lb
                        if float(ink[comp_m].max()) < 92.0:
                            dirty_mask |= comp_m
                if bool(dirty_mask.any()):
                    ink[dirty_mask] = 0.0

        if not is_headless:
            pad = max(24, int(round(min(out_w, out_h) * 0.025)))
            ink[:pad, :] = 0.0
            ink[:, :pad] = 0.0
            ink[:, -pad:] = 0.0
            fg_bot = np.where((ink >= 18.0).sum(axis=1) >= 2)[0]
            if len(fg_bot) == 0 or int(fg_bot[-1]) < int(out_h * 0.955):
                ink[-pad:, :] = 0.0

        active = ink >= 16.0
        scale_ref = max(72.0, min(220.0, float(np.percentile(ink[active], 90)))) if int(active.sum()) >= 80 else 145.0
        # 软底噪扣减 + 温和伽马映射：浅灰毛刺自然洗白成纯 #FFFFFF，主线条保持均匀锐利 #181818
        ink_eff = np.maximum(0.0, ink - 6.0)
        alpha = np.clip(ink_eff / max(60.0, scale_ref - 6.0), 0.0, 1.0) ** 0.92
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
    def _build_pose_prompt(
        prompt: str,
        gender: str,
        shot_scale: str,
        is_headless: bool,
        backend: str = "",
    ) -> str:
        raw_p = (prompt or "").strip()
        if raw_p.startswith("Repair and complete"):
            return raw_p
        retry_tail = ""
        m_retry = re.search(r"(CRITICAL RETRY FIX:.*)$", raw_p, flags=re.IGNORECASE | re.DOTALL)
        if m_retry:
            retry_tail = " " + m_retry.group(1).strip()

        if backend == "qwen_image_21":
            # 面向 Qwen-Image-2.1 的精炼正向中文 CAD 球形关节人偶指令：去除超长英文否定词串引发的杂线与灰底污染
            if is_headless or shot_scale in ("LOW_ANGLE_SHOE", "HAND_DETAIL", "MACRO_DETAIL"):
                part_cn = (
                    "光滑无纹理的工业球形关节人偶手部与前臂局部"
                    if shot_scale == "HAND_DETAIL"
                    else "光滑无纹理的工业球形关节人偶小腿、脚踝与素面楔形脚部局部"
                )
                return (
                    "将图1重绘为纯白底(#FFFFFF)极简工业级黑白矢量CAD线稿：全图仅使用均匀清晰、约3px宽的纯黑(#181818)闭合外轮廓线，绝对零灰阶阴影、零素描排线、零背景杂物。"
                    f"画面中仅保留单个{part_cn}，严格1:1复刻图1的肢体位置、关节弯曲角度、前后遮挡与画面裁切范围（不缩放、不补画图外躯干头部）。"
                    "所有轮廓线必须100%连续闭合不断线，表面为完全光滑的素体工业壳体（彻底去除鞋袜衣物、配饰、道具与背景线条）。"
                    f"{retry_tail}"
                )
            framing_cn_map = {
                "FULL_BODY": "全身完整姿态、站/走/坐/跳重心与画面四周留白比例",
                "THREE_QUARTER": "大腿/膝盖处七分身裁切构图与精确肢体角度（不补画裁掉的小腿）",
                "CHEST_HALF": "上半身半身裁切构图与头肩手臂精确姿势",
                "SEATED_FULL": "完整屈膝坐姿与躯干倾斜角度（纯白背景悬空呈现，不画任何凳子、椅子、台阶或支撑物）",
            }
            framing_cn = framing_cn_map.get(shot_scale, "精确全身姿态、朝向与画面裁切比例")
            body_cn = (
                "男性宽肩直腰简约工业球形关节素体人偶（平直方正躯干与窄胯壳体，表面绝对光滑无肌肉线条与内衣接缝）"
                if gender == "male"
                else "女性纤细流畅简约工业球形关节素体人偶（自然收腰光滑胸盆壳体，表面绝对光滑无写实线条与内衣接缝）"
            )
            return (
                "将图1中的人物重绘为纯白底(#FFFFFF)极简工业级黑白CAD线稿：全图仅由均匀清晰、约3px宽的纯黑(#181818)平滑单线构成，绝对纯白净底，零灰阶阴影、零涂抹杂点、零素描笔触、零背景地面线条。"
                f"画面中严格仅绘制单个{body_cn}（绝不画正反双人视图），1:1精准复刻图1的{framing_cn}、抬臂弯肘角度、双腿迈步或屈膝位置、躯干倾角、正/侧/背朝向与偏头角度。"
                "头部为光滑无发无耳的蛋形人偶头（仅当正面或侧面可见面部朝向时画极细正交十字定位线，背面视图头部完全素白无十字线）；"
                "肩、肘、腕、髋、膝、踝处绘制清晰小巧的球形关节环，五指清晰分明，可见脚部为简约素面楔形脚。"
                "核心闭合铁律：每一段手臂、躯干、大腿、小腿与脚部的内外双侧轮廓线必须从关节环到关节环100%连续闭合，严禁在受光/白衣侧出现断线或缺口；"
                "完全去除所有服装褶皱、鞋帽配饰、背包手持物与环境背景，只留干净素体工业线稿。"
                f"{retry_tail}"
            )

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
                f"{retry_tail}"
            )
        framing_map = {
            "FULL_BODY": "exact full-body posture, seated/jumping/walking/standing stance, and margins of <Picture 1>",
            "THREE_QUARTER": "exact three-quarter thigh/knee crop and limb posture of <Picture 1> (do NOT zoom out or invent cropped lower legs)",
            "CHEST_HALF": "exact upper-body framing and posture of <Picture 1>",
            "SEATED_FULL": (
                "exact seated bent-knee/hip posture and limb angles of <Picture 1> suspended cleanly in pure #FFFFFF white space "
                "(DO NOT draw any bench, chair, stool, rock, stairs, or ground block underneath the mannequin)"
            ),
        }
        framing_clause = framing_map.get(shot_scale, "exact pose, stance, and framing of <Picture 1>")
        if gender == "male":
            anat_desc = (
                "masculine broad-shouldered straight-waisted minimalist smooth industrial ball-jointed mannequin "
                "(smooth continuous flat torso and pelvic shell, straight rectangular torso, narrow straight male hips, broader flat shoulders; "
                "ZERO hourglass waist, ZERO hip flare, ZERO pectoral/chest muscle lines, ZERO six-pack/abdominal muscle lines, ZERO underwear/brief seam lines)"
            )
        else:
            anat_desc = (
                "feminine slender minimalist smooth industrial ball-jointed mannequin "
                "(smooth featureless contoured chest-and-pelvis shell with natural waist taper; "
                "STRICTLY same plain industrial BJD construction as male model, ZERO realistic breasts/cleavage lines, ZERO pectoral/abdominal muscle lines, ZERO bikini/bodysuit/underwear seam lines, ZERO croquis sketch strokes)"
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
            "Bald smooth featureless egg-shaped mannequin head aligned to <Picture 1>'s head angle: "
            "draw thin perpendicular facial crosshair lines ONLY when the face/profile is visible; "
            "if <Picture 1> is a BACK/REAR view, keep the back of the head 100% smooth and blank with ZERO crosshair lines; STRICTLY NO ears, NO hair, NO eyes/nose/mouth. "
            "Spherical joint rings at shoulders, elbows, wrists, hips, knees, and ankles, articulated five-finger hands, smooth featureless wedge feet if visible. "
            "100% CLOSED UNBROKEN LIMB CONTOURS MANDATORY: Draw BOTH inner and outer boundary lines of every thigh, knee, calf, ankle, foot, upper arm, forearm, and torso continuously from joint ring to joint ring; NEVER leave open 'lost-edge' gaps on bright/sunlit sides. "
            "Strictly NO clothes, NO jackets, NO pants, NO zippers, NO underwear/brief seams, NO chest/abs muscle lines, NO shoes/laces, NO ears, NO hair, NO hat, NO glasses, NO backpack, NO straps, NO trekking poles, NO phones/cups, NO fences/benches/stools/rocks, NO background, NO gray shading."
            f"{retry_tail}"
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
        skip_vlm: bool = False,
    ) -> bytes:
        assert self.h3_pipe is not None
        if os.environ.get("FAST_VISION_STRICT_406", "1").strip() != "0" and _detect_collage(pil_rgb):
            raise UnrecoverableAssetError("precheck_collage_grid")
        # Qwen-Image-2.1 原生支持 768x1024 直出（提速 ~45%）；MiniMax-H3 保持 1024x1376 1:1 RoPE 网格
        if self.backend == "qwen_image_21":
            gen_w, gen_h = (1024, 1344) if (768 < width <= 1152 and 1024 < height <= 1536) else (768, 1024)
        else:
            gen_w, gen_h = 1024, 1376
        ref_in = pil_rgb.convert("RGB").resize((gen_w, gen_h), Image.Resampling.LANCZOS)
        ref_arr_chk = np.asarray(ref_in, dtype=np.float32)
        gray_ref = ref_arr_chk.mean(axis=2)
        is_already_lineart = float((gray_ref > 245.0).mean()) > 0.85

        def _apply_biref_edge_boost(im_in: Image.Image) -> Image.Image:
            if getattr(self, "biref", None) is None or is_headless or is_already_lineart:
                return im_in
            try:
                arr_loc = np.asarray(im_in, dtype=np.float32).copy()
                gray_loc = arr_loc.mean(axis=2)
                with self.biref_lock:
                    bprob = self._run_birefnet(im_in, (gen_w, gen_h))
                fg_u8 = (bprob >= 0.50).astype(np.uint8) * 255
                edge_band = cv2.morphologyEx(fg_u8, cv2.MORPH_GRADIENT, np.ones((5, 5), np.uint8)) > 0
                if int(edge_band.sum()) > 100:
                    local_max = cv2.dilate(gray_loc, np.ones((9, 9), np.uint8))
                    local_min = cv2.erode(gray_loc, np.ones((9, 9), np.uint8))
                    low_contrast = (local_max - local_min) < 28.0
                    reinforce = edge_band & low_contrast
                    if bool(reinforce.any()):
                        arr_loc[reinforce] *= 0.72
                        return Image.fromarray(np.clip(arr_loc, 0, 255).astype(np.uint8), mode="RGB")
            except Exception:
                pass
            return im_in

        # 默认首轮即开启 BiRefNet 低对比度亮面轮廓增强（防白衣配白墙/强光侧断线）；可通过 FAST_VISION_POSE_EAGER_BIREF=0 关闭
        eager_biref = os.environ.get("FAST_VISION_POSE_EAGER_BIREF", "1").strip() != "0"
        if eager_biref:
            ref_in = _apply_biref_edge_boost(ref_in)
        base_prompt = self._build_pose_prompt(prompt, gender, shot_scale, is_headless, backend=self.backend)
        want_pose_vlm = os.environ.get("FAST_VISION_POSE_VLM_HINT", "1" if self.backend != "qwen_image_21" else "0").strip() == "1"
        if self.vlm_enabled and want_pose_vlm and (not is_headless) and (not skip_vlm):
            try:
                small_ref = ref_in.resize((384, 512), Image.Resampling.BILINEAR)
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
        last_reason = "unknown"
        for attempt in range(2):
            if attempt > 0 and not eager_biref:
                ref_in = _apply_biref_edge_boost(ref_in)
                eager_biref = True
            gen = torch.Generator().manual_seed(int(seed) + attempt)
            stream_kwargs: dict[str, Any] = {}
            if self.backend == "qwen_image_21":
                stream_kwargs["num_inference_steps"] = self.qwen_pose_steps if attempt == 0 else self.qwen_retry_steps
            out = self._run_h3_stream(
                prompt=cur_prompt,
                image=ref_in,
                width=gen_w,
                height=gen_h,
                min_generation_area=min(gen_w, 1024),
                generator=gen,
                output="images",
                **stream_kwargs,
            )
            cand_bytes = self._postprocess_mannequin_png(out, width, height, is_headless=is_headless, tighten=(attempt > 0))
            last_bytes = cand_bytes
            ok, reason = check_pose_wireframe_purity(cand_bytes, is_object=False, is_headless=is_headless)
            if not ok:
                last_reason = reason
                print(f"[POSE_RETRY] attempt={attempt} pixel gate failed: {reason}", flush=True)
                if any(tok in reason for tok in ("collage_grid", "pure_bokeh", "blurry_blank")):
                    break
                if self.backend == "qwen_image_21":
                    cur_prompt = (
                        f"{base_prompt} 关键返修({reason})：上一版存在断线或杂灰底，请确保躯干与四肢内外轮廓100%连续闭合不断线，"
                        "彻底清除灰底噪点与阴影，只保留纯白底#FFFFFF与均匀清晰#181818黑线。"
                    )
                else:
                    cur_prompt = f"{base_prompt} CRITICAL FIX: previous draft failed [{reason}]; strictly output pure #000000 ink lines on solid #FFFFFF background with clean margins."
                continue
            return cand_bytes
        if os.environ.get("FAST_VISION_STRICT_406", "1").strip() != "0":
            raise UnrecoverableAssetError(f"pose_gate_exhausted_2x:{last_reason}")
        return last_bytes

    def _build_env_mask_and_prep(
        self,
        pil_rgb: Image.Image,
        stilllife_mode: str = "",
    ) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
        """构建 768x1024 原图 + 2K 原图 + 组合人/物/文字/投影掩码（兼容人物空间、手持近景与桌面静物）。"""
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

        # 1. OCR 文字/贴纸掩码（384x512 快速检测 + 并发信号量）
        ocr_mask = np.zeros((ih, iw), dtype=np.uint8)
        try:
            small_ocr = cv2.resize(rgb_768, (384, 512), interpolation=cv2.INTER_AREA)
            with self.ocr_lock:
                ocr_res, _ = self.ocr(small_ocr, use_det=True, use_cls=False, use_rec=False)
            if ocr_res:
                sx, sy = iw / 384.0, ih / 512.0
                for poly_raw in ocr_res:
                    pts = np.asarray(poly_raw, dtype=np.float32)
                    pts[:, 0] *= sx
                    pts[:, 1] *= sy
                    cv2.fillPoly(ocr_mask, [pts.astype(np.int32)], 255)
                if np.any(ocr_mask > 0):
                    ocr_mask = cv2.dilate(ocr_mask, cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (17, 17)), iterations=1)
        except Exception:
            pass

        # 2. YOLO11x-seg 主分割；普通人像场景若 YOLO 已给出清晰完整掩码则直通复用，跳过耗时的 BiRefNet
        with self.yolo_lock:
            yres = self.yolo_seg.predict(rgb_768, imgsz=640, conf=0.22, device=self.yolo_device, verbose=False)[0]

        yolo_mask = np.zeros((ih, iw), dtype=np.uint8)
        if yres.masks is not None and yres.boxes is not None:
            cls_ids = yres.boxes.cls.detach().cpu().numpy().astype(int).tolist()
            masks_data = yres.masks.data.detach().cpu().numpy()
            for k, cid in enumerate(cls_ids):
                if cid in YOLO_REMOVE_CLASS_IDS:
                    m = cv2.resize((masks_data[k] > 0.38).astype(np.uint8) * 255, (iw, ih), interpolation=cv2.INTER_NEAREST)
                    yolo_mask = np.maximum(yolo_mask, m)

        yolo_ratio = float(np.mean(yolo_mask > 0))
        sm_tok = (stilllife_mode or "").strip().lower()
        # 默认开启 YOLO11x-seg + BiRefNet 连通域融合抠图（FAST_VISION_FAST_MASK=0），彻底消除头发丝/裙摆/衣角/手提包漏抠；
        # 仅当显式设 FAST_VISION_FAST_MASK=1 时才跳过 BiRefNet。
        fast_yolo_only = (
            (not sm_tok)
            and (os.environ.get("FAST_VISION_FAST_MASK", "0").strip() == "1")
            and (0.045 <= yolo_ratio <= 0.65)
        )
        if fast_yolo_only:
            bprob = np.zeros((ih, iw), dtype=np.float32)
            biref_mask = np.zeros((ih, iw), dtype=np.uint8)
        else:
            with self.biref_lock:
                bprob = self._run_birefnet(Image.fromarray(rgb_768), (iw, ih))
            biref_05 = (bprob >= 0.45).astype(np.uint8) * 255
            biref_ratio = float(np.mean(biref_05 > 0))

            # 桌面静物优先锁定与中央区域或 YOLO 前景交叠的显著主商品连通块，避免把背景桌垫/桌面也纳入抹除
            if sm_tok == "tabletop_props":
                num_labels, labels = cv2.connectedComponents((biref_05 > 0).astype(np.uint8))
                keep_mask = np.zeros((ih, iw), dtype=np.uint8)
                cy0, cy1, cx0, cx1 = int(ih * 0.22), int(ih * 0.85), int(iw * 0.16), int(iw * 0.84)
                center_box = np.zeros((ih, iw), dtype=bool)
                center_box[cy0:cy1, cx0:cx1] = True
                for lb in range(1, num_labels):
                    comp = labels == lb
                    area_r = float(np.mean(comp))
                    if area_r < 0.004 or area_r > 0.82:
                        continue
                    if np.any(comp & (yolo_mask > 0)) or (np.mean(comp & center_box) > area_r * 0.35):
                        keep_mask[comp] = 255
                biref_mask = keep_mask if np.any(keep_mask > 0) else (bprob >= 0.55).astype(np.uint8) * 255
            elif (not sm_tok) and yolo_ratio >= 0.015:
                # 人物实景：仅保留与 YOLO 主体邻域（45px 环带）连通的 BiRefNet 显著块，
                # 精准补齐头发丝/衣角/手提包/鞋缘，同时杜绝 BiRefNet 误抠远处建筑/树木/路灯
                yolo_halo = cv2.dilate(
                    yolo_mask,
                    cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (45, 45)),
                    iterations=1,
                ) > 0
                num_labels, labels = cv2.connectedComponents((biref_05 > 0).astype(np.uint8))
                keep_mask = np.zeros((ih, iw), dtype=np.uint8)
                for lb in range(1, num_labels):
                    comp = labels == lb
                    if np.any(comp & yolo_halo):
                        keep_mask[comp] = 255
                # 若连通融合后暴涨过度（如把整面墙吸进来），回退到更高置信度 0.72 边缘补全
                if float(np.mean(keep_mask > 0)) > min(0.82, max(0.55, yolo_ratio * 2.2 + 0.18)):
                    biref_hi = (bprob >= 0.72).astype(np.uint8) * 255
                    num_h, labels_h = cv2.connectedComponents((biref_hi > 0).astype(np.uint8))
                    keep_hi = np.zeros((ih, iw), dtype=np.uint8)
                    for lb in range(1, num_h):
                        comp = labels_h == lb
                        if np.any(comp & yolo_halo):
                            keep_hi[comp] = 255
                    biref_mask = keep_hi
                else:
                    biref_mask = keep_mask
            elif biref_ratio > 0.68 and yolo_ratio > 0.04:
                num_labels, labels = cv2.connectedComponents((biref_05 > 0).astype(np.uint8))
                keep_mask = np.zeros((ih, iw), dtype=np.uint8)
                for lb in range(1, num_labels):
                    comp = labels == lb
                    if np.any(comp & (yolo_mask > 0)):
                        keep_mask[comp] = 255
                biref_mask = keep_mask
            elif yolo_ratio < 0.01 and biref_ratio > 0.72:
                biref_mask = (bprob >= 0.75).astype(np.uint8) * 255
            else:
                biref_mask = biref_05

        subj_mask = np.maximum(yolo_mask, biref_mask)

        # 3. 阴影延伸检测：捕获紧邻人物/商品周侧与底部的投影暗斑，根除墙面/桌面残影鬼影
        merged = np.maximum(subj_mask, ocr_mask)
        if np.any(subj_mask > 0):
            shift_down = np.zeros_like(subj_mask)
            shift_down[22:, :] = subj_mask[:-22, :]
            merged = np.maximum(merged, shift_down)

            k_shadow = cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (91, 91))
            halo_zone = cv2.dilate(subj_mask, k_shadow, iterations=1)
            ring_zone = (halo_zone > 0) & (subj_mask == 0)
            if np.any(ring_zone):
                gray = cv2.cvtColor(rgb_768, cv2.COLOR_RGB2GRAY).astype(np.float32)
                outer_zone = cv2.dilate(halo_zone, cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (65, 65)), iterations=1) & (halo_zone == 0)
                if np.sum(outer_zone) > 200:
                    bg_med = float(np.median(gray[outer_zone]))
                    dark_cand = np.zeros((ih, iw), dtype=np.uint8)
                    yy = np.arange(ih)[:, None] >= int(ih * 0.15)
                    dark_cand[ring_zone & yy & (gray < bg_med - 18.0)] = 255
                    if np.any(dark_cand > 0):
                        num_l, lbls = cv2.connectedComponents(((subj_mask > 0) | (dark_cand > 0)).astype(np.uint8))
                        for lb in range(1, num_l):
                            comp = lbls == lb
                            if np.any(comp & (subj_mask > 0)):
                                merged[comp] = 255

        k_dil = cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (35, 35))
        merged = cv2.dilate(merged, k_dil, iterations=1)
        if float(np.mean(merged > 0)) > 0.85 and yolo_ratio > 0.01:
            merged = cv2.dilate(np.maximum(yolo_mask, ocr_mask), k_dil, iterations=1)

        crowd_ratio = float(np.mean((merged > 0) | (bprob >= 0.38)))
        if np.any(ocr_mask > 0):
            ocr_box_dil = cv2.dilate(ocr_mask, cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (111, 111)), iterations=1)
            crowd_ratio = float(np.mean((merged > 0) | (bprob >= 0.38) | (ocr_box_dil > 0)))

        return rgb_768, rgb_2k, merged, crowd_ratio

    def _check_env_no_subject_remnant(
        self,
        cand_bytes_or_img: bytes | Image.Image,
        orig_mask_768: np.ndarray,
        stilllife_mode: str = "",
    ) -> tuple[bool, str]:
        """校验生成空镜中是否仍残留明显人物或前景主商品（防止扩散模型原样留人/留鞋）。"""
        try:
            if isinstance(cand_bytes_or_img, Image.Image):
                rgb_chk = np.asarray(cand_bytes_or_img.convert("RGB").resize((768, 1024), Image.Resampling.BILINEAR), dtype=np.uint8)
            else:
                with Image.open(io.BytesIO(cand_bytes_or_img)) as im_c:
                    rgb_chk = np.asarray(im_c.convert("RGB").resize((768, 1024), Image.Resampling.BILINEAR), dtype=np.uint8)
            with self.yolo_lock:
                yres = self.yolo_seg.predict(rgb_chk, imgsz=640, conf=0.25, device=self.yolo_device, verbose=False)[0]
            if yres.boxes is not None and len(yres.boxes) > 0:
                cls_ids = yres.boxes.cls.detach().cpu().numpy().astype(int).tolist()
                confs = yres.boxes.conf.detach().cpu().numpy().tolist()
                xyxyn = yres.boxes.xyxyn.detach().cpu().numpy()
                for k, cid in enumerate(cls_ids):
                    conf_v = float(confs[k])
                    x1, y1, x2, y2 = [float(v) for v in xyxyn[k]]
                    box_area = max(0.0, (x2 - x1) * (y2 - y1))
                    if cid == 0 and box_area > 0.008 and conf_v >= 0.28:
                        return False, f"env_person_remnant(conf={conf_v:.2f},area={box_area:.3f})"
                    if cid in YOLO_STRICT_REMNANT_IDS and box_area > 0.015 and conf_v >= 0.32:
                        iy1, iy2 = max(0, int(y1 * 1024)), min(1024, int(y2 * 1024))
                        ix1, ix2 = max(0, int(x1 * 768)), min(768, int(x2 * 768))
                        if iy2 > iy1 and ix2 > ix1:
                            ov = float(np.mean(orig_mask_768[iy1:iy2, ix1:ix2] > 127))
                            if ov >= 0.35 or (not stilllife_mode):
                                return False, f"env_object_remnant(cls={cid},ov={ov:.2f})"
            if (stilllife_mode or "").strip().lower() in ("tabletop_props", "handheld"):
                with self.biref_lock:
                    bprob = self._run_birefnet(Image.fromarray(rgb_chk), (768, 1024))
                orig_fg = orig_mask_768 > 127
                if np.any(orig_fg):
                    fg_remnant = float(np.mean(bprob[orig_fg] >= 0.65))
                    if fg_remnant > 0.58:
                        return False, f"env_still_fg_remnant(ratio={fg_remnant:.2f})"
        except Exception:
            pass
        return True, "ok"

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
        skip_vlm: bool = False,
        allow_large_fg: bool = False,
    ) -> bytes:
        assert self.h3_pipe is not None
        if os.environ.get("FAST_VISION_STRICT_406", "1").strip() != "0" and _detect_collage(pil_rgb):
            raise UnrecoverableAssetError("precheck_collage_grid")

        def _encode_env_jpeg(im_rgb: Image.Image) -> bytes:
            b_io = io.BytesIO()
            env_q = max(75, min(98, int(os.environ.get("FAST_VISION_ENV_JPEG_QUALITY", "94") or 94)))
            env_sub = int(os.environ.get("FAST_VISION_ENV_SUBSAMPLING", "0") or 0)
            im_rgb.save(b_io, format="JPEG", quality=env_q, subsampling=env_sub, optimize=True)
            return b_io.getvalue()

        sm_req = (stilllife_mode or "").strip().lower()
        if not sm_req:
            if "[STILLLIFE_TABLETOP]" in (prompt or ""):
                sm_req = "tabletop_props"
            elif "[STILLLIFE_HANDHELD]" in (prompt or ""):
                sm_req = "handheld"

        if sm_req == "auto":
            ref_cls = pil_rgb.convert("RGB").resize((768, 1024), Image.Resampling.LANCZOS)
            if skip_vlm:
                sm_req = self._classify_stilllife_fast_cv(ref_cls)
            else:
                sm_req, _ = self._classify_stilllife_kind(ref_cls)

        rgb_768, rgb_2k, mask_768, crowd_ratio = self._build_env_mask_and_prep(pil_rgb, stilllife_mode=sm_req)
        mask_ratio = float(np.mean(mask_768 > 127))

        eff_large_fg = bool(allow_large_fg) or (os.environ.get("FAST_VISION_ALLOW_LARGE_FG", "0").strip() == "1")
        max_st_mask = 0.90 if eff_large_fg else 0.76
        max_st_crowd = 0.92 if eff_large_fg else 0.78
        if sm_req in ("tabletop_props", "handheld") and (mask_ratio > max_st_mask or crowd_ratio > max_st_crowd):
            if os.environ.get("FAST_VISION_STRICT_406", "1").strip() != "0":
                raise UnrecoverableAssetError(f"precheck_overcrowded_stilllife_bg(mask={mask_ratio:.2f},crowd={crowd_ratio:.2f})")

        if not sm_req:
            pre_ok, pre_reason = _precheck_unmasked_env_bokeh(rgb_768, mask_768, lighting_tag=lighting_tag)
            if not pre_ok and os.environ.get("FAST_VISION_STRICT_406", "1").strip() != "0":
                raise UnrecoverableAssetError(pre_reason)

        if not sm_req and mask_ratio < 0.002:
            out_im = Image.fromarray(rgb_2k, mode="RGB").resize((width, height), Image.Resampling.LANCZOS)
            return _encode_env_jpeg(out_im)

        def _check_composite_seam_ok(inp_2k: np.ndarray, orig_2k: np.ndarray, m_2k: np.ndarray) -> tuple[bool, str]:
            """检测局部回贴掩码内外 16px 过渡环带的 LAB 色差与 Laplacian 锐度连续性，防止形成人形贴纸洞。"""
            m_bin = (m_2k > 127).astype(np.uint8)
            k16 = np.ones((17, 17), np.uint8)
            inner_band = (m_bin > 0) & (cv2.erode(m_bin, k16, iterations=1) == 0)
            outer_band = (cv2.dilate(m_bin, k16, iterations=1) > 0) & (m_bin == 0)
            if int(inner_band.sum()) < 200 or int(outer_band.sum()) < 200:
                return True, "ok"
            inp_lab = cv2.cvtColor(cv2.resize(inp_2k, (384, 512)), cv2.COLOR_RGB2LAB).astype(np.float32)
            orig_lab = cv2.cvtColor(cv2.resize(orig_2k, (384, 512)), cv2.COLOR_RGB2LAB).astype(np.float32)
            in_s = cv2.resize(inner_band.astype(np.uint8), (384, 512), interpolation=cv2.INTER_NEAREST) > 0
            out_s = cv2.resize(outer_band.astype(np.uint8), (384, 512), interpolation=cv2.INTER_NEAREST) > 0
            if int(in_s.sum()) < 30 or int(out_s.sum()) < 30:
                return True, "ok"
            delta_lab = float(np.linalg.norm(inp_lab[in_s].mean(axis=0) - orig_lab[out_s].mean(axis=0)))
            in_lap = float(np.abs(cv2.Laplacian(inp_lab[:, :, 0], cv2.CV_32F, ksize=3))[in_s].mean())
            out_lap = float(np.abs(cv2.Laplacian(orig_lab[:, :, 0], cv2.CV_32F, ksize=3))[out_s].mean())
            lap_ratio = max(in_lap, out_lap) / max(1.0, min(in_lap, out_lap))
            if delta_lab > 18.0:
                return False, f"seam_color_jump(dE={delta_lab:.1f})"
            if lap_ratio > 2.4 and max(in_lap, out_lap) > 12.0:
                return False, f"seam_sharpness_gap(ratio={lap_ratio:.2f})"
            return True, "ok"

        def _composite_back_im(inpainted_rgb: np.ndarray, cur_mask_768: np.ndarray, dilate_k: int = 25, check_seam: bool = False) -> tuple[Image.Image | None, str]:
            inp_2k = cv2.resize(inpainted_rgb, (1536, 2048), interpolation=cv2.INTER_LANCZOS4)
            m_src = (cur_mask_768 > 127).astype(np.uint8) * 255
            if dilate_k > 1:
                m_src = cv2.dilate(m_src, np.ones((dilate_k, dilate_k), np.uint8), iterations=1)
            m_2k = cv2.resize(m_src, (1536, 2048), interpolation=cv2.INTER_NEAREST)
            if check_seam:
                seam_ok, seam_reason = _check_composite_seam_ok(inp_2k, rgb_2k, m_2k)
                if not seam_ok:
                    return None, seam_reason
            alpha = cv2.GaussianBlur((m_2k > 127).astype(np.float32), (35, 35), 0)[:, :, None]
            comp = np.clip(inp_2k.astype(np.float32) * alpha + rgb_2k.astype(np.float32) * (1.0 - alpha), 0, 255).astype(np.uint8)
            im_out = Image.fromarray(comp, mode="RGB")
            if (width, height) != (1536, 2048):
                im_out = im_out.resize((width, height), Image.Resampling.LANCZOS)
            return im_out, "ok"

        def _restore_unmasked_highfreq(out_rgb: Image.Image, cur_mask_768: np.ndarray) -> Image.Image:
            """在掩码外纯未遮挡区域做对齐门禁保护的拉普拉斯高频细节回贴：保住原图 2K 真实锐度且绝无色差接缝或重影。"""
            if cv2 is None or os.environ.get("FAST_VISION_ENV_HF_RESTORE", "1").strip() == "0":
                return out_rgb
            try:
                out_2k = np.asarray(out_rgb.convert("RGB").resize((1536, 2048), Image.Resampling.LANCZOS), dtype=np.float32)
                orig_f = rgb_2k.astype(np.float32)
                m_dil = cv2.dilate(
                    (cur_mask_768 > 127).astype(np.uint8) * 255,
                    cv2.getStructuringElement(cv2.MORPH_ELLIPSE, (55, 55)),
                    iterations=1,
                )
                m_2k = cv2.resize(m_dil, (1536, 2048), interpolation=cv2.INTER_LINEAR).astype(np.float32) / 255.0
                bg_alpha = np.clip(1.0 - cv2.GaussianBlur(m_2k, (51, 51), 0), 0.0, 1.0)
                if float(np.mean(bg_alpha > 0.5)) < 0.15:
                    return out_rgb
                low_orig = cv2.GaussianBlur(orig_f, (0, 0), sigmaX=3.2)
                low_out = cv2.GaussianBlur(out_2k, (0, 0), sigmaX=3.2)
                # 仅在几何与低频明暗高度对齐的像素注入原图高频，杜绝扩散轻微偏移产生双影边
                low_diff = np.abs(low_orig - low_out).mean(axis=2)
                pix_diff = np.abs(orig_f - out_2k).mean(axis=2)
                align_gate = np.clip((14.0 - low_diff) / 8.0, 0.0, 1.0) * np.clip((22.0 - pix_diff) / 10.0, 0.0, 1.0)
                w_hf = (bg_alpha * align_gate * 0.68)[:, :, None]
                hf_delta = (orig_f - low_orig) - (out_2k - low_out)
                restored = np.clip(out_2k + w_hf * hf_delta, 0.0, 255.0).astype(np.uint8)
                im_r = Image.fromarray(restored, mode="RGB")
                if (width, height) != (1536, 2048):
                    im_r = im_r.resize((width, height), Image.Resampling.LANCZOS)
                return im_r
            except Exception:
                return out_rgb

        # 第一步：无论人物还是静物，统一用常驻 LaMa 先执行像素级主体预擦除垫底，彻底切断扩散模型留人/留原鞋/抠白边路径
        lama_im_comp: Image.Image | None = None
        lama_bytes = b""
        lama_valid = False
        lama_max_ratio = float(os.environ.get("FAST_VISION_LAMA_MAX_RATIO", "0.035"))
        if mask_ratio >= 0.002:
            img_np_base = rgb_768.astype(np.float32) / 255.0
            mk_np_base = (mask_768 > 127).astype(np.float32)
            with self.lama_lock, torch.inference_mode():
                try:
                    img_t = torch.from_numpy(img_np_base).permute(2, 0, 1).unsqueeze(0).to(self.lama_device)
                    mk_t = torch.from_numpy(mk_np_base).unsqueeze(0).unsqueeze(0).to(self.lama_device)
                    out_t = self.lama(img_t, mk_t)
                except Exception as lama_run_exc:
                    if self.lama_device != "cpu":
                        print(f"[WARN] LaMa runtime error on {self.lama_device} ({lama_run_exc}), migrating big-lama.pt to CPU...", flush=True)
                        self.lama = torch.jit.load(str(MODELS_DIR / "big-lama.pt"), map_location="cpu").eval()
                        self.lama_device = "cpu"
                        img_t = torch.from_numpy(img_np_base).permute(2, 0, 1).unsqueeze(0)
                        mk_t = torch.from_numpy(mk_np_base).unsqueeze(0).unsqueeze(0)
                        out_t = self.lama(img_t, mk_t)
                    else:
                        raise
            lama_np_768 = np.clip(out_t[0].permute(1, 2, 0).detach().cpu().numpy() * 255.0, 0, 255).astype(np.uint8)
            lama_im_comp, _ = _composite_back_im(lama_np_768, mask_768, dilate_k=1)
            ok_pure, reason = check_env_sheet_purity(lama_im_comp, expect_indoor=expect_indoor, lighting_tag=lighting_tag)
            ok_rem = True
            if ok_pure:
                ok_rem, reason = self._check_env_no_subject_remnant(lama_im_comp, mask_768, sm_req)
            lama_valid = bool(ok_pure and ok_rem)
            if lama_valid and ((not sm_req and mask_ratio <= lama_max_ratio) or (sm_req == "handheld" and mask_ratio <= min(lama_max_ratio, 0.14))):
                return _encode_env_jpeg(lama_im_comp)
            if not lama_valid:
                print(f"[ENV_LAMA_FALLBACK] ratio={mask_ratio:.3f} reason={reason} -> refining with {self.backend}", flush=True)

        # 第二步：对 FLUX.2-klein-9B 默认彻底关闭局部回贴（除非显式设 FAST_VISION_FLUX2_COMPOSITE=1），整帧输出杜绝人形贴纸洞
        use_flux2_scene = self.scene_pipe is not None
        allow_flux2_comp = os.environ.get("FAST_VISION_FLUX2_COMPOSITE", "0").strip() == "1"
        can_composite = ((not use_flux2_scene) or allow_flux2_comp) and (
            ((not sm_req) and 0.005 <= mask_ratio <= 0.16)
            or (sm_req == "handheld" and 0.005 <= mask_ratio <= 0.20)
        )
        if use_flux2_scene or self.backend == "qwen_image_21":
            if can_composite:
                gen_w, gen_h = 768, 1024
            else:
                raw_full_res = os.environ.get("FAST_VISION_ENV_FULL_RES", "1056x1408").strip().lower()
                try:
                    fw_s, fh_s = raw_full_res.split("x", 1)
                    gen_w, gen_h = int(fw_s), int(fh_s)
                except Exception:
                    gen_w, gen_h = 1056, 1408
                gen_w = max(256, int(round(gen_w / 16)) * 16)
                gen_h = max(256, int(round(gen_h / 16)) * 16)
        else:
            gen_w, gen_h = 1152, 1536

        if lama_im_comp is not None:
            ref_in = lama_im_comp.convert("RGB").resize((gen_w, gen_h), Image.Resampling.LANCZOS)
        else:
            ref_in = Image.fromarray(rgb_2k, mode="RGB").resize((gen_w, gen_h), Image.Resampling.LANCZOS)

        raw_p = re.sub(r"\[STILLLIFE_(?:TABLETOP|HANDHELD)\]", "", (prompt or "")).strip()
        if use_flux2_scene:
            if sm_req == "handheld":
                base_env_prompt = FLUX2_ENV_PROMPT_HANDHELD
            elif sm_req == "tabletop_props":
                base_env_prompt = FLUX2_ENV_PROMPT_TABLETOP
            elif expect_indoor is True:
                base_env_prompt = FLUX2_ENV_PROMPT_INDOOR
            else:
                base_env_prompt = FLUX2_ENV_PROMPT_OUTDOOR
        elif self.backend == "qwen_image_21":
            if sm_req == "handheld":
                base_env_prompt = (
                    "自然修复图1中央修补区域的背景环境与景深虚化纹理，使其与周围墙面、地面或天空光影色彩完全融为一体。"
                    "保持原环境色调、镜头虚化与视角不变，画面空旷无人手、无商品、无文字水印、无白边。"
                )
            elif sm_req == "tabletop_props":
                base_env_prompt = (
                    "自然修复图1中修补区域的原有桌面、台面、毯面或地面材质肌理与漫射光影，严格延续周围原有的材质纹理与颜色（绝不凭空改变原有台面或织物地面材质），"
                    "并将画面中的主商品、品牌包装盒、商标图案（如对勾/三道杠/字母标）与全部文字彻底擦除干净，保持空旷纯净的无商品无品牌实景底板。"
                )
            else:
                space_hint = "室内空间" if expect_indoor is True else "户外实景"
                base_env_prompt = (
                    f"自然修复图1中修补区域的{space_hint}地面、墙面、栏杆与环境肌理，保持与周围原有建筑地面材质、透视直线及自然光影完全连续一致，"
                    "绝不改变原有墙地面材质与色调，画面空旷无人物、无商品、无投影残影、无文字水印、无白边。"
                )
        elif sm_req == "handheld":
            base_env_prompt = (
                "Edit <Picture 1> to seamlessly refine the inpainted central region so the behind-the-hand background (wall, fence, sky, floor, or blurred room) "
                "matches the exact lighting, blur depth, color, and perspective of the surrounding photo. "
                "STRICTLY DO NOT invent or add any new table, boxes, calendars, cups, hands, or products. "
                "Single continuous 3:4 full-frame empty photograph, ZERO white border strips."
            )
        elif sm_req == "tabletop_props":
            base_env_prompt = (
                "Refine <Picture 1> into a realistic clean tabletop placement background matching the exact lighting, camera perspective, table/desk surface, and room of <Picture 1>. "
                "Seamlessly blend the bare table surface spot in the center with zero hero product or human hand, "
                "AND scrub/blank out ALL brand names, model codes, barcodes, readable text, and printed product illustrations on any packaging box or card into clean unprinted solid matte surfaces. "
                "Single continuous 3:4 full-frame realistic photograph, ZERO text/brands, ZERO white border strips."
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
                    f"Refine and seamlessly restore the occluded/inpainted region of <Picture 1> into a {scene_desc} matching the exact lighting, color temperature, wall/ground materials, and camera perspective of <Picture 1>. "
                    "Keep every original wall, fence/rail, signboard, building, tree, and pavement identical in color, surface material, and continuous straight geometry, with ZERO people, products, or shadows. "
                    "Single continuous 3:4 full-frame empty photograph, ZERO white border strips."
                )

        if sm_req == "handheld":
            vlm_env_qc = (
                "Left image = original handheld photo; Right image = cleaned background with hand and product removed. "
                "Check STRICTLY: (1) HAND & PRODUCT REMOVED: Are the human hand, fingers, wrist, and held product completely removed? "
                "(2) AUTHENTIC BACKDROP & NO HALLUCINATION: Does the right image show ONLY the natural behind-the-hand background, with ZERO invented boxes/calendars/cups/text? "
                'Return strict JSON ONLY: {"pass": true|false, "fix": "short English repair instruction if false"}.'
            )
        elif sm_req == "tabletop_props":
            vlm_env_qc = (
                "Left image = original tabletop photo; Right image = cleaned tabletop placement background. "
                "Check STRICTLY: (1) HERO REMOVED: Are the foreground primary hero product (shoes/garments/electronics) and any hands completely removed leaving an open spot on the surface? "
                "(2) ZERO BRANDS/BOXES/LOGOS: Are ALL brand logos (Nike Swoosh, Adidas stripes, letters, icons), barcodes, and prominent branded shoeboxes/packaging boxes erased? "
                "(3) NATURAL SURFACE CONSISTENCY: Does the filled area match the original table, mat, carpet, or ground material naturally without unrequested wood substitution or smear patches? "
                'Return strict JSON ONLY: {"pass": true|false, "fix": "short English repair instruction if false"}.'
            )
        else:
            vlm_env_qc = (
                "Left image = original photo with person/hand/object; Right image = cleaned empty background photo. "
                "Check ALL 3 rules strictly: (1) SUBJECT REMOVED: Are ALL people, limbs, hands, garments, shoes, backpacks, and foreground shadows completely removed in the right image? "
                "(2) GEOMETRY INTACT: Are fences/rails, wall lines, sign boards, trees, and ground pavement smooth, straight, continuous, and free of warped/broken gaps or ghost patches? "
                "(3) MATERIAL FIDELITY: Does the background retain the SAME surface material and color as the left photo? "
                'Return strict JSON ONLY: {"pass": true|false, "fix": "short specific English repair instruction if false"}.'
            )

        cur_env_prompt = base_env_prompt
        last_im: Image.Image | None = None
        last_reason = "unknown"
        qwen_fallback_prompt = (
            "自然修复图1中修补区域的原有墙面、地面、栏杆、桌面或环境肌理，保持与周围原有材质、透视直线及自然光影完全连续一致，"
            "绝不改变原有材质与色调，画面空旷无人物、无商品、无投影残影、无文字水印、无白边。"
        )
        for attempt in range(2):
            gen = torch.Generator().manual_seed(int(seed) + attempt)
            # 当同时常驻 Qwen2.1 与 FLUX2（如 >=48GB 卡）时，重试阶段或超大遮挡自动借力 Qwen2.1 精修复杂透视，避免 phase-swap 抖动
            use_qwen_rescue = (
                use_flux2_scene
                and self.scene_co_resident
                and self.backend == "qwen_image_21"
                and (attempt >= 1 or mask_ratio > 0.45)
            )
            if use_flux2_scene and not use_qwen_rescue:
                f2_steps = self.flux2_steps if attempt == 0 else self.flux2_retry_steps
                out_h3 = self._run_scene_flux2_stream(
                    prompt_txt=cur_env_prompt,
                    image=ref_in,
                    width=gen_w,
                    height=gen_h,
                    steps=f2_steps,
                    generator=gen,
                )
            else:
                env_stream_kwargs: dict[str, Any] = {}
                if self.backend == "qwen_image_21":
                    env_stream_kwargs["num_inference_steps"] = (
                        (self.qwen_pose_steps if can_composite else self.qwen_steps)
                        if attempt == 0
                        else self.qwen_retry_steps
                    )
                run_prompt = (
                    f"{qwen_fallback_prompt} 关键修正({last_reason})：彻底消除残留前景人物/商品轮廓、涂抹斑块与透视断裂。"
                    if use_qwen_rescue
                    else cur_env_prompt
                )
                out_h3 = self._run_h3_stream(
                    flatten_white=False,
                    prompt=run_prompt,
                    image=ref_in,
                    width=gen_w,
                    height=gen_h,
                    min_generation_area=min(gen_w, 1024),
                    generator=gen,
                    output="images",
                    **env_stream_kwargs,
                )
            out_rgb_src = np.asarray(out_h3.convert("RGB"), dtype=np.uint8)
            cand_im: Image.Image | None = None
            ok = False
            reason = "unknown"
            if can_composite:
                im_comp, seam_rsn = _composite_back_im(out_rgb_src, mask_768, dilate_k=29, check_seam=True)
                if im_comp is None:
                    print(f"[ENV_SEAM_BYPASS] ratio={mask_ratio:.3f} reason={seam_rsn} -> using seamless full-frame output", flush=True)
                else:
                    comp_ok, comp_reason = check_env_sheet_purity(im_comp, expect_indoor=expect_indoor, lighting_tag=lighting_tag)
                    if comp_ok:
                        cand_im = im_comp
                        ok = True
                        reason = "ok"
                    else:
                        reason = comp_reason
            if cand_im is None:
                cand_im = _restore_unmasked_highfreq(out_h3.convert("RGB"), mask_768)
                if cand_im.size != (width, height):
                    cand_im = cand_im.resize((width, height), Image.Resampling.LANCZOS)
                ok, reason = check_env_sheet_purity(cand_im, expect_indoor=expect_indoor, lighting_tag=lighting_tag)
            last_im = cand_im
            if ok:
                ok, reason = self._check_env_no_subject_remnant(cand_im, mask_768, sm_req)
            if not ok:
                last_reason = reason
                print(f"[ENV_H3_RETRY] attempt={attempt} gate failed: {reason}", flush=True)
                if any(tok in reason for tok in ("collage_grid", "pure_bokeh", "blurry_blank")):
                    break
                if use_flux2_scene:
                    cur_env_prompt = f"{base_env_prompt}{FLUX2_ENV_RETRY_SUFFIX}"
                else:
                    cur_env_prompt = f"{base_env_prompt} 关键修正({reason})：彻底消除残留前景人物/商品轮廓、涂抹白斑与白边。"
                continue
            cand_bytes = _encode_env_jpeg(cand_im)
            if self.vlm_enabled and (not skip_vlm) and attempt < 1:
                v_ok, v_fix = self._vlm_verify_pair(pil_rgb, cand_bytes, vlm_env_qc)
                if not v_ok:
                    last_reason = f"vlm:{v_fix or 'qc_fail'}"
                    print(f"[ENV_H3_RETRY] attempt={attempt} vlm_qc failed: {v_fix}", flush=True)
                    if use_flux2_scene:
                        cur_env_prompt = f"{base_env_prompt}{FLUX2_ENV_RETRY_SUFFIX}"
                    else:
                        cur_env_prompt = f"{base_env_prompt} 结构修正：{v_fix or '彻底擦除主体并保持建筑地面连续自然'}。"
                    continue
            return cand_bytes
        if lama_valid and lama_im_comp is not None:
            return _encode_env_jpeg(lama_im_comp)
        if os.environ.get("FAST_VISION_STRICT_406", "1").strip() != "0":
            raise UnrecoverableAssetError(f"env_gate_exhausted_2x:{last_reason}")
        if last_im is not None:
            return _encode_env_jpeg(last_im)
        return lama_bytes

    def _run_vlm_single(self, prompt: str, small_imgs: list[Image.Image], max_new_tokens: int = 512) -> str:
        proc = self.h3_pipe.processor
        te = self.h3_pipe.text_encoder
        content: list[dict[str, Any]] = [{"type": "image", "image": im} for im in small_imgs]
        content.append({"type": "text", "text": prompt})
        messages = [{"role": "user", "content": content}]
        phase_ctx = self._gpu_phase_guard("pose") if (0 < _accel_total_vram_gib() < 36.0) else contextlib.nullcontext()
        with phase_ctx, self.te_lock, torch.inference_mode():
            inputs = proc.apply_chat_template(
                messages, tokenize=True, add_generation_prompt=True, return_dict=True, return_tensors="pt"
            ).to(ACCEL_DEVICE)
            generated_ids = te.generate(**inputs, max_new_tokens=max_new_tokens, do_sample=False)
            trimmed = [out_ids[len(in_ids):] for in_ids, out_ids in zip(inputs.input_ids, generated_ids)]
            txt = proc.batch_decode(trimmed, skip_special_tokens=True, clean_up_tokenization_spaces=False)[0].strip()
            del inputs, generated_ids
        return txt

    def _vlm_batch_worker(self) -> None:
        import gc
        pending: list[tuple[str, list[Image.Image], int, Future[str]]] = []
        while True:
            try:
                low_vram_vlm = 0 < _accel_total_vram_gib() < 36.0
                max_bs = 6 if low_vram_vlm else (16 if self.backend == "qwen_image_21" else 6)
                first = pending.pop(0) if pending else self._vlm_q.get()
                collected = [first]
                deadline = time.time() + 0.04
                while len(collected) + len(pending) < max_bs:
                    while pending and len(collected) < max_bs:
                        collected.append(pending.pop(0))
                    rem = deadline - time.time()
                    if rem <= 0 or len(collected) >= max_bs:
                        break
                    try:
                        collected.append(self._vlm_q.get(timeout=rem))
                    except queue.Empty:
                        break

                first_big = first[2] > 320
                batch: list[tuple[str, list[Image.Image], int, Future[str]]] = []
                for item in collected:
                    if (item[2] > 320) == first_big and len(batch) < max_bs:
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
                batch_err_msg = ""
                texts: list[str] = []
                phase_ctx = self._gpu_phase_guard("pose") if low_vram_vlm else contextlib.nullcontext()
                try:
                    with phase_ctx, self.te_lock, torch.inference_mode():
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
                        ).to(ACCEL_DEVICE)
                        generated_ids = te.generate(**inputs, max_new_tokens=max_tok, do_sample=False)
                        trimmed = [out_ids[len(in_ids):] for in_ids, out_ids in zip(inputs.input_ids, generated_ids)]
                        texts = proc.batch_decode(trimmed, skip_special_tokens=True, clean_up_tokenization_spaces=False)
                        del inputs, generated_ids
                except Exception as batch_exc:
                    batch_err_msg = f"{type(batch_exc).__name__}: {batch_exc}"
                if not batch_err_msg:
                    for (_, _, _, fut), txt in zip(batch, texts):
                        fut.set_result(str(txt).strip())
                else:
                    print(f"[VLM-BATCH] Fallback to single due to {batch_err_msg}", flush=True)
                    if low_vram_vlm:
                        gc.collect()
                        _accel_empty_cache()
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
        vlm_max_dim = 672 if (0 < _accel_total_vram_gib() < 36.0) else 896
        small_imgs: list[Image.Image] = []
        for im in images:
            c = im.convert("RGB")
            c.thumbnail((vlm_max_dim, vlm_max_dim), Image.Resampling.LANCZOS)
            small_imgs.append(c)
        if not self._vlm_worker_started:
            return self._run_vlm_single(prompt, small_imgs, max_new_tokens)
        fut: Future[str] = Future()
        self._vlm_q.put((prompt, small_imgs, int(max_new_tokens), fut))
        return fut.result()


engine = Pro6000VisionEngine()
app = FastAPI(title="Fast Vision Pro6000 Distiller Server", version="6.3.0")


@app.on_event("startup")
def _startup() -> None:
    engine.load_all()


@app.get("/health")
def health() -> dict[str, Any]:
    return {
        "status": "ok",
        "version": app.version,
        "engine": "fast_vision_pro6000",
        "accel_type": ACCEL_TYPE,
        "backend": engine.backend,
        "scene_backend": engine.scene_backend or engine.backend,
        "scene_co_resident": engine.scene_co_resident,
        "dit_streams": engine.dit_streams,
        "scene_dit_streams": engine.scene_dit_streams,
        "qwen_steps": engine.qwen_steps,
        "qwen_pose_steps": engine.qwen_pose_steps,
        "flux2_steps": engine.flux2_steps,
        "fission_lora_ready": MULTI_ANGLE_LORA_PATH.is_file(),
        "h3_mode": engine.h3_mode,
        "gpu": _accel_device_name(),
        "vram_used_mib": _accel_used_vram_mib(),
        "vram_total_mib": _accel_total_vram_mib(),
        "vlm_enabled": engine.vlm_enabled,
        "vlm_model": ("Qwen3-VL-8B-BF16" if engine.backend == "qwen_image_21" else "Qwen3-VL-H3-NF4") if engine.vlm_enabled else "",
    }


MIN_EDIT_DIM = 64
MAX_EDIT_DIM = 4096
MAX_UPLOAD_IMAGE_BYTES = max(1024 * 1024, int(os.environ.get("VISION_MAX_UPLOAD_BYTES", str(25 * 1024 * 1024))))
MAX_VLM_SINGLE_IMAGES = max(1, int(os.environ.get("VISION_MAX_VLM_IMAGES", "16")))
MAX_VLM_BATCH_ITEMS = max(1, int(os.environ.get("VISION_MAX_VLM_BATCH", "64")))


def _verify_vision_api_token(authorization: Optional[str]) -> None:
    expected = os.environ.get("VISION_API_TOKEN", "").strip()
    if not expected:
        return
    raw = str(authorization or "").strip()
    scheme, _, token = raw.partition(" ")
    if scheme.lower() != "bearer" or not token.strip() or not hmac.compare_digest(token.strip(), expected):
        raise HTTPException(status_code=401, detail="Unauthorized: invalid or missing Bearer token.")


def _allowed_local_image_dirs() -> list[Path]:
    raw_env = os.environ.get("ALLOWED_LOCAL_IMAGE_DIRS", "").strip()
    raw_entries: list[Path] = []
    if raw_env:
        sep_pattern = r"[,:]" if os.pathsep == ":" else r"[,;]"
        for item in re.split(sep_pattern, raw_env):
            s = item.strip()
            if s:
                raw_entries.append(Path(s).expanduser())
    else:
        raw_entries.extend([
            Path.cwd(),
            WORK_DIR,
            Path(_DEFAULT_ROOT),
            Path(tempfile.gettempdir()),
        ])
        beike_data = os.environ.get("BEIKE_DATA_DIR", "").strip()
        if beike_data:
            raw_entries.append(Path(beike_data).expanduser())
    out: list[Path] = []
    seen: set[Path] = set()
    for p in raw_entries:
        try:
            resolved = p.resolve(strict=False)
        except Exception:
            continue
        if resolved not in seen:
            seen.add(resolved)
            out.append(resolved)
    return out


def _validate_local_image_path(raw_path: str) -> Path:
    cleaned = str(raw_path or "").strip()
    if not cleaned or "\x00" in cleaned:
        raise HTTPException(status_code=400, detail="Invalid local_image_path.")
    if ".." in Path(cleaned).parts:
        raise HTTPException(status_code=403, detail="Path traversal is not allowed in local_image_path.")
    cand = Path(cleaned).expanduser().resolve(strict=False)
    allowed_dirs = _allowed_local_image_dirs()
    if not any(cand.is_relative_to(base) for base in allowed_dirs):
        raise HTTPException(status_code=403, detail="local_image_path is outside allowed directories.")
    if cand.is_file():
        try:
            if cand.stat().st_size > MAX_UPLOAD_IMAGE_BYTES:
                raise HTTPException(
                    status_code=413,
                    detail=f"Local image exceeds {MAX_UPLOAD_IMAGE_BYTES} byte limit.",
                )
        except OSError:
            pass
    return cand


async def _read_upload_bounded(up: UploadFile, max_bytes: int = MAX_UPLOAD_IMAGE_BYTES) -> bytes:
    chunks: list[bytes] = []
    total = 0
    chunk_size = 1024 * 1024
    try:
        while True:
            part = await up.read(chunk_size)
            if not part:
                break
            total += len(part)
            if total > max_bytes:
                raise HTTPException(
                    status_code=413,
                    detail=f"Uploaded image exceeds {max_bytes} byte limit.",
                )
            chunks.append(part)
        return b"".join(chunks)
    except TypeError:
        raw = await up.read()
        if len(raw) > max_bytes:
            raise HTTPException(
                status_code=413,
                detail=f"Uploaded image exceeds {max_bytes} byte limit.",
            )
        return raw


def _close_pil_images(imgs: list[Image.Image]) -> None:
    for im in imgs:
        try:
            im.close()
        except Exception:
            pass


@app.get("/tasks/status")
def tasks_status(authorization: Optional[str] = Header(default=None)) -> dict[str, Any]:
    _verify_vision_api_token(authorization)
    with engine.stats_lock:
        evs = list(engine.events)
        done_cnt = engine.completed_total
        inflight = engine.inflight
    return {
        "status": "ok",
        "engine": "fast_vision_pro6000",
        "accel_type": ACCEL_TYPE,
        "gpu": _accel_device_name(),
        "current_vram_mib": _accel_used_vram_mib(),
        "total_vram_mib": _accel_total_vram_mib(),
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
    local_image_path: Optional[str] = Form(default=None),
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
    skip_vlm: Optional[str] = Form(default="0"),
    allow_large_fg: Optional[str] = Form(default="0"),
    authorization: Optional[str] = Header(default=None),
):
    _verify_vision_api_token(authorization)
    if not (MIN_EDIT_DIM <= int(width) <= MAX_EDIT_DIM) or not (MIN_EDIT_DIM <= int(height) <= MAX_EDIT_DIM):
        raise HTTPException(
            status_code=400,
            detail=f"width and height must be within [{MIN_EDIT_DIM}, {MAX_EDIT_DIM}].",
        )
    t0 = time.time()
    uploads: List[UploadFile] = []
    if image is not None:
        uploads.append(image)
    if images:
        uploads.extend([u for u in images if u is not None])
    pil_rgb: Image.Image | None = None
    if uploads:
        raw_bytes = await _read_upload_bounded(uploads[0])
        if not raw_bytes:
            raise HTTPException(status_code=400, detail="Uploaded image file is empty.")
        with Image.open(io.BytesIO(raw_bytes)) as im_in:
            pil_rgb = im_in.convert("RGB")
    elif local_image_path:
        lp = _validate_local_image_path(local_image_path)
        if not lp.is_file():
            raise HTTPException(status_code=400, detail=f"local_image_path not found: {lp}")
        with Image.open(lp) as im_in:
            pil_rgb = im_in.convert("RGB")
    if pil_rgb is None:
        raise HTTPException(status_code=400, detail="At least one reference image is required.")

    eff_mode, eff_gender, eff_scale, eff_hl, eff_indoor = _infer_mode_and_flags(
        prompt, mode, gender, shot_scale, is_headless, expect_indoor
    )
    eff_skip_vlm = (
        str(skip_vlm or "").strip().lower() in ("1", "true", "yes")
        or os.environ.get("FAST_VISION_SKIP_EDIT_VLM", "").strip().lower() in ("1", "true", "yes")
    )
    eff_allow_large_fg = str(allow_large_fg or "").strip().lower() in ("1", "true", "yes")

    with engine.stats_lock:
        engine.inflight += 1
    try:
        if eff_mode == "obj_blueprint":
            out_bytes = await asyncio.to_thread(
                engine.run_obj_blueprint, pil_rgb, eff_scale, width, height, seed, eff_skip_vlm
            )
        elif eff_mode == "env_edit":
            out_bytes = await asyncio.to_thread(
                engine.run_env_edit,
                pil_rgb,
                prompt,
                eff_indoor,
                str(lighting_tag or ""),
                seed,
                width,
                height,
                str(stilllife_mode or ""),
                eff_skip_vlm,
                eff_allow_large_fg,
            )
        else:
            out_bytes = await asyncio.to_thread(
                engine.run_pose_mannequin,
                pil_rgb,
                prompt,
                eff_gender,
                eff_scale,
                eff_hl,
                seed,
                width,
                height,
                eff_skip_vlm,
            )

        elapsed = time.time() - t0
        with engine.stats_lock:
            engine.completed_total += 1
        engine.record_event(eff_mode, f"gender={eff_gender} scale={eff_scale} skip_vlm={int(eff_skip_vlm)}", elapsed)
        resp_media = "image/jpeg" if out_bytes[:2] == b"\xff\xd8" else "image/png"
        eff_backend_hdr = (engine.scene_backend or engine.backend) if eff_mode == "env_edit" else engine.backend
        return Response(
            content=out_bytes,
            media_type=resp_media,
            headers={
                "X-Engine": "fast_vision_pro6000",
                "X-Backend": eff_backend_hdr,
                "X-Mode": eff_mode,
                "X-Skip-VLM": "1" if eff_skip_vlm else "0",
                "X-Inference-Time": f"{elapsed:.2f}s",
                "X-Payload-KB": f"{len(out_bytes) / 1024:.1f}",
            },
        )
    except UnrecoverableAssetError as exc:
        raise HTTPException(status_code=406, detail=f"UNRECOVERABLE_ASSET: {exc}") from exc
    except Exception as exc:
        if "out of memory" in str(exc).lower():
            _accel_empty_cache()
        traceback.print_exc()
        raise HTTPException(status_code=500, detail=f"{type(exc).__name__}: {exc}") from exc
    finally:
        if pil_rgb is not None:
            try:
                pil_rgb.close()
            except Exception:
                pass
        with engine.stats_lock:
            engine.inflight = max(0, engine.inflight - 1)


@app.post("/vlm")
async def vlm(
    prompt: str = Form(...),
    image: Optional[UploadFile] = File(default=None),
    images: Optional[List[UploadFile]] = File(default=None),
    local_image_path: Optional[str] = Form(default=None),
    local_image_paths: Optional[str] = Form(default=None),
    max_tokens: int = Form(default=256),
    authorization: Optional[str] = Header(default=None),
) -> dict[str, Any]:
    _verify_vision_api_token(authorization)
    uploads: List[UploadFile] = []
    if image is not None:
        uploads.append(image)
    if images:
        uploads.extend([u for u in images if u is not None])
    if len(uploads) > MAX_VLM_SINGLE_IMAGES:
        raise HTTPException(
            status_code=400,
            detail=f"Too many images for /vlm (max {MAX_VLM_SINGLE_IMAGES}).",
        )
    pil_imgs: list[Image.Image] = []
    try:
        for u in uploads:
            b = await _read_upload_bounded(u)
            if b:
                with Image.open(io.BytesIO(b)) as im:
                    pil_imgs.append(im.convert("RGB"))
        if not pil_imgs:
            path_cands: list[str] = []
            if local_image_path:
                path_cands.append(str(local_image_path).strip())
            if local_image_paths:
                try:
                    arr_p = json.loads(local_image_paths)
                    if isinstance(arr_p, list):
                        path_cands.extend(str(x).strip() for x in arr_p if str(x).strip())
                except Exception:
                    pass
            if len(path_cands) > MAX_VLM_SINGLE_IMAGES:
                raise HTTPException(
                    status_code=400,
                    detail=f"Too many local_image_paths for /vlm (max {MAX_VLM_SINGLE_IMAGES}).",
                )
            for ps in path_cands:
                lp = _validate_local_image_path(ps)
                if lp.is_file():
                    with Image.open(lp) as im:
                        pil_imgs.append(im.convert("RGB"))
        if not pil_imgs:
            raise HTTPException(status_code=400, detail="Missing image.")
        eff_tok = max(16, min(2048, int(max_tokens or 256)))
        t0 = time.time()
        with engine.stats_lock:
            engine.inflight += 1
        try:
            txt = await asyncio.to_thread(engine.run_vlm_chat, prompt, pil_imgs, eff_tok)
            engine.record_event("vlm", f"items={len(pil_imgs)} tok={eff_tok}", time.time() - t0)
            return {"text": txt}
        finally:
            with engine.stats_lock:
                engine.inflight = max(0, engine.inflight - 1)
    finally:
        _close_pil_images(pil_imgs)


@app.post("/vlm_batch")
async def vlm_batch(
    prompts: Optional[str] = Form(default=None),
    prompt: Optional[str] = Form(default=None),
    images: Optional[List[UploadFile]] = File(default=None),
    local_image_paths: Optional[str] = Form(default=None),
    max_tokens: int = Form(default=256),
    authorization: Optional[str] = Header(default=None),
) -> dict[str, Any]:
    _verify_vision_api_token(authorization)
    p_text = (prompts or prompt or "").strip()
    local_paths: list[str] = []
    if local_image_paths:
        try:
            arr_p = json.loads(local_image_paths)
            if isinstance(arr_p, list):
                local_paths = [str(x).strip() for x in arr_p]
        except Exception:
            local_paths = []
    total_items = len(images or []) or len(local_paths)
    if not p_text or total_items == 0:
        raise HTTPException(status_code=400, detail="Missing prompt or images.")
    if total_items > MAX_VLM_BATCH_ITEMS:
        raise HTTPException(
            status_code=400,
            detail=f"Batch size {total_items} exceeds limit ({MAX_VLM_BATCH_ITEMS}).",
        )
    per_image_prompts: list[str] | None = None
    if p_text.startswith("["):
        try:
            parsed = json.loads(p_text)
            if isinstance(parsed, list):
                per_image_prompts = [str(x) for x in parsed]
        except Exception:
            per_image_prompts = None

    parsed_items: list[tuple[int, str, Image.Image]] = []
    texts: list[str] = [""] * total_items
    try:
        if images:
            for idx, u in enumerate(images):
                b = await _read_upload_bounded(u)
                if not b:
                    continue
                cur_prompt = (
                    per_image_prompts[idx]
                    if (per_image_prompts is not None and idx < len(per_image_prompts))
                    else (per_image_prompts[-1] if per_image_prompts else p_text)
                )
                with Image.open(io.BytesIO(b)) as im:
                    parsed_items.append((idx, cur_prompt, im.convert("RGB")))
        else:
            for idx, ps in enumerate(local_paths):
                lp = _validate_local_image_path(ps)
                if not lp.is_file():
                    continue
                cur_prompt = (
                    per_image_prompts[idx]
                    if (per_image_prompts is not None and idx < len(per_image_prompts))
                    else (per_image_prompts[-1] if per_image_prompts else p_text)
                )
                with Image.open(lp) as im:
                    parsed_items.append((idx, cur_prompt, im.convert("RGB")))
        if parsed_items:
            eff_tok = max(16, min(2048, int(max_tokens or 256)))
            t0 = time.time()
            inflight_inc = len(parsed_items)
            with engine.stats_lock:
                engine.inflight += inflight_inc
            try:
                results = await asyncio.gather(
                    *(asyncio.to_thread(engine.run_vlm_chat, cur_p, [im_rgb], eff_tok) for _, cur_p, im_rgb in parsed_items)
                )
                for (idx, _, _), txt in zip(parsed_items, results):
                    texts[idx] = txt
                engine.record_event("vlm", f"batch={len(parsed_items)} tok={eff_tok}", time.time() - t0)
            finally:
                with engine.stats_lock:
                    engine.inflight = max(0, engine.inflight - inflight_inc)
        return {"texts": texts}
    finally:
        _close_pil_images([im_rgb for _, _, im_rgb in parsed_items])
