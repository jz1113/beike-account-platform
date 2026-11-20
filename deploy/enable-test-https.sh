#!/usr/bin/env bash
set -euo pipefail

# 测试域名 DNS 解析生效后在服务器执行，签发 Let's Encrypt 证书并开启测试环境 HTTPS。
test "$(id -u)" = 0
domain="${1:-test.bk-kkyr.top}"
cert_name="beike-platform-test-domain"
certbot="/opt/beike-platform/certbot-venv/bin/certbot"
bt_nginx="/www/server/nginx/sbin/nginx"
htpasswd_file="/etc/beike-platform-test/htpasswd"

test -x "$certbot"
test -x "$bt_nginx"
test -f /etc/beike-platform-test/app.env
test -d /var/www/html

python3 - "$domain" <<'PY'
import socket, sys

domain = sys.argv[1]
expected = "103.108.66.146"
try:
    infos = socket.getaddrinfo(domain, 443, socket.AF_INET)
    ips = sorted({item[4][0] for item in infos})
except OSError:
    ips = []

if expected not in ips:
    current = ", ".join(ips) if ips else "无解析记录"
    print(f"错误：{domain} 尚未解析到 {expected}（当前解析结果：{current}），请先在腾讯云/DNSPod 添加 A 记录后再重试。", file=sys.stderr)
    sys.exit(1)
PY

if ! "$certbot" certificates --config-dir /etc/beike-platform/letsencrypt \
    --work-dir /var/lib/beike-platform/letsencrypt \
    --logs-dir /var/log/beike-platform/letsencrypt 2>/dev/null \
    | grep -Fq "$domain"; then
  "$certbot" certonly --non-interactive --agree-tos \
    --register-unsafely-without-email --webroot -w /var/www/html \
    -d "$domain" --cert-name "$cert_name" \
    --config-dir /etc/beike-platform/letsencrypt \
    --work-dir /var/lib/beike-platform/letsencrypt \
    --logs-dir /var/log/beike-platform/letsencrypt
fi

auth_block=""
if [ "${ENABLE_TEST_BASIC_AUTH:-false}" = "true" ] && [ -f "$htpasswd_file" ]; then
  auth_block=$'    auth_basic "Beike Test";\n    auth_basic_user_file '"$htpasswd_file"$';\n'
fi

cat > "/www/server/panel/vhost/nginx/${domain}.conf" <<EOF
# 宝塔面板测试域名站点。公网 80/443 由 /www/server/nginx 提供，反代到测试本机 8091。
server {
    listen 80;
    listen [::]:80;
    server_name ${domain};
    location ^~ /.well-known/acme-challenge/ {
        auth_basic off;
        root /var/www/html;
        default_type text/plain;
        allow all;
    }
    location / { return 301 https://\$host\$request_uri; }
}
server {
    listen 443 ssl;
    listen [::]:443 ssl;
    http2 on;
    server_name ${domain};
    ssl_certificate /etc/beike-platform/letsencrypt/live/${cert_name}/fullchain.pem;
    ssl_certificate_key /etc/beike-platform/letsencrypt/live/${cert_name}/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_session_timeout 1d;
    client_max_body_size 64m;
    add_header X-Robots-Tag "noindex, nofollow" always;
${auth_block}    location ^~ /.well-known/acme-challenge/ {
        auth_basic off;
        root /var/www/html;
        default_type text/plain;
        allow all;
    }
    location / {
        proxy_pass http://127.0.0.1:8091;
        proxy_http_version 1.1;
        proxy_set_header Host \$http_host;
        proxy_set_header X-Real-IP \$remote_addr;
        proxy_set_header X-Forwarded-For \$proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_read_timeout 600s;
        proxy_send_timeout 600s;
        proxy_connect_timeout 60s;
        proxy_cache off;
        client_max_body_size 64m;
    }
}
EOF
chmod 600 "/www/server/panel/vhost/nginx/${domain}.conf"

python3 - "$domain" <<'PY'
import os, pathlib, sys, tempfile

domain = sys.argv[1]
path = pathlib.Path('/etc/beike-platform-test/app.env')
lines = path.read_text().splitlines()
updated, seen = [], set()
for line in lines:
    key, sep, _ = line.partition('=')
    if sep and key == 'ALLOWED_ORIGINS':
        updated.append(f'ALLOWED_ORIGINS=https://{domain}')
        seen.add(key)
    elif sep and key == 'COOKIE_SECURE':
        updated.append('COOKIE_SECURE=true')
        seen.add(key)
    else:
        updated.append(line)
if 'ALLOWED_ORIGINS' not in seen:
    updated.append(f'ALLOWED_ORIGINS=https://{domain}')
if 'COOKIE_SECURE' not in seen:
    updated.append('COOKIE_SECURE=true')
fd, tmp = tempfile.mkstemp(dir=path.parent, prefix='.app.env.')
try:
    with os.fdopen(fd, 'w') as f:
        f.write('\n'.join(updated) + '\n')
    os.chmod(tmp, 0o600)
    os.replace(tmp, path)
finally:
    if os.path.exists(tmp):
        os.unlink(tmp)
PY

"$bt_nginx" -t -c /www/server/nginx/conf/nginx.conf
"$bt_nginx" -s reload
systemctl restart beike-platform-test.service

ready=0
for _ in {1..15}; do
  if curl --max-time 3 -fsS http://127.0.0.1:8091/api/ready >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 1
done
if [ "$ready" != 1 ]; then
  echo "错误：beike-platform-test 就绪检查超时" >&2
  exit 1
fi
echo "测试环境 HTTPS 已就绪：https://${domain}/"
