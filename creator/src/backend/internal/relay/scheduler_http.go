package relay

import (
	"context"
	"net/http"
	"strings"

	requestcontext "beike.local/cloud/src/backend/internal/common/context"
	"beike.local/cloud/src/backend/internal/httpx"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// ExtractRouteRequestFromHTTP 从标准 HTTP 请求和上下文提取模型路由请求基础信息。
func ExtractRouteRequestFromHTTP(r *http.Request, modality, rawModel, customBase, customKey, customProto string) relaydomain.RouteRequest {
	if r == nil {
		return ExtractRouteRequest(nil, nil, modality, rawModel, customBase, customKey, customProto)
	}
	return ExtractRouteRequest(r.Context(), r.Header, modality, rawModel, customBase, customKey, customProto)
}

func ExtractRouteRequest(ctx context.Context, headers http.Header, modality, rawModel, customBase, customKey, customProto string) relaydomain.RouteRequest {
	req := relaydomain.RouteRequest{
		Modality:       modality,
		RawModel:       rawModel,
		CustomBaseURL:  strings.TrimSpace(customBase),
		CustomAPIKey:   strings.TrimSpace(customKey),
		CustomProtocol: strings.TrimSpace(customProto),
	}
	if ctx != nil {
		req.UserID = httpx.UserIDFrom(ctx)
		req.ClientIP = requestcontext.ClientIP(ctx)
		req.Endpoint = stripEndpointQuery(requestcontext.RequestPath(ctx))
		if req.CustomBaseURL == "" {
			req.CustomBaseURL = strings.TrimSpace(headers.Get("x-custom-base-url"))
		}
		if req.CustomAPIKey == "" {
			req.CustomAPIKey = strings.TrimSpace(headers.Get("x-custom-api-key"))
		}
		if req.CustomProtocol == "" {
			req.CustomProtocol = strings.TrimSpace(headers.Get("x-custom-protocol"))
		}
		req.RelayMode = strings.ToLower(strings.TrimSpace(headers.Get("x-relay-mode")))
		req.SubmissionID = strings.TrimSpace(headers.Get("x-idempotency-key"))
		if req.CustomAPIKey == "" {
			if token := httpx.HeaderToken(headers); isPlatformKeyString(token) {
				req.CustomAPIKey = token
			}
		}
	}
	return req
}
