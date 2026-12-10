package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
)

// 展示名称可修改，任务归属使用由服务端认证得到的稳定主体。
type openAPICaller struct {
	subject     string
	label       string
	admin       bool
	user        *model.User
	scopeType   string
	projectKeys []string
	channel     string
	extraConfig string
}

func (s *Server) requireOpenAPIAccess(next func(w http.ResponseWriter, r *http.Request, caller openAPICaller)) http.HandlerFunc {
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
			next(w, r, openAPICaller{
				subject:     fmt.Sprintf("key:%d", k.ID),
				label:       "APIKey:" + k.Name,
				scopeType:   k.ScopeType,
				projectKeys: k.ProjectKeys,
				channel:     k.Channel,
				extraConfig: k.ExtraConfig,
			})
			return
		}
		// 2. 兼容已登录管理后台的用户 JWT Token（外部供应商及未开启 AI 服务的业务线禁止直连开放网关）
		if claims, err := auth.ParseToken(s.jwtSecret, token); err == nil && claims != nil {
			if user, uErr := s.store.GetUserByID(claims.UserID); uErr == nil && user != nil && user.Status == 1 && claims.TokenVer == user.TokenVersion {
				isSupplier := user.IsExternalSupplier()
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
				caller := openAPICaller{subject: fmt.Sprintf("user:%d", user.ID), label: "User:" + user.Nickname, admin: user.Role == "admin", user: user, projectKeys: user.AllowedProjects}
				if caller.admin {
					caller.label = "Admin:" + user.Nickname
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

func openProjectContains(allowed []string, target string) bool {
	for _, p := range allowed {
		if strings.TrimSpace(p) == target {
			return true
		}
	}
	return false
}

func (s *Server) authorizeOpenSubmission(w http.ResponseWriter, r *http.Request, caller openAPICaller, projectKey, modelID string, siteID int64, excludeSiteIDs []int64, media bool) (string, int64, bool) {
	resolvedPK := strings.TrimSpace(projectKey)
	if caller.user == nil {
		// 绑定了项目白名单的入站 API Key 严禁越权或借用 "global" 绕过隔离；单项目 Key 空传时自动收敛至唯一绑定项目
		if len(caller.projectKeys) > 0 || strings.EqualFold(strings.TrimSpace(caller.scopeType), "project") {
			if len(caller.projectKeys) == 0 {
				writeErr(w, http.StatusForbidden, "当前 API Key 未配置有效的业务项目授权")
				return "", 0, false
			}
			if resolvedPK == "" || strings.EqualFold(resolvedPK, "global") {
				if len(caller.projectKeys) == 1 {
					resolvedPK = strings.TrimSpace(caller.projectKeys[0])
				} else {
					writeErr(w, http.StatusForbidden, "当前 API Key 绑定多个业务项目，请明确指定授权范围内的 projectKey")
					return "", 0, false
				}
			} else if !openProjectContains(caller.projectKeys, resolvedPK) {
				writeErr(w, http.StatusForbidden, "当前 API Key 无权访问目标业务项目")
				return "", 0, false
			}
		}
	} else if !caller.admin && resolvedPK != "" && !strings.EqualFold(resolvedPK, "global") {
		if !openProjectContains(caller.projectKeys, resolvedPK) {
			writeErr(w, http.StatusForbidden, "当前账号无权访问目标业务项目")
			return "", 0, false
		}
	}

	var projectCfg *model.BizProjectRegistryItem
	if resolvedPK != "" && !strings.EqualFold(resolvedPK, "global") {
		cfg, err := s.store.GetProjectAiConfig(resolvedPK)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "校验业务项目 AI 配置失败")
			return "", 0, false
		}
		if cfg != nil {
			if !cfg.AiEnabled {
				writeErr(w, http.StatusForbidden, "目标业务项目暂未开启 AI 效能服务")
				return "", 0, false
			}
			projectCfg = cfg
		}
	}

	if media {
		if resolvedPK == model.QuarkProjectKey || model.OnlyQuarkProject(caller.projectKeys) || (projectCfg != nil && projectCfg.CreativeStudioLocked) {
			writeErr(w, http.StatusForbidden, model.ErrQuarkCreativeStudioLocked.Error())
			return "", 0, false
		}
		if caller.user != nil && !s.isUserYuntuEffective(caller.user) {
			writeErr(w, http.StatusForbidden, "当前账号未开放创作权限")
			return "", 0, false
		}
	}
	if caller.user != nil {
		code, msg, forcedSelfHostSiteID := s.checkActorAiQuotaAvailableForRoute(r.Context(), caller.user, modelID, siteID, excludeSiteIDs)
		if code != 0 {
			writeErr(w, code, msg)
			return "", 0, false
		}
		return resolvedPK, forcedSelfHostSiteID, true
	}
	return resolvedPK, 0, true
}

func (s *Server) handleOpenListModels(w http.ResponseWriter, _ *http.Request, _ openAPICaller) {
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

func (s *Server) handleOpenChatCompletions(w http.ResponseWriter, r *http.Request, caller openAPICaller) {
	start := time.Now()
	var req aigateway.ChatInvokeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON 参数格式错误")
		return
	}
	resolvedPK, forcedSelfHostSiteID, ok := s.authorizeOpenSubmission(w, r, caller, req.ProjectKey, req.Model, req.SiteID, nil, false)
	if !ok {
		return
	}
	if resolvedPK != "" && !strings.EqualFold(resolvedPK, "global") {
		req.ProjectKey = resolvedPK
		req.ScopeType = "project"
	}
	if forcedSelfHostSiteID > 0 {
		req.SiteID = forcedSelfHostSiteID
	}
	req.CreatedBy = caller.label
	req.OwnerSubject = caller.subject
	req.ClientIP = extractClientIP(r)
	res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, req)
	if err != nil {
		status := aiInvokeErrorStatus(err)
		_ = s.store.InsertPullLog(model.PullLog{
			Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/chat/completions",
			ModelName: req.Model, ClientIP: req.ClientIP, SignValid: true, StatusCode: status,
			Message: err.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		writeErr(w, status, err.Error())
		return
	}
	_ = s.store.InsertPullLog(model.PullLog{
		Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/chat/completions",
		ModelName: res.Model, TaskID: res.TaskID, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusOK,
		Message: "对外多模态对话成功", DurationMs: time.Since(start).Milliseconds(),
	})
	writeOK(w, res)
}

func (s *Server) handleOpenImageGenerations(w http.ResponseWriter, r *http.Request, caller openAPICaller) {
	start := time.Now()
	var req aigateway.ImageInvokeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON 参数格式错误")
		return
	}
	resolvedPK, forcedSelfHostSiteID, ok := s.authorizeOpenSubmission(w, r, caller, req.ProjectKey, req.Model, req.SiteID, req.ExcludeSiteIDs, true)
	if !ok {
		return
	}
	if resolvedPK != "" && !strings.EqualFold(resolvedPK, "global") {
		req.ProjectKey = resolvedPK
		req.ScopeType = "project"
	}
	if forcedSelfHostSiteID > 0 {
		// 0 额度用户仅放行实时连通的免费自建站点，严格封堵故障回退至付费站点的穿透扣费路径
		req.SiteID = forcedSelfHostSiteID
		req.StrictSelfHost = true
		req.ExcludeSiteIDs = append(req.ExcludeSiteIDs, s.nonSelfHostSiteIDs()...)
	}
	req.CreatedBy = caller.label
	req.OwnerSubject = caller.subject
	req.ClientIP = extractClientIP(r)
	task, err := aigateway.SubmitImageGeneration(r.Context(), s.store, req)
	if err != nil {
		status := aiInvokeErrorStatus(err)
		_ = s.store.InsertPullLog(model.PullLog{
			Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/images/generations",
			ModelName: req.Model, ClientIP: req.ClientIP, SignValid: true, StatusCode: status,
			Message: err.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		writeErr(w, status, err.Error())
		return
	}
	_ = s.store.InsertPullLog(model.PullLog{
		Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/images/generations",
		ModelName: task.ModelID, TaskID: task.TaskID, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusOK,
		Message: "对外绘图任务提交成功", DurationMs: time.Since(start).Milliseconds(),
	})
	writeOK(w, task)
}

func (s *Server) handleOpenVideoGenerations(w http.ResponseWriter, r *http.Request, caller openAPICaller) {
	start := time.Now()
	var req aigateway.VideoInvokeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON 参数格式错误")
		return
	}
	resolvedPK, forcedSelfHostSiteID, ok := s.authorizeOpenSubmission(w, r, caller, req.ProjectKey, req.Model, req.SiteID, nil, true)
	if !ok {
		return
	}
	if resolvedPK != "" && !strings.EqualFold(resolvedPK, "global") {
		req.ProjectKey = resolvedPK
		req.ScopeType = "project"
	}
	if forcedSelfHostSiteID > 0 {
		req.SiteID = forcedSelfHostSiteID
		req.StrictSelfHost = true
	}
	req.CreatedBy = caller.label
	req.OwnerSubject = caller.subject
	req.ClientIP = extractClientIP(r)
	task, err := aigateway.SubmitVideoGeneration(r.Context(), s.store, req)
	if err != nil {
		status := aiInvokeErrorStatus(err)
		_ = s.store.InsertPullLog(model.PullLog{
			Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/videos/generations",
			ModelName: req.Model, ClientIP: req.ClientIP, SignValid: true, StatusCode: status,
			Message: err.Error(), DurationMs: time.Since(start).Milliseconds(),
		})
		writeErr(w, status, err.Error())
		return
	}
	_ = s.store.InsertPullLog(model.PullLog{
		Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/videos/generations",
		ModelName: task.ModelID, TaskID: task.TaskID, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusOK,
		Message: "对外视频任务提交成功", DurationMs: time.Since(start).Milliseconds(),
	})
	writeOK(w, task)
}

func (s *Server) handleOpenGetTask(w http.ResponseWriter, r *http.Request, caller openAPICaller) {
	taskID := r.PathValue("taskId")
	task, err := s.store.GetAiTask(taskID)
	if err != nil || task == nil {
		writeErr(w, http.StatusNotFound, "任务不存在")
		return
	}
	if !caller.admin && (task.OwnerSubject == "" || task.OwnerSubject != caller.subject) {
		writeErr(w, http.StatusForbidden, "无权查看该 AI 任务")
		return
	}
	if task.Status == "PENDING" || task.Status == "RUNNING" {
		if _, err := aigateway.RefreshAiTask(r.Context(), s.store, task); err != nil {
			writeAiPollError(w, task.TaskID, err)
			return
		}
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

func (s *Server) handleOpenListImageLoras(w http.ResponseWriter, r *http.Request, _ openAPICaller) {
	data, code, errMsg := s.listMiniMaxH3LorasData(r)
	if errMsg != "" {
		writeErr(w, code, errMsg)
		return
	}
	writeOK(w, data)
}
