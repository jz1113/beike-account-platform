package system

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type falDirectoryTransport func(*http.Request) (*http.Response, error)

func (f falDirectoryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestComflyFalConnectionTestChecksRelayCredentialWithoutSubmitting(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		upstream, want int
	}{
		{"accepted", `{"data":[]}`, http.StatusOK, http.StatusOK},
		{"invalid key", `{"error":{"code":"invalid_api_key","message":"Invalid API key"}}`, http.StatusUnauthorized, http.StatusUnauthorized},
		{"invalid response", `{}`, http.StatusOK, http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const key = "relay-test-token"
			calls := 0
			client := &http.Client{Transport: falDirectoryTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodGet || r.URL.String() != "https://ai.comfly.org/v1/models" ||
					r.Header.Get("Authorization") != "Bearer "+key {
					t.Fatalf("unexpected credential probe: %s %s", r.Method, r.URL)
				}
				reply := httptest.NewRecorder()
				reply.WriteHeader(tc.upstream)
				_, _ = fmt.Fprint(reply, tc.response)
				return reply.Result(), nil
			})}
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			status, body := fetchModelCatalog(req.Context(), config.Config{Root: repoRoot(t)}, req, map[string]any{
				"baseUrl": "https://ai.comfly.org/fal", "providerType": "fal", "apiKey": key, "isPing": true,
			}, client)
			verified := tc.want == http.StatusOK
			if calls != 1 || status != tc.want || body["success"] != verified || (body["credentialVerified"] == true) != verified {
				t.Fatalf("probe returned status=%d calls=%d body=%#v", status, calls, body)
			}
		})
	}
}

func TestComflyFalCatalogKeepsSupportedVideoModels(t *testing.T) {
	releases := []struct {
		model, path string
		modes       []string
	}{
		{gateway.Seedance25FlashModel, "bytedance/seedance-2.5/flash", []string{"/text-to-video", "/image-to-video", "/reference-to-video"}},
		{"kling-4.0", "kling/v4", []string{"/text-to-video", "/image-to-video", "/reference-to-video", "/video-to-video/edit"}},
		{"gemini-omni-1.2-flash", "google/gemini-omni-flash/v1.2", []string{"/text-to-video", "/image-to-video", "/reference-to-video", "/edit", "/extend"}},
		{"minimax-h3-max", "minimax/h3-max", []string{"/text-to-video", "/image-to-video", "/reference-to-video"}},
		{"wan3.0-video", "alibaba/wan-3.0", []string{"/text-to-video", "/image-to-video", "/reference-to-video"}},
		{"wan3.0-video-prime", "alibaba/wan-3.0-prime", []string{"/text-to-video", "/image-to-video", "/reference-to-video"}},
	}
	page := falExplorePage{Page: 1, Pages: 1}
	for _, release := range releases {
		for _, mode := range release.modes {
			item := falExploreItem{ID: release.path + mode, Title: release.model, Category: "image-to-video"}
			item.Group.Key = release.path
			page.Items = append(page.Items, item)
		}
	}
	page.Total = len(page.Items)
	client := &http.Client{Transport: falDirectoryTransport(func(r *http.Request) (*http.Response, error) {
		if !strings.HasPrefix(r.URL.String(), gateway.FalDirectoryURL+"?") || r.Header.Get("Authorization") != "" {
			t.Fatalf("directory request used an unexpected destination or credentials: %s", r.URL)
		}
		reply := httptest.NewRecorder()
		_ = json.NewEncoder(reply).Encode(page)
		return reply.Result(), nil
	})}
	status, response := fetchFalCatalog(context.Background(), "", client, false)
	models, ok := response["models"].([]catalogModel)
	if status != http.StatusOK || !ok {
		t.Fatalf("invalid relay catalog: %d %#v", status, response)
	}
	for _, release := range releases {
		if !slices.ContainsFunc(models, func(model catalogModel) bool { return model.ID == release.model && model.IsVideo }) {
			t.Errorf("relay catalog omitted %s (%s)", release.model, release.path)
		}
	}
}

func TestFalDirectoryGroupsOfficialModelsAcrossPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.URL.Query().Get("limit") != "500" {
			t.Errorf("unexpected directory request: %s", r.URL)
		}
		switch r.URL.Query().Get("page") {
		case "1":
			fmt.Fprint(w, `{"page":1,"pages":2,"total":4,"items":[
				{"id":"google/omni/edit","title":"Gemini Omni Flash Edit","modelLab":"Google","group":{"key":"gemini-omni","label":"Edit"}},
				{"id":"google/omni/v1.2/text-to-video","title":"Gemini Omni Flash 1.2","modelLab":"Google","group":{"key":"gemini-omni-12","label":"Text to Video"}}]}`)
		case "2":
			fmt.Fprint(w, `{"page":2,"pages":2,"total":4,"items":[
				{"id":"google/omni/text-to-video","title":"Gemini Omni Flash Text to Video","modelLab":"Google","group":{"key":"gemini-omni","label":"Text to Video"}},
				{"id":"some-lab/other","title":"Other","category":"text-to-video"}]}`)
		default:
			t.Errorf("unexpected directory page %s", r.URL)
		}
	}))
	defer server.Close()

	models, err := readFalDirectory(context.Background(), server.Client(), server.URL)
	expected := []falDirectoryModel{
		{ID: "group:gemini-omni", Name: "Gemini Omni Flash", Lab: "Google", Endpoints: []falDirectoryEndpoint{
			{ID: "google/omni/edit", Label: "Edit"},
			{ID: "google/omni/text-to-video", Label: "Text to Video"},
		}},
		{ID: "group:gemini-omni-12", Name: "Gemini Omni Flash 1.2", Lab: "Google", Endpoints: []falDirectoryEndpoint{
			{ID: "google/omni/v1.2/text-to-video", Label: "Text to Video"},
		}},
		{ID: "title:some-lab|other", Name: "Other", Endpoints: []falDirectoryEndpoint{
			{ID: "some-lab/other", Label: "Other", Category: "text-to-video"},
		}},
	}
	if err != nil || !reflect.DeepEqual(models, expected) {
		t.Fatalf("got %#v, err %v", models, err)
	}
}

func TestFalDirectoryUsesOfficialTitleAndFamilyWithoutInferringModes(t *testing.T) {
	items := []falExploreItem{
		{ID: "fal-ai/longcat-image", Title: "Longcat Image"},
		{ID: "fal-ai/longcat-image/edit", Title: "Longcat Image"},
		{ID: "different/longcat", Title: "Longcat Image"},
		{ID: "alibaba/wan3/reference", Title: "Wan 3.0", ModelFamily: "Wan 3.0"},
		{ID: "alibaba/wan3/text", Title: "Wan Text to Video", ModelFamily: "Wan 3.0"},
	}
	items[3].Group.Key = "Wan30"
	items[4].Group.Key = "Wan30"
	models := groupFalDirectory(items)
	if len(models) != 3 || len(models[0].Endpoints) != 1 || len(models[1].Endpoints) != 2 || models[2].Name != "Wan 3.0" {
		t.Fatalf("unexpected directory: %#v", models)
	}
}

func TestFalDirectoryExposesOnlyCompleteRetainedDrawingRoutes(t *testing.T) {
	items := []falExploreItem{
		{ID: "google/nano-banana-2.1", Title: "Nano Banana 2.1"},
		{ID: "google/nano-banana-2.1/edit", Title: "Nano Banana 2.1 Edit"},
		{ID: "fal-ai/nano-banana-pro", Title: "Nano Banana Pro"},
		{ID: "alibaba/qwen-image-3/text-to-image", Title: "Qwen Image 3"},
		{ID: "alibaba/qwen-image-3/edit", Title: "Qwen Image 3 Edit"},
		{ID: "openai/gpt-image-2.6/sunburst/text-to-image", Title: "GPT Image 2.6"},
		{ID: "openai/gpt-image-2.6/sunburst/edit", Title: "GPT Image 2.6"},
		{ID: "openai/gpt-image-2.6/flare/text-to-image", Title: "GPT Image 2.6"},
		{ID: "openai/gpt-image-2.6/flare/edit", Title: "GPT Image 2.6"},
	}
	for i, group := range []string{"banana21", "banana21", "banana-pro", "qwen3", "qwen3", "gpt-26", "gpt-26", "gpt-26", "gpt-26"} {
		items[i].Group.Key = group
	}
	ready := map[string][]string{}
	for _, model := range groupFalDirectory(items) {
		if len(model.ImageModelIDs) != 0 {
			ready[model.ID] = model.ImageModelIDs
		}
	}
	expected := map[string][]string{
		"group:banana21": {"gemini-nano-banana-2.1"},
		"group:qwen3":    {"qwen-image-3"},
		"group:gpt-26":   {"gpt-image-2.6-sunburst", "gpt-image-2.6-flare"},
	}
	if !reflect.DeepEqual(ready, expected) {
		t.Fatalf("unexpected drawing routes: %#v", ready)
	}
}

func TestFalDirectoryRejectsIncompleteOrDuplicatePages(t *testing.T) {
	for _, test := range []struct {
		name, secondID string
		total          int
	}{
		{"duplicate", "lab/model", 2},
		{"incomplete", "lab/other", 3},
		{"invalid ID", "lab/../model", 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page, id := 1, "lab/model"
				if r.URL.Query().Get("page") == "2" {
					page, id = 2, test.secondID
				}
				_ = json.NewEncoder(w).Encode(falExplorePage{
					Page: page, Pages: 2, Total: test.total, Items: []falExploreItem{{ID: id}},
				})
			}))
			defer server.Close()
			if _, err := readFalDirectory(context.Background(), server.Client(), server.URL); err == nil {
				t.Fatal("expected invalid directory to fail")
			}
		})
	}
}
