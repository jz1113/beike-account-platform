package library

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	"beike.local/cloud/src/backend/internal/generate"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/relay"
)

type deconstructScope struct {
	workspace, textProtocol, baseHeader, keyHeader string
	hasPlatformBearer                              bool
	route                                          relaydomain.RouteRequest
}

func deconstructScopeFrom(r *http.Request) deconstructScope {
	bearer := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	return deconstructScope{
		workspace: httpx.WorkspaceFrom(r), textProtocol: r.Header.Get("x-text-protocol"),
		baseHeader: r.Header.Get("x-custom-base-url"), keyHeader: r.Header.Get("x-custom-api-key"),
		route:             relay.ExtractRouteRequestFromHTTP(r, "multimodal", "", "", "", ""),
		hasPlatformBearer: strings.HasPrefix(bearer, "sk-"+"bk-"),
	}
}

func executeDeconstruct(ctx context.Context, cfg config.Config, scope deconstructScope, payload map[string]any) (int, map[string]any) {
	for _, name := range []string{"apiFormat", "textProtocol", "allowInsecureHttp"} {
		if value := modelOption(payload, name); value != nil {
			payload[name] = value
		}
	}
	protocol, protocolErr := generate.ParseTextProtocol(scope.textProtocol, payload)
	if protocolErr != nil {
		return http.StatusBadRequest, map[string]any{"success": false, "error": protocolErr.Error()}
	}
	ctx = gateway.WithTextProtocol(ctx, protocol)
	images := stringList(payload["imageUrls"])
	workspace := scope.workspace
	if deconstructUnsafeBase(cfg, scope.baseHeader, payload) {
		return http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   "当前接口地址与服务器允许的视觉网关不一致。请在设置 → 服务接口配置中改为服务器配置的网关地址，或联系管理员配置该网关；密钥未发送到其他网关。",
			"code":    "gateway_base_url",
		}
	}
	if !deconstructHasKey(scope, payload) {
		return http.StatusBadRequest, map[string]any{"error": "系统尚未配置 AI 视觉接口密钥，请在设置中填入"}
	}
	model := strings.TrimSpace(stringValue(payload["model"]))
	if model == "" {
		model = "gpt-6.2-sol"
	}
	if !deconstructVisionReady(map[string]any{"model": model, "apiFormat": payload["apiFormat"]}) {
		return http.StatusBadRequest, map[string]any{"error": "请先在设置中配置支持图像输入的多模态模型"}
	}
	fullPrompt, _ := payload["fullPromptOnly"].(bool)
	reviewBefore, _ := payload["reviewBeforeSave"].(bool)
	category := deconstructCategoryValue(payload)
	parent := stringValue(payload["parentFullPromptId"])
	sub := stringValue(payload["targetSubcategory"])
	reviewID := deconstructReviewID(workspace, images, fullPrompt, category, parent, sub)
	if reviewBefore || len(images) >= 4 {
		if existing, ok := existingReview(ctx, cfg, workspace, reviewID); ok {
			return http.StatusOK, existing
		}
	}

	if len(images) == 0 || len(images) > 8 || (len(images) != 1 && len(images)%4 != 0) {
		return http.StatusBadRequest, map[string]any{"error": "完整母本需 4 张或 8 张图片；单图可独立反推", "code": "INCOMPLETE_CONTENT_GROUP"}
	}
	prepared, originals, err := prepareDeconstructImages(ctx, cfg, workspace, images)
	if err != nil || len(prepared) == 0 {
		return http.StatusBadRequest, map[string]any{"error": "原贴图片下载受限或已失效，请检查原贴链接或重试", "code": "IMAGE_DOWNLOAD_FAILED"}
	}
	originals, err = archiveDeconstructOriginals(cfg, workspace, prepared)
	if err != nil {
		return http.StatusInternalServerError, map[string]any{"error": "参考原图归档失败，未调用视觉模型", "code": "IMAGE_ARCHIVE_FAILED"}
	}

	route, baseURL, apiKey, upstreamModel, routeStatus, routeBody := resolveDeconstructRelay(ctx, cfg, scope, payload, model)
	if routeStatus != 0 {
		return routeStatus, routeBody
	}
	started := time.Now()

	hint := stringValue(payload["userHint"])
	if sub != "" {
		hint += "\n本次归档的商品二级类目：" + sub + "。仅描述实际可见商品，不为迎合归档而改写图片事实。"
	}
	extractAtomic, _ := payload["extractAtomicAssets"].(bool)
	prompt := deconstructPrompt(len(prepared), hint, category, len(prepared) >= 4 && !extractAtomic)
	visionCtx := gateway.WithTextRoute(ctx, route.Protocol, route.EndpointOverride)
	if gateway.TextAPIFormat(visionCtx) == "" {
		visionCtx = gateway.WithTextAPIFormat(visionCtx, stringValue(payload["apiFormat"]))
	}
	transportProtocol := gateway.TextTransportProtocol(visionCtx, upstreamModel, gateway.TextProtocolForBase(visionCtx, upstreamModel, baseURL), baseURL, route.EndpointOverride)
	if err := relay.HoldForProvider(ctx, cfg, route, 0); err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "error": "预扣状态未确认，请核对原操作"}
	}
	outcome := callDeconstructVision(visionCtx, baseURL, apiKey, upstreamModel, prepared, prompt)
	// Only a definitive model rejection can move to the next configured alias.
	// Timeouts, connection failures and accepted requests are never replayed.
	if route.Mode != "platform" && transportProtocol == "openai" {
		for _, fallback := range stringList(payload["fallbackOrder"]) {
			if !outcome.RetryModel {
				break
			}
			if fallback == model || gateway.IsDeepSeekOfficialModel(fallback) || catalogclient.IsRetiredModel(fallback) {
				continue
			}
			outcome = callDeconstructVision(visionCtx, baseURL, apiKey, fallback, prepared, prompt)
		}
	}
	latencyMs := int(time.Since(started).Milliseconds())
	if outcome.Fail != nil {
		settleDeconstructRelay(ctx, cfg, route, false, outcome.Usage, latencyMs, "视觉解构上游失败")
		return outcome.Code, scrubSecrets(outcome.Fail, apiKey)
	}
	parsed, perImage, err := parseVisionJSON(outcome.Text)
	if err != nil {
		settleDeconstructRelay(ctx, cfg, route, false, outcome.Usage, latencyMs, "视觉模型返回非法 JSON")
		return http.StatusBadGateway, map[string]any{"error": "视觉模型解构失败，请检查模型配置或稍后重试", "detail": map[string]any{"pipelineStage": "unified_failed", "modelsTried": []string{model}}}
	}
	if err := validateVisionImages(perImage, len(prepared)); err != nil {
		settleDeconstructRelay(ctx, cfg, route, false, outcome.Usage, latencyMs, err.Error())
		return http.StatusBadGateway, map[string]any{"error": err.Error(), "code": "INCOMPLETE_VISION_RESULT"}
	}
	settleDeconstructRelay(ctx, cfg, route, true, outcome.Usage, latencyMs, "")
	album := firstString(payload["albumName"], payload["productTitle"], trimHint(hint), "导入图集")
	body := map[string]any{
		"success": true, "partial": false, "usedModel": outcome.Model, "pipelineMode": "single_vision_pass",
		"data": parsed, "savedRecords": map[string]any{"scenes": []any{}, "outfits": []any{}, "actions": []any{}, "fullPrompts": []any{}},
		"stats": map[string]any{"imageCount": len(prepared), "perImageCount": len(perImage), "pass2Skipped": true, "pipelineMode": "single_vision_pass", "shardCount": 1, "visionCallCount": 1},
	}
	if reviewBefore || len(prepared) >= 4 {
		if fullPrompt && (len(prepared) != 4 || len(perImage) != 4) {
			return http.StatusUnprocessableEntity, map[string]any{"error": "四张成图未能提炼为完整母本，本次未入库，请检查后重试"}
		}
		resolvedCategory := category
		if resolvedCategory == "" {
			inferred := stringValue(parsed["product_major_category"])
			if inferred == "jewelry" {
				inferred = "jewelry_luxury"
			}
			resolvedCategory, _ = resolveMajorCategory(ctx, cfg, workspace, inferred)
		}
		stored := map[string]any{
			"parsedResult": parsed, "perImageResults": perImage, "imageUrls": originals, "albumName": album,
			"isSingleImage": len(prepared) == 1, "category": firstString(parsed["theme_category"], "general"),
			"fullPromptOnly": fullPrompt, "provenance": "deconstructed", "parentFullPromptId": parent,
			"targetProductCategory": resolvedCategory, "targetSubcategory": sub,
		}
		if fullPrompt {
			stored["provenance"] = "workshop_generated"
		}
		raw, _ := json.Marshal(stored)
		store, err := openLibraryStore(cfg)
		if err != nil {
			return http.StatusInternalServerError, map[string]any{"success": false, "error": "参考样本保存失败，请核对审核队列"}
		}
		defer store.close()
		if err := store.insertReview(ctx, workspace, reviewID, album, string(raw)); err != nil {
			return http.StatusInternalServerError, map[string]any{"success": false, "error": "参考候选保存失败"}
		}
		body["previewShots"], body["reviewId"], body["reviewStatus"] = perImage, reviewID, "pending"
		if !reviewBefore {
			drafts, draftErr := deconstructGroupDrafts(stored)
			if draftErr != nil {
				return http.StatusUnprocessableEntity, map[string]any{"error": draftErr.Error(), "reviewId": reviewID}
			}
			ids, saveErr := store.commitDeconstructGroups(ctx, workspace, reviewID, drafts)
			if saveErr != nil {
				return http.StatusInternalServerError, map[string]any{"error": "反推已完成，样本入库失败，候选已保留：" + saveErr.Error(), "reviewId": reviewID}
			}
			body["fullPromptIds"], body["reviewStatus"] = ids, "approved"
			records := []any{}
			for _, id := range ids {
				records = append(records, map[string]any{"id": id})
			}
			body["savedRecords"].(map[string]any)["fullPrompts"] = records
			body["stats"].(map[string]any)["fullPromptsCount"] = len(ids)
		}
	}

	return http.StatusOK, scrubSecrets(body, apiKey)
}

func deconstructCreds(cfg config.Config, scope deconstructScope, payload map[string]any) (string, string) {
	overrides, _ := payload["overrides"].(map[string]any)
	model := stringValue(payload["model"])
	if gateway.IsDeepSeekOfficialModel(model) {
		return gateway.DeepSeekOfficialBaseURL, firstString(payload["customApiKey"], overrides["customApiKey"], scope.keyHeader)
	}
	customBase := firstString(payload["customBaseUrl"], overrides["customBaseUrl"], scope.baseHeader)
	defaultBase := cfg.GatewayURL()
	base := firstString(customBase, defaultBase)
	normalizedBase := strings.TrimRight(strings.TrimSpace(base), "/")
	key := firstString(payload["customApiKey"], overrides["customApiKey"], scope.keyHeader)
	return normalizedBase, strings.TrimSpace(key)
}

func resolveDeconstructRelay(ctx context.Context, cfg config.Config, scope deconstructScope, payload map[string]any, model string) (relaydomain.ResolvedRoute, string, string, string, int, map[string]any) {
	if gateway.IsDeepSeekOfficialModel(model) {
		baseURL, apiKey := deconstructCreds(cfg, scope, payload)
		if strings.TrimSpace(apiKey) == "" {
			return relaydomain.ResolvedRoute{}, "", "", "", http.StatusBadRequest, map[string]any{"error": "系统尚未配置 AI 视觉接口密钥，请在设置中填入"}
		}
		return relaydomain.ResolvedRoute{}, baseURL, apiKey, model, 0, nil
	}
	overrides, _ := payload["overrides"].(map[string]any)
	customBase := firstString(payload["customBaseUrl"], overrides["customBaseUrl"], scope.baseHeader)
	customKey := firstString(payload["customApiKey"], overrides["customApiKey"], scope.keyHeader)
	customProto := firstString(payload["textProtocol"], overrides["textProtocol"])
	allowHTTP, _ := modelOption(payload, "allowInsecureHttp").(bool)
	req := scope.route
	req.Modality, req.RawModel = "multimodal", model
	req.CustomBaseURL = firstString(customBase, req.CustomBaseURL)
	req.CustomAPIKey = firstString(customKey, req.CustomAPIKey)
	req.CustomProtocol = firstString(customProto, req.CustomProtocol)
	req.AllowInsecure = stringValue(modelOption(payload, "apiFormat")) == "openai-responses" && allowHTTP
	if strings.TrimSpace(req.CustomAPIKey) != "" && !strings.HasPrefix(strings.TrimSpace(req.CustomAPIKey), "sk-"+"bk-") && strings.TrimSpace(req.CustomBaseURL) == "" {
		req.CustomBaseURL = cfg.GatewayURL()
	}
	resolved, err := relay.ResolveRoute(ctx, cfg, req)
	if err != nil {
		if re, ok := err.(*relay.RouteError); ok {
			if re.Code == "NO_ACTIVE_KEY" || re.MissingConfig == "apiKey" {
				return relaydomain.ResolvedRoute{}, "", "", "", http.StatusBadRequest, map[string]any{"error": "系统尚未配置 AI 视觉接口密钥，请在设置中填入"}
			}
			return relaydomain.ResolvedRoute{}, "", "", "", re.Status, map[string]any{"success": false, "error": re.Message, "code": re.Code}
		}
		return relaydomain.ResolvedRoute{}, "", "", "", http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()}
	}
	upstreamModel := model
	if resolved.Mode == "platform" && strings.TrimSpace(resolved.UpstreamModel) != "" {
		upstreamModel = strings.TrimSpace(resolved.UpstreamModel)
	}
	baseURL := resolved.BaseURL
	if baseURL == "" {
		baseURL = strings.TrimRight(cfg.GatewayURL(), "/")
	}
	return resolved, baseURL, resolved.APIKey, upstreamModel, 0, nil
}

func settleDeconstructRelay(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute, success bool, usage map[string]any, latencyMs int, errMsg string) {
	if route.Mode != "platform" || route.ReservationID == "" {
		return
	}
	inTok, outTok, _ := gatewaydomain.ExtractUsageTokens(usage)
	var usageEnvelope map[string]any
	if usage != nil {
		usageEnvelope = map[string]any{"usage": usage}
	}
	relay.CompleteCall(ctx, cfg, route, relaydomain.Settlement{
		Success:          success,
		Usage:            usageEnvelope,
		ActualUnits:      1,
		PromptTokens:     inTok,
		CompletionTokens: outTok,
		LatencyMs:        latencyMs,
		ErrorMessage:     errMsg,
	})
}

func existingReview(ctx context.Context, cfg config.Config, workspace, id string) (map[string]any, bool) {
	store, err := openLibraryStore(cfg)
	if err != nil {
		return nil, false
	}
	defer store.close()
	payload, status, ok, err := store.review(ctx, workspace, id)
	if err != nil || !ok {
		return nil, false
	}
	var stored map[string]any
	if json.Unmarshal([]byte(payload), &stored) != nil {
		return nil, false
	}
	return map[string]any{"success": true, "data": stored["parsedResult"], "previewShots": stored["perImageResults"], "reviewId": id, "reviewStatus": status, "fullPromptIds": stored["fullPromptIds"], "reused": true}, true
}

func deconstructReviewID(workspace string, images []string, full bool, category, parent, sub string) string {
	parts := []any{workspace, images, full, category}
	if full && parent != "" {
		parts = append(parts, parent)
	}
	if sub != "" {
		parts = append(parts, sub)
	}
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return "review_" + hex.EncodeToString(sum[:])[:40]
}

func stringList(value any) []string {
	items, _ := value.([]any)
	if typed, ok := value.([]string); ok {
		for _, item := range typed {
			items = append(items, item)
		}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if ok && strings.TrimSpace(text) != "" {
			out = append(out, text)
		}
	}
	return out
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func firstString(values ...any) string {
	for _, value := range values {
		if text := stringValue(value); text != "" {
			return text
		}
	}
	return ""
}

func trimHint(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 40 {
		return value[:40]
	}
	return value
}

func scrubSecrets(value map[string]any, apiKey string) map[string]any {
	raw, _ := json.Marshal(value)
	text := scrubText(string(raw), apiKey)
	var out map[string]any
	_ = json.Unmarshal([]byte(text), &out)
	return out
}

func scrubText(value, apiKey string) string {
	if apiKey != "" {
		value = strings.ReplaceAll(value, apiKey, "[密钥已隐藏]")
	}
	return value
}

// DeconstructImageURL runs the in-process image reverse prompt used by the assistant.
func DeconstructImageURL(ctx context.Context, cfg config.Config, workspace, imageURL, apiKey, baseURL string) (int, map[string]any) {
	payload := map[string]any{"imageUrls": []string{imageURL}, "mode": "single", "customApiKey": apiKey, "customBaseUrl": baseURL}
	return executeDeconstruct(ctx, cfg, deconstructScope{workspace: workspace}, payload)
}
