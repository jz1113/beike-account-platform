package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func TestYuntuBridgeFiltersProjectDedicatedSitesAndJdStatusDiagnostics(t *testing.T) {
	st, err := store.New(filepath.Join(t.TempDir(), "jd_isolation.db"))
	if err != nil {
		t.Fatalf("初始化临时数据库失败: %v", err)
	}
	defer st.Close()
	_ = aigateway.EnsureBuiltinCatalog(st)

	// 添加一条京东项目专享站 + 一条全局共享站
	jdSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly · 京东GPT与Gemini混用站",
		BaseURL:         "https://ai.comfly.org",
		APIKey:          "sk-jd-dedicated-key",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "project",
		ProjectKeys:     []string{"jd_graphic", "jd_video"},
		GroupName:       "混合测试组",
		LockModels:      true,
		SupportedModels: []string{"gpt-image-2", "gemini-nano-banana-2.1-4k", "glm-5.3-flash"},
		Priority:        120,
		Enabled:         true,
	})
	if err != nil || jdSiteID <= 0 {
		t.Fatalf("保存京东专享站点失败: %v", err)
	}
	globalSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly · 全局共享站",
		BaseURL:         "https://ai.comfly.org",
		APIKey:          "sk-global-shared-key",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "global",
		AllowAnyModel:   true,
		Priority:        100,
		Enabled:         true,
	})
	if err != nil || globalSiteID <= 0 {
		t.Fatalf("保存全局站点失败: %v", err)
	}

	s := &Server{store: st}
	bridge := &YuntuBridge{server: s}

	// 1. 验证 YuntuBridge.ListSharedChannels 绝不把项目专享站泄露给公共创作画布
	sharedSites, _, err := bridge.ListSharedChannels(context.Background())
	if err != nil {
		t.Fatalf("ListSharedChannels 失败: %v", err)
	}
	if len(sharedSites) != 1 || sharedSites[0].ID != globalSiteID {
		t.Fatalf("ListSharedChannels 应仅包含全局站 (%d)，严禁包含项目专享站 (%d)，实际=%+v", globalSiteID, jdSiteID, sharedSites)
	}

	// 2. 配置 jd_graphic 为严格模式，验证状态诊断返回 routeBindings 与跨分组混用 warning
	if _, err := st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image"}, "test", &model.ProjectAiMediaConfig{
		ImageFilterModel:   "glm-5.3-flash",
		CopywritingModel:   "glm-5.3-flash",
		PromptGenModel:     "glm-5.3-flash",
		MultiviewModel:     "gpt-image-2",
		ImageModel:         "gemini-nano-banana-2.1-4k",
		TokenIsolationMode: aigateway.TokenIsolationStrict,
	}, "tester"); err != nil {
		t.Fatalf("UpdateProjectAiConfigWithMedia 失败: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/ai-status?projectKey=jd_graphic", nil)
	rec := httptest.NewRecorder()
	s.handleGetJdGraphicAiStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ai-status 返回状态异常: %d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Code int `json:"code"`
		Data struct {
			ProjectKey         string                `json:"projectKey"`
			TokenIsolationMode string                `json:"tokenIsolationMode"`
			ImageReady         bool                  `json:"imageReady"`
			MultiviewReady     bool                  `json:"multiviewReady"`
			RouteBindings      []jdStageRouteBinding `json:"routeBindings"`
			GroupMixWarnings   []string              `json:"groupMixWarnings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析 ai-status 响应失败: %v", err)
	}
	if payload.Data.TokenIsolationMode != aigateway.TokenIsolationStrict || !payload.Data.ImageReady || !payload.Data.MultiviewReady {
		t.Fatalf("ai-status 路由状态不符合预期: %+v", payload.Data)
	}
	if len(payload.Data.RouteBindings) < 5 {
		t.Fatalf("routeBindings 数量不足: %+v", payload.Data.RouteBindings)
	}
	if len(payload.Data.GroupMixWarnings) == 0 {
		t.Fatalf("不同模型分组共用同一非自建站点时应产出 groupMixWarnings 混用告警")
	}

	// 3. 拆分绑定到各环节独立专享令牌后，验证 *SiteID 持久化、boundSiteId 回显与告警清零
	gptSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly · GPT多视图组",
		BaseURL:         "https://ai.comfly.org",
		APIKey:          "sk-jd-gpt-001",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "project",
		ProjectKeys:     []string{"jd_graphic", "jd_video"},
		GroupName:       "GPT多视图组",
		LockModels:      true,
		SupportedModels: []string{"gpt-image-2"},
		Priority:        120,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("保存 GPT 专享站失败: %v", err)
	}
	geminiSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly · Gemini生图组",
		BaseURL:         "https://ai.comfly.org",
		APIKey:          "sk-jd-gemini-002",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "project",
		ProjectKeys:     []string{"jd_graphic"},
		GroupName:       "Gemini生图组",
		LockModels:      true,
		SupportedModels: []string{"gemini-nano-banana-2.1-4k"},
		Priority:        120,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("保存 Gemini 专享站失败: %v", err)
	}
	glmSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly · GLM多模态组",
		BaseURL:         "https://ai.comfly.org",
		APIKey:          "sk-jd-glm-003",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		ScopeType:       "project",
		ProjectKeys:     []string{"jd_graphic", "jd_video"},
		GroupName:       "GLM多模态组",
		LockModels:      true,
		SupportedModels: []string{"glm-5.3-flash"},
		Priority:        120,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("保存 GLM 专享站失败: %v", err)
	}

	updatedProj, err := st.UpdateProjectAiConfigWithMedia("jd_graphic", true, []string{"multimodal", "image"}, "split", &model.ProjectAiMediaConfig{
		ImageFilterModel:   "glm-5.3-flash",
		CopywritingModel:   "glm-5.3-flash",
		PromptGenModel:     "glm-5.3-flash",
		MultiviewModel:     "gpt-image-2",
		ImageModel:         "gemini-nano-banana-2.1-4k",
		TokenIsolationMode: aigateway.TokenIsolationStrict,
		ImageFilterSiteID:  glmSiteID,
		CopywritingSiteID:  glmSiteID,
		PromptGenSiteID:    glmSiteID,
		MultiviewSiteID:    gptSiteID,
		ImageSiteID:        geminiSiteID,
	}, "tester")
	if err != nil {
		t.Fatalf("保存环节级 SiteID 失败: %v", err)
	}
	if updatedProj.AiConfig.MultiviewSiteID != gptSiteID || updatedProj.AiConfig.ImageSiteID != geminiSiteID || updatedProj.AiConfig.ImageFilterSiteID != glmSiteID {
		t.Fatalf("环节级 SiteID 未正确持久化: %+v", updatedProj.AiConfig)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/ai-status?projectKey=jd_graphic", nil)
	rec2 := httptest.NewRecorder()
	s.handleGetJdGraphicAiStatus(rec2, req2)
	var payload2 struct {
		Data struct {
			RouteBindings    []jdStageRouteBinding `json:"routeBindings"`
			GroupMixWarnings []string              `json:"groupMixWarnings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &payload2); err != nil {
		t.Fatalf("解析 ai-status 失败: %v", err)
	}
	if len(payload2.Data.GroupMixWarnings) != 0 {
		t.Fatalf("拆牌后不应再有混用告警，实际=%+v", payload2.Data.GroupMixWarnings)
	}
	for _, rb := range payload2.Data.RouteBindings {
		switch rb.Stage {
		case "multiview":
			if rb.SiteID != gptSiteID || rb.BoundSiteID != gptSiteID {
				t.Fatalf("multiview 应命中 gptSiteID(%d)，实际=%+v", gptSiteID, rb)
			}
		case "image":
			if rb.SiteID != geminiSiteID || rb.BoundSiteID != geminiSiteID {
				t.Fatalf("image 应命中 geminiSiteID(%d)，实际=%+v", geminiSiteID, rb)
			}
		case "imageFilter", "copywriting", "promptGen":
			if rb.SiteID != glmSiteID || rb.BoundSiteID != glmSiteID {
				t.Fatalf("%s 应命中 glmSiteID(%d)，实际=%+v", rb.Stage, glmSiteID, rb)
			}
		}
	}
}
