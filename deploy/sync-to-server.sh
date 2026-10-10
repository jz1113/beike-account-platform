#!/usr/bin/env bash
set -euo pipefail

if [ $# -lt 1 ] || [ -z "${1:-}" ]; then
  echo "用法: deploy/sync-to-server.sh <版本号> [user@host]"
  exit 1
fi
VERSION="$1"
HOST="${2:-root@103.108.66.146}"
KEY="${BEIKE_DEPLOY_KEY:-$HOME/Downloads/贝壳/.local/beike-deploy-key}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SSH=(ssh -i "$KEY" -o StrictHostKeyChecking=accept-new)
SCP=(scp -i "$KEY" -o StrictHostKeyChecking=accept-new)
TAR="$ROOT/.runtime/beike-platform-release-$VERSION.tar.gz"
SH="$ROOT/.runtime/deploy-$VERSION.sh"

if [ ! -f "$TAR" ] || [ ! -f "$SH" ]; then
  echo "错误：发布包或部署脚本未找到"
  exit 1
fi

echo "=========================================="
echo "准备同步 $VERSION 到服务器: $HOST"
echo "发布包: $TAR"
echo "=========================================="

echo "1. 上传发布包到服务器 /tmp ..."
"${SCP[@]}" "$TAR" "$SH" "${HOST}:/tmp/"

echo "2. 在服务器上执行平滑升级与健康检测..."
"${SSH[@]}" "$HOST" "bash /tmp/deploy-$VERSION.sh"

echo "=========================================="
echo "同步到服务器成功！"
echo "生产访问地址: https://${HOST#*@}/"
echo "=========================================="
