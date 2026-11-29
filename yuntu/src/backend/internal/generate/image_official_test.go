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

func TestOfficialImage2SettlesOriginalReceipt(t *testing.T) {
	const complete = `{"data":[{"b64_json":"aW1hZ2U="}],"usage":{"input_tokens":2,"output_tokens":3}}`
	for _, tc := range []struct {
		name, response, want string
		status, wantStatus   int
		edits                bool
	}{
		{"generate", complete, `"status":"SUCCESS"`, 200, 200, false},
		{"edit", complete, `"status":"SUCCESS"`, 200, 200, true},
		{"edit single image", complete, `"status":"SUCCESS"`, 200, 200, true},
		{"edit image array", complete, `"status":"SUCCESS"`, 200, 200, true},
		{"auth error", `{"error":{"message":"invalid key"}}`, `"submissionRejected":true`, 401, 400, false},
		{"truncated", `{"data":[{"b64_json":"aW1`, `OpenAI 图片接口在返回结果前断开连接`, 200, 500, false},
		{"disconnect", "", `OpenAI 图片接口在返回结果前断开连接`, 0, 500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}

			calls := 0
			modelClient := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Host != "api.openai.com" || r.URL.RawQuery != "" || r.Header.Get("X-Client-Request-Id") == "" || r.GetBody != nil {
					t.Fatalf("unexpected upstream request: %s", r.URL)
				}
				if tc.edits {
					if err := r.ParseMultipartForm(1 << 20); err != nil || r.URL.Path != "/v1/images/edits" || r.FormValue("stream") != "" || len(r.MultipartForm.File["image"]) != 1 {
						t.Fatalf("invalid official edit: %s, %v", r.URL, err)
					}
				} else {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/v1/images/generations" || body["size"] != "2480x3312" || body["quality"] != "high" || body["stream"] != nil || body["prompt"] != "A ceramic cup" {
						t.Fatalf("invalid official generation: %s, %#v, %v", r.URL, body, err)
					}
				}
				if tc.status == 0 {
					return nil, io.EOF
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			})}
			payload := map[string]any{"model": "gpt-image-2", "prompt": "A ceramic cup", "size": "3072x4096", "quality": "high", "customBaseUrl": "https://api.openai.com/v1", "customApiKey": "fixture"}
			if tc.edits {
				ref := "data:image/png;base64," + tinyPNG
				switch tc.name {
				case "edit single image":
					payload["image"] = ref
				case "edit image array":
					payload["image"] = []string{ref, ref}
				default:
					payload["images"] = []string{ref}
				}
			}
			body, _ := json.Marshal(payload)
			handler := modelTestHandler(Image(cfg), modelClient)
			r := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(string(body)))
			r.Header.Set("x-idempotency-key", "official-fixture")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.wantStatus || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatalf("submit: %d %s", w.Code, w.Body)
			}
			if tc.name == "generate" && (!strings.Contains(w.Body.String(), "aW1hZ2U=") || !strings.Contains(w.Body.String(), `"totalTokens":5`)) {
				t.Fatalf("missing completion image or usage: %s", w.Body)
			}
			poll := httptest.NewRecorder()
			handler.ServeHTTP(poll, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodGet, "/api/generate/image?taskKey=official-fixture", nil))
			wantPoll := tc.want
			if tc.status == http.StatusUnauthorized {
				wantPoll = `"failReason":"invalid key"`
			}
			if calls != 1 || poll.Code != 200 || !strings.Contains(poll.Body.String(), wantPoll) {
				t.Fatalf("receipt: %d %s, upstream calls=%d", poll.Code, poll.Body, calls)
			}
			// Sending the same local submission key still cannot replay a paid request.
			repeat := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(string(body)))
			repeat.Header.Set("x-idempotency-key", "official-fixture")
			handler.ServeHTTP(httptest.NewRecorder(), repeat)
			if calls != 1 {
				t.Fatalf("original submission repeated: %d upstream calls", calls)
			}
		})
	}
}
