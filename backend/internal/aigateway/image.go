package aigateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	_ "golang.org/x/image/webp"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type ImageInvokeRequest struct {
	Model              string         `json:"model"`
	Prompt             string         `json:"prompt"`
	AspectRatio        string         `json:"aspectRatio"`
	Resolution         string         `json:"resolution"`
	Size               string         `json:"size"`
	Quality            string         `json:"quality"`
	N                  int            `json:"n,omitempty"`
	OutputFormat       string         `json:"outputFormat,omitempty"`
	Refs               []string       `json:"refs"`
	Mask               string         `json:"mask,omitempty"`
	NegativePrompt     string         `json:"negativePrompt,omitempty"`
	GuidanceScale      *float64       `json:"guidanceScale,omitempty"`
	NumInferenceSteps  *int           `json:"numInferenceSteps,omitempty"`
	Lora               string         `json:"lora"`
	LoraScale          *float64       `json:"loraScale"`
	Seed               *int64         `json:"seed"`
	MinGenerationArea  *int           `json:"minGenerationArea"`
	TaskType           string         `json:"taskType"`
	Async              *bool          `json:"async"`
	Webhook            string         `json:"webhook,omitempty"`
	SiteID             int64          `json:"siteId"`
	ExcludeSiteIDs     []int64        `json:"excludeSiteIds,omitempty"`
	StrictSelfHost     bool           `json:"strictSelfHost,omitempty"`
	ScopeType          string         `json:"scopeType"`
	ProjectKey         string         `json:"projectKey"`
	DisablePE          bool           `json:"disablePe"`
	Extra              map[string]any `json:"extra,omitempty"`
	CreatedBy          string         `json:"createdBy"`
	OwnerSubject       string         `json:"-"`
	ClientIP           string         `json:"clientIp"`
	AllowLocalRefPaths bool           `json:"-"`
}

// ErrLocalRefPathForbidden 表示外部未授权调用尝试读取服务端本地参考图路径时返回权限拒绝。
var ErrLocalRefPathForbidden = errors.New("外部接口禁止直接读取服务端本地参考图路径")

func allCandidatesMiniMaxH3(sites []model.AiProviderSite) bool {
	if len(sites) == 0 {
		return false
	}
	for _, s := range sites {
		if ResolveProtocol(s) != "minimax_h3" {
			return false
		}
	}
	return true
}

// SubmitImageGeneration 提交绘图任务（支持按项目/请求自定义 1K/2K/4K、尺寸与画质，并开启全局 PE）
func SubmitImageGeneration(ctx context.Context, st *store.Store, req ImageInvokeRequest) (*model.AiTask, error) {
	started := time.Now()
	refs := cleanStringList(req.Refs)
	if !req.AllowLocalRefPaths {
		for _, ref := range refs {
			if isLocalServerRefPath(ref) {
				return nil, ErrLocalRefPathForbidden
			}
		}
		maskRef := strings.TrimSpace(req.Mask)
		if maskRef == "" {
			maskRef = resolveSelfHostExtraString(req.Extra, "mask")
		}
		if isLocalServerRefPath(maskRef) {
			return nil, ErrLocalRefPathForbidden
		}
	}

	catalog, _ := st.ListAiModels()
	canonical, modelMeta := CanonicalizeModelInput(req.Model, catalog)
	if canonical == "" {
		return nil, errors.New("请指定绘图模型名称")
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
		// 严格自建算力直调允许使用未绑项目标签的自建云卡节点
		matchCtx.TokenIsolationMode = ""
	}
	candidates := MatchSitesForModelWithContext(sites, canonical, aliases, req.SiteID, modelPreferredSiteIDs, matchCtx)
	if len(candidates) == 0 {
		if rctx.ProjectKey != "" && rctx.TokenIsolationMode == TokenIsolationStrict && !req.StrictSelfHost {
			return nil, fmt.Errorf("项目「%s」已开启严格令牌隔离，未找到绑定该项目且支持绘图模型「%s」的专属分组令牌，请在「渠道与定价」配置对应分组令牌并授权该项目", rctx.ProjectKey, canonical)
		}
		return nil, fmt.Errorf("未找到支持绘图模型「%s」的已启用站点", canonical)
	}
	if req.StrictSelfHost {
		selfHostOnly := make([]model.AiProviderSite, 0, len(candidates))
		for _, site := range candidates {
			if ResolveProtocol(site) == "minimax_h3" {
				selfHostOnly = append(selfHostOnly, site)
			}
		}
		if len(selfHostOnly) == 0 {
			return nil, fmt.Errorf("当前仅允许使用自建算力路由，未找到支持绘图模型「%s」的可用自建站点", canonical)
		}
		// 严格自建模式下若调用方显式排除了全部自建站点，禁止退回或静默放行，直接报错阻断
		if len(req.ExcludeSiteIDs) > 0 {
			excluded := make(map[int64]bool, len(req.ExcludeSiteIDs))
			for _, id := range req.ExcludeSiteIDs {
				if id > 0 {
					excluded[id] = true
				}
			}
			remaining := make([]model.AiProviderSite, 0, len(selfHostOnly))
			for _, site := range selfHostOnly {
				if !excluded[site.ID] {
					remaining = append(remaining, site)
				}
			}
			if len(remaining) == 0 {
				return nil, fmt.Errorf("当前仅允许使用自建算力路由，支持绘图模型「%s」的自建站点均已被排除", canonical)
			}
			selfHostOnly = remaining
		}
		candidates = selfHostOnly
	} else {
		candidates = filterExcludedSites(candidates, req.ExcludeSiteIDs)
	}

	aspect := strings.TrimSpace(req.AspectRatio)
	if aspect == "" {
		aspect = "1:1"
	}

	peEnabled := !req.DisablePE
	if modelMeta != nil && !modelMeta.PEEnabled {
		peEnabled = false
	}
	if req.StrictSelfHost || strings.TrimSpace(req.Lora) != "" || HasImageIndexMention(req.Prompt) {
		peEnabled = false
	}
	if peEnabled && len(refs) > 0 && allCandidatesMiniMaxH3(candidates) {
		peEnabled = false
	}
	finalPrompt, peMode := EnhanceMediaPromptWithContext(ctx, sites, "image", canonical, req.Prompt, aspect, 0, peEnabled, rctx)

	scopeType := req.ScopeType
	if scopeType == "" {
		scopeType = "global"
	}
	taskID := NewTaskID("ai_img")

	var lastErr error
	var firstTransientErr error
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

		if proto == "minimax_h3" {
			h3Prompt := strings.TrimSpace(req.Prompt)
			if len(refs) == 0 && peEnabled && strings.TrimSpace(req.Lora) == "" {
				h3Prompt = finalPrompt
			}
			directURLs, upTaskID, selfPollURL, acceptedURL, reqSummary, respSummary, acceptedStatus, h3Err := SubmitSelfHostImage(ctx, st, site, req, h3Prompt, aspect, wireModel)
			dur := time.Since(started).Milliseconds()
			if h3Err != nil {
				if errors.Is(h3Err, ErrLocalRefPathForbidden) {
					return nil, h3Err
				}
				lastErr = fmt.Errorf("[%s] %w", site.Name, h3Err)
				if respRaw, ok := respSummary["raw"].(string); ok {
					lastRaw = respRaw
				}
				if ctx.Err() != nil {
					break
				}
				if acceptedStatus > 0 {
					if !ShouldFallbackRoute(acceptedStatus, []byte(lastRaw)) {
						break
					}
					continue
				}
				if !isPreConnectNetworkError(h3Err) {
					break
				}
				continue
			}
			reqJSON, _ := json.Marshal(reqSummary)
			respJSON, _ := json.Marshal(respSummary)
			task := model.AiTask{
				TaskID:         taskID,
				Modality:       "image",
				ScopeType:      scopeType,
				ProjectKey:     req.ProjectKey,
				ModelID:        canonical,
				WireModel:      wireModel,
				SiteID:         site.ID,
				SiteName:       site.Name,
				SiteBaseURL:    site.BaseURL,
				UpstreamTaskID: upTaskID,
				SubmitURL:      acceptedURL,
				PollURL:        selfPollURL,
				Status:         "SUCCEEDED",
				Progress:       "100%",
				ResultURLs:     directURLs,
				PEEnabled:      peEnabled,
				PEMode:         peMode,
				RawPrompt:      strings.TrimSpace(req.Prompt),
				FinalPrompt:    h3Prompt,
				RequestJSON:    truncateString(string(reqJSON), 4000),
				RawResponse:    truncateString(string(respJSON), 8000),
				DurationMs:     dur,
				CreatedBy:      req.CreatedBy,
				OwnerSubject:   req.OwnerSubject,
			}
			logMsg := fmt.Sprintf("英伟达自建 (%s) 生图成功", canonical)
			if len(directURLs) == 0 && upTaskID != "" {
				task.Status = "RUNNING"
				task.Progress = "15%"
				logMsg = fmt.Sprintf("英伟达自建 (%s) 异步任务已提交", canonical)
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
				Message:    logMsg,
				DurationMs: dur,
			})
			return &task, nil
		}

		payload, submitURLs, pollTemplate, useMultipart := buildImageRequestPlan(site, proto, wireModel, canonical, finalPrompt, aspect, req.Resolution, req.Size, req.Quality, refs, peEnabled)

		var acceptedStatus int
		var acceptedURL string
		var acceptedRaw []byte
		var acceptedData map[string]any
		var callErr error
		var routeRejected bool

		for _, ep := range submitURLs {
			if ctx.Err() != nil {
				if lastErr == nil {
					lastErr = ctx.Err()
				}
				callErr = ctx.Err()
				break
			}
			var status int
			var raw []byte
			if useMultipart && strings.Contains(ep, "/images/edits") {
				status, raw, callErr = postMultipartImageEdit(ctx, ep, site.APIKey, payload, refs)
			} else {
				status, raw, callErr = doHTTPJSON(ctx, http.MethodPost, ep, map[string]string{
					"Authorization": "Bearer " + site.APIKey,
				}, payload, 120*time.Second)
			}
			if callErr != nil {
				if errors.Is(callErr, ErrLocalRefPathForbidden) {
					return nil, callErr
				}
				errObj := fmt.Errorf("[%s] %w", site.Name, callErr)
				lastErr = errObj
				if firstTransientErr == nil {
					firstTransientErr = errObj
				}
				break
			}
			// 若 Comfly/OpenAI edits 拒绝 JSON 并提示 multipart form，仅在 400/415 时尝试一次 multipart
			if !useMultipart && strings.Contains(ep, "/images/edits") &&
				(status == http.StatusBadRequest || status == http.StatusUnsupportedMediaType) &&
				strings.Contains(strings.ToLower(string(raw)), "multipart") {
				status, raw, callErr = postMultipartImageEdit(ctx, ep, site.APIKey, payload, refs)
				if callErr != nil {
					if errors.Is(callErr, ErrLocalRefPathForbidden) {
						return nil, callErr
					}
					errObj := fmt.Errorf("[%s] %w", site.Name, callErr)
					lastErr = errObj
					if firstTransientErr == nil {
						firstTransientErr = errObj
					}
					break
				}
			}

			acceptedStatus, acceptedURL, acceptedRaw = status, ep, raw
			lastRaw = string(raw)
			acceptedData = decodeJSONMapUseNumber(raw)

			if status >= 200 && status < 300 {
				break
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
			errMsg := ExtractUpstreamError(acceptedData, acceptedRaw, acceptedStatus)
			lastErr = fmt.Errorf("[%s] %s", site.Name, errMsg)
			if (acceptedStatus == http.StatusTooManyRequests || acceptedStatus >= 500) && firstTransientErr == nil {
				firstTransientErr = lastErr
			}
			if routeRejected && !ShouldFallbackRoute(acceptedStatus, acceptedRaw) {
				break
			}
			continue
		}

		// 解析同步直出或异步任务 ID；若本地/云端保存生成图失败，严禁静默跨站重试引发重复扣费
		upTaskID, directURLs, outErr := extractImageOutcomeContext(ctx, acceptedData, st.DataDir())
		if outErr != nil {
			lastErr = fmt.Errorf("[%s] 保存生成图片失败: %w", site.Name, outErr)
			break
		}
		reqJSON, _ := json.Marshal(payload)
		dur := time.Since(started).Milliseconds()

		task := model.AiTask{
			TaskID:         taskID,
			Modality:       "image",
			ScopeType:      scopeType,
			ProjectKey:     req.ProjectKey,
			ModelID:        canonical,
			WireModel:      wireModel,
			SiteID:         site.ID,
			SiteName:       site.Name,
			SiteBaseURL:    site.BaseURL,
			UpstreamTaskID: upTaskID,
			SubmitURL:      acceptedURL,
			PollURL:        strings.ReplaceAll(pollTemplate, "{base}", root),
			PEEnabled:      peEnabled,
			PEMode:         peMode,
			RawPrompt:      strings.TrimSpace(req.Prompt),
			FinalPrompt:    finalPrompt,
			RequestJSON:    truncateString(string(reqJSON), 4000),
			RawResponse:    truncateString(lastRaw, 8000),
			DurationMs:       dur,
			CreatedBy:        req.CreatedBy,
			OwnerSubject:     req.OwnerSubject,
			EstimatedCostRMB: EstimateModelSiteUnitPriceRMB(site, canonical),
		}

		if len(directURLs) > 0 {
			task.Status = "SUCCEEDED"
			task.Progress = "100%"
			task.ResultURLs = directURLs
		} else if upTaskID != "" {
			task.Status = "RUNNING"
			task.Progress = "15%"
			if task.PollURL != "" {
				task.PollURL = strings.ReplaceAll(task.PollURL, "{taskId}", upTaskID)
			} else {
				task.PollURL = root + "/v1/images/tasks/" + upTaskID
			}
		} else {
			lastErr = fmt.Errorf("[%s] 响应未返回图片地址或 task_id", site.Name)
			if ShouldFallbackRoute(acceptedStatus, acceptedRaw) {
				continue
			}
			break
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
			Message:    "生图提交成功（" + task.Status + "）",
			DurationMs: dur,
		})
		return &task, nil
	}

	dur := time.Since(started).Milliseconds()
	errText := "绘图请求失败"
	if lastErr != nil {
		if firstTransientErr != nil && firstTransientErr != lastErr {
			errText = fmt.Sprintf("%v（备选站点 %v）", firstTransientErr, lastErr)
		} else {
			errText = lastErr.Error()
		}
	}
	saveErr := st.SaveAiTask(model.AiTask{
		TaskID:       taskID,
		Modality:     "image",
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
		Channel:    "外部模型-绘图",
		Endpoint:   "/images/generations",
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

func normalizeCustomImageSize(raw string, maxPixels int64) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	wStr, hStr, ok := strings.Cut(s, "x")
	if !ok {
		return "", false
	}
	w, errW := strconv.ParseInt(strings.TrimSpace(wStr), 10, 64)
	h, errH := strconv.ParseInt(strings.TrimSpace(hStr), 10, 64)
	if errW != nil || errH != nil || w < 256 || h < 256 || w > 4096 || h > 4096 {
		return "", false
	}
	if maxPixels > 0 && w*h > maxPixels {
		return "", false
	}
	return fmt.Sprintf("%dx%d", w, h), true
}

func isGeminiNanoBananaModel(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return strings.Contains(lower, "nano-banana") ||
		strings.Contains(lower, "gemini-3.1-flash") ||
		strings.Contains(lower, "gemini-2.5-flash-image")
}

func buildImageRequestPlan(
	site model.AiProviderSite,
	proto, wireModel, canonical, prompt, aspect, reqResolution, reqSize, reqQuality string,
	refs []string,
	peEnabled bool,
) (payload map[string]any, submitURLs []string, pollTemplate string, useMultipart bool) {
	root := normalizeRootURL(site.BaseURL)
	isArk := proto == "volc_ark"

	// 按项目/调用传入的分辨率档位、画幅比例或合法自定义像素计算最终尺寸与画质
	var finalSize string
	var forcedQuality string
	resTier := strings.ToUpper(strings.TrimSpace(reqResolution))
	qLower := strings.ToLower(strings.TrimSpace(reqQuality))
	isGeminiNano := isGeminiNanoBananaModel(canonical) || isGeminiNanoBananaModel(wireModel)

	switch {
	case IsGptImageModel(canonical):
		if customSz, ok := normalizeCustomImageSize(reqSize, 8294400); ok {
			finalSize = customSz
		} else {
			if resTier == "" {
				resTier = "4K"
			}
			finalSize = ResolveGptImageSize(aspect, resTier)
		}
		switch qLower {
		case "low", "medium", "high":
			forcedQuality = qLower
		case "xhigh", "max":
			if strings.Contains(strings.ToLower(canonical), "2.5") || strings.Contains(strings.ToLower(canonical), "2.6") {
				forcedQuality = qLower
			} else {
				forcedQuality = "high"
			}
		default:
			forcedQuality = "high"
		}
	case IsSeedream55Model(canonical):
		if customSz, ok := normalizeCustomImageSize(reqSize, 0); ok {
			finalSize = customSz
		} else {
			if resTier == "" {
				resTier = "2K"
			}
			finalSize = ResolveSeedreamSize(aspect, resTier, isArk)
		}
	case isGeminiNano:
		lowerModel := strings.ToLower(strings.TrimSpace(wireModel))
		switch {
		case strings.HasSuffix(lowerModel, "-8k"):
			resTier = "8K"
		case strings.HasSuffix(lowerModel, "-4k"):
			resTier = "4K"
		case strings.HasSuffix(lowerModel, "-2k"):
			resTier = "2K"
		case strings.Contains(lowerModel, "flash-lite"):
			resTier = "1K"
		case resTier == "":
			resTier = "2K"
		}
		if isComflyHost(site.BaseURL) {
			switch {
			case strings.EqualFold(wireModel, "gemini-nano-banana-3"):
				switch resTier {
				case "8K":
					wireModel = "gemini-nano-banana-3-8k"
				case "4K":
					wireModel = "gemini-nano-banana-3-4k"
				case "2K":
					wireModel = "gemini-nano-banana-3-2k"
				}
			case strings.EqualFold(wireModel, "gemini-nano-banana-2.1"):
				switch resTier {
				case "4K":
					wireModel = "gemini-nano-banana-2.1-4k"
				case "2K":
					wireModel = "gemini-nano-banana-2.1-2k"
				}
			}
		}
		if customSz, ok := normalizeCustomImageSize(reqSize, 0); ok {
			finalSize = customSz
		} else {
			finalSize = ResolveSeedreamSize(aspect, resTier, false)
		}
	default:
		if customSz, ok := normalizeCustomImageSize(reqSize, 0); ok {
			finalSize = customSz
		} else {
			if resTier == "" {
				resTier = "2K"
			}
			finalSize = ResolveSeedreamSize(aspect, resTier, false)
		}
		forcedQuality = qLower
	}

	// Comfly 下的 Gemini / Nano Banana 系列使用纯净 JSON /v1/images/generations?async=true（传 image 数组 + aspect_ratio + image_size，禁走 multipart 与 size/n/quality）
	if isGeminiNano && isComflyHost(site.BaseURL) {
		payload = map[string]any{
			"model":           wireModel,
			"prompt":          prompt,
			"response_format": "url",
		}
		if aspect != "" && !strings.EqualFold(aspect, "auto") {
			payload["aspect_ratio"] = aspect
			payload["aspectRatio"] = aspect
		}
		if resTier != "" {
			payload["image_size"] = resTier
			payload["imageSize"] = resTier
		}
		if len(refs) > 0 {
			payload["image"] = refs
		}
		return payload, []string{root + "/v1/images/generations?async=true", root + "/v1/images/generations"}, "{base}/v1/images/tasks/{taskId}", false
	}

	payload = map[string]any{
		"model":  wireModel,
		"prompt": prompt,
		"size":   finalSize,
	}
	if forcedQuality != "" {
		payload["quality"] = forcedQuality
	}
	if isGeminiNano && aspect != "" {
		payload["aspect_ratio"] = aspect
		if resTier != "" {
			payload["image_size"] = resTier
		}
	}
	if strings.EqualFold(canonical, "qwen-image-3") && peEnabled {
		payload["prompt_extend"] = true
	}
	if strings.EqualFold(canonical, "minimax-h3-image") && peEnabled {
		payload["prompt_optimizer"] = true
	}
	if !IsSeedream55Model(canonical) {
		payload["n"] = 1
	}

	// 火山方舟 Seedream 5.5 官方接口
	if isArk && IsSeedream55Model(canonical) {
		payload["response_format"] = "url"
		if peEnabled {
			payload["optimize_prompt_options"] = map[string]any{"mode": "standard"}
		}
		if len(refs) > 0 {
			payload["image"] = refs
		}
		return payload, []string{root + "/api/v3/images/generations"}, "", false
	}

	// 聚合网关下的 Seedream 5 系列（v5.5 / v5-flash / v5-pro）
	if IsSeedream55Model(canonical) {
		payload["response_format"] = "url"
		payload["output_format"] = "png"
		payload["sequential_image_generation"] = "disabled"
		payload["watermark"] = false
		if peEnabled {
			payload["optimize_prompt_options"] = map[string]any{"mode": "standard"}
		}
		if len(refs) > 0 {
			payload["image"] = refs
		}
		if isComflyHost(site.BaseURL) {
			return payload, []string{root + "/v1/images/generations?async=true", root + "/v1/images/generations"}, "{base}/v1/images/tasks/{taskId}", false
		}
		return payload, []string{root + "/v1/images/generations?async=true", root + "/v1/images/generations"}, "{base}/v1/images/tasks/{taskId}", false
	}

	// 官方直连生图协议（百炼 DashScope / MiniMax 官方）
	if proto == "dashscope" {
		return payload, []string{root + "/compatible-mode/v1/images/generations", root + "/v1/images/generations"}, "{base}/v1/images/tasks/{taskId}", false
	}
	if proto == "minimax_cn" {
		return payload, []string{root + "/v1/image_generation", root + "/v1/images/generations"}, "", false
	}

	// GPT-Image 系列 / 通用绘图模型
	if len(refs) > 0 {
		delete(payload, "n")
		if len(refs) == 1 {
			payload["image"] = refs[0]
		} else {
			payload["images"] = refs
		}
		if IsGptImageModel(canonical) || isComflyHost(site.BaseURL) {
			useMultipart = true
		}
		if isComflyHost(site.BaseURL) {
			return payload, []string{root + "/v1/images/edits?async=true", root + "/v1/images/edits"}, "{base}/v1/images/tasks/{taskId}", useMultipart
		}
		return payload, []string{root + "/v1/images/edits?async=true", root + "/v1/images/edits", root + "/v1/images/generations?async=true", root + "/v1/images/generations"}, "{base}/v1/images/tasks/{taskId}", useMultipart
	}

	if isComflyHost(site.BaseURL) {
		return payload, []string{root + "/v1/images/generations?async=true", root + "/v1/images/generations"}, "{base}/v1/images/tasks/{taskId}", false
	}
	return payload, []string{root + "/v1/images/generations?async=true", root + "/v1/images/generations"}, "{base}/v1/images/tasks/{taskId}", false
}

type multipartImageFile struct {
	filename string
	mimeType string
	data     []byte
}

func normalizeMultipartImageBytes(idx int, raw []byte) (multipartImageFile, error) {
	if len(raw) == 0 {
		return multipartImageFile{}, fmt.Errorf("第 %d 张参考图内容为空", idx+1)
	}
	const maxMultipartImageBytes = 8 << 20
	mimeType := strings.ToLower(strings.TrimSpace(http.DetectContentType(raw)))
	if len(raw) <= maxMultipartImageBytes {
		switch mimeType {
		case "image/jpeg":
			return multipartImageFile{filename: fmt.Sprintf("ref_%d.jpg", idx), mimeType: "image/jpeg", data: raw}, nil
		case "image/png":
			return multipartImageFile{filename: fmt.Sprintf("ref_%d.png", idx), mimeType: "image/png", data: raw}, nil
		case "image/webp":
			return multipartImageFile{filename: fmt.Sprintf("ref_%d.webp", idx), mimeType: "image/webp", data: raw}, nil
		}
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return multipartImageFile{}, fmt.Errorf("第 %d 张参考图无法解码为图片：%w", idx+1, err)
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 95}); err != nil {
		return multipartImageFile{}, fmt.Errorf("第 %d 张参考图重编码 JPEG 失败：%w", idx+1, err)
	}
	out := jpgBuf.Bytes()
	if len(out) > maxMultipartImageBytes {
		jpgBuf.Reset()
		if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 76}); err != nil {
			return multipartImageFile{}, fmt.Errorf("第 %d 张参考图压缩 JPEG 失败：%w", idx+1, err)
		}
		out = jpgBuf.Bytes()
	}
	return multipartImageFile{filename: fmt.Sprintf("ref_%d.jpg", idx), mimeType: "image/jpeg", data: out}, nil
}

func loadMultipartImageRef(ctx context.Context, idx int, ref string) (multipartImageFile, error) {
	trimmed := strings.TrimSpace(ref)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "data:image/") {
		_, b64, ok := strings.Cut(trimmed, ",")
		if !ok {
			return multipartImageFile{}, fmt.Errorf("第 %d 张参考图 DataURL 无效", idx+1)
		}
		b64 = strings.TrimSpace(b64)
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			raw, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(b64, "="))
		}
		if err != nil {
			return multipartImageFile{}, fmt.Errorf("第 %d 张参考图 Base64 解码失败：%w", idx+1, err)
		}
		return normalizeMultipartImageBytes(idx, raw)
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if sErr := ValidateSafeExternalEndpoint(trimmed, false); sErr != nil {
			return multipartImageFile{}, fmt.Errorf("第 %d 张参考图 URL 安全校验失败：%w", idx+1, sErr)
		}
		fetchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, trimmed, nil)
		if err != nil {
			return multipartImageFile{}, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
		req.Header.Set("Accept", "image/jpeg,image/png,image/webp,image/*,*/*;q=0.8")
		if parsed, pErr := url.Parse(trimmed); pErr == nil {
			host := strings.ToLower(parsed.Hostname())
			if strings.Contains(host, "360buyimg.com") || strings.Contains(host, "jd.com") {
				req.Header.Set("Referer", "https://item.jd.com/")
			}
		}
		resp, err := NewSafeExternalHTTPClient(20*time.Second, false, true).Do(req)
		if err != nil {
			return multipartImageFile{}, fmt.Errorf("下载第 %d 张参考图失败：%w", idx+1, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return multipartImageFile{}, fmt.Errorf("下载第 %d 张参考图失败：HTTP %d", idx+1, resp.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		if err != nil {
			return multipartImageFile{}, fmt.Errorf("读取第 %d 张参考图失败：%w", idx+1, err)
		}
		return normalizeMultipartImageBytes(idx, raw)
	}
	if isLocalServerRefPath(trimmed) {
		return multipartImageFile{}, ErrLocalRefPathForbidden
	}
	return multipartImageFile{}, fmt.Errorf("第 %d 张参考图地址不受支持", idx+1)
}

func postMultipartImageEdit(ctx context.Context, endpoint, apiKey string, payload map[string]any, refs []string) (int, []byte, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for _, k := range []string{"model", "prompt", "size", "quality"} {
		if v, ok := payload[k].(string); ok && v != "" {
			_ = writer.WriteField(k, v)
		}
	}

	files := make([]multipartImageFile, 0, len(refs))
	var skippedRefs []string
	for idx, ref := range refs {
		f, err := loadMultipartImageRef(ctx, idx, ref)
		if err != nil {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(ref)), "http") {
				skippedRefs = append(skippedRefs, ref)
				continue
			}
			return 0, nil, err
		}
		files = append(files, f)
	}

	modelStr, _ := payload["model"].(string)
	fieldName := "image"
	if len(files) > 1 && IsGptImageModel(modelStr) {
		fieldName = "image[]"
	}
	for _, f := range files {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, f.filename))
		header.Set("Content-Type", f.mimeType)
		part, pErr := writer.CreatePart(header)
		if pErr != nil {
			return 0, nil, pErr
		}
		if _, err := part.Write(f.data); err != nil {
			return 0, nil, err
		}
	}
	if len(files) == 0 {
		for _, ref := range skippedRefs {
			_ = writer.WriteField("image", ref)
		}
	}
	_ = writer.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := (&http.Client{Timeout: 180 * time.Second, Transport: sharedGatewayTransport}).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	return resp.StatusCode, raw, err
}

func extractImageOutcome(data map[string]any, dataDir string) (taskID string, urls []string, err error) {
	return extractImageOutcomeContext(context.Background(), data, dataDir)
}

func extractImageOutcomeContext(ctx context.Context, data map[string]any, dataDir string) (taskID string, urls []string, err error) {
	if data == nil {
		return "", nil, nil
	}
	// 先检查是否已直出结果 URL 或 b64_json
	if items, ok := data["data"].([]any); ok {
		for _, it := range items {
			obj, ok := it.(map[string]any)
			if !ok {
				continue
			}
			if u, ok := obj["url"].(string); ok && strings.TrimSpace(u) != "" {
				urls = append(urls, strings.TrimSpace(u))
			} else if b64 := firstNonEmptyString(obj, "b64_json", "b64Json"); b64 != "" {
				saved, saveErr := SaveBase64ImageToOutputsContext(ctx, dataDir, b64)
				if saveErr != nil {
					return "", nil, saveErr
				}
				urls = append(urls, saved)
			}
		}
	}
	if len(urls) > 0 {
		return "", urls, nil
	}
	// 兼容 Comfly /v1/images/tasks/{taskId} 三层嵌套结构：data.data.data[].url
	if nested, ok := data["data"].(map[string]any); ok {
		_, nestedURLs, nestedErr := extractImageOutcomeContext(ctx, nested, dataDir)
		if nestedErr != nil {
			return "", nil, nestedErr
		}
		if len(nestedURLs) > 0 {
			return "", nestedURLs, nil
		}
	}
	for _, k := range []string{"url", "image_url", "output"} {
		if u, ok := data[k].(string); ok && strings.HasPrefix(strings.TrimSpace(u), "http") {
			urls = append(urls, strings.TrimSpace(u))
		}
	}
	if len(urls) > 0 {
		return "", urls, nil
	}
	// 提取异步 task_id
	if tid := firstNonEmptyString(data, "task_id", "id"); tid != "" {
		return tid, nil, nil
	}
	if nested, ok := data["data"].(map[string]any); ok {
		if tid := firstNonEmptyString(nested, "task_id", "id"); tid != "" {
			return tid, nil, nil
		}
	}
	if s, ok := data["data"].(string); ok && strings.TrimSpace(s) != "" && !strings.HasPrefix(s, "http") {
		return strings.TrimSpace(s), nil, nil
	}
	return "", nil, nil
}

// filterExcludedSites 从候选站点中剔除已失败的站点 ID；若过滤后为空（如单站点模型），仍保留原候选列表以允许原站重试。
func filterExcludedSites(candidates []model.AiProviderSite, excludeSiteIDs []int64) []model.AiProviderSite {
	if len(candidates) == 0 || len(excludeSiteIDs) == 0 {
		return candidates
	}
	excluded := make(map[int64]bool, len(excludeSiteIDs))
	for _, id := range excludeSiteIDs {
		if id > 0 {
			excluded[id] = true
		}
	}
	if len(excluded) == 0 {
		return candidates
	}
	filtered := make([]model.AiProviderSite, 0, len(candidates))
	for _, site := range candidates {
		if !excluded[site.ID] {
			filtered = append(filtered, site)
		}
	}
	if len(filtered) == 0 {
		return candidates
	}
	return filtered
}

func cleanStringList(items []string) []string {
	out := make([]string, 0, len(items))
	for _, s := range items {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}
