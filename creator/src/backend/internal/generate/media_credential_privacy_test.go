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

func TestImageProviderErrorNeverReturnsOrPersistsCredential(t *testing.T) {
	const secret = "fixture-channel-key-opaque-value"
	const detail = "provider diagnostic "
	cfg, db := platformVideoTestDatabase(t)
	var responseStatus atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(int(responseStatus.Load()))
		_, _ = w.Write([]byte(`{"error":{"message":"` + detail + secret + `"}}`))
	}))
	defer provider.Close()
	ctx := httpx.WithWorkspace(gateway.WithModelHTTP(t.Context(), provider.Client()), "mask-image")
	channel, err := relay.SaveChannel(ctx, db, cfg, "", relay.UpsertChannelInput{Name: "fixture", BaseURL: provider.URL, APIKeys: []string{secret}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := relay.UpsertChannelBinding(ctx, db, cfg.Root, channel.ID, relay.UpsertBindingInput{CanonicalModelID: "gpt-image-2", Modality: "image", VerifiedStatus: "passed"}); err != nil {
		t.Fatal(err)
	}
	_, platform, _, err := relay.CreatePlatformKey(ctx, db, relay.CreatePlatformKeyInput{Points: 1000})
	if err != nil {
		t.Fatal(err)
	}

	for _, status := range []int{http.StatusForbidden, http.StatusOK} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			responseStatus.Store(int32(status))
			r := httptest.NewRequestWithContext(ctx, "POST", "/api/generate/image", strings.NewReader(`{"model":"gpt-image-2","prompt":"a cup"}`))
			r.Header.Set("x-custom-api-key", platform)
			r.Header.Set("x-relay-mode", "platform_only")
			r.Header.Set("x-idempotency-key", http.StatusText(status))
			w := httptest.NewRecorder()
			Image(cfg).ServeHTTP(w, r)
			var result struct{ RecordID, Error string }
			if w.Code < 400 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.RecordID == "" || !strings.Contains(result.Error, detail) || strings.Contains(w.Body.String(), secret) {
				t.Fatal("image failure did not preserve a safe diagnostic")
			}
			var reason string
			if err := db.QueryRow(`SELECT failReason FROM ImageTask WHERE id=?`, result.RecordID).Scan(&reason); err != nil || strings.Contains(reason, secret) || !strings.Contains(reason, detail) {
				t.Fatal("unsafe image task failure", err)
			}
		})
	}
}
