package system

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
)

func TestSettingsProbeUsesConfiguredTextEndpoint(t *testing.T) {
	for _, tc := range []struct{ format, path, result string }{
		{"openai-responses", "/v1/responses", `{"status":"completed","output_text":"PONG"}`},
		{"chat-completions", "/v1/chat/completions", `{"choices":[{"message":{"content":"PONG"}}]}`},
	} {
		t.Run(tc.format, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer probe-key" {
					t.Errorf("wrong inference route: %s %s", r.Method, r.URL.Path)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["model"] != "bound-model" {
					t.Errorf("wrong model: %#v, %v", body, err)
				}
				if tc.format == "openai-responses" && (body["input"] == nil || body["store"] != false || body["messages"] != nil) {
					t.Errorf("wrong Responses body: %#v", body)
				}
				fmt.Fprint(w, tc.result)
			}))
			defer upstream.Close()
			rec := httptest.NewRecorder()
			serveModelProbe(rec, httptest.NewRequest(http.MethodPost, "/api/system/config", nil), config.Config{}, map[string]any{
				"baseUrl": upstream.URL, "apiKey": "probe-key", "model": "bound-model", "modality": "chat", "apiFormat": tc.format,
			}, upstream.Client())
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
				t.Fatalf("probe returned %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestNormalizeGatewayBaseURL(t *testing.T) {
	if got := gateway.NormalizeGatewayBaseURL(" https://ai.example/v1/// "); got != "https://ai.example" {
		t.Fatalf("normalized %q", got)
	}
	if got := gateway.NormalizeGatewayBaseURL("https://ai.example/V1"); got != "https://ai.example" {
		t.Fatalf("normalized %q", got)
	}
}

func TestSystemConfigPostRequiresCredentials(t *testing.T) {
	handler := systemConfigPostHandler(config.Config{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/system/config", bytes.NewBufferString(`{"type":"wanbang"}`)))
	if response.Code != http.StatusBadRequest || !bytes.Contains(response.Body.Bytes(), []byte("万邦 API Key")) {
		t.Fatalf("wanbang %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/system/config", bytes.NewBufferString(`{}`)))
	if response.Code != http.StatusBadRequest || !bytes.Contains(response.Body.Bytes(), []byte("缺少 AI API Key")) {
		t.Fatalf("ai %d %s", response.Code, response.Body.String())
	}
}

func TestSystemConfigRejectsUnsupportedServiceProbe(t *testing.T) {
	handler := systemConfigPostHandler(config.Config{})
	for _, kind := range []string{"qiyun", "external_scraper"} {
		rec := httptest.NewRecorder()
		body := strings.NewReader(`{"type":"` + kind + `","apiKey":"fixture"}`)
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/system/config", body))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "不支持的服务测试类型") {
			t.Fatalf("probe %q: %d %s", kind, rec.Code, rec.Body.String())
		}
	}
}

func TestProbeWanbangReadsQuota(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "key" || r.URL.Query().Get("secret") != "secret" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"error_code":"0000","api_info":"today:2 max:100 expires:2026-12-31"}`))
	}))
	defer server.Close()
	ok, quota, message := probeWanbang(context.Background(), server.Client(), "key", "secret", []string{server.URL + "/taobao/item_get/?num_iid=1"})
	if !ok || !strings.Contains(quota, "每日上限: 100") || message != "" {
		t.Fatalf("ok %v quota %s message %s", ok, quota, message)
	}
}

func TestProbeWanbangChecksBusinessResponse(t *testing.T) {
	for _, sample := range []struct {
		body string
		ok   bool
	}{
		{`{"error_code":0,"item":{"num_iid":"123"}}`, true},
		{`{"error_code":"0000","error":"ok","item":{"error":"权限不足"}}`, false},
		{`{"item":{"num_iid":"123"}}`, true},
		{`{"error":"permission denied"}`, false},
		{`{"error_code":"4005"}`, false},
		{`{}`, false},
		{`<html>temporary proxy page</html>`, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(sample.body))
		}))
		ok, _, _ := probeWanbang(context.Background(), server.Client(), "fixture-key", "fixture-secret", []string{server.URL})
		server.Close()
		if ok != sample.ok {
			t.Errorf("响应 %s，期望连通 %v，实际 %v", sample.body, sample.ok, ok)
		}
	}
}

func TestProbeMediaCatalogSeesModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("auth %s", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-image-2"}]}`))
	}))
	defer server.Close()
	status, body := probeMediaCatalog(context.Background(), server.Client(), server.URL, "key", "gpt-image-2")
	if status != http.StatusOK || body["modelVisible"] != true {
		t.Fatalf("status %d body %#v", status, body)
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("找不到仓库根目录")
		}
		dir = parent
	}
}
