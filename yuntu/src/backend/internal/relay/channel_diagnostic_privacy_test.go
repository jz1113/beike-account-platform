package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestChannelDiagnosticsExcludeUpstreamBodies(t *testing.T) {
	const upstreamKey = "synthetic-diagnostic-bearer"
	const systemToken = "synthetic-diagnostic-system"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, upstreamKey)
			return
		}
		_, _ = io.WriteString(w, `{"success":false,"message":"`+systemToken+`","error":{"message":"`+upstreamKey+`"}}`)
	}))
	defer server.Close()
	cfg := setupRelayTestDB(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	ch, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name: "diagnostic", BaseURL: server.URL, APIKeys: []string{upstreamKey},
		BalanceQueryMode: "user_self", SystemToken: systemToken, UpstreamUserID: "42",
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, UpsertBindingInput{CanonicalModelID: "chat", Modality: "multimodal"})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := VerifyChannelBinding(ctx, db, cfg, server.Client(), ch.ID, b.ID)
	if err == nil || updated.LastProbeError != "探活返回 HTTP 401" || err.Error() != updated.LastProbeError {
		t.Fatalf("unexpected probe diagnostic: %v / %q", err, updated.LastProbeError)
	}
	synced, _, err := syncChannelBalanceDetail(ctx, db, cfg, server.Client(), ch.ID, true)
	if err == nil || !strings.Contains(err.Error(), "/api/user/self") || strings.Contains(err.Error(), systemToken) ||
		strings.Contains(err.Error(), upstreamKey) || synced.BalanceSyncError != err.Error() {
		t.Fatalf("unexpected sync diagnostic: %v / %q", err, synced.BalanceSyncError)
	}
	for _, mode := range []string{"user_self", "token_quota"} {
		_, err := ProbeChannelBalance(ctx, db, cfg, server.Client(), ch.ID, ChannelBalanceProbeInput{BalanceQueryMode: mode})
		if err == nil || strings.Contains(err.Error(), systemToken) || strings.Contains(err.Error(), upstreamKey) {
			t.Fatalf("unexpected %s form diagnostic: %v", mode, err)
		}
	}
	var probe, quota string
	if err := db.QueryRowContext(ctx, `SELECT b.lastProbeError, c.balanceSyncError FROM ChannelModelBinding b
		JOIN RelayChannel c ON c.id=b.channelId WHERE b.id=?`, b.ID).Scan(&probe, &quota); err != nil {
		t.Fatal(err)
	}
	if probe != updated.LastProbeError || quota != synced.BalanceSyncError {
		t.Fatal("admin and stored diagnostics differ")
	}
}
