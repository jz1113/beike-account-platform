package sales

import (
	"encoding/json"
	"strings"
)

type studioPersona struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Tags              string   `json:"tags"`
	Dimensions        string   `json:"dimensions,omitempty"`
	IdentityURL       string   `json:"identityUrl,omitempty"`
	AvatarURL         string   `json:"avatarUrl"`
	FullBodyURL       string   `json:"fullBodyUrl"`
	FaceURL           string   `json:"faceUrl"`
	SourceImages      []string `json:"sourceImages"`
	HasReferenceImage bool     `json:"hasReferenceImage"`
	Source            string   `json:"source"`
	DefaultVoiceID    string   `json:"defaultVoiceId,omitempty"`
}

type studioScene struct {
	Dimensions         string   `json:"dimensions,omitempty"`
	ID                 string   `json:"id"`
	Title              string   `json:"title"`
	Description        string   `json:"description"`
	Lighting           string   `json:"lighting"`
	Category           string   `json:"category"`
	SpatialType        string   `json:"spatialType"`
	Tags               string   `json:"tags"`
	SuitableCategories []string `json:"suitableCategories"`
	CoverURL           string   `json:"coverUrl"`
	SourceImages       []string `json:"sourceImages"`
	Source             string   `json:"source"`
}

type studioVoice struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	VoiceID        string   `json:"voiceId"`
	TtsVoice       string   `json:"ttsVoice"`
	Gender         string   `json:"gender"`
	VoiceGroup     string   `json:"voiceGroup,omitempty"`
	Tags           []string `json:"tags"`
	SampleAudioURL string   `json:"sampleAudioUrl"`
	PromptText     string   `json:"promptText"`
	Source         string   `json:"source"`
}

func parseSourceImageList(raw, primary string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(u string) {
		trimmed := strings.TrimSpace(u)
		if trimmed != "" && !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
	}
	var parsed []string
	if strings.TrimSpace(raw) != "" && json.Unmarshal([]byte(raw), &parsed) == nil {
		for _, item := range parsed {
			add(item)
		}
	}
	add(primary)
	return out
}

func resolveTtsVoice(voiceID, gender string, tags []string) string {
	joined := strings.Join(tags, ",")
	switch voiceID {
	case "preset_voice_01", "v1":
		return "male-qn-jingying"
	case "preset_voice_02":
		return "male-qn-badao"
	case "preset_voice_03":
		return "female-yujie"
	case "preset_voice_04":
		return "female-shaonv"
	case "preset_voice_05":
		return "female-tianmei"
	}
	if trimmed := strings.TrimSpace(voiceID); trimmed != "" {
		return trimmed
	}
	if gender == "male" {
		return "male-qn-jingying"
	}
	if strings.Contains(joined, "热情") || strings.Contains(joined, "种草") {
		return "female-shaonv"
	}
	return "zh-female-commercial"
}

// A sample is a voice reference, not a registered TTS voice or a clone result.
func resolveStudioTtsVoice(voiceID, sampleAudioURL, gender string, tags []string) string {
	if strings.TrimSpace(voiceID) == "" && strings.TrimSpace(sampleAudioURL) != "" {
		return ""
	}
	return resolveTtsVoice(voiceID, gender, tags)
}

type studioAction struct {
	ID                 string   `json:"id"`
	Title              string   `json:"title"`
	Action             string   `json:"action"`
	ShotType           string   `json:"shotType"`
	Camera             string   `json:"camera"`
	Tags               string   `json:"tags"`
	CoverURL           string   `json:"coverUrl"`
	MediaType          string   `json:"mediaType"`
	MediaURL           string   `json:"mediaUrl"`
	SourceURL          string   `json:"sourceUrl"`
	SourceImages       []string `json:"sourceImages"`
	Dimensions         string   `json:"dimensions"`
	ProductCategoryIDs []string `json:"productCategoryIds"`
	CategoryID         string   `json:"categoryId"`
}

func parseActionSourceImages(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "[]" {
		return []string{}
	}
	var list []string
	if err := json.Unmarshal([]byte(trimmed), &list); err == nil {
		out := make([]string, 0, len(list))
		for _, item := range list {
			clean := strings.TrimSpace(item)
			if clean != "" {
				out = append(out, clean)
			}
		}
		return out
	}
	return []string{}
}

func studioPersonaIdentityURL(dimensions string, images []string, avatar string) string {
	var metadata map[string]json.RawMessage
	if json.Unmarshal([]byte(dimensions), &metadata) != nil {
		return strings.TrimSpace(avatar)
	}
	rawViews, marked := metadata["personaViews"]
	if !marked {
		return strings.TrimSpace(avatar)
	}
	var views map[string]string
	if json.Unmarshal(rawViews, &views) != nil {
		return ""
	}
	main := strings.TrimSpace(views["main"])
	for _, image := range images {
		if main != "" && main == image {
			return main
		}
	}
	return ""
}

// Explicit view labels take precedence over the legacy source-image ordering.
// Only use anchors that still belong to this asset's saved reference images.
func studioPersonaAnchors(dimensions string, images []string, face, body string) (string, string, string) {
	var metadata struct {
		Views map[string]string `json:"personaViews"`
		Voice string            `json:"defaultVoiceId"`
	}
	if json.Unmarshal([]byte(dimensions), &metadata) != nil {
		return face, body, ""
	}
	valid := func(url string) bool {
		if url == "" {
			return false
		}
		for _, image := range images {
			if url == image {
				return true
			}
		}
		return false
	}
	if valid(metadata.Views["face"]) {
		face = metadata.Views["face"]
	} else if valid(metadata.Views["main"]) {
		face = metadata.Views["main"]
	}
	if valid(metadata.Views["front"]) {
		body = metadata.Views["front"]
	} else if valid(metadata.Views["main"]) {
		body = metadata.Views["main"]
	}
	return face, body, strings.TrimSpace(metadata.Voice)
}
