package domain

import (
	"math"
	"strings"
)

const (
	// MicrosPerPoint 定义 1 平台积分等于 1,000,000 微积分。
	MicrosPerPoint int64 = 1_000_000
	// MicrosPerYuan 定义 ¥1.00 等于 1,000,000 微元人民币（1 分 = 10,000 微元）。
	MicrosPerYuan int64 = 1_000_000
	// CentsToMicrosYuan 将人民币「分」换算为微元。
	CentsToMicrosYuan int64 = 10_000

	DefaultPointsPerYuan     int     = 10
	DefaultUSDToCNYRate      float64 = 7.25
	DefaultMinMarginBp       int     = 3000 // 30.00%
	DefaultQuotaPerUSD       int64   = 500_000
	DefaultCostAveragingMode string  = "weighted"
)

// PricingSetting 描述全站统一的积分汇率、外汇汇率与防亏损配置。
type PricingSetting struct {
	PointsPerYuan     int     `json:"pointsPerYuan"`
	USDToCNYRate      float64 `json:"usdToCnyRate"`
	MinMarginBp       int     `json:"minMarginBp"`
	Strategy          string  `json:"strategy"`          // cost_first | priority_first
	CostAveragingMode string  `json:"costAveragingMode"` // weighted | simple_avg | lowest | worst
	LowBalanceCents   int64   `json:"lowBalanceCents"`
	UpdatedAt         string  `json:"updatedAt"`
}

// NormalizeCostAveragingMode 规范化多渠道成本平均换算口径。
func NormalizeCostAveragingMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "simple_avg", "lowest", "worst":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return DefaultCostAveragingMode
	}
}

// ChannelFX 描述单个上游渠道的计费币种与折算汇率参数。
type ChannelFX struct {
	BillingCurrency string  // CNY | USD | QUOTA
	QuotaPerUSD     int64   // 默认 500000 = $1
	CustomFXRate    float64 // >0 时覆盖全局 usdToCnyRate
	CostFactor      float64 // 折扣系数，例如 0.55
}

// ModelPrice 描述后台配置的模型统一售价与官方成本基准。
type ModelPrice struct {
	ModelID               string `json:"modelId"`
	Name                  string `json:"name"`
	Vendor                string `json:"vendor"`
	Modality              string `json:"modality"` // image | video | multimodal | voice
	Billing               string `json:"billing"`  // unit | token
	Unit                  string `json:"unit"`     // image | second | request | million_tokens
	OfficialCostCurrency  string `json:"officialCostCurrency"`
	OfficialCostMicros    int64  `json:"officialCostMicros"`    // 按 unit 或 1M input token 基准微币种金额
	OfficialCostOutMicros int64  `json:"officialCostOutMicros"` // 1M output token 基准微币种金额（0 时回退 OfficialCostMicros）
	PriceMicros           int64  `json:"priceMicros"`
	PriceInMicros         int64  `json:"priceInMicros"`
	PriceOutMicros        int64  `json:"priceOutMicros"`
	Description           string `json:"description"`
	Badge                 string `json:"badge"`
	Archived              bool   `json:"archived"`
	Source                string `json:"source"`
	Enabled               bool   `json:"enabled"`
	UpdatedAt             string `json:"updatedAt"`
}

// MarginHealth 描述某个（渠道 × 模型）在当前定价下的毛利健康状况。
type MarginHealth struct {
	ChannelID                 string  `json:"channelId"`
	ChannelName               string  `json:"channelName"`
	UpstreamModelID           string  `json:"upstreamModelId,omitempty"`
	ProtocolOverride          string  `json:"protocolOverride,omitempty"`
	EndpointOverride          string  `json:"endpointOverride,omitempty"`
	CostCNYMicros             int64   `json:"costCnyMicros"`
	SellCNYMicros             int64   `json:"sellCnyMicros"`
	MarginBp                  int     `json:"marginBp"`
	MarginPercent             float64 `json:"marginPercent"`
	IsLoss                    bool    `json:"isLoss"`
	IsLowMargin               bool    `json:"isLowMargin"`
	SuggestedPoints           float64 `json:"suggestedPoints"`
	SuggestedMicros           int64   `json:"suggestedMicros"`
	SuggestedInPoints         float64 `json:"suggestedInPoints"`
	SuggestedOutPoints        float64 `json:"suggestedOutPoints"`
	EffectiveCurrency         string  `json:"effectiveCurrency"`
	EffectiveOutCurrency      string  `json:"effectiveOutCurrency"`
	UnitCostCurrency          string  `json:"unitCostCurrency"`
	ChannelBillingCurrency    string  `json:"channelBillingCurrency"`
	UnitCostOverrideMicros    int64   `json:"unitCostOverrideMicros"`
	UnitCostOutOverrideMicros int64   `json:"unitCostOutOverrideMicros"`
	EffectiveFXRate           float64 `json:"effectiveFxRate"`
	CostFactor                float64 `json:"costFactor"`
	Priority                  int     `json:"priority"`
	Weight                    int     `json:"weight"`
	VerifiedStatus            string  `json:"verifiedStatus"`
	WeightShare               float64 `json:"weightShare"`
	RecentCalls               int     `json:"recentCalls"`
	RawUnitCost               float64 `json:"rawUnitCost"`
	RawUnitCostOut            float64 `json:"rawUnitCostOut"`
	CostInCNYYuan             float64 `json:"costInCnyYuan"`
	CostOutCNYYuan            float64 `json:"costOutCnyYuan"`
	EffectiveCostYuan         float64 `json:"effectiveCostYuan"`
	EffectiveSellYuan         float64 `json:"effectiveSellYuan"`
	IsCustomOverride          bool    `json:"isCustomOverride"`
}

// EffectiveFX 返回渠道生效的 USD→CNY 汇率与默认配额基数。
func EffectiveFX(fx ChannelFX, globalUSDToCNY float64) (rate float64, quotaPerUSD int64) {
	rate = fx.CustomFXRate
	if rate <= 0 {
		rate = globalUSDToCNY
	}
	if rate <= 0 {
		rate = DefaultUSDToCNYRate
	}
	quotaPerUSD = fx.QuotaPerUSD
	if quotaPerUSD <= 0 {
		quotaPerUSD = DefaultQuotaPerUSD
	}
	return rate, quotaPerUSD
}

// NormalizeBillingCurrency 规范化上游扣费币种为 CNY / USD / QUOTA。
func NormalizeBillingCurrency(raw string) string {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "USD", "$":
		return "USD"
	case "QUOTA", "POINT", "POINTS":
		return "QUOTA"
	default:
		return "CNY"
	}
}

// ConvertAmountToCNYMicros 将原始货币金额（或配额点）按渠道汇率和折扣系数折算为人民币微元（¥1 = 1,000,000 微元）。
func ConvertAmountToCNYMicros(rawAmount float64, rawCurrency string, fx ChannelFX, globalUSDToCNY float64) int64 {
	if rawAmount <= 0 {
		return 0
	}
	currency := NormalizeBillingCurrency(rawCurrency)
	if strings.TrimSpace(rawCurrency) == "" {
		currency = NormalizeBillingCurrency(fx.BillingCurrency)
	}
	rate, quotaPerUSD := EffectiveFX(fx, globalUSDToCNY)
	factor := fx.CostFactor
	if factor <= 0 {
		factor = 1.0
	}

	var baseYuan float64
	switch currency {
	case "USD":
		baseYuan = rawAmount * rate
	case "QUOTA":
		baseYuan = (rawAmount / float64(quotaPerUSD)) * rate
	default:
		baseYuan = rawAmount
	}
	micros := math.Round(baseYuan * factor * float64(MicrosPerYuan))
	if micros < 0 {
		return 0
	}
	return int64(micros)
}

// ConvertMicrosUnitToCNYMicros 将以「微币种」（1/1,000,000 对应币种单位，QUOTA 下为微配额或直接整数配额）表示的单价折算为人民币微元。
// 约定：UnitCostMicros 在 CNY/USD 下以 1/1,000,000 元或美元存储；在 QUOTA 下以「配额点 × 1」存储或由金额折算。
func ConvertMicrosUnitToCNYMicros(unitMicros int64, unitCurrency string, fx ChannelFX, globalUSDToCNY float64) int64 {
	if unitMicros <= 0 {
		return 0
	}
	currency := NormalizeBillingCurrency(unitCurrency)
	if strings.TrimSpace(unitCurrency) == "" {
		currency = NormalizeBillingCurrency(fx.BillingCurrency)
	}
	var rawAmount float64
	if currency == "QUOTA" {
		rawAmount = float64(unitMicros)
	} else {
		rawAmount = float64(unitMicros) / float64(MicrosPerYuan)
	}
	return ConvertAmountToCNYMicros(rawAmount, currency, fx, globalUSDToCNY)
}

// PointsMicrosToCNYMicros 将平台积分微值按汇率折算为人民币微元。
func PointsMicrosToCNYMicros(pointsMicros int64, pointsPerYuan int) int64 {
	if pointsMicros <= 0 {
		return 0
	}
	if pointsPerYuan <= 0 {
		pointsPerYuan = DefaultPointsPerYuan
	}
	return (pointsMicros + int64(pointsPerYuan)/2) / int64(pointsPerYuan)
}

// SuggestPriceMicrosByBilling 根据人民币成本、最低毛利率与计费模式反推建议售价：
// unit 维度（按张/按秒/按次）向上取整至整数积分；token 维度向上取整至 0.01 积分。
func SuggestPriceMicrosByBilling(costCNYMicros int64, pointsPerYuan, minMarginBp int, billing string) int64 {
	if costCNYMicros <= 0 {
		return 0
	}
	if pointsPerYuan <= 0 {
		pointsPerYuan = DefaultPointsPerYuan
	}
	if minMarginBp < 0 {
		minMarginBp = 0
	}
	if minMarginBp >= 9900 {
		minMarginBp = 9900
	}
	// sellCny = costCny / (1 - minMargin)
	numerator := float64(costCNYMicros) * 10000.0 * float64(pointsPerYuan)
	rawPointsMicros := numerator / float64(10000-minMarginBp)
	step := float64(MicrosPerPoint)
	if billing == "token" {
		step = 10_000.0
	}
	units := math.Ceil(rawPointsMicros/step - 1e-9)
	if units < 1 {
		units = 1
	}
	return int64(units) * int64(step)
}

func RawUnitToFloat(unitMicros int64, cur string) float64 {
	if unitMicros <= 0 {
		return 0
	}
	if NormalizeBillingCurrency(cur) == "QUOTA" {
		return float64(unitMicros)
	}
	return float64(unitMicros) / float64(MicrosPerYuan)
}

type unitCost struct {
	micros   int64
	currency string
}

func resolveUnitCost(override int64, overrideCurrency string, official int64, officialCurrency string, fx ChannelFX) unitCost {
	micros, currency := official, officialCurrency
	if override > 0 {
		micros, currency = override, overrideCurrency
	}
	if strings.TrimSpace(currency) == "" {
		currency = fx.BillingCurrency
	}
	return unitCost{micros, NormalizeBillingCurrency(currency)}
}

func resolveTokenCosts(bindingIn, bindingOut int64, currency string, price ModelPrice, fx ChannelFX) (in, out unitCost) {
	in = resolveUnitCost(bindingIn, currency, price.OfficialCostMicros, price.OfficialCostCurrency, fx)
	officialOut := price.OfficialCostOutMicros
	if officialOut <= 0 {
		officialOut = price.OfficialCostMicros
	}
	// Existing input-only overrides apply to both sides. An output-only override
	// leaves the official input cost and its currency intact.
	if bindingOut <= 0 && bindingIn > 0 {
		bindingOut = bindingIn
	}
	out = resolveUnitCost(bindingOut, currency, officialOut, price.OfficialCostCurrency, fx)
	return in, out
}
