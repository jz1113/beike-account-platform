package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/platform/media"
)

type dashscopeImageProtocol struct{}

func (dashscopeImageProtocol) ID() string { return "dashscope" }

func (dashscopeImageProtocol) Submit(req ImageRequest) (ImageSubmitResult, error) {
	kind, reject := dashscopeImageKind(req.Model)
	adapted := imageAdapted{
		Family: "dashscope-" + kind, ModelID: req.Model, Prompt: req.Prompt, Size: req.Size, Endpoint: kind,
	}
	if reject != "" {
		return ImageSubmitResult{Status: http.StatusBadRequest, Data: map[string]any{"message": reject}, Adapted: adapted}, nil
	}
	isQianwenCreate := IsQianwenCreateBase(req.Base)
	images, err := dashscopeImageRefs(req)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	if message := dashscopeReferenceLimitError(req.Model, len(images)); message != "" {
		return ImageSubmitResult{}, MediaPrepareError{message}
	}
	size := dashscopePixelSize(req.Model, req.Size, req.Quality)
	adapted.Size = strings.ReplaceAll(size, "*", "x")
	body := dashscopeImageBody(req, kind, images, size)
	async := dashscopeUsesAsync(req.Model, kind)
	endpoint := DashScopeRoot(req.Base) + dashscopeImagePath(async)
	headers := map[string]string{}
	timeout := 300 * time.Second
	if isQianwenCreate {
		endpoint = DashScopeRoot(req.Base) + QianwenCreateTaskPath
		timeout = 45 * time.Second
		adapted.Endpoint = "aigc-tasks"
	} else if async {
		headers["X-DashScope-Async"] = "enable"
		timeout = 45 * time.Second
		adapted.Endpoint = "image-generation"
	} else {
		adapted.Endpoint = "multimodal-generation"
	}
	adapted.payload = body
	status, raw, err := PostModelHeaders(req.context(), http.MethodPost, endpoint, req.APIKey, body, timeout, headers)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	if message := dashscopeFailure(data, status); message != "" && dashscopeImageURL(data) == "" && dashscopeTaskID(data) == "" {
		outStatus := status
		if outStatus < 400 || outStatus >= 500 {
			outStatus = http.StatusBadRequest
		}
		data["message"] = message
		return ImageSubmitResult{Status: outStatus, Data: data, Adapted: adapted}, nil
	}
	return ImageSubmitResult{
		Status: status, Data: data, TaskID: dashscopeTaskID(data), Direct: dashscopeImageURL(data), Adapted: adapted,
	}, nil
}

func (dashscopeImageProtocol) Poll(req ImagePollRequest) (MediaPollResult, map[string]any, bool) {
	endpoint := DashScopeRoot(req.Base) + "/api/v1/tasks/" + url.PathEscape(req.TaskID)
	status, raw, err := PostModel(req.context(), http.MethodGet, endpoint, req.APIKey, nil, 8*time.Second)
	if err != nil || status < 200 || status >= 300 {
		return MediaPollResult{}, nil, false
	}
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil {
		return MediaPollResult{}, nil, false
	}
	state := strings.ToUpper(dashscopeTaskStatus(data))
	image := dashscopeImageURL(data)
	switch state {
	case "PENDING", "RUNNING", "SUSPENDED":
		return MediaPollResult{Status: "IN_PROGRESS", Progress: "50%"}, data, true
	case "SUCCEEDED":
		if image == "" {
			return MediaPollResult{Status: "IN_PROGRESS", Progress: "90%"}, data, true
		}
		return MediaPollResult{Status: "SUCCESS", Result: image, Progress: "100%"}, data, true
	case "FAILED", "CANCELED", "CANCELLED", "UNKNOWN":
		reason := dashscopeTaskFailure(data)
		if reason == "" {
			reason = "上游明确返回任务失败"
		}
		return MediaPollResult{Status: "FAILURE", Reason: reason, Progress: "0%"}, data, true
	default:
		if image != "" {
			return MediaPollResult{Status: "SUCCESS", Result: image, Progress: "100%"}, data, true
		}
		return MediaPollResult{}, data, false
	}
}

func dashscopeImageKind(model string) (string, string) {
	id := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(id, "qwen-image"):
		return "qwen", ""
	case strings.Contains(id, "wan2.7-image"), strings.Contains(id, "wan2.6-image"), strings.Contains(id, "wan2.6-t2i"):
		return "wan", ""
	case strings.Contains(id, "wan"):
		return "wan", "该万相版本暂未适配，请使用 wan2.6 或 wan2.7 图像模型"
	default:
		return "qwen", "该模型暂未适配千问原生生图接口"
	}
}

func dashscopeUsesAsync(_, kind string) bool {
	return kind == "wan"
}

func dashscopeImagePath(async bool) string {
	if async {
		return "/api/v1/services/aigc/image-generation/generation"
	}
	return "/api/v1/services/aigc/multimodal-generation/generation"
}

func dashscopeReferenceLimit(model string) int {
	id := strings.ToLower(model)
	switch {
	case strings.Contains(id, "qwen-image-2.1"), strings.Contains(id, "qwen-image-2-1"):
		return 10
	case strings.Contains(id, "qwen-image"):
		return 3
	default:
		return 0
	}
}

func dashscopeReferenceLimitError(model string, count int) string {
	limit := dashscopeReferenceLimit(model)
	if limit > 0 && count > limit {
		return "该模型最多支持 " + strconv.Itoa(limit) + " 张参考图"
	}
	return ""
}

func dashscopeImageBody(req ImageRequest, kind string, images []string, size string) map[string]any {
	content := make([]any, 0, len(images)+1)
	for _, image := range images {
		content = append(content, map[string]any{"image": image})
	}
	content = append(content, map[string]any{"text": req.Prompt})
	extend, thinking := dashscopeRewrite(req.Strength)
	parameters := map[string]any{"size": size, "n": 1, "watermark": false}
	id := strings.ToLower(req.Model)
	if strings.Contains(id, "wan2.7-image") {
		parameters["thinking_mode"] = extend || thinking
	} else {
		parameters["prompt_extend"] = extend
		if extend && dashscopeThinkingModel(id) && !IsQianwenCreateBase(req.Base) {
			parameters["enable_thinking"] = thinking
		}
		if text := dashscopeNegativePrompt(id, req.Negative); text != "" {
			parameters["negative_prompt"] = text
		}
	}
	return map[string]any{
		"model": req.Model,
		"input": map[string]any{
			"messages": []any{map[string]any{"role": "user", "content": content}},
		},
		"parameters": parameters,
	}
}

func dashscopeThinkingModel(id string) bool {
	return strings.Contains(id, "qwen-image-3") || strings.Contains(id, "qwen-image-2.1-pro") || strings.Contains(id, "qwen-image-2-1-pro")
}

func dashscopeNegativePrompt(id, negative string) string {
	if strings.Contains(id, "qwen-image-2.1-pro") || strings.Contains(id, "qwen-image-2-1-pro") {
		return ""
	}
	return truncateRunes(strings.TrimSpace(negative), 500)
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func dashscopeRewrite(strength string) (extend bool, thinking bool) {
	switch strings.ToLower(strings.TrimSpace(strength)) {
	case "low":
		return false, false
	case "medium":
		return true, false
	default:
		return true, true
	}
}

func dashscopeImageRefs(req ImageRequest) ([]string, error) {
	isQianwenCreate := IsQianwenCreateBase(req.Base)
	out := make([]string, 0, len(req.Refs))
	for index, ref := range req.Refs {
		if isQianwenCreate {
			normalized := strings.TrimSpace(LocalEditStorageReference(NormalizeImageRef(ref)))
			if normalized == "" {
				continue
			}
			if isPublicHTTPMediaURL(normalized) {
				out = append(out, normalized)
				continue
			}
			return nil, MediaPrepareError{"千问创作开放平台参考图仅支持公网可访问的 HTTP/HTTPS 图片链接，不支持 Base64、本地文件或内网地址"}
		}
		value, err := DashscopeImageRef(req.context(), ref, index, req.Workspace, req.Production)
		if err != nil {
			return nil, err
		}
		if value != "" {
			out = append(out, value)
		}
	}
	return out, nil
}

func DashscopeImageRef(ctx context.Context, ref string, index int, workspace string, production bool) (string, error) {
	ref = LocalEditStorageReference(NormalizeImageRef(ref))
	lower := strings.ToLower(ref)
	switch {
	case strings.HasPrefix(lower, "data:image/"):
		return ref, nil
	case strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "http://"):
		if media.RemoteImageNeedsInline(ref) {
			file, err := LoadEditImage(ctx, ref, index, workspace, production)
			if err != nil {
				return "", err
			}
			return "data:" + file.MIME + ";base64," + base64.StdEncoding.EncodeToString(file.Data), nil
		}
		return ref, nil
	case strings.HasPrefix(ref, "/storage/"):
		file, err := LoadEditImage(ctx, ref, index, workspace, production)
		if err != nil {
			return "", err
		}
		return "data:" + file.MIME + ";base64," + base64.StdEncoding.EncodeToString(file.Data), nil
	case ref == "":
		return "", nil
	default:
		return "", MediaPrepareError{"不支持的参考图地址"}
	}
}

func dashscopeImageURL(data map[string]any) string {
	output, _ := data["output"].(map[string]any)
	if output == nil {
		return ""
	}
	if choices, ok := output["choices"].([]any); ok {
		for _, choice := range choices {
			item, _ := choice.(map[string]any)
			message, _ := item["message"].(map[string]any)
			content, _ := message["content"].([]any)
			for _, part := range content {
				node, _ := part.(map[string]any)
				if text, ok := node["image"].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	if results, ok := output["results"].([]any); ok {
		for _, result := range results {
			node, _ := result.(map[string]any)
			if text, ok := node["url"].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

func dashscopeTaskID(data map[string]any) string {
	if output, ok := data["output"].(map[string]any); ok {
		if text, ok := output["task_id"].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if text, ok := data["task_id"].(string); ok {
		return strings.TrimSpace(text)
	}
	return ""
}

func dashscopeTaskStatus(data map[string]any) string {
	if output, ok := data["output"].(map[string]any); ok {
		if text, ok := output["task_status"].(string); ok && text != "" {
			return text
		}
	}
	if text, ok := data["task_status"].(string); ok {
		return text
	}
	return ""
}

func dashscopeTaskFailure(data map[string]any) string {
	code := dashscopeCode(data)
	switch {
	case code == "DataInspectionFailed":
		return "内容审核未通过，请修改提示词后重试"
	case strings.HasPrefix(code, "Throttling"):
		return "触发限流，请稍后重试"
	case code == "InvalidApiKey":
		return "API 密钥无效，请检查千问服务商配置"
	}
	if text := dashscopeMessage(data); text != "" {
		return text
	}
	return code
}

func dashscopeFailure(data map[string]any, status int) string {
	code := dashscopeCode(data)
	switch {
	case code == "DataInspectionFailed":
		return "内容审核未通过，请修改提示词后重试"
	case strings.HasPrefix(code, "Throttling"), status == http.StatusTooManyRequests:
		return "触发限流，请稍后重试"
	case code == "InvalidApiKey":
		return "API 密钥无效，请检查千问服务商配置"
	case code != "" && status >= 400:
		if text := dashscopeMessage(data); text != "" {
			return text
		}
		return code
	case status >= 400:
		return ImageUpstreamError(data, status)
	default:
		return ""
	}
}

func dashscopeCode(data map[string]any) string {
	if text, ok := data["code"].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if output, ok := data["output"].(map[string]any); ok {
		if text, ok := output["code"].(string); ok {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func dashscopeMessage(data map[string]any) string {
	if text, ok := data["message"].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if output, ok := data["output"].(map[string]any); ok {
		if text, ok := output["message"].(string); ok {
			return strings.TrimSpace(text)
		}
	}
	return ""
}
