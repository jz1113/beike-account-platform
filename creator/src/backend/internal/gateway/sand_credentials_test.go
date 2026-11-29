package gateway

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestNormalizeSandAPIKey(t *testing.T) {
	for input, expected := range map[string]string{
		"  sand-key  ":     "sand-key",
		"Bearer\tsand-key": "sand-key",
		"BearerKey":        "BearerKey",
		"Bearer ":          "",
	} {
		if actual := NormalizeSandAPIKey(input); actual != expected {
			t.Errorf("normalize %q: got %q, want %q", input, actual, expected)
		}
	}
}

func TestSandAICredentialProbe(t *testing.T) {
	for _, tc := range []struct {
		name, body   string
		base         string
		status, want int
	}{
		{"authenticated", `{"code":"generation_not_found"}`, SandAIBaseURL, 404, 200},
		{"authenticated in China", `{"code":"generation_not_found"}`, SandAIChinaBaseURL, 404, 200},
		{"invalid key", `{"code":"invalid_api_key"}`, SandAIBaseURL, 401, 401},
		{"unknown endpoint", `{"code":"invalid_request"}`, SandAIBaseURL, 404, 502},
		{"unexpected success", `{}`, SandAIBaseURL, 200, 502},
		{"rate limit", `{"code":"rate_limit_exceeded"}`, SandAIBaseURL, 429, 429},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: modelTransportProbe(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.String() != tc.base+"/v2/generations/9223372036854775807" || r.Header.Get("Authorization") != "Bearer test" {
					t.Fatalf("unexpected credential probe %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			status, err := ProbeSandAICredential(context.Background(), client, tc.base, "  bEaReR  test  ")
			if status != tc.want || (err == nil) != (tc.want == 200) {
				t.Fatalf("status %d error %v", status, err)
			}
		})
	}
	for _, base := range []string{"https://api.sand.ai.example", "https://api.sandai.cn.example", "https://api.sand.ai@other.example", "http://api.sand.ai", "https://api.sand.ai/other"} {
		if code, err := ProbeSandAICredential(context.Background(), nil, base, "test"); code != 400 || err == nil {
			t.Fatalf("accepted unexpected base %q", base)
		}
	}
}
