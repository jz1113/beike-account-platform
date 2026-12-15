package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func TestSanitizeFailedPanelIndicesAndSurgicalRepairDecision(t *testing.T) {
	got := sanitizeFailedPanelIndices([]int{0, 4, 2, 2, 9, -1})
	if len(got) != 2 || got[0] != 2 || got[1] != 4 {
		t.Fatalf("expected [2 4], got %v", got)
	}

	// 仅 1 格局部手部瑕疵且服装/颜色匹配正常 -> 触发单格精准补绘
	rep1 := JdClientQAReport{
		Verdict:            "WARN",
		GarmentMatch:       9,
		ColorAccuracy:      9,
		FailedPanelIndices: []int{4, 4, 99},
	}
	sel1 := selectPanelsForSurgicalRepair(rep1, 1)
	if len(sel1) != 1 || sel1[0] != 4 {
		t.Fatalf("expected repair panel [4], got %v", sel1)
	}

	// 超过单篇补绘上限（如 3 格异常）-> 拒绝单格补绘，走整组重抽
	rep2 := JdClientQAReport{
		Verdict:            "FAIL",
		GarmentMatch:       8,
		ColorAccuracy:      8,
		FailedPanelIndices: []int{1, 2, 3},
	}
	if sel2 := selectPanelsForSurgicalRepair(rep2, 1); len(sel2) != 0 {
		t.Fatalf("expected nil when failed panels exceed maxRepairs, got %v", sel2)
	}

	// 服装严重错版（garment_match < 6）-> 拒绝单格补绘，走整组换剧本重抽
	rep3 := JdClientQAReport{
		Verdict:            "FAIL",
		GarmentMatch:       4,
		ColorAccuracy:      9,
		FailedPanelIndices: []int{2},
	}
	if sel3 := selectPanelsForSurgicalRepair(rep3, 1); len(sel3) != 0 {
		t.Fatalf("expected nil when garment_match < 6, got %v", sel3)
	}
}

func TestHybridSceneAnchorMicroFilmGentleDamping(t *testing.T) {
	raw := makeSyntheticTestJPEG(t, 240, 320, color.RGBA{R: 130, G: 135, B: 145, A: 255})
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	dna := &RecipeColorDNA{
		ToneKey:  "warm_vivid",
		LumaMean: 0.68,
		WbRB:     0.22,
	}
	outFull, err := ApplyPhoneSensorMicroFilmWithOptions(src, SensorMicroFilmOptions{
		SensorPreset:      "iphone_overcast",
		ModelName:         "gpt-image-2",
		ColorDNA:          dna,
		HybridSceneAnchor: false,
	}, 0)
	if err != nil || len(outFull) < 500 {
		t.Fatalf("full soften failed: %v", err)
	}
	outHybrid, err := ApplyPhoneSensorMicroFilmWithOptions(src, SensorMicroFilmOptions{
		SensorPreset:      "iphone_overcast",
		ModelName:         "gpt-image-2",
		ColorDNA:          dna,
		HybridSceneAnchor: true,
	}, 0)
	if err != nil || len(outHybrid) < 500 {
		t.Fatalf("hybrid soften failed: %v", err)
	}
	// 实拍空镜锚定模式应比纯文本强校色保留更接近原图的中性 R-B 差值
	toRGBA := func(im image.Image) *image.RGBA {
		b := im.Bounds()
		dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				dst.Set(x-b.Min.X, y-b.Min.Y, im.At(x, y))
			}
		}
		return dst
	}
	imFull, _, _ := image.Decode(bytes.NewReader(outFull))
	imHybrid, _, _ := image.Decode(bytes.NewReader(outHybrid))
	statFull := measureRGBAStats(toRGBA(imFull))
	statHybrid := measureRGBAStats(toRGBA(imHybrid))
	if statHybrid.wbRB >= statFull.wbRB {
		t.Fatalf("expected hybrid scene anchor to apply gentler WB shift: hybrid_rb=%.4f full_rb=%.4f", statHybrid.wbRB, statFull.wbRB)
	}
}

func TestClientQAParsesFailedPanelIndices(t *testing.T) {
	mockVLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{
				"message": {
					"content": "{\"garment_match\":9,\"color_accuracy\":9,\"logo_fidelity\":8,\"realism_score\":9,\"face_consistency\":9,\"physics_clean\":6,\"grid_clean\":9,\"verdict\":\"WARN\",\"issues\":[\"图5右手手指轻微穿模吸管\"],\"failed_panel_indices\":[4,4,9],\"panel_issues\":{\"4\":\"右手手指贴近吸管穿模\"},\"summary\":\"仅第4格手部微瑕\"}"
				}
			}]
		}`))
	}))
	defer mockVLM.Close()

	dir := t.TempDir()
	st, err := store.NewWithConfig(store.Config{
		DBPath:  filepath.Join(dir, "test.db"),
		DataDir: filepath.Join(dir, "uploads"),
	})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MockQA",
		BaseURL:         mockVLM.URL,
		APIKey:          "sk-mock",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"glm-5.3-flash"},
		Priority:        100,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("CreateAiProviderSite failed: %v", err)
	}
	srv := New(st, "secret", dir)
	rep := srv.evaluateJdPostWithClientQA(
		context.Background(),
		model.JdSkuPoolItem{SkuName: "测试黑色排骨羽绒外套"},
		model.JdSkuMultiview{LogoFact: "左胸小标"},
		"",
		[]string{"data:image/jpeg;base64,AAAA", "data:image/jpeg;base64,BBBB", "data:image/jpeg;base64,CCCC", "data:image/jpeg;base64,DDDD"},
		"recipe:rcp_1",
		"glm-5.3-flash",
		"tester",
	)
	if rep.Verdict != "WARN" || len(rep.FailedPanelIndices) != 1 || rep.FailedPanelIndices[0] != 4 {
		t.Fatalf("expected WARN with FailedPanelIndices=[4], got %+v", rep)
	}
	if rep.PanelIssues["4"] == "" {
		t.Fatalf("expected panel_issues['4'] populated, got %+v", rep.PanelIssues)
	}
}

func TestHybridOrchestratorGoBridgeAssemblesThreeRefs(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewWithConfig(store.Config{
		DBPath:  filepath.Join(dir, "test.db"),
		DataDir: filepath.Join(dir, "uploads"),
	})
	if err != nil {
		t.Fatalf("store init failed: %v", err)
	}
	defer st.Close()

	// 写入真实有效的本地测试图片文件用于空镜与人物资产
	gridPath := filepath.Join(st.JdVisualAssetsDir(), "scene_recipe", "rcp_bridge_1", "scene_grid.jpg")
	panelPaths := make([]string, 4)
	_ = os.MkdirAll(filepath.Dir(gridPath), 0o755)
	_ = os.WriteFile(gridPath, makeSyntheticTestJPEG(t, 400, 534, color.RGBA{R: 150, G: 150, B: 150, A: 255}), 0o644)
	for i := 0; i < 4; i++ {
		pp := filepath.Join(filepath.Dir(gridPath), "scene_0"+string(rune('1'+i))+".jpg")
		_ = os.WriteFile(pp, makeSyntheticTestJPEG(t, 200, 267, color.RGBA{R: 150, G: 150, B: 150, A: 255}), 0o644)
		panelPaths[i] = pp
	}
	personaPath := filepath.Join(st.JdVisualAssetsDir(), "persona_card", "MV-M-BRIDGE.jpg")
	_ = os.MkdirAll(filepath.Dir(personaPath), 0o755)
	_ = os.WriteFile(personaPath, makeSyntheticTestJPEG(t, 640, 360, color.RGBA{R: 245, G: 245, B: 245, A: 255}), 0o644)

	shots := []map[string]any{
		{"shot_index": 1, "panel_pos": "左上", "shot_scale": "SEATED_MID", "framing": "坐姿中景", "camera_angle": "平视", "pose_and_hands": "身穿 {CORE_PRODUCT}", "expression_and_gaze": "自然平视", "background_slice": "窗边"},
		{"shot_index": 2, "panel_pos": "右上", "shot_scale": "CHEST_HALF", "framing": "胸肩近景", "camera_angle": "微俯", "pose_and_hands": "身穿 {CORE_PRODUCT}", "expression_and_gaze": "淡定", "background_slice": "走廊"},
		{"shot_index": 3, "panel_pos": "左下", "shot_scale": "FULL_BODY", "framing": "立姿全身", "camera_angle": "平视", "pose_and_hands": "身穿 {CORE_PRODUCT}", "expression_and_gaze": "松弛", "background_slice": "泥墙"},
		{"shot_index": 4, "panel_pos": "右下", "shot_scale": "SEATED_SIDE", "framing": "窗边侧颜", "camera_angle": "微俯", "pose_and_hands": "身穿 {CORE_PRODUCT}", "expression_and_gaze": "侧望窗外", "background_slice": "方桌"},
	}
	rmeta, _ := json.Marshal(map[string]any{
		"recipe_id":       "rcp_bridge_1",
		"title":           "冬季男咖啡馆实拍",
		"category_domain": "apparel_outerwear",
		"presence_mode":   "with_person",
		"season_tag":      "winter",
		"gender":          "male",
		"style_cluster":   "cafe_daily",
		"empty_scene_assets": map[string]any{
			"status":           "ready",
			"grid_file_path":   gridPath,
			"grid_file_url":    "/api/jd/graphic/visual-assets/files/scene_recipe/rcp_bridge_1/scene_grid.jpg",
			"panel_file_paths": panelPaths,
			"panel_file_urls":  []string{"/u/1.jpg", "/u/2.jpg", "/u/3.jpg", "/u/4.jpg"},
		},
		"recipe": map[string]any{"shots": shots},
	})
	pmeta, _ := json.Marshal(map[string]any{
		"id":             "MV-M-BRIDGE",
		"title":          "冬季男博主",
		"persona_mode":   "multiview_16x9",
		"prompt_only":    false,
		"gender":         "男",
		"season_tags":    []string{"winter"},
		"style_clusters": []string{"cafe_daily"},
		"base_outfit_cn": "纯素炭灰针织、黑阔腿裤",
	})
	if _, _, err := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID: "recipe:rcp_bridge_1", AssetKind: model.JdVisualAssetKindSceneRecipe, Slot: "RECIPE",
			ProductMode: "wearable", Gender: "male", MetaJSON: string(rmeta),
			FilePath: gridPath, FileURL: "/api/jd/graphic/visual-assets/files/scene_recipe/rcp_bridge_1/scene_grid.jpg", Enabled: true,
		},
		{
			AssetUID: "persona:MV-M-BRIDGE", AssetKind: model.JdVisualAssetKindPersonaCard, Slot: "PERSONA",
			ProductMode: "wearable", Gender: "男", MetaJSON: string(pmeta),
			FilePath: personaPath, FileURL: "/api/jd/graphic/visual-assets/files/persona_card/MV-M-BRIDGE.jpg", Enabled: true,
		},
	}); err != nil {
		t.Fatalf("seed visual assets failed: %v", err)
	}
	if _, err := st.RefreshJdVisualAssetsSnapshot(); err != nil {
		t.Fatalf("RefreshJdVisualAssetsSnapshot failed: %v", err)
	}

	srv := New(st, "secret", dir)
	mvRaw := makeSyntheticTestJPEG(t, 320, 180, color.RGBA{R: 30, G: 30, B: 30, A: 255})
	mvPath := filepath.Join(dir, "mv.jpg")
	_ = os.WriteFile(mvPath, mvRaw, 0o644)

	res := srv.orchestrateJdPostWithSkill(
		context.Background(),
		model.JdSkuPoolItem{ID: 1, SkuID: "1001", SkuName: "男士黑色排骨连帽羽绒服冬季保暖", CatL1: "运动户外", CatL2: "户外服饰", CatL3: "羽绒服"},
		model.JdSkuMultiview{Status: "ready", URL: mvPath, Summary: "黑色排骨连帽羽绒外套", LogoFact: "左胸白色小刺绣"},
		mvRaw,
		mvPath,
		1,
		true,
		0,
		"grid",
		"multi_angle",
		true,
	)
	if !strings.EqualFold(res.Input.RouteMode, "hybrid-grid-3ref") {
		t.Fatalf("expected hybrid-grid-3ref, got route=%q fallback=%q", res.Input.RouteMode, res.FallbackReason)
	}
	if len(res.Input.Refs) != 3 || res.Input.Refs[0] != mvPath || res.Input.Refs[1] != gridPath || res.Input.Refs[2] != personaPath {
		t.Fatalf("expected 3 refs [mv, grid, persona], got %v", res.Input.Refs)
	}
	if len(res.SingleRepairPrompts) != 4 || res.PersonaUID != "persona:MV-M-BRIDGE" {
		t.Fatalf("expected 4 repair prompts & persona UID, got len=%d puid=%q", len(res.SingleRepairPrompts), res.PersonaUID)
	}
}
