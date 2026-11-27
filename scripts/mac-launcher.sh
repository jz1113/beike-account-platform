#!/bin/bash
# 贝壳AIGC内容管理平台 - macOS 启动/停止控制台脚本
set -u

ACTION="${1:-start}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$HOME/.local/bin:$HOME/.local/go/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
mkdir -p "$ROOT/.runtime"
LOG="$ROOT/.runtime/launcher.log"

notify() {
  osascript -e "display notification \"$1\" with title \"贝壳AIGC内容管理平台\"" >/dev/null 2>&1 || true
}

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

open "http://127.0.0.1:5173"
notify "已启动并打开 http://127.0.0.1:5173"
echo ""
read -r -p "系统已在浏览器打开（后台持续运行），按回车可关闭终端窗口..." _
