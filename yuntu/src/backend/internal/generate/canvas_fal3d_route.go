package generate

import (
	"context"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/submission"
	"beike.local/cloud/src/backend/internal/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func resolveFal3DRelay(ctx context.Context, cfg config.Config, header http.Header, input specializedInput) (relaydomain.ResolvedRoute, string, string, int, string) {
	key := strings.TrimSpace(input.CustomAPIKey)
	if key == "" {
		key = strings.TrimSpace(header.Get("x-custom-api-key"))
	}
	clientBase := strings.TrimSpace(input.CustomBaseURL)
	if clientBase == "" {
		clientBase = strings.TrimSpace(header.Get("x-custom-base-url"))
	}
	if clientBase != "" {
		if msg := unsafeCanvasGateway(cfg, header, map[string]any{"customBaseUrl": clientBase}); msg != "" {
			return relaydomain.ResolvedRoute{}, "", "", http.StatusBadRequest, msg
		}
	}
	defaults := strings.TrimSpace(cfg.Environment("FAL_BASE_URL"))
	if defaults == "" {
		defaults = cfg.GatewayURL()
	}
	subID := strings.TrimSpace(header.Get("x-idempotency-key"))
	if subID != "" {
		subID = "f3d:" + subID
	}
	request := relay.ExtractRouteRequest(ctx, header, "image", "fal-3d", clientBase, key, "")
	route, routeStatus, routeBody := resolvePreparedGenerateRoute(ctx, cfg, request, subID, 1)
	if routeStatus != 0 {
		msg, _ := routeBody["error"].(string)
		if msg == "" || routeBody["code"] == "NO_ACTIVE_KEY" || routeBody["missingConfig"] != nil {
			msg = "请先配置 Fal / 3D 生成渠道的 API Key"
			routeStatus = http.StatusServiceUnavailable
		}
		return relaydomain.ResolvedRoute{}, "", "", routeStatus, msg
	}
	base := route.BaseURL
	if base == "" {
		base = defaults
	}
	if clientBase == "" && strings.TrimSpace(cfg.Environment("FAL_BASE_URL")) != "" && route.Mode != "platform" {
		base = defaults
	}
	return route, gateway.FalQueuePrefix(base), route.APIKey, 0, ""
}

func fal3DBinding(workspace, operation, prefix, key, mode string) string {
	if mode == "platform" {
		return "platform"
	}
	return "byok:" + submission.Hash([]string{workspace, operation, prefix, key})
}

// Use only a reservation tied to the saved operation, or the original BYOK
// credentials. Polling must never invoke a scheduler that can reserve funds.
func fal3DPollRoute(cfg config.Config, r *http.Request, task string, receipt map[string]any) (relaydomain.ResolvedRoute, string, string, bool) {
	var empty relaydomain.ResolvedRoute
	op := r.URL.Query().Get("operationKey")
	binding := gateway.FirstString(receipt, submission.PrivateRouteBinding)
	route, err := relay.CheckedPinnedRoute(r.Context(), cfg, "f3d:"+op, task, "")
	if err != nil {
		return empty, "", "", false
	}
	if route.Mode == "platform" {
		if route.Modality != "image" || !strings.EqualFold(route.CanonicalModel, "fal-3d") ||
			(binding != "" && binding != "platform") || route.PinnedQuery == "" || route.PinnedQuery != gateway.FirstString(receipt, "statusUrl") {
			return empty, "", "", false
		}
		return route, gateway.FalQueuePrefix(route.BaseURL), route.APIKey, true
	}
	if !strings.HasPrefix(binding, "byok:") {
		return empty, "", "", false
	}
	base := strings.TrimSpace(r.Header.Get("x-custom-base-url"))
	if base == "" {
		base = strings.TrimSpace(cfg.Environment("FAL_BASE_URL"))
		if base == "" {
			base = ImageDefaultBase(cfg)
		}
	}
	key := strings.TrimSpace(r.Header.Get("x-custom-api-key"))
	if key == "" || unsafeCanvasGateway(cfg, r.Header, nil) != "" {
		return empty, "", "", false
	}
	prefix := gateway.FalQueuePrefix(gateway.NormalizeGatewayBaseURL(base))
	if binding != fal3DBinding(httpx.WorkspaceFrom(r), op, prefix, key, "byok") {
		return empty, "", "", false
	}
	return empty, prefix, key, true
}

func markFal3DUnknown(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute) {
	if err := relay.MarkProviderUnknown(ctx, cfg, route); err != nil {
		logging.From(ctx).ErrorContext(ctx, "generate.fal_3d_reconciliation_pending", "reservation_id", route.ReservationID)
	}
}
