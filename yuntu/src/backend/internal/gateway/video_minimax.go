package gateway

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

func MinimaxH3(model string) bool {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "h3", "minimax-h3", "minimax-h3-max":
		return true
	default:
		return false
	}
}

func minimaxH3Resolution(resolution string) string {
	switch strings.ToUpper(strings.TrimSpace(resolution)) {
	case "1080P", "2K":
		return "2K"
	case "480P":
		return "480P"
	default:
		return "768P"
	}
}

func minimaxH3Payload(model, prompt, mode, ratio, resolution string, duration int, images, videos []string, audio, audioSet, watermark bool) map[string]any {
	if audioSet && !audio && !strings.Contains(prompt, "silent") && !strings.Contains(prompt, "无声") && !strings.Contains(prompt, "静音") {
		prompt = strings.TrimSpace(prompt) + " (silent video, no sound)"
	}
	content := []map[string]any{{"type": "text", "text": prompt}}
	for index, image := range images {
		role := "reference_image"
		if mode == "last_frame" {
			role = "last_frame"
		}
		if mode == "first_frame" || mode == "first_last_frame" {
			role = "first_frame"
			if index > 0 {
				role = "last_frame"
			}
		}
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]string{"url": image}, "role": role})
	}
	for _, video := range videos {
		content = append(content, map[string]any{"type": "video_url", "video_url": map[string]string{"url": video}, "role": "reference_video"})
	}
	if mode == "first_frame" || mode == "last_frame" || mode == "first_last_frame" {
		ratio = "adaptive"
	}
	body := map[string]any{
		"model":            model,
		"content":          content,
		"duration":         duration,
		"resolution":       minimaxH3Resolution(resolution),
		"ratio":            ratio,
		"prompt_optimizer": IsModelPEEnabled(model),
	}
	if strings.EqualFold(model, "h3") || strings.EqualFold(model, "minimax-h3") {
		body["model"] = "MiniMax-H3"
	} else if strings.EqualFold(model, "minimax-h3-max") {
		body["model"] = "MiniMax-H3-Max"
	}
	if watermark {
		body["aigc_watermark"] = true
	}
	return body
}

func minimaxDedicatedHost(base string) bool {
	return IsMiniMaxVideoBase(base) || IsComflyVideoBase(base) || IsMetasoVideoBase(base) || IsSoonStudioVideoBase(base)
}

func MinimaxH3Route(base string) (submit, query []string) {
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	if IsMetasoVideoBase(base) {
		root = minimaxMetasoRoot(base)
		return []string{root + "/video_generation"}, []string{root + "/query/video_generation/{taskId}"}
	}
	if IsMiniMaxVideoBase(base) {
		root = strings.TrimSuffix(root, "/v2")
		return []string{root + "/v2/video_generation"}, []string{root + "/v2/query/video_generation/{taskId}"}
	}
	if IsSoonStudioVideoBase(base) {
		return []string{root + "/minimax/v2/video_generation"}, []string{root + "/minimax/v2/query/video_generation/{taskId}"}
	}
	if IsComflyVideoBase(base) {
		return []string{root + "/v1/videos"}, []string{root + "/v1/videos/{taskId}"}
	}
	// Unknown gateways retain their previous flat JSON routes, while keeping
	// native H3 proxy routes (v2/v1) as fallbacks on 404/405/415.
	return []string{root + "/v1/videos", root + "/v2/videos/generations", root + "/minimax/v2/video_generation", root + "/minimax/v1/video_generation"},
		[]string{root + "/v1/videos/{taskId}", root + "/v2/videos/generations/{taskId}", root + "/minimax/v2/query/video_generation/{taskId}", root + "/minimax/v1/query/video_generation?task_id={taskId}"}
}

func RouteMinimaxH3Submission(base string, adapted *VideoRequest) map[string][]string {
	adapted.Endpoints, adapted.Queries = MinimaxH3Route(base)
	if IsMiniMaxVideoBase(base) || IsMetasoVideoBase(base) || IsSoonStudioVideoBase(base) {
		return nil
	}
	content, _ := adapted.Payload["content"].([]map[string]any)
	body := map[string]any{
		"model": adapted.Payload["model"], "prompt": "", "seconds": strconv.Itoa(adapted.Duration),
		"aspect_ratio": adapted.Payload["ratio"], "resolution": adapted.Payload["resolution"], "mode": "multimodal-to-video",
	}
	if body["resolution"] == "2K" {
		body["resolution"] = "2k"
	}
	for _, item := range content {
		kind, _ := item["type"].(string)
		if kind == "text" {
			body["prompt"] = item["text"]
			continue
		}
		field := map[string]string{"image_url": "imageUrls", "video_url": "videoUrls", "audio_url": "audioUrls"}[kind]
		if field == "" {
			continue
		}
		node, _ := item[kind].(map[string]string)
		refs, _ := body[field].([]string)
		body[field] = append(refs, node["url"])
		if role, _ := item["role"].(string); role == "first_frame" || role == "last_frame" {
			body["mode"] = "image-to-video"
		}
	}
	if len(content) == 1 {
		body["mode"] = "text-to-video"
	}
	adapted.Payload = body
	if !IsComflyVideoBase(base) {
		return nil
	}
	fields := make(map[string][]string, len(body))
	for key, value := range body {
		if text, ok := value.(string); ok {
			fields[key] = []string{text}
		} else if refs, ok := value.([]string); ok {
			fields[key] = refs
		}
	}
	return fields
}

func minimaxMetasoRoot(base string) string {
	parsed, _ := url.Parse(strings.TrimSpace(base))
	return parsed.Scheme + "://" + parsed.Host + "/api/minimax/v2"
}

func MinimaxMetasoResolution(resolution string) string {
	resolution = strings.ToUpper(strings.TrimSpace(resolution))
	if resolution == "720P" {
		return "768P"
	}
	if resolution == "" {
		return "480P"
	}
	return resolution
}

func MinimaxMetasoSpecError(resolution, aspect string, duration float64) string {
	resolution = MinimaxMetasoResolution(resolution)
	if !slices.Contains([]string{"480P", "768P", "1080P", "2K"}, resolution) {
		return "当前模型不支持所选清晰度，请重新选择"
	}
	if !slices.Contains(videoRatios, aspect) {
		return "当前模型不支持所选比例，请重新选择"
	}
	if duration != float64(int(duration)) || duration < 4 || duration > 15 {
		return "为避免超时长翻倍计费，秘塔 H3 生成时长限制为 4～15 秒（整数）"
	}
	return ""
}

func ApplyMinimaxH3Channel(base string, payload map[string]json.RawMessage, adapted *VideoRequest) {
	if !MinimaxH3(adapted.ModelID) || !IsMetasoVideoBase(base) {
		return
	}
	resolution := MinimaxMetasoResolution(RawStringValue(payload["resolution"]))
	adapted.Resolution = resolution
	adapted.Size = videoPixelSize(adapted.Ratio, resolution)
	adapted.Payload["resolution"] = resolution
	adapted.Payload["fast_mode"] = false
	contextIR, present := RawBoolPresent(payload, "context_ir_enabled")
	if !present {
		contextIR = true
	}
	adapted.Payload["context_ir_enabled"] = contextIR
}

func PrepareMinimaxH3Media(ctx context.Context, body map[string]any, workspace string, production bool, uploadVideo func(string) (string, error), resolveAudio func(string) (string, error)) error {
	content, _ := body["content"].([]map[string]any)
	imageIndex := 0
	for _, item := range content {
		kind, _ := item["type"].(string)
		if kind == "text" {
			continue
		}
		node, _ := item[kind].(map[string]string)
		ref := strings.TrimSpace(node["url"])
		if strings.HasPrefix(ref, "//") {
			ref = "https:" + ref
		}
		var err error
		switch kind {
		case "image_url":
			ref, err = DashscopeImageRef(ctx, ref, imageIndex, workspace, production)
			imageIndex++
		case "video_url":
			if strings.HasPrefix(ref, "/storage/") {
				ref, err = uploadVideo(ref)
			}
		case "audio_url":
			ref, err = resolveAudio(ref)
		}
		if err != nil {
			return err
		}
		if kind != "image_url" {
			parsed, parseErr := url.Parse(ref)
			if parseErr != nil || parsed.Host == "" || parsed.User != nil || parsed.Scheme != "https" && parsed.Scheme != "http" {
				return MediaPrepareError{Message: "H3 参考视频与音频需要公网 HTTP(S) 链接或当前工作区素材"}
			}
		}
		item[kind] = map[string]string{"url": ref}
	}
	return nil
}
