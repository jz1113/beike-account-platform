package aigateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type ChatInvokeRequest struct {
	Model        string           `json:"model"`
	Prompt       string           `json:"prompt"`
	SystemPrompt string           `json:"systemPrompt"`
	Images       []string         `json:"images"`
	Messages     []map[string]any `json:"messages"`
	Temperature  *float64         `json:"temperature"`
	MaxTokens      int              `json:"maxTokens"`
	SiteID         int64            `json:"siteId"`
	ExcludeSiteIDs []int64          `json:"excludeSiteIds,omitempty"`
	StrictSelfHost bool             `json:"strictSelfHost,omitempty"`
	ScopeType      string           `json:"scopeType"`
	ProjectKey   string           `json:"projectKey"`
	DisablePE    bool             `json:"disablePe"`
	CreatedBy    string           `json:"createdBy"`
	OwnerSubject string           `json:"-"`
	ClientIP     string           `json:"clientIp"`
}

type ChatInvokeResponse struct {
	TaskID      string         `json:"taskId"`
	Model       string         `json:"model"`
	WireModel   string         `json:"wireModel"`
	SiteID      int64          `json:"siteId"`
	SiteName    string         `json:"siteName"`
	PEEnabled   bool           `json:"peEnabled"`
	PEMode      string         `json:"peMode"`
	Content     string         `json:"content"`
	DurationMs  int64          `json:"durationMs"`
	RawResponse map[string]any `json:"rawResponse,omitempty"`
}

func InvokeMultimodalChat(ctx context.Context, st *store.Store, req ChatInvokeRequest) (*ChatInvokeResponse, error) {
	started := time.Now()
	catalog, _ := st.ListAiModels()
	canonical, modelMeta := CanonicalizeModelInput(req.Model, catalog)
	if canonical == "" {
		return nil, errors.New("请指定多模态模型名称")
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
			return nil, fmt.Errorf("项目「%s」已开启严格令牌隔离，未找到绑定该项目且支持多模态模型「%s」的专属分组令牌，请在「渠道与密钥」配置对应分组令牌并授权该项目", rctx.ProjectKey, canonical)
		}
		return nil, fmt.Errorf("未找到支持模型「%s」的已启用站点，请先在「外部模型接入」配置站点 URL 与 API Key", canonical)
	}
	if req.StrictSelfHost {
		selfHostOnly := make([]model.AiProviderSite, 0, len(candidates))
		for _, site := range candidates {
			if ResolveProtocol(site) == "minimax_h3" {
				selfHostOnly = append(selfHostOnly, site)
			}
		}
		if len(selfHostOnly) == 0 {
			return nil, fmt.Errorf("当前仅允许使用自建算力路由，未找到支持模型「%s」的可用自建站点", canonical)
		}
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
				return nil, fmt.Errorf("当前仅允许使用自建算力路由，支持模型「%s」的自建站点均已被排除", canonical)
			}
			selfHostOnly = remaining
		}
		candidates = selfHostOnly
	} else {
		candidates = filterExcludedSites(candidates, req.ExcludeSiteIDs)
	}

	msgs := buildChatMessages(req)
	peEnabled := !req.DisablePE
	if modelMeta != nil && !modelMeta.PEEnabled {
		peEnabled = false
	}
	finalMsgs, peMode := EnhanceChatMessages(msgs, peEnabled)
	temp := 0.5
	if req.Temperature != nil {
		temp = *req.Temperature
	}

	taskID := NewTaskID("ai_chat")
	scopeType := req.ScopeType
	if scopeType == "" {
		scopeType = "global"
	}

	var lastErr error
	var firstTransientErr error
	var lastRaw string
	lastSite := candidates[0]
	for _, site := range candidates {
		lastSite = site
		proto := ResolveProtocol(site)
		wireModel := ResolveWireModel(site, canonical)
		endpoint, headers, body := buildChatWireRequest(site, proto, wireModel, finalMsgs, temp, req.MaxTokens)

		status, raw, callErr := doHTTPJSON(ctx, http.MethodPost, endpoint, headers, body, 180*time.Second)
		if callErr != nil {
			errObj := fmt.Errorf("[%s] %w", site.Name, callErr)
			lastErr = errObj
			if firstTransientErr == nil {
				firstTransientErr = errObj
			}
			continue
		}
		lastRaw = string(raw)
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)

		if status >= 200 && status < 300 {
			content := extractChatText(proto, parsed)
			dur := time.Since(started).Milliseconds()
			reqJSON, _ := json.Marshal(body)
			task := model.AiTask{
				TaskID:         taskID,
				Modality:       "multimodal",
				ScopeType:      scopeType,
				ProjectKey:     req.ProjectKey,
				ModelID:        canonical,
				WireModel:      wireModel,
				SiteID:         site.ID,
				SiteName:       site.Name,
				SiteBaseURL:    site.BaseURL,
				UpstreamTaskID: firstNonEmptyString(parsed, "id", "request_id"),
				SubmitURL:      endpoint,
				Status:         "SUCCEEDED",
				Progress:       "100%",
				PEEnabled:      peEnabled,
				PEMode:         peMode,
				RawPrompt:      extractUserPromptText(req),
				FinalPrompt:    multimodalPESystemPrefix,
				RequestJSON:    truncateString(string(reqJSON), 4000),
				ResultText:     content,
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
				Endpoint:   endpoint,
				ModelName:  canonical,
				TaskID:     taskID,
				ClientIP:   req.ClientIP,
				SignValid:  true,
				StatusCode: status,
				Message:    "多模态调用成功",
				DurationMs: dur,
			})
			return &ChatInvokeResponse{
				TaskID:      taskID,
				Model:       canonical,
				WireModel:   wireModel,
				SiteID:      site.ID,
				SiteName:    site.Name,
				PEEnabled:   peEnabled,
				PEMode:      peMode,
				Content:     content,
				DurationMs:  dur,
				RawResponse: parsed,
			}, nil
		}

		errMsg := ExtractUpstreamError(parsed, raw, status)
		lastErr = fmt.Errorf("[%s] %s", site.Name, errMsg)
		if (status == http.StatusTooManyRequests || status >= 500) && firstTransientErr == nil {
			firstTransientErr = lastErr
		}
		if !ShouldFallbackRoute(status, raw) {
			break
		}
	}

	dur := time.Since(started).Milliseconds()
	errText := "多模态模型调用失败"
	if lastErr != nil {
		if firstTransientErr != nil && firstTransientErr != lastErr {
			errText = fmt.Sprintf("%v（备选站点 %v）", firstTransientErr, lastErr)
		} else {
			errText = lastErr.Error()
		}
	}
	saveErr := st.SaveAiTask(model.AiTask{
		TaskID:       taskID,
		Modality:     "multimodal",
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
		RawPrompt:    extractUserPromptText(req),
		RawResponse:  truncateString(lastRaw, 4000),
		ErrorMsg:     errText,
		DurationMs:   dur,
		CreatedBy:    req.CreatedBy,
		OwnerSubject: req.OwnerSubject,
	})
	_ = st.InsertPullLog(model.PullLog{
		Direction:  "outbound",
		ScopeType:  scopeType,
		Channel:    "外部模型-多模态",
		Endpoint:   "/chat/completions",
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

func buildChatMessages(req ChatInvokeRequest) []map[string]any {
	if len(req.Messages) > 0 {
		return req.Messages
	}
	msgs := make([]map[string]any, 0, 2)
	if strings.TrimSpace(req.SystemPrompt) != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": strings.TrimSpace(req.SystemPrompt)})
	}
	if len(req.Images) == 0 {
		msgs = append(msgs, map[string]any{"role": "user", "content": strings.TrimSpace(req.Prompt)})
		return msgs
	}
	parts := []map[string]any{{"type": "text", "text": strings.TrimSpace(req.Prompt)}}
	for _, img := range req.Images {
		u := strings.TrimSpace(img)
		if u == "" {
			continue
		}
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": u},
		})
	}
	msgs = append(msgs, map[string]any{"role": "user", "content": parts})
	return msgs
}

func extractUserPromptText(req ChatInvokeRequest) string {
	if strings.TrimSpace(req.Prompt) != "" {
		return strings.TrimSpace(req.Prompt)
	}
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i]["role"] == "user" {
			if s, ok := req.Messages[i]["content"].(string); ok {
				return s
			}
			b, _ := json.Marshal(req.Messages[i]["content"])
			return string(b)
		}
	}
	return ""
}

func buildChatWireRequest(site model.AiProviderSite, proto, wireModel string, msgs []map[string]any, temp float64, maxTokens int) (string, map[string]string, map[string]any) {
	root := normalizeRootURL(site.BaseURL)
	headers := map[string]string{"Authorization": "Bearer " + site.APIKey}
	if maxTokens <= 0 {
		maxTokens = 2048
	}

	switch proto {
	case "anthropic":
		headers = map[string]string{
			"x-api-key":         site.APIKey,
			"anthropic-version": "2023-06-01",
		}
		var sysText string
		anthMsgs := make([]map[string]any, 0, len(msgs))
		for _, m := range msgs {
			if m["role"] == "system" {
				sysText, _ = m["content"].(string)
				continue
			}
			anthMsgs = append(anthMsgs, map[string]any{"role": m["role"], "content": m["content"]})
		}
		body := map[string]any{
			"model":       wireModel,
			"max_tokens":  maxTokens,
			"temperature": temp,
			"messages":    anthMsgs,
		}
		if sysText != "" {
			body["system"] = sysText
		}
		return root + "/v1/messages", headers, body

	case "gemini":
		headers = map[string]string{"x-goog-api-key": site.APIKey}
		contents := make([]map[string]any, 0, len(msgs))
		var sysInst string
		for _, m := range msgs {
			if m["role"] == "system" {
				sysInst, _ = m["content"].(string)
				continue
			}
			role := "user"
			if m["role"] == "assistant" {
				role = "model"
			}
			var parts []map[string]any
			if s, ok := m["content"].(string); ok {
				parts = append(parts, map[string]any{"text": s})
			} else if arr, ok := m["content"].([]map[string]any); ok {
				for _, p := range arr {
					if p["type"] == "text" {
						parts = append(parts, map[string]any{"text": p["text"]})
					}
				}
			}
			contents = append(contents, map[string]any{"role": role, "parts": parts})
		}
		body := map[string]any{"contents": contents}
		if sysInst != "" {
			body["systemInstruction"] = map[string]any{"parts": []map[string]any{{"text": sysInst}}}
		}
		return root + "/v1beta/models/" + wireModel + ":generateContent", headers, body

	case "volc_ark":
		return root + "/api/v3/chat/completions", headers, map[string]any{
			"model": wireModel, "messages": msgs, "temperature": temp, "max_tokens": maxTokens,
		}
	case "dashscope":
		return root + "/compatible-mode/v1/chat/completions", headers, map[string]any{
			"model": wireModel, "messages": msgs, "temperature": temp, "max_tokens": maxTokens,
		}
	case "zhipu":
		return root + "/api/paas/v4/chat/completions", headers, map[string]any{
			"model": wireModel, "messages": msgs, "temperature": temp, "max_tokens": maxTokens,
		}
	default:
		return root + "/v1/chat/completions", headers, map[string]any{
			"model": wireModel, "messages": msgs, "temperature": temp, "max_tokens": maxTokens,
		}
	}
}

func extractChatText(proto string, parsed map[string]any) string {
	if parsed == nil {
		return ""
	}
	if proto == "anthropic" {
		if arr, ok := parsed["content"].([]any); ok {
			var sb strings.Builder
			for _, it := range arr {
				if obj, ok := it.(map[string]any); ok && obj["type"] == "text" {
					if t, ok := obj["text"].(string); ok {
						sb.WriteString(t)
					}
				}
			}
			return sb.String()
		}
	}
	if proto == "gemini" {
		if cands, ok := parsed["candidates"].([]any); ok && len(cands) > 0 {
			if c0, ok := cands[0].(map[string]any); ok {
				if content, ok := c0["content"].(map[string]any); ok {
					if parts, ok := content["parts"].([]any); ok {
						var sb strings.Builder
						for _, p := range parts {
							if po, ok := p.(map[string]any); ok {
								if t, ok := po["text"].(string); ok {
									sb.WriteString(t)
								}
							}
						}
						return sb.String()
					}
				}
			}
		}
	}
	if choices, ok := parsed["choices"].([]any); ok && len(choices) > 0 {
		if c0, ok := choices[0].(map[string]any); ok {
			if msg, ok := c0["message"].(map[string]any); ok {
				if text, ok := msg["content"].(string); ok {
					return text
				}
			}
		}
	}
	return ""
}
