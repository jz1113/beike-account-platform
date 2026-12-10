#!/usr/bin/env python3
"""本机 Apple Silicon (MLX) 轻量 VLM HTTP 适配服务。

100% 兼容 `distiller_core` / `v4_common.py` / `fast_vision_server.py` 的
`/health`、`/tasks/status`、`/vlm`、`/vlm_batch` 协议契约，默认监听
`127.0.0.1:18777`，可直接配合 `distiller_tool.py distill-dynamic --step analyze --vlm-url http://127.0.0.1:18777` 使用。
"""

from __future__ import annotations

import argparse
import asyncio
import collections
import contextlib
import gc
import hmac
import io
import json
import os
import re
import resource
import sys
import tempfile
import threading
import time
from pathlib import Path
from typing import Any, List, Optional

import mlx.core as mx
import uvicorn
from fastapi import FastAPI, File, Form, Header, HTTPException, UploadFile
from mlx_vlm import generate, load
from mlx_vlm.prompt_utils import apply_chat_template
from mlx_vlm.utils import load_config
from PIL import Image

DEFAULT_MODEL_DIR = str(
    Path.home() / ".cache" / "jd-seed-asset-distiller" / "Qwen3-VL-4B-Instruct-4bit"
)
DEFAULT_HOST = "127.0.0.1"
DEFAULT_PORT = 18777
DEFAULT_MAX_SIDE = 1024
MAX_UPLOAD_IMAGE_BYTES = max(1024 * 1024, int(os.environ.get("VISION_MAX_UPLOAD_BYTES", str(25 * 1024 * 1024))))
MAX_VLM_SINGLE_IMAGES = max(1, int(os.environ.get("VISION_MAX_VLM_IMAGES", "16")))
MAX_VLM_BATCH_ITEMS = max(1, int(os.environ.get("VISION_MAX_VLM_BATCH", "64")))


def _current_rss_mib() -> float:
    """获取当前进程真实物理内存占用（MiB，macOS ru_maxrss 单位为字节）。"""
    try:
        rss_bytes = int(resource.getrusage(resource.RUSAGE_SELF).ru_maxrss)
        # macOS 上 ru_maxrss 为 bytes；Linux 上为 KiB
        if sys.platform == "darwin":
            return round(rss_bytes / (1024.0 * 1024.0), 1)
        return round(rss_bytes / 1024.0, 1)
    except Exception:
        return 0.0


def _clear_mlx_cache() -> None:
    """安全释放 MLX 统一内存缓存，防止 16GB 设备长跑累积碎片。"""
    try:
        mx.clear_cache()
    except Exception:
        pass
    gc.collect()


class LocalMacVLMEngine:
    """封装 Qwen3-VL-4B-Instruct-4bit MLX 推理与并发串行锁。"""

    def __init__(self, model_dir: str, max_side: int = DEFAULT_MAX_SIDE) -> None:
        self.model_dir = str(Path(model_dir).expanduser().resolve())
        self.max_side = max(256, int(max_side or DEFAULT_MAX_SIDE))
        self.model: Any = None
        self.processor: Any = None
        self.config: dict[str, Any] = {}
        self.vlm_enabled: bool = False
        self.infer_lock = threading.Lock()
        self.stats_lock = threading.Lock()
        self.inflight: int = 0
        self.completed_total: int = 0
        self.events: collections.deque[dict[str, Any]] = collections.deque(maxlen=64)

    def load_model(self) -> None:
        """加载本地 MLX VLM 模型与处理器。"""
        model_path = Path(self.model_dir)
        if not model_path.is_dir():
            raise FileNotFoundError(f"模型目录不存在: {model_path}")
        if not (model_path / "config.json").is_file():
            raise FileNotFoundError(f"缺少 config.json: {model_path}")

        t0 = time.time()
        print(f"[INFO] 正在加载 MLX VLM 模型: {model_path} ...", flush=True)
        self.config = load_config(str(model_path))
        self.model, self.processor = load(str(model_path))
        self.vlm_enabled = True
        print(
            f"[READY] Qwen3-VL MLX 加载完成 ({time.time() - t0:.2f}s), "
            f"peak_rss={_current_rss_mib():.1f} MiB",
            flush=True,
        )

    def record_event(self, kind: str, detail: str, elapsed: float) -> None:
        """记录最近一次推理耗时与事件摘要。"""
        with self.stats_lock:
            self.events.append(
                {
                    "ts": round(time.time(), 3),
                    "kind": kind,
                    "detail": detail,
                    "elapsed_s": round(elapsed, 3),
                }
            )

    def _resize_rgb(self, im: Image.Image) -> Image.Image:
        """按 max_side 等比缩略图像至 RGB，控制统一内存峰值。"""
        rgb = im.convert("RGB")
        if max(rgb.size) > self.max_side:
            rgb.thumbnail((self.max_side, self.max_side), Image.Resampling.LANCZOS)
        return rgb

    def run_vlm_chat(
        self,
        prompt: str,
        images: list[Image.Image],
        max_new_tokens: int = 256,
        temperature: float = 0.0,
    ) -> str:
        """加锁串行执行单次多模态推理，避免 Metal GPU 并发竞争导致 OOM。"""
        if not self.vlm_enabled or self.model is None or self.processor is None:
            raise HTTPException(status_code=503, detail="Local MLX VLM is not loaded.")

        prepared_imgs = [self._resize_rgb(im) for im in images]
        eff_tok = max(16, min(2048, int(max_new_tokens or 256)))
        eff_temp = max(0.0, float(temperature or 0.0))

        try:
            with self.infer_lock:
                formatted = apply_chat_template(
                    self.processor,
                    self.config,
                    str(prompt or ""),
                    num_images=len(prepared_imgs),
                )
                res = generate(
                    self.model,
                    self.processor,
                    formatted,
                    image=prepared_imgs,
                    max_tokens=eff_tok,
                    temperature=eff_temp,
                    verbose=False,
                )
                text = str(getattr(res, "text", "") or "").strip()
                _clear_mlx_cache()
                return text
        finally:
            _close_pil_images(prepared_imgs)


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
            Path.home() / ".cache" / "jd-seed-asset-distiller",
            Path(tempfile.gettempdir()),
        ])
        for env_key in ("BEIKE_DATA_DIR", "FAST_VISION_WORK_DIR", "FAST_VISION_ROOT"):
            val = os.environ.get(env_key, "").strip()
            if val:
                raw_entries.append(Path(val).expanduser())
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


async def _load_images_from_request(
    uploads: list[UploadFile],
    local_image_path: str | None = None,
    local_image_paths: str | None = None,
) -> list[Image.Image]:
    """统一解析表单上传图片或本地路径列表，返回 RGB Image 列表。"""
    if len(uploads) > MAX_VLM_SINGLE_IMAGES:
        raise HTTPException(
            status_code=400,
            detail=f"Too many images for /vlm (max {MAX_VLM_SINGLE_IMAGES}).",
        )
    pil_imgs: list[Image.Image] = []
    try:
        for up in uploads:
            raw = await _read_upload_bounded(up)
            if raw:
                with Image.open(io.BytesIO(raw)) as im:
                    pil_imgs.append(im.convert("RGB"))
        if pil_imgs:
            return pil_imgs

        path_cands: list[str] = []
        if local_image_path and str(local_image_path).strip():
            path_cands.append(str(local_image_path).strip())
        if local_image_paths and str(local_image_paths).strip():
            try:
                arr = json.loads(local_image_paths)
                if isinstance(arr, list):
                    path_cands.extend(str(x).strip() for x in arr if str(x).strip())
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
        return pil_imgs
    except Exception:
        _close_pil_images(pil_imgs)
        raise


def create_app(model_dir: str, max_side: int = DEFAULT_MAX_SIDE) -> FastAPI:
    """构建兼容 Fast Vision VLM 协议的 FastAPI 应用实例。"""
    engine = LocalMacVLMEngine(model_dir=model_dir, max_side=max_side)

    @contextlib.asynccontextmanager
    async def _lifespan(_app: FastAPI):
        engine.load_model()
        yield
        _clear_mlx_cache()

    app = FastAPI(
        title="Local Mac MLX VLM Server",
        version="1.0.0",
        lifespan=_lifespan,
    )
    app.state.engine = engine

    @app.get("/health")
    def health() -> dict[str, Any]:
        with engine.stats_lock:
            inflight = engine.inflight
            completed = engine.completed_total
        return {
            "status": "ok" if engine.vlm_enabled else "loading",
            "version": app.version,
            "engine": "local_mac_vlm_mlx",
            "accel_type": "mlx",
            "backend": "mlx_vlm",
            "gpu": "Apple Silicon MLX",
            "vlm_enabled": engine.vlm_enabled,
            "vlm_model": "Qwen3-VL-4B-Instruct-4bit" if engine.vlm_enabled else "",
            "model_dir": engine.model_dir,
            "inflight": inflight,
            "completed_jobs": completed,
            "rss_mib": _current_rss_mib(),
        }

    @app.get("/tasks/status")
    def tasks_status(authorization: Optional[str] = Header(default=None)) -> dict[str, Any]:
        _verify_vision_api_token(authorization)
        with engine.stats_lock:
            evs = list(engine.events)
            done_cnt = engine.completed_total
            inflight = engine.inflight
        return {
            "status": "ok" if engine.vlm_enabled else "loading",
            "engine": "local_mac_vlm_mlx",
            "accel_type": "mlx",
            "gpu": "Apple Silicon MLX",
            "queued_jobs": inflight,
            "completed_jobs": done_cnt,
            "rss_mib": _current_rss_mib(),
            "events": evs,
        }

    @app.post("/vlm")
    async def vlm(
        prompt: str = Form(...),
        image: Optional[UploadFile] = File(default=None),
        images: Optional[List[UploadFile]] = File(default=None),
        local_image_path: Optional[str] = Form(default=None),
        local_image_paths: Optional[str] = Form(default=None),
        max_tokens: Optional[int] = Form(default=None),
        max_new_tokens: Optional[int] = Form(default=None),
        temperature: float = Form(default=0.0),
        authorization: Optional[str] = Header(default=None),
    ) -> dict[str, Any]:
        _verify_vision_api_token(authorization)
        uploads: list[UploadFile] = []
        if image is not None:
            uploads.append(image)
        if images:
            uploads.extend(u for u in images if u is not None)

        pil_imgs = await _load_images_from_request(uploads, local_image_path, local_image_paths)
        try:
            if not pil_imgs:
                raise HTTPException(status_code=400, detail="Missing image.")

            eff_tok = max(16, min(2048, int(max_tokens or max_new_tokens or 256)))
            t0 = time.time()
            with engine.stats_lock:
                engine.inflight += 1
            try:
                txt = await asyncio.to_thread(
                    engine.run_vlm_chat, prompt, pil_imgs, eff_tok, temperature
                )
                elapsed = time.time() - t0
                with engine.stats_lock:
                    engine.completed_total += 1
                engine.record_event("vlm", f"items={len(pil_imgs)} tok={eff_tok}", elapsed)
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
        max_tokens: Optional[int] = Form(default=None),
        max_new_tokens: Optional[int] = Form(default=None),
        temperature: float = Form(default=0.0),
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

        def _pick_prompt(idx: int) -> str:
            if per_image_prompts is not None:
                if idx < len(per_image_prompts):
                    return per_image_prompts[idx]
                return per_image_prompts[-1] if per_image_prompts else p_text
            return p_text

        parsed_items: list[tuple[int, str, Image.Image]] = []
        texts: list[str] = [""] * total_items
        try:
            if images:
                for idx, up in enumerate(images):
                    raw = await _read_upload_bounded(up)
                    if not raw:
                        continue
                    with Image.open(io.BytesIO(raw)) as im:
                        parsed_items.append((idx, _pick_prompt(idx), im.convert("RGB")))
            else:
                for idx, ps in enumerate(local_paths):
                    lp = _validate_local_image_path(ps)
                    if not lp.is_file():
                        continue
                    with Image.open(lp) as im:
                        parsed_items.append((idx, _pick_prompt(idx), im.convert("RGB")))

            if parsed_items:
                eff_tok = max(16, min(2048, int(max_tokens or max_new_tokens or 256)))
                t0 = time.time()
                inc = len(parsed_items)
                with engine.stats_lock:
                    engine.inflight += inc
                try:
                    def _run_seq_batch() -> list[tuple[int, str]]:
                        out: list[tuple[int, str]] = []
                        for item_idx, cur_p, im_rgb in parsed_items:
                            out.append(
                                (
                                    item_idx,
                                    engine.run_vlm_chat(cur_p, [im_rgb], eff_tok, temperature),
                                )
                            )
                        return out

                    results = await asyncio.to_thread(_run_seq_batch)
                    for item_idx, txt in results:
                        texts[item_idx] = txt
                    elapsed = time.time() - t0
                    with engine.stats_lock:
                        engine.completed_total += len(results)
                    engine.record_event("vlm_batch", f"batch={len(parsed_items)} tok={eff_tok}", elapsed)
                finally:
                    with engine.stats_lock:
                        engine.inflight = max(0, engine.inflight - inc)

            return {"texts": texts}
        finally:
            _close_pil_images([im_rgb for _, _, im_rgb in parsed_items])

    return app


def main() -> None:
    """解析命令行参数并启动 Uvicorn 服务。"""
    parser = argparse.ArgumentParser(description="本机 Apple Silicon MLX VLM HTTP 适配服务")
    parser.add_argument(
        "--host",
        default=os.environ.get("MAC_VLM_HOST", DEFAULT_HOST),
        help="监听地址（默认 127.0.0.1）",
    )
    parser.add_argument(
        "--port",
        type=int,
        default=int(os.environ.get("MAC_VLM_PORT", str(DEFAULT_PORT))),
        help="监听端口（默认 18777）",
    )
    parser.add_argument(
        "--model-dir",
        default=os.environ.get("MAC_VLM_MODEL_DIR", DEFAULT_MODEL_DIR),
        help="本地 MLX 模型目录",
    )
    parser.add_argument(
        "--max-side",
        type=int,
        default=int(os.environ.get("MAC_VLM_MAX_SIDE", str(DEFAULT_MAX_SIDE))),
        help="推理前长边缩略上限（默认 1024，保护 16GB 统一内存）",
    )
    args = parser.parse_args()

    app = create_app(model_dir=args.model_dir, max_side=args.max_side)
    uvicorn.run(app, host=args.host, port=int(args.port), workers=1, log_level="info")


if __name__ == "__main__":
    main()
