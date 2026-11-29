package relay

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type catalogProbeTransport func(*http.Request) (*http.Response, error)

func (transport catalogProbeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return transport(r)
}

func TestMediaBindingProbeRequiresAuthenticatedModelDirectory(t *testing.T) {
	for _, tc := range []struct {
		name, base, proto, path, model, body string
		status                               int
		want                                 string
	}{
		{"千问创作", "https://maas.qianwenaiapi.com", "dashscope", "/compatible-mode/v1/models", "qwen-image-3.0", `{"data":[{"id":"qwen-image-3.0"}]}`, 200, ""},
		{"阿里百炼", "https://dashscope.aliyuncs.com", "dashscope", "/compatible-mode/v1/models", "other", `{"data":[{"id":"qwen"}]}`, 200, "其中没有"},
		{"秘塔", "https://metaso.cn", "openai", "/api/openai/v1/models", "MiniMax-H3-Image", `{"data":[{"id":"minimax-h3-image"}]}`, 200, ""},
		{"模力", "https://api.moark.com", "openai", "/v1/models", "MiniMax-H3", `{"data":[{"id":"MiniMax-H3"}]}`, 200, ""},
		{"无效地址", "https://api.moark.com", "openai", "/v1/models", "m", "", 404, "HTTP 404"},
		{"限流", "https://api.moark.com", "openai", "/v1/models", "m", "", 429, "HTTP 429"},
		{"密钥无权", "https://api.moark.com", "openai", "/v1/models", "m", "", 403, "鉴权失败"},
		{"伪成功", "https://api.moark.com", "openai", "/v1/models", "m", `{"success":false,"data":[{"id":"m"}]}`, 200, "有效模型目录"},
		{"HTML", "https://api.moark.com", "openai", "/v1/models", "m", "<html>sign in</html>", 200, "有效模型目录"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: catalogProbeTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodGet || req.URL.String() != tc.base+tc.path || req.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatalf("unexpected request %s %s", req.Method, req.URL)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Request: req}, nil
			})}
			err := runModalProbe(t.Context(), client, tc.base, "fixture", tc.proto, ChannelModelBinding{Modality: "image", UpstreamModelID: tc.model})
			if calls != 1 || tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("unexpected result %v (%d calls)", err, calls)
			}
			if err != nil && errors.As(err, new(inconclusiveBindingProbe)) != (tc.status != 403) {
				t.Fatalf("wrong verification outcome %v", err)
			}
		})
	}
}

func TestFalPublicCatalogCannotVerifyQueueCredentials(t *testing.T) {
	client := &http.Client{Transport: catalogProbeTransport(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("direct queue key must not be sent to a public model directory: %s", req.URL)
		return nil, nil
	})}
	err := runModalProbe(t.Context(), client, "https://queue.fal.run", "fixture", "fal",
		ChannelModelBinding{Modality: "image", UpstreamModelID: "minimax-h3-image"})
	if !errors.As(err, new(inconclusiveBindingProbe)) {
		t.Fatalf("expected unverified, got %v", err)
	}
}
