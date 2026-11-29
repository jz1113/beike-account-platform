package generate

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/relay"
)

func TestPlatformSpeechSeparatesGenerationFromDelivery(t *testing.T) {
	cfg, db := platformVideoTestDatabase(t)
	const owner, workspace, model = "audio-user", "audio-fixture", "speech-2.8-hd"
	ctx := httpx.WithUserID(httpx.WithWorkspace(t.Context(), workspace), owner)
	if _, err := db.Exec(`INSERT INTO User(id,email,workspaceId,createdAt,updatedAt) VALUES(?,'audio@example.test',?,'','')`, owner, workspace); err != nil {
		t.Fatal(err)
	}
	_, key, _, err := relay.CreatePlatformKey(ctx, db, relay.CreatePlatformKeyInput{Points: 1000, PaidCents: 10000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = relay.BindUserKey(ctx, db, owner, "audio@example.test", key); err != nil {
		t.Fatal(err)
	}
	ch, err := relay.SaveChannel(ctx, db, cfg, "", relay.UpsertChannelInput{Name: "fixture", Protocol: "openai", BaseURL: "https://speech.example", APIKeys: []string{"fixture-speech"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = relay.UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, relay.UpsertBindingInput{CanonicalModelID: model, UpstreamModelID: model, Modality: "voice", VerifiedStatus: "passed"}); err != nil {
		t.Fatal(err)
	}
	// Only this test's temporary storage is made unavailable.
	if err = os.WriteFile(cfg.StorageRoot(), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id, want   string
		response   int
		data, mime string
	}{
		{"unconfirmed", "reserved", 503, "service unavailable", "text/plain"},
		{"generated", "settled", 200, "ID3fixture-audio", "audio/mpeg"},
		{"rejected", "refunded", 403, "rejected", "text/plain"},
	} {
		var calls atomic.Int32
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{StatusCode: tc.response, Header: http.Header{"Content-Type": []string{tc.mime}}, Body: io.NopCloser(strings.NewReader(tc.data))}, nil
		})}
		handler := modelTestHandler(Audio(cfg), client)
		for range 2 {
			req := httptest.NewRequestWithContext(ctx, "POST", "/api/generate/audio", strings.NewReader(`{"model":"speech-2.8-hd","prompt":"测试"}`))
			req.Header.Set("x-idempotency-key", tc.id)
			req.Header.Set("x-relay-mode", "platform_only")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code < 400 {
				t.Fatalf("%s should report delivery failure: %d", tc.id, w.Code)
			}
			if tc.id == "generated" && !strings.Contains(w.Body.String(), `"deliveryFailed":true`) {
				t.Fatal("delivery failure missing", w.Body.String())
			}
		}
		var st string
		if err = db.QueryRow("SELECT status FROM Reservation WHERE submissionId=?", "aud:"+tc.id).Scan(&st); err != nil || st != tc.want || calls.Load() != 1 {
			t.Fatalf("%s: state=%s calls=%d err=%v", tc.id, st, calls.Load(), err)
		}
		if tc.id == "generated" {
			var reason string
			if err = db.QueryRow("SELECT failReason FROM ImageTask WHERE workspaceId=? AND idempotencyKey=?", workspace, tc.id).Scan(&reason); err != nil || !strings.Contains(reason, "保存失败") {
				t.Fatal(reason, err)
			}
		}
	}
}
