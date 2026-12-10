package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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
		token := s.extractInboundAPIKeyFromRequest(r)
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

func (s *Server) authorizeOpenSubmission(w http.ResponseWriter, r *http.Request, caller openAPICaller, projectKey, modelID string, siteID int64, excludeSiteIDs []int64, media bool) (string, int64, string, func(), bool) {
	noop := func() {}
	resolvedPK := strings.TrimSpace(projectKey)
	if caller.user == nil {
		// 绑定了项目白名单的入站 API Key 严禁越权或借用 "global" 绕过隔离；单项目 Key 空传时自动收敛至唯一绑定项目
		if len(caller.projectKeys) > 0 || strings.EqualFold(strings.TrimSpace(caller.scopeType), "project") {
			if len(caller.projectKeys) == 0 {
				writeErr(w, http.StatusForbidden, "当前 API Key 未配置有效的业务项目授权")
				return "", 0, "", noop, false
			}
			if resolvedPK == "" || strings.EqualFold(resolvedPK, "global") {
				if len(caller.projectKeys) == 1 {
					resolvedPK = strings.TrimSpace(caller.projectKeys[0])
				} else {
					writeErr(w, http.StatusForbidden, "当前 API Key 绑定多个业务项目，请明确指定授权范围内的 projectKey")
					return "", 0, "", noop, false
				}
			} else if !openProjectContains(caller.projectKeys, resolvedPK) {
				writeErr(w, http.StatusForbidden, "当前 API Key 无权访问目标业务项目")
				return "", 0, "", noop, false
			}
		}
	} else if !caller.admin && resolvedPK != "" && !strings.EqualFold(resolvedPK, "global") {
		if !openProjectContains(caller.projectKeys, resolvedPK) {
			writeErr(w, http.StatusForbidden, "当前账号无权访问目标业务项目")
			return "", 0, "", noop, false
		}
	}

	var projectCfg *model.BizProjectRegistryItem
	if resolvedPK != "" && !strings.EqualFold(resolvedPK, "global") {
		cfg, err := s.store.GetProjectAiConfig(resolvedPK)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "校验业务项目 AI 配置失败")
			return "", 0, "", noop, false
		}
		if cfg != nil {
			if !cfg.AiEnabled {
				writeErr(w, http.StatusForbidden, "目标业务项目暂未开启 AI 效能服务")
				return "", 0, "", noop, false
			}
			projectCfg = cfg
		}
	}

	if media {
		if resolvedPK == model.QuarkProjectKey || model.OnlyQuarkProject(caller.projectKeys) || (projectCfg != nil && projectCfg.CreativeStudioLocked) {
			writeErr(w, http.StatusForbidden, model.ErrQuarkCreativeStudioLocked.Error())
			return "", 0, "", noop, false
		}
		if caller.user != nil && !s.isUserYuntuEffective(caller.user) {
			writeErr(w, http.StatusForbidden, "当前账号未开放创作权限")
			return "", 0, "", noop, false
		}
	}
	if caller.user != nil {
		quotaOpID := ""
		if caller.user.ID > 0 {
			quotaOpID = s.nextPendingQuotaOpID(caller.user.ID)
		}
		code, msg, forcedSelfHostSiteID, releaseQuota := s.reserveActorAiQuota(r.Context(), caller.user, modelID, siteID, excludeSiteIDs, quotaOpID)
		if code != 0 {
			if releaseQuota != nil {
				releaseQuota()
			}
			writeErr(w, code, msg)
			return "", 0, "", noop, false
		}
		if releaseQuota == nil {
			releaseQuota = noop
		}
		return resolvedPK, forcedSelfHostSiteID, quotaOpID, releaseQuota, true
	}
	return resolvedPK, 0, "", noop, true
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
	resolvedPK, forcedSelfHostSiteID, _, releaseQuota, ok := s.authorizeOpenSubmission(w, r, caller, req.ProjectKey, req.Model, req.SiteID, req.ExcludeSiteIDs, false)
	if !ok {
		return
	}
	defer releaseQuota()
	if resolvedPK != "" && !strings.EqualFold(resolvedPK, "global") {
		req.ProjectKey = resolvedPK
		req.ScopeType = "project"
	}
	if forcedSelfHostSiteID > 0 {
		// 0 额度用户仅放行实时连通的免费自建站点，严格封堵故障回退至商业付费站点的穿透扣费路径
		req.SiteID = forcedSelfHostSiteID
		req.StrictSelfHost = true
		req.ExcludeSiteIDs = append(req.ExcludeSiteIDs, s.nonSelfHostSiteIDs()...)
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
	resolvedPK, forcedSelfHostSiteID, quotaOpID, releaseQuota, ok := s.authorizeOpenSubmission(w, r, caller, req.ProjectKey, req.Model, req.SiteID, req.ExcludeSiteIDs, true)
	if !ok {
		return
	}
	handedOffToObserver := false
	defer func() {
		if !handedOffToObserver {
			releaseQuota()
		}
	}()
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
	// 外部 OpenAPI 网关强制禁止直接读取服务端本地磁盘/站内私有参考图路径
	req.AllowLocalRefPaths = false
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
	if caller.user != nil && s.handoffPendingQuotaToAsyncTask(caller.user.ID, forcedSelfHostSiteID, quotaOpID, task) {
		handedOffToObserver = true
	}
	_ = s.store.InsertPullLog(model.PullLog{
		Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/images/generations",
		ModelName: task.ModelID, TaskID: task.TaskID, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusOK,
		Message: "对外绘图任务提交成功", DurationMs: time.Since(start).Milliseconds(),
	})
	writeOK(w, s.signAiTaskForResponse(task))
}

func (s *Server) handleOpenVideoGenerations(w http.ResponseWriter, r *http.Request, caller openAPICaller) {
	start := time.Now()
	var req aigateway.VideoInvokeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON 参数格式错误")
		return
	}
	resolvedPK, forcedSelfHostSiteID, quotaOpID, releaseQuota, ok := s.authorizeOpenSubmission(w, r, caller, req.ProjectKey, req.Model, req.SiteID, nil, true)
	if !ok {
		return
	}
	handedOffToObserver := false
	defer func() {
		if !handedOffToObserver {
			releaseQuota()
		}
	}()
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
	if caller.user != nil && s.handoffPendingQuotaToAsyncTask(caller.user.ID, forcedSelfHostSiteID, quotaOpID, task) {
		handedOffToObserver = true
	}
	_ = s.store.InsertPullLog(model.PullLog{
		Direction: "inbound", ScopeType: "global", Channel: "通用开放API", Endpoint: "/api/open/v1/videos/generations",
		ModelName: task.ModelID, TaskID: task.TaskID, ClientIP: req.ClientIP, SignValid: true, StatusCode: http.StatusOK,
		Message: "对外视频任务提交成功", DurationMs: time.Since(start).Milliseconds(),
	})
	writeOK(w, s.signAiTaskForResponse(task))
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
	writeOK(w, s.signAiTaskForResponse(task))
}

const (
	defaultOpenAiFileSignTTL = 24 * time.Hour
	openAiFileSignSubkeyTag  = "beike:open-ai-file-url-sign:v1"
)

func openAiFileDefaultTTL() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("BEIKE_OPEN_FILE_SIGN_TTL_HOURS")); raw != "" {
		if hours, err := strconv.Atoi(raw); err == nil && hours > 0 {
			return time.Duration(hours) * time.Hour
		}
	}
	return defaultOpenAiFileSignTTL
}

func (s *Server) openAiFileSigningKey() []byte {
	mac := hmac.New(sha256.New, []byte(s.jwtSecret))
	_, _ = mac.Write([]byte(openAiFileSignSubkeyTag))
	return mac.Sum(nil)
}

func computeOpenAiFileHMAC(key []byte, name, expStr string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(name))
	_, _ = mac.Write([]byte("\n"))
	_, _ = mac.Write([]byte(expStr))
	return mac.Sum(nil)
}

// SignOpenAiFileURL 为本地开放 AI 产物路径签发带 HMAC-SHA256 签名与过期时间戳的访问 URL。
// 当 ttl == 0 时采用默认有效期（24 小时，可通过 BEIKE_OPEN_FILE_SIGN_TTL_HOURS 覆盖）。
func (s *Server) SignOpenAiFileURL(name string, ttl time.Duration) string {
	safeName := filepath.Base(strings.TrimSpace(name))
	if safeName == "" || safeName == "." || safeName == ".." {
		return ""
	}
	now := time.Now()
	if ttl == 0 {
		ttl = openAiFileDefaultTTL()
	}
	exp := now.Add(ttl).Unix()
	if ttl < 0 && exp >= now.Unix() {
		exp = now.Unix() - 1
	}
	expStr := strconv.FormatInt(exp, 10)
	sig := hex.EncodeToString(computeOpenAiFileHMAC(s.openAiFileSigningKey(), safeName, expStr))
	return fmt.Sprintf("/api/open/v1/files/%s?exp=%s&sig=%s", url.PathEscape(safeName), expStr, sig)
}

// verifyOpenAiFileSig 校验开放 AI 产物 URL 的 HMAC-SHA256 签名与有效期（恒定时间比对）
func (s *Server) verifyOpenAiFileSig(name, expStr, sig string, now time.Time) bool {
	if strings.TrimSpace(s.jwtSecret) == "" {
		return false
	}
	trimmedName := strings.TrimSpace(name)
	safeName := filepath.Base(trimmedName)
	if safeName == "" || safeName == "." || safeName == ".." || safeName != trimmedName {
		return false
	}
	exp, err := strconv.ParseInt(strings.TrimSpace(expStr), 10, 64)
	if err != nil || exp <= 0 || now.Unix() >= exp {
		return false
	}
	provided, err := hex.DecodeString(strings.TrimSpace(sig))
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	expected := computeOpenAiFileHMAC(s.openAiFileSigningKey(), safeName, strconv.FormatInt(exp, 10))
	return hmac.Equal(expected, provided)
}

func (s *Server) signOpenAiFileURLIfLocal(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	if !strings.HasPrefix(u, "/api/open/v1/files/") {
		return rawURL
	}
	rel := strings.TrimPrefix(u, "/api/open/v1/files/")
	if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
		rel = rel[:qIdx]
	}
	if unescaped, err := url.PathUnescape(rel); err == nil {
		rel = unescaped
	}
	trimmedRel := strings.TrimSpace(rel)
	name := filepath.Base(trimmedRel)
	if name == "" || name == "." || name == ".." || name != trimmedRel {
		return rawURL
	}
	return s.SignOpenAiFileURL(name, 0)
}

func (s *Server) signAiTaskForResponse(task *model.AiTask) *model.AiTask {
	if task == nil || len(task.ResultURLs) == 0 {
		return task
	}
	cp := *task
	cp.ResultURLs = make([]string, len(task.ResultURLs))
	for i, u := range task.ResultURLs {
		cp.ResultURLs[i] = s.signOpenAiFileURLIfLocal(u)
	}
	return &cp
}

func (s *Server) extractInboundAPIKeyFromRequest(r *http.Request) string {
	if k := strings.TrimSpace(r.Header.Get("X-API-Key")); k != "" {
		return k
	}
	hdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(hdr) > 7 && strings.EqualFold(hdr[:7], "bearer ") {
		return strings.TrimSpace(hdr[7:])
	}
	if strings.HasPrefix(hdr, "Bearer") {
		return strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer"))
	}
	return ""
}

func (s *Server) handleServeOpenAiFile(w http.ResponseWriter, r *http.Request) {
	rawName := strings.TrimSpace(r.PathValue("name"))
	name := filepath.Base(rawName)
	if name == "" || name == "." || name == ".." || strings.Contains(rawName, "..") || name != rawName {
		writeErr(w, http.StatusBadRequest, "无效的文件名")
		return
	}

	// 鉴权顺序：a) 携带 exp/sig 时严格按签名校验（失败即 403）；b) 登录用户或有效入站 API Key；c) 过渡期兼容开关；d) 拒绝 401
	q := r.URL.Query()
	authorized := false
	if q.Has("exp") || q.Has("sig") {
		if !s.verifyOpenAiFileSig(name, q.Get("exp"), q.Get("sig"), time.Now()) {
			writeErr(w, http.StatusForbidden, "文件访问签名无效或已过期")
			return
		}
		authorized = true
	}
	if !authorized {
		if _, user, errCode, _ := s.verifyAnyRequestUser(r); errCode == 0 && user != nil && user.Role != "c_user" {
			authorized = true
		}
	}
	if !authorized {
		if apiKey := s.extractInboundAPIKeyFromRequest(r); apiKey != "" {
			if k, err := s.store.FindActiveInboundKey(apiKey); err == nil && k != nil {
				authorized = true
			}
		}
	}
	if !authorized && strings.TrimSpace(os.Getenv("BEIKE_OPEN_FILES_ALLOW_ANON")) == "1" {
		authorized = true
	}
	if !authorized {
		writeErr(w, http.StatusUnauthorized, "缺少有效的文件访问签名或身份凭据")
		return
	}

	full := filepath.Join(s.store.DataDir(), "ai-outputs", name)
	if _, err := os.Stat(full); err != nil {
		writeErr(w, http.StatusNotFound, "文件不存在")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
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
