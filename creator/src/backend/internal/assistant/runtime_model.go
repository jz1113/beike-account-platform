package assistant

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/relay"
)

type gatewayCreds struct {
	baseURL          string
	apiKey           string
	protocol         string
	endpointOverride string
	route            relaydomain.ResolvedRoute
}

// resolveTurnRoute 通过统一中转调度器解析助手本轮调用凭证（平台专属 Key 通道池或用户 BYOK 自有 Key），绝不回退服务器环境变量。
func resolveTurnRoute(cfg config.Config, r *http.Request, model, customBase, customKey, customProto, submissionID, effort string) (gatewayCreds, error) {
	req := relay.ExtractRouteRequestFromHTTP(r, "multimodal", model, customBase, customKey, customProto)
	if strings.TrimSpace(submissionID) != "" {
		req.SubmissionID = strings.TrimSpace(submissionID)
	}
	req.MaxPromptToks = 8192
	req.MaxOutputToks = int64(outputTokenLimit(effort))
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	resolved, err := relay.ResolveRoute(ctx, cfg, req)
	if err != nil {
		return gatewayCreds{}, err
	}
	return gatewayCreds{
		baseURL:          resolved.BaseURL,
		apiKey:           resolved.APIKey,
		protocol:         resolved.Protocol,
		endpointOverride: resolved.EndpointOverride,
		route:            resolved,
	}, nil
}

func normalizeBase(raw string) string {
	return gateway.NormalizeGatewayBaseURL(raw)
}

type modelRound struct {
	content    string
	reasoning  string
	toolCalls  []modelToolCall
	model      string
	prompt     int
	completion int
	usageOK    bool
	native     any
}

type modelToolCall struct {
	id, name, arguments string
	extra               any
}

func outputTokenLimit(effort string) int {
	if effort == "low" {
		return 8192
	}
	return 16384
}

func completionBody(model string, messages []map[string]any, tools []map[string]any, effort string, stream bool) ([]byte, error) {
	payload := map[string]any{"model": model, "messages": messages, "stream": stream}
	if len(tools) > 0 {
		payload["tools"] = tools
		payload["tool_choice"] = "auto"
	}
	tokens := outputTokenLimit(effort)
	if strings.HasPrefix(model, "gpt-") || model == "kimi-k3" {
		payload["max_completion_tokens"] = tokens
	} else {
		payload["max_tokens"] = tokens
	}
	lowerModel := strings.ToLower(strings.TrimSpace(model))
	if strings.HasPrefix(lowerModel, "glm-5") {
		if effort == "low" || effort == "none" || (lowerModel == "glm-5.3-flash" && (effort == "" || effort == "auto")) {
			payload["thinking"] = map[string]any{"type": "disabled"}
			if effort != "none" {
				payload["reasoning_effort"] = "low"
			}
		} else if effort == "medium" || effort == "high" || effort == "xhigh" || effort == "max" {
			payload["reasoning_effort"] = wireReasoningEffort(model, effort)
			payload["thinking"] = map[string]any{"type": "enabled"}
		}
	} else if effort != "" && effort != "auto" && effort != "none" && modelSupportsReasoning(model) {
		payload["reasoning_effort"] = wireReasoningEffort(model, effort)
		if model == "deepseek-v4-flash" || model == "deepseek-v4.1-flash" {
			payload["thinking"] = map[string]any{"type": "enabled"}
		}
	}
	id, official := gateway.SplitDeepSeekOfficialModel(model)
	if !official {
		return json.Marshal(payload)
	}
	payload["model"] = id
	if effort != "" && effort != "none" {
		delete(payload, "tool_choice")
		mapped := "high"
		if effort == "low" {
			mapped = "low"
		}
		if effort == "xhigh" || effort == "max" {
			mapped = "max"
		}
		payload["reasoning_effort"] = mapped
		payload["thinking"] = map[string]any{"type": "enabled"}
	} else {
		payload["thinking"] = map[string]any{"type": "disabled"}
	}
	for _, message := range messages {
		if message["role"] == "assistant" && message["content"] == nil && message["tool_calls"] != nil {
			message["content"] = ""
		}
	}
	return json.Marshal(payload)
}

func wireReasoningEffort(model, effort string) string {
	id := strings.ToLower(strings.TrimSpace(model))
	switch {
	case id == "kimi-k3" || id == "deepseek-v4-flash" || id == "deepseek-v4.1-flash":
		if effort == "low" {
			return "low"
		}
		if effort == "xhigh" || effort == "max" {
			return "max"
		}
		return "high"
	case id == "qwen3.8-max":
		if effort == "low" || effort == "medium" {
			return effort
		}
		return "xhigh"
	case gateway.IsGeminiWireModel(id):
		if effort == "low" || effort == "medium" {
			return effort
		}
		return "high"
	case (id == "gpt-5.4-mini" || strings.HasPrefix(id, "grok-4")) && effort == "max":
		return "xhigh"
	case strings.HasPrefix(id, "glm-5"):
		if effort == "low" || effort == "medium" {
			return effort
		}
		return "high"
	default:
		return effort
	}
}

func modelSupportsReasoning(model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	if strings.Contains(id, "4o") || strings.Contains(id, "gpt-4") || strings.Contains(id, "gpt-3") {
		return false
	}
	if strings.HasPrefix(id, "o1") || strings.HasPrefix(id, "o3") || strings.HasPrefix(id, "o4") {
		return true
	}
	if strings.Contains(id, "reason") || strings.Contains(id, "thinking") {
		return true
	}
	if strings.HasPrefix(id, "gpt-5") || strings.HasPrefix(id, "gpt-6") || strings.HasPrefix(id, "glm-5") || strings.Contains(id, "grok-4") || strings.Contains(id, "gemini-4") || strings.Contains(id, "gemini-3") || strings.Contains(id, "gemini-2.5") || strings.Contains(id, "qwen3.8") || strings.Contains(id, "kimi-k3") || strings.Contains(id, "deepseek") {
		return true
	}
	return false
}

func preserveReasoning(model string) bool {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "qwen3.8-max", "kimi-k3", "kimi-k3.1-pro", "deepseek-v4-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash-1017", "glm-5.3-flash", "glm-5.3":
		return true
	default:
		return gateway.IsDeepSeekOfficialModel(model)
	}
}

func assistantHTTP(ctx context.Context) *http.Client {
	client := *gateway.ModelHTTP(ctx)
	if client.Timeout == 0 {
		client.Timeout = 10 * time.Minute
	}
	return &client
}
