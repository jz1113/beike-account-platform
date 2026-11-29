#!/usr/bin/env bash
# Enable HTTPS after DNS points at this server and HTTP bootstrap is working.
set -euo pipefail
DOMAIN="${1:-}"
EMAIL="${2:-}"
REPO_DIR="${REPO_DIR:-/opt/beike}"
DATA_DIR="${DATA_DIR:-/var/lib/beike}"
if [[ "$(id -u)" -ne 0 || ! "$DOMAIN" =~ ^[A-Za-z0-9.-]+$ || "$DOMAIN" != *.* || -z "$EMAIL" ]]; then
  echo "用法: sudo bash tools/deploy/enable-https.sh <域名> <证书通知邮箱>" >&2
  exit 1
fi
PUBLIC_WEB="${BEIKE_PUBLIC_WEB:-}"
if [[ -z "$PUBLIC_WEB" && -f "$DATA_DIR/.env" ]]; then
  PUBLIC_WEB="$(sed -nE "s/^[[:space:]]*BEIKE_PUBLIC_WEB=[\"']?([^\"'#[:space:]]*).*$/\1/p" "$DATA_DIR/.env" | tail -n 1)"
fi
if [[ "$PUBLIC_WEB" != "1" && ! -f /etc/nginx/.htpasswd ]]; then
  echo "当前未开启 BEIKE_PUBLIC_WEB=1（私有模式），但缺少 /etc/nginx/.htpasswd；请先使用 htpasswd 创建账号密码后再启用 HTTPS。" >&2
  exit 1
fi
certbot certonly --webroot -w /var/www/html --non-interactive --agree-tos --email "$EMAIL" -d "$DOMAIN"
sed -e "s|__DOMAIN__|$DOMAIN|g" -e "s|__REPO_DIR__|$REPO_DIR|g" \
  "$REPO_DIR/tools/deploy/nginx.https.conf.example" > /etc/nginx/sites-available/beike-domain
if [[ "$PUBLIC_WEB" != "1" ]]; then
  sed -i \
    -e 's|^    # auth_basic "Beike Cloud Graph";$|    auth_basic "Beike Cloud Graph";|' \
    -e 's|^    # auth_basic_user_file /etc/nginx/.htpasswd;$|    auth_basic_user_file /etc/nginx/.htpasswd;|' \
    -e 's|^    # set \$beike_web_user \$remote_user;$|    set $beike_web_user $remote_user;|' \
    /etc/nginx/sites-available/beike-domain
fi
chmod 644 /etc/nginx/sites-available/beike-domain
ln -sfn /etc/nginx/sites-available/beike-domain /etc/nginx/sites-enabled/beike-domain
rm -f /etc/nginx/sites-enabled/beike /etc/nginx/sites-enabled/default
nginx -t
systemctl reload nginx
install -d -m 755 /etc/letsencrypt/renewal-hooks/deploy
cat > /etc/letsencrypt/renewal-hooks/deploy/beike-nginx.sh <<'HOOK'
#!/usr/bin/env bash
systemctl reload nginx
HOOK
chmod 755 /etc/letsencrypt/renewal-hooks/deploy/beike-nginx.sh
echo "HTTPS 已启用：https://$DOMAIN/；更新 PUBLIC_WEB_ORIGIN 后重启 beike 服务。"
