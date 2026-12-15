package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

func TestSeedream4KAndCostAwareImageRoute(t *testing.T) {
	if got := aigateway.ResolveSeedreamSize("3:4", "4K", true); got != "2448x3264" {
		t.Fatalf("Seedream 4K 3:4 应为 2448x3264，实际 %s", got)
	}
	if got := aigateway.ResolveJdFourGridImageSize("gpt-image-2", "3:4"); got != "2480x3312" {
		t.Fatalf("gpt-image-2 四宫格 3:4 应为 2480x3312，实际 %s", got)
	}
	if got := aigateway.ResolveJdFourGridImageSize("seedream-v5.5", "3:4"); got != "1856x2480" {
		t.Fatalf("seedream-v5.5 四宫格 3:4 应为省钱档 1856x2480，实际 %s", got)
	}
	if got := aigateway.ResolveJdFourGridImageSize("gemini-nano-banana-3-4k", "3:4"); got != "" {
		t.Fatalf("gemini-nano-banana-3-4k 应返回空尺寸以走原生 4K 参数，实际 %s", got)
	}

	sites := []model.AiProviderSite{
		{
			ID:              10,
			Name:            "Comfly-GPT",
			BaseURL:         "https://ai.comfly.org",
			APIKey:          "sk-test-1",
			ProtocolMode:    "openai_relay",
			SupportedModels: []string{"gpt-image-2", "gpt-image-2.5-flare"},
			ModelPrices:     map[string]float64{"gpt-image-2": 0.36, "gpt-image-2.5-flare": 0.48},
			Priority:        100,
			Enabled:         true,
		},
		{
			ID:              11,
			Name:            "Volc-Ark-Direct",
			BaseURL:         "https://ark.cn-beijing.volces.com/api/v3",
			APIKey:          "sk-test-2",
			ProtocolMode:    "volc_ark",
			SupportedModels: []string{"seedream-v5.5"},
			ModelPrices:     map[string]float64{"seedream-v5.5": 0.22},
			Priority:        90,
			Enabled:         true,
		},
	}
	best, opts, ok := aigateway.SelectCostAwareImageRoute(
		sites,
		nil,
		[]string{"gpt-image-2.5-flare", "gpt-image-2", "seedream-v5.5"},
		aigateway.RouteMatchContext{ProjectKey: "jd_graphic"},
	)
	if !ok {
		t.Fatalf("SelectCostAwareImageRoute 应命中可用渠道")
	}
	if best.ModelID != "seedream-v5.5" || best.SiteID != 11 || best.UnitPriceRMB != 0.22 {
		t.Fatalf("应优先选中最便宜的火山方舟 seedream-v5.5(0.22)，实际=%+v", best)
	}
	if len(opts) != 3 || opts[1].ModelID != "gpt-image-2" || opts[2].ModelID != "gpt-image-2.5-flare" {
		t.Fatalf("候选排序应严格按单价升序，实际=%+v", opts)
	}
}

func TestSceneRecipeImportFilterQAAndCircuitBreaker(t *testing.T) {
	srv, _, _, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	if _, err := srv.store.SaveAiProviderSite(model.AiProviderSite{
		Name:            "VolcArk",
		BaseURL:         "https://ark.cn-beijing.volces.com/api/v3",
		APIKey:          "sk-ark-test",
		ProtocolMode:    "volc_ark",
		SupportedModels: []string{"seedream-v5.5"},
		ModelPrices:     map[string]float64{"seedream-v5.5": 0.22},
		Priority:        100,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("SaveAiProviderSite failed: %v", err)
	}
	if got := srv.pickJdPostImageModelForProject("jd_graphic", "seedream-v5.5"); got != "seedream-v5.5" {
		t.Fatalf("pickJdPostImageModelForProject 不应再拦截 seedream-v5.5，实际=%s", got)
	}

	payload := map[string]any{
		"sourceBatch": "ut_batch_1",
		"recipes": []map[string]any{
			{
				"recipe_id":         "rcp_outer_f_0001",
				"title":             "阴天街头自然抓拍羽绒服女装",
				"local_audit_board": "/Volumes/H/secret_photo.jpg",
				"aesthetic_score":   9,
				"sensor_preset":     "iphone_overcast",
				"routing_tags": map[string]any{
					"category_domain":      "apparel_outerwear",
					"age_group":            "adult",
					"subject_mode":         "wearable_single",
					"gender":               "female",
					"silhouette_fit":       "loose_short",
					"collar_hood_required": "none",
					"has_back_pose":        false,
					"style_cluster":        "casual_street",
				},
				"recipe": map[string]any{
					"camera_device_and_optics": "iPhone 原相机自然抓拍，无人工布光",
					"scene_environment_prose":  "城市老街灰色水泥墙边与枯枝树影",
					"shots": []map[string]any{
						{"idx": 1, "shot_scale": "full_body", "prose": "格1全身自然站姿展示{CORE_PRODUCT}"},
						{"idx": 2, "shot_scale": "half_body", "prose": "格2半身侧身回眸展示{CORE_PRODUCT}"},
						{"idx": 3, "shot_scale": "half_body", "prose": "格3手插口袋微低头展示{CORE_PRODUCT}"},
						{"idx": 4, "shot_scale": "detail_headless", "prose": "格4无头近景材质特写{CORE_PRODUCT}"},
					},
				},
			},
		},
	}
	rawBody, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/visual-assets/scene-recipes/import", bytes.NewReader(rawBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.handleImportJdSceneRecipes(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleImportJdSceneRecipes 失败: code=%d body=%s", rec.Code, rec.Body.String())
	}

	items, total, _, stats, err := srv.store.ListJdVisualAssetsPaged(model.JdVisualAssetFilter{
		Kind:           model.JdVisualAssetKindSceneRecipe,
		CategoryDomain: "apparel_outerwear",
		SensorPreset:   "iphone_overcast",
		StyleCluster:   "casual_street",
		SortBy:         "qa_pass_rate_desc",
	})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("按 8 维筛选 scene_recipe 失败: total=%d len=%d err=%v", total, len(items), err)
	}
	if stats.RecipeCount != 1 || stats.RecipeActiveCount != 1 {
		t.Fatalf("RecipeCount/RecipeActiveCount 异常: %+v", stats)
	}
	if items[0].FilePath != "" || items[0].FileURL != "" || bytes.Contains([]byte(items[0].MetaJSON), []byte("secret_photo.jpg")) {
		t.Fatalf("安全校验失败：scene_recipe 严禁携带任何原图路径或图片字段: %s", items[0].MetaJSON)
	}

	// 验证增量重推保留线上 QA 飞轮数据
	if paused, err := srv.store.RecordJdSceneRecipeQAOutcome("recipe:rcp_outer_f_0001", "PASS", nil); err != nil || paused {
		t.Fatalf("首次 PASS 回写异常: paused=%v err=%v", paused, err)
	}
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/visual-assets/scene-recipes/import", bytes.NewReader(rawBody))
	req2.Header.Set("Content-Type", "application/json")
	srv.handleImportJdSceneRecipes(rec2, req2)
	itAfterReimport, _ := srv.store.GetJdVisualAssetByUID("recipe:rcp_outer_f_0001")
	if itAfterReimport == nil || itAfterReimport.QAPassCount != 1 {
		t.Fatalf("增量重推不应覆盖线上 QAPassCount，实际=%+v", itAfterReimport)
	}

	// 验证连续 3 次 FAIL 自动熔断停用
	for i := 0; i < 3; i++ {
		paused, err := srv.store.RecordJdSceneRecipeQAOutcome("recipe:rcp_outer_f_0001", "FAIL", []string{"颜色偏移"})
		if err != nil {
			t.Fatalf("FAIL #%d 失败: %v", i+1, err)
		}
		if i == 2 && !paused {
			t.Fatalf("连续 3 次 FAIL 应触发自动熔断")
		}
	}
	itPaused, _ := srv.store.GetJdVisualAssetByUID("recipe:rcp_outer_f_0001")
	if itPaused == nil || itPaused.Enabled || itPaused.AssetStatus != "needs_adjust" {
		t.Fatalf("熔断后应置为 needs_adjust + disabled，实际 enabled=%v status=%s", itPaused.Enabled, itPaused.AssetStatus)
	}
}
