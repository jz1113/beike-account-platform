package sales

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuiltinBgmRemainsPlayableWithoutPopulatingMaterialLibrary(t *testing.T) {
	mux := http.NewServeMux()
	cfg := setupStudioCatalogTestConfig(t)
	mux.HandleFunc("GET /api/sales/bgm/{id}", BuiltinBgmAudio())
	mux.HandleFunc("GET /api/sales/studio-assets", StudioAssets(cfg))

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/sales/bgm/bgm_french_lazy", nil))
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "audio/wav") || !strings.HasPrefix(rec.Body.String(), "RIFF") {
		t.Fatalf("expected valid WAV response: code=%d ct=%s", rec.Code, rec.Header().Get("Content-Type"))
	}

	miss := httptest.NewRecorder()
	mux.ServeHTTP(miss, httptest.NewRequest(http.MethodGet, "/api/sales/bgm/unknown", nil))
	if miss.Code != 404 {
		t.Fatalf("expected 404 for unknown bgm, got %d", miss.Code)
	}

	assetsRec := httptest.NewRecorder()
	mux.ServeHTTP(assetsRec, httptest.NewRequest(http.MethodGet, "/api/sales/studio-assets", nil))
	var catalog struct {
		Personas []studioPersona `json:"personas"`
		Scenes   []studioScene   `json:"scenes"`
		Actions  []studioAction  `json:"actions"`
		Voices   []studioVoice   `json:"voices"`
		Bgms     []studioBgm     `json:"bgms"`
	}
	if assetsRec.Code != 200 || json.Unmarshal(assetsRec.Body.Bytes(), &catalog) != nil {
		t.Fatalf("invalid material catalog: %d %s", assetsRec.Code, assetsRec.Body.String())
	}
	if catalog.Personas == nil || catalog.Scenes == nil || catalog.Actions == nil || catalog.Voices == nil || catalog.Bgms == nil ||
		len(catalog.Personas)+len(catalog.Scenes)+len(catalog.Actions)+len(catalog.Voices)+len(catalog.Bgms) != 0 {
		t.Fatalf("expected empty material library: %s", assetsRec.Body.String())
	}
}
