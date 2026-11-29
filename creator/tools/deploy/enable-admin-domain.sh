#!/usr/bin/env bash
# 为管理后台启用独立 HTTPS 子域名；须先完成主域名 enable-https.sh 并把子域名解析到本机。
set -euo pipefail
ADMIN_DOMAIN="${1:-}"
EMAIL="${2:-}"
CERTBOT_ACCOUNT="${CERTBOT_ACCOUNT:-}"
REPO_DIR="${REPO_DIR:-/opt/beike}"
MAIN_NGINX_CONFIG="${MAIN_NGINX_CONFIG:-/etc/nginx/sites-available/beike-domain}"
HTPASSWD=/etc/nginx/.htpasswd-admin
if [[ "$(id -u)" -ne 0 || ! "$ADMIN_DOMAIN" =~ ^[A-Za-z0-9.-]+$ || "$ADMIN_DOMAIN" != *.* || ( -z "$EMAIL" && -z "$CERTBOT_ACCOUNT" ) ]]; then
  echo "用法: sudo bash tools/deploy/enable-admin-domain.sh <后台子域名> <证书通知邮箱>；或设置 CERTBOT_ACCOUNT 复用已有证书账户。" >&2
  exit 1
fi
if [[ ! -s "$HTPASSWD" ]]; then
  echo "缺少 $HTPASSWD；请先执行: sudo htpasswd -c $HTPASSWD <口令用户名>（不要与后台管理员同名同密码）" >&2
  exit 1
fi
if ! grep -q 'location \^~ /admin' "$MAIN_NGINX_CONFIG" 2>/dev/null || \
   ! grep -q 'location \^~ /api/admin/' "$MAIN_NGINX_CONFIG" 2>/dev/null; then
  echo "主域名配置未屏蔽后台；请先更新主域名配置，自定义站点用 MAIN_NGINX_CONFIG 指定配置路径。" >&2
  exit 1
fi
nginx -t
certbot_args=(certonly --webroot -w /var/www/html --non-interactive --agree-tos -d "$ADMIN_DOMAIN")
if [[ -n "$EMAIL" ]]; then certbot_args+=(--email "$EMAIL"); fi
if [[ -n "$CERTBOT_ACCOUNT" ]]; then certbot_args+=(--account "$CERTBOT_ACCOUNT"); fi
certbot "${certbot_args[@]}"
sed -e "s|__ADMIN_DOMAIN__|$ADMIN_DOMAIN|g" \
  "$REPO_DIR/tools/deploy/nginx.admin.conf.example" > /etc/nginx/sites-available/beike-admin
chmod 644 /etc/nginx/sites-available/beike-admin
chown root:www-data "$HTPASSWD"
chmod 640 "$HTPASSWD"
ln -sfn /etc/nginx/sites-available/beike-admin /etc/nginx/sites-enabled/beike-admin
nginx -t
systemctl reload nginx
echo "管理后台已启用：https://$ADMIN_DOMAIN/admin ；主域名 /admin 现返回 404。"
