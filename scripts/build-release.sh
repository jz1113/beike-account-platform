#!/usr/bin/env bash
set -euo pipefail

if [ $# -lt 1 ] || [ -z "${1:-}" ]; then
  echo "用法: scripts/build-release.sh <版本号>"
  exit 1
fi
VERSION="$1"
if [[ ! "$VERSION" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]]; then
  echo "错误：版本号只能包含字母、数字、点、下划线和连字符，且必须以字母或数字开头"
  exit 1
fi
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
RUNTIME="$ROOT/.runtime"
TAR="$RUNTIME/beike-platform-release-$VERSION.tar.gz"
DEPLOY_SH="$RUNTIME/deploy-$VERSION.sh"
TEMP_TAR=""
BUILD_DIR=""
cleanup() {
  if [ -n "$BUILD_DIR" ]; then
    rm -rf -- "$BUILD_DIR"
  fi
  if [ -n "$TEMP_TAR" ]; then
    rm -f -- "$TEMP_TAR"
  fi
}
trap cleanup EXIT
GO="${ROOT}/.dev-tools/go/bin/go"
NODE="${HOME}/.nvm/versions/node/v22.23.3/bin/node"
if [ ! -x "$NODE" ]; then
  NODE="${HOME}/.cache/codex-runtimes/codex-primary-runtime/dependencies/node/bin/node"
fi
export COPYFILE_DISABLE=1

echo "Building release $VERSION ..."

if [ ! -x "$GO" ]; then
  echo "Go toolchain not found at $GO"
  exit 1
fi

cd "$ROOT/backend"
"$GO" vet ./...
"$GO" test ./...
python3 "$ROOT/scripts/verify.py"

cd "$ROOT/frontend"
if [ ! -d node_modules ]; then
  echo "Frontend dependencies missing; run npm/pnpm install in frontend/"
  exit 1
fi
"$NODE" node_modules/prettier/bin/prettier.cjs --check "src/**/*.{vue,ts,css}"
"$NODE" node_modules/vue-tsc/bin/vue-tsc.js --noEmit
"$NODE" node_modules/vite/bin/vite.js build

cd "$ROOT/backend"
release_commit="$(git -C "$ROOT" rev-parse --verify HEAD)"
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$GO" build -ldflags "-X main.buildVersion=$VERSION -X main.buildCommit=$release_commit" -o "$RUNTIME/beike-platform-linux" ./cmd/server
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$GO" build -o "$RUNTIME/beike-backfill-linux" ./cmd/backfill

BUILD_DIR="$(mktemp -d "$RUNTIME/.release-build-$VERSION.XXXXXX")"
STAGING="$BUILD_DIR/release-staging-$VERSION"
mkdir -p "$STAGING/frontend" "$STAGING/deploy"
cp "$RUNTIME/beike-platform-linux" "$STAGING/beike-platform"
cp "$RUNTIME/beike-backfill-linux" "$STAGING/beike-backfill"
chmod 755 "$STAGING" "$STAGING/deploy" "$STAGING/beike-platform" "$STAGING/beike-backfill"
cp -R "$ROOT/frontend/dist/." "$STAGING/frontend/"
find "$STAGING/frontend" -type f -exec chmod a+r {} +
find "$STAGING/frontend" -type d -exec chmod a+rX {} +
cp "$ROOT/deploy/nginx.conf" "$ROOT/deploy/beike-platform.service" "$ROOT/deploy/beike-platform-web.service" \
  "$ROOT/deploy/bt-nginx.service" "$ROOT/deploy/bt-nginx-start" "$ROOT/deploy/bt-nginx-site.conf" \
  "$ROOT/deploy/beike-platform-certbot-reload" "$ROOT/deploy/backup.sh" "$ROOT/deploy/backup.py" \
  "$ROOT/deploy/oss_acceptance.py" "$ROOT/deploy/oss-acceptance.example.json" "$ROOT/deploy/OSS测试桶验收.md" \
  "$ROOT/deploy/beike-backup-latest" "$ROOT/deploy/beike-platform-backup.service" \
  "$ROOT/deploy/beike-platform-backup.timer" "$STAGING/deploy/"
chmod 755 "$STAGING/deploy/bt-nginx-start" "$STAGING/deploy/beike-platform-certbot-reload"
find "$STAGING" \( -name '.DS_Store' -o -name '._*' \) -delete

TEMP_TAR="$(mktemp "$RUNTIME/.release-$VERSION.XXXXXX")"
tar --no-xattrs -czf "$TEMP_TAR" -C "$BUILD_DIR" "release-staging-$VERSION"
mv -f -- "$TEMP_TAR" "$TAR"
TEMP_TAR=""

cat > "$DEPLOY_SH" <<EOF
#!/usr/bin/env bash
set -euo pipefail
VERSION="$VERSION"
ROOT=/opt/beike-platform
RELEASE="\$ROOT/releases/\$VERSION"
exec 9>"\$ROOT/.deploy.lock"
flock -n 9
PREVIOUS=\$(readlink -f "\$ROOT/current" 2>/dev/null || true)
if [ -e "\$RELEASE" ] || [ -L "\$RELEASE" ]; then
  echo "Release already exists: \$RELEASE" >&2
  exit 1
fi
if [ ! -L "\$ROOT/current" ] || [ ! -d "\$PREVIOUS" ]; then
  echo "Initialize the server before running an upgrade." >&2
  exit 1
fi
ARCHIVE="/tmp/beike-platform-release-\$VERSION.tar.gz"
STAGE=\$(mktemp -d "/tmp/beike-platform-release-\$VERSION.XXXXXX")
SAVED="\$STAGE/saved"
CONFIG_FILES=(
  /etc/beike-platform/nginx.conf
  /etc/systemd/system/beike-platform.service
  /usr/local/sbin/bt-nginx-start
  /usr/local/sbin/beike-platform-certbot-reload
  /etc/systemd/system/bt-nginx.service
)
ROLLBACK=0
finish() {
  local status=\$? failed=0 path saved
  trap - EXIT
  if [ "\$ROLLBACK" = 1 ]; then
    echo "Release activation failed; rolling back to \$PREVIOUS" >&2
    for path in "\${CONFIG_FILES[@]}"; do
      saved="\$SAVED/\${path##*/}"
      if [ -e "\$saved" ] || [ -L "\$saved" ]; then
        rm -f -- "\$path" && cp -a -- "\$saved" "\$path" || failed=1
      else
        rm -f -- "\$path" || failed=1
      fi
    done
    ln -sfn "\$PREVIOUS" "\$ROOT/current" || failed=1
    systemctl daemon-reload || failed=1
    systemctl restart beike-platform beike-platform-web || failed=1
    if [ "\$failed" = 1 ]; then
      echo "Rollback failed; saved configuration is in \$SAVED" >&2
      exit 1
    fi
    echo "Previous release restarted: \$PREVIOUS" >&2
  fi
  rm -rf -- "\$STAGE"
  exit "\$status"
}
trap finish EXIT

echo "Deploying \$VERSION ..."
mkdir -p "\$SAVED" "\$STAGE/payload"
tar --no-same-owner -xzf "\$ARCHIVE" -C "\$STAGE/payload"
mv "\$STAGE/payload/release-staging-\$VERSION" "\$RELEASE"
find "\$RELEASE" \( -name '._*' -o -name '.DS_Store' \) -delete
chown -R root:root "\$RELEASE"
runuser -u beike-platform -- test -x "\$RELEASE"
runuser -u beike-platform -- test -x "\$RELEASE/beike-platform"
for path in "\${CONFIG_FILES[@]}"; do
  if [ -e "\$path" ] || [ -L "\$path" ]; then
    cp -a -- "\$path" "\$SAVED/"
  fi
done
ROLLBACK=1
install -m 644 "\$RELEASE/deploy/nginx.conf" /etc/beike-platform/nginx.conf
install -m 644 "\$RELEASE/deploy/beike-platform.service" /etc/systemd/system/beike-platform.service
if [ -f "\$RELEASE/deploy/bt-nginx.service" ]; then
  install -m 755 "\$RELEASE/deploy/bt-nginx-start" /usr/local/sbin/bt-nginx-start
  install -m 755 "\$RELEASE/deploy/beike-platform-certbot-reload" /usr/local/sbin/beike-platform-certbot-reload
  install -m 644 "\$RELEASE/deploy/bt-nginx.service" /etc/systemd/system/bt-nginx.service
fi
ln -sfn "\$RELEASE" "\$ROOT/current"
systemctl daemon-reload
install -d -m 700 -o beike-platform -g beike-platform /srv/beike-platform/app/uploads
chown -R beike-platform:beike-platform /srv/beike-platform/app/uploads
systemctl restart beike-platform beike-platform-web
ready=0
for attempt in {1..15}; do
  if curl --max-time 3 -fsS http://127.0.0.1:8090/api/ready | python3 -c 'import json,sys; d=json.load(sys.stdin);sys.exit(0 if d.get("ready") and d.get("version")==sys.argv[1] and d.get("commit")==sys.argv[2] else 1)' "\$VERSION" "$release_commit"; then
    ready=1
    break
  fi
  sleep 1
done
if [ "\$ready" != 1 ]; then
  echo "Readiness check failed." >&2
  exit 1
fi
ROLLBACK=0
systemctl enable bt-nginx.service >/dev/null 2>&1 || true
install -m 755 "\$RELEASE/deploy/beike-backup-latest" /usr/local/sbin/beike-backup-latest
install -m 644 "\$RELEASE/deploy/beike-platform-backup.service" "\$RELEASE/deploy/beike-platform-backup.timer" /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now beike-platform-backup.timer
rm -f "\$ARCHIVE"
mapfile -t VERS < <(ls -1d "\$ROOT/releases"/20* 2>/dev/null | sort)
if [ "\${#VERS[@]}" -gt 5 ]; then
  for old in "\${VERS[@]:0:\${#VERS[@]}-5}"; do
    if [ "\$old" != "\$RELEASE" ] && [ "\$old" != "\$PREVIOUS" ]; then
      rm -rf "\$old"
    fi
  done
fi
echo "Deployed \$VERSION successfully"
EOF
chmod +x "$DEPLOY_SH"

python3 "$ROOT/scripts/clean-runtime.py" --apply --keep-releases "${BEIKE_KEEP_RELEASES:-5}"

echo "Release ready:"
echo "  $TAR"
echo "  $DEPLOY_SH"
