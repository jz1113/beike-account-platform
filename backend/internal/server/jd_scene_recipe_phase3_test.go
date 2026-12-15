package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

func makeSyntheticTestJPEG(t *testing.T, w, h int, base color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((int(base.R) + x%37) % 255),
				G: uint8((int(base.G) + y%29) % 255),
				B: uint8((int(base.B) + (x+y)%23) % 255),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("jpeg.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func TestApplyPhoneSensorMicroFilmAllPresets(t *testing.T) {
	raw := makeSyntheticTestJPEG(t, 480, 640, color.RGBA{R: 185, G: 145, B: 120, A: 255})
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	start := time.Now()
	for idx, preset := range []string{"iphone_overcast", "sunset_portra", "clean_fuji", "cool_ccd"} {
		out, err := ApplyPhoneSensorMicroFilm(src, preset, idx)
		if err != nil || len(out) < 500 {
			t.Fatalf("preset %s 处理失败: len=%d err=%v", preset, len(out), err)
		}
		decoded, _, dErr := image.Decode(bytes.NewReader(out))
		if dErr != nil || decoded.Bounds().Dx() != 480 || decoded.Bounds().Dy() != 640 {
			t.Fatalf("preset %s 输出图片尺寸异常: err=%v", preset, dErr)
		}
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("4 预设耗时过长: %v", elapsed)
	}
}

func TestApplyPhoneSensorMicroFilmColorDNAAndNaturalModel(t *testing.T) {
	// 构造一张偏暗偏冷的测试图，对照高调偏暖原片 ColorDNA 做有界对齐，验证亮度抬升、黑场不泛灰、色温回归
	img := image.NewRGBA(image.Rect(0, 0, 240, 320))
	for y := 0; y < 320; y++ {
		for x := 0; x < 240; x++ {
			if y < 40 {
				img.SetRGBA(x, y, color.RGBA{R: 12, G: 14, B: 18, A: 255}) // 深黑场区
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 78, G: 84, B: 96, A: 255}) // 偏暗微冷中灰区
			}
		}
	}
	dna := &RecipeColorDNA{
		ToneKey:     "high_key_bright",
		LumaMean:    0.54,
		ContrastStd: 0.22,
		SatMean:     0.24,
		P5Black:     0.05,
		P95White:    0.85,
		WbRB:        0.04,
		ShadowRB:    0.01,
		HighlightRB: 0.04,
	}
	out, err := ApplyPhoneSensorMicroFilmWithOptions(img, SensorMicroFilmOptions{
		SensorPreset: "iphone_overcast",
		ModelName:    "gpt-image-2",
		ColorDNA:     dna,
	}, 0)
	if err != nil {
		t.Fatalf("ApplyPhoneSensorMicroFilmWithOptions failed: %v", err)
	}
	dec, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	rgba := image.NewRGBA(dec.Bounds())
	for y := dec.Bounds().Min.Y; y < dec.Bounds().Max.Y; y++ {
		for x := dec.Bounds().Min.X; x < dec.Bounds().Max.X; x++ {
			rgba.Set(x, y, dec.At(x, y))
		}
	}
	before := measureRGBAStats(img)
	after := measureRGBAStats(rgba)
	if after.lumaMean <= before.lumaMean+0.03 {
		t.Fatalf("期望 ColorDNA 温和提亮高调画面，before=%.3f after=%.3f", before.lumaMean, after.lumaMean)
	}
	if after.p5Black > 0.09 {
		t.Fatalf("期望黑场保持通透不泛灰，after.p5Black=%.3f", after.p5Black)
	}
	if after.wbRB <= before.wbRB {
		t.Fatalf("期望环境白平衡温和向原片暖调靠拢，before=%.3f after=%.3f", before.wbRB, after.wbRB)
	}
}

func TestApplyPhoneSensorMicroFilmCoolsWarmAIDriftToOriginalDNA(t *testing.T) {
	// 模拟 gpt-image-2 自作主张偏暖黄的场景图（环境区 R>B，底部放置一块高彩度亮橘主品像素受保护）
	img := image.NewRGBA(image.Rect(0, 0, 240, 320))
	for y := 0; y < 320; y++ {
		for x := 0; x < 240; x++ {
			if y >= 120 && y <= 200 && x >= 80 && x <= 160 {
				img.SetRGBA(x, y, color.RGBA{R: 230, G: 110, B: 30, A: 255}) // 高彩度商品色
			} else if y < 50 {
				img.SetRGBA(x, y, color.RGBA{R: 238, G: 226, B: 198, A: 255}) // 偏黄亮窗高光区
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 162, G: 146, B: 122, A: 255}) // 偏暖灰墙面
			}
		}
	}
	dna := &RecipeColorDNA{
		ToneKey:     "cool_clean",
		LumaMean:    0.52,
		ContrastStd: 0.21,
		SatMean:     0.14,
		P5Black:     0.05,
		P95White:    0.88,
		WbRB:        -0.025,
		WbGM:        0.002,
		ShadowRB:    -0.015,
		HighlightRB: -0.010,
	}
	out, err := ApplyPhoneSensorMicroFilmWithOptions(img, SensorMicroFilmOptions{
		SensorPreset: "iphone_overcast",
		ModelName:    "gpt-image-2",
		ColorDNA:     dna,
	}, 1)
	if err != nil {
		t.Fatalf("ApplyPhoneSensorMicroFilmWithOptions failed: %v", err)
	}
	dec, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	rgba := image.NewRGBA(dec.Bounds())
	for y := dec.Bounds().Min.Y; y < dec.Bounds().Max.Y; y++ {
		for x := dec.Bounds().Min.X; x < dec.Bounds().Max.X; x++ {
			rgba.Set(x, y, dec.At(x, y))
		}
	}
	before := measureRGBAStats(img)
	after := measureRGBAStats(rgba)
	if after.wbRB >= before.wbRB-0.02 {
		t.Fatalf("期望显著压低偏暖黄 AI 漂移并拉回清冷日常色温，before=%.3f after=%.3f", before.wbRB, after.wbRB)
	}
	// 高彩度商品区依然维持暖红倾向
	prod := rgba.RGBAAt(120, 160)
	if int(prod.R)-int(prod.B) < 120 {
		t.Fatalf("高彩度商品原色应受保护不被环境校色洗掉: %+v", prod)
	}
}

func TestRecipeGridEndToEndSingleRefAndQARetryFlywheel(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	// 1. 准备 Mock 上游（生图 + GLM 终检 + 文案）
	gridBytes := makeSyntheticTestJPEG(t, 640, 864, color.RGBA{R: 120, G: 130, B: 140, A: 255})
	gridB64 := base64.StdEncoding.EncodeToString(gridBytes)

	var imageCallCount atomic.Int32
	var qaCallCount atomic.Int32
	var lastImageRefCount atomic.Int32
	var lastImageSize atomic.Value

	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/images/"):
			n := imageCallCount.Add(1)
			var body map[string]any
			if strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
				_ = r.ParseMultipartForm(16 << 20)
				lastImageSize.Store(r.FormValue("size"))
				refCnt := 0
				if r.MultipartForm != nil {
					for k, files := range r.MultipartForm.File {
						if strings.HasPrefix(k, "image") {
							refCnt += len(files)
						}
					}
				}
				lastImageRefCount.Store(int32(refCnt))
			} else {
				_ = json.NewDecoder(r.Body).Decode(&body)
				if sz, ok := body["size"].(string); ok {
					lastImageSize.Store(sz)
				}
				refCnt := 0
				if arr, ok := body["image"].([]any); ok {
					refCnt = len(arr)
				} else if _, ok := body["image"].(string); ok {
					refCnt = 1
				}
				lastImageRefCount.Store(int32(refCnt))
			}
			_ = n
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"b64_json": gridB64}},
			})
		case strings.Contains(r.URL.Path, "/chat/completions"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			rawBody, _ := json.Marshal(body)
			textOut := ""
			if strings.Contains(string(rawBody), "严格甲方终检官") {
				qn := qaCallCount.Add(1)
				if qn == 1 {
					textOut = `{"garment_match":5,"color_accuracy":8,"logo_fidelity":9,"realism_score":8,"face_consistency":8,"physics_clean":8,"grid_clean":9,"verdict":"FAIL","issues":["领口版型略有偏差"],"summary":"首轮领型偏差触发重抽"}`
				} else {
					textOut = `{"garment_match":9,"color_accuracy":9,"logo_fidelity":9,"realism_score":9,"face_consistency":9,"physics_clean":9,"grid_clean":9,"verdict":"PASS","issues":[],"summary":"换剧本重抽后高度还原且真实自然"}`
				}
			} else {
				textOut = `{"title":"奶白色短款立领羽绒服秋冬实穿记录","body_text":"降温之后把这件奶白色短款羽绒服翻出来穿了好几天，立领防风不压个子，里面叠穿厚卫衣也活动自如。\n表面是哑光肌理，日常通勤和下楼散步穿起来都很轻便，自然褶皱看着很舒服，按平时尺码选就行。","sticker_text":"秋冬日常实穿"}`
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"role": "assistant", "content": textOut}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockUpstream.Close()

	// 2. 配置 2 个站点（验证按单价优选命中火山方舟 seedream-v5.5 0.22）
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Mock-VolcArk",
		BaseURL:         mockUpstream.URL,
		APIKey:          "sk-ark-ut",
		ProtocolMode:    "volc_ark",
		SupportedModels: []string{"seedream-v5.5"},
		ModelPrices:     map[string]float64{"seedream-v5.5": 0.22},
		Priority:        90,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("SaveAiProviderSite ark failed: %v", err)
	}
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Mock-ChatAndGPT",
		BaseURL:         mockUpstream.URL,
		APIKey:          "sk-relay-ut",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gpt-image-2", "glm-5.3-flash"},
		ModelPrices:     map[string]float64{"gpt-image-2": 0.38, "glm-5.3-flash": 0.004},
		Priority:        100,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("SaveAiProviderSite relay failed: %v", err)
	}

	enableTrue := true
	if _, err := st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image", "skill_agent"}, "recipe_grid test", &model.ProjectAiMediaConfig{
		CopywritingModel:     "glm-5.3-flash",
		ImageModel:           "gpt-image-2",
		GraphicPipelineMode:  "recipe_grid",
		CostRoutingMode:      "cheapest_ready",
		CandidateImageModels: []string{"seedream-v5.5", "gpt-image-2"},
		EnableSensorSoften:   &enableTrue,
		EnableClientQA:       &enableTrue,
		QARetryLimit:         1,
	}, "ut"); err != nil {
		t.Fatalf("UpdateProjectAiConfigWithMedia failed: %v", err)
	}

	// 3. 导入 2 套同品类立领剧本，供首轮 FAIL 后自动切换到第 2 套
	importPayload, _ := json.Marshal(map[string]any{
		"sourceBatch": "ut_phase3",
		"recipes": []map[string]any{
			{
				"recipe_id":       "rcp_outer_ut_01",
				"title":           "剧本A-阴天街头",
				"aesthetic_score": 9.5,
				"sensor_preset":   "iphone_overcast",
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
					"shots": []map[string]any{
						{"idx": 1, "shot_scale": "full_body", "prose": "格1街头全身展示{CORE_PRODUCT}"},
						{"idx": 2, "shot_scale": "half_body", "prose": "格2半身自然站立展示{CORE_PRODUCT}"},
						{"idx": 3, "shot_scale": "half_body", "prose": "格3微侧身展示{CORE_PRODUCT}"},
						{"idx": 4, "shot_scale": "detail_headless", "prose": "格4无头细节特写{CORE_PRODUCT}"},
					},
				},
			},
			{
				"recipe_id":       "rcp_outer_ut_02",
				"title":           "剧本B-咖啡馆午后",
				"aesthetic_score": 9.0,
				"sensor_preset":   "sunset_portra",
				"routing_tags": map[string]any{
					"category_domain":      "apparel_outerwear",
					"age_group":            "adult",
					"subject_mode":         "wearable_single",
					"gender":               "female",
					"silhouette_fit":       "loose_short",
					"collar_hood_required": "none",
					"has_back_pose":        false,
					"style_cluster":        "cafe_cozy",
				},
				"recipe": map[string]any{
					"shots": []map[string]any{
						{"idx": 1, "shot_scale": "full_body", "prose": "格1咖啡馆全身展示{CORE_PRODUCT}"},
						{"idx": 2, "shot_scale": "half_body", "prose": "格2咖啡馆半身展示{CORE_PRODUCT}"},
						{"idx": 3, "shot_scale": "half_body", "prose": "格3手捧热饮展示{CORE_PRODUCT}"},
						{"idx": 4, "shot_scale": "detail_headless", "prose": "格4面料绗缝特写{CORE_PRODUCT}"},
					},
				},
			},
		},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/visual-assets/scene-recipes/import", bytes.NewReader(importPayload))
	req.Header.Set("Content-Type", "application/json")
	srv.handleImportJdSceneRecipes(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("import recipes failed: %d %s", rec.Code, rec.Body.String())
	}

	// 4. 创建 SKU 与本地多视图文件
	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		OrgID:         1,
		SkuID:         "SKU-P3-001",
		SkuName:       "冬季奶白色立领短款羽绒服女装",
		CatL3:         "女装羽绒服",
		MaxCount:      5,
		CollectStatus: "success",
	})
	if err != nil || skuID <= 0 {
		t.Fatalf("SaveJdSkuPoolItem failed: id=%d err=%v", skuID, err)
	}
	mvDir := filepath.Join(st.DataDir(), "jd_sku_pool", "1")
	_ = os.MkdirAll(mvDir, 0o755)
	mvFile := filepath.Join(mvDir, "mv_ut.jpg")
	if err := os.WriteFile(mvFile, makeSyntheticTestJPEG(t, 640, 360, color.RGBA{R: 235, G: 230, B: 222, A: 255}), 0o644); err != nil {
		t.Fatalf("write mv failed: %v", err)
	}
	mv := &model.JdSkuMultiview{
		Status:        "ready",
		URL:           "/api/jd/graphic/sku-files/1/mv_ut.jpg",
		Summary:       "奶白色哑光短款立领羽绒服，无连帽，纯素面无明显外部Logo",
		VerifiedViews: []string{"front", "side"},
		HasBack:       false,
		HasSide:       true,
	}
	_ = st.UpdateJdSkuMultiview(skuID, mv)
	sku, _ := st.GetJdSkuPoolItem(skuID)
	sku.Multiview = mv

	// 5. 执行全自动成篇：预期按单价命中 seedream-v5.5(2448x3264)、严格 1 张参考图、首轮 QA FAIL 自动换另一套剧本重抽并 PASS
	res, statusCode, err := srv.GenerateOneJdSkuPost(
		context.Background(),
		*sku,
		JdAutoGeneratePostReq{SlotIndex: 1, Mode: "grid"},
		0, 1, "平台管理部", "ut", "127.0.0.1", false,
	)
	if err != nil || statusCode != http.StatusOK {
		t.Fatalf("GenerateOneJdSkuPost failed: status=%d err=%v", statusCode, err)
	}
	if imageCallCount.Load() != 2 {
		t.Fatalf("预期 QA 首轮 FAIL 后自动换剧本重抽 1 次（共 2 次生图），实际=%d; qaCalls=%d route=%v recipeUid=%v qa=%+v",
			imageCallCount.Load(), qaCallCount.Load(), res["assetRouteMode"], res["recipeUid"], res["qaReport"])
	}
	if qaCallCount.Load() != 2 {
		t.Fatalf("预期执行 2 次甲方 7 项终检，实际=%d", qaCallCount.Load())
	}
	if lastImageRefCount.Load() != 1 {
		t.Fatalf("0 原图硬门禁失败：生图接口必须仅传 1 张参考图，实际=%d", lastImageRefCount.Load())
	}
	if gotModel, _ := res["imageModel"].(string); gotModel != "seedream-v5.5" {
		t.Fatalf("按单价路由应选中 seedream-v5.5，实际=%s", gotModel)
	}
	if gotSize, _ := lastImageSize.Load().(string); gotSize != "1856x2480" {
		t.Fatalf("seedream-v5.5 四宫格尺寸应为省钱档 1856x2480，实际=%s", gotSize)
	}
	qaRep, ok := res["qaReport"].(*JdClientQAReport)
	if !ok || qaRep == nil || qaRep.Verdict != "PASS" || !qaRep.Retried || qaRep.RetryFromRecipe == "" {
		t.Fatalf("QA 报告未记录重抽成功状态: %+v", qaRep)
	}
	if qaRep.RecipeUID == qaRep.RetryFromRecipe {
		t.Fatalf("重抽必须更换不同剧本，首轮=%s 重抽后=%s", qaRep.RetryFromRecipe, qaRep.RecipeUID)
	}
	// 验证两套剧本的 QA 飞轮都正确回写到数据库
	firstRecipe, _ := st.GetJdVisualAssetByUID(qaRep.RetryFromRecipe)
	secondRecipe, _ := st.GetJdVisualAssetByUID(qaRep.RecipeUID)
	if firstRecipe == nil || firstRecipe.QAFailCount != 1 {
		t.Fatalf("首轮失败剧本未回写 QAFailCount=1: %+v", firstRecipe)
	}
	if secondRecipe == nil || secondRecipe.QAPassCount != 1 {
		t.Fatalf("重抽通过剧本未回写 QAPassCount=1: %+v", secondRecipe)
	}
}

func TestRecipeGridThreeTierOutageFailoverChainAndSizes(t *testing.T) {
	chain := buildJdGraphicModelFailoverChain("gpt-image-2", false)
	expected := []string{"gpt-image-2", "seedream-v5.5", "doubao-seedream-5-0-flash-260915"}
	if len(chain) != len(expected) {
		t.Fatalf("三级容灾链长度异常: got=%v want=%v", chain, expected)
	}
	for i := range expected {
		if chain[i] != expected[i] {
			t.Fatalf("三级容灾链第 %d 级异常: got=%v want=%v", i+1, chain, expected)
		}
	}
	// 严格自建模式不自动越界跳公有模型
	strictChain := buildJdGraphicModelFailoverChain("minimax-h3-image", true)
	if len(strictChain) != 1 || strictChain[0] != "minimax-h3-image" {
		t.Fatalf("严格自建模式不应附加外部模型: got=%v", strictChain)
	}
	// 验证三级模型各自 3:4 四宫格像素规格
	if sz := aigateway.ResolveJdFourGridImageSize("gpt-image-2", "3:4"); sz != "2480x3312" {
		t.Fatalf("gpt-image-2 3:4 尺寸错误: %s", sz)
	}
	if sz := aigateway.ResolveJdFourGridImageSize("seedream-v5.5", "3:4"); sz != "1856x2480" {
		t.Fatalf("seedream-v5.5 3:4 尺寸错误: %s", sz)
	}
	if sz := aigateway.ResolveJdFourGridImageSize("doubao-seedream-5-0-flash-260915", "3:4"); sz != "1728x2304" {
		t.Fatalf("seedream-v5-flash 3:4 尺寸错误: %s", sz)
	}
}

func TestJdImageModelCircuitBreakerLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)
	cb := newJdImageModelCircuitBreaker(3, 5*time.Minute)
	cb.nowFn = func() time.Time { return now }

	// 前 2 次故障不熔断，第 3 次触发 5 分钟熔断打开
	if cb.RecordOutageFailure("gpt-image-2", "503") {
		t.Fatalf("第 1 次故障不应熔断")
	}
	if cb.RecordOutageFailure("gpt-image-2", "503") {
		t.Fatalf("第 2 次故障不应熔断")
	}
	if !cb.RecordOutageFailure("gpt-image-2", "503") {
		t.Fatalf("第 3 次连续故障应立即打开熔断器")
	}

	// 熔断窗口内直接拒绝，0ms 跳过
	if ok, _, rem := cb.Allow("gpt-image-2"); ok || rem <= 0 {
		t.Fatalf("熔断窗口内应直接拒绝: ok=%v rem=%v", ok, rem)
	}
	// 备选模型不受影响
	if ok, _, _ := cb.Allow("seedream-v5.5"); !ok {
		t.Fatalf("备选模型 seedream-v5.5 应保持放行")
	}

	// 推进 6 分钟到达半开态：只放行 1 个探活请求，其余并发继续走备选
	now = now.Add(6 * time.Minute)
	if ok, halfOpen, _ := cb.Allow("gpt-image-2"); !ok || !halfOpen {
		t.Fatalf("冷却到期应放行 1 个半开探活请求: ok=%v halfOpen=%v", ok, halfOpen)
	}
	if ok, _, _ := cb.Allow("gpt-image-2"); ok {
		t.Fatalf("半开探活进行中不应放行第二个并发请求")
	}
	// 探活成功立即闭合恢复
	cb.RecordSuccess("gpt-image-2")
	if ok, halfOpen, _ := cb.Allow("gpt-image-2"); !ok || halfOpen {
		t.Fatalf("探活成功后应恢复闭合放行: ok=%v halfOpen=%v", ok, halfOpen)
	}
}

func TestSceneRecipesLiteSnapshotIncludesColorDNA(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	importPayload, _ := json.Marshal(map[string]any{
		"sourceBatch": "ut_lite_snap",
		"recipes": []map[string]any{
			{
				"recipe_id":       "rcp_dna_snap_01",
				"title":           "咖啡馆高调测试剧本",
				"category_domain": "apparel_outerwear",
				"presence_mode":   "with_person",
				"gender":          "male",
				"sensor_preset":   "sunset_portra",
				"tone_key":        "high_key_bright",
				"color_dna":       map[string]any{"tone_key": "high_key_bright", "luma_mean": 0.52, "wb_rb": 0.11},
				"style_cluster":   "咖啡馆室内生活",
				"recipe":          map[string]any{"shots": []map[string]any{{"shot_index": 1}, {"shot_index": 2}, {"shot_index": 3}, {"shot_index": 4}}},
			},
		},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/visual-assets/scene-recipes/import", bytes.NewReader(importPayload))
	req.Header.Set("Content-Type", "application/json")
	srv.handleImportJdSceneRecipes(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleImportJdSceneRecipes failed: %d %s", rec.Code, rec.Body.String())
	}
	rawLite, err := os.ReadFile(st.JdSceneRecipesSnapshotPath())
	if err != nil {
		t.Fatalf("读取轻量级纯剧本快照失败: %v", err)
	}
	var lite model.JdVisualAssetSnapshot
	if err := json.Unmarshal(rawLite, &lite); err != nil {
		t.Fatalf("解析轻量快照失败: %v", err)
	}
	if len(lite.Poses) != 0 || len(lite.EnvSheets) != 0 {
		t.Fatalf("轻量快照不应混入旧线稿/空镜: poses=%d envs=%d", len(lite.Poses), len(lite.EnvSheets))
	}
	if len(lite.SceneRecipes) != 1 || lite.SceneRecipes[0].ToneKey != "high_key_bright" {
		t.Fatalf("轻量快照缺少 ToneKey: %+v", lite.SceneRecipes)
	}
	if luma, ok := lite.SceneRecipes[0].ColorDNA["luma_mean"].(float64); !ok || luma < 0.5 {
		t.Fatalf("轻量快照缺少 ColorDNA: %+v", lite.SceneRecipes[0].ColorDNA)
	}
}
