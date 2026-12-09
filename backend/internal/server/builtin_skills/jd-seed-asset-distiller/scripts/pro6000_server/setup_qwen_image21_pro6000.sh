#!/usr/bin/env bash
set -eo pipefail

# 在 NVIDIA CUDA (5090 / PRO 6000 / 4090 / A800 / A100)、摩尔线程 MUSA (MTT S4000)、华为昇腾 NPU (910B)
# 数据盘 (/root/autodl-tmp) 一键幂等部署全套视觉清洗依赖 + 7 项模型权重（兼容无卡模式预先装模）：
#   1) Qwen/Qwen-Image-2.1-Turbo（动作 BJD 线稿 + 静物线稿 + VLM 质检）
#   2) black-forest-labs/FLUX.2-klein-4B/9B（显存自适应：<48GB 自动部署 FLUX.2-klein-4B，>=48GB 部署 FLUX.2-klein-9B，专职接管场景空镜擦除与扩景）
#   3) ZhengPeng7/BiRefNet（高精度主体前景抠图）
#   4) yolo11x-seg.pt（实例分割掩码）
#   5) yolo11x-pose.pt（人体骨架与手腕关键点）
#   6) big-lama.pt（高速像素级预擦除垫底）
#   7) qwen21_multiple_angles_v2.safetensors（3D 多视角裂变 LoRA）
# 严禁将缓存或模型权重写入 30GB 系统盘，亦绝不覆盖 MUSA/NPU 预装原生 torch/torchvision！

set +eu
if [[ -f /etc/profile ]]; then
  source /etc/profile >/dev/null 2>&1 || true
fi
if [[ -f /usr/local/Ascend/ascend-toolkit/set_env.sh ]]; then
  source /usr/local/Ascend/ascend-toolkit/set_env.sh >/dev/null 2>&1 || true
elif [[ -f /usr/local/Ascend/cann/set_env.sh ]]; then
  source /usr/local/Ascend/cann/set_env.sh >/dev/null 2>&1 || true
fi
if [[ -f /etc/network_turbo && "${USE_NETWORK_TURBO:-auto}" != "0" ]]; then
  # AutoDL 学术加速（仅当代理端口真实连通时启用，若代理端口不可达则自动退回直连国内镜像）
  source /etc/network_turbo >/dev/null 2>&1 || true
  _px="${https_proxy:-${http_proxy:-}}"
  if [[ -n "${_px}" ]]; then
    _hp="${_px#*://}"
    _hp="${_hp%%/*}"
    _ph="${_hp%%:*}"
    _pp="${_hp##*:}"
    if [[ -n "${_ph}" && "${_pp}" =~ ^[0-9]+$ ]]; then
      if ! timeout 2 bash -c "cat < /dev/null > /dev/tcp/${_ph}/${_pp}" 2>/dev/null; then
        echo "[WARN] /etc/network_turbo 代理 (${_ph}:${_pp}) 不可达，已自动取消代理并改走直连国内镜像！"
        unset http_proxy https_proxy HTTP_PROXY HTTPS_PROXY all_proxy ALL_PROXY
      fi
    fi
  fi
fi
set -euo pipefail

export PATH="$PATH:/root/miniconda3/bin"
ROOT_DIR="${FAST_VISION_ROOT:-/root/autodl-tmp}"

# 跨平台数据盘自动识别：若 /root/autodl-tmp 未挂载且根分区空闲 < 95GB，自动将最大空闲数据盘（/hy-tmp /data /workspace 等）软链至此
if [[ "${ROOT_DIR}" == "/root/autodl-tmp" && ! -L /root/autodl-tmp ]] && ! mountpoint -q /root/autodl-tmp 2>/dev/null && [[ ! -d /root/autodl-tmp/models ]]; then
  _root_free_kb=$(df -Pk / | awk 'NR==2 {print $4}')
  if [[ "${_root_free_kb:-0}" -lt 99614720 ]]; then
    _best_mount="$(python3 - <<'PY'
import os, subprocess
from pathlib import Path
cands = ["/hy-tmp", "/autodl-tmp", "/data", "/workspace", "/root/data", "/mnt/workspace", "/mnt/data"]
try:
    for line in subprocess.check_output(["df", "-Pk"], text=True, stderr=subprocess.DEVNULL).splitlines()[1:]:
        parts = line.split()
        if len(parts) < 6:
            continue
        fs, mnt = parts[0], parts[5]
        if fs in ("tmpfs", "devtmpfs", "squashfs", "overlay") or any(mnt.startswith(p) for p in ("/proc", "/sys", "/dev", "/run", "/boot", "/snap")):
            continue
        if mnt not in cands:
            cands.append(mnt)
except Exception:
    pass
best, best_avail = "", 73400320
for p in cands:
    if p in ("", "/", "/root") or not Path(p).is_dir() or not os.access(p, os.W_OK):
        continue
    try:
        st = os.statvfs(p)
        avail = int(st.f_bavail * st.f_frsize // 1024)
        if avail >= best_avail:
            best_avail, best = avail, p
    except Exception:
        pass
print(best)
PY
)"
    if [[ -n "${_best_mount}" && "${_best_mount}" != "/root/autodl-tmp" ]]; then
      _target_data="${_best_mount%/}/autodl-tmp"
      mkdir -p "${_target_data}"
      if [[ -d /root/autodl-tmp ]]; then
        if [[ -z "$(ls -A /root/autodl-tmp 2>/dev/null || true)" ]]; then
          rmdir /root/autodl-tmp
        else
          cp -rn /root/autodl-tmp/. "${_target_data}/" 2>/dev/null || true
          rm -rf /root/autodl-tmp
        fi
      fi
      ln -sfn "${_target_data}" /root/autodl-tmp
      echo "[DISK] Auto-linked /root/autodl-tmp -> ${_target_data}"
    fi
  fi
fi

WORK_DIR="${FAST_VISION_WORK_DIR:-${ROOT_DIR}/fast_distill}"
MODELS_DIR="${FAST_VISION_MODELS_DIR:-${WORK_DIR}/models}"
YOLO_DIR="${MODELS_DIR}/yolo11"
BIREF_DIR="${MODELS_DIR}/BiRefNet"
LAMA_PT="${MODELS_DIR}/big-lama.pt"

export HF_ENDPOINT="${HF_ENDPOINT:-https://hf-mirror.com}"
export HF_HOME="${ROOT_DIR}/.cache/hf"
export TORCH_HOME="${ROOT_DIR}/.cache/torch"
export MODELSCOPE_CACHE="${ROOT_DIR}/.cache/modelscope"
export YOLO_CONFIG_DIR="${ROOT_DIR}/.cache/ultralytics"
export PIP_CACHE_DIR="${ROOT_DIR}/.cache/pip"
export TMPDIR="${ROOT_DIR}/.cache/tmp"

MODEL_ID="${1:-Qwen/Qwen-Image-2.1-Turbo}"
MODEL_BASENAME="$(basename "${MODEL_ID}")"
TARGET_DIR="${ROOT_DIR}/models/${MODEL_BASENAME}"
MULTI_ANGLE_LORA_FILE="${MULTI_ANGLE_LORA_FILE:-${ROOT_DIR}/models/loras/qwen21_multiple_angles_v2.safetensors}"

mkdir -p "${HF_HOME}" "${TORCH_HOME}" "${MODELSCOPE_CACHE}" "${YOLO_CONFIG_DIR}" "${PIP_CACHE_DIR}" "${TMPDIR}" \
  "${ROOT_DIR}/models" "${WORK_DIR}" "${YOLO_DIR}" "${BIREF_DIR}"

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
has_torch = True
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
sys.exit(2 if has_torch else 3)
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
echo "[ENV] 使用 Python 解释器: ${PYTHON_BIN}"

echo "[1/4] 检测加速后端 (CUDA / MUSA / NPU) 与 PyTorch (>=2.6) 兼容性 ..."
ACCEL_TYPE="$("${PYTHON_BIN}" - "${TMPDIR}/torch_constraints.txt" <<'PY'
import importlib.util, platform, subprocess, sys
from pathlib import Path

constraints_path = Path(sys.argv[1])
accel = "cpu"
need_cuda_upgrade = False
has_musa_or_npu = (importlib.util.find_spec("torch_musa") is not None) or (importlib.util.find_spec("torch_npu") is not None)
is_x86_linux = (platform.system().lower() == "linux" and platform.machine().lower() in ("x86_64", "amd64"))

try:
    import torch
    _t_pin = str(torch.__version__) if has_musa_or_npu else str(torch.__version__).split("+")[0]
    constraints_path.write_text(f"torch=={_t_pin}\n", encoding="utf-8")
    try:
        import torch_musa  # noqa: F401
        if hasattr(torch, "musa") and torch.musa.is_available():
            accel = "musa"
            _ = (torch.zeros(4, device="musa") + 1).sum().item()
            print(f"[OK] 检测到摩尔线程 MUSA ({torch.musa.get_device_name(0)}), torch={torch.__version__}", file=sys.stderr, flush=True)
    except Exception:
        pass

    if accel == "cpu":
        try:
            import torch_npu  # noqa: F401
            if hasattr(torch, "npu") and torch.npu.is_available():
                accel = "npu"
                _ = (torch.zeros(4, device="npu") + 1).sum().item()
                print(f"[OK] 检测到华为昇腾 NPU ({torch.npu.get_device_name(0)}), torch={torch.__version__}", file=sys.stderr, flush=True)
        except Exception:
            pass

    if accel == "cpu" and torch.cuda.is_available():
        accel = "cuda"
        cap = torch.cuda.get_device_capability(0)
        try:
            _ = (torch.zeros(4, device="cuda") + 1).sum().item()
            print(f"[OK] PyTorch CUDA 环境可正常运行 ({torch.cuda.get_device_name(0)}, sm={cap}, torch={torch.__version__}).", file=sys.stderr, flush=True)
        except Exception as exc:
            print(f"[WARN] 当前 PyTorch 无法在 GPU capability={cap} 执行核函数 ({exc})，准备升级 ...", file=sys.stderr, flush=True)
            need_cuda_upgrade = True

    if (not has_musa_or_npu) and is_x86_linux:
        torch_mm = tuple(int(x) for x in str(torch.__version__).split("+")[0].split(".")[:2] if x.isdigit())
        if len(torch_mm) < 2 or torch_mm < (2, 6):
            print(f"[WARN] 检测到 torch={torch.__version__} < 2.6（diffusers/transformers 已硬要求 torch>=2.6），准备升级 CUDA torch>=2.6 ...", file=sys.stderr, flush=True)
            need_cuda_upgrade = True
except Exception:
    if (not has_musa_or_npu) and is_x86_linux:
        need_cuda_upgrade = True

if need_cuda_upgrade and (not has_musa_or_npu):
    upgraded_ver = ""
    try:
        print("[PIP] 优先从阿里云国内镜像升级 torch>=2.6.0,<2.9.0 + torchvision + numpy<2 ...", file=sys.stderr, flush=True)
        subprocess.check_call([
            sys.executable, "-m", "pip", "install", "-U",
            "-i", "https://mirrors.aliyun.com/pypi/simple", "--trusted-host", "mirrors.aliyun.com",
            "torch>=2.6.0,<2.9.0", "torchvision", "numpy<2",
        ], stdout=sys.stderr)
        chk_out = subprocess.check_output([
            sys.executable, "-c",
            "import torch, torchvision, torchvision.ops; "
            "mm = tuple(int(x) for x in torch.__version__.split('+')[0].split('.')[:2] if x.isdigit()); "
            "assert mm >= (2, 6), torch.__version__; "
            "(_ := (torch.zeros(4, device='cuda') + 1).sum().item()) if torch.cuda.is_available() else None; "
            "print(torch.__version__ + '|' + ('cuda' if torch.cuda.is_available() else 'cpu'))",
        ], text=True, stderr=sys.stderr).strip().splitlines()[-1]
        upgraded_ver, accel = chk_out.split("|", 1)
        print(f"[OK] PyTorch 已升级并通过核函数自检: torch={upgraded_ver}, accel={accel}", file=sys.stderr, flush=True)
    except Exception as aliyun_exc:
        print(f"[WARN] 阿里云 PyTorch 校验未通过 ({aliyun_exc})，回退官方 cu128 源 ...", file=sys.stderr, flush=True)
        subprocess.check_call([
            sys.executable, "-m", "pip", "install", "-U",
            "torch>=2.6.0,<2.9.0", "torchvision", "numpy<2",
            "--index-url", "https://download.pytorch.org/whl/cu128",
        ], stdout=sys.stderr)
        chk_out = subprocess.check_output([
            sys.executable, "-c",
            "import torch, torchvision, torchvision.ops; "
            "print(torch.__version__ + '|' + ('cuda' if torch.cuda.is_available() else 'cpu'))",
        ], text=True, stderr=sys.stderr).strip().splitlines()[-1]
        upgraded_ver, accel = chk_out.split("|", 1)
        print(f"[OK] PyTorch cu128 已安装: torch={upgraded_ver}, accel={accel}", file=sys.stderr, flush=True)
    if upgraded_ver:
        _t_pin = str(upgraded_ver) if has_musa_or_npu else str(upgraded_ver).split("+")[0]
        constraints_path.write_text(f"torch=={_t_pin}\n", encoding="utf-8")

if (not has_musa_or_npu) and importlib.util.find_spec("torchaudio") is not None:
    if subprocess.call([sys.executable, "-c", "import torchaudio"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) != 0:
        print("[PIP] 检测到旧版 torchaudio 与新 PyTorch ABI 冲突，自动卸载冗余 torchaudio ...", file=sys.stderr, flush=True)
        subprocess.call([sys.executable, "-m", "pip", "uninstall", "-y", "torchaudio"], stdout=sys.stderr, stderr=sys.stderr)

print(accel, flush=True)
PY
)"
echo "[ENV] ACCEL_TYPE=${ACCEL_TYPE}"

if [[ -z "${SCENE_MODEL_ID:-}" ]]; then
  _vram_mib="$("${PYTHON_BIN}" - <<'PY' 2>/dev/null || echo 0
import torch
print(int(torch.cuda.get_device_properties(0).total_memory / 1024**2) if torch.cuda.is_available() else 0)
PY
)"
  if [[ "${ACCEL_TYPE}" == "cuda" && "${_vram_mib:-0}" -gt 0 && "${_vram_mib:-0}" -lt 48000 ]]; then
    SCENE_MODEL_ID="black-forest-labs/FLUX.2-klein-4B"
  else
    SCENE_MODEL_ID="black-forest-labs/FLUX.2-klein-9B"
  fi
fi
SCENE_MODEL_BASENAME="$(basename "${SCENE_MODEL_ID}")"
SCENE_TARGET_DIR="${ROOT_DIR}/models/${SCENE_MODEL_BASENAME}"
echo "[ENV] SCENE_MODEL_ID=${SCENE_MODEL_ID}"

echo "[2/4] 检查并安全补齐推理依赖（锁定原厂 torch/torchvision 不被覆盖） ..."
"${PYTHON_BIN}" - "${ACCEL_TYPE}" "${TMPDIR}/torch_constraints.txt" <<'PY'
import importlib, importlib.metadata, importlib.util, os, platform, subprocess, sys

accel_type = sys.argv[1].strip().lower()
constraints_file = sys.argv[2]
has_musa_or_npu = (importlib.util.find_spec("torch_musa") is not None) or (importlib.util.find_spec("torch_npu") is not None)
is_x86_linux = (platform.system().lower() == "linux" and platform.machine().lower() in ("x86_64", "amd64"))

def _probe_and_shield_flashinfer() -> None:
    try:
        import flashinfer  # noqa: F401
    except Exception:
        sys.modules["flashinfer"] = None

_probe_and_shield_flashinfer()

need_cpu_torchvision = False
_tv_rc = subprocess.call(
    [sys.executable, "-c", "import importlib.metadata, torchvision, torchvision.ops; importlib.metadata.version('torchvision')"],
    stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
)
if _tv_rc != 0:
    need_cpu_torchvision = (accel_type in ("musa", "npu")) or has_musa_or_npu

if need_cpu_torchvision:
    print("[PIP] 检测到 MUSA/NPU 镜像缺少完整 torchvision，安装匹配 PyTorch 的 CPU 版 torchvision (不覆盖 torch) ...", flush=True)
    _t_ver_s = subprocess.check_output(
        [sys.executable, "-c", "import torch; print(torch.__version__.split('+')[0])"],
        text=True,
    ).strip()
    _t_mm = tuple(int(x) for x in _t_ver_s.split(".")[:2] if x.isdigit())
    _tv_map = {(2, 11): "0.26.0+cpu", (2, 10): "0.25.0+cpu", (2, 9): "0.24.1+cpu", (2, 8): "0.23.0+cpu", (2, 7): "0.22.1+cpu", (2, 6): "0.21.0+cpu", (2, 5): "0.20.1+cpu", (2, 4): "0.19.1+cpu"}
    _tv_ver = _tv_map.get(_t_mm)
    _tv_spec = f"torchvision=={_tv_ver}" if _tv_ver else "torchvision"
    subprocess.check_call([
        sys.executable, "-m", "pip", "install", "--no-deps", "--force-reinstall",
        _tv_spec, "--index-url", "https://download.pytorch.org/whl/cpu",
    ])

preserve_torchvision = (accel_type in ("musa", "npu")) or has_musa_or_npu

def _is_low_ram_4g() -> bool:
    from pathlib import Path
    limits = []
    for p in ("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"):
        try:
            raw = Path(p).read_text(encoding="utf-8").strip()
            if raw.isdigit() and int(raw) < (1 << 50):
                limits.append(int(raw))
        except Exception:
            pass
    try:
        for line in Path("/proc/meminfo").read_text(encoding="utf-8").splitlines():
            if line.startswith("MemAvailable:"):
                limits.append(int(line.split()[1]) * 1024)
                break
    except Exception:
        pass
    return bool(limits) and (0 < min(limits) < 4 * (1024 ** 3))

def _sub_ok(code: str) -> bool:
    return subprocess.call([sys.executable, "-c", code], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) == 0

low_ram_4g = _is_low_ram_4g()
missing = []
if low_ram_4g:
    from pathlib import Path as _P
    _tf_sp = importlib.util.find_spec("transformers")
    if (not _tf_sp) or (not _tf_sp.origin) or (not (_P(_tf_sp.origin).parent / "models" / "qwen3_vl").is_dir()) or (not (_P(_tf_sp.origin).parent / "models" / "qwen3").is_dir()):
        missing.append("transformers")
    _df_sp = importlib.util.find_spec("diffusers")
    if (not _df_sp) or (not _df_sp.origin) or (not (_P(_df_sp.origin).parent / "pipelines" / "qwenimage21").is_dir()) or (not (_P(_df_sp.origin).parent / "pipelines" / "flux2").is_dir()):
        missing.append("diffusers")
else:
    if not _sub_ok("import transformers as m; assert hasattr(m, 'Qwen3VLForConditionalGeneration') and hasattr(m, 'Qwen3ForCausalLM')"):
        missing.append("transformers")
    if not _sub_ok("import sys; sys.modules.setdefault('flashinfer', None); import diffusers as m; assert hasattr(m, 'QwenImage21Pipeline') and hasattr(m, 'Flux2KleinPipeline')"):
        missing.append("diffusers")

spec_checks = [
    ("accelerate", "accelerate"),
    ("modelscope", "modelscope"),
    ("huggingface_hub", "huggingface_hub"),
    ("hf_transfer", "hf-transfer"),
    ("fastapi", "fastapi"),
    ("uvicorn", "uvicorn"),
    ("multipart", "python-multipart"),
    ("ultralytics", "ultralytics"),
    ("rapidocr_onnxruntime", "rapidocr-onnxruntime"),
    ("kornia", "kornia"),
    ("timm", "timm"),
    ("einops", "einops"),
    ("PIL", "pillow"),
    ("cv2", "opencv-python-headless"),
    ("safetensors", "safetensors"),
    ("numpy", "numpy"),
    ("jinja2", "jinja2"),
]
if accel_type == "cuda" or ((not has_musa_or_npu) and is_x86_linux):
    spec_checks.append(("bitsandbytes", "bitsandbytes"))

for mod_name, dist_name in spec_checks:
    if importlib.util.find_spec(mod_name) is None:
        missing.append(mod_name)
        continue
    try:
        ver = str(importlib.metadata.version(dist_name)).split("+")[0]
        nums = [int(p) for p in ver.split(".")[:3] if p.isdigit()]
        if mod_name == "huggingface_hub" and not ((1, 5) <= tuple(nums[:2]) < (2, 0)):
            missing.append(mod_name)
        elif mod_name == "numpy" and (not nums or nums[0] >= 2):
            missing.append(mod_name)
        elif mod_name == "bitsandbytes" and tuple(nums[:2]) < (0, 45):
            missing.append(mod_name)
        elif mod_name == "jinja2" and tuple(nums[:3]) < (3, 1, 6):
            missing.append(mod_name)
    except Exception:
        missing.append(mod_name)

if not missing:
    print("[OK] 全部 Python 依赖已就绪，跳过 pip。", flush=True)
else:
    print(f"[PIP] 检测到缺失或版本不足组件: {missing} (preserve_torchvision={preserve_torchvision}) ...", flush=True)
    if os.path.isfile(constraints_file):
        # 锁定 numpy<2 与 huggingface_hub<2，防止 MUSA 原厂 torch 出现 NumPy 2.x _ARRAY_API 报错或 transformers 版本冲突
        c_txt = open(constraints_file, "r", encoding="utf-8").read()
        if "numpy" not in c_txt:
            c_txt += "numpy<2\nhuggingface_hub>=1.5.0,<2.0\n"
            open(constraints_file, "w", encoding="utf-8").write(c_txt)
    pure_pkgs = [
        "accelerate",
        "modelscope",
        "huggingface_hub>=1.5.0,<2.0",
        "hf_transfer",
        "fastapi",
        "uvicorn[standard]",
        "python-multipart",
        "rapidocr_onnxruntime",
        "einops",
        "pillow",
        "opencv-python-headless<4.12",
        "safetensors",
        "numpy<2",
        "scipy",
        "pyyaml",
        "psutil",
        "matplotlib",
        "tqdm",
        "requests",
        "packaging",
        "kornia_rs",
        "ultralytics-thop",
        "py-cpuinfo",
        "jinja2>=3.1.6",
    ]
    if "transformers" in missing:
        pure_pkgs.insert(0, "transformers>=5.17")
    if (accel_type == "cuda" or ((not has_musa_or_npu) and is_x86_linux)) and "bitsandbytes" in missing:
        pure_pkgs.append("bitsandbytes>=0.45.3")

    pip_base = [sys.executable, "-m", "pip", "install", "-U"]
    if os.path.isfile(constraints_file):
        pip_base += ["-c", constraints_file]
    try:
        subprocess.check_call(pip_base + pure_pkgs)
    except Exception as pip_exc:
        if "bitsandbytes>=0.45.3" in pure_pkgs and accel_type != "cuda":
            print(f"[WARN] 无卡/非CUDA模式预装 bitsandbytes 跳过 ({pip_exc})，安装其余依赖 ...", flush=True)
            pure_pkgs = [p for p in pure_pkgs if not p.startswith("bitsandbytes")]
            subprocess.check_call(pip_base + pure_pkgs)
        else:
            raise

    vision_pkgs = [p for p in ("timm", "kornia", "ultralytics") if p in missing]
    if vision_pkgs:
        if preserve_torchvision:
            subprocess.check_call([sys.executable, "-m", "pip", "install", "-U", "--no-deps", *vision_pkgs])
        else:
            subprocess.check_call(pip_base + vision_pkgs)

    if "diffusers" in missing:
        diff_sources = [
            "https://gh-proxy.com/https://github.com/huggingface/diffusers/archive/refs/heads/main.zip",
            "https://github.com/huggingface/diffusers/archive/refs/heads/main.zip",
            "git+https://github.com/huggingface/diffusers.git",
        ]
        installed_diff = False
        for src in diff_sources:
            try:
                subprocess.check_call([
                    sys.executable, "-m", "pip", "install", "-U",
                    "--no-deps", "--ignore-requires-python", "--timeout", "25", src,
                ])
                import site as _site
                _sp_dirs = list(_site.getsitepackages()) if hasattr(_site, "getsitepackages") else []
                _sp_dirs.append(_site.getusersitepackages())
                for _sp in _sp_dirs:
                    _di = os.path.join(_sp, "diffusers", "__init__.py")
                    _qi = os.path.join(_sp, "diffusers", "pipelines", "qwenimage21", "__init__.py")
                    _fi = os.path.join(_sp, "diffusers", "pipelines", "flux2", "__init__.py")
                    if os.path.isfile(_di) and os.path.isfile(_qi) and os.path.isfile(_fi):
                        installed_diff = True
                        break
                if installed_diff:
                    break
            except Exception as exc:
                print(f"[WARN] diffusers 安装源失败 ({src}): {exc}", flush=True)
        if not installed_diff:
            raise RuntimeError("无法安装包含 QwenImage21Pipeline 与 Flux2KleinPipeline 的 diffusers 主干版本")

if accel_type == "cuda":
    try:
        import torch as _t
        if tuple(_t.cuda.get_device_capability(0)) >= (8, 9) and importlib.util.find_spec("torchao") is None:
            print("[PIP] 为 sm_89+/Blackwell 显卡补装 torchao FP8 加速库 (锁定 PyTorch 版本) ...", flush=True)
            _t_mm = tuple(int(x) for x in str(_t.__version__).split("+")[0].split(".")[:2] if x.isdigit())
            _ao_spec = "torchao<0.15" if _t_mm < (2, 10) else "torchao"
            _ao_cmd = [sys.executable, "-m", "pip", "install", "-U"]
            if os.path.isfile(constraints_file):
                _ao_cmd += ["-c", constraints_file]
            _ao_cmd.append(_ao_spec)
            subprocess.check_call(_ao_cmd)
    except Exception as _ao_exc:
        print(f"[WARN] torchao 自动安装跳过 ({_ao_exc})，将回退默认精度模式。", flush=True)
PY

"${PYTHON_BIN}" - "${ACCEL_TYPE}" <<'VERIFY_DEPS_PY'
import importlib.metadata, importlib.util, sys
from pathlib import Path

def _is_low_ram_4g() -> bool:
    limits = []
    for p in ("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"):
        try:
            raw = Path(p).read_text(encoding="utf-8").strip()
            if raw.isdigit() and int(raw) < (1 << 50):
                limits.append(int(raw))
        except Exception:
            pass
    try:
        for line in Path("/proc/meminfo").read_text(encoding="utf-8").splitlines():
            if line.startswith("MemAvailable:"):
                limits.append(int(line.split()[1]) * 1024)
                break
    except Exception:
        pass
    return bool(limits) and (0 < min(limits) < 4 * (1024 ** 3))

np_ver = importlib.metadata.version("numpy")
assert int(np_ver.split(".")[0]) < 2, f"numpy 必须保持 <2，当前={np_ver}"
t_ver = importlib.metadata.version("torch")
tv_ver = importlib.metadata.version("torchvision")

if _is_low_ram_4g():
    t_mm = tuple(int(x) for x in t_ver.split("+")[0].split(".")[:2] if x.isdigit())
    assert t_mm >= (2, 6), f"torch 必须 >=2.6，当前={t_ver}"
    for m_name in ("transformers", "diffusers", "torchvision", "timm", "kornia", "ultralytics", "rapidocr_onnxruntime", "fastapi", "uvicorn"):
        assert importlib.util.find_spec(m_name) is not None, f"Missing module: {m_name}"
    df_dir = Path(importlib.util.find_spec("diffusers").origin).parent
    tf_dir = Path(importlib.util.find_spec("transformers").origin).parent
    assert (df_dir / "pipelines" / "qwenimage21").is_dir() and (df_dir / "pipelines" / "flux2").is_dir(), "Missing QwenImage21/Flux2 pipelines"
    assert (tf_dir / "models" / "qwen3_vl").is_dir() and (tf_dir / "models" / "qwen3").is_dir(), "Missing qwen3_vl/qwen3 models"
    print(f"[OK] 低内存无卡模式(<4GiB)依赖静态校验通过！numpy={np_ver} torch={t_ver} tv={tv_ver}", flush=True)
else:
    import torch
    accel = sys.argv[1].strip().lower()
    if accel == "musa":
        import torch_musa
        assert torch.musa.is_available(), "torch_musa 在安装后不可用！"
    elif accel == "npu":
        import torch_npu
        assert torch.npu.is_available(), "torch_npu 在安装后不可用！"
    elif accel == "cuda":
        assert torch.cuda.is_available(), "torch.cuda 在安装后不可用！"
    else:
        print("[OK] 当前处于无卡模式 (CPU)，跳过 GPU 设备断言，继续安装与校验模型文件。", file=sys.stderr, flush=True)
    if accel != "cuda":
        try:
            import flashinfer
        except Exception:
            sys.modules["flashinfer"] = None
    import torchvision, torchvision.ops, rapidocr_onnxruntime, fastapi, uvicorn
    from transformers.utils import is_torch_available
    assert is_torch_available(), f"transformers 未启用 PyTorch (torch={torch.__version__})"
    from transformers import Qwen3VLForConditionalGeneration, Qwen3ForCausalLM
    print("[OK] 依赖校验(1/2)通过: numpy=" + np_ver + " torch=" + torch.__version__ + " tv=" + torchvision.__version__, flush=True)
VERIFY_DEPS_PY

"${PYTHON_BIN}" - <<'VERIFY_DIFF_PY'
import sys
from pathlib import Path
limits = []
for p in ("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"):
    try:
        raw = Path(p).read_text(encoding="utf-8").strip()
        if raw.isdigit() and int(raw) < (1 << 50):
            limits.append(int(raw))
    except Exception:
        pass
if limits and (0 < min(limits) < 4 * (1024 ** 3)):
    sys.exit(0)
try:
    import flashinfer  # noqa: F401
except Exception:
    sys.modules["flashinfer"] = None
from diffusers import QwenImage21Pipeline, Flux2KleinPipeline
import timm, kornia, ultralytics
print("[OK] 依赖校验(2/2)通过: QwenImage21Pipeline + Flux2KleinPipeline + vision stack", flush=True)
VERIFY_DIFF_PY

rm -rf "${PIP_CACHE_DIR}"/* 2>/dev/null || true
echo "[3/4] 幂等同步并校验 7 套视觉模型与裂变 LoRA 权重至 ${ROOT_DIR}（aria2c 多线程 CDN 加速） ..."
if ! command -v aria2c >/dev/null 2>&1 && command -v apt-get >/dev/null 2>&1; then
  (apt-get update -qq && apt-get install -y -qq aria2) >/dev/null 2>&1 || true
fi
"${PYTHON_BIN}" - "${MODEL_ID}" "${TARGET_DIR}" "${BIREF_DIR}" "${YOLO_DIR}" "${LAMA_PT}" "${SCENE_MODEL_ID}" "${SCENE_TARGET_DIR}" "${MULTI_ANGLE_LORA_FILE}" <<'DL_PY'
import json, os, shutil, subprocess, sys, urllib.parse, urllib.request
from pathlib import Path

model_id, target_dir_s, biref_dir_s, yolo_dir_s, lama_pt_s, scene_model_id, scene_target_dir_s, multi_angle_lora_s = sys.argv[1:9]
target_dir = Path(target_dir_s)
biref_dir = Path(biref_dir_s)
yolo_dir = Path(yolo_dir_s)
lama_pt = Path(lama_pt_s)
scene_target_dir = Path(scene_target_dir_s)
multi_angle_lora_pt = Path(multi_angle_lora_s)

os.environ["HF_HUB_ENABLE_HF_TRANSFER"] = "1"
ARIA2 = shutil.which("aria2c")


def _verify_safetensors(p: Path) -> bool:
    if p.suffix.lower() != ".safetensors":
        return True
    try:
        import struct
        with p.open("rb") as f:
            raw_len = f.read(8)
            if len(raw_len) != 8:
                return False
            hdr_len = struct.unpack("<Q", raw_len)[0]
            if not (2 < hdr_len < 100_000_000):
                return False
            hdr = json.loads(f.read(hdr_len).decode("utf-8"))
        return any(k != "__metadata__" for k in hdr)
    except Exception:
        return False


def _dl_urls(urls: list[str], dst: Path, min_bytes: int) -> None:
    if dst.is_file() and dst.stat().st_size >= min_bytes:
        print(f"  [SKIP] {dst.name} 已就绪 ({dst.stat().st_size / 1024**2:.1f} MiB)", flush=True)
        return
    dst.parent.mkdir(parents=True, exist_ok=True)
    tmp = dst.with_suffix(dst.suffix + ".part")
    last_err = None
    for url in urls:
        try:
            print(f"  [DL] {url} -> {dst}", flush=True)
            if ARIA2:
                subprocess.check_call([
                    ARIA2, "-c", "-x", "16", "-s", "16", "-k", "4M",
                    "--connect-timeout=10", "--timeout=20", "--max-tries=2",
                    "--file-allocation=none", "--auto-file-renaming=false", "--allow-overwrite=true",
                    "-d", str(dst.parent), "-o", dst.name, url,
                ])
                if dst.is_file() and dst.stat().st_size >= min_bytes:
                    print(f"  [OK] {dst.name} ({dst.stat().st_size / 1024**2:.1f} MiB)", flush=True)
                    return
            else:
                req = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
                with urllib.request.urlopen(req, timeout=30) as resp, tmp.open("wb") as out:
                    shutil.copyfileobj(resp, out, length=1024 * 1024)
                if tmp.stat().st_size >= min_bytes:
                    tmp.replace(dst)
                    print(f"  [OK] {dst.name} ({dst.stat().st_size / 1024**2:.1f} MiB)", flush=True)
                    return
            last_err = RuntimeError(f"size < {min_bytes}")
        except Exception as exc:
            last_err = exc
            print(f"  [WARN] 下载源失败 ({url}): {exc}", flush=True)
    raise RuntimeError(f"无法下载 {dst.name}: {last_err}")


def _ms_aria2_download_repo(repo_id: str, dst_dir: Path, exclude_files: set[str] | None = None) -> bool:
    if not ARIA2:
        return False
    list_url = f"https://www.modelscope.cn/api/v1/models/{repo_id}/repo/files?Revision=master&Recursive=True"
    req = urllib.request.Request(list_url, headers={"User-Agent": "Mozilla/5.0"})
    with urllib.request.urlopen(req, timeout=30) as resp:
        payload = json.loads(resp.read().decode("utf-8"))
    files = [f for f in payload.get("Data", {}).get("Files", []) if f.get("Type") != "tree"]
    if not files:
        return False
    excl = exclude_files or set()
    dst_dir.mkdir(parents=True, exist_ok=True)
    pending: list[tuple[str, Path, int]] = []
    for f in files:
        rel = str(f.get("Path", "")).lstrip("/")
        exp_sz = int(f.get("Size", 0) or 0)
        if not rel or rel in excl:
            continue
        dst = dst_dir / rel
        inc = Path(str(dst) + ".incomplete")
        aria_ctrl = Path(str(dst) + ".aria2")
        if inc.is_file() and not dst.is_file() and not aria_ctrl.exists():
            dst.parent.mkdir(parents=True, exist_ok=True)
            inc.replace(dst)
        if dst.is_file() and not aria_ctrl.exists():
            if (exp_sz <= 0 or dst.stat().st_size == exp_sz) and _verify_safetensors(dst):
                continue
        pending.append((rel, dst, exp_sz))
    if not pending:
        print(f"  [SKIP] {dst_dir.name} 全部 {len(files)} 个文件已校验完整 ({dst_dir})", flush=True)
        return True
    manifest = dst_dir / ".aria2_manifest.txt"
    lines: list[str] = []
    for rel, dst, _ in pending:
        dst.parent.mkdir(parents=True, exist_ok=True)
        enc_rel = urllib.parse.quote(rel, safe="/")
        url = f"https://www.modelscope.cn/api/v1/models/{repo_id}/repo?Revision=master&FilePath={enc_rel}"
        lines.append(url)
        lines.append(f"  dir={dst.parent}")
        lines.append(f"  out={dst.name}")
    manifest.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(f"  [ARIA2] {repo_id}: {len(pending)} 个缺失/未完成文件启用 16 线程加速同步 ...", flush=True)
    subprocess.check_call([
        ARIA2, "-c", "-x", "16", "-s", "16", "-j", "3", "-k", "8M",
        "--file-allocation=none", "--auto-file-renaming=false", "--allow-overwrite=true",
        "--console-log-level=warn", "--summary-interval=15",
        "-i", str(manifest),
    ])
    manifest.unlink(missing_ok=True)
    for rel, dst, exp_sz in pending:
        if not dst.is_file() or (exp_sz > 0 and dst.stat().st_size != exp_sz) or (not _verify_safetensors(dst)):
            print(f"  [REDL] 断点文件校验未通过，单文件纯净重下: {rel}", flush=True)
            dst.unlink(missing_ok=True)
            Path(str(dst) + ".aria2").unlink(missing_ok=True)
            enc_rel = urllib.parse.quote(rel, safe="/")
            url = f"https://www.modelscope.cn/api/v1/models/{repo_id}/repo?Revision=master&FilePath={enc_rel}"
            subprocess.check_call([
                ARIA2, "-x", "16", "-s", "16", "-k", "8M",
                "--file-allocation=none", "--auto-file-renaming=false", "--allow-overwrite=true",
                "-d", str(dst.parent), "-o", dst.name, url,
            ])
            assert dst.is_file() and (exp_sz <= 0 or dst.stat().st_size == exp_sz) and _verify_safetensors(dst), f"{rel} 校验失败"
    print(f"  [OK] {dst_dir.name} 全部文件 aria2c 下载并校验完成！", flush=True)
    return True

# 1) YOLO11x-seg & YOLO11x-pose
_dl_urls([
    "https://hf-mirror.com/Ultralytics/YOLO11/resolve/main/yolo11x-seg.pt",
    "https://github.com/ultralytics/assets/releases/download/v8.3.0/yolo11x-seg.pt",
    "https://gh-proxy.com/https://github.com/ultralytics/assets/releases/download/v8.3.0/yolo11x-seg.pt",
], yolo_dir / "yolo11x-seg.pt", 80_000_000)

_dl_urls([
    "https://hf-mirror.com/Ultralytics/YOLO11/resolve/main/yolo11x-pose.pt",
    "https://github.com/ultralytics/assets/releases/download/v8.3.0/yolo11x-pose.pt",
    "https://gh-proxy.com/https://github.com/ultralytics/assets/releases/download/v8.3.0/yolo11x-pose.pt",
], yolo_dir / "yolo11x-pose.pt", 80_000_000)

# 2) big-lama.pt
_dl_urls([
    "https://hf-mirror.com/fashn-ai/LaMa/resolve/main/big-lama.pt",
    "https://github.com/enesmsahin/simple-lama-inpainting/releases/download/v0.1.0/big-lama.pt",
    "https://gh-proxy.com/https://github.com/enesmsahin/simple-lama-inpainting/releases/download/v0.1.0/big-lama.pt",
], lama_pt, 150_000_000)

# 3) BiRefNet
has_biref = (biref_dir / "config.json").is_file() and (any(biref_dir.glob("*.safetensors")) or any(biref_dir.glob("*.bin")))
if has_biref:
    print(f"  [SKIP] BiRefNet 已就绪 ({biref_dir})", flush=True)
else:
    print(f"  [DL] BiRefNet -> {biref_dir}", flush=True)
    try:
        if not _ms_aria2_download_repo("ZhengPeng7/BiRefNet", biref_dir):
            from modelscope.hub.snapshot_download import snapshot_download as ms_snapshot_download
            ms_snapshot_download("ZhengPeng7/BiRefNet", local_dir=str(biref_dir))
    except Exception as exc:
        print(f"  [WARN] ModelScope BiRefNet 失败 ({exc})，尝试 HF-Mirror ...", flush=True)
        from huggingface_hub import snapshot_download
        snapshot_download(repo_id="ZhengPeng7/BiRefNet", local_dir=str(biref_dir))

# 4) Qwen-Image-2.1-Turbo
print(f"  [SYNC] {model_id} -> {target_dir}", flush=True)
try:
    if not _ms_aria2_download_repo(model_id, target_dir):
        from modelscope.hub.snapshot_download import snapshot_download as ms_snapshot_download
        ms_snapshot_download(model_id, local_dir=str(target_dir))
except Exception as ms_exc:
    print(f"  [WARN] aria2/ModelScope 拉取失败 ({ms_exc})，切换 SDK 兜底 ...", flush=True)
    try:
        from modelscope.hub.snapshot_download import snapshot_download as ms_snapshot_download
        ms_snapshot_download(model_id, local_dir=str(target_dir))
    except Exception:
        from huggingface_hub import snapshot_download
        snapshot_download(repo_id=model_id, local_dir=str(target_dir))

# 5) 场景专职加速模型 FLUX.2-klein-9B（过滤重复根目录单文件，仅拉取标准 diffusers 权重约 32.35GB）
if scene_model_id.strip().lower() not in ("", "none", "off", "0"):
    print(f"  [SYNC] {scene_model_id} -> {scene_target_dir}", flush=True)
    excl_scene = {"flux-2-klein-4b.safetensors", "flux-2-klein-9b.safetensors"}
    try:
        if not _ms_aria2_download_repo(scene_model_id, scene_target_dir, exclude_files=excl_scene):
            from modelscope.hub.snapshot_download import snapshot_download as ms_snapshot_download
            ms_snapshot_download(scene_model_id, local_dir=str(scene_target_dir), ignore_patterns=list(excl_scene))
    except Exception as sc_exc:
        print(f"  [WARN] aria2/ModelScope 场景模型拉取失败 ({sc_exc})，切换 SDK 兜底 ...", flush=True)
        try:
            from modelscope.hub.snapshot_download import snapshot_download as ms_snapshot_download
            ms_snapshot_download(scene_model_id, local_dir=str(scene_target_dir), ignore_patterns=list(excl_scene))
        except Exception:
            from huggingface_hub import snapshot_download
            snapshot_download(repo_id=scene_model_id, local_dir=str(scene_target_dir), ignore_patterns=list(excl_scene))

# 6) 3D 多视角裂变 LoRA (Qwen-Image-2.1-Multiple-Angles-LoRA v2, ~304MB)
if str(multi_angle_lora_pt).strip().lower() not in ("", "none", "off", "0"):
    _dl_urls([
        "https://hf-mirror.com/akhaliq/Qwen-Image-2.1-Multiple-Angles-LoRA/resolve/main/checkpoints_v2/angles_v2_full_qwen21_multiple_angles_v2_qwen21_multiple_angles_v2_000001500.safetensors",
        "https://huggingface.co/akhaliq/Qwen-Image-2.1-Multiple-Angles-LoRA/resolve/main/checkpoints_v2/angles_v2_full_qwen21_multiple_angles_v2_qwen21_multiple_angles_v2_000001500.safetensors",
    ], multi_angle_lora_pt, 280_000_000)
    assert _verify_safetensors(multi_angle_lora_pt), f"多视角 LoRA 校验损坏: {multi_angle_lora_pt}"
DL_PY

echo "[4/4] 校验 7 套权重与管线可用性 ..."
"${PYTHON_BIN}" - "${TARGET_DIR}" "${BIREF_DIR}" "${YOLO_DIR}" "${LAMA_PT}" "${SCENE_MODEL_ID}" "${SCENE_TARGET_DIR}" "${MULTI_ANGLE_LORA_FILE}" <<'VERIFY_PY'
import json, struct, sys, zipfile
from pathlib import Path

def _is_low_ram_4g() -> bool:
    limits = []
    for p in ("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"):
        try:
            raw = Path(p).read_text(encoding="utf-8").strip()
            if raw.isdigit() and int(raw) < (1 << 50):
                limits.append(int(raw))
        except Exception:
            pass
    try:
        for line in Path("/proc/meminfo").read_text(encoding="utf-8").splitlines():
            if line.startswith("MemAvailable:"):
                limits.append(int(line.split()[1]) * 1024)
                break
    except Exception:
        pass
    return bool(limits) and (0 < min(limits) < 4 * (1024 ** 3))

def _verify_safetensors_hdr(p: Path) -> bool:
    with p.open("rb") as f:
        hdr_len = struct.unpack("<Q", f.read(8))[0]
        assert 2 < hdr_len < 100_000_000, f"Invalid safetensors header length in {p}"
        hdr = json.loads(f.read(hdr_len).decode("utf-8"))
        return any(k != "__metadata__" for k in hdr)

target_dir, biref_dir, yolo_dir, lama_pt = [Path(x) for x in sys.argv[1:5]]
scene_model_id = sys.argv[5].strip()
scene_target_dir = Path(sys.argv[6])
multi_angle_lora_pt = Path(sys.argv[7])
assert (target_dir / "model_index.json").is_file(), f"Missing model_index.json in {target_dir}"
assert (biref_dir / "config.json").is_file(), f"Missing BiRefNet config.json in {biref_dir}"
assert (yolo_dir / "yolo11x-seg.pt").is_file() and (yolo_dir / "yolo11x-seg.pt").stat().st_size >= 80_000_000, f"Invalid yolo11x-seg.pt in {yolo_dir}"
assert (yolo_dir / "yolo11x-pose.pt").is_file() and (yolo_dir / "yolo11x-pose.pt").stat().st_size >= 80_000_000, f"Invalid yolo11x-pose.pt in {yolo_dir}"
assert lama_pt.is_file() and lama_pt.stat().st_size >= 150_000_000 and zipfile.is_zipfile(str(lama_pt)), f"Invalid big-lama.pt: {lama_pt}"

scene_tag = "disabled"
if scene_model_id.lower() not in ("", "none", "off", "0"):
    assert (scene_target_dir / "model_index.json").is_file(), f"Missing model_index.json in {scene_target_dir}"
    assert (scene_target_dir / "transformer").is_dir(), f"Missing transformer dir in {scene_target_dir}"
    scene_tag = scene_target_dir.name
assert multi_angle_lora_pt.is_file() and _verify_safetensors_hdr(multi_angle_lora_pt), f"Invalid multi_angle LoRA in {multi_angle_lora_pt}"

if _is_low_ram_4g():
    q_st = list((target_dir / "transformer").glob("*.safetensors"))
    assert q_st and _verify_safetensors_hdr(q_st[0]), f"Missing/invalid Qwen2.1 transformer safetensors in {target_dir}"
    if scene_tag != "disabled":
        s_st = list((scene_target_dir / "transformer").glob("*.safetensors"))
        assert s_st and _verify_safetensors_hdr(s_st[0]), f"Missing/invalid FLUX2 transformer safetensors in {scene_target_dir}"
else:
    import gc, torch
    try:
        import flashinfer  # noqa: F401
    except Exception:
        sys.modules["flashinfer"] = None
    from diffusers import QwenImage21Pipeline, Flux2KleinPipeline
    from safetensors import safe_open
    _ = torch.jit.load(str(lama_pt), map_location="cpu")
    del _
    gc.collect()
    with safe_open(str(multi_angle_lora_pt), framework="pt", device="cpu") as sf:
        assert len(list(sf.keys())) > 0, f"Empty safetensors in {multi_angle_lora_pt}"

print(f"[READY_ALL_7_MODELS] Qwen2.1={target_dir.name}, Scene={scene_tag}, MultiAngleLoRA={multi_angle_lora_pt.name}, BiRefNet, YOLO11x-seg/pose, LaMa 全部校验通过！")
VERIFY_PY

# 可选预编码 FLUX.2-klein-9B 的 8 条预设空镜提示词（在无卡模式预先落盘，有卡多路并发开机免重复读 15.3G TE 权重）
EMBED_CACHE_FILE="${SCENE_TARGET_DIR}/.preset_prompt_embeds_v2.pt"
if [[ -f "${SCENE_TARGET_DIR}/model_index.json" && ! -f "${EMBED_CACHE_FILE}" ]]; then
  echo "[PRE-ENCODE] 预生成 FLUX.2-klein-9B 空镜提示词缓存 (.preset_prompt_embeds_v2.pt) ..."
  "${PYTHON_BIN}" - "${SCENE_TARGET_DIR}" "${EMBED_CACHE_FILE}" "${WORK_DIR}" <<'PRE_PY' || echo "[WARN] Will encode FLUX2 prompts on first server start"
import os, sys
from pathlib import Path

def _avail_ram_bytes() -> int:
    limits = []
    for p in ("/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"):
        try:
            raw = Path(p).read_text(encoding="utf-8").strip()
            if raw.isdigit() and int(raw) < (1 << 50):
                limits.append(int(raw))
        except Exception:
            pass
    try:
        for line in Path("/proc/meminfo").read_text(encoding="utf-8").splitlines():
            if line.startswith("MemAvailable:"):
                limits.append(int(line.split()[1]) * 1024)
                break
    except Exception:
        pass
    return min(limits) if limits else 0

_ram_avail = _avail_ram_bytes()
if 0 < _ram_avail < 24 * (1024 ** 3):
    print(f"[SKIP] 当前容器可用内存 {_ram_avail / 1024**3:.1f} GiB < 24GiB（无卡模式），跳过 15.3GB Qwen3 预编码，有卡开机时将自动生成缓存。", flush=True)
    raise SystemExit(0)

import torch
try:
    import flashinfer  # noqa: F401
except Exception:
    sys.modules["flashinfer"] = None
from diffusers import Flux2KleinPipeline

scene_dir = Path(sys.argv[1])
out_pt = Path(sys.argv[2])
work_dir = Path(sys.argv[3])
sys.path.insert(0, str(work_dir))
try:
    import fast_vision_server as fvs
    base_prompts = (
        fvs.FLUX2_ENV_PROMPT_HANDHELD,
        fvs.FLUX2_ENV_PROMPT_TABLETOP,
        fvs.FLUX2_ENV_PROMPT_INDOOR,
        fvs.FLUX2_ENV_PROMPT_OUTDOOR,
    )
    suffix = fvs.FLUX2_ENV_RETRY_SUFFIX
except Exception:
    base_prompts = (
        "Seamlessly refine the inpainted central region of the image so the behind-the-hand background (wall, fence, sky, floor, or blurred room) matches the exact lighting, blur depth, color, and perspective of the surrounding photograph. Remove any remaining hand, fingers, product, or smudge; ZERO invented objects, ZERO text, ZERO white borders.",
        "Seamlessly restore the clean tabletop or floor surface matching the exact lighting, camera perspective, and existing table or ground texture of the photograph. Completely remove any foreground product, human hand, shadows, branded packaging boxes, logos, and text; keep the background realistic with ZERO white borders.",
        "Seamlessly refine the inpainted indoor room background photograph matching the exact lighting, wall and floor materials, color temperature, and straight architectural perspective. Completely remove any people, limbs, garments, shoes, bags, projected shadows, and text watermarks; keep a pure empty indoor photograph with ZERO white borders.",
        "Seamlessly refine the inpainted outdoor architectural or street background photograph matching the exact lighting, pavement, wall, rail, foliage textures, and straight continuous geometry. Completely remove any people, limbs, garments, shoes, bags, cast shadows, and text watermarks; keep a pure empty outdoor photograph with ZERO white borders.",
    )
    suffix = " Completely eliminate any remaining foreground person or product silhouette, ghost shadow, smudge patch, or white border while keeping background geometry straight and continuous."

all_prompts = base_prompts + tuple(f"{p}{suffix}" for p in base_prompts)
pipe = Flux2KleinPipeline.from_pretrained(str(scene_dir), torch_dtype=torch.bfloat16, local_files_only=True)
cache = {}
with torch.inference_mode():
    pipe.text_encoder.eval()
    pipe.text_encoder.to("cpu")
    for pt in all_prompts:
        emb = pipe._get_qwen3_prompt_embeds(
            text_encoder=pipe.text_encoder,
            tokenizer=pipe.tokenizer,
            prompt=[pt],
            device="cpu",
            max_sequence_length=512,
            hidden_states_layers=(9, 18, 27),
        )
        cache[pt] = emb.detach().to("cpu", dtype=torch.bfloat16)
tmp_pt = out_pt.with_name(f"{out_pt.name}.tmp.{os.getpid()}")
torch.save(cache, str(tmp_pt))
os.replace(str(tmp_pt), str(out_pt))
print(f"[OK] FLUX.2-klein 预设提示词缓存已落盘 ({len(cache)} 条): {out_pt}")
PRE_PY
fi
