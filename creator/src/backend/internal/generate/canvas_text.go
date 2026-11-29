package generate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/submission"
	"beike.local/cloud/src/backend/internal/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"beike.local/cloud/src/backend/internal/system"
)

func CanvasText(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			recoverCanvasText(cfg, w, r)
			return
		}
		if r.Method == http.MethodPost && r.URL.Query().Get("closeMissing") == "1" {
			key := strings.TrimSpace(r.URL.Query().Get("operationKey"))
			if key == "" || len(key) > 256 {
				httpx.WriteJSON(w, 400, map[string]any{"submissionUnknown": true, "error": "缺少有效的原操作标识"})
				return
			}
			if err := submission.CloseMissing(r.Context(), cfg.SQLiteFile(), workspaceOf(r), "canvas-text", key); err != nil {
				httpx.WriteJSON(w, 503, map[string]any{"submissionUnknown": true, "error": "无法确认原请求状态"})
				return
			}
			recoverCanvasText(cfg, w, r)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, canvasTextMaxBytes))
		var payload map[string]any
		if err != nil || json.Unmarshal(raw, &payload) != nil || payload == nil {
			httpx.WriteJSON(w, http.StatusBadRequest, invalidCanvasTextInput())
			return
		}
		input := canvasTextOperationInput(r, payload)
		path := cfg.SQLiteFile()
		options := submission.GuardOptions{Timeout: 8 * time.Minute}
		status, result := submission.Execute(r.Context(), path, "canvas-text", input, options,
			func(ctx context.Context, key string) (int, map[string]any) {
				input.Key = key
				return submission.Execute(ctx, path, "canvas-text-result", input, options,
					func(ctx context.Context, key string) (int, map[string]any) {
						request := r.Clone(ctx)
						request.Header.Set("x-idempotency-key", key)
						return canvasTextResult(cfg, request, payload)
					})
			})
		httpx.WriteJSON(w, status, result)
	})
}

const canvasTextMaxBytes = 32 << 20

func invalidCanvasTextInput() map[string]any {
	return map[string]any{"success": false, "submissionRejected": true, "error": "请求数据格式异常"}
}

func canvasTextOperationInput(r *http.Request, payload map[string]any) submission.OperationInput {
	return submission.OperationInput{
		Workspace: workspaceOf(r),
		Key:       r.Header.Get("x-idempotency-key"),
		BaseURL:   r.Header.Get("x-custom-base-url"),
		Payload:   payload,
	}
}

func canvasTextResult(cfg config.Config, r *http.Request, payload map[string]any) (int, map[string]any) {
	r, err := WithTextProtocol(r, payload)
	if err != nil {
		return http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()}
	}
	model, _ := payload["model"].(string)
	prompt, _ := payload["prompt"].(string)
	messages, chat := payload["messages"].([]any)
	if strings.TrimSpace(model) == "" || utf8.RuneCountInString(strings.TrimSpace(model)) > 200 || (chat && (len(messages) == 0 || len(messages) > 512)) || (!chat && (strings.TrimSpace(prompt) == "" || utf8.RuneCountInString(strings.TrimSpace(prompt)) > 20000)) {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "请选择模型并填写生成要求（最多 20000 字）"}
	}
	if message := unsafeCanvasGateway(cfg, r.Header, payload); message != "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": message}
	}
	if chat {
		return canvasChatResult(cfg, r, payload)
	}
	return canvasPromptResult(cfg, r, payload)
}

func unsafeCanvasGateway(cfg config.Config, header http.Header, payload map[string]any) string {
	bodyBase, _ := payload["customBaseUrl"].(string)
	clientBase := strings.TrimSpace(bodyBase)
	if clientBase == "" {
		clientBase = strings.TrimSpace(header.Get("x-custom-base-url"))
	}
	if clientBase == "" {
		return ""
	}
	format, _ := payload["apiFormat"].(string)
	allowHTTP, _ := payload["allowInsecureHttp"].(bool)
	if system.AllowCustomBase(cfg) || system.SafeHTTPSGateway(clientBase) {
		return ""
	}
	if format == "openai-responses" && allowHTTP && system.PublicHTTPGateway(clientBase) {
		return ""
	}
	return "当前接口地址与服务器允许的视觉网关不一致。请在设置 → 服务接口配置中改为服务器配置的网关地址，或联系管理员配置该网关；密钥未发送到其他网关。"
}

func canvasUpstreamRejected(status int) bool {
	switch status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusPaymentRequired,
		http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusTooManyRequests:
		return true
	default:
		return false
	}
}

func canvasPromptResult(cfg config.Config, r *http.Request, payload map[string]any) (int, map[string]any) {
	model, _ := payload["model"].(string)
	prompt, _ := payload["prompt"].(string)
	route, base, key, upstream, status, message := resolveCanvasTextRelay(cfg, r, payload, model)
	if message != "" {
		return status, map[string]any{"success": false, "error": message, "submissionRejected": true}
	}
	if err := relay.HoldForProvider(r.Context(), cfg, route, 0); err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "error": "预扣状态未确认，请核对原操作", "submissionUnknown": true}
	}
	started := time.Now()
	textCtx := gateway.WithTextRoute(r.Context(), route.Protocol, route.EndpointOverride)
	var text string
	var usage map[string]any
	var rejected bool
	if gateway.TextTransportProtocol(textCtx, upstream, gateway.TextProtocolForBase(textCtx, upstream, base), base, route.EndpointOverride) == "openai-responses" {
		text, status, message, usage, rejected = completeCanvasResponses(textCtx, base, key, upstream, prompt)
	} else {
		text, status, message, usage, rejected = completeCanvasText(textCtx, base, key, upstream, gateway.IsDeepSeekOfficialModel(model), prompt)
	}
	latencyMs := int(time.Since(started).Milliseconds())
	var usageEnvelope map[string]any
	if usage != nil {
		usageEnvelope = map[string]any{"usage": usage}
	}
	if message != "" {
		settleRelayRoute(r.Context(), cfg, route, false, usageEnvelope, 1, latencyMs, message)
		errBody := map[string]any{"success": false, "error": message}
		if rejected {
			errBody["submissionRejected"] = true
		}
		return status, errBody
	}
	settleRelayRoute(r.Context(), cfg, route, true, usageEnvelope, 1, latencyMs, "")
	body := map[string]any{"success": true, "text": text, "model": upstream}
	if usage != nil {
		body["usage"] = usage
	}
	return http.StatusOK, body
}

func resolveCanvasTextRelay(cfg config.Config, r *http.Request, payload map[string]any, model string) (relaydomain.ResolvedRoute, string, string, string, int, string) {
	bodyKey, _ := payload["customApiKey"].(string)
	key := strings.TrimSpace(bodyKey)
	if key == "" {
		key = strings.TrimSpace(r.Header.Get("x-custom-api-key"))
	}
	bodyBase, _ := payload["customBaseUrl"].(string)
	clientBase := strings.TrimSpace(bodyBase)
	if clientBase == "" {
		clientBase = strings.TrimSpace(r.Header.Get("x-custom-base-url"))
	}
	if id, official := gateway.SplitDeepSeekOfficialModel(model); official {
		if !gateway.SupportsDeepSeekOfficialModel(id) {
			return relaydomain.ResolvedRoute{}, "", "", "", http.StatusBadRequest, "此 DeepSeek 官方模型尚未适配"
		}
		if clientBase != "" && !gateway.IsDeepSeekOfficialBase(clientBase) {
			return relaydomain.ResolvedRoute{}, "", "", "", http.StatusBadRequest, "DeepSeek 官方模型只能使用官方接口地址"
		}
		if key == "" {
			return relaydomain.ResolvedRoute{}, "", "", "", http.StatusBadGateway, "请先配置文本模型的 API Key"
		}
		return relaydomain.ResolvedRoute{}, gateway.DeepSeekOfficialBaseURL, key, id, 0, ""
	}
	subID := strings.TrimSpace(r.Header.Get("x-idempotency-key"))
	if subID != "" {
		subID = "txt:" + subID
	}
	route, routeStatus, routeBody := resolveAnyPayloadRoute(cfg, r.Context(), r.Header, "multimodal", model, payload, subID, 1)
	if routeStatus != 0 {
		msg, _ := routeBody["error"].(string)
		if msg == "" {
			msg = "请先配置文本模型的 API Key"
		}
		if routeStatus == http.StatusBadRequest && (routeBody["missingConfig"] != nil || routeBody["code"] == "NO_ACTIVE_KEY") {
			routeStatus = http.StatusBadGateway
		}
		return relaydomain.ResolvedRoute{}, "", "", "", routeStatus, msg
	}
	base := route.BaseURL
	if base == "" {
		base = cfg.GatewayURL()
	}
	upstream := gateway.StripResponsesModelPrefix(effectiveUpstreamModel(model, route))
	return route, base, route.APIKey, upstream, 0, ""
}

func completeCanvasText(ctx context.Context, base, key, model string, deepseek bool, prompt string) (string, int, string, map[string]any, bool) {
	content := "根据以下要求生成可直接使用的文字。仅返回正文，可以使用 Markdown 排版。\n\n" + prompt
	body := map[string]any{
		"model": model,
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": content},
		}}},
		"max_tokens": 4096,
		"stream":     false,
	}
	if deepseek {
		body["thinking"] = map[string]any{"type": "disabled"}
	}
	status, data, err := gateway.CompleteText(ctx, gateway.TextRequest{
		BaseURL: base, APIKey: key, Protocol: gateway.TextProtocolForBase(ctx, model, base), EndpointOverride: gateway.TextEndpoint(ctx), Payload: body,
		Client: gateway.ModelHTTP(ctx), Timeout: 120 * time.Second,
	})
	if status != 0 && (status < 200 || status >= 300) {
		return "", http.StatusBadGateway, "文本生成失败（HTTP " + Itoa(status) + "），请检查模型配置后重试", nil, canvasUpstreamRejected(status)
	}
	if err != nil {
		return "", http.StatusBadGateway, "文本生成失败，请重试", nil, false
	}
	raw, _ := json.Marshal(data)
	text, usage, message := canvasTextFromChat(raw)
	if message != "" {
		return "", http.StatusBadGateway, message, nil, false
	}
	return text, 0, "", usage, false
}

func canvasTextFromChat(raw []byte) (string, map[string]any, string) {
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil {
		return "", nil, "模型没有返回文字"
	}
	choices, _ := data["choices"].([]any)
	if len(choices) == 0 {
		return "", nil, "模型没有返回文字"
	}
	choice, _ := choices[0].(map[string]any)
	if choice["finish_reason"] != "stop" {
		return "", nil, "模型未完整返回正文，请调整要求后重试"
	}
	message, _ := choice["message"].(map[string]any)
	text, _ := message["content"].(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil, "模型没有返回文字"
	}
	return text, gatewaydomain.NormalizeUsage(data), ""
}

func completeCanvasResponses(ctx context.Context, base, key, model, prompt string) (string, int, string, map[string]any, bool) {
	content := "根据以下要求生成可直接使用的文字。仅返回正文，可以使用 Markdown 排版。\n\n" + prompt
	text, usage, status, message := gateway.CompleteResponsesText(ctx, base, key, model, content)
	if message != "" {
		return "", http.StatusBadGateway, message, nil, canvasUpstreamRejected(status)
	}
	return text, 0, "", usage, false
}

func canvasObservationReceipt(cfg config.Config, r *http.Request, payload map[string]any, run submission.Operation) (int, map[string]any) {
	// Inlined references can make the observation input larger than the original request.
	raw, err := json.Marshal(payload)
	if err != nil || len(raw) > canvasTextMaxBytes {
		return http.StatusBadRequest, invalidCanvasTextInput()
	}
	return submission.Execute(r.Context(), cfg.SQLiteFile(), "canvas-text-observation",
		canvasTextOperationInput(r, payload), submission.GuardOptions{Timeout: 4 * time.Minute}, run)
}

// Recovery never invokes a model or depends on the currently selected channel.
func recoverCanvasText(cfg config.Config, w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("operationKey"))
	if key == "" || len(key) > 256 {
		httpx.WriteJSON(w, 400, map[string]any{"success": false, "submissionUnknown": true, "error": "缺少有效的原操作标识"})
		return
	}
	read := func(kind string) (submission.Receipt, error) {
		return submission.Read(r.Context(), cfg.SQLiteFile(), workspaceOf(r), kind, key)
	}
	root, err := read("canvas-text")
	if err != nil {
		status := 503
		if errors.Is(err, submission.ErrNotFound) {
			status = 404
		}
		httpx.WriteJSON(w, status, map[string]any{"success": false, "submissionUnknown": true, "operationKey": key, "error": "原文本回执暂不可用，请继续查询，不要重新提交"})
		return
	}
	if root.Status != 0 {
		var observationFailed bool
		if root.Status >= 500 && root.Body["submissionUnknown"] == true {
			result, resultErr := read("canvas-text-result")
			if resultErr == nil && result.Status == http.StatusOK {
				replyCanvasTextReceipt(w, result)
				return
			}
			observationFailed = resultErr == nil && endedCanvasObservation(root) && endedCanvasObservation(result)
		}
		if root.Status != http.StatusOK && root.Body["observation"] == nil {
			observation, err := read("canvas-text-observation")
			if err == nil && observation.Status == http.StatusOK {
				root.Body["stages"] = map[string]any{"observation": observation.Body}
				root.Body["observation"] = observation.Body["observation"]
				root.Body["storyboardEvidence"] = observation.Body["storyboardEvidence"]
			} else if err == nil && observationFailed && endedCanvasObservation(observation) {
				root.Body["localExecutionEnded"] = true
			}
		}
		replyCanvasTextReceipt(w, root)
		return
	}
	result, resultErr := read("canvas-text-result")
	if resultErr == nil && result.Status != 0 {
		replyCanvasTextReceipt(w, result)
		return
	}
	body := map[string]any{"success": false, "submissionUnknown": true, "operationKey": key, "stage": "result", "error": "原文本操作正在执行或结果待核对，请查询原回执，不会重新提交"}
	observation, observationErr := read("canvas-text-observation")
	if observationErr == nil && observation.Status != 0 {
		body["stages"] = map[string]any{"observation": observation.Body}
		if observation.Body["success"] == true {
			body["observation"] = observation.Body["observation"]
			body["storyboardEvidence"] = observation.Body["storyboardEvidence"]
		}
	}
	if resultErr != nil && !errors.Is(resultErr, submission.ErrNotFound) || observationErr != nil && !errors.Is(observationErr, submission.ErrNotFound) {
		httpx.WriteJSON(w, 503, body)
		return
	}
	httpx.WriteJSON(w, 409, body)
}

// A completed local observation error can still have an unknown upstream charge.
func endedCanvasObservation(row submission.Receipt) bool {
	return row.Status == http.StatusBadGateway && row.Body["stage"] == "observation" &&
		row.Body["success"] == false && row.Body["submissionUnknown"] == true && row.Body["submissionRejected"] != true
}

func replyCanvasTextReceipt(w http.ResponseWriter, row submission.Receipt) {
	// Earlier receipts marked explicit authentication and image rejections as
	// unknown. Normalize only confirmed upstream rejections on read.
	detail, _ := row.Body["error"].(string)
	if row.Status == http.StatusBadGateway && (detail == "请先配置文本模型的 API Key" ||
		strings.Contains(detail, "，HTTP 401）：text upstream HTTP 401:") ||
		(row.Body["stage"] == "result" && row.Body["storyboardEvidence"] != nil && canvasStoryboardImageRejected(detail))) {
		row.Body["submissionRejected"] = true
		row.Body["submissionUnknown"] = false
	}
	submission.Reply(w, row)
}

// These are explicit input rejections, not transport or settlement failures.
func canvasStoryboardImageRejected(detail string) bool {
	return strings.Contains(detail, "text upstream HTTP 400: You uploaded an unsupported image.") ||
		strings.Contains(detail, "text upstream HTTP 400: Your input image may contain content that is not allowed by our content safety system.")
}

func ParseTextProtocol(header string, payload map[string]any) (string, error) {
	value := strings.TrimSpace(header)
	raw, exists := payload["textProtocol"]
	if !exists {
		// Background deconstruction submissions retain model options in overrides.
		if overrides, ok := payload["overrides"].(map[string]any); ok {
			raw, exists = overrides["textProtocol"]
		}
	}
	if exists {
		text, ok := raw.(string)
		if !ok {
			return "", fmt.Errorf("textProtocol 必须为字符串")
		}
		value = strings.TrimSpace(text)
	}
	value = strings.ToLower(value)
	switch value {
	case "", "auto", "openai", "gemini", "anthropic":
		return value, nil
	default:
		return "", fmt.Errorf("无效的 textProtocol，支持 auto、openai、gemini、anthropic")
	}
}

// BindTextProtocol keeps protocol selection scoped to this model request.
func BindTextProtocol(w http.ResponseWriter, r *http.Request, payload map[string]any) (*http.Request, bool) {
	bound, err := WithTextProtocol(r, payload)
	if err != nil {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
		return r, false
	}
	return bound, true
}

// WithTextProtocol resolves transport metadata without writing an HTTP response.
func WithTextProtocol(r *http.Request, payload map[string]any) (*http.Request, error) {
	ctx, err := textProtocolContext(r.Context(), r.Header, payload)
	if err != nil {
		return r, err
	}
	return r.WithContext(ctx), nil
}

func textProtocolContext(ctx context.Context, headers http.Header, payload map[string]any) (context.Context, error) {
	protocol, err := ParseTextProtocol(headers.Get("x-text-protocol"), payload)
	if err != nil {
		return ctx, err
	}
	ctx = gateway.WithTextProtocol(ctx, protocol)
	if format, _ := payload["apiFormat"].(string); strings.TrimSpace(format) != "" {
		ctx = gateway.WithTextAPIFormat(ctx, format)
	}
	return ctx, nil
}
