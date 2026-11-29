package gateway

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

func VideoFrameList(payload map[string]json.RawMessage) []string {
	images := RawStringList(payload["images"])
	first := RawStringValue(payload["first_frame_image"])
	reference := RawStringValue(payload["referenceImageUrl"])
	last := RawStringValue(payload["last_frame_image"])
	if first != "" && !slices.Contains(images, first) {
		images = append([]string{first}, images...)
	}
	if reference != "" && !slices.Contains(images, reference) {
		images = append([]string{reference}, images...)
	}
	if last != "" && !slices.Contains(images, last) {
		images = append(images, last)
	}
	return images
}

func VideoRefMode(payload map[string]json.RawMessage) string {
	if mode := RawStringValue(payload["ref_mode"]); mode != "" {
		return mode
	}
	if RawStringValue(payload["last_frame_image"]) != "" {
		return "first_last_frame"
	}
	if RawStringValue(payload["first_frame_image"]) != "" {
		return "first_frame"
	}
	return "omni"
}

func ResolveVideoMode(model, mode string, imageCount, videoCount int) string {
	if mode == "" {
		preferred := "text"
		if videoCount > 0 && VeoModel(model) {
			preferred = "extend"
		} else if videoCount > 0 || imageCount > 2 {
			preferred = "omni"
		} else if imageCount == 2 {
			preferred = "first_last_frame"
		} else if imageCount == 1 {
			preferred = "first_frame"
		}
		if VideoModeAllowed(model, preferred) {
			return preferred
		}
		return VideoModes(model)[0]
	}
	normalized := mode
	if mode == "multi_frame" || mode == "reference_image" {
		normalized = "omni"
	}
	if normalized == "omni" && !VideoModeAllowed(model, "omni") && videoCount == 0 && imageCount <= 1 {
		if imageCount > 0 {
			return "first_frame"
		}
		return "text"
	}
	return normalized
}

func VideoModeAllowed(model, mode string) bool {
	for _, item := range VideoModes(model) {
		if item == mode {
			return true
		}
	}
	return false
}

func ReferenceVideoAllowed(model string) bool {
	model = VideoCapabilityModelID(model)
	return model == SandVideoModel || Kling4Model(model) || model == "minimax-h3-max" || regexp.MustCompile(`(?i)seedance`).MatchString(model) || regexp.MustCompile(`^wan3`).MatchString(model) || MinimaxH3(model) || regexp.MustCompile(`(?i)kling.*omni|omni[_-]flash|gemini-omni`).MatchString(model)
}

func ViduQ4Preview(id string) bool {
	switch VideoCapabilityModelID(id) {
	case "viduq4-preview", "vidu-q4-preview", "viduq4", "vidu-q4":
		return true
	default:
		return false
	}
}

func VideoModes(model string) []string {
	id := VideoCapabilityModelID(model)
	full := []string{"omni", "first_frame", "first_last_frame", "text"}
	framed := []string{"first_frame", "first_last_frame", "text"}
	switch {
	case regexp.MustCompile(`seedance[-_.]?v?1[.-][05]`).MatchString(id):
		return framed
	case regexp.MustCompile(`seedance`).MatchString(id):
		return []string{"omni", "first_frame", "first_last_frame", "text", "edit", "extend"}
	case id == "viduq3" || id == "viduq3-mix":
		return []string{"omni"}
	case id == "viduq3-pro":
		return framed
	case id == "viduq3-turbo":
		return full
	case ViduQ4Preview(id):
		return []string{"omni", "first_frame"}
	case id == FalOmni10Model:
		return []string{"omni", "first_frame", "text", "edit"}
	case id == "gemini-omni-1.1-flash":
		return append(full, "edit")
	case id == "minimax-h3-max" || id == SandVideoModel:
		return full
	case id == "veo3.1-components":
		return []string{"omni"}
	case id == "grok-1.5-video-15s":
		return []string{"text", "first_frame"}
	case IsOmniFlashModel(id) || IsFalOmniVideo(id):
		return []string{"omni", "first_frame", "first_last_frame", "text", "edit", "extend"}
	case id == "veo3.1-pro":
		return framed
	case regexp.MustCompile(`^veo-?3\.1`).MatchString(id):
		return []string{"omni", "first_frame", "first_last_frame", "text", "extend"}
	case regexp.MustCompile(`sora`).MatchString(id):
		return []string{"first_frame", "text"}
	case regexp.MustCompile(`grok`).MatchString(id):
		return []string{"omni", "first_frame", "first_last_frame", "text", "edit", "extend"}
	case id == "kling-4.0-flash":
		return []string{"omni", "first_frame", "text", "edit"}
	case id == "kling-4.0":
		return []string{"omni", "first_frame", "first_last_frame", "text", "edit"}
	case regexp.MustCompile(`kling`).MatchString(id) && strings.Contains(id, "omni"):
		return []string{"omni", "first_frame", "first_last_frame", "text", "edit", "extend"}
	case regexp.MustCompile(`kling`).MatchString(id):
		return framed
	case regexp.MustCompile(`wan`).MatchString(id):
		return full
	case regexp.MustCompile(`minimax|hailuo`).MatchString(id) || id == "h3":
		return full
	default:
		return []string{"first_frame", "text"}
	}
}

func RawStringList(raw json.RawMessage) []string {
	var items []string
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	return items
}

func RawStringValue(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

func RawBoolPresent(payload map[string]json.RawMessage, key string) (bool, bool) {
	raw, ok := payload[key]
	if !ok {
		return false, false
	}
	var value bool
	if json.Unmarshal(raw, &value) != nil {
		return false, false
	}
	return value, true
}
