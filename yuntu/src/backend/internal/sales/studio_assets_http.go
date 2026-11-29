package sales

import (
	"net/http"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func StudioAssets(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store, err := openSalesStore(cfg.SQLiteFile())
		if err != nil {
			httpx.WriteJSON(w, 500, map[string]any{"success": false, "error": "资产库暂不可用"})
			return
		}
		defer store.close()
		workspace := httpx.WorkspaceFrom(r)
		ctx := r.Context()
		assets, err := store.readStudioAssets(ctx, workspace)
		if err != nil {
			httpx.WriteJSON(w, 500, map[string]any{"success": false, "error": "读取素材资产库失败，请重试；当前素材选择已保留"})
			return
		}
		httpx.WriteJSON(w, 200, assets)
	}
}
