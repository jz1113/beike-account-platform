#!/usr/bin/env bash
set -euo pipefail

TARGET="${BEIKE_RELEASE_TARGET:-prod}"
while [ $# -gt 0 ]; do
  case "$1" in
    --target)
      TARGET="${2:-}"
      shift 2
      ;;
    --target=*)
      TARGET="${1#*=}"
      shift
      ;;
    -*)
      echo "未知参数: $1" >&2
      exit 1
      ;;
    *)
      break
      ;;
  esac
done

if [ $# -lt 1 ] || [ -z "${1:-}" ]; then
  echo "用法: scripts/build-release.sh [--target prod|test] <版本号>"
  exit 1
fi
VERSION="$1"
if [[ ! "$VERSION" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]]; then
  echo "错误：版本号只能包含字母、数字、点、下划线和连字符，且必须以字母或数字开头"
  exit 1
fi
case "$TARGET" in
  prod)
    ARCHIVE_PREFIX="beike-platform-release"
    DEPLOY_PREFIX="deploy"
    STAGING_PREFIX="release-staging"
    REMOTE_ROOT="/opt/beike-platform"
    ETC_DIR="/etc/beike-platform"
    DATA_DIR="/srv/beike-platform/app"
    APP_USER="beike-platform"
    API_SERVICE="beike-platform"
    WEB_SERVICE="beike-platform-web"
    READY_URL="http://127.0.0.1:8090/api/ready"
    ;;
  test)
    ARCHIVE_PREFIX="beike-platform-test-release"
    DEPLOY_PREFIX="deploy-test"
    STAGING_PREFIX="test-release-staging"
    REMOTE_ROOT="/mnt/data/beike-platform-test"
    ETC_DIR="/etc/beike-platform-test"
    DATA_DIR="/mnt/data/beike-platform-test/app"
    APP_USER="beike-platform-test"
    API_SERVICE="beike-platform-test"
    WEB_SERVICE="beike-platform-test-web"
    READY_URL="http://127.0.0.1:8091/api/ready"
    ;;
  *)
    echo "错误：--target 只能为 prod 或 test（当前: $TARGET）" >&2
    exit 1
    ;;
esac
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
RUNTIME="$ROOT/.runtime"
TAR="$RUNTIME/$ARCHIVE_PREFIX-$VERSION.tar.gz"
DEPLOY_SH="$RUNTIME/$DEPLOY_PREFIX-$VERSION.sh"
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

BUILD_DIR="$(mktemp -d "$RUNTIME/.$STAGING_PREFIX-$VERSION.XXXXXX")"
STAGING="$BUILD_DIR/$STAGING_PREFIX-$VERSION"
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
  "$ROOT/deploy/beike-platform-backup.timer" "$ROOT/deploy/enable-test-https.sh" "$STAGING/deploy/"
chmod 755 "$STAGING/deploy/bt-nginx-start" "$STAGING/deploy/beike-platform-certbot-reload" "$STAGING/deploy/enable-test-https.sh"
if [ "$TARGET" = "test" ]; then
  python3 - "$STAGING/deploy" <<'PY'
import pathlib, sys
d = pathlib.Path(sys.argv[1])
nginx = (d / "nginx.conf").read_text()
for old, new in (
    ("/run/beike-platform-web.pid", "/run/beike-platform-test-web.pid"),
    ("/var/log/beike-platform/", "/var/log/beike-platform-test/"),
    ("/var/lib/beike-platform/", "/var/lib/beike-platform-test/"),
    ("127.0.0.1:8090", "127.0.0.1:8091"),
    ("/opt/beike-platform/current", "/mnt/data/beike-platform-test/current"),
    ("127.0.0.1:18088", "127.0.0.1:18089"),
):
    nginx = nginx.replace(old, new)
(d / "nginx-test.conf").write_text(nginx)

api = (d / "beike-platform.service").read_text()
for old, new in (
    ("Beike Platform account review API (isolated)", "Beike Platform test account review API (isolated)"),
    ("postgresql@14-beikeplatform.service", "postgresql@14-beikeplatformtest.service"),
    ("RequiresMountsFor=/srv/beike-platform", "RequiresMountsFor=/mnt/data"),
    ("User=beike-platform", "User=beike-platform-test"),
    ("Group=beike-platform", "Group=beike-platform-test"),
    ("/opt/beike-platform/current", "/mnt/data/beike-platform-test/current"),
    ("/etc/beike-platform/app.env", "/etc/beike-platform-test/app.env"),
    ("-o beike-platform -g beike-platform /srv/beike-platform/app/uploads", "-o beike-platform-test -g beike-platform-test /mnt/data/beike-platform-test/app/uploads"),
    ("ReadWritePaths=/srv/beike-platform/app", "ReadWritePaths=/mnt/data/beike-platform-test/app"),
):
    api = api.replace(old, new)
(d / "beike-platform-test.service").write_text(api)

web = (d / "beike-platform-web.service").read_text()
for old, new in (
    (":8090", ":8091"),
    ("beike-platform.service", "beike-platform-test.service"),
    ("/etc/beike-platform/nginx.conf", "/etc/beike-platform-test/nginx.conf"),
):
    web = web.replace(old, new)
(d / "beike-platform-test-web.service").write_text(web)
PY
fi
find "$STAGING" \( -name '.DS_Store' -o -name '._*' \) -delete

TEMP_TAR="$(mktemp "$RUNTIME/.$ARCHIVE_PREFIX-$VERSION.XXXXXX")"
tar --no-xattrs -czf "$TEMP_TAR" -C "$BUILD_DIR" "$STAGING_PREFIX-$VERSION"
mv -f -- "$TEMP_TAR" "$TAR"
TEMP_TAR=""

cat > "$DEPLOY_SH" <<EOF
#!/usr/bin/env bash
set -euo pipefail
TARGET="$TARGET"
VERSION="$VERSION"
ROOT="$REMOTE_ROOT"
ETC_DIR="$ETC_DIR"
DATA_DIR="$DATA_DIR"
APP_USER="$APP_USER"
API_SERVICE="$API_SERVICE"
WEB_SERVICE="$WEB_SERVICE"
READY_URL="$READY_URL"
RELEASE="\$ROOT/releases/\$VERSION"
mkdir -p "\$ROOT/releases"
exec 9>"\$ROOT/.deploy.lock"
flock -n 9
PREVIOUS=\$(readlink -f "\$ROOT/current" 2>/dev/null || true)
if [ -e "\$RELEASE" ] || [ -L "\$RELEASE" ]; then
  echo "Release already exists: \$RELEASE" >&2
  exit 1
fi
if [ "\$TARGET" = "prod" ] && { [ ! -L "\$ROOT/current" ] || [ ! -d "\$PREVIOUS" ]; }; then
  echo "Initialize the server before running an upgrade." >&2
  exit 1
fi
if [ ! -f "\$ETC_DIR/app.env" ]; then
  echo "Missing \$ETC_DIR/app.env; initialize the \$TARGET environment first." >&2
  exit 1
fi
ARCHIVE="/tmp/$ARCHIVE_PREFIX-\$VERSION.tar.gz"
STAGE=\$(mktemp -d "/tmp/$ARCHIVE_PREFIX-\$VERSION.XXXXXX")
SAVED="\$STAGE/saved"
if [ "\$TARGET" = "prod" ]; then
  CONFIG_FILES=(
    /etc/beike-platform/nginx.conf
    /etc/systemd/system/beike-platform.service
    /usr/local/sbin/bt-nginx-start
    /usr/local/sbin/beike-platform-certbot-reload
    /etc/systemd/system/bt-nginx.service
  )
else
  CONFIG_FILES=(
    /etc/beike-platform-test/nginx.conf
    /etc/systemd/system/beike-platform-test.service
    /etc/systemd/system/beike-platform-test-web.service
  )
fi
ROLLBACK=0
finish() {
  local status=\$? failed=0 path saved
  trap - EXIT
  if [ "\$ROLLBACK" = 1 ]; then
    echo "Release activation failed; rolling back" >&2
    for path in "\${CONFIG_FILES[@]}"; do
      saved="\$SAVED/\${path##*/}"
      if [ -e "\$saved" ] || [ -L "\$saved" ]; then
        rm -f -- "\$path" && cp -a -- "\$saved" "\$path" || failed=1
      else
        rm -f -- "\$path" || failed=1
      fi
    done
    if [ -n "\$PREVIOUS" ]; then
      ln -sfn "\$PREVIOUS" "\$ROOT/current" || failed=1
      systemctl daemon-reload || failed=1
      systemctl restart "\$API_SERVICE" "\$WEB_SERVICE" || failed=1
    else
      rm -f "\$ROOT/current" || failed=1
      systemctl stop "\$API_SERVICE" "\$WEB_SERVICE" >/dev/null 2>&1 || true
      systemctl daemon-reload || failed=1
    fi
    if [ "\$failed" = 1 ]; then
      echo "Rollback failed; saved configuration is in \$SAVED" >&2
      exit 1
    fi
    echo "Rolled back \$TARGET release" >&2
  fi
  rm -rf -- "\$STAGE"
  exit "\$status"
}
trap finish EXIT

echo "Deploying [\$TARGET] \$VERSION ..."
mkdir -p "\$SAVED" "\$STAGE/payload"
tar --no-same-owner -xzf "\$ARCHIVE" -C "\$STAGE/payload"
mv "\$STAGE/payload/$STAGING_PREFIX-\$VERSION" "\$RELEASE"
find "\$RELEASE" \( -name '._*' -o -name '.DS_Store' \) -delete
chown -R root:root "\$RELEASE"
runuser -u "\$APP_USER" -- test -x "\$RELEASE"
runuser -u "\$APP_USER" -- test -x "\$RELEASE/beike-platform"
for path in "\${CONFIG_FILES[@]}"; do
  if [ -e "\$path" ] || [ -L "\$path" ]; then
    cp -a -- "\$path" "\$SAVED/"
  fi
done
ROLLBACK=1
if [ "\$TARGET" = "prod" ]; then
  install -m 644 "\$RELEASE/deploy/nginx.conf" /etc/beike-platform/nginx.conf
  install -m 644 "\$RELEASE/deploy/beike-platform.service" /etc/systemd/system/beike-platform.service
  if [ -f "\$RELEASE/deploy/bt-nginx.service" ]; then
    install -m 755 "\$RELEASE/deploy/bt-nginx-start" /usr/local/sbin/bt-nginx-start
    install -m 755 "\$RELEASE/deploy/beike-platform-certbot-reload" /usr/local/sbin/beike-platform-certbot-reload
    install -m 644 "\$RELEASE/deploy/bt-nginx.service" /etc/systemd/system/bt-nginx.service
  fi
else
  install -d -m 755 /var/log/beike-platform-test
  install -d -m 700 -o www-data -g www-data /var/lib/beike-platform-test/nginx-body /var/lib/beike-platform-test/nginx-proxy
  install -m 644 "\$RELEASE/deploy/nginx-test.conf" /etc/beike-platform-test/nginx.conf
  install -m 644 "\$RELEASE/deploy/beike-platform-test.service" /etc/systemd/system/beike-platform-test.service
  install -m 644 "\$RELEASE/deploy/beike-platform-test-web.service" /etc/systemd/system/beike-platform-test-web.service
fi
ln -sfn "\$RELEASE" "\$ROOT/current"
systemctl daemon-reload
install -d -m 700 -o "\$APP_USER" -g "\$APP_USER" "\$DATA_DIR/uploads"
chown -R "\$APP_USER:\$APP_USER" "\$DATA_DIR/uploads"
systemctl enable "\$API_SERVICE" "\$WEB_SERVICE" >/dev/null 2>&1 || true
systemctl restart "\$API_SERVICE" "\$WEB_SERVICE"
ready=0
for attempt in {1..15}; do
  if curl --max-time 3 -fsS "\$READY_URL" | python3 -c 'import json,sys; d=json.load(sys.stdin);sys.exit(0 if d.get("ready") and d.get("version")==sys.argv[1] and d.get("commit")==sys.argv[2] else 1)' "\$VERSION" "$release_commit"; then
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
if [ "\$TARGET" = "prod" ]; then
  systemctl enable bt-nginx.service >/dev/null 2>&1 || true
  install -m 755 "\$RELEASE/deploy/beike-backup-latest" /usr/local/sbin/beike-backup-latest
  install -m 644 "\$RELEASE/deploy/beike-platform-backup.service" "\$RELEASE/deploy/beike-platform-backup.timer" /etc/systemd/system/
  systemctl daemon-reload
  systemctl enable --now beike-platform-backup.timer
fi
rm -f "\$ARCHIVE"
mapfile -t VERS < <(ls -1d "\$ROOT/releases"/20* 2>/dev/null | sort)
if [ "\${#VERS[@]}" -gt 5 ]; then
  for old in "\${VERS[@]:0:\${#VERS[@]}-5}"; do
    if [ "\$old" != "\$RELEASE" ] && [ "\$old" != "\$PREVIOUS" ]; then
      rm -rf "\$old"
    fi
  done
fi
echo "Deployed [\$TARGET] \$VERSION successfully"
EOF
chmod +x "$DEPLOY_SH"

python3 "$ROOT/scripts/clean-runtime.py" --apply --keep-releases "${BEIKE_KEEP_RELEASES:-5}"

echo "Release ready:"
echo "  $TAR"
echo "  $DEPLOY_SH"
