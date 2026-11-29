package assistant

import (
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/assistant/application"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func ThreadOperation(cfg config.Config) http.Handler {
	service := application.NewSessionOperations(sessionOperationStore(cfg.SQLiteFile()), time.Now)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		threadID := strings.TrimSpace(r.PathValue("threadId"))
		if threadID == "" || len(threadID) > 255 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "会话标识无效"})
			return
		}
		token := strings.TrimSpace(r.Header.Get("X-Assistant-Operation"))
		if len(token) != 36 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "操作标识无效"})
			return
		}
		command := application.SessionOperation{Workspace: httpx.WorkspaceFrom(r), ThreadID: threadID, Token: token}
		if r.Method == http.MethodDelete {
			if err := service.Release(r.Context(), command); err != nil {
				writeSessionOperationUnavailable(w)
				return
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
			return
		}
		state, err := service.Acquire(r.Context(), command)
		if err != nil {
			writeSessionOperationUnavailable(w)
			return
		}
		switch state {
		case application.SessionOperationDeleted:
			httpx.WriteJSON(w, http.StatusGone, map[string]any{"success": false, "error": "对话已删除"})
		case application.SessionOperationConflict:
			httpx.WriteJSON(w, http.StatusConflict, map[string]any{"success": false, "error": "操作标识已被其他会话占用"})
		default:
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
		}
	})
}

func writeSessionOperationUnavailable(w http.ResponseWriter) {
	httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "error": "暂时无法确认会话状态"})
}
