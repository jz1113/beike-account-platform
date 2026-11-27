#!/bin/bash
# 贝壳AIGC内容管理平台 - macOS 启动/停止控制台脚本
set -u

ACTION="${1:-toggle}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$HOME/.local/bin:$HOME/.local/go/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
mkdir -p "$ROOT/.runtime"
LOG="$ROOT/.runtime/launcher.log"

notify() {
  osascript -e "display notification \"$1\" with title \"贝壳AIGC内容管理平台\"" >/dev/null 2>&1 || true
}

URL="http://127.0.0.1:5174"

is_running() {
  local api web
  api="$(curl -s -o /dev/null -m 2 -w '%{http_code}' http://127.0.0.1:8080/api/currentUser || true)"
  web="$(curl -s -o /dev/null -m 2 -w '%{http_code}' "$URL/" || true)"
  [ "$api" = "200" ] || [ "$api" = "401" ] || [ "$web" = "200" ]
}

if [ "$ACTION" = "status" ]; then
  if is_running; then echo "running"; else echo "stopped"; fi
  exit 0
fi

if [ "$ACTION" = "toggle" ]; then
  if is_running; then
    choice="$(osascript -e 'button returned of (display dialog "贝壳AIGC内容管理平台正在运行中（http://127.0.0.1:5174）。" with title "贝壳AIGC内容管理平台" buttons {"取消", "停止平台", "打开网页"} default button "打开网页")' 2>/dev/null || echo "取消")"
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
  echo "正在停止贝壳AIGC内容管理平台..."
  /usr/bin/python3 "$ROOT/scripts/stop.py"
  notify "前后端服务已安全停止"
  echo ""
  read -r -p "操作完成，按回车关闭此窗口..." _
  exit 0
fi

echo "正在启动贝壳AIGC内容管理平台，请稍候..."
notify "正在启动服务，请稍候…"

if ! /usr/bin/python3 "$ROOT/scripts/start.py" 2>&1 | tee "$LOG"; then
  detail="$(tail -n 12 "$LOG" | tr '\n' ' ' | cut -c1-400)"
  osascript - "$detail" <<'EOF' || true
on run argv
  display alert "贝壳AIGC内容管理平台启动失败" message (item 1 of argv) as critical buttons {"好"} default button 1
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
