package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type textAPIFormatKey struct{}

// WithTextAPIFormat 绑定当前请求显式指定或渠道默认的上游文本接口形态（如 openai-responses）。
func WithTextAPIFormat(ctx context.Context, format string) context.Context {
	clean := strings.TrimSpace(strings.ToLower(format))
	if clean == "" {
		return ctx
	}
	return context.WithValue(ctx, textAPIFormatKey{}, clean)
}

// TextAPIFormat 读取上下文中绑定的文本接口形态。
func TextAPIFormat(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	format, _ := ctx.Value(textAPIFormatKey{}).(string)
	return strings.TrimSpace(format)
}

// ResponsesEndpointURL 将服务商或网关基址规范化为 OpenAI Responses API 端点。
func ResponsesEndpointURL(rawBase string) string {
	clean := strings.TrimRight(strings.TrimSpace(rawBase), "/")
	if clean == "" {
		return ""
	}
	if migrated := replaceTextEndpointSuffix(clean, "/chat/completions", "/responses"); migrated != "" {
		return migrated
	}
	if textEndpointSuffix(clean) == "/responses" {
		return clean
	}
	if IsDeepSeekOfficialBase(clean) {
		return DeepSeekOfficialBaseURL + "/responses"
	}
	return NormalizeGatewayBaseURL(clean) + "/v1/responses"
}

func ResponsesEndpointURLWithOverride(rawBase, override string) string {
	if target := ResolveEndpointOverride(rawBase, override); target != "" {
		if migrated := replaceTextEndpointSuffix(target, "/chat/completions", "/responses"); migrated != "" {
			return migrated
		}
		return target
	}
	return ResponsesEndpointURL(rawBase)
}

func replaceTextEndpointSuffix(target, suffix, replacement string) string {
	endpoint, err := url.Parse(target)
	if err != nil {
		return ""
	}
	path := strings.TrimRight(endpoint.Path, "/")
	if !strings.HasSuffix(strings.ToLower(path), suffix) {
		return ""
	}
	escaped := strings.TrimRight(endpoint.EscapedPath(), "/")
	endpoint.Path = path[:len(path)-len(suffix)] + replacement
	endpoint.RawPath = ""
	if strings.HasSuffix(strings.ToLower(escaped), suffix) {
		endpoint.RawPath = escaped[:len(escaped)-len(suffix)] + replacement
	}
	return endpoint.String()
}

func resolveResponsesMaxOutputTokens(payload map[string]any) int {
	for _, key := range []string{"max_output_tokens", "max_completion_tokens", "max_tokens"} {
		if value, ok := payload[key]; ok {
			switch typed := value.(type) {
			case float64:
				if typed > 0 {
					return int(typed)
				}
			case int:
				if typed > 0 {
					return typed
				}
			case int64:
				if typed > 0 {
					return int(typed)
				}
			}
		}
	}
	return 16000
}

func isValidResponsesEffort(effort string) bool {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "minimal", "low", "medium", "high", "xhigh", "max":
		return true
	default:
		return false
	}
}

func applyResponsesWireOptions(wire, payload map[string]any) {
	if effort := strings.ToLower(strings.TrimSpace(textString(payload["reasoning_effort"]))); isValidResponsesEffort(effort) {
		wire["reasoning"] = map[string]any{"effort": effort}
	} else if reasoning := textMap(payload["reasoning"]); reasoning != nil {
		wire["reasoning"] = reasoning
	}
	textCfg := map[string]any{}
	if existing := textMap(payload["text"]); existing != nil {
		for k, v := range existing {
			textCfg[k] = v
		}
	}
	if rf := textMap(payload["response_format"]); rf != nil {
		switch strings.ToLower(strings.TrimSpace(textString(rf["type"]))) {
		case "json_object":
			textCfg["format"] = map[string]any{"type": "json_object"}
		case "json_schema":
			if js := textMap(rf["json_schema"]); js != nil {
				format := map[string]any{"type": "json_schema"}
				for _, field := range []string{"name", "schema", "strict", "description"} {
					if v, ok := js[field]; ok && v != nil {
						format[field] = v
					}
				}
				textCfg["format"] = format
			}
		case "text":
			textCfg["format"] = map[string]any{"type": "text"}
		}
	}
	if len(textCfg) > 0 {
		wire["text"] = textCfg
	}
}

func responsesFailureError(data map[string]any, fallback, apiKey string) error {
	return errors.New(textSafeError(responsesFailureCause(data, fallback), apiKey))
}

func responsesFailureCause(data map[string]any, fallback string) error {
	if data != nil {
		if errObj := textMap(data["error"]); errObj != nil {
			if msg := strings.TrimSpace(textString(errObj["message"])); msg != "" {
				return errors.New(msg)
			}
			if code := strings.TrimSpace(textString(errObj["code"])); code != "" {
				return errors.New(code)
			}
		} else if msg := strings.TrimSpace(textString(data["error"])); msg != "" {
			return errors.New(msg)
		}
		if details := textMap(data["incomplete_details"]); details != nil {
			if reason := strings.TrimSpace(textString(details["reason"])); reason != "" {
				return fmt.Errorf("%s: %s", fallback, reason)
			}
		}
	}
	return errors.New(fallback)
}

func buildResponsesRequest(ctx context.Context, req TextRequest, stream bool) (*http.Request, string, error) {
	payload, err := textClone(req.Payload)
	if err != nil {
		return nil, "", err
	}
	if err := prepareOpenAITextImages(ctx, payload); err != nil {
		return nil, "", err
	}
	model := textString(payload["model"])
	messages, _ := payload["messages"].([]any)
	input := []any{}
	for _, raw := range messages {
		message := textMap(raw)
		role := textString(message["role"])
		if role == "tool" {
			input = append(input, map[string]any{"type": "function_call_output", "call_id": message["tool_call_id"], "output": message["content"]})
			continue
		}
		if native, ok, err := textNative(message, "responses", model); err != nil {
			return nil, model, err
		} else if ok {
			input = append(input, native...)
			continue
		}
		content, err := textContentParts(message)
		if err != nil {
			return nil, model, err
		}
		parts := []any{}
		textPartType := "input_text"
		if role == "assistant" {
			textPartType = "output_text"
		}
		for _, raw := range content {
			part := textMap(raw)
			switch part["type"] {
			case "text":
				parts = append(parts, map[string]any{"type": textPartType, "text": part["text"]})
			case "image_url":
				parts = append(parts, map[string]any{"type": "input_image", "image_url": textMap(part["image_url"])["url"]})
			default:
				return nil, model, errors.New("unsupported Responses message content part")
			}
		}
		if len(parts) > 0 {
			input = append(input, map[string]any{"role": role, "content": parts})
		}
		calls, err := textToolCalls(message)
		if err != nil {
			return nil, model, err
		}
		for _, raw := range calls {
			call := textMap(raw)
			fn := textMap(call["function"])
			input = append(input, map[string]any{"type": "function_call", "call_id": call["id"], "name": fn["name"], "arguments": fn["arguments"]})
		}
	}
	trimmedModel := StripResponsesModelPrefix(model)
	if IsDeepSeekOfficialBase(req.BaseURL) {
		trimmedModel, _ = SplitDeepSeekOfficialModel(trimmedModel)
	}
	wire := map[string]any{"model": trimmedModel, "input": input, "store": false, "max_output_tokens": resolveResponsesMaxOutputTokens(payload)}
	if stream {
		wire["stream"] = true
	}
	applyResponsesWireOptions(wire, payload)
	tools := []any{}
	for _, raw := range textArray(payload["tools"]) {
		fn := textMap(textMap(raw)["function"])
		if textString(fn["name"]) == "" {
			return nil, model, errors.New("invalid Responses function tool")
		}
		tools = append(tools, map[string]any{"type": "function", "name": fn["name"], "description": fn["description"], "parameters": fn["parameters"], "strict": false})
	}
	if enabled, _ := payload["canvasWebSearch"].(bool); enabled {
		tools = append(tools, map[string]any{"type": "web_search"})
	}
	if len(tools) > 0 {
		wire["tools"] = tools
		wire["include"] = []string{"reasoning.encrypted_content"}
		if tc, ok := payload["tool_choice"]; ok && tc != nil {
			wire["tool_choice"] = tc
		}
		if ptc, ok := payload["parallel_tool_calls"]; ok && ptc != nil {
			wire["parallel_tool_calls"] = ptc
		}
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return nil, model, err
	}
	if len(body) > textBodyLimit {
		return nil, model, errors.New("text upstream request exceeds size limit")
	}
	endpoint := req.EndpointOverride
	if endpoint == "" {
		endpoint = TextEndpoint(ctx)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, ResponsesEndpointURLWithOverride(req.BaseURL, endpoint), bytes.NewReader(body))
	if err != nil {
		return nil, model, err
	}
	request.Header.Set("Content-Type", "application/json")
	if stream {
		request.Header.Set("Accept", "text/event-stream")
	}
	request.Header.Set("Authorization", "Bearer "+req.APIKey)
	return request, model, nil
}

func extractResponsesReasoningText(item map[string]any) string {
	var parts []string
	for _, s := range textArray(item["summary"]) {
		summaryItem := textMap(s)
		if t := textString(summaryItem["text"]); t != "" {
			parts = append(parts, t)
		}
	}
	for _, c := range textArray(item["content"]) {
		contentItem := textMap(c)
		if t := textString(contentItem["text"]); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "")
}

func normalizeResponsesData(model string, data map[string]any, fallbackText, fallbackReasoning string) (map[string]any, error) {
	text := textString(data["output_text"])
	var collected strings.Builder
	var reasoning strings.Builder
	calls := []any{}
	native := []any{}
	for _, raw := range textArray(data["output"]) {
		item := textMap(raw)
		switch item["type"] {
		case "reasoning":
			if r := extractResponsesReasoningText(item); r != "" {
				reasoning.WriteString(r)
			}
			if textString(item["encrypted_content"]) != "" {
				native = append(native, item)
			}
		case "function_call":
			calls = append(calls, map[string]any{"type": "function", "id": item["call_id"],
				"function": map[string]any{"name": item["name"], "arguments": item["arguments"]}})
			native = append(native, item)
		case "message":
			native = append(native, item)
			for _, raw := range textArray(item["content"]) {
				part := textMap(raw)
				if part["type"] == "output_text" {
					collected.WriteString(textString(part["text"]))
				}
			}
		}
	}
	if text == "" {
		text = collected.String()
	}
	if text == "" {
		text = fallbackText
	}
	reasoningText := reasoning.String()
	if reasoningText == "" {
		reasoningText = fallbackReasoning
	}
	if strings.TrimSpace(text) == "" && len(calls) == 0 {
		return nil, errors.New("responses text output empty")
	}
	message := map[string]any{"role": "assistant", "content": strings.TrimSpace(text)}
	if strings.TrimSpace(reasoningText) != "" {
		message["reasoning_content"] = reasoningText
	}
	finish := "stop"
	if len(calls) > 0 {
		finish = "tool_calls"
		message["tool_calls"] = calls
		if _, err := textToolCalls(message); err != nil {
			return nil, err
		}
	}
	if len(native) > 0 {
		message["native_content"] = map[string]any{"protocol": "responses", "model": model, "content": native}
	}
	data["choices"] = []any{map[string]any{"finish_reason": finish, "message": message}}
	if usage := textMap(data["usage"]); usage != nil {
		if usage["prompt_tokens"] == nil && usage["input_tokens"] != nil {
			usage["prompt_tokens"] = usage["input_tokens"]
		}
		if usage["completion_tokens"] == nil && usage["output_tokens"] != nil {
			usage["completion_tokens"] = usage["output_tokens"]
		}
	}
	return data, nil
}
