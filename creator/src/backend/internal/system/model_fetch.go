package system

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
)

func modelFetchHandler(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20)); err == nil && json.Valid(raw) {
			_ = json.Unmarshal(raw, &payload)
		}
		if payload == nil {
			payload = map[string]any{}
		}
		status, body := fetchModelCatalog(r.Context(), cfg, r, payload, originBoundCatalogClient(network.SafeClient()))
		httpx.WriteJSON(w, status, body)
	}
}

func fetchModelCatalog(ctx context.Context, cfg config.Config, r *http.Request, payload map[string]any, client *http.Client) (int, map[string]any) {
	provider, _ := payload["provider"].(string)
	openAI := provider == "openai"
	_, independent := payload["apiKey"]
	rawURL := firstTextValue(payload["baseUrl"])
	ping, _ := payload["isPing"].(bool)
	client = originBoundCatalogClient(client)
	if ping {
		if !validCatalogProbeBase(rawURL) || (provider == "deepseek" && !gateway.IsDeepSeekOfficialBase(rawURL)) {
			return http.StatusBadRequest, map[string]any{"success": false, "models": []any{}, "error": "请填写当前渠道的有效 API 地址"}
		}
		if firstTextValue(payload["apiKey"]) == "" {
			return http.StatusBadRequest, map[string]any{"success": false, "models": []any{}, "error": "请填写当前渠道的独立 API Key"}
		}
	}
	if provider == "deepseek" {
		return fetchDeepSeek(ctx, cfg.Root, client, firstTextValue(payload["apiKey"]))
	}
	fallback := selectableCatalogModels(cfg.Root)
	if openAI && !independent {
		return http.StatusBadRequest, map[string]any{"success": false, "models": []any{}, "error": "请填写独立的 OpenAI API Key"}
	}
	defaultBase := cfg.GatewayURL()
	if rawURL == "" {
		if openAI {
			rawURL = gateway.OpenAIOfficialBaseURL
		} else {
			rawURL = firstTextValue(r.Header.Get("x-custom-base-url"), defaultBase)
		}
	}
	target := gateway.NormalizeGatewayBaseURL(rawURL)
	if target != "" && !allowCustomBase(cfg) && !network.SafeHTTPSGateway(target) && !(payload["allowInsecureHttp"] == true && publicHTTPGateway(target)) {
		return http.StatusBadRequest, map[string]any{"success": false, "models": []any{}, "error": "此部署仅允许 HTTPS 地址；如需使用公网 IPv4 的 HTTP 网关，请先在设置中勾选明文传输选项。内网地址和 HTTP 域名不受支持。"}
	}
	key := ""
	if independent {
		key = strings.TrimSpace(firstTextValue(payload["apiKey"]))
	} else {
		key = strings.TrimSpace(r.Header.Get("x-custom-api-key"))
	}
	if independent && key == "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "请填写独立接口 API Key", "models": []any{}}
	}
	if provider == "sandai" || payload["providerType"] == "sandai" || gateway.IsSandAIBase(rawURL) {
		if !independent {
			return http.StatusBadRequest, map[string]any{"success": false, "provider": "sandai", "models": []any{}, "error": "请填写 Sand AI 独立 API Key"}
		}
		status, err := gateway.ProbeSandAICredential(ctx, client, rawURL, key)
		if err != nil {
			return status, map[string]any{"success": false, "provider": "sandai", "models": []any{}, "error": err.Error()}
		}
		models := discoveredModels(cfg.Root, []any{gateway.SandVideoModel})
		return http.StatusOK, map[string]any{"success": true, "provider": "sandai", "models": models, "count": len(models)}
	}
	if key == "" {
		body := map[string]any{"success": !ping, "count": len(fallback), "models": fallback, "isFallback": true, "warning": "未检测到自定义 API Key，已自动载入官方精选推荐模型库"}
		if ping {
			body["error"] = "请先填写 API Key"
		}
		return http.StatusOK, body
	}
	if queue, auth := gateway.FalQueueBase(target, payload["providerType"] == "fal"); queue != "" {
		if ping && auth == "Bearer" {
			return checkComflyFalCredential(ctx, client, queue, key)
		}
		return fetchFalCatalog(ctx, cfg.Root, client, auth == "Key")
	}
	if payload["providerType"] == "fal" {
		return http.StatusBadRequest, map[string]any{"success": false, "models": []any{}, "error": "Fal 队列地址应使用 Fal 直连或 Comfly · Fal"}
	}
	var list []any
	var gatewayStatus int
	var gatewayCode string
	var gatewayError string
	nativeProtocol := catalogNativeProtocol(payload, rawURL)
	providerType, _ := payload["providerType"].(string)
	isDashScope := providerType == "dashscope" || gateway.IsDashScopeGateway(target)
	customCatalogPath, validCatalogPath := parseCustomCatalogPath(payload, nativeProtocol, isDashScope)
	if !validCatalogPath {
		return http.StatusBadRequest, map[string]any{"success": false, "models": []any{}, "error": "模型目录路径无效"}
	}
	if nativeProtocol != "" {
		list, gatewayStatus, gatewayCode, gatewayError = readNativeCatalog(ctx, client, rawURL, customCatalogPath, key, nativeProtocol)
	} else {
		list, gatewayStatus, gatewayCode, gatewayError = readGatewayModels(ctx, client, target, customCatalogPath, key, openAI)
	}
	if len(list) > 0 {
		var models any
		count := 0
		name := "comfly"
		if openAI {
			parsed := openAIModels(cfg.Root, list)
			models = parsed
			count = len(parsed)
			name = "openai"
		} else {
			parsed := discoveredModels(cfg.Root, list)
			models = parsed
			count = len(parsed)
		}
		return http.StatusOK, map[string]any{"success": true, "gatewayStatus": 200, "count": count, "models": models, "provider": name}
	}
	strict, _ := payload["strict"].(bool)
	failed := gatewayStatus == 401 || gatewayStatus == 403 || gatewayStatus == 404 || gatewayStatus == 500 || gatewayStatus == 200
	if strict || openAI || nativeProtocol != "" || failed {
		if gatewayError == "" {
			gatewayError = "未发现可用模型"
		}
		status := gatewayStatus
		if status < 400 {
			status = http.StatusBadGateway
		}
		body := map[string]any{"success": false, "models": []any{}, "gatewayStatus": status, "error": gatewayError}
		if gatewayCode != "" {
			body["code"] = gatewayCode
		}
		return status, body
	}
	if ping {
		status := gatewayStatus
		if status != 401 && status != 403 {
			status = http.StatusGatewayTimeout
		}
		body := map[string]any{"success": false, "gatewayStatus": status, "error": gatewayError, "isFallback": true, "models": fallback}
		if gatewayCode != "" {
			body["code"] = gatewayCode
		}
		return status, body
	}
	warning := "已自动为您载入官方精选旗舰模型库（生图/生视频/多模态），可直接勾选启用"
	if gatewayError != "" {
		warning = "远端网关暂时不可用 (" + gatewayError + ")，已自动载入官方精选推荐模型库"
	}
	return http.StatusOK, map[string]any{"success": true, "gatewayStatus": gatewayStatus, "count": len(fallback), "models": fallback, "isFallback": true, "warning": warning}
}

func checkComflyFalCredential(ctx context.Context, client *http.Client, queue, key string) (int, map[string]any) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// The relay authenticates this read-only endpoint with the same bearer token as its Fal queue.
	data, status, err := gatewayGET(ctx, client, gateway.ModelsURL(strings.TrimSuffix(queue, "/fal")), key, "")
	result := map[string]any{"success": false, "provider": "fal", "count": 0, "models": []catalogModel{}}
	if err != nil {
		result["error"] = "网络连接失败"
		return http.StatusBadGateway, result
	}
	if _, ok := data["data"].([]any); status == http.StatusOK && ok && data["error"] == nil && data["success"] != false {
		result["success"], result["credentialVerified"] = true, true
		return http.StatusOK, result
	}
	if status < 400 {
		status = http.StatusBadGateway
	}
	_, message := upstreamErrorDetail(data, status)
	result["error"] = gateway.RedactProviderError(message, key, nil)
	result["gatewayStatus"] = status
	return status, result
}

type falModelRelease struct {
	model, path string
	endpoints   []string
}

const falOmniPrefix = "google/gemini-omni-flash"

var falVideoReleases = []falModelRelease{
	{"gemini-omni-1.0-flash", falOmniPrefix, []string{"", "/image-to-video", "/reference-to-video", "/edit"}},
	{"gemini-omni-1.2-flash", falOmniPrefix + "/v1.2", []string{"/text-to-video", "/image-to-video", "/reference-to-video", "/edit", "/extend"}},
}

func (release falModelRelease) available(endpoints map[string]bool) bool {
	for _, suffix := range release.endpoints {
		if !endpoints[release.path+suffix] {
			return false
		}
	}
	return true
}

func fetchFalCatalog(ctx context.Context, root string, client *http.Client, direct bool) (int, map[string]any) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Reading the public directory does not send the selected queue credential.
	entries, err := readFalDirectory(ctx, client, gateway.FalDirectoryURL)
	models := []catalogModel{}
	seen := map[string]bool{}
	if err == nil {
		for _, entry := range entries {
			ids := append(append([]string{}, entry.ImageModelIDs...), entry.VideoModelID)
			for _, endpoint := range entry.Endpoints {
				if direct && endpoint.ID == gateway.FalVisionEndpoint {
					ids = append(ids, gateway.FalVisionModelIDs()...)
					break
				}
			}
			for _, id := range ids {
				if !direct && id == "seedream-v5.5" {
					continue
				}
				if model, ready := selectableCatalogModel(root, id); id != "" && ready && !seen[id] {
					models = append(models, model)
					seen[id] = true
				}
			}
		}
	}
	if len(models) == 0 {
		return http.StatusBadGateway, map[string]any{"success": false, "models": []any{}, "error": "Fal 目录暂未返回已适配的完整模型端点"}
	}
	sortCatalogModels(models)
	return http.StatusOK, map[string]any{"success": true, "count": len(models), "models": models, "provider": "fal", "warning": "fal 公开模型目录已验证，实际生成权限由队列 API Key 决定"}
}

func readGatewayModels(ctx context.Context, client *http.Client, base, customPath, key string, openAI bool) ([]any, int, string, string) {
	var endpoints []string
	metaso := gateway.IsMetasoBase(base)
	if metaso && (customPath == "" || customPath == gateway.MetasoCatalogPath) {
		endpoints = []string{gateway.ModelsURL(base)}
	} else if customPath != "" {
		endpoint, ok := resolveCustomCatalogURL(base, customPath)
		if !ok {
			return nil, http.StatusBadRequest, "", "模型目录地址无效"
		}
		endpoints = []string{endpoint}
	} else {
		endpoints = []string{gateway.ModelsURL(base)}
		if openAI && !gateway.IsDashScopeGateway(base) {
			root := strings.TrimRight(gateway.NormalizeGatewayBaseURL(base), "/")
			if endpoint := root + "/models"; endpoint != endpoints[0] {
				endpoints = append(endpoints, endpoint)
			}
		}
	}
	status := 0
	errCode := ""
	message := ""
	requestCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	for index, endpoint := range endpoints {
		data, code, err := gatewayGET(requestCtx, client, endpoint, key, "")
		if err != nil {
			return nil, 0, "", "网络连接失败"
		}
		status = code
		if code >= 200 && code < 300 {
			list := modelList(data)
			if len(list) > 0 || index == len(endpoints)-1 {
				if len(list) == 0 {
					message = "模型目录返回空列表或不兼容格式；可导入 CC Switch/Codex 目录，或手动填写模型 ID"
				}
				return list, code, "", message
			}
			continue
		}
		errCode, message = upstreamErrorDetail(data, code)
		if (code != 404 && code != 405) || index == len(endpoints)-1 {
			break
		}
	}
	if openAI && !metaso && customPath == "" && (status == 404 || status == 405) {
		message = "该网关未提供模型目录接口（/v1/models 或 /models）；可导入 CC Switch/Codex 目录，或手动添加模型 ID"
	}
	return nil, status, errCode, message
}

func fetchDeepSeek(ctx context.Context, root string, client *http.Client, apiKey string) (int, map[string]any) {
	if strings.TrimSpace(apiKey) == "" {
		return http.StatusBadRequest, map[string]any{"success": false, "provider": "deepseek", "models": []any{}, "error": "请填写 DeepSeek 独立 API Key"}
	}
	requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	data, status, err := gatewayGET(requestCtx, client, gateway.DeepSeekOfficialModelsURL, strings.TrimSpace(apiKey), "")
	if err != nil {
		return http.StatusBadGateway, map[string]any{"success": false, "provider": "deepseek", "models": []any{}, "error": "DeepSeek 模型目录请求超时或连接失败，请重试"}
	}
	list, _ := data["data"].([]any)
	if status < 200 || status >= 300 || list == nil {
		code := status
		if code < 400 {
			code = http.StatusBadGateway
		}
		return code, map[string]any{"success": false, "provider": "deepseek", "models": []any{}, "error": "DeepSeek 模型目录获取失败（HTTP " + strconv.Itoa(status) + "）"}
	}
	models := discoveredModels(root, list)
	return http.StatusOK, map[string]any{"success": true, "provider": "deepseek", "count": len(models), "models": models}
}

func modelList(data map[string]any) []any {
	if list, ok := data["data"].([]any); ok {
		return list
	}
	if list, ok := data["models"].([]any); ok {
		return list
	}
	return nil
}

func discoveredModels(root string, list []any) []catalogModel {
	seen := map[string]struct{}{}
	models := []catalogModel{}
	for _, item := range list {
		id := strings.TrimSpace(modelID(item))
		if id == "" || catalogclient.IsRetiredModel(id) {
			continue
		}
		lowerKey := strings.ToLower(id)
		if _, exists := seen[lowerKey]; exists {
			continue
		}
		seen[lowerKey] = struct{}{}
		if approved, ok := selectableCatalogModel(root, id); ok {
			approved.ID = id
			if approved.Name == "" {
				approved.Name = id
			}
			models = append(models, approved)
			continue
		}
		// 自定义网关放行所有上游返回模型，不因未收录在静态白名单中而被丢弃，并自动归类模态与归属信息。
		models = append(models, classifyCustomCatalogModel(item, id))
	}
	sortCatalogModels(models)
	return models
}

func classifyCustomCatalogModel(item any, id string) catalogModel {
	displayName := id
	ownedBy := ""
	var endpointHints []string
	if obj, ok := item.(map[string]any); ok {
		if dn := firstTextValue(obj["displayName"], obj["display_name"], obj["title"]); dn != "" {
			displayName = dn
		}
		ownedBy = firstTextValue(obj["owned_by"], obj["ownedBy"], obj["provider"], obj["vendor"])
		if epArr, ok := obj["supported_endpoint_types"].([]any); ok {
			for _, ep := range epArr {
				if s, ok := ep.(string); ok && strings.TrimSpace(s) != "" {
					endpointHints = append(endpointHints, strings.ToLower(strings.TrimSpace(s)))
				}
			}
		}
	}
	lower := strings.ToLower(id)
	category := "text"
	capability := "multimodal"
	isImage, isVideo, isAudio, isMulti, isVision, isThinking := false, false, false, false, false, false

	switch {
	case isCustomAudioModelID(lower):
		category, capability, isAudio = "audio", "voice", true
	case isCustomVideoModelID(lower):
		category, capability, isVideo = "video", "video", true
	case isCustomImageModelID(lower):
		category, capability, isImage = "image", "image", true
	default:
		// 若 ID 本身未体现模态，再根据 Comfly supported_endpoint_types 辅助归类
		for _, ep := range endpointHints {
			if strings.Contains(ep, "video") {
				category, capability, isVideo = "video", "video", true
				break
			}
			if strings.Contains(ep, "image") || strings.Contains(ep, "midjourney") || strings.Contains(ep, "flux") {
				category, capability, isImage = "image", "image", true
				break
			}
			if strings.Contains(ep, "audio") || strings.Contains(ep, "suno") || strings.Contains(ep, "speech") || strings.Contains(ep, "tts") {
				category, capability, isAudio = "audio", "voice", true
				break
			}
		}
		if !isImage && !isVideo && !isAudio {
			isMulti = true
			isVision = true
			isThinking = strings.Contains(lower, "reasoner") || strings.Contains(lower, "thinking") ||
				strings.Contains(lower, "r1") || strings.Contains(lower, "-o1") || strings.Contains(lower, "-o3") ||
				strings.Contains(lower, "-o4") || strings.HasPrefix(lower, "o1") || strings.HasPrefix(lower, "o3") || strings.HasPrefix(lower, "o4")
		}
	}

	providerLabel := inferCustomProviderLabel(lower, ownedBy)
	return catalogModel{
		ID:          id,
		Name:        displayName,
		ShortName:   displayName,
		Category:    category,
		IsVision:    isVision,
		IsMulti:     isMulti,
		IsThinking:  isThinking,
		IsImage:     isImage,
		IsVideo:     isVideo,
		IsAudio:     isAudio,
		IsCustom:    true,
		Provider:    providerLabel,
		OwnedBy:     ownedBy,
		Capability:  capability,
		displayRank: 100000,
	}
}
