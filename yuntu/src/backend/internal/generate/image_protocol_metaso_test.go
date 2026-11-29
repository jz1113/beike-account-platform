package generate

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
	"github.com/google/uuid"
)

func TestMetasoImageSubmitEditAndRecoverReceipt(t *testing.T) {
	cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}
	const signedURL = "https://files.metaso.cn/result.jpeg?signature=fixture%2Fsignature"
	refs := []string{"https://example.com/paper.png", "data:image/png;base64," + tinyPNG, "mm_file://fixture"}
	var submits, polls int
	client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "metaso.cn" || r.Header.Get("Authorization") != "Bearer fixture-metaso-key" {
			t.Fatalf("unexpected Metaso route %s", r.URL)
		}
		response := ""
		status := http.StatusOK
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/minimax/v2/image_generation":
			submits++
			if err := uuid.Validate(r.Header.Get("Idempotency-Key")); err != nil {
				t.Fatalf("no valid upstream idempotency key: %v", err)
			}
			var body struct {
				Model, Size, Prompt string
				Format              string `json:"output_format"`
				Compression         int    `json:"output_compression"`
				Images              []struct {
					URL string `json:"image_url"`
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "MiniMax-H3-Image" ||
				body.Size != "2560x1440" || body.Prompt != "纸船" || body.Format != "jpeg" || body.Compression != 95 {
				t.Fatalf("unexpected image body: %+v (%v)", body, err)
			}
			if submits == 1 {
				if body.Images != nil {
					t.Fatalf("text-only submission carried references: %+v", body.Images)
				}
				response = `{"task_id":"123","output_format":"jpeg"}`
			} else {
				var received []string
				for _, image := range body.Images {
					received = append(received, image.URL)
				}
				if !slices.Equal(received, refs) {
					t.Fatalf("edit references out of order: %v", received)
				}
				response = `{"task_id":"456","output_format":"jpeg"}`
			}
		case r.Method == http.MethodGet && r.URL.Path == "/api/minimax/v2/query/image_generation/456":
			polls++
			switch polls {
			case 1:
				status, response = http.StatusNotFound, `{"message":"任务不存在"}`
			case 2:
				response = `{"task":{"id":"456","status":"running"}}`
			default:
				response = `{"task":{"id":"456","status":"succeeded","content":{"url":"` + signedURL + `"}}}`
			}
		default:
			t.Fatalf("unexpected Metaso endpoint: %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	cdn := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != signedURL || r.Header.Get("Authorization") != "" {
			t.Fatalf("CDN request changed the signed URL or included the Metaso key")
		}
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	handler := modelTestHandler(Image(cfg), client)
	call := func(method, path, key string, payload io.Reader) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, payload)
		req.Header.Set("x-custom-base-url", "https://metaso.cn/api/minimax/v2")
		req.Header.Set("x-custom-api-key", "fixture-metaso-key")
		req.Header.Set("x-idempotency-key", key)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req.WithContext(network.WithMediaClient(req.Context(), cdn)))
		return response
	}
	submit := func(key string, images []string) *httptest.ResponseRecorder {
		raw, err := json.Marshal(map[string]any{"model": "minimax-h3-image", "prompt": "纸船", "size": "2560x1440", "images": images})
		if err != nil {
			t.Fatal(err)
		}
		return call(http.MethodPost, "/api/generate/image", key, strings.NewReader(string(raw)))
	}
	if got := readImageArchiveResponse(t, submit("text", nil)); got["taskId"] != "123" {
		t.Fatalf("text submit receipt: %v", got)
	}
	for range 2 {
		if got := readImageArchiveResponse(t, submit("edit", refs)); got["taskId"] != "456" {
			t.Fatalf("edit submit receipt: %v", got)
		}
	}
	if r := submit("excess", append(refs, "https://example.com/extra.png")); r.Code != http.StatusBadRequest {
		t.Fatalf("excess references accepted: %d %s", r.Code, r.Body)
	}
	for _, status := range []string{"QUERY_FAILED", "IN_PROGRESS", "SUCCESS", "SUCCESS"} {
		got := readImageArchiveResponse(t, call(http.MethodGet, "/api/generate/image?taskId=456&model=minimax-h3-image", "", nil))
		if got["status"] != status || (status == "SUCCESS" && got["resultUrl"] != signedURL) {
			t.Fatalf("poll expected %s, got %v", status, got)
		}
	}
	if submits != 2 || polls != 3 {
		t.Fatalf("request repeated after reuse: %d submits, %d polls", submits, polls)
	}
}
