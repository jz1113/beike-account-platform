#!/usr/bin/env bash
set -euo pipefail

# 在 RTX PRO 6000 数据盘 (/root/autodl-tmp) 部署 Qwen-Image-2.1-Turbo 推理环境与权重
# 严禁将缓存或模型权重写入 30GB 系统盘！
# 用法：bash setup_qwen_image21_pro6000.sh [可选模型ID，默认 Qwen/Qwen-Image-2.1-Turbo]

export PATH="/root/miniconda3/bin:$PATH"
export HF_HOME="/root/autodl-tmp/.cache/hf"
export TORCH_HOME="/root/autodl-tmp/.cache/torch"
export MODELSCOPE_CACHE="/root/autodl-tmp/.cache/modelscope"
export PIP_CACHE_DIR="/root/autodl-tmp/.cache/pip"
export TMPDIR="/root/autodl-tmp/.cache/tmp"

MODEL_ID="${1:-Qwen/Qwen-Image-2.1-Turbo}"
MODEL_BASENAME="$(basename "${MODEL_ID}")"
TARGET_DIR="/root/autodl-tmp/models/${MODEL_BASENAME}"

mkdir -p "${HF_HOME}" "${TORCH_HOME}" "${MODELSCOPE_CACHE}" "${PIP_CACHE_DIR}" "${TMPDIR}" /root/autodl-tmp/models

echo "[1/3] 检查并升级 diffusers / transformers>=5.17 / modelscope ..."
python3 - <<'PY'
import importlib, subprocess, sys

def need_upgrade():
    try:
        import transformers
        parts = [int(x) for x in transformers.__version__.split(".")[:2] if x.isdigit()]
        if len(parts) >= 2 and (parts[0], parts[1]) < (5, 17):
            return True
    except Exception:
        return True
    try:
        diffusers = importlib.import_module("diffusers")
        if not hasattr(diffusers, "QwenImage21Pipeline"):
            return True
    except Exception:
        return True
    try:
        importlib.import_module("modelscope")
    except Exception:
        return True
    return False

if need_upgrade():
    pkgs = [
        "transformers>=5.17",
        "git+https://github.com/huggingface/diffusers",
        "accelerate",
        "modelscope",
        "pillow",
    ]
    print("[PIP] Installing/upgrading:", " ".join(pkgs), flush=True)
    subprocess.check_call([sys.executable, "-m", "pip", "install", "-U", *pkgs])
else:
    print("[OK] Python dependencies already satisfy QwenImage21Pipeline.", flush=True)
PY

echo "[2/3] 从 ModelScope 下载 ${MODEL_ID} 至 ${TARGET_DIR} ..."
if [[ -f "${TARGET_DIR}/model_index.json" ]]; then
  echo "[SKIP] 检测到已有模型目录 ${TARGET_DIR}，校验补全缺失文件..."
fi
modelscope download --model "${MODEL_ID}" --local_dir "${TARGET_DIR}"

echo "[3/3] 校验权重与管线导入 ..."
python3 - "${TARGET_DIR}" <<'PY'
import sys
from pathlib import Path
from diffusers import QwenImage21Pipeline

p = Path(sys.argv[1])
assert (p / "model_index.json").is_file(), f"Missing model_index.json in {p}"
print(f"[READY] {QwenImage21Pipeline.__name__} verified for {p}")
PY
