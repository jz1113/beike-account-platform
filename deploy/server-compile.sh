#!/usr/bin/env bash
set -euo pipefail

# 在目标 Linux 服务器本机编译带 CGO/SQLite3 支持的 novel-server
# 适用场景：Mac/Windows 打包未预编译 Linux 二进制，在服务器上原地编译（无需安装 Node.js）

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
BACKEND_DIR="${ROOT_DIR}/backend"

if ! command -v go >/dev/null 2>&1; then
  echo "[错误] 服务器未检测到 go，请先安装 Go 1.26+（https://go.dev/dl/ 或国内镜像）"
  exit 1
fi
if ! command -v gcc >/dev/null 2>&1; then
  echo "[错误] go-sqlite3 需要 gcc 与 libc 开发头（Ubuntu/Debian 执行: apt-get install -y build-essential；CentOS/Rocky 执行: dnf install -y gcc）"
  exit 1
fi

cd "${BACKEND_DIR}"
export CGO_ENABLED=1
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"

echo "==> 正在服务器原生编译 novel-server (CGO_ENABLED=1)..."
go build -trimpath -ldflags="-s -w" -o "${BACKEND_DIR}/novel-server" ./cmd/server
chmod +x "${BACKEND_DIR}/novel-server"
echo "[完成] 已生成可执行文件: ${BACKEND_DIR}/novel-server"
