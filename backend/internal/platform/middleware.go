package platform

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	sessionTTL         = 12 * time.Hour
	sessionRenewWithin = 6 * time.Hour
)

// SessionNeedsRenewal 表示会话仍有效，但剩余时间已经不足一半。
func SessionNeedsRenewal(expiresAt, now time.Time) bool {
	return expiresAt.After(now) && expiresAt.Sub(now) < sessionRenewWithin
}

// AllowedDuringPasswordChange 是必须修改密码时仍然允许的接口。
func AllowedDuringPasswordChange(method, path string) bool {
	switch {
	case method == http.MethodGet && path == "/api/me":
		return true
	case method == http.MethodPut && path == "/api/password":
		return true
	case method == http.MethodPost && path == "/api/logout":
		return true
	default:
		return false
	}
}

// Handler 是需要登录用户的接口处理函数。
type Handler func(http.ResponseWriter, *http.Request, User) error

// Secured 校验会话与 CSRF，再调用 h。权限判断仍由各接口在后端完成。
func Secured(h Handler) http.HandlerFunc {
	return secured(h, true)
}

// SecuredReadOnly 校验权限但跳过会话续期，供完全只读的接口使用。
func SecuredReadOnly(h Handler) http.HandlerFunc {
	return secured(h, false)
}

func secured(h Handler, renewSession bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, e := r.Cookie(SessionCookieName())
		if e != nil {
			Respond(w, 401, map[string]string{"error": "请先登录"})
			return
		}
		var u User
		var expiresAt time.Time
		e = DB.QueryRow(r.Context(), `SELECT u.id,u.org_id,u.group_id,u.username,u.nickname,u.real_name,u.alipay,u.role,u.can_import,u.active,u.must_change_password,o.name,o.kind,s.csrf,s.expires_at FROM sessions s JOIN users u ON u.id=s.user_id JOIN organizations o ON o.id=u.org_id WHERE token_hash=$1 AND s.expires_at>now() AND u.active AND o.active AND (u.activation_expires_at IS NULL OR u.activation_expires_at>now())`, Hash(cookie.Value)).Scan(&u.ID, &u.OrgID, &u.GroupID, &u.Username, &u.Nickname, &u.RealName, &u.Alipay, &u.Role, &u.CanImport, &u.Active, &u.MustChangePassword, &u.OrgName, &u.OrgKind, &u.CSRF, &expiresAt)
		if e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				Respond(w, 401, map[string]string{"error": "登录已失效，请重新登录"})
				return
			}
			Respond(w, http.StatusServiceUnavailable, map[string]string{"error": "服务繁忙，请稍后重试"})
			return
		}
		if renewSession && SessionNeedsRenewal(expiresAt, time.Now()) {
			if _, renewErr := DB.Exec(r.Context(), `UPDATE sessions SET expires_at=now()+interval '12 hours' WHERE token_hash=$1 AND expires_at>now()`, Hash(cookie.Value)); renewErr == nil {
				http.SetCookie(w, &http.Cookie{Name: SessionCookieName(), Value: cookie.Value, Path: "/", HttpOnly: true, Secure: SecureCookie(), SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
			}
		}
		if u.MustChangePassword && !AllowedDuringPasswordChange(r.Method, r.URL.Path) {
			Respond(w, 403, map[string]string{"error": "请先修改初始密码"})
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-CSRF-Token") != u.CSRF {
			Respond(w, http.StatusForbidden, map[string]string{"error": "页面已过期，请重试", "code": "csrf_stale"})
			return
		}
		if e = h(w, r, u); e != nil {
			Fail(w, e)
		}
	}
}
