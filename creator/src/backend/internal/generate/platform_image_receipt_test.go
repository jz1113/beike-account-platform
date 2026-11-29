package generate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/relay"
)

func TestPlatformImageGeneratedOperationRecoversItsLocalReceipt(t *testing.T) {
	cfg, db := platformVideoTestDatabase(t)
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"task_id":"provider-image-41"}`))
	}))
	defer provider.Close()
	ctx := httpx.WithWorkspace(gateway.WithModelHTTP(t.Context(), provider.Client()), "studio-fixture")
	ch, err := relay.SaveChannel(ctx, db, cfg, "", relay.UpsertChannelInput{Name: "studio", BaseURL: provider.URL, APIKeys: []string{"fixture-provider"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := relay.UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, relay.UpsertBindingInput{CanonicalModelID: "gpt-image-2", UpstreamModelID: "gpt-image-2", Modality: "image", VerifiedStatus: "passed"}); err != nil {
		t.Fatal(err)
	}
	_, key, _, err := relay.CreatePlatformKey(ctx, db, relay.CreatePlatformKeyInput{Points: 1000, PaidCents: 10000})
	if err != nil {
		t.Fatal(err)
	}
	type receipt struct{ TaskKey, TaskID, RecordID string }
	submit := func(operation string, fromCanvas bool) receipt {
		t.Helper()
		payload := map[string]string{"model": "gpt-image-2", "prompt": "陶瓷杯"}
		if fromCanvas {
			payload["canvasProjectId"] = "project-41"
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/generate/image", strings.NewReader(string(raw)))
		req.Header.Set("x-custom-api-key", key)
		req.Header.Set("x-relay-mode", "platform_only")
		if operation != "" {
			req.Header.Set("x-idempotency-key", operation)
		}
		out := httptest.NewRecorder()
		Image(cfg).ServeHTTP(out, req)
		var got receipt
		if out.Code != http.StatusOK || json.Unmarshal(out.Body.Bytes(), &got) != nil || got.TaskID != "provider-image-41" || got.TaskKey == "" || got.RecordID == "" {
			t.Fatalf("expected the original image receipt: %d %s", out.Code, out.Body)
		}
		return got
	}
	first := submit("", true)
	if repeated := submit(first.TaskKey, false); repeated != first || calls.Load() != 1 {
		t.Fatalf("receipt changed: first=%+v duplicate=%+v calls=%d", first, repeated, calls.Load())
	}
	var bound string
	if err := db.QueryRow(`SELECT mediaRecordId FROM Reservation WHERE submissionId=?`, "img:"+first.TaskKey).Scan(&bound); err != nil || bound != first.RecordID {
		t.Fatalf("generated operation should identify its original local row: %q %v", bound, err)
	}
}
