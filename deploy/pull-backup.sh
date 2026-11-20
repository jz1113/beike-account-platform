#!/usr/bin/env bash
# 将服务器最新一份已完成备份流式拉取到本机桌面目录，校验完整性后清理旧备份（默认保留最新 1 份）。
set -euo pipefail

HOST="${1:-root@103.108.66.146}"
KEY="${BEIKE_BACKUP_KEY:-$HOME/.ssh/beike_backup_pull}"
DEST="${BEIKE_BACKUP_DIR:-$HOME/Desktop/贝壳平台备份}"
KEEP="${BEIKE_BACKUP_KEEP:-1}"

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
  BEIKE_PULL_LOCKED=1 exec /usr/bin/lockf -ks -t 0 "$DEST/.pull.lock" "$0" "$@"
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

REMOTE_NAME=$("${SSH[@]}" "$HOST" latest)
if ! [[ "$REMOTE_NAME" =~ ^20[0-9]{6}T[0-9]{6}Z$ ]]; then
  echo "无法识别服务器返回的最新备份名: $REMOTE_NAME" >&2
  exit 1
fi

verify_snapshot() {
  python3 - "$1" <<'PY'
import datetime, hashlib, json, pathlib, re, sys

source = pathlib.Path(sys.argv[1]).resolve(strict=True)

def file_hash(path):
    digest = hashlib.sha256()
    with path.open('rb') as f:
        for block in iter(lambda: f.read(1 << 20), b''):
            digest.update(block)
    return digest.hexdigest()

def check_key(key):
    if not key.startswith('quark/') or any(part in ('.', '..', '') for part in key.split('/')):
        raise ValueError(f'无法识别截图键：{key}')

def check_digest_in_key(key, digest):
    parts = key.split('/')
    if len(parts) == 5 and re.fullmatch(r'[0-9a-f]{64}', parts[3]) and parts[3] != digest:
        raise ValueError(f'文件内容与版本键不符：{key}')

if file_hash(source / 'manifest.json') != (source / 'COMPLETE').read_text().strip():
    raise ValueError('备份未完成或清单校验失败')
manifest = json.loads((source / 'manifest.json').read_text())
if manifest['format'] != 1:
    raise ValueError('不支持的备份版本')
for name in ('database.dump', 'files.tar.gz'):
    if file_hash(source / name) != manifest['files'][name]:
        raise ValueError(f'备份文件校验失败：{name}')
for key, entry in manifest['objects'].items():
    check_key(key)
    digest = entry['sha256']
    if not re.fullmatch(r'[0-9a-f]{64}', digest):
        raise ValueError('非法摘要')
    blob = source / 'objects' / digest
    if blob.stat().st_size != entry['size'] or file_hash(blob) != digest:
        raise ValueError(f'备份对象校验失败：{key}')
    check_digest_in_key(key, digest)

stamp = datetime.datetime.strptime(source.name, '%Y%m%dT%H%M%SZ').replace(tzinfo=datetime.timezone.utc)
age_hours = (datetime.datetime.now(datetime.timezone.utc) - stamp).total_seconds() / 3600.0
if age_hours > 36:
    print(f'警告：服务器最新备份 {source.name} 已滞后超过 36 小时，请检查 beike-platform-backup.service！', file=sys.stderr)
PY
}

now_str() {
  date '+%Y-%m-%d %H:%M:%S'
}

if [ -d "$DEST/$REMOTE_NAME" ] && [ ! -L "$DEST/$REMOTE_NAME" ] && verify_snapshot "$DEST/$REMOTE_NAME" 2>/dev/null; then
  # 再做一次非静默校验以便在滞后超 36 小时时输出告警
  verify_snapshot "$DEST/$REMOTE_NAME"
  echo "[$(now_str)] 本地已是最新完整备份 ${REMOTE_NAME}，跳过重复下载"
else
  stage=$(mktemp -d "$DEST/.pull-staging.XXXXXX")
  trap 'rm -rf -- "${stage:-}"' EXIT
  "${SSH[@]}" "$HOST" | tar -C "$stage" -xf -
  if [ ! -d "$stage/$REMOTE_NAME" ] || [ -L "$stage/$REMOTE_NAME" ]; then
    echo "流式拉取结果缺少目标目录: $REMOTE_NAME" >&2
    exit 1
  fi
  verify_snapshot "$stage/$REMOTE_NAME"
  if [ -e "$DEST/$REMOTE_NAME" ]; then
    rm -rf -- "$DEST/$REMOTE_NAME"
  fi
  mv "$stage/$REMOTE_NAME" "$DEST/$REMOTE_NAME"
  chmod -R go-rwx "$DEST/$REMOTE_NAME"
  echo "[$(now_str)] 已完成流式拉取与 SHA-256 校验：${DEST}/${REMOTE_NAME}"
fi

# 确认最新完整备份落地后再清理旧备份
removed=$(python3 - "$DEST" "$REMOTE_NAME" "$KEEP" <<'PY'
import pathlib, re, shutil, sys

dest = pathlib.Path(sys.argv[1])
latest = sys.argv[2]
keep = int(sys.argv[3])
if not (dest / latest / 'COMPLETE').is_file():
    raise SystemExit(f'缺少最新完整标记：{dest / latest / "COMPLETE"}')

dirs = sorted(
    p for p in dest.iterdir()
    if re.fullmatch(r'20\d{6}T\d{6}Z', p.name)
    and p.is_dir() and not p.is_symlink()
)
deleted = []
for old in dirs[:-keep]:
    if old.name == latest:
        continue
    shutil.rmtree(old)
    deleted.append(old.name)
print(len(deleted))
PY
)

echo "[$(now_str)] 已保存到 ${DEST}（保留最新 ${KEEP} 份，清理旧备份 ${removed} 份）"
ls -d "$DEST"/20*T*Z
