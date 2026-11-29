package assistant

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/relay"
)

func startAssistantTurn(cfg config.Config, w http.ResponseWriter, r *http.Request, payload map[string]json.RawMessage) {
	rejectBeforeClaim := func(message string) {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "error": message, "retryable": false, "submissionNotDispatched": true,
		})
	}
	if _, err := generationBatches(objectField(payload, "clientContext")); err != nil {
		rejectBeforeClaim(err.Error())
		return
	}
	turnID := optionalString(payload, "turnId")
	if turnID == "" {
		turnID = newTurnID()
	}
	threadID := optionalString(payload, "threadId")
	if threadID == "" {
		threadID = "default"
	}
	if len(turnID) > 255 || len(threadID) > 255 {
		rejectBeforeClaim("会话或任务标识过长")
		return
	}
	model := optionalString(payload, "model")
	if model == "" {
		model = "gpt-6.2-sol"
	}
	reqProto := optionalString(payload, "textProtocol")
	if reqProto == "" {
		reqProto = strings.TrimSpace(r.Header.Get("x-text-protocol"))
	}
	if !validTextProtocol(reqProto) {
		rejectBeforeClaim("textProtocol: 不支持的文本协议")
		return
	}
	creds, err := resolveTurnRoute(cfg, r, model, optionalString(payload, "customBaseUrl"), optionalString(payload, "customApiKey"), reqProto, turnID, optionalString(payload, "reasoningEffort"))
	if err != nil {
		if re, ok := err.(*relay.RouteError); ok && re.Status >= 400 {
			httpx.WriteJSON(w, re.Status, map[string]any{
				"success": false, "error": re.Message, "code": re.Code, "missingConfig": re.MissingConfig,
				"retryable": false, "submissionNotDispatched": true,
			})
			return
		}
		rejectBeforeClaim(err.Error())
		return
	}
	refundBeforeStream := func(reason string) {
		relay.CompleteCall(r.Context(), cfg, creds.route, relaydomain.Settlement{Success: false, ErrorMessage: reason})
	}
	if reqProto != "" && (creds.route.Mode != "platform" || strings.TrimSpace(creds.route.Protocol) == "") {
		creds.protocol = reqProto
	}
	if strings.EqualFold(strings.TrimSpace(creds.protocol), "openai-responses") ||
		((creds.route.Mode != "platform" || strings.TrimSpace(creds.route.Protocol) == "") && optionalString(payload, "apiFormat") == "openai-responses") {
		creds.protocol = "openai"
	}
	workspace := httpx.WorkspaceFrom(r)
	fingerprint := requestFingerprint(payload, creds.baseURL, creds.apiKey)
	// Keep a stop request from slipping between the database claim and registration.
	turnClaimMu.Lock()
	claim, err := claimTurn(r.Context(), cfg, workspace, turnID, threadID, fingerprint, model)
	var ctx context.Context
	var cancel context.CancelFunc
	var token uint64
	var ok bool
	if err == nil && claim.outcome == "claimed" {
		ctx, cancel = context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
		token, ok = beginTurn(workspace, threadID, turnID, cancel)
	}
	turnClaimMu.Unlock()
	if err != nil {
		refundBeforeStream("任务领取记录未确认")
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "turnId": turnID, "error": "任务领取记录未确认，本轮未执行，请核对原任务", "submissionUnknown": true, "retryable": false})
		return
	}
	if claim.outcome == "deleted" {
		refundBeforeStream("对话已删除")
		httpx.WriteJSON(w, http.StatusGone, map[string]any{"success": false, "error": "此对话已删除，请新建对话后发送", "retryable": false, "submissionNotDispatched": true})
		return
	}
	if claim.outcome == "conflict" {
		refundBeforeStream("重复请求参数冲突")
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{"success": false, "turnId": turnID, "error": "同一任务标识不能用于不同的请求内容", "retryable": false})
		return
	}
	if claim.outcome == "existing" {
		replayTurn(cfg, w, r, workspace, turnID, threadID, claim.status)
		return
	}
	// A lost delivery connection must not cancel an already claimed model call.
	// The explicit interrupt endpoint and the turn deadline still stop execution.
	if !ok {
		if cancel != nil {
			cancel()
		}
		refundBeforeStream("同一任务正在执行")
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{"success": false, "error": "本轮请求正在运行，请勿重复提交"})
		return
	}
	defer func() {
		finishTurn(workspace, turnID, token)
		cancel()
		rejectTurnApprovals(workspace, turnID)
	}()
	streamTurn(ctx, cfg, w, r.WithContext(ctx), payload, creds, workspace, turnID, threadID, model)
}

func replayTurn(cfg config.Config, w http.ResponseWriter, r *http.Request, workspace, turnID, threadID, status string) {
	if (status == "running" || status == "awaiting_approval") && turnActive(workspace, turnID) {
		httpx.WriteJSON(w, http.StatusConflict, map[string]any{"success": false, "turnId": turnID, "error": "原任务正在执行或结果待核实，请查询原任务", "submissionUnknown": true, "retryable": false, "snapshotUrl": "/api/assistant/turns/" + turnID + "/snapshot"})
		return
	}
	snapshot, err := readTurnSnapshot(r.Context(), cfg, workspace, turnID)
	if err != nil || snapshot == nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "turnId": turnID, "error": "原任务快照暂时无法读取，本轮未重新执行", "retryable": false})
		return
	}
	events := []map[string]any{{"type": "meta", "modelUsed": snapshot["modelUsed"], "productWidget": snapshot["productWidget"]}, {"type": "turn/snapshot", "turnId": turnID, "threadId": threadID, "snapshot": snapshot}}
	if snapshot["status"] == "completed" {
		events = append(events, map[string]any{"type": "turn/completed", "turnId": turnID})
	} else if snapshot["status"] == "interrupted" {
		events = append(events, map[string]any{"type": "error", "error": "原任务已中断，已有结果已保留"})
	} else {
		events = append(events, map[string]any{"type": "error", "error": "原任务未完成，已有结果已保留"})
	}
	events = append(events, map[string]any{"type": "done"})
	writeSSE(w, nil, events...)
}

func redactTurnError(message string, keys ...string) string {
	for _, key := range keys {
		if key != "" {
			message = strings.ReplaceAll(message, key, "[已隐藏]")
		}
	}
	return strings.ReplaceAll(message, "[redacted]", "[已隐藏]")
}

type turnResult struct {
	status, model, message string
	items                  []map[string]any
	budget                 *execBudget
	widget                 map[string]any
	onCommit               func()
}

func publishTurnResult(ctx context.Context, cfg config.Config, send func(map[string]any), workspace, turnID, threadID string, result turnResult) {
	status, model, message := result.status, result.model, result.message
	items, budget, widget := result.items, result.budget, result.widget
	if items == nil {
		items = []map[string]any{}
	}
	input, output := 0, 0
	snapshot := map[string]any{"id": turnID, "threadId": threadID, "status": status, "items": items, "modelUsed": model}
	if budget != nil && budget.usageReports > 0 {
		input, output = budget.inputTokens, budget.outputTokens
		snapshot["usage"] = map[string]any{"inputTokens": input, "outputTokens": output}
	}
	if message != "" {
		snapshot["error"] = message
	}
	if widget != nil {
		snapshot["productWidget"] = widget
	}
	stateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := saveTurnState(stateCtx, cfg, workspace, turnID, status, model, input, output, snapshot); err != nil {
		noteTurnEvent(cfg.AppDataDir(), workspace, "turn/persist_failed", turnID, threadID, model, "", "终态写入失败", time.Now())
		send(map[string]any{"type": "status", "message": "本轮结果暂未保存，正在核对原对话…"})
		return
	}
	if result.onCommit != nil {
		result.onCommit()
	}
	noteTurnEvent(cfg.AppDataDir(), workspace, "turn/"+status, turnID, threadID, model, "", message, time.Now())
	send(map[string]any{"type": "meta", "modelUsed": model, "productWidget": widget})
	if budget != nil && budget.usageReports > 0 {
		send(map[string]any{"type": "usage", "usage": map[string]any{"prompt_tokens": input, "completion_tokens": output}})
	}
	send(map[string]any{"type": "turn/snapshot", "turnId": turnID, "threadId": threadID, "snapshot": snapshot})
	switch status {
	case "completed":
		send(map[string]any{"type": "turn/completed", "turnId": turnID})
	case "interrupted":
		send(map[string]any{"type": "turn/interrupted", "turnId": turnID})
	default:
		send(map[string]any{"type": "error", "error": message})
	}
	send(map[string]any{"type": "done"})
}

func newTurnID() string {
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	return "turn_" + hex.EncodeToString(buf[:])
}

func optionalString(payload map[string]json.RawMessage, key string) string {
	text, ok := rawText(payload[key])
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

func optionalBoolDefault(payload map[string]json.RawMessage, key string, fallback bool) bool {
	raw, ok := payload[key]
	if !ok {
		return fallback
	}
	var value bool
	if json.Unmarshal(raw, &value) != nil {
		return fallback
	}
	return value
}

func stringArray(payload map[string]json.RawMessage, key string) []string {
	var values []string
	if json.Unmarshal(payload[key], &values) != nil {
		return nil
	}
	return values
}

func objectField(payload map[string]json.RawMessage, key string) map[string]any {
	var value map[string]any
	if json.Unmarshal(payload[key], &value) != nil || value == nil {
		return map[string]any{}
	}
	return value
}

func errorsIsDeadline(ctx context.Context) bool {
	return errorsDeadline(ctx.Err())
}

func errorsDeadline(err error) bool {
	return err == context.DeadlineExceeded || (err != nil && strings.Contains(err.Error(), "deadline"))
}
