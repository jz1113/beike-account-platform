package generate

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/relay"
)

func resolvePreparedGenerateRoute(ctx context.Context, cfg config.Config, req relaydomain.RouteRequest, submissionID string, estimatedUnits float64) (relaydomain.ResolvedRoute, int, map[string]any) {
	if strings.TrimSpace(submissionID) != "" {
		req.SubmissionID = strings.TrimSpace(submissionID)
	}
	req.EstimatedUnits = estimatedUnits

	// A non-platform BYOK key alone keeps the existing default gateway.
	if strings.TrimSpace(req.CustomAPIKey) != "" && !strings.HasPrefix(strings.TrimSpace(req.CustomAPIKey), "sk-"+"bk-") && strings.TrimSpace(req.CustomBaseURL) == "" && !gateway.IsDeepSeekOfficialModel(strings.TrimSpace(req.RawModel)) {
		req.CustomBaseURL = ImageDefaultBase(cfg)
	}

	resolved, err := relay.ResolveRoute(ctx, cfg, req)
	if err != nil {
		if re, ok := err.(*relay.RouteError); ok && re.Status >= 400 {
			body := map[string]any{"success": false, "error": re.Message}
			if re.Code != "" {
				body["code"] = re.Code
			}
			if re.Code == "MODEL_RETIRED" && (req.Modality == "image" || req.Modality == "video") {
				body["submitted"], body["submissionRejected"], body["retryable"] = false, true, false
			}
			if re.MediaRecordID != "" {
				body["recordId"] = re.MediaRecordID
			}
			if re.MissingConfig != "" {
				body["missingConfig"] = re.MissingConfig
			}
			return relaydomain.ResolvedRoute{}, re.Status, body
		}
		return relaydomain.ResolvedRoute{}, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()}
	}
	return resolved, 0, nil
}

func rawRouteForHeaders(ctx context.Context, headers http.Header, modality, model string, payload map[string]json.RawMessage) relaydomain.RouteRequest {
	customBase := gateway.RawString(payload, "customBaseUrl")
	customKey := gateway.RawString(payload, "customApiKey")
	customProto := imageProtocolName(payload, "")
	if customProto == "" {
		customProto = gateway.RawString(payload, "textProtocol")
	}
	req := relay.ExtractRouteRequest(ctx, headers, modality, model, customBase, customKey, customProto)
	req.AllowInsecure = gateway.RawString(payload, "apiFormat") == "openai-responses" && gateway.RawBool(payload, "allowInsecureHttp")
	return req
}

func StringField(payload map[string]any, key string) string {
	value, _ := payload[key].(string)
	return value
}

func resolveAnyPayloadRoute(
	cfg config.Config,
	ctx context.Context,
	headers http.Header,
	modality, model string,
	payload map[string]any,
	submissionID string,
	estimatedUnits float64,
) (relaydomain.ResolvedRoute, int, map[string]any) {
	customBase := strings.TrimSpace(StringField(payload, "customBaseUrl"))
	customKey := strings.TrimSpace(StringField(payload, "customApiKey"))
	customProto := strings.TrimSpace(StringField(payload, "customProtocol"))
	if customProto == "" {
		customProto = strings.TrimSpace(StringField(payload, "textProtocol"))
	}
	allowHTTP, _ := payload["allowInsecureHttp"].(bool)
	allowInsecure := StringField(payload, "apiFormat") == "openai-responses" && allowHTTP
	req := relay.ExtractRouteRequest(ctx, headers, modality, model, customBase, customKey, customProto)
	req.AllowInsecure = allowInsecure
	return resolvePreparedGenerateRoute(ctx, cfg, req, submissionID, estimatedUnits)
}

func resolvePollRouteInput(ctx context.Context, cfg config.Config, input MediaInput, taskID string) (base, key, proto string, route relaydomain.ResolvedRoute) {
	if input.pollRoute != nil {
		if pinned := *input.pollRoute; pinned.Mode == "platform" {
			return pinned.BaseURL, pinned.APIKey, pinned.Protocol, pinned
		}
	} else if strings.TrimSpace(taskID) != "" {
		if pinned, ok := relay.ResolvePinnedRoute(ctx, cfg, "", taskID); ok {
			uid := httpx.UserIDFrom(ctx)
			if uid == "" || pinned.UserID == "" || uid == pinned.UserID {
				return pinned.BaseURL, pinned.APIKey, pinned.Protocol, pinned
			}
		}
	}
	clientBase := strings.TrimSpace(input.Header.Get("x-custom-base-url"))
	base = ImageDefaultBase(cfg)
	if clientBase != "" {
		base = gateway.NormalizeGatewayBaseURL(clientBase)
	}
	key = strings.TrimSpace(input.Header.Get("x-custom-api-key"))
	proto = strings.TrimSpace(input.Header.Get("x-custom-protocol"))
	return base, key, proto, relaydomain.ResolvedRoute{}
}

func settleRelayRoute(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute, success bool, data map[string]any, units float64, latencyMs int, errMsg string) {
	if route.Mode != "platform" || route.ReservationID == "" {
		return
	}
	relay.CompleteCall(ctx, cfg, route, *mediaSettlement(success, data, units, latencyMs, errMsg))
}

func mediaSettlement(success bool, data map[string]any, units float64, latencyMs int, errMsg string) *relaydomain.Settlement {
	inTok, outTok, _ := gatewaydomain.ExtractUsageTokens(data)
	return &relaydomain.Settlement{
		Success:          success,
		Usage:            data,
		ActualUnits:      units,
		PromptTokens:     inTok,
		CompletionTokens: outTok,
		LatencyMs:        latencyMs,
		ErrorMessage:     errMsg,
	}
}

func effectiveUpstreamModel(requested string, route relaydomain.ResolvedRoute) string {
	if route.Mode == "platform" && strings.TrimSpace(route.UpstreamModel) != "" {
		return route.UpstreamModel
	}
	return requested
}
