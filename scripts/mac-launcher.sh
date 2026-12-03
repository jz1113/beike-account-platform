#!/bin/bash
# 贝壳AIGC内容管理平台 - macOS 启动/停止控制台脚本
set -uo pipefail

ACTION="${1:-toggle}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$HOME/.local/bin:$HOME/.local/go/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
export PYTHONUNBUFFERED=1
mkdir -p "$ROOT/.runtime"
LOG="$ROOT/.runtime/launcher.log"
STOP_LOG="$ROOT/.runtime/stop.log"

notify() {
  osascript -e "display notification \"$1\" with title \"贝壳AGI平台\"" >/dev/null 2>&1 || true
}

URL="http://127.0.0.1:5173"

is_running() {
  /usr/bin/python3 "$ROOT/scripts/start.py" --status
}

if [ "$ACTION" = "status" ]; then
  if is_running; then echo "running"; else echo "stopped"; fi
  exit 0
fi

if [ "$ACTION" = "toggle" ]; then
  if is_running; then
    choice="$(osascript -e 'button returned of (display dialog "贝壳AGI一体化平台已在后台运行中（http://127.0.0.1:5173）。" & return & return & "提示：关闭浏览器或终端窗口不会自动停服。" & return & "• 点击「打开网页」直接进入平台" & return & "• 点击「停止平台」彻底关闭前后端服务" with title "贝壳AGI平台" buttons {"取消", "停止平台", "打开网页"} default button "打开网页")' 2>/dev/null || echo "取消")"
    case "$choice" in
      "打开网页") open "$URL"; exit 0 ;;
      "停止平台") ACTION="stop" ;;
      *) exit 0 ;;
    esac
  else
    ACTION="start"
  fi
fi

if [ "$ACTION" = "stop" ]; then
  echo "正在停止贝壳AGI一体化平台..."
  if ! /usr/bin/python3 "$ROOT/scripts/stop.py" 2>&1 | tee "$STOP_LOG"; then
    detail="$(tail -n 12 "$STOP_LOG" | tr '\n' ' ' | cut -c1-400)"
    osascript - "$detail" <<'EOF' || true
on run argv
  display alert "贝壳AGI平台停止失败" message (item 1 of argv) as critical buttons {"好"} default button 1
end run
EOF
    echo ""
    read -r -p "停止出现异常，按回车关闭此窗口..." _
    exit 1
  fi
  notify "前后端服务已安全停止"
  echo ""
  echo "✅ 贝壳AGI一体化平台已彻底停止。"
  read -r -p "操作完成，按回车关闭此窗口..." _
  exit 0
fi

echo "正在启动贝壳AGI一体化平台，请稍候..."
notify "正在启动服务，请稍候…"

if ! /usr/bin/python3 "$ROOT/scripts/start.py" 2>&1 | tee "$LOG"; then
  detail="$(tail -n 12 "$LOG" | tr '\n' ' ' | cut -c1-400)"
  osascript - "$detail" <<'EOF' || true
on run argv
  display alert "贝壳AGI平台启动失败" message (item 1 of argv) as critical buttons {"好"} default button 1
end run
EOF
  echo ""
  read -r -p "启动出现异常，按回车关闭此窗口..." _
  exit 1
fi

open "$URL"
notify "已启动并打开 $URL"
echo ""
read -r -p "系统已在浏览器打开（后台持续运行），按回车可关闭终端窗口..." _
