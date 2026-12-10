#!/usr/bin/env bash
set -euo pipefail

# 贝壳 AIGC 内容管理平台 · 本机 -> 服务器秒级增量热同步脚本
# 适用场景：日常高频开发迭代，替代「全量打包 tar.gz + scp 整包上传」，只构建与同步改动模块。
# 特性：
#   1. 自动检测本次改动模块（后端 / 管理端前端 / 创作端前端），也支持手动指定 -b / -a / -c / --all
#   2. SSH ControlMaster 连接复用，全程零重复握手
#   3. 后端智能选择最快编译路径：PostgreSQL 静态交叉编译 / Zig CGO 交叉编译 / 服务器增量缓存编译
#   4. 仅改动前端时零停机直刷静态目录，无需重启 Go 后端进程
#   5. 后端替换与 deploy-release.sh 共用排他锁、原子切换、就绪探活，失败自动回滚上一版二进制
#
# 用法示例：
#   DEPLOY_TARGET=root@your-server ./deploy/fast-sync.sh         # 自动识别改动模块
#   ./deploy/fast-sync.sh -b                                     # 仅同步后端（可先在 .env.deploy 配置 DEPLOY_TARGET）
#   ./deploy/fast-sync.sh -a                                     # 仅同步管理端前端（零停机）
#   ./deploy/fast-sync.sh -c                                     # 仅同步创作端前端（零停机）
#   ./deploy/fast-sync.sh --all                                  # 全部增量同步
#   ./deploy/fast-sync.sh -b --dry-run                           # 预览本次同步计划，不执行上传

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RUNTIME_DIR="${ROOT_DIR}/.runtime"
STATE_FILE="${RUNTIME_DIR}/fast-sync.rev"
LOCAL_BIN_DIR="${RUNTIME_DIR}/fast-sync-bin"

# 支持从根目录 .env.deploy 读取默认部署配置（已被 .gitignore 忽略，不会入库）
if [[ -f "${ROOT_DIR}/.env.deploy" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "${ROOT_DIR}/.env.deploy"
  set +a
fi

DEPLOY_TARGET="${DEPLOY_TARGET:-}"
SERVER_ROOT="${SERVER_ROOT:-/opt/beike-aigc}"
REMOTE_SRC_CACHE="${REMOTE_SRC_CACHE:-${SERVER_ROOT}/src-cache}"
PUBLIC_READY_URL="${PUBLIC_READY_URL:-https://beikeagc.online/api/ready}"
FORCE_REMOTE_COMPILE="${FORCE_REMOTE_COMPILE:-0}"

DO_BACKEND=0
DO_ADMIN=0
DO_CREATOR=0
DO_DEPLOY_SCRIPTS=0
EXPLICIT_MODULES=0
SYNC_ALL=0
DRY_RUN=0
SKIP_BUILD=0
NO_RESTART=0
SKIP_PUBLIC_CHECK=0

usage() {
  cat <<'EOF'
用法: ./deploy/fast-sync.sh [选项]

模块选择（不传时根据 Git 改动自动识别）:
  -b, --backend         仅增量构建并热替换 Go 后端 (novel-server)
  -a, --admin           仅增量构建并同步管理端前端 (admin-web/dist)
  -c, --creator         仅增量构建并同步创作端前端 (creator/tools/build/ui 及静态资源)
      --deploy          同步 deploy/ 运维脚本（不覆盖已安装的 systemd unit）
      --all             同步后端 + 管理端前端 + 创作端前端

控制选项:
      --skip-build      跳过本机前端/后端构建，直接同步已有构建产物
      --no-restart      同步后端后不重启 systemd 服务
      --remote-compile  强制走服务器增量编译（跳过本机交叉编译）
      --no-public-check 仅验证服务器本机 /api/ready，跳过公网域名探活
      --dry-run         仅打印本次识别到的模块与执行计划，不真正上传
  -h, --help            显示帮助

环境变量（可写入根目录 .env.deploy 持久化，已加入 .gitignore）:
  DEPLOY_TARGET         必填，例如 root@your-server 或 ~/.ssh/config 中的 Host 别名
  PUBLIC_READY_URL      公网就绪探活地址（默认 https://beikeagc.online/api/ready，置空跳过）
  SERVER_ROOT           远端部署根目录（默认 /opt/beike-aigc）
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -b|--backend)
      DO_BACKEND=1
      EXPLICIT_MODULES=1
      shift
      ;;
    -a|--admin)
      DO_ADMIN=1
      EXPLICIT_MODULES=1
      shift
      ;;
    -c|--creator)
      DO_CREATOR=1
      EXPLICIT_MODULES=1
      shift
      ;;
    --deploy)
      DO_DEPLOY_SCRIPTS=1
      EXPLICIT_MODULES=1
      shift
      ;;
    --all)
      DO_BACKEND=1
      DO_ADMIN=1
      DO_CREATOR=1
      EXPLICIT_MODULES=1
      SYNC_ALL=1
      shift
      ;;
    --skip-build)
      SKIP_BUILD=1
      shift
      ;;
    --no-restart)
      NO_RESTART=1
      shift
      ;;
    --remote-compile)
      FORCE_REMOTE_COMPILE=1
      shift
      ;;
    --no-public-check)
      SKIP_PUBLIC_CHECK=1
      shift
      ;;
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "[错误] 未知参数: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

if [[ "${SKIP_PUBLIC_CHECK}" -eq 1 ]]; then
  PUBLIC_READY_URL=""
fi

# 1. 自动识别改动模块
detect_changed_modules() {
  local -a changed_paths=()
  local last_rev=""
  if [[ -f "${STATE_FILE}" ]]; then
    last_rev="$(tr -d '[:space:]' < "${STATE_FILE}" || true)"
  fi

  if git -C "${ROOT_DIR}" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    # 工作区未提交改动（含未跟踪文件，禁用八进制转义并用 NUL 分隔正确处理中文/空格路径）
    local entry="" xy="" item_path="" orig_path=""
    while IFS= read -r -d '' entry; do
      [[ -z "${entry}" ]] && continue
      xy="${entry:0:2}"
      item_path="${entry:3}"
      [[ -n "${item_path}" ]] && changed_paths+=("${item_path}")
      if [[ "${xy:0:1}" == "R" || "${xy:0:1}" == "C" || "${xy:1:1}" == "R" || "${xy:1:1}" == "C" ]]; then
        if IFS= read -r -d '' orig_path; then
          [[ -n "${orig_path}" ]] && changed_paths+=("${orig_path}")
        fi
      fi
    done < <(git -C "${ROOT_DIR}" -c core.quotepath=false status --porcelain -z)

    # 自上次同步以来的已提交改动
    if [[ -n "${last_rev}" ]] && git -C "${ROOT_DIR}" cat-file -e "${last_rev}^{commit}" 2>/dev/null; then
      while IFS= read -r -d '' item_path; do
        [[ -n "${item_path}" ]] && changed_paths+=("${item_path}")
      done < <(git -C "${ROOT_DIR}" -c core.quotepath=false diff --name-only -z "${last_rev}..HEAD")
    fi
  fi

  if [[ "${#changed_paths[@]}" -eq 0 ]]; then
    echo "[提示] 未检测到相对上次同步的 Git 改动（或首次使用尚无基线）。"
    echo "       请显式指定模块，例如："
    echo "         ./deploy/fast-sync.sh -b       # 仅同步后端"
    echo "         ./deploy/fast-sync.sh -a       # 仅同步管理端前端"
    echo "         ./deploy/fast-sync.sh -c       # 仅同步创作端前端"
    echo "         ./deploy/fast-sync.sh --all    # 全部增量同步"
    exit 0
  fi

  local path=""
  for path in "${changed_paths[@]}"; do
    case "${path}" in
      backend/*|creator/src/backend/*|creator/go.mod|creator/go.sum)
        DO_BACKEND=1
        ;;
      admin-web/*)
        DO_ADMIN=1
        ;;
      creator/*)
        DO_CREATOR=1
        ;;
      deploy/*)
        DO_DEPLOY_SCRIPTS=1
        ;;
    esac
  done

  if [[ "${DO_BACKEND}" -eq 0 && "${DO_ADMIN}" -eq 0 && "${DO_CREATOR}" -eq 0 && "${DO_DEPLOY_SCRIPTS}" -eq 0 ]]; then
    echo "[提示] 检测到文件改动，但均不属于 backend / admin-web / creator / deploy，无需同步生产服务。"
    exit 0
  fi
}

if [[ "${EXPLICIT_MODULES}" -eq 0 ]]; then
  detect_changed_modules
fi

SELECTED_LIST=()
[[ "${DO_BACKEND}" -eq 1 ]] && SELECTED_LIST+=("backend")
[[ "${DO_ADMIN}" -eq 1 ]] && SELECTED_LIST+=("admin-web")
[[ "${DO_CREATOR}" -eq 1 ]] && SELECTED_LIST+=("creator")
[[ "${DO_DEPLOY_SCRIPTS}" -eq 1 ]] && SELECTED_LIST+=("deploy")

echo "==> [计划] 本次增量同步模块: ${SELECTED_LIST[*]}"
if [[ "${DRY_RUN}" -eq 1 ]]; then
  echo "==> [Dry-Run] 仅预览计划，未执行构建与上传（DEPLOY_TARGET=${DEPLOY_TARGET:-<未设置>}）。"
  exit 0
fi

if [[ -z "${DEPLOY_TARGET}" ]]; then
  echo "[错误] 缺少必填环境变量 DEPLOY_TARGET。" >&2
  echo "       可临时传参：DEPLOY_TARGET=root@你的服务器IP ./deploy/fast-sync.sh -b" >&2
  echo "       或写入根目录 .env.deploy（已自动 gitignore）：" >&2
  echo "         echo 'DEPLOY_TARGET=root@你的服务器IP' > .env.deploy" >&2
  exit 1
fi

if ! command -v rsync >/dev/null 2>&1; then
  echo "[错误] 本机未检测到 rsync，请先安装 rsync。" >&2
  exit 1
fi

mkdir -p "${RUNTIME_DIR}" "${LOCAL_BIN_DIR}"
START_TS="$(date +%s)"

# 2. 建立 SSH ControlMaster 复用连接，全程共享单条 TCP 通道
SSH_CTL_PATH="/tmp/beike-fast-sync-$$.sock"
REMOTE_STAGE_DIR="${SERVER_ROOT}/.fast-sync-stage-$$"
STAGE_CREATED=0
SSH_OPTS=(
  -o BatchMode=yes
  -o ConnectTimeout=10
  -o ControlMaster=auto
  -o ControlPersist=60
  -o "ControlPath=${SSH_CTL_PATH}"
)

cleanup() {
  if [[ "${STAGE_CREATED}" -eq 1 && -S "${SSH_CTL_PATH}" ]]; then
    run_ssh "rm -rf $(printf '%q' "${REMOTE_STAGE_DIR}")" >/dev/null 2>&1 || true
  fi
  ssh -o "ControlPath=${SSH_CTL_PATH}" -O exit "${DEPLOY_TARGET}" >/dev/null 2>&1 || true
  rm -f "${SSH_CTL_PATH}"
}
trap cleanup EXIT

run_ssh() {
  ssh "${SSH_OPTS[@]}" "${DEPLOY_TARGET}" "$@"
}

run_rsync() {
  rsync -az -e "ssh ${SSH_OPTS[*]}" "$@"
}

quote_remote_path() {
  printf '%q' "$1"
}

# 辅助：执行本机 Go 命令（自动复用项目内 scripts/backend-go.mjs 的工具链查找逻辑）
run_local_go() {
  if command -v node >/dev/null 2>&1 && [[ -f "${ROOT_DIR}/scripts/backend-go.mjs" ]]; then
    node "${ROOT_DIR}/scripts/backend-go.mjs" "$@"
  elif command -v go >/dev/null 2>&1; then
    (cd "${ROOT_DIR}/backend" && go "$@")
  else
    return 127
  fi
}

echo "==> [1/4] 连接服务器并探测现网运行环境 (${DEPLOY_TARGET})"
IFS= read -r -d '' PROBE_SCRIPT <<'PROBE' || true
set -euo pipefail
if [[ ! -d "${SERVER_ROOT}/current" ]]; then
  echo "ERR_NO_CURRENT"
  exit 0
fi
arch_raw="$(uname -m)"
case "${arch_raw}" in
  x86_64|amd64) goarch="amd64" ;;
  aarch64|arm64) goarch="arm64" ;;
  *) goarch="${arch_raw}" ;;
esac
has_pg=0
if [[ -f /etc/beike-aigc/env.production ]] && grep -Eq '^DATABASE_URL=.+' /etc/beike-aigc/env.production; then
  has_pg=1
fi
has_rsync=0
command -v rsync >/dev/null 2>&1 && has_rsync=1
has_go=0
command -v go >/dev/null 2>&1 && has_go=1
printf 'OK arch=%s has_pg=%s has_rsync=%s has_go=%s\n' "${goarch}" "${has_pg}" "${has_rsync}" "${has_go}"
PROBE
REMOTE_INFO="$(printf '%s\n' "${PROBE_SCRIPT}" | run_ssh "SERVER_ROOT=$(printf '%q' "${SERVER_ROOT}") bash -s")"

if [[ "${REMOTE_INFO}" == "ERR_NO_CURRENT" ]]; then
  echo "[错误] 服务器尚未存在 ${SERVER_ROOT}/current，请先完成首次正式部署（见 deploy/部署说明.md）。" >&2
  exit 1
fi

TARGET_ARCH="amd64"
REMOTE_HAS_PG=0
REMOTE_HAS_RSYNC=0
REMOTE_HAS_GO=0
for token in ${REMOTE_INFO}; do
  case "${token}" in
    arch=*) TARGET_ARCH="${token#arch=}" ;;
    has_pg=*) REMOTE_HAS_PG="${token#has_pg=}" ;;
    has_rsync=*) REMOTE_HAS_RSYNC="${token#has_rsync=}" ;;
    has_go=*) REMOTE_HAS_GO="${token#has_go=}" ;;
  esac
done

if [[ "${REMOTE_HAS_RSYNC}" -ne 1 ]]; then
  echo "[错误] 服务器未安装 rsync，请先在服务器执行: apt-get install -y rsync (或 dnf install -y rsync)" >&2
  exit 1
fi

echo "    目标平台: linux/${TARGET_ARCH} | 数据库模式: $([[ "${REMOTE_HAS_PG}" -eq 1 ]] && echo 'PostgreSQL' || echo 'SQLite(CGO)')"

# 3. 按需本机构建
BACKEND_MODE="none" # local-bin | remote-compile
LOCAL_BIN_PATH="${LOCAL_BIN_DIR}/novel-server-linux-${TARGET_ARCH}"

if [[ "${DO_BACKEND}" -eq 1 ]]; then
  echo "==> [2/4] 准备 Go 后端 (linux/${TARGET_ARCH})"
  if [[ "${SKIP_BUILD}" -eq 1 && -x "${LOCAL_BIN_PATH}" ]]; then
    echo "    已指定 --skip-build，复用已有二进制: ${LOCAL_BIN_PATH}"
    BACKEND_MODE="local-bin"
  elif [[ "${FORCE_REMOTE_COMPILE}" -eq 0 ]]; then
    if [[ "${REMOTE_HAS_PG}" -eq 1 ]]; then
      echo "    --> 现网使用 PostgreSQL，本机极速交叉编译静态二进制 (CGO_ENABLED=0)..."
      if CGO_ENABLED=0 GOOS=linux GOARCH="${TARGET_ARCH}" run_local_go build -trimpath -ldflags="-s -w" -o "${LOCAL_BIN_PATH}" ./cmd/server; then
        BACKEND_MODE="local-bin"
      fi
    elif command -v zig >/dev/null 2>&1; then
      ZIG_ARCH="x86_64-linux-gnu"
      [[ "${TARGET_ARCH}" == "arm64" ]] && ZIG_ARCH="aarch64-linux-gnu"
      ZIG_GLIBC="${ZIG_GLIBC_VERSION:-2.35}"
      echo "    --> 检测到 zig，本机交叉编译 CGO 二进制 (${ZIG_ARCH}.${ZIG_GLIBC})..."
      if CC="zig cc -target ${ZIG_ARCH}.${ZIG_GLIBC}" CXX="zig c++ -target ${ZIG_ARCH}.${ZIG_GLIBC}" \
        CGO_ENABLED=1 GOOS=linux GOARCH="${TARGET_ARCH}" \
        run_local_go build -trimpath -ldflags="-s -w" -o "${LOCAL_BIN_PATH}" ./cmd/server; then
        BACKEND_MODE="local-bin"
      fi
    elif [[ "${TARGET_ARCH}" == "amd64" ]] && command -v x86_64-linux-gnu-gcc >/dev/null 2>&1; then
      echo "    --> 检测到 x86_64-linux-gnu-gcc，本机交叉编译 CGO 二进制..."
      if CC=x86_64-linux-gnu-gcc CGO_ENABLED=1 GOOS=linux GOARCH=amd64 \
        run_local_go build -trimpath -ldflags="-s -w" -o "${LOCAL_BIN_PATH}" ./cmd/server; then
        BACKEND_MODE="local-bin"
      fi
    fi
  fi

  if [[ "${BACKEND_MODE}" == "none" ]]; then
    if [[ "${REMOTE_HAS_GO}" -ne 1 ]]; then
      echo "[错误] 本机无法交叉编译 SQLite CGO 二进制，且服务器未安装 Go。请在本机安装 zig (brew install zig) 或在服务器安装 Go。" >&2
      exit 1
    fi
    echo "    --> 切换为「增量同步源码 -> 服务器原生缓存编译」模式 (${REMOTE_SRC_CACHE})"
    BACKEND_MODE="remote-compile"
  fi
fi

if [[ "${DO_ADMIN}" -eq 1 && "${SKIP_BUILD}" -eq 0 ]]; then
  echo "==> [2/4] 构建管理端前端 (admin-web/dist)"
  npm --prefix "${ROOT_DIR}/admin-web" run build
fi

if [[ "${DO_CREATOR}" -eq 1 && "${SKIP_BUILD}" -eq 0 ]]; then
  echo "==> [2/4] 构建创作端前端 (creator/tools/build/ui)"
  npx --yes pnpm@10.13.1 --dir "${ROOT_DIR}/creator" run build:ui
fi

# 4. 增量 rsync 上传至远端 staging 暂存区（不无锁直写线上运行目录）
echo "==> [3/4] 执行增量 rsync 同步（先入 staging，再在排他锁内原子切换）"

if [[ "${DO_ADMIN}" -eq 1 || "${DO_CREATOR}" -eq 1 || "${DO_DEPLOY_SCRIPTS}" -eq 1 || ( "${DO_BACKEND}" -eq 1 && "${BACKEND_MODE}" == "local-bin" ) ]]; then
  run_ssh "mkdir -p $(quote_remote_path "${REMOTE_STAGE_DIR}")"
  STAGE_CREATED=1
fi

if [[ "${DO_ADMIN}" -eq 1 ]]; then
  if [[ ! -d "${ROOT_DIR}/admin-web/dist" ]]; then
    echo "[错误] 缺少 ${ROOT_DIR}/admin-web/dist，请先去掉 --skip-build 进行构建。" >&2
    exit 1
  fi
  echo "    --> 增量传输 admin-web/dist/ -> staging (零停机切换)"
  run_ssh "mkdir -p $(quote_remote_path "${REMOTE_STAGE_DIR}/dist")"
  run_rsync --delete --link-dest="${SERVER_ROOT}/current/dist" \
    "${ROOT_DIR}/admin-web/dist/" "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_STAGE_DIR}/dist/")"
fi

if [[ "${DO_CREATOR}" -eq 1 ]]; then
  if [[ ! -d "${ROOT_DIR}/creator/tools/build/ui" ]]; then
    echo "[错误] 缺少 ${ROOT_DIR}/creator/tools/build/ui，请先去掉 --skip-build 进行构建。" >&2
    exit 1
  fi
  echo "    --> 增量传输 creator 前端与静态资源 -> staging (零停机切换)"
  run_ssh "mkdir -p $(quote_remote_path "${REMOTE_STAGE_DIR}/creator/tools/build/ui") $(quote_remote_path "${REMOTE_STAGE_DIR}/creator/tools/scripts/depth") $(quote_remote_path "${REMOTE_STAGE_DIR}/creator/models/builtin") $(quote_remote_path "${REMOTE_STAGE_DIR}/creator/src/shared/data")"
  run_rsync --delete --link-dest="${SERVER_ROOT}/current/creator/tools/build/ui" \
    "${ROOT_DIR}/creator/tools/build/ui/" "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_STAGE_DIR}/creator/tools/build/ui/")"
  run_rsync "${ROOT_DIR}"/creator/tools/scripts/depth/*.py "${ROOT_DIR}/creator/tools/scripts/depth/requirements.txt" \
    "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_STAGE_DIR}/creator/tools/scripts/depth/")"
  run_rsync --delete --link-dest="${SERVER_ROOT}/current/creator/models/builtin" \
    "${ROOT_DIR}/creator/models/builtin/" "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_STAGE_DIR}/creator/models/builtin/")"
  run_rsync "${ROOT_DIR}"/creator/src/shared/data/{modelCatalog,officialMasterRecipes,remote-host-suffixes}.json \
    "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_STAGE_DIR}/creator/src/shared/data/")"
fi

if [[ "${DO_DEPLOY_SCRIPTS}" -eq 1 ]]; then
  echo "    --> 同步 deploy/ 脚本 -> staging"
  run_ssh "mkdir -p $(quote_remote_path "${REMOTE_STAGE_DIR}/deploy")"
  run_rsync --exclude='tests/' --exclude='env.production' --exclude='.env*' \
    "${ROOT_DIR}/deploy/" "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_STAGE_DIR}/deploy/")"
fi

if [[ "${DO_BACKEND}" -eq 1 ]]; then
  if [[ "${BACKEND_MODE}" == "local-bin" ]]; then
    echo "    --> 增量传输 novel-server 二进制 -> staging"
    run_rsync "${LOCAL_BIN_PATH}" "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_STAGE_DIR}/.novel-server.new")"
  else
    echo "    --> 增量同步 Go 源码 -> ${REMOTE_SRC_CACHE}/"
    run_ssh "mkdir -p $(quote_remote_path "${REMOTE_SRC_CACHE}/backend") $(quote_remote_path "${REMOTE_SRC_CACHE}/creator/src/backend")"
    run_rsync --delete \
      --exclude='bin/' \
      --exclude='data/' \
      --exclude='*_test.go' \
      --exclude='testdata/' \
      --exclude='novel-server' \
      --exclude='run_jd_posts' \
      --exclude='setup_jd_graphic_sop' \
      --exclude='*.exe' \
      --exclude='.jwt_secret' \
      --exclude='admin-init-password.txt' \
      --exclude='.env' \
      --exclude='.env.*' \
      --exclude='*.db*' \
      "${ROOT_DIR}/backend/" "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_SRC_CACHE}/backend/")"
    run_rsync "${ROOT_DIR}/creator/go.mod" "${ROOT_DIR}/creator/go.sum" "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_SRC_CACHE}/creator/")"
    run_rsync --delete \
      --exclude='*_test.go' \
      --exclude='testdata/' \
      "${ROOT_DIR}/creator/src/backend/" "${DEPLOY_TARGET}:$(quote_remote_path "${REMOTE_SRC_CACHE}/creator/src/backend/")"
  fi
fi

# 5. 远端排他锁内原子切换、权限修正、后端热替换与探活（失败自动回滚）
echo "==> [4/4] 远端排他锁内原子生效与探活校验"
run_ssh \
  "SERVER_ROOT=$(printf '%q' "${SERVER_ROOT}") REMOTE_SRC_CACHE=$(printf '%q' "${REMOTE_SRC_CACHE}") REMOTE_STAGE_DIR=$(printf '%q' "${REMOTE_STAGE_DIR}") DO_BACKEND=$(printf '%q' "${DO_BACKEND}") BACKEND_MODE=$(printf '%q' "${BACKEND_MODE}") DO_ADMIN=$(printf '%q' "${DO_ADMIN}") DO_CREATOR=$(printf '%q' "${DO_CREATOR}") DO_DEPLOY_SCRIPTS=$(printf '%q' "${DO_DEPLOY_SCRIPTS}") NO_RESTART=$(printf '%q' "${NO_RESTART}") PUBLIC_READY_URL=$(printf '%q' "${PUBLIC_READY_URL}") bash -s" <<'REMOTE'
set -euo pipefail

LOCK_FILE="${SERVER_ROOT}/.release.lock"
CURRENT_DIR="$(readlink -f "${SERVER_ROOT}/current")"
trap 'rm -rf "${REMOTE_STAGE_DIR}"' EXIT

verify_ready_url() {
  local url="$1"
  local timeout="${2:-3}"
  local body
  body="$(curl -fsS --max-time "${timeout}" "${url}" 2>/dev/null)" || return 1
  /usr/bin/python3 -c '
import json, sys
try:
    payload = json.loads(sys.stdin.read())
except Exception:
    sys.exit(1)
sys.exit(0 if isinstance(payload, dict) and payload.get("success") is True else 1)
' <<<"${body}"
}

extract_server_addr() {
  local raw=""
  if [[ -f /etc/beike-aigc/env.production ]]; then
    raw="$(grep -E '^SERVER_ADDR=' /etc/beike-aigc/env.production | tail -n 1 | cut -d= -f2- | tr -d "\"'[:space:]")" || true
  fi
  if [[ -z "${raw}" ]]; then
    raw="127.0.0.1:18090"
  elif [[ "${raw}" == :* ]]; then
    raw="127.0.0.1${raw}"
  elif [[ "${raw}" == 0.0.0.0:* ]]; then
    raw="127.0.0.1:${raw#0.0.0.0:}"
  fi
  printf '%s\n' "${raw}"
}

LOCAL_READY_URL="http://$(extract_server_addr)/api/ready"

(
  flock -x 200

  if [[ "${DO_ADMIN}" -eq 1 && -d "${REMOTE_STAGE_DIR}/dist" ]]; then
    mkdir -p "${CURRENT_DIR}/dist"
    rsync -a --delete --delay-updates "${REMOTE_STAGE_DIR}/dist/" "${CURRENT_DIR}/dist/"
    chown -R beike-aigc:beike-aigc "${CURRENT_DIR}/dist"
  fi
  if [[ "${DO_CREATOR}" -eq 1 && -d "${REMOTE_STAGE_DIR}/creator" ]]; then
    mkdir -p "${CURRENT_DIR}/creator/tools/build/ui" "${CURRENT_DIR}/creator/tools/scripts/depth" "${CURRENT_DIR}/creator/models/builtin" "${CURRENT_DIR}/creator/src/shared/data"
    rsync -a --delete --delay-updates "${REMOTE_STAGE_DIR}/creator/tools/build/ui/" "${CURRENT_DIR}/creator/tools/build/ui/"
    rsync -a --delay-updates "${REMOTE_STAGE_DIR}/creator/tools/scripts/depth/" "${CURRENT_DIR}/creator/tools/scripts/depth/"
    rsync -a --delete --delay-updates "${REMOTE_STAGE_DIR}/creator/models/builtin/" "${CURRENT_DIR}/creator/models/builtin/"
    rsync -a --delay-updates "${REMOTE_STAGE_DIR}/creator/src/shared/data/" "${CURRENT_DIR}/creator/src/shared/data/"
    chown -R beike-aigc:beike-aigc "${CURRENT_DIR}/creator"
  fi
  if [[ "${DO_DEPLOY_SCRIPTS}" -eq 1 && -d "${REMOTE_STAGE_DIR}/deploy" ]]; then
    mkdir -p "${CURRENT_DIR}/deploy"
    rsync -a --delay-updates "${REMOTE_STAGE_DIR}/deploy/" "${CURRENT_DIR}/deploy/"
    chown -R beike-aigc:beike-aigc "${CURRENT_DIR}/deploy"
  fi

  if [[ "${DO_BACKEND}" -eq 1 ]]; then
    NEW_BIN="${CURRENT_DIR}/backend/.novel-server.new"
    CUR_BIN="${CURRENT_DIR}/backend/novel-server"
    PREV_BIN="${CURRENT_DIR}/backend/.novel-server.prev"

    if [[ "${BACKEND_MODE}" == "remote-compile" ]]; then
      echo "    --> 服务器增量编译 novel-server (CGO_ENABLED=1)..."
      cd "${REMOTE_SRC_CACHE}/backend"
      export CGO_ENABLED=1
      export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
      go build -trimpath -ldflags="-s -w" -o "${NEW_BIN}" ./cmd/server
    else
      mv -f "${REMOTE_STAGE_DIR}/.novel-server.new" "${NEW_BIN}"
    fi

    chmod 0755 "${NEW_BIN}"
    chown beike-aigc:beike-aigc "${NEW_BIN}"

    if [[ -f "${CUR_BIN}" ]]; then
      cp -a "${CUR_BIN}" "${PREV_BIN}"
    fi

    mv -f "${NEW_BIN}" "${CUR_BIN}"

    rollback_bin() {
      echo "[告警] 探活失败，自动回滚至上一版 novel-server..." >&2
      if [[ -f "${PREV_BIN}" ]]; then
        mv -f "${PREV_BIN}" "${CUR_BIN}"
        systemctl restart beike-aigc.service || true
        for _ in $(seq 1 15); do
          if verify_ready_url "${LOCAL_READY_URL}" 3; then
            echo "[已回滚] 上一版服务已恢复就绪: ${LOCAL_READY_URL}" >&2
            return 0
          fi
          sleep 1
        done
      fi
      echo "[严重告警] 回滚后探活仍未通过，请立即检查 journalctl -u beike-aigc -n 80" >&2
    }

    if [[ "${NO_RESTART}" -eq 0 ]]; then
      systemctl restart beike-aigc.service

      local_ok=0
      for _ in $(seq 1 20); do
        if verify_ready_url "${LOCAL_READY_URL}" 3; then
          local_ok=1
          break
        fi
        sleep 1
      done
      if [[ "${local_ok}" -ne 1 ]]; then
        rollback_bin
        echo "[错误] 本机就绪探活失败: ${LOCAL_READY_URL}" >&2
        exit 1
      fi

      if [[ -n "${PUBLIC_READY_URL}" ]]; then
        public_ok=0
        for _ in $(seq 1 5); do
          if verify_ready_url "${PUBLIC_READY_URL}" 5; then
            public_ok=1
            break
          fi
          sleep 1
        done
        if [[ "${public_ok}" -ne 1 ]]; then
          rollback_bin
          echo "[错误] 公网就绪探活失败: ${PUBLIC_READY_URL}" >&2
          exit 1
        fi
      fi
      echo "    --> 后端热替换并探活通过: ${LOCAL_READY_URL}"
    else
      echo "    --> 已跳过重启 (--no-restart)，新二进制已就位。"
    fi
  else
    echo "    --> 仅同步前端/静态资源，零停机立即生效（无需重启服务）。"
  fi
) 200>"${LOCK_FILE}"
REMOTE
STAGE_CREATED=0

# 6. 仅在全量同步（自动识别全部改动或 --all）成功生效后推进全局 Git HEAD 基线，防止局部同步导致下次漏发其他模块
SHOULD_UPDATE_REV=0
if [[ "${EXPLICIT_MODULES}" -eq 0 || "${SYNC_ALL}" -eq 1 || ( "${DO_BACKEND}" -eq 1 && "${DO_ADMIN}" -eq 1 && "${DO_CREATOR}" -eq 1 && "${DO_DEPLOY_SCRIPTS}" -eq 1 ) ]]; then
  if [[ "${DO_BACKEND}" -eq 0 || "${NO_RESTART}" -eq 0 ]]; then
    SHOULD_UPDATE_REV=1
  fi
fi
if [[ "${SHOULD_UPDATE_REV}" -eq 1 ]] && git -C "${ROOT_DIR}" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  git -C "${ROOT_DIR}" rev-parse HEAD > "${STATE_FILE}"
elif [[ "${EXPLICIT_MODULES}" -eq 1 ]]; then
  echo "[提示] 本次为局部模块同步 (${SELECTED_LIST[*]})，保持全局基线 ${STATE_FILE} 不变，避免下次自动识别漏发其他模块。"
fi

ELAPSED="$(( $(date +%s) - START_TS ))"
echo "[完成] 增量热同步成功 (${SELECTED_LIST[*]})，总耗时 ${ELAPSED}s。"
