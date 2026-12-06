#!/usr/bin/env python3
"""
Google Colab 云端极速视觉清洗服务端部署脚本 (setup_colab_server.py)

职责（幂等、断点续传，运行在 Colab 云端 `/content`）：
1. 检查或安装运行所需 Python 依赖（`transformers>=5.17`, `diffusers@main`, `ultralytics`, `rapidocr_onnxruntime` 等）；
2. 开启 `HF_HUB_ENABLE_HF_TRANSFER=1` 并行下载全套权重至 `/content` NVMe 本地盘（存在即跳过）：
   - `Qwen/Qwen-Image-2.1-Turbo`（HuggingFace 失败自动回退 ModelScope）
   - `ZhengPeng7/BiRefNet`
   - `yolo11x-seg.pt` / `yolo11x-pose.pt`
   - `big-lama.pt`
3. 后台常驻启动 `uvicorn fast_vision_server:app --host 127.0.0.1 --port 6006 --workers 1`，
   等待 `/health` 与 `/vlm` 双双返回 `200 OK` 后退出。
"""

from __future__ import annotations

import importlib
import io
import json
import os
import shutil
import signal
import subprocess
import sys
import time
import urllib.request
from pathlib import Path

from PIL import Image

CONTENT_ROOT = Path(os.environ.get("FAST_VISION_ROOT", "/content"))
WORK_DIR = CONTENT_ROOT / "fast_distill"
MODELS_DIR = WORK_DIR / "models"
YOLO_DIR = MODELS_DIR / "yolo11"
BIREF_DIR = MODELS_DIR / "BiRefNet"
LAMA_PT = MODELS_DIR / "big-lama.pt"
QWEN_DIR = CONTENT_ROOT / "models" / "Qwen-Image-2.1-Turbo"
LOGS_DIR = CONTENT_ROOT / "logs"

HF_CACHE = CONTENT_ROOT / ".cache" / "hf"
TORCH_CACHE = CONTENT_ROOT / ".cache" / "torch"
MS_CACHE = CONTENT_ROOT / ".cache" / "modelscope"
YOLO_CACHE = CONTENT_ROOT / ".cache" / "ultralytics"


def _ensure_dirs() -> None:
    for d in (WORK_DIR, MODELS_DIR, YOLO_DIR, BIREF_DIR, QWEN_DIR.parent, LOGS_DIR, HF_CACHE, TORCH_CACHE, MS_CACHE, YOLO_CACHE):
        d.mkdir(parents=True, exist_ok=True)


def _need_python_deps() -> bool:
    checks = [
        ("transformers", (5, 17)),
        ("diffusers", "QwenImage21Pipeline"),
        ("fastapi", None),
        ("uvicorn", None),
        ("ultralytics", None),
        ("rapidocr_onnxruntime", None),
        ("kornia", None),
        ("bitsandbytes", None),
        ("hf_transfer", None),
        ("timm", None),
        ("einops", None),
        ("multipart", None),
    ]
    for mod_name, cond in checks:
        try:
            mod = importlib.import_module(mod_name)
        except Exception:
            return True
        if isinstance(cond, tuple):
            ver = str(getattr(mod, "__version__", "0.0")).split("+")[0]
            nums = [int(p) for p in ver.split(".")[:2] if p.isdigit()]
            if len(nums) < 2 or tuple(nums[:2]) < cond:
                return True
        elif isinstance(cond, str) and not hasattr(mod, cond):
            return True
    return False


def install_deps() -> None:
    if not _need_python_deps():
        print("[1/4] Python 依赖已满足 QwenImage21Pipeline + fast_vision_server 要求，跳过 pip 安装。", flush=True)
        return
    pkgs = [
        "transformers>=5.17",
        "git+https://github.com/huggingface/diffusers",
        "accelerate",
        "fastapi",
        "uvicorn[standard]",
        "python-multipart",
        "ultralytics",
        "rapidocr_onnxruntime",
        "kornia",
        "bitsandbytes",
        "hf_transfer",
        "timm",
        "einops",
        "pillow",
        "opencv-python-headless",
        "safetensors",
        "huggingface_hub",
    ]
    print("[1/4] 正在升级/安装 Colab 云端推理依赖...", flush=True)
    subprocess.check_call([sys.executable, "-m", "pip", "install", "-q", "-U", *pkgs])
    print("[OK] Python 依赖安装完成。", flush=True)


def _download_file(url: str, dst: Path) -> None:
    if dst.is_file() and dst.stat().st_size > 1_000_000:
        print(f"  [SKIP] 已存在 {dst.name} ({dst.stat().st_size / 1024**2:.1f} MiB)", flush=True)
        return
    dst.parent.mkdir(parents=True, exist_ok=True)
    tmp = dst.with_suffix(dst.suffix + ".part")
    print(f"  [DL] {url} -> {dst}", flush=True)
    req = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
    with urllib.request.urlopen(req, timeout=180) as resp, tmp.open("wb") as out:
        shutil.copyfileobj(resp, out, length=1024 * 1024)
    if tmp.stat().st_size < 1_000_000:
        raise RuntimeError(f"Downloaded file too small: {dst} ({tmp.stat().st_size} bytes)")
    tmp.replace(dst)
    print(f"  [OK] {dst.name} ({dst.stat().st_size / 1024**2:.1f} MiB)", flush=True)


def download_weights() -> None:
    print("[2/4] 下载/校验全套视觉清洗权重至 /content ...", flush=True)
    os.environ["HF_HOME"] = str(HF_CACHE)
    os.environ["HF_HUB_ENABLE_HF_TRANSFER"] = "1"
    from huggingface_hub import snapshot_download

    # 1) YOLO11x + LaMa
    _download_file(
        "https://github.com/ultralytics/assets/releases/download/v8.3.0/yolo11x-seg.pt",
        YOLO_DIR / "yolo11x-seg.pt",
    )
    _download_file(
        "https://github.com/ultralytics/assets/releases/download/v8.3.0/yolo11x-pose.pt",
        YOLO_DIR / "yolo11x-pose.pt",
    )
    _download_file(
        "https://github.com/enesmsahin/simple-lama-inpainting/releases/download/v0.1.0/big-lama.pt",
        LAMA_PT,
    )

    # 2) BiRefNet
    if (BIREF_DIR / "config.json").is_file() and (
        any(BIREF_DIR.glob("*.safetensors")) or any(BIREF_DIR.glob("*.bin"))
    ):
        print(f"  [SKIP] 已存在 BiRefNet ({BIREF_DIR})", flush=True)
    else:
        print("  [DL] ZhengPeng7/BiRefNet ...", flush=True)
        snapshot_download(repo_id="ZhengPeng7/BiRefNet", local_dir=str(BIREF_DIR))

    # 3) Qwen/Qwen-Image-2.1-Turbo
    if (QWEN_DIR / "model_index.json").is_file():
        print(f"  [SKIP] 已存在 {QWEN_DIR.name} ({QWEN_DIR})", flush=True)
    else:
        print("  [DL] Qwen/Qwen-Image-2.1-Turbo (HuggingFace hf_transfer) ...", flush=True)
        try:
            snapshot_download(repo_id="Qwen/Qwen-Image-2.1-Turbo", local_dir=str(QWEN_DIR))
        except Exception as hf_exc:
            print(f"  [WARN] HuggingFace 下载失败 ({hf_exc})，回退 ModelScope ...", flush=True)
            subprocess.check_call([sys.executable, "-m", "pip", "install", "-q", "-U", "modelscope"])
            from modelscope.hub.snapshot_download import snapshot_download as ms_snapshot_download
            ms_snapshot_download("Qwen/Qwen-Image-2.1-Turbo", local_dir=str(QWEN_DIR))

    assert (QWEN_DIR / "model_index.json").is_file(), f"Missing model_index.json in {QWEN_DIR}"
    print("[OK] 全部模型权重就绪。", flush=True)


def _kill_existing_server() -> None:
    pid_file = LOGS_DIR / "uvicorn_6006.pid"
    if pid_file.is_file():
        try:
            old_pid = int(pid_file.read_text().strip())
            os.kill(old_pid, signal.SIGTERM)
            time.sleep(1.5)
        except Exception:
            pass
    subprocess.run(["pkill", "-f", "uvicorn .*--port 6006"], check=False)
    time.sleep(1.0)


def start_server() -> None:
    srv_py = WORK_DIR / "fast_vision_server.py"
    assert srv_py.is_file(), f"Missing {srv_py}"
    _kill_existing_server()

    log_path = LOGS_DIR / "api.log"
    pid_file = LOGS_DIR / "uvicorn_6006.pid"
    env = dict(os.environ)
    env["FAST_VISION_ROOT"] = str(CONTENT_ROOT)
    env["FAST_VISION_WORK_DIR"] = str(WORK_DIR)
    env["FAST_VISION_MODELS_DIR"] = str(MODELS_DIR)
    env["QWEN_IMAGE_MODEL_PATH"] = str(QWEN_DIR)
    env["FAST_VISION_MODEL_BACKEND"] = os.environ.get("FAST_VISION_MODEL_BACKEND", "qwen_image_21")
    env["HF_HOME"] = str(HF_CACHE)
    env["TORCH_HOME"] = str(TORCH_CACHE)
    env["MODELSCOPE_CACHE"] = str(MS_CACHE)
    env["YOLO_CONFIG_DIR"] = str(YOLO_CACHE)
    env["PYTORCH_CUDA_ALLOC_CONF"] = "expandable_segments:True"
    env["HF_HUB_OFFLINE"] = "1"
    env["TRANSFORMERS_OFFLINE"] = "1"

    print(f"[3/4] 后台启动 fast_vision_server :6006 (log={log_path}) ...", flush=True)
    with log_path.open("ab") as lf:
        proc = subprocess.Popen(
            [
                sys.executable, "-m", "uvicorn",
                "fast_vision_server:app",
                "--host", "127.0.0.1",
                "--port", "6006",
                "--workers", "1",
            ],
            cwd=str(WORK_DIR),
            env=env,
            stdin=subprocess.DEVNULL,
            stdout=lf,
            stderr=subprocess.STDOUT,
            start_new_session=True,
            close_fds=True,
        )
    pid_file.write_text(f"{proc.pid}\n", encoding="utf-8")

    # 轮询 /health（最高 300s 覆盖首次冷加载）
    health_data = None
    for i in range(150):
        try:
            with urllib.request.urlopen("http://127.0.0.1:6006/health", timeout=3) as r:
                health_data = json.loads(r.read().decode("utf-8"))
            print(f"[OK] /health 200 OK ({i*2}s): {json.dumps(health_data, ensure_ascii=False)}", flush=True)
            break
        except Exception:
            if proc.poll() is not None:
                tail = "\n".join(log_path.read_text(encoding="utf-8", errors="ignore").splitlines()[-60:])
                raise RuntimeError(f"uvicorn exited prematurely (rc={proc.returncode}):\n{tail}")
            time.sleep(2.0)
    else:
        tail = "\n".join(log_path.read_text(encoding="utf-8", errors="ignore").splitlines()[-60:])
        raise TimeoutError(f"fast_vision_server /health timeout after 300s:\n{tail}")

    # 验证 /vlm
    print("[4/4] 探测 /vlm 端点可用性 ...", flush=True)
    buf = io.BytesIO()
    Image.new("RGB", (256, 256), (245, 245, 245)).save(buf, format="JPEG", quality=90)
    boundary = "----ColabVlmBoundary7MA4YWxkTrZu0gW"
    parts = [
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"prompt\"\r\n\r\nReturn strictly JSON: {{\"ok\": true}}".encode("utf-8"),
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"max_tokens\"\r\n\r\n32".encode("utf-8"),
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"image\"; filename=\"probe.jpg\"\r\nContent-Type: image/jpeg\r\n\r\n".encode("utf-8") + buf.getvalue(),
        f"--{boundary}--\r\n".encode("utf-8"),
    ]
    body = b"\r\n".join(parts)
    req = urllib.request.Request(
        "http://127.0.0.1:6006/vlm",
        data=body,
        headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=60) as resp:
        vlm_res = resp.read().decode("utf-8", errors="ignore")
    print(f"[OK] /vlm 200 OK: {vlm_res[:240]}", flush=True)


def main() -> None:
    _ensure_dirs()
    install_deps()
    download_weights()
    start_server()


if __name__ == "__main__":
    main()
