package relay

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"beike.local/cloud/src/backend/internal/httpx"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func TestChannelEndpointOverrideStaysOnConfiguredOrigin(t *testing.T) {
	cfg := setupRelayTestDB(t)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	ctx := httpx.WithWorkspace(t.Context(), "channel-origin-test")
	const base = "https://channel.example.test"
	ch, err := SaveChannel(ctx, store.db, cfg, "", UpsertChannelInput{Name: "fixture", BaseURL: base, APIKeys: []string{"fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	in := UpsertBindingInput{CanonicalModelID: "gpt-6-luna", Modality: "multimodal", VerifiedStatus: "passed"}
	for _, override := range []string{"https://other.example.test/endpoint", "http://channel.example.test", base + ":444/path", "//other.example.test/endpoint"} {
		in.EndpointOverride = override
		if _, err := UpsertChannelBinding(ctx, store.db, cfg.Root, ch.ID, in); !errors.Is(err, errChannelEndpoint) {
			t.Fatalf("unexpected result for different origin: %v", err)
		}
	}
	in.EndpointOverride = base + ":443/custom"
	b, err := UpsertChannelBinding(ctx, store.db, cfg.Root, ch.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	_, raw, _, err := CreatePlatformKey(ctx, store.db, CreatePlatformKeyInput{Points: 1000})
	if err != nil {
		t.Fatal(err)
	}
	req := relaydomain.RouteRequest{RawModel: in.CanonicalModelID, Modality: in.Modality, CustomAPIKey: raw, SubmissionID: "valid-endpoint"}
	route, err := ResolveRoute(ctx, cfg, req)
	if err != nil || route.EndpointOverride != in.EndpointOverride {
		t.Fatalf("valid same-origin route was rejected: %v", err)
	}
	const legacyOverride = "https://old.example.test/endpoint"
	if _, err := store.db.Exec(`UPDATE Reservation SET endpointOverride=? WHERE id=?`, legacyOverride, route.ReservationID); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckedPinnedRoute(ctx, cfg, req.SubmissionID, "", ""); !errors.Is(err, errPinnedRouteUnavailable) {
		t.Fatalf("expected invalid stored receipt to fail closed: %v", err)
	}
	if _, err := store.db.Exec(`UPDATE ChannelModelBinding SET endpointOverride=? WHERE id=?`, legacyOverride, b.ID); err != nil {
		t.Fatal(err)
	}
	req.SubmissionID = "legacy-endpoint"
	var routeErr *RouteError
	if _, err := ResolveRoute(ctx, cfg, req); !errors.As(err, &routeErr) || routeErr.Code != "NO_HEALTHY_CHANNEL" {
		t.Fatalf("invalid legacy binding was eligible: %v", err)
	}
	if _, err := verifyChannelBinding(ctx, store, cfg, nil, ch.ID, b.ID); !errors.Is(err, errChannelEndpoint) {
		t.Fatalf("stored probe target was accepted: %v", err)
	}
}

func TestChannelAdminChecksRejectCrossOriginRedirects(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected outgoing request to a second origin")
	}))
	defer other.Close()
	origin := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer origin.Close()
	ctx, client := t.Context(), origin.Client()
	if err := runModalProbe(ctx, client, origin.URL, "fixture", "gemini", ChannelModelBinding{Modality: "image"}); err == nil {
		t.Error("binding check followed redirect")
	}
	if _, err := fetchUpstreamChannelModels(ctx, client, "anthropic", origin.URL, "fixture"); err == nil {
		t.Error("model discovery followed redirect")
	}
	if _, _, err := doJSONGet(ctx, client, origin.URL, map[string]string{"Authorization": "Bearer fixture"}); err == nil {
		t.Error("quota query followed redirect")
	}
}
