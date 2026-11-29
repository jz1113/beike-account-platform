package assistant

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

var analyzePattern = regexp.MustCompile(`分析|挑|筛选|选出|选择|选取|帮我选|封面|主图|构图|配图|海报|设计|根据|按照|适合|需要|想要`)
var collectOnlyPattern = regexp.MustCompile(`(?:只|仅)(?:要|需)?(?:采集|收集|下载|解析)|不(?:要|用)(?:分析|挑选|筛选|调用.*模型)`)

// Follow-up analysis can reuse images already stored in the conversation.
func requestsImageFollowup(text string) bool {
	return !collectOnlyPattern.MatchString(text) && analyzePattern.MatchString(text)
}

func lastUserText(messages []map[string]any) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i]["role"] != "user" {
			continue
		}
		if text, ok := messages[i]["content"].(string); ok {
			return text
		}
	}
	return ""
}

type collectedImage struct {
	URL    string `json:"url"`
	Label  string `json:"label"`
	Source string `json:"sourceUrl,omitempty"`
}

func stringImages(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		out := []string{}
		for _, item := range typed {
			text, _ := item.(string)
			if text != "" {
				out = append(out, text)
			}
		}
		return out
	default:
		return nil
	}
}

func fallbackText(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func reusedImagesFromRaw(rawJSON json.RawMessage) []collectedImage {
	var messages []map[string]any
	if len(rawJSON) == 0 || json.Unmarshal(rawJSON, &messages) != nil {
		return nil
	}
	return reusedImages(messages)
}

func reusedImages(messages []map[string]any) []collectedImage {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i]["role"] != "assistant" {
			continue
		}
		widget, _ := messages[i]["productWidget"].(map[string]any)
		if widget == nil {
			continue
		}
		raw, _ := widget["imageSources"].([]any)
		images := []collectedImage{}
		for _, item := range raw {
			row, _ := item.(map[string]any)
			url, _ := row["url"].(string)
			if url == "" {
				continue
			}
			label, _ := row["label"].(string)
			source, _ := row["sourceUrl"].(string)
			images = append(images, collectedImage{URL: url, Label: label, Source: source})
		}
		if len(images) > 0 {
			return images
		}
		for _, image := range stringImages(widget["allImages"]) {
			images = append(images, collectedImage{URL: image, Label: "素材 " + strconv.Itoa(len(images)+1)})
		}
		if len(images) > 0 {
			return images
		}
	}
	return nil
}

func attachCollectedImages(storageRoot string, messages []map[string]any, workspace string, images []collectedImage, report string) {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i]["role"] != "user" {
			continue
		}
		text, ok := messages[i]["content"].(string)
		if !ok {
			return
		}
		if report != "" {
			text += "\n\n" + report
		}
		parts := []any{map[string]any{"type": "text", "text": text}}
		for index, image := range images {
			if url, ok := resolveInlineImage(storageRoot, image.URL, workspace); ok {
				label := fallbackText(image.Label, "素材 "+strconv.Itoa(index+1))
				parts = append(parts, map[string]any{"type": "text", "text": label},
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
			}
		}
		if len(parts) > 1 {
			messages[i]["content"] = parts
		}
		return
	}
}
