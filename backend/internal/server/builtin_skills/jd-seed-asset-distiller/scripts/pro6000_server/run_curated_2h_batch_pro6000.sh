#!/usr/bin/env bash
set -euo pipefail

# 一键启动云端 GPU v8.0 「边生成边回传」微批流水线：
# 1) 同步最新服务端与清洗脚本并重启 :6006（<48GB 默认 Qwen-Image-2.1-Turbo 6步高画质 / >=48GB FLUX.2-klein-9B 多流）
# 2) 通过 4 路并发 ssh tar 流将待产精品池原图与存量资产包传至云端 /root/autodl-tmp
# 3) 云端按微批（默认 BATCH_SIZE_CATS=1 类目/批）连续执行 gen（默认 SKIP_CLOUD_ANALYZE=1 留本机 MLX VLM），每完成 1 批立即打不可变 snapshots/READY 标记
# 4) 本机后台回传队列与云端 GPU 计算并行重叠：发现 READY 立即增量拉回并归档；或通过 distiller_tool.py cloud-pull-close + local-finish 收口
# 5) 全部批次完工且终验 PASS 后，支持 AUTO_SHUTDOWN_REMOTE=1 自动关停云端实例
#
# 用法：
#   bash run_curated_2h_batch_pro6000.sh [可选新SSH端口号]
# 可选环境变量：
#   BATCH_SIZE_CATS=1        # 每批处理几个类目（默认 1，生成完一批立刻回传一批）
#   TARGET_CATS_OVERRIDE=""  # 手动指定逗号分隔类目；留空则自动发现待洗类目
#   AUTO_ARCHIVE_CLEANED=0   # 设为 1 时，每批本机验收 PASS 后自动归档已清洗类目
#   AUTO_SHUTDOWN_REMOTE=0   # 设为 1 时，全部验收 PASS 后自动关闭云端实例
#   DETACH_REMOTE=0          # 设为 1 时，云端启动后立即退出，后续用 distiller_tool.py cloud-pull-close 拉回收口

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"
SKILL_SCRIPTS_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
POOL_ROOT="${POOL_ROOT:-/Volumes/H/运动户外_精品池}"
if [[ -n "${INPUT_DIR:-}" ]]; then
  POOL_CORE="${INPUT_DIR}"
elif [[ -n "${POOL_CORE:-}" ]]; then
  POOL_CORE="${POOL_CORE}"
elif [[ -d "/Volumes/H/运动户外_优质" ]]; then
  POOL_CORE="/Volumes/H/运动户外_优质"
elif [[ -d "${POOL_ROOT}/在产类目" ]]; then
  POOL_CORE="${POOL_ROOT}/在产类目"
else
  POOL_CORE="${POOL_ROOT}"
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
if [[ -d "${OUT_ROOT}/动作/人物全身" || -d "${OUT_ROOT}/场景/人物空间" || -d "${OUT_ROOT}/场景/室内" ]]; then
  echo "[ERR] 目标输出目录 ${OUT_ROOT} 为分层主库目录，严禁直接作为极简分片输出目录！请指定独立分片目录（如 /Volumes/H/清洗完_成品资产库），完成后用 local-finish / merge-packs 合入主库。" >&2
  exit 1
fi
NEW_PORT="${1:-}"
SSH_HOST="${SSH_HOST:-autodl-h3}"
LOCAL_TUNNEL_PORT="${LOCAL_TUNNEL_PORT:-6006}"
SSH_CONFIG_FILE="${SSH_CONFIG_FILE:-}"
BATCH_SIZE_CATS="${BATCH_SIZE_CATS:-1}"
MAX_POSTS_PER_BATCH="${MAX_POSTS_PER_BATCH:-160}"
LIVE_SYNC_INTERVAL_SEC="${LIVE_SYNC_INTERVAL_SEC:-20}"
AUTO_ARCHIVE_CLEANED="${AUTO_ARCHIVE_CLEANED:-1}"
AUTO_SHUTDOWN_REMOTE="${AUTO_SHUTDOWN_REMOTE:-0}"
DETACH_REMOTE="${DETACH_REMOTE:-0}"
SKIP_PUSH="${SKIP_PUSH:-0}"
PULL_ONLY="${PULL_ONLY:-0}"
CLEAN_REMOTE_AFTER_PULL="${CLEAN_REMOTE_AFTER_PULL:-1}"
SHRINK_UPLOAD_MAX_SIDE="${SHRINK_UPLOAD_MAX_SIDE:-1600}"
PUSH_STREAMS="${PUSH_STREAMS:-6}"
PULL_STREAMS="${PULL_STREAMS:-1}"
USE_TOS_RELAY="${USE_TOS_RELAY:-1}"
DISTILL_APPEND_ONLY="${DISTILL_APPEND_ONLY:-1}"
SCAN_PRESET="${SCAN_PRESET:-auto}"
SKIP_CLOUD_ANALYZE="${SKIP_CLOUD_ANALYZE:-1}"   # 默认 1：云端仅跑 --step gen --defer-vlm，跳过云端 --step analyze（交本机 Mac 离线接管）；设为 0 可恢复云端打标
if [[ "${SCAN_PRESET}" == "dedup_poses" ]]; then
  SKIP_CLOUD_POSES="${SKIP_CLOUD_POSES:-0}"   # dedup_poses 模式下默认同时跑去重动作 + 全量场景
else
  SKIP_CLOUD_POSES="${SKIP_CLOUD_POSES:-1}"   # 默认 1：云端跳过动作生成，100% 算力专攻场景空镜（--step scenes）；设为 0 可恢复云端动作生成
fi
UPLOAD_ALL_RAW="${UPLOAD_ALL_RAW:-0}"
if [[ "${SCAN_PRESET}" == "raw_all" || "${SCAN_PRESET}" == "full" ]]; then
  UPLOAD_ALL_RAW="1"
fi
SSH_CTL_PATH="/tmp/agy_ssh_ctl_${USER:-u}_%C"

SSH_EXTRA_OPTS=(-o BatchMode=yes -o ServerAliveInterval=20 -o ServerAliveCountMax=10 -o ControlMaster=auto -o "ControlPath=${SSH_CTL_PATH}" -o ControlPersist=600 -o ExitOnForwardFailure=no -R 127.0.0.1:18765:127.0.0.1:18765 -c aes128-gcm@openssh.com)
SCP_EXTRA_OPTS=(-o ConnectTimeout=20)
RSYNC_SSH="ssh -o BatchMode=yes -o ServerAliveInterval=20 -o ServerAliveCountMax=10 -c aes128-gcm@openssh.com"
if [[ -n "${SSH_CONFIG_FILE}" && -f "${SSH_CONFIG_FILE}" ]]; then
  SSH_EXTRA_OPTS+=(-F "${SSH_CONFIG_FILE}")
  SCP_EXTRA_OPTS+=(-F "${SSH_CONFIG_FILE}")
  RSYNC_SSH="${RSYNC_SSH} -F ${SSH_CONFIG_FILE}"
fi

cleanup_ssh_ctl() {
  local exit_args=(-O exit -o "ControlPath=${SSH_CTL_PATH}")
  if [[ -n "${SSH_CONFIG_FILE}" && -f "${SSH_CONFIG_FILE}" ]]; then
    exit_args+=(-F "${SSH_CONFIG_FILE}")
  fi
  ssh "${exit_args[@]}" "${SSH_HOST}" 2>/dev/null || true
}
trap cleanup_ssh_ctl EXIT

if [[ ! -d "${POOL_CORE}" ]]; then
  echo "[ERR] 未找到待清洗精品池目录: ${POOL_CORE}" >&2
  exit 1
fi
mkdir -p "${OUT_ROOT}/动作/人物" "${OUT_ROOT}/动作/静物" "${OUT_ROOT}/场景" "${OUT_ROOT}/色卡" "${OUT_ROOT}/规则"

if [[ -n "${TARGET_CATS_OVERRIDE:-}" ]]; then
  TARGET_CATS="${TARGET_CATS_OVERRIDE}"
else
  TARGET_CATS="$(python3 - "${POOL_CORE}" "${POOL_ROOT}" "${OUT_ROOT}" "${UPLOAD_ALL_RAW}" <<'PY'
import json, re, sys
from pathlib import Path

root = Path(sys.argv[1])
pool_root = Path(sys.argv[2])
out_root = Path(sys.argv[3])
upload_all_raw = str(sys.argv[4]).strip() == "1"

IGNORED_NAMES = {"_json", "__pycache__", "清洗完_原图", "清洗完", "已经清洗", "清洗完_成品资产库", "已完成", "已经完成", "已跑完"}
sub_names = {d.name for d in root.iterdir() if d.is_dir() and not d.name.startswith(".") and d.name not in IGNORED_NAMES and not d.name.endswith(("_已完成", "_已清洗"))}
is_three_track = bool(sub_names & {"场景", "动作", "静物"}) and (sub_names <= {"场景", "动作", "静物"})
cats_set: set[str] = set()

def _is_active_unarchived(p: Path) -> bool:
    if not p.is_file() or not p.is_relative_to(root):
        return False
    rel_parts = p.relative_to(root).parts
    return not any(tok in IGNORED_NAMES or tok.startswith(".") or tok.endswith(("_已完成", "_已清洗")) for tok in rel_parts)

if (not upload_all_raw) or is_three_track:
    for c_p in (
        out_root / ".distill_cache/v70_dedup_full_queue.json",
        out_root / ".distill_cache/v40_scanned_posts_curated_quota.json",
        out_root / ".distill_cache/v40_scanned_posts.json",
        root / ".distill_cache/v70_dedup_full_queue.json",
        root / ".distill_cache/v40_scanned_posts_curated_quota.json",
        root / ".distill_cache/v40_scanned_posts.json",
        pool_root / ".distill_cache/v70_dedup_full_queue.json",
        pool_root / ".distill_cache/v40_scanned_posts_curated_quota.json",
    ):
        if not c_p.is_file():
            continue
        try:
            for post in json.loads(c_p.read_text(encoding="utf-8")):
                if not isinstance(post, dict):
                    continue
                imgs = post.get("images") or []
                has_live_img = False
                for im in imgs:
                    orig_p = Path(str(im.get("path") or ""))
                    if _is_active_unarchived(orig_p) or any(_is_active_unarchived(root.joinpath(*orig_p.parts[-k:])) for k in range(min(4, len(orig_p.parts)), 0, -1)):
                        has_live_img = True
                        break
                if not has_live_img:
                    continue
                c3 = str(post.get("cate3") or post.get("cat_l3") or "").strip().replace("/", "_")
                if c3:
                    cats_set.add(c3)
            if cats_set:
                break
        except Exception:
            cats_set.clear()

if not cats_set and not is_three_track:
    mapped_top_dirs: set[str] = set()
    clean_to_top_dirs: dict[str, list[str]] = {}
    for d in sorted(root.iterdir()):
        if d.is_dir() and not d.name.startswith(".") and d.name not in IGNORED_NAMES and not d.name.endswith(("_已完成", "_已清洗")):
            clean_to_top_dirs.setdefault(re.sub(r"^\d+_", "", d.name).strip() or d.name, []).append(d.name)
    jdir = root / "_json"
    if jdir.is_dir():
        for jp in sorted(jdir.glob("*_parsed.json")):
            if jp.name.startswith("._"):
                continue
            try:
                data = json.loads(jp.read_text(encoding="utf-8"))
                cdir = str(data.get("category") or jp.stem.replace("_parsed", "")).strip()
                if not cdir or cdir in IGNORED_NAMES:
                    continue
                actual_cdirs = [cdir] if (root / cdir).is_dir() else clean_to_top_dirs.get(re.sub(r"^\d+_", "", cdir).strip(), [])
                if not actual_cdirs:
                    continue
                for ac in actual_cdirs:
                    mapped_top_dirs.add(ac)
                    for it in (data.get("items") or []):
                        fid = str(it.get("folder_id") or "").strip()
                        if not fid or not (root / ac / fid).is_dir():
                            continue
                        c3 = str(it.get("cate3") or it.get("cate2") or "").strip()
                        if c3:
                            cats_set.add(c3)
            except Exception:
                pass
    for d in sorted(root.iterdir()):
        if not d.is_dir() or d.name.startswith(".") or d.name in IGNORED_NAMES or d.name.endswith(("_已完成", "_已清洗")):
            continue
        if d.name in mapped_top_dirs:
            continue
        cats_set.add(re.sub(r"^\d+_", "", d.name).strip() or d.name)

print(",".join(sorted(cats_set)))
PY
)"
fi

if [[ -z "${TARGET_CATS}" ]]; then
  echo "[INFO] 无待清洗类目，退出。"
  exit 0
fi
echo "[INFO] [${SSH_HOST}] 待清洗目标类目 (${BATCH_SIZE_CATS} 类目/批 · 边生成边回传): ${TARGET_CATS}"

if [[ "${SKIP_PUSH}" != "1" && "${PULL_ONLY}" != "1" ]]; then
echo "=== [1/5] 部署 PRO 6000 服务端并打通 SSH 隧道 (${SSH_HOST}) ==="
if [[ -n "${NEW_PORT}" ]]; then
  SSH_HOST="${SSH_HOST}" LOCAL_PORT="${LOCAL_TUNNEL_PORT}" SSH_CONFIG_FILE="${SSH_CONFIG_FILE}" bash "${SCRIPT_DIR}/deploy_and_tunnel_pro6000.sh" "${NEW_PORT}"
else
  SSH_HOST="${SSH_HOST}" LOCAL_PORT="${LOCAL_TUNNEL_PORT}" SSH_CONFIG_FILE="${SSH_CONFIG_FILE}" bash "${SCRIPT_DIR}/deploy_and_tunnel_pro6000.sh"
fi

echo "=== [2/5] 上传客户端脚本/resources 与目标类目原图 + 轻量规则 JSON 至云端 /root/autodl-tmp ==="
ssh "${SSH_EXTRA_OPTS[@]}" "${SSH_HOST}" "rm -rf /root/autodl-tmp/curated_batch/out /root/autodl-tmp/curated_batch/out_old_bak /root/autodl-tmp/curated_batch/ready_batches /root/autodl-tmp/curated_batch/input && mkdir -p /root/autodl-tmp/fast_distill/scripts/distiller_core /root/autodl-tmp/fast_distill/resources /root/autodl-tmp/logs /root/autodl-tmp/curated_batch/input /root/autodl-tmp/curated_batch/out/.distill_cache /root/autodl-tmp/curated_batch/out/动作 /root/autodl-tmp/curated_batch/out/场景 /root/autodl-tmp/curated_batch/out/色卡 /root/autodl-tmp/curated_batch/out/规则 /root/autodl-tmp/curated_batch/pool_cache /root/autodl-tmp/curated_batch/ready_batches"

scp "${SCP_EXTRA_OPTS[@]}" \
  "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
  "${SKILL_SCRIPTS_DIR}/dynamic_distiller.py" \
  "${SKILL_SCRIPTS_DIR}/v4_common.py" \
  "${SKILL_SCRIPTS_DIR}/gateway_client.py" \
  "${SKILL_SCRIPTS_DIR}/async_task_logger.py" \
  "${SKILL_SCRIPTS_DIR}/corpus_prescreener.py" \
  "${SKILL_SCRIPTS_DIR}/tos_fast_relay.py" \
  "${SSH_HOST}:/root/autodl-tmp/fast_distill/scripts/"

if [[ -d "${SKILL_SCRIPTS_DIR}/distiller_core" ]]; then
  scp "${SCP_EXTRA_OPTS[@]}" "${SKILL_SCRIPTS_DIR}/distiller_core/"*.py "${SSH_HOST}:/root/autodl-tmp/fast_distill/scripts/distiller_core/"
fi

if [[ -d "${SKILL_DIR}/resources" ]]; then
  if ssh "${SSH_EXTRA_OPTS[@]}" "${SSH_HOST}" "command -v rsync >/dev/null 2>&1"; then
    rsync -az -e "${RSYNC_SSH}" "${SKILL_DIR}/resources/" "${SSH_HOST}:/root/autodl-tmp/fast_distill/resources/"
  else
    tar -cf - -C "${SKILL_DIR}/resources" . | ssh "${SSH_EXTRA_OPTS[@]}" "${SSH_HOST}" "mkdir -p /root/autodl-tmp/fast_distill/resources && tar -xf - -C /root/autodl-tmp/fast_distill/resources"
  fi
fi

python3 - "${POOL_CORE}" "${POOL_ROOT}" "${OUT_ROOT}" "${TARGET_CATS}" "${SSH_HOST}" "${SSH_CONFIG_FILE}" "${SHRINK_UPLOAD_MAX_SIDE}" "${PUSH_STREAMS}" "${UPLOAD_ALL_RAW}" <<'PY'
import io, json, os, re, subprocess, sys, tarfile, time
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

pool_core = Path(sys.argv[1])
pool_root = Path(sys.argv[2])
out_root = Path(sys.argv[3])
target_cats = {c.strip() for c in sys.argv[4].split(",") if c.strip()}
ssh_host = sys.argv[5]
ssh_cfg = sys.argv[6]
shrink_max_side = int(sys.argv[7] or 0)
push_streams = max(1, min(12, int(sys.argv[8] or 6)))
upload_all_raw = str(sys.argv[9]).strip() == "1"

try:
    from PIL import Image, ImageOps
except Exception:
    Image = None  # type: ignore

def _ssh_cmd(remote_cmd: str) -> list[str]:
    cmd = [
        "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=4",
        "-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "Compression=no", "-c", "aes128-gcm@openssh.com",
    ]
    if ssh_cfg and Path(ssh_cfg).is_file():
        cmd += ["-F", ssh_cfg]
    cmd += [ssh_host, remote_cmd]
    return cmd

def push_tar_from_list(label: str, local_root: Path, rel_items: list[str], remote_dir: str, allow_shrink: bool = False) -> str:
    t_all = time.time()
    total_sent = 0
    chunk_size = 400
    for c_start in range(0, len(rel_items), chunk_size):
        chunk = rel_items[c_start : c_start + chunk_size]
        last_err: Exception = RuntimeError(f"{label} empty chunk")
        chunk_ok = False
        for attempt in range(3):
            p_ssh = subprocess.Popen(
                _ssh_cmd(f"mkdir -p '{remote_dir}' && tar -xf - -C '{remote_dir}'"),
                stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
            )
            assert p_ssh.stdin is not None
            sent = 0
            try:
                with tarfile.open(fileobj=p_ssh.stdin, mode="w|") as tf:
                    for rel in chunk:
                        fp = local_root / rel
                        if not fp.is_file():
                            continue
                        if allow_shrink and shrink_max_side > 0 and Image is not None and fp.suffix.lower() in (".jpg", ".jpeg", ".png", ".webp") and fp.stat().st_size > 650_000:
                            try:
                                raw = fp.read_bytes()
                                with Image.open(io.BytesIO(raw)) as im:
                                    im = ImageOps.exif_transpose(im).convert("RGB")
                                    if max(im.size) > shrink_max_side:
                                        im.thumbnail((shrink_max_side, shrink_max_side), Image.Resampling.LANCZOS)
                                    buf = io.BytesIO()
                                    im.save(buf, format="JPEG", quality=93, subsampling=0)
                                    data = buf.getvalue()
                                    if len(data) < len(raw):
                                        ti = tarfile.TarInfo(name=rel)
                                        ti.size = len(data)
                                        ti.mtime = int(fp.stat().st_mtime)
                                        tf.addfile(ti, io.BytesIO(data))
                                        sent += 1
                                        continue
                            except Exception:
                                pass
                        tf.add(fp, arcname=rel, recursive=False)
                        sent += 1
                p_ssh.stdin.close()
                p_ssh.wait(timeout=600)
                err_s = p_ssh.stderr.read() if p_ssh.stderr else b""
                if p_ssh.returncode == 0:
                    total_sent += sent
                    chunk_ok = True
                    break
                last_err = RuntimeError(f"{label} chunk {c_start} failed: ssh={p_ssh.returncode} ({err_s.decode()})")
            except Exception as exc:
                try:
                    p_ssh.kill()
                except Exception:
                    pass
                last_err = exc
            time.sleep(3)
        if not chunk_ok:
            raise last_err
    return f"  [PUSH_OK] {label} ({total_sent} files) in {time.time()-t_all:.1f}s"

tasks: list[tuple[str, Path, list[str], str, bool]] = []
in_files: list[str] = []
curated_cache_cand = next(
    (
        cp for cp in (
            out_root / ".distill_cache" / "v70_dedup_full_queue.json",
            out_root / ".distill_cache" / "v40_scanned_posts_curated_quota.json",
            pool_core / ".distill_cache" / "v70_dedup_full_queue.json",
            pool_core / ".distill_cache" / "v40_scanned_posts_curated_quota.json",
            pool_root / ".distill_cache" / "v70_dedup_full_queue.json",
            pool_root / ".distill_cache" / "v40_scanned_posts_curated_quota.json",
        )
        if cp.is_file()
    ),
    None,
)
if (not upload_all_raw) and curated_cache_cand is not None:
    try:
        norm_targets = {c.replace("/", "_").strip() for c in target_cats} | target_cats
        cached_posts = json.loads(curated_cache_cand.read_text(encoding="utf-8"))
        seen_rels: set[str] = set()
        for post in cached_posts if isinstance(cached_posts, list) else []:
            c3 = str(post.get("cate3") or post.get("cat_l3") or "").strip()
            c_fs = c3.replace("/", "_")
            if target_cats and (c3 not in norm_targets and c_fs not in norm_targets):
                continue
            for im in post.get("images") or []:
                orig_p = Path(str(im.get("path") or ""))
                hit = None
                tail_cands = [
                    pool_core.joinpath(*orig_p.parts[-k:])
                    for k in range(min(6, len(orig_p.parts)), 0, -1)
                    if orig_p.parts[-k:]
                ]
                for cand_p in (
                    orig_p,
                    *tail_cands,
                    pool_core / c_fs / orig_p.name,
                    pool_core / orig_p.parent.name / orig_p.name,
                ):
                    if cand_p.is_file() and cand_p.is_relative_to(pool_core):
                        rel_parts_chk = cand_p.relative_to(pool_core).parts
                        if any(tok in ("清洗完_原图", "清洗完", "已经清洗", "清洗完_成品资产库", "已完成", "已经完成", "已跑完") or tok.startswith(".") or tok.endswith(("_已完成", "_已清洗")) for tok in rel_parts_chk):
                            continue
                        hit = cand_p
                        break
                if hit is not None:
                    rel = hit.relative_to(pool_core).as_posix()
                    if rel not in seen_rels:
                        seen_rels.add(rel)
                        in_files.append(rel)
        if in_files:
            print(f"[INFO] 命中精选配额缓存 {curated_cache_cand.name} -> 精准挑选 {len(in_files)} 张原图上传", flush=True)
    except Exception as exc:
        print(f"[WARN] 读取精选缓存失败，回退目录全扫: {exc}", flush=True)
        in_files = []

if (pool_core / "_json").is_dir():
    json_rels = [p.relative_to(pool_core).as_posix() for p in sorted((pool_core / "_json").glob("*_parsed.json")) if p.is_file() and not p.name.startswith("._")]
    if json_rels:
        tasks.append(("meta_json", pool_core, json_rels, "/root/autodl-tmp/curated_batch/input", False))

if not in_files:
    parsed_dir_map = {}
    clean_to_pool_dirs = {}
    for _td in sorted(pool_core.iterdir()):
        if _td.is_dir() and not _td.name.startswith(".") and _td.name not in ("_json", "__pycache__", "清洗完_原图", "清洗完", "已经清洗", "清洗完_成品资产库", "已完成", "已经完成", "已跑完") and not _td.name.endswith(("_已完成", "_已清洗")):
            clean_to_pool_dirs.setdefault(re.sub(r"^\d+_", "", _td.name).strip() or _td.name, []).append(_td.name)
    if (pool_core / "_json").is_dir():
        for jp in sorted((pool_core / "_json").glob("*_parsed.json")):
            if jp.name.startswith("._"):
                continue
            try:
                jd = json.loads(jp.read_text(encoding="utf-8"))
                cdir = str(jd.get("category") or jp.stem.replace("_parsed", "")).strip()
                actual_cdirs = [cdir] if (pool_core / cdir).is_dir() else clean_to_pool_dirs.get(re.sub(r"^\d+_", "", cdir).strip(), [cdir])
                for it in (jd.get("items") or []):
                    fid = str(it.get("folder_id") or "").strip()
                    c3 = str(it.get("cate3") or it.get("cate2") or "").strip()
                    if fid and c3:
                        for ac in actual_cdirs:
                            parsed_dir_map[f"{ac}/{fid}"] = c3
            except Exception:
                pass
    norm_targets_all = {c.replace("/", "_").strip() for c in target_cats} | target_cats
    for d in sorted(pool_core.iterdir()):
        if not d.is_dir() or d.name.startswith(".") or d.name in ("_json", "__pycache__", "清洗完_原图", "清洗完", "已经清洗", "清洗完_成品资产库", "已完成", "已经完成", "已跑完") or d.name.endswith(("_已完成", "_已清洗")):
            continue
        if target_cats and not parsed_dir_map and d.name not in norm_targets_all and d.name.lstrip("0123456789_") not in norm_targets_all:
            continue
        for p in sorted(d.rglob("*")):
            if p.is_file() and not p.name.startswith("._") and p.name != ".DS_Store":
                rel_p = p.relative_to(pool_core).as_posix()
                if target_cats and parsed_dir_map:
                    parts = rel_p.split("/")
                    hit_c3 = parsed_dir_map.get(f"{parts[0]}/{parts[1]}") if len(parts) >= 2 else None
                    if hit_c3 and hit_c3 not in norm_targets_all and hit_c3.replace("/", "_") not in norm_targets_all:
                        continue
                in_files.append(rel_p)
if in_files:
    buckets: list[list[str]] = [[] for _ in range(push_streams)]
    for idx, rel in enumerate(in_files):
        buckets[idx % push_streams].append(rel)
    for b_idx, bl in enumerate(buckets):
        if bl:
            tasks.append((f"input_{b_idx+1}", pool_core, bl, "/root/autodl-tmp/curated_batch/input", True))

is_zh = (out_root / "动作").is_dir() or (out_root / "规则" / "资产清单.json").is_file() or (out_root / "资产清单.json").is_file()
if is_zh:
    # 增量追加只需上传轻量 规则/*.json（~1.7MB），彻底跳过数百 MB 存量图片
    pack_base = out_root
    remote_pack_base = "/root/autodl-tmp/curated_batch/out"
    sub_candidates = [
        p.relative_to(pack_base).as_posix()
        for top in ("规则", "资产清单.json")
        for p in ([pack_base / top] if (pack_base / top).is_file() else (sorted((pack_base / top).rglob("*")) if (pack_base / top).is_dir() else []))
        if p.is_file() and not p.name.startswith("._") and p.name != ".DS_Store"
    ]
else:
    pack_base = out_root / "03_system_assets_pack"
    remote_pack_base = "/root/autodl-tmp/curated_batch/out/03_system_assets_pack"
    sub_candidates = [
        p.relative_to(pack_base).as_posix()
        for p in sorted(pack_base.rglob("*"))
        if p.is_file() and not p.name.startswith("._") and p.name != ".DS_Store"
    ]

if sub_candidates:
    tasks.append(("rules_only", pack_base, sub_candidates, remote_pack_base, False))

if tasks:
    with ThreadPoolExecutor(max_workers=min(push_streams, len(tasks))) as ex:
        for fut in as_completed([ex.submit(push_tar_from_list, lbl, lr, rels, rdir, sh) for lbl, lr, rels, rdir, sh in tasks]):
            print(fut.result(), flush=True)
PY

if [[ "${SCAN_PRESET}" != "raw_all" && "${SCAN_PRESET}" != "full" ]]; then
  for cfile in v70_dedup_full_queue.json v40_scanned_posts_curated_quota.json; do
    if [[ -f "${OUT_ROOT}/.distill_cache/${cfile}" ]]; then
      rsync -az -e "${RSYNC_SSH}" "${OUT_ROOT}/.distill_cache/${cfile}" "${SSH_HOST}:/root/autodl-tmp/curated_batch/pool_cache/"
    elif [[ -f "${POOL_ROOT}/.distill_cache/${cfile}" ]]; then
      rsync -az -e "${RSYNC_SSH}" "${POOL_ROOT}/.distill_cache/${cfile}" "${SSH_HOST}:/root/autodl-tmp/curated_batch/pool_cache/"
    elif [[ -f "${POOL_CORE}/.distill_cache/${cfile}" ]]; then
      rsync -az -e "${RSYNC_SSH}" "${POOL_CORE}/.distill_cache/${cfile}" "${SSH_HOST}:/root/autodl-tmp/curated_batch/pool_cache/"
    fi
  done
fi
else
  echo "=== [SKIP_PUSH=1] 跳过部署与文件上传，直接启动云端批跑与边生成边回传 ==="
fi

if [[ "${PULL_ONLY}" != "1" ]]; then
echo "=== [3/5] 云端按批连续极速生成（双实例并发 + 每 40 帖即冻结快照回传，防欠费零丢图） ==="
ssh "${SSH_EXTRA_OPTS[@]}" "${SSH_HOST}" "TARGET_CATS='${TARGET_CATS}' BATCH_SIZE_CATS='${BATCH_SIZE_CATS}' MAX_POSTS_PER_BATCH='${MAX_POSTS_PER_BATCH}' CLEAN_REMOTE_AFTER_PULL='${CLEAN_REMOTE_AFTER_PULL}' DISTILL_APPEND_ONLY='${DISTILL_APPEND_ONLY}' SCAN_PRESET='${SCAN_PRESET}' SKIP_CLOUD_ANALYZE='${SKIP_CLOUD_ANALYZE}' SKIP_CLOUD_POSES='${SKIP_CLOUD_POSES}' bash -s" <<'UPLOAD_SCRIPT_EOF'
set -euo pipefail
mkdir -p /root/autodl-tmp/curated_batch/ready_batches /root/autodl-tmp/logs
rm -rf /root/autodl-tmp/curated_batch/ready_batches/*
rm -f /root/autodl-tmp/logs/curated_batch.exitcode

cat > /root/autodl-tmp/curated_batch/run_remote_steps.sh <<REMOTE_BODY_EOF
#!/usr/bin/env bash
set -euo pipefail
export PATH="/root/miniconda3/bin:\$PATH"
OUT="/root/autodl-tmp/curated_batch/out"
IN="/root/autodl-tmp/curated_batch/input"
READY_ROOT="/root/autodl-tmp/curated_batch/ready_batches"
TARGET_CATS="${TARGET_CATS}"
BATCH_SIZE_CATS="${BATCH_SIZE_CATS}"
MAX_POSTS_PER_BATCH="${MAX_POSTS_PER_BATCH}"
CLEAN_REMOTE_AFTER_PULL="${CLEAN_REMOTE_AFTER_PULL}"
SCAN_PRESET_VAL="${SCAN_PRESET}"
export DISTILL_APPEND_ONLY="${DISTILL_APPEND_ONLY}"
export SKIP_CLOUD_ANALYZE="${SKIP_CLOUD_ANALYZE:-1}"
export SKIP_CLOUD_POSES="${SKIP_CLOUD_POSES:-1}"
EXIT_FILE="/root/autodl-tmp/logs/curated_batch.exitcode"

trap 'rc=\$?; echo "\${rc}" > "\${EXIT_FILE}"' EXIT

mkdir -p "\${IN}/.distill_cache" "\${READY_ROOT}" /root/autodl-tmp/logs
if [[ "\${SCAN_PRESET_VAL}" != "raw_all" && "\${SCAN_PRESET_VAL}" != "full" ]]; then
  for cf in v70_dedup_full_queue.json v40_scanned_posts_curated_quota.json; do
    if [[ -f "/root/autodl-tmp/curated_batch/pool_cache/\${cf}" ]]; then
      cp -f "/root/autodl-tmp/curated_batch/pool_cache/\${cf}" "\${IN}/.distill_cache/"
    fi
  done
fi

if [[ ! -d "\${OUT}/动作" && ! -d "\${OUT}/规则" && -d "\${OUT}/03_system_assets_pack" ]]; then
  ln -sfn 03_system_assets_pack "\${OUT}/system_assets_pack"
  PACK_ROOT="\${OUT}/03_system_assets_pack"
else
  PACK_ROOT="\${OUT}"
fi

python3 - "\${IN}" "\${OUT}" "\${PACK_ROOT}" "\${READY_ROOT}" "\${TARGET_CATS}" "\${BATCH_SIZE_CATS}" "\${CLEAN_REMOTE_AFTER_PULL}" "\${MAX_POSTS_PER_BATCH}" "\${SCAN_PRESET_VAL}" <<'BATCH_PY'
import json, os, shutil, subprocess, sys, time
from pathlib import Path

in_dir = Path(sys.argv[1])
out_dir = Path(sys.argv[2])
pack_root = Path(sys.argv[3])
ready_root = Path(sys.argv[4])
cats = [c.strip() for c in sys.argv[5].split(",") if c.strip()]
batch_sz = max(1, int(sys.argv[6] or 1))
clean_remote = str(sys.argv[7]).strip() == "1"
max_posts_per_batch = max(1, int(sys.argv[8] or 40))
scan_preset_cfg = (sys.argv[9] if len(sys.argv) > 9 else "auto").strip().lower() or "auto"

env = dict(os.environ)
env["FAST_VISION_LOCAL_LOOPBACK"] = "1"
tool = "/root/autodl-tmp/fast_distill/scripts/distiller_tool.py"

curated_cache = in_dir / ".distill_cache" / "v40_scanned_posts_curated_quota.json"
dedup_cache = in_dir / ".distill_cache" / "v70_dedup_full_queue.json"
if scan_preset_cfg in ("raw_all", "full", "curated", "core", "dedup_poses"):
    scan_preset_arg = scan_preset_cfg
else:
    scan_preset_arg = "curated" if curated_cache.is_file() else "auto"

if scan_preset_arg == "raw_all":
    src_cache_file = out_dir / ".distill_cache" / "v40_scanned_posts_raw_all.json"
elif scan_preset_arg == "dedup_poses":
    src_cache_file = dedup_cache if dedup_cache.is_file() else (curated_cache if curated_cache.is_file() else out_dir / ".distill_cache" / "v70_dedup_full_queue.json")
elif scan_preset_arg == "curated" and curated_cache.is_file():
    src_cache_file = curated_cache
else:
    src_cache_file = out_dir / ".distill_cache" / "v40_scanned_posts.json"

if not src_cache_file.is_file():
    subprocess.run(
        [sys.executable, tool, "distill-dynamic", "--input-dir", str(in_dir), "--out-dir", str(out_dir), "--categories", ",".join(cats), "--scan-preset", scan_preset_arg, "--step", "scan"],
        env=env, check=True,
    )
    if not src_cache_file.is_file():
        cand_caches = sorted((out_dir / ".distill_cache").glob("v40_scanned_posts*.json"), key=lambda p: p.stat().st_mtime, reverse=True)
        if cand_caches:
            src_cache_file = cand_caches[0]
norm_cats_set = {c.strip() for c in cats if c.strip()} | {c.strip().replace("/", "_") for c in cats if c.strip()}
all_posts: list[dict] = []
if src_cache_file.is_file():
    try:
        for p_obj in json.loads(src_cache_file.read_text(encoding="utf-8")):
            if not isinstance(p_obj, dict):
                continue
            c3 = str(p_obj.get("cate3") or p_obj.get("cat_l3") or "").strip()
            if norm_cats_set and c3 not in norm_cats_set and c3.replace("/", "_") not in norm_cats_set:
                continue
            # 只保留在远端 in_dir 真正存在活跃图片的帖子
            live_rels = []
            for im in (p_obj.get("images") or []):
                op = Path(str(im.get("path") or ""))
                for k in range(min(5, len(op.parts)), 0, -1):
                    cand = in_dir.joinpath(*op.parts[-k:])
                    if cand.is_file():
                        live_rels.append(cand.relative_to(in_dir).parent.as_posix())
                        break
            if not live_rels:
                continue
            p_copy = dict(p_obj)
            p_copy["_live_rel_dir"] = live_rels[0]
            all_posts.append(p_copy)
    except Exception:
        all_posts = []

micro_batches: list[dict] = []
if all_posts:
    by_cat: dict[str, list[dict]] = {}
    for p_obj in all_posts:
        c3 = str(p_obj.get("cate3") or p_obj.get("cat_l3") or "未分类").strip()
        by_cat.setdefault(c3, []).append(p_obj)
    for c3 in cats:
        plist = by_cat.pop(c3, None)
        if not plist:
            continue
        for i in range(0, len(plist), max_posts_per_batch):
            chunk = plist[i : i + max_posts_per_batch]
            micro_batches.append({
                "cats": [c3],
                "post_keys": [str(x.get("post_uid") or x.get("dir") or x.get("post_id") or "") for x in chunk if str(x.get("post_uid") or x.get("dir") or x.get("post_id") or "").strip()],
                "rel_dirs": sorted({str(x.get("_live_rel_dir") or "") for x in chunk if str(x.get("_live_rel_dir") or "") not in ("", ".", "_json")}),
            })
    for c3, plist in sorted(by_cat.items()):
        for i in range(0, len(plist), max_posts_per_batch):
            chunk = plist[i : i + max_posts_per_batch]
            micro_batches.append({
                "cats": [c3],
                "post_keys": [str(x.get("post_uid") or x.get("dir") or x.get("post_id") or "") for x in chunk if str(x.get("post_uid") or x.get("dir") or x.get("post_id") or "").strip()],
                "rel_dirs": sorted({str(x.get("_live_rel_dir") or "") for x in chunk if str(x.get("_live_rel_dir") or "") not in ("", ".", "_json")}),
            })
else:
    for i in range(0, len(cats), batch_sz):
        micro_batches.append({"cats": cats[i : i + batch_sz], "post_keys": [], "rel_dirs": []})

total_batches = len(micro_batches)

import urllib.request
def _count_live_instances() -> int:
    cnt = 0
    for p in range(6006, 6022):
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{p}/health", timeout=0.6) as r:
                if r.status == 200:
                    cnt += 1
        except Exception:
            pass
    return max(1, cnt)

n_live_gpu = _count_live_instances()
h3_conc = str(max(16, n_live_gpu * 4))
gen_conc = str(max(20, n_live_gpu * 6))
ana_conc = str(max(24, n_live_gpu * 6))
print(f"[INFO] 云端探测到 {n_live_gpu} 路常驻引擎实例 -> 共拆分 {total_batches} 个微批 (<= {max_posts_per_batch} 帖/批), h3_concurrency={h3_conc}, concurrency={gen_conc}/{ana_conc}", flush=True)

def snap_media(root: Path) -> dict[str, tuple[int, int]]:
    res: dict[str, tuple[int, int]] = {}
    for sub in ("动作", "场景", "色卡", "pose_singles", "env_sheets", "color_harmony"):
        d = root / sub
        if not d.is_dir():
            continue
        for p in d.rglob("*"):
            if p.is_file() and not p.name.startswith("._") and p.name != ".DS_Store":
                st = p.stat()
                res[p.relative_to(root).as_posix()] = (st.st_mtime_ns, st.st_size)
    return res

for b_idx, mb in enumerate(micro_batches, 1):
    b_cats = mb["cats"]
    cats_arg = ",".join(b_cats)
    t0 = time.time()
    pre = snap_media(pack_root)
    print(f"[BATCH {b_idx}/{total_batches}] START categories={cats_arg} posts={len(mb['post_keys'])} at {time.strftime('%Y-%m-%dT%H:%M:%S')}", flush=True)

    b_env = dict(env)
    b_env["DISTILL_APPEND_ONLY"] = "1"
    b_env.setdefault("BATCH_PROGRESS_URL", "http://127.0.0.1:18765")
    b_env.setdefault("BATCH_PROGRESS_JOB_ID", os.environ.get("BATCH_PROGRESS_JOB_ID") or "45k-outdoor-distill")
    b_env["BATCH_PROGRESS_KEEP_RUNNING"] = "1" if b_idx < total_batches else "0"
    bp_file = Path(f"/tmp/distill_batch_uids_{b_idx}.json")
    if mb["post_keys"]:
        bp_file.write_text(json.dumps(mb["post_keys"], ensure_ascii=False), encoding="utf-8")
        b_env["DISTILL_BATCH_POST_UIDS_FILE"] = str(bp_file)
    else:
        b_env.pop("DISTILL_BATCH_POST_UIDS_FILE", None)

    skip_cloud_poses = (
        str(os.environ.get("SKIP_CLOUD_POSES", "1")).strip() == "1"
        or Path("/root/autodl-tmp/curated_batch/.skip_cloud_poses").is_file()
    ) and str(os.environ.get("SKIP_CLOUD_POSES", "")).strip() != "0"
    gen_step = "scenes" if skip_cloud_poses else "gen"
    if skip_cloud_poses:
        b_env["SKIP_CLOUD_POSES"] = "1"
        print(f"[BATCH {b_idx}/{total_batches}] [SKIP_CLOUD_POSES=1] 切换云端 100% 纯场景空镜冲刺 (--step scenes --defer-vlm)", flush=True)

    gen_cmd = [
        sys.executable, tool, "distill-dynamic",
        "--input-dir", str(in_dir),
        "--out-dir", str(out_dir),
        "--categories", cats_arg,
        "--h3-url", "http://127.0.0.1:6006",
        "--vlm-url", "http://127.0.0.1:6006",
        "--h3-concurrency", h3_conc,
        "--concurrency", gen_conc,
        "--scan-preset", scan_preset_arg,
        "--defer-vlm",
        "--step", gen_step,
    ]
    if b_idx == 1 and not skip_cloud_poses:
        gen_cmd.insert(-2, "--repair-broken")
    subprocess.run(gen_cmd, env=b_env, check=True)

    skip_cloud_analyze = (
        str(os.environ.get("SKIP_CLOUD_ANALYZE", "1")).strip() == "1"
        or Path("/root/autodl-tmp/curated_batch/.skip_cloud_analyze").is_file()
    ) and str(os.environ.get("SKIP_CLOUD_ANALYZE", "")).strip() != "0"
    if skip_cloud_analyze:
        print(f"[BATCH {b_idx}/{total_batches}] [SKIP_CLOUD_ANALYZE=1] 跳过云端 --step analyze，纯生图完成即刻打包 READY", flush=True)
    else:
        analyze_cmd = [
            sys.executable, tool, "distill-dynamic",
            "--input-dir", str(in_dir),
            "--out-dir", str(out_dir),
            "--categories", cats_arg,
            "--h3-url", "http://127.0.0.1:6006",
            "--vlm-url", "http://127.0.0.1:6006",
            "--concurrency", ana_conc,
            "--scan-preset", scan_preset_arg,
            "--no-refresh-colors",
            "--step", "analyze",
        ]
        subprocess.run(analyze_cmd, env=b_env, check=True)
    bp_file.unlink(missing_ok=True)

    indexed_rels: set[str] = set()
    for idx_rel in ("规则/动作索引.json", "规则/场景索引.json", "pose_singles/pose_index.json", "env_sheets/env_index.json"):
        idx_p = pack_root / idx_rel
        if idx_p.is_file():
            try:
                for row in json.loads(idx_p.read_text(encoding="utf-8")):
                    if isinstance(row, dict):
                        fp_rel = str(row.get("file_path") or "").strip().replace(chr(92), "/")
                        if fp_rel:
                            indexed_rels.add(fp_rel)
            except Exception:
                pass
    for cm_rel in ("规则/色卡矩阵.json", "color_harmony/color_harmony_matrix.json"):
        cm_p = pack_root / cm_rel
        if cm_p.is_file():
            try:
                cm_obj = json.loads(cm_p.read_text(encoding="utf-8"))
                if isinstance(cm_obj, dict):
                    for rv in cm_obj.values():
                        if isinstance(rv, dict):
                            fp_rel = str(rv.get("file_path") or "").strip().replace(chr(92), "/")
                            if fp_rel:
                                indexed_rels.add(fp_rel)
            except Exception:
                pass

    if indexed_rels:
        for media_sub in ("动作", "场景"):
            md = pack_root / media_sub
            if md.is_dir():
                for fp_old in list(md.rglob("*")):
                    if fp_old.is_file() and not fp_old.name.startswith("._") and fp_old.name != ".DS_Store":
                        rel_old = fp_old.relative_to(pack_root).as_posix()
                        if rel_old not in indexed_rels:
                            fp_old.unlink(missing_ok=True)

    post = snap_media(pack_root)
    delta = sorted(
        rel for rel, sig in post.items()
        if pre.get(rel) != sig and ((not indexed_rels) or (rel in indexed_rels))
    )

    b_dir = ready_root / f"batch_{b_idx}"
    b_dir.mkdir(parents=True, exist_ok=True)
    # 冻结当前批次完成瞬间的 规则/*.json（避免下一批写入造成读到半写状态）
    for rules_dir_name in ("规则", "cards"):
        rd = pack_root / rules_dir_name
        if rd.is_dir():
            dst_rd = b_dir / rules_dir_name
            if dst_rd.exists():
                shutil.rmtree(dst_rd)
            shutil.copytree(rd, dst_rd)
    for leg_idx in ("pose_singles/pose_index.json", "env_sheets/env_index.json", "color_harmony/color_harmony_matrix.json", "asset_pack_manifest.json", "资产清单.json"):
        lp = pack_root / leg_idx
        if lp.is_file():
            dst_lp = b_dir / leg_idx
            dst_lp.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(lp, dst_lp)

    # 独立冻结本批新增图片（优先同盘硬链接零额外占盘，避免 move 抽空 out/ 导致后续增量批次断链）
    files_stage = b_dir / "files"
    files_stage.mkdir(parents=True, exist_ok=True)
    for rel in delta:
        src_p = pack_root / rel
        if src_p.is_file():
            dst_p = files_stage / rel
            dst_p.parent.mkdir(parents=True, exist_ok=True)
            if dst_p.exists():
                dst_p.unlink(missing_ok=True)
            try:
                os.link(src_p, dst_p)
            except OSError:
                shutil.copy2(src_p, dst_p)

    (b_dir / "delta_files.txt").write_text("\n".join(delta) + ("\n" if delta else ""), encoding="utf-8")
    (b_dir / "meta.json").write_text(json.dumps({
        "batch_index": b_idx,
        "total_batches": total_batches,
        "categories": b_cats,
        "post_rel_dirs": mb["rel_dirs"],
        "post_count": len(mb["post_keys"]),
        "delta_count": len(delta),
        "elapsed_sec": round(time.time() - t0, 1),
    }, ensure_ascii=False, indent=2), encoding="utf-8")
    tmp_ready = b_dir / "READY.tmp"
    tmp_ready.write_text("READY\n", encoding="utf-8")
    tmp_ready.replace(b_dir / "READY")
    print(f"[BATCH {b_idx}/{total_batches}] READY categories={cats_arg} delta={len(delta)} elapsed={time.time()-t0:.1f}s -> GPU continuing immediately", flush=True)
BATCH_PY

echo "[BATCH_DONE] \$(date -Iseconds)"
REMOTE_BODY_EOF

chmod +x /root/autodl-tmp/curated_batch/run_remote_steps.sh
nohup bash /root/autodl-tmp/curated_batch/run_remote_steps.sh < /dev/null > /root/autodl-tmp/logs/curated_batch.log 2>&1 &
PID=$!
echo "${PID}" > /root/autodl-tmp/logs/curated_batch.pid
echo "[REMOTE_STARTED] pid=${PID} log=/root/autodl-tmp/logs/curated_batch.log"
UPLOAD_SCRIPT_EOF
fi

if [[ "${DETACH_REMOTE}" == "1" ]]; then
  echo "[DETACH_REMOTE=1] 已完成上传并在云端 nohup 后台按批生成，后续可运行 distiller_tool.py cloud-pull-close 随时拉回收口。"
  exit 0
fi

echo "=== [4/5] 启动本机后台流式增量回传监听（与云端 GPU 下一批生成 100% 并行重叠；输入原目录绝对只读） ==="

python3 - "${OUT_ROOT}" "${POOL_ROOT}" "${POOL_CORE}" "${SKILL_SCRIPTS_DIR}" "${AUTO_ARCHIVE_CLEANED}" "${SSH_HOST}" "${SSH_CONFIG_FILE}" "${CLEAN_REMOTE_AFTER_PULL}" "${PULL_STREAMS}" "${USE_TOS_RELAY}" "${SSH_CTL_PATH}" "${LIVE_SYNC_INTERVAL_SEC}" "${SCAN_PRESET}" <<'STREAM_PULL_PY'
import json, os, random, shlex, shutil, subprocess, sys, tarfile, threading, time
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

out_root = Path(sys.argv[1])
pool_root = Path(sys.argv[2])
pool_core = Path(sys.argv[3])
skill_scripts_dir = Path(sys.argv[4])
auto_archive = str(sys.argv[5]).strip() == "1"
ssh_host = sys.argv[6]
ssh_cfg = sys.argv[7]
clean_remote = str(sys.argv[8]).strip() == "1"
pull_streams = max(1, min(16, int(sys.argv[9] or 8)))
use_tos_relay = str(sys.argv[10]).strip() == "1"
ssh_ctl_path = sys.argv[11]
live_sync_interval = max(10, int(sys.argv[12] or 20))
scan_preset_cfg = (sys.argv[13] if len(sys.argv) > 13 else "auto").strip().lower() or "auto"

if str(skill_scripts_dir) not in sys.path:
    sys.path.insert(0, str(skill_scripts_dir))
try:
    import tos_fast_relay
except Exception:
    tos_fast_relay = None  # type: ignore

tos_cfg = tos_fast_relay.load_tos_config() if (use_tos_relay and tos_fast_relay is not None) else None
if tos_cfg is not None:
    print(f"[PULL_ACCEL] 已启用火山 TOS 预签名骨干网中转 + {pull_streams} 线程 HTTP Range 分片拉取 (bucket={tos_cfg.bucket})", flush=True)
else:
    print(f"[PULL_ACCEL] 已启用 SSH ControlMaster 控制复用 + {pull_streams} 路独立 aes128-gcm 并发流极速拉取", flush=True)

is_zh = (out_root / "动作").is_dir() or (out_root / "规则" / "资产清单.json").is_file() or (out_root / "资产清单.json").is_file()
local_pack = out_root if is_zh else (out_root / "03_system_assets_pack")
remote_pack = "/root/autodl-tmp/curated_batch/out" if is_zh else "/root/autodl-tmp/curated_batch/out/03_system_assets_pack"
local_pack.mkdir(parents=True, exist_ok=True)
stage_root = Path(os.environ.get("PULL_NVME_STAGE_ROOT") or (Path.home() / ".cache" / "jd-seed-asset-distiller" / "pull_stage" / ssh_host))
stage_root.mkdir(parents=True, exist_ok=True)
uv_bin = os.environ.get("UV_BIN") or shutil.which("uv") or str(Path.home() / ".local" / "bin" / "uv")
_GLOBAL_TAR_SSH_SEM = threading.Semaphore(max(1, min(pull_streams, 3)))
_TAR_EXTRA_FLAGS = ["--no-same-owner", "--no-same-permissions"]
if subprocess.run(["tar", "--no-mac-metadata", "--help"], capture_output=True).returncode == 0:
    _TAR_EXTRA_FLAGS.append("--no-mac-metadata")
tool_py = str(skill_scripts_dir / "distiller_tool.py")

def _ssh_ctl_prefix(timeout: int = 30) -> list[str]:
    cmd = [
        "ssh", "-o", "BatchMode=yes", "-o", f"ConnectTimeout={timeout}",
        "-o", "ServerAliveInterval=20", "-o", "ServerAliveCountMax=10",
        "-o", "ControlMaster=auto", "-o", f"ControlPath={ssh_ctl_path}", "-o", "ControlPersist=600",
        "-c", "aes128-gcm@openssh.com",
    ]
    if ssh_cfg and Path(ssh_cfg).is_file():
        cmd += ["-F", ssh_cfg]
    cmd.append(ssh_host)
    return cmd

def _ssh_stream_prefix(timeout: int = 30) -> list[str]:
    cmd = [
        "ssh", "-o", "BatchMode=yes", "-o", f"ConnectTimeout={timeout}",
        "-o", "ServerAliveInterval=20", "-o", "ServerAliveCountMax=10",
        "-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "Compression=no",
        "-c", "aes128-gcm@openssh.com",
    ]
    if ssh_cfg and Path(ssh_cfg).is_file():
        cmd += ["-F", ssh_cfg]
    cmd.append(ssh_host)
    return cmd

def run_ssh(cmd: str, timeout: int = 30) -> str:
    last_err = None
    backoff = (3, 5, 8, 12, 15, 15, 15)
    for attempt in range(8):
        try:
            res = subprocess.run(
                _ssh_ctl_prefix(timeout) + [cmd],
                capture_output=True, text=True, check=True,
            )
            return res.stdout
        except subprocess.CalledProcessError as e:
            last_err = e
            if ssh_ctl_path:
                for sp in Path("/tmp").glob(Path(ssh_ctl_path).name.replace("%C", "*")):
                    sp.unlink(missing_ok=True)
            if attempt < len(backoff):
                time.sleep(backoff[attempt])
    raise last_err

def pull_tar_from_root(label: str, remote_base: str, rels: list[str], local_base: Path) -> str:
    manifest_bytes = ("\n".join(rels) + "\n").encode("utf-8")
    last_err: Exception | None = None
    for attempt in range(1, 4):
        t0 = time.time()
        p_ssh: subprocess.Popen[bytes] | None = None
        p_tar: subprocess.Popen[bytes] | None = None
        ssh_err_chunks: list[bytes] = []
        err_t = b""
        try:
            with _GLOBAL_TAR_SSH_SEM:
                p_ssh = subprocess.Popen(
                    _ssh_stream_prefix(30) + [f"tar -cf - -C '{remote_base}' -T -"],
                    stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                )
                p_tar = subprocess.Popen(
                    ["tar", "-xf", "-", *_TAR_EXTRA_FLAGS, "-C", str(local_base)],
                    stdin=p_ssh.stdout, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                )
                if p_ssh.stdout:
                    p_ssh.stdout.close()

                def _write_manifest() -> None:
                    try:
                        if p_ssh is not None and p_ssh.stdin is not None:
                            p_ssh.stdin.write(manifest_bytes)
                            p_ssh.stdin.flush()
                            p_ssh.stdin.close()
                    except Exception:
                        pass

                def _drain_ssh_err() -> None:
                    try:
                        if p_ssh is not None and p_ssh.stderr is not None:
                            ssh_err_chunks.append(p_ssh.stderr.read())
                    except Exception:
                        pass

                t_in = threading.Thread(target=_write_manifest, daemon=True)
                t_err = threading.Thread(target=_drain_ssh_err, daemon=True)
                t_in.start()
                t_err.start()
                _, err_t = p_tar.communicate(timeout=600)
                t_in.join(timeout=2.0)
                t_err.join(timeout=2.0)
                p_ssh.wait(timeout=15)
                if p_ssh.returncode == 0 and p_tar.returncode == 0:
                    return f"  [STREAM_PULL_OK] {label} ({len(rels)} files) in {time.time()-t0:.1f}s"
                err_s = b"".join(ssh_err_chunks)
                last_err = RuntimeError(
                    f"{label} failed (attempt {attempt}/3): ssh={p_ssh.returncode} ({err_s.decode(errors='replace')[:300]}) "
                    f"tar={p_tar.returncode} ({err_t.decode(errors='replace')[:300]})"
                )
        except Exception as exc:
            last_err = exc
        finally:
            for proc in (p_tar, p_ssh):
                if proc is not None and proc.poll() is None:
                    try:
                        proc.kill()
                        proc.wait(timeout=2)
                    except Exception:
                        pass
        if attempt < 3:
            delay = round(3 * attempt + random.uniform(0.5, 2.5), 1)
            print(f"  [STREAM_PULL_RETRY] {label} 第 {attempt}/3 次拉回失败 ({last_err})，{delay}s 后重试...", flush=True)
            time.sleep(delay)
    assert last_err is not None
    raise last_err

def _has_local_pil_numpy() -> bool:
    try:
        import PIL  # noqa: F401
        import numpy  # noqa: F401
        return True
    except Exception:
        return False

USE_DIRECT_PY = _has_local_pil_numpy()

def run_uv_distill(args: list[str], capture: bool = False, check: bool = True) -> subprocess.CompletedProcess[str]:
    if USE_DIRECT_PY:
        cmd = [sys.executable, "-B", tool_py] + args
    else:
        cmd = [uv_bin, "run", "--with", "pillow", "--with", "numpy", "python3", "-B", tool_py] + args
    return subprocess.run(cmd, check=check, text=True, capture_output=capture)

def _probe_batch_bundle(b_remote: str) -> dict:
    py_probe = (
        "import json, os; b=" + repr(b_remote) + "; "
        "meta=json.load(open(b+'/meta.json')) if os.path.isfile(b+'/meta.json') else {}; "
        "df=[ln.strip() for ln in open(b+'/delta_files.txt') if ln.strip()] if os.path.isfile(b+'/delta_files.txt') else []; "
        "has_files=os.path.isdir(b+'/files'); "
        "rules=sorted({os.path.relpath(os.path.join(dp,fn), b) for dp,_,fns in os.walk(b) for fn in fns "
        "if not dp.startswith(b+'/files') and os.path.relpath(os.path.join(dp,fn), b) not in ('READY','meta.json','delta_files.txt')}); "
        "print(json.dumps({'meta':meta,'delta_files':df,'has_files':has_files,'rule_rels':rules}, ensure_ascii=False))"
    )
    raw = run_ssh(f"/root/miniconda3/bin/python3 -c {shlex.quote(py_probe)}")
    return json.loads(raw)

def _safe_extract_tar(tf: tarfile.TarFile, dest: Path) -> None:
    dest_resolved = dest.resolve()
    members = tf.getmembers()
    for member in members:
        m_name = member.name
        if not m_name or m_name.startswith(("/", "\\")):
            raise ValueError(f"Unsafe tar member path (absolute): {m_name!r}")
        if ".." in Path(m_name).parts:
            raise ValueError(f"Unsafe tar member path (traversal): {m_name!r}")
        if member.isdev() or member.ischr() or member.isblk() or member.isfifo():
            raise ValueError(f"Unsafe tar member type (device/fifo): {m_name!r}")
        target_path = (dest_resolved / m_name).resolve()
        if target_path != dest_resolved and not target_path.is_relative_to(dest_resolved):
            raise ValueError(f"Tar member escapes destination: {m_name!r}")
        if member.issym() or member.islnk():
            link_raw = member.linkname or ""
            if not link_raw or link_raw.startswith(("/", "\\")):
                raise ValueError(f"Unsafe tar link (absolute): {m_name!r} -> {link_raw!r}")
            link_target = ((target_path.parent / link_raw) if member.issym() else (dest_resolved / link_raw)).resolve()
            if link_target != dest_resolved and not link_target.is_relative_to(dest_resolved):
                raise ValueError(f"Unsafe tar link escapes destination: {m_name!r} -> {link_raw!r}")
    if sys.version_info >= (3, 12):
        tf.extractall(dest_resolved, members=members, filter="data")
    else:
        tf.extractall(dest_resolved, members=members)

def _try_pull_via_tos(b_name: str, img_remote_base: str, delta_files: list[str], b_remote: str, rule_rels: list[str], stage_dir: Path) -> bool:
    if tos_cfg is None or tos_fast_relay is None:
        return False
    obj_key = f"tmp_distill_relay/{ssh_host}_{b_name}_{int(time.time())}.tar"
    put_url = tos_fast_relay.presign_url(tos_cfg, "PUT", obj_key, expires=900)
    get_url = tos_fast_relay.presign_url(tos_cfg, "GET", obj_key, expires=900)
    del_url = tos_fast_relay.presign_url(tos_cfg, "DELETE", obj_key, expires=900)
    tar_path = stage_dir / f"{b_name}.tar"
    t0 = time.time()
    try:
        upload_py = f"""
import io, os, sys, tarfile, urllib.request
b_remote = {json.dumps(b_remote)}
img_base = {json.dumps(img_remote_base)}
deltas = {json.dumps(delta_files, ensure_ascii=False)}
rules = {json.dumps(rule_rels, ensure_ascii=False)}
buf = io.BytesIO()
with tarfile.open(fileobj=buf, mode='w') as tf:
    for rel in deltas:
        p = os.path.join(img_base, rel)
        if os.path.isfile(p):
            tf.add(p, arcname=rel)
    for rel in rules:
        p = os.path.join(b_remote, rel)
        if os.path.isfile(p):
            tf.add(p, arcname=rel)
data = buf.getvalue()
req = urllib.request.Request({json.dumps(put_url)}, data=data, method='PUT', headers={{'Content-Length': str(len(data))}})
with urllib.request.urlopen(req, timeout=180) as resp:
    resp.read()
print(f'TOS_PUT_OK {{len(data)}}')
"""
        subprocess.run(
            _ssh_ctl_prefix(30) + ["/root/miniconda3/bin/python3 -c " + shlex.quote(upload_py)],
            capture_output=True, text=True, check=True,
        )
        dl_bytes = tos_fast_relay.download_parallel_ranges(get_url, tar_path, workers=pull_streams, chunk_mb=4, timeout=180)
        with tarfile.open(tar_path, mode="r") as tf:
            _safe_extract_tar(tf, stage_dir)
        tar_path.unlink(missing_ok=True)
        print(f"  [TOS_PULL_OK] {b_name} ({dl_bytes / (1024*1024):.1f} MB, {len(delta_files)} 图) in {time.time()-t0:.1f}s", flush=True)
        return True
    except Exception as exc:
        tar_path.unlink(missing_ok=True)
        print(f"  [TOS_FALLBACK_SSH] {b_name} TOS 中转异常 ({exc})，自动切换 {pull_streams} 路 SSH 拉取", flush=True)
        return False
    finally:
        tos_fast_relay.delete_object_quiet(del_url)

def download_batch_to_stage(b_name: str) -> dict:
    t0 = time.time()
    b_remote = f"/root/autodl-tmp/curated_batch/ready_batches/{b_name}"
    bundle = _probe_batch_bundle(b_remote)
    meta = bundle.get("meta") or {}
    delta_files = bundle.get("delta_files") or []
    rule_rels = bundle.get("rule_rels") or []
    img_remote_base = f"{b_remote}/files" if bundle.get("has_files") else remote_pack

    stage_dir = stage_root / b_name
    stage_dir.mkdir(parents=True, exist_ok=True)

    def _already_valid_local(rel: str) -> bool:
        for base_d in (local_pack, stage_dir):
            cand = base_d / rel
            try:
                if cand.is_file() and cand.stat().st_size > 512:
                    return True
            except OSError:
                pass
        return False

    missing_deltas = [rel for rel in delta_files if not _already_valid_local(rel)]
    skipped_cnt = len(delta_files) - len(missing_deltas)
    if skipped_cnt > 0:
        print(f"  [PULL_RESUME] {b_name}: 命中本机/暂存已存在 {skipped_cnt}/{len(delta_files)} 图，仅需补拉缺失 {len(missing_deltas)} 图", flush=True)

    pulled_tos = False
    if missing_deltas or rule_rels:
        pulled_tos = _try_pull_via_tos(b_name, img_remote_base, missing_deltas, b_remote, rule_rels, stage_dir)
    if not pulled_tos:
        stream_jobs: list[tuple[str, str, list[str], bool]] = []
        if missing_deltas:
            micro_sz = 100
            chunks = [missing_deltas[i : i + micro_sz] for i in range(0, len(missing_deltas), micro_sz)]
            for i, b_list in enumerate(chunks, 1):
                stream_jobs.append((f"{b_name}_img_{i}/{len(chunks)}", img_remote_base, b_list, True))
        if rule_rels:
            stream_jobs.append((f"{b_name}_rules", b_remote, rule_rels, False))
        if stream_jobs:
            with ThreadPoolExecutor(max_workers=min(pull_streams, len(stream_jobs))) as ex:
                fut_map = {
                    ex.submit(pull_tar_from_root, lbl, rbase, rels, stage_dir): (lbl, rels, is_img_chunk)
                    for lbl, rbase, rels, is_img_chunk in stream_jobs
                }
                for fut in as_completed(fut_map):
                    msg = fut.result()
                    lbl, rels, is_img_chunk = fut_map[fut]
                    moved_now = 0
                    if is_img_chunk:
                        for rel in rels:
                            sp = stage_dir / rel
                            dp = local_pack / rel
                            if sp.is_file():
                                dp.parent.mkdir(parents=True, exist_ok=True)
                                shutil.move(str(sp), str(dp))
                                moved_now += 1
                    print(f"{msg}" + (f" -> 即刻归位 {moved_now} 图" if moved_now else ""), flush=True)

    return {
        "b_name": b_name,
        "b_remote": b_remote,
        "meta": meta,
        "delta_files": delta_files,
        "stage_dir": stage_dir,
        "dl_elapsed": time.time() - t0,
    }

def finalize_staged_batch(dl_info: dict) -> None:
    t0 = time.time()
    b_name = dl_info["b_name"]
    b_remote = dl_info["b_remote"]
    meta = dl_info["meta"]
    delta_files = dl_info["delta_files"]
    stage_dir: Path = dl_info["stage_dir"]

    b_idx = int(meta.get("batch_index") or 0)
    b_tot = int(meta.get("total_batches") or 0)
    b_cats = meta.get("categories") or []
    cats_arg = ",".join(str(c) for c in b_cats if str(c).strip())

    # 将预拉暂存目录的文件原子移入 local_pack
    for src_p in stage_dir.rglob("*"):
        if src_p.is_file() and not src_p.name.startswith("._"):
            rel = src_p.relative_to(stage_dir)
            dst_p = local_pack / rel
            dst_p.parent.mkdir(parents=True, exist_ok=True)
            shutil.move(str(src_p), str(dst_p))
    shutil.rmtree(stage_dir, ignore_errors=True)

    # 本机 macOS PingFang SC 增量渲染色卡 + 规则 + 门禁校验（中间微批跳过全盘 ExFAT 重复扫盘，分片收尾统一渲染校验）
    if b_tot <= 1 or b_idx >= b_tot:
        if cats_arg:
            has_persona_json = (local_pack / "规则" / "素人骨相卡.json").is_file() or (local_pack / "cards" / "persona_cards.json").is_file()
            final_steps = ("colors", "rules") if has_persona_json else ("personas", "colors", "rules")
            for st in final_steps:
                run_uv_distill([
                    "distill-dynamic",
                    "--input-dir", str(pool_core),
                    "--out-dir", str(out_root),
                    "--categories", cats_arg,
                    "--scan-preset", scan_preset_cfg if scan_preset_cfg in ("raw_all", "full", "curated", "core", "dedup_poses") else "auto",
                    "--step", st,
                ])
        val_proc = run_uv_distill(["validate-dynamic", "--out-dir", str(out_root)], capture=True, check=False)
        val_obj = json.loads(val_proc.stdout)
        status = val_obj.get("status", "FAIL")
        if status != "PASS":
            errs = [str(e) for e in (val_obj.get("errors") or [])]
            print(f"[STREAM_SYNC_FAIL] [{ssh_host}] 第 {b_idx}/{b_tot} 批 ({cats_arg}) 验收={status}", flush=True)
            raise RuntimeError(f"validate-dynamic failed after batch {b_name}: {errs}")
        print(f"[STREAM_SYNC_OK] [{ssh_host}] 第 {b_idx}/{b_tot} 批 ({cats_arg}) 已增量回传本机 ({len(delta_files)} 图) 并验收={status} (下载 {dl_info['dl_elapsed']:.1f}s + 落盘验收 {time.time()-t0:.1f}s)", flush=True)
    else:
        print(f"[STREAM_SYNC_OK] [{ssh_host}] 第 {b_idx}/{b_tot} 批 ({cats_arg}) 已增量落盘 ({len(delta_files)} 图, 下载 {dl_info['dl_elapsed']:.1f}s + 合并 {time.time()-t0:.1f}s；色卡与终验将在分片收尾统一执行)", flush=True)

    # 拉回且本机 PASS/warmup 后自动清理云端本批快照与已洗原图
    post_rel_dirs = [str(r).strip("/") for r in (meta.get("post_rel_dirs") or []) if str(r).strip("/")]
    if clean_remote:
        rm_cmds = [f"rm -rf '{b_remote}'"]
        if len(delta_files) > 0:
            if post_rel_dirs:
                for rd_rel in post_rel_dirs:
                    safe_rd = rd_rel.replace("'", "'\\''")
                    rm_cmds.append(f"rm -rf '/root/autodl-tmp/curated_batch/input/{safe_rd}'")
            elif b_tot <= 1 or b_idx >= b_tot:
                for c in b_cats:
                    c_fs = str(c).replace("/", "_").replace("'", "'\\''")
                    rm_cmds.append(f"rm -rf '/root/autodl-tmp/curated_batch/input/{c_fs}'")
        try:
            run_ssh(" && ".join(rm_cmds))
            print(f"  [REMOTE_CLEAN] 已清空云端快照: {b_name} ({cats_arg})", flush=True)
        except Exception:
            pass

    archived_now: list[str] = []
    if auto_archive:
        cleaned_dir = pool_core / "清洗完_原图"
        cleaned_dir.mkdir(parents=True, exist_ok=True)
        if post_rel_dirs:
            for rd_rel in post_rel_dirs:
                src_p = pool_core / rd_rel
                dst_p = cleaned_dir / rd_rel
                if src_p.is_dir() and src_p.resolve() != pool_core.resolve():
                    dst_p.parent.mkdir(parents=True, exist_ok=True)
                    if not dst_p.exists():
                        shutil.move(str(src_p), str(dst_p))
                    else:
                        for f_item in list(src_p.iterdir()):
                            dst_f = dst_p / f_item.name
                            if not dst_f.exists():
                                shutil.move(str(f_item), str(dst_f))
                        shutil.rmtree(src_p, ignore_errors=True)
                    archived_now.append(rd_rel)
        elif b_cats:
            for c in b_cats:
                c_fs = str(c).replace("/", "_")
                src_c = pool_core / c_fs
                dst_c = cleaned_dir / c_fs
                if src_c.is_dir() and not dst_c.exists():
                    shutil.move(str(src_c), str(dst_c))
                    archived_now.append(c_fs)
        if archived_now:
            print(f"  [AUTO_ARCHIVE] 已移入 {cleaned_dir}: {len(archived_now)} 个已洗原图子目录", flush=True)

    prog_file = out_root / "已清洗进度清单.json"
    try:
        prog = json.loads(prog_file.read_text(encoding="utf-8")) if prog_file.is_file() else {}
    except Exception:
        prog = {}
    prev_rel_set = set(prog.get("archived_post_rel_dirs") or [])
    prev_rel_set.update(archived_now)
    prev_cat_set = set(prog.get("completed_categories") or [])
    prev_cat_set.update(str(c) for c in b_cats if str(c).strip())
    pose_cnt = len(list((local_pack / "动作").rglob("*.jpg"))) if (local_pack / "动作").is_dir() else 0
    env_cnt = len(list((local_pack / "场景").rglob("*.jpg"))) if (local_pack / "场景").is_dir() else 0
    prog.update({
        "updated_at": time.strftime("%Y-%m-%dT%H:%M:%S"),
        "out_root": str(out_root),
        "cleaned_raw_archive": str(pool_core / "清洗完_原图"),
        "last_batch_index": b_idx,
        "total_batches": b_tot,
        "completed_categories": sorted(prev_cat_set),
        "archived_raw_post_count": len(prev_rel_set),
        "archived_post_rel_dirs": sorted(prev_rel_set),
        "local_pose_count": pose_cnt,
        "local_env_count": env_cnt,
    })
    prog_file.write_text(json.dumps(prog, ensure_ascii=False, indent=2), encoding="utf-8")

def _live_sync_tick() -> None:
    """后台每 20 秒增量热备份远端已生成图，防止云机欠费突然关机丢失当前微批半程产图。"""
    if any(not f.done() for _, f in pending_dl):
        return
    rsync_e = "ssh -o BatchMode=yes -o ConnectTimeout=8 -o ServerAliveInterval=10 -o ServerAliveCountMax=2 -c aes128-gcm@openssh.com"
    if ssh_cfg and Path(ssh_cfg).is_file():
        rsync_e += f" -F {ssh_cfg}"
    for sub_rel in ("动作", "场景"):
        dst_sub = local_pack / sub_rel
        dst_sub.mkdir(parents=True, exist_ok=True)
        try:
            subprocess.run(
                ["rsync", "-a", "--ignore-existing", "--timeout=12", "-e", rsync_e, f"{ssh_host}:{remote_pack}/{sub_rel}/", str(dst_sub) + "/"],
                capture_output=True, text=True, timeout=20, check=False,
            )
        except Exception:
            pass
    try:
        (out_root / ".distill_cache").mkdir(parents=True, exist_ok=True)
        subprocess.run(
            ["rsync", "-a", "--ignore-existing", "--timeout=12", "--include=v4*", "--exclude=*", "-e", rsync_e, f"{ssh_host}:/root/autodl-tmp/curated_batch/out/.distill_cache/", str(out_root / ".distill_cache") + "/"],
            capture_output=True, text=True, timeout=20, check=False,
        )
    except Exception:
        pass

pulled: set[str] = set()
remote_ec = None
last_live_sync = 0.0
with ThreadPoolExecutor(max_workers=1) as dl_pool, ThreadPoolExecutor(max_workers=1) as fin_pool:
    pending_dl: list[tuple[str, object]] = []
    pending_fin: list[tuple[str, object]] = []

    def _enqueue_batch(b_name: str) -> None:
        dl_fut = dl_pool.submit(download_batch_to_stage, b_name)
        pending_dl.append((b_name, dl_fut))

    def _drain_completed_downloads() -> None:
        while pending_dl and pending_dl[0][1].done():
            bn, dfut = pending_dl.pop(0)
            dl_info = dfut.result()
            pending_fin.append((bn, fin_pool.submit(finalize_staged_batch, dl_info)))

    try:
        while True:
            ready_raw = run_ssh("ls -1 /root/autodl-tmp/curated_batch/ready_batches/*/READY 2>/dev/null || true")
            ready_batches = []
            for ln in ready_raw.splitlines():
                p = ln.strip()
                if p.endswith("/READY"):
                    ready_batches.append(Path(p).parent.name)
            ready_batches.sort(key=lambda s: (int(s.split("_")[1]) if "_" in s and s.split("_")[1].isdigit() else 999999, s))
            for b_name in ready_batches:
                if b_name not in pulled:
                    pulled.add(b_name)
                    _enqueue_batch(b_name)
            _drain_completed_downloads()

            now_ts = time.monotonic()
            if now_ts - last_live_sync >= live_sync_interval:
                _live_sync_tick()
                last_live_sync = now_ts

            ec_raw = run_ssh("cat /root/autodl-tmp/logs/curated_batch.exitcode 2>/dev/null || true").strip()
            if ec_raw:
                remote_ec = ec_raw
                ready_raw2 = run_ssh("ls -1 /root/autodl-tmp/curated_batch/ready_batches/*/READY 2>/dev/null || true")
                for ln in ready_raw2.splitlines():
                    b_name = Path(ln.strip()).parent.name if ln.strip().endswith("/READY") else ""
                    if b_name and b_name not in pulled:
                        pulled.add(b_name)
                        _enqueue_batch(b_name)
                break
            time.sleep(6)

        for bn, dfut in pending_dl:
            dl_info = dfut.result()
            pending_fin.append((bn, fin_pool.submit(finalize_staged_batch, dl_info)))
        for bn, ffut in pending_fin:
            ffut.result()

        if remote_ec != "0":
            tail_log = run_ssh("tail -n 60 /root/autodl-tmp/logs/curated_batch.log || true")
            print(tail_log, file=sys.stderr)
            raise RuntimeError(f"云端微批任务异常退出: exitcode={remote_ec}")
    except Exception as rescue_exc:
        print(f"[RESCUE_WARN] [{ssh_host}] 远端连接中断或欠费异常 ({rescue_exc})，正在紧急落盘已回传成果...", flush=True)
        for bn, dfut in pending_dl:
            try:
                dl_info = dfut.result()
                pending_fin.append((bn, fin_pool.submit(finalize_staged_batch, dl_info)))
            except Exception:
                pass
        for bn, ffut in pending_fin:
            try:
                ffut.result()
            except Exception:
                pass
        _live_sync_tick()
        if any((local_pack / d).is_dir() and any((local_pack / d).rglob("*.jpg")) for d in ("动作", "场景")):
            run_uv_distill(["sync-pack", "--out-dir", str(out_root)], check=False)
            prog_file = out_root / "已清洗进度清单.json"
            try:
                prog = json.loads(prog_file.read_text(encoding="utf-8")) if prog_file.is_file() else {}
            except Exception:
                prog = {}
            prog["interrupted_rescued"] = True
            prog["updated_at"] = time.strftime("%Y-%m-%dT%H:%M:%S")
            prog["local_pose_count"] = len(list((local_pack / "动作").rglob("*.jpg"))) if (local_pack / "动作").is_dir() else 0
            prog["local_env_count"] = len(list((local_pack / "场景").rglob("*.jpg"))) if (local_pack / "场景").is_dir() else 0
            prog_file.write_text(json.dumps(prog, ensure_ascii=False, indent=2), encoding="utf-8")
            print(f"[RESCUE_SAVED] 已抢救同步并重整本机成品库 -> {out_root} (动作 {prog['local_pose_count']} 张 / 场景 {prog['local_env_count']} 张)，充值续跑将自动跳过 清洗完_原图/ 无缝继续！", flush=True)
        raise SystemExit(1)
STREAM_PULL_PY

echo "=== [5/5] 终验全库 validate-dynamic & 清理隐藏残留 ==="
find "${OUT_ROOT}" \( -name '._*' -o -name '.DS_Store' \) -delete || true
if python3 -c "import PIL, numpy" >/dev/null 2>&1; then
  python3 -B "${SKILL_SCRIPTS_DIR}/distiller_tool.py" validate-dynamic --out-dir "${OUT_ROOT}"
else
  "${UV_BIN:-$(command -v uv || echo "${HOME}/.local/bin/uv")}" run --with pillow --with numpy python3 -B \
    "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
    validate-dynamic --out-dir "${OUT_ROOT}"
fi

if [[ "${AUTO_SHUTDOWN_REMOTE}" == "1" ]]; then
  echo "[AUTO_SHUTDOWN_REMOTE=1] [${SSH_HOST}] 全部批次已回传且终验 PASS，正在关停远端实例省费..."
  ssh "${SSH_EXTRA_OPTS[@]}" "${SSH_HOST}" "shutdown -h now" || true
fi
