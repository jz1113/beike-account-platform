#!/usr/bin/env bash
set -euo pipefail

# 一键启动 PRO 6000 2 小时极速批跑任务：
# 1) 同步最新 v5.4.0 服务端与清洗脚本并重启 :6006
# 2) 将 11 个在产核心类目精品池 (~240 MB) + 现有 03_system_assets_pack (~520 MB) 增量传至云端 /root/autodl-tmp
# 3) 云端本机直连 127.0.0.1:6006 并发执行：
#    - 修复现有「冲锋衣裤」中的缺线动作与残次空镜 (--repair-broken)
#    - 洗出其余 10 个在产核心类目的动作线稿、实景空镜、人设、色卡与光学/光影规则
# 4) 校验 PASS 后自动清理重复大图并打包回传本机 /Volumes/H/运动户外_精品资产库
#
# 用法：bash run_curated_2h_batch_pro6000.sh [可选新SSH端口号]

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"
SKILL_SCRIPTS_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
POOL_ROOT="/Volumes/H/运动户外_精品池"
POOL_CORE="${POOL_ROOT}/在产类目"
OUT_ROOT="${OUT_ROOT:-/Volumes/H/运动户外_精品资产库}"
NEW_PORT="${1:-}"

if [[ ! -d "${POOL_CORE}" ]]; then
  echo "[ERR] 未找到在产类目精品池目录: ${POOL_CORE}" >&2
  exit 1
fi
if [[ ! -d "${OUT_ROOT}/03_system_assets_pack" ]]; then
  echo "[ERR] 未找到存量动态资产包目录: ${OUT_ROOT}/03_system_assets_pack" >&2
  exit 1
fi

echo "=== [1/5] 部署 PRO 6000 v5.4.0 服务端并打通 SSH 隧道 ==="
if [[ -n "${NEW_PORT}" ]]; then
  bash "${SCRIPT_DIR}/deploy_and_tunnel_pro6000.sh" "${NEW_PORT}"
else
  bash "${SCRIPT_DIR}/deploy_and_tunnel_pro6000.sh"
fi

echo "=== [2/5] 上传客户端脚本/resources 与精品池/存量资产包至云端 /root/autodl-tmp ==="
ssh -o BatchMode=yes autodl-h3 "mkdir -p /root/autodl-tmp/fast_distill/scripts /root/autodl-tmp/fast_distill/resources /root/autodl-tmp/logs /root/autodl-tmp/curated_batch/input /root/autodl-tmp/curated_batch/out/.distill_cache /root/autodl-tmp/curated_batch/pool_cache"

scp -o ConnectTimeout=20 \
  "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
  "${SKILL_SCRIPTS_DIR}/dynamic_distiller.py" \
  "${SKILL_SCRIPTS_DIR}/v4_common.py" \
  "${SKILL_SCRIPTS_DIR}/gateway_client.py" \
  "${SKILL_SCRIPTS_DIR}/async_task_logger.py" \
  "${SKILL_SCRIPTS_DIR}/corpus_prescreener.py" \
  autodl-h3:/root/autodl-tmp/fast_distill/scripts/

if [[ -d "${SKILL_DIR}/resources" ]]; then
  rsync -az "${SKILL_DIR}/resources/" autodl-h3:/root/autodl-tmp/fast_distill/resources/
fi

# 增量同步在产精品池原图 (~240MB) 与预筛断点缓存 (~27MB)
rsync -az --delete "${POOL_CORE}/" autodl-h3:/root/autodl-tmp/curated_batch/input/
if [[ -f "${POOL_ROOT}/.distill_cache/v40_scanned_posts_curated_quota.json" ]]; then
  rsync -az "${POOL_ROOT}/.distill_cache/v40_scanned_posts_curated_quota.json" autodl-h3:/root/autodl-tmp/curated_batch/pool_cache/
fi
# 增量同步当前已有资产包（保留冲锋衣裤 309 动作 + 354 空镜并供 --repair-broken 就地补全缺线）
rsync -az --delete "${OUT_ROOT}/03_system_assets_pack/" autodl-h3:/root/autodl-tmp/curated_batch/out/03_system_assets_pack/

# 自动发现「在产类目」中尚未生成的其余类目（排除已具备全套资产的冲锋衣裤，避免覆盖已有 309+354 资产）
TARGET_CATS="$(python3 - "${POOL_CORE}" <<'PY'
import sys
from pathlib import Path
root = Path(sys.argv[1])
cats = sorted(d.name for d in root.iterdir() if d.is_dir() and not d.name.startswith(".") and d.name != "冲锋衣裤")
print(",".join(cats))
PY
)"
echo "[INFO] 本次增量清洗目标类目: ${TARGET_CATS}"

echo "=== [3/5] 云端本机回环分步执行 personas -> poses(--repair-broken) -> scenes(--repair-broken) ==="
DETACH_REMOTE="${DETACH_REMOTE:-0}"

ssh -o BatchMode=yes autodl-h3 "TARGET_CATS='${TARGET_CATS}' bash -s" <<'UPLOAD_SCRIPT_EOF'
set -euo pipefail
mkdir -p /root/autodl-tmp/curated_batch /root/autodl-tmp/logs
rm -f /root/autodl-tmp/logs/curated_batch.exitcode

cat > /root/autodl-tmp/curated_batch/run_remote_steps.sh <<REMOTE_BODY_EOF
#!/usr/bin/env bash
set -euo pipefail
export PATH="/root/miniconda3/bin:\$PATH"
OUT="/root/autodl-tmp/curated_batch/out"
IN="/root/autodl-tmp/curated_batch/input"
TARGET_CATS="${TARGET_CATS}"
EXIT_FILE="/root/autodl-tmp/logs/curated_batch.exitcode"

trap 'rc=\$?; echo "\${rc}" > "\${EXIT_FILE}"' EXIT

mkdir -p "\${IN}/.distill_cache" /root/autodl-tmp/logs
if [[ -f /root/autodl-tmp/curated_batch/pool_cache/v40_scanned_posts_curated_quota.json ]]; then
  cp -f /root/autodl-tmp/curated_batch/pool_cache/v40_scanned_posts_curated_quota.json "\${IN}/.distill_cache/"
fi
ln -sfn 03_system_assets_pack "\${OUT}/system_assets_pack"

echo "[BATCH_START] \$(date -Iseconds) target_cats=\${TARGET_CATS}"
for st in personas poses scenes; do
  echo "[STEP_START] \${st} \$(date -Iseconds)"
  extra_flag=""
  if [[ "\${st}" == "poses" || "\${st}" == "scenes" ]]; then
    extra_flag="--repair-broken"
  fi
  python3 /root/autodl-tmp/fast_distill/scripts/distiller_tool.py distill-dynamic \
    --input-dir "\${IN}" \
    --out-dir "\${OUT}" \
    --categories "\${TARGET_CATS}" \
    --h3-url http://127.0.0.1:6006 \
    --vlm-url http://127.0.0.1:6006 \
    --h3-concurrency 7 \
    --concurrency 8 \
    --scan-preset curated \
    \${extra_flag} \
    --step "\${st}"
done
rm -f "\${OUT}/.distill_cache"/v40_env_*.png "\${OUT}/.distill_cache"/v40_env_*.jpg "\${OUT}/.distill_cache"/v41_pose_*.png "\${OUT}/.distill_cache"/v41_pose_*.jpg "\${OUT}/.distill_cache"/v40_pose_*.png "\${OUT}/.distill_cache"/v40_pose_*.jpg || true
echo "[BATCH_DONE] \$(date -Iseconds)"
REMOTE_BODY_EOF

chmod +x /root/autodl-tmp/curated_batch/run_remote_steps.sh
nohup bash /root/autodl-tmp/curated_batch/run_remote_steps.sh < /dev/null > /root/autodl-tmp/logs/curated_batch.log 2>&1 &
PID=$!
echo "${PID}" > /root/autodl-tmp/logs/curated_batch.pid
echo "[REMOTE_STARTED] pid=${PID} log=/root/autodl-tmp/logs/curated_batch.log"
UPLOAD_SCRIPT_EOF

if [[ "${DETACH_REMOTE}" == "1" ]]; then
  echo "[DETACH_REMOTE=1] 已完成上传并在云端 nohup 后台启动批跑，跳过等待与本地收尾。"
  exit 0
fi

echo "[INFO] 正在轮询等待云端批跑完成 (耐断网模式，每 30 秒探活一次)..."
while true; do
  EC="$(ssh -o BatchMode=yes -o ConnectTimeout=15 -o ServerAliveInterval=30 -o ServerAliveCountMax=20 autodl-h3 "cat /root/autodl-tmp/logs/curated_batch.exitcode 2>/dev/null || true")"
  if [[ -n "${EC}" ]]; then
    echo "[REMOTE_FINISHED] exitcode=${EC}"
    if [[ "${EC}" != "0" ]]; then
      ssh -o BatchMode=yes autodl-h3 "tail -n 60 /root/autodl-tmp/logs/curated_batch.log" || true
      exit "${EC}"
    fi
    break
  fi
  sleep 30
done

echo "=== [4/5] 增量拉回云端产出的瘦身资产包 (.jpg) ==="
rsync -az --delete autodl-h3:/root/autodl-tmp/curated_batch/out/03_system_assets_pack/ "${OUT_ROOT}/03_system_assets_pack/"
ln -sfn "03_system_assets_pack" "${OUT_ROOT}/system_assets_pack"

echo "=== [5/5] 本机 macOS PingFang SC 渲染色卡 (colors) + 规则 (rules) + 终验 validate-dynamic ==="
mkdir -p "${POOL_CORE}/.distill_cache"
if [[ -f "${POOL_ROOT}/.distill_cache/v40_scanned_posts_curated_quota.json" && ! -f "${POOL_CORE}/.distill_cache/v40_scanned_posts_curated_quota.json" ]]; then
  cp -f "${POOL_ROOT}/.distill_cache/v40_scanned_posts_curated_quota.json" "${POOL_CORE}/.distill_cache/"
fi
for local_st in colors rules; do
  /Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
    "${SKILL_SCRIPTS_DIR}/distiller_tool.py" distill-dynamic \
    --input-dir "${POOL_CORE}" \
    --out-dir "${OUT_ROOT}" \
    --categories "${TARGET_CATS}" \
    --scan-preset curated \
    --step "${local_st}"
done
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
  validate-dynamic --out-dir "${OUT_ROOT}"
