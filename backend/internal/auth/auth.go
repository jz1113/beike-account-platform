package auth

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const initialPassword = "123456"

// allowInitialPasswordForTest 仅在显式配置 ALLOW_WEAK_TEST_PASSWORD=true 的独立测试环境中，
// 对白名单测试账号（默认仅 beiketest，可通过 ALLOW_WEAK_TEST_USERNAMES 逗号扩展）放行初始密码登录。
func allowInitialPasswordForTest(username string) bool {
	if os.Getenv("ALLOW_WEAK_TEST_PASSWORD") != "true" {
		return false
	}
	u := loginUsername(username)
	if u == "" {
		return false
	}
	raw := strings.TrimSpace(os.Getenv("ALLOW_WEAK_TEST_USERNAMES"))
	if raw == "" {
		return u == "beiketest"
	}
	for _, item := range strings.Split(raw, ",") {
		if loginUsername(item) == u {
			return true
		}
	}
	return false
}

const (
	userFailureLimit = 10
	ipFailureLimit   = 100
	loginAttemptWait = 15 * time.Minute
	loginQueryLimit  = 10 * time.Second
)

// loginUsername 统一账号比较，避免限流键和登录查询大小写不一致。
func loginUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// countsAsLoginFailure 只有账号不存在或密码不匹配才计入失败次数。
func countsAsLoginFailure(lookupErr error, passwordOK bool) bool {
	if lookupErr != nil {
		return errors.Is(lookupErr, pgx.ErrNoRows)
	}
	return !passwordOK
}

// minutesLeft 把锁定窗口剩余时间向上取整成分钟，至少 1 分钟。
func minutesLeft(window, now time.Time) int {
	left := window.Add(loginAttemptWait).Sub(now)
	if left <= 0 {
		return 1
	}
	return int((left + time.Minute - 1) / time.Minute)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(host)
	if peer != nil && peer.IsLoopback() && os.Getenv("TRUST_LOOPBACK_PROXY") == "true" {
		values := r.Header.Values("X-Real-IP")
		if len(values) == 1 {
			if forwarded := net.ParseIP(strings.TrimSpace(values[0])); forwarded != nil {
				return forwarded.String()
			}
		}
	}
	if peer != nil {
		return peer.String()
	}
	return host
}

func loginUnavailable(w http.ResponseWriter, err error) {
	log.Printf("login unavailable: %v", err)
	platform.Respond(w, http.StatusServiceUnavailable, map[string]string{"error": "服务繁忙，请稍后重试"})
}

func lockedUntil(ctx context.Context, key string, limit int) (bool, time.Time, error) {
	var failures int
	var window time.Time
	err := platform.DB.QueryRow(ctx, `SELECT failures, window_at FROM login_attempts WHERE key=$1 AND window_at>now()-interval '15 minutes'`, key).Scan(&failures, &window)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, time.Time{}, nil
	}
	if err != nil {
		return false, time.Time{}, err
	}
	return failures >= limit, window, nil
}

func noteLoginFailure(ctx context.Context, keys ...string) error {
	for _, key := range keys {
		if _, err := platform.DB.Exec(ctx, `INSERT INTO login_attempts(key,failures) VALUES($1,1) ON CONFLICT(key) DO UPDATE SET failures=CASE WHEN login_attempts.window_at<now()-interval '15 minutes' THEN 1 ELSE login_attempts.failures+1 END,window_at=CASE WHEN login_attempts.window_at<now()-interval '15 minutes' THEN now() ELSE login_attempts.window_at END`, key); err != nil {
			return err
		}
	}
	return nil
}

// PurgeExpired 删除过期会话和已结束的登录失败窗口。
func PurgeExpired(ctx context.Context) {
	if platform.DB == nil {
		return
	}
	if _, err := platform.DB.Exec(ctx, `DELETE FROM sessions WHERE expires_at<=now()`); err != nil {
		log.Printf("purge sessions: %v", err)
	}
	if _, err := platform.DB.Exec(ctx, `DELETE FROM login_attempts WHERE window_at<now()-interval '15 minutes'`); err != nil {
		log.Printf("purge login attempts: %v", err)
	}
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
	in.Username = loginUsername(in.Username)
	ip := clientIP(r)
	userKey := "user:" + in.Username + "|" + ip
	ipKey := "ip:" + ip
	ctx, cancel := context.WithTimeout(r.Context(), loginQueryLimit)
	defer cancel()
	userLocked, userWindow, err := lockedUntil(ctx, userKey, userFailureLimit)
	if err != nil {
		loginUnavailable(w, err)
		return
	}
	ipLocked, ipWindow, err := lockedUntil(ctx, ipKey, ipFailureLimit)
	if err != nil {
		loginUnavailable(w, err)
		return
	}
	if userLocked || ipLocked {
		var window time.Time
		if userLocked {
			window = userWindow
		}
		if ipLocked && (window.IsZero() || ipWindow.After(window)) {
			window = ipWindow
		}
		platform.Respond(w, http.StatusTooManyRequests, map[string]string{"error": fmt.Sprintf("登录失败次数过多，请 %d 分钟后重试", minutesLeft(window, time.Now()))})
		return
	}
	var id int64
	var pw string
	err = platform.DB.QueryRow(ctx, `SELECT u.id,u.password_hash FROM users u JOIN organizations o ON o.id=u.org_id WHERE lower(u.username)=lower($1) AND u.active AND o.active ORDER BY u.id LIMIT 1`, in.Username).Scan(&id, &pw)
	passwordOK := err == nil && (in.Password != initialPassword || allowInitialPasswordForTest(in.Username)) && bcrypt.CompareHashAndPassword([]byte(pw), []byte(in.Password)) == nil
	if !passwordOK {
		if !countsAsLoginFailure(err, passwordOK) {
			loginUnavailable(w, err)
			return
		}
		if noteErr := noteLoginFailure(ctx, userKey, ipKey); noteErr != nil {
			loginUnavailable(w, noteErr)
			return
		}
		platform.Respond(w, http.StatusUnauthorized, map[string]string{"error": "账号或密码错误，或账号已停用"})
		return
	}
	t, csrf := platform.Token(), platform.Token()
	if _, err = platform.DB.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND expires_at<=now()`, id); err != nil {
		loginUnavailable(w, err)
		return
	}
	tag, err := platform.DB.Exec(ctx, `INSERT INTO sessions(token_hash,user_id,csrf,expires_at)
		SELECT $1,id,$3,now()+interval '12 hours' FROM users WHERE id=$2 AND password_hash=$4 AND active
		AND (activation_expires_at IS NULL OR activation_expires_at>now()) FOR SHARE`, platform.Hash(t), id, csrf, pw)
	if err != nil {
		loginUnavailable(w, err)
		return
	}
	if tag.RowsAffected() != 1 {
		platform.Respond(w, 401, map[string]string{"error": "凭据已过期或已更改，请联系管理员"})
		return
	}
	if _, err = platform.DB.Exec(ctx, `UPDATE login_attempts SET failures=0 WHERE key=$1`, userKey); err != nil {
		loginUnavailable(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: platform.SessionCookieName(), Value: t, Path: "/", HttpOnly: true, Secure: platform.SecureCookie(), SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	platform.Respond(w, http.StatusOK, map[string]string{"csrf": csrf})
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
	tag, e := tx.Exec(r.Context(), `UPDATE users SET password_hash=$1,must_change_password=false,activation_expires_at=NULL WHERE id=$2 AND password_hash=$3 AND (activation_expires_at IS NULL OR activation_expires_at>now())`, string(h), u.ID, old)
	if e == nil && tag.RowsAffected() != 1 {
		return platform.Invalid("凭据已变更或过期，请重新登录")
	}
	if e != nil {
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
