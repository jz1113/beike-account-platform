package relay

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func exportModelPrices(ctx context.Context, db *sql.DB) ([]relaydomain.ModelPrice, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT "modelId", COALESCE("name", ''), COALESCE("vendor", ''), "modality", "billing", "unit", "officialCostCurrency",
		       "officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
		       COALESCE("description", ''), COALESCE("badge", ''), COALESCE("archived", 0), COALESCE("source", 'system'), "enabled", "updatedAt"
		FROM "ModelPrice"
		ORDER BY "modelId" ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []relaydomain.ModelPrice{}
	for rows.Next() {
		item, scanErr := scanModelPriceRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func exportBundleChannels(ctx context.Context, db *sql.DB, cfg config.Config) ([]RelayBundleChannel, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT "id", "name", "protocol", "billingCurrency", "quotaPerUsd", "customFxRate",
		       "baseUrl", "apiKeysEncrypted", "costFactor", "balanceRaw", "balanceCnyCents",
		       "balanceQueryMode", "upstreamUserId", "systemTokenEncrypted", "priority", "weight", "status"
		FROM "RelayChannel"
		ORDER BY "createdAt" ASC, "id" ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []struct {
		ch      RelayBundleChannel
		keysRef string
		sysRef  string
	}
	for rows.Next() {
		var item RelayBundleChannel
		var keysRef, sysRef string
		if err := rows.Scan(
			&item.ID, &item.Name, &item.Protocol, &item.BillingCurrency, &item.QuotaPerUSD, &item.CustomFXRate,
			&item.BaseURL, &keysRef, &item.CostFactor, &item.BalanceRaw, &item.BalanceCNYCents,
			&item.BalanceQueryMode, &item.UpstreamUserID, &sysRef, &item.Priority, &item.Weight, &item.Status,
		); err != nil {
			return nil, err
		}
		items = append(items, struct {
			ch      RelayBundleChannel
			keysRef string
			sysRef  string
		}{ch: item, keysRef: keysRef, sysRef: sysRef})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]RelayBundleChannel, 0, len(items))
	for _, entry := range items {
		ch := entry.ch
		keys, err := loadChannelKeys(cfg, ch.ID, ch.BaseURL, entry.keysRef)
		if err != nil {
			return nil, fmt.Errorf("解密渠道 %s 上游密钥失败: %w", ch.Name, err)
		}
		ch.APIKeys = keys
		if strings.TrimSpace(entry.sysRef) != "" {
			sysPlain, err := auth.LoadChannelCredential(cfg, ch.ID, ch.BaseURL, auth.ChannelSystemToken, entry.sysRef)
			if err != nil {
				return nil, fmt.Errorf("解密渠道 %s 系统令牌失败: %w", ch.Name, err)
			}
			ch.SystemToken = sysPlain
		}
		bindings, err := ListChannelBindings(ctx, db, ch.ID)
		if err != nil {
			return nil, err
		}
		ch.Bindings = bindings
		out = append(out, ch)
	}
	return out, nil
}

func upsertBundlePricing(ctx context.Context, tx *sql.Tx, pricing relaydomain.PricingSetting, ts string) error {
	pointsPerYuan := pricing.PointsPerYuan
	if pointsPerYuan <= 0 {
		pointsPerYuan = relaydomain.DefaultPointsPerYuan
	}
	usdRate := pricing.USDToCNYRate
	if usdRate <= 0 {
		usdRate = relaydomain.DefaultUSDToCNYRate
	}
	minMargin := pricing.MinMarginBp
	if minMargin < 0 {
		minMargin = relaydomain.DefaultMinMarginBp
	}
	strategy := "cost_first"
	if pricing.Strategy == "priority_first" {
		strategy = "priority_first"
	}
	avgMode := relaydomain.NormalizeCostAveragingMode(pricing.CostAveragingMode)
	lowBalance := pricing.LowBalanceCents
	if lowBalance < 0 {
		lowBalance = 5000
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO "PricingSetting" (
			"id", "pointsPerYuan", "usdToCnyRate", "minMarginBp", "strategy", "costAveragingMode", "lowBalanceCents", "updatedAt"
		) VALUES (1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT("id") DO UPDATE SET
			"pointsPerYuan" = excluded."pointsPerYuan",
			"usdToCnyRate" = excluded."usdToCnyRate",
			"minMarginBp" = excluded."minMarginBp",
			"strategy" = excluded."strategy",
			"costAveragingMode" = excluded."costAveragingMode",
			"lowBalanceCents" = excluded."lowBalanceCents",
			"updatedAt" = excluded."updatedAt"
	`, pointsPerYuan, usdRate, minMargin, strategy, avgMode, lowBalance, ts)
	return err
}

func upsertBundlePrices(ctx context.Context, tx *sql.Tx, prices []relaydomain.ModelPrice, ts string) (int, error) {
	count := 0
	for _, p := range prices {
		id := strings.TrimSpace(p.ModelID)
		if id == "" || catalogclient.IsRetiredModel(id) {
			continue
		}
		mod := NormalizeModality(p.Modality)
		if mod == "" {
			mod = InferModalityByModel(id, "multimodal")
		}
		billing := "unit"
		if p.Billing == "token" {
			billing = "token"
		}
		unit := strings.TrimSpace(p.Unit)
		if unit == "" {
			unit = "image"
		}
		source := strings.TrimSpace(p.Source)
		if source == "" {
			source = "system"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO "ModelPrice" (
				"modelId", "name", "vendor", "modality", "billing", "unit", "officialCostCurrency",
				"officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
				"description", "badge", "archived", "source", "enabled", "updatedAt"
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT("modelId") DO UPDATE SET
				"name" = excluded."name",
				"vendor" = excluded."vendor",
				"modality" = excluded."modality",
				"billing" = excluded."billing",
				"unit" = excluded."unit",
				"officialCostCurrency" = excluded."officialCostCurrency",
				"officialCostMicros" = excluded."officialCostMicros",
				"officialCostOutMicros" = excluded."officialCostOutMicros",
				"priceMicros" = excluded."priceMicros",
				"priceInMicros" = excluded."priceInMicros",
				"priceOutMicros" = excluded."priceOutMicros",
				"description" = excluded."description",
				"badge" = excluded."badge",
				"archived" = excluded."archived",
				"source" = excluded."source",
				"enabled" = excluded."enabled",
				"updatedAt" = excluded."updatedAt"
		`, id, p.Name, p.Vendor, mod, billing, unit, relaydomain.NormalizeBillingCurrency(p.OfficialCostCurrency),
			p.OfficialCostMicros, p.OfficialCostOutMicros, p.PriceMicros, p.PriceInMicros, p.PriceOutMicros,
			p.Description, p.Badge, boolToInt(p.Archived), source, boolToInt(p.Enabled), ts); err != nil {
			return 0, err
		}
		count++
	}
	return count, nil
}

func upsertBundleChannels(ctx context.Context, tx *sql.Tx, channels []sealedBundleChannel, ts string) (int, error) {
	bindingCount := 0
	for _, sc := range channels {
		ch := sc.channel
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO "RelayChannel" (
				"id", "name", "protocol", "billingCurrency", "quotaPerUsd", "customFxRate",
				"baseUrl", "apiKeysEncrypted", "costFactor", "balanceRaw", "balanceCnyCents",
				"balanceQueryMode", "upstreamUserId", "systemTokenEncrypted",
				"priority", "weight", "status", "successRate", "avgLatencyMs", "createdAt", "updatedAt"
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1.0, 0, ?, ?)
			ON CONFLICT("id") DO UPDATE SET
				"name" = excluded."name",
				"protocol" = excluded."protocol",
				"billingCurrency" = excluded."billingCurrency",
				"quotaPerUsd" = excluded."quotaPerUsd",
				"customFxRate" = excluded."customFxRate",
				"baseUrl" = excluded."baseUrl",
				"apiKeysEncrypted" = excluded."apiKeysEncrypted",
				"costFactor" = excluded."costFactor",
				"balanceRaw" = CASE
					WHEN "RelayChannel"."balanceRaw" = 0 AND "RelayChannel"."balanceCnyCents" = 0 THEN excluded."balanceRaw"
					ELSE "RelayChannel"."balanceRaw"
				END,
				"balanceCnyCents" = CASE
					WHEN "RelayChannel"."balanceRaw" = 0 AND "RelayChannel"."balanceCnyCents" = 0 THEN excluded."balanceCnyCents"
					ELSE "RelayChannel"."balanceCnyCents"
				END,
				"balanceQueryMode" = excluded."balanceQueryMode",
				"upstreamUserId" = excluded."upstreamUserId",
				"systemTokenEncrypted" = excluded."systemTokenEncrypted",
				"priority" = excluded."priority",
				"weight" = excluded."weight",
				"status" = excluded."status",
				"updatedAt" = excluded."updatedAt"
		`, ch.ID, strings.TrimSpace(ch.Name), sc.protocol, sc.currency, sc.quotaPerUSD, strings.TrimSpace(ch.CustomFXRate),
			sc.baseURL, sc.keysRef, sc.costFactor, ch.BalanceRaw, ch.BalanceCNYCents,
			sc.queryMode, strings.TrimSpace(ch.UpstreamUserID), sc.systemTokenRef,
			sc.priority, sc.weight, sc.status, ts, ts); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM "ChannelModelBinding" WHERE "channelId" = ?`, ch.ID); err != nil {
			return 0, err
		}
		for _, b := range ch.Bindings {
			canonical := strings.TrimSpace(b.CanonicalModelID)
			upstream := strings.TrimSpace(b.UpstreamModelID)
			if upstream == "" {
				upstream = canonical
			}
			mod := NormalizeModality(b.Modality)
			if canonical == "" || mod == "" || catalogclient.IsRetiredModel(canonical) || catalogclient.IsRetiredModel(upstream) {
				continue
			}
			if !channelEndpointAllowed(sc.baseURL, b.EndpointOverride) {
				continue
			}
			bid := strings.TrimSpace(b.ID)
			if bid == "" {
				var err error
				bid, err = auth.NewID("cmb")
				if err != nil {
					return 0, err
				}
			}
			verified := strings.ToLower(strings.TrimSpace(b.VerifiedStatus))
			switch verified {
			case "passed", "failed", "bypassed", "unverified":
			default:
				verified = "unverified"
			}
			var unitCur string
			if strings.TrimSpace(b.UnitCostCurrency) != "" {
				unitCur = relaydomain.NormalizeBillingCurrency(b.UnitCostCurrency)
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO "ChannelModelBinding" (
					"id", "channelId", "canonicalModelId", "upstreamModelId", "modality",
					"protocolOverride", "endpointOverride", "unitCostCurrency", "unitCostOverrideMicros", "unitCostOutOverrideMicros",
					"verifiedStatus", "lastProbeAt", "lastProbeError", "enabled", "createdAt", "updatedAt"
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT("channelId", "canonicalModelId", "modality") DO UPDATE SET
					"upstreamModelId" = excluded."upstreamModelId",
					"protocolOverride" = excluded."protocolOverride",
					"endpointOverride" = excluded."endpointOverride",
					"unitCostCurrency" = excluded."unitCostCurrency",
					"unitCostOverrideMicros" = excluded."unitCostOverrideMicros",
					"unitCostOutOverrideMicros" = excluded."unitCostOutOverrideMicros",
					"verifiedStatus" = excluded."verifiedStatus",
					"lastProbeAt" = excluded."lastProbeAt",
					"lastProbeError" = excluded."lastProbeError",
					"enabled" = excluded."enabled",
					"updatedAt" = excluded."updatedAt"
			`, bid, ch.ID, canonical, upstream, mod,
				strings.ToLower(strings.TrimSpace(b.ProtocolOverride)), strings.TrimSpace(b.EndpointOverride),
				unitCur, b.UnitCostOverrideMicros, b.UnitCostOutOverrideMicros,
				verified, b.LastProbeAt, b.LastProbeError, boolToInt(b.Enabled), ts, ts); err != nil {
				return 0, err
			}
			bindingCount++
		}
	}
	return bindingCount, nil
}
