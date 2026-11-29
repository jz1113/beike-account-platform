// Package httpx holds HTTP helpers shared by domain handlers.
package httpx

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/mediasign"
)

type workspaceIDKey struct{}

const (
	publicSessionCookie = "beike_public_session"
	publicSessionScope  = "beike-public-web-session"
	publicSessionAge    = 60 * 60 * 24 * 30
	localWorkspace      = "local"
	minWorkspaceSecret  = 32
)

func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("http.encode_failed", "request_id", w.Header().Get("x-request-id"), "error_type", "response_encoding")
	}
}

func WithWorkspace(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, workspaceIDKey{}, id)
}

func WorkspaceFrom(r *http.Request) string {
	return WorkspaceIn(r.Context())
}

// ScopedWorkspace returns only a workspace established by the request adapter.
func ScopedWorkspace(ctx context.Context) string {
	value, _ := ctx.Value(workspaceIDKey{}).(string)
	return value
}

func WorkspaceIn(ctx context.Context) string {
	if value := ScopedWorkspace(ctx); value != "" {
		return value
	}
	return localWorkspace
}

func QueryInt(r *http.Request, name string, fallback int) int {
	parsed, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return fallback
	}
	return parsed
}

func Authorized(r *http.Request, cfg config.Config) bool {
	if cfg.AccessToken == "" {
		return false
	}
	token := RequestToken(r)
	if same(token, cfg.AccessToken) || (cfg.AdminToken != "" && same(token, cfg.AdminToken)) {
		return true
	}
	return (cfg.Production() && cfg.PublicWeb && validPublicSession(r, cfg)) ||
		(!cfg.Production() && same(token, "azhuo-local-dev"))
}

func validPublicSession(r *http.Request, cfg config.Config) bool {
	expiry, signature, ok := strings.Cut(cookieValue(r, publicSessionCookie), ".")
	if !ok {
		return false
	}
	exp, err := strconv.ParseInt(expiry, 10, 64)
	return err == nil && mediasign.Verify(publicSessionScope, exp, signature, cfg.AccessToken)
}

func IssuePublicSession(w http.ResponseWriter, r *http.Request, cfg config.Config) {
	if cfg.AccessToken == "" || validPublicSession(r, cfg) {
		return
	}
	signature := mediasign.Create(publicSessionScope, cfg.AccessToken, publicSessionAge)
	http.SetCookie(w, &http.Cookie{
		Name:     publicSessionCookie,
		Value:    strconv.FormatInt(signature.Exp, 10) + "." + signature.Sig,
		Path:     "/",
		MaxAge:   publicSessionAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}

func RequestToken(r *http.Request) string {
	return HeaderToken(r.Header)
}

func HeaderToken(header http.Header) string {
	if token := strings.TrimSpace(header.Get("x-app-token")); token != "" {
		return token
	}
	if token := strings.TrimSpace(header.Get("x-access-token")); token != "" {
		return token
	}
	if auth := header.Get("Authorization"); len(auth) > 7 && strings.EqualFold(auth[:7], "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	for _, part := range strings.Split(header.Get("Cookie"), ";") {
		part = strings.TrimSpace(part)
		name, value, ok := strings.Cut(part, "=")
		if ok && name == "app_token" {
			decoded, err := url.QueryUnescape(value)
			if err != nil {
				return ""
			}
			return decoded
		}
	}
	return ""
}

func TokenMatches(got, want string) bool {
	if want == "" {
		return false
	}
	return same(got, want)
}

func same(left, right string) bool {
	a := sha256.Sum256([]byte(left))
	b := sha256.Sum256([]byte(right))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// MediaSigningSecret 返回媒体代理签名密钥（优先使用 AccessToken，未配置时回退 RelaySecretKey 派生密钥）。
func MediaSigningSecret(cfg config.Config) string {
	if strings.TrimSpace(cfg.AccessToken) != "" {
		return cfg.AccessToken
	}
	if strings.TrimSpace(cfg.RelaySecretKey) != "" {
		sum := sha256.Sum256([]byte("beike-media:" + cfg.RelaySecretKey))
		return hex.EncodeToString(sum[:])
	}
	return ""
}

func MediaSession(r *http.Request, cfg config.Config) *mediasign.Signature {
	secret := MediaSigningSecret(cfg)
	if secret == "" {
		return nil
	}
	authorized := Authorized(r, cfg)
	if !authorized && cfg.Enterprise != nil {
		ent, err := cfg.Enterprise.AuthenticateRequest(r.Context(), r)
		authorized = err == nil && ent != nil && ent.YuntuEnabled
	}
	if !authorized {
		return nil
	}
	signature := mediasign.Create("proxy-media-session", secret, 3600)
	return &signature
}

func ResolveWorkspace(r *http.Request, cfg config.Config) (string, bool) {
	if !cfg.Production() {
		return localWorkspace, true
	}
	secret := strings.TrimSpace(r.Header.Get("x-workspace-token"))
	if secret == "" {
		secret = cookieValue(r, "beike_workspace")
	}
	if len(secret) < minWorkspaceSecret {
		return "", false
	}
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:]), true
}

func cookieValue(r *http.Request, name string) string {
	cookie, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cookie.Value)
}

func RequestID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "request"
	}
	return hex.EncodeToString(buf[:])
}

type userIDContextKey struct{}

// WithUserID 将已认证的用户 ID 写入请求上下文。
func WithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, userIDContextKey{}, userID)
}

// UserIDFrom 从请求上下文读取当前用户 ID。
func UserIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(userIDContextKey{}).(string)
	return v
}
