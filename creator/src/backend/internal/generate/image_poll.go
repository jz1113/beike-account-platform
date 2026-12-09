package generate

import (
	"context"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
)

func lookupImageTaskByKey(ctx context.Context, cfg config.Config, key string) (keyedImageTask, error) {
	store, err := openGenerationStore(cfg)
	if err != nil {
		return keyedImageTask{}, err
	}
	defer store.close()
	return store.imageSubmission(ctx, httpx.WorkspaceIn(ctx), key)
}

func imageTaskStillSubmitting(taskID string) bool {
	return taskID == "" || strings.HasPrefix(taskID, "pending_")
}

func directImageResult(ctx context.Context, cfg config.Config, input MediaInput, taskID string) (int, map[string]any) {
	if status, body := checkTaskPollInput(ctx, cfg, input, "image", taskID); status != 0 {
		return status, body
	}
	store, err := openGenerationStore(cfg)
	if err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "taskId": taskID, "error": "查询同步任务失败，请稍后重试"}
	}
	defer store.close()
	state, result, reason, usage, ok, queryErr := store.taskStatus(ctx, input.taskScope(ctx, "image"), taskID)
	if queryErr != nil || !ok {
		if queryErr == nil && !ok {
			return http.StatusNotFound, map[string]any{"success": false, "taskId": taskID, "error": "未找到同步任务记录"}
		}
		return http.StatusServiceUnavailable, map[string]any{"success": false, "taskId": taskID, "error": "查询同步任务失败，请稍后重试"}
	}
	if state == "HISTORY_REMOVED" {
		return http.StatusOK, removedGenerationReceipt("", input.Header.Get("x-task-record-id"), taskID, usage)
	}
	if result != "" {
		body := map[string]any{
			"success": true, "taskId": taskID, "status": "SUCCESS", "progress": "100%",
			"resultUrl": result, "failReason": "",
		}
		putStoredUsage(body, usage)
		return http.StatusOK, body
	}
	failReason := "同步任务未返回结果图"
	failState := "FAILURE"
	if state == "FAILURE" {
		failReason = "同步任务失败"
		if reason != "" {
			failReason = reason
		}
	}
	body := map[string]any{
		"success": true, "taskId": taskID, "status": failState, "progress": "0%",
		"resultUrl": "", "failReason": failReason,
	}
	putStoredUsage(body, usage)
	return http.StatusOK, body
}

func pollImageResult(ctx context.Context, cfg config.Config, input MediaInput, taskID string) (int, map[string]any) {
	if status, body := checkTaskPollInput(ctx, cfg, input, "image", taskID); status != 0 {
		return status, body
	}
	if body, status, ok := savedTerminalInput(ctx, cfg, input, "image", taskID, "生图任务失败"); ok {
		return status, body
	}
	scope := input.taskScope(ctx, "image")
	operation, _, err := ownedPollOperation(ctx, cfg, scope, taskID)
	if err != nil || !prepareProviderPoll(ctx, cfg, &input, scope, taskID, operation) {
		return http.StatusConflict, pollRouteUnavailable()
	}
	storedModel, status, body := checkImageRoute(ctx, cfg, input, taskID)
	if status != 0 {
		return status, body
	}
	base, apiKey, routeProto, _ := resolvePollRouteInput(ctx, cfg, input, taskID)
	protocol := gateway.ImageAdapterFor(base, routeProto)
	pollCtx := ctx
	if protocol.ID() == "minimax_h3" && !cfg.Production() {
		pollCtx = gateway.WithModelHTTP(ctx, network.LoopbackOrSafeClient(true))
	}
	model := input.Query.Get("model")
	if storedModel != "" {
		model = storedModel
	}
	parsed, data, ok := protocol.Poll(gateway.ImagePollRequest{
		Ctx: pollCtx, Base: base, APIKey: apiKey, TaskID: taskID, Model: model, Template: input.imagePollTemplate,
	})
	if !ok {
		return probeMissResultInput(ctx, cfg, input, "image", taskID, "生图任务失败", "暂时无法查询云端任务状态")
	}
	scope = input.taskScope(ctx, "image")
	result := polledTaskBody(ctx, cfg, scope, taskID, parsed, data, apiKey)
	if result["status"] == "SUCCESS" && parsed.Status == "SUCCESS" && parsed.Result != "" {
		scope.recordID, _ = result["recordId"].(string)
		result["resultUrl"] = archiveSettledImage(ctx, cfg, scope, taskID, parsed.Result)
	}
	return http.StatusOK, result
}

func savedTerminalInput(ctx context.Context, cfg config.Config, input MediaInput, media, taskID, failedFallback string) (map[string]any, int, bool) {
	store, err := openGenerationStore(cfg)
	if err != nil {
		return nil, 0, false
	}
	defer store.close()
	status, result, reason, usage, ok, queryErr := store.taskStatus(ctx, input.taskScope(ctx, media), taskID)
	if queryErr != nil || !ok {
		return nil, 0, false
	}
	if status == "HISTORY_REMOVED" {
		return removedGenerationReceipt("", input.Header.Get("x-task-record-id"), taskID, usage), http.StatusOK, true
	}
	if status != "SUCCESS" && status != "FAILURE" {
		return nil, 0, false
	}
	// Recovery must reuse a completed receipt even when the upstream task expired.
	if status == "FAILURE" && input.Query.Get("recheck_failed") == "1" {
		return nil, 0, false
	}
	progress := "0%"
	if status == "SUCCESS" {
		progress = "100%"
	}
	if status == "FAILURE" && reason == "" {
		reason = failedFallback
	}
	body := map[string]any{"success": true, "taskId": taskID, "status": status, "progress": progress, "resultUrl": result, "failReason": reason}
	if recordID := input.Header.Get("x-task-record-id"); recordID != "" {
		body["recordId"] = recordID
	}
	putStoredUsage(body, usage)
	return body, http.StatusOK, true
}

func probeMissResultInput(ctx context.Context, cfg config.Config, input MediaInput, media, taskID, failedFallback, queryError string) (int, map[string]any) {
	store, err := openGenerationStore(cfg)
	if err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "taskId": taskID, "error": "查询任务状态失败，请稍后重试"}
	}
	defer store.close()
	status, result, reason, usage, ok, queryErr := store.taskStatus(ctx, input.taskScope(ctx, media), taskID)
	if queryErr != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "taskId": taskID, "error": "查询任务状态失败，请稍后重试"}
	}
	if ok && status == "HISTORY_REMOVED" {
		return http.StatusOK, removedGenerationReceipt("", input.Header.Get("x-task-record-id"), taskID, usage)
	}
	if ok && result != "" {
		body := map[string]any{"success": true, "taskId": taskID, "status": "SUCCESS", "progress": "100%", "resultUrl": result, "failReason": ""}
		putStoredUsage(body, usage)
		return http.StatusOK, body
	}
	if ok && status == "FAILURE" && input.Query.Get("recheck_failed") != "1" {
		if reason == "" {
			reason = failedFallback
		}
		body := map[string]any{"success": true, "taskId": taskID, "status": "FAILURE", "progress": "0%", "resultUrl": "", "failReason": reason}
		putStoredUsage(body, usage)
		return http.StatusOK, body
	}
	return http.StatusOK, map[string]any{"success": true, "taskId": taskID, "status": "QUERY_FAILED", "retryable": true, "error": queryError}
}

func writeDirectImagePoll(cfg config.Config, w http.ResponseWriter, r *http.Request, taskID string) {
	status, body := directImageResult(r.Context(), cfg, MediaInputFrom(r), taskID)
	httpx.WriteJSON(w, status, body)
}
func pollImageTask(cfg config.Config, w http.ResponseWriter, r *http.Request, taskID string) {
	status, body := pollImageResult(r.Context(), cfg, MediaInputFrom(r), taskID)
	httpx.WriteJSON(w, status, body)
}
