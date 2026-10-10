#!/usr/bin/env bash
set -euo pipefail

if [ $# -lt 1 ] || [ -z "${1:-}" ]; then
  echo "用法: scripts/build-release.sh <版本号>"
  exit 1
fi
VERSION="$1"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
RUNTIME="$ROOT/.runtime"
STAGING="$RUNTIME/release-staging-$VERSION"
TAR="$RUNTIME/beike-platform-release-$VERSION.tar.gz"
DEPLOY_SH="$RUNTIME/deploy-$VERSION.sh"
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

cd "$ROOT/frontend"
if [ ! -d node_modules ]; then
  echo "Frontend dependencies missing; run npm/pnpm install in frontend/"
  exit 1
fi
"$NODE" node_modules/prettier/bin/prettier.cjs --check "src/**/*.{vue,ts,css}"
"$NODE" node_modules/vue-tsc/bin/vue-tsc.js --noEmit
"$NODE" node_modules/vite/bin/vite.js build

cd "$ROOT/backend"
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$GO" build -o "$RUNTIME/beike-platform-linux" ./cmd/server
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$GO" build -o "$RUNTIME/beike-backfill-linux" ./cmd/backfill

rm -rf "$STAGING"
mkdir -p "$STAGING/frontend" "$STAGING/deploy"
cp "$RUNTIME/beike-platform-linux" "$STAGING/beike-platform"
cp "$RUNTIME/beike-backfill-linux" "$STAGING/beike-backfill"
cp -R "$ROOT/frontend/dist/." "$STAGING/frontend/"
find "$STAGING/frontend" -type f -exec chmod a+r {} +
find "$STAGING/frontend" -type d -exec chmod a+rX {} +
cp "$ROOT/deploy/nginx.conf" "$ROOT/deploy/beike-platform.service" "$ROOT/deploy/beike-platform-web.service" \
  "$ROOT/deploy/bt-nginx.service" "$ROOT/deploy/bt-nginx-start" "$ROOT/deploy/bt-nginx-site.conf" \
  "$ROOT/deploy/beike-platform-certbot-reload" "$STAGING/deploy/"
chmod 755 "$STAGING/deploy/bt-nginx-start" "$STAGING/deploy/beike-platform-certbot-reload"
find "$STAGING" \( -name '.DS_Store' -o -name '._*' \) -delete

tar --no-xattrs -czf "$TAR" -C "$RUNTIME" "release-staging-$VERSION"

cat > "$DEPLOY_SH" <<EOF
#!/usr/bin/env bash
set -euo pipefail
VERSION="$VERSION"
ROOT=/opt/beike-platform
RELEASE="\$ROOT/releases/\$VERSION"
PREVIOUS=\$(readlink -f "\$ROOT/current" 2>/dev/null || true)
ARCHIVE="/tmp/beike-platform-release-\$VERSION.tar.gz"
STAGE="/tmp/beike-platform-release-\$VERSION"
PREV_NGINX=\$(mktemp)

echo "Deploying \$VERSION ..."
rm -rf "\$STAGE"
mkdir -p "\$STAGE"
tar --no-same-owner -xzf "\$ARCHIVE" -C "\$STAGE"
PAYLOAD=\$(find "\$STAGE" -mindepth 1 -maxdepth 1 -type d | head -1)
rm -rf "\$RELEASE"
mv "\$PAYLOAD" "\$RELEASE"
find "\$RELEASE" \( -name '._*' -o -name '.DS_Store' \) -delete
chown -R root:root "\$RELEASE"
if [ -f /etc/beike-platform/nginx.conf ]; then
  cp /etc/beike-platform/nginx.conf "\$PREV_NGINX"
fi
install -m 644 "\$RELEASE/deploy/nginx.conf" /etc/beike-platform/nginx.conf
install -m 644 "\$RELEASE/deploy/beike-platform.service" /etc/systemd/system/beike-platform.service
if [ -f "\$RELEASE/deploy/bt-nginx.service" ]; then
  install -m 755 "\$RELEASE/deploy/bt-nginx-start" /usr/local/sbin/bt-nginx-start
  install -m 755 "\$RELEASE/deploy/beike-platform-certbot-reload" /usr/local/sbin/beike-platform-certbot-reload
  install -m 644 "\$RELEASE/deploy/bt-nginx.service" /etc/systemd/system/bt-nginx.service
fi
ln -sfn "\$RELEASE" "\$ROOT/current"
systemctl daemon-reload
systemctl enable bt-nginx.service >/dev/null 2>&1 || true
install -d -m 700 -o beike-platform -g beike-platform /srv/beike-platform/app/uploads
chown -R beike-platform:beike-platform /srv/beike-platform/app/uploads
systemctl restart beike-platform beike-platform-web
sleep 2
if ! curl -sf http://127.0.0.1:8090/api/health >/dev/null; then
  echo "Health check failed; rolling back to \$PREVIOUS"
  if [ -s "\$PREV_NGINX" ]; then
    cp "\$PREV_NGINX" /etc/beike-platform/nginx.conf
  fi
  if [ -n "\$PREVIOUS" ] && [ -d "\$PREVIOUS" ]; then
    ln -sfn "\$PREVIOUS" "\$ROOT/current"
    systemctl restart beike-platform beike-platform-web
  fi
  exit 1
fi
rm -f "\$ARCHIVE" "\$PREV_NGINX"
rm -rf "\$STAGE"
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

echo "Release ready:"
echo "  $TAR"
echo "  $DEPLOY_SH"
