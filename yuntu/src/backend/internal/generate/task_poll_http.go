package generate

import (
	"context"
	"net/http"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func workspaceOf(r *http.Request) string { return httpx.WorkspaceFrom(r) }

// Hosted polling must prove ownership before returning a receipt or contacting
// upstream. Local-only legacy clients may still query unrecorded upstream IDs;
// an ID recorded for a different workspace/media never gets that fallback.
func checkTaskPollInput(ctx context.Context, cfg config.Config, input MediaInput, media, taskID string) (int, map[string]any) {
	store, err := openGenerationStore(cfg)
	if err != nil {
		if !cfg.Production() && httpx.WorkspaceIn(ctx) == "local" {
			return 0, nil
		}
		return http.StatusServiceUnavailable, map[string]any{"success": false, "error": "查询任务状态失败，请稍后重试"}
	}
	defer store.close()
	scope := input.taskScope(ctx, media)
	owned, recordID, recorded, err := store.taskOwnership(ctx, scope, taskID)
	if err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "error": "查询任务状态失败，请稍后重试"}
	}
	if owned > 1 {
		return 409, map[string]any{"success": false, "submissionUnknown": true, "error": "同号任务存在多个渠道记录，请使用原任务记录编号核对"}
	}
	if owned == 1 || (!recorded && scope.recordID == "" && !cfg.Production() && scope.workspace == "local") {
		if owned == 1 {
			input.Header.Set("x-task-record-id", recordID)
		}
		return 0, nil
	}
	return http.StatusNotFound, map[string]any{"success": false, "submissionUnknown": true, "retryable": true, "error": "未找到任务记录，请核对原任务编号"}
}
