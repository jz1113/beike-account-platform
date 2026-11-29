package auth

import (
	"beike.local/cloud/src/backend/internal/auth/application"
	"beike.local/cloud/src/backend/internal/auth/domain"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

const (
	// MicrosPerPoint 定义 1 积分对应的微积分精度（1 积分 = 1,000,000 微积分）。
	MicrosPerPoint = 1_000_000
	maxAuthBody    = 64 * 1024
)

// UserSummary 描述对外返回的脱敏用户信息（兼容 C 端公众账号、合作供应商、内部运营与管理员）。
type UserSummary struct {
	ID                 string   `json:"id"`
	Email              string   `json:"email"`
	Nickname           string   `json:"nickname"`
	Status             string   `json:"status"`
	WorkspaceID        string   `json:"workspaceId"`
	ActiveKeyID        string   `json:"activeKeyId"`
	LastActiveAt       string   `json:"lastActiveAt"`
	CreatedAt          string   `json:"createdAt"`
	Avatar             string   `json:"avatar,omitempty"`
	Signature          string   `json:"signature,omitempty"`
	Phone              string   `json:"phone,omitempty"`
	Department         string   `json:"department,omitempty"`
	Title              string   `json:"title,omitempty"`
	MustChangePwd      bool     `json:"mustChangePwd,omitempty"`
	AccountType        string   `json:"accountType,omitempty"`
	AIGCUserID         int64    `json:"aigcUserId,omitempty"`
	Username           string   `json:"username,omitempty"`
	Role               string   `json:"role,omitempty"`
	BizLine            string   `json:"bizLine,omitempty"`
	DeptCode           string   `json:"deptCode,omitempty"`
	DeptAllProjects    bool     `json:"deptAllProjects,omitempty"`
	OrgID              int64    `json:"orgId,omitempty"`
	OrgName            string   `json:"orgName,omitempty"`
	GroupName          string   `json:"groupName,omitempty"`
	IsSupplier         bool     `json:"isSupplier,omitempty"`
	AllowedProjects    []string `json:"allowedProjects,omitempty"`
	EnterpriseMode     bool     `json:"enterpriseMode,omitempty"`
	YuntuEnabled       bool     `json:"yuntuEnabled"`
	CanAccessManage    bool     `json:"canAccessManage"`
	ManageEntryPath    string   `json:"manageEntryPath,omitempty"`
	CanUseCustomApiKey bool     `json:"canUseCustomApiKey"`
}

// KeyQuotaSummary 描述当前用户绑定专属 Key 的积分余额摘要。
type KeyQuotaSummary struct {
	HasActiveKey    bool    `json:"hasActiveKey"`
	KeyID           string  `json:"keyId,omitempty"`
	KeyPrefix       string  `json:"keyPrefix,omitempty"`
	Status          string  `json:"status,omitempty"`
	MicrosTotal     int64   `json:"microsTotal"`
	MicrosUsed      int64   `json:"microsUsed"`
	MicrosReserved  int64   `json:"microsReserved"`
	MicrosAvailable int64   `json:"microsAvailable"`
	PointsTotal     float64 `json:"pointsTotal"`
	PointsUsed      float64 `json:"pointsUsed"`
	PointsReserved  float64 `json:"pointsReserved"`
	PointsAvailable float64 `json:"pointsAvailable"`
	ExpiresAt       string  `json:"expiresAt,omitempty"`
}

// UserIdentity 表示请求上下文中已验证的登录用户。
type UserIdentity struct {
	UserID      string
	Email       string
	WorkspaceID string
	ActiveKeyID string
}

func LoginPassword(cfg config.Config) http.Handler {
	svc := NewService(cfg)
	if cfg.Enterprise != nil {
		return http.HandlerFunc(svc.handleEnterpriseLoginPassword)
	}
	return http.HandlerFunc(svc.HandleLoginPassword)
}
func Logout(cfg config.Config) http.Handler {
	svc := NewService(cfg)
	if cfg.Enterprise != nil {
		return http.HandlerFunc(svc.handleEnterpriseLogout)
	}
	return http.HandlerFunc(svc.HandleLogout)
}
func Me(cfg config.Config) http.Handler {
	svc := NewService(cfg)
	if cfg.Enterprise != nil {
		return http.HandlerFunc(svc.handleEnterpriseMe)
	}
	return http.HandlerFunc(svc.HandleMe)
}

// AuthenticateUserRequest 校验请求携带的普通用户会话 Cookie。
func AuthenticateUserRequest(cfg config.Config, r *http.Request) (UserIdentity, bool) {
	return NewService(cfg).AuthenticateUserRequest(r)
}

func formatTS(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func decodeJSONBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	limited := io.LimitReader(r.Body, maxAuthBody)
	decoder := json.NewDecoder(limited)
	if err := decoder.Decode(dst); err != nil {
		return errors.New("请求体 JSON 格式错误")
	}
	return nil
}

func firstForwardedProto(raw string) string {
	if raw == "" {
		return ""
	}
	first, _, _ := strings.Cut(raw, ",")
	return strings.TrimSpace(first)
}

func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(firstForwardedProto(r.Header.Get("X-Forwarded-Proto")), "https")
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
	})
}

func readCookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(c.Value)
}

type passwordLoginBody struct {
	Account  string `json:"account"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (b passwordLoginBody) account() string {
	for _, value := range []string{b.Account, b.Username, b.Email} {
		if account := strings.TrimSpace(value); account != "" {
			return account
		}
	}
	return ""
}

func (s *Service) HandleLoginPassword(w http.ResponseWriter, r *http.Request) {
	var body passwordLoginBody
	if err := decodeJSONBody(r, &body); err != nil {
		writeAccountError(w, err)
		return
	}
	result, err := s.accounts.LoginPassword(r.Context(), application.LoginCommand{Email: body.account(), Password: body.Password, Client: accountClient(r)})
	if err != nil {
		writeAccountError(w, err)
		return
	}
	s.writeStandaloneLogin(w, r, result)
}

func (s *Service) HandleLogout(w http.ResponseWriter, r *http.Request) {
	s.accounts.Logout(r.Context(), readCookie(r, UserSessionCookieName))
	setSessionCookie(w, r, UserSessionCookieName, "", -1)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Service) HandleMe(w http.ResponseWriter, r *http.Request) {
	result, err := s.accounts.Current(r.Context(), readCookie(r, UserSessionCookieName))
	if err != nil {
		writeAccountError(w, err)
		return
	}
	body := map[string]any{
		"success":        true,
		"authenticated":  result.Authenticated,
		"enterpriseMode": s.cfg.Enterprise != nil,
		"user":           nil,
	}
	if result.Authenticated {
		body["user"] = s.standaloneUserSummary(r.Context(), result.User)
		body["quota"] = accountQuotaResponse(result.Quota)
	}
	httpx.WriteJSON(w, http.StatusOK, body)
}

func (s *Service) AuthenticateUserRequest(r *http.Request) (UserIdentity, bool) {
	identity, ok := s.accounts.Authenticate(r.Context(), readCookie(r, UserSessionCookieName))
	return UserIdentity{UserID: identity.UserID, Email: identity.Email, WorkspaceID: identity.WorkspaceID, ActiveKeyID: identity.ActiveKeyID}, ok
}

func accountClient(r *http.Request) application.ClientInfo {
	return application.ClientInfo{IP: ClientIP(r), UserAgent: r.UserAgent()}
}

func writeAccountError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	body := map[string]any{"success": false, "error": err.Error()}
	var app *apperrors.Error
	var invalidPass *application.InvalidPasswordError
	if errors.As(err, &app) {
		status = http.StatusInternalServerError
		statuses := map[apperrors.Code]int{apperrors.InvalidInput: 400, apperrors.Unauthorized: 401, apperrors.Forbidden: 403, apperrors.NotFound: 404, apperrors.Conflict: 409, apperrors.RateLimited: 429}
		if app.RetryAfterSec > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(app.RetryAfterSec))
			body["retryAfterSec"] = app.RetryAfterSec
		}
		if value, ok := statuses[app.Code]; ok {
			status = value
		}
	}
	if errors.As(err, &invalidPass) && invalidPass.RemainingAttempts > 0 {
		body["remainingAttempts"] = invalidPass.RemainingAttempts
	}
	httpx.WriteJSON(w, status, body)
}

func (s *Service) writeStandaloneLogin(w http.ResponseWriter, r *http.Request, result application.AccountResult) {
	setSessionCookie(w, r, UserSessionCookieName, result.Token, int(UserSessionTTL.Seconds()))
	body := map[string]any{
		"success":        true,
		"authenticated":  true,
		"enterpriseMode": s.cfg.Enterprise != nil,
		"user":           s.standaloneUserSummary(r.Context(), result.User),
		"quota":          accountQuotaResponse(result.Quota),
	}
	httpx.WriteJSON(w, http.StatusOK, body)
}

func accountUserResponse(user domain.Profile) UserSummary {
	return UserSummary{
		ID:              user.ID,
		Email:           user.Email,
		Nickname:        user.Nickname,
		Status:          user.Status,
		WorkspaceID:     user.WorkspaceID,
		ActiveKeyID:     user.ActiveKeyID,
		LastActiveAt:    user.LastActiveAt,
		CreatedAt:       user.CreatedAt,
		AccountType:     "c_user",
		Role:            "c_user",
		YuntuEnabled:    true,
		CanAccessManage: false,
	}
}

func accountQuotaResponse(quota domain.KeyQuota) KeyQuotaSummary {
	return KeyQuotaSummary{HasActiveKey: quota.HasActiveKey, KeyID: quota.KeyID, KeyPrefix: quota.KeyPrefix, Status: quota.Status, ExpiresAt: quota.ExpiresAt,
		MicrosTotal: quota.MicrosTotal, MicrosUsed: quota.MicrosUsed, MicrosReserved: quota.MicrosReserved, MicrosAvailable: quota.Available(),
		PointsTotal: float64(quota.MicrosTotal) / MicrosPerPoint, PointsUsed: float64(quota.MicrosUsed) / MicrosPerPoint, PointsReserved: float64(quota.MicrosReserved) / MicrosPerPoint, PointsAvailable: float64(quota.Available()) / MicrosPerPoint}
}
