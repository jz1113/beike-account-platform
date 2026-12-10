package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

// StartBackgroundServices 启动模型网关异步任务轮询、每日日报推送及内置目录初始化
func (s *Server) StartBackgroundServices(ctx context.Context) {
	s.setLifecycleContext(ctx)
	_ = aigateway.EnsureBuiltinCatalog(s.store)
	_ = s.store.CleanupLegacyAiSites()
	s.store.ScrubSQLiteWAL()
	if sites, err := s.store.ListAiProviderSites(false); err == nil && len(sites) == 0 {
		_, _ = aigateway.SyncFromBeikeYuntu(s.store, false)
	}
	_ = aigateway.EnsureMiniMaxH3DefaultSite(s.store)
	_ = aigateway.EnsureOfficialVendorSites(s.store)
	_ = aigateway.CalibrateProviderSites(s.store)
	if sites, err := s.store.ListAiProviderSites(true); err == nil {
		catalog, _ := s.store.ListAiModels()
		hasExplicitSelfHost := aigateway.HasExplicitSelfHostConfig()
		for _, site := range sites {
			if !site.Enabled || aigateway.ResolveProtocol(site) != "minimax_h3" || site.LastCheckStatus == "ok" {
				continue
			}
			probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			status, msg, discovered := aigateway.ProbeSite(probeCtx, site)
			cancel()
			filtered, _ := aigateway.FilterDiscoveredModelsForCatalog(discovered, catalog)
			existingValid, _ := aigateway.FilterDiscoveredModelsForCatalog(site.SupportedModels, catalog)
			persistedModels := aigateway.MergeUniqueModelIDs(existingValid, filtered)
			_ = s.store.UpdateAiSiteCheck(site.ID, status, msg, persistedModels)
			if status == "error" && !hasExplicitSelfHost && site.Source == "beike_yuntu" && aigateway.IsMiniMaxH3SelfHostBase(site.BaseURL) {
				site.Enabled = false
				_, _ = s.store.SaveAiProviderSite(site)
			}
		}
	}
	if err := s.syncYuntuChannels(ctx); err != nil {
		log.Printf("启动时同步创作渠道失败: %v", err)
	}
	s.BackfillHistoricalAiTaskLogs(ctx)
	s.InstallAiTaskBillingObserver()
	syncLocalTelemetryRuntimeConfig(s.store)
	_ = s.store.EnsureDailyReportConfigs()
	aigateway.StartBackgroundPoller(ctx, s.store)
	go s.runDailyReportWorker(ctx)
	s.MaybeAutoStartJdCollectJob(ctx)
	s.StartJdImagePrewarmer(ctx)
	s.recoverStuckJdMultiviewsOnStartup()
	go s.backfillFailedJdMultiviewPreviewsOnStartup()
	s.StartJdAutoProduceWorker(ctx)
	s.StartJdStorageMaintenanceLoop(ctx)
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
	if strings.EqualFold(strings.TrimSpace(site.ScopeType), "project") && len(site.ProjectKeys) == 0 {
		writeErr(w, http.StatusBadRequest, "指定项目专享渠道请至少勾选一个关联项目")
		return
	}
	if site.LockModels && len(site.SupportedModels) == 0 && len(site.ModelMapping) == 0 {
		writeErr(w, http.StatusBadRequest, "开启分组模型白名单锁定时，请至少指定一个该分组支持的模型")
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
	if err := s.syncYuntuChannels(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "管理配置已保存，创作渠道同步失败，请重新同步")
		return
	}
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
	if err := s.syncYuntuChannels(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "管理配置已保存，创作渠道同步失败，请重新同步")
		return
	}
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
	proto := aigateway.ResolveProtocol(*site)
	status, msg, discovered := aigateway.ProbeSite(r.Context(), *site)
	catalog, _ := s.store.ListAiModels()
	filtered, matchedMsg := aigateway.FilterDiscoveredModelsForCatalog(discovered, catalog)
	isGroupOrProjectLocked := site.LockModels || strings.TrimSpace(site.GroupName) != "" || strings.EqualFold(strings.TrimSpace(site.ScopeType), "project")
	var persistedModels []string
	if isGroupOrProjectLocked && len(site.SupportedModels) > 0 {
		// 分组锁或项目专享站点保留人工配置的白名单，仅更新探活状态不覆盖模型集合
		persistedModels = nil
		if status == "ok" && proto != "minimax_h3" && proto != "sandai_cn" {
			msg = fmt.Sprintf("连通正常（已锁定分组白名单 %d 个模型，探测可见 %d 个）", len(site.SupportedModels), len(discovered))
		}
	} else {
		if status == "ok" && matchedMsg != "" && len(discovered) > 0 && proto != "minimax_h3" && proto != "sandai_cn" {
			msg = fmt.Sprintf("连通正常，上游返回 %d 个模型（已收敛匹配平台 %d/%d 个标准模型）", len(discovered), len(filtered), len(catalog))
		}
		persistedModels = filtered
		if proto == "minimax_h3" && status == "ok" {
			existingValid, _ := aigateway.FilterDiscoveredModelsForCatalog(site.SupportedModels, catalog)
			persistedModels = aigateway.MergeUniqueModelIDs(existingValid, filtered)
		}
	}
	_ = s.store.UpdateAiSiteCheck(site.ID, status, msg, persistedModels)
	_ = aigateway.CalibrateProviderSites(s.store)
	if err := s.syncYuntuChannels(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "管理配置已保存，创作渠道同步失败，请重新同步")
		return
	}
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
	if err := s.syncYuntuChannels(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "管理配置已保存，创作渠道同步失败，请重新同步")
		return
	}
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
		matched := aigateway.MatchSitesForModelWithPrefs(sites, models[i].ModelID, models[i].Aliases, 0, models[i].PreferredSiteIDs)
		if len(matched) > 0 {
			models[i].RouteReady = true
			models[i].MatchedSiteID = matched[0].ID
			models[i].MatchedSiteName = matched[0].Name
			opts := make([]model.AiModelSiteOption, 0, len(matched))
			for _, site := range matched {
				opts = append(opts, model.AiModelSiteOption{
					ID:       site.ID,
					Name:     site.Name,
					Priority: site.Priority,
					Healthy:  !strings.EqualFold(strings.TrimSpace(site.LastCheckStatus), "error"),
				})
			}
			models[i].AvailableSites = opts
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
	if err := s.syncYuntuChannels(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "管理配置已保存，创作渠道同步失败，请重新同步")
		return
	}
	writeOK(w, saved)
}

func (s *Server) handleDeleteAiModel(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.DeleteAiModel(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除管理配置失败")
		return
	}
	if err := s.syncYuntuChannels(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "管理配置已保存，创作渠道同步失败，请重新同步")
		return
	}
	writeOK(w, nil)
}

type techAiInvokeReq struct {
	Modality          string           `json:"modality"`
	Model             string           `json:"model"`
	Prompt            string           `json:"prompt"`
	SystemPrompt      string           `json:"systemPrompt"`
	Images            []string         `json:"images"`
	Messages          []map[string]any `json:"messages"`
	AspectRatio       string           `json:"aspectRatio"`
	Size              string           `json:"size"`
	Quality           string           `json:"quality"`
	N                 int              `json:"n"`
	OutputFormat      string           `json:"outputFormat"`
	Refs              []string         `json:"refs"`
	Mask              string           `json:"mask"`
	NegativePrompt    string           `json:"negativePrompt"`
	GuidanceScale     *float64         `json:"guidanceScale"`
	NumInferenceSteps *int             `json:"numInferenceSteps"`
	Lora              string           `json:"lora"`
	LoraScale         *float64         `json:"loraScale"`
	MinGenerationArea *int             `json:"minGenerationArea"`
	TaskType          string           `json:"taskType"`
	Resolution        string           `json:"resolution"`
	Duration          int              `json:"duration"`
	GenerateAudio     *bool            `json:"generateAudio"`
	FirstFrame        string           `json:"firstFrame"`
	LastFrame         string           `json:"lastFrame"`
	Videos            []string         `json:"videos"`
	Audios            []string         `json:"audios"`
	Seed              *int64           `json:"seed"`
	Async             *bool            `json:"async"`
	Webhook           string           `json:"webhook"`
	DisablePE         bool             `json:"disablePe"`
	Extra             map[string]any   `json:"extra,omitempty"`
	SiteID            int64            `json:"siteId"`
	ExcludeSiteIDs    []int64          `json:"excludeSiteIds,omitempty"`
	ScopeType         string           `json:"scopeType"`
	ProjectKey        string           `json:"projectKey"`
}

func aiInvokeErrorStatus(err error) int {
	if errors.Is(err, aigateway.ErrLocalRefPathForbidden) {
		return http.StatusForbidden
	}
	var accepted *aigateway.AcceptedTaskSaveError
	if errors.As(err, &accepted) {
		return http.StatusConflict
	}
	return http.StatusBadGateway
}

func writeAiPollError(w http.ResponseWriter, taskID string, err error) {
	log.Printf("刷新任务 %s 失败：%v", taskID, err)
	writeErr(w, http.StatusInternalServerError, "无法刷新任务状态。请使用原任务号 "+taskID+" 重新查询。")
}

func (s *Server) handleTechAiInvoke(w http.ResponseWriter, r *http.Request) {
	var req techAiInvokeReq
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数解析失败")
		return
	}
	actor := s.actorNameForLog(r)
	var ownerSubject string
	if cu := getCurrentUser(r); cu != nil && cu.ID > 0 {
		ownerSubject = fmt.Sprintf("user:%d", cu.ID)
	}
	ip := extractClientIP(r)
	modality := strings.ToLower(strings.TrimSpace(req.Modality))
	if strings.TrimSpace(req.ProjectKey) == model.QuarkProjectKey && (modality == "image" || modality == "video") {
		writeErr(w, http.StatusForbidden, model.ErrQuarkCreativeStudioLocked.Error())
		return
	}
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
		siteID := req.SiteID
		if projectCfg != nil {
			if modelID == "" {
				modelID = strings.TrimSpace(projectCfg.AiConfig.ChatModel)
			}
			if siteID == 0 {
				siteID = projectCfg.AiConfig.ChatSiteID
			}
		}
		res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
			Model:        modelID,
			Prompt:       req.Prompt,
			SystemPrompt: req.SystemPrompt,
			Images:       req.Images,
			Messages:     req.Messages,
			SiteID:       siteID,
			ScopeType:    req.ScopeType,
			ProjectKey:   req.ProjectKey,
			DisablePE:    req.DisablePE,
			CreatedBy:    actor,
			OwnerSubject: ownerSubject,
			ClientIP:     ip,
		})
		if err != nil {
			writeErr(w, aiInvokeErrorStatus(err), err.Error())
			return
		}
		writeOK(w, res)
	case "image":
		modelID := strings.TrimSpace(req.Model)
		resolution := strings.TrimSpace(req.Resolution)
		aspectRatio := strings.TrimSpace(req.AspectRatio)
		size := strings.TrimSpace(req.Size)
		quality := strings.TrimSpace(req.Quality)
		siteID := req.SiteID
		if projectCfg != nil {
			if modelID == "" {
				modelID = strings.TrimSpace(projectCfg.AiConfig.ImageModel)
			}
			if siteID == 0 {
				siteID = projectCfg.AiConfig.ImageSiteID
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
			Model:              modelID,
			Prompt:             req.Prompt,
			AspectRatio:        aspectRatio,
			Resolution:         resolution,
			Size:               size,
			Quality:            quality,
			N:                  req.N,
			OutputFormat:       req.OutputFormat,
			Refs:               req.Refs,
			Mask:               req.Mask,
			NegativePrompt:     req.NegativePrompt,
			GuidanceScale:      req.GuidanceScale,
			NumInferenceSteps:  req.NumInferenceSteps,
			Lora:               req.Lora,
			LoraScale:          req.LoraScale,
			Seed:               req.Seed,
			MinGenerationArea:  req.MinGenerationArea,
			TaskType:           req.TaskType,
			Async:              req.Async,
			Webhook:            req.Webhook,
			SiteID:             siteID,
			ExcludeSiteIDs:     req.ExcludeSiteIDs,
			ScopeType:          req.ScopeType,
			ProjectKey:         req.ProjectKey,
			DisablePE:          req.DisablePE,
			Extra:              req.Extra,
			CreatedBy:          actor,
			OwnerSubject:       ownerSubject,
			ClientIP:           ip,
			AllowLocalRefPaths: true,
		})
		if err != nil {
			writeErr(w, aiInvokeErrorStatus(err), err.Error())
			return
		}
		writeOK(w, s.signAiTaskForResponse(task))
	case "video":
		modelID := strings.TrimSpace(req.Model)
		resolution := strings.TrimSpace(req.Resolution)
		aspectRatio := strings.TrimSpace(req.AspectRatio)
		duration := req.Duration
		genAudio := req.GenerateAudio
		siteID := req.SiteID
		if projectCfg != nil {
			if modelID == "" {
				modelID = strings.TrimSpace(projectCfg.AiConfig.VideoModel)
			}
			if siteID == 0 {
				siteID = projectCfg.AiConfig.VideoSiteID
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
			SiteID:        siteID,
			ScopeType:     req.ScopeType,
			ProjectKey:    req.ProjectKey,
			DisablePE:     req.DisablePE,
			CreatedBy:     actor,
			OwnerSubject:  ownerSubject,
			ClientIP:      ip,
		})
		if err != nil {
			writeErr(w, aiInvokeErrorStatus(err), err.Error())
			return
		}
		writeOK(w, s.signAiTaskForResponse(task))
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
	for i := range tasks {
		if signed := s.signAiTaskForResponse(&tasks[i]); signed != nil {
			tasks[i] = *signed
		}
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
		if _, err := aigateway.RefreshAiTask(r.Context(), s.store, task); err != nil {
			writeAiPollError(w, task.TaskID, err)
			return
		}
	}
	writeOK(w, s.signAiTaskForResponse(task))
}

func (s *Server) handleGenerateOpenApiToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string   `json:"name"`
		ScopeType   string   `json:"scopeType"`
		ProjectKeys []string `json:"projectKeys"`
		Remark      string   `json:"remark"`
	}
	_ = decodeJSON(r, &req)
	var secretRaw [18]byte
	if _, err := rand.Read(secretRaw[:]); err != nil {
		writeErr(w, http.StatusInternalServerError, "生成 OpenAPI 密钥随机数失败")
		return
	}
	var keyRaw [6]byte
	if _, err := rand.Read(keyRaw[:]); err != nil {
		writeErr(w, http.StatusInternalServerError, "生成 OpenAPI AppKey 随机数失败")
		return
	}
	secret := "bk_live_" + hex.EncodeToString(secretRaw[:])
	appKey := "bk_app_" + hex.EncodeToString(keyRaw[:])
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
	w.Header().Set("Cache-Control", "no-store")
	writeOK(w, map[string]any{"appKey": appKey, "appSecret": secret, "name": name})
}

func (s *Server) listMiniMaxH3LorasData(r *http.Request) (map[string]any, int, string) {
	sites, err := s.store.ListAiProviderSites(true)
	if err != nil {
		return nil, http.StatusInternalServerError, "读取渠道站点失败"
	}
	siteID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("siteId")), 10, 64)
	var target *model.AiProviderSite
	for i := range sites {
		if aigateway.ResolveProtocol(sites[i]) != "minimax_h3" {
			continue
		}
		if siteID > 0 && sites[i].ID != siteID {
			continue
		}
		if sites[i].Enabled || siteID > 0 {
			target = &sites[i]
			break
		}
	}
	if target == nil {
		return map[string]any{
			"supported":  false,
			"activeLora": "",
			"loras":      []aigateway.MiniMaxH3LoraItem{},
		}, http.StatusOK, ""
	}
	resp, err := aigateway.FetchMiniMaxH3Loras(r.Context(), target.BaseURL, target.APIKey)
	if err != nil {
		return map[string]any{
			"supported":  true,
			"siteId":     target.ID,
			"siteName":   target.Name,
			"baseUrl":    target.BaseURL,
			"activeLora": "",
			"loras":      []aigateway.MiniMaxH3LoraItem{},
			"error":      err.Error(),
		}, http.StatusOK, ""
	}
	return map[string]any{
		"supported":  true,
		"siteId":     target.ID,
		"siteName":   target.Name,
		"baseUrl":    target.BaseURL,
		"loraRoot":   resp.LoraRoot,
		"activeLora": resp.ActiveLora,
		"loras":      resp.Loras,
	}, http.StatusOK, ""
}

func (s *Server) handleListMiniMaxH3Loras(w http.ResponseWriter, r *http.Request) {
	data, code, errMsg := s.listMiniMaxH3LorasData(r)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}
	writeOK(w, data)
}
