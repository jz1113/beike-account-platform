package relay

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	"beike.local/cloud/src/backend/internal/platform/network"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// DiscoveredChannelModel 描述从算力渠道上游接口实时拉取的可用模型及自动分类结果。
type DiscoveredChannelModel struct {
	ModelID      string `json:"modelId"`
	Name         string `json:"name"`
	Vendor       string `json:"vendor"`
	Modality     string `json:"modality"`
	Billing      string `json:"billing"`
	Unit         string `json:"unit"`
	Description  string `json:"description,omitempty"`
	Badge        string `json:"badge,omitempty"`
	OwnedBy      string `json:"ownedBy,omitempty"`
	InPlaza      bool   `json:"inPlaza"`
	Archived     bool   `json:"archived"`
	AlreadyBound bool   `json:"alreadyBound"`
}

// ChannelDiscoveryResult 描述渠道模型目录探测返回结构。
type ChannelDiscoveryResult struct {
	ChannelID   string                   `json:"channelId"`
	ChannelName string                   `json:"channelName"`
	Protocol    string                   `json:"protocol"`
	BaseURL     string                   `json:"baseUrl"`
	Models      []DiscoveredChannelModel `json:"models"`
}

func discoverChannelModels(ctx context.Context, store relayStore, cfg config.Config, client *http.Client, channelID string) (ChannelDiscoveryResult, error) {
	if client == nil {
		client = gateway.ModelHTTP(ctx)
	}
	chName, proto, baseURL, keysRef, err := store.discoveryChannel(ctx, channelID)
	if errors.Is(err, errRelayNoRows) {
		return ChannelDiscoveryResult{}, errors.New("未找到指定算力渠道")
	}
	if err != nil {
		return ChannelDiscoveryResult{}, err
	}
	keys, err := loadChannelKeys(cfg, channelID, baseURL, keysRef)
	if err != nil || len(keys) == 0 {
		return ChannelDiscoveryResult{}, errChannelKeyPoolUnavailable
	}
	apiKey := keys[0]
	if (proto == "minimax_h3" || gateway.IsMiniMaxH3SelfHostBase(baseURL)) && !cfg.Production() {
		client = network.LoopbackOrSafeClient(true)
	}

	var rawModels []upstreamRawModel
	if gateway.IsQianwenCreateBase(baseURL) {
		bal, _, err := gateway.ProbeQianwenCreateCredential(ctx, client, baseURL, apiKey)
		if err != nil {
			return ChannelDiscoveryResult{}, err
		}
		_ = saveQianwenCreateBalance(ctx, store, channelID, bal)
		specs := gateway.QianwenCreateModels()
		rawModels = make([]upstreamRawModel, 0, len(specs))
		for _, item := range specs {
			rawModels = append(rawModels, upstreamRawModel{
				ID:          item.ID,
				DisplayName: item.DisplayName,
				OwnedBy:     "alibaba",
				Endpoints:   []string{item.Modality},
			})
		}
	} else {
		var fetchErr error
		rawModels, fetchErr = fetchUpstreamChannelModels(ctx, client, proto, baseURL, apiKey)
		if fetchErr != nil {
			return ChannelDiscoveryResult{}, fetchErr
		}
	}

	return classifyDiscoveredModels(ctx, store, cfg, channelID, channelID, chName, proto, baseURL, rawModels), nil
}

func classifyDiscoveredModels(
	ctx context.Context,
	store relayStore,
	cfg config.Config,
	resultChannelID string,
	boundChannelID string,
	chName string,
	proto string,
	baseURL string,
	rawModels []upstreamRawModel,
) ChannelDiscoveryResult {
	plazaState := map[string]discoveryModel{}
	boundSet := map[string]bool{}
	if store.available() {
		plazaState = store.discoveryPlazaState(ctx)
		if boundChannelID != "" {
			boundSet = store.discoveryBoundModels(ctx, boundChannelID)
		}
	}

	_, catalogByID, _ := LoadCatalog(cfg.Root)
	comflyPresets := ComflyPresetByID()

	seen := map[string]bool{}
	models := make([]DiscoveredChannelModel, 0, len(rawModels))
	for _, raw := range rawModels {
		id := strings.TrimSpace(raw.ID)
		if id == "" || catalogclient.IsRetiredModel(id) {
			continue
		}
		lowerID := strings.ToLower(id)
		if seen[lowerID] {
			continue
		}
		seen[lowerID] = true

		// 过滤明显属于 embedding/moderation 等非生成辅助权重（保留对话/多模态/生图/视频/音频）
		if strings.Contains(lowerID, "text-embedding") || strings.Contains(lowerID, "omni-moderation") || strings.Contains(lowerID, "text-moderation") {
			continue
		}

		modality := inferDiscoveredModality(id, raw.Endpoints)
		vendor := InferVendorByModel(id, raw.OwnedBy)
		name := raw.DisplayName
		desc := ""
		badge := ""

		if preset, ok := comflyPresets[lowerID]; ok {
			if preset.Name != "" {
				name = preset.Name
			}
			if preset.Vendor != "" {
				vendor = preset.Vendor
			}
			if preset.Modality != "" {
				modality = preset.Modality
			}
			desc = preset.Description
			badge = preset.Badge
		} else if cat, ok := catalogByID[lowerID]; ok {
			if cat.Name != "" {
				name = cat.Name
			}
			if cat.Vendor != "" {
				vendor = InferVendorByModel(id, cat.Vendor)
			}
			if m := NormalizeModality(cat.Modality); m != "" {
				modality = m
			}
		}

		pState, inPlaza := plazaState[lowerID]
		if inPlaza {
			if pState.name != "" {
				name = pState.name
			}
			if pState.vendor != "" {
				vendor = InferVendorByModel(id, pState.vendor)
			}
			if m := NormalizeModality(pState.modality); m != "" {
				modality = m
			}
			if pState.desc != "" {
				desc = pState.desc
			}
			if pState.badge != "" {
				badge = pState.badge
			}
		}
		if strings.TrimSpace(name) == "" {
			name = id
		}

		billing, unit := billingUnitForModality(modality)
		models = append(models, DiscoveredChannelModel{
			ModelID:      id,
			Name:         name,
			Vendor:       vendor,
			Modality:     modality,
			Billing:      billing,
			Unit:         unit,
			Description:  desc,
			Badge:        badge,
			OwnedBy:      raw.OwnedBy,
			InPlaza:      inPlaza,
			Archived:     inPlaza && pState.archived,
			AlreadyBound: boundSet[lowerID],
		})
	}

	sort.Slice(models, func(i, j int) bool {
		if models[i].InPlaza != models[j].InPlaza {
			return !models[i].InPlaza // 优先把未入库的新模型排在前面方便导入
		}
		ri, rj := modalitySortRank(models[i].Modality), modalitySortRank(models[j].Modality)
		if ri != rj {
			return ri < rj
		}
		if models[i].Vendor != models[j].Vendor {
			return models[i].Vendor < models[j].Vendor
		}
		return strings.ToLower(models[i].ModelID) < strings.ToLower(models[j].ModelID)
	})

	return ChannelDiscoveryResult{
		ChannelID:   resultChannelID,
		ChannelName: chName,
		Protocol:    proto,
		BaseURL:     baseURL,
		Models:      models,
	}
}

type upstreamRawModel struct {
	ID          string
	DisplayName string
	OwnedBy     string
	Endpoints   []string
}

func fetchUpstreamChannelModels(ctx context.Context, client *http.Client, protocol, baseURL, apiKey string) ([]upstreamRawModel, error) {
	client = gateway.AuthenticatedModelClient(client)
	normProto := strings.ToLower(strings.TrimSpace(protocol))
	root := gateway.NormalizeGatewayBaseURL(baseURL)
	if root == "" {
		root = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
	if root == "" {
		return nil, errors.New("渠道 Base URL 不能为空")
	}

	if normProto == "sandai" || gateway.IsSandAIBase(baseURL) {
		if _, err := gateway.ProbeSandAICredential(ctx, client, baseURL, apiKey); err != nil {
			return nil, err
		}
		return []upstreamRawModel{{ID: gateway.SandVideoModel, OwnedBy: "sandai", Endpoints: []string{"video"}}}, nil
	}
	if normProto == "minimax_h3" || gateway.IsMiniMaxH3SelfHostBase(baseURL) {
		discovered, err := gateway.DiscoverSelfHostModels(gateway.WithModelHTTP(ctx, client), baseURL, apiKey)
		if err != nil {
			return nil, err
		}
		out := make([]upstreamRawModel, 0, len(discovered))
		for _, item := range discovered {
			out = append(out, upstreamRawModel{
				ID:          item.ID,
				DisplayName: item.DisplayName,
				OwnedBy:     item.Vendor,
				Endpoints:   []string{"image"},
			})
		}
		return out, nil
	}
	if gateway.IsQianwenCreateBase(baseURL) {
		if _, _, err := gateway.ProbeQianwenCreateCredential(ctx, client, baseURL, apiKey); err != nil {
			return nil, err
		}
		specs := gateway.QianwenCreateModels()
		out := make([]upstreamRawModel, 0, len(specs))
		for _, item := range specs {
			out = append(out, upstreamRawModel{
				ID:          item.ID,
				DisplayName: item.DisplayName,
				OwnedBy:     "alibaba",
				Endpoints:   []string{item.Modality},
			})
		}
		return out, nil
	}
	candidates := discoveryEndpointCandidates(normProto, root)
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	var lastErr error
	for _, target := range candidates {
		req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, target, nil)
		if err != nil {
			lastErr = errors.New("渠道模型目录地址无效")
			continue
		}
		applyProbeAuthHeaders(req, normProto, root, apiKey)
		// Comfly 与部分兼容网关同时支持 Bearer Token
		if req.Header.Get("Authorization") == "" && strings.TrimSpace(apiKey) != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = channelProbeTransportError(err)
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = errors.New("读取上游模型目录失败")
			continue
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("上游渠道鉴权失败（HTTP %d），请检查 API Key 是否有效", resp.StatusCode)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("拉取模型目录失败（HTTP %d）", resp.StatusCode)
			continue
		}
		parsed, parseErr := parseUpstreamModelDirectory(normProto, raw)
		if parseErr != nil {
			lastErr = parseErr
			continue
		}
		if len(parsed) > 0 || len(candidates) == 1 {
			return parsed, nil
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("上游渠道未返回可用模型列表")
}

func discoveryEndpointCandidates(protocol, root string) []string {
	cleanRoot := strings.TrimRight(root, "/")
	if gateway.IsDashScopeGateway(cleanRoot) || gateway.IsMetasoBase(cleanRoot) || gateway.IsMoarkBase(cleanRoot) {
		return []string{gateway.ModelsURL(cleanRoot)}
	}
	if protocol == "gemini" {
		if strings.HasSuffix(cleanRoot, "/v1beta") {
			return []string{cleanRoot + "/models"}
		}
		return []string{cleanRoot + "/v1beta/models", cleanRoot + "/v1/models"}
	}
	if strings.HasSuffix(cleanRoot, "/v1") || strings.HasSuffix(cleanRoot, "/v4") {
		return []string{cleanRoot + "/models"}
	}
	out := []string{}
	if parsed, err := url.Parse(cleanRoot); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		origin := parsed.Scheme + "://" + parsed.Host
		if cleanRoot != origin && (protocol == "fal" || strings.HasSuffix(cleanRoot, "/fal")) {
			out = append(out, origin+"/v1/models")
		}
	}
	out = append(out, cleanRoot+"/v1/models", cleanRoot+"/models")
	return out
}

func parseUpstreamModelDirectory(protocol string, raw []byte) ([]upstreamRawModel, error) {
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, errors.New("上游模型目录响应非有效 JSON")
	}
	if body["success"] == false || body["error"] != nil {
		return nil, errors.New("上游模型目录返回错误")
	}
	var list []any
	if arr, ok := body["data"].([]any); ok {
		list = arr
	} else if arr, ok := body["models"].([]any); ok {
		list = arr
	} else if arr, ok := body["items"].([]any); ok {
		list = arr
	}
	if list == nil {
		return nil, errors.New("上游响应未包含 data 或 models 模型数组")
	}
	out := make([]upstreamRawModel, 0, len(list))
	for _, entry := range list {
		switch typed := entry.(type) {
		case string:
			if s := strings.TrimSpace(typed); s != "" {
				out = append(out, upstreamRawModel{ID: s, DisplayName: s})
			}
		case map[string]any:
			id := firstNonEmptyStr(typed["id"], typed["model"], typed["name"])
			if protocol == "gemini" || strings.HasPrefix(id, "models/") {
				id = strings.TrimPrefix(id, "models/")
			}
			if id == "" {
				continue
			}
			displayName := firstNonEmptyStr(typed["displayName"], typed["display_name"], typed["title"], id)
			ownedBy := firstNonEmptyStr(typed["owned_by"], typed["ownedBy"], typed["provider"], typed["vendor"])
			var endpoints []string
			if epArr, ok := typed["supported_endpoint_types"].([]any); ok {
				for _, ep := range epArr {
					if s, ok := ep.(string); ok && strings.TrimSpace(s) != "" {
						endpoints = append(endpoints, strings.ToLower(strings.TrimSpace(s)))
					}
				}
			}
			out = append(out, upstreamRawModel{
				ID:          id,
				DisplayName: displayName,
				OwnedBy:     ownedBy,
				Endpoints:   endpoints,
			})
		}
	}
	return out, nil
}

func firstNonEmptyStr(values ...any) string {
	for _, v := range values {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func inferDiscoveredModality(id string, endpoints []string) string {
	inferred := InferModalityByModel(id, "")
	if inferred != "" && inferred != "multimodal" {
		return inferred
	}
	for _, ep := range endpoints {
		switch {
		case strings.Contains(ep, "video"):
			return "video"
		case strings.Contains(ep, "image") || strings.Contains(ep, "midjourney") || strings.Contains(ep, "flux"):
			return "image"
		case strings.Contains(ep, "audio") || strings.Contains(ep, "speech") || strings.Contains(ep, "suno") || strings.Contains(ep, "tts"):
			return "voice"
		}
	}
	return "multimodal"
}

func billingUnitForModality(modality string) (string, string) {
	switch NormalizeModality(modality) {
	case "image":
		return "unit", "image"
	case "video":
		return "unit", "second"
	case "voice":
		return "unit", "request"
	default:
		return "token", "million_tokens"
	}
}
