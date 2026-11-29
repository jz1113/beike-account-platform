package generate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
)

// Exercise the real JSON/multipart serializer and task-ID reader against a local
// receiver. Media preparation and extension stitching have separate handler tests.
func TestComflyVideoWireMatrix(t *testing.T) {
	models := []string{"doubao-seedance-2.5", "doubao-seedance-2-0-260128", "doubao-seedance-2-0-fast-260128", "doubao-seedance-2.0-mini", "wan3.0-video", "MiniMax-H3", "kling-video-v3", "kling-video-v3-omni", "kling-video-v2-6", "kling-video-v2-5-turbo", "viduq3", "viduq3-mix", "viduq3-turbo", "viduq3-pro", "viduq4-preview", "veo3.1", "veo3.1-fast", "veo3.1-pro", "omni_flash-10s", "grok-imagine-video-1.5", "sora-2", "sora-2-pro"}
	for _, model := range models {
		modes := append([]string{}, gateway.VideoModes(model)...)
		if model == "kling-video-v3" || model == "kling-video-v2-6" {
			modes = append(modes, "motion_control")
		}
		for _, mode := range modes {
			t.Run(model+"/"+mode, func(t *testing.T) {
				if (model == "grok-imagine-video-1.5" || model == "doubao-seedance-2.0-mini") && (mode == "edit" || mode == "extend") {
					return
				}
				// These paths send actual uploaded file bytes; their dedicated tests cover
				// form preparation and the final concatenated result rather than URL JSON.
				if gateway.IsOmniFlashModel(model) && (mode == "edit" || mode == "extend") {
					return
				}
				if gateway.VeoModel(model) && mode == "extend" {
					return
				}
				images, videos := []string{}, []string{}
				switch mode {
				case "first_last_frame":
					images = []string{"https://cdn.example/start.png", "https://cdn.example/end.png"}
				case "omni", "first_frame", "motion_control":
					images = []string{"https://cdn.example/start.png"}
				}
				if mode == "edit" || mode == "extend" || mode == "motion_control" || (model == "doubao-seedance-2.0-mini" && mode == "omni") {
					videos = []string{"https://cdn.example/source.mp4"}
				}
				duration := 5
				if gateway.VeoModel(model) {
					duration = 8
				}
				if gateway.IsOmniFlashModel(model) || strings.Contains(model, "sora") {
					duration = 10
				}
				payload := map[string]json.RawMessage{"ref_mode": rawJSON(t, mode), "duration": rawJSON(t, duration), "resolution": rawJSON(t, gateway.DefaultVideoResolution(model)), "aspect_ratio": rawJSON(t, "16:9"), "images": rawJSON(t, images), "videos": rawJSON(t, videos)}
				if message := videoInputError(payload, model, "https://ai.comfly.org"); message != "" {
					t.Fatal(message)
				}
				a := gateway.BuildVideoPayload(model, "wire-check", payload)
				gateway.ApplyNativeVideoRoute("https://ai.comfly.org", mode, "dummy", &a)
				gateway.ApplyKlingMotionChannel("https://ai.comfly.org", &a)
				err := gateway.ApplyVeoComflyChannel("https://ai.comfly.org", payload, &a)
				if gateway.VeoModel(model) && mode == "omni" {
					if err == nil {
						t.Fatal("Comfly accepted the retired Veo reference route")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string][]string
				if gateway.MinimaxH3(model) {
					fields = gateway.RouteMinimaxH3Submission("https://ai.comfly.org", &a)
				}
				seen := false
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					seen = true
					if r.Method != "POST" {
						t.Error("wrong method")
					}
					var raw []byte
					if fields != nil {
						if err := r.ParseMultipartForm(4 << 20); err != nil {
							t.Error(err)
						}
						defer r.MultipartForm.RemoveAll()
						raw, _ = json.Marshal(r.MultipartForm.Value)
					} else {
						raw, _ = io.ReadAll(r.Body)
					}
					for _, ref := range append(images, videos...) {
						if !strings.Contains(string(raw), ref) {
							t.Error("wire lost input", ref)
						}
					}
					if !strings.Contains(string(raw), "wire-check") {
						t.Error("prompt missing on wire")
					}
					w.Header().Set("Content-Type", "application/json")
					w.Write([]byte(`{"task_id":"local-wire-task"}`))
				}))
				defer server.Close()
				encoded, _ := json.Marshal(a.Payload)
				// Only the origin is replaced: the selected production route path is retained.
				endpoints := gateway.ExpandVideoURLs(server.URL, a.Endpoints, "")
				for i, url := range endpoints {
					endpoints[i] = strings.Replace(url, "https://ai.comfly.org", server.URL, 1)
				}
				result := gateway.SubmitVideo(context.Background(), gateway.SubmitCommand{Endpoints: endpoints, APIKey: "dummy", PayloadJSON: string(encoded), MultipartFields: fields, Client: server.Client(), ReadTaskID: func(data map[string]any) string { return gateway.ReadVideoTaskID(data, a.Family) }})
				if !seen || result.Outcome != gateway.Accepted || result.TaskID != "local-wire-task" {
					t.Fatal("local wire contract failed", result.Outcome, result.Error)
				}
			})
		}
	}
}
