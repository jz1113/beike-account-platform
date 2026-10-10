package auth

import (
	"beike/internal/platform"
	"golang.org/x/crypto/bcrypt"
	"net"
	"net/http"
	"strings"
)

const initialPassword = "123456"

func clientIP(r *http.Request) string {
	ip := strings.TrimSpace(r.Header.Get("X-Real-IP"))
	if comma := strings.IndexByte(ip, ','); comma >= 0 {
		ip = strings.TrimSpace(ip[:comma])
	}
	if ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func Login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if e := platform.Decode(r, &in); e != nil {
		platform.Fail(w, e)
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	ip := clientIP(r)
	userKey := "user:" + strings.ToLower(in.Username) + "|" + ip
	ipKey := "ip:" + ip
	var userFailures, ipFailures int
	platform.DB.QueryRow(r.Context(), `SELECT failures FROM login_attempts WHERE key=$1 AND window_at>now()-interval '15 minutes'`, userKey).Scan(&userFailures)
	platform.DB.QueryRow(r.Context(), `SELECT failures FROM login_attempts WHERE key=$1 AND window_at>now()-interval '15 minutes'`, ipKey).Scan(&ipFailures)
	if userFailures >= 10 || ipFailures >= 30 {
		platform.Respond(w, 429, map[string]string{"error": "登录失败次数过多，请 15 分钟后重试"})
		return
	}
	var id int64
	var pw string
	e := platform.DB.QueryRow(r.Context(), `SELECT u.id,u.password_hash FROM users u JOIN organizations o ON o.id=u.org_id WHERE username=$1 AND u.active AND o.active`, in.Username).Scan(&id, &pw)
	if e != nil || bcrypt.CompareHashAndPassword([]byte(pw), []byte(in.Password)) != nil {
		for _, key := range []string{userKey, ipKey} {
			platform.DB.Exec(r.Context(), `INSERT INTO login_attempts(key,failures) VALUES($1,1) ON CONFLICT(key) DO UPDATE SET failures=CASE WHEN login_attempts.window_at<now()-interval '15 minutes' THEN 1 ELSE login_attempts.failures+1 END,window_at=CASE WHEN login_attempts.window_at<now()-interval '15 minutes' THEN now() ELSE login_attempts.window_at END`, key)
		}
		platform.Respond(w, 401, map[string]string{"error": "账号或密码错误，或账号已停用"})
		return
	}
	if in.Password == initialPassword {
		if _, e = platform.DB.Exec(r.Context(), `UPDATE users SET must_change_password=true WHERE id=$1`, id); e != nil {
			platform.Fail(w, e)
			return
		}
	}
	t, csrf := platform.Token(), platform.Token()
	if _, e = platform.DB.Exec(r.Context(), `INSERT INTO sessions(token_hash,user_id,csrf,expires_at) VALUES($1,$2,$3,now()+interval '12 hours')`, platform.Hash(t), id, csrf); e != nil {
		platform.Fail(w, e)
		return
	}
	platform.DB.Exec(r.Context(), `UPDATE login_attempts SET failures=0 WHERE key=$1`, userKey)
	http.SetCookie(w, &http.Cookie{Name: platform.SessionCookieName(), Value: t, Path: "/", HttpOnly: true, Secure: platform.SecureCookie(), SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	platform.Respond(w, 200, map[string]string{"csrf": csrf})
}
func Logout(w http.ResponseWriter, r *http.Request, u platform.User) error {
	c, _ := r.Cookie(platform.SessionCookieName())
	_, e := platform.DB.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, platform.Hash(c.Value))
	if e != nil {
		return e
	}
	http.SetCookie(w, &http.Cookie{Name: platform.SessionCookieName(), Path: "/", MaxAge: -1, HttpOnly: true, Secure: platform.SecureCookie(), SameSite: http.SameSiteStrictMode})
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}
func Password(w http.ResponseWriter, r *http.Request, u platform.User) error {
	var in struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	if len(in.Password) < 6 || len(in.Password) > 72 {
		return platform.Invalid("新密码须为 6–72 字节")
	}
	if in.Password == initialPassword {
		return platform.Invalid("新密码不能使用初始密码")
	}
	if in.Password == in.Current {
		return platform.Invalid("新密码不能与原密码相同")
	}
	var old string
	if e := platform.DB.QueryRow(r.Context(), `SELECT password_hash FROM users WHERE id=$1`, u.ID).Scan(&old); e != nil {
		return e
	}
	if bcrypt.CompareHashAndPassword([]byte(old), []byte(in.Current)) != nil {
		return platform.Invalid("原密码不正确")
	}
	h, e := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if e != nil {
		return e
	}
	tx, e := platform.DB.Begin(r.Context())
	if e != nil {
		return e
	}
	defer tx.Rollback(r.Context())
	if _, e = tx.Exec(r.Context(), `UPDATE users SET password_hash=$1,must_change_password=false WHERE id=$2`, string(h), u.ID); e != nil {
		return e
	}
	if _, e = tx.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, u.ID); e != nil {
		return e
	}
	if e = tx.Commit(r.Context()); e != nil {
		return e
	}
	platform.Respond(w, 200, map[string]string{"message": "密码已修改，请重新登录"})
	return nil
}

// A member may update their display name and payout details, never their role or organization.
func SaveProfile(w http.ResponseWriter, r *http.Request, u platform.User) error {
	var in struct {
		Nickname string `json:"nickname"`
		RealName string `json:"real_name"`
		Alipay   string `json:"alipay"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	in.Nickname = strings.TrimSpace(in.Nickname)
	in.RealName = strings.TrimSpace(in.RealName)
	in.Alipay = strings.TrimSpace(in.Alipay)
	if len([]rune(in.Nickname)) < 1 || len([]rune(in.Nickname)) > 50 {
		return platform.Invalid("昵称需为 1–50 个字符")
	}
	if len([]rune(in.RealName)) > 50 {
		return platform.Invalid("真实姓名不能超过 50 个字符")
	}
	if len([]rune(in.Alipay)) > 80 {
		return platform.Invalid("支付宝账号不能超过 80 个字符")
	}
	if _, e := platform.DB.Exec(r.Context(), "UPDATE users SET nickname=$1, real_name=$2, alipay=$3 WHERE id=$4", in.Nickname, in.RealName, in.Alipay, u.ID); e != nil {
		return e
	}
	platform.Respond(w, 200, in)
	return nil
}
