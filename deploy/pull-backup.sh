#!/usr/bin/env bash
# 将服务器最新一份已完成备份流式拉取到本机目录，校验完整性后清理旧备份（默认保留最新 1 份）。
set -euo pipefail

HOST="${1:-${BEIKE_BACKUP_HOST:-}}"
KEY="${BEIKE_BACKUP_KEY:-$HOME/.ssh/beike_backup_pull}"
DEST="${BEIKE_BACKUP_DIR:-$HOME/Backups/beike-platform}"
KEEP="${BEIKE_BACKUP_KEEP:-1}"

if [ -z "$HOST" ]; then
  echo "请传入备份目标主机（例如 $0 root@your-server）或设置环境变量 BEIKE_BACKUP_HOST" >&2
  exit 1
fi

if ! [[ "$KEEP" =~ ^[1-9][0-9]*$ ]]; then
  echo "BEIKE_BACKUP_KEEP 必须为 >= 1 的整数，当前为: $KEEP" >&2
  exit 1
fi
if [ ! -f "$KEY" ]; then
  echo "缺少备份专用密钥: $KEY" >&2
  exit 1
fi

mkdir -p "$DEST"
chmod 700 "$DEST"

if [ "${BEIKE_PULL_LOCKED:-}" != "1" ]; then
  if command -v flock >/dev/null 2>&1; then
    exec 200>"$DEST/.pull.lock"
    if ! flock -n 200; then
      echo "已有备份拉取任务在运行，跳过本次执行" >&2
      exit 1
    fi
    export BEIKE_PULL_LOCKED=1
  elif [ -x /usr/bin/lockf ]; then
    BEIKE_PULL_LOCKED=1 exec /usr/bin/lockf -ks -t 0 "$DEST/.pull.lock" "$0" "$@"
  else
    echo "未检测到 flock 或 /usr/bin/lockf，无法保证并发互斥" >&2
    exit 1
  fi
fi

# 清理上次异常中断残留的暂存目录
find -H "$DEST" -maxdepth 1 -mindepth 1 -type d -name '.pull-staging.*' -exec rm -rf -- {} +

SSH=(
  ssh -i "$KEY"
  -o BatchMode=yes
  -o RequestTTY=no
  -o StrictHostKeyChecking=accept-new
  -o ConnectTimeout=15
  -o ServerAliveInterval=15
  -o ServerAliveCountMax=20
)

LATEST_NAME=$("${SSH[@]}" "$HOST" latest)
if ! [[ "$LATEST_NAME" =~ ^20[0-9]{6}T[0-9]{6}Z$ ]]; then
  echo "无法识别服务器返回的最新备份名: $LATEST_NAME" >&2
  exit 1
fi

verify_snapshot() {
  python3 "$(dirname "$0")/verify_snapshot.py" "$1"
}

now_str() {
  date '+%Y-%m-%d %H:%M:%S'
}

if [ -d "$DEST/$LATEST_NAME" ] && [ ! -L "$DEST/$LATEST_NAME" ] && verify_snapshot "$DEST/$LATEST_NAME" 2>/dev/null; then
  verify_snapshot "$DEST/$LATEST_NAME"
  echo "[$(now_str)] 本地已是最新完整备份 ${LATEST_NAME}，跳过重复下载"
else
  stage=$(mktemp -d "$DEST/.pull-staging.XXXXXX")
  trap 'rm -rf -- "${stage:-}"' EXIT
  # 显式传入第一步获取的 LATEST_NAME，消除两次 SSH 之间新备份完成导致的名称漂移竞态
  "${SSH[@]}" "$HOST" "$LATEST_NAME" | tar -C "$stage" -xf -
  if [ ! -d "$stage/$LATEST_NAME" ] || [ -L "$stage/$LATEST_NAME" ]; then
    echo "流式拉取结果缺少目标目录: $LATEST_NAME" >&2
    exit 1
  fi
  verify_snapshot "$stage/$LATEST_NAME"
  if [ -e "$DEST/$LATEST_NAME" ]; then
    rm -rf -- "$DEST/$LATEST_NAME"
  fi
  mv "$stage/$LATEST_NAME" "$DEST/$LATEST_NAME"
  chmod -R go-rwx "$DEST/$LATEST_NAME"
  echo "[$(now_str)] 已完成流式拉取与 SHA-256 校验：${DEST}/${LATEST_NAME}"
fi

# 确认最新完整备份落地后再清理旧备份
removed=$(python3 - "$(dirname "$0")" "$DEST" "$LATEST_NAME" "$KEEP" <<'PYTHON'
import pathlib
import sys

sys.path.insert(0, sys.argv[1])
from verify_snapshot import cleanup_old_snapshots

print(cleanup_old_snapshots(pathlib.Path(sys.argv[2]), sys.argv[3], int(sys.argv[4])))
PYTHON
)

echo "[$(now_str)] 已保存到 ${DEST}（保留最新 ${KEEP} 份，清理旧备份 ${removed} 份）"
ls -d "$DEST"/20*T*Z
