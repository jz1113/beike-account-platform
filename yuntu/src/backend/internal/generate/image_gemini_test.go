package generate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
)

func TestGeminiNativeGenerateContentProtocolAndThoughtFiltering(t *testing.T) {
	var capturedPath, capturedKey string
	var capturedBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedKey = r.Header.Get("x-goog-api-key")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &capturedBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"candidates": [{
				"finishReason": "STOP",
				"content": {
					"parts": [
						{"text": "thinking...", "thought": true},
						{"inlineData": {"mimeType": "image/png", "data": "dGhvdWdodC1pbWFnZQ=="}, "thought": true},
						{"inlineData": {"mimeType": "image/jpeg", "data": "ZmluYWwtaW1hZ2U="}}
					]
				}
			}],
			"usageMetadata": {"promptTokenCount": 20, "candidatesTokenCount": 2520, "totalTokenCount": 2540}
		}`))
	}))
	defer server.Close()

	modelClient := server.Client()

	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}), modelClient)
	response := httptest.NewRecorder()
	reqBody := `{"prompt":"中华美食海报","model":"gemini-nano-banana-2.1","size":"1152x1536","aspectRatio":"3:4","quality":"high","customProtocol":"gemini","customApiKey":"gem-secret","customBaseUrl":"` + server.URL + `"}`
	handler.ServeHTTP(response, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(reqBody)))

	if response.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", response.Code, response.Body.String())
	}
	if capturedPath != "/v1beta/models/gemini-nano-banana-2.1:generateContent" || capturedKey != "gem-secret" {
		t.Fatalf("unexpected path %s or key %s", capturedPath, capturedKey)
	}
	genCfg, _ := capturedBody["generationConfig"].(map[string]any)
	imgCfg, _ := genCfg["imageConfig"].(map[string]any)
	if imgCfg["aspectRatio"] != "3:4" || imgCfg["imageSize"] != "4K" {
		t.Fatalf("unexpected imageConfig %#v", imgCfg)
	}
	bodyStr := response.Body.String()
	if !strings.Contains(bodyStr, `"resultUrl":"data:image/jpeg;base64,ZmluYWwtaW1hZ2U="`) {
		t.Fatalf("expected final non-thought image URL, got %s", bodyStr)
	}
	if !strings.Contains(bodyStr, `"totalTokens":2540`) {
		t.Fatalf("expected usageMetadata to be normalized, got %s", bodyStr)
	}
}

func TestGeminiReferenceImageLimitRule(t *testing.T) {
	handler := Image(config.Config{NodeEnv: "development"})
	refs := make([]string, 15)
	for i := range refs {
		refs[i] = "https://example.com/" + Itoa(i+1) + ".jpg"
	}
	rawRefs, _ := json.Marshal(refs)
	response := httptest.NewRecorder()
	body := `{"prompt":"合拍","model":"gemini-nano-banana-2.1","customApiKey":"secret","images":` + string(rawRefs) + `}`
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(body)))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "最多支持 14 张参考图") {
		t.Fatalf("expected 14 reference limit rejection, got %d %s", response.Code, response.Body.String())
	}
}
