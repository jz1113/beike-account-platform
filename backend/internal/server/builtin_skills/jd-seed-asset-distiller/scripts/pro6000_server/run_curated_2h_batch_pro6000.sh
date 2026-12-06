#!/usr/bin/env bash
set -euo pipefail

# 一键启动 PRO 6000 v6.2.0 「边生成边回传」微批流水线：
# 1) 同步最新服务端与 v6.2.0 清洗脚本并重启 :6006（5 路 DiT 流 + 原生 768x1024 + YOLO/BiRef 锁分离）
# 2) 通过 4 路并发 ssh tar 流将待产精品池原图与存量资产包传至云端 /root/autodl-tmp
# 3) 云端按微批（默认 BATCH_SIZE_CATS=1 类目/批）连续执行 gen + analyze，每完成 1 批立即打不可变 snapshots/READY 标记，GPU 零停顿继续下一批
# 4) 本机后台回传队列与云端 GPU 计算 100% 并行重叠：发现一批 READY 立即 4 路增量拉回新增/改动图 + 规则/*.json，本机渲染 PingFang SC 色卡、校验 validate-dynamic，可选自动归档已清洗类目
# 5) 全部批次完工且终验 PASS 后，支持 AUTO_SHUTDOWN_REMOTE=1 自动关停云端实例
#
# 用法：
#   bash run_curated_2h_batch_pro6000.sh [可选新SSH端口号]
# 可选环境变量：
#   BATCH_SIZE_CATS=1        # 每批处理几个类目（默认 1，生成完一批立刻回传一批）
#   TARGET_CATS_OVERRIDE=""  # 手动指定逗号分隔类目；留空则自动发现 在产类目 除冲锋衣裤外的待洗类目
#   AUTO_ARCHIVE_CLEANED=0   # 设为 1 时，每批本机验收 PASS 后自动将对应类目移入 精品池/已经清洗/
#   AUTO_SHUTDOWN_REMOTE=0   # 设为 1 时，全部验收 PASS 后自动关闭云端实例
#   DETACH_REMOTE=0          # 设为 1 时，云端启动后立即退出，后续可用 pull_and_finalize_categories.sh 增量拉回

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_DIR="$(cd "${SCRIPT_DIR}/../.." && pwd)"
SKILL_SCRIPTS_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
POOL_ROOT="${POOL_ROOT:-/Volumes/H/运动户外_精品池}"
POOL_CORE="${POOL_CORE:-${POOL_ROOT}/在产类目}"
if [[ -z "${OUT_ROOT:-}" ]]; then
  if [[ -d "/Volumes/H/种草图文资产库" ]]; then
    OUT_ROOT="/Volumes/H/种草图文资产库"
  elif [[ -d "/Volumes/H/运动户外_精品资产库" ]]; then
    OUT_ROOT="/Volumes/H/运动户外_精品资产库"
  else
    OUT_ROOT="/Volumes/H/种草图文资产库"
  fi
fi
NEW_PORT="${1:-}"
SSH_HOST="${SSH_HOST:-autodl-h3}"
LOCAL_TUNNEL_PORT="${LOCAL_TUNNEL_PORT:-6006}"
SSH_CONFIG_FILE="${SSH_CONFIG_FILE:-}"
BATCH_SIZE_CATS="${BATCH_SIZE_CATS:-1}"
AUTO_ARCHIVE_CLEANED="${AUTO_ARCHIVE_CLEANED:-0}"
AUTO_SHUTDOWN_REMOTE="${AUTO_SHUTDOWN_REMOTE:-0}"
DETACH_REMOTE="${DETACH_REMOTE:-0}"
SKIP_PUSH="${SKIP_PUSH:-0}"
PULL_ONLY="${PULL_ONLY:-0}"
CLEAN_REMOTE_AFTER_PULL="${CLEAN_REMOTE_AFTER_PULL:-1}"
SHRINK_UPLOAD_MAX_SIDE="${SHRINK_UPLOAD_MAX_SIDE:-1600}"
PUSH_STREAMS="${PUSH_STREAMS:-6}"
PULL_STREAMS="${PULL_STREAMS:-8}"
USE_TOS_RELAY="${USE_TOS_RELAY:-1}"
DISTILL_APPEND_ONLY="${DISTILL_APPEND_ONLY:-0}"
UPLOAD_ALL_RAW="${UPLOAD_ALL_RAW:-0}"
SSH_CTL_PATH="/tmp/agy_ssh_ctl_${USER:-u}_%C"

SSH_EXTRA_OPTS=(-o BatchMode=yes -o ServerAliveInterval=20 -o ServerAliveCountMax=10 -o ControlMaster=auto -o "ControlPath=${SSH_CTL_PATH}" -o ControlPersist=600 -c aes128-gcm@openssh.com)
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
mkdir -p "${OUT_ROOT}/动作" "${OUT_ROOT}/场景" "${OUT_ROOT}/色卡" "${OUT_ROOT}/规则"

if [[ -n "${TARGET_CATS_OVERRIDE:-}" ]]; then
  TARGET_CATS="${TARGET_CATS_OVERRIDE}"
else
  TARGET_CATS="$(python3 - "${POOL_CORE}" <<'PY'
import sys
from pathlib import Path
root = Path(sys.argv[1])
cats = sorted(d.name for d in root.iterdir() if d.is_dir() and not d.name.startswith(".") and d.name != "冲锋衣裤")
print(",".join(cats))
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
ssh "${SSH_EXTRA_OPTS[@]}" "${SSH_HOST}" "rm -rf /root/autodl-tmp/curated_batch/out /root/autodl-tmp/curated_batch/out_old_bak /root/autodl-tmp/curated_batch/ready_batches /root/autodl-tmp/curated_batch/input && mkdir -p /root/autodl-tmp/fast_distill/scripts /root/autodl-tmp/fast_distill/resources /root/autodl-tmp/logs /root/autodl-tmp/curated_batch/input /root/autodl-tmp/curated_batch/out/.distill_cache /root/autodl-tmp/curated_batch/out/动作 /root/autodl-tmp/curated_batch/out/场景 /root/autodl-tmp/curated_batch/out/色卡 /root/autodl-tmp/curated_batch/out/规则 /root/autodl-tmp/curated_batch/pool_cache /root/autodl-tmp/curated_batch/ready_batches"

scp "${SCP_EXTRA_OPTS[@]}" \
  "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
  "${SKILL_SCRIPTS_DIR}/dynamic_distiller.py" \
  "${SKILL_SCRIPTS_DIR}/v4_common.py" \
  "${SKILL_SCRIPTS_DIR}/gateway_client.py" \
  "${SKILL_SCRIPTS_DIR}/async_task_logger.py" \
  "${SKILL_SCRIPTS_DIR}/corpus_prescreener.py" \
  "${SKILL_SCRIPTS_DIR}/tos_fast_relay.py" \
  "${SSH_HOST}:/root/autodl-tmp/fast_distill/scripts/"

if [[ -d "${SKILL_DIR}/resources" ]]; then
  rsync -az -e "${RSYNC_SSH}" "${SKILL_DIR}/resources/" "${SSH_HOST}:/root/autodl-tmp/fast_distill/resources/"
fi

python3 - "${POOL_CORE}" "${POOL_ROOT}" "${OUT_ROOT}" "${TARGET_CATS}" "${SSH_HOST}" "${SSH_CONFIG_FILE}" "${SHRINK_UPLOAD_MAX_SIDE}" "${PUSH_STREAMS}" "${UPLOAD_ALL_RAW}" <<'PY'
import io, json, os, subprocess, sys, tarfile, time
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
    for attempt in range(3):
        t0 = time.time()
        p_ssh = subprocess.Popen(
            _ssh_cmd(f"mkdir -p '{remote_dir}' && tar -xf - -C '{remote_dir}'"),
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        assert p_ssh.stdin is not None
        sent = 0
        try:
            with tarfile.open(fileobj=p_ssh.stdin, mode="w|") as tf:
                for rel in rel_items:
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
            p_ssh.wait(timeout=180)
            err_s = p_ssh.stderr.read() if p_ssh.stderr else b""
            if p_ssh.returncode == 0:
                return f"  [PUSH_OK] {label} ({sent} files) in {time.time()-t0:.1f}s"
            last_err = RuntimeError(f"{label} failed: ssh={p_ssh.returncode} ({err_s.decode()})")
        except Exception as exc:
            try:
                p_ssh.kill()
            except Exception:
                pass
            last_err = exc
        time.sleep(3)
    raise last_err

tasks: list[tuple[str, Path, list[str], str, bool]] = []
in_files: list[str] = []
curated_cache_cand = next(
    (
        cp for cp in (
            pool_core / ".distill_cache" / "v40_scanned_posts_curated_quota.json",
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
                for cand_p in (
                    orig_p,
                    pool_core / c_fs / orig_p.name,
                    pool_core / orig_p.parent.name / orig_p.name,
                ):
                    if cand_p.is_file() and cand_p.is_relative_to(pool_core):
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

if not in_files:
    for d in sorted(pool_core.iterdir()):
        if not d.is_dir() or d.name.startswith("."):
            continue
        if target_cats and d.name not in target_cats:
            continue
        for p in sorted(d.rglob("*")):
            if p.is_file() and not p.name.startswith("._") and p.name != ".DS_Store":
                in_files.append(p.relative_to(pool_core).as_posix())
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

if [[ -f "${POOL_ROOT}/.distill_cache/v40_scanned_posts_curated_quota.json" ]]; then
  rsync -az -e "${RSYNC_SSH}" "${POOL_ROOT}/.distill_cache/v40_scanned_posts_curated_quota.json" "${SSH_HOST}:/root/autodl-tmp/curated_batch/pool_cache/"
fi
if [[ -f "${POOL_CORE}/.distill_cache/v40_scanned_posts_curated_quota.json" ]]; then
  rsync -az -e "${RSYNC_SSH}" "${POOL_CORE}/.distill_cache/v40_scanned_posts_curated_quota.json" "${SSH_HOST}:/root/autodl-tmp/curated_batch/pool_cache/"
fi
else
  echo "=== [SKIP_PUSH=1] 跳过部署与文件上传，直接启动云端批跑与边生成边回传 ==="
fi

if [[ "${PULL_ONLY}" != "1" ]]; then
echo "=== [3/5] 云端按批连续极速生成（双实例并发 + 每批完成即冻结快照，GPU 零停顿继续下一批） ==="
ssh "${SSH_EXTRA_OPTS[@]}" "${SSH_HOST}" "TARGET_CATS='${TARGET_CATS}' BATCH_SIZE_CATS='${BATCH_SIZE_CATS}' CLEAN_REMOTE_AFTER_PULL='${CLEAN_REMOTE_AFTER_PULL}' DISTILL_APPEND_ONLY='${DISTILL_APPEND_ONLY}' bash -s" <<'UPLOAD_SCRIPT_EOF'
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
CLEAN_REMOTE_AFTER_PULL="${CLEAN_REMOTE_AFTER_PULL}"
export DISTILL_APPEND_ONLY="${DISTILL_APPEND_ONLY}"
EXIT_FILE="/root/autodl-tmp/logs/curated_batch.exitcode"

trap 'rc=\$?; echo "\${rc}" > "\${EXIT_FILE}"' EXIT

mkdir -p "\${IN}/.distill_cache" "\${READY_ROOT}" /root/autodl-tmp/logs
if [[ -f /root/autodl-tmp/curated_batch/pool_cache/v40_scanned_posts_curated_quota.json ]]; then
  cp -f /root/autodl-tmp/curated_batch/pool_cache/v40_scanned_posts_curated_quota.json "\${IN}/.distill_cache/"
fi

if [[ ! -d "\${OUT}/动作" && ! -d "\${OUT}/规则" && -d "\${OUT}/03_system_assets_pack" ]]; then
  ln -sfn 03_system_assets_pack "\${OUT}/system_assets_pack"
  PACK_ROOT="\${OUT}/03_system_assets_pack"
else
  PACK_ROOT="\${OUT}"
fi

python3 - "\${IN}" "\${OUT}" "\${PACK_ROOT}" "\${READY_ROOT}" "\${TARGET_CATS}" "\${BATCH_SIZE_CATS}" "\${CLEAN_REMOTE_AFTER_PULL}" <<'BATCH_PY'
import json, os, shutil, subprocess, sys, time
from pathlib import Path

in_dir = Path(sys.argv[1])
out_dir = Path(sys.argv[2])
pack_root = Path(sys.argv[3])
ready_root = Path(sys.argv[4])
cats = [c.strip() for c in sys.argv[5].split(",") if c.strip()]
batch_sz = max(1, int(sys.argv[6] or 1))
clean_remote = str(sys.argv[7]).strip() == "1"
batches = [cats[i : i + batch_sz] for i in range(0, len(cats), batch_sz)]
total_batches = len(batches)

env = dict(os.environ)
env["FAST_VISION_LOCAL_LOOPBACK"] = "1"
tool = "/root/autodl-tmp/fast_distill/scripts/distiller_tool.py"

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

for b_idx, b_cats in enumerate(batches, 1):
    cats_arg = ",".join(b_cats)
    t0 = time.time()
    pre = snap_media(pack_root)
    print(f"[BATCH {b_idx}/{total_batches}] START categories={cats_arg} at {time.strftime('%Y-%m-%dT%H:%M:%S')}", flush=True)

    gen_cmd = [
        sys.executable, tool, "distill-dynamic",
        "--input-dir", str(in_dir),
        "--out-dir", str(out_dir),
        "--categories", cats_arg,
        "--h3-url", "http://127.0.0.1:6006",
        "--vlm-url", "http://127.0.0.1:6006",
        "--h3-concurrency", "16",
        "--concurrency", "20",
        "--scan-preset", "curated",
        "--defer-vlm",
        "--step", "gen",
    ]
    if b_idx == 1:
        gen_cmd.insert(-2, "--repair-broken")
    subprocess.run(gen_cmd, env=env, check=True)

    analyze_cmd = [
        sys.executable, tool, "distill-dynamic",
        "--input-dir", str(in_dir),
        "--out-dir", str(out_dir),
        "--categories", cats_arg,
        "--h3-url", "http://127.0.0.1:6006",
        "--vlm-url", "http://127.0.0.1:6006",
        "--concurrency", "24",
        "--scan-preset", "curated",
        "--no-refresh-colors",
        "--step", "analyze",
    ]
    subprocess.run(analyze_cmd, env=env, check=True)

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

    # 独立冻结本批新增图片（开启 clean_remote 时直接 move，避免远端 out/ 与 ready_batches/ 双份占盘）
    files_stage = b_dir / "files"
    files_stage.mkdir(parents=True, exist_ok=True)
    for rel in delta:
        src_p = pack_root / rel
        if src_p.is_file():
            dst_p = files_stage / rel
            dst_p.parent.mkdir(parents=True, exist_ok=True)
            if clean_remote:
                shutil.move(str(src_p), str(dst_p))
            else:
                shutil.copy2(src_p, dst_p)

    (b_dir / "delta_files.txt").write_text("\n".join(delta) + ("\n" if delta else ""), encoding="utf-8")
    (b_dir / "meta.json").write_text(json.dumps({
        "batch_index": b_idx,
        "total_batches": total_batches,
        "categories": b_cats,
        "delta_count": len(delta),
        "elapsed_sec": round(time.time() - t0, 1),
    }, ensure_ascii=False, indent=2), encoding="utf-8")
    tmp_ready = b_dir / "READY.tmp"
    tmp_ready.write_text("READY\n", encoding="utf-8")
    tmp_ready.replace(b_dir / "READY")
    print(f"[BATCH {b_idx}/{total_batches}] READY categories={cats_arg} delta={len(delta)} elapsed={time.time()-t0:.1f}s -> GPU continuing immediately", flush=True)
BATCH_PY

rm -f "\${OUT}/.distill_cache"/v40_env_*.png "\${OUT}/.distill_cache"/v40_env_*.jpg "\${OUT}/.distill_cache"/v41_pose_*.png "\${OUT}/.distill_cache"/v41_pose_*.jpg "\${OUT}/.distill_cache"/v40_pose_*.png "\${OUT}/.distill_cache"/v40_pose_*.jpg || true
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
  echo "[DETACH_REMOTE=1] 已完成上传并在云端 nohup 后台按批生成，后续可运行 pull_and_finalize_categories.sh 随时拉回。"
  exit 0
fi

echo "=== [4/5] 启动本机后台流式增量回传监听（与云端 GPU 下一批生成 100% 并行重叠） ==="
mkdir -p "${POOL_CORE}/.distill_cache"
if [[ -f "${POOL_ROOT}/.distill_cache/v40_scanned_posts_curated_quota.json" && ! -f "${POOL_CORE}/.distill_cache/v40_scanned_posts_curated_quota.json" ]]; then
  cp -f "${POOL_ROOT}/.distill_cache/v40_scanned_posts_curated_quota.json" "${POOL_CORE}/.distill_cache/"
fi

python3 - "${OUT_ROOT}" "${POOL_ROOT}" "${POOL_CORE}" "${SKILL_SCRIPTS_DIR}" "${AUTO_ARCHIVE_CLEANED}" "${SSH_HOST}" "${SSH_CONFIG_FILE}" "${CLEAN_REMOTE_AFTER_PULL}" "${PULL_STREAMS}" "${USE_TOS_RELAY}" "${SSH_CTL_PATH}" <<'STREAM_PULL_PY'
import json, os, shutil, subprocess, sys, tarfile, time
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
stage_root = out_root / ".distill_cache" / "pull_stage"
stage_root.mkdir(parents=True, exist_ok=True)
uv_bin = "/Users/huayuzulin/.local/bin/uv"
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
    t0 = time.time()
    manifest_txt = "\n".join(rels) + "\n"
    p_ssh = subprocess.Popen(
        _ssh_stream_prefix(30) + [f"tar -cf - -C '{remote_base}' -T -"],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    p_tar = subprocess.Popen(
        ["tar", "-xf", "-", "-C", str(local_base)],
        stdin=p_ssh.stdout, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    assert p_ssh.stdin is not None
    p_ssh.stdin.write(manifest_txt.encode("utf-8"))
    p_ssh.stdin.close()
    if p_ssh.stdout:
        p_ssh.stdout.close()
    _, err_t = p_tar.communicate()
    err_s = p_ssh.stderr.read() if p_ssh.stderr else b""
    p_ssh.wait()
    if p_ssh.returncode != 0 or p_tar.returncode != 0:
        raise RuntimeError(f"{label} failed: ssh={p_ssh.returncode} ({err_s.decode()}) tar={p_tar.returncode} ({err_t.decode()})")
    return f"  [STREAM_PULL_OK] {label} ({len(rels)} files) in {time.time()-t0:.1f}s"

def run_uv_distill(args: list[str], capture: bool = False) -> subprocess.CompletedProcess[str]:
    cmd = [uv_bin, "run", "--with", "pillow", "--with", "numpy", "python3", tool_py] + args
    return subprocess.run(cmd, check=True, text=True, capture_output=capture)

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
    raw = run_ssh(f"/root/miniconda3/bin/python3 -c {json.dumps(py_probe)}")
    return json.loads(raw)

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
            _ssh_ctl_prefix(30) + ["/root/miniconda3/bin/python3 -c " + json.dumps(upload_py)],
            capture_output=True, text=True, check=True,
        )
        dl_bytes = tos_fast_relay.download_parallel_ranges(get_url, tar_path, workers=pull_streams, chunk_mb=4, timeout=180)
        with tarfile.open(tar_path, mode="r") as tf:
            tf.extractall(stage_dir)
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
    if stage_dir.exists():
        shutil.rmtree(stage_dir, ignore_errors=True)
    stage_dir.mkdir(parents=True, exist_ok=True)

    pulled_tos = _try_pull_via_tos(b_name, img_remote_base, delta_files, b_remote, rule_rels, stage_dir)
    if not pulled_tos:
        stream_jobs: list[tuple[str, str, list[str]]] = []
        if delta_files:
            buckets: list[list[str]] = [[] for _ in range(pull_streams)]
            for i, rel in enumerate(delta_files):
                buckets[i % pull_streams].append(rel)
            for i, b_list in enumerate(buckets):
                if b_list:
                    stream_jobs.append((f"{b_name}_img_{i+1}", img_remote_base, b_list))
        if rule_rels:
            stream_jobs.append((f"{b_name}_rules", b_remote, rule_rels))
        if stream_jobs:
            with ThreadPoolExecutor(max_workers=min(pull_streams, len(stream_jobs))) as ex:
                for fut in as_completed([ex.submit(pull_tar_from_root, lbl, rbase, rels, stage_dir) for lbl, rbase, rels in stream_jobs]):
                    print(fut.result(), flush=True)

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

    # 本机 macOS PingFang SC 增量渲染色卡 + 规则 + 门禁校验
    if cats_arg:
        for st in ("colors", "rules"):
            run_uv_distill([
                "distill-dynamic",
                "--input-dir", str(pool_core),
                "--out-dir", str(out_root),
                "--categories", cats_arg,
                "--scan-preset", "curated",
                "--step", st,
            ])
    val_proc = run_uv_distill(["validate-dynamic", "--out-dir", str(out_root)], capture=True)
    val_obj = json.loads(val_proc.stdout)
    status = val_obj.get("status", "FAIL")
    print(f"[STREAM_SYNC_OK] [{ssh_host}] 第 {b_idx}/{b_tot} 批 ({cats_arg}) 已增量回传本机 ({len(delta_files)} 图) 并验收={status} (下载 {dl_info['dl_elapsed']:.1f}s + 落盘验收 {time.time()-t0:.1f}s)", flush=True)
    if status != "PASS":
        raise RuntimeError(f"validate-dynamic failed after batch {b_name}: {val_obj.get('errors')}")

    # 拉回且本机 PASS 后自动清理云端本批快照与已洗原图（绝不占空间）
    if clean_remote:
        rm_cmds = [f"rm -rf '{b_remote}'"]
        for c in b_cats:
            c_fs = str(c).replace("/", "_").replace("'", "'\\''")
            rm_cmds.append(f"rm -rf '/root/autodl-tmp/curated_batch/input/{c_fs}'")
        run_ssh(" && ".join(rm_cmds))
        print(f"  [REMOTE_CLEAN] 已清空云端快照与原图目录: {b_name} ({cats_arg})", flush=True)

    if auto_archive and b_cats:
        cleaned_dir = pool_root / "已经清洗"
        cleaned_dir.mkdir(parents=True, exist_ok=True)
        for c in b_cats:
            src_c = pool_core / str(c).replace("/", "_")
            dst_c = cleaned_dir / str(c).replace("/", "_")
            if src_c.is_dir() and not dst_c.exists():
                shutil.move(str(src_c), str(dst_c))
                print(f"  [AUTO_ARCHIVE] 已归档已清洗类目 -> {dst_c}", flush=True)

pulled: set[str] = set()
remote_ec = None
with ThreadPoolExecutor(max_workers=2) as dl_pool, ThreadPoolExecutor(max_workers=1) as fin_pool:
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
        time.sleep(8)

    if remote_ec != "0":
        tail_log = run_ssh("tail -n 60 /root/autodl-tmp/logs/curated_batch.log || true")
        print(tail_log, file=sys.stderr)
        raise SystemExit(f"[ERR] 云端微批任务异常退出: exitcode={remote_ec}")

    for bn, dfut in pending_dl:
        dl_info = dfut.result()
        pending_fin.append((bn, fin_pool.submit(finalize_staged_batch, dl_info)))
    for bn, ffut in pending_fin:
        ffut.result()
STREAM_PULL_PY

echo "=== [5/5] 终验全库 validate-dynamic & 清理隐藏残留 ==="
find "${OUT_ROOT}" \( -name '._*' -o -name '.DS_Store' \) -delete || true
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
  validate-dynamic --out-dir "${OUT_ROOT}"

if [[ "${AUTO_SHUTDOWN_REMOTE}" == "1" ]]; then
  echo "[AUTO_SHUTDOWN_REMOTE=1] [${SSH_HOST}] 全部批次已回传且终验 PASS，正在关停远端实例省费..."
  ssh "${SSH_EXTRA_OPTS[@]}" "${SSH_HOST}" "shutdown -h now" || true
fi
