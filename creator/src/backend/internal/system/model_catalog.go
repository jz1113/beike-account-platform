package system

import (
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
)

type catalogModel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ShortName   string `json:"shortName"`
	Category    string `json:"category"`
	IsVision    bool   `json:"isVision"`
	IsMulti     bool   `json:"isMultimodal"`
	IsThinking  bool   `json:"isThinking"`
	IsImage     bool   `json:"isImage"`
	IsVideo     bool   `json:"isVideo"`
	IsAudio     bool   `json:"isAudio,omitempty"`
	IsCustom    bool   `json:"isCustom,omitempty"`
	Provider    string `json:"provider"`
	OwnedBy     string `json:"owned_by"`
	Capability  string `json:"-"`
	displayRank int
}

var catalogCache struct {
	sync.Mutex
	root   string
	models []catalogModel
	byID   map[string]catalogModel
	rules  []catalogSelectionRule
}

type catalogSelectionRule struct {
	pattern *regexp.Regexp
	profile catalogModel
}

func loadCatalogSelectionRules(_ string, byID map[string]catalogModel) []catalogSelectionRule {
	entries := catalogclient.Catalog().SelectionRules
	rules := make([]catalogSelectionRule, 0, len(entries))
	for _, entry := range entries {
		profile, ok := byID[strings.ToLower(entry.Profile)]
		if entry.Profile == "voice" {
			profile = catalogModel{Category: "audio", Capability: "voice"}
			ok = true
		}
		pattern, err := regexp.Compile("(?i)^(?:" + entry.Pattern + ")$")
		if ok && err == nil {
			rules = append(rules, catalogSelectionRule{pattern: pattern, profile: profile})
		}
	}
	return rules
}

func loadApprovedModels(root string) []catalogModel {
	catalogCache.Lock()
	defer catalogCache.Unlock()
	if catalogCache.root == root && catalogCache.models != nil {
		return catalogCache.models
	}
	models := []catalogModel{}
	byID := map[string]catalogModel{}
	for _, entry := range catalogclient.Catalog().Models {
		category := entry.Capability
		if category == "multimodal" {
			category = "text"
		}
		model := catalogModel{ID: entry.ID, Name: entry.Name, ShortName: entry.ShortName, Category: category,
			IsVision: entry.Capability == "multimodal", IsMulti: entry.Capability == "multimodal", IsThinking: entry.IsThinking,
			IsImage: entry.Capability == "image", IsVideo: entry.Capability == "video", Provider: vendorLabel(entry.Vendor), OwnedBy: entry.Vendor, Capability: entry.Capability}
		models = append(models, model)
		byID[strings.ToLower(model.ID)] = model
	}
	catalogCache.root = root
	catalogCache.models = models
	catalogCache.byID = byID
	catalogCache.rules = loadCatalogSelectionRules(root, byID)
	return models
}

func selectableCatalogModel(root, id string) (catalogModel, bool) {
	if catalogclient.IsRetiredModel(id) {
		return catalogModel{}, false
	}
	loadApprovedModels(root)
	catalogCache.Lock()
	defer catalogCache.Unlock()
	leaf := strings.TrimSpace(id)
	if slash := strings.LastIndex(leaf, "/"); slash >= 0 {
		leaf = leaf[slash+1:]
	}
	if len(leaf) > 4 && strings.EqualFold(leaf[:4], "net-") {
		leaf = leaf[4:]
	}
	for rank, rule := range catalogCache.rules {
		if !rule.pattern.MatchString(leaf) {
			continue
		}
		if model, ok := catalogCache.byID[strings.ToLower(leaf)]; ok {
			model.displayRank = rank
			return model, true
		}
		model := rule.profile
		model.ID, model.Name, model.ShortName = id, id, id
		model.displayRank = rank
		return model, true
	}
	return catalogModel{}, false
}

func selectableCatalogModels(root string) []catalogModel {
	models := []catalogModel{}
	for _, entry := range loadApprovedModels(root) {
		if model, ok := selectableCatalogModel(root, entry.ID); ok && !providerSpecificCatalogModel(model.ID) {
			models = append(models, model)
		}
	}
	sortCatalogModels(models)
	return models
}

func sortCatalogModels(models []catalogModel) {
	sort.SliceStable(models, func(i, j int) bool { return models[i].displayRank < models[j].displayRank })
}

func providerSpecificCatalogModel(id string) bool {
	if gateway.IsFalVisionModel(id) {
		return true
	}
	switch id {
	case gateway.SandVideoModel, "gemini-omni-1.0-flash", "gemini-omni-1.1-flash", "gemini-omni-1.2-flash",
		"minimax-h3-max", "qwen-image-3", "muse-image", "minimax-h3-image":
		return true
	}
	return false
}

func vendorLabel(vendor string) string {
	switch vendor {
	case "openai":
		return "OpenAI"
	case "sandai":
		return "Sand AI"
	case "google":
		return "Google"
	case "bytedance":
		return "Bytedance"
	case "alibaba":
		return "Alibaba"
	case "midjourney":
		return "Midjourney"
	case "bfl":
		return "Black Forest Labs"
	case "kuaishou":
		return "Kuaishou"
	case "xai":
		return "xAI"
	case "minimax":
		return "MiniMax"
	case "anthropic":
		return "Anthropic"
	case "deepseek":
		return "DeepSeek"
	case "moonshot":
		return "Moonshot"
	case "vidu":
		return "Shengshu"
	case "zhipu":
		return "Zhipu"
	case "xiaomi":
		return "Xiaomi"
	case "openmoss":
		return "OpenMOSS"
	default:
		return vendor
	}
}

type modelPrice struct {
	PromptPer1k     float64 `json:"promptPer1k"`
	CompletionPer1k float64 `json:"completionPer1k"`
}

var pricingCache struct {
	sync.Mutex
	expires time.Time
	prices  map[string]modelPrice
}

func parseDefaultGroupPrices(raw map[string]any) map[string]modelPrice {
	prices := map[string]modelPrice{}
	groupRatio, _ := raw["group_ratio"].(map[string]any)
	ratio, ok := groupRatio["default"].(float64)
	rows, rowsOK := raw["data"].([]any)
	if !ok || !rowsOK || ratio <= 0 {
		return prices
	}
	for _, value := range rows {
		row, ok := value.(map[string]any)
		if !ok {
			continue
		}
		id, _ := row["model_name"].(string)
		modelRatio, ratioOK := row["model_ratio"].(float64)
		completion, completionOK := row["completion_ratio"].(float64)
		groups, _ := row["enable_groups"].([]any)
		if id == "" || row["quota_type"] != float64(0) || !ratioOK || modelRatio < 0 || !completionOK || completion < 0 || !slices.Contains(groups, any("default")) {
			continue
		}
		prices[strings.ToLower(id)] = modelPrice{
			PromptPer1k:     modelRatio * ratio * 0.002,
			CompletionPer1k: modelRatio * completion * ratio * 0.002,
		}
	}
	return prices
}

func pricingHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pricingCache.Lock()
		if pricingCache.prices != nil && time.Now().Before(pricingCache.expires) {
			prices := pricingCache.prices
			pricingCache.Unlock()
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "group": "default", "prices": prices})
			return
		}
		pricingCache.Unlock()

		reqCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, gateway.ComflyPricingURL, nil)
		if err != nil {
			httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{"success": false, "error": "上游报价地址无效"})
			return
		}
		client := network.SafeClient()
		client.Timeout = 10 * time.Second
		response, err := client.Do(req)
		if err != nil {
			httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{"success": false, "error": "拉取上游报价失败，请稍后重试"})
			return
		}
		defer response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{"success": false, "error": fmt.Sprintf("Comfly HTTP %d", response.StatusCode)})
			return
		}
		rawBytes, err := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
		if err != nil || len(rawBytes) > 4<<20 {
			httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{"success": false, "error": "上游报价响应无效或超过大小限制"})
			return
		}
		var raw map[string]any
		if err := json.Unmarshal(rawBytes, &raw); err != nil {
			httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{"success": false, "error": "解析上游报价响应失败"})
			return
		}
		prices := parseDefaultGroupPrices(raw)
		if len(prices) == 0 {
			httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{"success": false, "error": "Comfly 未返回默认分组报价"})
			return
		}
		pricingCache.Lock()
		pricingCache.prices = prices
		pricingCache.expires = time.Now().Add(5 * time.Minute)
		pricingCache.Unlock()
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "group": "default", "prices": prices})
	})
}
