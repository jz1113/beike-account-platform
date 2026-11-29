package gateway

import (
	"strings"
	"testing"
	"time"
)

func TestExpiredSignedImageURL(t *testing.T) {
	const origin = "https://output-42.cos.ap-guangzhou.myqcloud.com/a.png"
	const signature = "1234567890abcdef1234567890abcdef12345678"
	const signed = origin + "?q-sign-algorithm=sha1&q-ak=example&q-signature=" + signature + "&q-sign-time=1700000000;1700003600"
	now := time.Unix(1700003601, 0)
	for _, tc := range []struct {
		name string
		url  string
		want bool
	}{
		{"raw COS interval", signed, true},
		{"encoded COS interval", strings.Replace(signed, ";", "%3B", 1), true},
		{"valid at end second", strings.Replace(signed, "1700003600", "1700003601", 1), false},
		{"valid in future", strings.Replace(signed, "1700003600", "1700864000", 1), false},
		{"reversed interval", strings.Replace(signed, "1700003600", "1600000000", 1), false},
		{"unparseable interval", strings.Replace(signed, "1700003600", "?", 1), false},
		{"ambiguous interval", signed + "&q-sign-time=1700000000;1800000000", false},
		{"unknown algorithm", strings.Replace(signed, "sha1", "custom", 1), false},
		{"malformed signature", strings.Replace(signed, signature, strings.Repeat("z", 40), 1), false},
		{"unsigned", origin + "?expires=1700003600", false},
		{"arbitrary host", strings.Replace(signed, "myqcloud.com", "example.com", 1), false},
		{"wrong host suffix", strings.Replace(signed, "myqcloud.com", "myqcloud.com.example.com", 1), false},
		{"local proxy", "/api/system/proxy-image?url=" + signed, false},
		{"archived file", "/storage/local/a.png", false},
		{"provider permanent link", "https://example.com/a.png", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExpiredSignedImageURL(tc.url, now); got != tc.want {
				t.Fatalf("expired = %t, want %t", got, tc.want)
			}
		})
	}
}
