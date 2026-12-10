#!/usr/bin/env bash
set -eo pipefail

set +eu
if [[ -f /etc/profile ]]; then
  source /etc/profile >/dev/null 2>&1 || true
fi
if [[ -f /usr/local/Ascend/ascend-toolkit/set_env.sh ]]; then
  source /usr/local/Ascend/ascend-toolkit/set_env.sh >/dev/null 2>&1 || true
elif [[ -f /usr/local/Ascend/cann/set_env.sh ]]; then
  source /usr/local/Ascend/cann/set_env.sh >/dev/null 2>&1 || true
fi
set -euo pipefail

export PATH="$PATH:/root/miniconda3/bin"
ROOT_DIR="${FAST_VISION_ROOT:-/root/autodl-tmp}"
WORK_DIR="${FAST_VISION_WORK_DIR:-${ROOT_DIR}/fast_distill}"
MODELS_DIR="${FAST_VISION_MODELS_DIR:-${WORK_DIR}/models}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# 默认仅绑定 127.0.0.1（推荐通过 SSH 隧道转发访问）；
# 若显式设置 VISION_BIND_HOST=0.0.0.0 将暴露至网卡/公网，存在未授权推理与本地文件探测风险，
# 务必同时配置防火墙白名单及 VISION_API_TOKEN Bearer 鉴权。
VISION_BIND_HOST="${VISION_BIND_HOST:-127.0.0.1}"

export HF_HOME="${ROOT_DIR}/.cache/hf"
export TORCH_HOME="${ROOT_DIR}/.cache/torch"
export MODELSCOPE_CACHE="${ROOT_DIR}/.cache/modelscope"
export YOLO_CONFIG_DIR="${ROOT_DIR}/.cache/ultralytics"
export TMPDIR="${ROOT_DIR}/.cache/tmp"
export PYTORCH_CUDA_ALLOC_CONF="expandable_segments:True"
_USER_SET_OMP_NUM_THREADS="${OMP_NUM_THREADS:-}"
_USER_SET_MKL_NUM_THREADS="${MKL_NUM_THREADS:-}"
export PYTHONFAULTHANDLER="${PYTHONFAULTHANDLER:-1}"
export OMP_NUM_THREADS="${OMP_NUM_THREADS:-6}"
export MKL_NUM_THREADS="${MKL_NUM_THREADS:-6}"

mkdir -p "${ROOT_DIR}/logs" "${TMPDIR}"

if command -v flock >/dev/null 2>&1; then
  exec 9>"${TMPDIR}/start_fast_vision.lock"
  flock -w 5 9 || true
fi

wait_c2c_sync_if_active() {
  if pgrep -f "[c]2c_tar_pull.py" >/dev/null 2>&1 && [[ ! -f "${ROOT_DIR}/curated_batch/.c2c_done" ]]; then
    echo "[WAIT] 检测到云对云原图同步 (c2c_tar_pull.py) 仍在收尾，等待 .c2c_done 落盘后再交棒 ..."
    while pgrep -f "[c]2c_tar_pull.py" >/dev/null 2>&1 && [[ ! -f "${ROOT_DIR}/curated_batch/.c2c_done" ]]; do
      sleep 5
    done
  fi
}

resolve_accel_python() {
  local cand
  local fallback_torch=""
  local -a candidates=(
    "${FAST_VISION_PYTHON:-}"
    "/usr/bin/python3"
    "/root/miniconda3/bin/python3"
    "/opt/conda/bin/python3"
    "$(command -v python3 2>/dev/null || true)"
  )
  for cand in "${candidates[@]}"; do
    [[ -n "${cand}" && -x "${cand}" ]] || continue
    local rc=0
    "${cand}" - <<'PY' >/dev/null 2>&1 || rc=$?
import sys
import torch
try:
    import torch_musa
    if hasattr(torch, "musa") and torch.musa.is_available():
        sys.exit(0)
except Exception:
    pass
try:
    import torch_npu
    if hasattr(torch, "npu") and torch.npu.is_available():
        sys.exit(0)
except Exception:
    pass
if torch.cuda.is_available():
    sys.exit(0)
sys.exit(2)
PY
    if [[ "${rc}" == "0" ]]; then
      echo "${cand}"
      return 0
    elif [[ "${rc}" == "2" && -z "${fallback_torch}" ]]; then
      fallback_torch="${cand}"
    fi
  done
  if [[ -n "${fallback_torch}" ]]; then
    echo "${fallback_torch}"
    return 0
  fi
  echo "python3"
}

PYTHON_BIN="$(resolve_accel_python)"
echo "[ENV] 使用 Python: ${PYTHON_BIN}"

# 0. 若 7 套视觉模型或核心依赖缺失，自动运行 setup_qwen_image21_pro6000.sh 幂等安装
QWEN21_TURBO_DIR="${ROOT_DIR}/models/Qwen-Image-2.1-Turbo"
QWEN21_BASE_DIR="${ROOT_DIR}/models/Qwen-Image-2.1"
FLUX2_9B_DIR="${ROOT_DIR}/models/FLUX.2-klein-9B"
FLUX2_4B_DIR="${ROOT_DIR}/models/FLUX.2-klein-4B"
MULTI_ANGLE_LORA_FILE="${MULTI_ANGLE_LORA_FILE:-${ROOT_DIR}/models/loras/qwen21_multiple_angles_v2.safetensors}"
NEED_SETUP=0
if [[ ! -f "${QWEN21_TURBO_DIR}/model_index.json" && ! -f "${QWEN21_BASE_DIR}/model_index.json" && ! -d "${ROOT_DIR}/models/MiniMax-H3-Image" ]]; then
  NEED_SETUP=1
fi
if compgen -G "${QWEN21_TURBO_DIR}/*/*.incomplete" >/dev/null || compgen -G "${QWEN21_TURBO_DIR}/*/*.aria2" >/dev/null; then
  NEED_SETUP=1
fi
_is_flux_dir_ready() {
  local d="$1"
  [[ -f "${d}/model_index.json" ]] || return 1
  compgen -G "${d}/*/*.incomplete" >/dev/null && return 1
  compgen -G "${d}/*/*.aria2" >/dev/null && return 1
  compgen -G "${d}/transformer/*.safetensors" >/dev/null || return 1
  return 0
}

_scene_be="${FAST_VISION_SCENE_BACKEND:-auto}"
if [[ "${_scene_be}" != "qwen" && "${_scene_be}" != "none" && "${_scene_be}" != "off" ]]; then
  if ! _is_flux_dir_ready "${FLUX2_9B_DIR}" && ! _is_flux_dir_ready "${FLUX2_4B_DIR}"; then
    NEED_SETUP=1
  fi
fi
if [[ ! -f "${MULTI_ANGLE_LORA_FILE}" ]]; then
  NEED_SETUP=1
fi
if [[ ! -f "${MODELS_DIR}/BiRefNet/config.json" || ! -f "${MODELS_DIR}/yolo11/yolo11x-seg.pt" || ! -f "${MODELS_DIR}/yolo11/yolo11x-pose.pt" || ! -f "${MODELS_DIR}/big-lama.pt" ]]; then
  NEED_SETUP=1
fi
if ! "${PYTHON_BIN}" - <<'CHK' >/dev/null 2>&1
import sys, torch
try:
    import flashinfer  # noqa: F401
except Exception:
    sys.modules["flashinfer"] = None
import fastapi, uvicorn, torchvision.ops, ultralytics, rapidocr_onnxruntime, timm, kornia
from diffusers import QwenImage21Pipeline, Flux2KleinPipeline
from transformers import Qwen3VLForConditionalGeneration, Qwen3ForCausalLM
is_cuda = torch.cuda.is_available()
if is_cuda:
    import bitsandbytes  # noqa: F401
CHK
then
  NEED_SETUP=1
fi

if [[ "${NEED_SETUP}" == "1" ]]; then
  if pgrep -f "[s]etup_qwen_image21_pro6000.sh" >/dev/null 2>&1; then
    echo "[WAIT] 检测到已有 setup_qwen_image21_pro6000.sh 安装进程运行中，等待其完成（不重复拉起） ..."
    while pgrep -f "[s]etup_qwen_image21_pro6000.sh" >/dev/null 2>&1; do
      tail -n 2 "${ROOT_DIR}/logs/setup.log" 2>/dev/null | tr '\r' '\n' | tail -n 1 || true
      sleep 10
    done
    NEED_SETUP_AFTER=0
    [[ ! -f "${QWEN21_TURBO_DIR}/model_index.json" && ! -f "${QWEN21_BASE_DIR}/model_index.json" ]] && NEED_SETUP_AFTER=1
    if [[ "${_scene_be}" != "qwen" && "${_scene_be}" != "none" && "${_scene_be}" != "off" ]]; then
      [[ ! -f "${FLUX2_9B_DIR}/model_index.json" && ! -f "${FLUX2_4B_DIR}/model_index.json" ]] && NEED_SETUP_AFTER=1
    fi
    [[ ! -f "${MULTI_ANGLE_LORA_FILE}" || ! -f "${MODELS_DIR}/BiRefNet/config.json" || ! -f "${MODELS_DIR}/yolo11/yolo11x-seg.pt" || ! -f "${MODELS_DIR}/yolo11/yolo11x-pose.pt" || ! -f "${MODELS_DIR}/big-lama.pt" ]] && NEED_SETUP_AFTER=1
    if [[ "${NEED_SETUP_AFTER}" == "1" ]]; then
      echo "[SETUP] 前序安装退出后仍有缺失，继续幂等补齐 ..."
      bash "${SCRIPT_DIR}/setup_qwen_image21_pro6000.sh"
    fi
  else
    echo "[SETUP] 检测到云端首次开机或模型/依赖缺失，自动执行 7 模型 (Qwen2.1 + FLUX.2-klein-4B/9B 自适应 + 3D LoRA + 分割擦除组件) 同步安装 ..."
    bash "${SCRIPT_DIR}/setup_qwen_image21_pro6000.sh"
  fi
  PYTHON_BIN="$(resolve_accel_python)"
fi

export HF_HUB_OFFLINE=1
export TRANSFORMERS_OFFLINE=1

if [[ -z "${FAST_VISION_MODEL_BACKEND:-}" ]]; then
  if [[ -f "${QWEN21_TURBO_DIR}/model_index.json" || -f "${QWEN21_BASE_DIR}/model_index.json" ]]; then
    export FAST_VISION_MODEL_BACKEND="qwen_image_21"
  else
    export FAST_VISION_MODEL_BACKEND="minimax_h3"
    export FAST_VISION_DIT_STREAMS="${FAST_VISION_DIT_STREAMS:-2}"
  fi
fi
if [[ -f "${QWEN21_TURBO_DIR}/model_index.json" ]]; then
  export QWEN_IMAGE_MODEL_PATH="${QWEN_IMAGE_MODEL_PATH:-${QWEN21_TURBO_DIR}}"
elif [[ -f "${QWEN21_BASE_DIR}/model_index.json" ]]; then
  export QWEN_IMAGE_MODEL_PATH="${QWEN_IMAGE_MODEL_PATH:-${QWEN21_BASE_DIR}}"
fi
if [[ -f "${MULTI_ANGLE_LORA_FILE}" ]]; then
  export QWEN21_MULTI_ANGLE_LORA_PATH="${QWEN21_MULTI_ANGLE_LORA_PATH:-${MULTI_ANGLE_LORA_FILE}}"
fi

HW_INFO="$("${PYTHON_BIN}" - <<'PY'
import torch
accel = "cpu"
count = 1
vram_mib = 0
env_key = "CUDA_VISIBLE_DEVICES"
try:
    import torch_musa
    if hasattr(torch, "musa") and torch.musa.is_available():
        accel = "musa"
        count = max(1, int(torch.musa.device_count()))
        vram_mib = int(torch.musa.get_device_properties(0).total_memory / 1024**2)
        env_key = "MUSA_VISIBLE_DEVICES"
except Exception:
    pass
if accel == "cpu":
    try:
        import torch_npu
        if hasattr(torch, "npu") and torch.npu.is_available():
            accel = "npu"
            count = max(1, int(torch.npu.device_count()))
            vram_mib = int(torch.npu.get_device_properties(0).total_memory / 1024**2)
            env_key = "ASCEND_RT_VISIBLE_DEVICES"
    except Exception:
        pass
if accel == "cpu" and torch.cuda.is_available():
    accel = "cuda"
    count = max(1, int(torch.cuda.device_count()))
    vram_mib = int(torch.cuda.get_device_properties(0).total_memory / 1024**2)
    env_key = "CUDA_VISIBLE_DEVICES"
print(f"{accel}|{count}|{vram_mib}|{env_key}")
PY
)"
IFS='|' read -r ACCEL_TYPE GPU_COUNT TOTAL_VRAM_MIB DEV_ENV_KEY <<< "${HW_INFO}"
[[ -z "${GPU_COUNT}" || "${GPU_COUNT}" -lt 1 ]] && GPU_COUNT=1
[[ -z "${TOTAL_VRAM_MIB}" ]] && TOTAL_VRAM_MIB=0

if [[ "${TOTAL_VRAM_MIB}" -gt 0 && "${TOTAL_VRAM_MIB}" -lt 45000 ]]; then
  if [[ "${TOTAL_VRAM_MIB}" -lt 36000 ]]; then
    export FAST_VISION_BIREF_DEVICE="${FAST_VISION_BIREF_DEVICE:-cpu}"
    [[ -z "${_USER_SET_OMP_NUM_THREADS}" ]] && export OMP_NUM_THREADS="2"
    [[ -z "${_USER_SET_MKL_NUM_THREADS}" ]] && export MKL_NUM_THREADS="2"
  elif [[ "${FORCE_BIREF_CPU:-0}" == "1" ]]; then
    export FAST_VISION_BIREF_DEVICE="cpu"
  fi
  export FAST_VISION_DIT_STREAMS="${FAST_VISION_DIT_STREAMS:-1}"
  export FAST_VISION_SCENE_STREAMS="${FAST_VISION_SCENE_STREAMS:-1}"
  export FAST_VISION_VAE_CONCURRENCY="${FAST_VISION_VAE_CONCURRENCY:-1}"
  export FAST_VISION_VAE_TILING="${FAST_VISION_VAE_TILING:-1}"
  export FAST_VISION_SCENE_PHASE_SWAP="${FAST_VISION_SCENE_PHASE_SWAP:-1}"
  export FLUX2_KLEIN_STEPS="${FLUX2_KLEIN_STEPS:-6}"
  export FAST_VISION_LAMA_MAX_RATIO="${FAST_VISION_LAMA_MAX_RATIO:-0.035}"
  export FAST_VISION_FAST_MASK="${FAST_VISION_FAST_MASK:-0}"
  export FAST_VISION_ENV_FULL_RES="${FAST_VISION_ENV_FULL_RES:-1056x1408}"
  export FAST_VISION_ENV_JPEG_QUALITY="${FAST_VISION_ENV_JPEG_QUALITY:-94}"
  export FAST_VISION_ENV_SUBSAMPLING="${FAST_VISION_ENV_SUBSAMPLING:-0}"
  export QWEN_IMAGE_STEPS="${QWEN_IMAGE_STEPS:-6}"
  export QWEN_IMAGE_POSE_STEPS="${QWEN_IMAGE_POSE_STEPS:-6}"
  export QWEN_IMAGE_RETRY_STEPS="${QWEN_IMAGE_RETRY_STEPS:-8}"
  export FAST_VISION_POSE_EAGER_BIREF="${FAST_VISION_POSE_EAGER_BIREF:-1}"
  export FAST_VISION_FLUX2_COMPOSITE="${FAST_VISION_FLUX2_COMPOSITE:-0}"
elif [[ "${ACCEL_TYPE}" == "cuda" && "${FORCE_BIREF_CPU:-0}" != "1" ]]; then
  unset FAST_VISION_BIREF_DEVICE
  export FAST_VISION_LAMA_MAX_RATIO="${FAST_VISION_LAMA_MAX_RATIO:-0.035}"
  export FAST_VISION_FAST_MASK="${FAST_VISION_FAST_MASK:-0}"
  export FAST_VISION_ENV_FULL_RES="${FAST_VISION_ENV_FULL_RES:-1056x1408}"
  export FAST_VISION_ENV_JPEG_QUALITY="${FAST_VISION_ENV_JPEG_QUALITY:-94}"
  export FAST_VISION_ENV_SUBSAMPLING="${FAST_VISION_ENV_SUBSAMPLING:-0}"
  export QWEN_IMAGE_STEPS="${QWEN_IMAGE_STEPS:-6}"
  export QWEN_IMAGE_POSE_STEPS="${QWEN_IMAGE_POSE_STEPS:-6}"
  export QWEN_IMAGE_RETRY_STEPS="${QWEN_IMAGE_RETRY_STEPS:-8}"
  export FAST_VISION_POSE_EAGER_BIREF="${FAST_VISION_POSE_EAGER_BIREF:-1}"
fi

PREF_SCENE_BACKEND=""
# 32GB RTX 5090 (<48GB) 在默认 auto 下优先直接复用已常驻的 Qwen-Image-2.1-Turbo 跑空镜（画质远超 4B 且免 phase-swap 与 8 卡 64~80GB RAM 开销）
if [[ "${_scene_be}" == "qwen" || "${_scene_be}" == "none" || "${_scene_be}" == "off" ]]; then
  export FAST_VISION_SCENE_BACKEND="qwen"
  PREF_SCENE_BACKEND="${FAST_VISION_MODEL_BACKEND}"
elif [[ "${TOTAL_VRAM_MIB}" -gt 0 && "${TOTAL_VRAM_MIB}" -lt 48000 && "${_scene_be}" == "auto" && "${FAST_VISION_MODEL_BACKEND}" == "qwen_image_21" ]]; then
  export FAST_VISION_SCENE_BACKEND="qwen"
  PREF_SCENE_BACKEND="qwen_image_21"
elif [[ "${TOTAL_VRAM_MIB}" -gt 0 && "${TOTAL_VRAM_MIB}" -lt 48000 && "${_scene_be}" != "flux2_klein_9b" ]] && _is_flux_dir_ready "${FLUX2_4B_DIR}"; then
  export FLUX2_KLEIN_MODEL_PATH="${FLUX2_KLEIN_MODEL_PATH:-${FLUX2_4B_DIR}}"
  PREF_SCENE_BACKEND="flux2_klein_4b"
elif _is_flux_dir_ready "${FLUX2_9B_DIR}"; then
  export FLUX2_KLEIN_MODEL_PATH="${FLUX2_KLEIN_MODEL_PATH:-${FLUX2_9B_DIR}}"
  PREF_SCENE_BACKEND="flux2_klein_9b"
elif _is_flux_dir_ready "${FLUX2_4B_DIR}"; then
  export FLUX2_KLEIN_MODEL_PATH="${FLUX2_KLEIN_MODEL_PATH:-${FLUX2_4B_DIR}}"
  PREF_SCENE_BACKEND="flux2_klein_4b"
fi

SERVER_CODE_STAMP_FILE="${TMPDIR}/fast_vision_server.sha"
CUR_SERVER_SHA="$(sha256sum "${WORK_DIR}/fast_vision_server.py" "${SCRIPT_DIR}/start_fast_vision_6006.sh" 2>/dev/null | sha256sum | awk '{print $1}' || true)"
PREV_SERVER_SHA="$(cat "${SERVER_CODE_STAMP_FILE}" 2>/dev/null || true)"
if [[ -n "${CUR_SERVER_SHA}" && "${CUR_SERVER_SHA}" != "${PREV_SERVER_SHA}" ]]; then
  echo "[SYNC] 检测到服务端脚本已更新，将自动重启 GPU 服务加载最新优化配置 ..."
  FORCE_RESTART=1
fi

if [[ "${FORCE_RESTART:-0}" != "1" ]]; then
  ALL_LIVE=1
  for g in $(seq 0 $((GPU_COUNT - 1))); do
    pt=$((6006 + g))
    h_json="$(curl -sf --max-time 3 "http://127.0.0.1:${pt}/health" 2>/dev/null || true)"
    if [[ -z "${h_json}" ]] || [[ "${h_json}" != *'"status":"ok"'* ]]; then
      ALL_LIVE=0
      break
    fi
    if [[ -n "${PREF_SCENE_BACKEND}" ]]; then
      if [[ "${h_json}" != *"\"scene_backend\":\"${PREF_SCENE_BACKEND}\""* ]]; then
        ALL_LIVE=0
        break
      fi
    fi
  done
  if [[ "${ALL_LIVE}" == "1" ]]; then
    echo "[OK] All ${GPU_COUNT} GPU instance(s) (:6006..:$((6006 + GPU_COUNT - 1))) already healthy, skipping restart."
    wait_c2c_sync_if_active
    exit 0
  fi
fi

_kill_uvicorn_ports() {
  local pat="$1"
  local pids
  pids="$(pgrep -f "${pat}" 2>/dev/null || true)"
  [[ -z "${pids}" ]] && return 0
  kill ${pids} 2>/dev/null || true
  for _ in $(seq 1 10); do
    local alive=0
    for pid in ${pids}; do
      if kill -0 "${pid}" 2>/dev/null; then
        alive=1
        break
      fi
    done
    [[ "${alive}" == "0" ]] && break
    sleep 0.5
  done
  kill -9 ${pids} 2>/dev/null || true
  sleep 1
}

cd "${WORK_DIR}"

if [[ "${GPU_COUNT}" -ge 2 && "${ROLLING_RESTART:-0}" == "1" ]]; then
  echo "[ROLLING] 检测到单机 ${GPU_COUNT} 张 ${ACCEL_TYPE} 显卡 (单卡显存 ${TOTAL_VRAM_MIB} MiB)，执行无损倒序滚动重启 :$((6006 + GPU_COUNT - 1))..:6006 ..."
  for g in $(seq $((GPU_COUNT - 1)) -1 0); do
    port=$((6006 + g))
    echo "[ROLLING] 正在切换 GPU${g} (:${port}) ..."
    _kill_uvicorn_ports "uvicorn .*--port ${port}"
    env "${DEV_ENV_KEY}=${g}" nohup "${PYTHON_BIN}" -m uvicorn fast_vision_server:app --host "${VISION_BIND_HOST}" --port "${port}" --workers 1 < /dev/null > "${ROOT_DIR}/logs/api_${port}.log" 2>&1 9>&- &
    READY_P=0
    for i in $(seq 1 180); do
      if curl -s -f "http://127.0.0.1:${port}/health"; then
        echo ""
        echo "[OK] 滚动就绪 GPU${g} :${port}!"
        READY_P=1
        break
      fi
      sleep 2
    done
    if [[ "${READY_P}" != "1" ]]; then
      echo "[ERR] 滚动重启 :${port} 超时，日志尾部:"
      tail -n 45 "${ROOT_DIR}/logs/api_${port}.log" || true
      exit 1
    fi
  done
  [[ -n "${CUR_SERVER_SHA}" ]] && printf '%s\n' "${CUR_SERVER_SHA}" > "${SERVER_CODE_STAMP_FILE}"
  wait_c2c_sync_if_active
  exit 0
fi

# 停止所有历史 :6006..:6021 服务与残留进程
_kill_uvicorn_ports "uvicorn .*--port 60(0[6-9]|1[0-9]|2[0-1])"
pkill -9 -f "[q]wen_api" || true
sleep 1

if [[ "${GPU_COUNT}" -ge 2 ]]; then
  echo "[MULTI-GPU] 检测到单机 ${GPU_COUNT} 张 ${ACCEL_TYPE} 显卡 (单卡显存 ${TOTAL_VRAM_MIB} MiB)，并行启动 :6006..:$((6006 + GPU_COUNT - 1)) ..."
  PORTS=()
  for g in $(seq 0 $((GPU_COUNT - 1))); do
    port=$((6006 + g))
    PORTS+=("${port}")
    env "${DEV_ENV_KEY}=${g}" nohup "${PYTHON_BIN}" -m uvicorn fast_vision_server:app --host "${VISION_BIND_HOST}" --port "${port}" --workers 1 < /dev/null > "${ROOT_DIR}/logs/api_${port}.log" 2>&1 9>&- &
  done
  for port in "${PORTS[@]}"; do
    READY_P=0
    for i in $(seq 1 180); do
      if curl -s -f "http://127.0.0.1:${port}/health"; then
        echo ""
        echo "[OK] GPU 服务 :${port} 就绪!"
        READY_P=1
        break
      fi
      sleep 2
    done
    if [[ "${READY_P}" != "1" ]]; then
      echo "[ERR] :${port} 启动超时，日志尾部:"
      tail -n 45 "${ROOT_DIR}/logs/api_${port}.log" || true
      exit 1
    fi
  done
  [[ -n "${CUR_SERVER_SHA}" ]] && printf '%s\n' "${CUR_SERVER_SHA}" > "${SERVER_CODE_STAMP_FILE}"
  wait_c2c_sync_if_active
  exit 0
fi

# 单卡路径：默认 :6006；若 NVIDIA >=80GB 且开启 FAST_VISION_DUAL_INSTANCE=1 则再启 :6007
DUAL_INSTANCE="${FAST_VISION_DUAL_INSTANCE:-0}"
ENABLE_DUAL=0
if [[ "${ACCEL_TYPE}" == "cuda" && "${FAST_VISION_MODEL_BACKEND}" == "qwen_image_21" && "${DUAL_INSTANCE}" == "1" && "${TOTAL_VRAM_MIB}" -ge 80000 ]]; then
  ENABLE_DUAL=1
  export FAST_VISION_DIT_STREAMS="${FAST_VISION_DIT_STREAMS:-3}"
fi

env "${DEV_ENV_KEY}=0" nohup "${PYTHON_BIN}" -m uvicorn fast_vision_server:app --host "${VISION_BIND_HOST}" --port 6006 --workers 1 < /dev/null > "${ROOT_DIR}/logs/api.log" 2>&1 9>&- &

echo "[INFO] Waiting for http://127.0.0.1:6006/health (accel=${ACCEL_TYPE}, total_vram=${TOTAL_VRAM_MIB}MiB, dual=${ENABLE_DUAL}) ..."
READY_6006=0
for i in $(seq 1 180); do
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
  tail -n 60 "${ROOT_DIR}/logs/api.log" || true
  exit 1
fi

if [[ "${ENABLE_DUAL}" == "1" ]]; then
  FREE_VRAM_MIB=$(nvidia-smi --query-gpu=memory.free --format=csv,noheader,nounits 2>/dev/null | head -n1 | tr -d ' ' || echo 0)
  [[ -z "${FREE_VRAM_MIB}" ]] && FREE_VRAM_MIB=0
  if [[ "${FREE_VRAM_MIB}" -ge 44000 ]]; then
    echo "[INFO] Free VRAM ${FREE_VRAM_MIB} MiB >= 44000 MiB -> launching 2nd resident instance on :6007 ..."
    env "${DEV_ENV_KEY}=0" nohup "${PYTHON_BIN}" -m uvicorn fast_vision_server:app --host "${VISION_BIND_HOST}" --port 6007 --workers 1 < /dev/null > "${ROOT_DIR}/logs/api_6007.log" 2>&1 9>&- &
    READY_6007=0
    for i in $(seq 1 120); do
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
      tail -n 25 "${ROOT_DIR}/logs/api_6007.log" || true
      pkill -f "uvicorn .*--port 6007" || true
    fi
  else
    echo "[INFO] Free VRAM ${FREE_VRAM_MIB} MiB < 44000 MiB, keeping single :6006 instance."
  fi
fi

[[ -n "${CUR_SERVER_SHA}" ]] && printf '%s\n' "${CUR_SERVER_SHA}" > "${SERVER_CODE_STAMP_FILE}"
wait_c2c_sync_if_active
exit 0
