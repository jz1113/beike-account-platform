package auth

import (
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/login", nil)
	r.RemoteAddr = "127.0.0.1:54321"
	r.Header.Set("X-Real-IP", "203.0.113.5")
	if got := clientIP(r); got != "203.0.113.5" {
		t.Fatalf("X-Real-IP = %q", got)
	}
	r.Header.Set("X-Real-IP", "203.0.113.8, 10.0.0.1")
	if got := clientIP(r); got != "203.0.113.8" {
		t.Fatalf("第一个地址 = %q", got)
	}
	r.Header.Del("X-Real-IP")
	if got := clientIP(r); got != "127.0.0.1" {
		t.Fatalf("RemoteAddr = %q", got)
	}
}
