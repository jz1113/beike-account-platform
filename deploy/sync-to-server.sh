#!/usr/bin/env bash
set -euo pipefail

HOST="${1:-root@103.108.66.184}"
KEY="${BEIKE_DEPLOY_KEY:-$HOME/Downloads/贝壳/.local/beike-deploy-key}"
SSH=(ssh -i "$KEY" -o StrictHostKeyChecking=accept-new)
SCP=(scp -i "$KEY" -o StrictHostKeyChecking=accept-new)
TAR=".runtime/beike-platform-release-20261009-27.tar.gz"
SH=".runtime/deploy-20261009-27.sh"

if [ ! -f "$TAR" ] || [ ! -f "$SH" ]; then
  echo "错误：发布包或部署脚本未找到"
  exit 1
fi

echo "=========================================="
echo "准备同步 20261009-27 到服务器: $HOST"
echo "发布包: $TAR"
echo "=========================================="

echo "1. 上传发布包到服务器 /tmp ..."
"${SCP[@]}" "$TAR" "$SH" "${HOST}:/tmp/"

echo "2. 在服务器上执行平滑升级与健康检测..."
"${SSH[@]}" -t "$HOST" "bash /tmp/deploy-20261009-27.sh"

echo "=========================================="
echo "同步到服务器成功！"
echo "生产访问地址: https://103.108.66.184/"
echo "=========================================="
