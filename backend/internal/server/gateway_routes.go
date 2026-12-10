package server

import (
	"net/http"
	"net/url"
	"strings"
)

// HostSwitchHandler 同源路径感知与双子域兼容统一入口分发器（`/` 为门户与云图创作台，`/manage/*` 为贝壳AGI管理中心）。
func HostSwitchHandler(aigcHandler, yuntuHandler http.Handler) http.Handler {
	return hostGateway(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if yuntuHandler == nil {
			aigcHandler.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		if r.Method == http.MethodGet && (p == "/user/login" || p == "/manage/user/login") {
			target := "/?auth=login"
			next := r.URL.Query().Get("redirect")
			if next == "/manage" || strings.HasPrefix(next, "/manage/") {
				target += "&redirect=" + url.QueryEscape(next)
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if r.Method == http.MethodGet {
			if target := legacyConsoleRedirect(r.URL); target != "" {
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
		}
		if r.Method == http.MethodGet && isLegacyManagePagePath(p) {
			target := "/manage" + p
			switch strings.TrimRight(p, "/") {
			case "/dashboard", "/dashboard/workplace":
				target = "/manage/"
			case "/ai":
				target = "/manage/ai/channels"
			case "/quark":
				target = "/manage/quark/accounts"
			}
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if isManageGatewayPath(p) {
			aigcHandler.ServeHTTP(w, r)
			return
		}
		yuntuHandler.ServeHTTP(w, r)
	}))
}

func legacyConsoleRedirect(u *url.URL) string {
	var target string
	switch strings.TrimRight(u.Path, "/") {
	case "/ai/relay-channels", "/tech/ai/relay-channels":
		target = "/manage/ai/channels"
	case "/ai/billing-logs", "/tech/ai/billing-logs":
		return legacyChannelViewRedirect(u, "billing")
	case "/ai/gpu-logs", "/tech/ai/gpu-logs", "/ai/cloud-tasks", "/tech/ai/cloud-tasks":
		return legacyChannelViewRedirect(u, "billing")
	case "/ai/keys", "/tech/ai/keys", "/tech/commercial":
		return legacyChannelViewRedirect(u, "keys")
	default:
		if u.Path != "/admin" && !strings.HasPrefix(u.Path, "/admin/") {
			return ""
		}
		section, _, _ := strings.Cut(strings.TrimLeft(strings.TrimPrefix(u.Path, "/admin"), "/"), "/")
		switch section {
		case "", "overview", "channels":
			target = "/manage/ai/channels"
		case "plaza":
			target = "/manage/ai/models"
		case "keys":
			return legacyChannelViewRedirect(u, "keys")
		case "logs":
			return legacyChannelViewRedirect(u, "billing")
		default:
			target = "/manage" + u.Path
		}
	}
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	return target
}

func legacyChannelViewRedirect(u *url.URL, view string) string {
	query := []string{"view=" + view}
	// 保留其余筛选的顺序、重复键及编码，只替换已退休的面板选择参数。
	for _, pair := range strings.Split(u.RawQuery, "&") {
		key, value, _ := strings.Cut(pair, "=")
		key, _ = url.QueryUnescape(key)
		value, _ = url.QueryUnescape(value)
		if pair == "" || key == "view" || (key == "tab" && (value == "keys" || value == "models" || value == "projects")) {
			continue
		}
		query = append(query, pair)
	}
	return "/manage/ai/channels?" + strings.Join(query, "&")
}

func isLegacyManagePagePath(p string) bool {
	prefixes := []string{
		"/dashboard",
		"/ali",
		"/meituan",
		"/jd",
		"/suppliers",
		"/rules",
		"/datacenter",
		"/tech",
		"/novel",
		"/quark",
		"/ai",
		"/quark-account",
		"/meituan-novel",
		"/jd-graphic",
		"/jd-video",
		"/ai-center",
		"/account",
	}
	for _, prefix := range prefixes {
		if p == prefix || strings.HasPrefix(p, prefix+"/") {
			return true
		}
	}
	return false
}

func isManageGatewayPath(p string) bool {
	if p == "/manage" || strings.HasPrefix(p, "/manage/") {
		return true
	}
	exactPaths := []string{
		"/logo.png",
		"/healthz",
		"/api/ready",
		"/api/currentUser",
		"/api/accountSettingCurrentUser",
		"/api/books",
		"/api/users",
		"/api/auth/profile",
		"/api/auth/password",
		"/api/auth/sso-status",
		"/api/auth/sso-ticket",
		"/api/auth/download-ticket",
		"/api/config",
		"/api/debug/sign",
		"/api/logs",
		"/api/admin/suppliers-overview",
		"/api/admin/system-status",
		"/api/admin/operation-logs",
		"/api/admin/quota-approvals",
	}
	for _, exact := range exactPaths {
		if p == exact {
			return true
		}
	}
	prefixes := []string{
		"/brands/",
		"/model-logos/",
		"/platforms/",
		"/sign/",
		"/book/",
		"/volume/",
		"/chapter/",
		"/api/login/",
		"/api/dashboard/",
		"/api/books/",
		"/api/covers/",
		"/api/quark/",
		"/api/jd/",
		"/api/biz/",
		"/api/governance/",
		"/api/admin/quota-approvals/",
		"/api/datacenter/",
		"/api/tech/",
		"/api/open/",
		"/api/users/",
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}
