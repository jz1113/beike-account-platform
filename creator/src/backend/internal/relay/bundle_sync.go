package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/network"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

const relayBundleVersion = 1

// RelayBundleChannel 描述可跨环境重新密封加密的算力渠道完整配置快照。
type RelayBundleChannel struct {
	ID               string                `json:"id"`
	Name             string                `json:"name"`
	Protocol         string                `json:"protocol"`
	BillingCurrency  string                `json:"billingCurrency"`
	QuotaPerUSD      int64                 `json:"quotaPerUsd"`
	CustomFXRate     string                `json:"customFxRate,omitempty"`
	BaseURL          string                `json:"baseUrl"`
	APIKeys          []string              `json:"apiKeys"`
	CostFactor       float64               `json:"costFactor"`
	BalanceRaw       float64               `json:"balanceRaw"`
	BalanceCNYCents  int64                 `json:"balanceCnyCents"`
	BalanceQueryMode string                `json:"balanceQueryMode"`
	UpstreamUserID   string                `json:"upstreamUserId,omitempty"`
	SystemToken      string                `json:"systemToken,omitempty"`
	Priority         int                   `json:"priority"`
	Weight           int                   `json:"weight"`
	Status           string                `json:"status"`
	Bindings         []ChannelModelBinding `json:"bindings"`
}

// RelayBundle 描述可跨机器迁移的平台算力配置快照（计费规则、模型广场定价、算力渠道与绑定）。
type RelayBundle struct {
	Version     int                        `json:"version"`
	Pricing     relaydomain.PricingSetting `json:"pricing"`
	ModelPrices []relaydomain.ModelPrice   `json:"modelPrices"`
	Channels    []RelayBundleChannel       `json:"channels"`
}

// RelayImportSummary 返回导入后的脱敏统计，供部署脚本验证。
type RelayImportSummary struct {
	Channels            int `json:"channels"`
	Bindings            int `json:"bindings"`
	ModelPrices         int `json:"modelPrices"`
	ActiveCatalogModels int `json:"activeCatalogModels"`
}

type sealedBundleChannel struct {
	channel        RelayBundleChannel
	baseURL        string
	protocol       string
	currency       string
	quotaPerUSD    int64
	costFactor     float64
	priority       int
	weight         int
	status         string
	queryMode      string
	keysRef        string
	systemTokenRef string
}

// ExportRelayBundle 读取当前算力渠道、绑定、广场定价与计费参数，并在本机解密上游凭据以便跨环境安全重封装。
func ExportRelayBundle(ctx context.Context, cfg config.Config) (RelayBundle, error) {
	store, err := openRelayStore(cfg)
	if err != nil {
		return RelayBundle{}, err
	}
	defer store.close()

	pricing, err := LoadPricingSetting(ctx, store.db)
	if err != nil {
		return RelayBundle{}, err
	}
	prices, err := exportModelPrices(ctx, store.db)
	if err != nil {
		return RelayBundle{}, err
	}
	channels, err := exportBundleChannels(ctx, store.db, cfg)
	if err != nil {
		return RelayBundle{}, err
	}
	return RelayBundle{
		Version:     relayBundleVersion,
		Pricing:     pricing,
		ModelPrices: prices,
		Channels:    channels,
	}, nil
}

// ImportRelayBundle 使用目标环境独立密钥重新密封渠道凭据，并在单事务内幂等写入算力配置与模型目录。
func ImportRelayBundle(ctx context.Context, cfg config.Config, bundle RelayBundle) (RelayImportSummary, error) {
	if bundle.Version != relayBundleVersion {
		return RelayImportSummary{}, fmt.Errorf("不支持的配置快照版本: %d", bundle.Version)
	}
	sealed, err := sealBundleChannels(cfg, bundle.Channels)
	if err != nil {
		return RelayImportSummary{}, err
	}
	store, err := openRelayStore(cfg)
	if err != nil {
		return RelayImportSummary{}, err
	}
	defer store.close()

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return RelayImportSummary{}, err
	}
	defer func() { _ = tx.Rollback() }()

	ts := nowTS()
	if err := upsertBundlePricing(ctx, tx, bundle.Pricing, ts); err != nil {
		return RelayImportSummary{}, err
	}
	priceCount, err := upsertBundlePrices(ctx, tx, bundle.ModelPrices, ts)
	if err != nil {
		return RelayImportSummary{}, err
	}
	bindingCount, err := upsertBundleChannels(ctx, tx, sealed, ts)
	if err != nil {
		return RelayImportSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return RelayImportSummary{}, err
	}

	_, catalogItems, err := LoadUserCatalog(ctx, store.db, cfg.Root)
	if err != nil {
		return RelayImportSummary{}, err
	}
	return RelayImportSummary{
		Channels:            len(sealed),
		Bindings:            bindingCount,
		ModelPrices:         priceCount,
		ActiveCatalogModels: len(catalogItems),
	}, nil
}

func sealBundleChannels(cfg config.Config, channels []RelayBundleChannel) ([]sealedBundleChannel, error) {
	out := make([]sealedBundleChannel, 0, len(channels))
	for _, ch := range channels {
		id := strings.TrimSpace(ch.ID)
		name := strings.TrimSpace(ch.Name)
		baseURL := strings.TrimRight(strings.TrimSpace(ch.BaseURL), "/")
		if id == "" || name == "" || baseURL == "" {
			return nil, errors.New("导入配置包含缺少 ID、名称或地址的渠道")
		}
		if cfg.Production() && !network.SafeURL(baseURL) {
			return nil, fmt.Errorf("生产模式下渠道 %s Base URL 非安全公网 HTTPS 地址", name)
		}
		cleaned := make([]string, 0, len(ch.APIKeys))
		for _, k := range ch.APIKeys {
			if trimmed := strings.TrimSpace(k); trimmed != "" {
				cleaned = append(cleaned, trimmed)
			}
		}
		if len(cleaned) == 0 {
			return nil, fmt.Errorf("渠道 %s 缺少有效上游 API Key", name)
		}
		encoded, _ := json.Marshal(cleaned)
		keysRef, err := auth.StoreChannelCredential(cfg, id, baseURL, auth.ChannelKeyPool, string(encoded))
		if err != nil {
			return nil, err
		}
		var sysRef string
		if trimmedSys := strings.TrimSpace(ch.SystemToken); trimmedSys != "" {
			sysRef, err = auth.StoreChannelCredential(cfg, id, baseURL, auth.ChannelSystemToken, trimmedSys)
			if err != nil {
				return nil, err
			}
		}
		proto := strings.ToLower(strings.TrimSpace(ch.Protocol))
		if proto == "" {
			proto = "openai"
		}
		quotaPerUSD := ch.QuotaPerUSD
		if quotaPerUSD <= 0 {
			quotaPerUSD = relaydomain.DefaultQuotaPerUSD
		}
		costFactor := ch.CostFactor
		if costFactor <= 0 {
			costFactor = 1.0
		}
		priority := ch.Priority
		if priority <= 0 {
			priority = 100
		}
		weight := ch.Weight
		if weight <= 0 {
			weight = 100
		}
		status := "enabled"
		if strings.EqualFold(strings.TrimSpace(ch.Status), "disabled") {
			status = "disabled"
		}
		out = append(out, sealedBundleChannel{
			channel:        ch,
			baseURL:        baseURL,
			protocol:       proto,
			currency:       relaydomain.NormalizeBillingCurrency(ch.BillingCurrency),
			quotaPerUSD:    quotaPerUSD,
			costFactor:     costFactor,
			priority:       priority,
			weight:         weight,
			status:         status,
			queryMode:      normalizeBalanceQueryMode(ch.BalanceQueryMode),
			keysRef:        keysRef,
			systemTokenRef: sysRef,
		})
	}
	return out, nil
}
