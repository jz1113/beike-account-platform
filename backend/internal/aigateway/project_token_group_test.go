package aigateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestProjectTokenGroupPreservationAndIsolation(t *testing.T) {
	st := openTestStore(t)
	t.Setenv("BEIKE_YUNTU_ROOT", t.TempDir())
	t.Setenv("BEIKE_WORKBENCH_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	// 1. 同域名创建 3 条不同分组名称与不同白名单的京东专享令牌站点
	idGPT, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly · 京东GPT组",
		BaseURL:         "https://ai.comfly.org",
		APIKey:          "sk-jd-gpt-group-001",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "project",
		ProjectKeys:     []string{"jd_graphic", "jd_video"},
		GroupName:       "GPT图像置顶组",
		LockModels:      true,
		AllowAnyModel:   true, // 传入 true 应被 LockModels 强制压回 false
		SupportedModels: []string{"gpt-image-2", "gpt-image-2.6-sunburst", "gpt-6.2-sol"},
		Priority:        120,
		Enabled:         true,
	})
	if err != nil || idGPT <= 0 {
		t.Fatalf("保存京东 GPT 分组令牌失败: id=%d err=%v", idGPT, err)
	}

	idGemini, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly · 京东Gemini组",
		BaseURL:         "https://ai.comfly.org",
		APIKey:          "sk-jd-gemini-group-002",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "project",
		ProjectKeys:     []string{"jd_graphic"},
		GroupName:       "Gemini香蕉置顶组",
		LockModels:      true,
		AllowAnyModel:   false,
		SupportedModels: []string{"gemini-nano-banana-2.1-4k", "gemini-4-argon"},
		Priority:        120,
		Enabled:         true,
	})
	if err != nil || idGemini <= 0 {
		t.Fatalf("保存京东 Gemini 分组令牌失败: id=%d err=%v", idGemini, err)
	}

	idGLM, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly · 京东GLM组",
		BaseURL:         "https://ai.comfly.org",
		APIKey:          "sk-jd-glm-group-003",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "project",
		ProjectKeys:     []string{"jd_graphic", "jd_video"},
		GroupName:       "GLM多模态置顶组",
		LockModels:      true,
		AllowAnyModel:   false,
		SupportedModels: []string{"glm-5.3-flash"},
		Priority:        120,
		Enabled:         true,
	})
	if err != nil || idGLM <= 0 {
		t.Fatalf("保存京东 GLM 分组令牌失败: id=%d err=%v", idGLM, err)
	}

	// 再加一个全局公共混合默认通道（AllowAnyModel=true，非内置域名避免被校准注入全量白名单）
	idGlobalWildcard, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:          "Global Wildcard Relay",
		BaseURL:       "https://global-relay.example.com",
		APIKey:        "sk-global-mixed-999",
		ProtocolMode:  "openai_relay",
		Region:        "relay",
		ScopeType:     "global",
		AllowAnyModel: true,
		Priority:      100,
		Enabled:       true,
	})
	if err != nil || idGlobalWildcard <= 0 {
		t.Fatalf("保存全局混合通道失败: id=%d err=%v", idGlobalWildcard, err)
	}

	// 再加一个全局显式白名单通道（仅允许 claude-fable-5-2）
	idGlobalClaude, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Soon Studio · Claude置顶组",
		BaseURL:         "https://api.soonstudio.ai",
		APIKey:          "sk-global-claude-777",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "global",
		GroupName:       "Claude置顶组",
		LockModels:      true,
		AllowAnyModel:   false,
		SupportedModels: []string{"claude-fable-5-2"},
		Priority:        90,
		Enabled:         true,
	})
	if err != nil || idGlobalClaude <= 0 {
		t.Fatalf("保存全局显式 Claude 通道失败: id=%d err=%v", idGlobalClaude, err)
	}

	// 2. 验证 CleanupLegacyAiSites、CalibrateProviderSites 与 SyncFromBeikeYuntu 均不覆盖自定义名称与锁定的模型白名单
	if err := st.CleanupLegacyAiSites(); err != nil {
		t.Fatalf("CleanupLegacyAiSites 失败: %v", err)
	}
	if err := CalibrateProviderSites(st); err != nil {
		t.Fatalf("CalibrateProviderSites 失败: %v", err)
	}
	if _, err := SyncFromBeikeYuntu(st, true); err != nil {
		t.Fatalf("SyncFromBeikeYuntu(overwrite=true) 失败: %v", err)
	}

	gotGPT, _ := st.GetAiProviderSite(idGPT, true)
	gotGemini, _ := st.GetAiProviderSite(idGemini, true)
	gotGLM, _ := st.GetAiProviderSite(idGLM, true)
	if gotGPT == nil || gotGPT.Name != "Comfly · 京东GPT组" || gotGPT.AllowAnyModel || len(gotGPT.SupportedModels) != 3 {
		t.Fatalf("京东 GPT 组配置被意外改写: %+v", gotGPT)
	}
	if gotGemini == nil || gotGemini.Name != "Comfly · 京东Gemini组" || len(gotGemini.SupportedModels) != 2 {
		t.Fatalf("京东 Gemini 组配置被意外改写: %+v", gotGemini)
	}
	if gotGLM == nil || gotGLM.Name != "Comfly · 京东GLM组" || len(gotGLM.SupportedModels) != 1 || gotGLM.SupportedModels[0] != "glm-5.3-flash" {
		t.Fatalf("京东 GLM 组配置被意外改写: %+v", gotGLM)
	}

	sites, err := st.ListAiProviderSites(true)
	if err != nil {
		t.Fatalf("ListAiProviderSites 失败: %v", err)
	}

	// 3. 验证跨项目防盗刷：美团项目与空项目绝不能命中京东专属令牌
	meituanGPT := MatchSitesForModelWithContext(sites, "gpt-image-2", nil, 0, nil, RouteMatchContext{ProjectKey: "meituan_novel"})
	for _, s := range meituanGPT {
		if s.ID == idGPT || s.ID == idGemini || s.ID == idGLM {
			t.Fatalf("美团项目越权命中京东专属令牌: site=%+v", s)
		}
	}
	globalGPT := MatchSitesForModelWithContext(sites, "gpt-image-2", nil, idGPT, nil, RouteMatchContext{})
	for _, s := range globalGPT {
		if s.ID == idGPT {
			t.Fatalf("空项目（即使指定 SiteID）不得命中项目专享令牌")
		}
	}

	// 4. 验证京东图文项目各模型精确命中对应分组令牌
	jdGPT := MatchSitesForModelWithContext(sites, "gpt-image-2", nil, 0, nil, RouteMatchContext{ProjectKey: "jd_graphic", TokenIsolationMode: TokenIsolationStrict})
	if len(jdGPT) != 1 || jdGPT[0].ID != idGPT {
		t.Fatalf("京东图文 gpt-image-2 严格模式下应仅命中京东GPT组，实际=%+v", jdGPT)
	}
	jdGemini := MatchSitesForModelWithContext(sites, "gemini-nano-banana-2.1-4k", nil, 0, nil, RouteMatchContext{ProjectKey: "jd_graphic", TokenIsolationMode: TokenIsolationStrict})
	if len(jdGemini) != 1 || jdGemini[0].ID != idGemini {
		t.Fatalf("京东图文 gemini-nano-banana-2.1-4k 严格模式下应仅命中京东Gemini组，实际=%+v", jdGemini)
	}
	jdGLM := MatchSitesForModelWithContext(sites, "glm-5.3-flash", nil, 0, nil, RouteMatchContext{ProjectKey: "jd_graphic", TokenIsolationMode: TokenIsolationStrict})
	if len(jdGLM) != 1 || jdGLM[0].ID != idGLM {
		t.Fatalf("京东图文 glm-5.3-flash 严格模式下应仅命中京东GLM组，实际=%+v", jdGLM)
	}

	// 5. 验证严格模式阻断未覆盖模型，绝不回退公共默认混合令牌
	jdClaudeStrict := MatchSitesForModelWithContext(sites, "claude-fable-5-2", nil, 0, nil, RouteMatchContext{ProjectKey: "jd_graphic", TokenIsolationMode: TokenIsolationStrict})
	if len(jdClaudeStrict) != 0 {
		t.Fatalf("严格隔离模式下未配京东令牌的模型应返回空切片，实际=%+v", jdClaudeStrict)
	}

	// 6. 验证柔性同组回退模式：允许回退全局显式白名单站点，拒绝落入全局通配站点
	jdClaudeFallback := MatchSitesForModelWithContext(sites, "claude-fable-5-2", nil, 0, nil, RouteMatchContext{ProjectKey: "jd_graphic", TokenIsolationMode: TokenIsolationFallbackSameGroup})
	if len(jdClaudeFallback) != 1 || jdClaudeFallback[0].ID != idGlobalClaude {
		t.Fatalf("柔性同组回退模式下应仅回退到显式支持 claude 的全局站点，绝不落入通配站点，实际=%+v", jdClaudeFallback)
	}
	jdUnknownFallback := MatchSitesForModelWithContext(sites, "grok-4.7", nil, 0, nil, RouteMatchContext{ProjectKey: "jd_graphic", TokenIsolationMode: TokenIsolationFallbackSameGroup})
	for _, s := range jdUnknownFallback {
		if s.ID == idGlobalWildcard {
			t.Fatalf("柔性同组回退模式下严禁回退到 AllowAnyModel 通配站点")
		}
	}
}

func TestStrictProjectIsolationInvokeAndGroupPullLog(t *testing.T) {
	st := openTestStore(t)
	var seenAuth atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-test-001",
			"choices": []map[string]any{
				{"message": map[string]any{"content": "ok"}},
			},
		})
	}))
	defer srv.Close()

	// 配置一个绑定 jd_graphic 的 GLM 分组令牌，和一个全局通配令牌
	_, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Relay · 京东GLM组",
		BaseURL:         srv.URL,
		APIKey:          "sk-jd-glm-only",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "project",
		ProjectKeys:     []string{"jd_graphic"},
		GroupName:       "GLM极速组",
		LockModels:      true,
		SupportedModels: []string{"glm-5.3-flash"},
		Priority:        120,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite 失败: %v", err)
	}
	_, err = st.SaveAiProviderSite(model.AiProviderSite{
		Name:          "Relay · 全局通配",
		BaseURL:       srv.URL,
		APIKey:        "sk-global-wildcard",
		ProtocolMode:  "openai_relay",
		Region:        "relay",
		ScopeType:     "global",
		AllowAnyModel: true,
		Priority:      100,
		Enabled:       true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite global 失败: %v", err)
	}

	if _, err := st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image"}, "test", &model.ProjectAiMediaConfig{
		ChatModel:          "glm-5.3-flash",
		TokenIsolationMode: TokenIsolationStrict,
	}, "tester"); err != nil {
		t.Fatalf("UpdateProjectAiConfigWithMedia 失败: %v", err)
	}

	// 1. 合法模型应命中京东 GLM 分组令牌并在 PullLog 留下 [GLM极速组] 标记
	res, err := InvokeMultimodalChat(context.Background(), st, ChatInvokeRequest{
		Model:      "glm-5.3-flash",
		Prompt:     "hello",
		ScopeType:  "project",
		ProjectKey: "jd_graphic",
		DisablePE:  true,
	})
	if err != nil {
		t.Fatalf("InvokeMultimodalChat 预期成功，实际失败: %v", err)
	}
	if authHdr, _ := seenAuth.Load().(string); authHdr != "Bearer sk-jd-glm-only" {
		t.Fatalf("应使用京东 GLM 专属令牌，实际 Authorization=%q", authHdr)
	}
	if got := FormatSiteChannelLabel(model.AiProviderSite{Name: res.SiteName, GroupName: "GLM极速组"}); !strings.Contains(got, "[GLM极速组]") {
		t.Fatalf("FormatSiteChannelLabel 异常: %q", got)
	}

	// 2. 严格模式下未配京东令牌的图像模型应直接返回清晰阻断错误
	_, imgErr := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:      "gpt-image-2",
		Prompt:     "white background product",
		ScopeType:  "project",
		ProjectKey: "jd_graphic",
		DisablePE:  true,
	})
	if imgErr == nil || !strings.Contains(imgErr.Error(), "严格令牌隔离") || !strings.Contains(imgErr.Error(), "渠道与定价") {
		t.Fatalf("严格隔离模式下未配置专属令牌应返回明确阻断错误并指引「渠道与定价」，实际=%v", imgErr)
	}

	// 3. 验证显式传入锁白名单的 SiteID 时，不会强制拿它去调用不支持的模型（防跨模型族重试串组）
	idGptLocked, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Relay · 京东GPT锁组",
		BaseURL:         srv.URL,
		APIKey:          "sk-jd-gpt-only",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "project",
		ProjectKeys:     []string{"jd_graphic"},
		GroupName:       "GPT图像置顶组",
		LockModels:      true,
		SupportedModels: []string{"gpt-image-2"},
		Priority:        120,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite gpt 失败: %v", err)
	}
	allSites, _ := st.ListAiProviderSites(true)
	glmWithWrongPref := MatchSitesForModelWithContext(allSites, "glm-5.3-flash", nil, idGptLocked, nil, RouteMatchContext{
		ProjectKey:         "jd_graphic",
		TokenIsolationMode: TokenIsolationStrict,
	})
	if len(glmWithWrongPref) != 1 || glmWithWrongPref[0].ID == idGptLocked {
		t.Fatalf("开启 LockModels 时，显式 SiteID 不得把不支持的模型强行串组到错误分组令牌，实际=%+v", glmWithWrongPref)
	}
}
