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

func TestMiniMaxH3ImageNativeSubmitsOnceAndReusesReceipt(t *testing.T) {
	cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}
	var calls []string
	client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		if r.URL.Host != "api.minimax.cn" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer minimax-test" {
			t.Fatalf("unexpected native request: %s", r.URL)
		}
		var body struct {
			Model, Size string
			N           int
			Images      []struct {
				ImageURL string `json:"image_url"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Model != "MiniMax-H3-Image" || body.Size != "2720x1536" || body.N != 1 {
			t.Fatalf("unexpected input: %+v", body)
		}
		if r.URL.Path == "/v1/images/edits" && (len(body.Images) != 2 || body.Images[0].ImageURL != "https://media.example/one.png" || body.Images[1].ImageURL != "https://media.example/two.png") {
			t.Fatalf("edit references lost their order: %+v", body.Images)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"url":"https://media.example/h3.png","size":"2720x1536"}],"request_id":"trace-h3"}`))}, nil
	})}
	handler := modelTestHandler(Image(cfg), client)
	for _, item := range []struct{ key, refs string }{
		{"h3-text", ""},
		{"h3-edit", `,"images":["https://media.example/one.png","https://media.example/two.png"]`},
		{"h3-edit", `,"images":["https://media.example/one.png","https://media.example/two.png"]`},
	} {
		request := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), client), http.MethodPost, "/api/generate/image",
			strings.NewReader(`{"model":"minimax-h3-image","prompt":"画一只猫","size":"2720x1536"`+item.refs+"}"))
		request.Header.Set("x-custom-base-url", "https://api.minimax.cn/v1")
		request.Header.Set("x-custom-api-key", "minimax-test")
		request.Header.Set("x-idempotency-key", item.key)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != 200 || !strings.Contains(response.Body.String(), "https://media.example/h3.png") {
			t.Fatalf("H3 submission: %d %s", response.Code, response.Body)
		}
	}
	if strings.Join(calls, ",") != "/v1/images/generations,/v1/images/edits" {
		t.Fatalf("unexpected native attempts: %v", calls)
	}
}

func TestImageModelsRejectIncompatibleChannelBeforeUpstream(t *testing.T) {
	cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}
	client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unsupported route reached upstream: %s", r.URL)
		return nil, nil
	})}
	handler := modelTestHandler(Image(cfg), client)
	for _, item := range []struct{ model, protocol, base string }{
		{"meta/muse-image/edit", "openai", "https://ai.comfly.org"},
		{"h3-image", "openai", "https://ai.comfly.org"},
		{"MiniMax-H3-Image-Highspeed", "fal", "https://queue.fal.run"},
		{"muse-image", "fal", "https://wrong.example"},
	} {
		t.Run(item.model, func(t *testing.T) {
			request := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), client), http.MethodPost,
				"/api/generate/image", strings.NewReader(`{"model":"`+item.model+`","prompt":"画一只猫"}`))
			request.Header.Set("x-custom-base-url", item.base)
			request.Header.Set("x-custom-api-key", "fixture-key")
			request.Header.Set("x-custom-protocol", item.protocol)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != 400 || !strings.Contains(response.Body.String(), `"submissionRejected":true`) {
				t.Fatalf("unsupported route: %d %s", response.Code, response.Body)
			}
		})
	}
}
