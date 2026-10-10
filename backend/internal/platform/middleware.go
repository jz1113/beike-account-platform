package platform

import (
	"net/http"
)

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
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, e := r.Cookie(SessionCookieName())
		if e != nil {
			Respond(w, 401, map[string]string{"error": "请先登录"})
			return
		}
		var u User
		e = DB.QueryRow(r.Context(), `SELECT u.id,u.org_id,u.group_id,u.username,u.nickname,u.real_name,u.alipay,u.role,u.can_import,u.active,u.must_change_password,o.name,o.kind,s.csrf FROM sessions s JOIN users u ON u.id=s.user_id JOIN organizations o ON o.id=u.org_id WHERE token_hash=$1 AND s.expires_at>now() AND u.active AND o.active`, Hash(cookie.Value)).Scan(&u.ID, &u.OrgID, &u.GroupID, &u.Username, &u.Nickname, &u.RealName, &u.Alipay, &u.Role, &u.CanImport, &u.Active, &u.MustChangePassword, &u.OrgName, &u.OrgKind, &u.CSRF)
		if e != nil {
			Respond(w, 401, map[string]string{"error": "登录已失效，请重新登录"})
			return
		}
		if u.MustChangePassword && !AllowedDuringPasswordChange(r.Method, r.URL.Path) {
			Respond(w, 403, map[string]string{"error": "请先修改初始密码"})
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-CSRF-Token") != u.CSRF {
			Fail(w, ErrForbidden)
			return
		}
		if e = h(w, r, u); e != nil {
			Fail(w, e)
		}
	}
}
