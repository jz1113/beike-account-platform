package generate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
)

func seedHistoricalVideoRoute(t *testing.T, cfg config.Config, req *http.Request, model, taskID, query string) {
	t.Helper()
	queryParams := req.URL.Query()
	queryParams.Set("model", model)
	req.URL.RawQuery = queryParams.Encode()
	base, key, _, _ := resolvePollRouteInput(req.Context(), cfg, MediaInputFrom(req), req.URL.Query().Get("taskId"))
	fingerprint, _ := json.Marshal(videoTaskRoute{Digest: videoIdentityForHeaders(req.Header).digest(base, key, model), Query: query})
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id, err := insertImageTask(t.Context(), db, "local", imageTaskDraft{
		TaskID: taskID, Model: model, Status: "IN_PROGRESS", MediaType: "video",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE "ImageTask" SET "routeFingerprint"=? WHERE "id"=?`, string(fingerprint), id); err != nil {
		t.Fatal(err)
	}
}

func TestRetiredVideoModelsAndIndirectRoutesRejectBeforeDispatch(t *testing.T) {
	cfg := videoSubmissionTestConfig(t)
	client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("retired video route reached upstream: %s", r.URL)
		return nil, nil
	})}
	handler := modelTestHandler(Video(cfg), client)
	post := func(model string, values map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		values["model"], values["prompt"] = model, "海边"
		data, _ := json.Marshal(values)
		r := httptest.NewRequestWithContext(gateway.WithModelHTTP(t.Context(), client), http.MethodPost,
			"/api/generate/video", strings.NewReader(string(data)))
		r.Header.Set("x-custom-base-url", "https://ai.comfly.org")
		r.Header.Set("x-custom-api-key", "fixture")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	models := append(catalogclient.Catalog().RetiredVideoModels,
		"google/gemini-omni-1.1-flash", "vendor/omni-flash-10s", "vendor/grok-imagine-video-1-5", "net-veo-3.1-components-4k")
	for _, model := range models {
		duration := 8
		if model == "omni_flash-10s" || model == "vendor/omni-flash-10s" {
			duration = 10
		}
		response := post(model, map[string]any{"ref_mode": "omni", "images": []string{"https://cdn.example/frame.png"}, "duration": duration})
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "MODEL_RETIRED") {
			t.Errorf("retired video %q returned %d %s", model, response.Code, response.Body)
		}
	}
	for model, message := range map[string]string{
		"veo3.1": "参考图线路已下线",
	} {
		response := post(model, map[string]any{"ref_mode": "omni", "images": []string{"https://cdn.example/frame.png"}, "duration": 8})
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), message) {
			t.Errorf("indirect video %q returned %d %s", model, response.Code, response.Body)
		}
	}
}
