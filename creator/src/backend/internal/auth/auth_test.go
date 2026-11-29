package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func setupAuthTestDB(t *testing.T, adminPassHash string) (config.Config, *time.Time) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "auth.db")
	if err := migrate.Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	cfg := config.Config{
		DatabaseURL:       "file:" + dbPath,
		DatabasePath:      dbPath,
		AccessToken:       "test-access-token",
		RelaySecretKey:    "test-relay-master-secret-key-for-auth",
		AdminUsername:     "jinzhuo",
		AdminPasswordHash: adminPassHash,
	}
	return cfg, &now
}

func execHandler(h http.Handler, method, target, body, remoteAddr string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(c)
		}
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func decodeMap(t *testing.T, rr *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("invalid json response (%d): %v body=%s", rr.Code, err, rr.Body.String())
	}
	return out
}

func findCookie(rr *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rr.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestAdminAuthLockoutIsolationAndPasswordChange(t *testing.T) {
	hash, err := HashPassword("JinzhuoSuperSecret#2026")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("rejects-when-password-hash-unconfigured", func(t *testing.T) {
		cfgNoHash, now := setupAuthTestDB(t, "")
		svc := NewService(cfgNoHash, WithClock(func() time.Time { return *now }))
		rr := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
			`{"username":"jinzhuo","password":"anything"}`, "10.0.0.5:1000")
		if rr.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 when BEIKE_ADMIN_PASSWORD_HASH unset, got %d", rr.Code)
		}
	})

	cfg, now := setupAuthTestDB(t, hash)
	svc := NewService(cfg, WithClock(func() time.Time { return *now }))

	// 1. 连续失败 5 次触发 15 分钟 IP 锁定。
	for i := 1; i < AdminMaxFailures; i++ {
		rr := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
			`{"username":"jinzhuo","password":"wrong"}`, "192.0.2.99:9000")
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i, rr.Code)
		}
	}
	rrLock := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
		`{"username":"jinzhuo","password":"wrong"}`, "192.0.2.99:9000")
	if rrLock.Code != http.StatusTooManyRequests {
		t.Fatalf("5th failure expected 429 lock, got %d body=%s", rrLock.Code, rrLock.Body.String())
	}
	// 锁定期间即使输入正确密码也必须拒绝。
	rrDuringLock := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
		`{"username":"jinzhuo","password":"JinzhuoSuperSecret#2026"}`, "192.0.2.99:9000")
	if rrDuringLock.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 while IP locked, got %d", rrDuringLock.Code)
	}

	// 2. 15 分钟后自动解锁，正确密码可登录。
	*now = now.Add(AdminLockDuration + time.Second)
	rrAdminOK := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
		`{"username":"jinzhuo","password":"JinzhuoSuperSecret#2026"}`, "192.0.2.99:9000")
	if rrAdminOK.Code != http.StatusOK {
		t.Fatalf("expected 200 after lock window expired, got %d body=%s", rrAdminOK.Code, rrAdminOK.Body.String())
	}
	adminCookie := findCookie(rrAdminOK, AdminSessionCookieName)
	if adminCookie == nil || !adminCookie.HttpOnly {
		t.Fatalf("expected HttpOnly admin cookie, got %#v", adminCookie)
	}

	// 3. 验证普通用户 Cookie 绝对无法穿透 RequireAdmin。
	protectedAdmin := svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminMe))
	rrNoCookie := execHandler(protectedAdmin, "GET", "/api/admin/auth/me", "", "192.0.2.99:9000")
	if rrNoCookie.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without admin cookie, got %d", rrNoCookie.Code)
	}
	rrUserCookieOnly := execHandler(protectedAdmin, "GET", "/api/admin/auth/me", "", "192.0.2.99:9000", &http.Cookie{
		Name:  UserSessionCookieName,
		Value: adminCookie.Value, // 即使用同一个 token 串放在普通用户 cookie 里也无效
	})
	if rrUserCookieOnly.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when only user cookie present, got %d", rrUserCookieOnly.Code)
	}

	rrAdminSecond := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
		`{"username":"jinzhuo","password":"JinzhuoSuperSecret#2026"}`, "192.0.2.99:9000")
	otherAdminCookie := findCookie(rrAdminSecond, AdminSessionCookieName)
	if otherAdminCookie == nil {
		t.Fatal("expected second admin session cookie")
	}

	rrBadChange := execHandler(svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminPasswordUpdate)), "PUT", "/api/admin/auth/password",
		`{"currentPassword":"wrong-password","newPassword":"BrandNewAdmin#2026"}`, "192.0.2.99:9000", adminCookie)
	if rrBadChange.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong current admin password, got %d", rrBadChange.Code)
	}

	rrChangeOK := execHandler(svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminPasswordUpdate)), "PUT", "/api/admin/auth/password",
		`{"currentPassword":"JinzhuoSuperSecret#2026","newPassword":"BrandNewAdmin#2026"}`, "192.0.2.99:9000", adminCookie)
	if rrChangeOK.Code != http.StatusOK {
		t.Fatalf("expected 200 on admin password update, got %d body=%s", rrChangeOK.Code, rrChangeOK.Body.String())
	}

	rrOtherRevoked := execHandler(http.HandlerFunc(svc.HandleAdminMe), "GET", "/api/admin/auth/me", "", "192.0.2.99:9000", otherAdminCookie)
	if decodeMap(t, rrOtherRevoked)["authenticated"] != false {
		t.Fatal("expected other admin session to be revoked after password update")
	}
	rrCurrentKept := execHandler(http.HandlerFunc(svc.HandleAdminMe), "GET", "/api/admin/auth/me", "", "192.0.2.99:9000", adminCookie)
	if decodeMap(t, rrCurrentKept)["authenticated"] != true {
		t.Fatal("expected current admin session to stay active after password update")
	}
	rrOldPassLogin := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
		`{"username":"jinzhuo","password":"JinzhuoSuperSecret#2026"}`, "192.0.2.99:9000")
	if rrOldPassLogin.Code != http.StatusUnauthorized {
		t.Fatalf("expected old admin password to fail after update, got %d", rrOldPassLogin.Code)
	}
	rrNewPassLogin := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
		`{"username":"jinzhuo","password":"BrandNewAdmin#2026"}`, "192.0.2.99:9000")
	if rrNewPassLogin.Code != http.StatusOK {
		t.Fatalf("expected new admin password login 200, got %d body=%s", rrNewPassLogin.Code, rrNewPassLogin.Body.String())
	}

}

func TestClientIPTrustsProxyHeadersOnlyFromLoopback(t *testing.T) {
	reqSpoofed := httptest.NewRequest("POST", "/api/admin/auth/login", nil)
	reqSpoofed.RemoteAddr = "203.0.113.55:43210"
	reqSpoofed.Header.Set("X-Forwarded-For", "1.2.3.4")
	reqSpoofed.Header.Set("X-Real-IP", "5.6.7.8")
	if got := ClientIP(reqSpoofed); got != "203.0.113.55" {
		t.Fatalf("expected non-loopback RemoteAddr to ignore spoofed proxy headers, got %q", got)
	}

	reqProxied := httptest.NewRequest("POST", "/api/admin/auth/login", nil)
	reqProxied.RemoteAddr = "127.0.0.1:51730"
	reqProxied.Header.Set("X-Real-IP", "198.51.100.42")
	if got := ClientIP(reqProxied); got != "198.51.100.42" {
		t.Fatalf("expected loopback proxy to honor X-Real-IP, got %q", got)
	}

	// 多跳代理场景：X-Real-IP 为容器私网网关时，应从 X-Forwarded-For 精准提取公网客户端 IP。
	reqMultiHop := httptest.NewRequest("POST", "/api/auth/login/password", nil)
	reqMultiHop.RemoteAddr = "127.0.0.1:51730"
	reqMultiHop.Header.Set("X-Real-IP", "172.18.0.2")
	reqMultiHop.Header.Set("X-Forwarded-For", "198.51.100.88, 172.18.0.2")
	if got := ClientIP(reqMultiHop); got != "198.51.100.88" {
		t.Fatalf("expected public IP from X-Forwarded-For over private X-Real-IP, got %q", got)
	}

	t.Setenv("BEIKE_TRUSTED_PROXIES", "172.16.0.0/12")
	reqDockerProxy := httptest.NewRequest("POST", "/api/auth/login/password", nil)
	reqDockerProxy.RemoteAddr = "172.18.0.3:41234"
	reqDockerProxy.Header.Set("X-Forwarded-For", "198.51.100.77")
	if got := ClientIP(reqDockerProxy); got != "198.51.100.77" {
		t.Fatalf("expected trusted proxy CIDR to honor X-Forwarded-For, got %q", got)
	}
}

func TestAccountOpsUnlockAndResetPassword(t *testing.T) {
	cfg, now := setupAuthTestDB(t, "")
	svc := NewService(cfg, WithClock(func() time.Time { return *now }))

	seedLoginAccount(t, cfg, "ops@qq.com", "OldPassword1")
	for range 5 {
		_ = execHandler(http.HandlerFunc(svc.HandleLoginPassword), "POST", "/api/auth/login/password",
			`{"email":"ops@qq.com","password":"WrongPassword"}`, "198.51.100.30:1234")
	}
	rrLocked := execHandler(http.HandlerFunc(svc.HandleLoginPassword), "POST", "/api/auth/login/password",
		`{"email":"ops@qq.com","password":"OldPassword1"}`, "198.51.100.30:1234")
	if rrLocked.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 before unlock, got %d", rrLocked.Code)
	}

	cleared, err := UnlockUserByEmail(context.Background(), cfg, "OPS@qq.com")
	if err != nil || cleared != 1 {
		t.Fatalf("expected 1 cleared attempt, got %d err=%v", cleared, err)
	}
	rrUnlocked := execHandler(http.HandlerFunc(svc.HandleLoginPassword), "POST", "/api/auth/login/password",
		`{"email":"ops@qq.com","password":"OldPassword1"}`, "198.51.100.30:1234")
	if rrUnlocked.Code != http.StatusOK {
		t.Fatalf("expected 200 after unlock, got %d body=%s", rrUnlocked.Code, rrUnlocked.Body.String())
	}

	if err := ResetUserPasswordByEmail(context.Background(), cfg, "ops@qq.com", "NewStrongPass2"); err != nil {
		t.Fatalf("reset password failed: %v", err)
	}
	rrNew := execHandler(http.HandlerFunc(svc.HandleLoginPassword), "POST", "/api/auth/login/password",
		`{"email":"ops@qq.com","password":"NewStrongPass2"}`, "198.51.100.30:1234")
	if rrNew.Code != http.StatusOK {
		t.Fatalf("expected 200 with reset password, got %d body=%s", rrNew.Code, rrNew.Body.String())
	}
}

func seedLoginAccount(t *testing.T, cfg config.Config, email, password string) {
	t.Helper()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO "User" ("id","email","nickname","passwordHash","workspaceId","lastActiveAt","createdAt","updatedAt")
	    VALUES (?,?,?,?,'ws_test','','','')`, "usr_"+email, email, email, hash)
	if err != nil {
		t.Fatal(err)
	}
}

func TestStandalonePasswordChangeAndBYOKEligibility(t *testing.T) {
	cfg, _ := setupAuthTestDB(t, "")
	seedLoginAccount(t, cfg, "existing@example.test", "OriginalPassword")
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE "PricingSetting" SET "requireMembershipForByok"=1 WHERE "id"=1`); err != nil {
		t.Fatal(err)
	}
	service := NewService(cfg)
	login := func(password string) *httptest.ResponseRecorder {
		return execHandler(http.HandlerFunc(service.HandleLoginPassword), "POST", "/api/auth/login/password",
			`{"account":"existing@example.test","password":"`+password+`"}`, "")
	}
	first := login("OriginalPassword")
	cookie := findCookie(first, UserSessionCookieName)
	if first.Code != http.StatusOK || cookie == nil {
		t.Fatal("已有账号未能凭原密码登录")
	}
	payload := decodeMap(t, first)
	if payload["authPolicy"] != nil || payload["user"].(map[string]any)["canUseCustomApiKey"] != false {
		t.Fatal("会话公开了退役策略，或放宽了自有密钥授权")
	}
	change := func(old string) *httptest.ResponseRecorder {
		return execHandler(http.HandlerFunc(service.HandleChangePassword), "PUT", "/api/auth/user/password",
			`{"oldPassword":"`+old+`","newPassword":"UpdatedPassword"}`, "", cookie)
	}
	if change("IncorrectPassword").Code != http.StatusBadRequest {
		t.Fatal("允许错误原密码改密")
	}
	if change("OriginalPassword").Code != http.StatusOK || login("UpdatedPassword").Code != http.StatusOK || login("OriginalPassword").Code != http.StatusUnauthorized {
		t.Fatal("已登录账号无法校验旧密码并换用新密码")
	}
}
