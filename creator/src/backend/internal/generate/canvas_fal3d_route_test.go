package generate

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/submission"
	"beike.local/cloud/src/backend/internal/relay"
)

func TestFal3DOriginalPollDoesNotReserveAgainAndUnknownSubmissionStaysHeld(t *testing.T) {
	cfg, db := platformVideoTestDatabase(t)
	ctx := httpx.WithWorkspace(t.Context(), "fal3d-workspace")
	_, rawKey, _, err := relay.CreatePlatformKey(ctx, db, relay.CreatePlatformKeyInput{Points: 1000, PaidCents: 10000})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := relay.SaveChannel(ctx, db, cfg, "", relay.UpsertChannelInput{Name: "3D provider", BaseURL: "https://model.example.test/v1", APIKeys: []string{"saved-fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = relay.UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, relay.UpsertBindingInput{CanonicalModelID: "fal-3d", UpstreamModelID: "fal-3d", Modality: "image", VerifiedStatus: "passed"}); err != nil {
		t.Fatal(err)
	}
	var posts, gets int
	client := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer saved-fixture" {
			t.Fatal("poll did not use the original credential")
		}
		status, reply := http.StatusOK, `{"status":"IN_PROGRESS"}`
		if r.Method == http.MethodPost {
			posts++
			if posts == 1 {
				reply = `{"request_id":"original-3d-task"}`
			} else {
				status, reply = http.StatusServiceUnavailable, `{}`
			}
		} else {
			gets++
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	handler := canvasSpecialized(cfg, client)
	call := func(method, op string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(ctx, method, "/api/generate/canvas-specialized?status=1&operationKey="+op,
			strings.NewReader(`{"kind":"gen-3d","model":"hunyuan-3d-pro-fal","prompt":"陶瓷瓶"}`))
		r.Header.Set("x-relay-mode", "platform_only")
		r.Header.Set("x-custom-api-key", rawKey)
		if method == http.MethodPost {
			r.Header.Set("x-idempotency-key", op)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), submission.PrivateRouteBinding) {
			t.Fatal("public response included private routing metadata")
		}
		return w
	}
	for range 2 {
		if w := call(http.MethodPost, "original"); w.Code != http.StatusOK {
			t.Fatalf("original receipt: %d %s", w.Code, w.Body.String())
		}
	}
	if w := call(http.MethodGet, "original"); w.Code != http.StatusOK {
		t.Fatalf("original poll: %d %s", w.Code, w.Body.String())
	}
	if w := call(http.MethodPost, "unknown"); w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), `"submissionUnknown":true`) {
		t.Fatalf("unknown receipt: %d %s", w.Code, w.Body.String())
	}
	if _, err = db.Exec(`UPDATE RelayChannel SET apiKeysEncrypted='' WHERE id=?`, ch.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if w := call(http.MethodGet, "original"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "task_route_unavailable") {
			t.Fatalf("retired original route: %d %s", w.Code, w.Body.String())
		}
	}
	var total, awaiting, immediatelyReviewable int
	err = db.QueryRow(`SELECT count(*),count(i.reservationId),count(CASE WHEN i.reviewAfter=0 AND r.submissionId='f3d:unknown' THEN 1 END)
		FROM Reservation r LEFT JOIN RelaySettlementIntent i ON i.reservationId=r.id AND r.status='reserved' AND i.outcome='awaiting'`).Scan(&total, &awaiting, &immediatelyReviewable)
	if err != nil || total != 2 || awaiting != 2 || immediatelyReviewable != 1 || posts != 2 || gets != 1 {
		t.Fatalf("reservations=%d awaiting=%d reviewable=%d posts=%d gets=%d err=%v", total, awaiting, immediatelyReviewable, posts, gets, err)
	}
}
