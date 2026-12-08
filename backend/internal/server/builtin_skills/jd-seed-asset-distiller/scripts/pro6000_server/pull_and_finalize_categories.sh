#!/usr/bin/env bash
set -euo pipefail

# 边跑边拉 · 增量高速拉回并本地终验任意已完工类目（绝不改动原库或 novel.db）
# 用法：
#   bash pull_and_finalize_categories.sh "运动长裤"
#   bash pull_and_finalize_categories.sh "运动长裤,户外照明"

CATS_ARG="${1:?请传入要拉回的云端目录名，如 \"运动长裤\" 或 \"运动长裤,户外照明\"}"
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
SSH_HOST="${SSH_HOST:-autodl-h3}"
SSH_CONFIG_FILE="${SSH_CONFIG_FILE:-}"
PULL_STREAMS="${PULL_STREAMS:-8}"
if [[ -d "${OUT_ROOT}/动作" || -f "${OUT_ROOT}/规则/资产清单.json" ]]; then
  OUT_PACK="${OUT_ROOT}"
  REMOTE_PACK="/root/autodl-tmp/curated_batch/out"
  IS_ZH_PACK=1
else
  OUT_PACK="${OUT_ROOT}/03_system_assets_pack"
  REMOTE_PACK="/root/autodl-tmp/curated_batch/out/03_system_assets_pack"
  IS_ZH_PACK=0
fi
POOL_CORE="${INPUT_DIR:-${POOL_CORE:-/Volumes/H/运动户外_优质}}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_SCRIPTS_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
UV_BIN="${UV_BIN:-$(command -v uv || echo "${HOME}/.local/bin/uv")}"

echo "=== [1/4] ${PULL_STREAMS} 路 aes128-gcm 并发 tar 流增量拉回已完工批次 (v7.0 全子目录支持): ${CATS_ARG} ==="
python3 - "${OUT_PACK}" "${REMOTE_PACK}" "${CATS_ARG}" "${IS_ZH_PACK}" "${SSH_HOST}" "${SSH_CONFIG_FILE}" "${PULL_STREAMS}" <<'PY'
import json, re, shutil, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

out_pack = Path(sys.argv[1])
remote_pack = sys.argv[2]
raw_cats = [x.strip() for x in re.split(r"[,，\s]+", sys.argv[3]) if x.strip()]
is_zh_pack = sys.argv[4] == "1"
ssh_host = sys.argv[5]
ssh_cfg = sys.argv[6]
pull_streams = max(1, min(16, int(sys.argv[7] or 8)))
assert raw_cats, "Empty categories list"

def _ssh_opts(stream_mode: bool) -> list[str]:
    cmd = [
        "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=20",
        "-o", "ServerAliveInterval=20", "-o", "ServerAliveCountMax=10",
        "-c", "aes128-gcm@openssh.com",
    ]
    if stream_mode:
        cmd += ["-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "Compression=no"]
    if ssh_cfg and Path(ssh_cfg).is_file():
        cmd += ["-F", ssh_cfg]
    cmd.append(ssh_host)
    return cmd

def pull_list(name: str, rels: list[str]) -> str:
    t0 = time.time()
    manifest_txt = "\n".join(rels) + "\n"
    p_ssh = subprocess.Popen(
        _ssh_opts(True) + [f"tar -cf - -C '{remote_pack}' -T -"],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    p_tar = subprocess.Popen(
        ["tar", "-xf", "-", "-C", str(out_pack)],
        stdin=p_ssh.stdout, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    assert p_ssh.stdin is not None
    p_ssh.stdin.write(manifest_txt.encode("utf-8"))
    p_ssh.stdin.close()
    if p_ssh.stdout:
        p_ssh.stdout.close()
    _, err_t = p_tar.communicate()
    _, err_s = p_ssh.communicate()
    if p_ssh.returncode != 0 or p_tar.returncode != 0:
        raise RuntimeError(f"{name} failed: ssh={p_ssh.returncode} ({err_s.decode()}) tar={p_tar.returncode} ({err_t.decode()})")
    return f"  [OK] {name} ({len(rels)} files) in {time.time()-t0:.1f}s"

if is_zh_pack:
    # 对比远端与本机 (size) 差异，递归 os.walk 全量子目录（兼容 v7.0 分层与 v6.2 扁平）
    probe_py = (
        "import json, os; r=" + repr(remote_pack) + "; out={}; "
        "[out.update({os.path.relpath(os.path.join(dp,fn), r): os.path.getsize(os.path.join(dp,fn))}) "
        "for d in ('动作','场景','色卡') if os.path.isdir(os.path.join(r,d)) "
        "for dp,_,fns in os.walk(os.path.join(r,d)) "
        "for fn in fns if not fn.startswith('.')]; "
        "print(json.dumps(out, ensure_ascii=False))"
    )
    chk = subprocess.run(
        _ssh_opts(False) + ["/root/miniconda3/bin/python3 -c " + json.dumps(probe_py)],
        capture_output=True, text=True, check=True,
    )
    remote_sizes = json.loads(chk.stdout or "{}")
    delta_media: list[str] = []
    for rel, rsz in sorted(remote_sizes.items()):
        lp = out_pack / rel
        if (not lp.is_file()) or (lp.stat().st_size != int(rsz)):
            delta_media.append(rel)

    streams: list[tuple[str, list[str]]] = [("zh_rules", ["规则"])]
    if delta_media:
        buckets: list[list[str]] = [[] for _ in range(pull_streams)]
        for i, rel in enumerate(delta_media):
            buckets[i % pull_streams].append(rel)
        for idx_b, b_list in enumerate(buckets):
            if b_list:
                streams.append((f"zh_media_{idx_b+1}", b_list))
    with ThreadPoolExecutor(max_workers=min(pull_streams + 1, len(streams))) as ex:
        for fut in as_completed([ex.submit(pull_list, n, rels) for n, rels in streams]):
            print(fut.result(), flush=True)
else:
    streams = [("cards_manifest", ["cards", "asset_pack_manifest.json"])]
    pose_rels: list[str] = []
    env_rels = []
    for cat_dir in raw_cats:
        if cat_dir == "冲锋衣裤":
            pose_rels.append(f"pose_singles/{cat_dir}")
            continue
        shutil.rmtree(out_pack / "pose_singles" / cat_dir, ignore_errors=True)
        shutil.rmtree(out_pack / "env_sheets" / cat_dir, ignore_errors=True)
        chk_pose = subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "autodl-h3",
             f"ls -d {remote_pack}/pose_singles/{cat_dir} 2>/dev/null || true"],
            capture_output=True, text=True, check=True,
        )
        for line in chk_pose.stdout.splitlines():
            if line.strip():
                pose_rels.append(line.strip().replace(f"{remote_pack}/", ""))
        chk_env = subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "autodl-h3",
             f"ls -1d {remote_pack}/env_sheets/{cat_dir}/*/ 2>/dev/null || true"],
            capture_output=True, text=True, check=True,
        )
        for line in chk_env.stdout.splitlines():
            rel = line.strip().rstrip("/").replace(f"{remote_pack}/", "")
            if rel:
                env_rels.append(rel)

    if pose_rels:
        streams.append(("poses", pose_rels))
    if env_rels:
        buckets = [[], [], [], []]
        for i, r in enumerate(env_rels):
            buckets[i % 4].append(r)
        for b_idx, b_list in enumerate(buckets):
            if b_list:
                streams.append((f"envs_{b_idx+1}", b_list))

    def pull_one(name: str, rels: list[str]) -> str:
        t0 = time.time()
        quoted = " ".join(f'"{x}"' for x in rels)
        p_ssh = subprocess.Popen(
            ["ssh", "-o", "BatchMode=yes", "-o", "ServerAliveInterval=20", "-o", "ServerAliveCountMax=10",
             "autodl-h3", f"tar -cf - -C {remote_pack} {quoted}"],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        p_tar = subprocess.Popen(
            ["tar", "-xf", "-", "-C", str(out_pack)],
            stdin=p_ssh.stdout, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        if p_ssh.stdout:
            p_ssh.stdout.close()
        _, err_t = p_tar.communicate()
        _, err_s = p_ssh.communicate()
        if p_ssh.returncode != 0 or p_tar.returncode != 0:
            raise RuntimeError(f"{name} failed: ssh={p_ssh.returncode} ({err_s.decode()}) tar={p_tar.returncode} ({err_t.decode()})")
        return f"  [OK] {name} in {time.time()-t0:.1f}s"

    with ThreadPoolExecutor(max_workers=4) as ex:
        for fut in as_completed([ex.submit(pull_one, n, rels) for n, rels in streams]):
            print(fut.result(), flush=True)
PY

if [[ "${IS_ZH_PACK}" == "0" ]]; then
  ln -sfn "03_system_assets_pack" "${OUT_ROOT}/system_assets_pack"

  echo "=== [2/4] 旧版包本机合并重建 pose_index 与 env_index ==="
  "${UV_BIN}" run --with pillow --with numpy python3 - "${OUT_ROOT}" "${SKILL_SCRIPTS_DIR}" "${CATS_ARG}" <<'PY'
import json, re, sys
from pathlib import Path

out_root = Path(sys.argv[1])
scripts_dir = Path(sys.argv[2])
target_cats = [x.strip() for x in re.split(r"[,，\s]+", sys.argv[3]) if x.strip()]
sys.path.insert(0, str(scripts_dir))
import dynamic_distiller as dd
import v4_common

_, pack_dir, is_zh_pack = dd._resolve_pack_layout(out_root, for_write=False)
p_info = dd._pack_paths(pack_dir, is_zh=is_zh_pack)
posts = []
for cp_cand in (
    out_root / ".distill_cache" / "v40_scanned_posts_curated_quota.json",
    Path("/Volumes/H/运动户外_精品池/.distill_cache/v40_scanned_posts_curated_quota.json"),
):
    if cp_cand.is_file():
        posts = json.loads(cp_cand.read_text(encoding="utf-8"))
        break
cat_map = dd._build_category_order_map(posts)

mf_path = dd._pick_existing_path(p_info["manifest_file"], p_info["manifest_file_legacy"])
mf_obj = json.loads(mf_path.read_text(encoding="utf-8")) if mf_path.is_file() else {}
is_v6 = str(mf_obj.get("schema_version") or "").startswith("6.") or str(mf_obj.get("taxonomy_mode") or "") == "5_pose_pools_x_3_dim_envs"
ltag_norm_map = {
    "shade_dappled": "forest_shade",
    "overcast_soft": "overcast_day",
    "golden_hour": "golden_side",
}

def _infer_v6_pose_pool(obj: dict) -> str:
    cur = str(obj.get("pose_pool") or "").strip().upper()
    if cur in ("WEAR_FULL", "WEAR_UPPER", "WEAR_FOOT", "STILL_PAIR", "STILL_ITEM"):
        return cur
    pm = str(obj.get("product_mode") or "").lower()
    bz = str(obj.get("body_zone") or "").lower()
    pl = str(obj.get("placement") or "").lower()
    sc = str(obj.get("shot_scale") or "").upper()
    sl = str(obj.get("slot") or "").upper()
    txt = f"{obj.get('title', '')} {obj.get('action_prompt_cn', '')} {obj.get('cat_l3', '')}"
    if pm == "object" or bz == "object" or pl == "flatlay":
        return "STILL_PAIR" if re.search(r"鞋|靴|跑鞋|板鞋", txt) else "STILL_ITEM"
    if bz == "footwear" or sc == "LOW_ANGLE_SHOE":
        return "WEAR_FOOT"
    if sl == "HALF_BODY" or sc in ("CHEST_HALF", "HEAD_CLOSEUP", "MACRO_DETAIL", "HAND_DETAIL", "THREE_QUARTER"):
        return "WEAR_UPPER"
    return "WEAR_FULL"

# 1) Rebuild pose_index.json cleanly from all local valid pose_singles sidecars
pose_dir = pack_dir / "pose_singles"
pose_items: list[tuple[tuple[int, str, int], Path, Path, dict]] = []
max_pose_num = 0
for jp in sorted(pose_dir.rglob("*.json")):
    if jp.name == "pose_index.json" or jp.name.startswith("._"):
        continue
    jpg = jp.with_suffix(".jpg")
    if not jpg.is_file() or jpg.stat().st_size <= 0:
        continue
    obj = json.loads(jp.read_text(encoding="utf-8"))
    m_id = re.match(r"^pose-(\d+)$", str(obj.get("id") or ""))
    if m_id:
        max_pose_num = max(max_pose_num, int(m_id.group(1)))
    c3 = str(obj.get("cat_l3") or obj.get("cate3") or "").strip()
    order, cfs, _ = dd._extract_cat_sort_meta({"cat_l3": c3}, cat_map)
    m_seq = re.search(r"_(\d+)$", jp.stem)
    seq_n = int(m_seq.group(1)) if m_seq else 0
    pose_items.append(((order, cfs, seq_n), jpg, jp, obj))

pose_items.sort(key=lambda t: t[0])
pose_index_list = []
next_pose_num = max_pose_num
for idx, (_, jpg, jp, obj) in enumerate(pose_items, 1):
    if is_v6 and re.match(r"^pose-\d{3,}$", str(obj.get("id") or "")):
        pid = str(obj["id"])
    elif is_v6:
        next_pose_num += 1
        pid = f"pose-{next_pose_num:03d}"
    else:
        pid = f"pose-{idx:03d}"
    obj["id"] = pid
    if is_v6:
        obj["asset_uid"] = f"pose:{pid}"
        obj["file_path"] = jpg.relative_to(pack_dir).as_posix()
        obj.pop("file_url", None)
        obj.pop("object_key", None)
        obj["pose_pool"] = _infer_v6_pose_pool(obj)
        obj.setdefault("asset_status", "active")
        obj.setdefault("adjust_note", "")
        obj.setdefault("pass_count", 0)
        obj.setdefault("excellent_count", 0)
        obj.setdefault("reject_count", 0)
        obj.setdefault("single_delete_count", 0)
        if "requires_seating" not in obj:
            obj["requires_seating"] = (str(obj.get("shot_scale") or "").upper() == "SEATED_FULL" or str(obj.get("placement") or "") == "wear_seat")
    v4_common.save_json_atomic(jp, obj)
    pose_index_list.append(obj)
if not is_zh_pack:
    v4_common.save_json_atomic(pose_dir / "pose_index.json", pose_index_list)
else:
    v4_common.save_json_atomic(p_info["pose_index"], pose_index_list)
print(f"REBUILD_POSE_OK: total_poses={len(pose_index_list)}")

# 2) Rebuild env_index.json cleanly from actual disk sidecars per <cat_dir>/<set_dir> (zero cross-category collision, zero stale entries)
env_dir = pack_dir / "env_sheets"
dir_to_cat = {cdir: c3 for c3, (_, _, cdir) in cat_map.items()}
dir_to_cat.update({
    "冲锋衣裤": "冲锋衣裤",
    "卫衣_套头衫": "卫衣/套头衫",
    "户外照明": "户外照明",
    "户外配饰": "户外配饰",
    "羽绒服_棉服": "羽绒服/棉服",
    "运动夹克_风衣": "运动夹克/风衣",
    "其它运动休闲鞋": "其它运动休闲鞋",
    "跑步鞋": "跑步鞋",
    "运动板鞋": "运动板鞋",
    "运动羽绒服": "运动羽绒服",
    "运动长裤": "运动长裤",
})
if is_v6:
    banned_keys = ("_local_png_path", "_out_png_path", "_group_key", "_src_scale", "_was_flatlay_dir",
                   "seq", "total_views_in_group", "slot",
                   "source_shot_scale", "source_person_area_ratio", "relative_path", "photographer_v2_env",
                   "file_url", "object_key")
else:
    banned_keys = ("_local_png_path", "_out_png_path", "_group_key", "_src_scale", "_was_flatlay_dir",
                   "seq", "asset_uid", "scene_group_id", "total_views_in_group", "slot",
                   "source_shot_scale", "source_person_area_ratio", "file_path", "relative_path", "photographer_v2_env")

cat_dirs = [d for d in env_dir.iterdir() if d.is_dir() and not d.name.startswith(".")]
cat_dirs.sort(key=lambda d: (cat_map.get(dir_to_cat.get(d.name, d.name), (999, d.name, d.name))[0], d.name))

from collections import Counter
existing_gids: set[str] = set()
max_grp_num = 0
for cdir in cat_dirs:
    for jp in cdir.rglob("*.json"):
        if jp.name.startswith("._"):
            continue
        try:
            o = json.loads(jp.read_text(encoding="utf-8"))
            mg = re.match(r"^env-(\d+)$", str(o.get("group_id") or o.get("scene_group_id") or ""))
            if mg:
                existing_gids.add(mg.group(0))
                max_grp_num = max(max_grp_num, int(mg.group(1)))
        except Exception:
            pass

env_index_list = []
grp_seq = 0
next_grp_num = max_grp_num
for cdir in cat_dirs:
    c3 = dir_to_cat.get(cdir.name, cdir.name)
    set_dirs = [sd for sd in cdir.iterdir() if sd.is_dir() and not sd.name.startswith(".")]
    set_dirs.sort(key=lambda sd: (1 if "_平铺_" in sd.name else 0, v4_common.natural_sort_key(sd.name)))
    for sd in set_dirs:
        pairs = []
        for jpg in sorted(sd.glob("*.jpg"), key=lambda p: v4_common.natural_sort_key(p.stem)):
            if jpg.name.startswith("._") or jpg.stat().st_size <= 0:
                continue
            jp = jpg.with_suffix(".json")
            obj = json.loads(jp.read_text(encoding="utf-8")) if jp.is_file() else {}
            pairs.append((jpg, jp, obj))
        if not pairs:
            continue
        grp_seq += 1
        cand_gids = [str(o.get("group_id") or o.get("scene_group_id") or "") for _, _, o in pairs if re.match(r"^env-\d{3,}$", str(o.get("group_id") or o.get("scene_group_id") or ""))]
        if is_v6 and cand_gids:
            gid = Counter(cand_gids).most_common(1)[0][0]
        elif is_v6:
            next_grp_num += 1
            gid = f"env-{next_grp_num:03d}"
        else:
            gid = f"env-{grp_seq:03d}"
        total_v = len(pairs)
        env_var = "single" if total_v < 4 else "multi_angle"
        ltag_votes = Counter(ltag_norm_map.get(str(o.get("lighting_tag") or "overcast_day").strip().lower(), str(o.get("lighting_tag") or "overcast_day").strip().lower()) for _, _, o in pairs)
        grp_ltag = ltag_votes.most_common(1)[0][0] if ltag_votes else "overcast_day"
        indoor_votes = Counter(bool(o.get("is_indoor")) for _, _, o in pairs)
        grp_indoor = indoor_votes.most_common(1)[0][0]
        is_flat = ("_平铺_" in sd.name) or any(str(o.get("placement") or "") == "flatlay" for _, _, o in pairs)
        for v_idx, (jpg, jp, obj) in enumerate(pairs, 1):
            for bk in banned_keys:
                obj.pop(bk, None)
            eid = f"{gid}-{v_idx:02d}"
            obj["id"] = eid
            obj["group_id"] = gid
            obj["view_index"] = v_idx
            obj["total_views"] = total_v
            obj["cat_l3"] = c3
            obj["env_variant"] = env_var
            obj["lighting_tag"] = grp_ltag
            obj["is_indoor"] = grp_indoor
            if is_flat:
                obj["placement"] = "flatlay"
            if is_v6:
                obj["scene_group_id"] = gid
                obj["asset_uid"] = f"env:{eid}"
                obj["file_path"] = jpg.relative_to(pack_dir).as_posix()
                obj.setdefault("scene_usage", "still" if (is_flat or str(obj.get("product_mode") or "") == "object") else "human")
                obj.setdefault("space_env", "indoor" if grp_indoor else "outdoor")
                obj.setdefault("season_tag", "all_season")
                obj.setdefault("asset_status", "active")
                obj.setdefault("adjust_note", "")
                obj.setdefault("pass_count", 0)
                obj.setdefault("excellent_count", 0)
                obj.setdefault("reject_count", 0)
                obj.setdefault("single_delete_count", 0)
            v4_common.save_json_atomic(jp, obj)
            jp.with_suffix(".txt").unlink(missing_ok=True)
            env_index_list.append(obj)

v4_common.save_json_atomic(p_info["env_index"] if is_zh_pack else (env_dir / "env_index.json"), env_index_list)
dd._ensure_lighting_rules_cover_envs(pack_dir, env_index_list)
print(f"REBUILD_ENV_OK: groups={grp_seq}, total_envs={len(env_index_list)}")
PY
else
  echo "=== [2/4] v6.2/v7.0 中文纯图结构，跳过旧版 sidecar 重建（规则/*.json 已增量对齐） ==="
fi

echo "=== [3/4] 本机 macOS PingFang SC 增量渲染色卡 (colors) 与规则 (rules)（输入原目录绝对只读） ==="
for st in colors rules; do
  if python3 -c "import PIL, numpy" >/dev/null 2>&1; then
    python3 -B "${SKILL_SCRIPTS_DIR}/distiller_tool.py" distill-dynamic \
      --input-dir "${POOL_CORE}" \
      --out-dir "${OUT_ROOT}" \
      --categories "${CATS_ARG}" \
      --scan-preset curated \
      --step "${st}"
  else
    "${UV_BIN}" run --with pillow --with numpy python3 -B \
      "${SKILL_SCRIPTS_DIR}/distiller_tool.py" distill-dynamic \
      --input-dir "${POOL_CORE}" \
      --out-dir "${OUT_ROOT}" \
      --categories "${CATS_ARG}" \
      --scan-preset curated \
      --step "${st}"
  fi
done

echo "=== [4/4] 终验 validate-dynamic ==="
if python3 -c "import PIL, numpy" >/dev/null 2>&1; then
  python3 -B "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
    validate-dynamic --out-dir "${OUT_ROOT}"
else
  "${UV_BIN}" run --with pillow --with numpy python3 -B \
    "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
    validate-dynamic --out-dir "${OUT_ROOT}"
fi
