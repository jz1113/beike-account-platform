package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image/color"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func TestJdVisualAssetsHybridMediaAndPersonaHandlers(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewWithConfig(store.Config{
		DBPath:  filepath.Join(dir, "test.db"),
		DataDir: filepath.Join(dir, "uploads"),
	})
	if err != nil {
		t.Fatalf("NewWithConfig failed: %v", err)
	}
	defer st.Close()
	srv := New(st, "test-jwt-secret", dir)

	// 1. 先插入一条纯文本摄影剧本
	recipeMeta, _ := json.Marshal(map[string]any{
		"recipe_id":       "rcp_hybrid_01",
		"title":           "咖啡馆冬日测试剧本",
		"category_domain": "apparel_outerwear",
		"presence_mode":   "with_person",
		"season_tag":      "winter",
		"gender":          "male",
		"recipe":          map[string]any{"shots": []any{}},
	})
	if _, _, err := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{{
		AssetUID:    "recipe:rcp_hybrid_01",
		AssetKind:   model.JdVisualAssetKindSceneRecipe,
		Slot:        "RECIPE",
		ProductMode: "wearable",
		Gender:      "male",
		MetaJSON:    string(recipeMeta),
		Enabled:     true,
	}}); err != nil {
		t.Fatalf("seed recipe failed: %v", err)
	}

	// 2. 通过 import-media 绑定空镜母版与 4 单镜
	gridRaw := makeSyntheticTestJPEG(t, 400, 534, color.RGBA{R: 170, G: 160, B: 145, A: 255})
	panelRaw := makeSyntheticTestJPEG(t, 200, 267, color.RGBA{R: 160, G: 150, B: 140, A: 255})
	gridSum := sha256.Sum256(gridRaw)
	gridSha := hex.EncodeToString(gridSum[:])

	buildMediaReq := func() *http.Request {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("assetUid", "recipe:rcp_hybrid_01")
		_ = mw.WriteField("gridSha256", gridSha)
		_ = mw.WriteField("cleanMethod", "api_grid_16px_gutter")
		_ = mw.WriteField("gutterPx", "16")
		gw, _ := mw.CreateFormFile("grid", "scene_grid.jpg")
		_, _ = gw.Write(gridRaw)
		for i := 1; i <= 4; i++ {
			pw, _ := mw.CreateFormFile("panel_"+string(rune('0'+i)), "scene_0"+string(rune('0'+i))+".jpg")
			_, _ = pw.Write(panelRaw)
		}
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/visual-assets/scene-recipes/import-media", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		return req
	}

	rec1 := httptest.NewRecorder()
	srv.handleImportJdSceneRecipeMedia(rec1, buildMediaReq())
	if rec1.Code != http.StatusOK {
		t.Fatalf("import-media failed: code=%d body=%s", rec1.Code, rec1.Body.String())
	}
	if !strings.Contains(rec1.Body.String(), `"skipped":false`) || !strings.Contains(rec1.Body.String(), "scene_grid.jpg") {
		t.Fatalf("unexpected import-media body: %s", rec1.Body.String())
	}

	// 相同 SHA-256 二次提交应自动幂等跳过
	rec2 := httptest.NewRecorder()
	srv.handleImportJdSceneRecipeMedia(rec2, buildMediaReq())
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), `"skipped":true`) {
		t.Fatalf("expected skipped=true on repeat sha256, got code=%d body=%s", rec2.Code, rec2.Body.String())
	}

	// 3. 通过 personas/import 导入 16:9 虚拟人物多视图
	personaRaw := makeSyntheticTestJPEG(t, 640, 360, color.RGBA{R: 250, G: 250, B: 250, A: 255})
	buildPersonaReq := func() *http.Request {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("assetUid", "persona:MV-M-TEST-01")
		_ = mw.WriteField("title", "测试冬季男博主")
		_ = mw.WriteField("gender", "男")
		_ = mw.WriteField("seasonTags", "winter,spring_autumn")
		_ = mw.WriteField("styleClusters", "cafe_daily,urban_minimal")
		_ = mw.WriteField("baseOutfitCn", "纯素深炭灰针织衫、黑阔腿裤、黑皮鞋")
		pw, _ := mw.CreateFormFile("image", "persona.jpg")
		_, _ = pw.Write(personaRaw)
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/visual-assets/personas/import", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		return req
	}

	prec1 := httptest.NewRecorder()
	srv.handleImportJdVisualPersona(prec1, buildPersonaReq())
	if prec1.Code != http.StatusOK || !strings.Contains(prec1.Body.String(), `"skipped":false`) {
		t.Fatalf("personas/import failed: code=%d body=%s", prec1.Code, prec1.Body.String())
	}
	prec2 := httptest.NewRecorder()
	srv.handleImportJdVisualPersona(prec2, buildPersonaReq())
	if prec2.Code != http.StatusOK || !strings.Contains(prec2.Body.String(), `"skipped":true`) {
		t.Fatalf("expected persona sha256 skipped=true, got code=%d body=%s", prec2.Code, prec2.Body.String())
	}

	// 验证快照已同步更新，包含空镜剧本 + 16:9 人物
	rawSnap, err := os.ReadFile(st.JdSceneRecipesSnapshotPath())
	if err != nil {
		t.Fatalf("read lite snapshot failed: %v", err)
	}
	var snap model.JdVisualAssetSnapshot
	if err := json.Unmarshal(rawSnap, &snap); err != nil {
		t.Fatalf("unmarshal lite snapshot failed: %v", err)
	}
	if len(snap.SceneRecipes) != 1 || !snap.SceneRecipes[0].HasEmptyScene || len(snap.SceneRecipes[0].EmptyPanelPaths) != 4 {
		t.Fatalf("snapshot recipe empty media missing: %+v", snap.SceneRecipes)
	}
	if len(snap.PersonaCards) != 1 || snap.PersonaCards[0]["asset_uid"] != "persona:MV-M-TEST-01" {
		t.Fatalf("snapshot persona missing: %+v", snap.PersonaCards)
	}
}
