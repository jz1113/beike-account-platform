#!/usr/bin/env bash
set -euo pipefail

test "$(id -u)" = 0
ip_address="${1:-}"
if [ -z "$ip_address" ]; then
  echo "用法: deploy/enable-ip-https.sh <公网IP>"
  exit 1
fi
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
certbot="/opt/beike-platform/certbot-venv/bin/certbot"

test -f /etc/beike-platform/app.env
test -d /var/www/html
bt_nginx=""
if [ -x /www/server/nginx/sbin/nginx ]; then
  bt_nginx=/www/server/nginx/sbin/nginx
else
  test -f /etc/nginx/nginx.conf
  nginx -T 2>/dev/null | grep -Fq 'include /etc/nginx/conf.d/*.conf;'
  nginx -T 2>/dev/null | grep -Fq '/.well-known/acme-challenge/'
  nginx -T 2>/dev/null | grep -Fq 'root /var/www/html;'
fi

if ! test -x "$certbot"; then
  apt-get update -qq
  DEBIAN_FRONTEND=noninteractive apt-get install -y python3.10-venv
  python3 -m venv /opt/beike-platform/certbot-venv
fi
version="$($certbot --version 2>/dev/null | awk '{print $2}' || true)"
if test -z "$version"; then version=0.0.0; fi
major="${version%%.*}"
minor="${version#*.}"
minor="${minor%%.*}"
if (( major < 5 || (major == 5 && minor < 4) )); then
  /opt/beike-platform/certbot-venv/bin/pip install --disable-pip-version-check --upgrade 'certbot>=5.4,<6'
fi

if ! "$certbot" certificates --config-dir /etc/beike-platform/letsencrypt \
    --work-dir /var/lib/beike-platform/letsencrypt \
    --logs-dir /var/log/beike-platform/letsencrypt 2>/dev/null \
    | grep -Fq "$ip_address"; then
  "$certbot" certonly --non-interactive --agree-tos \
    --register-unsafely-without-email --webroot -w /var/www/html \
    --ip-address "$ip_address" --preferred-profile shortlived \
    --cert-name beike-platform-ip \
    --config-dir /etc/beike-platform/letsencrypt \
    --work-dir /var/lib/beike-platform/letsencrypt \
    --logs-dir /var/log/beike-platform/letsencrypt
fi

install -m 755 "$script_dir/beike-platform-certbot-reload" /usr/local/sbin/beike-platform-certbot-reload
if [ -n "$bt_nginx" ]; then
  cert_dir="/www/server/panel/vhost/cert/${ip_address}"
  install -d -m 755 "$cert_dir"
  ln -sfn /etc/beike-platform/letsencrypt/live/beike-platform-ip/fullchain.pem "$cert_dir/fullchain.pem"
  ln -sfn /etc/beike-platform/letsencrypt/live/beike-platform-ip/privkey.pem "$cert_dir/privkey.pem"
  sed "s/103.108.66.146/${ip_address}/g" "$script_dir/bt-nginx-site.conf" > "/www/server/panel/vhost/nginx/${ip_address}.conf"
  "$bt_nginx" -t -c /www/server/nginx/conf/nginx.conf
else
  install -m 644 "$script_dir/nginx-ip-https.conf" /etc/nginx/conf.d/beike-platform-ip-https.conf
fi
install -m 644 "$script_dir/beike-platform-certbot-renew.service" /etc/systemd/system/
install -m 644 "$script_dir/beike-platform-certbot-renew.timer" /etc/systemd/system/

python3 - "$ip_address" <<'PY'
import os
import pathlib
import sys
import tempfile

path = pathlib.Path('/etc/beike-platform/app.env')
ip_origin = f'https://{sys.argv[1]}'
lines = path.read_text().splitlines()
seen = set()
updated = []
for line in lines:
    key, separator, value = line.partition('=')
    if separator and key == 'ALLOWED_ORIGINS':
        origins = [item.strip() for item in value.split(',') if item.strip()]
        if ip_origin not in origins:
            origins.insert(0, ip_origin)
        updated.append('ALLOWED_ORIGINS=' + ','.join(origins))
        seen.add(key)
    elif separator and key == 'COOKIE_SECURE':
        updated.append('COOKIE_SECURE=true')
        seen.add(key)
    else:
        updated.append(line)
if 'ALLOWED_ORIGINS' not in seen:
    updated.append(f'ALLOWED_ORIGINS={ip_origin}')
if 'COOKIE_SECURE' not in seen:
    updated.append('COOKIE_SECURE=true')
fd, temporary = tempfile.mkstemp(dir=path.parent, prefix='.app.env.')
try:
    with os.fdopen(fd, 'w') as file:
        file.write('\n'.join(updated) + '\n')
    os.chmod(temporary, 0o600)
    os.replace(temporary, path)
finally:
    if os.path.exists(temporary):
        os.unlink(temporary)
PY

install -m 644 "$script_dir/nginx.conf" /etc/beike-platform/nginx.conf
if [ -z "$bt_nginx" ]; then
  nginx -t
fi
/usr/sbin/nginx -t -c /etc/beike-platform/nginx.conf
systemctl daemon-reload
systemctl restart beike-platform.service
systemctl restart beike-platform-web.service
if [ -n "$bt_nginx" ]; then
  "$bt_nginx" -s reload
else
  systemctl reload nginx.service
fi
if ufw status | grep -q '8090/tcp'; then
  yes | ufw delete allow 8090/tcp || true
fi
systemctl enable --now beike-platform-certbot-renew.timer

curl --fail --silent --show-error --resolve "${ip_address}:443:127.0.0.1" "https://${ip_address}/api/health" >/dev/null
curl --fail --silent --show-error --resolve "${ip_address}:443:127.0.0.1" "https://${ip_address}/" >/dev/null
curl --fail --silent --show-error http://127.0.0.1:8090/api/health >/dev/null
echo "HTTPS is ready at https://${ip_address}/"
