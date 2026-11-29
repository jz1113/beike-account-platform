package gateway

import (
	"net/url"
	"strings"
)

const (
	MoarkTaskPath   = "/v1/task/{taskId}"
	MoarkVideoPath  = "/v1/async/videos/generations/multimodal"
	MoarkImageModel = "minimax-h3-image"
)

func IsMoarkBase(base string) bool {
	parsed, err := url.Parse(NormalizeGatewayBaseURL(base))
	return err == nil && parsed.Scheme == "https" && strings.EqualFold(parsed.Host, "api.moark.com") &&
		parsed.User == nil && parsed.Path == "" && parsed.RawQuery == "" && parsed.Fragment == ""
}

func MoarkImagePath(edit bool) string {
	if edit {
		return "/v1/async/images/edits"
	}
	return "/v1/async/images/generations"
}

// MoarkVideoModel limits the adapter to the two models whose routes we configure.
func MoarkVideoModel(model string) string {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "minimax-h3", "h3":
		return "MiniMax-H3"
	case "wan3.0-video":
		return "wan3.0-video"
	default:
		return ""
	}
}

// MoarkVideoPayload maps the already prepared Wan references into Moark content.
// MiniMax already uses the same typed content format.
func MoarkVideoPayload(model string, native map[string]any, wanSourceVideo bool) map[string]any {
	native["model"] = model
	if model == "MiniMax-H3" {
		return native
	}
	input, _ := native["input"].(map[string]any)
	media, _ := input["media"].([]map[string]string)
	content := []map[string]any{{"type": "text", "text": input["prompt"]}}
	for _, reference := range media {
		role := reference["type"]
		kind := "image_url"
		switch role {
		case "reference_video":
			kind = "video_url"
			if wanSourceVideo {
				role = "source_video"
			}
		case "reference_audio":
			kind = "audio_url"
		}
		content = append(content, map[string]any{"type": kind, kind: map[string]string{"url": reference["url"]}, "role": role})
	}
	body := map[string]any{"model": model, "content": content}
	parameters, _ := native["parameters"].(map[string]any)
	for _, field := range []string{"duration", "resolution", "ratio", "audio", "prompt_extend", "watermark", "seed"} {
		if value, present := parameters[field]; present {
			body[field] = value
		}
	}
	return body
}
