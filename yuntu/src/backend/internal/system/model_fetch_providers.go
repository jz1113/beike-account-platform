package system

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/network"
)

func isCustomAudioModelID(lower string) bool {
	if strings.HasPrefix(lower, "tts-") || strings.Contains(lower, "-tts") || strings.HasPrefix(lower, "speech-") || strings.HasPrefix(lower, "music-") {
		return true
	}
	for _, kw := range []string{"whisper", "suno", "chirp", "cosyvoice", "sambert", "eleven", "fish-speech", "bark"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func isCustomVideoModelID(lower string) bool {
	if strings.Contains(lower, "video") || strings.Contains(lower, "-t2v") || strings.Contains(lower, "-i2v") || strings.Contains(lower, "_t2v") || strings.Contains(lower, "_i2v") {
		return true
	}
	for _, kw := range []string{"sora", "veo", "kling", "vidu", "runway", "gen-3", "gen-4", "gen3", "gen4", "luma", "ray-2", "ray2", "dream-machine", "pika", "hailuo", "seedance", "wan2", "wanx", "cogvideo", "omni_flash", "omni-flash"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func isCustomImageModelID(lower string) bool {
	if strings.Contains(lower, "image") || strings.Contains(lower, "t2i") || strings.Contains(lower, "i2i") {
		return true
	}
	for _, kw := range []string{"dall-e", "dalle", "flux", "midjourney", "niji", "ideogram", "recraft", "imagen", "seedream", "jimeng", "kolors", "cogview", "sd3", "sd-3", "sdxl", "stable-diffusion", "nano-banana", "banana", "mj-", "mj_", "mjv"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func inferCustomProviderLabel(lower, ownedBy string) string {
	switch {
	case strings.Contains(lower, "claude"):
		return "Anthropic"
	case strings.Contains(lower, "gemini") || strings.Contains(lower, "imagen") || strings.Contains(lower, "veo") || strings.Contains(lower, "banana"):
		return "Google"
	case strings.Contains(lower, "gpt") || strings.Contains(lower, "sora") || strings.Contains(lower, "dall") || strings.Contains(lower, "whisper") || strings.HasPrefix(lower, "tts-"):
		return "OpenAI"
	case strings.Contains(lower, "grok"):
		return "xAI"
	case strings.Contains(lower, "deepseek"):
		return "DeepSeek"
	case strings.Contains(lower, "qwen") || strings.Contains(lower, "qwq") || strings.Contains(lower, "wan") || strings.Contains(lower, "cosyvoice"):
		return "Alibaba"
	case strings.Contains(lower, "seedream") || strings.Contains(lower, "seedance") || strings.Contains(lower, "doubao") || strings.Contains(lower, "jimeng"):
		return "Bytedance"
	case strings.Contains(lower, "kling"):
		return "Kuaishou"
	case strings.Contains(lower, "vidu"):
		return "Shengshu"
	case strings.Contains(lower, "flux"):
		return "Black Forest Labs"
	case strings.Contains(lower, "midjourney") || strings.Contains(lower, "niji"):
		return "Midjourney"
	case strings.Contains(lower, "ideogram"):
		return "Ideogram"
	case strings.Contains(lower, "suno") || strings.Contains(lower, "chirp"):
		return "Suno"
	case strings.Contains(lower, "runway") || strings.Contains(lower, "gen-4") || strings.Contains(lower, "gen4"):
		return "Runway"
	case strings.Contains(lower, "luma") || strings.Contains(lower, "ray-2"):
		return "Luma"
	case strings.Contains(lower, "minimax") || strings.Contains(lower, "hailuo"):
		return "MiniMax"
	case strings.Contains(lower, "glm") || strings.Contains(lower, "cogview") || strings.Contains(lower, "cogvideo"):
		return "Zhipu"
	case strings.Contains(lower, "kimi") || strings.Contains(lower, "moonshot"):
		return "Moonshot"
	case strings.Contains(lower, "mimo"):
		return "Xiaomi"
	case ownedBy != "" && ownedBy != "system" && ownedBy != "custom":
		return ownedBy
	default:
		return "Custom"
	}
}

func openAIModels(root string, list []any) []map[string]any {
	models := []map[string]any{}
	for _, model := range discoveredModels(root, list) {
		models = append(models, map[string]any{
			"id": model.ID, "name": model.Name, "shortName": model.ShortName, "supported": true,
			"category": model.Category, "isVision": model.IsVision, "isMultimodal": model.IsMulti,
			"isThinking": model.IsThinking, "isImage": model.IsImage, "isVideo": model.IsVideo,
			"isAudio": model.IsAudio, "isCustom": model.IsCustom, "owned_by": model.OwnedBy,
		})
	}
	return models
}

func modelID(item any) string {
	switch typed := item.(type) {
	case string:
		return typed
	case map[string]any:
		return firstTextValue(typed["id"], typed["name"])
	default:
		return ""
	}
}

func allowCustomBase(cfg config.Config) bool {
	return !cfg.Production() || cfg.Environment("ALLOW_CUSTOM_BASE_URL") == "true"
}

func validCatalogProbeBase(base string) bool {
	u, err := url.Parse(base)
	return err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http") &&
		u.User == nil && !strings.ContainsAny(base, "?#")
}

func originBoundCatalogClient(client *http.Client) *http.Client {
	if client == nil {
		client = network.SafeClient()
	}
	bound := *client
	bound.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		origin := via[0].URL
		if next.URL.Scheme != origin.Scheme || !strings.EqualFold(next.URL.Host, origin.Host) || len(via) >= 3 {
			return http.ErrUseLastResponse
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(next, via)
		}
		return nil
	}
	return &bound
}

func publicHTTPGateway(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	return !network.PrivateIP(parsed.Hostname()) && strings.Count(parsed.Hostname(), ".") == 3
}

func requestTextProtocol(payload map[string]any) (string, bool) {
	value, exists := payload["textProtocol"]
	if !exists {
		return "", true
	}
	protocol, ok := value.(string)
	if !ok {
		return "", false
	}
	switch protocol {
	case "", "auto", "openai", "gemini", "anthropic":
		return protocol, true
	default:
		return "", false
	}
}

func catalogNativeProtocol(payload map[string]any, base string) string {
	for _, field := range []string{"catalogProtocol", "providerType", "provider", "textProtocol"} {
		value, _ := payload[field].(string)
		switch value {
		case "gemini", "anthropic":
			return value
		case "openai":
			return ""
		}
	}
	return gateway.NativeCatalogProtocol(base)
}

func isErrorCodeToken(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

func upstreamErrorDetail(data map[string]any, status int) (string, string) {
	errCode := firstTextValue(data["code"])
	errMsg := firstTextValue(data["message"])
	switch typed := data["error"].(type) {
	case map[string]any:
		errCode = firstTextValue(typed["code"], errCode)
		errMsg = firstTextValue(typed["message"], errMsg)
	case string:
		// 兼容将错误码直接放在顶层 string error 中的网关（如 {"error":"authentication_unavailable","message":"..."}）
		trimmed := strings.TrimSpace(typed)
		if errCode == "" && isErrorCodeToken(trimmed) {
			errCode = trimmed
		}
		if errMsg == "" {
			errMsg = trimmed
		}
	}
	if errMsg == "" {
		errMsg = "HTTP " + strconv.Itoa(status)
	}
	return errCode, errMsg
}

// parseCustomCatalogPath 验证可选的模型目录路径，并在路径等于当前协议默认值时返回空以保留默认回退行为。
func parseCustomCatalogPath(payload map[string]any, nativeProtocol string, isDashScope bool) (string, bool) {
	raw, exists := payload["catalogPath"]
	if !exists || raw == nil {
		return "", true
	}
	str, ok := raw.(string)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimSpace(str)
	if trimmed == "" {
		return "", true
	}
	if strings.HasPrefix(trimmed, "//") || strings.Contains(trimmed, "://") || strings.ContainsAny(trimmed, "\\?#@") {
		return "", false
	}
	for _, r := range trimmed {
		if r <= ' ' || r == 0x7f {
			return "", false
		}
	}
	normalized := "/" + strings.TrimLeft(trimmed, "/")
	if strings.Contains(normalized, "//") {
		return "", false
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == "." || seg == ".." {
			return "", false
		}
	}
	if len(normalized) > 1 {
		normalized = strings.TrimRight(normalized, "/")
	}
	switch nativeProtocol {
	case "gemini":
		if normalized == "/v1beta/models" {
			return "", true
		}
	case "anthropic":
		if normalized == "/v1/models" {
			return "", true
		}
	default:
		if normalized == "/v1/models" || (isDashScope && normalized == "/compatible-mode/v1/models") {
			return "", true
		}
	}
	return normalized, true
}

func resolveCustomCatalogURL(base, customPath string) (string, bool) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(base), "/"))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", false
	}
	origScheme, origHost := parsed.Scheme, parsed.Host
	root := strings.TrimSuffix(strings.TrimRight(parsed.Path, "/"), "/models")
	if strings.HasSuffix(root, "/v1") && (customPath == "/v1" || strings.HasPrefix(customPath, "/v1/")) {
		root = strings.TrimSuffix(root, "/v1")
	} else if strings.HasSuffix(root, "/v1beta") && (customPath == "/v1beta" || strings.HasPrefix(customPath, "/v1beta/")) {
		root = strings.TrimSuffix(root, "/v1beta")
	}
	if strings.HasSuffix(root, customPath) {
		parsed.Path = root
	} else {
		parsed.Path = root + customPath
	}
	resolved := parsed.String()
	check, err := url.Parse(resolved)
	if err != nil || check.Scheme != origScheme || check.Host != origHost || check.User != nil || check.RawQuery != "" || check.Fragment != "" {
		return "", false
	}
	return resolved, true
}

func readNativeCatalog(ctx context.Context, client *http.Client, base, customPath, key, protocol string) ([]any, int, string, string) {
	var parsed *url.URL
	if customPath != "" {
		resolved, ok := resolveCustomCatalogURL(base, customPath)
		if !ok {
			return nil, http.StatusBadRequest, "", "模型目录地址无效"
		}
		var err error
		parsed, err = url.Parse(resolved)
		if err != nil {
			return nil, http.StatusBadRequest, "", "模型目录地址无效"
		}
	} else {
		var err error
		parsed, err = url.Parse(strings.TrimRight(base, "/"))
		if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
			return nil, http.StatusBadRequest, "", "模型目录地址无效"
		}
		root := strings.TrimRight(parsed.Path, "/")
		if strings.HasSuffix(root, "/models") {
			root = strings.TrimSuffix(root, "/models")
		}
		if protocol == "gemini" {
			root = strings.TrimSuffix(root, "/v1")
			if !strings.HasSuffix(root, "/v1beta") {
				root += "/v1beta"
			}
		} else if !strings.HasSuffix(root, "/v1") {
			root += "/v1"
		}
		parsed.Path = root + "/models"
	}
	requestCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("原生模型目录不允许重定向") }
	list := []any{}
	seenPages := map[string]bool{}
	page := ""
	for count := 0; count < 20; count++ {
		query := url.Values{}
		if page != "" {
			if protocol == "gemini" {
				query.Set("pageToken", page)
			} else {
				query.Set("after_id", page)
			}
		}
		parsed.RawQuery = query.Encode()
		request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, parsed.String(), nil)
		if err != nil {
			return nil, 0, "", "模型目录请求构造失败"
		}
		if protocol == "gemini" {
			request.Header.Set("x-goog-api-key", key)
		} else {
			request.Header.Set("x-api-key", key)
			request.Header.Set("anthropic-version", "2023-06-01")
		}
		response, err := copyClient.Do(request)
		if err != nil {
			return nil, 0, "", "原生模型目录连接失败"
		}
		raw, readErr := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
		response.Body.Close()
		var data map[string]any
		if readErr != nil || len(raw) > 4<<20 || json.Unmarshal(raw, &data) != nil {
			return nil, response.StatusCode, "", "原生模型目录返回无效或过大的响应"
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			errCode, _ := upstreamErrorDetail(data, response.StatusCode)
			return nil, response.StatusCode, errCode, "原生模型目录请求失败；请检查该渠道是否支持所选原生接口及密钥权限"
		}
		field := "data"
		if protocol == "gemini" {
			field = "models"
		}
		items, ok := data[field].([]any)
		if !ok {
			return nil, http.StatusBadGateway, "", "原生模型目录响应格式不兼容"
		}
		for _, item := range items {
			object, _ := item.(map[string]any)
			id := firstTextValue(object["id"])
			if protocol == "gemini" {
				id = strings.TrimPrefix(firstTextValue(object["name"]), "models/")
			}
			if id != "" {
				list = append(list, map[string]any{"id": id, "name": firstTextValue(object["displayName"], object["display_name"], id)})
			}
		}
		if protocol == "gemini" {
			page = firstTextValue(data["nextPageToken"])
		} else {
			page = ""
			if data["has_more"] == true {
				page = firstTextValue(data["last_id"])
			}
		}
		if page == "" {
			return list, http.StatusOK, "", ""
		}
		if seenPages[page] {
			return nil, http.StatusBadGateway, "", "原生模型目录分页未前进"
		}
		seenPages[page] = true
	}
	return nil, http.StatusBadGateway, "", "原生模型目录分页超过限制，请缩小目录或手动添加模型"
}
