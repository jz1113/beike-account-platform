#!/usr/bin/env bash
# 把服务器上最新一份已完成备份拉到本机，只保留最近 14 份。
set -euo pipefail
HOST="${1:-root@103.108.66.146}"
KEY="${BEIKE_BACKUP_KEY:-$HOME/.ssh/beike_backup_pull}"
DEST="${BEIKE_BACKUP_DIR:-$HOME/Backups/beike-platform}"
if [ ! -f "$KEY" ]; then
  echo "缺少备份专用密钥: $KEY" >&2
  exit 1
fi
mkdir -p "$DEST"
chmod 700 "$DEST"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
ssh -i "$KEY" -o BatchMode=yes -o RequestTTY=no -o StrictHostKeyChecking=accept-new "$HOST" >"$tmp/backup.tar"
tar -C "$DEST" -xf "$tmp/backup.tar"
python3 - "$DEST" <<'PY'
import pathlib, shutil, sys
root = pathlib.Path(sys.argv[1])
dirs = sorted(p for p in root.glob("20*T*Z") if p.is_dir())
for old in dirs[:-14]:
    shutil.rmtree(old)
PY
echo "已保存到 $DEST"
ls -d "$DEST"/20*T*Z
