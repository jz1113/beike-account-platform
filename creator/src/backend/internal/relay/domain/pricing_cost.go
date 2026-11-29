package domain

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// EvaluateChannelMarginWithOut 评估单渠道（含对话模型分离输入/输出成本覆写）的折算成本与毛利状态。
func EvaluateChannelMarginWithOut(
	channelID, channelName string,
	fx ChannelFX,
	bindingOverrideCurrency string,
	bindingOverrideMicros, bindingOverrideOutMicros int64,
	price ModelPrice,
	setting PricingSetting,
) MarginHealth {
	pointsPerYuan := setting.PointsPerYuan
	if pointsPerYuan <= 0 {
		pointsPerYuan = DefaultPointsPerYuan
	}
	minMarginBp := setting.MinMarginBp
	if minMarginBp <= 0 {
		minMarginBp = DefaultMinMarginBp
	}
	factor := fx.CostFactor
	if factor <= 0 {
		factor = 1.0
	}

	isCustomOverride := bindingOverrideMicros > 0 || bindingOverrideOutMicros > 0
	inCost := resolveUnitCost(bindingOverrideMicros, bindingOverrideCurrency, price.OfficialCostMicros, price.OfficialCostCurrency, fx)
	outCost := inCost
	if price.Billing == "token" {
		inCost, outCost = resolveTokenCosts(bindingOverrideMicros, bindingOverrideOutMicros, bindingOverrideCurrency, price, fx)
	}
	effectiveCurrency := inCost.currency
	rate, _ := EffectiveFX(fx, setting.USDToCNYRate)

	var costCNYMicros, costInCNYMicros, costOutCNYMicros, sellCNYMicros int64
	var rawInMicros, rawOutMicros int64
	var suggestedMicros, suggestedInMicros, suggestedOutMicros int64
	var sellInCNY, sellOutCNY int64

	if price.Billing == "token" {
		rawInMicros, rawOutMicros = inCost.micros, outCost.micros
		costInCNYMicros = ConvertMicrosUnitToCNYMicros(rawInMicros, effectiveCurrency, fx, setting.USDToCNYRate)
		costOutCNYMicros = ConvertMicrosUnitToCNYMicros(rawOutMicros, outCost.currency, fx, setting.USDToCNYRate)
		// 3:1 综合值用于展示与比较，准入须分别检查输入和输出。
		costCNYMicros = int64(math.Round(0.75*float64(costInCNYMicros) + 0.25*float64(costOutCNYMicros)))
		sellInCNY = PointsMicrosToCNYMicros(price.PriceInMicros, pointsPerYuan)
		sellOutCNY = PointsMicrosToCNYMicros(price.PriceOutMicros, pointsPerYuan)
		sellCNYMicros = int64(math.Round(0.75*float64(sellInCNY) + 0.25*float64(sellOutCNY)))
		suggestedMicros = SuggestPriceMicrosByBilling(costCNYMicros, pointsPerYuan, minMarginBp, "token")
		suggestedInMicros = SuggestPriceMicrosByBilling(costInCNYMicros, pointsPerYuan, minMarginBp, "token")
		suggestedOutMicros = SuggestPriceMicrosByBilling(costOutCNYMicros, pointsPerYuan, minMarginBp, "token")
	} else {
		rawInMicros = inCost.micros
		costCNYMicros = ConvertMicrosUnitToCNYMicros(rawInMicros, effectiveCurrency, fx, setting.USDToCNYRate)
		costInCNYMicros = costCNYMicros
		sellCNYMicros = PointsMicrosToCNYMicros(price.PriceMicros, pointsPerYuan)
		suggestedMicros = SuggestPriceMicrosByBilling(costCNYMicros, pointsPerYuan, minMarginBp, price.Billing)
	}

	var marginBp int
	isLoss := false
	isLowMargin := false
	if sellCNYMicros <= 0 {
		isLoss = costCNYMicros > 0
		isLowMargin = isLoss
		marginBp = -10000
	} else {
		marginBp = int(((sellCNYMicros - costCNYMicros) * 10000) / sellCNYMicros)
		if costCNYMicros >= sellCNYMicros {
			isLoss = true
			isLowMargin = true
		} else if marginBp < minMarginBp {
			isLowMargin = true
		}
	}
	if price.Billing == "token" {
		for _, side := range [][2]int64{{costInCNYMicros, sellInCNY}, {costOutCNYMicros, sellOutCNY}} {
			cost, sell := side[0], side[1]
			if cost > 0 && cost >= sell {
				isLoss, isLowMargin = true, true
			} else if sell > 0 && (sell-cost)*10000/sell < int64(minMarginBp) {
				isLowMargin = true
			}
		}
	}

	return MarginHealth{
		ChannelID:                 channelID,
		ChannelName:               channelName,
		CostCNYMicros:             costCNYMicros,
		SellCNYMicros:             sellCNYMicros,
		MarginBp:                  marginBp,
		MarginPercent:             math.Round(float64(marginBp)/10.0) / 10.0,
		IsLoss:                    isLoss,
		IsLowMargin:               isLowMargin,
		SuggestedPoints:           float64(suggestedMicros) / float64(MicrosPerPoint),
		SuggestedMicros:           suggestedMicros,
		SuggestedInPoints:         float64(suggestedInMicros) / float64(MicrosPerPoint),
		SuggestedOutPoints:        float64(suggestedOutMicros) / float64(MicrosPerPoint),
		EffectiveCurrency:         effectiveCurrency,
		EffectiveOutCurrency:      outCost.currency,
		UnitCostCurrency:          bindingOverrideCurrency,
		ChannelBillingCurrency:    NormalizeBillingCurrency(fx.BillingCurrency),
		UnitCostOverrideMicros:    bindingOverrideMicros,
		UnitCostOutOverrideMicros: bindingOverrideOutMicros,
		EffectiveFXRate:           rate,
		CostFactor:                factor,
		RawUnitCost:               RawUnitToFloat(rawInMicros, effectiveCurrency),
		RawUnitCostOut:            RawUnitToFloat(rawOutMicros, outCost.currency),
		CostInCNYYuan:             float64(costInCNYMicros) / float64(MicrosPerYuan),
		CostOutCNYYuan:            float64(costOutCNYMicros) / float64(MicrosPerYuan),
		EffectiveCostYuan:         float64(costCNYMicros) / float64(MicrosPerYuan),
		EffectiveSellYuan:         float64(sellCNYMicros) / float64(MicrosPerYuan),
		IsCustomOverride:          isCustomOverride,
	}
}

// WeightedCostSummary 描述多渠道加权换算后的模型综合成本、毛利与建议售价。
func CalculateUsagePointsMicros(price ModelPrice, units float64, promptTokens, completionTokens int64) int64 {
	if price.Billing == "token" {
		if promptTokens < 0 {
			promptTokens = 0
		}
		if completionTokens < 0 {
			completionTokens = 0
		}
		if promptTokens == 0 && completionTokens == 0 {
			return 0
		}
		inCost := (float64(promptTokens) / 1_000_000.0) * float64(price.PriceInMicros)
		outCost := (float64(completionTokens) / 1_000_000.0) * float64(price.PriceOutMicros)
		total := int64(math.Round(inCost + outCost))
		if total <= 0 && (promptTokens+completionTokens) > 0 {
			return 1
		}
		return total
	}

	if units <= 0 {
		units = 1
	}
	total := int64(math.Round(units * float64(price.PriceMicros)))
	if total <= 0 && price.PriceMicros > 0 {
		return 1
	}
	return total
}

// ComputeActualCostCNYMicros 双轨计算本次调用的真实折算人民币成本：
// 轨道 A：上游回执了实扣金额或配额（upstream_receipt）
// 轨道 B：按实际用量 × 渠道/模型单价折算（calculated_by_usage）
func ComputeActualCostCNYMicros(
	rawUpstreamCost float64,
	rawCurrency string,
	fx ChannelFX,
	globalUSDToCNY float64,
	bindingOverrideCurrency string,
	bindingOverrideMicros int64,
	price ModelPrice,
	units float64,
	promptTokens, completionTokens int64,
) (costCNYMicros int64, costSource string, usedRawCost float64, usedCurrency string) {
	return ComputeActualCostCNYMicrosWithOut(
		rawUpstreamCost, rawCurrency, fx, globalUSDToCNY,
		bindingOverrideCurrency, bindingOverrideMicros, 0,
		price, units, promptTokens, completionTokens,
	)
}

// ComputeActualCostCNYMicrosWithOut 双轨计算本次调用的真实折算人民币成本（支持分离输入/输出 Token 单价）。
func ComputeActualCostCNYMicrosWithOut(
	rawUpstreamCost float64,
	rawCurrency string,
	fx ChannelFX,
	globalUSDToCNY float64,
	bindingOverrideCurrency string,
	bindingOverrideMicros, bindingOverrideOutMicros int64,
	price ModelPrice,
	units float64,
	promptTokens, completionTokens int64,
) (costCNYMicros int64, costSource string, usedRawCost float64, usedCurrency string) {
	if rawUpstreamCost > 0 {
		cur := NormalizeBillingCurrency(rawCurrency)
		if strings.TrimSpace(rawCurrency) == "" {
			cur = NormalizeBillingCurrency(fx.BillingCurrency)
		}
		return ConvertAmountToCNYMicros(rawUpstreamCost, cur, fx, globalUSDToCNY), "upstream_receipt", rawUpstreamCost, cur
	}

	inCost := resolveUnitCost(bindingOverrideMicros, bindingOverrideCurrency, price.OfficialCostMicros, price.OfficialCostCurrency, fx)
	unitCur := inCost.currency

	if price.Billing == "token" {
		if promptTokens < 0 {
			promptTokens = 0
		}
		if completionTokens < 0 {
			completionTokens = 0
		}
		if promptTokens+completionTokens <= 0 {
			return 0, "calculated_by_usage", 0, unitCur
		}
		inCost, outCost := resolveTokenCosts(bindingOverrideMicros, bindingOverrideOutMicros, bindingOverrideCurrency, price, fx)
		perInCNY := ConvertMicrosUnitToCNYMicros(inCost.micros, inCost.currency, fx, globalUSDToCNY)
		perOutCNY := ConvertMicrosUnitToCNYMicros(outCost.micros, outCost.currency, fx, globalUSDToCNY)
		inQty := float64(promptTokens) / 1_000_000.0
		outQty := float64(completionTokens) / 1_000_000.0
		costCNYMicros = int64(math.Round(float64(perInCNY)*inQty + float64(perOutCNY)*outQty))
		if inCost.currency != outCost.currency {
			// Different currencies cannot be added as a raw amount. Audit the
			// calculated CNY equivalent, including the channel discount, instead.
			return costCNYMicros, "calculated_by_usage", float64(costCNYMicros) / float64(MicrosPerYuan), "CNY"
		}
		rawTotal := RawUnitToFloat(inCost.micros, inCost.currency)*inQty + RawUnitToFloat(outCost.micros, outCost.currency)*outQty
		return costCNYMicros, "calculated_by_usage", rawTotal, inCost.currency
	}

	unitMicros := inCost.micros
	qty := units
	if qty <= 0 {
		qty = 1
	}

	perUnitCNY := ConvertMicrosUnitToCNYMicros(unitMicros, unitCur, fx, globalUSDToCNY)
	costCNYMicros = int64(math.Round(float64(perUnitCNY) * qty))
	var rawTotal float64
	if unitCur == "QUOTA" {
		rawTotal = float64(unitMicros) * qty
	} else {
		rawTotal = (float64(unitMicros) / float64(MicrosPerYuan)) * qty
	}
	return costCNYMicros, "calculated_by_usage", rawTotal, unitCur
}

// ParseCustomFXRate 解析渠道 CustomFXRate 字符串。
func ParseCustomFXRate(raw string) float64 {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

// ExtractUpstreamCost 从上游响应体或 usage 对象提取实扣金额及币种。
func ExtractUpstreamCost(data map[string]any) (float64, string) {
	if len(data) == 0 {
		return 0, ""
	}
	if usage, ok := data["usage"].(map[string]any); ok {
		if cost, cur := readCostFromMap(usage); cost > 0 {
			return cost, cur
		}
	}
	if billing, ok := data["billing"].(map[string]any); ok {
		if cost, cur := readCostFromMap(billing); cost > 0 {
			return cost, cur
		}
	}
	return readCostFromMap(data)
}

func readCostFromMap(m map[string]any) (float64, string) {
	for _, key := range []string{"cost_usd", "total_cost_usd"} {
		if val := NumberValue(m[key]); val > 0 {
			return val, "USD"
		}
	}
	for _, key := range []string{"cost_cny", "cost_rmb"} {
		if val := NumberValue(m[key]); val > 0 {
			return val, "CNY"
		}
	}
	for _, key := range []string{"quota", "used_quota"} {
		if val := NumberValue(m[key]); val > 0 {
			return val, "QUOTA"
		}
	}
	for _, key := range []string{"cost", "total_cost"} {
		if val := NumberValue(m[key]); val > 0 {
			cur, _ := m["currency"].(string)
			return val, strings.ToUpper(strings.TrimSpace(cur))
		}
	}
	return 0, ""
}

func NumberValue(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	default:
		return 0
	}
}

// ExtractSettlementTokens 从结算附加的 usage 或原始响应体中兼容提取输入、输出与总 Token 数。
func ExtractSettlementTokens(data map[string]any) (promptTokens, completionTokens, totalTokens int64) {
	usage := settlementUsageObject(data)
	if len(usage) == 0 {
		return 0, 0, 0
	}
	prompt := firstPositiveUsageNumber(usage, "prompt_tokens", "promptTokens", "input_tokens", "inputTokens", "promptTokenCount")
	if firstPositiveUsageNumber(usage, "prompt_tokens", "promptTokens") == 0 {
		prompt += firstPositiveUsageNumber(usage, "cache_creation_input_tokens") + firstPositiveUsageNumber(usage, "cache_read_input_tokens")
	}
	completion := firstPositiveUsageNumber(usage, "completion_tokens", "completionTokens", "output_tokens", "outputTokens", "candidatesTokenCount")
	if thoughts := firstPositiveUsageNumber(usage, "thoughtsTokenCount"); thoughts > 0 && firstPositiveUsageNumber(usage, "completion_tokens", "completionTokens") == 0 {
		completion += thoughts
	}
	total := firstPositiveUsageNumber(usage, "total_tokens", "totalTokens", "totalTokenCount")
	if total == 0 {
		total = prompt + completion
	}
	return int64(math.Round(prompt)), int64(math.Round(completion)), int64(math.Round(total))
}

func settlementUsageObject(data map[string]any) map[string]any {
	if len(data) == 0 {
		return nil
	}
	for _, key := range []string{"usage", "usageMetadata"} {
		if m, ok := data[key].(map[string]any); ok {
			return m
		}
	}
	for _, parent := range []string{"data", "response"} {
		if nested, ok := data[parent].(map[string]any); ok {
			for _, key := range []string{"usage", "usageMetadata"} {
				if m, ok := nested[key].(map[string]any); ok {
					return m
				}
			}
		}
	}
	if firstPositiveUsageNumber(data,
		"prompt_tokens", "promptTokens", "input_tokens", "inputTokens", "promptTokenCount",
		"cache_creation_input_tokens", "cache_read_input_tokens",
		"completion_tokens", "completionTokens", "output_tokens", "outputTokens", "candidatesTokenCount", "thoughtsTokenCount",
		"total_tokens", "totalTokens", "totalTokenCount",
	) > 0 {
		return data
	}
	return nil
}

func firstPositiveUsageNumber(m map[string]any, keys ...string) float64 {
	for _, key := range keys {
		if v := NumberValue(m[key]); v > 0 {
			return v
		}
	}
	return 0
}
