package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

type spyMailer struct {
	mu      sync.Mutex
	sent    []EmailMessage
	failErr error
}

func (m *spyMailer) Send(_ context.Context, _ SMTPConfig, msg EmailMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failErr != nil {
		return m.failErr
	}
	m.sent = append(m.sent, msg)
	return nil
}

func (m *spyMailer) lastCode(t *testing.T) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		t.Fatal("expected at least one email sent")
	}
	last := m.sent[len(m.sent)-1]
	re := regexp.MustCompile(`\b(\d{6})\b`)
	match := re.FindStringSubmatch(last.Subject)
	if len(match) < 2 {
		t.Fatalf("failed to extract 6-digit code from subject %q", last.Subject)
	}
	return match[1]
}

func setupAuthTestDB(t *testing.T, adminPassHash string) (config.Config, *spyMailer, *time.Time) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "auth.db")
	if err := migrate.Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	mailer := &spyMailer{}
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	cfg := config.Config{
		DatabaseURL:       "file:" + dbPath,
		DatabasePath:      dbPath,
		AccessToken:       "test-access-token",
		RelaySecretKey:    "test-relay-master-secret-key-for-auth",
		AdminUsername:     "jinzhuo",
		AdminPasswordHash: adminPassHash,
		SMTPHost:          "smtp.qq.com",
		SMTPPort:          465,
		SMTPSecure:        "ssl",
		SMTPUser:          "noreply@beike.ai",
		SMTPPass:          "smtp-pass",
		SMTPFrom:          "贝壳AGI <noreply@beike.ai>",
	}
	return cfg, mailer, &now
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

func TestUserAuthEmailCodeRegisterAutoLoginAndRateLimits(t *testing.T) {
	cfg, mailer, now := setupAuthTestDB(t, "")
	svc := NewService(cfg, WithMailer(mailer), WithClock(func() time.Time { return *now }))

	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveRegisterEmailCodePolicy(context.Background(), db, cfg, true, formatTS(*now)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// 1. 投递失败时返回统一提示，作废本次验证码，允许再次申请。
	mailer.failErr = errors.New("smtp connection timeout")
	rrFail := execHandler(http.HandlerFunc(svc.HandleSendEmailCode), "POST", "/api/auth/email/send-code",
		`{"email":"creator@qq.com","purpose":"register"}`, "203.0.113.10:12345")
	if rrFail.Code != http.StatusOK || len(mailer.sent) != 0 {
		t.Fatalf("expected generic acknowledgment without delivered mail on smtp failure, got %d body=%s", rrFail.Code, rrFail.Body.String())
	}
	mailer.failErr = nil

	// 2. 补发成功后，60s 内再次申请收到相同提示，邮件只投递一次。
	rrSend := execHandler(http.HandlerFunc(svc.HandleSendEmailCode), "POST", "/api/auth/email/send-code",
		`{"email":"Creator@QQ.com","purpose":"register"}`, "203.0.113.10:12345")
	if rrSend.Code != http.StatusOK {
		t.Fatalf("expected 200 on send-code, got %d body=%s", rrSend.Code, rrSend.Body.String())
	}
	code := mailer.lastCode(t)

	*now = now.Add(20 * time.Second)
	rrCooldown := execHandler(http.HandlerFunc(svc.HandleSendEmailCode), "POST", "/api/auth/email/send-code",
		`{"email":"creator@qq.com","purpose":"register"}`, "203.0.113.10:12345")
	if rrCooldown.Code != http.StatusOK || rrCooldown.Body.String() != rrSend.Body.String() || len(mailer.sent) != 1 {
		t.Fatalf("expected generic acknowledgment without a second message during cooldown, got %d body=%s", rrCooldown.Code, rrCooldown.Body.String())
	}

	// 3. 连续输入错误验证码达 5 次后该验证码锁定失效，即使第 6 次输入正确也会被拒绝。
	for i := 0; i < EmailCodeMaxAttempts; i++ {
		rrBadCode := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
			`{"email":"creator@qq.com","code":"000000","password":"Password123","nickname":"林夏"}`, "203.0.113.10:12345")
		if rrBadCode.Code != http.StatusBadRequest {
			t.Fatalf("attempt %d: expected 400, got %d", i+1, rrBadCode.Code)
		}
	}
	rrLockedCode := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"creator@qq.com","code":"`+code+`","password":"Password123","nickname":"林夏"}`, "203.0.113.10:12345")
	if rrLockedCode.Code != http.StatusBadRequest {
		t.Fatalf("expected exhausted code to fail with 400, got %d", rrLockedCode.Code)
	}

	// 4. 超过 60s 冷却后重新发送并完成注册 -> 自动签发登录 Cookie 且初始额度为 0。
	*now = now.Add(45 * time.Second)
	rrResend := execHandler(http.HandlerFunc(svc.HandleSendEmailCode), "POST", "/api/auth/email/send-code",
		`{"email":"creator@qq.com","purpose":"register"}`, "203.0.113.10:12345")
	if rrResend.Code != http.StatusOK {
		t.Fatalf("expected 200 after cooldown, got %d body=%s", rrResend.Code, rrResend.Body.String())
	}
	freshCode := mailer.lastCode(t)

	rrReg := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"creator@qq.com","code":"`+freshCode+`","password":"Password123","nickname":"林夏设计"}`, "203.0.113.10:12345")
	if rrReg.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d body=%s", rrReg.Code, rrReg.Body.String())
	}
	userCookie := findCookie(rrReg, UserSessionCookieName)
	if userCookie == nil || userCookie.Value == "" || !userCookie.HttpOnly {
		t.Fatalf("expected HttpOnly user session cookie on register, got %#v", userCookie)
	}
	regBody := decodeMap(t, rrReg)
	if quota, ok := regBody["quota"].(map[string]any); !ok || quota["hasActiveKey"] != false {
		t.Fatalf("expected new registered user to have no active key, got %#v", regBody["quota"])
	}

	// 5. Me 接口可识别登录状态并绑定独立 workspaceId。
	rrMe := execHandler(http.HandlerFunc(svc.HandleMe), "GET", "/api/auth/me", "", "203.0.113.10:12345", userCookie)
	meBody := decodeMap(t, rrMe)
	if meBody["authenticated"] != true {
		t.Fatalf("expected authenticated=true on /api/auth/me, got %#v", meBody)
	}

	// 6. 退出登录后会话失效，再测试密码登录与邮箱验证码登录。
	rrLogout := execHandler(http.HandlerFunc(svc.HandleLogout), "POST", "/api/auth/logout", "", "203.0.113.10:12345", userCookie)
	if rrLogout.Code != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", rrLogout.Code)
	}
	rrMeAfterLogout := execHandler(http.HandlerFunc(svc.HandleMe), "GET", "/api/auth/me", "", "203.0.113.10:12345", userCookie)
	if decodeMap(t, rrMeAfterLogout)["authenticated"] != false {
		t.Fatal("expected session to be revoked after logout")
	}

	rrBadPass := execHandler(http.HandlerFunc(svc.HandleLoginPassword), "POST", "/api/auth/login/password",
		`{"email":"creator@qq.com","password":"WrongPassword"}`, "203.0.113.10:12345")
	if rrBadPass.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", rrBadPass.Code)
	}

	rrGoodPass := execHandler(http.HandlerFunc(svc.HandleLoginPassword), "POST", "/api/auth/login/password",
		`{"email":"creator@qq.com","password":"Password123"}`, "203.0.113.10:12345")
	if rrGoodPass.Code != http.StatusOK || findCookie(rrGoodPass, UserSessionCookieName) == nil {
		t.Fatalf("expected 200 + session cookie on valid password login, got %d", rrGoodPass.Code)
	}

	// 验证码登录
	*now = now.Add(70 * time.Second)
	rrSendLogin := execHandler(http.HandlerFunc(svc.HandleSendEmailCode), "POST", "/api/auth/email/send-code",
		`{"email":"creator@qq.com","purpose":"login"}`, "203.0.113.10:12345")
	if rrSendLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 on login send-code, got %d body=%s", rrSendLogin.Code, rrSendLogin.Body.String())
	}
	loginCode := mailer.lastCode(t)
	rrCodeLogin := execHandler(http.HandlerFunc(svc.HandleLoginCode), "POST", "/api/auth/login/code",
		`{"email":"creator@qq.com","code":"`+loginCode+`"}`, "203.0.113.10:12345")
	if rrCodeLogin.Code != http.StatusOK || findCookie(rrCodeLogin, UserSessionCookieName) == nil {
		t.Fatalf("expected 200 + session cookie on code login, got %d body=%s", rrCodeLogin.Code, rrCodeLogin.Body.String())
	}
	// 同一验证码不可二次复用
	rrCodeReuse := execHandler(http.HandlerFunc(svc.HandleLoginCode), "POST", "/api/auth/login/code",
		`{"email":"creator@qq.com","code":"`+loginCode+`"}`, "203.0.113.10:12345")
	if rrCodeReuse.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on reused login code, got %d", rrCodeReuse.Code)
	}

	// 忘记密码重置：发送 reset 验证码 -> 更新密码并吊销旧会话 -> 新密码可登录、旧密码失效
	oldSessionCookie := findCookie(rrCodeLogin, UserSessionCookieName)
	*now = now.Add(70 * time.Second)
	rrSendReset := execHandler(http.HandlerFunc(svc.HandleSendEmailCode), "POST", "/api/auth/email/send-code",
		`{"email":"creator@qq.com","purpose":"reset"}`, "203.0.113.10:12345")
	if rrSendReset.Code != http.StatusOK {
		t.Fatalf("expected 200 on reset send-code, got %d body=%s", rrSendReset.Code, rrSendReset.Body.String())
	}
	resetCode := mailer.lastCode(t)
	rrReset := execHandler(http.HandlerFunc(svc.HandleResetPassword), "POST", "/api/auth/password/reset",
		`{"email":"creator@qq.com","code":"`+resetCode+`","password":"NewPassword456"}`, "203.0.113.10:12345")
	if rrReset.Code != http.StatusOK || findCookie(rrReset, UserSessionCookieName) == nil {
		t.Fatalf("expected 200 + fresh session cookie on reset password, got %d body=%s", rrReset.Code, rrReset.Body.String())
	}
	rrOldSessionMe := execHandler(http.HandlerFunc(svc.HandleMe), "GET", "/api/auth/me", "", "", oldSessionCookie)
	if auth, _ := decodeMap(t, rrOldSessionMe)["authenticated"].(bool); auth {
		t.Fatal("expected previous session to be revoked after password reset")
	}
	rrOldPass := execHandler(http.HandlerFunc(svc.HandleLoginPassword), "POST", "/api/auth/login/password",
		`{"email":"creator@qq.com","password":"Password123"}`, "203.0.113.10:12345")
	if rrOldPass.Code != http.StatusUnauthorized {
		t.Fatalf("expected old password to be rejected after reset, got %d", rrOldPass.Code)
	}
	rrNewPass := execHandler(http.HandlerFunc(svc.HandleLoginPassword), "POST", "/api/auth/login/password",
		`{"email":"creator@qq.com","password":"NewPassword456"}`, "203.0.113.10:12345")
	if rrNewPass.Code != http.StatusOK {
		t.Fatalf("expected new password login 200, got %d body=%s", rrNewPass.Code, rrNewPass.Body.String())
	}
}

func TestEmailCodeIPHourlyLimitAndExpiration(t *testing.T) {
	cfg, mailer, now := setupAuthTestDB(t, "")
	svc := NewService(cfg, WithMailer(mailer), WithClock(func() time.Time { return *now }))

	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveRegisterEmailCodePolicy(context.Background(), db, cfg, true, formatTS(*now)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	for i := 0; i < EmailCodeIPHourlyLimit; i++ {
		email := "u" + string(rune('a'+i%26)) + "_" + time.Unix(int64(i), 0).UTC().Format("05") + "@qq.com"
		rr := execHandler(http.HandlerFunc(svc.HandleSendEmailCode), "POST", "/api/auth/email/send-code",
			`{"email":"`+email+`","purpose":"register"}`, "198.51.100.77:5555")
		if rr.Code != http.StatusOK {
			t.Fatalf("send %d failed (%d): %s", i, rr.Code, rr.Body.String())
		}
	}
	rrCap := execHandler(http.HandlerFunc(svc.HandleSendEmailCode), "POST", "/api/auth/email/send-code",
		`{"email":"overflow@qq.com","purpose":"register"}`, "198.51.100.77:5555")
	if rrCap.Code != http.StatusOK || len(mailer.sent) != EmailCodeIPHourlyLimit {
		t.Fatalf("expected generic acknowledgment and enforced hourly delivery limit, got %d body=%s", rrCap.Code, rrCap.Body.String())
	}

	// 验证超过 10 分钟过期的验证码不可注册。
	rrFresh := execHandler(http.HandlerFunc(svc.HandleSendEmailCode), "POST", "/api/auth/email/send-code",
		`{"email":"expire@qq.com","purpose":"register"}`, "198.51.100.88:5555")
	if rrFresh.Code != http.StatusOK {
		t.Fatalf("expected 200 on second IP, got %d", rrFresh.Code)
	}
	code := mailer.lastCode(t)
	*now = now.Add(EmailCodeTTL + time.Second)
	rrExpired := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"expire@qq.com","code":"`+code+`","password":"Password123"}`, "198.51.100.88:5555")
	if rrExpired.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for expired code, got %d body=%s", rrExpired.Code, rrExpired.Body.String())
	}
}

func TestAdminJinzhuoAuthLockoutIsolationAndSMTPSettings(t *testing.T) {
	hash, err := HashPassword("JinzhuoSuperSecret#2026")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("rejects-when-password-hash-unconfigured", func(t *testing.T) {
		cfgNoHash, _, now := setupAuthTestDB(t, "")
		svc := NewService(cfgNoHash, WithClock(func() time.Time { return *now }))
		rr := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
			`{"username":"jinzhuo","password":"anything"}`, "10.0.0.5:1000")
		if rr.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 when BEIKE_ADMIN_PASSWORD_HASH unset, got %d", rr.Code)
		}
	})

	cfg, mailer, now := setupAuthTestDB(t, hash)
	svc := NewService(cfg, WithMailer(mailer), WithClock(func() time.Time { return *now }))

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
	protectedAdmin := svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminSMTPGet))
	rrNoCookie := execHandler(protectedAdmin, "GET", "/api/admin/system/smtp", "", "192.0.2.99:9000")
	if rrNoCookie.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without admin cookie, got %d", rrNoCookie.Code)
	}
	rrUserCookieOnly := execHandler(protectedAdmin, "GET", "/api/admin/system/smtp", "", "192.0.2.99:9000", &http.Cookie{
		Name:  UserSessionCookieName,
		Value: adminCookie.Value, // 即使用同一个 token 串放在普通用户 cookie 里也无效
	})
	if rrUserCookieOnly.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when only user cookie present, got %d", rrUserCookieOnly.Code)
	}

	// 4. 管理员保存 SMTP 配置（密码 AES-GCM 加密持久化，编辑其他字段保留旧密码）+ 发送测试邮件。
	rrPut := execHandler(svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminSMTPPut)), "PUT", "/api/admin/system/smtp",
		`{"smtpHost":"smtp.163.com","smtpPort":587,"smtpSecure":"starttls","smtpUser":"ops@163.com","smtpPass":"TopSecretSMTP!","smtpFrom":"贝壳AGI <ops@163.com>"}`,
		"192.0.2.99:9000", adminCookie)
	if rrPut.Code != http.StatusOK {
		t.Fatalf("expected 200 on SMTP PUT, got %d body=%s", rrPut.Code, rrPut.Body.String())
	}
	if strings.Contains(rrPut.Body.String(), "TopSecretSMTP!") {
		t.Fatal("SMTP response must never leak plaintext password")
	}

	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var storedEnc string
	if err := db.QueryRow(`SELECT "smtpPassEncrypted" FROM "PricingSetting" WHERE "id" = 1`).Scan(&storedEnc); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(storedEnc, "v2:") || strings.Contains(storedEnc, "TopSecretSMTP!") {
		t.Fatalf("expected encrypted smtpPassEncrypted, got %q", storedEnc)
	}

	// 不传 smtpPass 修改端口，原密码应继续保留有效。
	rrPutKeepPass := execHandler(svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminSMTPPut)), "PUT", "/api/admin/system/smtp",
		`{"smtpHost":"smtp.163.com","smtpPort":465,"smtpSecure":"ssl","smtpUser":"ops@163.com","smtpFrom":"贝壳AGI <ops@163.com>"}`,
		"192.0.2.99:9000", adminCookie)
	if rrPutKeepPass.Code != http.StatusOK {
		t.Fatalf("expected 200 on partial SMTP PUT, got %d body=%s", rrPutKeepPass.Code, rrPutKeepPass.Body.String())
	}
	loaded, err := LoadSMTPConfig(context.Background(), db, cfg)
	if err != nil || loaded.Pass != "TopSecretSMTP!" || loaded.Port != 465 || loaded.Secure != "ssl" {
		t.Fatalf("expected password preserved after partial update, got %+v err=%v", loaded, err)
	}

	rrTestMail := execHandler(svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminSMTPTest)), "POST", "/api/admin/system/smtp/test",
		`{"to":"admin@beike.ai"}`, "192.0.2.99:9000", adminCookie)
	if rrTestMail.Code != http.StatusOK {
		t.Fatalf("expected 200 on SMTP test mail, got %d body=%s", rrTestMail.Code, rrTestMail.Body.String())
	}

	// 5. 管理员在线改密：旧密码登入的另一个会话应失效，新密码生效，且库内加密的 SMTP 密码仍可正常解密。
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
	stillLoaded, err := LoadSMTPConfig(context.Background(), db, cfg)
	if err != nil || stillLoaded.Pass != "TopSecretSMTP!" {
		t.Fatalf("expected SMTP secret to remain decryptable after admin password change, got %+v err=%v", stillLoaded, err)
	}
}

func TestDirectRegisterWithoutSMTPAndAuthPolicyToggle(t *testing.T) {
	adminHash, err := HashPassword("AdminPass#2026")
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, now := setupAuthTestDB(t, adminHash)
	cfg.SMTPHost = ""
	cfg.SMTPUser = ""
	cfg.SMTPPass = ""
	cfg.SMTPFrom = ""
	svc := NewService(cfg, WithClock(func() time.Time { return *now }))

	// 1. 默认免邮箱验证码直接注册，未配置 SMTP 也可读取策略并注册成功。
	rrMe := execHandler(http.HandlerFunc(svc.HandleMe), "GET", "/api/auth/me", "", "198.51.100.10:1234")
	meBody := decodeMap(t, rrMe)
	policyMap, ok := meBody["authPolicy"].(map[string]any)
	if !ok || policyMap["requireEmailCodeOnRegister"] != false || policyMap["smtpConfigured"] != false {
		t.Fatalf("unexpected default authPolicy: %#v", meBody["authPolicy"])
	}

	rrReg := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"direct@qq.com","password":"Password123","nickname":"直注用户"}`, "198.51.100.10:1234")
	if rrReg.Code != http.StatusCreated || findCookie(rrReg, UserSessionCookieName) == nil {
		t.Fatalf("expected 201 + session cookie for direct register, got %d body=%s", rrReg.Code, rrReg.Body.String())
	}
	regBody := decodeMap(t, rrReg)
	regPolicy, ok := regBody["authPolicy"].(map[string]any)
	if !ok || regPolicy["requireEmailCodeOnRegister"] != false {
		t.Fatalf("expected authPolicy in register response, got %#v", regBody["authPolicy"])
	}

	// 2. 未配置 SMTP 时，管理员不能强行开启“注册需邮箱验证码”。
	rrAdmin := execHandler(http.HandlerFunc(svc.HandleAdminLogin), "POST", "/api/admin/auth/login",
		`{"username":"jinzhuo","password":"AdminPass#2026"}`, "198.51.100.10:1234")
	adminCookie := findCookie(rrAdmin, AdminSessionCookieName)
	rrEnableFail := execHandler(svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminAuthPolicyPut)), "PUT", "/api/admin/system/auth-policy",
		`{"requireEmailCodeOnRegister":true}`, "198.51.100.10:1234", adminCookie)
	if rrEnableFail.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when enabling email verification without SMTP, got %d body=%s", rrEnableFail.Code, rrEnableFail.Body.String())
	}

	// 3. 保存 SMTP 后可开启邮箱验证码注册，此时再直接注册必须被拒。
	rrSMTPPut := execHandler(svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminSMTPPut)), "PUT", "/api/admin/system/smtp",
		`{"smtpHost":"smtp.qq.com","smtpPort":465,"smtpSecure":"ssl","smtpUser":"noreply@qq.com","smtpPass":"auth-code","smtpFrom":""}`,
		"198.51.100.10:1234", adminCookie)
	if rrSMTPPut.Code != http.StatusOK {
		t.Fatalf("expected 200 on SMTP put, got %d body=%s", rrSMTPPut.Code, rrSMTPPut.Body.String())
	}
	rrEnableOK := execHandler(svc.RequireAdmin(http.HandlerFunc(svc.HandleAdminAuthPolicyPut)), "PUT", "/api/admin/system/auth-policy",
		`{"requireEmailCodeOnRegister":true}`, "198.51.100.10:1234", adminCookie)
	if rrEnableOK.Code != http.StatusOK {
		t.Fatalf("expected 200 enabling email verification with SMTP, got %d body=%s", rrEnableOK.Code, rrEnableOK.Body.String())
	}
	rrRegBlocked := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"needcode@qq.com","password":"Password123"}`, "198.51.100.10:1234")
	if rrRegBlocked.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when email verification is required and code omitted, got %d", rrRegBlocked.Code)
	}
	blockedBody := decodeMap(t, rrRegBlocked)
	blockedPolicy, ok := blockedBody["authPolicy"].(map[string]any)
	if blockedBody["code"] != "EMAIL_CODE_REQUIRED" || !ok || blockedPolicy["requireEmailCodeOnRegister"] != true {
		t.Fatalf("expected EMAIL_CODE_REQUIRED + authPolicy in error body, got %#v", blockedBody)
	}
}

func TestDirectRegisterIdempotentRecoveryAndConflictLock(t *testing.T) {
	adminHash, err := HashPassword("AdminPass#2026")
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, now := setupAuthTestDB(t, adminHash)
	cfg.SMTPHost = ""
	svc := NewService(cfg, WithClock(func() time.Time { return *now }))

	// 1. 首次免验证码注册成功。
	rrFirst := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"retry@qq.com","password":"Password123","nickname":"江江"}`, "198.51.100.20:1234")
	if rrFirst.Code != http.StatusCreated || findCookie(rrFirst, UserSessionCookieName) == nil {
		t.Fatalf("expected 201 + cookie on first register, got %d body=%s", rrFirst.Code, rrFirst.Body.String())
	}

	// 2. 模拟首次回包在网络层断流后，客户端用相同邮箱与密码重试注册，应幂等恢复登录会话。
	rrRetrySamePass := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"retry@qq.com","password":"Password123","nickname":"江江"}`, "198.51.100.20:1234")
	if rrRetrySamePass.Code != http.StatusCreated {
		t.Fatalf("expected 201 on idempotent register retry, got %d body=%s", rrRetrySamePass.Code, rrRetrySamePass.Body.String())
	}
	retryCookie := findCookie(rrRetrySamePass, UserSessionCookieName)
	if retryCookie == nil || retryCookie.Value == "" {
		t.Fatalf("expected session cookie on idempotent register retry")
	}
	retryBody := decodeMap(t, rrRetrySamePass)
	if quota, ok := retryBody["quota"].(map[string]any); !ok || quota["hasActiveKey"] != false {
		t.Fatalf("expected quota summary on idempotent register retry, got %#v", retryBody["quota"])
	}

	// 3. 若密码不一致，应返回 409 + EMAIL_ALREADY_REGISTERED，并在连续错误 5 次后触发 429 首轮冷却锁定。
	for attempt := range 4 {
		rrWrong := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
			`{"email":"retry@qq.com","password":"WrongPassword"}`, "198.51.100.20:1234")
		wrongBody := decodeMap(t, rrWrong)
		if rrWrong.Code != http.StatusConflict || wrongBody["code"] != "EMAIL_ALREADY_REGISTERED" {
			t.Fatalf("attempt %d: expected 409 EMAIL_ALREADY_REGISTERED, got %d body=%s", attempt+1, rrWrong.Code, rrWrong.Body.String())
		}
	}
	rrFifthWrong := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"retry@qq.com","password":"WrongPassword"}`, "198.51.100.20:1234")
	if rrFifthWrong.Code != http.StatusTooManyRequests || rrFifthWrong.Header().Get("Retry-After") != "60" {
		t.Fatalf("expected 429 + Retry-After=60 after 5 failed password checks on register, got %d body=%s", rrFifthWrong.Code, rrFifthWrong.Body.String())
	}

	// 4. 超过 5 分钟幂等恢复窗口的已注册老账号直接返回 409，不累计密码错误次数也不触发 429。
	rrOldReg := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"old@qq.com","password":"Password123"}`, "198.51.100.20:1234")
	if rrOldReg.Code != http.StatusCreated {
		t.Fatalf("seed old@qq.com: %d", rrOldReg.Code)
	}
	*now = now.Add(6 * time.Minute)
	for range 6 {
		rrStaleConflict := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
			`{"email":"old@qq.com","password":"WrongPassword"}`, "198.51.100.20:1234")
		if rrStaleConflict.Code != http.StatusConflict {
			t.Fatalf("expected stale account register to always return 409 without 429, got %d body=%s", rrStaleConflict.Code, rrStaleConflict.Body.String())
		}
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
	cfg, _, now := setupAuthTestDB(t, "")
	cfg.SMTPHost = ""
	svc := NewService(cfg, WithClock(func() time.Time { return *now }))

	rrReg := execHandler(http.HandlerFunc(svc.HandleRegister), "POST", "/api/auth/register",
		`{"email":"ops@qq.com","password":"OldPassword1"}`, "198.51.100.30:1234")
	if rrReg.Code != http.StatusCreated {
		t.Fatalf("register failed: %d %s", rrReg.Code, rrReg.Body.String())
	}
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
