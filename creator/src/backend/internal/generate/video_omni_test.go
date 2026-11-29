package generate

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
)

func TestOmniFlashSalesSubmission(t *testing.T) {
	const mp4 = "\x00\x00\x00\x18ftypisom"
	image, err := base64.StdEncoding.DecodeString(tinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	var submits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/image.png":
			w.Write(image)
		case "/action.mp4":
			io.WriteString(w, mp4)
		case "/v1/videos":
			submits.Add(1)
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test-key" {
				t.Error("create headers", r.Method)
			}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
				http.Error(w, "expected file upload", 400)
				return
			}
			if len(r.MultipartForm.Value) != 3 || r.FormValue("model") != "omni_flash-10s" || !strings.Contains(r.FormValue("prompt"), "<VIDEO_REF_0>@Video1") || !strings.HasSuffix(r.FormValue("prompt"), "按分镜") || r.FormValue("size") != "720x1280" {
				t.Error("unexpected fields", r.MultipartForm.Value)
			}
			parts := r.MultipartForm.File["input_reference"]
			if len(parts) != 5 {
				t.Errorf("got %d files", len(parts))
				return
			}
			for i, part := range parts {
				f, err := part.Open()
				if err != nil {
					t.Error(err)
					return
				}
				data, err := io.ReadAll(f)
				f.Close()
				if err != nil || len(data) == 0 || i == 4 && (string(data) != mp4 || part.Header.Get("Content-Type") != "video/mp4") {
					t.Error("bad reference", i, err)
				}
			}
			io.WriteString(w, `{"id":"task-omni","status":"queued","progress":0}`)
		case "/v1/videos/task-omni":
			io.WriteString(w, `{"id":"task-omni","status":"in_progress","progress":62}`)
		default:
			t.Error("unexpected route", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	const model = "omni_flash-10s"
	imageURL := server.URL + "/image.png"
	videos := []string{server.URL + "/action.mp4"}
	payload := map[string]json.RawMessage{
		"aspect_ratio": rawJSON(t, "9:16"), "ref_mode": rawJSON(t, "omni"),
		"images": rawJSON(t, []string{imageURL, imageURL, imageURL, imageURL}), "videos": rawJSON(t, videos),
	}
	request := gateway.BuildVideoPayload(model, "按分镜", payload)
	ctx := gateway.WithModelHTTP(t.Context(), server.Client())
	form, err := gateway.PrepareOmniForm(ctx, request, videos, "local", false)
	if err != nil {
		t.Fatal(err)
	}
	result, query := gateway.DispatchVideo(ctx, server.URL, "test-key", request, gateway.SubmitCommand{Form: form})
	if result.Outcome != gateway.Accepted || result.TaskID != "task-omni" {
		t.Fatalf("legacy multipart contract: %+v", result)
	}
	cfg := videoSubmissionTestConfig(t)
	req := httptest.NewRequest(http.MethodGet, "/api/generate/video?taskId=task-omni", nil)
	req.Header.Set("x-custom-base-url", server.URL)
	req.Header.Set("x-custom-api-key", "test-key")
	seedHistoricalVideoRoute(t, cfg, req, model, result.TaskID, query)
	w := httptest.NewRecorder()
	modelTestHandler(Video(cfg), server.Client()).ServeHTTP(w, req)
	if submits.Load() != 1 || w.Code != 200 || !strings.Contains(w.Body.String(), `"progress":"62%"`) {
		t.Fatal(submits.Load(), w.Code, w.Body.String())
	}
}

func TestOmniFlashJSONAndImmediateResult(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.URL.Path != "/v1/videos" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 4 || body["size"] != "1280x720" || body["model"] != "omni_flash-10s" || body["images"].([]any)[0] != "https://cdn.example/a.jpg" {
			t.Errorf("unexpected JSON create %s %#v", r.URL.Path, body)
		}
		io.WriteString(w, `{"id":"task-done","status":"completed","progress":100,"video_url":"https://oss-us.file-download.life/result.mp4"}`)
	}))
	defer server.Close()
	request := gateway.BuildVideoPayload("omni_flash-10s", "scene", map[string]json.RawMessage{
		"images": rawJSON(t, []string{"https://cdn.example/a.jpg"}),
	})
	raw, _ := json.Marshal(request.Payload)
	ctx := gateway.WithModelHTTP(t.Context(), server.Client())
	result, _ := gateway.DispatchVideo(ctx, server.URL, "test-key", request, gateway.SubmitCommand{PayloadJSON: string(raw)})
	if result.Outcome != gateway.Accepted || result.TaskID != "task-done" || result.Data["video_url"] != "https://oss-us.file-download.life/result.mp4" {
		t.Fatalf("legacy JSON contract: %+v", result)
	}
}
