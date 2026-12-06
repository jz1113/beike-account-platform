#!/usr/bin/env bash
set -euo pipefail

export PATH="/root/miniconda3/bin:$PATH"
export HF_HOME="/root/autodl-tmp/.cache/hf"
export TORCH_HOME="/root/autodl-tmp/.cache/torch"
export MODELSCOPE_CACHE="/root/autodl-tmp/.cache/modelscope"
export YOLO_CONFIG_DIR="/root/autodl-tmp/.cache/ultralytics"
export TMPDIR="/root/autodl-tmp/.cache/tmp"
export PYTORCH_CUDA_ALLOC_CONF="expandable_segments:True"
export HF_HUB_OFFLINE=1
export TRANSFORMERS_OFFLINE=1

# 自动发现 Qwen-Image-2.1-Turbo 权重：存在则启用 BF16 多流高速后端
QWEN21_TURBO_DIR="/root/autodl-tmp/models/Qwen-Image-2.1-Turbo"
QWEN21_BASE_DIR="/root/autodl-tmp/models/Qwen-Image-2.1"
if [[ -z "${FAST_VISION_MODEL_BACKEND:-}" ]]; then
  if [[ -d "${QWEN21_TURBO_DIR}" || -d "${QWEN21_BASE_DIR}" ]]; then
    export FAST_VISION_MODEL_BACKEND="qwen_image_21"
  else
    export FAST_VISION_MODEL_BACKEND="minimax_h3"
    export FAST_VISION_DIT_STREAMS="${FAST_VISION_DIT_STREAMS:-2}"
  fi
fi
if [[ -d "${QWEN21_TURBO_DIR}" ]]; then
  export QWEN_IMAGE_MODEL_PATH="${QWEN_IMAGE_MODEL_PATH:-${QWEN21_TURBO_DIR}}"
elif [[ -d "${QWEN21_BASE_DIR}" ]]; then
  export QWEN_IMAGE_MODEL_PATH="${QWEN_IMAGE_MODEL_PATH:-${QWEN21_BASE_DIR}}"
fi

mkdir -p /root/autodl-tmp/logs /root/autodl-tmp/.cache/tmp

# 停止旧 :6006 / :6007 服务与残留 qwen_api（防止旧进程偷占 31GB 显存引发 OOM）
pkill -f "[u]vicorn .*--port 600[67]" || true
pkill -f "[q]wen_api" || true
sleep 1

TOTAL_VRAM_MIB=$(nvidia-smi --query-gpu=memory.total --format=csv,noheader,nounits 2>/dev/null | head -n1 | tr -d ' ' || echo 0)
[[ -z "${TOTAL_VRAM_MIB}" ]] && TOTAL_VRAM_MIB=0
DUAL_INSTANCE="${FAST_VISION_DUAL_INSTANCE:-0}"
ENABLE_DUAL=0
if [[ "${FAST_VISION_MODEL_BACKEND}" == "qwen_image_21" && "${DUAL_INSTANCE}" == "1" && "${TOTAL_VRAM_MIB}" -ge 80000 ]]; then
  ENABLE_DUAL=1
  export FAST_VISION_DIT_STREAMS="${FAST_VISION_DIT_STREAMS:-3}"
elif [[ "${FAST_VISION_MODEL_BACKEND}" == "qwen_image_21" ]]; then
  export FAST_VISION_DIT_STREAMS="${FAST_VISION_DIT_STREAMS:-4}"
fi

cd /root/autodl-tmp/fast_distill
nohup uvicorn fast_vision_server:app --host 0.0.0.0 --port 6006 --workers 1 < /dev/null > /root/autodl-tmp/logs/api.log 2>&1 &

echo "[INFO] Waiting for http://127.0.0.1:6006/health (total_vram=${TOTAL_VRAM_MIB}MiB, dual=${ENABLE_DUAL}, streams=${FAST_VISION_DIT_STREAMS:-auto}) ..."
READY_6006=0
for i in $(seq 1 90); do
  if curl -s -f http://127.0.0.1:6006/health; then
    echo ""
    echo "[OK] fast_vision_server is UP on :6006!"
    READY_6006=1
    break
  fi
  sleep 2
done

if [[ "${READY_6006}" != "1" ]]; then
  echo "[ERR] fast_vision_server :6006 startup timed out; tailing log:"
  tail -n 50 /root/autodl-tmp/logs/api.log
  exit 1
fi

if [[ "${ENABLE_DUAL}" == "1" ]]; then
  FREE_VRAM_MIB=$(nvidia-smi --query-gpu=memory.free --format=csv,noheader,nounits 2>/dev/null | head -n1 | tr -d ' ' || echo 0)
  [[ -z "${FREE_VRAM_MIB}" ]] && FREE_VRAM_MIB=0
  if [[ "${FREE_VRAM_MIB}" -ge 44000 ]]; then
    echo "[INFO] Free VRAM ${FREE_VRAM_MIB} MiB >= 44000 MiB -> launching 2nd resident instance on :6007 ..."
    nohup uvicorn fast_vision_server:app --host 0.0.0.0 --port 6007 --workers 1 < /dev/null > /root/autodl-tmp/logs/api_6007.log 2>&1 &
    READY_6007=0
    for i in $(seq 1 90); do
      if curl -s -f http://127.0.0.1:6007/health; then
        echo ""
        echo "[OK] fast_vision_server 2nd instance is UP on :6007!"
        READY_6007=1
        break
      fi
      sleep 2
    done
    if [[ "${READY_6007}" != "1" ]]; then
      echo "[WARN] :6007 failed to become ready (continuing with :6006 only); tailing api_6007.log:"
      tail -n 25 /root/autodl-tmp/logs/api_6007.log || true
      pkill -f "[u]vicorn .*--port 6007" || true
    fi
  else
    echo "[INFO] Free VRAM ${FREE_VRAM_MIB} MiB < 44000 MiB, keeping single :6006 instance."
  fi
fi

exit 0
