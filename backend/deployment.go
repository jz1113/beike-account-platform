package main

import (
	"os"
	"strings"
)

func allowedOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	allowed := os.Getenv("ALLOWED_ORIGINS")
	if allowed == "" {
		allowed = "http://127.0.0.1:5178,http://localhost:5178"
	}
	for _, candidate := range strings.Split(allowed, ",") {
		if origin == strings.TrimSpace(candidate) {
			return true
		}
	}
	return false
}

func sessionCookieName() string {
	if name := os.Getenv("SESSION_COOKIE_NAME"); name != "" {
		return name
	}
	return "beike_session"
}

func secureCookie() bool { return os.Getenv("COOKIE_SECURE") == "true" }
