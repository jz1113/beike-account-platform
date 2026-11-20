#!/usr/bin/env bash
set -euo pipefail
# 测试环境构建入口：复用 build-release.sh，产物与发布脚本完全隔离。
exec "$(cd "$(dirname "$0")" && pwd)/build-release.sh" --target test "$@"
