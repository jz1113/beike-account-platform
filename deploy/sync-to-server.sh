#!/usr/bin/env bash
set -euo pipefail

TARGET="${BEIKE_RELEASE_TARGET:-prod}"
while [ $# -gt 0 ]; do
  case "$1" in
    --target)
      TARGET="${2:-}"
      shift 2
      ;;
    --target=*)
      TARGET="${1#*=}"
      shift
      ;;
    -*)
      echo "未知参数: $1" >&2
      exit 1
      ;;
    *)
      break
      ;;
  esac
done

if [ $# -lt 1 ] || [ -z "${1:-}" ]; then
  echo "用法: deploy/sync-to-server.sh [--target prod|test] <版本号> [user@host]"
  exit 1
fi
VERSION="$1"
HOST="${2:-root@103.108.66.146}"
KEY="${BEIKE_DEPLOY_KEY:-$HOME/Downloads/贝壳/.local/beike-deploy-key}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SSH=(ssh -i "$KEY" -o StrictHostKeyChecking=accept-new)
SCP=(scp -i "$KEY" -o StrictHostKeyChecking=accept-new)
case "$TARGET" in
  prod)
    TAR="$ROOT/.runtime/beike-platform-release-$VERSION.tar.gz"
    SH="$ROOT/.runtime/deploy-$VERSION.sh"
    REMOTE_SH="/tmp/deploy-$VERSION.sh"
    PREVIEW_URL="https://${HOST#*@}/"
    ;;
  test)
    TAR="$ROOT/.runtime/beike-platform-test-release-$VERSION.tar.gz"
    SH="$ROOT/.runtime/deploy-test-$VERSION.sh"
    REMOTE_SH="/tmp/deploy-test-$VERSION.sh"
    PREVIEW_URL="https://test.bk-kkyr.top/"
    ;;
  *)
    echo "错误：--target 只能为 prod 或 test（当前: $TARGET）" >&2
    exit 1
    ;;
esac

if [ ! -f "$TAR" ] || [ ! -f "$SH" ]; then
  echo "错误：发布包或部署脚本未找到"
  exit 1
fi

echo "=========================================="
echo "准备同步 [$TARGET] $VERSION 到服务器: $HOST"
echo "发布包: $TAR"
echo "=========================================="

echo "1. 上传发布包到服务器 /tmp ..."
"${SCP[@]}" "$TAR" "$SH" "${HOST}:/tmp/"

echo "2. 在服务器上执行平滑升级与健康检测..."
"${SSH[@]}" "$HOST" "bash $REMOTE_SH"

echo "=========================================="
echo "同步 [$TARGET] 到服务器成功！"
echo "访问地址: $PREVIEW_URL"
echo "=========================================="
