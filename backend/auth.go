package main

import (
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"strings"
)

func login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if e := decode(r, &in); e != nil {
		fail(w, e)
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	var count int
	key := strings.ToLower(in.Username)
	db.QueryRow(r.Context(), `SELECT failures FROM login_attempts WHERE key=$1 AND window_at>now()-interval '15 minutes'`, key).Scan(&count)
	if count >= 10 {
		respond(w, 429, map[string]string{"error": "登录失败次数过多，请 15 分钟后重试"})
		return
	}
	var id int64
	var pw string
	e := db.QueryRow(r.Context(), `SELECT u.id,u.password_hash FROM users u JOIN organizations o ON o.id=u.org_id WHERE username=$1 AND u.active AND o.active`, in.Username).Scan(&id, &pw)
	if e != nil || bcrypt.CompareHashAndPassword([]byte(pw), []byte(in.Password)) != nil {
		db.Exec(r.Context(), `INSERT INTO login_attempts(key,failures) VALUES($1,1) ON CONFLICT(key) DO UPDATE SET failures=CASE WHEN login_attempts.window_at<now()-interval '15 minutes' THEN 1 ELSE login_attempts.failures+1 END,window_at=CASE WHEN login_attempts.window_at<now()-interval '15 minutes' THEN now() ELSE login_attempts.window_at END`, key)
		respond(w, 401, map[string]string{"error": "账号或密码错误，或账号已停用"})
		return
	}
	t, csrf := token(), token()
	if _, e = db.Exec(r.Context(), `INSERT INTO sessions(token_hash,user_id,csrf,expires_at) VALUES($1,$2,$3,now()+interval '12 hours')`, hash(t), id, csrf); e != nil {
		fail(w, e)
		return
	}
	db.Exec(r.Context(), `UPDATE login_attempts SET failures=0 WHERE key=$1`, key)
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName(), Value: t, Path: "/", HttpOnly: true, Secure: secureCookie(), SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	respond(w, 200, map[string]string{"csrf": csrf})
}
func logout(w http.ResponseWriter, r *http.Request, u User) error {
	c, _ := r.Cookie(sessionCookieName())
	_, e := db.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, hash(c.Value))
	if e != nil {
		return e
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName(), Path: "/", MaxAge: -1, HttpOnly: true, Secure: secureCookie(), SameSite: http.SameSiteStrictMode})
	respond(w, 200, map[string]bool{"ok": true})
	return nil
}
func password(w http.ResponseWriter, r *http.Request, u User) error {
	var in struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if e := decode(r, &in); e != nil {
		return e
	}
	if len(in.Password) < 6 || len(in.Password) > 72 {
		return invalid("新密码须为 6–72 字节")
	}
	var old string
	if e := db.QueryRow(r.Context(), `SELECT password_hash FROM users WHERE id=$1`, u.ID).Scan(&old); e != nil {
		return e
	}
	if bcrypt.CompareHashAndPassword([]byte(old), []byte(in.Current)) != nil {
		return invalid("原密码不正确")
	}
	h, e := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if e != nil {
		return e
	}
	tx, e := db.Begin(r.Context())
	if e != nil {
		return e
	}
	defer tx.Rollback(r.Context())
	if _, e = tx.Exec(r.Context(), `UPDATE users SET password_hash=$1 WHERE id=$2`, string(h), u.ID); e != nil {
		return e
	}
	if _, e = tx.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, u.ID); e != nil {
		return e
	}
	if e = tx.Commit(r.Context()); e != nil {
		return e
	}
	respond(w, 200, map[string]string{"message": "密码已修改，请重新登录"})
	return nil
}

// A member may update their display name, never their role or organization.
func saveProfile(w http.ResponseWriter, r *http.Request, u User) error {
	var in struct {
		Nickname string `json:"nickname"`
	}
	if e := decode(r, &in); e != nil {
		return e
	}
	in.Nickname = strings.TrimSpace(in.Nickname)
	if len([]rune(in.Nickname)) < 1 || len([]rune(in.Nickname)) > 50 {
		return invalid("昵称需为 1–50 个字符")
	}
	if _, e := db.Exec(r.Context(), "UPDATE users SET nickname=$1 WHERE id=$2", in.Nickname, u.ID); e != nil {
		return e
	}
	respond(w, 200, in)
	return nil
}
