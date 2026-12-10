#!/usr/bin/env bash
set -euo pipefail

# 开机/换卡后一键解析新 SSH 连接串、同步服务端、自动安装缺失模型、多卡全开 (:6006..:6021) 并拉起本地 SSH 隧道
# 用法示例：
#   bash deploy_and_tunnel_pro6000.sh "ssh -p 38122 root@connect.bjb1.seetacloud.com"
#   bash deploy_and_tunnel_pro6000.sh "root@connect.westd.seetacloud.com:46333"
#   bash deploy_and_tunnel_pro6000.sh 46333
# 可选环境变量：SSH_HOST=autodl-h3 LOCAL_PORT=6006 SSH_CONFIG_FILE=~/.ssh/config

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RAW_SPEC="${1:-}"
SSH_HOST="${SSH_HOST:-autodl-h3}"
LOCAL_PORT="${LOCAL_PORT:-6006}"
SSH_CFG_TARGET="${SSH_CONFIG_FILE:-${HOME}/.ssh/config}"
SSH_OPTS=(-o BatchMode=yes -o ConnectTimeout=35 -o ServerAliveInterval=20 -o ServerAliveCountMax=6)
if [[ -n "${SSH_CONFIG_FILE:-}" && -f "${SSH_CONFIG_FILE}" ]]; then
  SSH_OPTS+=(-F "${SSH_CONFIG_FILE}")
fi

if [[ -n "${RAW_SPEC}" && "${SSH_HOST}" == "autodl-h3" ]]; then
  python3 - "${RAW_SPEC}" "${SSH_CFG_TARGET}" <<'PY'
import re, sys
from pathlib import Path

raw = sys.argv[1].strip()
cfg_p = Path(sys.argv[2]).expanduser()
cfg_p.parent.mkdir(parents=True, exist_ok=True)
if not cfg_p.is_file():
    cfg_p.write_text("", encoding="utf-8")
txt = cfg_p.read_text(encoding="utf-8")

new_host = None
new_user = None
new_port = None

m_ssh = re.search(r"-p\s*(\d+)\s+([^@\s]+)@([^\s]+)", raw)
m_hp = re.match(r"^(?:([^@\s]+)@)?([^:\s]+):(\d+)$", raw)
if m_ssh:
    new_port, new_user, new_host = m_ssh.group(1), m_ssh.group(2), m_ssh.group(3)
elif m_hp:
    new_user, new_host, new_port = (m_hp.group(1) or "root"), m_hp.group(2), m_hp.group(3)
elif raw.isdigit():
    new_port = raw
else:
    raise SystemExit(f"[ERR] 无法解析 SSH 参数: {raw!r}（支持完整 ssh -p 命令 / user@host:port / 纯端口号）")

pattern = re.compile(r"(Host\s+autodl-h3\b[\s\S]*?)(?=\nHost\s+|\Z)")
m = pattern.search(txt)
if m:
    block = m.group(1)
    for key, val in (("HostName", new_host), ("User", new_user), ("Port", new_port)):
        if not val:
            continue
        if re.search(rf"^\s*{key}\s+\S+", block, flags=re.M | re.I):
            block = re.sub(rf"^(\s*{key}\s+)\S+", rf"\g<1>{val}", block, count=1, flags=re.M | re.I)
        else:
            block = block.rstrip() + f"\n    {key} {val}\n"
    new_txt = txt[:m.start()] + block + txt[m.end():]
else:
    id_files = [str(p) for p in (Path.home() / ".ssh/autodl_ed25519", Path.home() / ".ssh/id_ed25519", Path.home() / ".ssh/id_rsa") if p.is_file()]
    lines = ["", "Host autodl-h3"]
    if new_host:
        lines.append(f"    HostName {new_host}")
    lines.append(f"    User {new_user or 'root'}")
    lines.append(f"    Port {new_port}")
    for idf in id_files:
        lines.append(f"    IdentityFile {idf}")
    lines.extend(["    IdentitiesOnly yes", "    StrictHostKeyChecking accept-new", ""])
    new_txt = txt.rstrip() + "\n" + "\n".join(lines)

cfg_p.write_text(new_txt, encoding="utf-8")
print(f"[INFO] Updated {cfg_p} Host autodl-h3 -> host={new_host or '(unchanged)'} user={new_user or '(unchanged)'} port={new_port}")
PY
fi

echo "[1/4] Checking SSH connection, data disk mount & GPUs (CUDA / MUSA / NPU) on ${SSH_HOST} ..."
ssh "${SSH_OPTS[@]}" "${SSH_HOST}" bash -s <<'REMOTE_INIT'
set -euo pipefail
# 非 AutoDL 平台（如晨羽智云 /data /hy-tmp /workspace）自动探测最大空闲数据盘并软链为 /root/autodl-tmp，防止 40G 系统盘爆满
if [[ ! -L /root/autodl-tmp ]] && ! mountpoint -q /root/autodl-tmp 2>/dev/null && [[ ! -d /root/autodl-tmp/models ]]; then
  root_free_kb=$(df -Pk / | awk 'NR==2 {print $4}')
  if [[ "${root_free_kb:-0}" -lt 99614720 ]]; then
    best_mount="$(python3 - <<'PY'
import os, subprocess
from pathlib import Path
candidates = ["/hy-tmp", "/autodl-tmp", "/data", "/workspace", "/root/data", "/mnt/workspace", "/mnt/data"]
try:
    df_out = subprocess.check_output(["df", "-Pk"], text=True, stderr=subprocess.DEVNULL)
    for line in df_out.splitlines()[1:]:
        parts = line.split()
        if len(parts) < 6:
            continue
        fs, mnt = parts[0], parts[5]
        if fs in ("tmpfs", "devtmpfs", "squashfs", "overlay") or any(mnt.startswith(p) for p in ("/proc", "/sys", "/dev", "/run", "/boot", "/snap")):
            continue
        if mnt not in candidates:
            candidates.append(mnt)
except Exception:
    pass
best = ""
best_avail = 73400320  # >= 70 GiB
for p in candidates:
    if p in ("", "/", "/root") or not Path(p).is_dir() or not os.access(p, os.W_OK):
        continue
    try:
        st = os.statvfs(p)
        avail = int(st.f_bavail * st.f_frsize // 1024)
        if avail >= best_avail:
            best_avail = avail
            best = p
    except Exception:
        pass
print(best)
PY
)"
    if [[ -n "${best_mount}" && "${best_mount}" != "/root/autodl-tmp" ]]; then
      target_data="${best_mount%/}/autodl-tmp"
      mkdir -p "${target_data}"
      if [[ -d /root/autodl-tmp ]]; then
        if [[ -z "$(ls -A /root/autodl-tmp 2>/dev/null || true)" ]]; then
          rmdir /root/autodl-tmp
        else
          if cp -rn /root/autodl-tmp/. "${target_data}/"; then
            rm -rf /root/autodl-tmp
          else
            echo "[ERR] 迁移 /root/autodl-tmp 至 ${target_data} 失败，已保留原目录" >&2
            exit 1
          fi
        fi
      fi
      ln -sfn "${target_data}" /root/autodl-tmp
      echo "[DISK] Auto-linked /root/autodl-tmp -> ${target_data}"
    fi
  fi
fi
mkdir -p /root/autodl-tmp/fast_distill /root/autodl-tmp/logs
df -h / /root/autodl-tmp | awk 'NR==1 || NR==2 || NR==4' || true
nvidia-smi --query-gpu=index,name,memory.used,memory.total --format=csv,noheader 2>/dev/null || mthreads-gmi 2>/dev/null | head -n 30 || npu-smi info 2>/dev/null | head -n 30 || echo '[WARN] No GPU SMI tool found'
REMOTE_INIT

echo "[2/4] Uploading fast_vision_server.py, start_fast_vision_6006.sh and setup_qwen_image21_pro6000.sh ..."
SCP_OPTS=(-o ConnectTimeout=35)
if [[ -n "${SSH_CONFIG_FILE:-}" && -f "${SSH_CONFIG_FILE}" ]]; then
  SCP_OPTS+=(-F "${SSH_CONFIG_FILE}")
fi
scp "${SCP_OPTS[@]}" \
  "${SCRIPT_DIR}/fast_vision_server.py" \
  "${SCRIPT_DIR}/start_fast_vision_6006.sh" \
  "${SCRIPT_DIR}/setup_qwen_image21_pro6000.sh" \
  "${SSH_HOST}:/root/autodl-tmp/fast_distill/" || (
    sleep 3 && scp "${SCP_OPTS[@]}" \
      "${SCRIPT_DIR}/fast_vision_server.py" \
      "${SCRIPT_DIR}/start_fast_vision_6006.sh" \
      "${SCRIPT_DIR}/setup_qwen_image21_pro6000.sh" \
      "${SSH_HOST}:/root/autodl-tmp/fast_distill/"
  )

echo "[3/4] Auto-installing missing weights (if needed) & starting all GPU instances (:6006+) ..."
REMOTE_PID="$(ssh "${SSH_OPTS[@]}" "${SSH_HOST}" "mkdir -p /root/autodl-tmp/logs && nohup setsid bash /root/autodl-tmp/fast_distill/start_fast_vision_6006.sh > /root/autodl-tmp/logs/deploy_start.log 2>&1 < /dev/null & p=\$!; echo \$p" </dev/null)"
LAST_LINE_COUNT=0
while true; do
  STATUS_OUT="$(ssh "${SSH_OPTS[@]}" "${SSH_HOST}" "kill -0 ${REMOTE_PID} 2>/dev/null && echo RUNNING || echo DONE; wc -l < /root/autodl-tmp/logs/deploy_start.log 2>/dev/null || echo 0" 2>/dev/null || echo "RETRY")"
  STATE_WORD="$(printf '%s\n' "${STATUS_OUT}" | sed -n '1p')"
  CUR_LINES="$(printf '%s\n' "${STATUS_OUT}" | sed -n '2p')"
  if [[ "${CUR_LINES}" =~ ^[0-9]+$ && "${CUR_LINES}" -gt "${LAST_LINE_COUNT}" ]]; then
    ssh "${SSH_OPTS[@]}" "${SSH_HOST}" "sed -n '$((LAST_LINE_COUNT + 1)),${CUR_LINES}p' /root/autodl-tmp/logs/deploy_start.log 2>/dev/null" || true
    LAST_LINE_COUNT="${CUR_LINES}"
  fi
  if [[ "${STATE_WORD}" == "DONE" ]]; then
    break
  fi
  sleep 8
done

REMOTE_PORTS_STR="$(ssh "${SSH_OPTS[@]}" "${SSH_HOST}" 'for p in $(seq 6006 6021); do curl -s -f "http://127.0.0.1:${p}/health" >/dev/null 2>&1 && echo "${p}" || true; done' | tr '\n' ' ')"
read -ra REMOTE_PORTS <<< "${REMOTE_PORTS_STR}"
if [[ "${#REMOTE_PORTS[@]}" -eq 0 ]]; then
  echo "[ERR] 远端无存活 :6006+ 服务端口" >&2
  exit 1
fi

echo "[4/4] Opening local SSH tunnel(s) for ${#REMOTE_PORTS[@]} GPU instance(s): ${REMOTE_PORTS[*]} ..."
FORWARD_ARGS=(-o ExitOnForwardFailure=no -R "127.0.0.1:18765:127.0.0.1:18765")
LOCAL_PORTS=()
for idx in "${!REMOTE_PORTS[@]}"; do
  rp="${REMOTE_PORTS[$idx]}"
  lp=$((LOCAL_PORT + idx))
  LOCAL_PORTS+=("${lp}")
  pkill -f "[s]sh.*127\.0\.0\.1:${lp}:127\.0\.0\.1:${rp}" || true
  FORWARD_ARGS+=(-L "127.0.0.1:${lp}:127.0.0.1:${rp}")
done
sleep 1
ssh "${SSH_OPTS[@]}" -f -N "${FORWARD_ARGS[@]}" "${SSH_HOST}"

python3 - "${LOCAL_PORTS[@]}" <<'PY'
import json, sys, time, urllib.request

ports = [int(x) for x in sys.argv[1:]]
for idx, lp in enumerate(ports):
    for _ in range(15):
        try:
            with urllib.request.urlopen(f"http://127.0.0.1:{lp}/health", timeout=5) as r:
                data = json.loads(r.read().decode("utf-8"))
            print(f"[READY] Tunnel #{idx+1} http://127.0.0.1:{lp}/health ->", json.dumps(data, ensure_ascii=False))
            break
        except Exception:
            time.sleep(1.0)
    else:
        if idx == 0:
            raise SystemExit(f"[ERR] Tunnel :{lp}/health check failed")
PY
