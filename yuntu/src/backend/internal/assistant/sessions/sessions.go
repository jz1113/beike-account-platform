package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/assistant"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

const sessionBodyLimit = 64 << 20

func Sessions(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		threads, err := listSessionSnapshots(r.Context(), cfg.SQLiteFile(), httpx.WorkspaceFrom(r))
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "会话操作失败，请稍后重试"})
			return
		}
		sessions := []map[string]any{}
		deletedIDs := []string{}
		for _, thread := range threads {
			if thread.Messages == assistant.DeletedThreadMessages {
				deletedIDs = append(deletedIDs, thread.ID)
				continue
			}
			sessions = append(sessions, map[string]any{
				"id": thread.ID, "title": thread.Title,
				"createdAt": assistant.ThreadTime(thread.CreatedAt), "updatedAt": assistant.ThreadTime(thread.UpdatedAt),
				"messages": parseMessages(thread.Messages), "allowedTools": parseAllowedTools(thread.Tools),
			})
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "sessions": sessions, "deletedIds": deletedIDs})
	})
}

func parseMessages(raw string) []any {
	var messages []any
	if json.Unmarshal([]byte(raw), &messages) != nil || messages == nil {
		return []any{}
	}
	return messages
}

func parseAllowedTools(raw string) any {
	var stored any
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return nil
	}
	switch typed := stored.(type) {
	case []any:
		if len(typed) == 0 {
			return nil
		}
		return stringList(typed)
	case map[string]any:
		if typed["version"] != float64(1) {
			return nil
		}
		tools, _ := typed["tools"].([]any)
		return stringList(tools)
	default:
		return nil
	}
}

func stringList(values []any) []string {
	names := []string{}
	for _, value := range values {
		if text, ok := value.(string); ok {
			names = append(names, text)
		}
	}
	return names
}

func DeleteSession(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" || len(id) > 255 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "缺少 id"})
			return
		}
		store, err := openSessionStore(cfg)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "会话操作失败，请稍后重试"})
			return
		}
		defer store.close()
		if err := tombstoneSession(r.Context(), store, httpx.WorkspaceFrom(r), id); errors.Is(err, errSessionOperationActive) {
			httpx.WriteJSON(w, http.StatusConflict, map[string]any{"success": false, "error": err.Error()})
			return
		} else if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "会话操作失败，请稍后重试"})
			return
		}
		_ = os.Remove(assistant.MemoryPath(cfg, httpx.WorkspaceFrom(r), id))
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
	})
}

func tombstoneSession(ctx context.Context, store sessionStore, workspace, id string) error {
	if err := store.tombstone(ctx, workspace, id, time.Now().UTC()); err != nil {
		return err
	}
	assistant.CancelThreadRuns(workspace, id)
	return nil
}

func SaveSessions(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, sessionBodyLimit+1))
		if err != nil || len(bytes.TrimSpace(body)) == 0 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "会话内容过大或为空"})
			return
		}
		if len(body) > sessionBodyLimit {
			httpx.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"success": false, "error": "会话内容过大或为空"})
			return
		}
		var payload map[string]any
		if json.Unmarshal(body, &payload) != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "无效 JSON"})
			return
		}
		sessions, _ := payload["sessions"].([]any)
		if len(sessions) == 0 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "sessions 不能为空"})
			return
		}
		if onlyEmptyDefault(sessions) && workspaceHasMessages(r.Context(), cfg, httpx.WorkspaceFrom(r)) {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "skipped": true, "reason": "拒绝用空默认会话覆盖已有对话"})
			return
		}
		if message := sessionBatchError(payload); message != "" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": message})
			return
		}
		if response, ok := discardOlderSnapshots(r, cfg, payload); ok {
			httpx.WriteJSON(w, http.StatusOK, response)
			return
		}
		store, err := openSessionWriteStore(cfg)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "会话操作失败，请稍后重试"})
			return
		}
		defer store.close()
		saved, currentID, err := store.saveSessionBatch(r.Context(), httpx.WorkspaceFrom(r), payload)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "会话操作失败，请稍后重试"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success": true, "count": saved, "skippedCount": len(sessions) - saved, "currentId": currentID,
		})
	})
}

func onlyEmptyDefault(sessions []any) bool {
	if len(sessions) != 1 {
		return false
	}
	session, ok := sessions[0].(map[string]any)
	if !ok {
		return false
	}
	title, _ := session["title"].(string)
	if strings.TrimSpace(title) != "新对话" {
		return false
	}
	messages, _ := session["messages"].([]any)
	return len(messages) == 0
}
