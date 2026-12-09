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
if [[ -n "${INPUT_DIR:-}" ]]; then
  POOL_DIR="${INPUT_DIR}"
elif [[ -n "${POOL_DIR:-}" ]]; then
  POOL_DIR="${POOL_DIR}"
elif [[ -d "/Volumes/H/运动户外_优质" ]]; then
  POOL_DIR="/Volumes/H/运动户外_优质"
elif [[ -d "${POOL_ROOT}/在产类目" ]]; then
  POOL_DIR="${POOL_ROOT}/在产类目"
else
  POOL_DIR="${POOL_ROOT}"
fi
if [[ -z "${OUT_ROOT:-}" ]]; then
  if [[ -d "/Volumes/H/种草图文资产库/动作/人物全身" || -d "/Volumes/H/种草图文资产库/场景/室内" ]]; then
    OUT_ROOT="/Volumes/H/清洗完_成品资产库"
  elif [[ -d "/Volumes/H/清洗完_成品资产库" ]]; then
    OUT_ROOT="/Volumes/H/清洗完_成品资产库"
  elif [[ -d "/Volumes/H/种草图文资产库_v73" ]]; then
    OUT_ROOT="/Volumes/H/种草图文资产库_v73"
  else
    OUT_ROOT="/Volumes/H/清洗完_成品资产库"
  fi
fi
if [[ -d "${OUT_ROOT}/动作/人物全身" || -d "${OUT_ROOT}/场景/室内" ]]; then
  echo "[ERR] 目标输出目录 ${OUT_ROOT} 包含旧版 v7.1/v7.2 分池子目录，严禁与 v7.3 极简四件套混装！请指定新 OUT_ROOT（如 /Volumes/H/清洗完_成品资产库）或先运行 reorganize-pack 迁移。" >&2
  exit 1
fi
STAGING_ROOT="${STAGING_ROOT:-/Volumes/H/运动户外_分片暂存}"
BATCH_SIZE_CATS="${BATCH_SIZE_CATS:-1}"
MAX_POSTS_PER_BATCH="${MAX_POSTS_PER_BATCH:-40}"
AUTO_ARCHIVE_CLEANED="${AUTO_ARCHIVE_CLEANED:-1}"
AUTO_SHUTDOWN_REMOTE="${AUTO_SHUTDOWN_REMOTE:-1}"
CLEAN_REMOTE_AFTER_PULL="${CLEAN_REMOTE_AFTER_PULL:-1}"
DRY_RUN_PLAN="${DRY_RUN_PLAN:-0}"
SCAN_PRESET="${SCAN_PRESET:-auto}"
UPLOAD_ALL_RAW="${UPLOAD_ALL_RAW:-0}"
if [[ "${SCAN_PRESET}" == "raw_all" || "${SCAN_PRESET}" == "full" ]]; then
  UPLOAD_ALL_RAW="1"
fi
UV_BIN="${UV_BIN:-$(command -v uv || echo "${HOME}/.local/bin/uv")}"

if [[ -z "${GPU_SSH_SPECS:-}" && -z "${GPU_HOSTS:-}" ]]; then
  echo "[ERR] 请提供 GPU_SSH_SPECS（如 \"root@host1:46333,root@host2:38122\"）或 GPU_HOSTS（如 \"autodl-h3,autodl-h4\"）" >&2
  exit 1
fi
if [[ ! -d "${POOL_DIR}" ]]; then
  echo "[ERR] 未找到待清洗素材目录: ${POOL_DIR}" >&2
  exit 1
fi

PLAN_JSON="$(python3 - "${POOL_DIR}" "${GPU_SSH_SPECS:-}" "${GPU_HOSTS:-}" "${TARGET_CATS_OVERRIDE:-}" "${STAGING_ROOT}" "${DRY_RUN_PLAN}" "${OUT_ROOT}" "${UPLOAD_ALL_RAW}" "${GPU_NODE_WEIGHTS:-}" <<'PLAN_PY'
import json, re, sys
from collections import Counter
from pathlib import Path

pool_dir = Path(sys.argv[1])
specs_raw = sys.argv[2].strip()
hosts_raw = sys.argv[3].strip()
cats_override = sys.argv[4].strip()
staging_root = Path(sys.argv[5])
dry_run_plan = str(sys.argv[6]).strip() == "1"
out_root = Path(sys.argv[7])
upload_all_raw = str(sys.argv[8]).strip() == "1"
weights_raw = sys.argv[9].strip()

parsed_weights: list[float] = []
if weights_raw:
    for tok in weights_raw.split(","):
        tok = tok.strip()
        if not tok:
            continue
        try:
            parsed_weights.append(max(0.05, float(tok)))
        except ValueError:
            parsed_weights.append(1.0)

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
ignored_dirs = {"_json", "__pycache__", "清洗完_原图", "清洗完", "已经清洗", "清洗完_成品资产库", "已完成", "已经完成", "已跑完"}
def _is_ignored_dir(name: str) -> bool:
    return name.startswith(".") or name in ignored_dirs or name.endswith(("_已完成", "_已清洗"))

target_set = {c.strip() for c in cats_override.split(",") if c.strip()} if cats_override else None
cat_counts: list[tuple[str, int]] = []
sub_names = {d.name for d in pool_dir.iterdir() if d.is_dir() and not _is_ignored_dir(d.name)}
is_three_track = bool(sub_names & {"场景", "动作", "静物"}) and (sub_names <= {"场景", "动作", "静物"})
cache_loaded = False

def _is_live_raw_file(fp: Path) -> bool:
    if not fp.is_file() or not fp.is_relative_to(pool_dir):
        return False
    return not any(_is_ignored_dir(tok) for tok in fp.relative_to(pool_dir).parts)

for c_p in (
    () if upload_all_raw else (
        out_root / ".distill_cache/v70_dedup_full_queue.json",
        out_root / ".distill_cache/v40_scanned_posts_curated_quota.json",
        out_root / ".distill_cache/v40_scanned_posts.json",
        pool_dir / ".distill_cache/v70_dedup_full_queue.json",
        pool_dir / ".distill_cache/v40_scanned_posts_curated_quota.json",
        pool_dir / ".distill_cache/v40_scanned_posts.json",
    )
):
    if c_p.is_file():
        seen_per_cat: dict[str, set[str]] = {}
        for post in json.loads(c_p.read_text(encoding="utf-8")):
            c3 = str(post.get("cate3") or post.get("cat_l3") or "").strip().replace("/", "_")
            if not c3:
                continue
            if target_set is not None and c3 not in target_set:
                continue
            s = seen_per_cat.setdefault(c3, set())
            for im in post.get("images") or []:
                pth = str(im.get("path") or "").strip()
                if pth and _is_live_raw_file(Path(pth)):
                    s.add(pth)
        for k, s in sorted(seen_per_cat.items()):
            if s:
                cat_counts.append((k, len(s)))
        if cat_counts:
            cache_loaded = True
            break

def _dir_rank(name: str) -> tuple[int, str]:
    m = re.match(r"^(\d+)_", str(name or "").strip())
    return (int(m.group(1)), str(name)) if m else (999999, str(name))


cat_min_rank: dict[str, tuple[int, str]] = {}
if not cache_loaded:
    mapped_counts: Counter[str] = Counter()
    mapped_tops: set[str] = set()
    clean_to_top_dirs: dict[str, list[Path]] = {}
    for d in sorted(pool_dir.iterdir()):
        if d.is_dir() and not _is_ignored_dir(d.name):
            clean_to_top_dirs.setdefault(re.sub(r"^\d+_", "", d.name).strip() or d.name, []).append(d)
    jdir = pool_dir / "_json"
    if jdir.is_dir():
        for jp in sorted(jdir.glob("*_parsed.json")):
            if jp.name.startswith("._"):
                continue
            try:
                jd = json.loads(jp.read_text(encoding="utf-8"))
                cdir = str(jd.get("category") or jp.stem.replace("_parsed", "")).strip()
                if not cdir or _is_ignored_dir(cdir):
                    continue
                exact_p = pool_dir / cdir
                matched_tops = [exact_p] if exact_p.is_dir() else clean_to_top_dirs.get(re.sub(r"^\d+_", "", cdir).strip(), [])
                if not matched_tops:
                    continue
                for top_p in matched_tops:
                    mapped_tops.add(top_p.name)
                    t_rank = _dir_rank(top_p.name)
                    for it in (jd.get("items") or []):
                        fid = str(it.get("folder_id") or "").strip()
                        sub_p = top_p / fid
                        if not fid or not sub_p.is_dir():
                            continue
                        c3 = str(it.get("cate3") or it.get("cate2") or re.sub(r"^\d+_", "", top_p.name)).strip()
                        if target_set is not None and c3 not in target_set:
                            continue
                        cnt = sum(1 for p in sub_p.rglob("*") if p.is_file() and not p.name.startswith("._") and p.suffix.lower() in img_exts)
                        if cnt > 0:
                            mapped_counts[c3] += cnt
                            if c3 not in cat_min_rank or t_rank < cat_min_rank[c3]:
                                cat_min_rank[c3] = t_rank
            except Exception:
                pass
    for k, cnt in sorted(mapped_counts.items()):
        cat_counts.append((k, int(cnt)))
    for d in sorted(pool_dir.iterdir()):
        if not d.is_dir() or _is_ignored_dir(d.name) or d.name in mapped_tops:
            continue
        clean_name = re.sub(r"^\d+_", "", d.name).strip() or d.name
        if target_set is not None and d.name not in target_set and clean_name not in target_set:
            continue
        cnt = sum(1 for p in d.rglob("*") if p.is_file() and not p.name.startswith("._") and p.suffix.lower() in img_exts)
        if cnt > 0:
            cat_counts.append((clean_name, cnt))
            d_rank = _dir_rank(d.name)
            if clean_name not in cat_min_rank or d_rank < cat_min_rank[clean_name]:
                cat_min_rank[clean_name] = d_rank

if not cat_counts:
    raise SystemExit(f"[ERR] {pool_dir} 下无待清洗类目图片")

# LPT 加权负载均衡（按 01_->09_ 外层目录层级优先，同层级按类目原图张数降序分配给归一化负载最低的 GPU 节点）
cat_img_map = dict(cat_counts)
cat_counts.sort(key=lambda x: (cat_min_rank.get(x[0], (999999, "")), -x[1], x[0]))
shards = [
    {
        "node": n,
        "cats": [],
        "images": 0,
        "weight": parsed_weights[idx] if idx < len(parsed_weights) else 1.0,
    }
    for idx, n in enumerate(nodes)
]
for cat_name, cnt in cat_counts:
    target_shard = min(shards, key=lambda s: (s["images"] / s["weight"], len(s["cats"]), s["node"]["idx"]))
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

total_imgs_sum = max(1, sum(c for _, c in cat_counts))
print(json.dumps({
    "total_categories": len(cat_counts),
    "total_images": sum(c for _, c in cat_counts),
    "ssh_config_file": str(ssh_cfg_path) if ((not dry_run_plan) and ssh_cfg_path.is_file()) else "",
    "shards": [
        {
            "idx": s["node"]["idx"],
            "alias": s["node"]["alias"],
            "images": s["images"],
            "weight": s["weight"],
            "share_pct": round(100.0 * s["images"] / total_imgs_sum, 1),
            "cat_count": len(s["cats"]),
            "categories": sorted(s["cats"], key=lambda c: (cat_min_rank.get(c, (999999, "")), -cat_img_map.get(c, 0), c)),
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
    print(f"  Shard #{s['idx']} [{s['alias']} | 权重={s.get('weight', 1.0)} | 占比={s.get('share_pct', 0.0)}%]: {s['cat_count']:3d} 类目 | {s['images']:5d} 张原图 | {preview}")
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
  mkdir -p "${s_out}/动作/人物" "${s_out}/动作/静物" "${s_out}/场景" "${s_out}/色卡" "${s_out}/规则" "${s_out}/.distill_cache"
  if [[ "${SCAN_PRESET}" != "raw_all" && "${SCAN_PRESET}" != "full" ]]; then
    for cfile in v70_dedup_full_queue.json v40_scanned_posts_curated_quota.json v40_scanned_posts.json; do
      if [[ -f "${OUT_ROOT}/.distill_cache/${cfile}" ]]; then
        cp -f "${OUT_ROOT}/.distill_cache/${cfile}" "${s_out}/.distill_cache/${cfile}"
      elif [[ -f "${POOL_DIR}/.distill_cache/${cfile}" ]]; then
        cp -f "${POOL_DIR}/.distill_cache/${cfile}" "${s_out}/.distill_cache/${cfile}"
      fi
    done
  fi
  local_port=$((16006 + (s_idx - 1) * 10))
  echo "=== 启动 Shard #${s_idx} (${s_alias}, 隧道 :${local_port}/:$((local_port + 1))) -> ${s_log} ==="
  (
    SSH_HOST="${s_alias}" \
    SSH_CONFIG_FILE="${SSH_CFG_FILE}" \
    LOCAL_TUNNEL_PORT="${local_port}" \
    POOL_ROOT="${POOL_ROOT}" \
    INPUT_DIR="${POOL_DIR}" \
    POOL_CORE="${POOL_DIR}" \
    OUT_ROOT="${s_out}" \
    TARGET_CATS_OVERRIDE="${s_cats}" \
    BATCH_SIZE_CATS="${BATCH_SIZE_CATS}" \
    MAX_POSTS_PER_BATCH="${MAX_POSTS_PER_BATCH}" \
    AUTO_ARCHIVE_CLEANED="${AUTO_ARCHIVE_CLEANED}" \
    AUTO_SHUTDOWN_REMOTE="${AUTO_SHUTDOWN_REMOTE}" \
    CLEAN_REMOTE_AFTER_PULL="${CLEAN_REMOTE_AFTER_PULL}" \
    SCAN_PRESET="${SCAN_PRESET}" \
    UPLOAD_ALL_RAW="${UPLOAD_ALL_RAW}" \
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
    echo "[SHARD_ERR] Shard #${s_idx} 异常退出（将自动抢救合并该分片已拉回图），日志: ${STAGING_ROOT}/logs/shard_${s_idx}.log" >&2
    FAILED_SHARDS+=("${s_idx}")
    if [[ -n "$(find "${s_out}/动作" "${s_out}/场景" -type f \( -name '*.jpg' -o -name '*.png' \) 2>/dev/null | head -n 1)" ]]; then
      python3 -B "${SKILL_SCRIPTS_DIR}/distiller_tool.py" sync-pack --out-dir "${s_out}" >/dev/null 2>&1 || true
      SUCCEEDED_SHARDS+=("${s_out}")
    fi
  fi
done

if [[ "${#SUCCEEDED_SHARDS[@]}" -eq 0 ]]; then
  echo "[ERR] 无可合并的分片产物。" >&2
  exit 1
fi

JOINED_SHARDS="$(IFS=,; echo "${SUCCEEDED_SHARDS[*]}")"
echo "=== [MERGE] 无损顺延合并 ${#SUCCEEDED_SHARDS[@]} 个分片至主资产库 ${OUT_ROOT}（本机渲染 PingFang SC 色卡） ==="
if python3 -c "import PIL, numpy" >/dev/null 2>&1; then
  python3 -B "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
    merge-packs --target-dir "${OUT_ROOT}" --shard-dirs "${JOINED_SHARDS}"
else
  "${UV_BIN}" run --with pillow --with numpy python3 -B \
    "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
    merge-packs --target-dir "${OUT_ROOT}" --shard-dirs "${JOINED_SHARDS}"
fi

if [[ "${AUTO_ARCHIVE_CLEANED}" == "1" ]]; then
  echo "[AUTO_ARCHIVE] 已随每个微批回传同步移入 ${POOL_DIR}/清洗完_原图/"
fi

if [[ "${#FAILED_SHARDS[@]}" -gt 0 ]]; then
  echo "[WARN] 部分分片因断连或欠费未完成（${FAILED_SHARDS[*]}），已抢救拉回并并入 ${OUT_ROOT}，充值续跑将自动跳过 清洗完_原图/！" >&2
  exit 2
fi
echo "[ALL_MULTIGPU_DONE] 全部 ${#SUCCEEDED_SHARDS[@]} 个分片已并发清洗、合并与终验 PASS -> ${OUT_ROOT}"
