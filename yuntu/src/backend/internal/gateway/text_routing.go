package gateway

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

type textProtocolKey struct{}
type textEndpointKey struct{}

func ResolveTextProtocol(model, explicit string) string {
	p := strings.ToLower(strings.TrimSpace(explicit))
	if p != "" && p != "auto" {
		return p
	}
	m := strings.ToLower(strings.TrimSpace(model))
	if IsGeminiWireModel(m) {
		return "gemini"
	}
	if strings.HasPrefix(m, "claude-") {
		return "anthropic"
	}
	return "openai"
}

// Explicit model settings take priority. Gemini and Claude then retain their native transport.
func ResolveTextProtocolForBase(model, explicit, base string) string {
	p := strings.ToLower(strings.TrimSpace(explicit))
	if p != "" && p != "auto" {
		return p
	}
	if inferred := ResolveTextProtocol(model, explicit); inferred != "openai" {
		return inferred
	}
	if inferred := textProtocolFromBase(base); inferred != "" {
		return inferred
	}
	return ResolveTextProtocol(model, explicit)
}

// TextTransportProtocol selects the upstream wire format before dispatch.
// A compatibility provider opts in through its binding or endpoint.
func TextTransportProtocol(ctx context.Context, model, protocol, base, override string) string {
	protocol = ResolveTextProtocolForBase(model, protocol, base)
	if protocol != "openai" {
		return protocol
	}
	switch TextAPIFormat(ctx) {
	case "openai-responses":
		return "openai-responses"
	case "chat-completions", "chat_completions":
		return "openai"
	}
	if strings.HasPrefix(model, openAIResponsesPrefix) {
		return "openai-responses"
	}
	if override == "" {
		override = TextEndpoint(ctx)
	}
	if override != "" {
		switch textEndpointSuffix(override) {
		case "/responses":
			return "openai-responses"
		default:
			return "openai"
		}
	}
	switch textEndpointSuffix(base) {
	case "/responses":
		return "openai-responses"
	case "/chat/completions":
		return "openai"
	}
	if u, err := url.Parse(base); err == nil {
		switch strings.ToLower(u.Hostname()) {
		case openAIOfficialHost:
			return "openai-responses"
		case grokOfficialHost:
			id := StripCatalogModelPrefix(model)
			if id == "grok-4.7" || strings.HasPrefix(id, "grok-4.7-") {
				return "openai-responses"
			}
		case deepSeekOfficialHost:
			if SupportsDeepSeekOfficialModel(StripCatalogModelPrefix(model)) {
				return "openai-responses"
			}
		}
	}
	return "openai"
}

func textEndpointSuffix(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil {
		path := strings.ToLower(strings.TrimRight(u.Path, "/"))
		for _, suffix := range []string{"/responses", "/chat/completions"} {
			if strings.HasSuffix(path, suffix) {
				return suffix
			}
		}
	}
	return ""
}

func textProtocolFromBase(base string) string {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	path := strings.ToLower(strings.TrimRight(u.Path, "/"))
	switch {
	case host == anthropicOfficialHost || strings.HasSuffix(path, "/messages"):
		return "anthropic"
	case isGeminiAPIHost(host) || strings.Contains(path, "/generatecontent"):
		return "gemini"
	case host == openAIOfficialHost || host == deepSeekOfficialHost || host == "api.siliconflow.cn" ||
		isComflyTextHost(host) ||
		host == "dashscope.aliyuncs.com" || strings.HasSuffix(host, ".qianwenaiapi.com") ||
		strings.Contains(path, "/chat/completions") || strings.Contains(path, "/compatible-mode/"):
		return "openai"
	default:
		return ""
	}
}

// ResolveEndpointOverride 将通道或模型绑定的相对/绝对端点重写解析为完整请求 URL。
func ResolveEndpointOverride(baseURL, override string) string {
	trimmed := strings.TrimSpace(override)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return trimmed
	}
	root := strings.TrimRight(NormalizeGatewayBaseURL(baseURL), "/")
	if root == "" {
		root = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
	if root == "" {
		return ""
	}
	return root + "/" + strings.TrimLeft(trimmed, "/")
}

func WithTextProtocol(ctx context.Context, protocol string) context.Context {
	return context.WithValue(ctx, textProtocolKey{}, protocol)
}

func WithTextEndpoint(ctx context.Context, endpoint string) context.Context {
	return context.WithValue(ctx, textEndpointKey{}, strings.TrimSpace(endpoint))
}

func TextEndpoint(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	endpoint, _ := ctx.Value(textEndpointKey{}).(string)
	return strings.TrimSpace(endpoint)
}

// WithTextRoute 将中转解析出的协议与端点重写统一写入上下文，兼容 openai-responses。
func WithTextRoute(ctx context.Context, protocol, endpointOverride string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	proto := strings.ToLower(strings.TrimSpace(protocol))
	if proto == "openai-responses" {
		ctx = WithTextProtocol(ctx, "openai")
		ctx = WithTextAPIFormat(ctx, "openai-responses")
	} else if proto != "" {
		ctx = WithTextProtocol(ctx, proto)
	}
	if strings.TrimSpace(endpointOverride) != "" {
		ctx = WithTextEndpoint(ctx, endpointOverride)
	}
	return ctx
}

func TextProtocol(ctx context.Context, model string) string {
	p, _ := ctx.Value(textProtocolKey{}).(string)
	return ResolveTextProtocol(model, p)
}

func TextProtocolForBase(ctx context.Context, model, base string) string {
	p, _ := ctx.Value(textProtocolKey{}).(string)
	return ResolveTextProtocolForBase(model, p, base)
}

func textEndpoint(base, model, protocol string, stream bool) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(base), "/"))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return "", errors.New("invalid text upstream base URL")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("text upstream base URL must not contain a query or fragment")
	}
	path := strings.TrimRight(u.Path, "/")
	switch protocol {
	case "gemini":
		if model == "" || strings.ContainsAny(model, "/?#\\") || strings.Contains(model, "..") {
			return "", errors.New("invalid Gemini model id")
		}
		if i := strings.Index(path, "/models/"); i >= 0 {
			path = path[:i]
		}
		if !strings.HasSuffix(path, "/v1") && !strings.HasSuffix(path, "/v1beta") {
			path += "/v1beta"
		}
		method := ":generateContent"
		if stream {
			method = ":streamGenerateContent"
			u.RawQuery = "alt=sse"
		}
		path += "/models/" + model + method
	case "anthropic":
		path = anthropicMessagesPath(path)
	default:
		u.Path, u.RawPath = path, ""
		if strings.HasSuffix(path, "/chat/completions") {
			return u.String(), nil
		}
		return ChatCompletionsURL(u.String()), nil
	}
	u.Path = path
	u.RawPath = ""
	return u.String(), nil
}

// anthropicMessagesPath accepts a domain, a versioned prefix, the official
// Messages endpoint, or a previously saved Chat Completions endpoint.
func anthropicMessagesPath(path string) string {
	for {
		next := path
		for _, suffix := range []string{"/chat/completions", "/messages", "/v1beta"} {
			next = strings.TrimSuffix(next, suffix)
		}
		if next == path {
			break
		}
		path = next
	}
	if !strings.HasSuffix(path, "/v1") {
		path += "/v1"
	}
	return path + "/messages"
}
