package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// StartBackgroundServices 启动模型网关异步任务轮询、每日日报推送及内置目录初始化
func (s *Server) StartBackgroundServices(ctx context.Context) {
	_ = aigateway.EnsureBuiltinCatalog(s.store)
	_ = s.store.CleanupLegacyAiSites()
	if sites, err := s.store.ListAiProviderSites(false); err == nil && len(sites) == 0 {
		_, _ = aigateway.SyncFromBeikeYuntu(s.store, false)
	}
	_ = aigateway.CalibrateProviderSites(s.store)
	s.syncYuntuChannelsAsync(ctx)
	_ = s.store.EnsureDailyReportConfigs()
	aigateway.StartBackgroundPoller(ctx, s.store)
	go s.runDailyReportWorker(ctx)
}

func (s *Server) actorNameForLog(r *http.Request) string {
	claims := getClaims(r)
	if claims != nil {
		if u, err := s.store.GetUserByID(claims.UserID); err == nil && u != nil {
			return u.Nickname
		}
	}
	return "OpenAPI"
}

// ==================== 1. API 控制台管理接口（仅平台管理部 admin 可访问） ====================

func (s *Server) handleListAiSites(w http.ResponseWriter, _ *http.Request) {
	sites, err := s.store.ListAiProviderSites(false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取站点列表失败")
		return
	}
	writeOK(w, sites)
}

func (s *Server) handleSaveAiSite(w http.ResponseWriter, r *http.Request) {
	var site model.AiProviderSite
	if err := decodeJSON(r, &site); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if idStr := r.PathValue("id"); idStr != "" {
		site.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}
	if strings.TrimSpace(site.Name) == "" || strings.TrimSpace(site.BaseURL) == "" {
		writeErr(w, http.StatusBadRequest, "站点名称与 Base URL 不能为空")
		return
	}
	if err := ValidateSafeExternalEndpoint(site.BaseURL, !isProductionEnv()); err != nil {
		writeErr(w, http.StatusBadRequest, "站点 Base URL 安全校验失败: "+err.Error())
		return
	}
	id, err := s.store.SaveAiProviderSite(site)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "保存站点失败: "+err.Error())
		return
	}
	saved, _ := s.store.GetAiProviderSite(id, false)
	actionMsg := "新增 AI 渠道：" + site.Name
	if site.ID > 0 {
		actionMsg = "更新 AI 渠道：" + site.Name
	}
	s.store.RecordBizLog("ai_gateway", 1, "平台管理部", 0, s.actorNameForLog(r), "config", actionMsg, site.BaseURL)
	s.syncYuntuChannelsAsync(r.Context())
	writeOK(w, saved)
}

func (s *Server) handleDeleteAiSite(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	existing, _ := s.store.GetAiProviderSite(id, false)
	if err := s.store.DeleteAiProviderSite(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除站点失败")
		return
	}
	targetName := "站点 #" + strconv.FormatInt(id, 10)
	if existing != nil && existing.Name != "" {
		targetName = existing.Name
	}
	s.store.RecordBizLog("ai_gateway", 1, "平台管理部", 0, s.actorNameForLog(r), "config", "删除 AI 渠道："+targetName, "")
	s.syncYuntuChannelsAsync(r.Context())
	writeOK(w, nil)
}

func (s *Server) handleProbeAiSite(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	site, err := s.store.GetAiProviderSite(id, true)
	if err != nil || site == nil {
		writeErr(w, http.StatusNotFound, "站点不存在")
		return
	}
	if sErr := ValidateSafeExternalEndpoint(site.BaseURL, !isProductionEnv()); sErr != nil {
		writeErr(w, http.StatusBadRequest, "站点 Base URL 安全校验未通过: "+sErr.Error())
		return
	}
	status, msg, discovered := aigateway.ProbeSite(r.Context(), *site)
	catalog, _ := s.store.ListAiModels()
	filtered, matchedMsg := aigateway.FilterDiscoveredModelsForCatalog(discovered, catalog)
	if status == "ok" && matchedMsg != "" && len(discovered) > 0 {
		msg = fmt.Sprintf("连通正常，上游返回 %d 个模型（已收敛匹配平台 %d/37 个标准模型）", len(discovered), len(filtered))
	}
	_ = s.store.UpdateAiSiteCheck(site.ID, status, msg, filtered)
	_ = aigateway.CalibrateProviderSites(s.store)
	s.syncYuntuChannelsAsync(r.Context())
	updated, _ := s.store.GetAiProviderSite(site.ID, false)
	writeOK(w, map[string]any{
		"status":           status,
		"message":          msg,
		"discoveredModels": filtered,
		"site":             updated,
	})
}

func (s *Server) handleSyncYuntuSites(w http.ResponseWriter, r *http.Request) {
	overwrite := r.URL.Query().Get("overwrite") != "0"
	_ = aigateway.EnsureBuiltinCatalog(s.store)
	rep, err := aigateway.SyncFromBeikeYuntu(s.store, overwrite)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "同步本地贝壳AGI渠道配置失败: "+err.Error())
		return
	}
	_ = aigateway.CalibrateProviderSites(s.store)
	s.syncYuntuChannelsAsync(r.Context())
	s.store.RecordBizLog("ai_gateway", 1, "平台管理部", 0, s.actorNameForLog(r), "config", "同步本地贝壳AGI AI 渠道", strings.Join(rep.SiteNames, "、"))
	sites, _ := s.store.ListAiProviderSites(false)
	writeOK(w, map[string]any{
		"report": rep,
		"sites":  sites,
	})
}

func (s *Server) handleListAiModels(w http.ResponseWriter, _ *http.Request) {
	_ = aigateway.EnsureBuiltinCatalog(s.store)
	models, err := s.store.ListAiModels()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取模型目录失败")
		return
	}
	sites, _ := s.store.ListAiProviderSites(true)
	for i := range models {
		matched := aigateway.MatchSitesForModel(sites, models[i].ModelID, models[i].Aliases, 0)
		if len(matched) > 0 {
			models[i].RouteReady = true
			models[i].MatchedSiteID = matched[0].ID
			models[i].MatchedSiteName = matched[0].Name
		}
	}
	writeOK(w, models)
}

func (s *Server) handleSaveAiModel(w http.ResponseWriter, r *http.Request) {
	var m model.AiModelCatalogItem
	if err := decodeJSON(r, &m); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	if idStr := r.PathValue("id"); idStr != "" {
		m.ID, _ = strconv.ParseInt(idStr, 10, 64)
	}
	if strings.TrimSpace(m.ModelID) == "" || strings.TrimSpace(m.Modality) == "" {
		writeErr(w, http.StatusBadRequest, "模型 ID 与模态类型不能为空")
		return
	}
	id, err := s.store.SaveAiModel(m)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "保存模型失败: "+err.Error())
		return
	}
	saved, _ := s.store.GetAiModelByID(id)
	s.syncYuntuChannelsAsync(r.Context())
	writeOK(w, saved)
}

func (s *Server) handleDeleteAiModel(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = s.store.DeleteAiModel(id)
	s.syncYuntuChannelsAsync(r.Context())
	writeOK(w, nil)
}

type techAiInvokeReq struct {
	Modality      string           `json:"modality"`
	Model         string           `json:"model"`
	Prompt        string           `json:"prompt"`
	SystemPrompt  string           `json:"systemPrompt"`
	Images        []string         `json:"images"`
	Messages      []map[string]any `json:"messages"`
	AspectRatio   string           `json:"aspectRatio"`
	Size          string           `json:"size"`
	Quality       string           `json:"quality"`
	Refs          []string         `json:"refs"`
	Resolution    string           `json:"resolution"`
	Duration      int              `json:"duration"`
	GenerateAudio *bool            `json:"generateAudio"`
	FirstFrame    string           `json:"firstFrame"`
	LastFrame     string           `json:"lastFrame"`
	Videos        []string         `json:"videos"`
	Audios        []string         `json:"audios"`
	Seed          *int64           `json:"seed"`
	SiteID        int64            `json:"siteId"`
	ScopeType     string           `json:"scopeType"`
	ProjectKey    string           `json:"projectKey"`
}

func (s *Server) handleTechAiInvoke(w http.ResponseWriter, r *http.Request) {
	var req techAiInvokeReq
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数解析失败")
		return
	}
	actor := s.actorNameForLog(r)
	ip := extractClientIP(r)
	modality := strings.ToLower(strings.TrimSpace(req.Modality))
	var projectCfg *model.BizProjectRegistryItem
	if pk := strings.TrimSpace(req.ProjectKey); pk != "" && pk != "global" {
		if cfg, cfgErr := s.store.GetProjectAiConfig(pk); cfgErr == nil && cfg != nil {
			projectCfg = cfg
			if req.ScopeType == "project" {
				if !cfg.AiEnabled {
					writeErr(w, http.StatusForbidden, "该项目尚未开启 AI 能力")
					return
				}
				needCap := modality
				if needCap == "chat" || needCap == "" {
					needCap = "multimodal"
				}
				if !projectHasCap(cfg.AiCapabilities, needCap) {
					writeErr(w, http.StatusForbidden, fmt.Sprintf("项目「%s」未开通「%s」能力，请先在「项目AI配置」中勾选开启", cfg.ProjectLabel, needCap))
					return
				}
			}
		}
	}
	switch modality {
	case "multimodal", "chat":
		modelID := strings.TrimSpace(req.Model)
		if modelID == "" && projectCfg != nil {
			modelID = strings.TrimSpace(projectCfg.AiConfig.ChatModel)
		}
		res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
			Model:        modelID,
			Prompt:       req.Prompt,
			SystemPrompt: req.SystemPrompt,
			Images:       req.Images,
			Messages:     req.Messages,
			SiteID:       req.SiteID,
			ScopeType:    req.ScopeType,
			ProjectKey:   req.ProjectKey,
			CreatedBy:    actor,
			ClientIP:     ip,
		})
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		writeOK(w, res)
	case "image":
		modelID := strings.TrimSpace(req.Model)
		resolution := strings.TrimSpace(req.Resolution)
		aspectRatio := strings.TrimSpace(req.AspectRatio)
		size := strings.TrimSpace(req.Size)
		quality := strings.TrimSpace(req.Quality)
		if projectCfg != nil {
			if modelID == "" {
				modelID = strings.TrimSpace(projectCfg.AiConfig.ImageModel)
			}
			if resolution == "" {
				resolution = strings.TrimSpace(projectCfg.AiConfig.ImageResolution)
			}
			if aspectRatio == "" {
				aspectRatio = strings.TrimSpace(projectCfg.AiConfig.ImageAspectRatio)
			}
			if size == "" {
				size = strings.TrimSpace(projectCfg.AiConfig.ImageCustomSize)
			}
			if quality == "" {
				quality = strings.TrimSpace(projectCfg.AiConfig.ImageQuality)
			}
		}
		task, err := aigateway.SubmitImageGeneration(r.Context(), s.store, aigateway.ImageInvokeRequest{
			Model:       modelID,
			Prompt:      req.Prompt,
			AspectRatio: aspectRatio,
			Resolution:  resolution,
			Size:        size,
			Quality:     quality,
			Refs:        req.Refs,
			SiteID:      req.SiteID,
			ScopeType:   req.ScopeType,
			ProjectKey:  req.ProjectKey,
			CreatedBy:   actor,
			ClientIP:    ip,
		})
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		writeOK(w, task)
	case "video":
		modelID := strings.TrimSpace(req.Model)
		resolution := strings.TrimSpace(req.Resolution)
		aspectRatio := strings.TrimSpace(req.AspectRatio)
		duration := req.Duration
		genAudio := req.GenerateAudio
		if projectCfg != nil {
			if modelID == "" {
				modelID = strings.TrimSpace(projectCfg.AiConfig.VideoModel)
			}
			if resolution == "" {
				resolution = strings.TrimSpace(projectCfg.AiConfig.VideoResolution)
			}
			if aspectRatio == "" {
				aspectRatio = strings.TrimSpace(projectCfg.AiConfig.VideoAspectRatio)
			}
			if duration <= 0 && projectCfg.AiConfig.VideoDuration > 0 {
				duration = projectCfg.AiConfig.VideoDuration
			}
			if genAudio == nil && projectCfg.AiConfig.VideoAudio != nil {
				genAudio = projectCfg.AiConfig.VideoAudio
			}
		}
		task, err := aigateway.SubmitVideoGeneration(r.Context(), s.store, aigateway.VideoInvokeRequest{
			Model:         modelID,
			Prompt:        req.Prompt,
			AspectRatio:   aspectRatio,
			Resolution:    resolution,
			Duration:      duration,
			GenerateAudio: genAudio,
			FirstFrame:    req.FirstFrame,
			LastFrame:     req.LastFrame,
			Images:        req.Images,
			Videos:        req.Videos,
			Audios:        req.Audios,
			Seed:          req.Seed,
			SiteID:        req.SiteID,
			ScopeType:     req.ScopeType,
			ProjectKey:    req.ProjectKey,
			CreatedBy:     actor,
			ClientIP:      ip,
		})
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		writeOK(w, task)
	default:
		writeErr(w, http.StatusBadRequest, "不支持的模态类型，请传入 multimodal / image / video")
	}
}

func (s *Server) handleListAiTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	tasks, err := s.store.ListAiTasks(q.Get("modality"), q.Get("status"), q.Get("keyword"), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询异步任务列表失败")
		return
	}
	writeOK(w, tasks)
}

func (s *Server) handleGetAiTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("taskId")
	task, err := s.store.GetAiTask(taskID)
	if err != nil || task == nil {
		writeErr(w, http.StatusNotFound, "未找到该任务 ID")
		return
	}
	if r.URL.Query().Get("refresh") != "0" && (task.Status == "PENDING" || task.Status == "RUNNING") {
		_, _ = aigateway.RefreshAiTask(r.Context(), s.store, task)
	}
	writeOK(w, task)
}

func (s *Server) handleGenerateOpenApiToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string   `json:"name"`
		ScopeType   string   `json:"scopeType"`
		ProjectKeys []string `json:"projectKeys"`
		Remark      string   `json:"remark"`
	}
	_ = decodeJSON(r, &req)
	var raw [18]byte
	_, _ = rand.Read(raw[:])
	secret := "bk_live_" + hex.EncodeToString(raw[:])
	appKey := "bk_app_" + hex.EncodeToString(raw[:6])
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "OpenAPI 对外网关令牌"
	}
	channel := "通用开放API"
	if req.ScopeType == "project" && len(req.ProjectKeys) > 0 {
		channel = "项目开放API"
	}
	err := s.store.SaveTechApiKey(model.TechApiKey{
		Direction:   "inbound",
		ScopeType:   req.ScopeType,
		ProjectKeys: req.ProjectKeys,
		Channel:     channel,
		Name:        name,
		Endpoint:    "/api/open/v1/*",
		AppKey:      appKey,
		AppSecret:   secret,
		ExtraConfig: `{"scopes":["models","chat","images","videos","tasks"]}`,
		Enabled:     true,
		Remark:      req.Remark,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "签发 OpenAPI 令牌失败")
		return
	}
	writeOK(w, map[string]any{"appKey": appKey, "appSecret": secret, "name": name})
}

// ==================== 2. 本平台对外/内部通用开放网关 (/api/open/v1/*) ====================

func (s *Server) requireOpenAPIAccess(next func(w http.ResponseWriter, r *http.Request, caller string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(r.Header.Get("X-API-Key"))
		if token == "" {
			hdr := strings.TrimSpace(r.Header.Get("Authorization"))
			token = strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer"))
		}
		if token == "" {
			token = strings.TrimSpace(r.URL.Query().Get("token"))
		}
		if token == "" {
			writeErr(w, http.StatusUnauthorized, "缺少 API Key 或登录令牌（Authorization: Bearer <key>）")
			return
		}
		// 1. 优先校验本平台签发的入站 OpenAPI Key
		if k, err := s.store.FindActiveInboundKey(token); err == nil && k != nil {
			next(w, r, "APIKey:"+k.Name)
			return
		}
		// 2. 兼容已登录管理后台的用户 JWT Token（外部供应商及未开启 AI 服务的业务线禁止直连开放网关）
		if claims, err := auth.ParseToken(s.jwtSecret, token); err == nil && claims != nil {
			if user, uErr := s.store.GetUserByID(claims.UserID); uErr == nil && user != nil && user.Status == 1 && claims.TokenVer == user.TokenVersion {
				isSupplier := user.Role != "admin" && (user.DeptCode == "supplier" || user.BizLine == "quark_supplier" || user.OrgID > 1)
				if isSupplier {
					writeErr(w, http.StatusForbidden, "外部合作供应商账号无权直接调用开放 AI 接口")
					return
				}
				claims.Role = user.Role
				claims.BizLine = user.BizLine
				claims.DeptCode = user.DeptCode
				claims.AllowedProjects = user.AllowedProjects
				claims.OrgID = user.OrgID
				if user.Role != "admin" && !s.userHasAnyAiEnabledProject(claims) {
					writeErr(w, http.StatusForbidden, "当前账号所属业务项目暂未开启 AI 效能服务")
					return
				}
				caller := "User:" + user.Nickname
				if user.Role == "admin" {
					caller = "Admin:" + user.Nickname
				}
				if r.Method == http.MethodPost {
					opID := fmt.Sprintf("open:%d:%d", user.ID, time.Now().UnixNano())
					if code, msg := s.checkAndConsumeActorAiQuota(r.Context(), user, opID, r.URL.Path, "开放接口调用"); code != 0 {
						writeErr(w, code, msg)
						return
					}
				}
				next(w, r, caller)
				return
			}
		}
		_ = s.store.InsertPullLog(model.PullLog{
			Direction:  "inbound",
			ScopeType:  "global",
			Channel:    "通用开放API",
			Endpoint:   r.URL.Path,
			ClientIP:   extractClientIP(r),
			SignValid:  false,
			StatusCode: http.StatusUnauthorized,
			Message:    "无效的 OpenAPI Bearer Token",
		})
		writeErr(w, http.StatusUnauthorized, "API Key 无效或已停用")
	}
}

func (s *Server) handleOpenListModels(w http.ResponseWriter, _ *http.Request, _ string) {
	_ = aigateway.EnsureBuiltinCatalog(s.store)
	models, err := s.store.ListAiModels()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取可用模型失败")
		return
	}
	sites, _ := s.store.ListAiProviderSites(true)
	items := make([]map[string]any, 0, len(models))
	for _, m := range models {
		if !m.Enabled {
			continue
		}
		matched := aigateway.MatchSitesForModel(sites, m.ModelID, m.Aliases, 0)
		items = append(items, map[string]any{
			"id":              m.ModelID,
			"object":          "model",
			"displayName":     m.DisplayName,
			"modality":        m.Modality,
			"vendor":          m.Vendor,
			"fixedResolution": m.FixedResolution,
			"fixedQuality":    m.FixedQuality,
			"regionNote":      m.RegionNote,
			"peEnabled":       m.PEEnabled,
			"routeReady":      len(matched) > 0,
		})
	}
	writeOK(w, map[string]any{"object": "list", "data": items})
}

func (s *Server) handleOpenChatCompletions(w http.ResponseWriter, r *http.Request, caller string) {
	start := time.Now()
	var req aigateway.ChatInvokeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON 参数格式错误")
		return
	}
	req.CreatedBy = caller
	req.ClientIP = extractClientIP(r)
	res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, req)
	if err != nil {
		_ = s.store.InsertPullLog(model.PullLog{
			Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/chat/completions",
			ModelName: req.Model, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusBadGateway,
			Message: err.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	_ = s.store.InsertPullLog(model.PullLog{
		Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/chat/completions",
		ModelName: res.Model, TaskID: res.TaskID, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusOK,
		Message: "对外多模态对话成功", DurationMs: time.Since(start).Milliseconds(),
	})
	writeOK(w, res)
}

func (s *Server) handleOpenImageGenerations(w http.ResponseWriter, r *http.Request, caller string) {
	start := time.Now()
	var req aigateway.ImageInvokeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON 参数格式错误")
		return
	}
	req.CreatedBy = caller
	req.ClientIP = extractClientIP(r)
	task, err := aigateway.SubmitImageGeneration(r.Context(), s.store, req)
	if err != nil {
		_ = s.store.InsertPullLog(model.PullLog{
			Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/images/generations",
			ModelName: req.Model, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusBadGateway,
			Message: err.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	_ = s.store.InsertPullLog(model.PullLog{
		Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/images/generations",
		ModelName: task.ModelID, TaskID: task.TaskID, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusOK,
		Message: "对外绘图任务提交成功", DurationMs: time.Since(start).Milliseconds(),
	})
	writeOK(w, task)
}

func (s *Server) handleOpenVideoGenerations(w http.ResponseWriter, r *http.Request, caller string) {
	start := time.Now()
	var req aigateway.VideoInvokeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON 参数格式错误")
		return
	}
	req.CreatedBy = caller
	req.ClientIP = extractClientIP(r)
	task, err := aigateway.SubmitVideoGeneration(r.Context(), s.store, req)
	if err != nil {
		_ = s.store.InsertPullLog(model.PullLog{
			Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/videos/generations",
			ModelName: req.Model, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusBadGateway,
			Message: err.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	_ = s.store.InsertPullLog(model.PullLog{
		Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/videos/generations",
		ModelName: task.ModelID, TaskID: task.TaskID, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusOK,
		Message: "对外视频任务提交成功", DurationMs: time.Since(start).Milliseconds(),
	})
	writeOK(w, task)
}

func (s *Server) handleOpenGetTask(w http.ResponseWriter, r *http.Request, caller string) {
	taskID := r.PathValue("taskId")
	task, err := s.store.GetAiTask(taskID)
	if err != nil || task == nil {
		writeErr(w, http.StatusNotFound, "任务不存在")
		return
	}
	if strings.HasPrefix(caller, "User:") && task.CreatedBy != caller {
		writeErr(w, http.StatusForbidden, "无权查看其他成员发起的 AI 任务")
		return
	}
	if task.Status == "PENDING" || task.Status == "RUNNING" {
		_, _ = aigateway.RefreshAiTask(r.Context(), s.store, task)
	}
	writeOK(w, task)
}

func (s *Server) handleServeOpenAiFile(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(strings.TrimSpace(r.PathValue("name")))
	if name == "" || name == "." || strings.Contains(name, "..") {
		writeErr(w, http.StatusBadRequest, "无效的文件名")
		return
	}
	full := filepath.Join(s.store.DataDir(), "ai-outputs", name)
	if _, err := os.Stat(full); err != nil {
		writeErr(w, http.StatusNotFound, "文件不存在")
		return
	}
	http.ServeFile(w, r, full)
}

// 消除未使用包告警（确保 store/json 在所有构建条件下均被引用）
var _ = store.MaskAPIKey
var _ = json.Marshal
