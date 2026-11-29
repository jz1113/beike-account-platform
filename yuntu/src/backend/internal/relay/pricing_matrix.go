package relay

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"database/sql"
	"math"
	"strings"
	"time"
)

// ModelPricingMatrixItem 描述后台「模型广场 / 定价」页的单个模型全渠道毛利评估与展示元数据。
type ModelPricingMatrixItem struct {
	ModelID              string                     `json:"modelId"`
	Name                 string                     `json:"name"`
	Vendor               string                     `json:"vendor"`
	Modality             string                     `json:"modality"`
	Billing              string                     `json:"billing"`
	Unit                 string                     `json:"unit"`
	OfficialCostCurrency string                     `json:"officialCostCurrency"`
	OfficialCostYuan     float64                    `json:"officialCostYuan"`
	OfficialCostOutYuan  float64                    `json:"officialCostOutYuan"`
	PricePoints          float64                    `json:"pricePoints"`
	PriceInPoints        float64                    `json:"priceInPoints"`
	PriceOutPoints       float64                    `json:"priceOutPoints"`
	PriceCNYYuan         float64                    `json:"priceCnyYuan"`
	AvgCostCNYYuan       float64                    `json:"avgCostCnyYuan"`
	MinCostCNYYuan       float64                    `json:"minCostCnyYuan"`
	MaxCostCNYYuan       float64                    `json:"maxCostCnyYuan"`
	AvgMarginBp          int                        `json:"avgMarginBp"`
	AvgMarginPct         float64                    `json:"avgMarginPercent"`
	WorstMarginBp        int                        `json:"worstMarginBp"`
	WorstMarginPct       float64                    `json:"worstMarginPercent"`
	SuggestedPoints      float64                    `json:"suggestedPoints"`
	SuggestedInPoints    float64                    `json:"suggestedInPoints"`
	SuggestedOutPoints   float64                    `json:"suggestedOutPoints"`
	AvgWeightSource      string                     `json:"avgWeightSource"`
	BoundChannelCount    int                        `json:"boundChannelCount"`
	HealthyChannelCount  int                        `json:"healthyChannelCount"`
	LossChannelCount     int                        `json:"lossChannelCount"`
	Status               string                     `json:"status"` // healthy | partial_risk | low_margin | loss | unconfigured
	Enabled              bool                       `json:"enabled"`
	Description          string                     `json:"description"`
	Badge                string                     `json:"badge"`
	Archived             bool                       `json:"archived"`
	Source               string                     `json:"source"`
	ChannelMargins       []relaydomain.MarginHealth `json:"channelMargins"`
}

// BuildPricingMatrix 聚合全部标准模型及其绑定渠道的毛利健康度与加权平均换算结果。
func BuildPricingMatrix(ctx context.Context, db *sql.DB, root string) (relaydomain.PricingSetting, []ModelPricingMatrixItem, error) {
	if err := EnsureCatalogPricesSeeded(ctx, db, root); err != nil {
		return relaydomain.PricingSetting{}, nil, err
	}
	setting, err := LoadPricingSetting(ctx, db)
	if err != nil {
		return relaydomain.PricingSetting{}, nil, err
	}

	models, _, _ := LoadCatalog(root)
	nameByID := map[string]string{}
	vendorByID := map[string]string{}
	for _, m := range models {
		key := strings.ToLower(m.ID)
		nameByID[key] = m.Name
		vendorByID[key] = m.Vendor
	}

	priceRows, err := db.QueryContext(ctx, `
		SELECT "modelId", COALESCE("name", ''), COALESCE("vendor", ''), "modality", "billing", "unit", "officialCostCurrency",
		       "officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
		       COALESCE("description", ''), COALESCE("badge", ''), COALESCE("archived", 0), COALESCE("source", 'system'), "enabled", "updatedAt"
		FROM "ModelPrice"
		ORDER BY "modality" ASC, "modelId" ASC
	`)
	if err != nil {
		return setting, nil, err
	}
	defer priceRows.Close()

	prices := []relaydomain.ModelPrice{}
	for priceRows.Next() {
		if p, scanErr := scanModelPriceRow(priceRows); scanErr == nil {
			prices = append(prices, p)
		}
	}

	// 查询近 7 天真实成功调用量，供多渠道加权平均成本按实调流量占比计算。
	trafficCutoff := time.Now().UTC().Add(-7 * 24 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	trafficByModelChan := map[string]map[string]int{}
	if tRows, tErr := db.QueryContext(ctx, `
		SELECT lower("model"), "modality", "channelId", COUNT(1)
		FROM "RelayLog"
		WHERE "status" = 'success' AND "createdAt" >= ?
		GROUP BY lower("model"), "modality", "channelId"
	`, trafficCutoff); tErr == nil {
		defer tRows.Close()
		for tRows.Next() {
			var modName, modKind, cid string
			var cnt int
			if tRows.Scan(&modName, &modKind, &cid, &cnt) == nil {
				k := modKind + "|" + modName
				if trafficByModelChan[k] == nil {
					trafficByModelChan[k] = map[string]int{}
				}
				trafficByModelChan[k][cid] += cnt
			}
		}
	}

	bindRows, err := db.QueryContext(ctx, `
		SELECT b."canonicalModelId", b."modality", b."upstreamModelId", b."protocolOverride", b."endpointOverride",
		       c."id", c."name", c."billingCurrency", c."quotaPerUsd", c."customFxRate", c."costFactor", c."priority", c."weight",
		       b."unitCostCurrency", b."unitCostOverrideMicros", b."unitCostOutOverrideMicros", b."verifiedStatus"
		FROM "ChannelModelBinding" b
		JOIN "RelayChannel" c ON c."id" = b."channelId"
		WHERE b."enabled" = 1 AND c."status" = 'enabled'
	`)
	if err != nil {
		return setting, nil, err
	}
	defer bindRows.Close()

	type boundChan struct {
		channelID      string
		channelName    string
		upstreamModel  string
		protoOverride  string
		endptOverride  string
		priority       int
		weight         int
		verifiedStatus string
		fx             relaydomain.ChannelFX
		overrideCur    string
		overrideMic    int64
		overrideOutMic int64
	}
	bindingsByModel := map[string][]boundChan{}
	for bindRows.Next() {
		var modelID, modKind, upstreamModel, protoOvr, endptOvr, cid, cname, bcur, cfx, ocur, verified string
		var qUsd, omic, oOutMic int64
		var cfac float64
		var pri, wgt int
		if bindRows.Scan(
			&modelID, &modKind, &upstreamModel, &protoOvr, &endptOvr,
			&cid, &cname, &bcur, &qUsd, &cfx, &cfac, &pri, &wgt,
			&ocur, &omic, &oOutMic, &verified,
		) == nil {
			key := strings.ToLower(modelID)
			bindingsByModel[key] = append(bindingsByModel[key], boundChan{
				channelID:      cid,
				channelName:    cname,
				upstreamModel:  upstreamModel,
				protoOverride:  protoOvr,
				endptOverride:  endptOvr,
				priority:       pri,
				weight:         wgt,
				verifiedStatus: verified,
				fx: relaydomain.ChannelFX{
					BillingCurrency: bcur,
					QuotaPerUSD:     qUsd,
					CustomFXRate:    relaydomain.ParseCustomFXRate(cfx),
					CostFactor:      cfac,
				},
				overrideCur:    ocur,
				overrideMic:    omic,
				overrideOutMic: oOutMic,
			})
		}
	}

	items := make([]ModelPricingMatrixItem, 0, len(prices))
	for _, p := range prices {
		chans := bindingsByModel[strings.ToLower(p.ModelID)]
		officialOutMic := p.OfficialCostOutMicros
		if officialOutMic <= 0 && p.Billing == "token" {
			officialOutMic = p.OfficialCostMicros
		}
		lowerID := strings.ToLower(p.ModelID)
		displayName := strings.TrimSpace(p.Name)
		if displayName == "" {
			displayName = nameByID[lowerID]
		}
		if displayName == "" {
			displayName = p.ModelID
		}
		vendor := InferVendorByModel(p.ModelID, strings.TrimSpace(p.Vendor))
		if (vendor == "" || vendor == "other") && vendorByID[lowerID] != "" {
			vendor = vendorByID[lowerID]
		}
		source := strings.TrimSpace(p.Source)
		if source == "" {
			source = "system"
		}
		item := ModelPricingMatrixItem{
			ModelID:              p.ModelID,
			Name:                 displayName,
			Vendor:               vendor,
			Modality:             p.Modality,
			Billing:              p.Billing,
			Unit:                 p.Unit,
			OfficialCostCurrency: relaydomain.NormalizeBillingCurrency(p.OfficialCostCurrency),
			OfficialCostYuan:     relaydomain.RawUnitToFloat(p.OfficialCostMicros, p.OfficialCostCurrency),
			OfficialCostOutYuan:  relaydomain.RawUnitToFloat(officialOutMic, p.OfficialCostCurrency),
			PricePoints:          float64(p.PriceMicros) / float64(relaydomain.MicrosPerPoint),
			PriceInPoints:        float64(p.PriceInMicros) / float64(relaydomain.MicrosPerPoint),
			PriceOutPoints:       float64(p.PriceOutMicros) / float64(relaydomain.MicrosPerPoint),
			Enabled:              p.Enabled,
			Description:          strings.TrimSpace(p.Description),
			Badge:                strings.TrimSpace(p.Badge),
			Archived:             p.Archived,
			Source:               source,
			Status:               "unconfigured",
			ChannelMargins:       []relaydomain.MarginHealth{},
		}
		if p.Billing == "token" {
			sellInCNY := relaydomain.PointsMicrosToCNYMicros(p.PriceInMicros, setting.PointsPerYuan)
			sellOutCNY := relaydomain.PointsMicrosToCNYMicros(p.PriceOutMicros, setting.PointsPerYuan)
			blendedSell := int64(math.Round(0.75*float64(sellInCNY) + 0.25*float64(sellOutCNY)))
			item.PriceCNYYuan = float64(blendedSell) / float64(relaydomain.MicrosPerYuan)
		} else {
			item.PriceCNYYuan = float64(relaydomain.PointsMicrosToCNYMicros(p.PriceMicros, setting.PointsPerYuan)) / float64(relaydomain.MicrosPerYuan)
		}

		if len(chans) == 0 {
			// 未绑定任何已启用渠道时，使用平台官方底价作参考评估。
			ref := relaydomain.EvaluateChannelMarginWithOut("official", "官方默认基准", relaydomain.ChannelFX{BillingCurrency: p.OfficialCostCurrency, CostFactor: 1.0}, "", 0, 0, p, setting)
			item.AvgCostCNYYuan = ref.EffectiveCostYuan
			item.MinCostCNYYuan = ref.EffectiveCostYuan
			item.MaxCostCNYYuan = ref.EffectiveCostYuan
			item.AvgMarginBp = ref.MarginBp
			item.AvgMarginPct = ref.MarginPercent
			item.WorstMarginBp = ref.MarginBp
			item.WorstMarginPct = ref.MarginPercent
			item.SuggestedPoints = ref.SuggestedPoints
			item.SuggestedInPoints = ref.SuggestedInPoints
			item.SuggestedOutPoints = ref.SuggestedOutPoints
			item.AvgWeightSource = "official_ref"
			items = append(items, item)
			continue
		}

		minCostMic := int64(math.MaxInt64)
		maxCostMic := int64(0)
		worstMargin := math.MaxInt
		trafficKey := p.Modality + "|" + strings.ToLower(p.ModelID)
		chanCalls := trafficByModelChan[trafficKey]

		for _, ch := range chans {
			mh := relaydomain.EvaluateChannelMarginWithOut(ch.channelID, ch.channelName, ch.fx, ch.overrideCur, ch.overrideMic, ch.overrideOutMic, p, setting)
			mh.UpstreamModelID = ch.upstreamModel
			mh.ProtocolOverride = ch.protoOverride
			mh.EndpointOverride = ch.endptOverride
			mh.Priority = ch.priority
			mh.Weight = ch.weight
			mh.VerifiedStatus = ch.verifiedStatus
			if chanCalls != nil {
				mh.RecentCalls = chanCalls[ch.channelID]
			}
			item.ChannelMargins = append(item.ChannelMargins, mh)
			if mh.CostCNYMicros < minCostMic {
				minCostMic = mh.CostCNYMicros
			}
			if mh.CostCNYMicros > maxCostMic {
				maxCostMic = mh.CostCNYMicros
			}
			if mh.MarginBp < worstMargin {
				worstMargin = mh.MarginBp
			}
		}
		if minCostMic == math.MaxInt64 {
			minCostMic = 0
		}

		weighted := relaydomain.ComputeWeightedChannelCosts(
			setting.CostAveragingMode,
			setting.Strategy,
			setting.PointsPerYuan,
			setting.MinMarginBp,
			p,
			item.ChannelMargins,
		)

		item.BoundChannelCount = len(item.ChannelMargins)
		item.HealthyChannelCount = weighted.HealthyCount
		item.LossChannelCount = weighted.LossCount
		item.AvgCostCNYYuan = float64(weighted.AvgCostCNYMicros) / float64(relaydomain.MicrosPerYuan)
		item.MinCostCNYYuan = float64(minCostMic) / float64(relaydomain.MicrosPerYuan)
		item.MaxCostCNYYuan = float64(maxCostMic) / float64(relaydomain.MicrosPerYuan)
		item.AvgMarginBp = weighted.AvgMarginBp
		item.AvgMarginPct = weighted.AvgMarginPercent
		item.WorstMarginBp = worstMargin
		item.WorstMarginPct = math.Round(float64(worstMargin)/10.0) / 10.0
		item.SuggestedPoints = weighted.SuggestedPoints
		item.SuggestedInPoints = weighted.SuggestedInPoints
		item.SuggestedOutPoints = weighted.SuggestedOutPoints
		item.AvgWeightSource = weighted.WeightSource

		if weighted.AvgCostCNYMicros >= weighted.SellCNYMicros || weighted.SellCNYMicros <= 0 {
			item.Status = "loss"
		} else if weighted.AvgMarginBp < setting.MinMarginBp {
			item.Status = "low_margin"
		} else if weighted.LossCount > 0 || weighted.LowMarginCount > 0 {
			item.Status = "partial_risk"
		} else {
			item.Status = "healthy"
		}
		items = append(items, item)
	}
	return setting, items, nil
}
