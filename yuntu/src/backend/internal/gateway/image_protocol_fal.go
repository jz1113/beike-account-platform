package gateway

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
)

type falImageProtocol struct{}

func (falImageProtocol) ID() string { return "fal" }

func IsFalImageBase(base string) bool {
	root, _ := FalQueueBase(base, false)
	return root != ""
}

func falImageRoute(base, key string) (string, map[string]string) {
	return FalRouteForProtocol(base, key, true)
}

func FalRouteForProtocol(base, key string, allowComflyRoot bool) (string, map[string]string) {
	if root, auth := FalQueueBase(base, allowComflyRoot); root != "" {
		return root, map[string]string{"Authorization": auth + " " + key}
	}
	if !allowComflyRoot {
		return "", nil
	}
	return NormalizeGatewayBaseURL(base), map[string]string{"Authorization": "Key " + key}
}

func falImageInput(req ImageRequest, route FalImageRoute) (string, map[string]any, string, error) {
	body := map[string]any{"prompt": req.Prompt, "num_images": 1}
	path := "/" + route.Path + route.TextSuffix
	maxRefs := 14
	size := req.Size
	switch route.Format {
	case "qwen":
		width, height, ok := falQwenImagePixelSize(route.Model, req.Size, req.AspectRatio, req.ImageQuality, req.Quality)
		if !ok || width < 1 || height < 1 || width > 4194304 || height > 4194304 || int64(width)*int64(height) < 262144 || int64(width)*int64(height) > 4194304 {
			return "", nil, "", MediaPrepareError{"Qwen Image 3 需要 262144 至 4194304 总像素的宽高尺寸，请选择 1K 或 2K"}
		}
		body["image_size"] = map[string]int{"width": width, "height": height}
		if req.Negative != "" {
			body["negative_prompt"] = req.Negative
		}
		maxRefs = 3
	case "gpt":
		tier := cmp.Or(req.ImageQuality, req.Quality)
		_, size, _ = normalizeGptImageRequest(route.Model, req.Size, tier)
		body["image_size"] = falImagePixelValue(size)
		body["quality"] = gptImageWireQuality(route.Model, req.Quality, gptImageQualityTier(req.Quality))
		maxRefs = 16
	case "h3":
		if w, h, ok := parsePixelSize(size); ok && min(w, h) >= 468 && max(w, h) <= 7745 &&
			w*h >= 655_360 && w*h <= 20_000_000 && max(w, h) <= 3*min(w, h) {
			body["image_size"] = falImagePixelValue(size)
		} else if ratio := resolveGeminiAspectRatio("", size, req.AspectRatio); ratio != "" {
			_, pixels, _ := normalizeGptImageRequest("gpt-image-2", ratio, cmp.Or(req.ImageQuality, req.Quality))
			body["image_size"] = falImagePixelValue(pixels)
		}
		maxRefs = 16
	case "muse", "lite":
		ratio := strings.TrimSpace(req.AspectRatio)
		if _, _, ok := parseColonPair(ratio); !ok {
			ratio = resolveGeminiAspectRatio("gemini-3.1-flash-image", req.Size, req.AspectRatio)
		}
		if ratio != "" {
			body["aspect_ratio"] = ratio
		}
		if route.Format == "muse" {
			maxRefs = 10
		}
	case "seedream":
		size = falSeedreamSize(req)
		body["image_size"] = falImagePixelValue(size)
		maxRefs = 10
	case "banana":
		if ratio := resolveGeminiAspectRatio(route.Model, req.Size, req.AspectRatio); ratio != "" {
			body["aspect_ratio"] = ratio
		}
		resolution := resolveGeminiImageSize(route.Model, req.Size, req.Quality, req.ImageQuality)
		if resolution == "512px" {
			resolution = "0.5K"
		}
		body["resolution"] = resolution
	}
	if len(req.Refs) > 0 {
		if len(req.Refs) > maxRefs {
			return "", nil, "", MediaPrepareError{"此 fal 模型最多支持 " + strconv.Itoa(maxRefs) + " 张参考图"}
		}
		refs, err := dashscopeImageRefs(req)
		if err != nil {
			return "", nil, "", err
		}
		path = "/" + route.Path + "/edit"
		body["image_urls"] = refs
	}
	return path, body, size, nil
}

func falImagePixelValue(size string) any {
	if width, height, ok := parsePixelSize(size); ok {
		return map[string]int{"width": width, "height": height}
	}
	return size
}

func falQwenImagePixelSize(model, rawSize, aspectRatio, imageQuality, quality string) (int, int, bool) {
	normalized := strings.ToLower(strings.TrimSpace(rawSize))
	if width, height, ok := dashscopePixelPair(normalized); ok {
		return width, height, true
	}
	resolvedQuality := cmp.Or(strings.TrimSpace(imageQuality), strings.TrimSpace(quality))
	ratioArg := strings.TrimSpace(aspectRatio)
	switch normalized {
	case "", "auto":
		if ratioArg == "" {
			ratioArg = "1:1"
		}
	case "1k", "2k", "4k", "low", "medium", "high", "hd", "xhigh", "max":
		if resolvedQuality == "" {
			resolvedQuality = normalized
		}
		if ratioArg == "" {
			ratioArg = "1:1"
		}
	default:
		if !strings.Contains(normalized, ":") {
			return 0, 0, false
		}
		ratioArg = normalized
	}
	return dashscopePixelPair(strings.ReplaceAll(dashscopePixelSize(model, ratioArg, resolvedQuality), "*", "x"))
}

func falSeedreamSize(req ImageRequest) string {
	w, h, ok := parsePixelSize(req.Size)
	width, height := float64(w), float64(h)
	if !ok {
		width, height, ok = parseColonPair(cmp.Or(req.AspectRatio, req.Size))
		ratio := width / height
		if !ok || math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 {
			if req.ImageQuality == "low" {
				return "auto_1K"
			}
			return "auto_2K"
		}
		pixels := float64(2048 * 2048)
		if req.ImageQuality == "low" {
			pixels = 1024 * 1024
		}
		ratio = min(16.0, max(1.0/16, ratio))
		width, height = math.Sqrt(pixels*ratio), math.Sqrt(pixels/ratio)
	}
	ratio := min(16.0, max(1.0/16, width/height))
	pixels := min(4624220.0, max(925000.0, width*height))
	if ratio == width/height && pixels == width*height {
		return fmt.Sprintf("%dx%d", int(width), int(height))
	}
	return fmt.Sprintf("%dx%d", int(math.Sqrt(pixels*ratio)), int(math.Sqrt(pixels/ratio)))
}

func (falImageProtocol) Submit(req ImageRequest) (ImageSubmitResult, error) {
	route, supported := FalImageModelRoute(req.Model)
	if !supported {
		return ImageSubmitResult{}, MediaPrepareError{"该模型还未接入 Fal 生图队列，请在设置中选择该渠道可同步的模型"}
	}
	path, body, size, err := falImageInput(req, route)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	base, headers := falImageRoute(req.Base, req.APIKey)
	target := base + path
	if override := ResolveEndpointOverride(req.Base, req.EndpointOverride); override != "" {
		target = override
	}
	status, raw, err := CallModelQueue(req.context(), http.MethodPost, target, body, 45*time.Second, headers)
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	adapted := imageAdapted{Family: "fal", ModelID: req.Model, Prompt: req.Prompt, Size: size, Endpoint: path}
	return ImageSubmitResult{
		Status: status, Data: data, TaskID: FirstString(data, "request_id"), Adapted: adapted,
		Rejection: falImagePoolRejection(status, target, data),
	}, err
}

func falImagePoolRejection(status int, target string, data map[string]any) string {
	endpoint, err := url.Parse(target)
	if err != nil || endpoint.Scheme != "https" || falImageHasSubmissionEvidence(data) {
		return ""
	}
	reason := ImageUpstreamError(data, status)
	if wrapped := StoredFalImagePoolRejection(reason); wrapped != "" {
		reason = wrapped
	}
	if ComflyFalPoolRejected(status, endpoint.Host, endpoint.Path, reason) {
		return reason
	}
	return ""
}

func StoredFalImagePoolRejection(reason string) string {
	var receipt map[string]any
	if json.Unmarshal([]byte(reason), &receipt) != nil || falImageHasSubmissionEvidence(receipt) {
		return ""
	}
	detail, _ := receipt["error"].(map[string]any)
	message := FirstString(detail, "message")
	if FirstString(detail, "code") == "no_upstream_key" && IsComflyFalPoolMessage(message) {
		return message
	}
	return ""
}

func falImageHasSubmissionEvidence(data map[string]any) bool {
	nested, _ := data["data"].(map[string]any)
	if nested == nil && data["data"] != nil {
		return true
	}
	for _, receipt := range []map[string]any{data, nested} {
		if gatewaydomain.NormalizeUsage(receipt) != nil {
			return true
		}
		for _, field := range []string{"request_id", "task_id", "id", "response_url", "status_url", "images", "usage", "usageMetadata", "unit_price"} {
			if receipt[field] != nil {
				return true
			}
		}
	}
	return false
}

func (falImageProtocol) Poll(req ImagePollRequest) (MediaPollResult, map[string]any, bool) {
	route, supported := FalImageModelRoute(req.Model)
	if !supported {
		return MediaPollResult{}, nil, false
	}
	// Queue reads use the model root and the selected gateway, even if the
	// submit response advertises an absolute URL at a different origin.
	base, headers := falImageRoute(req.Base, req.APIKey)
	endpoint := base + route.QueuePath() + "/requests/" + url.PathEscape(req.TaskID)
	status, raw, err := CallModelQueue(req.context(), http.MethodGet, endpoint+"/status", nil, 5*time.Second, headers)
	data := map[string]any{}
	if err != nil || status < 200 || status >= 300 || json.Unmarshal(raw, &data) != nil {
		return MediaPollResult{}, nil, false
	}
	switch strings.ToUpper(FirstString(data, "status")) {
	case "IN_QUEUE", "IN_PROGRESS":
		return MediaPollResult{Status: "IN_PROGRESS", Progress: ProgressText(data)}, data, true
	case "COMPLETED":
		if message := FirstString(data, "error"); message != "" {
			return MediaPollResult{Status: "FAILURE", Reason: message, Progress: "0%"}, data, true
		}
	case "FAILED", "FAILURE", "CANCELED", "CANCELLED":
		reason := FirstString(data, "error", "message")
		if reason == "" {
			reason = "Fal 队列任务失败或已取消"
		}
		return MediaPollResult{Status: "FAILURE", Reason: reason, Progress: "0%"}, data, true
	default:
		return MediaPollResult{}, nil, false
	}
	status, raw, err = CallModelQueue(req.context(), http.MethodGet, endpoint, nil, 5*time.Second, headers)
	result := map[string]any{}
	if err != nil || json.Unmarshal(raw, &result) != nil {
		return MediaPollResult{}, nil, false
	}
	if FalResultFailed(status, result) {
		return MediaPollResult{Status: "FAILURE", Reason: ImageUpstreamError(result, status), Progress: "0%"}, result, true
	}
	if status < 200 || status >= 300 {
		return MediaPollResult{}, nil, false
	}
	if images, ok := result["images"].([]any); ok && len(images) > 0 {
		if image, ok := images[0].(map[string]any); ok {
			if resultURL := HTTPSMediaURL(image["url"]); resultURL != "" {
				return MediaPollResult{Status: "SUCCESS", Result: resultURL, Progress: "100%"}, result, true
			}
		}
	}
	return MediaPollResult{}, nil, false
}

// The queue result endpoint forwards the model's HTTP status after completion.
// Authentication, missing requests, and transient gateway errors remain query errors.
func FalResultFailed(status int, result map[string]any) bool {
	return status == http.StatusUnprocessableEntity && result["detail"] != nil ||
		FirstString(result, "error_type") == "request_timeout"
}
