#!/usr/bin/env bash
set -euo pipefail

# 边跑边拉 · 增量高速拉回并本地终验任意已完工类目（绝不改动原库或 novel.db）
# 用法：
#   bash pull_and_finalize_categories.sh "运动长裤"
#   bash pull_and_finalize_categories.sh "运动长裤,户外照明"

CATS_ARG="${1:?请传入要拉回的云端目录名，如 \"运动长裤\" 或 \"运动长裤,户外照明\"}"
OUT_ROOT="${OUT_ROOT:-/Volumes/H/运动户外_精品资产库}"
OUT_PACK="${OUT_ROOT}/03_system_assets_pack"
POOL_CORE="/Volumes/H/运动户外_精品池/在产类目"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_SCRIPTS_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REMOTE_PACK="/root/autodl-tmp/curated_batch/out/03_system_assets_pack"

echo "=== [1/4] 并发 tar 流增量拉回已完工类目: ${CATS_ARG} ==="
python3 - "${OUT_PACK}" "${REMOTE_PACK}" "${CATS_ARG}" <<'PY'
import re, shutil, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

out_pack = Path(sys.argv[1])
remote_pack = sys.argv[2]
raw_cats = [x.strip() for x in re.split(r"[,，\s]+", sys.argv[3]) if x.strip()]
assert raw_cats, "Empty categories list"

streams: list[tuple[str, list[str]]] = [("cards_manifest", ["cards", "asset_pack_manifest.json"])]
pose_rels: list[str] = []
env_rels: list[str] = []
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
    # 将所有空镜子文件夹均分进 4 路并发 tar 流，绕开单路 SSH 网关限速
    buckets: list[list[str]] = [[], [], [], []]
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

ln -sfn "03_system_assets_pack" "${OUT_ROOT}/system_assets_pack"

echo "=== [2/4] 本机纯 CPU 合并重建 pose_index.json 与 env_index.json（全局去重编号） ==="
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 - "${OUT_ROOT}" "${SKILL_SCRIPTS_DIR}" "${CATS_ARG}" <<'PY'
import json, re, sys
from pathlib import Path

out_root = Path(sys.argv[1])
scripts_dir = Path(sys.argv[2])
target_cats = [x.strip() for x in re.split(r"[,，\s]+", sys.argv[3]) if x.strip()]
sys.path.insert(0, str(scripts_dir))
import dynamic_distiller as dd
import v4_common

pack_dir = out_root / dd.PACK_DIR_NAME
posts = json.loads(Path("/Volumes/H/运动户外_精品池/.distill_cache/v40_scanned_posts_curated_quota.json").read_text(encoding="utf-8"))
cat_map = dd._build_category_order_map(posts)

# 1) Rebuild pose_index.json cleanly from all local valid pose_singles sidecars
pose_dir = pack_dir / "pose_singles"
pose_items: list[tuple[tuple[int, str, int], Path, dict]] = []
for jp in sorted(pose_dir.rglob("*.json")):
    if jp.name == "pose_index.json" or jp.name.startswith("._"):
        continue
    jpg = jp.with_suffix(".jpg")
    if not jpg.is_file() or jpg.stat().st_size <= 0:
        continue
    obj = json.loads(jp.read_text(encoding="utf-8"))
    c3 = str(obj.get("cat_l3") or obj.get("cate3") or "").strip()
    order, cfs, _ = dd._extract_cat_sort_meta({"cat_l3": c3}, cat_map)
    m_seq = re.search(r"_(\d+)$", jp.stem)
    seq_n = int(m_seq.group(1)) if m_seq else 0
    pose_items.append(((order, cfs, seq_n), jp, obj))

pose_items.sort(key=lambda t: t[0])
pose_index_list = []
for idx, (_, jp, obj) in enumerate(pose_items, 1):
    obj["id"] = f"pose-{idx:03d}"
    v4_common.save_json_atomic(jp, obj)
    pose_index_list.append(obj)
v4_common.save_json_atomic(pose_dir / "pose_index.json", pose_index_list)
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
banned_keys = ("_local_png_path", "_out_png_path", "_group_key", "_src_scale", "_was_flatlay_dir",
               "seq", "asset_uid", "scene_group_id", "total_views_in_group", "slot",
               "source_shot_scale", "source_person_area_ratio", "file_path", "relative_path", "photographer_v2_env")

cat_dirs = [d for d in env_dir.iterdir() if d.is_dir() and not d.name.startswith(".")]
cat_dirs.sort(key=lambda d: (cat_map.get(dir_to_cat.get(d.name, d.name), (999, d.name, d.name))[0], d.name))

from collections import Counter
env_index_list = []
grp_seq = 0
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
        gid = f"env-{grp_seq:03d}"
        total_v = len(pairs)
        env_var = "single" if total_v < 4 else "multi_angle"
        ltag_votes = Counter(str(o.get("lighting_tag") or "overcast_day").strip() for _, _, o in pairs)
        grp_ltag = ltag_votes.most_common(1)[0][0] if ltag_votes else "overcast_day"
        indoor_votes = Counter(bool(o.get("is_indoor")) for _, _, o in pairs)
        grp_indoor = indoor_votes.most_common(1)[0][0]
        is_flat = ("_平铺_" in sd.name) or any(str(o.get("placement") or "") == "flatlay" for _, _, o in pairs)
        for v_idx, (jpg, jp, obj) in enumerate(pairs, 1):
            for bk in banned_keys:
                obj.pop(bk, None)
            obj["id"] = f"{gid}-{v_idx:02d}"
            obj["group_id"] = gid
            obj["view_index"] = v_idx
            obj["total_views"] = total_v
            obj["cat_l3"] = c3
            obj["env_variant"] = env_var
            obj["lighting_tag"] = grp_ltag
            obj["is_indoor"] = grp_indoor
            if is_flat:
                obj["placement"] = "flatlay"
            v4_common.save_json_atomic(jp, obj)
            jp.with_suffix(".txt").unlink(missing_ok=True)
            env_index_list.append(obj)

v4_common.save_json_atomic(env_dir / "env_index.json", env_index_list)
dd._ensure_lighting_rules_cover_envs(pack_dir, env_index_list)
print(f"REBUILD_ENV_OK: groups={grp_seq}, total_envs={len(env_index_list)}")
PY

echo "=== [3/4] 本机 macOS PingFang SC 增量渲染色卡 (colors) 与规则 (rules) ==="
mkdir -p "${POOL_CORE}/.distill_cache"
if [[ ! -f "${POOL_CORE}/.distill_cache/v40_scanned_posts_curated_quota.json" ]]; then
  cp -f "/Volumes/H/运动户外_精品池/.distill_cache/v40_scanned_posts_curated_quota.json" "${POOL_CORE}/.distill_cache/"
fi
for st in colors rules; do
  /Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
    "${SKILL_SCRIPTS_DIR}/distiller_tool.py" distill-dynamic \
    --input-dir "${POOL_CORE}" \
    --out-dir "${OUT_ROOT}" \
    --categories "${CATS_ARG}" \
    --scan-preset curated \
    --step "${st}"
done

echo "=== [4/4] 终验 validate-dynamic ==="
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
  validate-dynamic --out-dir "${OUT_ROOT}"
