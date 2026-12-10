package aigateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type VideoInvokeRequest struct {
	Model         string   `json:"model"`
	Prompt        string   `json:"prompt"`
	AspectRatio   string   `json:"aspectRatio"`
	Resolution    string   `json:"resolution"`
	Duration      int      `json:"duration"`
	GenerateAudio *bool    `json:"generateAudio"`
	FirstFrame    string   `json:"firstFrame"`
	LastFrame     string   `json:"lastFrame"`
	Images        []string `json:"images"`
	Videos        []string `json:"videos"`
	Audios        []string `json:"audios"`
	Seed          *int64   `json:"seed"`
	SiteID         int64    `json:"siteId"`
	StrictSelfHost bool     `json:"strictSelfHost,omitempty"`
	ScopeType     string   `json:"scopeType"`
	ProjectKey    string   `json:"projectKey"`
	DisablePE     bool     `json:"disablePe"`
	CreatedBy     string   `json:"createdBy"`
	OwnerSubject  string   `json:"-"`
	ClientIP      string   `json:"clientIp"`
}

// SubmitVideoGeneration 统一异步提交视频生成任务（中国站优先，所有模型默认开启 PE）
func SubmitVideoGeneration(ctx context.Context, st *store.Store, req VideoInvokeRequest) (*model.AiTask, error) {
	started := time.Now()
	catalog, _ := st.ListAiModels()
	canonical, modelMeta := CanonicalizeModelInput(req.Model, catalog)
	if canonical == "" {
		return nil, errors.New("请指定视频模型名称")
	}
	var aliases []string
	var modelPreferredSiteIDs []int64
	if modelMeta != nil {
		aliases = modelMeta.Aliases
		modelPreferredSiteIDs = modelMeta.PreferredSiteIDs
	}

	sites, err := st.ListAiProviderSites(true)
	if err != nil {
		return nil, err
	}
	rctx := ResolveRouteContextForProject(st, req.ProjectKey)
	matchCtx := rctx
	if req.StrictSelfHost {
		matchCtx.TokenIsolationMode = ""
	}
	candidates := MatchSitesForModelWithContext(sites, canonical, aliases, req.SiteID, modelPreferredSiteIDs, matchCtx)
	if len(candidates) == 0 {
		if rctx.ProjectKey != "" && rctx.TokenIsolationMode == TokenIsolationStrict && !req.StrictSelfHost {
			return nil, fmt.Errorf("项目「%s」已开启严格令牌隔离，未找到绑定该项目且支持视频模型「%s」的专属分组令牌，请在「渠道与密钥」配置对应分组令牌并授权该项目", rctx.ProjectKey, canonical)
		}
		return nil, fmt.Errorf("未找到支持视频模型「%s」的已启用站点，请先配置对应中国站或聚合站 Key", canonical)
	}
	if req.StrictSelfHost {
		selfHostOnly := make([]model.AiProviderSite, 0, len(candidates))
		for _, site := range candidates {
			if ResolveProtocol(site) == "minimax_h3" {
				selfHostOnly = append(selfHostOnly, site)
			}
		}
		if len(selfHostOnly) == 0 {
			return nil, fmt.Errorf("当前仅允许使用自建算力路由，未找到支持视频模型「%s」的可用自建站点", canonical)
		}
		candidates = selfHostOnly
	}

	family := VideoFamily(canonical)
	duration := req.Duration
	if duration <= 0 {
		duration = 5
	}
	ratio := NormalizeVideoRatio(family, req.AspectRatio)
	resolution := NormalizeVideoResolutionForModel(canonical, req.Resolution, modelMeta)

	peEnabled := !req.DisablePE
	if modelMeta != nil && !modelMeta.PEEnabled {
		peEnabled = false
	}
	if req.StrictSelfHost {
		peEnabled = false
	}
	finalPrompt, peMode := EnhanceMediaPromptWithContext(ctx, sites, "video", canonical, req.Prompt, ratio, duration, peEnabled, rctx)

	scopeType := req.ScopeType
	if scopeType == "" {
		scopeType = "global"
	}
	taskID := NewTaskID("ai_vid")
	genAudio := true
	if req.GenerateAudio != nil {
		genAudio = *req.GenerateAudio
	}

	var lastErr error
	var lastRaw string
	lastSite := candidates[0]

	for _, site := range candidates {
		if ctx.Err() != nil {
			if lastErr == nil {
				lastErr = ctx.Err()
			}
			break
		}
		lastSite = site
		proto := ResolveProtocol(site)
		wireModel := ResolveWireModel(site, canonical)
		root := normalizeRootURL(site.BaseURL)

		plan, buildErr := buildVideoSubmitPlan(ctx, site, proto, family, wireModel, canonical, finalPrompt, ratio, resolution, duration, genAudio, peEnabled, req)
		if buildErr != nil {
			lastErr = buildErr
			if ctx.Err() != nil {
				break
			}
			continue
		}

		var acceptedStatus int
		var acceptedURL string
		var acceptedRaw []byte
		var acceptedData map[string]any
		var callErr error
		var routeRejected bool

		for idx, ep := range plan.SubmitURLs {
			if ctx.Err() != nil {
				if lastErr == nil {
					lastErr = ctx.Err()
				}
				callErr = ctx.Err()
				break
			}
			bodyObj := plan.Payload
			if len(plan.EndpointPayloads) > idx && plan.EndpointPayloads[idx] != nil {
				bodyObj = plan.EndpointPayloads[idx]
			}
			var status int
			var raw []byte
			if plan.MultipartForm && ep == root+"/v1/videos" {
				status, raw, callErr = postMultipartFormFields(ctx, ep, site.APIKey, bodyObj)
			} else {
				headers := map[string]string{"Authorization": "Bearer " + site.APIKey}
				for k, v := range plan.Headers {
					headers[k] = v
				}
				status, raw, callErr = doHTTPJSON(ctx, http.MethodPost, ep, headers, bodyObj, 90*time.Second)
			}
			if callErr != nil {
				lastErr = callErr
				break
			}
			acceptedStatus, acceptedURL, acceptedRaw = status, ep, raw
			lastRaw = string(raw)
			acceptedData = decodeJSONMapUseNumber(raw)

			saveAndReturnVideoTask := func(upID, pollURL, logMessage string) (*model.AiTask, error) {
				reqJSON, _ := json.Marshal(bodyObj)
				dur := time.Since(started).Milliseconds()
				task := model.AiTask{
					TaskID:         taskID,
					Modality:       "video",
					ScopeType:      scopeType,
					ProjectKey:     req.ProjectKey,
					ModelID:        canonical,
					WireModel:      wireModel,
					SiteID:         site.ID,
					SiteName:       site.Name,
					SiteBaseURL:    site.BaseURL,
					UpstreamTaskID: upID,
					SubmitURL:      acceptedURL,
					PollURL:        pollURL,
					Status:         "RUNNING",
					Progress:       "10%",
					PEEnabled:      peEnabled,
					PEMode:         peMode,
					RawPrompt:      strings.TrimSpace(req.Prompt),
					FinalPrompt:    finalPrompt,
					RequestJSON:    truncateString(string(reqJSON), 4000),
					RawResponse:    truncateString(lastRaw, 8000),
					DurationMs:     dur,
					CreatedBy:      req.CreatedBy,
					OwnerSubject:   req.OwnerSubject,
				}
				if err := saveAcceptedTask(st, task); err != nil {
					return nil, err
				}
				_ = st.InsertPullLog(model.PullLog{
					Direction:  "outbound",
					ScopeType:  scopeType,
					Channel:    FormatSiteChannelLabel(site),
					Endpoint:   acceptedURL,
					ModelName:  canonical,
					TaskID:     taskID,
					ClientIP:   req.ClientIP,
					SignValid:  true,
					StatusCode: acceptedStatus,
					Message:    logMessage + "（upstream=" + upID + "）",
					DurationMs: dur,
				})
				return &task, nil
			}

			if status >= 200 && status < 300 {
				upID := extractVideoTaskID(family, acceptedData)
				if upID != "" {
					var pollURL string
					if idx < len(plan.PollURLs) {
						pollURL = strings.ReplaceAll(plan.PollURLs[idx], "{taskId}", upID)
					} else if len(plan.PollURLs) > 0 {
						pollURL = strings.ReplaceAll(plan.PollURLs[0], "{taskId}", upID)
					}
					return saveAndReturnVideoTask(upID, pollURL, "视频异步任务已提交")
				}
			} else if family == "sandai" {
				// Sand AI 错误体若携带 details.generation_id，说明上游已创建任务，必须直接转入恢复轮询防止重复扣费
				if recID := extractSandRecoveryGenerationID(acceptedData); recID != "" {
					pollURL := root + "/v2/generations/" + recID
					if idx < len(plan.PollURLs) && strings.Contains(plan.PollURLs[idx], "/v2/generations/") {
						pollURL = strings.ReplaceAll(plan.PollURLs[idx], "{taskId}", recID)
					}
					return saveAndReturnVideoTask(recID, pollURL, "Sand AI 异常响应携带 generation_id，已自动转入恢复轮询")
				}
			}

			if !ShouldFallbackRoute(status, raw) {
				routeRejected = true
				break
			}
		}

		if callErr != nil {
			if ctx.Err() != nil || !isPreConnectNetworkError(callErr) {
				break
			}
			continue
		}
		if acceptedStatus < 200 || acceptedStatus >= 300 {
			lastErr = fmt.Errorf("[%s] %s", site.Name, ExtractUpstreamError(acceptedData, acceptedRaw, acceptedStatus))
			if routeRejected {
				break
			}
		} else {
			if lastErr == nil {
				lastErr = fmt.Errorf("[%s] 响应未返回视频 task_id", site.Name)
			}
			if routeRejected {
				break
			}
		}
	}

	dur := time.Since(started).Milliseconds()
	errText := "视频任务提交失败"
	if lastErr != nil {
		errText = lastErr.Error()
	}
	saveErr := st.SaveAiTask(model.AiTask{
		TaskID:       taskID,
		Modality:     "video",
		ScopeType:    scopeType,
		ProjectKey:   req.ProjectKey,
		ModelID:      canonical,
		SiteID:       lastSite.ID,
		SiteName:     lastSite.Name,
		SiteBaseURL:  lastSite.BaseURL,
		Status:       "FAILED",
		Progress:     "0%",
		PEEnabled:    peEnabled,
		PEMode:       peMode,
		RawPrompt:    strings.TrimSpace(req.Prompt),
		FinalPrompt:  finalPrompt,
		RawResponse:  truncateString(lastRaw, 4000),
		ErrorMsg:     errText,
		DurationMs:   dur,
		CreatedBy:    req.CreatedBy,
		OwnerSubject: req.OwnerSubject,
	})
	_ = st.InsertPullLog(model.PullLog{
		Direction:  "outbound",
		ScopeType:  scopeType,
		Channel:    "外部模型-视频",
		Endpoint:   "/videos/generations",
		ModelName:  canonical,
		TaskID:     taskID,
		ClientIP:   req.ClientIP,
		SignValid:  true,
		StatusCode: 502,
		Message:    errText,
		DurationMs: dur,
	})
	if saveErr != nil {
		return nil, errors.Join(errors.New(errText), fmt.Errorf("任务 %s 的失败记录未能保存：%w", taskID, saveErr))
	}
	return nil, errors.New(errText)
}

type videoSubmitPlan struct {
	SubmitURLs       []string
	PollURLs         []string
	Headers          map[string]string
	Payload          map[string]any
	EndpointPayloads []map[string]any
	MultipartForm    bool
}

func buildVideoSubmitPlan(
	ctx context.Context,
	site model.AiProviderSite,
	proto, family, wireModel, canonical, prompt, ratio, resolution string,
	duration int,
	genAudio, peEnabled bool,
	req VideoInvokeRequest,
) (videoSubmitPlan, error) {
	root := normalizeRootURL(site.BaseURL)

	switch family {
	case "sandai":
		hasFrames := strings.TrimSpace(req.FirstFrame) != "" || strings.TrimSpace(req.LastFrame) != ""
		if hasFrames {
			content := []map[string]any{}
			if prompt != "" {
				content = append(content, map[string]any{"type": "text", "text": prompt})
			}
			if ff := strings.TrimSpace(req.FirstFrame); ff != "" {
				ref, err := resolveSandAssetRef(ctx, root, site.APIKey, ff, false)
				if err != nil {
					return videoSubmitPlan{}, err
				}
				content = append(content, map[string]any{"type": "image_url", "role": "first_frame", "image_url": map[string]any{"url": ref}})
			}
			if lf := strings.TrimSpace(req.LastFrame); lf != "" {
				ref, err := resolveSandAssetRef(ctx, root, site.APIKey, lf, false)
				if err != nil {
					return videoSubmitPlan{}, err
				}
				content = append(content, map[string]any{"type": "image_url", "role": "last_frame", "image_url": map[string]any{"url": ref}})
			}
			body := map[string]any{
				"model":          "magi-2",
				"content":        content,
				"duration":       clampInt(duration, 4, 30),
				"ratio":          ratio,
				"resolution":     "1080p",
				"generate_audio": genAudio,
				"enhance_prompt": peEnabled,
				"watermark":      false,
			}
			if req.Seed != nil && *req.Seed != -1 {
				body["seed"] = *req.Seed
			}
			p := root + "/compatible/ark/api/v3/contents/generations/tasks"
			return videoSubmitPlan{SubmitURLs: []string{p}, PollURLs: []string{p + "/{taskId}"}, Payload: body}, nil
		}

		// 原生 /v2/generations
		parts := []map[string]any{{"type": "text", "text": prompt}}
		for _, img := range cleanStringList(req.Images) {
			refObj, err := resolveSandV2MediaObj(ctx, root, site.APIKey, img)
			if err != nil {
				return videoSubmitPlan{}, err
			}
			parts = append(parts, map[string]any{"type": "reference_image", "image": refObj})
		}
		for _, vid := range cleanStringList(req.Videos) {
			refObj, err := resolveSandV2MediaObj(ctx, root, site.APIKey, vid)
			if err != nil {
				return videoSubmitPlan{}, err
			}
			parts = append(parts, map[string]any{"type": "reference_video", "video": refObj})
		}
		for _, aud := range cleanStringList(req.Audios) {
			refObj, err := resolveSandV2MediaObj(ctx, root, site.APIKey, aud)
			if err != nil {
				return videoSubmitPlan{}, err
			}
			parts = append(parts, map[string]any{"type": "reference_audio", "audio": refObj})
		}
		body := map[string]any{
			"model":         "magi-2",
			"parts":         parts,
			"duration":      clampInt(duration, 4, 30),
			"aspectRatio":   ratio,
			"resolution":    "1080p",
			"generateAudio": genAudio,
			"enhancePrompt": peEnabled,
			"watermark":     false,
		}
		if req.Seed != nil && *req.Seed != -1 {
			body["seed"] = *req.Seed
		}
		p := root + "/v2/generations"
		return videoSubmitPlan{SubmitURLs: []string{p}, PollURLs: []string{p + "/{taskId}"}, Payload: body}, nil

	case "seedance":
		content := []map[string]any{{"type": "text", "text": prompt}}
		if ff := strings.TrimSpace(req.FirstFrame); ff != "" {
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": ff}, "role": "first_frame"})
		}
		if lf := strings.TrimSpace(req.LastFrame); lf != "" {
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": lf}, "role": "last_frame"})
		}
		for _, img := range cleanStringList(req.Images) {
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": img}, "role": "reference_image"})
		}
		for _, vid := range cleanStringList(req.Videos) {
			content = append(content, map[string]any{"type": "video_url", "video_url": map[string]string{"url": vid}, "role": "reference_video"})
		}
		body := map[string]any{
			"model":          wireModel,
			"content":        content,
			"duration":       clampInt(duration, 4, 30),
			"ratio":          ratio,
			"resolution":     strings.ToLower(resolution),
			"generate_audio": genAudio,
		}
		if proto == "volc_ark" {
			p := root + "/api/v3/contents/generations/tasks"
			return videoSubmitPlan{SubmitURLs: []string{p}, PollURLs: []string{p + "/{taskId}"}, Payload: body}, nil
		}
		flatBody := map[string]any{
			"model": wireModel, "prompt": prompt, "duration": duration,
			"aspect_ratio": ratio, "ratio": ratio, "resolution": strings.ToLower(resolution), "generate_audio": genAudio,
		}
		if len(req.Images) > 0 {
			flatBody["images"] = cleanStringList(req.Images)
		}
		if strings.TrimSpace(req.FirstFrame) != "" {
			flatBody["images"] = append([]string{strings.TrimSpace(req.FirstFrame)}, cleanStringList(req.Images)...)
		}
		return videoSubmitPlan{
			SubmitURLs: []string{
				root + "/seedance/v3/contents/generations/tasks",
				root + "/v2/videos/generations",
				root + "/v1/videos",
			},
			PollURLs: []string{
				root + "/seedance/v3/contents/generations/tasks/{taskId}",
				root + "/v2/videos/generations/{taskId}",
				root + "/v1/videos/{taskId}",
			},
			Payload:          body,
			EndpointPayloads: []map[string]any{body, flatBody, flatBody},
		}, nil

	case "wan":
		media := make([]map[string]string, 0)
		if ff := strings.TrimSpace(req.FirstFrame); ff != "" {
			media = append(media, map[string]string{"type": "first_frame", "url": ff})
		}
		if lf := strings.TrimSpace(req.LastFrame); lf != "" {
			media = append(media, map[string]string{"type": "last_frame", "url": lf})
		}
		for _, img := range cleanStringList(req.Images) {
			media = append(media, map[string]string{"type": "reference_image", "url": img})
		}
		for _, vid := range cleanStringList(req.Videos) {
			media = append(media, map[string]string{"type": "reference_video", "url": vid})
		}
		input := map[string]any{"prompt": prompt}
		if len(media) > 0 {
			input["media"] = media
		}
		body := map[string]any{
			"model": wireModel,
			"input": input,
			"parameters": map[string]any{
				"resolution":    strings.ToUpper(resolution),
				"ratio":         ratio,
				"duration":      clampInt(duration, 2, 30),
				"audio":         genAudio,
				"prompt_extend": peEnabled,
				"watermark":     false,
			},
		}
		headers := map[string]string{"X-DashScope-Async": "enable"}
		const subPath = "/api/v1/services/aigc/video-generation/video-synthesis"
		const qryPath = "/api/v1/tasks/{taskId}"
		if proto == "dashscope" {
			return videoSubmitPlan{SubmitURLs: []string{root + subPath}, PollURLs: []string{root + qryPath}, Headers: headers, Payload: body}, nil
		}
		if isComflyHost(site.BaseURL) {
			return videoSubmitPlan{
				SubmitURLs: []string{root + "/qwen" + subPath, root + "/v2/videos/generations"},
				PollURLs:   []string{root + "/qwen" + qryPath, root + "/v2/videos/generations/{taskId}"},
				Headers:    headers,
				Payload:    body,
			}, nil
		}
		return videoSubmitPlan{
			SubmitURLs: []string{root + "/wan" + subPath, root + "/qwen" + subPath, root + subPath, root + "/v2/videos/generations"},
			PollURLs:   []string{root + "/wan" + qryPath, root + "/qwen" + qryPath, root + qryPath, root + "/v2/videos/generations/{taskId}"},
			Headers:    headers,
			Payload:    body,
		}, nil

	case "minimax":
		res := "768P"
		if strings.Contains(strings.ToUpper(resolution), "1080") || strings.Contains(strings.ToUpper(resolution), "2K") {
			res = "1080P"
		}
		content := []map[string]any{{"type": "text", "text": prompt}}
		if ff := strings.TrimSpace(req.FirstFrame); ff != "" {
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": ff}, "role": "first_frame"})
		}
		if lf := strings.TrimSpace(req.LastFrame); lf != "" {
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": lf}, "role": "last_frame"})
		}
		for _, img := range cleanStringList(req.Images) {
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": img}, "role": "reference_image"})
		}
		for _, vid := range cleanStringList(req.Videos) {
			content = append(content, map[string]any{"type": "video_url", "video_url": map[string]string{"url": vid}, "role": "reference_video"})
		}

		officialBody := map[string]any{
			"model":            wireModel,
			"content":          content,
			"duration":         clampInt(duration, 4, 15),
			"resolution":       res,
			"ratio":            ratio,
			"prompt_optimizer": peEnabled,
		}
		if officialBody["model"] == "" {
			officialBody["model"] = "MiniMax-H3-Max"
		}
		if proto == "minimax_cn" {
			return videoSubmitPlan{
				SubmitURLs: []string{root + "/v2/video_generation"},
				PollURLs:   []string{root + "/v2/query/video_generation/{taskId}"},
				Payload:    officialBody,
			}, nil
		}
		if isSoonStudioHost(site.BaseURL) {
			return videoSubmitPlan{
				SubmitURLs: []string{root + "/minimax/v2/video_generation"},
				PollURLs:   []string{root + "/minimax/v2/query/video_generation/{taskId}"},
				Payload:    officialBody,
			}, nil
		}
		// Comfly 及通用聚合站兼容格式
		mode := "text-to-video"
		var imgUrls []string
		if ff := strings.TrimSpace(req.FirstFrame); ff != "" {
			mode = "image-to-video"
			imgUrls = append(imgUrls, ff)
		}
		if lf := strings.TrimSpace(req.LastFrame); lf != "" {
			imgUrls = append(imgUrls, lf)
		}
		imgUrls = append(imgUrls, cleanStringList(req.Images)...)
		if len(imgUrls) > 0 && mode == "text-to-video" {
			mode = "multimodal-to-video"
		}
		relayBody := map[string]any{
			"model":            wireModel,
			"prompt":           prompt,
			"seconds":          strconv.Itoa(clampInt(duration, 4, 15)),
			"aspect_ratio":     ratio,
			"resolution":       res,
			"mode":             mode,
			"prompt_optimizer": peEnabled,
		}
		if relayBody["model"] == "" {
			relayBody["model"] = "MiniMax-H3-Max"
		}
		if len(imgUrls) > 0 {
			relayBody["imageUrls"] = imgUrls
		}
		if isComflyHost(site.BaseURL) {
			return videoSubmitPlan{
				SubmitURLs:    []string{root + "/v1/videos"},
				PollURLs:      []string{root + "/v1/videos/{taskId}"},
				Payload:       relayBody,
				MultipartForm: true,
			}, nil
		}
		return videoSubmitPlan{
			SubmitURLs:       []string{root + "/v1/videos", root + "/v2/videos/generations", root + "/minimax/v2/video_generation"},
			PollURLs:         []string{root + "/v1/videos/{taskId}", root + "/v2/videos/generations/{taskId}", root + "/minimax/v2/query/video_generation/{taskId}"},
			Payload:          relayBody,
			EndpointPayloads: []map[string]any{relayBody, relayBody, officialBody},
		}, nil

	case "vidu":
		ff := strings.TrimSpace(req.FirstFrame)
		lf := strings.TrimSpace(req.LastFrame)
		refImgs := cleanStringList(req.Images)
		isFirstFrameOnly := ff != "" && lf == "" && len(refImgs) == 0
		body := map[string]any{
			"model":      wireModel,
			"prompt":     prompt,
			"duration":   clampInt(duration, 3, 16),
			"resolution": strings.ToLower(resolution),
			"audio":      genAudio,
		}
		if isFirstFrameOnly {
			// Vidu 仅 img2video 首帧模式支持 is_rec，reference2video 传递该字段会报 unsupported reference request field is_rec
			body["is_rec"] = peEnabled
		}
		var imgs []string
		if ff != "" {
			imgs = append(imgs, ff)
		}
		if lf != "" {
			imgs = append(imgs, lf)
		}
		imgs = append(imgs, refImgs...)
		if len(imgs) > 0 {
			body["images"] = imgs
		} else {
			body["aspect_ratio"] = ratio
		}
		if req.Seed != nil && *req.Seed >= 0 {
			body["seed"] = *req.Seed
		}
		if proto == "vidu" {
			entSubmit := root + "/ent/v2/reference2video"
			if isFirstFrameOnly {
				entSubmit = root + "/ent/v2/img2video"
			} else if len(imgs) == 0 {
				entSubmit = root + "/ent/v2/text2video"
			}
			return videoSubmitPlan{
				SubmitURLs: []string{entSubmit},
				PollURLs:   []string{root + "/ent/v2/tasks/{taskId}/creations"},
				Headers:    map[string]string{"Authorization": "Token " + strings.TrimSpace(site.APIKey)},
				Payload:    body,
			}, nil
		}
		primarySubmit := root + "/vidu/v2/reference2video"
		if isFirstFrameOnly {
			primarySubmit = root + "/vidu/v2/img2video"
		} else if len(imgs) == 0 {
			primarySubmit = root + "/vidu/v2/text2video"
		}
		return videoSubmitPlan{
			SubmitURLs: []string{primarySubmit, root + "/v2/videos/generations", root + "/v1/videos"},
			PollURLs:   []string{root + "/vidu/v2/tasks/{taskId}/creations", root + "/v2/videos/generations/{taskId}", root + "/v1/videos/{taskId}"},
			Payload:    body,
		}, nil

	case "kling":
		body := map[string]any{
			"model":        wireModel,
			"model_name":   wireModel,
			"prompt":       prompt,
			"duration":     clampInt(duration, 3, 30),
			"aspect_ratio": ratio,
			"resolution":   strings.ToLower(resolution),
			"sound":        map[bool]string{true: "on", false: "off"}[genAudio],
		}
		var imgs []string
		if ff := strings.TrimSpace(req.FirstFrame); ff != "" {
			imgs = append(imgs, ff)
		}
		if lf := strings.TrimSpace(req.LastFrame); lf != "" {
			imgs = append(imgs, lf)
		}
		imgs = append(imgs, cleanStringList(req.Images)...)
		if len(imgs) > 0 {
			body["images"] = imgs
			body["image"] = imgs[0]
		}
		if proto == "kling" {
			if len(imgs) > 0 {
				return videoSubmitPlan{
					SubmitURLs: []string{root + "/v1/videos/image2video"},
					PollURLs:   []string{root + "/v1/videos/image2video/{taskId}"},
					Payload:    body,
				}, nil
			}
			return videoSubmitPlan{
				SubmitURLs: []string{root + "/v1/videos/text2video"},
				PollURLs:   []string{root + "/v1/videos/text2video/{taskId}"},
				Payload:    body,
			}, nil
		}
		return videoSubmitPlan{
			SubmitURLs: []string{root + "/v2/videos/generations", root + "/v1/videos"},
			PollURLs:   []string{root + "/v2/videos/generations/{taskId}", root + "/v1/videos/{taskId}"},
			Payload:    body,
		}, nil

	default:
		body := map[string]any{
			"model":        wireModel,
			"prompt":       prompt,
			"duration":     duration,
			"aspect_ratio": ratio,
			"resolution":   resolution,
		}
		if len(req.Images) > 0 {
			body["images"] = cleanStringList(req.Images)
		}
		if req.Seed != nil && *req.Seed >= 0 {
			body["seed"] = *req.Seed
		}
		return videoSubmitPlan{
			SubmitURLs: []string{root + "/v2/videos/generations", root + "/v1/videos"},
			PollURLs:   []string{root + "/v2/videos/generations/{taskId}", root + "/v1/videos/{taskId}"},
			Payload:    body,
		}, nil
	}
}

func resolveSandV2MediaObj(ctx context.Context, root, apiKey, rawRef string) (map[string]string, error) {
	ref, err := resolveSandAssetRef(ctx, root, apiKey, rawRef, true)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(ref, "http") {
		return map[string]string{"url": ref}, nil
	}
	return map[string]string{"assetId": strings.TrimPrefix(ref, "asset://")}, nil
}

func resolveSandAssetRef(ctx context.Context, root, apiKey, rawRef string, v2 bool) (string, error) {
	v := strings.TrimSpace(rawRef)
	if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "asset://") {
		return v, nil
	}
	if !strings.HasPrefix(v, "data:") {
		return v, nil
	}
	head, b64, ok := strings.Cut(v, ",")
	if !ok {
		return "", errors.New("无效的 DataURL 参考素材")
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", err
	}
	ext := ".png"
	switch {
	case strings.Contains(head, "jpeg"), strings.Contains(head, "jpg"):
		ext = ".jpg"
	case strings.Contains(head, "webp"):
		ext = ".webp"
	case strings.Contains(head, "mp4"):
		ext = ".mp4"
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", "reference"+ext)
	if err != nil {
		return "", err
	}
	_, _ = part.Write(raw)
	_ = writer.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, root+"/v1/assets", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := (&http.Client{Timeout: 90 * time.Second, Transport: sharedGatewayTransport}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Sand AI 上传参考素材失败 (HTTP %d)", resp.StatusCode)
	}
	var receipt struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(respRaw, &receipt) != nil || receipt.ID <= 0 {
		return "", errors.New("Sand AI 素材上传未返回有效资产 ID")
	}
	return fmt.Sprintf("asset://%d", receipt.ID), nil
}

func postMultipartFormFields(ctx context.Context, endpoint, apiKey string, fields map[string]any) (int, []byte, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for k, v := range fields {
		switch val := v.(type) {
		case string:
			_ = writer.WriteField(k, val)
		case bool:
			_ = writer.WriteField(k, strconv.FormatBool(val))
		case []string:
			for _, item := range val {
				_ = writer.WriteField(k, item)
			}
		}
	}
	_ = writer.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := (&http.Client{Timeout: 90 * time.Second, Transport: sharedGatewayTransport}).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, raw, err
}

func extractSandRecoveryGenerationID(data map[string]any) string {
	if data == nil {
		return ""
	}
	if details, ok := data["details"].(map[string]any); ok {
		if id := firstNonEmptyString(details, "generation_id", "generationId", "id"); id != "" {
			return id
		}
	}
	if errObj, ok := data["error"].(map[string]any); ok {
		if details, ok := errObj["details"].(map[string]any); ok {
			if id := firstNonEmptyString(details, "generation_id", "generationId", "id"); id != "" {
				return id
			}
		}
	}
	return ""
}

func extractVideoTaskID(family string, data map[string]any) string {
	if data == nil {
		return ""
	}
	if family == "sandai" {
		if id := firstNonEmptyString(data, "id", "task_id", "generation_id"); id != "" {
			return id
		}
		return extractSandRecoveryGenerationID(data)
	}
	if task, ok := data["task"].(map[string]any); ok {
		if id := firstNonEmptyString(task, "id", "task_id"); id != "" {
			return id
		}
	}
	if out, ok := data["output"].(map[string]any); ok {
		if id := firstNonEmptyString(out, "task_id", "id"); id != "" {
			return id
		}
	}
	if nested, ok := data["data"].(map[string]any); ok {
		if id := firstNonEmptyString(nested, "task_id", "id"); id != "" {
			return id
		}
	}
	if id := firstNonEmptyString(data, "task_id", "id", "request_id"); id != "" {
		return id
	}
	if s, ok := data["data"].(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s)
	}
	return ""
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}
