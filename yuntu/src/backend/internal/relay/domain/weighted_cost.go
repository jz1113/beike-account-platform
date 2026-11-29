package domain

import (
	"math"
)

type WeightedCostSummary struct {
	AvgCostCNYMicros    int64
	AvgCostInCNYMicros  int64
	AvgCostOutCNYMicros int64
	SellCNYMicros       int64
	AvgMarginBp         int
	AvgMarginPercent    float64
	SuggestedPoints     float64
	SuggestedInPoints   float64
	SuggestedOutPoints  float64
	WeightSource        string
	HealthyCount        int
	LossCount           int
	LowMarginCount      int
}

// ComputeWeightedChannelCosts 按设置的平均口径与路由策略，计算多渠道加权人民币成本及建议积分售价。
func ComputeWeightedChannelCosts(
	mode, strategy string,
	pointsPerYuan, minMarginBp int,
	price ModelPrice,
	margins []MarginHealth,
) WeightedCostSummary {
	if len(margins) == 0 {
		return WeightedCostSummary{}
	}
	if pointsPerYuan <= 0 {
		pointsPerYuan = DefaultPointsPerYuan
	}
	if minMarginBp <= 0 {
		minMarginBp = DefaultMinMarginBp
	}
	mode = NormalizeCostAveragingMode(mode)

	var summary WeightedCostSummary
	eligible := make([]int, 0, len(margins))
	for i := range margins {
		margins[i].WeightShare = 0
		if margins[i].IsLoss {
			summary.LossCount++
		} else if margins[i].IsLowMargin {
			summary.LowMarginCount++
		} else {
			summary.HealthyCount++
		}
		if margins[i].VerifiedStatus == "passed" || margins[i].VerifiedStatus == "bypassed" {
			eligible = append(eligible, i)
		}
	}
	if len(eligible) == 0 {
		for i := range margins {
			eligible = append(eligible, i)
		}
	}

	rawWeights := make([]float64, len(margins))
	switch mode {
	case "worst":
		maxIdx := eligible[0]
		for _, idx := range eligible[1:] {
			if margins[idx].CostCNYMicros > margins[maxIdx].CostCNYMicros {
				maxIdx = idx
			}
		}
		rawWeights[maxIdx] = 1
		summary.WeightSource = "worst"
	case "lowest":
		minCost := margins[eligible[0]].CostCNYMicros
		for _, idx := range eligible[1:] {
			if margins[idx].CostCNYMicros < minCost {
				minCost = margins[idx].CostCNYMicros
			}
		}
		for _, idx := range eligible {
			if margins[idx].CostCNYMicros == minCost {
				w := margins[idx].Weight
				if w <= 0 {
					w = 100
				}
				rawWeights[idx] = float64(w)
			}
		}
		summary.WeightSource = "lowest"
	case "simple_avg":
		firstWeight := margins[eligible[0]].Weight
		sameWeight := true
		for _, idx := range eligible {
			w := margins[idx].Weight
			if w <= 0 {
				w = 100
			}
			if w != firstWeight {
				sameWeight = false
			}
			rawWeights[idx] = float64(w)
		}
		if sameWeight {
			summary.WeightSource = "equal_weight"
		} else {
			summary.WeightSource = "channel_weight"
		}
	default: // weighted
		var totalCalls int
		for _, idx := range eligible {
			if margins[idx].RecentCalls > 0 {
				totalCalls += margins[idx].RecentCalls
			}
		}
		if totalCalls > 0 {
			for _, idx := range eligible {
				if margins[idx].RecentCalls > 0 {
					rawWeights[idx] = float64(margins[idx].RecentCalls)
				}
			}
			summary.WeightSource = "recent_traffic"
		} else if strategy == "priority_first" {
			maxPri := margins[eligible[0]].Priority
			for _, idx := range eligible[1:] {
				if margins[idx].Priority > maxPri {
					maxPri = margins[idx].Priority
				}
			}
			for _, idx := range eligible {
				if margins[idx].Priority == maxPri {
					w := margins[idx].Weight
					if w <= 0 {
						w = 100
					}
					rawWeights[idx] = float64(w)
				}
			}
			summary.WeightSource = "priority_weight"
		} else {
			minCost := margins[eligible[0]].CostCNYMicros
			for _, idx := range eligible[1:] {
				if margins[idx].CostCNYMicros < minCost {
					minCost = margins[idx].CostCNYMicros
				}
			}
			threshold := minCost + minCost/20
			for _, idx := range eligible {
				if margins[idx].CostCNYMicros <= threshold {
					w := margins[idx].Weight
					if w <= 0 {
						w = 100
					}
					rawWeights[idx] = float64(w)
				}
			}
			summary.WeightSource = "cost_weight"
		}
	}

	var sumWeight float64
	for _, w := range rawWeights {
		sumWeight += w
	}
	if sumWeight <= 0 {
		for _, idx := range eligible {
			rawWeights[idx] = 1
			sumWeight += 1
		}
	}

	var avgCost, avgInCost, avgOutCost float64
	for i := range margins {
		if rawWeights[i] <= 0 {
			continue
		}
		share := rawWeights[i] / sumWeight
		margins[i].WeightShare = math.Round(share*1000.0) / 10.0
		avgCost += share * float64(margins[i].CostCNYMicros)
		inMic := int64(math.Round(margins[i].CostInCNYYuan * float64(MicrosPerYuan)))
		outMic := int64(math.Round(margins[i].CostOutCNYYuan * float64(MicrosPerYuan)))
		avgInCost += share * float64(inMic)
		avgOutCost += share * float64(outMic)
	}

	summary.AvgCostCNYMicros = int64(math.Round(avgCost))
	summary.AvgCostInCNYMicros = int64(math.Round(avgInCost))
	summary.AvgCostOutCNYMicros = int64(math.Round(avgOutCost))
	summary.SellCNYMicros = margins[eligible[0]].SellCNYMicros

	if summary.SellCNYMicros <= 0 {
		summary.AvgMarginBp = -10000
	} else {
		summary.AvgMarginBp = int(((summary.SellCNYMicros - summary.AvgCostCNYMicros) * 10000) / summary.SellCNYMicros)
	}
	summary.AvgMarginPercent = math.Round(float64(summary.AvgMarginBp)/10.0) / 10.0

	if price.Billing == "token" {
		sugMic := SuggestPriceMicrosByBilling(summary.AvgCostCNYMicros, pointsPerYuan, minMarginBp, "token")
		sugIn := SuggestPriceMicrosByBilling(summary.AvgCostInCNYMicros, pointsPerYuan, minMarginBp, "token")
		sugOut := SuggestPriceMicrosByBilling(summary.AvgCostOutCNYMicros, pointsPerYuan, minMarginBp, "token")
		summary.SuggestedPoints = float64(sugMic) / float64(MicrosPerPoint)
		summary.SuggestedInPoints = float64(sugIn) / float64(MicrosPerPoint)
		summary.SuggestedOutPoints = float64(sugOut) / float64(MicrosPerPoint)
	} else {
		sugMic := SuggestPriceMicrosByBilling(summary.AvgCostCNYMicros, pointsPerYuan, minMarginBp, price.Billing)
		summary.SuggestedPoints = float64(sugMic) / float64(MicrosPerPoint)
	}
	return summary
}

// CalculateUsagePointsMicros 根据模型定价和实际用量计算应扣平台微积分（保证有效调用至少扣 1 微积分）。
