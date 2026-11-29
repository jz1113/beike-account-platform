package generate

import (
	"beike.local/cloud/src/backend/internal/common/str"

	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
)

type imageClaim struct {
	recordID, key string
	reused        bool
	row           keyedImageTask
}

func imageSubmissionFingerprint(headers http.Header, payload map[string]json.RawMessage, model, prompt, quality, size string) string {
	request := map[string]any{}
	for key, raw := range payload {
		switch key {
		case "customApiKey", "storageConfig", "clientTaskId", "idempotencyKey", "canvasProjectId":
			continue
		}
		var value any
		_ = json.Unmarshal(raw, &value)
		request[key] = value
	}
	encoded, _ := json.Marshal(map[string]any{
		"request": request, "model": model, "prompt": prompt, "quality": quality, "size": size,
		"baseHeader": headers.Get("x-custom-base-url"), "protocolHeader": headers.Get("x-custom-protocol"),
		"templateHeader": requestTemplateHeader(headers.Get("x-request-template")),
	})
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func claimImageSubmissionWithRoute(ctx context.Context, cfg config.Config, headers http.Header, payload map[string]json.RawMessage, model, prompt, quality, size, idempotencyKey, routeFP string) (imageClaim, int, string) {
	key := strings.TrimSpace(idempotencyKey)
	if len(key) > 256 {
		return imageClaim{}, http.StatusBadRequest, "任务标识无效"
	}
	nonce, err := str.RandomHexID()
	if err != nil {
		return imageClaim{}, http.StatusInternalServerError, "任务持久化失败: " + err.Error()
	}
	if key == "" {
		key = nonce
	}
	store, err := openGenerationStore(cfg)
	if err != nil {
		return imageClaim{}, http.StatusInternalServerError, "任务持久化失败: " + err.Error()
	}
	defer store.close()
	fingerprint := imageSubmissionFingerprint(headers, payload, model, prompt, quality, size)
	id := "image_" + nonce + "_" + fingerprint
	product := gateway.RawString(payload, "productId")
	if product != "" && !store.productExists(ctx, httpx.WorkspaceIn(ctx), product) {
		product = ""
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	count, err := store.claimImage(ctx, httpx.WorkspaceIn(ctx), id, now, imageTaskDraft{
		CanvasProjectID: gateway.RawString(payload, "canvasProjectId"),
		ProductID:       product, Prompt: prompt, TaskID: "pending_" + nonce, Model: model,
		Size: size, Quality: quality, IdempotencyKey: key, RouteFingerprint: routeFP,
	})
	if err != nil {
		return imageClaim{}, http.StatusInternalServerError, "任务持久化失败: " + err.Error()
	}
	row, err := store.imageSubmission(ctx, httpx.WorkspaceIn(ctx), key)
	if err != nil || !row.found {
		return imageClaim{}, http.StatusServiceUnavailable, "原任务提交记录暂时无法核对，请查询原任务；不会自动重新提交"
	}
	if strings.HasPrefix(row.recordID, "image_") && !strings.HasSuffix(row.recordID, "_"+fingerprint) {
		return imageClaim{}, http.StatusConflict, "该任务标识已用于其他生图参数，请查询原任务或使用新的标识"
	}
	return imageClaim{recordID: row.recordID, key: key, reused: count == 0, row: row}, 0, ""
}

func reusedImageSubmission(claim imageClaim) (int, map[string]any) {
	row := claim.row
	if row.status == "HISTORY_REMOVED" {
		return http.StatusGone, removedGenerationReceipt(claim.key, row.recordID, row.taskID, row.usage)
	}
	body := map[string]any{"success": true, "reused": true, "recordId": row.recordID, "taskKey": claim.key, "status": row.status, "resultUrl": row.result, "failReason": row.reason}
	putStoredUsage(body, row.usage)
	if !imageTaskStillSubmitting(row.taskID) {
		body["taskId"] = row.taskID
	}
	if row.status == "SUCCESS" && row.result != "" {
		return http.StatusOK, body
	}
	if row.status == "FAILURE" {
		body["success"], body["submissionRejected"], body["error"] = false, true, row.reason
		return http.StatusBadRequest, body
	}
	if row.status == "SUBMISSION_UNKNOWN" || imageTaskStillSubmitting(row.taskID) {
		body["success"], body["submissionUnknown"], body["submissionOutcome"], body["retryable"] = false, true, "unknown", false
		body["submissionPending"] = row.status != "SUBMISSION_UNKNOWN"
		body["error"] = "原生图提交结果待核实，请查询原任务；不会自动重新提交"
		return http.StatusServiceUnavailable, body
	}
	return http.StatusOK, body
}

// Store only a digest, never a credential. A changed route must not send a
// previously submitted task ID to another provider/account after reload.
func imageRouteFingerprint(base, key, protocol string, template json.RawMessage) string {
	protocolID := gateway.ImageAdapterFor(base, protocol).ID()
	var templateValue any
	if protocolID == "template" {
		_ = json.Unmarshal(template, &templateValue)
	}
	// Marshal the parsed template so whitespace and JSON key ordering do not
	// invalidate the same route, but a changed poll URL/header/body does.
	encoded, _ := json.Marshal([]any{gateway.NormalizeGatewayBaseURL(base), key, protocolID, templateValue})
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func checkImageRoute(ctx context.Context, cfg config.Config, input MediaInput, taskID string) (model string, status int, body map[string]any) {
	requireRoute := input.Query.Get("requireRoute") == "true"
	store, err := openGenerationStore(cfg)
	if err != nil {
		if !requireRoute && !cfg.Production() && httpx.WorkspaceIn(ctx) == "local" && input.Header.Get("x-task-record-id") == "" {
			return "", 0, nil
		}
		return "", http.StatusServiceUnavailable, map[string]any{"success": false, "error": "原任务渠道暂时无法核对，请稍后重试"}
	}
	defer store.close()
	fingerprint, model, found, err := store.imageRoute(ctx, httpx.WorkspaceIn(ctx), taskID, input.Header.Get("x-task-record-id"))
	if err == nil && (!found || fingerprint == "") {
		if found && input.hasBoundPlatformRecord() {
			return model, 0, nil
		}
		if !found && !requireRoute && !cfg.Production() && httpx.WorkspaceIn(ctx) == "local" && input.Header.Get("x-task-record-id") == "" {
			return model, 0, nil
		}
		return "", http.StatusConflict, map[string]any{
			"success": false, "code": "task_route_unavailable", "submissionUnknown": true,
			"error": "旧画布图片任务缺少可验证的渠道记录，请在原渠道核对；不会猜测渠道或重新生成",
		}
	}
	if err != nil {
		return "", http.StatusServiceUnavailable, map[string]any{"success": false, "error": "原任务渠道暂时无法核对，请稍后重试"}
	}
	base, key, proto, _ := resolvePollRouteInput(ctx, cfg, input, taskID)
	template := input.imagePollTemplate
	if input.pollRoute == nil {
		template = imageTemplateForPoll(input.Header.Get("x-task-record-id"), input.Header.Get("x-request-template"))
	}
	if fingerprint == imageRouteFingerprint(base, key, proto, template) {
		return model, 0, nil
	}
	return "", http.StatusConflict, map[string]any{
		"success": false, "code": "task_route_changed", "submissionUnknown": true,
		"error": "当前渠道或密钥与原生图任务不一致，请恢复原渠道配置后核对；不会向其他渠道查询或重新生成",
	}
}
