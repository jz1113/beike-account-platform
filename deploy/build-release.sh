#!/usr/bin/env bash
set -euo pipefail

# 贝壳 AIGC 内容管理平台 · 生产发布包构建脚本
# 重要说明：后端使用 go-sqlite3（依赖 CGO），严禁使用 CGO_ENABLED=0！
# 用法示例：
#   ./deploy/build-release.sh                # 默认面向 linux/amd64 打包（若无交叉 C 编译器则自动打包后端源码+编译脚本）
#   HOST_NATIVE=1 ./deploy/build-release.sh  # 若打包机即同架构 Linux，直接本地编译 CGO 二进制

export COPYFILE_DISABLE=1

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HOST_OS="$(go env GOOS)"
HOST_ARCH="$(go env GOARCH)"
TARGET_OS="${TARGET_OS:-linux}"
TARGET_ARCH="${TARGET_ARCH:-amd64}"
if [[ "${HOST_NATIVE:-0}" == "1" ]]; then
  TARGET_OS="${HOST_OS}"
  TARGET_ARCH="${HOST_ARCH}"
fi

STAMP="$(date +%Y%m%d-%H%M%S)"
RELEASE_NAME="beike-aigc-${TARGET_OS}-${TARGET_ARCH}-${STAMP}"
STAGE_DIR="${ROOT_DIR}/release/${RELEASE_NAME}"
TAR_PATH="${ROOT_DIR}/release/${RELEASE_NAME}.tar.gz"

echo "==> [1/4] 构建管理中心前端 (admin-web/dist/) 与创作前端 (creator/tools/build/ui/)"
cd "${ROOT_DIR}/admin-web"
npm run build
if [[ -d "${ROOT_DIR}/creator" ]]; then
  cd "${ROOT_DIR}/creator"
  npx --yes pnpm@10.13.1 run build:ui
fi

echo "==> [2/4] 检验并准备 Go 后端 (${TARGET_OS}/${TARGET_ARCH})"
mkdir -p "${STAGE_DIR}/backend"
cd "${ROOT_DIR}/backend"
go vet ./...

BUILT_BINARY=0
if [[ "${TARGET_OS}" == "${HOST_OS}" && "${TARGET_ARCH}" == "${HOST_ARCH}" ]]; then
  echo "--> 本机架构一致，使用 CGO_ENABLED=1 原生编译 novel-server..."
  CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/backend/novel-server" ./cmd/server
  BUILT_BINARY=1
elif [[ -n "${CC:-}" ]]; then
  echo "--> 检测到自定义交叉 C 编译器 CC=${CC}，交叉编译 ${TARGET_OS}/${TARGET_ARCH}..."
  CGO_ENABLED=1 GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" \
    go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/backend/novel-server" ./cmd/server
  BUILT_BINARY=1
elif [[ "${TARGET_OS}" == "linux" && "${TARGET_ARCH}" == "amd64" ]] && command -v x86_64-linux-gnu-gcc >/dev/null 2>&1; then
  echo "--> 检测到 x86_64-linux-gnu-gcc，交叉编译 linux/amd64..."
  CC=x86_64-linux-gnu-gcc CGO_ENABLED=1 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/backend/novel-server" ./cmd/server
  BUILT_BINARY=1
elif command -v zig >/dev/null 2>&1; then
  ZIG_TARGET=""
  if [[ "${TARGET_OS}" == "linux" && "${TARGET_ARCH}" == "amd64" ]]; then
    ZIG_TARGET="x86_64-linux-gnu"
  elif [[ "${TARGET_OS}" == "linux" && "${TARGET_ARCH}" == "arm64" ]]; then
    ZIG_TARGET="aarch64-linux-gnu"
  fi
  if [[ -n "${ZIG_TARGET}" ]]; then
    echo "--> 检测到 zig，使用 zig cc -target ${ZIG_TARGET} 交叉编译..."
    CC="zig cc -target ${ZIG_TARGET}" CXX="zig c++ -target ${ZIG_TARGET}" \
      CGO_ENABLED=1 GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" \
      go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/backend/novel-server" ./cmd/server
    BUILT_BINARY=1
  fi
fi

if [[ "${BUILT_BINARY}" -eq 0 && "${STATIC_PG:-0}" == "1" ]]; then
  echo "--> 按 STATIC_PG=1 编译纯静态 PostgreSQL 生产二进制 (${TARGET_OS}/${TARGET_ARCH}, CGO_ENABLED=0)..."
  CGO_ENABLED=0 GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" \
    go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/backend/novel-server" ./cmd/server
  BUILT_BINARY=1
fi

if [[ "${BUILT_BINARY}" -eq 0 ]]; then
  echo "[提示] 本机 (${HOST_OS}/${HOST_ARCH}) 未安装针对 ${TARGET_OS}/${TARGET_ARCH} 的 C 交叉编译器（如 zig 或 x86_64-linux-gnu-gcc）。"
  echo "--> 已额外附上纯静态 PostgreSQL 二进制 novel-server-pg，以及完整源码供服务器执行 deploy/server-compile.sh（SQLite CGO 模式）使用。"
  CGO_ENABLED=0 GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" \
    go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/backend/novel-server-pg" ./cmd/server
  tar -C "${ROOT_DIR}/backend" \
    --exclude="./bin" --exclude="./data" --exclude="*.db*" --exclude=".jwt_secret" --exclude="admin-init-password.txt" \
    -cf - . | tar -C "${STAGE_DIR}/backend" -xf -
  if [[ -d "${ROOT_DIR}/creator" ]]; then
    mkdir -p "${STAGE_DIR}/creator"
    tar -C "${ROOT_DIR}/creator" \
      --exclude="./node_modules" --exclude="./.local" --exclude="./.pnpm-store" --exclude="./tools/build" --exclude="./.env*" \
      -cf - . | tar -C "${STAGE_DIR}/creator" -xf -
  fi
fi

echo "==> [3/4] 组装双前端静态资源与部署脚本"
cp -R "${ROOT_DIR}/admin-web/dist" "${STAGE_DIR}/dist"
if [[ -d "${ROOT_DIR}/creator/tools/build/ui" ]]; then
  mkdir -p "${STAGE_DIR}/creator/tools/build"
  cp -R "${ROOT_DIR}/creator/tools/build/ui" "${STAGE_DIR}/creator/tools/build/ui"
fi
cp -R "${ROOT_DIR}/deploy" "${STAGE_DIR}/deploy"
chmod +x "${STAGE_DIR}/deploy/backup.py" "${STAGE_DIR}/deploy/build-release.sh" "${STAGE_DIR}/deploy/server-compile.sh"

echo "==> [4/4] 生成发布压缩包与 SHA-256 校验值"
cd "${ROOT_DIR}/release"
tar -czf "${TAR_PATH}" "${RELEASE_NAME}"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum "${RELEASE_NAME}.tar.gz" > "${RELEASE_NAME}.tar.gz.sha256"
else
  shasum -a 256 "${RELEASE_NAME}.tar.gz" > "${RELEASE_NAME}.tar.gz.sha256"
fi
rm -rf "${STAGE_DIR}"

echo "[完成] 发布包已生成: ${TAR_PATH} (预编译二进制=${BUILT_BINARY})"
