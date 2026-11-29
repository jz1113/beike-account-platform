package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// TextRequest uses OpenAI messages as its canonical input. Native metadata is
// server-only conversation state and must be removed before sending to a UI.
type TextRequest struct {
	BaseURL, APIKey, Protocol string
	EndpointOverride          string
	Payload                   map[string]any
	Client                    *http.Client
	Timeout                   time.Duration
}

func CompleteText(ctx context.Context, req TextRequest) (int, map[string]any, error) {
	return requestText(ctx, req, false, nil)
}

func StreamText(ctx context.Context, req TextRequest, onDelta func(kind, text string)) (int, map[string]any, error) {
	return requestText(ctx, req, true, onDelta)
}

const textBodyLimit = 32 << 20

func requestText(ctx context.Context, req TextRequest, stream bool, onDelta func(string, string)) (int, map[string]any, error) {
	ctx, cancel := textRequestContext(ctx, req.Timeout)
	defer cancel()
	payload, err := textClone(req.Payload)
	if err != nil {
		return 0, nil, textPreparationError{err}
	}
	model := textString(payload["model"])
	if IsFalVisionModel(model) {
		return requestFalVision(ctx, req, payload, onDelta)
	}
	if req.EndpointOverride == "" {
		req.EndpointOverride = TextEndpoint(ctx)
	}
	protocol := TextTransportProtocol(ctx, model, req.Protocol, req.BaseURL, req.EndpointOverride)
	if protocol == "openai-responses" && hasRawTextVideo(payload) {
		protocol = "openai"
		payload["model"] = StripResponsesModelPrefix(model)
		if target := replaceTextEndpointSuffix(ResolveEndpointOverride(req.BaseURL, req.EndpointOverride), "/responses", "/chat/completions"); target != "" {
			req.EndpointOverride = target
		}
		if base := replaceTextEndpointSuffix(req.BaseURL, "/responses", "/chat/completions"); base != "" {
			req.BaseURL = base
		}
	}
	if protocol == "openai-responses" {
		if stream {
			return StreamResponses(ctx, req, onDelta)
		}
		return CompleteResponses(ctx, req)
	}
	if protocol != "openai" && protocol != "gemini" && protocol != "anthropic" {
		return 0, nil, textPreparationError{fmt.Errorf("unsupported text protocol %q", protocol)}
	}
	var endpoint string
	if override := ResolveEndpointOverride(req.BaseURL, req.EndpointOverride); override != "" {
		endpoint = override
	} else {
		endpoint, err = textEndpoint(req.BaseURL, model, protocol, stream)
	}
	if err != nil {
		return 0, nil, textPreparationError{err}
	}
	switch protocol {
	case "gemini":
		payload, err = geminiRequest(ctx, payload, model)
	case "anthropic":
		payload, err = anthropicRequest(ctx, payload, model, stream)
	default:
		err = prepareOpenAITextImages(ctx, payload)
		adaptComflyVideoParts(req.BaseURL, payload)
		delete(payload, "canvasWebSearch")
		payload = openAITextPayload(payload)
		payload["stream"] = stream
		if stream {
			options := textMap(payload["stream_options"])
			if options == nil {
				options = map[string]any{}
			}
			options["include_usage"] = true
			payload["stream_options"] = options
		}
	}
	if err != nil {
		return 0, nil, textPreparationError{err}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, textPreparationError{err}
	}
	if len(body) > textBodyLimit {
		return 0, nil, textPreparationError{errors.New("text upstream request exceeds size limit")}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, textPreparationError{err}
	}
	request.Header.Set("Content-Type", "application/json")
	if stream {
		request.Header.Set("Accept", "text/event-stream")
	}
	switch protocol {
	case "gemini":
		request.Header.Set("x-goog-api-key", req.APIKey)
	case "anthropic":
		request.Header.Set("x-api-key", req.APIKey)
		request.Header.Set("anthropic-version", "2023-06-01")
	default:
		request.Header.Set("Authorization", "Bearer "+req.APIKey)
	}
	client := AuthenticatedModelClient(req.Client)
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, &textRequestError{message: "text upstream request failed: " + textSafeError(err, req.APIKey), cause: err}
	}
	defer response.Body.Close()
	status := response.StatusCode
	if status < 200 || status >= 300 {
		data, readErr := readTextJSON(response.Body)
		if readErr != nil {
			return status, nil, fmt.Errorf("text upstream HTTP %d: invalid error response", status)
		}
		// Some callers persist the structured diagnostic alongside its message.
		if req.APIKey != "" {
			redactTextErrorValue(data, req.APIKey)
		}
		return status, data, fmt.Errorf("text upstream HTTP %d: %s", status, upstreamMessage(data, status))
	}
	if stream && strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream") {
		data, err := readTextStream(response.Body, protocol, model, onDelta)
		if err == nil {
			err = validateNativeTextJSON(protocol, req.Payload, data)
		}
		if err != nil {
			if errors.Is(err, ErrInvalidTextJSON) {
				return status, streamFailureReceipt("openai", model, data), &TextJSONError{Response: data}
			}
			if data == nil {
				data = streamFailureReceipt("openai", model, nil)
			}
			if id := response.Header.Get("x-request-id"); id != "" {
				data["requestId"] = id
			}
			return status, data, err
		}
		return status, data, nil
	}
	// A finished JSON completion is accepted when a stream request is not served as SSE.
	data, err := readTextJSON(response.Body)
	if err != nil {
		if stream {
			return status, nil, errors.New("text upstream did not return SSE")
		}
		return status, nil, err
	}
	if data["error"] != nil {
		return status, textFailureUsageReceipt(protocol, model, data), errors.New("text upstream returned an error")
	}
	observed := data
	switch protocol {
	case "gemini":
		data, err = geminiResponse(data, model)
	case "anthropic":
		data, err = anthropicResponse(data, model)
	default:
		err = validateOpenAIText(data)
	}
	if err == nil {
		err = validateNativeTextJSON(protocol, req.Payload, data)
	}
	if err != nil {
		if errors.Is(err, ErrInvalidTextJSON) {
			return status, textFailureUsageReceipt(protocol, model, observed), &TextJSONError{Response: data}
		}
		return status, textFailureUsageReceipt(protocol, model, observed), err
	}
	return status, data, nil
}

func readTextJSON(r io.Reader) (map[string]any, error) {
	b, err := io.ReadAll(io.LimitReader(r, textBodyLimit+1))
	if err != nil {
		return nil, err
	}
	if len(b) > textBodyLimit {
		return nil, errors.New("text upstream response exceeds size limit")
	}
	var out map[string]any
	if err = json.Unmarshal(b, &out); err != nil || out == nil {
		return nil, errors.New("invalid text upstream JSON")
	}
	return out, nil
}

func OpenAITextPayload(p map[string]any) map[string]any {
	for _, raw := range textArray(p["messages"]) {
		msg := textMap(raw)
		delete(msg, "native_content")
		delete(msg, "productWidget")
		for _, part := range textArray(msg["content"]) {
			delete(textMap(textMap(part)["image_url"]), "index")
		}
		// Reasoning signatures and native blocks are never OpenAI message fields.
	}
	if UsesMaxCompletionTokens(textString(p["model"])) {
		if maxTokens, ok := p["max_tokens"]; ok {
			if _, exists := p["max_completion_tokens"]; !exists {
				p["max_completion_tokens"] = maxTokens
			}
			delete(p, "max_tokens")
		}
	}
	return p
}

func openAITextPayload(p map[string]any) map[string]any {
	return OpenAITextPayload(p)
}
