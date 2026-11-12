#!/usr/bin/env bash
set -euo pipefail
# Run once as root, after PostgreSQL installation and mounting the dedicated data disk.
test "$(id -u)" = 0
ip_address="${1:-}"
if [ -z "$ip_address" ]; then
  echo "用法: deploy/bootstrap-server.sh <公网IP>"
  exit 1
fi
mountpoint -q /srv/beike-platform
test ! -e /etc/beike-platform/app.env
id beike-platform >/dev/null 2>&1 || useradd --system --home /opt/beike-platform --shell /usr/sbin/nologin beike-platform
install -d -m 750 -o beike-platform -g beike-platform /srv/beike-platform/app
install -d -m 700 -o beike-platform -g beike-platform /srv/beike-platform/app/uploads
install -d -m 700 /srv/beike-platform/backups
install -d -m 755 /opt/beike-platform /etc/beike-platform /var/log/beike-platform
install -d -m 700 -o www-data -g www-data /var/lib/beike-platform/nginx-body /var/lib/beike-platform/nginx-proxy
pg_createcluster 14 beikeplatform --port 55434 --datadir /srv/beike-platform/postgres --start
python3 - "$ip_address" <<'PY'
import secrets,pathlib,subprocess,sys
ip=sys.argv[1]
owner=secrets.token_hex(24);app=secrets.token_hex(24);admin=secrets.token_urlsafe(18)
subprocess.run(['runuser','-u','postgres','--','psql','-p','55434','-v','ON_ERROR_STOP=1'],input=f"ALTER USER postgres PASSWORD '{owner}';\n",text=True,check=True,stdout=subprocess.DEVNULL)
p=pathlib.Path('/etc/beike-platform/app.env')
p.write_text(f'DATABASE_URL=postgres://beike_app:{app}@127.0.0.1:55434/beike_platform?sslmode=disable\nOWNER_DATABASE_URL=postgres://postgres:{owner}@127.0.0.1:55434/beike_platform?sslmode=disable\nAPP_PASSWORD={app}\nADMIN_PASSWORD={admin}\nADDR=127.0.0.1:18088\nDATA_DIR=/srv/beike-platform/app\nALLOWED_ORIGINS=https://{ip}\nSESSION_COOKIE_NAME=beike_platform_session\nCOOKIE_SECURE=true\nSEED_SAMPLE_ORGS=false\n')
p.chmod(0o600)
p=pathlib.Path('/root/beike-platform-login.txt')
p.write_text(f'访问地址：https://{ip}\n管理员账号：金卓\n初始密码：{admin}\n请首次登录后修改初始密码。\n')
p.chmod(0o600)
PY
install -m 644 /opt/beike-platform/current/deploy/nginx.conf /etc/beike-platform/nginx.conf
install -m 644 /opt/beike-platform/current/deploy/beike-platform.service /etc/systemd/system/
install -m 644 /opt/beike-platform/current/deploy/beike-platform-web.service /etc/systemd/system/
install -m 644 /opt/beike-platform/current/deploy/beike-platform-backup.{service,timer} /etc/systemd/system/
install -m 755 /opt/beike-platform/current/deploy/beike-backup-latest /usr/local/sbin/beike-backup-latest
systemctl daemon-reload
systemctl enable --now beike-platform-backup.timer
systemctl enable --now beike-platform.service
systemctl enable --now beike-platform-web.service
"/opt/beike-platform/current/deploy/enable-ip-https.sh" "$ip_address"
