#!/bin/bash
# 双击即可：未运行时自动启动平台；运行中时可选择「打开网页」或「停止平台」
cd "$(dirname "$0")" || exit 1
exec /bin/bash scripts/mac-launcher.sh toggle
