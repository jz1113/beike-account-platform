package aigateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.New(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := EnsureBuiltinCatalog(st); err != nil {
		t.Fatalf("初始化模型目录失败: %v", err)
	}
	return st
}

func TestCatalogAliasesAndFixedSpecs(t *testing.T) {
	st := openTestStore(t)
	catalog, err := st.ListAiModels()
	if err != nil {
		t.Fatalf("读取模型目录失败: %v", err)
	}

	aliasCases := map[string]string{
		"wan3":                "wan3.0-video",
		"seedance-2.5":        "doubao-seedance-2.5",
		"seedance-2-0":        "doubao-seedance-2-0-260128",
		"seedance-2-0-fast":   "doubao-seedance-2-0-fast-260128",
		"seedance-2-0-mini":   "doubao-seedance-2.0-mini",
		"minimax-h3":          "minimax-h3-max",
		"deepseek-v4.1-flash": "deepseek-v4.1-flash-1017",
	}
	for input, want := range aliasCases {
		got, _ := CanonicalizeModelInput(input, catalog)
		if got != want {
			t.Fatalf("别名 %q 解析失败: got=%q want=%q", input, got, want)
		}
	}

	if got := ResolveGptImage4KSize("1:1"); got != "2880x2880" {
		t.Fatalf("GPT-Image 1:1 4K 应锁定为 2880x2880，实际 %s", got)
	}
	if got := ResolveGptImage4KSize("16:9"); got != "3840x2160" {
		t.Fatalf("GPT-Image 16:9 4K 应锁定为 3840x2160，实际 %s", got)
	}
	if got := ResolveSeedream2KSize("1:1", false); got != "2048x2048" {
		t.Fatalf("Seedream 5.5 中转 1:1 应锁定为 2048x2048，实际 %s", got)
	}
	if got := ResolveSeedream2KSize("16:9", true); got != "2560x1440" {
		t.Fatalf("Seedream 5.5 方舟 16:9 2K 应为 2560x1440，实际 %s", got)
	}
}

func TestImageSpecLockingAndGlobalPE(t *testing.T) {
	site := model.AiProviderSite{
		ID:            1,
		Name:          "MockRelay",
		BaseURL:       "https://relay.example.com",
		APIKey:        "test-key",
		ProtocolMode:  "openai_relay",
		AllowAnyModel: true,
		Enabled:       true,
	}

	// 未传入 size/quality/resolution 时，GPT-Image 默认 4K+high，Seedream 默认 2K
	for _, gm := range []string{"gpt-image-2.6-sunburst", "gpt-image-2.6-flare", "gpt-image-2.5-sunburst", "gpt-image-2.5-flare", "gpt-image-2"} {
		payload, _, _, _ := buildImageRequestPlan(site, "openai_relay", gm, gm, "商品精修", "1:1", "", "", "", nil, true)
		if payload["size"] != "2880x2880" {
			t.Fatalf("%s 默认应为 4K 尺寸 2880x2880，实际=%v", gm, payload["size"])
		}
		if payload["quality"] != "high" {
			t.Fatalf("%s 默认应为 high 画质，实际=%v", gm, payload["quality"])
		}
		// 显式按项目配置传入 2K + medium
		payload2K, _, _, _ := buildImageRequestPlan(site, "openai_relay", gm, gm, "商品精修", "3:4", "2K", "", "medium", nil, true)
		if payload2K["size"] != "1536x2048" || payload2K["quality"] != "medium" {
			t.Fatalf("%s 2K/medium 覆盖失败，实际=%v %v", gm, payload2K["size"], payload2K["quality"])
		}
	}

	arkSite := site
	arkSite.ProtocolMode = "volc_ark"
	payload, _, _, _ := buildImageRequestPlan(arkSite, "volc_ark", "doubao-seedream-5-5-261028", "seedream-v5.5", "庭院春景", "16:9", "", "", "", nil, true)
	if payload["size"] != "2560x1440" {
		t.Fatalf("Seedream 5.5 默认方舟 16:9 应为 2560x1440，实际=%v", payload["size"])
	}
	payload1K, _, _, _ := buildImageRequestPlan(arkSite, "volc_ark", "doubao-seedream-5-5-261028", "seedream-v5.5", "庭院春景", "16:9", "1K", "", "", nil, true)
	if payload1K["size"] != "1280x720" {
		t.Fatalf("Seedream 5.5 1K 16:9 应为 1280x720，实际=%v", payload1K["size"])
	}
	opt, ok := payload["optimize_prompt_options"].(map[string]any)
	if !ok || opt["mode"] != "standard" {
		t.Fatalf("Seedream 5.5 应开启 optimize_prompt_options.standard，实际=%v", payload["optimize_prompt_options"])
	}
}

func TestVideoResolutionsMagiOnly1080pAndOthersMultiTier(t *testing.T) {
	st := openTestStore(t)
	catalog, err := st.ListAiModels()
	if err != nil {
		t.Fatalf("ListAiModels failed: %v", err)
	}
	findMeta := func(id string) *model.AiModelCatalogItem {
		for i := range catalog {
			if catalog[i].ModelID == id {
				return &catalog[i]
			}
		}
		return nil
	}

	if got := NormalizeVideoResolutionForModel("magi-2", "480P", findMeta("magi-2")); got != "1080P" {
		t.Fatalf("magi-2 应仅支持 1080P，实际=%s", got)
	}
	if got := NormalizeVideoResolutionForModel("doubao-seedance-2.5", "480P", findMeta("doubao-seedance-2.5")); got != "480P" {
		t.Fatalf("Seedance 2.5 应支持 480P，实际=%s", got)
	}
	if got := NormalizeVideoResolutionForModel("doubao-seedance-2.5", "720p", findMeta("doubao-seedance-2.5")); got != "720P" {
		t.Fatalf("Seedance 2.5 应支持 720P，实际=%s", got)
	}
	if got := NormalizeVideoResolutionForModel("doubao-seedance-2-0-fast-260128", "1080P", findMeta("doubao-seedance-2-0-fast-260128")); got != "720P" {
		t.Fatalf("Seedance 2.0 Fast 最高支持 720P，传入 1080P 应回退到 720P，实际=%s", got)
	}
	if got := NormalizeVideoResolutionForModel("wan3.0-video", "480P", findMeta("wan3.0-video")); got != "480P" {
		t.Fatalf("Wan 3.0 应支持 480P，实际=%s", got)
	}
}

func TestVideoPEFlagsAcrossChinaProviders(t *testing.T) {
	ctx := context.Background()
	sandSite := model.AiProviderSite{BaseURL: "https://api.sandai.cn", APIKey: "sk-sand", ProtocolMode: "sandai_cn"}
	planV2, err := buildVideoSubmitPlan(ctx, sandSite, "sandai_cn", "sandai", "magi-2", "magi-2", "跑车夜景", "16:9", "1080p", 5, true, true, VideoInvokeRequest{})
	if err != nil || planV2.Payload["enhancePrompt"] != true {
		t.Fatalf("magi-2 原生 v2 应开启 enhancePrompt=true: err=%v payload=%v", err, planV2.Payload)
	}
	planArk, err := buildVideoSubmitPlan(ctx, sandSite, "sandai_cn", "sandai", "magi-2", "magi-2", "跑车夜景", "16:9", "1080p", 5, true, true, VideoInvokeRequest{FirstFrame: "https://example.com/a.jpg"})
	if err != nil || planArk.Payload["enhance_prompt"] != true {
		t.Fatalf("magi-2 首尾帧 ark 应开启 enhance_prompt=true: err=%v payload=%v", err, planArk.Payload)
	}

	wanSite := model.AiProviderSite{BaseURL: "https://dashscope.aliyuncs.com", APIKey: "sk-ali", ProtocolMode: "dashscope"}
	planWan, err := buildVideoSubmitPlan(ctx, wanSite, "dashscope", "wan", "wan3.0-video", "wan3.0-video", "国风山水", "16:9", "1080P", 5, true, true, VideoInvokeRequest{})
	params, _ := planWan.Payload["parameters"].(map[string]any)
	if err != nil || params["prompt_extend"] != true {
		t.Fatalf("wan3 应开启 parameters.prompt_extend=true: err=%v params=%v", err, params)
	}

	mmSite := model.AiProviderSite{BaseURL: "https://api.minimaxi.com", APIKey: "sk-mm", ProtocolMode: "minimax_cn"}
	planMM, err := buildVideoSubmitPlan(ctx, mmSite, "minimax_cn", "minimax", "MiniMax-H3", "MiniMax-H3", "橘猫伸懒腰", "16:9", "1080P", 6, true, true, VideoInvokeRequest{})
	if err != nil || planMM.Payload["prompt_optimizer"] != true {
		t.Fatalf("MiniMax-H3 应开启 prompt_optimizer=true: err=%v payload=%v", err, planMM.Payload)
	}
}

func TestDynamicSiteRoutingAndAsyncVideoPolling(t *testing.T) {
	st := openTestStore(t)
	var pollHits atomic.Int32
	var sawPEHeader atomic.Bool
	var sawCustomModel atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["model"] == "brand-new-llm-x1" {
				sawCustomModel.Store(true)
			}
			if msgs, ok := body["messages"].([]any); ok && len(msgs) > 0 {
				if m0, ok := msgs[0].(map[string]any); ok {
					if sys, _ := m0["content"].(string); strings.Contains(sys, "全局提示词增强（PE）") {
						sawPEHeader.Store(true)
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": "ok-from-new-site"}},
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/seedance/v3/contents/generations/tasks":
			_ = json.NewEncoder(w).Encode(map[string]any{"task_id": "up_vid_9988"})

		case r.Method == http.MethodGet && r.URL.Path == "/seedance/v3/contents/generations/tasks/up_vid_9988":
			n := pollHits.Add(1)
			if n == 1 {
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "RUNNING", "progress": "60%"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "SUCCEEDED",
				"data":   map[string]any{"output": "https://cdn.example.com/final.mp4"},
			})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	siteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:          "新切换测试站点",
		BaseURL:       srv.URL,
		APIKey:        "new-site-secret-key",
		ProtocolMode:  "openai_relay",
		Region:        "cn",
		AllowAnyModel: true,
		Priority:      200,
		Enabled:       true,
	})
	if err != nil || siteID == 0 {
		t.Fatalf("保存站点失败: %v", err)
	}

	// 1. 测试更换站点后直接调用新模型（无需预先登记进目录）
	chatRes, err := InvokeMultimodalChat(context.Background(), st, ChatInvokeRequest{
		Model:  "brand-new-llm-x1",
		Prompt: "分析一下这张图",
	})
	if err != nil {
		t.Fatalf("调用新站点任意模型失败: %v", err)
	}
	if chatRes.Content != "ok-from-new-site" || !sawCustomModel.Load() || !sawPEHeader.Load() {
		t.Fatalf("任意模型路由或 PE 注入异常: %+v custom=%v pe=%v", chatRes, sawCustomModel.Load(), sawPEHeader.Load())
	}

	// 2. 测试视频异步提交 + 多次轮询查询状态流转
	vidTask, err := SubmitVideoGeneration(context.Background(), st, VideoInvokeRequest{
		Model:    "seedance-2.5",
		Prompt:   "航拍城市日出",
		Duration: 5,
	})
	if err != nil {
		t.Fatalf("提交视频异步任务失败: %v", err)
	}
	if vidTask.ModelID != "doubao-seedance-2.5" || vidTask.Status != "RUNNING" || vidTask.UpstreamTaskID != "up_vid_9988" {
		t.Fatalf("视频任务状态不符合预期: %+v", vidTask)
	}

	t1, _ := RefreshAiTask(context.Background(), st, vidTask)
	if t1.Status != "RUNNING" {
		t.Fatalf("第一次轮询应为 RUNNING，实际=%s", t1.Status)
	}
	t2, _ := RefreshAiTask(context.Background(), st, t1)
	if t2.Status != "SUCCEEDED" || len(t2.ResultURLs) == 0 || t2.ResultURLs[0] != "https://cdn.example.com/final.mp4" {
		t.Fatalf("第二次轮询应成功返回成片链接，实际=%+v", t2)
	}
}

func TestSanitizeAPIKeyAndDefaultFourSites(t *testing.T) {
	if got := store.SanitizeAPIKey(`["sk-abc123xyz"]`); got != "sk-abc123xyz" {
		t.Fatalf("SanitizeAPIKey JSON array failed: got=%q", got)
	}
	if got := store.SanitizeAPIKey(`  "sk-plain-456"  `); got != "sk-plain-456" {
		t.Fatalf("SanitizeAPIKey quotes failed: got=%q", got)
	}
	if got := store.NormalizeDefaultSiteName("Comfly（贝壳云图同步）", "https://ai.comfly.org"); got != "Comfly" {
		t.Fatalf("NormalizeDefaultSiteName failed: got=%q", got)
	}
	if got := store.NormalizeDefaultSiteName("Sand AI 中国站（MAGI-2 官方）", "https://api.sandai.cn"); got != "Sand AI" {
		t.Fatalf("NormalizeDefaultSiteName Sand AI failed: got=%q", got)
	}

	st := openTestStore(t)
	t.Setenv("BEIKE_YUNTU_ROOT", t.TempDir())
	t.Setenv("BEIKE_WORKBENCH_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if _, err := SyncFromBeikeYuntu(st, false); err != nil {
		t.Fatalf("SyncFromBeikeYuntu failed: %v", err)
	}
	sites, err := st.ListAiProviderSites(false)
	if err != nil {
		t.Fatalf("ListAiProviderSites failed: %v", err)
	}
	if len(sites) != 4 {
		t.Fatalf("默认同步应严格只有 4 个默认地址，实际=%d (%+v)", len(sites), sites)
	}
}

func TestModelPreferredSitesAndMiniMaxH3DefaultDisabled(t *testing.T) {
	st := openTestStore(t)
	t.Setenv("MINIMAX_H3_BASE_URL", "")
	t.Setenv("HOME", t.TempDir())

	if err := EnsureMiniMaxH3DefaultSite(st); err != nil {
		t.Fatalf("EnsureMiniMaxH3DefaultSite failed: %v", err)
	}
	allSites, err := st.ListAiProviderSites(false)
	if err != nil {
		t.Fatalf("ListAiProviderSites failed: %v", err)
	}
	if len(allSites) != 1 || allSites[0].Enabled {
		t.Fatalf("未显式配置 MINIMAX_H3_BASE_URL 时默认隧道站点应为停用状态，实际=%+v", allSites)
	}

	// 验证模型级 PreferredSiteIDs 与健康状态排序、单次 reqPreferredSiteID 保留回退站点
	sites := []model.AiProviderSite{
		{ID: 1, Name: "Comfly", BaseURL: "https://ai.comfly.org", APIKey: "k1", ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 100, Enabled: true, LastCheckStatus: "ok"},
		{ID: 2, Name: "Soon Studio", BaseURL: "https://api.soonstudio.ai", APIKey: "k2", ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 90, Enabled: true, LastCheckStatus: "ok"},
		{ID: 3, Name: "OpenAI", BaseURL: "https://api.openai.com", APIKey: "k3", ProtocolMode: "auto", AllowAnyModel: true, Priority: 85, Enabled: true, LastCheckStatus: "ok"},
		{ID: 4, Name: "Broken Relay", BaseURL: "https://broken.example.com", APIKey: "k4", ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 200, Enabled: true, LastCheckStatus: "error"},
	}

	// 1. 模型指定 OpenAI(3) -> Soon Studio(2)，Broken Relay(4) 权重虽高但探活异常应排最后
	matched := MatchSitesForModelWithPrefs(sites, "gpt-image-2", nil, 0, []int64{3, 2})
	if len(matched) != 4 || matched[0].ID != 3 || matched[1].ID != 2 || matched[2].ID != 1 || matched[3].ID != 4 {
		t.Fatalf("模型级优先顺位或健康降权不符合预期: %+v", []int64{matched[0].ID, matched[1].ID, matched[2].ID, matched[3].ID})
	}

	// 2. 单次指定 Soon Studio(2) 时应排首位，且保留后续回退候选
	reqMatched := MatchSitesForModelWithPrefs(sites, "gpt-image-2", nil, 2, []int64{3})
	if len(reqMatched) != 4 || reqMatched[0].ID != 2 || reqMatched[1].ID != 3 {
		t.Fatalf("单次指定站点应排首位并保留故障回退候选: %+v", reqMatched)
	}

	// 3. 验证 SaveAiModel 持久化 PreferredSiteIDs 并在清空时移除
	if err := EnsureBuiltinCatalog(st); err != nil {
		t.Fatalf("EnsureBuiltinCatalog failed: %v", err)
	}
	models, err := st.ListAiModels()
	if err != nil || len(models) == 0 {
		t.Fatalf("ListAiModels failed: %v", err)
	}
	target := models[0]
	target.PreferredSiteIDs = []int64{3, 1}
	target.PreferredSiteID = 3
	if _, err := st.SaveAiModel(target); err != nil {
		t.Fatalf("SaveAiModel with preferredSiteIds failed: %v", err)
	}
	reloaded, err := st.GetAiModelByID(target.ID)
	if err != nil || reloaded == nil || len(reloaded.PreferredSiteIDs) != 2 || reloaded.PreferredSiteIDs[0] != 3 || reloaded.PreferredSiteIDs[1] != 1 {
		t.Fatalf("PreferredSiteIDs 未正确持久化: %+v err=%v", reloaded, err)
	}
	if err := EnsureBuiltinCatalog(st); err != nil {
		t.Fatalf("EnsureBuiltinCatalog second pass failed: %v", err)
	}
	afterSync, _ := st.GetAiModelByID(target.ID)
	if afterSync == nil || len(afterSync.PreferredSiteIDs) != 2 || afterSync.PreferredSiteIDs[0] != 3 {
		t.Fatalf("EnsureBuiltinCatalog 不应覆盖已配置的 PreferredSiteIDs: %+v", afterSync)
	}
}

func TestComflyMultipartEditPlanAndMultipleImageFields(t *testing.T) {
	comflySite := model.AiProviderSite{
		ID:            1,
		Name:          "Comfly",
		BaseURL:       "https://ai.comfly.org",
		APIKey:        "sk-comfly-test",
		ProtocolMode:  "openai_relay",
		AllowAnyModel: true,
		Enabled:       true,
	}

	for _, gm := range []string{"gpt-image-2", "gpt-image-2.6-sunburst"} {
		_, urls, _, useMultipart := buildImageRequestPlan(comflySite, "openai_relay", gm, gm, "多视图", "16:9", "4K", "3840x2160", "high", []string{"data:image/png;base64,iVBOR"}, true)
		if !useMultipart {
			t.Fatalf("%s 带参考图走 Comfly edits 时必须启用 multipart/form-data", gm)
		}
		if len(urls) == 0 || !strings.Contains(urls[0], "/v1/images/edits?async=true") {
			t.Fatalf("%s 提交 URL 异常: %v", gm, urls)
		}
	}

	// 验证 Comfly 下的 Gemini / Nano Banana 多参考图走 JSON /v1/images/generations?async=true 且携带 image[] 与 image_size
	nbRefs := []string{"data:image/jpeg;base64,a", "data:image/png;base64,b", "data:image/png;base64,c", "data:image/jpeg;base64,d"}
	nbPayload, nbURLs, _, nbMultipart := buildImageRequestPlan(comflySite, "openai_relay", "gemini-nano-banana-2.1-2k", "gemini-nano-banana-2.1-2k", "实景抓拍", "3:4", "4K", "", "high", nbRefs, false)
	if nbMultipart {
		t.Fatalf("Comfly Nano Banana 不得走 multipart 表单")
	}
	if len(nbURLs) == 0 || nbURLs[0] != "https://ai.comfly.org/v1/images/generations?async=true" {
		t.Fatalf("Comfly Nano Banana 提交 URL 异常: %v", nbURLs)
	}
	if nbPayload["model"] != "gemini-nano-banana-2.1-2k" || nbPayload["image_size"] != "2K" || nbPayload["aspect_ratio"] != "3:4" {
		t.Fatalf("Comfly Nano Banana 负载参数异常: %+v", nbPayload)
	}
	if _, hasSize := nbPayload["size"]; hasSize {
		t.Fatalf("Comfly Nano Banana 不应发送 size 字段: %+v", nbPayload)
	}
	if gotRefs, ok := nbPayload["image"].([]string); !ok || len(gotRefs) != 4 {
		t.Fatalf("Comfly Nano Banana 必须完整携带 4 张参考图，实际=%#v", nbPayload["image"])
	}

	// 验证 Nano Banana 3 在 Comfly 下的默认 2K/4K 档位路由与显式型号透传
	nb3Payload, nb3URLs, _, nb3Multipart := buildImageRequestPlan(comflySite, "openai_relay", "gemini-nano-banana-3", "gemini-nano-banana-3", "实景抓拍", "3:4", "4K", "", "high", nbRefs[:1], false)
	if nb3Multipart || len(nb3URLs) == 0 || nb3URLs[0] != "https://ai.comfly.org/v1/images/generations?async=true" {
		t.Fatalf("Comfly Nano Banana 3 请求路径或格式异常: multipart=%v urls=%v", nb3Multipart, nb3URLs)
	}
	if nb3Payload["model"] != "gemini-nano-banana-3-4k" || nb3Payload["image_size"] != "4K" || nb3Payload["aspect_ratio"] != "3:4" {
		t.Fatalf("Comfly Nano Banana 3 4K 路由参数异常: %+v", nb3Payload)
	}
	nb32kPayload, _, _, _ := buildImageRequestPlan(comflySite, "openai_relay", "gemini-nano-banana-3-2k", "gemini-nano-banana-3-2k", "实景抓拍", "3:4", "4K", "", "high", nbRefs[:1], false)
	if nb32kPayload["model"] != "gemini-nano-banana-3-2k" || nb32kPayload["image_size"] != "2K" {
		t.Fatalf("Comfly Nano Banana 3 2K 型号应锁定 2K 分辨率: %+v", nb32kPayload)
	}
	nb38kPayload, _, _, _ := buildImageRequestPlan(comflySite, "openai_relay", "gemini-nano-banana-3-8k", "gemini-nano-banana-3-8k", "实景抓拍", "3:4", "8K", "", "high", nbRefs[:1], false)
	if nb38kPayload["model"] != "gemini-nano-banana-3-8k" || nb38kPayload["image_size"] != "8K" {
		t.Fatalf("Comfly Nano Banana 3 8K 型号应锁定 8K 分辨率: %+v", nb38kPayload)
	}
	nb3Base8k, _, _, _ := buildImageRequestPlan(comflySite, "openai_relay", "gemini-nano-banana-3", "gemini-nano-banana-3", "实景抓拍", "3:4", "8K", "", "high", nbRefs[:1], false)
	if nb3Base8k["model"] != "gemini-nano-banana-3-8k" || nb3Base8k["image_size"] != "8K" {
		t.Fatalf("Comfly Nano Banana 3 请求 8K 应自动映射至 gemini-nano-banana-3-8k: %+v", nb3Base8k)
	}

	var imgBuf bytes.Buffer
	cv := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			cv.SetRGBA(x, y, color.RGBA{200, 120, 60, 255})
		}
	}
	_ = png.Encode(&imgBuf, cv)
	refDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(imgBuf.Bytes())

	var gotFiles int
	var gotFieldName string
	var gotMimeTypes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ct := r.Header.Get("Content-Type")
		_, params, err := mime.ParseMediaType(ct)
		if err != nil {
			t.Fatalf("parse Content-Type failed: %v", err)
		}
		rawBody, _ := io.ReadAll(r.Body)
		mr := multipart.NewReader(bytes.NewReader(rawBody), params["boundary"])
		form, err := mr.ReadForm(16 << 20)
		if err != nil {
			t.Fatalf("ReadForm failed: %v", err)
		}
		if files := form.File["image[]"]; len(files) > 0 {
			gotFieldName = "image[]"
			gotFiles = len(files)
			for _, fh := range files {
				gotMimeTypes = append(gotMimeTypes, fh.Header.Get("Content-Type"))
			}
		} else if files := form.File["image"]; len(files) > 0 {
			gotFieldName = "image"
			gotFiles = len(files)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"task_id": "up_img_mp_1"})
	}))
	defer srv.Close()

	status, _, err := postMultipartImageEdit(context.Background(), srv.URL+"/v1/images/edits?async=true", "sk-test", map[string]any{
		"model":   "gpt-image-2",
		"prompt":  "多视图测试",
		"size":    "3840x2160",
		"quality": "high",
	}, []string{refDataURI, refDataURI})
	if err != nil || status != http.StatusOK {
		t.Fatalf("postMultipartImageEdit failed: status=%d err=%v", status, err)
	}
	if gotFieldName != "image[]" || gotFiles != 2 {
		t.Fatalf("多图 gpt-image-2 应使用 image[] 传递 2 张图，实际 field=%q files=%d", gotFieldName, gotFiles)
	}
	for _, mt := range gotMimeTypes {
		if mt != "image/png" {
			t.Fatalf("Multipart Part Content-Type 应为 image/png，实际=%q", mt)
		}
	}
}

func TestComflyTripleNestedImagePollOutcome(t *testing.T) {
	st := openTestStore(t)
	task := &model.AiTask{
		TaskID:   "ai_img_nested_test",
		Modality: "image",
		Status:   "RUNNING",
	}
	parsed := map[string]any{
		"code":    "success",
		"message": "",
		"data": map[string]any{
			"task_id": "up_nested_1",
			"status":  "SUCCESS",
			"data": map[string]any{
				"created": 1796182962,
				"data": []any{
					map[string]any{
						"url": "https://files.anyroutes.cn/output/nested-ok.jpg",
					},
				},
			},
		},
	}
	applyImagePollResult(st, task, parsed)
	if task.Status != "SUCCEEDED" || len(task.ResultURLs) != 1 || task.ResultURLs[0] != "https://files.anyroutes.cn/output/nested-ok.jpg" {
		t.Fatalf("Comfly 三层嵌套 data.data.data[].url 提取失败: status=%s urls=%v err=%q", task.Status, task.ResultURLs, task.ErrorMsg)
	}

	emptyDone := &model.AiTask{TaskID: "ai_img_empty_done", Modality: "image", Status: "RUNNING"}
	applyImagePollResult(st, emptyDone, map[string]any{
		"data": map[string]any{"status": "SUCCESS", "data": map[string]any{}},
	})
	if emptyDone.Status != "FAILED" || emptyDone.ErrorMsg == "" {
		t.Fatalf("无图片 URL 的完成态应标记为 FAILED，实际 status=%s err=%q", emptyDone.Status, emptyDone.ErrorMsg)
	}
}

func TestEnsureOfficialVendorSitesCoversAllCatalogModels(t *testing.T) {
	st := openTestStore(t)
	t.Setenv("HOME", t.TempDir())
	for _, envKey := range []string{
		"OPENAI_API_KEY", "SAND_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY",
		"DASHSCOPE_API_KEY", "ARK_API_KEY", "VOLC_ARK_API_KEY", "DEEPSEEK_API_KEY", "MINIMAX_API_KEY",
		"XAI_API_KEY", "KLING_API_KEY", "VIDU_API_KEY", "ZHIPU_API_KEY", "BIGMODEL_API_KEY",
		"MOONSHOT_API_KEY", "KIMI_API_KEY", "LLAMA_API_KEY", "META_API_KEY", "VOLC_TTS_TOKEN", "VOLC_TTS_API_KEY", "VOLC_TTS_APPID",
	} {
		t.Setenv(envKey, "")
	}

	if err := EnsureBuiltinCatalog(st); err != nil {
		t.Fatalf("EnsureBuiltinCatalog failed: %v", err)
	}
	if err := EnsureOfficialVendorSites(st); err != nil {
		t.Fatalf("EnsureOfficialVendorSites failed: %v", err)
	}
	// 幂等二次调用不应重复建站
	if err := EnsureOfficialVendorSites(st); err != nil {
		t.Fatalf("EnsureOfficialVendorSites second call failed: %v", err)
	}

	sites, err := st.ListAiProviderSites(false)
	if err != nil {
		t.Fatalf("ListAiProviderSites failed: %v", err)
	}
	if len(sites) != 15 {
		t.Fatalf("期望自动配置全部 15 家官方厂商站点，实际=%d", len(sites))
	}

	covered := map[string]bool{}
	for _, s := range sites {
		if s.Enabled {
			t.Fatalf("无环境密钥时官方站点 %s 应默认停用等待配钥", s.Name)
		}
		for _, m := range s.SupportedModels {
			covered[strings.ToLower(strings.TrimSpace(m))] = true
		}
	}

	catalog, err := st.ListAiModels()
	if err != nil {
		t.Fatalf("ListAiModels failed: %v", err)
	}
	for _, item := range catalog {
		normID := strings.ToLower(strings.TrimSpace(item.ModelID))
		// moss-image-sft 与 flux.2-klein-4b 为纯 AutoDL 云卡自建开源权重模型（由 EnsureMiniMaxH3DefaultSite 承接），无商业 SaaS 官方直连站点
		if normID == "moss-image-sft" || normID == "flux.2-klein-4b" {
			continue
		}
		if !covered[normID] {
			t.Fatalf("内置模型 %s (%s) 未被任何官方站点覆盖", item.ModelID, item.Vendor)
		}
	}

	// 验证 zhipu / kling / vidu / anthropic / gemini 官方协议与请求地址
	zhipuSite := model.AiProviderSite{BaseURL: "https://open.bigmodel.cn/api/paas/v4", APIKey: "k-zp", ProtocolMode: "auto"}
	if ResolveProtocol(zhipuSite) != "zhipu" {
		t.Fatalf("zhipu 协议识别失败: %s", ResolveProtocol(zhipuSite))
	}
	zpURL, _, _ := buildChatWireRequest(zhipuSite, "zhipu", "glm-5.3", []map[string]any{{"role": "user", "content": "hi"}}, 0.2, 100)
	if zpURL != "https://open.bigmodel.cn/api/paas/v4/chat/completions" {
		t.Fatalf("zhipu 对话端点异常: %s", zpURL)
	}

	klingSite := model.AiProviderSite{BaseURL: "https://api-beijing.klingai.com", APIKey: "k-kl", ProtocolMode: "auto"}
	if ResolveProtocol(klingSite) != "kling" {
		t.Fatalf("kling 协议识别失败: %s", ResolveProtocol(klingSite))
	}
	klingPlan, err := buildVideoSubmitPlan(context.Background(), klingSite, "kling", "kling", "kling-4.0", "kling-4.0", "test", "16:9", "1080P", 5, true, true, VideoInvokeRequest{})
	if err != nil || len(klingPlan.SubmitURLs) == 0 || klingPlan.SubmitURLs[0] != "https://api-beijing.klingai.com/v1/videos/text2video" {
		t.Fatalf("kling 文生视频端点异常: err=%v urls=%v", err, klingPlan.SubmitURLs)
	}

	viduSite := model.AiProviderSite{BaseURL: "https://api.vidu.cn", APIKey: "k-vd", ProtocolMode: "auto"}
	if ResolveProtocol(viduSite) != "vidu" {
		t.Fatalf("vidu 协议识别失败: %s", ResolveProtocol(viduSite))
	}
	viduPlan, err := buildVideoSubmitPlan(context.Background(), viduSite, "vidu", "vidu", "viduq4-preview", "viduq4-preview", "test", "16:9", "720P", 5, true, true, VideoInvokeRequest{})
	if err != nil || len(viduPlan.SubmitURLs) == 0 || viduPlan.SubmitURLs[0] != "https://api.vidu.cn/ent/v2/text2video" || viduPlan.Headers["Authorization"] != "Token k-vd" {
		t.Fatalf("vidu 端点或鉴权头异常: err=%v plan=%+v", err, viduPlan)
	}
}
