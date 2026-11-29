package sales

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func StudioSoundByID(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			httpx.WriteJSON(w, 400, map[string]any{"success": false, "error": "无效的声音资产 ID"})
			return
		}
		store, err := openSalesStore(cfg.SQLiteFile())
		if err != nil {
			httpx.WriteJSON(w, 500, map[string]any{"success": false, "error": "声音资产库暂不可用"})
			return
		}
		defer store.close()
		workspace := httpx.WorkspaceFrom(r)
		reply := func(status int, body map[string]any) { httpx.WriteJSON(w, status, body) }
		switch r.Method {
		case http.MethodDelete:
			deleteStudioSound(r.Context(), reply, store, workspace, id)
		case http.MethodPatch:
			var body studioSoundMutation
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
			if decoder.Decode(&body) != nil || decoder.Decode(new(any)) != io.EOF {
				httpx.WriteJSON(w, 400, map[string]any{"success": false, "error": "更新声音资产请求格式错误"})
				return
			}
			updateStudioSound(cfg, r.Context(), reply, store, workspace, id, body)
		default:
			httpx.WriteJSON(w, 405, map[string]any{"success": false, "error": "不支持的请求方式"})
		}
	}
}
