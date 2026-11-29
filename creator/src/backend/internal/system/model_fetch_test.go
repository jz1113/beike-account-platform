package system

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
)

func TestModelFetchUsesApprovedFallback(t *testing.T) {
	status, body := fetchModelCatalog(context.Background(), config.Config{Root: repoRoot(t)}, httptest.NewRequest(http.MethodPost, "/", nil), map[string]any{}, nil)
	models, _ := body["models"].([]catalogModel)
	if status != http.StatusOK || body["isFallback"] != true || !containsModel(models, "gpt-image-2") {
		t.Fatalf("status %d count %v", status, body["count"])
	}
	status, body = fetchModelCatalog(context.Background(), config.Config{Root: repoRoot(t)}, httptest.NewRequest(http.MethodPost, "/", nil), map[string]any{"provider": "openai"}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("openai %d %#v", status, body["error"])
	}
}

func TestSandAICatalogRequiresDedicatedKey(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("x-custom-api-key", "another-provider-key")
	cfg := config.Config{Root: repoRoot(t)}
	status, body := fetchModelCatalog(context.Background(), cfg, req, map[string]any{
		"providerType": "sandai", "baseUrl": gateway.SandAIBaseURL,
	}, nil)
	if status != http.StatusBadRequest || body["success"] != false {
		t.Fatalf("Sand AI discovery accepted an inherited key: %#v", body)
	}
	fallback := selectableCatalogModels(cfg.Root)
	sand, ok := selectableCatalogModel(cfg.Root, gateway.SandVideoModel)
	if !ok || !sand.IsVideo || sand.Provider != "Sand AI" || containsModel(fallback, sand.ID) {
		t.Fatalf("unexpected Sand AI default catalog placement: %#v", sand)
	}
}

func TestModelFetchPreservesCustomGatewayModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("request %s", r.URL.String())
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-image-2.6-sunburst"},{"id":"claude-fable-5-1"},{"id":"grok-4.6"},{"id":"viduq3"},{"id":"omni_flash-10s"},{"id":"google/gemini-omni-1.1-flash"},{"id":"not-approved"}]}`))
	}))
	defer server.Close()
	status, body := fetchModelCatalog(context.Background(), config.Config{Root: repoRoot(t)}, httptest.NewRequest(http.MethodPost, "/", nil), map[string]any{"baseUrl": server.URL, "apiKey": "key"}, server.Client())
	models, _ := body["models"].([]catalogModel)
	if status != http.StatusOK || len(models) != 5 {
		t.Fatalf("status %d models %#v", status, body["models"])
	}
	if containsModel(models, "omni_flash-10s") || containsModel(models, "google/gemini-omni-1.1-flash") {
		t.Fatalf("retired gateway route was discovered: %#v", models)
	}
	if !containsModel(models, "claude-fable-5-1") || !containsModel(models, "not-approved") || !containsModel(models, "grok-4.6") {
		t.Fatalf("missing custom gateway models: %#v", models)
	}
}

func TestMetasoCatalogUsesAuthenticatedCompatibilityPath(t *testing.T) {
	for _, catalogPath := range []string{"", "/v1/models", "/api/openai/v1/models"} {
		for _, upstreamStatus := range []int{http.StatusOK, http.StatusUnauthorized} {
			client := &http.Client{Transport: falDirectoryTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.String() != "https://metaso.cn/api/openai/v1/models" ||
					r.Header.Get("Authorization") != "Bearer fixture-metaso-key" {
					t.Fatalf("unexpected catalog request %s %s", r.Method, r.URL)
				}
				body := `{"object":"list","data":[{"id":"MiniMax-H3"}]}`
				if upstreamStatus == http.StatusUnauthorized {
					body = `{"message":"invalid api key"}`
				}
				return &http.Response{StatusCode: upstreamStatus, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			req := httptest.NewRequest(http.MethodPost, "/api/system/models/fetch", nil)
			status, body := fetchModelCatalog(t.Context(), config.Config{Root: repoRoot(t)}, req, map[string]any{
				"providerType": "custom", "baseUrl": "https://metaso.cn/api/minimax/v2",
				"apiKey": "fixture-metaso-key", "catalogPath": catalogPath, "isPing": true, "strict": true,
			}, client)
			if status != upstreamStatus || body["success"] != (upstreamStatus == http.StatusOK) {
				t.Fatalf("catalog path %q status %d: %#v", catalogPath, status, body)
			}
		}
	}
}

func TestDiscoveredImageModelsKeepCatalogOrderFirstAndCustomVariants(t *testing.T) {
	models := discoveredModels(repoRoot(t), []any{
		"grok-4.2-image", "nano-banana-pro", "gemini-nano-banana-2.1",
		"gemini-3.1-flash-image-preview", "gpt-image-2-all", "doubao-seedream-5-0-260128",
		"gpt-image-2.6-flare-2k", "gpt-image-2", "gpt-image-2.5-sunburst-4k",
		"gpt-image-2.5-flare", "gpt-image-2.6-sunburst",
	})
	var ids []string
	for _, model := range models {
		ids = append(ids, model.ID)
	}
	want := []string{
		"gpt-image-2.6-sunburst", "gpt-image-2.5-flare", "gpt-image-2", "gemini-nano-banana-2.1",
		"grok-4.2-image", "doubao-seedream-5-0-260128", "gpt-image-2.6-flare-2k", "gpt-image-2.5-sunburst-4k",
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("discovered image models = %v, want %v", ids, want)
	}
}

func TestModelFetchKeepsPrefixedGatewayID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/paas/v4/models" {
			t.Errorf("unexpected model directory %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"vendor/gpt-image-2"},{"id":"custom/not-approved"}]}`))
	}))
	defer server.Close()
	status, body := fetchModelCatalog(context.Background(), config.Config{Root: repoRoot(t)}, httptest.NewRequest(http.MethodPost, "/", nil), map[string]any{"provider": "openai", "baseUrl": server.URL + "/api/paas/v4", "apiKey": "key"}, server.Client())
	models, _ := body["models"].([]map[string]any)
	if status != http.StatusOK || len(models) != 2 || models[0]["id"] != "vendor/gpt-image-2" || models[1]["id"] != "custom/not-approved" {
		t.Fatalf("status %d models %#v", status, body["models"])
	}
}

func containsModel(models []catalogModel, id string) bool {
	for _, model := range models {
		if model.ID == id {
			return true
		}
	}
	return false
}

func TestModelCatalogScopesFallbackCredentialToConfiguredGateway(t *testing.T) {
	auth := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth <- r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-image-2"}]}`))
	}))
	defer server.Close()
	t.Setenv("AI_DRAWING_BASE_URL", server.URL+"/default/v1")
	t.Setenv("AI_DRAWING_API_KEY", "server-fallback")
	cfg := config.Config{Root: repoRoot(t)}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	status, body := fetchModelCatalog(context.Background(), cfg, req, map[string]any{"baseUrl": server.URL + "/custom", "isPing": true}, server.Client())
	if status != http.StatusBadRequest || body["success"] != false || len(auth) != 0 {
		t.Fatalf("custom address without a key must not contact upstream: status=%d calls=%d", status, len(auth))
	}
	status, body = fetchModelCatalog(context.Background(), cfg, req, map[string]any{"baseUrl": server.URL + "/default"}, server.Client())
	if status != http.StatusOK || body["isFallback"] != true || len(auth) != 0 {
		t.Fatalf("default address must not fall back to .env AI_DRAWING_API_KEY: status=%d calls=%d body=%#v", status, len(auth), body)
	}
	status, _ = fetchModelCatalog(context.Background(), cfg, req, map[string]any{"baseUrl": server.URL + "/custom", "apiKey": "saved-channel"}, server.Client())
	if status != http.StatusOK || len(auth) != 1 || <-auth != "Bearer saved-channel" {
		t.Fatalf("custom address did not use its explicit credential: status=%d calls=%d", status, len(auth))
	}
}

func TestCatalogProbeRequiresItsOwnBaseAndCredential(t *testing.T) {
	client := &http.Client{Transport: falDirectoryTransport(func(r *http.Request) (*http.Response, error) {
		t.Errorf("invalid probe reached upstream host %s", r.URL.Hostname())
		return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	req := httptest.NewRequest(http.MethodPost, "/api/system/models/fetch", nil)
	req.Header.Set("x-custom-base-url", "https://global.example")
	req.Header.Set("x-custom-api-key", "global-fixture")
	for _, payload := range []map[string]any{
		{"provider": "openai", "baseUrl": " ", "apiKey": "channel-fixture", "isPing": true},
		{"providerType": "custom", "apiKey": "channel-fixture", "isPing": true},
		{"providerType": "custom", "baseUrl": "https://channel.example", "isPing": true},
		{"providerType": "custom", "baseUrl": "https://channel.example?x=1", "apiKey": "channel-fixture", "isPing": true},
	} {
		status, body := fetchModelCatalog(t.Context(), config.Config{Root: repoRoot(t)}, req, payload, client)
		if status != http.StatusBadRequest || body["success"] != false {
			t.Fatalf("expected invalid probe rejection, got %d", status)
		}
	}
}

func TestCatalogProbeRejectsRedirectToAnotherOrigin(t *testing.T) {
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("catalog probe contacted a different origin")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer foreign.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer channel-fixture" {
			t.Error("catalog probe did not use the selected credential")
		}
		switch r.URL.Path {
		case "/allowed/v1/models":
			http.Redirect(w, r, "/same-origin", http.StatusTemporaryRedirect)
		case "/same-origin":
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-image-2"}]}`))
		default:
			http.Redirect(w, r, foreign.URL, http.StatusTemporaryRedirect)
		}
	}))
	defer origin.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/system/models/fetch", nil)
	probe := func(path string, expectedSuccess bool) {
		status, body := fetchModelCatalog(t.Context(), config.Config{Root: repoRoot(t)}, req, map[string]any{
			"baseUrl": origin.URL + path, "apiKey": "channel-fixture", "isPing": true, "strict": true,
		}, origin.Client())
		if (status == http.StatusOK) != expectedSuccess || body["success"] != expectedSuccess {
			t.Fatalf("probe %s returned status %d", path, status)
		}
	}
	probe("/allowed", true)
	probe("/denied", false)
}

func TestCatalogProtocolExplicitOverridePrecedesHost(t *testing.T) {
	if got := catalogNativeProtocol(map[string]any{"catalogProtocol": "openai", "providerType": "gemini"}, "https://generativelanguage.googleapis.com"); got != "" {
		t.Fatalf("explicit compatible catalog ignored: %s", got)
	}
	if got := catalogNativeProtocol(map[string]any{"catalogProtocol": "anthropic", "providerType": "openai"}, "https://relay.example"); got != "anthropic" {
		t.Fatalf("explicit native catalog ignored: %s", got)
	}
}

func TestNativeGeminiCatalogAuthenticatesAndPaginates(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/proxy/v1beta/models" || r.Header.Get("x-goog-api-key") != "test-native-key" || r.Header.Get("Authorization") != "" || r.URL.Query().Get("key") != "" {
			t.Errorf("unexpected request: %s headers=%v", r.URL, r.Header)
		}
		if calls == 1 {
			fmt.Fprint(w, `{"models":[{"name":"models/gemini-4-argon","displayName":"Gemini 4 Argon"}],"nextPageToken":"next"}`)
			return
		}
		if r.URL.Query().Get("pageToken") != "next" {
			t.Error("missing page token")
		}
		fmt.Fprint(w, `{"models":[{"name":"models/gemini-3.8-flash"}]}`)
	}))
	defer server.Close()
	list, status, _, message := readNativeCatalog(context.Background(), server.Client(), server.URL+"/proxy/v1", "", "test-native-key", "gemini")
	if status != 200 || message != "" || calls != 2 || len(list) != 2 || list[0].(map[string]any)["id"] != "gemini-4-argon" {
		t.Fatalf("status=%d calls=%d list=%v error=%s", status, calls, list, message)
	}
}

func TestNativeAnthropicCatalogAuthenticatesAndStopsRepeatedPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("x-api-key") != "test-native-key" || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request %s %v", r.URL, r.Header)
		}
		fmt.Fprint(w, `{"data":[{"id":"claude-haiku-5-5"}],"has_more":true,"last_id":"same"}`)
	}))
	defer server.Close()
	_, status, _, message := readNativeCatalog(context.Background(), server.Client(), server.URL+"/v1", "", "test-native-key", "anthropic")
	if status != 502 || !strings.Contains(message, "分页未前进") {
		t.Fatalf("%d %s", status, message)
	}
}

func TestNativeCatalogDoesNotForwardCredentialsOnRedirect(t *testing.T) {
	received := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { received = true }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer server.Close()
	_, _, _, message := readNativeCatalog(context.Background(), server.Client(), server.URL, "", "test-native-key", "anthropic")
	if received || message == "" {
		t.Fatalf("credential redirect followed=%v error=%s", received, message)
	}
}

func TestNativeConnectionProbeUsesSelectedProtocol(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-4-argon:generateContent" || r.Header.Get("x-goog-api-key") != "test-native-key" {
			t.Errorf("unexpected probe %s %v", r.URL, r.Header)
		}
		fmt.Fprint(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"PONG"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":1,"candidatesTokenCount":1,"totalTokenCount":2}}`)
	}))
	defer server.Close()
	status, body := probeChat(context.Background(), server.Client(), server.URL, "test-native-key", "gemini-4-argon")
	if status != 200 || body["success"] != true || body["textProtocol"] != "gemini" {
		t.Fatalf("%d %v", status, body)
	}
	if gateway.TextProtocolForBase(gateway.WithTextProtocol(context.Background(), "openai"), "gemini-4-argon", "") != "openai" {
		t.Fatal("explicit compatible protocol ignored")
	}
}

func TestParseDefaultGroupPrices(t *testing.T) {
	prices := parseDefaultGroupPrices(map[string]any{
		"group_ratio": map[string]any{"default": 1.0},
		"data": []any{
			map[string]any{
				"model_name": "GPT-4o", "quota_type": float64(0), "model_ratio": 2.0, "completion_ratio": 3.0,
				"enable_groups": []any{"default"},
			},
			map[string]any{
				"model_name": "skip", "quota_type": float64(1), "model_ratio": 1.0, "completion_ratio": 1.0,
				"enable_groups": []any{"default"},
			},
		},
	})
	got := prices["gpt-4o"]
	if got.PromptPer1k != 0.004 || got.CompletionPer1k != 0.012 {
		t.Fatalf("prices %#v", prices)
	}
	if _, ok := prices["skip"]; ok {
		t.Fatal("非默认计费类型不应进入报价")
	}
}

func TestFetchModelCatalogPreservesUpstreamErrorCodeOn503(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		switch r.URL.Path {
		case "/auth-unavailable/v1/models":
			_, _ = w.Write([]byte(`{"error":"authentication_unavailable","message":"Authentication service is temporarily unavailable. Please retry."}`))
		case "/arbitrary/v1/models":
			_, _ = w.Write([]byte(`{"error":"上游临时维护中，请稍后再试"}`))
		}
	}))
	defer server.Close()
	cfg := config.Config{}
	req := httptest.NewRequest(http.MethodPost, "/api/system/models/fetch", nil)

	status, body := fetchModelCatalog(context.Background(), cfg, req, map[string]any{
		"providerType": "openai",
		"baseUrl":      server.URL + "/auth-unavailable",
		"apiKey":       "sk-test",
		"isPing":       true,
		"strict":       true,
	}, server.Client())
	if status != http.StatusServiceUnavailable || body["code"] != "authentication_unavailable" || body["gatewayStatus"] != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 authentication_unavailable, got status=%d body=%#v", status, body)
	}

	status, body = fetchModelCatalog(context.Background(), cfg, req, map[string]any{
		"providerType": "anthropic",
		"baseUrl":      server.URL + "/auth-unavailable",
		"apiKey":       "sk-test",
		"isPing":       true,
		"strict":       true,
	}, server.Client())
	if status != http.StatusServiceUnavailable || body["code"] != "authentication_unavailable" {
		t.Fatalf("native 503 lost code: status=%d body=%#v", status, body)
	}

	status, body = fetchModelCatalog(context.Background(), cfg, req, map[string]any{
		"providerType": "openai",
		"baseUrl":      server.URL + "/arbitrary",
		"apiKey":       "sk-test",
		"isPing":       true,
		"strict":       true,
	}, server.Client())
	if status != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", status)
	}
	if _, hasCode := body["code"]; hasCode {
		t.Fatalf("arbitrary free-text error must not be promoted to error code: %#v", body)
	}
}

func TestFetchModelCatalogHonorsCustomCatalogPathAndRejectsInvalidPaths(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/studio/ai/v1/model-catalog", "/v1/model-catalog":
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.4"}]}`))
		case "/proxy/v1/custom-models":
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-haiku-5-5"}]}`))
		case "/fallback/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-5.4"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not_found"}`))
		}
	}))
	defer server.Close()
	cfg := config.Config{Root: "../../../../"}
	req := httptest.NewRequest(http.MethodPost, "/api/system/models/fetch", nil)

	// Subpath base + custom catalogPath.
	paths = nil
	status, body := fetchModelCatalog(context.Background(), cfg, req, map[string]any{
		"providerType": "openai",
		"baseUrl":      server.URL + "/api/studio/ai",
		"apiKey":       "sk-test",
		"catalogPath":  "/v1/model-catalog",
		"strict":       true,
	}, server.Client())
	if status != http.StatusOK || body["success"] != true || len(paths) != 1 || paths[0] != "/api/studio/ai/v1/model-catalog" {
		t.Fatalf("custom subpath catalog failed: status=%d paths=%v body=%#v", status, paths, body)
	}

	// /v1 base + /v1/model-catalog avoids duplicated /v1/v1 prefix.
	paths = nil
	status, _ = fetchModelCatalog(context.Background(), cfg, req, map[string]any{
		"providerType": "openai",
		"baseUrl":      server.URL + "/v1",
		"apiKey":       "sk-test",
		"catalogPath":  "v1/model-catalog",
		"strict":       true,
	}, server.Client())
	if status != http.StatusOK || len(paths) != 1 || paths[0] != "/v1/model-catalog" {
		t.Fatalf("v1 overlap deduplication failed: status=%d paths=%v", status, paths)
	}

	// Explicit default path (/v1/models) preserves /models fallback for OpenAI relays.
	paths = nil
	status, _ = fetchModelCatalog(context.Background(), cfg, req, map[string]any{
		"provider":     "openai",
		"providerType": "openai",
		"baseUrl":      server.URL + "/fallback",
		"apiKey":       "sk-test",
		"catalogPath":  "/v1/models",
		"strict":       true,
	}, server.Client())
	if status != http.StatusOK || len(paths) != 2 || paths[0] != "/fallback/v1/models" || paths[1] != "/fallback/models" {
		t.Fatalf("default catalogPath broke /models fallback: status=%d paths=%v", status, paths)
	}

	// Non-default custom path must not silently fall back to /models on 404.
	paths = nil
	status, _ = fetchModelCatalog(context.Background(), cfg, req, map[string]any{
		"provider":     "openai",
		"providerType": "openai",
		"baseUrl":      server.URL + "/fallback",
		"apiKey":       "sk-test",
		"catalogPath":  "/v1/missing-catalog",
		"strict":       true,
	}, server.Client())
	if status != http.StatusNotFound || len(paths) != 1 || paths[0] != "/fallback/v1/missing-catalog" {
		t.Fatalf("custom catalogPath fell back unexpectedly: status=%d paths=%v", status, paths)
	}

	// Native protocol with custom catalogPath.
	paths = nil
	status, _ = fetchModelCatalog(context.Background(), cfg, req, map[string]any{
		"providerType":    "anthropic",
		"catalogProtocol": "anthropic",
		"baseUrl":         server.URL + "/proxy/v1",
		"apiKey":          "sk-test",
		"catalogPath":     "/v1/custom-models",
		"strict":          true,
	}, server.Client())
	if status != http.StatusOK || len(paths) != 1 || paths[0] != "/proxy/v1/custom-models" {
		t.Fatalf("native custom catalog failed: status=%d paths=%v", status, paths)
	}

	// Malformed or cross-origin catalogPath values are rejected before dialing.
	paths = nil
	for _, bad := range []any{123, "https://evil.example/models", "//evil.example/models", "/v1/models?x=1", "/../secret", `/v1\models`, "user@evil/models"} {
		badStatus, _ := fetchModelCatalog(context.Background(), cfg, req, map[string]any{
			"providerType": "openai",
			"baseUrl":      server.URL,
			"apiKey":       "sk-test",
			"catalogPath":  bad,
			"strict":       true,
		}, server.Client())
		if badStatus != http.StatusBadRequest {
			t.Fatalf("unsafe catalogPath %#v returned status %d instead of 400", bad, badStatus)
		}
	}
	if len(paths) != 0 {
		t.Fatalf("invalid catalogPath contacted upstream: %v", paths)
	}
}

func TestRecentModelsPreserveOnlyIDsAdvertisedByEachGateway(t *testing.T) {
	root := repoRoot(t)
	for _, ids := range [][]any{
		{"openai/gpt-6.2-sol", "google/gemini-4-hydrogen", "seedream-v5.5"},
		{"gpt-6.1-sol", "google/gemini-4-neon", "doubao-seedream-5-5-261028", "doubao-seedance-2-5-flash-261115"},
	} {
		models := discoveredModels(root, ids)
		if len(models) != len(ids) {
			t.Fatalf("catalog grew beyond upstream IDs: %#v", models)
		}
		for _, id := range ids {
			if !containsModel(models, id.(string)) {
				t.Fatalf("missing exact upstream ID %v in %#v", id, models)
			}
		}
		for _, model := range models {
			if model.IsCustom || model.Category == "" {
				t.Fatalf("recent model has no curated capability: %#v", model)
			}
		}
	}
}
