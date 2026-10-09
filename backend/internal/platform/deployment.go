package platform

import (
	"os"
	"strings"
)

// AllowedOrigin 判断写请求的 Origin 是否在允许名单内。
func AllowedOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	allowed := os.Getenv("ALLOWED_ORIGINS")
	if allowed == "" {
		allowed = "http://127.0.0.1:5178,http://localhost:5178"
	}
	for _, candidate := range strings.Split(allowed, ",") {
		if origin == strings.TrimSpace(candidate) {
			return true
		}
	}
	return false
}

// SessionCookieName 会话 Cookie 名称，可通过环境变量隔离多个部署。
func SessionCookieName() string {
	if name := os.Getenv("SESSION_COOKIE_NAME"); name != "" {
		return name
	}
	return "beike_session"
}

// SecureCookie 是否启用 Secure Cookie（HTTPS 部署）。
func SecureCookie() bool { return os.Getenv("COOKIE_SECURE") == "true" }
