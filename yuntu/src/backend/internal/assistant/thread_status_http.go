package assistant

import (
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

// Read deletion without loading messages or treating an unsaved local thread as deleted.
func threadDeletedInWorkspace(cfg config.Config, r *http.Request, threadID string) (bool, error) {
	return loadThreadDeletion(r.Context(), cfg, httpx.WorkspaceFrom(r), threadID)
}

func ThreadStatus(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		threadID := strings.TrimSpace(r.PathValue("threadId"))
		if threadID == "" || len(threadID) > 255 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "会话标识无效"})
			return
		}
		deleted, err := threadDeletedInWorkspace(cfg, r, threadID)
		if err != nil {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "暂时无法确认会话状态"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "deleted": deleted})
	})
}
