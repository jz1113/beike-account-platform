#!/usr/bin/env bash
set -euo pipefail
# 测试环境发布同步入口：仅部署到 /mnt/data/beike-platform-test，不触碰正式环境。
exec "$(cd "$(dirname "$0")" && pwd)/sync-to-server.sh" --target test "$@"
