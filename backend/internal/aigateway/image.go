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

type ImageInvokeRequest struct {
	Model             string   `json:"model"`
	Prompt            string   `json:"prompt"`
	AspectRatio       string   `json:"aspectRatio"`
	Resolution        string   `json:"resolution"`
	Size              string   `json:"size"`
	Quality           string   `json:"quality"`
	Refs              []string `json:"refs"`
	Lora              string   `json:"lora"`
	LoraScale         *float64 `json:"loraScale"`
	Seed              *int64   `json:"seed"`
	MinGenerationArea *int     `json:"minGenerationArea"`
	TaskType          string   `json:"taskType"`
	Async             *bool    `json:"async"`
	SiteID            int64    `json:"siteId"`
	ScopeType         string   `json:"scopeType"`
	ProjectKey        string   `json:"projectKey"`
	DisablePE         bool     `json:"disablePe"`
	CreatedBy         string   `json:"createdBy"`
	OwnerSubject      string   `json:"-"`
	ClientIP          string   `json:"clientIp"`
}

// SubmitImageGeneration 提交绘图任务（支持按项目/请求自定义 1K/2K/4K、尺寸与画质，并开启全局 PE）
func SubmitImageGeneration(ctx context.Context, st *store.Store, req ImageInvokeRequest) (*model.AiTask, error) {
	started := time.Now()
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
	candidates := MatchSitesForModelWithPrefs(sites, canonical, aliases, req.SiteID, modelPreferredSiteIDs)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("未找到支持绘图模型「%s」的已启用站点", canonical)
	}

	aspect := strings.TrimSpace(req.AspectRatio)
	if aspect == "" {
		aspect = "1:1"
	}

	peEnabled := !req.DisablePE
	if modelMeta != nil && !modelMeta.PEEnabled {
		peEnabled = false
	}
	if strings.TrimSpace(req.Lora) != "" || strings.Contains(req.Prompt, "<Picture") {
		peEnabled = false
	}
	finalPrompt, peMode := EnhanceMediaPrompt(ctx, sites, "image", canonical, req.Prompt, aspect, 0, peEnabled)

	scopeType := req.ScopeType
	if scopeType == "" {
		scopeType = "global"
	}
	taskID := NewTaskID("ai_img")
	refs := cleanStringList(req.Refs)

	var lastErr error
	var lastRaw string

	for _, site := range candidates {
		proto := ResolveProtocol(site)
		wireModel := ResolveWireModel(site, canonical)
		root := normalizeRootURL(site.BaseURL)

		if proto == "minimax_h3" {
			h3Prompt := strings.TrimSpace(req.Prompt)
			if len(refs) == 0 && peEnabled && strings.TrimSpace(req.Lora) == "" {
				h3Prompt = finalPrompt
			}
			directURLs, acceptedURL, reqSummary, respSummary, acceptedStatus, h3Err := SubmitMiniMaxH3Image(ctx, st, site, req, h3Prompt, aspect)
			dur := time.Since(started).Milliseconds()
			if h3Err != nil {
				lastErr = fmt.Errorf("[%s] %s", site.Name, h3Err.Error())
				if respRaw, ok := respSummary["raw"].(string); ok {
					lastRaw = respRaw
				}
				if acceptedStatus >= 400 && acceptedStatus < 500 && !ShouldFallbackRoute(acceptedStatus, nil) {
					break
				}
				continue
			}
			reqJSON, _ := json.Marshal(reqSummary)
			respJSON, _ := json.Marshal(respSummary)
			task := model.AiTask{
				TaskID:       taskID,
				Modality:     "image",
				ScopeType:    scopeType,
				ProjectKey:   req.ProjectKey,
				ModelID:      canonical,
				WireModel:    wireModel,
				SiteID:       site.ID,
				SiteName:     site.Name,
				SiteBaseURL:  site.BaseURL,
				SubmitURL:    acceptedURL,
				Status:       "SUCCEEDED",
				Progress:     "100%",
				ResultURLs:   directURLs,
				PEEnabled:    peEnabled,
				PEMode:       peMode,
				RawPrompt:    strings.TrimSpace(req.Prompt),
				FinalPrompt:  h3Prompt,
				RequestJSON:  truncateString(string(reqJSON), 4000),
				RawResponse:  truncateString(string(respJSON), 8000),
				DurationMs:   dur,
				CreatedBy:    req.CreatedBy,
				OwnerSubject: req.OwnerSubject,
			}
			if err := saveAcceptedTask(st, task); err != nil {
				return nil, err
			}
			_ = st.InsertPullLog(model.PullLog{
				Direction:  "outbound",
				ScopeType:  scopeType,
				Channel:    "外部模型-" + site.Name,
				Endpoint:   acceptedURL,
				ModelName:  canonical,
				TaskID:     taskID,
				ClientIP:   req.ClientIP,
				SignValid:  true,
				StatusCode: acceptedStatus,
				Message:    "MiniMax-H3-Image 生图成功",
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
				lastErr = callErr
				break
			}
			// 若 Comfly/OpenAI edits 拒绝 JSON 并提示 multipart form，尝试一次 multipart
			if !useMultipart && strings.Contains(ep, "/images/edits") && status >= 400 && strings.Contains(strings.ToLower(string(raw)), "multipart") {
				status, raw, callErr = postMultipartImageEdit(ctx, ep, site.APIKey, payload, refs)
				if callErr != nil {
					lastErr = callErr
					break
				}
			}

			acceptedStatus, acceptedURL, acceptedRaw = status, ep, raw
			lastRaw = string(raw)
			_ = json.Unmarshal(raw, &acceptedData)

			if status >= 200 && status < 300 {
				break
			}
			if !ShouldFallbackRoute(status, raw) {
				routeRejected = true
				break
			}
		}

		if callErr != nil {
			continue
		}
		if acceptedStatus < 200 || acceptedStatus >= 300 {
			errMsg := ExtractUpstreamError(acceptedData, acceptedRaw, acceptedStatus)
			lastErr = fmt.Errorf("[%s] %s", site.Name, errMsg)
			if routeRejected && !ShouldFallbackRoute(acceptedStatus, acceptedRaw) {
				break
			}
			continue
		}

		// 解析同步直出或异步任务 ID
		upTaskID, directURLs := extractImageOutcome(acceptedData, st.DataDir())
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
			DurationMs:     dur,
			CreatedBy:      req.CreatedBy,
			OwnerSubject:   req.OwnerSubject,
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
			continue
		}

		if err := saveAcceptedTask(st, task); err != nil {
			return nil, err
		}
		_ = st.InsertPullLog(model.PullLog{
			Direction:  "outbound",
			ScopeType:  scopeType,
			Channel:    "外部模型-" + site.Name,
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
		errText = lastErr.Error()
	}
	saveErr := st.SaveAiTask(model.AiTask{
		TaskID:       taskID,
		Modality:     "image",
		ScopeType:    scopeType,
		ProjectKey:   req.ProjectKey,
		ModelID:      canonical,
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
	case strings.Contains(strings.ToLower(canonical), "nano-banana"):
		if customSz, ok := normalizeCustomImageSize(reqSize, 0); ok {
			finalSize = customSz
		} else {
			if resTier == "" {
				resTier = "2K"
			}
			finalSize = ResolveSeedreamSize(aspect, resTier, false)
		}
		if qLower == "low" || qLower == "medium" || qLower == "high" {
			forcedQuality = qLower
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

	payload = map[string]any{
		"model":  wireModel,
		"prompt": prompt,
		"size":   finalSize,
	}
	if forcedQuality != "" {
		payload["quality"] = forcedQuality
	}
	if strings.Contains(strings.ToLower(canonical), "nano-banana") && aspect != "" {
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

	// 聚合网关下的 Seedream 5.5
	if IsSeedream55Model(canonical) {
		payload["response_format"] = "url"
		payload["output_format"] = "png"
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

	// GPT-Image 系列 / 通用绘图模型
	if len(refs) > 0 {
		delete(payload, "n")
		if len(refs) == 1 {
			payload["image"] = refs[0]
		} else {
			payload["images"] = refs
		}
		if strings.EqualFold(canonical, "gpt-image-2") {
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

func postMultipartImageEdit(ctx context.Context, endpoint, apiKey string, payload map[string]any, refs []string) (int, []byte, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for _, k := range []string{"model", "prompt", "size", "quality"} {
		if v, ok := payload[k].(string); ok && v != "" {
			_ = writer.WriteField(k, v)
		}
	}
	for idx, ref := range refs {
		if strings.HasPrefix(ref, "data:") {
			head, b64, ok := strings.Cut(ref, ",")
			if ok {
				if raw, err := base64.StdEncoding.DecodeString(b64); err == nil {
					ext := ".png"
					if strings.Contains(head, "jpeg") || strings.Contains(head, "jpg") {
						ext = ".jpg"
					}
					part, pErr := writer.CreateFormFile("image", fmt.Sprintf("ref_%d%s", idx, ext))
					if pErr == nil {
						_, _ = part.Write(raw)
					}
					continue
				}
			}
		}
		_ = writer.WriteField("image", ref)
	}
	_ = writer.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := (&http.Client{Timeout: 120 * time.Second, Transport: sharedGatewayTransport}).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	return resp.StatusCode, raw, err
}

func extractImageOutcome(data map[string]any, dataDir string) (taskID string, urls []string) {
	if data == nil {
		return "", nil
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
			} else if b64, ok := obj["b64_json"].(string); ok && strings.TrimSpace(b64) != "" {
				if saved, err := SaveBase64ImageToOutputs(dataDir, b64); err == nil {
					urls = append(urls, saved)
				}
			}
		}
	}
	if len(urls) > 0 {
		return "", urls
	}
	for _, k := range []string{"url", "image_url", "output"} {
		if u, ok := data[k].(string); ok && strings.HasPrefix(strings.TrimSpace(u), "http") {
			urls = append(urls, strings.TrimSpace(u))
		}
	}
	if len(urls) > 0 {
		return "", urls
	}
	// 提取异步 task_id
	if tid := firstNonEmptyString(data, "task_id", "id"); tid != "" {
		return tid, nil
	}
	if nested, ok := data["data"].(map[string]any); ok {
		if tid := firstNonEmptyString(nested, "task_id", "id"); tid != "" {
			return tid, nil
		}
	}
	if s, ok := data["data"].(string); ok && strings.TrimSpace(s) != "" && !strings.HasPrefix(s, "http") {
		return strings.TrimSpace(s), nil
	}
	return "", nil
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
