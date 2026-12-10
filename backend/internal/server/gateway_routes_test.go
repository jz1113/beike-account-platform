package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHostSwitchHandlerLegacyRedirects(t *testing.T) {
	aigc := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("aigc:" + r.URL.Path))
	})
	yuntu := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("yuntu:" + r.URL.Path))
	})
	handler := HostSwitchHandler(aigc, yuntu)

	cases := []struct {
		name     string
		target   string
		location string
	}{
		{name: "quark root", target: "/quark", location: "/manage/quark/accounts"},
		{name: "quark trailing slash", target: "/quark/", location: "/manage/quark/accounts"},
		{name: "quark root with query", target: "/quark?orgId=2", location: "/manage/quark/accounts?orgId=2"},
		{name: "quark accounts", target: "/quark/accounts", location: "/manage/quark/accounts"},
		{name: "quark review with query", target: "/quark/review?status=pending", location: "/manage/quark/review?status=pending"},
		{name: "ai root", target: "/ai", location: "/manage/ai/channels"},
		{name: "ai trailing slash", target: "/ai/", location: "/manage/ai/channels"},
		{name: "ai root with view query", target: "/ai?view=billing", location: "/manage/ai/channels?view=billing"},
		{name: "ai channels", target: "/ai/channels", location: "/manage/ai/channels"},
		{name: "ai models", target: "/ai/models", location: "/manage/ai/models"},
		{name: "ai projects", target: "/ai/projects", location: "/manage/ai/projects"},
		{name: "ai relay-channels", target: "/ai/relay-channels", location: "/manage/ai/channels"},
		{name: "ai billing-logs", target: "/ai/billing-logs?page=2", location: "/manage/ai/channels?view=billing&page=2"},
		{name: "ai gpu-logs", target: "/ai/gpu-logs", location: "/manage/ai/channels?view=billing"},
		{name: "ai cloud-tasks", target: "/ai/cloud-tasks", location: "/manage/ai/channels?view=billing"},
		{name: "ai keys", target: "/ai/keys", location: "/manage/ai/channels?view=keys"},
		{name: "dashboard root", target: "/dashboard", location: "/manage/"},
		{name: "dashboard workplace", target: "/dashboard/workplace", location: "/manage/"},
		{name: "login redirect", target: "/user/login?redirect=/manage/datacenter/skills", location: "/?auth=login&redirect=%2Fmanage%2Fdatacenter%2Fskills"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+tc.target, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusFound {
				t.Fatalf("GET %s expected status 302, got %d (body=%q)", tc.target, rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("Location"); got != tc.location {
				t.Fatalf("GET %s expected Location %q, got %q", tc.target, tc.location, got)
			}
		})
	}
}

func TestIsLegacyManagePagePath(t *testing.T) {
	positives := []string{
		"/quark",
		"/quark/accounts",
		"/quark/review",
		"/ai",
		"/ai/channels",
		"/ai/models",
		"/ai/projects",
		"/datacenter/skills",
		"/jd/graphic",
		"/novel/books",
		"/suppliers/orgs",
		"/rules/config",
		"/tech/platform",
		"/ai-center/skills",
		"/quark-account/accounts",
	}
	for _, p := range positives {
		if !isLegacyManagePagePath(p) {
			t.Errorf("expected isLegacyManagePagePath(%q) = true", p)
		}
	}

	negatives := []string{
		"/",
		"/home",
		"/canvas",
		"/skills",
		"/library",
		"/history",
		"/settings",
		"/manage/quark/accounts",
		"/manage/ai/channels",
		"/api/quark/orgs",
		"/api/ai/models",
		"/airy",
		"/quarks",
	}
	for _, p := range negatives {
		if isLegacyManagePagePath(p) {
			t.Errorf("expected isLegacyManagePagePath(%q) = false", p)
		}
	}
}

func TestIsManageGatewayPathAndDispatch(t *testing.T) {
	aigc := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("aigc:" + r.URL.Path))
	})
	yuntu := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("yuntu:" + r.URL.Path))
	})
	handler := HostSwitchHandler(aigc, yuntu)

	managePaths := []string{
		"/manage",
		"/manage/",
		"/manage/datacenter/skills",
		"/manage/quark/accounts",
		"/manage/ai/channels",
		"/logo.png",
		"/healthz",
		"/api/ready",
		"/api/currentUser",
		"/api/accountSettingCurrentUser",
		"/api/books",
		"/api/books/b1/chapters",
		"/api/users",
		"/api/users/1",
		"/api/auth/profile",
		"/api/auth/password",
		"/api/auth/sso-status",
		"/api/auth/sso-ticket",
		"/api/auth/download-ticket",
		"/api/config",
		"/api/debug/sign",
		"/api/logs",
		"/api/login/outLogin",
		"/api/dashboard/stats",
		"/api/covers/1.jpg",
		"/api/quark/orgs",
		"/api/jd/graphic/skus",
		"/api/biz/jd_graphic/rules",
		"/api/governance/rules-overview",
		"/api/admin/suppliers-overview",
		"/api/admin/system-status",
		"/api/admin/operation-logs",
		"/api/admin/quota-approvals",
		"/api/admin/quota-approvals/10/review",
		"/api/datacenter/skills",
		"/api/tech/ai/cloud-gpu/overview",
		"/api/open/v1/cloud-gpu/telemetry",
		"/brands/quark.png",
		"/model-logos/qwen.svg",
		"/platforms/jd.png",
		"/sign/book/list",
		"/book/info",
		"/volume/list",
		"/chapter/content",
	}
	for _, p := range managePaths {
		if !isManageGatewayPath(p) {
			t.Errorf("expected isManageGatewayPath(%q) = true", p)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080"+p, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if got, want := rec.Body.String(), "aigc:"+p; got != want {
			t.Errorf("POST %s dispatched to %q, want %q", p, got, want)
		}
	}

	creatorPaths := []string{
		"/",
		"/home",
		"/canvas",
		"/skills",
		"/library",
		"/history",
		"/settings",
		"/api/auth/login",
		"/api/auth/me",
		"/api/admin/keys",
		"/api/admin/pricing",
		"/api/admin/billing-logs",
		"/api/admin/channels",
		"/api/assistant/sessions",
		"/api/relay/account",
		"/api/system/config",
	}
	for _, p := range creatorPaths {
		if isManageGatewayPath(p) {
			t.Errorf("expected isManageGatewayPath(%q) = false", p)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080"+p, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if got, want := rec.Body.String(), "yuntu:"+p; got != want {
			t.Errorf("POST %s dispatched to %q, want %q", p, got, want)
		}
	}
}
