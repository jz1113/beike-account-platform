package main

import "testing"

func TestDeploymentOriginIsolation(t *testing.T) {
	t.Setenv("ALLOWED_ORIGINS", "http://103.108.66.184:8090, https://accounts.example.com")
	for _, origin := range []string{"", "http://103.108.66.184:8090", "https://accounts.example.com"} {
		if !allowedOrigin(origin) {
			t.Fatalf("rejected configured origin %q", origin)
		}
	}
	for _, origin := range []string{"http://103.108.66.184", "http://localhost:5178", "https://accounts.example.com.evil.test", "null"} {
		if allowedOrigin(origin) {
			t.Fatalf("accepted unconfigured origin %q", origin)
		}
	}
}
func TestDeploymentCookieConfiguration(t *testing.T) {
	t.Setenv("SESSION_COOKIE_NAME", "beike_platform_session")
	t.Setenv("COOKIE_SECURE", "true")
	if sessionCookieName() != "beike_platform_session" || !secureCookie() {
		t.Fatal("production cookie settings ignored")
	}
}
