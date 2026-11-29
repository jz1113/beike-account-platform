package gateway

import (
	"net/url"
	"strconv"
	"strings"
)

const SandVideoModel = "magi-2"

func sandFrameMode(mode string) bool {
	return mode == "first_frame" || mode == "first_last_frame"
}

func SandGenerationPath(mode string) string {
	if sandFrameMode(mode) {
		return "/compatible/ark/api/v3/contents/generations/tasks"
	}
	return "/v2/generations"
}

type SandVideo struct {
	Prompt, Mode, Ratio, Resolution string
	Duration                        int
	Images, Videos, Audios          []string
	Audio                           *bool
	Seed                            *int64
	PreservePrompt                  bool
}

func (s SandVideo) Payload() map[string]any {
	frames := sandFrameMode(s.Mode)
	items := []map[string]any{{"type": "text", "text": s.Prompt}}
	for _, group := range []struct {
		kind string
		refs []string
	}{{"image", s.Images}, {"video", s.Videos}, {"audio", s.Audios}} {
		for i, ref := range group.refs {
			source := map[string]string{"url": ref}
			if frames {
				role := "first_frame"
				if i == 1 {
					role = "last_frame"
				}
				items = append(items, map[string]any{"type": "image_url", "role": role, "image_url": source})
			} else {
				items = append(items, map[string]any{"type": "reference_" + group.kind, group.kind: source})
			}
		}
	}
	body := map[string]any{"model": SandVideoModel, "duration": s.Duration, "resolution": s.Resolution}
	audioKey, enhanceKey := "generateAudio", "enhancePrompt"
	if frames {
		body["content"], body["ratio"] = items, s.Ratio
		audioKey, enhanceKey = "generate_audio", "enhance_prompt"
	} else {
		body["parts"], body["aspectRatio"] = items, s.Ratio
	}
	if s.Audio != nil {
		body[audioKey] = *s.Audio
	}
	if s.Seed != nil {
		body["seed"] = *s.Seed
	}
	body[enhanceKey] = IsModelPEEnabled(SandVideoModel) && !s.PreservePrompt
	return body
}

func ValidSandID(id string) bool {
	value, err := strconv.ParseInt(id, 10, 64)
	return err == nil && value > 0 && strconv.FormatInt(value, 10) == id
}

func SandGenerationID(data map[string]any) string {
	id, _ := data["id"].(string)
	if ValidSandID(id) {
		return id
	}
	return ""
}

func SandErrorGenerationID(data map[string]any) string {
	details, _ := data["details"].(map[string]any)
	id, _ := details["generation_id"].(string)
	if ValidSandID(id) {
		return id
	}
	return ""
}

func ValidSandReference(ref string) bool {
	if id, ok := strings.CutPrefix(ref, "asset://"); ok {
		return ValidSandID(id)
	}
	parsed, err := url.Parse(ref)
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" &&
		parsed.User == nil && !strings.Contains(ref, "#") && len(ref) <= 8192
}
