package generate

import (
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/relay"
)

// H3Loras 返回当前自建 MiniMax-H3-Image 渠道可用的云端 LoRA 清单。
func H3Loras(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		candidateBase := strings.TrimRight(strings.TrimSpace(r.URL.Query().Get("baseUrl")), "/")
		if candidateBase == "" {
			candidateBase = strings.TrimRight(strings.TrimSpace(r.Header.Get("x-custom-base-url")), "/")
		}

		var base, apiKey string
		// 仅当客户端显式传入自建 MiniMax-H3 服务地址时才采信；忽略全局中转站请求头污染
		if candidateBase != "" && gateway.IsMiniMaxH3SelfHostBase(candidateBase) {
			if !network.CustomEndpointAllowed(candidateBase, cfg.Production()) || (cfg.Production() && !network.SafeURL(candidateBase)) {
				httpx.WriteJSON(w, http.StatusOK, map[string]any{
					"success": true, "supported": false, "activeLora": "", "loras": []gateway.H3LoraItem{},
				})
				return
			}
			base = candidateBase
			apiKey = strings.TrimSpace(r.Header.Get("x-custom-api-key"))
		} else {
			resolvedBase, resolvedKey, ok := relay.ResolveActiveH3SelfHostEndpoint(r.Context(), cfg)
			if ok {
				base, apiKey = resolvedBase, resolvedKey
			} else if !cfg.Production() {
				base = "http://127.0.0.1:6006"
			}
		}

		if base == "" {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{
				"success": true, "supported": false, "activeLora": "", "loras": []gateway.H3LoraItem{},
			})
			return
		}

		ctx := gateway.WithModelHTTP(r.Context(), network.LoopbackOrSafeClient(!cfg.Production()))
		catalog, err := gateway.FetchH3SelfHostLoras(ctx, base, apiKey)
		if err != nil && !cfg.Production() && base != "http://127.0.0.1:6006" {
			if fallbackCatalog, fbErr := gateway.FetchH3SelfHostLoras(ctx, "http://127.0.0.1:6006", ""); fbErr == nil {
				base = "http://127.0.0.1:6006"
				catalog, err = fallbackCatalog, nil
			}
		}
		if err != nil {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{
				"success": true, "supported": true, "baseUrl": base, "activeLora": "",
				"loras": []gateway.H3LoraItem{}, "warning": err.Error(),
			})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success": true, "supported": true, "baseUrl": base,
			"loraRoot": catalog.LoraRoot, "activeLora": catalog.ActiveLora, "loras": catalog.Loras,
		})
	})
}
