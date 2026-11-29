package sales

import (
	"errors"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func Scripts(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store, err := openSalesStore(cfg.SQLiteFile())
		if err != nil {
			httpx.WriteJSON(w, 500, map[string]any{"success": false, "error": "脚本资产库暂不可用"})
			return
		}
		defer store.close()
		listScripts(w, r, store, httpx.WorkspaceFrom(r))
	}
}

func listScripts(w http.ResponseWriter, r *http.Request, store salesStore, workspace string) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" {
		if !validScriptStatus(status) {
			httpx.WriteJSON(w, 400, map[string]any{"success": false, "error": "脚本状态筛选无效"})
			return
		}
	}
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(query)) > 100 {
		httpx.WriteJSON(w, 400, map[string]any{"success": false, "error": "搜索词最多 100 字"})
		return
	}
	items, err := store.referenceScripts(r.Context(), scriptReadFilter{Workspace: workspace, Status: status, Format: format, Search: query})
	if err != nil {
		message := "读取脚本资产库失败"
		if errors.Is(err, errReferenceScriptScan) {
			message = "解析脚本记录失败"
		}
		httpx.WriteJSON(w, 500, map[string]any{"success": false, "error": message})
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"success": true, "items": items})
}

func ScriptByID(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			httpx.WriteJSON(w, 400, map[string]any{"success": false, "error": "缺少脚本编号"})
			return
		}
		store, err := openSalesStore(cfg.SQLiteFile())
		if err != nil {
			httpx.WriteJSON(w, 500, map[string]any{"success": false, "error": "脚本资产库暂不可用"})
			return
		}
		defer store.close()
		workspace := httpx.WorkspaceFrom(r)
		deleted, delErr := store.deleteReferenceScript(r.Context(), workspace, id)
		if delErr != nil {
			httpx.WriteJSON(w, 500, map[string]any{"success": false, "error": "删除参考脚本失败"})
			return
		}
		if !deleted {
			httpx.WriteJSON(w, 404, map[string]any{"success": false, "error": "参考脚本不存在"})
			return
		}
		httpx.WriteJSON(w, 200, map[string]any{"success": true})
	}
}

func validScriptStatus(status string) bool {
	switch status {
	case "draft", "verified", "archived":
		return true
	default:
		return false
	}
}
