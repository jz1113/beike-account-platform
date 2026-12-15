package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestJdVisualAssetsHybridEmptySceneAndPersonaSnapshot(t *testing.T) {
	dir := t.TempDir()
	st, err := NewWithConfig(Config{
		DBPath:  filepath.Join(dir, "test.db"),
		DataDir: filepath.Join(dir, "uploads"),
	})
	if err != nil {
		t.Fatalf("NewWithConfig store failed: %v", err)
	}
	defer st.Close()

	emptyMeta, _ := json.Marshal(map[string]any{
		"recipe_id":       "rcp_cafe_01",
		"title":           "咖啡馆冬日实拍",
		"category_domain": "apparel_outerwear",
		"presence_mode":   "with_person",
		"season_tag":      "winter",
		"gender":          "male",
		"scene_category":  "咖啡馆",
		"style_cluster":   "cafe_daily",
		"empty_scene_assets": map[string]any{
			"status":           "ready",
			"clean_method":     "api_grid_16px_gutter",
			"gutter_px":        16,
			"grid_file_path":   "/tmp/scene_grid.jpg",
			"grid_file_url":    "/api/jd/graphic/visual-assets/files/scene_recipe/rcp_cafe_01/scene_grid.jpg",
			"grid_sha256":      "abc123",
			"panel_file_paths": []string{"/tmp/s1.jpg", "/tmp/s2.jpg", "/tmp/s3.jpg", "/tmp/s4.jpg"},
			"panel_file_urls":  []string{"/u/s1.jpg", "/u/s2.jpg", "/u/s3.jpg", "/u/s4.jpg"},
		},
		"recipe": map[string]any{"shots": []any{}},
	})
	textOnlyMeta, _ := json.Marshal(map[string]any{
		"recipe_id":       "rcp_text_02",
		"title":           "纯文本剧本",
		"category_domain": "apparel_outerwear",
		"presence_mode":   "with_person",
		"season_tag":      "winter",
		"gender":          "female",
		"recipe":          map[string]any{"shots": []any{}},
	})
	personaMVMeta, _ := json.Marshal(map[string]any{
		"id":                   "MV-M-WIN-01",
		"title":                "冬季清爽男博主",
		"persona_mode":         "multiview_16x9",
		"prompt_only":          false,
		"gender":               "男",
		"age_group":            "young_adult",
		"season_tags":          []string{"winter", "spring_autumn"},
		"style_clusters":       []string{"cafe_daily", "urban_minimal"},
		"base_outfit_cn":       "纯素深炭灰针织长袖、黑阔腿裤、黑皮鞋",
		"appearance_anchor_cn": "22岁清爽中国年轻男生",
	})
	personaDynMeta, _ := json.Marshal(map[string]any{
		"id":          "PERSONA-DYN-01",
		"title":       "纯文本素人",
		"prompt_only": true,
		"gender":      "女",
	})

	items := []model.JdVisualAssetItem{
		{
			AssetUID:    "recipe:rcp_cafe_01",
			AssetKind:   model.JdVisualAssetKindSceneRecipe,
			Slot:        "RECIPE",
			ProductMode: "wearable",
			Gender:      "male",
			MetaJSON:    string(emptyMeta),
			FilePath:    "/tmp/scene_grid.jpg",
			FileURL:     "/api/jd/graphic/visual-assets/files/scene_recipe/rcp_cafe_01/scene_grid.jpg",
			Enabled:     true,
		},
		{
			AssetUID:    "recipe:rcp_text_02",
			AssetKind:   model.JdVisualAssetKindSceneRecipe,
			Slot:        "RECIPE",
			ProductMode: "wearable",
			Gender:      "female",
			MetaJSON:    string(textOnlyMeta),
			Enabled:     true,
		},
		{
			AssetUID:    "persona:MV-M-WIN-01",
			AssetKind:   model.JdVisualAssetKindPersonaCard,
			Slot:        "PERSONA",
			ProductMode: "wearable",
			Gender:      "男",
			MetaJSON:    string(personaMVMeta),
			FilePath:    "/tmp/persona_m1.jpg",
			FileURL:     "/api/jd/graphic/visual-assets/files/persona_card/MV-M-WIN-01.jpg",
			Enabled:     true,
		},
		{
			AssetUID:    "persona:PERSONA-DYN-01",
			AssetKind:   model.JdVisualAssetKindPersonaCard,
			Slot:        "PERSONA",
			ProductMode: "wearable",
			Gender:      "女",
			MetaJSON:    string(personaDynMeta),
			Enabled:     true,
		},
	}
	if _, _, err := st.UpsertJdVisualAssetsBatch(items); err != nil {
		t.Fatalf("UpsertJdVisualAssetsBatch failed: %v", err)
	}

	// 验证增量重推纯文本 JSON 绝不抹掉已绑定的实拍空镜路径
	rePushTextOnlyMeta, _ := json.Marshal(map[string]any{
		"recipe_id":       "rcp_cafe_01",
		"title":           "咖啡馆冬日实拍(文案更新)",
		"category_domain": "apparel_outerwear",
		"presence_mode":   "with_person",
		"season_tag":      "winter",
		"gender":          "male",
		"recipe":          map[string]any{"shots": []any{}},
	})
	if _, _, err := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{{
		AssetUID:    "recipe:rcp_cafe_01",
		AssetKind:   model.JdVisualAssetKindSceneRecipe,
		Slot:        "RECIPE",
		ProductMode: "wearable",
		Gender:      "male",
		MetaJSON:    string(rePushTextOnlyMeta),
		Enabled:     true,
	}}); err != nil {
		t.Fatalf("Re-upsert text-only failed: %v", err)
	}

	gotRecipe, err := st.GetJdVisualAssetByUID("recipe:rcp_cafe_01")
	if err != nil || gotRecipe == nil {
		t.Fatalf("GetJdVisualAssetByUID failed: %v", err)
	}
	if !gotRecipe.HasEmptyScene || gotRecipe.PromptOnly || len(gotRecipe.EmptyPanelURLs) != 4 {
		t.Fatalf("重推纯文本后空镜资产应被保留: hasEmpty=%v promptOnly=%v panels=%d", gotRecipe.HasEmptyScene, gotRecipe.PromptOnly, len(gotRecipe.EmptyPanelURLs))
	}

	gotPersona, err := st.GetJdVisualAssetByUID("persona:MV-M-WIN-01")
	if err != nil || gotPersona == nil {
		t.Fatalf("GetJdVisualAssetByUID persona failed: %v", err)
	}
	if gotPersona.PersonaMode != "multiview_16x9" || gotPersona.PromptOnly || gotPersona.BaseOutfitCN == "" {
		t.Fatalf("16:9 人物资产水合异常: %+v", gotPersona)
	}

	stats, err := st.GetJdVisualAssetStats()
	if err != nil {
		t.Fatalf("GetJdVisualAssetStats failed: %v", err)
	}
	if stats.RecipeWithEmptySceneCount != 1 {
		t.Fatalf("expected RecipeWithEmptySceneCount=1, got %d", stats.RecipeWithEmptySceneCount)
	}
	if stats.PersonaMultiviewCount != 1 || stats.PersonaGenderCounts["男"] != 1 {
		t.Fatalf("expected PersonaMultiviewCount=1 男=1, got %d %+v", stats.PersonaMultiviewCount, stats.PersonaGenderCounts)
	}

	// 验证 scene_recipes_snapshot.json 同时包含带空镜剧本与 16:9 人物资产池（不含纯文本 PERSONA-DYN）
	if _, err := st.RefreshJdVisualAssetsSnapshot(); err != nil {
		t.Fatalf("RefreshJdVisualAssetsSnapshot failed: %v", err)
	}
	rawLite, err := os.ReadFile(st.JdSceneRecipesSnapshotPath())
	if err != nil {
		t.Fatalf("ReadFile lite snapshot failed: %v", err)
	}
	var lite model.JdVisualAssetSnapshot
	if err := json.Unmarshal(rawLite, &lite); err != nil {
		t.Fatalf("Unmarshal lite snapshot failed: %v", err)
	}
	if len(lite.SceneRecipes) != 2 {
		t.Fatalf("expected 2 recipes in lite snap, got %d", len(lite.SceneRecipes))
	}
	if len(lite.PersonaCards) != 1 || lite.PersonaCards[0]["asset_uid"] != "persona:MV-M-WIN-01" {
		t.Fatalf("expected 1 multiview persona in lite snap, got %+v", lite.PersonaCards)
	}
	foundEmpty := false
	for _, r := range lite.SceneRecipes {
		if r.AssetUID == "recipe:rcp_cafe_01" && r.HasEmptyScene && len(r.EmptyPanelPaths) == 4 && r.EmptyGridPath != "" {
			foundEmpty = true
		}
	}
	if !foundEmpty {
		t.Fatalf("lite snapshot 缺少空镜路径字段: %+v", lite.SceneRecipes)
	}
}
