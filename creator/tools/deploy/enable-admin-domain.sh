#!/usr/bin/env bash
# 安装旧后台子域名兼容入口，管理界面由完整平台提供。
set -euo pipefail
ADMIN_DOMAIN="${1:-}"
EMAIL="${2:-}"
PLATFORM_DOMAIN="${3:-${BEIKE_PLATFORM_DOMAIN:-}}"
CERTBOT_ACCOUNT="${CERTBOT_ACCOUNT:-}"
REPO_DIR="${REPO_DIR:-/opt/beike}"
MAIN_NGINX_CONFIG="${MAIN_NGINX_CONFIG:-/etc/nginx/sites-available/beike-domain}"
HTPASSWD=/etc/nginx/.htpasswd-admin
domain_pattern='^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$'
if [[ ! "$ADMIN_DOMAIN" =~ $domain_pattern || ! "$PLATFORM_DOMAIN" =~ $domain_pattern || ( -z "$EMAIL" && -z "$CERTBOT_ACCOUNT" ) ]]; then
  echo "用法：sudo bash tools/deploy/enable-admin-domain.sh <旧后台域名> <证书通知邮箱> <完整平台主域名>" >&2
  echo "可用 BEIKE_PLATFORM_DOMAIN 指定完整平台主域名；复用 CERTBOT_ACCOUNT 时邮箱可传空字符串。" >&2
  exit 1
fi
if [[ "$(printf '%s' "$ADMIN_DOMAIN" | tr '[:upper:]' '[:lower:]')" == "$(printf '%s' "$PLATFORM_DOMAIN" | tr '[:upper:]' '[:lower:]')" ]]; then
  echo "旧后台域名与完整平台主域名必须不同，以免访问时循环跳转。" >&2
  exit 1
fi
if [[ "$(id -u)" -ne 0 ]]; then
  echo "安装 Nginx 站点与证书需要 sudo。" >&2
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
  -e "s|__PLATFORM_DOMAIN__|$PLATFORM_DOMAIN|g" \
  "$REPO_DIR/tools/deploy/nginx.admin.conf.example" > /etc/nginx/sites-available/beike-admin
chmod 644 /etc/nginx/sites-available/beike-admin
chown root:www-data "$HTPASSWD"
chmod 640 "$HTPASSWD"
ln -sfn /etc/nginx/sites-available/beike-admin /etc/nginx/sites-enabled/beike-admin
nginx -t
systemctl reload nginx
echo "旧后台书签 https://$ADMIN_DOMAIN/admin 已连接完整平台；工作台入口为 https://$PLATFORM_DOMAIN/manage/。"
