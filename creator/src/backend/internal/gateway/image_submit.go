package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type imageAdapted struct {
	Family, ModelID, Prompt, Size, Endpoint string
	useEdits                                bool
	payload                                 map[string]any
}

func buildImagePayloadWithAspect(model, prompt, size, aspectRatio, quality, imageQuality string, refs []string) imageAdapted {
	rawSize, rawQuality := size, quality
	model, size, quality = normalizeGptImageRequest(model, size, quality)
	family := ImageModelFamily(model)
	payload := map[string]any{"model": model, "prompt": prompt, "size": size, "n": 1}
	sentQuality := quality
	if chosen := NormalizeImageQuality(imageQuality); chosen != "" {
		sentQuality = gptImageWireQuality(model, chosen, gptImageQualityTier(chosen))
		if omitGptImageQuality(model) {
			sentQuality = ""
		}
	}
	if isGptImageModel(model) && sentQuality != "" {
		payload["quality"] = sentQuality
	}
	switch family {
	case "seedream":
		if model == "seedream-v5-pro" || model == "seedream-v5-flash" {
			size = seedreamPixelSize(size)
			payload["size"] = size
			payload["response_format"] = "url"
			delete(payload, "n")
		}
	case "grok-image":
		delete(payload, "size")
		payload["aspect_ratio"] = grokAspectRatio(rawSize, aspectRatio)
	case "gemini-nano":
		delete(payload, "size")
		delete(payload, "n")
		delete(payload, "quality")
		payload["response_format"] = "url"
		ratio := resolveGeminiAspectRatio(model, rawSize, aspectRatio)
		if ratio != "" {
			payload["aspect_ratio"] = ratio
			payload["aspectRatio"] = ratio
		}
		imageSize := resolveGeminiImageSize(model, rawSize, rawQuality, imageQuality)
		if imageSize != "" {
			payload["image_size"] = imageSize
			payload["imageSize"] = imageSize
		}
		size = geminiOfficialPixelSize(model, ratio, imageSize)
	}
	if len(refs) > 0 {
		payload["image"] = refs
	}
	useEdits := len(refs) > 0 && (family == "openai-dalle" || family == "qwen-edit")
	endpoint := "generations"
	if useEdits {
		endpoint = "edits"
	}
	return imageAdapted{Family: family, ModelID: model, Prompt: prompt, Size: size, Endpoint: endpoint, useEdits: useEdits, payload: payload}
}

func imageSubmitURLs(base string, edits bool, family, model string) []string {
	_ = model
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	if IsComflyImageBase(root) {
		if edits || family == "qwen-edit" {
			return []string{root + "/v1/images/edits?async=true"}
		}
		return []string{root + "/v1/images/generations?async=true"}
	}
	if u, err := url.Parse(root); err == nil && IsOpenAIHost(u.Hostname()) && family == "openai-dalle" {
		if edits {
			return []string{root + "/v1/images/edits"}
		}
		return []string{root + "/v1/images/generations"}
	}
	if family == "qwen-edit" {
		return []string{root + "/v1/images/edits"}
	}
	if edits {
		return []string{root + "/v1/images/edits?async=true", root + "/v1/images/edits", root + "/v1/images/generations?async=true", root + "/v1/images/generations"}
	}
	return []string{root + "/v1/images/generations?async=true", root + "/v1/images/generations"}
}

func submitArkImage(req ImageRequest, adapted imageAdapted) (ImageSubmitResult, error) {
	size, maxRefs := arkSeedreamSize(req.Model, req.Size)
	if size == "" {
		return ImageSubmitResult{}, MediaPrepareError{"当前尺寸或型号不符合火山方舟 Seedream 规格，请核对所选分辨率与官方模型 ID"}
	}
	if len(req.Refs) > maxRefs {
		return ImageSubmitResult{}, MediaPrepareError{"参考图超过当前 Seedream 模型的上限"}
	}
	refs, err := dashscopeImageRefs(req)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	u, _ := url.Parse(req.Base)
	endpoint := u.Scheme + "://" + u.Host + "/api/v3/images/generations"
	model := req.Model
	if model == "seedream-v5.5" || model == "doubao-seedream-5-5" {
		model = "doubao-seedream-5-5-261028"
	}
	body := map[string]any{"model": model, "prompt": req.Prompt, "size": size, "response_format": "url"}
	if len(refs) > 0 {
		body["image"] = refs
	}
	adapted.Size, adapted.Endpoint = size, "/api/v3/images/generations"
	return postDirectImage(req, adapted, endpoint, body)
}

func submitXAIImage(req ImageRequest, adapted imageAdapted) (ImageSubmitResult, error) {
	if len(req.Refs) > 5 {
		return ImageSubmitResult{}, MediaPrepareError{"xAI 图像编辑最多支持 5 张参考图"}
	}
	refs, err := dashscopeImageRefs(req)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	body := adapted.payload
	delete(body, "image")
	adapted.Endpoint = "/v1/images/generations"
	if len(refs) > 0 {
		adapted.Endpoint = "/v1/images/edits"
		images := make([]map[string]string, 0, len(refs))
		for _, ref := range refs {
			images = append(images, map[string]string{"type": "image_url", "url": ref})
		}
		if len(images) == 1 {
			body["image"] = images[0]
		} else {
			body["images"] = images
		}
	}
	endpoint := strings.TrimRight(NormalizeGatewayBaseURL(req.Base), "/") + adapted.Endpoint
	return postDirectImage(req, adapted, endpoint, body)
}

func postDirectImage(req ImageRequest, adapted imageAdapted, endpoint string, body map[string]any) (ImageSubmitResult, error) {
	status, raw, err := PostModel(req.context(), http.MethodPost, endpoint, req.APIKey, body, 180*time.Second)
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	_, direct := imageOutcome(data)
	if items, ok := data["data"].([]any); ok && len(items) > 0 {
		if item, ok := items[0].(map[string]any); ok && FirstString(item, "size") != "" {
			adapted.Size = FirstString(item, "size")
		}
	}
	return ImageSubmitResult{Status: status, Data: data, Direct: direct, Adapted: adapted}, err
}

func dispatchImage(ctx context.Context, urls []string, apiKey string, payload map[string]any, workspace string, production bool) (int, map[string]any, error) {
	var lastStatus int
	var lastData map[string]any
	timeout := 45 * time.Second
	if len(urls) == 1 && IsOpenAIImageBase(urls[0]) {
		timeout = 180 * time.Second
	}
	for _, endpoint := range urls {
		var status int
		var raw []byte
		var err error
		if isImageEditEndpoint(endpoint) {
			status, raw, err = postImageEdit(ctx, endpoint, apiKey, payload, workspace, production, timeout)
		} else {
			status, raw, err = PostModel(ctx, http.MethodPost, endpoint, apiKey, payload, timeout)
		}
		if err != nil {
			return 0, nil, err
		}
		data := map[string]any{}
		_ = json.Unmarshal(raw, &data)
		lastStatus, lastData = status, data
		taskID, direct := imageOutcome(data)
		if status >= 200 && status < 300 && (taskID != "" || direct != "") {
			return status, data, nil
		}
		if taskID == "" && ImageGatewayRouteRejected(ImageUpstreamError(data, status)) {
			return status, data, nil
		}
		if !CanTryAnotherEndpoint(status) {
			return status, data, nil
		}
	}
	return lastStatus, lastData, nil
}

func imageOutcome(data map[string]any) (string, string) {
	if data == nil {
		return "", ""
	}
	if data["error"] != nil || geminiFinishFailure(data) != "" {
		return "", ""
	}
	if text, ok := data["task_id"].(string); ok && text != "" {
		return text, ""
	}
	if nested, ok := data["data"].(map[string]any); ok {
		if text, ok := nested["task_id"].(string); ok && text != "" {
			return text, imageDirect(data)
		}
	}
	if text, ok := data["data"].(string); ok && text != "" {
		return text, imageDirect(data)
	}
	if text, ok := data["id"].(string); ok && text != "" {
		return text, imageDirect(data)
	}
	return "", imageDirect(data)
}

func imageDirect(data map[string]any) string {
	if items, ok := data["data"].([]any); ok && len(items) > 0 {
		if item, ok := items[0].(map[string]any); ok {
			if url, ok := item["url"].(string); ok && url != "" {
				return url
			}
			if b64, ok := item["b64_json"].(string); ok && b64 != "" {
				return DataImageURL(b64)
			}
		}
	}
	for _, key := range []string{"url", "output", "image_url"} {
		if text, ok := data[key].(string); ok && text != "" {
			return text
		}
	}
	return geminiImageDirect(data)
}

func ImageUpstreamError(data map[string]any, status int) string {
	if data != nil {
		if text, ok := data["message"].(string); ok && text != "" {
			return text
		}
		if text, ok := data["fail_reason"].(string); ok && text != "" {
			return text
		}
		if text, ok := data["detail"].(string); ok && text != "" {
			return text
		}
		if nested, ok := data["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && text != "" {
				return text
			}
		}
		if text, ok := data["error"].(string); ok && text != "" {
			return text
		}
		if reason := geminiFinishFailure(data); reason != "" {
			return reason
		}
	}
	if status == http.StatusUnauthorized {
		return "API 凭证未配置或令牌不合法，请前往「⚙️ 设置 -> 服务接口配置」检查并填入有效凭证"
	}
	if status == http.StatusPaymentRequired {
		return "AI 服务商账户余额不足，请充值后重试"
	}
	return "上游接口响应异常 (HTTP " + strconv.Itoa(status) + ")"
}

func ImageGatewayRouteRejected(reason string) bool {
	if message, suffix, found := strings.Cut(reason, " (request id: "); found && strings.HasSuffix(suffix, ")") {
		reason = message
	}
	if reason == "当前模型分组没可用源站，请稍后再试" || reason == "当前模型分组没有可用源站，请稍后再试" {
		return true
	}
	modelAndReason, ok := strings.CutPrefix(reason, "所有分组对于模型 ")
	if !ok {
		return false
	}
	for _, rejection := range []string{
		" 无可用渠道，请检查模型是否存在或联系管理员",
		" 不支持此 API 路径 [/v1/images/generations]，请更换请求路径或联系管理员",
		" 不支持此 API 路径 [/v1/images/edits]，请更换请求路径或联系管理员",
	} {
		model, suffix, ok := strings.Cut(modelAndReason, rejection)
		if ok && model != "" && (suffix == "" || strings.HasPrefix(suffix, " (request id: ")) {
			return true
		}
	}
	return false
}

func ImageSubmitTransportError(err error) string {
	var official officialImageConnectionError
	if errors.As(err, &official) {
		return official.Error() + "，暂时无法确认是否出图。系统没有重复提交。"
	}
	message := err.Error()
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(message), "context deadline exceeded") {
		message = "上游生图超时"
	}
	return "提交响应未确认：" + message + "。请先在上游任务记录核实是否已创建任务，避免重复生成"
}

func comflyJSONEdit(model string) bool {
	// GPT-Image-2 uses the file form. The gateway can accept JSON into its
	// queue and reject it during execution, so a 2xx cannot confirm its format.
	switch strings.ToLower(model) {
	case "gpt-image-2.6-flare", "gpt-image-2.6-sunburst", "gpt-image-2.5-flare", "gpt-image-2.5-sunburst", "grok-imagine-image", "grok-imagine-image-quality", "grok-imagine-image-2.0", "grok-4.1-image", "grok-4.2-image":
		return true
	}
	return false
}

func submitUnifiedImageEdit(req ImageRequest, a imageAdapted) (ImageSubmitResult, error) {
	refs, err := dashscopeImageRefs(req)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	a.useEdits = true
	a.Endpoint = "edits"
	delete(a.payload, "image")
	switch {
	case req.Model == "grok-imagine-image":
		a.payload["image"] = refs
	case len(refs) == 1:
		a.payload["image"] = refs[0]
	default:
		a.payload["images"] = refs
	}
	if isGptImageModel(req.Model) {
		delete(a.payload, "n")
	}
	endpoint := NormalizeGatewayBaseURL(req.Base) + "/v1/images/edits?async=true"
	status, raw, err := PostModel(req.context(), http.MethodPost, endpoint, req.APIKey, a.payload, 180*time.Second)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	// Some Comfly channels expose the OpenAI multipart edit endpoint at the same URL.
	// Retry only an explicit form-parser rejection, never an uncertain submission.
	if isGptImageModel(req.Model) && status >= 400 && data["task_id"] == nil && data["id"] == nil &&
		data["data"] == nil && strings.Contains(strings.ToLower(ImageUpstreamError(data, status)), "failed to parse multipart form") {
		delete(a.payload, "images")
		a.payload["image"] = req.Refs
		status, raw, err = postImageEdit(req.context(), endpoint, req.APIKey, a.payload, req.Workspace, req.Production, 180*time.Second)
		if err != nil {
			return ImageSubmitResult{}, err
		}
		data = map[string]any{}
		_ = json.Unmarshal(raw, &data)
	}
	task, direct := imageOutcome(data)
	return ImageSubmitResult{Status: status, Data: data, TaskID: task, Direct: direct, Adapted: a}, nil
}

func comflyGeminiImageModel(base, model, tier string) string {
	if !IsComflyImageBase(base) {
		return model
	}
	switch model {
	case "gemini-3.1-flash-image", "gemini-3.1-flash-image-preview", "nano-banana-2":
		if tier == "2K" || tier == "4K" || tier == "512px" {
			return "gemini-3.1-flash-image-preview-" + strings.ToLower(tier)
		}
	case "gemini-nano-banana-3":
		if tier == "2K" || tier == "4K" {
			return "gemini-nano-banana-3-" + strings.ToLower(tier)
		}
	}
	return model
}

func comflyProImagesModel(model, tier string) string {
	switch model {
	case "gemini-3-pro-image", "gemini-3-pro-image-preview":
		switch tier {
		case "2K":
			return "nano-banana-pro-2k"
		case "4K":
			return "nano-banana-pro-4k"
		default:
			return "nano-banana-pro"
		}
	case "gemini-3-pro-image-2k", "gemini-3-pro-image-preview-2k":
		return "nano-banana-pro-2k"
	case "gemini-3-pro-image-4k", "gemini-3-pro-image-preview-4k":
		return "nano-banana-pro-4k"
	default:
		return ""
	}
}
