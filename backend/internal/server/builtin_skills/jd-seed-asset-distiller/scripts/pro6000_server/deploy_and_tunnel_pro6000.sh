#!/usr/bin/env bash
set -euo pipefail

# 开机后一键同步新版 fast_vision_server.py、重启远端 :6006（及可选 :6007 双实例）并拉起本地隧道
# 用法：bash deploy_and_tunnel_pro6000.sh [可选新SSH端口号]
# 可选环境变量：SSH_HOST=autodl-h3 LOCAL_PORT=6006 SSH_CONFIG_FILE=~/.ssh/config

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NEW_PORT="${1:-}"
SSH_HOST="${SSH_HOST:-autodl-h3}"
LOCAL_PORT="${LOCAL_PORT:-6006}"
LOCAL_PORT_2=$((LOCAL_PORT + 1))
SSH_OPTS=(-o BatchMode=yes -o ConnectTimeout=12 -o ServerAliveInterval=20 -o ServerAliveCountMax=6)
if [[ -n "${SSH_CONFIG_FILE:-}" && -f "${SSH_CONFIG_FILE}" ]]; then
  SSH_OPTS+=(-F "${SSH_CONFIG_FILE}")
fi

if [[ -n "$NEW_PORT" && "${SSH_HOST}" == "autodl-h3" ]]; then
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

echo "[1/4] Checking SSH connection to ${SSH_HOST} ..."
ssh "${SSH_OPTS[@]}" "${SSH_HOST}" "echo SSH_OK && nvidia-smi --query-gpu=name,memory.used,memory.total --format=csv,noheader"

echo "[2/4] Uploading fast_vision_server.py, start_fast_vision_6006.sh and setup_qwen_image21_pro6000.sh ..."
SCP_OPTS=(-o ConnectTimeout=15)
if [[ -n "${SSH_CONFIG_FILE:-}" && -f "${SSH_CONFIG_FILE}" ]]; then
  SCP_OPTS+=(-F "${SSH_CONFIG_FILE}")
fi
scp "${SCP_OPTS[@]}" \
  "${SCRIPT_DIR}/fast_vision_server.py" \
  "${SCRIPT_DIR}/start_fast_vision_6006.sh" \
  "${SCRIPT_DIR}/setup_qwen_image21_pro6000.sh" \
  "${SSH_HOST}:/root/autodl-tmp/fast_distill/"

echo "[3/4] Restarting remote :6006 (+ optional :6007) service ..."
ssh "${SSH_OPTS[@]}" "${SSH_HOST}" "bash /root/autodl-tmp/fast_distill/start_fast_vision_6006.sh"

echo "[4/4] Opening local 127.0.0.1:${LOCAL_PORT} SSH tunnel ..."
pkill -f "[s]sh.*127\.0\.0\.1:${LOCAL_PORT}:127\.0\.0\.1:6006" || true
pkill -f "[s]sh.*127\.0\.0\.1:${LOCAL_PORT_2}:127\.0\.0\.1:6007" || true
sleep 1
ssh "${SSH_OPTS[@]}" -f -o ExitOnForwardFailure=yes -N -L "127.0.0.1:${LOCAL_PORT}:127.0.0.1:6006" "${SSH_HOST}"

if ssh "${SSH_OPTS[@]}" "${SSH_HOST}" "curl -s -f http://127.0.0.1:6007/health >/dev/null 2>&1"; then
  ssh "${SSH_OPTS[@]}" -f -o ExitOnForwardFailure=yes -N -L "127.0.0.1:${LOCAL_PORT_2}:127.0.0.1:6007" "${SSH_HOST}" || true
fi

python3 - "${LOCAL_PORT}" "${LOCAL_PORT_2}" <<'PY'
import json, sys, time, urllib.request
p1, p2 = int(sys.argv[1]), int(sys.argv[2])
for _ in range(15):
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{p1}/health", timeout=5) as r:
            data = json.loads(r.read().decode("utf-8"))
        print(f"[READY] Local tunnel http://127.0.0.1:{p1}/health ->", json.dumps(data, ensure_ascii=False))
        break
    except Exception:
        time.sleep(1.0)
else:
    raise SystemExit(f"[ERR] Tunnel :{p1}/health check failed")
try:
    with urllib.request.urlopen(f"http://127.0.0.1:{p2}/health", timeout=2) as r2:
        data2 = json.loads(r2.read().decode("utf-8"))
    print(f"[READY] Local tunnel http://127.0.0.1:{p2}/health ->", json.dumps(data2, ensure_ascii=False))
except Exception:
    pass
PY
