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
	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestRetiredDrawingModelsRejectSubmissionAndKeepHistoryReadable(t *testing.T) {
	dbPath := imageTaskDatabase(t)
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO "ImageTask"
		("id","workspaceId","taskId","mediaType","model","status","resultUrl","idempotencyKey")
		VALUES ('old-drawing','local','direct_old','image','qwen-image-3','SUCCESS',
		        'https://media.example/old.png','old-drawing-key')`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("retired drawing model reached upstream: %s", r.URL)
		return nil, nil
	})}
	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + dbPath, NodeEnv: "development"}), client)
	models := append(catalogclient.Catalog().RetiredImageModels,
		"fal-ai/nano-banana-pro/edit",
		"google/nano-banana-lite", "openai/net-gemini-3.1-flash-image-preview-512px")
	for _, id := range models {
		t.Run(id, func(t *testing.T) {
			data, _ := json.Marshal(map[string]string{"model": id, "prompt": "画一只猫"})
			request := httptest.NewRequestWithContext(gateway.WithModelHTTP(t.Context(), client), http.MethodPost,
				"/api/generate/image", strings.NewReader(string(data)))
			request.Header.Set("x-custom-base-url", "https://example.com")
			request.Header.Set("x-custom-api-key", "fixture")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "MODEL_RETIRED") ||
				!strings.Contains(response.Body.String(), `"submissionRejected":true`) {
				t.Fatalf("retired image %q returned %d %s", id, response.Code, response.Body)
			}
		})
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/generate/image?taskKey=old-drawing-key", nil))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "https://media.example/old.png") {
		t.Fatalf("old drawing receipt returned %d %s", res.Code, res.Body)
	}
}
