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

mkdir -p /root/autodl-tmp/logs /root/autodl-tmp/.cache/tmp

# 停止旧 :6006 服务（方括号防自杀）
pkill -f "[u]vicorn .*--port 6006" || true
sleep 1

cd /root/autodl-tmp/fast_distill
nohup uvicorn fast_vision_server:app --host 0.0.0.0 --port 6006 --workers 1 < /dev/null > /root/autodl-tmp/logs/api.log 2>&1 &

echo "[INFO] Waiting for http://127.0.0.1:6006/health ..."
for i in $(seq 1 90); do
  if curl -s -f http://127.0.0.1:6006/health; then
    echo ""
    echo "[OK] fast_vision_server is UP on :6006!"
    exit 0
  fi
  sleep 2
done

echo "[ERR] fast_vision_server startup timed out; tailing log:"
tail -n 50 /root/autodl-tmp/logs/api.log
exit 1
