package catalog

import (
	"beike.local/cloud/src/backend/internal/gateway"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
)

func TestStyleExtractDeepSeekGate(t *testing.T) {
	handler := extractStyleHandler(config.Config{NodeEnv: "development"})
	unknown := httptest.NewRecorder()
	handler.ServeHTTP(unknown, httptest.NewRequest(http.MethodPost, "/api/catalog/styles/extract", strings.NewReader(`{"model":"deepseek-official:unknown","imageUrls":["https://example.com/a.jpg"]}`)))
	if unknown.Code != http.StatusBadRequest || !strings.Contains(unknown.Body.String(), "此 DeepSeek 官方模型尚未适配") {
		t.Fatalf("model %d %s", unknown.Code, unknown.Body.String())
	}
	base := httptest.NewRecorder()
	handler.ServeHTTP(base, httptest.NewRequest(http.MethodPost, "/api/catalog/styles/extract", strings.NewReader(`{"model":"deepseek-official:deepseek-flash","customBaseUrl":"https://example.com","imageUrls":["https://example.com/a.jpg"]}`)))
	if base.Code != http.StatusBadRequest || !strings.Contains(base.Body.String(), "只能使用官方接口地址") {
		t.Fatalf("base %d %s", base.Code, base.Body.String())
	}
}

func TestExtractStyleRequiresImageAndKey(t *testing.T) {
	t.Setenv("AI_DRAWING_API_KEY", "")
	t.Setenv("AI_API_KEY", "")
	handler := extractStyleHandler(config.Config{NodeEnv: "development"})
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodPost, "/api/catalog/styles/extract", strings.NewReader(`{}`)))
	if missing.Code != http.StatusBadRequest || !strings.Contains(missing.Body.String(), "请至少提供 1 张参考风格图片") {
		t.Fatalf("images %d %s", missing.Code, missing.Body.String())
	}
	nokey := httptest.NewRecorder()
	handler.ServeHTTP(nokey, httptest.NewRequest(http.MethodPost, "/api/catalog/styles/extract", strings.NewReader(`{"imageUrls":["https://example.com/a.jpg"]}`)))
	if nokey.Code != http.StatusInternalServerError || !strings.Contains(nokey.Body.String(), "系统尚未配置 AI 视觉接口密钥") {
		t.Fatalf("key %d %s", nokey.Code, nokey.Body.String())
	}
}

func TestExtractStyleReturnsRecipe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"name\":\"窗边桌搭\",\"category\":\"home_living\",\"tag\":\"暖光\",\"desc\":\"真实窗光\",\"promptSnippet\":\"你是一位种草级商业摄影大师，请按窗边暖光、木桌和浅景深来规划买家秀分镜，并保留商品真实外观。参考图只提供画面结构，商品外观以新商品图片为准，皮肤和材质保留自然纹理。\"}"}}]}`))
	}))
	defer server.Close()
	styleHTTPClient := server.Client()
	styleCtx := gateway.WithModelHTTP(t.Context(), styleHTTPClient)
	handler := extractStyleHandler(config.Config{NodeEnv: "development"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(styleCtx, http.MethodPost, "/api/catalog/styles/extract", strings.NewReader(`{"imageUrls":["data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="],"customApiKey":"secret","customBaseUrl":"`+server.URL+`"}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "窗边桌搭") || !strings.Contains(response.Body.String(), `"success":true`) {
		t.Fatalf("extract %d %s", response.Code, response.Body.String())
	}
}

func TestStyleCreateRequiresName(t *testing.T) {
	handler := styleRecipesPostHandler(config.Config{})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/catalog/styles", bytes.NewBufferString(`{"name":""}`))
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestExtractStyleBodySelectsNativeClaude(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "secret" {
			t.Errorf("native request %s", r.URL.Path)
		}
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		encoded, _ := json.Marshal(payload)
		if !strings.Contains(string(encoded), `"type":"image"`) {
			t.Errorf("image not translated: %s", encoded)
		}
		if !strings.Contains(string(encoded), "保留SKU结构") {
			t.Error("existing skill omitted from sample feed")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"content": []any{map[string]any{"type": "text", "text": `{"name":"柔和自然光","promptSnippet":"自然光商品实拍，商品身份以新商品图片为准，参考样本仅用于构图、机位和光线，完整保留原反推词，只改商品与接触受光关系，保留真实材质纹理，不自动增加棚拍布光。"}`}}, "stop_reason": "end_turn", "usage": map[string]any{"input_tokens": 2, "output_tokens": 3}})
	}))
	defer server.Close()
	styleHTTPClient := server.Client()
	styleCtx := gateway.WithModelHTTP(t.Context(), styleHTTPClient)
	payload := map[string]any{"model": "claude-sonnet-4-5", "textProtocol": "anthropic", "customBaseUrl": server.URL, "customApiKey": "secret", "imageUrls": []any{"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="}}
	payload["baseSkill"] = map[string]any{"promptSnippet": "保留SKU结构"}
	r := httptest.NewRequestWithContext(styleCtx, http.MethodPost, "/", nil)
	r.Header.Set("x-text-protocol", "openai")
	rec := httptest.NewRecorder()
	extractStyle(config.Config{}, rec, r, payload)
	if rec.Code != 200 || calls != 1 || !strings.Contains(rec.Body.String(), "柔和自然光") || !strings.Contains(rec.Body.String(), `"totalTokens":5`) {
		t.Fatalf("status %d calls %d body %s", rec.Code, calls, rec.Body.String())
	}
}

func TestStyleExtractBlocksUnsafeGatewayAndDoesNotLeakEnvKeyToCustomBase(t *testing.T) {
	t.Setenv("AI_DRAWING_API_KEY", "server-secret")
	prod := extractStyleHandler(config.Config{NodeEnv: "production"})
	rec := httptest.NewRecorder()
	prod.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/catalog/styles/extract", strings.NewReader(`{"imageUrls":["https://example.com/a.jpg"],"customBaseUrl":"http://127.0.0.1:9000","customApiKey":"user-key"}`)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "gateway_base_url") {
		t.Fatalf("unsafe customBaseUrl in prod status=%d body=%s", rec.Code, rec.Body.String())
	}

	r := httptest.NewRequest(http.MethodPost, "/api/catalog/styles/extract", nil)
	base, key, _ := styleCredentials(config.Config{NodeEnv: "development"}, r, map[string]any{
		"customBaseUrl": "https://other.gateway.example/v1",
	})
	if base != "https://other.gateway.example" || key != "" {
		t.Fatalf("expected server env key not leaked to custom base %q, got key=%q", base, key)
	}
}
