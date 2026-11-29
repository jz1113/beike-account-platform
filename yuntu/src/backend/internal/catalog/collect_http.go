package catalog

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"beike.local/cloud/src/backend/internal/catalog/collection"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
)

func Collect(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil || !json.Valid(body) {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求体必须为有效的 JSON"})
			return
		}
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		var payload map[string]any
		if err := decoder.Decode(&payload); err != nil || payload == nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求体必须为有效的 JSON"})
			return
		}
		if text, ok := payload["url"].(string); ok && len(text) > 4096 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "url: String must contain at most 4096 character(s)"})
			return
		}
		if text, ok := payload["platform"].(string); ok && len(text) > 64 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "platform: String must contain at most 64 character(s)"})
			return
		}
		store, err := openCatalogStore(cfg)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "采集遇到未知异常"})
			return
		}
		defer store.close()
		apiKey, apiSecret := collection.RequestCredentials(cfg, r.Header, !cfg.Production())
		result := collection.Product(r.Context(), store.collection(), httpx.WorkspaceFrom(r), payload, apiKey, apiSecret, network.SafeClient())
		httpx.WriteJSON(w, result.Status, result.Body)
	}
}
