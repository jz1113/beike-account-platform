// Package gateway adapts vendor generation protocols.
package gateway

import (
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	"beike.local/cloud/src/backend/internal/platform/network"
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type modelHTTPKey struct{}

// WithModelHTTP binds a client to this operation and its child requests.
func WithModelHTTP(ctx context.Context, client *http.Client) context.Context {
	return context.WithValue(ctx, modelHTTPKey{}, client)
}

func ModelHTTP(ctx context.Context) *http.Client {
	if client, ok := ctx.Value(modelHTTPKey{}).(*http.Client); ok && client != nil {
		return client
	}
	return network.SafeClient()
}

func PostModel(ctx context.Context, method, endpoint, apiKey string, payload any, timeout time.Duration) (int, []byte, error) {
	return PostModelHeaders(ctx, method, endpoint, apiKey, payload, timeout, nil)
}

func PostModelHeaders(ctx context.Context, method, endpoint, apiKey string, payload any, timeout time.Duration, headers map[string]string) (int, []byte, error) {
	return postModelHeaders(ctx, AuthenticatedModelClient(ModelHTTP(ctx)), method, endpoint, apiKey, payload, timeout, headers)
}

// CallModelQueue pins authenticated submits and polls to the selected queue endpoint.
func CallModelQueue(ctx context.Context, method, endpoint string, payload any, timeout time.Duration, headers map[string]string) (int, []byte, error) {
	return postModelHeaders(ctx, ModelQueueClient(ctx), method, endpoint, "", payload, timeout, headers)
}

func ModelQueueClient(ctx context.Context) *http.Client {
	client := *ModelHTTP(ctx)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}

func postModelHeaders(ctx context.Context, client *http.Client, method, endpoint, apiKey string, payload any, timeout time.Duration, headers map[string]string) (int, []byte, error) {
	return catalogclient.NewModelHTTP(client, catalogclient.DefaultModelResponseLimit).Call(ctx, method, endpoint, apiKey, payload, timeout, headers)
}

var modelAliases = catalogclient.Catalog().SubmissionAliases

var imageModelIDs = catalogclient.ModelIDs("image")
var videoModelIDs = catalogclient.ModelIDs("video")

func IsApprovedImage(id string) bool { return approvedModel(id, imageModelIDs) }

func IsApprovedVideo(id string) bool { return approvedModel(id, videoModelIDs) }

func approvedModel(id string, ids []string) bool {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return false
	}
	known := map[string]struct{}{}
	for _, item := range ids {
		known[strings.ToLower(item)] = struct{}{}
	}
	if _, ok := known[strings.ToLower(trimmed)]; ok {
		return true
	}
	if alias, ok := modelAliases[strings.ToLower(trimmed)]; ok {
		_, approved := known[strings.ToLower(alias)]
		return approved
	}
	slash := strings.LastIndex(trimmed, "/")
	stripped := trimmed
	if slash >= 0 {
		stripped = trimmed[slash+1:]
	}
	canonical := stripped
	if alias, ok := modelAliases[stripped]; ok {
		canonical = alias
	} else if alias, ok := modelAliases[strings.ToLower(stripped)]; ok {
		canonical = alias
	}
	_, ok := known[strings.ToLower(canonical)]
	return ok
}

// CanTryAnotherEndpoint reports whether a failed submit may try the next
// endpoint. Timeouts, 5xx and missing task ids must not submit again.
func CanTryAnotherEndpoint(status int) bool {
	return status == 404 || status == 405 || status == 415
}

// IsDashScopeGateway reports hosts that speak the Qianwen / DashScope native API.
func IsDashScopeGateway(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return false
	}
	if host == "open-api-create.qianwen.com" || strings.HasSuffix(host, ".open-api-create.qianwen.com") {
		return true
	}
	if host == "qianwenaiapi.com" || strings.HasSuffix(host, ".qianwenaiapi.com") || strings.HasSuffix(host, ".maas.aliyuncs.com") {
		return true
	}
	return strings.Contains(host, "dashscope") && (host == "aliyuncs.com" || strings.HasSuffix(host, ".aliyuncs.com"))
}

// ChatCompletionsURL is the OpenAI-compatible chat endpoint for a provider base URL.
// DashScope hosts use /compatible-mode/v1 unless that prefix is already present.
func ChatCompletionsURL(base string) string {
	return openAICompatibleRoot(base) + "/chat/completions"
}

// ModelsURL is the OpenAI-compatible model catalog endpoint for a provider base URL.
func ModelsURL(base string) string {
	if IsMetasoBase(base) {
		return metasoOrigin + MetasoCatalogPath
	}
	return openAICompatibleRoot(base) + "/models"
}

// DashScopeRoot strips compatible-mode and /api/v1 suffixes so native image paths can be appended.
func DashScopeRoot(base string) string {
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	lower := strings.ToLower(root)
	for _, suffix := range []string{"/compatible-mode", "/api"} {
		if strings.HasSuffix(lower, suffix) {
			root = strings.TrimRight(root[:len(root)-len(suffix)], "/")
			lower = strings.ToLower(root)
		}
	}
	return root
}

func openAICompatibleRoot(base string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(base), "/")
	for _, suffix := range []string{"/chat/completions", "/models"} {
		if strings.HasSuffix(strings.ToLower(trimmed), suffix) {
			trimmed = trimmed[:len(trimmed)-len(suffix)]
			break
		}
	}
	lower := strings.ToLower(trimmed)
	if strings.HasSuffix(lower, "/compatible-mode/v1") {
		return trimmed
	}
	if IsDashScopeGateway(trimmed) {
		return DashScopeRoot(trimmed) + "/compatible-mode/v1"
	}
	for _, suffix := range []string{"/v1", "/v1beta", "/api/v3", "/paas/v4"} {
		if strings.HasSuffix(lower, suffix) {
			return trimmed
		}
	}
	return trimmed + "/v1"
}

func NormalizeGatewayBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimRight(trimmed, "/")
	if len(trimmed) >= 3 && strings.EqualFold(trimmed[len(trimmed)-3:], "/v1") {
		trimmed = trimmed[:len(trimmed)-3]
	}
	return trimmed
}
