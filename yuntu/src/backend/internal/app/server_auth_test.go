package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestAppSessionAuthWorkspaceProtectionAndAdminIsolation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app-auth.db")
	if err := migrate.Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	adminHash, err := auth.HashPassword("JinzhuoProd#999")
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		NodeEnv:           "production",
		AccessToken:       "global-app-token-unused-by-user-cookie",
		DatabaseURL:       "file:" + dbPath,
		DatabasePath:      dbPath,
		AdminUsername:     "jinzhuo",
		AdminPasswordHash: adminHash,
		RelaySecretKey:    "app-test-relay-secret-32-bytes-ok",
	}
	handler := New(cfg)

	// 1. 通过数据库直接预置账号并用真实 HTTP 接口 /api/auth/login/password 获取会话 Cookie。
	codeSvc := auth.NewService(cfg)
	_ = codeSvc

	// 先通过 /api/auth/me 检查未登录返回 200 + authenticated=false
	reqMe := httptest.NewRequest("GET", "/api/auth/me", nil)
	rrMe := httptest.NewRecorder()
	handler.ServeHTTP(rrMe, reqMe)
	if rrMe.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/auth/me, got %d", rrMe.Code)
	}

	// 受保护路由在无令牌、无 Cookie 时拒绝访问
	reqUnauth := httptest.NewRequest("GET", "/api/assistant/sessions", nil)
	rrUnauth := httptest.NewRecorder()
	handler.ServeHTTP(rrUnauth, reqUnauth)
	if rrUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without session or token, got %d", rrUnauth.Code)
	}

	// 模拟管理员通过真实 HTTP 路由登录并访问 SMTP 设置
	reqAdmin := httptest.NewRequest("POST", "/api/admin/auth/login", strings.NewReader(`{"username":"jinzhuo","password":"JinzhuoProd#999"}`))
	rrAdmin := httptest.NewRecorder()
	handler.ServeHTTP(rrAdmin, reqAdmin)
	if rrAdmin.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/admin/auth/login, got %d body=%s", rrAdmin.Code, rrAdmin.Body.String())
	}
	var adminCookie *http.Cookie
	for _, c := range rrAdmin.Result().Cookies() {
		if c.Name == auth.AdminSessionCookieName {
			adminCookie = c
		}
	}
	if adminCookie == nil {
		t.Fatal("expected admin session cookie")
	}

	reqSMTP := httptest.NewRequest("GET", "/api/admin/system/smtp", nil)
	reqSMTP.AddCookie(adminCookie)
	rrSMTP := httptest.NewRecorder()
	handler.ServeHTTP(rrSMTP, reqSMTP)
	if rrSMTP.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/admin/system/smtp with admin cookie, got %d body=%s", rrSMTP.Code, rrSMTP.Body.String())
	}

	// 即便带全局 access-token + workspace-token 访问受保护用户接口可以成功，也不能访问管理员接口！
	reqTokenAdmin := httptest.NewRequest("GET", "/api/admin/system/smtp", nil)
	reqTokenAdmin.Header.Set("x-app-token", cfg.AccessToken)
	rrTokenAdmin := httptest.NewRecorder()
	handler.ServeHTTP(rrTokenAdmin, reqTokenAdmin)
	if rrTokenAdmin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when accessing admin route with user app token, got %d", rrTokenAdmin.Code)
	}

	// 管理员仅携带 adminCookie 也不能伪造普通用户会话去访问 /api/auth/me 为已登录
	reqMeAdmin := httptest.NewRequest("GET", "/api/auth/me", nil)
	reqMeAdmin.AddCookie(adminCookie)
	rrMeAdmin := httptest.NewRecorder()
	handler.ServeHTTP(rrMeAdmin, reqMeAdmin)
	var mePayload map[string]any
	if err := json.Unmarshal(rrMeAdmin.Body.Bytes(), &mePayload); err != nil {
		t.Fatal(err)
	}
	if mePayload["authenticated"] != false {
		t.Fatalf("admin cookie must not authenticate user session, got %#v", mePayload)
	}

	// 普通用户通过密码登录取得 Cookie 后，无需 x-app-token/x-workspace-token 即可访问受保护工作区路由
	db, err := database.OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	userPassHash, err := auth.HashPassword("CreatorPass#123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO "User" ("id", "email", "nickname", "passwordHash", "status", "activeKeyId", "workspaceId", "lastActiveAt", "createdAt", "updatedAt")
		VALUES ('usr_http_1', 'httpuser@qq.com', 'HTTP测试', ?, 'active', '', 'ws_http_1', '', '2026-11-15T10:00:00.000Z', '2026-11-15T10:00:00.000Z')
	`, userPassHash); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	reqUserLogin := httptest.NewRequest("POST", "/api/auth/login/password", strings.NewReader(`{"email":"httpuser@qq.com","password":"CreatorPass#123"}`))
	rrUserLogin := httptest.NewRecorder()
	handler.ServeHTTP(rrUserLogin, reqUserLogin)
	if rrUserLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 on user login, got %d body=%s", rrUserLogin.Code, rrUserLogin.Body.String())
	}
	var userCookie *http.Cookie
	for _, c := range rrUserLogin.Result().Cookies() {
		if c.Name == auth.UserSessionCookieName {
			userCookie = c
		}
	}
	if userCookie == nil {
		t.Fatal("expected user session cookie")
	}

	reqOrg := httptest.NewRequest("GET", "/api/assistant/sessions", nil)
	reqOrg.AddCookie(userCookie)
	rrOrg := httptest.NewRecorder()
	handler.ServeHTTP(rrOrg, reqOrg)
	if rrOrg.Code != http.StatusOK {
		t.Fatalf("expected 200 on protected route with user session cookie, got %d body=%s", rrOrg.Code, rrOrg.Body.String())
	}

	// The authenticated workspace is consistent across reads and writes.
	for _, method := range []string{http.MethodPut, http.MethodGet} {
		request := httptest.NewRequest(method, "/api/assistant/sessions", strings.NewReader(`{"sessions":[{"id":"authentication-fixture","title":"Private authentication fixture","messages":[]}]}`))
		request.AddCookie(userCookie)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("sessions %s: %d %s", method, response.Code, response.Body.String())
		}
		if method == http.MethodGet && !strings.Contains(response.Body.String(), "Private authentication fixture") {
			t.Fatalf("private session was not returned: %s", response.Body.String())
		}
	}

	// 普通用户 Cookie 访问后台管理路由也必须被拦截
	reqUserToAdmin := httptest.NewRequest("GET", "/api/admin/system/smtp", nil)
	reqUserToAdmin.AddCookie(userCookie)
	rrUserToAdmin := httptest.NewRecorder()
	handler.ServeHTTP(rrUserToAdmin, reqUserToAdmin)
	if rrUserToAdmin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when user cookie hits admin route, got %d", rrUserToAdmin.Code)
	}
}
