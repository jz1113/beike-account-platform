package aigateway

import (
	"context"
	"encoding/json"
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
