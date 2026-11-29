package gateway

import (
	"regexp"
	"strconv"
	"strings"
)

type MediaPollResult struct {
	Status, Result, Reason, Progress string
}

func ParseImagePoll(data map[string]any) (MediaPollResult, bool) {
	result := FirstImageURL(data)
	rawStatus := strings.ToUpper(NestedStatus(data))
	switch {
	case IsOngoing(rawStatus):
		return MediaPollResult{Status: "IN_PROGRESS", Progress: ProgressText(data)}, true
	case result != "" && (rawStatus == "" || IsSuccess(rawStatus)):
		return MediaPollResult{Status: "SUCCESS", Result: result, Progress: "100%"}, true
	case IsFailure(rawStatus):
		reason := NestedText(data, "fail_reason", "failReason", "message")
		if reason == "" {
			reason = "上游明确返回任务失败"
		}
		return MediaPollResult{Status: "FAILURE", Reason: reason, Progress: "0%"}, true
	case rawStatus != "":
		return MediaPollResult{Status: "IN_PROGRESS", Progress: ProgressText(data)}, true
	default:
		return MediaPollResult{}, result != ""
	}
}

func FirstImageURL(value any) string {
	switch typed := value.(type) {
	case string:
		if regexp.MustCompile(`(?i)^(https?:\/\/|\/\/|\/storage\/|data:image\/)`).MatchString(strings.TrimSpace(typed)) {
			return strings.TrimSpace(typed)
		}
	case []any:
		for _, item := range typed {
			if found := FirstImageURL(item); found != "" {
				return found
			}
		}
	case map[string]any:
		for _, key := range []string{"resultUrl", "url", "image_url"} {
			if found := FirstImageURL(typed[key]); found != "" {
				return found
			}
		}
		if b64, ok := typed["b64_json"].(string); ok && b64 != "" {
			return DataImageURL(b64)
		}
		if found := geminiImageDirect(typed); found != "" {
			return found
		}
		for _, key := range []string{"data", "result", "output", "outputs", "images"} {
			if found := FirstImageURL(typed[key]); found != "" {
				return found
			}
		}
	}
	return ""
}

func NestedStatus(data map[string]any) string {
	if nested, ok := data["data"].(map[string]any); ok {
		if text, ok := nested["status"].(string); ok && text != "" {
			return text
		}
	}
	if text, ok := data["status"].(string); ok {
		return text
	}
	return ""
}

func NestedText(data map[string]any, keys ...string) string {
	nodes := []map[string]any{data}
	if nested, ok := data["data"].(map[string]any); ok {
		nodes = append(nodes, nested)
	}
	for _, node := range nodes {
		for _, key := range keys {
			if text, ok := node[key].(string); ok && text != "" {
				return text
			}
		}
	}
	return ""
}

func ProgressText(data map[string]any) string {
	raw, ok := data["progress"]
	if !ok {
		if nested, exists := data["data"].(map[string]any); exists {
			raw = nested["progress"]
		}
	}
	switch value := raw.(type) {
	case float64:
		return strconv.Itoa(int(value)) + "%"
	case string:
		value = strings.TrimSpace(value)
		if value == "" {
			return ""
		}
		if strings.HasSuffix(value, "%") {
			return value
		}
		return value + "%"
	default:
		return ""
	}
}

func IsOngoing(status string) bool {
	switch status {
	case "NOT_START", "SUBMITTED", "IN_PROGRESS", "PENDING", "PROCESSING", "QUEUED", "RUNNING", "WAITING":
		return true
	default:
		return false
	}
}

func IsSuccess(status string) bool {
	switch status {
	case "SUCCESS", "SUCCEEDED", "COMPLETED", "FINISHED", "DONE":
		return true
	default:
		return false
	}
}

func IsFailure(status string) bool {
	switch status {
	case "FAILURE", "FAILED", "ERROR", "CANCELLED", "CANCELED", "EXPIRED":
		return true
	default:
		return false
	}
}

// HTTP adapters only serialize application polling results.
