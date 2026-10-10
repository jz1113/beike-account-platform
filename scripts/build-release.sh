#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="${1:-20261008-19}"
RUNTIME="$ROOT/.runtime"
STAGING="$RUNTIME/release-staging-$VERSION"
TAR="$RUNTIME/beike-platform-release-$VERSION.tar.gz"
DEPLOY_SH="$RUNTIME/deploy-$VERSION.sh"
GO="${ROOT}/.dev-tools/go/bin/go"
NODE="${HOME}/.nvm/versions/node/v22.23.3/bin/node"
if [ ! -x "$NODE" ]; then
  NODE="${HOME}/.cache/codex-runtimes/codex-primary-runtime/dependencies/node/bin/node"
fi

echo "Building release $VERSION ..."

if [ ! -x "$GO" ]; then
  echo "Go toolchain not found at $GO"
  exit 1
fi

cd "$ROOT/frontend"
if [ ! -d node_modules ]; then
  echo "Frontend dependencies missing; run npm/pnpm install in frontend/"
  exit 1
fi
"$NODE" node_modules/vite/bin/vite.js build

cd "$ROOT/backend"
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$GO" build -o "$RUNTIME/beike-platform-linux" ./cmd/server

rm -rf "$STAGING"
mkdir -p "$STAGING/frontend" "$STAGING/deploy"
cp "$RUNTIME/beike-platform-linux" "$STAGING/beike-platform"
cp -R "$ROOT/frontend/dist/." "$STAGING/frontend/"
find "$STAGING/frontend" -type f -exec chmod a+r {} +
find "$STAGING/frontend" -type d -exec chmod a+rX {} +
cp "$ROOT/deploy/nginx.conf" "$ROOT/deploy/beike-platform.service" "$ROOT/deploy/beike-platform-web.service" "$STAGING/deploy/"

tar -czf "$TAR" -C "$RUNTIME" "release-staging-$VERSION"

cat > "$DEPLOY_SH" <<EOF
#!/usr/bin/env bash
set -euo pipefail
VERSION="$VERSION"
ROOT=/opt/beike-platform
RELEASE="\$ROOT/releases/\$VERSION"
PREVIOUS=\$(readlink -f "\$ROOT/current" 2>/dev/null || true)
ARCHIVE="/tmp/beike-platform-release-\$VERSION.tar.gz"
STAGE="/tmp/beike-platform-release-\$VERSION"

echo "Deploying \$VERSION ..."
rm -rf "\$STAGE"
mkdir -p "\$STAGE"
tar -xzf "\$ARCHIVE" -C "\$STAGE"
PAYLOAD=\$(find "\$STAGE" -mindepth 1 -maxdepth 1 -type d | head -1)
rm -rf "\$RELEASE"
mv "\$PAYLOAD" "\$RELEASE"
ln -sfn "\$RELEASE" "\$ROOT/current"
install -m 644 "\$RELEASE/deploy/beike-platform.service" /etc/systemd/system/beike-platform.service
systemctl daemon-reload
install -d -m 700 -o beike-platform -g beike-platform /srv/beike-platform/app/uploads
chown -R beike-platform:beike-platform /srv/beike-platform/app/uploads
systemctl restart beike-platform beike-platform-web
sleep 2
if ! curl -sf http://127.0.0.1:8090/api/health >/dev/null; then
  echo "Health check failed; rolling back to \$PREVIOUS"
  if [ -n "\$PREVIOUS" ] && [ -d "\$PREVIOUS" ]; then
    ln -sfn "\$PREVIOUS" "\$ROOT/current"
    systemctl restart beike-platform beike-platform-web
  fi
  exit 1
fi
echo "Deployed \$VERSION successfully"
EOF
chmod +x "$DEPLOY_SH"

echo "Release ready:"
echo "  $TAR"
echo "  $DEPLOY_SH"
