package platform

import "testing"

func TestDeploymentOriginIsolation(t *testing.T) {
	t.Setenv("ALLOWED_ORIGINS", "https://103.108.66.184, https://accounts.example.com")
	for _, origin := range []string{"", "https://103.108.66.184", "https://accounts.example.com"} {
		if !AllowedOrigin(origin) {
			t.Fatalf("rejected configured origin %q", origin)
		}
	}
	for _, origin := range []string{"http://103.108.66.184:8090", "http://localhost:5178", "https://accounts.example.com.evil.test", "null"} {
		if AllowedOrigin(origin) {
			t.Fatalf("accepted unconfigured origin %q", origin)
		}
	}
}
func TestDeploymentCookieConfiguration(t *testing.T) {
	t.Setenv("SESSION_COOKIE_NAME", "beike_platform_session")
	t.Setenv("COOKIE_SECURE", "true")
	if SessionCookieName() != "beike_platform_session" || !SecureCookie() {
		t.Fatal("production cookie settings ignored")
	}
}
