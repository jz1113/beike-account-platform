package relay

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChannelOrigin(t *testing.T) {
	const base = "https://relay.example/v1"
	for _, tc := range []struct {
		url  string
		same bool
	}{
		{"https://RELAY.example:443/v2", true},
		{"https://relay.example:8443", false},
		{"http://relay.example", false},
		{"https://other.example", false},
		{"https://user@relay.example", false},
		{"/v1", false},
	} {
		if sameChannelOrigin(base, tc.url) != tc.same {
			t.Errorf("unexpected origin match for %s", tc.url)
		}
	}
}

func TestChangeChannelOriginRequiresFreshCredentials(t *testing.T) {
	cfg := setupRelayTestDB(t)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	ctx := t.Context()
	in := UpsertChannelInput{
		Name: "channel", BaseURL: "https://relay.example", APIKeys: []string{"fixture-first-key"},
		SystemToken: "fixture-system-token", BalanceQueryMode: "token_quota",
	}
	rec, err := SaveChannel(ctx, store.db, cfg, "", in)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("balance probe attempted a request without fresh credentials")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	next := server.URL
	for _, mode := range []string{"token_quota", "user_self"} {
		// The validation must finish before looking up or contacting the new host.
		_, err := ProbeChannelBalance(ctx, store.db, cfg, server.Client(), rec.ID, ChannelBalanceProbeInput{BaseURL: next, BalanceQueryMode: mode})
		if err == nil {
			t.Fatalf("expected missing credentials for %s, got %v", mode, err)
		}
	}
	in.BaseURL, in.APIKeys, in.SystemToken = next, nil, ""
	if _, err := SaveChannel(ctx, store.db, cfg, rec.ID, in); err == nil {
		t.Fatal("reused the old API key at a new origin")
	}
	in.APIKeys = []string{"fixture-replacement-key"}
	if _, err := SaveChannel(ctx, store.db, cfg, rec.ID, in); err == nil {
		t.Fatal("reused the old system token at a new origin")
	}
	current, err := GetChannelByID(ctx, store.db, cfg, rec.ID)
	if err != nil || current.BaseURL != rec.BaseURL || !current.HasSystemToken {
		t.Fatal("a rejected address change modified the saved channel")
	}
	in.ClearSystemToken = true
	updated, err := SaveChannel(ctx, store.db, cfg, rec.ID, in)
	if err != nil || updated.HasSystemToken || updated.BaseURL != next || updated.KeyCount != 1 {
		t.Fatal("moving a channel with new credentials failed", err)
	}
}
