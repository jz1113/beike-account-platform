#!/usr/bin/env bash
set -euo pipefail

HOST="${1:-root@103.108.66.184}"
TAR=".runtime/beike-platform-release-20261008-15.tar.gz"
SH=".runtime/deploy-20261008-15.sh"

if [ ! -f "$TAR" ] || [ ! -f "$SH" ]; then
  echo "错误：发布包或部署脚本未找到"
  exit 1
fi

echo "=========================================="
echo "准备同步 20261008-15 到服务器: $HOST"
echo "发布包: $TAR"
echo "=========================================="

echo "1. 上传发布包到服务器 /tmp ..."
scp "$TAR" "$SH" "${HOST}:/tmp/"

echo "2. 在服务器上执行平滑升级与健康检测..."
ssh -t "$HOST" "bash /tmp/deploy-20261008-15.sh"

echo "=========================================="
echo "同步到服务器成功！"
echo "生产访问地址: https://103.108.66.184/"
echo "=========================================="
