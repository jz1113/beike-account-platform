#!/usr/bin/env bash
set -euo pipefail

# 贝壳 AIGC 内容管理平台 · 一键原子发版与自动清理脚本
# 流程：本机校验 -> 上传 -> 加锁解包 -> 原子切换 current -> 重启并探活 -> 锁内自动删旧版（默认只留 1 版）
# 说明：远端需以 root 身份通过 SSH 免密执行（因涉及 /opt/beike-aigc、systemd 与 nginx -t）；
#       默认沿用现网已有 systemd unit，仅首次缺省安装或设置 SYNC_SYSTEMD_UNITS=1 时覆盖同步。

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RELEASE_DIR="${RELEASE_DIR:-${ROOT_DIR}/release}"
DEPLOY_TARGET="${DEPLOY_TARGET:-}"
KEEP_RELEASES="${KEEP_RELEASES:-1}"
PUBLIC_READY_URL="${PUBLIC_READY_URL:-https://beikeagc.online/api/ready}"
SYNC_SYSTEMD_UNITS="${SYNC_SYSTEMD_UNITS:-0}"

if [[ -z "${DEPLOY_TARGET}" ]]; then
  echo "缺少必填环境变量 DEPLOY_TARGET（例如 DEPLOY_TARGET=root@your-server）" >&2
  exit 1
fi

if ! [[ "${KEEP_RELEASES}" =~ ^[1-9][0-9]*$ ]]; then
  echo "KEEP_RELEASES 必须为 >= 1 的整数，当前为: ${KEEP_RELEASES}" >&2
  exit 1
fi

TAR_PATH="${1:-}"
if [[ -z "${TAR_PATH}" ]]; then
  TAR_PATH="$(
    find "${RELEASE_DIR}" -maxdepth 1 -type f -name 'beike-aigc-*.tar.gz' ! -name '*.staging*' 2>/dev/null \
      | LC_ALL=C sort -r \
      | head -n 1
  )"
fi

if [[ -z "${TAR_PATH}" || ! -f "${TAR_PATH}" ]]; then
  echo "未找到可发布的压缩包，请先执行 ./deploy/build-release.sh 或传入包路径" >&2
  exit 1
fi

TAR_DIR="$(cd "$(dirname "${TAR_PATH}")" && pwd)"
TAR_NAME="$(basename "${TAR_PATH}")"
TAR_PATH="${TAR_DIR}/${TAR_NAME}"
SHA_PATH="${TAR_PATH}.sha256"
RELEASE_NAME="${TAR_NAME%.tar.gz}"

if [[ ! -s "${SHA_PATH}" ]]; then
  echo "缺少有效的 SHA-256 校验文件: ${SHA_PATH}" >&2
  exit 1
fi

echo "==> [1/4] 本机校验发布包完整性: ${TAR_NAME}"
(
  cd "${TAR_DIR}"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c "${TAR_NAME}.sha256"
  else
    shasum -a 256 -c "${TAR_NAME}.sha256"
  fi
)

REMOTE_STAGE_DIR="/tmp/.beike-deploy-${RELEASE_NAME}-$$"
echo "==> [2/4] 上传发布包至 ${DEPLOY_TARGET}:${REMOTE_STAGE_DIR}/"
ssh -o BatchMode=yes "${DEPLOY_TARGET}" "mkdir -p $(printf '%q' "${REMOTE_STAGE_DIR}") && chmod 0700 $(printf '%q' "${REMOTE_STAGE_DIR}")"
scp -o BatchMode=yes "${TAR_PATH}" "${SHA_PATH}" "${DEPLOY_TARGET}:${REMOTE_STAGE_DIR}/"

echo "==> [3/4] 远端原子切换、探活并锁内自动清理旧版本 (KEEP_RELEASES=${KEEP_RELEASES}, SYNC_SYSTEMD_UNITS=${SYNC_SYSTEMD_UNITS})"
ssh -o BatchMode=yes "${DEPLOY_TARGET}" \
  "TAR_NAME=$(printf '%q' "${TAR_NAME}") RELEASE_NAME=$(printf '%q' "${RELEASE_NAME}") KEEP_RELEASES=$(printf '%q' "${KEEP_RELEASES}") PUBLIC_READY_URL=$(printf '%q' "${PUBLIC_READY_URL}") REMOTE_STAGE_DIR=$(printf '%q' "${REMOTE_STAGE_DIR}") SYNC_SYSTEMD_UNITS=$(printf '%q' "${SYNC_SYSTEMD_UNITS}") bash -s" <<'REMOTE'
set -euo pipefail

SERVER_ROOT="/opt/beike-aigc"
RELEASES_DIR="${SERVER_ROOT}/releases"
STAGING_DIR="${RELEASES_DIR}/${RELEASE_NAME}.staging-$$"
TARGET_DIR="${RELEASES_DIR}/${RELEASE_NAME}"
LOCK_FILE="${SERVER_ROOT}/.release.lock"
UNIT_BACKUP_DIR="/tmp/.beike-unit-backup-$$"

cleanup_staging() {
  rm -rf -- "${STAGING_DIR}" "${REMOTE_STAGE_DIR}" "${UNIT_BACKUP_DIR}"
}
trap cleanup_staging EXIT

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

SERVER_ADDR="$(extract_server_addr)"
LOCAL_READY_URL="http://${SERVER_ADDR}/api/ready"

(
  flock -x 200

  cd "${REMOTE_STAGE_DIR}"
  sha256sum -c "${TAR_NAME}.sha256"

  if [[ -e "${TARGET_DIR}" ]]; then
    echo "目标版本目录已存在，拒绝覆盖: ${TARGET_DIR}" >&2
    exit 1
  fi

  mkdir -p "${RELEASES_DIR}" "${STAGING_DIR}"
  tar -xzf "${REMOTE_STAGE_DIR}/${TAR_NAME}" -C "${STAGING_DIR}" --strip-components=1
  rm -rf -- "${REMOTE_STAGE_DIR}"

  if [[ ! -x "${STAGING_DIR}/backend/novel-server" ]]; then
    if [[ -f /etc/beike-aigc/env.production ]] \
      && grep -Eq '^DATABASE_URL=.+' /etc/beike-aigc/env.production \
      && [[ -x "${STAGING_DIR}/backend/novel-server-pg" ]]; then
      cp -a "${STAGING_DIR}/backend/novel-server-pg" "${STAGING_DIR}/backend/novel-server"
      chmod 0755 "${STAGING_DIR}/backend/novel-server"
    else
      bash "${STAGING_DIR}/deploy/server-compile.sh"
    fi
  fi

  chown -R beike-aigc:beike-aigc "${STAGING_DIR}"
  mv "${STAGING_DIR}" "${TARGET_DIR}"

  PRUNE_UPDATED=0
  PRUNE_HAD_PREV=0
  mkdir -p "${UNIT_BACKUP_DIR}/systemd"
  if [[ -f "${TARGET_DIR}/deploy/prune_releases.py" ]]; then
    if [[ -f /usr/local/sbin/beike-aigc-prune-releases ]]; then
      cp -a /usr/local/sbin/beike-aigc-prune-releases "${UNIT_BACKUP_DIR}/beike-aigc-prune-releases"
      PRUNE_HAD_PREV=1
    fi
    install -m 0755 -o root -g root "${TARGET_DIR}/deploy/prune_releases.py" /usr/local/sbin/beike-aigc-prune-releases
    PRUNE_UPDATED=1
  fi

  SYSTEMD_CHANGED=0
  UPDATED_UNITS=()
  CREATED_UNITS=()
  for unit in beike-aigc.service beike-aigc-backup.service beike-aigc-backup.timer beike-aigc-release-prune.service beike-aigc-release-prune.timer; do
    unit_dst="/etc/systemd/system/${unit}"
    if [[ -f "${TARGET_DIR}/deploy/${unit}" ]] && { [[ ! -f "${unit_dst}" ]] || [[ "${SYNC_SYSTEMD_UNITS}" == "1" ]]; }; then
      if [[ -f "${unit_dst}" ]]; then
        cp -a "${unit_dst}" "${UNIT_BACKUP_DIR}/systemd/${unit}"
        UPDATED_UNITS+=("${unit}")
      else
        CREATED_UNITS+=("${unit}")
      fi
      install -m 0644 -o root -g root "${TARGET_DIR}/deploy/${unit}" "${unit_dst}"
      SYSTEMD_CHANGED=1
    fi
  done
  if [[ "${SYSTEMD_CHANGED}" -eq 1 ]]; then
    systemctl daemon-reload
    systemctl enable beike-aigc-backup.timer beike-aigc-release-prune.timer >/dev/null 2>&1 || true
    systemctl restart beike-aigc-backup.timer beike-aigc-release-prune.timer >/dev/null 2>&1 || true
  fi

  PREV_TARGET=""
  if [[ -L "${SERVER_ROOT}/current" ]]; then
    PREV_TARGET="$(readlink -f "${SERVER_ROOT}/current" || true)"
  fi

  nginx -t

  rollback_release() {
    echo "探活失败，正在回滚到上一版本: ${PREV_TARGET:-<none>}" >&2
    if [[ "${PRUNE_UPDATED}" -eq 1 ]]; then
      if [[ "${PRUNE_HAD_PREV}" -eq 1 && -f "${UNIT_BACKUP_DIR}/beike-aigc-prune-releases" ]]; then
        install -m 0755 -o root -g root "${UNIT_BACKUP_DIR}/beike-aigc-prune-releases" /usr/local/sbin/beike-aigc-prune-releases || true
      else
        rm -f -- /usr/local/sbin/beike-aigc-prune-releases || true
      fi
    fi
    if [[ "${SYSTEMD_CHANGED}" -eq 1 ]]; then
      for unit in "${UPDATED_UNITS[@]}"; do
        if [[ -f "${UNIT_BACKUP_DIR}/systemd/${unit}" ]]; then
          install -m 0644 -o root -g root "${UNIT_BACKUP_DIR}/systemd/${unit}" "/etc/systemd/system/${unit}" || true
        fi
      done
      for unit in "${CREATED_UNITS[@]}"; do
        rm -f -- "/etc/systemd/system/${unit}" || true
      done
      systemctl daemon-reload || true
      systemctl restart beike-aigc-backup.timer beike-aigc-release-prune.timer >/dev/null 2>&1 || true
    fi
    if [[ -n "${PREV_TARGET}" && -d "${PREV_TARGET}" ]]; then
      ln -sfn "${PREV_TARGET}" "${SERVER_ROOT}/.current.next"
      mv -Tf "${SERVER_ROOT}/.current.next" "${SERVER_ROOT}/current"
      systemctl restart beike-aigc.service || true
      rollback_ok=0
      for _ in $(seq 1 15); do
        if verify_ready_url "${LOCAL_READY_URL}" 3; then
          rollback_ok=1
          break
        fi
        sleep 1
      done
      if [[ "${rollback_ok}" -ne 1 ]]; then
        echo "[严重告警] 回滚后本机就绪复查未通过: ${LOCAL_READY_URL}" >&2
      else
        echo "回滚后本机就绪复查通过: ${LOCAL_READY_URL}" >&2
      fi
    else
      rm -f -- "${SERVER_ROOT}/current" "${SERVER_ROOT}/.current.next"
      systemctl stop beike-aigc.service || true
    fi
    rm -rf -- "${TARGET_DIR}"
  }

  ln -sfn "${TARGET_DIR}" "${SERVER_ROOT}/.current.next"
  mv -Tf "${SERVER_ROOT}/.current.next" "${SERVER_ROOT}/current"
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
    rollback_release
    echo "本机就绪探活失败: ${LOCAL_READY_URL}" >&2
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
      rollback_release
      echo "公网就绪探活失败: ${PUBLIC_READY_URL}" >&2
      exit 1
    fi
  fi

  echo "==> [4/4] 探活通过，锁内清理历史旧版并仅保留当前 ${KEEP_RELEASES} 版"
  /usr/bin/python3 /usr/local/sbin/beike-aigc-prune-releases \
    --server-root "${SERVER_ROOT}" \
    --keep "${KEEP_RELEASES}" \
    --require-ready "${LOCAL_READY_URL}" \
    --clean-tmp \
    --held-lock
) 200>"${LOCK_FILE}"

ls -la "${RELEASES_DIR}"
REMOTE

echo "[完成] 生产发版与自动清理已成功完成: ${RELEASE_NAME}"
