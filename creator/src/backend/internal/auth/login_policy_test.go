package auth

import (
	"context"
	"net/http"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestPasswordPauseIsScopedToAccountAndSource(t *testing.T) {
	cfg, now := setupAuthTestDB(t, "")
	service := NewService(cfg, WithClock(func() time.Time { return *now }))
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	body := func(email string) string { return `{"email":"` + email + `","password":"ExamplePass123"}` }
	for _, email := range []string{"first@example.test", "second@example.test"} {
		seedLoginAccount(t, cfg, email, "ExamplePass123")
	}
	_, err = db.ExecContext(context.Background(), `INSERT INTO PasswordLoginAttempt(email,ip,failures,lockedUntil) VALUES (?,?,?,?)`, "first@example.test", "192.0.2.1", 4, "")
	if err != nil {
		t.Fatal(err)
	}
	login := http.HandlerFunc(service.HandleLoginPassword)
	// 第 4 次失败后（从 DB 预置 3 次，再错第 4 次）应给出剩余 1 次提示。
	_, err = db.ExecContext(context.Background(), `UPDATE PasswordLoginAttempt SET failures = 3 WHERE email = ?`, "first@example.test")
	if err != nil {
		t.Fatal(err)
	}
	fourthAttempt := execHandler(login, "POST", "/api/auth/login/password", `{"email":"first@example.test","password":"mistyped"}`, "192.0.2.1:12345")
	if fourthAttempt.Code != http.StatusUnauthorized || decodeMap(t, fourthAttempt)["remainingAttempts"] != float64(1) {
		t.Fatalf("fourth failed attempt: %d %s", fourthAttempt.Code, fourthAttempt.Body.String())
	}

	// 第 5 次失败触发首轮 1 分钟（60s）冷却，并附带 Retry-After 头。
	lastAttempt := execHandler(login, "POST", "/api/auth/login/password", `{"email":"first@example.test","password":"mistyped"}`, "192.0.2.1:12345")
	if lastAttempt.Code != http.StatusTooManyRequests || decodeMap(t, lastAttempt)["retryAfterSec"] != float64(60) || lastAttempt.Header().Get("Retry-After") != "60" {
		t.Fatalf("fifth failed attempt: %d headers=%v body=%s", lastAttempt.Code, lastAttempt.Header(), lastAttempt.Body.String())
	}
	for _, test := range []struct {
		email, ip string
		status    int
	}{
		{"FIRST@example.test", "192.0.2.1:12345", http.StatusTooManyRequests},
		{"first@example.test", "192.0.2.2:12345", http.StatusOK},
		{"second@example.test", "192.0.2.1:12345", http.StatusOK},
	} {
		resp := execHandler(login, "POST", "/api/auth/login/password", body(test.email), test.ip)
		if resp.Code != test.status {
			t.Fatalf("login state: %d, want %d", resp.Code, test.status)
		}
		if test.status == http.StatusTooManyRequests && decodeMap(t, resp)["retryAfterSec"] != float64(60) {
			t.Fatal("missing pause duration")
		}
	}
	*now = now.Add(1 * time.Minute)
	resp := execHandler(login, "POST", "/api/auth/login/password", body("first@example.test"), "192.0.2.1:12345")
	if resp.Code != http.StatusOK {
		t.Fatalf("login after pause: %d body=%s", resp.Code, resp.Body.String())
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM PasswordLoginAttempt`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("pause after successful sign-in: %d, %v", n, err)
	}
}
