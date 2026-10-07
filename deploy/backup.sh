#!/usr/bin/env bash
set -euo pipefail
umask 077
mountpoint -q /srv/beike-platform
exec 9>/run/beike-platform-backup.lock
flock -n 9 || exit 0
stamp=$(date -u +%Y%m%dT%H%M%SZ)
dest=/srv/beike-platform/backups/$stamp
mkdir "$dest"
runuser -u postgres -- pg_dump -p 55434 -Fc beike_platform > "$dest/database.dump"
tar -czf "$dest/files.tar.gz" -C /srv/beike-platform/app .
touch "$dest/COMPLETE"
find /srv/beike-platform/backups -mindepth 1 -maxdepth 1 -type d -name '20*T*Z' -mtime +14 -exec rm -rf -- {} +
