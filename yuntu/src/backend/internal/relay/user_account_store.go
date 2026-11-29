package relay

import (
	"context"
	"database/sql"
	"sort"
	"strings"

	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func (s relayStore) activeAccountKey(ctx context.Context, userID string) (string, error) {
	return dbrelay.ActiveAccountKey(ctx, s.db, userID)
}

func (s relayStore) recentAccountUsage(ctx context.Context, userID string) ([]dbrelay.AccountUsageRow, error) {
	return dbrelay.RecentAccountUsage(ctx, s.db, userID)
}

func (s relayStore) accountEmail(ctx context.Context, userID string) (string, error) {
	return dbrelay.AccountEmail(ctx, s.db, userID)
}

func (s relayStore) platformKeyByID(ctx context.Context, keyID string) (PlatformKeyRecord, error) {
	return GetPlatformKeyByID(ctx, s.db, keyID)
}

func (s relayStore) bindUserKey(ctx context.Context, userID, email, key string) (PlatformKeyRecord, error) {
	return BindUserKey(ctx, s.db, userID, email, key)
}

func (s relayStore) userCatalog(ctx context.Context, root string, skipMarginLoss bool) (int, []UserCatalogItem, error) {
	return LoadUserCatalogWithOptions(ctx, s.db, root, skipMarginLoss)
}

// LoadUserCatalog 聚合所有已启用、探活通过（或豁免）且满足防亏损红线的平台模型目录。
func LoadUserCatalog(ctx context.Context, db *sql.DB, root string) (int, []UserCatalogItem, error) {
	return LoadUserCatalogWithOptions(ctx, db, root, false)
}

// LoadUserCatalogWithOptions 聚合所有已启用、探活通过（或豁免）的平台模型目录；企业内部模式下支持跳过 C 端毛利红线过滤。
func LoadUserCatalogWithOptions(ctx context.Context, db *sql.DB, root string, skipMarginLoss bool) (int, []UserCatalogItem, error) {
	setting, err := LoadPricingSetting(ctx, db)
	if err != nil {
		setting = relaydomain.PricingSetting{
			PointsPerYuan: relaydomain.DefaultPointsPerYuan,
			USDToCNYRate:  relaydomain.DefaultUSDToCNYRate,
			MinMarginBp:   relaydomain.DefaultMinMarginBp,
			Strategy:      "cost_first",
		}
	}
	if setting.PointsPerYuan <= 0 {
		setting.PointsPerYuan = relaydomain.DefaultPointsPerYuan
	}

	catalogModels, byID, _ := LoadCatalog(root)
	orderByKey := map[string]int{}
	metaByModKey := map[string]ApprovedModel{}
	for idx, m := range catalogModels {
		mod := NormalizeModality(m.Modality)
		if mod == "" {
			mod = "multimodal"
		}
		key := mod + "|" + strings.ToLower(m.ID)
		if _, exists := orderByKey[key]; !exists {
			orderByKey[key] = idx
		}
		metaByModKey[key] = m
	}

	priceByKey := map[string]relaydomain.ModelPrice{}
	priceByID := map[string]relaydomain.ModelPrice{}
	priceRows, err := db.QueryContext(ctx, `
		SELECT "modelId", COALESCE("name", ''), COALESCE("vendor", ''), "modality", "billing", "unit", "officialCostCurrency",
		       "officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
		       COALESCE("description", ''), COALESCE("badge", ''), COALESCE("archived", 0), COALESCE("source", 'system'), "enabled", "updatedAt"
		FROM "ModelPrice"
	`)
	if err == nil {
		defer priceRows.Close()
		for priceRows.Next() {
			if p, scanErr := scanModelPriceRow(priceRows); scanErr == nil {
				mod := NormalizeModality(p.Modality)
				if mod == "" {
					mod = InferModalityByModel(p.ModelID, "")
				}
				lowerID := strings.ToLower(p.ModelID)
				priceByKey[mod+"|"+lowerID] = p
				priceByID[lowerID] = p
			}
		}
	}

	rows, err := db.QueryContext(ctx, `
		SELECT b."canonicalModelId", b."upstreamModelId", b."modality", b."protocolOverride",
		       b."unitCostCurrency", b."unitCostOverrideMicros", b."unitCostOutOverrideMicros",
		       c."id", c."name", c."protocol", c."billingCurrency", c."quotaPerUsd", c."customFxRate", c."costFactor"
		FROM "ChannelModelBinding" b
		JOIN "RelayChannel" c ON c."id" = b."channelId"
		WHERE b."enabled" = 1
		  AND b."verifiedStatus" IN ('passed', 'bypassed')
		  AND c."status" = 'enabled'
		  AND trim(c."apiKeysEncrypted") != ''
	`)
	if err != nil {
		return setting.PointsPerYuan, nil, err
	}
	defer rows.Close()

	type catalogBucket struct {
		item     UserCatalogItem
		protoSet map[string]bool
		order    int
	}
	buckets := map[string]*catalogBucket{}

	for rows.Next() {
		var canonicalRaw, upstream, modRaw, protoOverride, unitCur string
		var unitCostMicros, unitCostOutMicros, quotaPerUSD int64
		var chanID, chanName, chanProto, billingCur, customFXRaw string
		var costFactor float64
		if err := rows.Scan(
			&canonicalRaw, &upstream, &modRaw, &protoOverride,
			&unitCur, &unitCostMicros, &unitCostOutMicros,
			&chanID, &chanName, &chanProto, &billingCur, &quotaPerUSD, &customFXRaw, &costFactor,
		); err != nil {
			return setting.PointsPerYuan, nil, err
		}
		if catalogclient.IsRetiredModel(canonicalRaw) || catalogclient.IsRetiredModel(upstream) {
			continue
		}

		rawTrimmed, _ := StripCloudRoutePrefix(canonicalRaw)
		canonical, resolvedMod := CanonicalizeModelID(root, canonicalRaw, modRaw)
		if canonical == "" && rawTrimmed == "" {
			continue
		}
		mod := NormalizeModality(modRaw)
		if mod == "" {
			mod = resolvedMod
		}
		if mod == "" {
			continue
		}
		if rawTrimmed != "" && !strings.EqualFold(rawTrimmed, canonical) {
			// 仅当后台明确通过自定义/导入添加了非系统别名条目时，优先按原始 ID 暴露目录。
			if explicitPrice, hasExplicit := priceByID[strings.ToLower(rawTrimmed)]; hasExplicit && strings.ToLower(strings.TrimSpace(explicitPrice.Source)) != "system" {
				canonical = explicitPrice.ModelID
			}
		}

		key := mod + "|" + strings.ToLower(canonical)
		price, ok := priceByKey[key]
		if !ok {
			if fallbackPrice, hasID := priceByID[strings.ToLower(canonical)]; hasID && NormalizeModality(fallbackPrice.Modality) == mod {
				price = fallbackPrice
				ok = true
			}
		}
		if !ok {
			price = DefaultPriceForModel(canonical, mod)
		}
		if !price.Enabled || price.Archived {
			continue
		}

		fx := relaydomain.ChannelFX{
			BillingCurrency: billingCur,
			QuotaPerUSD:     quotaPerUSD,
			CustomFXRate:    relaydomain.ParseCustomFXRate(customFXRaw),
			CostFactor:      costFactor,
		}
		margin := relaydomain.EvaluateChannelMarginWithOut(chanID, chanName, fx, unitCur, unitCostMicros, unitCostOutMicros, price, setting)
		if !skipMarginLoss && margin.IsLoss {
			continue
		}

		meta, ok := metaByModKey[key]
		if !ok {
			meta, ok = byID[strings.ToLower(canonical)]
		}
		modelID := canonical
		if strings.TrimSpace(price.ModelID) != "" {
			modelID = price.ModelID
		}
		displayName := strings.TrimSpace(price.Name)
		vendor := strings.TrimSpace(price.Vendor)
		adapter := ""
		isThinking := false
		if ok {
			if strings.TrimSpace(price.ModelID) == "" && meta.ID != "" {
				modelID = meta.ID
			}
			if displayName == "" && meta.Name != "" {
				displayName = meta.Name
			}
			if vendor == "" {
				vendor = meta.Vendor
			}
			adapter = meta.Adapter
			isThinking = meta.IsThinking
		}
		if displayName == "" {
			displayName = modelID
		}
		vendor = InferVendorByModel(modelID, vendor)

		effProto := strings.ToLower(strings.TrimSpace(protoOverride))
		if effProto == "" {
			effProto = strings.ToLower(strings.TrimSpace(chanProto))
		}
		if effProto == "" {
			effProto = "openai"
		}

		bucket, exists := buckets[key]
		if !exists {
			ord, hasOrd := orderByKey[key]
			if !hasOrd {
				ord = 999999
			}
			bucket = &catalogBucket{
				item: UserCatalogItem{
					ModelID:        modelID,
					Name:           displayName,
					Vendor:         vendor,
					Modality:       mod,
					Adapter:        adapter,
					IsThinking:     isThinking,
					Billing:        price.Billing,
					Unit:           price.Unit,
					Points:         float64(price.PriceMicros) / float64(relaydomain.MicrosPerPoint),
					PriceInPoints:  float64(price.PriceInMicros) / float64(relaydomain.MicrosPerPoint),
					PriceOutPoints: float64(price.PriceOutMicros) / float64(relaydomain.MicrosPerPoint),
					Description:    strings.TrimSpace(price.Description),
					Badge:          strings.TrimSpace(price.Badge),
				},
				protoSet: map[string]bool{},
				order:    ord,
			}
			buckets[key] = bucket
		}
		bucket.protoSet[effProto] = true
	}
	if err := rows.Err(); err != nil {
		return setting.PointsPerYuan, nil, err
	}

	outList := make([]*catalogBucket, 0, len(buckets))
	for _, b := range buckets {
		protos := make([]string, 0, len(b.protoSet))
		for p := range b.protoSet {
			protos = append(protos, p)
		}
		sort.Strings(protos)
		b.item.Protocols = protos
		outList = append(outList, b)
	}

	sort.SliceStable(outList, func(i, j int) bool {
		ri, rj := modalitySortRank(outList[i].item.Modality), modalitySortRank(outList[j].item.Modality)
		if ri != rj {
			return ri < rj
		}
		if outList[i].order != outList[j].order {
			return outList[i].order < outList[j].order
		}
		return strings.ToLower(outList[i].item.ModelID) < strings.ToLower(outList[j].item.ModelID)
	})

	items := make([]UserCatalogItem, 0, len(outList))
	for _, b := range outList {
		items = append(items, b.item)
	}
	return setting.PointsPerYuan, items, nil
}
