package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/network"
)

type channelHTTPClient = http.Client

// RelayChannelRecord 描述算力渠道脱敏配置及统计指标。
type RelayChannelRecord struct {
	ID                string                `json:"id"`
	Name              string                `json:"name"`
	Protocol          string                `json:"protocol"`
	BillingCurrency   string                `json:"billingCurrency"`
	QuotaPerUSD       int64                 `json:"quotaPerUsd"`
	CustomFXRate      string                `json:"customFxRate"`
	BaseURL           string                `json:"baseUrl"`
	KeyCount          int                   `json:"keyCount"`
	MaskedKeys        []string              `json:"maskedKeys"`
	CostFactor        float64               `json:"costFactor"`
	BalanceRaw        float64               `json:"balanceRaw"`
	BalanceCNYCents   int64                 `json:"balanceCnyCents"`
	BalanceQueryMode  string                `json:"balanceQueryMode"`
	UpstreamUserID    string                `json:"upstreamUserId"`
	HasSystemToken    bool                  `json:"hasSystemToken"`
	MaskedSystemToken string                `json:"maskedSystemToken"`
	BalanceSyncAt     string                `json:"balanceSyncAt"`
	BalanceSyncError  string                `json:"balanceSyncError"`
	BalanceSyncNote   string                `json:"balanceSyncNote,omitempty"`
	SpentYuan         float64               `json:"spentYuan"`
	Priority          int                   `json:"priority"`
	Weight            int                   `json:"weight"`
	Status            string                `json:"status"`
	SuccessRate       float64               `json:"successRate"`
	AvgLatencyMs      int                   `json:"avgLatencyMs"`
	CreatedAt         string                `json:"createdAt"`
	UpdatedAt         string                `json:"updatedAt"`
	Bindings          []ChannelModelBinding `json:"bindings,omitempty"`
}

// ChannelModelBinding 描述（渠道 × 模态 × 标准模型）三维能力与协议覆盖。
type ChannelModelBinding struct {
	ID                        string `json:"id"`
	ChannelID                 string `json:"channelId"`
	CanonicalModelID          string `json:"canonicalModelId"`
	UpstreamModelID           string `json:"upstreamModelId"`
	Modality                  string `json:"modality"`
	ProtocolOverride          string `json:"protocolOverride"`
	EndpointOverride          string `json:"endpointOverride"`
	UnitCostCurrency          string `json:"unitCostCurrency"`
	UnitCostOverrideMicros    int64  `json:"unitCostOverrideMicros"`
	UnitCostOutOverrideMicros int64  `json:"unitCostOutOverrideMicros"`
	VerifiedStatus            string `json:"verifiedStatus"` // unverified | passed | failed | bypassed
	LastProbeAt               string `json:"lastProbeAt"`
	LastProbeError            string `json:"lastProbeError"`
	Enabled                   bool   `json:"enabled"`
	CreatedAt                 string `json:"createdAt"`
	UpdatedAt                 string `json:"updatedAt"`
}

func maskUpstreamKey(k string) string {
	trimmed := strings.TrimSpace(k)
	// A short credential would be almost reconstructible from both ends.
	if len(trimmed) < 20 {
		return "****"
	}
	return trimmed[:4] + "..." + trimmed[len(trimmed)-4:]
}

func normalizeBalanceQueryMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "auto", "token_quota", "user_self", "usage_only":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "none"
	}
}

// UpsertChannelInput 描述后台创建/编辑算力渠道参数。
type UpsertChannelInput struct {
	Name             string   `json:"name"`
	Protocol         string   `json:"protocol"`
	BillingCurrency  string   `json:"billingCurrency"`
	QuotaPerUSD      int64    `json:"quotaPerUsd"`
	CustomFXRate     string   `json:"customFxRate"`
	BaseURL          string   `json:"baseUrl"`
	APIKeys          []string `json:"apiKeys"`
	CostFactor       float64  `json:"costFactor"`
	BalanceRaw       *float64 `json:"balanceRaw,omitempty"`
	BalanceCNYCents  *int64   `json:"balanceCnyCents,omitempty"`
	BalanceQueryMode string   `json:"balanceQueryMode"`
	UpstreamUserID   string   `json:"upstreamUserId"`
	SystemToken      string   `json:"systemToken"`
	ClearSystemToken bool     `json:"clearSystemToken"`
	Priority         int      `json:"priority"`
	Weight           int      `json:"weight"`
	Status           string   `json:"status"`
}

var errChannelKeyPoolUnavailable = errors.New("无法读取渠道上游 API Key，请检查独立凭据库和服务端加密配置")

func loadChannelKeys(cfg config.Config, channelID, baseURL, ref string) ([]string, error) {
	if strings.TrimSpace(ref) == "" {
		return nil, nil
	}
	plain, err := auth.LoadChannelCredential(cfg, channelID, baseURL, auth.ChannelKeyPool, ref)
	if err != nil {
		return nil, err
	}
	var keys []string
	if err := json.Unmarshal([]byte(plain), &keys); err != nil {
		return nil, err
	}
	return keys, nil
}

// UpsertBindingInput 描述添加或更新（渠道 × 模态 × 模型）绑定。
type UpsertBindingInput struct {
	CanonicalModelID          string `json:"canonicalModelId"`
	UpstreamModelID           string `json:"upstreamModelId"`
	Modality                  string `json:"modality"`
	ProtocolOverride          string `json:"protocolOverride"`
	EndpointOverride          string `json:"endpointOverride"`
	UnitCostCurrency          string `json:"unitCostCurrency"`
	UnitCostOverrideMicros    int64  `json:"unitCostOverrideMicros"`
	UnitCostOutOverrideMicros int64  `json:"unitCostOutOverrideMicros"`
	VerifiedStatus            string `json:"verifiedStatus"`
	Enabled                   *bool  `json:"enabled"`
}

func verifyChannelBinding(ctx context.Context, store relayStore, cfg config.Config, client *http.Client, channelID, bindingID string) (ChannelModelBinding, error) {
	if client == nil {
		client = gateway.ModelHTTP(ctx)
	}
	chProto, baseURL, keysRef, b, err := store.bindingProbe(ctx, channelID, bindingID)
	if errors.Is(err, errRelayNoRows) {
		return ChannelModelBinding{}, errors.New("未找到指定的渠道模型绑定")
	}
	if err != nil {
		return ChannelModelBinding{}, err
	}

	keys, err := loadChannelKeys(cfg, channelID, baseURL, keysRef)
	if err != nil || len(keys) == 0 {
		return ChannelModelBinding{}, errChannelKeyPoolUnavailable
	}
	apiKey := keys[0]
	effectiveProto := b.ProtocolOverride
	if effectiveProto == "" {
		effectiveProto = chProto
	}

	start := time.Now()
	if (effectiveProto == "minimax_h3" || gateway.IsMiniMaxH3SelfHostBase(baseURL)) && !cfg.Production() {
		client = network.LoopbackOrSafeClient(true)
	}
	probeErr := runModalProbe(ctx, client, baseURL, apiKey, effectiveProto, b)
	latencyMs := int(time.Since(start).Milliseconds())
	b, err = store.recordBindingProbeOutcome(ctx, b, latencyMs, probeErr)
	if err != nil {
		return b, err
	}
	return b, probeErr
}

func verifyChannelBindingsBatch(ctx context.Context, store relayStore, cfg config.Config, client *http.Client, channelID string) (checked int, passed int, results []ChannelModelBinding, err error) {
	if client == nil {
		client = gateway.ModelHTTP(ctx)
	}
	chProto, baseURL, keysRef, err := store.batchProbeChannel(ctx, channelID)
	if errors.Is(err, errRelayNoRows) {
		return 0, 0, nil, errors.New("未找到指定的算力渠道")
	}
	if err != nil {
		return 0, 0, nil, err
	}
	keys, err := loadChannelKeys(cfg, channelID, baseURL, keysRef)
	if err != nil || len(keys) == 0 {
		return 0, 0, nil, errChannelKeyPoolUnavailable
	}
	apiKey := keys[0]

	all, err := store.channelBindings(ctx, channelID)
	if err != nil {
		return 0, 0, nil, err
	}
	enabled := make([]ChannelModelBinding, 0, len(all))
	for _, b := range all {
		if b.Enabled && b.VerifiedStatus != "bypassed" {
			enabled = append(enabled, b)
		}
	}
	if len(enabled) == 0 {
		return 0, 0, []ChannelModelBinding{}, nil
	}

	results = make([]ChannelModelBinding, len(enabled))
	// 每个协议和端点只读取一次目录，再分别核对各绑定的上游模型。
	catalogs := map[string]bindingCatalog{}
	type chatJob struct {
		idx   int
		b     ChannelModelBinding
		proto string
	}
	var chatJobs []chatJob
	for i, b := range enabled {
		if !channelEndpointAllowed(baseURL, b.EndpointOverride) {
			results[i], _ = store.recordBindingProbeOutcome(ctx, b, 0, errChannelEndpoint)
			checked++
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(b.ProtocolOverride))
		if proto == "" {
			proto = strings.ToLower(strings.TrimSpace(chProto))
		}
		if isDirectChatProbe(b.Modality, proto) {
			chatJobs = append(chatJobs, chatJob{idx: i, b: b, proto: proto})
			continue
		}
		start := time.Now()
		var probeErr error
		if proto == "sandai" || gateway.IsSandAIBase(baseURL) {
			probeErr = runModalProbe(ctx, client, baseURL, apiKey, proto, b)
		} else if proto == "minimax_h3" || gateway.IsMiniMaxH3SelfHostBase(baseURL) {
			probeClient := client
			if !cfg.Production() {
				probeClient = network.LoopbackOrSafeClient(true)
			}
			probeErr = runModalProbe(ctx, probeClient, baseURL, apiKey, proto, b)
		} else {
			probeErr = verifyCatalogBinding(ctx, client, baseURL, apiKey, proto, b, catalogs)
		}
		updated, recordErr := store.recordBindingProbeOutcome(ctx, b, int(time.Since(start).Milliseconds()), probeErr)
		if recordErr != nil {
			return checked, passed, results, recordErr
		}
		results[i] = updated
		checked++
		if probeErr == nil {
			passed++
		}
	}

	if len(chatJobs) > 0 {
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, job := range chatJobs {
			wg.Add(1)
			go func(j chatJob) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				start := time.Now()
				pErr := runModalProbe(ctx, client, baseURL, apiKey, j.proto, j.b)
				latencyMs := int(time.Since(start).Milliseconds())
				mu.Lock()
				updated, _ := store.recordBindingProbeOutcome(ctx, j.b, latencyMs, pErr)
				results[j.idx] = updated
				checked++
				if pErr == nil {
					passed++
				}
				mu.Unlock()
			}(job)
		}
		wg.Wait()
	}
	if gateway.IsQianwenCreateBase(baseURL) && passed > 0 {
		cacheKey := "qianwen_create|" + gateway.DashScopeRoot(baseURL)
		if entry, ok := catalogs[cacheKey]; ok && entry.qianwenBalance != nil {
			if saved, sErr := store.channelBalanceSettings(ctx, channelID); sErr == nil {
				if mode := normalizeBalanceQueryMode(saved.mode); mode != "none" && mode != "usage_only" {
					_ = saveQianwenCreateBalance(ctx, store, channelID, *entry.qianwenBalance)
				}
			}
		}
	}
	return checked, passed, results, nil
}

func isDirectChatProbe(modality, proto string) bool {
	return modality == "multimodal" && (proto == "" || proto == "openai" || proto == "openai-responses" || proto == "anthropic" || proto == "gemini")
}

func probeTargetURL(root, override, defaultPath string) string {
	if strings.TrimSpace(override) != "" {
		if target := gateway.ResolveEndpointOverride(root, override); target != "" {
			return target
		}
	}
	return root + defaultPath
}

func applyProbeAuthHeaders(req *http.Request, proto, root, apiKey string) {
	switch proto {
	case "anthropic":
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case "gemini":
		req.Header.Set("x-goog-api-key", apiKey)
	case "fal":
		_, auth := gateway.FalQueueBase(root, true)
		if auth == "" {
			auth = "Bearer"
		}
		req.Header.Set("Authorization", auth+" "+apiKey)
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
}

func runModalProbe(ctx context.Context, client *http.Client, baseURL, apiKey, protocol string, b ChannelModelBinding) error {
	if !channelEndpointAllowed(baseURL, b.EndpointOverride) {
		return errChannelEndpoint
	}
	client = gateway.AuthenticatedModelClient(client)
	root := strings.TrimRight(gateway.NormalizeGatewayBaseURL(baseURL), "/")
	if root == "" {
		root = strings.TrimRight(baseURL, "/")
	}
	proto := strings.ToLower(strings.TrimSpace(protocol))
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if proto == "sandai" || gateway.IsSandAIBase(baseURL) {
		if b.Modality != "video" || b.UpstreamModelID != gateway.SandVideoModel {
			return errors.New("Sand AI 视频渠道仅支持 MAGI-2")
		}
		_, err := gateway.ProbeSandAICredential(probeCtx, client, baseURL, apiKey)
		return err
	}
	if proto == "minimax_h3" || gateway.IsMiniMaxH3SelfHostBase(baseURL) {
		if b.Modality != "image" || !gateway.IsSelfHostSupportedModel(b.UpstreamModelID) {
			return errors.New("AutoDL 云卡推理渠道当前支持 minimax-h3-image、moss-image-sft、qwen-image-2.1-turbo 与 flux.2-klein-4b")
		}
		_, err := gateway.DiscoverSelfHostModels(gateway.WithModelHTTP(probeCtx, client), baseURL, apiKey)
		return err
	}

	// 多模态文本通道按实际绑定协议发送最小探活请求，直接核验模型名称、协议及鉴权。
	if isDirectChatProbe(b.Modality, proto) {
		proto = gateway.TextTransportProtocol(probeCtx, b.UpstreamModelID, proto, baseURL, b.EndpointOverride)
		if proto == "openai-responses" {
			status, err := gateway.ProbeResponses(probeCtx, gateway.TextRequest{
				BaseURL: baseURL, APIKey: apiKey, EndpointOverride: b.EndpointOverride, Client: client, Timeout: 15 * time.Second,
			}, b.UpstreamModelID)
			if err != nil && status >= 200 && status < 300 {
				return errors.New("Responses 探活未返回完整结果")
			}
			if err != nil && status > 0 {
				return fmt.Errorf("Responses 探活失败（HTTP %d）", status)
			}
			if err != nil {
				return channelProbeTransportError(err)
			}
			return nil
		}
		var endpoint string
		var body any
		switch proto {
		case "anthropic":
			endpoint = probeTargetURL(root, b.EndpointOverride, "/v1/messages")
			body = map[string]any{
				"model":      b.UpstreamModelID,
				"max_tokens": 8,
				"messages":   []map[string]string{{"role": "user", "content": "ping"}},
			}
		case "gemini":
			defaultPath := "/v1beta/models/" + strings.TrimPrefix(b.UpstreamModelID, "models/") + ":generateContent"
			endpoint = probeTargetURL(root, b.EndpointOverride, defaultPath)
			body = map[string]any{
				"contents":         []map[string]any{{"role": "user", "parts": []map[string]string{{"text": "ping"}}}},
				"generationConfig": map[string]int{"maxOutputTokens": 8},
			}
		default:
			endpoint = probeTargetURL(root, b.EndpointOverride, "/v1/chat/completions")
			chatBody := map[string]any{
				"model":    b.UpstreamModelID,
				"messages": []map[string]string{{"role": "user", "content": "Reply ok"}},
			}
			if gateway.UsesMaxCompletionTokens(b.UpstreamModelID) {
				chatBody["max_completion_tokens"] = 256
			} else {
				chatBody["max_tokens"] = 8
			}
			body = chatBody
		}
		raw, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(probeCtx, http.MethodPost, endpoint, strings.NewReader(string(raw)))
		if err != nil {
			return errors.New("渠道探活地址无效")
		}
		req.Header.Set("Content-Type", "application/json")
		applyProbeAuthHeaders(req, proto, root, apiKey)
		resp, err := client.Do(req)
		if err != nil {
			return channelProbeTransportError(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("探活返回 HTTP %d", resp.StatusCode)
		}
		return nil
	}

	return verifyCatalogBinding(probeCtx, client, baseURL, apiKey, proto, b, nil)
}
