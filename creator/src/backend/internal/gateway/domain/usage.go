package domain

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// NormalizeUsage reads an upstream usage object from the top level or data.usage.
// Token counts use prompt/input and completion/output names. A response with no tokens returns nil.
func NormalizeUsage(data map[string]any) map[string]any {
	usage := usageObject(data)
	if usage == nil {
		return nil
	}
	prompt := usageNumber(usage, "prompt_tokens", "promptTokens", "input_tokens", "inputTokens", "promptTokenCount")
	if usageNumber(usage, "prompt_tokens", "promptTokens") == 0 {
		prompt += usageNumber(usage, "cache_creation_input_tokens") + usageNumber(usage, "cache_read_input_tokens")
	}
	completion := usageNumber(usage, "completion_tokens", "completionTokens", "output_tokens", "outputTokens", "candidatesTokenCount")
	if thoughts := usageNumber(usage, "thoughtsTokenCount"); thoughts > 0 && usageNumber(usage, "completion_tokens", "completionTokens") == 0 {
		completion += thoughts
	}
	total := usageNumber(usage, "total_tokens", "totalTokens", "totalTokenCount")
	if total == 0 {
		total = prompt + completion
	}
	if prompt == 0 && completion == 0 && total == 0 {
		return nil
	}
	return map[string]any{"promptTokens": prompt, "completionTokens": completion, "totalTokens": total}
}

// ExtractUsageTokens 从上游响应体、usage 信封或扁平 usage 对象中提取整型输入、输出和总 Token 数。
func ExtractUsageTokens(data map[string]any) (promptTokens, completionTokens, totalTokens int64) {
	norm := NormalizeUsage(data)
	if norm == nil {
		return 0, 0, 0
	}
	promptTokens = int64(math.Round(usageNumber(norm, "promptTokens")))
	completionTokens = int64(math.Round(usageNumber(norm, "completionTokens")))
	totalTokens = int64(math.Round(usageNumber(norm, "totalTokens")))
	if totalTokens == 0 {
		totalTokens = promptTokens + completionTokens
	}
	return promptTokens, completionTokens, totalTokens
}

func usageObject(data map[string]any) map[string]any {
	return usageObjectDepth(data, 0)
}

func usageObjectDepth(data map[string]any, depth int) map[string]any {
	if data == nil || depth > 2 {
		return nil
	}
	for _, key := range []string{"usage", "usageMetadata"} {
		if usage, ok := data[key].(map[string]any); ok {
			return usage
		}
	}
	if depth < 2 {
		for _, parent := range []string{"data", "response", "task", "output"} {
			if nested, ok := data[parent].(map[string]any); ok {
				if found := usageObjectDepth(nested, depth+1); found != nil {
					return found
				}
			}
		}
	}
	if usageNumber(data,
		"prompt_tokens", "promptTokens", "input_tokens", "inputTokens", "promptTokenCount",
		"cache_creation_input_tokens", "cache_read_input_tokens",
		"completion_tokens", "completionTokens", "output_tokens", "outputTokens", "candidatesTokenCount", "thoughtsTokenCount",
		"total_tokens", "totalTokens", "totalTokenCount",
	) > 0 {
		return data
	}
	return nil
}

func usageNumber(data map[string]any, keys ...string) float64 {
	if data == nil {
		return 0
	}
	for _, key := range keys {
		switch value := data[key].(type) {
		case float64:
			if value > 0 {
				return value
			}
		case int:
			if value > 0 {
				return float64(value)
			}
		case int64:
			if value > 0 {
				return float64(value)
			}
		case json.Number:
			parsed, err := value.Float64()
			if err == nil && parsed > 0 {
				return parsed
			}
		case string:
			parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err == nil && parsed > 0 {
				return parsed
			}
		}
	}
	return 0
}

func DecodeUsage(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var usage map[string]any
	if json.Unmarshal([]byte(raw), &usage) != nil {
		return nil
	}
	return NormalizeUsage(map[string]any{"usage": usage})
}
