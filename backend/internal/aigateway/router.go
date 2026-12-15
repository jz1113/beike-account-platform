package aigateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const (
	TokenIsolationDefault           = ""
	TokenIsolationStrict            = "strict"
	TokenIsolationFallbackSameGroup = "fallback_same_group"
)

// RouteMatchContext 描述当前调用的项目隔离与分组路由上下文
type RouteMatchContext struct {
	ProjectKey         string
	TokenIsolationMode string
}

// SiteAllowsProject 判断站点是否允许服务目标项目（并返回是否属于项目专享令牌）
func SiteAllowsProject(site model.AiProviderSite, projectKey string) (allowed bool, isProjectDedicated bool) {
	if !strings.EqualFold(strings.TrimSpace(site.ScopeType), "project") {
		return true, false
	}
	pk := strings.TrimSpace(projectKey)
	if pk == "" {
		return false, true
	}
	for _, k := range site.ProjectKeys {
		if strings.EqualFold(strings.TrimSpace(k), pk) {
			return true, true
		}
	}
	return false, true
}

// ResolveRouteContextForProject 从项目 AI 配置中读取项目隔离策略
func ResolveRouteContextForProject(st *store.Store, projectKey string) RouteMatchContext {
	pk := strings.TrimSpace(projectKey)
	if pk == "" || strings.EqualFold(pk, "global") {
		return RouteMatchContext{}
	}
	ctx := RouteMatchContext{ProjectKey: pk}
	if st == nil {
		return ctx
	}
	if cfg, err := st.GetProjectAiConfig(pk); err == nil && cfg != nil {
		mode := strings.ToLower(strings.TrimSpace(cfg.AiConfig.TokenIsolationMode))
		if mode == TokenIsolationStrict || mode == TokenIsolationFallbackSameGroup {
			ctx.TokenIsolationMode = mode
		}
	}
	return ctx
}

// FormatSiteChannelLabel 返回带上游置顶分组标签的渠道名称（便于账单与日志核对）
func FormatSiteChannelLabel(site model.AiProviderSite) string {
	name := strings.TrimSpace(site.Name)
	if name == "" {
		name = "未知渠道"
	}
	if g := strings.TrimSpace(site.GroupName); g != "" {
		return "外部模型-" + name + "[" + g + "]"
	}
	return "外部模型-" + name
}

// InferModelGroupFamily 推断模型所属的上游厂商/计费分组族（用于检测跨分组共用令牌）
func InferModelGroupFamily(modelID string) string {
	low := strings.ToLower(strings.TrimSpace(modelID))
	switch {
	case low == "":
		return "other"
	case strings.Contains(low, "gpt") || strings.HasPrefix(low, "o1") || strings.HasPrefix(low, "o3") || strings.HasPrefix(low, "o4"):
		return "gpt"
	case strings.Contains(low, "gemini") || strings.Contains(low, "nano-banana"):
		return "gemini"
	case strings.Contains(low, "claude"):
		return "claude"
	case strings.Contains(low, "glm"):
		return "glm"
	case strings.Contains(low, "qwen") || strings.Contains(low, "wan"):
		return "qwen"
	case strings.Contains(low, "doubao") || strings.Contains(low, "seedream") || strings.Contains(low, "seedance"):
		return "doubao"
	case strings.Contains(low, "deepseek"):
		return "deepseek"
	case strings.Contains(low, "minimax"):
		return "minimax"
	case strings.Contains(low, "magi"):
		return "sandai"
	case strings.Contains(low, "grok"):
		return "grok"
	case strings.Contains(low, "kimi"):
		return "kimi"
	case strings.Contains(low, "vidu"):
		return "vidu"
	case strings.Contains(low, "kling"):
		return "kling"
	default:
		return "other"
	}
}

// ResolveProtocol 根据站点配置和 BaseURL 自动推断底层通信协议
func ResolveProtocol(site model.AiProviderSite) string {
	mode := strings.ToLower(strings.TrimSpace(site.ProtocolMode))
	if mode == "minimax-h3-selfhost" || mode == "nvidia_selfhost" || mode == "nvidia-selfhost" {
		return "minimax_h3"
	}
	if mode != "" && mode != "auto" {
		return mode
	}
	if IsMiniMaxH3SelfHostBase(site.BaseURL) {
		return "minimax_h3"
	}
	u, err := url.Parse(strings.TrimSpace(site.BaseURL))
	if err != nil {
		return "openai_relay"
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "api.sandai.cn" || host == "api.sand.ai":
		return "sandai_cn"
	case strings.HasPrefix(host, "ark.") && strings.HasSuffix(host, ".volces.com"):
		return "volc_ark"
	case strings.Contains(host, "dashscope") && strings.HasSuffix(host, ".aliyuncs.com"):
		return "dashscope"
	case host == "api.minimaxi.com" || host == "api.minimax.cn" || host == "api.minimax.io":
		return "minimax_cn"
	case host == "api.anthropic.com":
		return "anthropic"
	case host == "generativelanguage.googleapis.com" || strings.HasSuffix(host, ".googleapis.com"):
		return "gemini"
	case host == "open.bigmodel.cn":
		return "zhipu"
	case host == "api.klingai.com" || host == "api-beijing.klingai.com" || host == "api-singapore.klingai.com":
		return "kling"
	case host == "api.vidu.cn" || host == "api.vidu.com":
		return "vidu"
	case host == "openspeech.bytedance.com":
		return "volc_tts"
	default:
		return "openai_relay"
	}
}

func normalizeRootURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	for _, suf := range []string{"/api/paas/v4", "/ent/v2", "/compatible-mode/v1", "/api/v3", "/v1"} {
		if strings.HasSuffix(strings.ToLower(trimmed), suf) {
			trimmed = strings.TrimRight(trimmed[:len(trimmed)-len(suf)], "/")
			break
		}
	}
	return trimmed
}

func isComflyHost(baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "ai.comfly.org" || h == "comfly.org" || strings.HasSuffix(h, ".comfly.org")
}

func isSoonStudioHost(baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "soonstudio.ai" || strings.HasSuffix(h, ".soonstudio.ai")
}

// ResolveWireModel 根据站点映射或官方模型 ID 规范计算真实请求上游的 model 字段
func ResolveWireModel(site model.AiProviderSite, canonicalModel string) string {
	if mapped, ok := site.ModelMapping[canonicalModel]; ok && strings.TrimSpace(mapped) != "" {
		return strings.TrimSpace(mapped)
	}
	lower := strings.ToLower(strings.TrimSpace(canonicalModel))
	for k, v := range site.ModelMapping {
		if strings.ToLower(strings.TrimSpace(k)) == lower && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	proto := ResolveProtocol(site)
	if proto == "volc_ark" {
		switch lower {
		case "seedream-v5.5":
			return "doubao-seedream-5-5-261028"
		case "doubao-seedance-2.5":
			return "doubao-seedance-2-5-260628"
		case "doubao-seedance-2.0-mini":
			return "doubao-seedance-2-0-mini-260615"
		}
	}
	return canonicalModel
}

func siteSupportsExplicitModel(site model.AiProviderSite, canonical string, aliases []string) bool {
	targets := append([]string{canonical}, aliases...)
	for _, m := range site.SupportedModels {
		ml := strings.ToLower(strings.TrimSpace(m))
		for _, t := range targets {
			if ml == strings.ToLower(strings.TrimSpace(t)) {
				return true
			}
		}
	}
	for k := range site.ModelMapping {
		kl := strings.ToLower(strings.TrimSpace(k))
		for _, t := range targets {
			if kl == strings.ToLower(strings.TrimSpace(t)) {
				return true
			}
		}
	}
	return false
}

// MatchSitesForModel 按优先级返回可用于调用目标模型的所有启用站点（已含 Key）
func MatchSitesForModel(sites []model.AiProviderSite, canonical string, aliases []string, preferredSiteID int64) []model.AiProviderSite {
	return MatchSitesForModelWithPrefs(sites, canonical, aliases, preferredSiteID, nil)
}

// MatchSitesForModelWithPrefs 按请求指定站点、健康状态与模型级优先渠道顺位返回候选站点列表（保留后续站点作故障回退）
func MatchSitesForModelWithPrefs(sites []model.AiProviderSite, canonical string, aliases []string, reqPreferredSiteID int64, modelPreferredSiteIDs []int64) []model.AiProviderSite {
	return MatchSitesForModelWithContext(sites, canonical, aliases, reqPreferredSiteID, modelPreferredSiteIDs, RouteMatchContext{})
}

// MatchSitesForModelWithContext 按项目隔离策略、分组白名单锁定、健康状态与优先顺位返回候选站点列表
func MatchSitesForModelWithContext(sites []model.AiProviderSite, canonical string, aliases []string, reqPreferredSiteID int64, modelPreferredSiteIDs []int64, rctx RouteMatchContext) []model.AiProviderSite {
	family := VideoFamily(canonical)
	projectKey := strings.TrimSpace(rctx.ProjectKey)
	isolationMode := strings.ToLower(strings.TrimSpace(rctx.TokenIsolationMode))

	var exactMatched []model.AiProviderSite
	var wildcardMatched []model.AiProviderSite
	var explicitSite *model.AiProviderSite
	dedicatedMap := make(map[int64]bool)

	for _, s := range sites {
		if !s.Enabled {
			continue
		}
		allowed, isDedicated := SiteAllowsProject(s, projectKey)
		if !allowed {
			continue
		}
		if !isDedicated && projectKey != "" && isolationMode == TokenIsolationStrict {
			// 严格项目隔离模式：禁止任何非本项目专属的全局/公共站点进入候选
			continue
		}
		dedicatedMap[s.ID] = isDedicated

		proto := ResolveProtocol(s)
		hasCred := strings.TrimSpace(s.APIKey) != "" || proto == "minimax_h3"
		allowWildcard := s.AllowAnyModel && !s.LockModels
		if !isDedicated && projectKey != "" && isolationMode == TokenIsolationFallbackSameGroup {
			// 柔性同分组回退模式：全局站点必须显式支持该模型或为专用协议站点，禁止回退到混合通配令牌
			allowWildcard = false
		}

		if reqPreferredSiteID > 0 && s.ID == reqPreferredSiteID && hasCred && !s.LockModels {
			copied := s
			explicitSite = &copied
		}
		if proto == "minimax_h3" {
			if siteSupportsExplicitModel(s, canonical, aliases) ||
				(len(s.SupportedModels) == 0 && isDefaultSelfHostModel(canonical)) {
				exactMatched = append(exactMatched, s)
			}
			continue
		}
		if strings.TrimSpace(s.APIKey) == "" {
			continue
		}
		// Sand AI 专属站点仅服务 magi-2
		if proto == "sandai_cn" {
			if family == "sandai" {
				exactMatched = append(exactMatched, s)
			}
			continue
		}
		// MiniMax 官方站点仅服务 MiniMax 系列
		if proto == "minimax_cn" && family != "minimax" {
			continue
		}
		// 快手可灵、生数 Vidu、智谱专属协议仅服务对应模型族
		if proto == "kling" && family != "kling" {
			continue
		}
		if proto == "vidu" && family != "vidu" {
			continue
		}
		if proto == "zhipu" && !strings.Contains(strings.ToLower(canonical), "glm") {
			continue
		}
		// 火山方舟官方仅服务 seedance / seedream / deepseek
		if proto == "volc_ark" && !strings.Contains(strings.ToLower(canonical), "seedance") && !strings.Contains(strings.ToLower(canonical), "seedream") && !strings.Contains(strings.ToLower(canonical), "deepseek") {
			continue
		}
		// 火山豆包语音官方仅服务 doubao-seed-tts-2.0
		if proto == "volc_tts" && !strings.Contains(strings.ToLower(canonical), "tts") {
			continue
		}
		if siteSupportsExplicitModel(s, canonical, aliases) {
			exactMatched = append(exactMatched, s)
			continue
		}
		if allowWildcard {
			// magi-2 优先走 sandai_cn；其他模型走任意聚合站
			if family == "sandai" && proto == "openai_relay" {
				continue
			}
			wildcardMatched = append(wildcardMatched, s)
		}
	}

	type rankedSite struct {
		site      model.AiProviderSite
		dedicated bool
		exact     bool
		healthy   bool
		prefIndex int
	}
	prefRank := make(map[int64]int, len(modelPreferredSiteIDs))
	for idx, id := range modelPreferredSiteIDs {
		if id > 0 {
			if _, exists := prefRank[id]; !exists {
				prefRank[id] = idx
			}
		}
	}

	combined := make([]rankedSite, 0, len(exactMatched)+len(wildcardMatched)+1)
	seenID := make(map[int64]bool, len(exactMatched)+len(wildcardMatched)+1)
	addCandidate := func(s model.AiProviderSite, exact bool) {
		if seenID[s.ID] {
			return
		}
		seenID[s.ID] = true
		idx, hasPref := prefRank[s.ID]
		if !hasPref {
			idx = len(modelPreferredSiteIDs) + 1000
		}
		combined = append(combined, rankedSite{
			site:      s,
			dedicated: dedicatedMap[s.ID],
			exact:     exact,
			healthy:   !strings.EqualFold(strings.TrimSpace(s.LastCheckStatus), "error"),
			prefIndex: idx,
		})
	}
	if explicitSite != nil {
		addCandidate(*explicitSite, true)
	}
	for _, s := range exactMatched {
		addCandidate(s, true)
	}
	for _, s := range wildcardMatched {
		addCandidate(s, false)
	}

	slices.SortStableFunc(combined, func(a, b rankedSite) int {
		if reqPreferredSiteID > 0 {
			aReq := a.site.ID == reqPreferredSiteID
			bReq := b.site.ID == reqPreferredSiteID
			if aReq != bReq {
				if aReq {
					return -1
				}
				return 1
			}
		}
		if a.healthy != b.healthy {
			if a.healthy {
				return -1
			}
			return 1
		}
		if a.dedicated != b.dedicated {
			if a.dedicated {
				return -1
			}
			return 1
		}
		if a.prefIndex != b.prefIndex {
			if a.prefIndex < b.prefIndex {
				return -1
			}
			return 1
		}
		if a.exact != b.exact {
			if a.exact {
				return -1
			}
			return 1
		}
		if a.site.Priority != b.site.Priority {
			if a.site.Priority > b.site.Priority {
				return -1
			}
			return 1
		}
		return 0
	})

	out := make([]model.AiProviderSite, len(combined))
	for i, item := range combined {
		out[i] = item.site
	}
	return out
}

// ProbeSite 探测站点连通性并尝试拉取上游可用模型列表（不产生任何计费）
func ProbeSite(ctx context.Context, site model.AiProviderSite) (status string, msg string, models []string) {
	if strings.TrimSpace(site.BaseURL) == "" {
		return "error", "站点 Base URL 为空", nil
	}
	proto := ResolveProtocol(site)
	if proto == "minimax_h3" {
		return ProbeMiniMaxH3Site(ctx, site.BaseURL, site.APIKey)
	}
	if strings.TrimSpace(site.APIKey) == "" {
		return "error", "尚未填写 API Key", nil
	}
	client := &http.Client{Timeout: 12 * time.Second, Transport: sharedGatewayTransport}
	root := normalizeRootURL(site.BaseURL)

	if proto == "sandai_cn" {
		probeURL := root + "/v2/generations/9223372036854775807"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		if err != nil {
			return "error", "构造 Sand AI 探测请求失败: " + err.Error(), nil
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(site.APIKey))
		resp, err := client.Do(req)
		if err != nil {
			return "error", "连接 Sand AI 中国站失败: " + err.Error(), nil
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if resp.StatusCode == http.StatusNotFound && strings.Contains(string(raw), "generation_not_found") || resp.StatusCode == http.StatusOK {
			return "ok", "Sand AI 中国站鉴权通过（MAGI-2 就绪）", []string{"magi-2"}
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return "error", fmt.Sprintf("Sand AI 鉴权失败 (HTTP %d)", resp.StatusCode), nil
		}
		return "error", fmt.Sprintf("Sand AI 探测返回 HTTP %d", resp.StatusCode), nil
	}

	if proto == "vidu" {
		probeURL := root + "/ent/v2/tasks/0/creations"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		if err != nil {
			return "error", "构造生数 Vidu 探测请求失败: " + err.Error(), nil
		}
		req.Header.Set("Authorization", "Token "+strings.TrimSpace(site.APIKey))
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "error", "连接生数 Vidu 官方失败: " + err.Error(), nil
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return "error", fmt.Sprintf("生数 Vidu 鉴权失败 (HTTP %d)", resp.StatusCode), nil
		}
		if resp.StatusCode == http.StatusOK || ((resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusNotFound) && json.Valid(raw)) {
			return "ok", "生数 Vidu 官方鉴权通过（Vidu Q4 就绪）", []string{"viduq4-preview"}
		}
		return "warn", fmt.Sprintf("生数 Vidu 探测返回 HTTP %d（不影响直接发起生成请求）", resp.StatusCode), nil
	}

	if proto == "kling" {
		probeURL := root + "/v1/videos/text2video?pageNum=1&pageSize=1"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		if err != nil {
			return "error", "构造快手可灵探测请求失败: " + err.Error(), nil
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(site.APIKey))
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "error", "连接快手可灵官方失败: " + err.Error(), nil
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return "error", fmt.Sprintf("快手可灵鉴权失败 (HTTP %d)", resp.StatusCode), nil
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return "ok", "快手可灵官方鉴权通过（Kling 4.0 就绪）", []string{"kling-4.0"}
		}
		return "warn", fmt.Sprintf("快手可灵探测返回 HTTP %d（不影响直接发起生成请求）", resp.StatusCode), nil
	}

	var probeURL string
	switch proto {
	case "volc_ark":
		probeURL = root + "/api/v3/models"
	case "dashscope":
		probeURL = root + "/compatible-mode/v1/models"
	case "zhipu":
		probeURL = root + "/api/paas/v4/models"
	case "gemini":
		probeURL = root + "/v1beta/models"
	case "anthropic":
		probeURL = root + "/v1/models"
	default:
		probeURL = root + "/v1/models"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return "error", err.Error(), nil
	}
	req.Header.Set("User-Agent", "BeikeAIGC-Gateway/1.0")
	req.Header.Set("Accept", "application/json")
	if proto == "anthropic" {
		req.Header.Set("x-api-key", site.APIKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	} else if proto == "gemini" {
		req.Header.Set("x-goog-api-key", site.APIKey)
	} else {
		req.Header.Set("Authorization", "Bearer "+site.APIKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "error", "连接失败: " + err.Error(), nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "error", fmt.Sprintf("API Key 鉴权失败 (HTTP %d)", resp.StatusCode), nil
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if json.Unmarshal(raw, &parsed) == nil {
		for _, d := range parsed.Data {
			if id := strings.TrimSpace(d.ID); id != "" && !slices.Contains(models, id) {
				models = append(models, id)
			}
		}
		for _, m := range parsed.Models {
			name := strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")
			if name != "" && !slices.Contains(models, name) {
				models = append(models, name)
			}
		}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if len(models) > 0 {
			return "ok", fmt.Sprintf("连通正常，已拉取 %d 个可用模型", len(models)), models
		}
		return "ok", "连通正常（该站点支持直接按模型 ID 路由调用）", nil
	}
	return "warn", fmt.Sprintf("站点已连通但 /models 返回 HTTP %d（不影响直接发起生成请求）", resp.StatusCode), nil
}

// DefaultJdGraphicCandidateImageModels 京东种草四宫格默认三级容灾模型顺序：
// 主用 gpt-image-2；gpt-image-2 大规模瘫痪时自动切 seedream-v5.5；最终兜底 seedream-v5-flash (doubao-seedream-5-0-flash-260915)。
var DefaultJdGraphicCandidateImageModels = []string{
	"gpt-image-2",
	"seedream-v5.5",
	"doubao-seedream-5-0-flash-260915",
}

// EstimateModelSiteUnitPriceRMB 计算指定站点调用指定模型的预估单次人民币成本（优先读取站点显式单价配置）。
func EstimateModelSiteUnitPriceRMB(site model.AiProviderSite, canonicalModel string) float64 {
	canon := strings.TrimSpace(canonicalModel)
	lower := strings.ToLower(canon)
	if len(site.ModelPrices) > 0 {
		if p, ok := site.ModelPrices[canon]; ok && p > 0 {
			return p
		}
		for k, v := range site.ModelPrices {
			if strings.ToLower(strings.TrimSpace(k)) == lower && v > 0 {
				return v
			}
		}
	}
	proto := ResolveProtocol(site)
	switch {
	case IsSeedream55Model(lower):
		if strings.Contains(lower, "flash") {
			if proto == "volc_ark" {
				return 0.16
			}
			return 0.24
		}
		if proto == "volc_ark" {
			return 0.22
		}
		return 0.40
	case lower == "gpt-image-2":
		return 0.38
	case lower == "gpt-image-2.5-flare":
		return 0.48
	case lower == "gpt-image-2.6-sunburst" || lower == "gpt-image-2.5-sunburst":
		return 0.65
	case strings.Contains(lower, "gemini-nano-banana-3-8k"):
		return 0.78
	case strings.Contains(lower, "gemini-nano-banana-3-4k"):
		return 0.42
	case strings.Contains(lower, "gemini-nano-banana-3"):
		return 0.32
	case strings.Contains(lower, "gemini-nano-banana-2"):
		return 0.28
	case strings.Contains(lower, "glm-5.3-flash") || strings.Contains(lower, "glm-4"):
		return 0.004
	case strings.Contains(lower, "gemini-4-hydrogen"):
		return 0.015
	default:
		return 0.45
	}
}

// CostAwareImageRouteOption 记录单条可用模型-站点路由及其预估单价。
type CostAwareImageRouteOption struct {
	ModelID       string  `json:"modelId"`
	SiteID        int64   `json:"siteId"`
	SiteName      string  `json:"siteName"`
	Protocol      string  `json:"protocol"`
	UnitPriceRMB  float64 `json:"unitPriceRmb"`
	Priority      int     `json:"priority"`
	CandidateRank int     `json:"candidateRank"`
}

// SelectCostAwareImageRoute 根据站点启用状态、项目隔离策略与真实单价（越低越优），在候选模型列表中挑选最优出图路由。
func SelectCostAwareImageRoute(
	sites []model.AiProviderSite,
	catalog []model.AiModelCatalogItem,
	candidateModels []string,
	rctx RouteMatchContext,
) (CostAwareImageRouteOption, []CostAwareImageRouteOption, bool) {
	if len(candidateModels) == 0 {
		candidateModels = DefaultJdGraphicCandidateImageModels
	}
	options := make([]CostAwareImageRouteOption, 0, len(candidateModels))
	for idx, rawModel := range candidateModels {
		trimmed := strings.TrimSpace(rawModel)
		if trimmed == "" {
			continue
		}
		canonical, meta := CanonicalizeModelInput(trimmed, catalog)
		var aliases []string
		var modelPrefs []int64
		if meta != nil {
			aliases = meta.Aliases
			modelPrefs = meta.PreferredSiteIDs
		}
		matchedSites := MatchSitesForModelWithContext(sites, canonical, aliases, 0, modelPrefs, rctx)
		if len(matchedSites) == 0 {
			continue
		}
		// 对同一模型遍历全部可用站点，取最便宜且可用站点（同价按优先级与顺序）
		bestSite := matchedSites[0]
		bestPrice := EstimateModelSiteUnitPriceRMB(bestSite, canonical)
		for _, s := range matchedSites[1:] {
			p := EstimateModelSiteUnitPriceRMB(s, canonical)
			if p < bestPrice-1e-6 || (p <= bestPrice+1e-6 && s.Priority > bestSite.Priority) {
				bestSite = s
				bestPrice = p
			}
		}
		options = append(options, CostAwareImageRouteOption{
			ModelID:       canonical,
			SiteID:        bestSite.ID,
			SiteName:      bestSite.Name,
			Protocol:      ResolveProtocol(bestSite),
			UnitPriceRMB:  bestPrice,
			Priority:      bestSite.Priority,
			CandidateRank: idx,
		})
	}
	if len(options) == 0 {
		return CostAwareImageRouteOption{}, nil, false
	}
	slices.SortFunc(options, func(a, b CostAwareImageRouteOption) int {
		if a.UnitPriceRMB < b.UnitPriceRMB-1e-6 {
			return -1
		}
		if a.UnitPriceRMB > b.UnitPriceRMB+1e-6 {
			return 1
		}
		if a.Priority != b.Priority {
			if a.Priority > b.Priority {
				return -1
			}
			return 1
		}
		if a.CandidateRank < b.CandidateRank {
			return -1
		}
		if a.CandidateRank > b.CandidateRank {
			return 1
		}
		return 0
	})
	return options[0], options, true
}
