package generate

import (
	"beike.local/cloud/src/backend/internal/gateway"

	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

// VideoBind attaches a provider task found after an unconfirmed submission.
func VideoBind(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			TaskKey string `json:"taskKey"`
			TaskID  string `json:"taskId"`
			Model   string `json:"model"`
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		if err != nil || json.Unmarshal(raw, &body) != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求格式不正确"})
			return
		}
		key, taskID := strings.TrimSpace(body.TaskKey), strings.TrimSpace(body.TaskID)
		if key == "" || len(key) > 256 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "任务标识无效"})
			return
		}
		taskID, nativeOperation := gateway.NormalizeVeoBindID(taskID)
		if !nativeOperation && (taskID == "" || len(taskID) > 256 || imageTaskStillSubmitting(taskID) || strings.ContainsAny(taskID, " \t\r\n/?#")) {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "上游任务 ID 无效"})
			return
		}
		status, result := bindVideoReceipt(r.Context(), cfg, MediaInputFrom(r), key, taskID, body.Model)
		httpx.WriteJSON(w, status, result)
	})
}

func bindVideoReceipt(ctx context.Context, cfg config.Config, input MediaInput, key, taskID, requestedModel string) (int, map[string]any) {
	workspace := httpx.WorkspaceIn(ctx)
	store, err := openGenerationStore(cfg)
	if err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "error": "提交记录暂时无法更新，请稍后重试"}
	}
	defer store.close()
	existingModel, existingRoute, _ := store.unconfirmedVideoRoute(ctx, workspace, key)
	model := strings.TrimSpace(existingModel)
	if model == "" {
		model = strings.TrimSpace(requestedModel)
	}
	if model == "" {
		model = strings.TrimSpace(input.Query.Get("model"))
	}
	bindRoute := ""
	if existingRoute == "" && model != "" {
		base, apiKey, _, _ := resolvePollRouteInput(ctx, cfg, input, input.Query.Get("taskId"))
		if apiKey != "" || strings.TrimSpace(input.Header.Get("x-custom-base-url")) != "" {
			encodedRoute, _ := json.Marshal(videoTaskRoute{Digest: videoIdentityForHeaders(input.Header).digest(base, apiKey, model)})
			bindRoute = string(encodedRoute)
		}
	}
	bound, err := store.bindVideoReceipt(ctx, videoReceiptBinding{
		Workspace: workspace, Key: key, TaskID: taskID, Model: model, Route: bindRoute, At: time.Now(),
	})
	if err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "error": "提交记录暂时无法更新，请稍后重试"}
	}
	if !bound {
		return http.StatusConflict, map[string]any{"success": false, "error": "该提交记录无需绑定或已绑定上游任务，请直接查询原任务"}
	}
	row, err := store.videoSubmission(ctx, workspace, key)
	if err != nil || !row.found {
		return http.StatusOK, map[string]any{"success": true, "taskKey": key, "taskId": taskID, "status": "IN_PROGRESS"}
	}
	return http.StatusOK, videoSubmissionBody(row)
}
