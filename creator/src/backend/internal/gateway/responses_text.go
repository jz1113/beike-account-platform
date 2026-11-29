package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
)

func CompleteResponsesText(ctx context.Context, base, key, model, content string) (string, map[string]any, int, string) {
	body := map[string]any{
		"model":             model,
		"input":             []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "input_text", "text": content}}}},
		"max_output_tokens": 4096,
		"store":             false,
	}
	encoded, _ := json.Marshal(body)
	requestCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, ResponsesEndpointURLWithOverride(base, TextEndpoint(ctx)), bytes.NewReader(encoded))
	if err != nil {
		return "", nil, 0, "文本生成失败，请重试"
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := ModelHTTP(ctx).Do(request)
	if err != nil {
		return "", nil, 0, "文本生成失败，请重试"
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", nil, response.StatusCode, "文本生成失败（HTTP " + strconv.Itoa(response.StatusCode) + "），请检查模型配置后重试"
	}
	text, usage, message := canvasTextFromResponses(raw)
	if message != "" {
		return "", nil, 0, message
	}
	return text, usage, 0, ""
}

func canvasTextFromResponses(raw []byte) (string, map[string]any, string) {
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil {
		return "", nil, "OpenAI 未返回可用正文"
	}
	if data["error"] != nil || data["status"] == "failed" {
		return "", nil, "OpenAI 返回错误响应"
	}
	if data["status"] == "incomplete" {
		return "", nil, "OpenAI 输出不完整，请增加输出 token 上限"
	}
	usage := gatewaydomain.NormalizeUsage(data)
	if text, ok := data["output_text"].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text), usage, ""
	}
	var builder strings.Builder
	output, _ := data["output"].([]any)
	for _, item := range output {
		entry, _ := item.(map[string]any)
		parts, _ := entry["content"].([]any)
		for _, part := range parts {
			mapped, _ := part.(map[string]any)
			if mapped["type"] == "output_text" {
				if text, ok := mapped["text"].(string); ok {
					builder.WriteString(text)
				}
			}
		}
	}
	text := strings.TrimSpace(builder.String())
	if text == "" {
		return "", nil, "OpenAI 未返回可用正文"
	}
	return text, usage, ""
}

// Every stage claims before its paid call. A lost settlement stays query-only.
