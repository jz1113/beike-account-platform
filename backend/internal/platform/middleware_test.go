package platform

import (
	"testing"
	"time"
)

func TestAllowedDuringPasswordChange(t *testing.T) {
	allowed := [][2]string{
		{"GET", "/api/me"},
		{"PUT", "/api/password"},
		{"POST", "/api/logout"},
	}
	for _, item := range allowed {
		if !AllowedDuringPasswordChange(item[0], item[1]) {
			t.Fatalf("应放行 %s %s", item[0], item[1])
		}
	}
	blocked := [][2]string{
		{"GET", "/api/organizations"},
		{"POST", "/api/imports"},
		{"PUT", "/api/profile"},
		{"GET", "/api/password"},
	}
	for _, item := range blocked {
		if AllowedDuringPasswordChange(item[0], item[1]) {
			t.Fatalf("不应放行 %s %s", item[0], item[1])
		}
	}
}

func TestSessionNeedsRenewal(t *testing.T) {
	now := time.Date(2026, 10, 13, 12, 0, 0, 0, time.UTC)
	if SessionNeedsRenewal(now.Add(6*time.Hour), now) {
		t.Fatal("剩余刚好 6 小时不应续期")
	}
	if !SessionNeedsRenewal(now.Add(6*time.Hour-time.Second), now) {
		t.Fatal("不足 6 小时应续期")
	}
	if SessionNeedsRenewal(now.Add(-time.Minute), now) {
		t.Fatal("已过期会话不应续期")
	}
	if SessionNeedsRenewal(now.Add(12*time.Hour), now) {
		t.Fatal("刚登录的会话不应续期")
	}
}
