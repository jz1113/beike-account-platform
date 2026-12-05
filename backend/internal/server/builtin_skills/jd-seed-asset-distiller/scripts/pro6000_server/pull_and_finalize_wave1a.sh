#!/usr/bin/env bash
set -euo pipefail

# 一键无 GPU 拉回与终验脚本（配合 AutoDL「无卡模式开机」使用，仅需几分钱即可安全拉回云端已产出的全套资产）：
# 1) 可选更新 ~/.ssh/config 中 Host autodl-h3 的新 SSH 端口号
# 2) 4 路并发高速 tar 流下行拉回云端已完成的：
#    - 冲锋衣裤 309 张闭合修复线稿
#    - 卫衣_套头衫 112 张新闭合线稿 + 65 张新空镜
#    - 户外照明 12 张新闭合线稿 + 13 张新空镜
#    - cards + manifest + pose_index.json
#    (严禁使用 --delete，保护本地已有 354 张冲锋衣裤真实空镜)
# 3) 本机纯 CPU 重建合并 env_index.json，并跑 macOS PingFang SC 色卡 (colors)、规则 (rules) 与 validate-dynamic 终验
#
# 用法：bash pull_and_finalize_wave1a.sh [可选新SSH端口号]

NEW_PORT="${1:-}"
OUT_ROOT="${OUT_ROOT:-/Volumes/H/运动户外_精品资产库}"
OUT_PACK="${OUT_ROOT}/03_system_assets_pack"
POOL_CORE="/Volumes/H/运动户外_精品池/在产类目"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SKILL_SCRIPTS_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REMOTE_PACK="/root/autodl-tmp/curated_batch/out/03_system_assets_pack"

if [[ -n "${NEW_PORT}" ]]; then
  python3 - "${NEW_PORT}" <<'PY'
import re, sys
from pathlib import Path

new_port = sys.argv[1].strip()
assert new_port.isdigit(), f"Invalid port: {new_port}"
cfg_p = Path.home() / ".ssh" / "config"
txt = cfg_p.read_text(encoding="utf-8")
pattern = re.compile(r"(Host\s+autodl-h3\b[\s\S]*?)(?=\nHost\s+|\Z)")
m = pattern.search(txt)
assert m, "Host autodl-h3 block not found in ~/.ssh/config"
block = m.group(1)
if re.search(r"^\s*Port\s+\d+", block, flags=re.M):
    new_block = re.sub(r"^(\s*Port\s+)\d+", rf"\g<1>{new_port}", block, count=1, flags=re.M)
else:
    new_block = block.rstrip() + f"\n    Port {new_port}\n"
cfg_p.write_text(txt[:m.start()] + new_block + txt[m.end():], encoding="utf-8")
print(f"[INFO] Updated ~/.ssh/config Host autodl-h3 Port -> {new_port}")
PY
fi

echo "=== [1/4] 多路并发高速 tar 流拉回云端已产出资产（保护本地 354 张冲锋衣裤空镜） ==="
python3 - "${OUT_PACK}" "${REMOTE_PACK}" <<'PY'
import subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path

out_pack = Path(sys.argv[1])
remote_pack = sys.argv[2]

r = subprocess.run(
    ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "autodl-h3", f"ls -1 {remote_pack}/env_sheets/卫衣_套头衫"],
    capture_output=True, text=True, check=True,
)
sweat_subs = [f"env_sheets/卫衣_套头衫/{x.strip()}" for x in r.stdout.splitlines() if x.strip()]
mid = max(1, len(sweat_subs) // 2)
streams = [
    ("poses_and_cards", ["pose_singles/pose_index.json", "pose_singles/冲锋衣裤", "pose_singles/卫衣_套头衫", "pose_singles/户外照明", "cards", "asset_pack_manifest.json"]),
    ("env_lighting", ["env_sheets/户外照明"]),
    ("env_sweat_a", sweat_subs[:mid]),
    ("env_sweat_b", sweat_subs[mid:]),
]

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

echo "=== [2/4] 本机纯 CPU 合并重建完整 env_index.json（含冲锋衣裤 354 + 卫衣_套头衫 + 户外照明） ==="
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 - "${OUT_ROOT}" "${SKILL_SCRIPTS_DIR}" <<'PY'
import json, sys
from pathlib import Path

out_root = Path(sys.argv[1])
scripts_dir = Path(sys.argv[2])
sys.path.insert(0, str(scripts_dir))
import dynamic_distiller as dd

pack_dir = out_root / dd.PACK_DIR_NAME
env_dir = pack_dir / "env_sheets"
prev_idx = json.loads((env_dir / "env_index.json").read_text(encoding="utf-8"))
preserved = [x for x in prev_idx if str(x.get("cat_l3") or x.get("cate3") or "").strip() not in ("卫衣/套头衫", "卫衣_套头衫", "户外照明")]

raw_new = []
for cat_dir_name in ("卫衣_套头衫", "户外照明"):
    cdir = env_dir / cat_dir_name
    if not cdir.is_dir():
        continue
    for jp in sorted(cdir.rglob("*.json")):
        jpg = jp.with_suffix(".jpg")
        if not jpg.is_file() or jpg.stat().st_size == 0:
            continue
        item = json.loads(jp.read_text(encoding="utf-8"))
        item["_local_png_path"] = str(jpg)
        raw_new.append(item)

posts = json.loads(Path("/Volumes/H/运动户外_精品池/.distill_cache/v40_scanned_posts_curated_quota.json").read_text(encoding="utf-8"))
cat_map = dd._build_category_order_map(posts)
envs, rep = dd._rebuild_homogeneous_env_groups(
    pack_dir=pack_dir,
    raw_items=preserved + raw_new,
    cat_map=cat_map,
    min_group_views=4,
    only_cats=["户外照明", "卫衣_套头衫"],
)
print("REBUILD_ENV_OK:", json.dumps(rep, ensure_ascii=False), "total_envs:", len(envs))
PY

echo "=== [3/4] 本机 macOS PingFang SC 渲染色卡 (colors) 与规则 (rules) ==="
mkdir -p "${POOL_CORE}/.distill_cache"
if [[ ! -f "${POOL_CORE}/.distill_cache/v40_scanned_posts_curated_quota.json" ]]; then
  cp -f "/Volumes/H/运动户外_精品池/.distill_cache/v40_scanned_posts_curated_quota.json" "${POOL_CORE}/.distill_cache/"
fi
for st in colors rules; do
  /Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
    "${SKILL_SCRIPTS_DIR}/distiller_tool.py" distill-dynamic \
    --input-dir "${POOL_CORE}" \
    --out-dir "${OUT_ROOT}" \
    --categories "户外照明,卫衣_套头衫" \
    --scan-preset curated \
    --step "${st}"
done

echo "=== [4/4] 终验 validate-dynamic ==="
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  "${SKILL_SCRIPTS_DIR}/distiller_tool.py" \
  validate-dynamic --out-dir "${OUT_ROOT}"
