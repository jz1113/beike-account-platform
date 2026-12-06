#!/usr/bin/env bash
set -euo pipefail

# PRO 6000 / 多云卡 v6.3.0 横向分片并行总控脚本
# 功能：
#   1) 按各待洗类目的真实原图张数执行 LPT 负载均衡分片，均分给 N 台云显卡
#   2) 支持直接粘贴 AutoDL SSH 连接串 (GPU_SSH_SPECS) 或 ~/.ssh/config 别名 (GPU_HOSTS)
#   3) 每台卡内部自动启用双实例(:6006+:6007) + 边生成边回传 + 拉回后自动清理云端数据
#   4) 每台卡跑完自己分片后可各自立即关机省费 (AUTO_SHUTDOWN_REMOTE=1)，互不空等
#   5) 全部拉回后在本机调用 `distiller_tool.py merge-packs` 按 SHA-256 去重无损合并至主库，并原生渲染 PingFang SC 色卡
#
# 用法示例：
#   DRY_RUN_PLAN=1 GPU_SSH_SPECS="root@host1:46333,root@host2:38122" POOL_DIR="/Volumes/H/运动户外_精品池/剩余类目" bash run_multigpu_sharded_pro6000.sh
#   GPU_SSH_SPECS="root@host1:46333,root@host2:38122" POOL_DIR="/Volumes/H/运动户外_精品池/在产类目" bash run_multigpu_sharded_pro6000.sh

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_SCRIPTS_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
POOL_ROOT="${POOL_ROOT:-/Volumes/H/运动户外_精品池}"
POOL_DIR="${POOL_DIR:-${POOL_ROOT}/在产类目}"
if [[ -z "${OUT_ROOT:-}" ]]; then
  if [[ -d "/Volumes/H/种草图文资产库" ]]; then
    OUT_ROOT="/Volumes/H/种草图文资产库"
  elif [[ -d "/Volumes/H/运动户外_精品资产库" ]]; then
    OUT_ROOT="/Volumes/H/运动户外_精品资产库"
  else
    OUT_ROOT="/Volumes/H/种草图文资产库"
  fi
fi
STAGING_ROOT="${STAGING_ROOT:-/Volumes/H/运动户外_分片暂存}"
BATCH_SIZE_CATS="${BATCH_SIZE_CATS:-2}"
AUTO_ARCHIVE_CLEANED="${AUTO_ARCHIVE_CLEANED:-1}"
AUTO_SHUTDOWN_REMOTE="${AUTO_SHUTDOWN_REMOTE:-1}"
CLEAN_REMOTE_AFTER_PULL="${CLEAN_REMOTE_AFTER_PULL:-1}"
DRY_RUN_PLAN="${DRY_RUN_PLAN:-0}"
UV_BIN="/Users/huayuzulin/.local/bin/uv"

if [[ -z "${GPU_SSH_SPECS:-}" && -z "${GPU_HOSTS:-}" ]]; then
  echo "[ERR] 请提供 GPU_SSH_SPECS（如 \"root@host1:46333,root@host2:38122\"）或 GPU_HOSTS（如 \"autodl-h3,autodl-h4\"）" >&2
  exit 1
fi
if [[ ! -d "${POOL_DIR}" ]]; then
  echo "[ERR] 未找到待清洗素材目录: ${POOL_DIR}" >&2
  exit 1
fi

PLAN_JSON="$(python3 - "${POOL_DIR}" "${GPU_SSH_SPECS:-}" "${GPU_HOSTS:-}" "${TARGET_CATS_OVERRIDE:-}" "${STAGING_ROOT}" "${DRY_RUN_PLAN}" <<'PLAN_PY'
import json, re, sys
from pathlib import Path

pool_dir = Path(sys.argv[1])
specs_raw = sys.argv[2].strip()
hosts_raw = sys.argv[3].strip()
cats_override = sys.argv[4].strip()
staging_root = Path(sys.argv[5])
dry_run_plan = str(sys.argv[6]).strip() == "1"

nodes: list[dict] = []
if specs_raw:
    for idx, raw in enumerate([x.strip() for x in specs_raw.split(",") if x.strip()], 1):
        alias = f"shard-gpu-{idx}"
        m_ssh = re.search(r"-p\s*(\d+)\s+([^@\s]+)@([^\s]+)", raw)
        m_hp = re.match(r"^(?:([^@\s]+)@)?([^:\s]+):(\d+)$", raw)
        if m_ssh:
            port, user, host = m_ssh.group(1), m_ssh.group(2), m_ssh.group(3)
        elif m_hp:
            user, host, port = (m_hp.group(1) or "root"), m_hp.group(2), m_hp.group(3)
        else:
            raise SystemExit(f"[ERR] 无法解析 GPU_SSH_SPECS 节点: {raw!r}（支持 user@host:port 或 ssh -p PORT user@host）")
        nodes.append({"idx": idx, "alias": alias, "user": user, "host": host, "port": int(port), "custom": True})
else:
    for idx, h in enumerate([x.strip() for x in hosts_raw.split(",") if x.strip()], 1):
        nodes.append({"idx": idx, "alias": h, "custom": False})

if not nodes:
    raise SystemExit("[ERR] 未解析出有效 GPU 节点")

img_exts = {".jpg", ".jpeg", ".png", ".webp"}
target_set = {c.strip() for c in cats_override.split(",") if c.strip()} if cats_override else None
cat_counts: list[tuple[str, int]] = []
for d in sorted(pool_dir.iterdir()):
    if not d.is_dir() or d.name.startswith("."):
        continue
    if target_set is not None and d.name not in target_set:
        continue
    if target_set is None and d.name == "冲锋衣裤":
        continue
    cnt = sum(1 for p in d.rglob("*") if p.is_file() and not p.name.startswith("._") and p.suffix.lower() in img_exts)
    if cnt > 0:
        cat_counts.append((d.name, cnt))

if not cat_counts:
    raise SystemExit(f"[ERR] {pool_dir} 下无待清洗类目图片")

# LPT 贪心负载均衡：按类目原图张数降序分配给当前总张数最少的 GPU 节点
cat_counts.sort(key=lambda x: (-x[1], x[0]))
shards = [{"node": n, "cats": [], "images": 0} for n in nodes]
for cat_name, cnt in cat_counts:
    target_shard = min(shards, key=lambda s: (s["images"], len(s["cats"]), s["node"]["idx"]))
    target_shard["cats"].append(cat_name)
    target_shard["images"] += cnt

ssh_cfg_path = staging_root / "multigpu_ssh_config"
if (not dry_run_plan) and any(n["custom"] for n in nodes):
    (staging_root / "logs").mkdir(parents=True, exist_ok=True)
    id_files = [str(p) for p in (Path.home() / ".ssh" / "autodl_ed25519", Path.home() / ".ssh" / "id_ed25519", Path.home() / ".ssh" / "id_rsa") if p.is_file()]
    lines = []
    for n in nodes:
        if not n["custom"]:
            continue
        lines.append(f"Host {n['alias']}")
        lines.append(f"    HostName {n['host']}")
        lines.append(f"    Port {n['port']}")
        lines.append(f"    User {n['user']}")
        for idf in id_files:
            lines.append(f"    IdentityFile {idf}")
        lines.append("    IdentitiesOnly yes")
        lines.append("    StrictHostKeyChecking no")
        lines.append("    UserKnownHostsFile /dev/null")
        lines.append("")
    ssh_cfg_path.write_text("\n".join(lines), encoding="utf-8")
elif not dry_run_plan:
    (staging_root / "logs").mkdir(parents=True, exist_ok=True)

print(json.dumps({
    "total_categories": len(cat_counts),
    "total_images": sum(c for _, c in cat_counts),
    "ssh_config_file": str(ssh_cfg_path) if ((not dry_run_plan) and ssh_cfg_path.is_file()) else "",
    "shards": [
        {
            "idx": s["node"]["idx"],
            "alias": s["node"]["alias"],
            "images": s["images"],
            "cat_count": len(s["cats"]),
            "categories": sorted(s["cats"]),
        }
        for s in shards if s["cats"]
    ],
}, ensure_ascii=False))
PLAN_PY
)"

python3 - "${PLAN_JSON}" <<'PRINT_PY'
import json, sys
plan = json.loads(sys.argv[1])
print(f"=== [多卡 LPT 均衡分片计划] 共 {plan['total_categories']} 个类目 / {plan['total_images']} 张原图 -> {len(plan['shards'])} 台云显卡 ===")
for s in plan["shards"]:
    preview = ",".join(s["categories"][:6]) + ("..." if len(s["categories"]) > 6 else "")
    print(f"  Shard #{s['idx']} [{s['alias']}]: {s['cat_count']:3d} 类目 | {s['images']:4d} 张原图 | {preview}")
PRINT_PY

if [[ "${DRY_RUN_PLAN}" == "1" ]]; then
  echo "[DRY_RUN_PLAN=1] 仅输出均衡分片计划，未发起远端连接。"
  exit 0
fi

SSH_CFG_FILE="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1]).get("ssh_config_file",""))' "${PLAN_JSON}")"

PIDS=()
SHARD_INDICES=()
SHARD_DIRS=()
SHARD_CATS_LIST=()

while IFS=$'\t' read -r s_idx s_alias s_cats; do
  s_out="${STAGING_ROOT}/shard_${s_idx}"
  s_log="${STAGING_ROOT}/logs/shard_${s_idx}.log"
  mkdir -p "${s_out}/动作" "${s_out}/场景" "${s_out}/色卡" "${s_out}/规则"
  local_port=$((16006 + (s_idx - 1) * 10))
  echo "=== 启动 Shard #${s_idx} (${s_alias}, 隧道 :${local_port}/:$((local_port + 1))) -> ${s_log} ==="
  (
    SSH_HOST="${s_alias}" \
    SSH_CONFIG_FILE="${SSH_CFG_FILE}" \
    LOCAL_TUNNEL_PORT="${local_port}" \
    POOL_ROOT="${POOL_ROOT}" \
    POOL_CORE="${POOL_DIR}" \
    OUT_ROOT="${s_out}" \
    TARGET_CATS_OVERRIDE="${s_cats}" \
    BATCH_SIZE_CATS="${BATCH_SIZE_CATS}" \
    AUTO_ARCHIVE_CLEANED="0" \
    AUTO_SHUTDOWN_REMOTE="${AUTO_SHUTDOWN_REMOTE}" \
    CLEAN_REMOTE_AFTER_PULL="${CLEAN_REMOTE_AFTER_PULL}" \
    bash "${SCRIPT_DIR}/run_curated_2h_batch_pro6000.sh"
  ) > "${s_log}" 2>&1 &
  PIDS+=("$!")
  SHARD_INDICES+=("${s_idx}")
  SHARD_DIRS+=("${s_out}")
  SHARD_CATS_LIST+=("${s_cats}")
done < <(python3 - "${PLAN_JSON}" <<'ROWS_PY'
import json, sys
for s in json.loads(sys.argv[1])["shards"]:
    print(f"{s['idx']}\t{s['alias']}\t{','.join(s['categories'])}")
ROWS_PY
)

SUCCEEDED_SHARDS=()
SUCCEEDED_CATS=()
FAILED_SHARDS=()

for i in "${!PIDS[@]}"; do
  pid="${PIDS[$i]}"
  s_idx="${SHARD_INDICES[$i]}"
  s_out="${SHARD_DIRS[$i]}"
  s_cats="${SHARD_CATS_LIST[$i]}"
  if wait "${pid}"; then
    echo "[SHARD_OK] Shard #${s_idx} 全部跑完、拉回并通过分片验收 -> ${s_out}"
    SUCCEEDED_SHARDS+=("${s_out}")
    SUCCEEDED_CATS+=("${s_cats}")
  else
    echo "[SHARD_ERR] Shard #${s_idx} 异常退出，请查看日志: ${STAGING_ROOT}/logs/shard_${s_idx}.log" >&2
    FAILED_SHARDS+=("${s_idx}")
  fi
done

if [[ "${#SUCCEEDED_SHARDS[@]}" -eq 0 ]]; then
  echo "[ERR] 无成功完成的分片可合并。" >&2
  exit 1
fi

JOINED_SHARDS="$(IFS=,; echo "${SUCCEEDED_SHARDS[*]}")"
echo "=== [MERGE] 无损顺延合并 ${#SUCCEEDED_SHARDS[@]} 个分片至主资产库 ${OUT_ROOT}（本机渲染 PingFang SC 色卡） ==="
"${UV_BIN}" run --with pillow --with numpy python3 \
  "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
  merge-packs --target-dir "${OUT_ROOT}" --shard-dirs "${JOINED_SHARDS}"

if [[ "${AUTO_ARCHIVE_CLEANED}" == "1" ]]; then
  CLEANED_DIR="${POOL_ROOT}/已经清洗"
  mkdir -p "${CLEANED_DIR}"
  for cats_csv in "${SUCCEEDED_CATS[@]}"; do
    IFS=',' read -ra ARR <<< "${cats_csv}"
    for c in "${ARR[@]}"; do
      c_fs="${c//\//_}"
      if [[ -d "${POOL_DIR}/${c_fs}" && ! -e "${CLEANED_DIR}/${c_fs}" ]]; then
        mv "${POOL_DIR}/${c_fs}" "${CLEANED_DIR}/${c_fs}"
      fi
    done
  done
  echo "[AUTO_ARCHIVE] 已将已完成分片类目归档至 ${CLEANED_DIR}"
fi

if [[ "${#FAILED_SHARDS[@]}" -gt 0 ]]; then
  echo "[WARN] 部分分片未完成（${FAILED_SHARDS[*]}），成功分片已安全并入主资产库。" >&2
  exit 2
fi
echo "[ALL_MULTIGPU_DONE] 全部 ${#SUCCEEDED_SHARDS[@]} 个分片已并发清洗、合并与终验 PASS -> ${OUT_ROOT}"
