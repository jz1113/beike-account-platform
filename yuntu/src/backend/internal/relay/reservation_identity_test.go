package relay

import (
	"context"
	"errors"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func TestReservationKeepsItsWorkspaceAndOriginalCredentialAfterRotation(t *testing.T) {
	cfg := setupRelayTestDB(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := httpx.WithWorkspace(t.Context(), "fixture-workspace")
	channel := UpsertChannelInput{Name: "fixture", BaseURL: "https://provider.example.test", APIKeys: []string{"fixture-A", "fixture-B"}}
	ch, err := SaveChannel(ctx, db, cfg, "", channel)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, UpsertBindingInput{CanonicalModelID: "gpt-6-luna", UpstreamModelID: "gpt-6-luna", Modality: "multimodal", VerifiedStatus: "passed"}); err != nil {
		t.Fatal(err)
	}
	_, raw, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{Points: 1000, PaidCents: 10000})
	if err != nil {
		t.Fatal(err)
	}
	req := relaydomain.RouteRequest{RawModel: "gpt-6-luna", Modality: "multimodal", CustomAPIKey: raw, SubmissionID: "op-provider-session"}
	route, err := ResolveRoute(ctx, cfg, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveRoute(ctx, cfg, req); err == nil {
		t.Fatal("a claimed operation must recover its receipt before further action")
	}
	if err := PinAsyncTask(ctx, cfg, route, "provider-task", ""); err != nil {
		t.Fatal(err)
	}

	channel.APIKeys[0], channel.APIKeys[1] = channel.APIKeys[1], channel.APIKeys[0]
	if _, err := SaveChannel(ctx, db, cfg, ch.ID, channel); err != nil {
		t.Fatal(err)
	}
	pinned, ok := ResolvePinnedRoute(ctx, cfg, req.SubmissionID, "provider-task")
	if !ok || pinned.APIKey != route.APIKey || pinned.ChannelKeyIndex == route.ChannelKeyIndex {
		t.Fatal("recover the same provider credential after reordering")
	}
	if _, ok := ResolvePinnedRoute(httpx.WithWorkspace(t.Context(), "other-fixture-workspace"), cfg, req.SubmissionID, "provider-task"); ok {
		t.Fatal("reservation belongs to one workspace")
	}
	channel.APIKeys = []string{"fixture-new"}
	if _, err := SaveChannel(ctx, db, cfg, ch.ID, channel); err != nil {
		t.Fatal(err)
	}
	if _, ok := ResolvePinnedRoute(ctx, cfg, req.SubmissionID, "provider-task"); ok {
		t.Fatal("a removed credential must remain unavailable")
	}
}

func TestAssignedPlatformKeyUsesVerifiedBinding(t *testing.T) {
	cfg := setupRelayTestDB(t)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	ctx := context.Background()
	const email = "assignee@example.test"
	owner := seedTestUser(t, cfg, email)
	key, raw, _, err := CreatePlatformKey(ctx, store.db, CreatePlatformKeyInput{AssignedEmail: email, Points: 10, PaidCents: 100})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = resolveUserPlatformKey(ctx, store, owner, raw)
	var routeErr *RouteError
	if !errors.As(err, &routeErr) || routeErr.Code != "KEY_BINDING_REQUIRED" {
		t.Fatalf("expected a verified binding requirement: %v", err)
	}
	if _, err := BindUserKey(ctx, store.db, owner, email, raw); err != nil {
		t.Fatal(err)
	}
	id, user, err := resolveUserPlatformKey(ctx, store, "", raw)
	if err != nil || id != key.ID || user != owner {
		t.Fatalf("established bearer identity was not recovered: %v", err)
	}
}

func TestAutoRefundConfirmsEligibilityInItsWrite(t *testing.T) {
	cfg := setupRelayTestDB(t)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	ctx := t.Context()
	const id = "eligible-then-pinned"
	stamp := "2026-01-01T00:00:00.000Z"
	_, err = store.db.ExecContext(ctx, `INSERT INTO "Reservation" ("id","submissionId","userId","keyId","channelId","createdAt","updatedAt") VALUES (?, ?, '', '', '', ?, ?)`, id, id, stamp, stamp)
	if err != nil {
		t.Fatal(err)
	}
	if err := PinAsyncTask(ctx, cfg, relaydomain.ResolvedRoute{Mode: "platform", ReservationID: id}, "accepted-task", ""); err != nil {
		t.Fatal(err)
	}
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	cutoff := time.Now().Add(time.Hour)
	applied, err := refundReservationTx(ctx, tx, id, "", "", "", "", "", "", "", 0, "", "", "", &cutoff)
	if err != nil || applied {
		t.Fatalf("receipt linked before the refund write must keep its reservation: applied=%t err=%v", applied, err)
	}
}
