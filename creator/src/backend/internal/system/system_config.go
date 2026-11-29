package system

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
)

func Pricing() http.Handler { return pricingHandler() }
func DepthEnv(cfg config.Config) http.Handler {
	return depthEnvHandler(cfg)
}
func ConfigPost(cfg config.Config) http.Handler { return systemConfigPostHandler(cfg) }
func ModelFetch(cfg config.Config) http.Handler { return modelFetchHandler(cfg) }
func AllowCustomBase(cfg config.Config) bool    { return allowCustomBase(cfg) }
func SafeHTTPSGateway(raw string) bool          { return network.SafeHTTPSGateway(raw) }
func PublicHTTPGateway(raw string) bool         { return publicHTTPGateway(raw) }
func systemConfigPostHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const maxBody = 1 << 20
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil || len(body) > maxBody {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求数据格式异常", "latencyMs": 0})
			return
		}
		var payload map[string]any
		if json.Unmarshal(body, &payload) != nil || payload == nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求数据格式异常", "latencyMs": 0})
			return
		}
		kind, _ := payload["type"].(string)
		if kind == "" {
			kind = "ai"
		}
		client := network.SafeClient()
		switch kind {
		case "wanbang":
			serveWanbangProbe(w, r, payload, client)
		case "ai":
			serveModelProbe(w, r, cfg, payload, client)
		default:
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "不支持的服务测试类型", "latencyMs": 0})
		}
	}
}

func serveWanbangProbe(w http.ResponseWriter, r *http.Request, payload map[string]any, client *http.Client) {
	key := strings.TrimSpace(headerOrBody(payload, "wanbangKey", r.Header.Get("x-wanbang-key")))
	secret := strings.TrimSpace(headerOrBody(payload, "wanbangSecret", r.Header.Get("x-wanbang-secret")))
	if key == "" || secret == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": "请先在输入框中填入万邦 API Key 与 API Secret 后再测试"})
		return
	}
	started := time.Now()
	ok, quota, message := probeWanbang(r.Context(), client, key, secret, []string{
		"https://api-gw.onebound.cn/taobao/item_get/?num_iid=520813250866&cache=yes&is_promotion=1",
		"https://api-gw.onebound.cn/jd/item_get_pro/?num_iid=10057467958584&cache=yes&watermark=1",
	})
	latency := time.Since(started).Milliseconds()
	if !ok {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": message, "latencyMs": latency})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "type": "wanbang", "latencyMs": latency, "quotaInfo": quota, "message": "万邦电商采集接口连通正常" + quota})
}

func serveModelProbe(w http.ResponseWriter, r *http.Request, cfg config.Config, payload map[string]any, client *http.Client) {
	apiKey, _ := payload["apiKey"].(string)
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 AI API Key"})
		return
	}
	baseURL := config.DefaultGatewayURL
	if text, ok := payload["baseUrl"].(string); ok && strings.TrimSpace(text) != "" {
		baseURL = strings.TrimSpace(text)
	} else if !cfg.Production() && strings.TrimSpace(cfg.Environment("AI_DRAWING_BASE_URL")) != "" {
		baseURL = strings.TrimSpace(cfg.Environment("AI_DRAWING_BASE_URL"))
	}
	model := "gpt-6-luna"
	if text, ok := payload["model"].(string); ok && text != "" {
		model = text
	}
	protocol, valid := requestTextProtocol(payload)
	if !valid {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "textProtocol: 不支持的文本协议"})
		return
	}
	ctx := gateway.WithTextProtocol(r.Context(), protocol)
	if format, _ := payload["apiFormat"].(string); format != "" {
		ctx = gateway.WithTextAPIFormat(ctx, format)
	}
	if gateway.TextAPIFormat(ctx) == "openai-responses" && !allowCustomBase(cfg) && !network.SafeHTTPSGateway(baseURL) &&
		!(payload["allowInsecureHttp"] == true && publicHTTPGateway(baseURL)) {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请使用 HTTPS，或为公网 IPv4 地址启用 HTTP 选项", "latencyMs": 0})
		return
	}
	var status int
	var body map[string]any
	if mediaProbeModel(cfg.Root, model, payload) {
		status, body = probeMediaCatalog(ctx, client, baseURL, apiKey, model)
	} else {
		status, body = probeChat(ctx, client, baseURL, apiKey, model)
	}
	body["latencyMs"] = 0
	httpx.WriteJSON(w, status, body)
}

func headerOrBody(payload map[string]any, field, header string) string {
	if value, ok := payload[field].(string); ok {
		return value
	}
	return header
}

func mediaProbeModel(root, id string, payload map[string]any) bool {
	if payload != nil {
		if mod, _ := payload["modality"].(string); mod == "image" || mod == "video" {
			return true
		} else if mod == "multimodal" || mod == "chat" {
			return false
		}
	}
	return mediaModel(root, id)
}

func mediaModel(root, id string) bool {
	if model, ok := selectableCatalogModel(root, id); ok && (model.IsImage || model.IsVideo) {
		return true
	}
	if gateway.IsApprovedImage(id) || gateway.IsApprovedVideo(id) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(id))
	if isCustomImageModelID(lower) || isCustomVideoModelID(lower) {
		return true
	}
	switch lower {
	case "qwen-image-max", "qwen-image", "qwen-image-edit":
		return true
	default:
		return false
	}
}
