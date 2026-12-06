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
RELEASE_DIR="${RELEASE_DIR:-${ROOT_DIR}/release}"
mkdir -p "${RELEASE_DIR}"
RELEASE_DIR="$(cd "${RELEASE_DIR}" && pwd)"
BUILD_DIR="$(mktemp -d "${RELEASE_DIR}/.build.XXXXXXXX")"
trap 'rm -rf -- "${BUILD_DIR}"' EXIT
STAGE_DIR="${BUILD_DIR}/${RELEASE_NAME}"
TAR_PATH="${RELEASE_DIR}/${RELEASE_NAME}.tar.gz"

echo "==> [1/4] 构建管理中心前端 (admin-web/dist/) 与创作前端 (creator/tools/build/ui/)"
cd "${ROOT_DIR}/admin-web"
npm run build
cd "${ROOT_DIR}/creator"
if command -v pnpm >/dev/null 2>&1; then
  PNPM_CMD=(pnpm)
else
  PNPM_CMD=(npx --yes pnpm@10.13.1)
fi
echo "--> 执行 creator 静态检查 (typecheck / lint / boundaries / architecture)..."
"${PNPM_CMD[@]}" run typecheck
"${PNPM_CMD[@]}" run typecheck:client
"${PNPM_CMD[@]}" run lint:all
"${PNPM_CMD[@]}" run lint:boundaries
"${PNPM_CMD[@]}" run check:architecture-lines
"${PNPM_CMD[@]}" run build:ui

echo "==> [2/4] 检验并准备 Go 后端 (${TARGET_OS}/${TARGET_ARCH})"
mkdir -p "${STAGE_DIR}/backend"
cd "${ROOT_DIR}/backend"
if [[ "${TARGET_OS}/${TARGET_ARCH}" != "${HOST_OS}/${HOST_ARCH}" ]]; then
  # vet 在打包机执行，交叉编译器仅用于下方目标平台的构建。
  (unset CC CXX; go vet ./...)
else
  go vet ./...
fi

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
    GLIBC_VERSION="${ZIG_GLIBC_VERSION:-2.35}"
    if ! [[ "$GLIBC_VERSION" =~ ^[0-9]+\.[0-9]+$ ]]; then
      echo "ZIG_GLIBC_VERSION 必须为主版本.次版本格式，例如 2.35" >&2
      exit 1
    fi
    ZIG_TARGET="${ZIG_TARGET}.${GLIBC_VERSION}"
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
  # 回退包保留模块源码与编译期内嵌资源，测试代码和临时文件不随生产包分发。
  SOURCE_LIST="${BUILD_DIR}/source-files.txt"
  (
    cd "${ROOT_DIR}"
    printf '%s\n' backend/go.mod backend/go.sum creator/go.mod creator/go.sum
    find backend/cmd backend/internal creator/src/backend -type d -name testdata -prune -o \
      -type f -name '*.go' ! -name '*_test.go' -print
    cd "${ROOT_DIR}/backend"
    CGO_ENABLED=1 GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" go list -deps \
      -f '{{if .Module}}{{if or .Module.Main (eq .Module.Path "beike.local/cloud")}}{{range .EmbedFiles}}{{printf "%s/%s\n" $.Dir .}}{{end}}{{end}}{{end}}' ./cmd/server |
      while IFS= read -r file; do
        case "${file}" in "${ROOT_DIR}"/*) printf '%s\n' "${file#"${ROOT_DIR}"/}" ;; esac
      done
  ) | LC_ALL=C sort -u > "${SOURCE_LIST}"
  tar -C "${ROOT_DIR}" -cf - -T "${SOURCE_LIST}" | tar -C "${STAGE_DIR}" -xf -

fi

echo "==> [3/4] 组装双前端静态资源与部署脚本"
cp -R "${ROOT_DIR}/admin-web/dist" "${STAGE_DIR}/dist"
mkdir -p "${STAGE_DIR}/creator/tools/build" "${STAGE_DIR}/creator/tools/scripts/depth" \
  "${STAGE_DIR}/creator/src/shared/data" "${STAGE_DIR}/creator/models" "${STAGE_DIR}/deploy"
cp -R "${ROOT_DIR}/creator/tools/build/ui" "${STAGE_DIR}/creator/tools/build/"
cp "${ROOT_DIR}"/creator/tools/scripts/depth/*.py "${ROOT_DIR}/creator/tools/scripts/depth/requirements.txt" "${STAGE_DIR}/creator/tools/scripts/depth/"
cp -R "${ROOT_DIR}/creator/models/builtin" "${STAGE_DIR}/creator/models/"
cp "${ROOT_DIR}"/creator/src/shared/data/{modelCatalog,officialMasterRecipes,remote-host-suffixes}.json "${STAGE_DIR}/creator/src/shared/data/"
DEPLOY_FILES=(
  server-compile.sh backup.py verify_snapshot.py pull-backup.sh
  prune_releases.py deploy-release.sh
  beike-aigc.service beike-aigc-backup.service beike-aigc-backup.timer
  beike-aigc-release-prune.service beike-aigc-release-prune.timer
  env.production.example nginx.conf.example 部署说明.md
)
for file in "${DEPLOY_FILES[@]}"; do
  cp "${ROOT_DIR}/deploy/${file}" "${STAGE_DIR}/deploy/"
done
chmod +x "${STAGE_DIR}/deploy/backup.py" "${STAGE_DIR}/deploy/server-compile.sh" \
  "${STAGE_DIR}/deploy/prune_releases.py" "${STAGE_DIR}/deploy/deploy-release.sh"

echo "==> [4/4] 生成发布压缩包与 SHA-256 校验值"
cd "${BUILD_DIR}"
tar -czf "${RELEASE_NAME}.tar.gz" "${RELEASE_NAME}"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum "${RELEASE_NAME}.tar.gz" > "${RELEASE_NAME}.tar.gz.sha256"
else
  shasum -a 256 "${RELEASE_NAME}.tar.gz" > "${RELEASE_NAME}.tar.gz.sha256"
fi
# 同名并发构建不能覆盖已发布文件。
ln "${RELEASE_NAME}.tar.gz" "${TAR_PATH}"
mv "${RELEASE_NAME}.tar.gz.sha256" "${TAR_PATH}.sha256"

python3 "${ROOT_DIR}/deploy/prune_releases.py" --local-dir "${RELEASE_DIR}" --keep "${KEEP_LOCAL_RELEASES:-1}"

echo "[完成] 发布包已生成: ${TAR_PATH} (预编译二进制=${BUILT_BINARY})"
