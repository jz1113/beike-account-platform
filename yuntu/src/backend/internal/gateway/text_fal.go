package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const FalVisionEndpoint = "openrouter/router/vision"

var falVisionModels = map[string]string{
	"fal-vision-gpt-6.2-astra":     "openai/gpt-6.2-astra",
	"fal-vision-gpt-6.2-sol":       "openai/gpt-6.2-sol",
	"fal-vision-gemini-4-neon":     "google/gemini-4-neon",
	"fal-vision-gemini-4-hydrogen": "google/gemini-4-hydrogen",
}

func FalVisionModelIDs() []string {
	ids := make([]string, 0, len(falVisionModels))
	for id := range falVisionModels {
		ids = append(ids, id)
	}
	return ids
}

func IsFalVisionModel(model string) bool {
	return falVisionModels[model] != ""
}

func requestFalVision(ctx context.Context, req TextRequest, payload map[string]any, onDelta func(string, string)) (int, map[string]any, error) {
	_, auth := FalQueueBase(req.BaseURL, false)
	if auth != "Key" {
		return 0, nil, textPreparationError{errors.New("Fal Vision requires a direct Fal channel")}
	}
	if err := prepareOpenAITextImages(ctx, payload); err != nil {
		return 0, nil, textPreparationError{err}
	}
	wire, err := falVisionInput(payload)
	if err != nil {
		return 0, nil, textPreparationError{err}
	}
	body, err := json.Marshal(wire)
	if err != nil || len(body) > textBodyLimit {
		return 0, nil, textPreparationError{errors.New("invalid or oversized Fal Vision request")}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://fal.run/"+FalVisionEndpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, textPreparationError{err}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Key "+req.APIKey)
	response, err := AuthenticatedModelClient(req.Client).Do(request)
	if err != nil {
		return 0, nil, &textRequestError{message: "Fal Vision request failed: " + textSafeError(err, req.APIKey), cause: err}
	}
	defer response.Body.Close()
	status := response.StatusCode
	data, err := readTextJSON(response.Body)
	if err != nil {
		return status, nil, err
	}
	if status < 200 || status >= 300 {
		if req.APIKey != "" {
			redactTextErrorValue(data, req.APIKey)
		}
		return status, data, fmt.Errorf("Fal Vision HTTP %d: %s", status, upstreamMessage(data, status))
	}
	output := textString(data["output"])
	result := map[string]any{"model": payload["model"], "usage": data["usage"]}
	if data["error"] != nil || strings.TrimSpace(output) == "" {
		return status, result, errors.New("Fal Vision returned no complete answer")
	}
	message := map[string]any{"role": "assistant", "content": output}
	result["choices"] = []any{map[string]any{
		"index": 0, "finish_reason": "stop",
		"message": message,
	}}
	if err := validateNativeTextJSON("fal", payload, result); err != nil {
		return status, map[string]any{"model": payload["model"], "usage": data["usage"]}, &TextJSONError{Response: result}
	}
	if onDelta != nil {
		onDelta("content", textString(message["content"]))
	}
	return status, result, nil
}

func falVisionInput(payload map[string]any) (map[string]any, error) {
	if len(textArray(payload["tools"])) > 0 {
		return nil, errors.New("Fal Vision only supports text and image analysis without tool calls")
	}
	var system, turns, images []string
	for _, raw := range textArray(payload["messages"]) {
		message := textMap(raw)
		role := textString(message["role"])
		if role != "system" && role != "developer" && role != "assistant" && role != "user" {
			return nil, errors.New("unsupported Fal Vision message role")
		}
		if len(textArray(message["tool_calls"])) > 0 {
			return nil, errors.New("Fal Vision does not accept tool calls")
		}
		parts := []string{textString(message["content"])}
		for _, rawPart := range textArray(message["content"]) {
			part := textMap(rawPart)
			switch textString(part["type"]) {
			case "text":
				parts = append(parts, textString(part["text"]))
			case "image_url":
				source := textString(textMap(part["image_url"])["url"])
				if source == "" || role != "user" {
					return nil, errors.New("Fal Vision requires a valid user image")
				}
				images = append(images, source)
				parts = append(parts, fmt.Sprintf("[Image %d]", len(images)))
			default:
				return nil, errors.New("Fal Vision accepts only text and images")
			}
		}
		content := strings.TrimSpace(strings.Join(parts, "\n"))
		if content == "" {
			continue
		}
		if role == "system" || role == "developer" {
			system = append(system, content)
		} else {
			turns = append(turns, role+": "+content)
		}
	}
	if len(turns) == 0 {
		return nil, errors.New("Fal Vision requires a prompt")
	}
	format := textMap(payload["response_format"])
	if kind := textString(format["type"]); kind == "json_object" || kind == "json_schema" {
		system = append(system, "Return only valid JSON with no Markdown fences.")
		if schema := textMap(format["json_schema"])["schema"]; schema != nil {
			if encoded, err := json.Marshal(schema); err == nil {
				system = append(system, "Follow this JSON schema: "+string(encoded))
			}
		}
	}
	wire := map[string]any{"model": falVisionModels[textString(payload["model"])], "prompt": strings.Join(turns, "\n\n")}
	if len(system) > 0 {
		wire["system_prompt"] = strings.Join(system, "\n\n")
	}
	if len(images) > 0 {
		wire["image_urls"] = images
	}
	for _, field := range []string{"temperature", "max_tokens"} {
		if payload[field] != nil {
			wire[field] = payload[field]
		}
	}
	if value := payload["max_completion_tokens"]; value != nil {
		wire["max_tokens"] = value
	}
	return wire, nil
}
