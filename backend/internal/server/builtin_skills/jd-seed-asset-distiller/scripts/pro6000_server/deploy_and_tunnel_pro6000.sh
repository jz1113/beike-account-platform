#!/usr/bin/env bash
set -euo pipefail

# 开机后一键同步新版 fast_vision_server.py、重启远端 :6006 并拉起本地隧道
# 用法：bash deploy_and_tunnel_pro6000.sh [可选新SSH端口号]

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NEW_PORT="${1:-}"

if [[ -n "$NEW_PORT" ]]; then
  python3 - "$NEW_PORT" <<'PY'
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

echo "[1/4] Checking SSH connection to autodl-h3 ..."
ssh -o BatchMode=yes -o ConnectTimeout=10 autodl-h3 "echo SSH_OK && nvidia-smi --query-gpu=name,memory.used,memory.total --format=csv,noheader"

echo "[2/4] Uploading fast_vision_server.py and start_fast_vision_6006.sh ..."
scp -o ConnectTimeout=15 \
  "${SCRIPT_DIR}/fast_vision_server.py" \
  "${SCRIPT_DIR}/start_fast_vision_6006.sh" \
  autodl-h3:/root/autodl-tmp/fast_distill/

echo "[3/4] Restarting remote :6006 service ..."
ssh -o BatchMode=yes -o ConnectTimeout=15 autodl-h3 "bash /root/autodl-tmp/fast_distill/start_fast_vision_6006.sh"

echo "[4/4] Opening local 127.0.0.1:6006 SSH tunnel ..."
pkill -f "[s]sh.*127.0.0.1:6006:127.0.0.1:6006" || true
sleep 1
ssh -f -o ExitOnForwardFailure=yes -o ServerAliveInterval=30 -N -L 127.0.0.1:6006:127.0.0.1:6006 autodl-h3

python3 - <<'PY'
import json, time, urllib.request
for _ in range(15):
    try:
        with urllib.request.urlopen("http://127.0.0.1:6006/health", timeout=5) as r:
            data = json.loads(r.read().decode("utf-8"))
        print("[READY] Local tunnel http://127.0.0.1:6006/health ->", json.dumps(data, ensure_ascii=False))
        break
    except Exception:
        time.sleep(1.0)
else:
    raise SystemExit("[ERR] Tunnel /health check failed")
PY
