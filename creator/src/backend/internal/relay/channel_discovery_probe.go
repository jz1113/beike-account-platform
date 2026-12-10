package relay

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/network"
)

// ChannelDiscoveryProbeInput 描述无副作用探测上游可用模型的请求参数。
type ChannelDiscoveryProbeInput struct {
	ChannelID string   `json:"channelId,omitempty"`
	Name      string   `json:"name,omitempty"`
	Protocol  string   `json:"protocol,omitempty"`
	BaseURL   string   `json:"baseUrl,omitempty"`
	Keys      []string `json:"keys,omitempty"`
	DryRun    bool     `json:"dryRun,omitempty"`
}

func validateDiscoveryProbeBaseURL(cfg config.Config, raw string) (string, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(raw), "/")
	if baseURL == "" {
		return "", &apperrors.Error{
			Code:    apperrors.InvalidInput,
			Message: "请先填写接入地址 (Base URL)",
		}
	}
	if _, err := network.HTTPOrigin(baseURL); err != nil {
		return "", &apperrors.Error{
			Code:    apperrors.InvalidInput,
			Message: "渠道 Base URL 格式无效：" + err.Error(),
		}
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return "", &apperrors.Error{
			Code:    apperrors.InvalidInput,
			Message: "渠道 Base URL 不允许包含查询参数或锚点片段",
		}
	}
	if cfg.Production() && !network.SafeURL(baseURL) {
		return "", &apperrors.Error{
			Code:    apperrors.InvalidInput,
			Message: "生产模式下渠道 Base URL 必须为公网安全 HTTPS 地址",
		}
	}
	return baseURL, nil
}

// probeChannelModels 执行零副作用的上游可用模型探测：绝不落库渠道，也绝不回写余额快照。
func probeChannelModels(
	ctx context.Context,
	store relayStore,
	cfg config.Config,
	client *http.Client,
	pathChannelID string,
	in ChannelDiscoveryProbeInput,
) (ChannelDiscoveryResult, error) {
	targetChannelID := strings.TrimSpace(pathChannelID)
	if targetChannelID == "" || targetChannelID == "_probe" {
		targetChannelID = strings.TrimSpace(in.ChannelID)
	}
	if targetChannelID == "_probe" {
		targetChannelID = ""
	}

	var savedName, savedProto, savedBaseURL, savedKeysRef string
	if targetChannelID != "" && store.available() {
		var err error
		savedName, savedProto, savedBaseURL, savedKeysRef, err = store.discoveryChannel(ctx, targetChannelID)
		if errors.Is(err, errRelayNoRows) {
			return ChannelDiscoveryResult{}, &apperrors.Error{
				Code:    apperrors.NotFound,
				Message: "未找到指定算力渠道",
			}
		}
		if err != nil {
			return ChannelDiscoveryResult{}, &apperrors.Error{
				Code:    apperrors.Internal,
				Message: "读取算力渠道信息失败",
				Cause:   err,
			}
		}
	}

	chName := strings.TrimSpace(in.Name)
	if chName == "" {
		chName = strings.TrimSpace(savedName)
	}
	proto := strings.ToLower(strings.TrimSpace(in.Protocol))
	if proto == "" {
		proto = strings.ToLower(strings.TrimSpace(savedProto))
	}
	if proto == "" {
		proto = "openai"
	}

	rawBaseURL := strings.TrimSpace(in.BaseURL)
	if rawBaseURL == "" {
		rawBaseURL = strings.TrimSpace(savedBaseURL)
	}
	baseURL, err := validateDiscoveryProbeBaseURL(cfg, rawBaseURL)
	if err != nil {
		return ChannelDiscoveryResult{}, err
	}

	savedProtoNorm := strings.ToLower(strings.TrimSpace(savedProto))
	// 编辑态更换不同源地址时禁止复用旧渠道加密密钥，防止凭据泄露给新地址。
	if savedBaseURL != "" && !sameChannelOrigin(savedBaseURL, baseURL) {
		savedKeysRef = ""
	}

	keys := dedupeProbeKeys(in.Keys)
	// 编辑态将非自建渠道切换为 minimax_h3 协议且未提交新密钥时，禁止复用旧密钥，
	// 防止 DiscoverSelfHostModels 将原渠道密钥跨源发送给自建环境变量地址。
	if len(keys) == 0 && targetChannelID != "" && proto == "minimax_h3" &&
		savedProtoNorm != "minimax_h3" && !gateway.IsMiniMaxH3SelfHostBase(savedBaseURL) {
		return ChannelDiscoveryResult{}, &apperrors.Error{
			Code:    apperrors.InvalidInput,
			Message: "切换至自建 minimax_h3 协议探测时，请重新填写上游 API Key",
		}
	}
	if len(keys) == 0 && strings.TrimSpace(savedKeysRef) != "" && targetChannelID != "" {
		loaded, loadErr := loadChannelKeys(cfg, targetChannelID, baseURL, savedKeysRef)
		if loadErr != nil {
			return ChannelDiscoveryResult{}, &apperrors.Error{
				Code:    apperrors.InvalidInput,
				Message: errChannelKeyPoolUnavailable.Error(),
				Cause:   loadErr,
			}
		}
		keys = dedupeProbeKeys(loaded)
	}
	if len(keys) == 0 {
		return ChannelDiscoveryResult{}, &apperrors.Error{
			Code:    apperrors.InvalidInput,
			Message: "请先填写至少一把上游 API Key",
		}
	}
	apiKey := keys[0]

	// 仅在未注入自定义客户端（nil 或默认 SafeClient）且目标地址确认为非生产自建 H3 地址时放开本机回环，
	// 绝不因任意 proto=="minimax_h3" 放开其他环回探测，也不覆盖调用方/测试显式注入的 client。
	if client == nil {
		if gateway.IsMiniMaxH3SelfHostBase(baseURL) && !cfg.Production() {
			client = network.LoopbackOrSafeClient(true)
		} else {
			client = gateway.ModelHTTP(ctx)
		}
	} else if client.Transport == network.SafeClient().Transport && gateway.IsMiniMaxH3SelfHostBase(baseURL) && !cfg.Production() {
		client = network.LoopbackOrSafeClient(true)
	}
	client = gateway.AuthenticatedModelClient(client)

	// 统一经由 fetchUpstreamChannelModels 只读拉取，千问创作亦不会触发余额写库。
	rawModels, fetchErr := fetchUpstreamChannelModels(ctx, client, proto, baseURL, apiKey)
	if fetchErr != nil {
		return ChannelDiscoveryResult{}, fetchErr
	}

	resultChannelID := targetChannelID
	if resultChannelID == "" {
		resultChannelID = "_probe"
	}
	return classifyDiscoveredModels(ctx, store, cfg, resultChannelID, targetChannelID, chName, proto, baseURL, rawModels), nil
}
