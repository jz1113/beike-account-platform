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

const falPoolRejectionFixture = `{"error":{"message":"No fal API key is available in the pool.","type":"api_error","param":null,"code":"no_upstream_key"}}`

func TestComflyFalImagePoolRejectionDoesNotEnterReceiptRecovery(t *testing.T) {
	cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}
	calls := 0
	client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodPost || r.URL.Host != "ai.comfly.org" || r.URL.Path != "/fal/minimax/h3-image/text-to-image" {
			t.Fatalf("unexpected upstream call: %s %s", r.Method, r.URL)
		}
		var data map[string]any
		if calls == 1 {
			// The gateway can return the provider's JSON as an error message.
			data = map[string]any{"error": map[string]any{"message": falPoolRejectionFixture}}
		} else {
			data = map[string]any{"error": map[string]any{"message": falPoolRejectionFixture}, "request_id": "already-queued"}
		}
		raw, _ := json.Marshal(data)
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
	})}
	handler := modelTestHandler(Image(cfg), client)
	submit := func(key string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), client), http.MethodPost,
			"/api/generate/image", strings.NewReader(`{"model":"minimax-h3-image","prompt":"一只猫","size":"1536x2048"}`))
		r.Header.Set("x-custom-base-url", "https://ai.comfly.org/fal")
		r.Header.Set("x-custom-api-key", "fixture-key")
		r.Header.Set("x-idempotency-key", key)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for range 2 {
		if w := submit("pool-rejected"); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"submissionRejected":true`) {
			t.Fatalf("expected terminal rejection: %d %s", w.Code, w.Body)
		}
	}
	if calls != 1 {
		t.Fatalf("replayed a rejected operation: %d calls", calls)
	}
	if w := submit("pool-with-id"); !strings.Contains(w.Body.String(), `"submissionUnknown":true`) {
		t.Fatalf("a response with a task ID must stay unconfirmed: %d %s", w.Code, w.Body)
	}
}

func TestComflyFalLegacyImageReceiptWithConfirmedPoolRejectionClosesOnRead(t *testing.T) {
	cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT`); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO "ImageTask" ("id","workspaceId","taskId","status","failReason","idempotencyKey","mediaType","usage")
		VALUES ('old-fal','local','pending_old','SUBMISSION_UNKNOWN',?,'old-fal-key','image',NULL),
		       ('queued-fal','local','upstream-id','SUBMISSION_UNKNOWN',?,'queued-fal-key','image',NULL),
		       ('billed-fal','local','pending_usage','SUBMISSION_UNKNOWN',?,'billed-fal-key','image','{"totalTokens":10}')`,
		falPoolRejectionFixture, falPoolRejectionFixture, falPoolRejectionFixture)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"old-fal-key": "FAILURE", "queued-fal-key": "SUBMISSION_UNKNOWN", "billed-fal-key": "SUBMISSION_UNKNOWN",
	} {
		row, err := readImageSubmission(context.Background(), db, "local", key)
		if err != nil || !row.found || row.status != want {
			t.Fatalf("receipt %s: want %s, got %s (err %v)", key, want, row.status, err)
		}
	}
}
