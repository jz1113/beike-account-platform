package relay

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"errors"
	"net/http"
	"strings"

	requestcontext "beike.local/cloud/src/backend/internal/common/context"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	"beike.local/cloud/src/backend/internal/platform/network"
)

// RouteError 为可映射到明确 HTTP 状态码与客户端引导参数的调度错误。
type RouteError struct {
	Status        int
	Message       string
	MediaRecordID string
	MissingConfig string
	Code          string
}

func (e *RouteError) Error() string { return e.Message }

func isPlatformKeyString(key string) bool {
	trimmed := strings.TrimSpace(key)
	// 分段拼接前缀识别 sk-bk- 平台 Key。
	return strings.HasPrefix(trimmed, "sk-"+"bk-")
}

// ResolveRoute 统一裁决 BYOK 直连或平台算力渠道池调度 + 预扣事务（绝不再回退 .env 环境变量）。
func ResolveRoute(ctx context.Context, cfg config.Config, req relaydomain.RouteRequest) (relaydomain.ResolvedRoute, error) {
	rawModel, hadCloudPrefix := StripCloudRoutePrefix(req.RawModel)
	req.RawModel = rawModel
	if hadCloudPrefix && req.RelayMode == "" {
		req.RelayMode = "platform_only"
	}
	if ctx != nil {
		if req.ClientIP == "" {
			req.ClientIP = requestcontext.ClientIP(ctx)
		}
		if req.Endpoint == "" {
			req.Endpoint = stripEndpointQuery(requestcontext.RequestPath(ctx))
		}
	}

	canonical, resolvedMod := CanonicalizeModelID(cfg.Root, rawModel, req.Modality)
	if canonical == "" {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusBadRequest, Message: "模型名称不能为空"}
	}
	if catalogclient.IsRetiredModel(rawModel) || catalogclient.IsRetiredModel(canonical) {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusBadRequest, Code: "MODEL_RETIRED", Message: "该模型已下线，请选择其他模型"}
	}
	modality := NormalizeModality(req.Modality)
	if modality == "" {
		modality = resolvedMod
	}

	rawKey := strings.TrimSpace(req.CustomAPIKey)
	hasPlatformBearer := isPlatformKeyString(rawKey)
	hasBYOK := rawKey != "" && !hasPlatformBearer

	usePlatform := false
	switch req.RelayMode {
	case "platform_only":
		usePlatform = true
	case "byok_only":
		usePlatform = false
	default:
		if hasPlatformBearer {
			usePlatform = true
		} else if hasBYOK {
			if req.RelayMode == "platform_first" && req.UserID != "" {
				// 若用户配置为统一接入优先且已绑定有效 Key，优先走平台；仅无绑定时再考虑自有 Key。
				if userHasBoundActiveKey(ctx, cfg, req.UserID) {
					usePlatform = true
				}
			}
		} else if req.UserID != "" {
			usePlatform = true
		}
	}

	if !usePlatform {
		if !hasBYOK {
			msg := "未配置算力接入凭证。请前往「设置 → API 接入」输入专属平台 Key 或配置您的自有 API Key。"
			if req.RelayMode == "byok_only" {
				msg = "当前选择了自有接入渠道，但尚未配置对应的自有 API Key，请前往「设置」补充或切换至「云图」渠道。"
			}
			return relaydomain.ResolvedRoute{}, &RouteError{
				Status:        http.StatusBadRequest,
				Message:       msg,
				MissingConfig: "apiKey",
			}
		}
		base, err := validateBYOKBaseURL(cfg, canonical, req.CustomBaseURL, req.AllowInsecure)
		if err != nil {
			return relaydomain.ResolvedRoute{}, err
		}
		proto := strings.ToLower(strings.TrimSpace(req.CustomProtocol))
		return relaydomain.ResolvedRoute{
			Mode:           "byok",
			UserID:         req.UserID,
			CanonicalModel: canonical,
			UpstreamModel:  rawModel,
			Modality:       modality,
			Protocol:       proto,
			BaseURL:        base,
			APIKey:         rawKey,
		}, nil
	}

	store, err := openRelayStore(cfg)
	if err != nil {
		return relaydomain.ResolvedRoute{}, &RouteError{Status: http.StatusInternalServerError, Message: "算力调度数据库尚未就绪，请稍后重试"}
	}
	defer store.close()

	route, err := reservePlatformRoute(ctx, store, cfg, req, canonical, modality, rawKey)
	if err != nil && hasBYOK && req.RelayMode == "platform_first" {
		// 统一接入优先模式下如果平台侧暂时没有绑定/余额不足，回退到用户已配好的自有 Key
		var re *RouteError
		if errors.As(err, &re) && (re.Code == "NO_ACTIVE_KEY" || re.Code == "INSUFFICIENT_POINTS") {
			base, bErr := validateBYOKBaseURL(cfg, canonical, req.CustomBaseURL, req.AllowInsecure)
			if bErr == nil {
				return relaydomain.ResolvedRoute{
					Mode:           "byok",
					UserID:         req.UserID,
					CanonicalModel: canonical,
					UpstreamModel:  rawModel,
					Modality:       modality,
					Protocol:       strings.ToLower(strings.TrimSpace(req.CustomProtocol)),
					BaseURL:        base,
					APIKey:         rawKey,
				}, nil
			}
		}
	}
	return route, err
}

func validateBYOKBaseURL(cfg config.Config, canonicalModel, customBase string, allowInsecure bool) (string, error) {
	if gateway.UsesDeepSeekBYOKDefault(canonicalModel) {
		if customBase != "" {
			norm := gateway.NormalizeGatewayBaseURL(customBase)
			if norm != "" && norm != gateway.DeepSeekOfficialBaseURL && cfg.Production() {
				return "", &RouteError{Status: http.StatusBadRequest, Message: "DeepSeek 官方模型仅允许官方接口地址", Code: "gateway_base_url"}
			}
		}
		if customBase == "" {
			return gateway.DeepSeekOfficialBaseURL, nil
		}
	}
	base := strings.TrimSpace(customBase)
	if base == "" {
		return "", &RouteError{
			Status:        http.StatusBadRequest,
			Message:       "使用自有 API Key 时请填写服务商接口地址（Base URL）",
			MissingConfig: "baseUrl",
		}
	}
	if cfg.Production() {
		safe := network.SafeURL(base)
		if !safe && !(allowInsecure && isPublicHTTP(base)) {
			return "", &RouteError{
				Status:  http.StatusBadRequest,
				Message: "当前接口地址不符合安全规范（需为公网 HTTPS 地址）",
				Code:    "gateway_base_url",
			}
		}
	}
	norm := gateway.NormalizeGatewayBaseURL(base)
	if norm == "" {
		norm = strings.TrimRight(base, "/")
	}
	return norm, nil
}

func isPublicHTTP(raw string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "http://") && network.SafeURL("https://"+strings.TrimPrefix(strings.TrimPrefix(raw, "http://"), "HTTP://"))
}
