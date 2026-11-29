package generate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/common/str"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/relay"
)

func videoSubmissionFingerprint(base string, payload map[string]json.RawMessage, adapted gateway.VideoRequest) string {
	request := map[string]any{}
	for key, raw := range payload {
		switch key {
		case "clientTaskId", "idempotencyKey", "customApiKey", "customBaseUrl", "storageConfig", "canvasProjectId":
			continue
		}
		var value any
		_ = json.Unmarshal(raw, &value)
		request[key] = value
	}
	for key, value := range adapted.Payload {
		request[key] = value
	}
	encoded, _ := json.Marshal(map[string]any{"base": strings.TrimRight(base, "/"), "request": request})
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func claimVideoSubmissionWithRoute(ctx context.Context, cfg config.Config, workspace string, payload map[string]json.RawMessage, adapted gateway.VideoRequest, base, key, routeFP string) (videoSubmission, error) {
	store, err := openGenerationStore(cfg)
	if err != nil {
		return videoSubmission{}, err
	}
	defer store.close()
	nonce, err := str.RandomHexID()
	if err != nil {
		return videoSubmission{}, err
	}
	prompt := strings.TrimSpace(gateway.RawString(payload, "prompt"))
	if prompt == "" {
		return videoSubmission{}, errors.New("视频提示词不能为空")
	}
	fingerprint := videoSubmissionFingerprint(base, payload, adapted)
	// Keep the request fingerprint in the immutable record ID. Terminal polling
	// can then update failReason/resultUrl without losing conflict detection.
	id := "video_" + nonce + "_" + fingerprint
	product := gateway.RawString(payload, "productId")
	if product != "" && !store.productExists(ctx, workspace, product) {
		product = ""
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	count, err := store.claimVideo(ctx, workspace, id, now, imageTaskDraft{
		CanvasProjectID: gateway.RawString(payload, "canvasProjectId"),
		ProductID:       product, Prompt: prompt, TaskID: "pending_" + nonce, Model: adapted.ModelID,
		Size: adapted.Ratio, Quality: adapted.Resolution, IdempotencyKey: key, RouteFingerprint: routeFP,
	})
	if err != nil {
		return videoSubmission{}, err
	}
	row, err := store.videoSubmission(ctx, workspace, key)
	if err != nil {
		return row, err
	}
	if !row.found {
		return row, errors.New("视频提交回执未找到")
	}
	if !strings.HasPrefix(row.recordID, "video_") || !strings.HasSuffix(row.recordID, "_"+fingerprint) {
		return row, errVideoSubmissionConflict
	}
	row.claimed = count == 1
	return row, nil
}

func lookupVideoSubmission(cfg config.Config, r *http.Request, key string) (videoSubmission, error) {
	return lookupVideoSubmissionInput(r.Context(), cfg, MediaInputFrom(r), key)
}

func lookupVideoSubmissionInput(ctx context.Context, cfg config.Config, input MediaInput, key string) (videoSubmission, error) {
	store, err := openGenerationStore(cfg)
	if err != nil {
		return videoSubmission{}, err
	}
	defer store.close()
	row, err := store.videoSubmission(ctx, httpx.WorkspaceIn(ctx), key)
	if err == nil && row.found {
		row.diagnostics = readVideoSubmissionDiagnostics(cfg, httpx.WorkspaceIn(ctx), row.recordID)
	}
	return row, err
}

func videoSubmissionBody(row videoSubmission) map[string]any {
	if row.status == "HISTORY_REMOVED" {
		return removedGenerationReceipt(row.key, row.recordID, row.taskID, row.usage)
	}
	body := map[string]any{
		"success": true, "taskKey": row.key, "recordId": row.recordID, "model": row.model,
		"prompt": row.prompt, "aspect_ratio": row.ratio, "resolution": row.resolution,
		"status": row.status, "retryable": false,
	}
	putStoredUsage(body, row.usage)
	if row.diagnostics != nil {
		body["submissionDiagnostics"] = row.diagnostics
		body["diagnosticsSaved"] = row.diagnostics.SubmissionOutcome != "prepared"
	}
	pending := imageTaskStillSubmitting(row.taskID)
	if !pending {
		body["taskId"] = row.taskID
	}
	switch {
	case row.status == "FAILURE" && pending:
		body["success"] = false
		body["submissionOutcome"] = "rejected"
		body["submissionRejected"] = true
		body["error"] = row.reason
		body["failReason"] = row.reason
	case row.status == "SUBMISSION_UNKNOWN" || pending:
		body["success"] = false
		body["status"] = "QUERY_FAILED"
		body["submissionOutcome"] = "unknown"
		body["submissionUnknown"] = true
		body["submissionPending"] = row.status != "SUBMISSION_UNKNOWN"
		body["error"] = row.reason
		if row.reason == "" {
			body["error"] = "原视频提交结果待核实，请查询原任务；不会自动重新提交"
		}
	default:
		body["submissionOutcome"] = "accepted"
		body["resultUrl"] = row.result
		body["failReason"] = row.reason
	}
	return body
}

func videoSubmissionResult(row videoSubmission, reused bool) (int, map[string]any) {
	body := videoSubmissionBody(row)
	body["reused"] = reused
	if row.status == "HISTORY_REMOVED" {
		return http.StatusGone, body
	}
	status := http.StatusOK
	if body["submissionOutcome"] == "rejected" {
		status = http.StatusBadRequest
	} else if body["submissionOutcome"] == "unknown" {
		status = http.StatusServiceUnavailable
	}
	return status, body
}

func pollVideoSubmissionResultInput(ctx context.Context, cfg config.Config, input MediaInput, key string) (int, map[string]any) {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 256 {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "任务标识无效"}

	}
	row, err := lookupVideoSubmissionInput(ctx, cfg, input, key)
	if err == nil && !row.found && input.Query.Get("closeMissing") == "true" {
		row, err = closeMissingVideoSubmission(ctx, cfg, httpx.WorkspaceIn(ctx), key)
	}
	if err == nil && row.found {
		row, err = recoverComflyFalPoolRejection(ctx, cfg, row)
	}
	if err != nil {
		return http.StatusServiceUnavailable, map[string]any{
			"success": false, "status": "QUERY_FAILED", "taskKey": key, "retryable": false,
			"submissionUnknown": true, "error": "原视频提交记录暂时无法核对，请稍后查询；不会自动重新提交",
		}

	}
	if !row.found {
		return http.StatusOK, map[string]any{
			"success": false, "status": "QUERY_FAILED", "taskKey": key, "retryable": false,
			"submissionUnknown": true, "error": "尚未找到原视频提交记录，请稍后核对；不会自动重新提交",
		}

	}
	// The receipt exposes the original upstream ID without depending on upstream
	// availability or credentials. The existing taskId GET continues polling it.
	return http.StatusOK, videoSubmissionBody(row)
}

func recoverComflyFalPoolRejection(ctx context.Context, cfg config.Config, row videoSubmission) (videoSubmission, error) {
	if row.status != "SUBMISSION_UNKNOWN" || !strings.HasPrefix(row.taskID, "pending_") || row.result != "" || row.usage != "" {
		return row, nil
	}
	diagnostic := row.diagnostics
	if diagnostic == nil || diagnostic.Endpoint == nil || diagnostic.EndpointAttempts != 1 ||
		diagnostic.SubmissionOutcome != string(gateway.Unknown) || (diagnostic.Family != "fal-video" && diagnostic.Family != "fal-omni") {
		return row, nil
	}
	reason, matched := strings.CutPrefix(row.reason, "视频提交结果不确定，请核对上游任务记录：")
	reason, complete := strings.CutSuffix(reason, "（上游 HTTP 503，尝试 1 个端点）")
	if !matched || !complete || !gateway.ComflyFalPoolRejected(http.StatusServiceUnavailable, diagnostic.Endpoint.Host, diagnostic.Endpoint.Path, reason) {
		return row, nil
	}
	// A legacy receipt without a platform reservation only needs its local state repaired.
	// Platform reservations must reconcile against their associated accounting records.
	route, err := relay.CheckedPinnedRoute(ctx, cfg, "vid:"+row.key, row.taskID, row.recordID)
	if err != nil || route.Mode == "platform" {
		return row, err
	}
	failure := safeVideoSubmitReason(reason, "", http.StatusServiceUnavailable, diagnostic.EndpointAttempts)
	return closeRejectedLegacyVideo(ctx, cfg, httpx.WorkspaceIn(ctx), row, failure)
}

var videoDiagnosticURL = regexp.MustCompile(`(?i)(?:https?://|data:)[^\s"<>]+`)
var videoDiagnosticSecret = regexp.MustCompile(`(?i)(?:bearer\s+|(?:api[_-]?key|token|authorization|secret)\s*[=:]\s*)[^\s,;"}]+`)

func safeVideoSubmitReason(message, key string, status, attempts int) string {
	message = str.RedactCredential(message, key)
	message = videoDiagnosticURL.ReplaceAllString(message, "[地址已隐藏]")
	message = videoDiagnosticSecret.ReplaceAllString(message, "[凭据已隐藏]")
	text := []rune(strings.TrimSpace(message))
	if len(text) > 240 {
		text = text[:240]
	}
	stage := "网络或响应读取阶段"
	if status > 0 {
		stage = fmt.Sprintf("上游 HTTP %d", status)
	}
	return fmt.Sprintf("%s（%s，尝试 %d 个端点）", string(text), stage, attempts)
}
