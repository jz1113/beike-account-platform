package platform

import "testing"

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
