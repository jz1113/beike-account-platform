package gateway

import (
	"encoding/json"
	"errors"
	"strings"
)

func textMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
func textArray(v any) []any        { a, _ := v.([]any); return a }
func textString(v any) string      { s, _ := v.(string); return s }
func textNumber(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return 0
}
func textClone(v map[string]any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	err = json.Unmarshal(b, &out)
	if err == nil && out == nil {
		err = errors.New("text payload is required")
	}
	return out, err
}

// Matching native metadata is authoritative: signed reasoning and tool blocks
// must travel together, byte-for-byte at the JSON value level.
func textNative(msg map[string]any, protocol, model string) ([]any, bool, error) {
	native := textMap(msg["native_content"])
	if native == nil || textString(native["protocol"]) != protocol || textString(native["model"]) != model {
		return nil, false, nil
	}
	blocks, ok := native["content"].([]any)
	if !ok || len(blocks) == 0 {
		return nil, false, errors.New("invalid native text content")
	}
	for _, raw := range blocks {
		if textMap(raw) == nil {
			return nil, false, errors.New("invalid native text content block")
		}
	}
	return blocks, true, nil
}

func textContentParts(msg map[string]any) ([]any, error) {
	if s, ok := msg["content"].(string); ok {
		return []any{map[string]any{"type": "text", "text": s}}, nil
	}
	if msg["content"] == nil {
		return nil, nil
	}
	parts, ok := msg["content"].([]any)
	if !ok {
		return nil, errors.New("unsupported text message content")
	}
	return parts, nil
}

func textArguments(value any) (map[string]any, error) {
	if m := textMap(value); m != nil {
		return m, nil
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(textString(value)), &args); err != nil || args == nil {
		return nil, errors.New("tool arguments must be a complete JSON object")
	}
	return args, nil
}

func textToolCalls(msg map[string]any) ([]any, error) {
	calls := textArray(msg["tool_calls"])
	for _, raw := range calls {
		call := textMap(raw)
		fn := textMap(call["function"])
		if textString(call["id"]) == "" || textString(fn["name"]) == "" {
			return nil, errors.New("incomplete text tool call")
		}
		if _, err := textArguments(fn["arguments"]); err != nil {
			return nil, err
		}
	}
	return calls, nil
}

func textResult(protocol, model string, content []any, text, reasoning, finish string, calls []any, usage map[string]any) map[string]any {
	message := map[string]any{"role": "assistant", "content": text, "native_content": map[string]any{"protocol": protocol, "model": model, "content": content}}
	if reasoning != "" {
		message["reasoning_content"] = reasoning
	}
	if len(calls) > 0 {
		message["tool_calls"] = calls
	}
	result := map[string]any{"object": "chat.completion", "model": model, "choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": finish}}}
	if len(usage) > 0 {
		result["usage"] = usage
	}
	return result
}

func validateOpenAIText(data map[string]any) error {
	choices := textArray(data["choices"])
	if len(choices) == 0 {
		return errors.New("text upstream returned no choices")
	}
	choice := textMap(choices[0])
	msg := textMap(choice["message"])
	if msg == nil {
		return errors.New("text upstream returned no assistant message")
	}
	calls, err := textToolCalls(msg)
	if err != nil {
		return err
	}
	finish := textString(choice["finish_reason"])
	if len(calls) > 0 && finish != "tool_calls" && finish != "function_call" && finish != "stop" {
		return errors.New("text upstream returned unfinished tool calls")
	}
	return nil
}

func textToolDefinitions(p map[string]any) ([]any, error) {
	tools := textArray(p["tools"])
	for _, raw := range tools {
		tool := textMap(raw)
		if textString(tool["type"]) != "function" || textString(textMap(tool["function"])["name"]) == "" {
			return nil, errors.New("native text protocols only support function tools")
		}
	}
	return tools, nil
}

// ErrInvalidTextJSON identifies a completed answer with invalid JSON syntax.
// Callers may inspect the response; it does not represent a transport failure.
var ErrInvalidTextJSON = errors.New("native text response did not contain valid JSON")

// TextJSONError retains a completed response for callers that can repair its syntax.
// The ordinary result stays nil on failure, so other callers cannot consume it as success.
type TextJSONError struct{ Response map[string]any }

func (e *TextJSONError) Error() string { return ErrInvalidTextJSON.Error() }
func (e *TextJSONError) Unwrap() error { return ErrInvalidTextJSON }

// Claude's json_object compatibility mode uses a system instruction, because
// Messages only offers schema-constrained JSON. Validate the final object rather
// than silently accepting prose. Tool turns/refusals/length stops are not JSON
// answers and retain their own explicit finish reason.
func validateNativeTextJSON(protocol string, payload, result map[string]any) error {
	if protocol == "openai" {
		return nil
	}
	format := textString(textMap(payload["response_format"])["type"])
	if format != "json_object" && format != "json_schema" {
		return nil
	}
	choices := textArray(result["choices"])
	if len(choices) == 0 {
		return errors.New("missing native JSON response choice")
	}
	choice := textMap(choices[0])
	msg := textMap(choice["message"])
	if textString(choice["finish_reason"]) != "stop" || len(textArray(msg["tool_calls"])) > 0 {
		return nil
	}
	extracted, value, ok := nativeJSONValue(textString(msg["content"]), format)
	if !ok {
		return ErrInvalidTextJSON
	}
	if format == "json_object" && textMap(value) == nil {
		return ErrInvalidTextJSON
	}
	msg["content"] = extracted
	return nil
}

func nativeJSONValue(content, format string) (string, any, bool) {
	content = strings.TrimSpace(content)
	if text, value, ok := unmarshalNativeJSON(content); ok {
		return text, value, true
	}
	stripped := stripJSONFence(content)
	if stripped != content {
		if text, value, ok := unmarshalNativeJSON(stripped); ok {
			return text, value, true
		}
	}
	if format != "json_object" {
		return "", nil, false
	}
	start := strings.Index(stripped, "{")
	end := strings.LastIndex(stripped, "}")
	if start < 0 || end <= start {
		return "", nil, false
	}
	if text, value, ok := unmarshalNativeJSON(stripped[start : end+1]); ok && textMap(value) != nil {
		return text, value, true
	}
	return "", nil, false
}

func unmarshalNativeJSON(content string) (string, any, bool) {
	var value any
	if json.Unmarshal([]byte(content), &value) != nil {
		return "", nil, false
	}
	return content, value, true
}

func stripJSONFence(content string) string {
	text := strings.TrimSpace(content)
	if !strings.HasPrefix(text, "```") {
		return text
	}
	text = strings.TrimPrefix(text, "```")
	if newline := strings.IndexByte(text, '\n'); newline >= 0 {
		text = text[newline+1:]
	} else {
		text = strings.TrimPrefix(text, "json")
	}
	text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "```"))
	return text
}
