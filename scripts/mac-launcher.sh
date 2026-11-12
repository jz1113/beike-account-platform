#!/bin/bash
# Start the local app from a normal terminal and open it in the browser.
# The double-click launcher is the Desktop app built by scripts/install_launcher.sh.
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
mkdir -p "$ROOT/.runtime"
LOG="$ROOT/.runtime/launcher.log"

notify() {
  osascript -e "display notification \"$1\" with title \"贝壳供应商协作平台\"" >/dev/null 2>&1 || true
}

notify "正在启动，请稍候…"
if ! /usr/bin/python3 "$ROOT/scripts/start.py" >"$LOG" 2>&1; then
  detail="$(tail -n 12 "$LOG" | tr '\n' ' ' | cut -c1-400)"
  osascript - "$detail" <<'EOF' || true
on run argv
  display alert "贝壳协作平台启动失败" message (item 1 of argv) as critical buttons {"好"} default button 1
end run
EOF
  exit 1
fi

open "http://127.0.0.1:5178"
notify "已打开 http://127.0.0.1:5178"
