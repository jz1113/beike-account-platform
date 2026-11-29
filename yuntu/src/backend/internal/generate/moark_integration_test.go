package generate

import (
	"bytes"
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

func moarkFixtureResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
}

func moarkFixtureRequest(client *http.Client, method, path, key string, body io.Reader) *http.Request {
	request := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), client), method, path, body)
	request.Header.Set("x-custom-base-url", "https://api.moark.com/v1")
	request.Header.Set("x-custom-api-key", "fixture-moark-key")
	request.Header.Set("x-idempotency-key", key)
	return request
}

func TestMoarkImageSubmitEditAndPoll(t *testing.T) {
	cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}
	var calls []string
	client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		if r.URL.Host != "api.moark.com" || r.Header.Get("Authorization") != "Bearer fixture-moark-key" {
			t.Fatalf("unexpected image route %s", r.URL)
		}
		switch r.URL.Path {
		case "/v1/async/images/generations":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["model"] != "minimax-h3-image" || body["size"] != "1024x1024" {
				t.Fatalf("image generation input: %#v (%v)", body, err)
			}
			return moarkFixtureResponse(`{"task_id":"moark-generate","status":"waiting"}`), nil
		case "/v1/async/images/edits":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatal(err)
			}
			if r.FormValue("model") != "minimax-h3-image" || len(r.MultipartForm.File["image"]) != 1 {
				t.Fatalf("unexpected edit fields: %v", r.MultipartForm.Value)
			}
			return moarkFixtureResponse(`{"task_id":"moark-edit","status":"waiting"}`), nil
		case "/v1/task/moark-edit":
			return moarkFixtureResponse(`{"task_id":"moark-edit","status":"success","output":{"data":[{"b64_json":"` + tinyPNG + `"}]}}`), nil
		default:
			t.Fatalf("unexpected image endpoint %s", r.URL)
			return nil, nil
		}
	})}
	handler := modelTestHandler(Image(cfg), client)
	for _, edit := range []bool{false, true, true} {
		key := "moark-generate"
		payload := map[string]any{"model": "minimax-h3-image", "prompt": "test", "size": "1024x1024"}
		if edit {
			key = "moark-edit"
			payload["images"] = []string{"data:image/png;base64," + tinyPNG}
		}
		raw, _ := json.Marshal(payload)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, moarkFixtureRequest(client, http.MethodPost, "/api/generate/image", key, bytes.NewReader(raw)))
		if res.Code != 200 || !strings.Contains(res.Body.String(), `"taskId":"`+key+`"`) {
			t.Fatalf("image submit: %d %s", res.Code, res.Body)
		}
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, moarkFixtureRequest(client, http.MethodGet, "/api/generate/image?taskId=moark-edit&model=minimax-h3-image", "", nil))
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"status":"SUCCESS"`) {
		t.Fatalf("image poll: %d %s", res.Code, res.Body)
	}
	if strings.Join(calls, ",") != "/v1/async/images/generations,/v1/async/images/edits,/v1/task/moark-edit" {
		t.Fatalf("unexpected image attempts: %v", calls)
	}
}

func TestMoarkVideoReferencesAndPoll(t *testing.T) {
	for _, model := range []string{"MiniMax-H3", "wan3.0-video"} {
		t.Run(model, func(t *testing.T) {
			var calls []string
			cfg := videoSubmissionTestConfig(t)
			client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
				calls = append(calls, r.URL.Path)
				if r.URL.Host != "api.moark.com" || r.Header.Get("Authorization") != "Bearer fixture-moark-key" {
					t.Fatalf("unexpected video route %s", r.URL)
				}
				switch r.URL.Path {
				case "/v1/async/videos/generations/multimodal":
					var body struct {
						Model    string
						Ratio    string
						Duration int
						Content  []struct {
							Type, Role, Text string
							Image            map[string]string `json:"image_url"`
						}
					}
					err := json.NewDecoder(r.Body).Decode(&body)
					if err != nil || body.Model != model || body.Duration != 5 || len(body.Content) != 2 ||
						body.Content[0].Text != "海浪" || body.Content[1].Role != "first_frame" ||
						body.Content[1].Image["url"] != "https://cdn.example/first.png" {
						t.Fatalf("unexpected video request: %+v (%v)", body, err)
					}
					return moarkFixtureResponse(`{"task_id":"moark-video","status":"waiting"}`), nil
				case "/v1/task/moark-video":
					return moarkFixtureResponse(`{"task_id":"moark-video","status":"success","output":{"file_url":"https://cdn.example/moark.mp4"}}`), nil
				default:
					t.Fatalf("unexpected video endpoint %s", r.URL)
					return nil, nil
				}
			})}
			handler := modelTestHandler(Video(cfg), client)
			payload := `{"model":"` + model + `","prompt":"海浪","duration":5,"ref_mode":"first_frame","images":["https://cdn.example/first.png"],"clientTaskId":"moark-video-key"}`
			for range 2 {
				res := httptest.NewRecorder()
				handler.ServeHTTP(res, moarkFixtureRequest(client, http.MethodPost, "/api/generate/video", "", strings.NewReader(payload)))
				if res.Code != 200 || !strings.Contains(res.Body.String(), `"taskId":"moark-video"`) {
					t.Fatalf("video submit: %d %s", res.Code, res.Body)
				}
			}
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, moarkFixtureRequest(client, http.MethodGet, "/api/generate/video?taskId=moark-video&model="+model, "", nil))
			if res.Code != 200 || !strings.Contains(res.Body.String(), `"status":"SUCCESS"`) || !strings.Contains(res.Body.String(), "https://cdn.example/moark.mp4") {
				t.Fatalf("video poll: %d %s", res.Code, res.Body)
			}
			if strings.Join(calls, ",") != "/v1/async/videos/generations/multimodal,/v1/task/moark-video" {
				t.Fatalf("unexpected video attempts: %v", calls)
			}
		})
	}
}
