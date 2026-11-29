package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"beike.local/cloud/src/backend/internal/auth/application"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

// AdminIdentity 描述已认证的管理员身份。
type AdminIdentity struct {
	Username  string `json:"username"`
	ExpiresAt string `json:"expiresAt"`
}

func AdminLogin(cfg config.Config) http.Handler {
	return http.HandlerFunc(NewService(cfg).HandleAdminLogin)
}
func AdminLogout(cfg config.Config) http.Handler {
	return http.HandlerFunc(NewService(cfg).HandleAdminLogout)
}
func AdminMe(cfg config.Config) http.Handler {
	return http.HandlerFunc(NewService(cfg).HandleAdminMe)
}
func AdminSMTPGet(cfg config.Config) http.Handler {
	return http.HandlerFunc(NewService(cfg).HandleAdminSMTPGet)
}
func AdminSMTPPut(cfg config.Config) http.Handler {
	return http.HandlerFunc(NewService(cfg).HandleAdminSMTPPut)
}
func AdminSMTPTest(cfg config.Config) http.Handler {
	return http.HandlerFunc(NewService(cfg).HandleAdminSMTPTest)
}
func AdminPasswordUpdate(cfg config.Config) http.Handler {
	return http.HandlerFunc(NewService(cfg).HandleAdminPasswordUpdate)
}
func AdminAuthPolicyGet(cfg config.Config) http.Handler {
	return http.HandlerFunc(NewService(cfg).HandleAdminAuthPolicyGet)
}
func AdminAuthPolicyPut(cfg config.Config) http.Handler {
	return http.HandlerFunc(NewService(cfg).HandleAdminAuthPolicyPut)
}

// RequireAdmin 强制要求有效管理员会话 Cookie（与普通用户会话严格隔离）。
func RequireAdmin(cfg config.Config, next http.Handler) http.Handler {
	svc := NewService(cfg)
	return svc.RequireAdmin(next)
}

// RequireAdmin 中间件校验管理员会话 Cookie。
func (s *Service) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := s.AuthenticateAdminRequest(r)
		if !ok {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
				"success": false,
				"error":   "管理员未登录或会话已过期",
			})
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), adminActorKey{}, identity.Username)))
	})
}

type adminActorKey struct{}

// AdminActor returns the username verified by the admin session middleware.
func AdminActor(ctx context.Context) string {
	username, _ := ctx.Value(adminActorKey{}).(string)
	return username
}

// AuthenticateAdminRequest reads the admin cookie and delegates session lookup.
func (s *Service) AuthenticateAdminRequest(r *http.Request) (AdminIdentity, bool) {
	if s.cfg.Enterprise != nil {
		ent, err := s.cfg.Enterprise.AuthenticateRequest(r.Context(), r)
		if err == nil && ent != nil && strings.EqualFold(ent.Role, "admin") {
			return AdminIdentity{Username: ent.Username}, true
		}
		return AdminIdentity{}, false
	}
	session, ok := s.admin.Authenticate(r.Context(), readCookie(r, AdminSessionCookieName))
	return AdminIdentity{Username: session.Username, ExpiresAt: session.ExpiresAt}, ok
}

func (s *Service) HandleAdminLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readAdminBody(w, r, &body) {
		return
	}
	result, err := s.admin.Login(r.Context(), application.AdminLoginCommand{
		Username: body.Username, Password: body.Password, IP: ClientIP(r),
	})
	if err != nil {
		writeAdminError(w, err)
		return
	}
	setSessionCookie(w, r, AdminSessionCookieName, result.Token, int(AdminSessionTTL.Seconds()))
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true, "authenticated": true,
		"admin": AdminIdentity{Username: result.Session.Username, ExpiresAt: result.Session.ExpiresAt},
	})
}

func (s *Service) HandleAdminLogout(w http.ResponseWriter, r *http.Request) {
	s.admin.Logout(r.Context(), readCookie(r, AdminSessionCookieName))
	setSessionCookie(w, r, AdminSessionCookieName, "", -1)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Service) HandleAdminMe(w http.ResponseWriter, r *http.Request) {
	configured := s.admin.Configured(r.Context())
	identity, ok := s.AuthenticateAdminRequest(r)
	var admin *AdminIdentity
	if ok {
		admin = &identity
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true, "authenticated": ok, "admin": admin, "passwordConfigured": configured,
	})
}

func (s *Service) HandleAdminPasswordUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !readAdminBody(w, r, &body) {
		return
	}
	err := s.admin.ChangePassword(r.Context(), application.AdminPasswordCommand{
		CurrentPassword: body.CurrentPassword, NewPassword: body.NewPassword,
		SessionToken: readCookie(r, AdminSessionCookieName),
	})
	writeAdminResult(w, err, "message", "管理员密码已更新，其余旧登录会话已自动下线")
}

func (s *Service) HandleAdminAuthPolicyGet(w http.ResponseWriter, r *http.Request) {
	policy, err := s.readAdminPolicy(r.Context())
	writeAdminResult(w, err, "authPolicy", policy)
}

func (s *Service) HandleAdminAuthPolicyPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RequireEmailCodeOnRegister *bool `json:"requireEmailCodeOnRegister"`
		AllowPublicRegister        *bool `json:"allowPublicRegister"`
		RequireMembershipForByok   *bool `json:"requireMembershipForByok"`
	}
	if !readAdminBody(w, r, &body) {
		return
	}
	policy, err := s.changeAdminPolicy(r.Context(), body.RequireEmailCodeOnRegister, body.AllowPublicRegister, body.RequireMembershipForByok)
	writeAdminResult(w, err, "authPolicy", policy)
}

func (s *Service) HandleAdminSMTPGet(w http.ResponseWriter, r *http.Request) {
	smtp, err := s.readAdminSMTP(r.Context())
	writeAdminResult(w, err, "smtp", smtp)
}

func (s *Service) HandleAdminSMTPPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SMTPHost      string `json:"smtpHost"`
		SMTPPort      int    `json:"smtpPort"`
		SMTPSecure    string `json:"smtpSecure"`
		SMTPUser      string `json:"smtpUser"`
		SMTPPass      string `json:"smtpPass"`
		SMTPFrom      string `json:"smtpFrom"`
		ClearPassword bool   `json:"clearPassword"`
	}
	if !readAdminBody(w, r, &body) {
		return
	}
	smtp, err := s.changeAdminSMTP(r.Context(), smtpChange{
		Host: body.SMTPHost, Port: body.SMTPPort, Secure: body.SMTPSecure,
		User: body.SMTPUser, Password: body.SMTPPass, From: body.SMTPFrom, ClearPassword: body.ClearPassword,
	})
	writeAdminResult(w, err, "smtp", smtp)
}

func (s *Service) HandleAdminSMTPTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To string `json:"to"`
	}
	if !readAdminBody(w, r, &body) {
		return
	}
	recipient, err := s.sendAdminSMTPTest(r.Context(), body.To)
	writeAdminResult(w, err, "message", "测试邮件已成功投递至 "+recipient)
}

func readAdminBody(w http.ResponseWriter, r *http.Request, body any) bool {
	if err := decodeJSONBody(r, body); err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return false
	}
	return true
}

func writeAdminResult(w http.ResponseWriter, err error, key string, value any) {
	if err != nil {
		writeAdminError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, key: value})
}

func writeAdminError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	body := map[string]any{"success": false, "error": err.Error()}
	var app *apperrors.Error
	if errors.As(err, &app) {
		switch app.Code {
		case apperrors.InvalidInput:
			status = http.StatusBadRequest
		case apperrors.Unauthorized:
			status = http.StatusUnauthorized
		case apperrors.RateLimited:
			status = http.StatusTooManyRequests
		case apperrors.Unavailable:
			status = http.StatusServiceUnavailable
		case apperrors.Upstream:
			status = http.StatusBadGateway
		}
		if app.RetryAfterSec > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(app.RetryAfterSec))
			body["retryAfterSec"] = app.RetryAfterSec
		}
	}
	var failed *application.AdminInvalidCredentials
	if errors.As(err, &failed) {
		body["remainingAttempts"] = failed.RemainingAttempts
	}
	httpx.WriteJSON(w, status, body)
}
