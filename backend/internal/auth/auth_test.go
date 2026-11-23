package auth

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/login", nil)
	r.RemoteAddr = "127.0.0.1:54321"
	t.Setenv("TRUST_LOOPBACK_PROXY", "false")
	r.Header.Set("X-Real-IP", "203.0.113.5")
	if got := clientIP(r); got != "127.0.0.1" {
		t.Fatalf("direct request trusted header: %q", got)
	}
	t.Setenv("TRUST_LOOPBACK_PROXY", "true")
	r.Header.Set("X-Real-IP", "203.0.113.5")
	if got := clientIP(r); got != "203.0.113.5" {
		t.Fatalf("X-Real-IP = %q", got)
	}
	r.Header.Set("X-Real-IP", "203.0.113.8, 10.0.0.1")
	if got := clientIP(r); got != "127.0.0.1" {
		t.Fatalf("不应信任地址链 = %q", got)
	}
	r.Header.Del("X-Real-IP")
	if got := clientIP(r); got != "127.0.0.1" {
		t.Fatalf("RemoteAddr = %q", got)
	}
	r.RemoteAddr = "192.0.2.12:1234"
	r.Header.Set("X-Real-IP", "203.0.113.5")
	if got := clientIP(r); got != "192.0.2.12" {
		t.Fatalf("untrusted peer accepted header: %q", got)
	}
}

func TestLoginUsername(t *testing.T) {
	if got := loginUsername("  Admin "); got != "admin" {
		t.Fatalf("loginUsername = %q", got)
	}
}

func TestCountsAsLoginFailure(t *testing.T) {
	if !countsAsLoginFailure(pgx.ErrNoRows, false) {
		t.Fatal("账号不存在应计入失败")
	}
	if !countsAsLoginFailure(nil, false) {
		t.Fatal("密码错误应计入失败")
	}
	if countsAsLoginFailure(nil, true) {
		t.Fatal("密码正确不应计入失败")
	}
	if countsAsLoginFailure(context.DeadlineExceeded, false) {
		t.Fatal("数据库超时不应计入失败")
	}
	if countsAsLoginFailure(errors.New("pool exhausted"), false) {
		t.Fatal("连接失败不应计入失败")
	}
}

func TestMinutesLeft(t *testing.T) {
	now := time.Date(2026, 10, 13, 10, 0, 0, 0, time.UTC)
	window := now.Add(-1 * time.Minute)
	if got := minutesLeft(window, now); got != 14 {
		t.Fatalf("剩余分钟 = %d", got)
	}
	if got := minutesLeft(now.Add(-loginAttemptWait), now); got != 1 {
		t.Fatalf("刚好到期仍提示 %d 分钟", got)
	}
}

func TestAllowInitialPasswordForTest(t *testing.T) {
	t.Setenv("ALLOW_WEAK_TEST_PASSWORD", "")
	t.Setenv("ALLOW_WEAK_TEST_USERNAMES", "")
	if allowInitialPasswordForTest("beiketest") {
		t.Fatal("默认不应允许初始密码登录")
	}
	t.Setenv("ALLOW_WEAK_TEST_PASSWORD", "true")
	if !allowInitialPasswordForTest("beiketest") || !allowInitialPasswordForTest(" BeikeTest ") {
		t.Fatal("测试环境配置 ALLOW_WEAK_TEST_PASSWORD=true 时应放行默认测试账号 beiketest")
	}
	if allowInitialPasswordForTest("admin") {
		t.Fatal("测试环境弱密码开关不应放行非白名单账号")
	}
	t.Setenv("ALLOW_WEAK_TEST_USERNAMES", "qa1, qa2")
	if !allowInitialPasswordForTest("qa2") || allowInitialPasswordForTest("beiketest") {
		t.Fatal("配置 ALLOW_WEAK_TEST_USERNAMES 后应仅按白名单放行")
	}
	if err := bcrypt.CompareHashAndPassword([]byte("$2b$10$z80x4kJuPboO4m13ZEzCbeZgTuMgK3Ci765c/e0ZcUIP.3PyUZVmq"), []byte("123456")); err != nil {
		t.Fatalf("测试账号密码哈希校验失败: %v", err)
	}
}
