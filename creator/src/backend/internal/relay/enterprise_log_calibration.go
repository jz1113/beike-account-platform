package relay

import (
	"context"
	"database/sql"
	"math"
	"strings"

	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// CalibrateEnterpriseHistoricalLogs 幂等校准历史旧占位价错扣与自建推理渠道误扣流水并退还多扣余额。
func CalibrateEnterpriseHistoricalLogs(ctx context.Context, db *sql.DB, root string) error {
	if db == nil {
		return nil
	}
	setting, err := LoadPricingSetting(ctx, db)
	if err != nil {
		setting = relaydomain.PricingSetting{PointsPerYuan: relaydomain.DefaultPointsPerYuan, USDToCNYRate: relaydomain.DefaultUSDToCNYRate}
	}
	ptsPerYuan := setting.PointsPerYuan
	if ptsPerYuan <= 0 {
		ptsPerYuan = relaydomain.DefaultPointsPerYuan
	}

	// 开启写事务前先预读取模型价格映射，严禁在持有写事务 tx 时再通过连接池 db 查库导致 SQLite 死锁。
	priceMap := make(map[string]relaydomain.ModelPrice)
	if pRows, pErr := db.QueryContext(ctx, `
		SELECT "modelId", COALESCE("name", ''), COALESCE("vendor", ''), "modality", "billing", "unit", "officialCostCurrency",
		       "officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
		       COALESCE("description", ''), COALESCE("badge", ''), COALESCE("archived", 0), COALESCE("source", 'system'), "enabled", "updatedAt"
		FROM "ModelPrice"
	`); pErr == nil {
		for pRows.Next() {
			if p, sErr := scanModelPriceRow(pRows); sErr == nil {
				priceMap[strings.ToLower(strings.TrimSpace(p.ModelID))] = p
			}
		}
		pRows.Close()
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// 1. 自建推理渠道历史误扣清零（严格仅匹配自建免扣费渠道，绝不将付费渠道的 minimax-h3-image 消费清零退费）
	rowsH3, err := tx.QueryContext(ctx, `
		SELECT l."id", l."userId", l."keyId", l."model", l."pointsMicros", l."createdAt",
		       COALESCE(c."protocol", ''), COALESCE(c."baseUrl", ''), COALESCE(c."name", '')
		FROM "RelayLog" l
		LEFT JOIN "RelayChannel" c ON c."id" = l."channelId"
		WHERE l."userId" LIKE 'ent_u_%'
		  AND l."pointsMicros" > 0
		  AND (
			lower(COALESCE(c."protocol", '')) IN ('minimax_h3', 'minimax-h3-selfhost', 'nvidia_selfhost', 'nvidia-selfhost')
			OR lower(COALESCE(c."baseUrl", '')) LIKE '%seetacloud.com%'
			OR lower(COALESCE(c."baseUrl", '')) LIKE '%autodl%'
			OR (
				(
					lower(COALESCE(c."baseUrl", '')) LIKE '%127.0.0.1%'
					OR lower(COALESCE(c."baseUrl", '')) LIKE '%localhost%'
					OR lower(COALESCE(c."baseUrl", '')) LIKE '%[::1]%'
				)
				AND (
					lower(COALESCE(c."baseUrl", '')) LIKE '%:6006%'
					OR lower(COALESCE(c."baseUrl", '')) LIKE '%:6007%'
					OR lower(COALESCE(c."baseUrl", '')) LIKE '%:16006%'
					OR lower(COALESCE(c."baseUrl", '')) LIKE '%:16007%'
				)
			)
			OR COALESCE(c."name", '') LIKE '%自建推理%'
			OR COALESCE(c."name", '') LIKE '%英伟达自建%'
		  )
	`)
	if err != nil {
		return err
	}
	type h3Fix struct {
		logID, userID, keyID, model, createdAt string
		chanProto, chanBaseURL, chanName       string
		oldMicros                              int64
	}
	var h3Fixes []h3Fix
	for rowsH3.Next() {
		var it h3Fix
		if rowsH3.Scan(&it.logID, &it.userID, &it.keyID, &it.model, &it.oldMicros, &it.createdAt, &it.chanProto, &it.chanBaseURL, &it.chanName) == nil {
			if isCalibrationSelfHostedChannel(it.chanProto, it.chanBaseURL, it.chanName) {
				h3Fixes = append(h3Fixes, it)
			}
		}
	}
	rowsH3.Close()
	for _, it := range h3Fixes {
		if _, err := tx.ExecContext(ctx, `
			UPDATE "RelayLog"
			SET "pointsMicros" = 0, "costCnyMicros" = 0, "rawUpstreamCost" = 0, "costSource" = 'self_hosted_free'
			WHERE "id" = ?
		`, it.logID); err != nil {
			return err
		}
		ledgerID := ""
		if strings.HasPrefix(it.logID, "log_aitask_") {
			ledgerID = "kdg_aitask_" + strings.TrimPrefix(it.logID, "log_aitask_")
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE "KeyLedger" SET "micros" = 0
			WHERE "keyId" = ? AND "kind" = 'consume' AND "micros" = ? AND "createdAt" = ?
			  AND ("note" = ? OR "note" = '' OR (? <> '' AND "id" = ?))
		`, it.keyID, -it.oldMicros, it.createdAt, it.model, ledgerID, ledgerID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE "Reservation" SET "settledMicros" = 0
			WHERE "keyId" = ? AND "canonicalModelId" = ? AND "settledMicros" = ? AND "updatedAt" = ?
		`, it.keyID, it.model, it.oldMicros, it.createdAt); err != nil {
			return err
		}
	}

	// 2. 旧版兜底 4 积分错扣生图流水按校准后定价/官方底价修正
	rowsImg, err := tx.QueryContext(ctx, `
		SELECT l."id", l."userId", l."keyId", l."model", l."channelId", l."units", l."pointsMicros", l."createdAt"
		FROM "RelayLog" l
		WHERE l."userId" LIKE 'ent_u_%'
		  AND l."modality" = 'image'
		  AND l."costSource" = 'calculated_by_usage'
		  AND l."pointsMicros" = 4000000
		  AND l."costCnyMicros" = 200000
	`)
	if err != nil {
		return err
	}
	type imgFix struct {
		logID, userID, keyID, model, channelID, createdAt string
		units                                             float64
		oldMicros                                         int64
	}
	var imgFixes []imgFix
	for rowsImg.Next() {
		var it imgFix
		if rowsImg.Scan(&it.logID, &it.userID, &it.keyID, &it.model, &it.channelID, &it.units, &it.oldMicros, &it.createdAt) == nil {
			imgFixes = append(imgFixes, it)
		}
	}
	rowsImg.Close()
	for _, it := range imgFixes {
		canon, _ := CanonicalizeModelID(root, it.model, "image")
		if canon == "" {
			canon = it.model
		}
		price, ok := priceMap[strings.ToLower(strings.TrimSpace(canon))]
		if !ok {
			price, ok = priceMap[strings.ToLower(strings.TrimSpace(it.model))]
		}
		if !ok {
			price = DefaultPriceForModel(canon, "image")
		}
		if price.OfficialCostMicros <= 0 {
			continue
		}
		qty := it.units
		if qty <= 0 {
			qty = 1
		}
		newCostCNY := int64(math.Round(float64(price.OfficialCostMicros) * qty))
		newPoints := newCostCNY * int64(ptsPerYuan)
		if price.PriceMicros > 0 && newPoints == 0 {
			newPoints = relaydomain.CalculateUsagePointsMicros(price, qty, 0, 0)
		}
		if newPoints <= 0 || newPoints == it.oldMicros {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE "RelayLog"
			SET "pointsMicros" = ?, "costCnyMicros" = ?, "rawUpstreamCost" = ?, "rawCurrency" = 'CNY'
			WHERE "id" = ?
		`, newPoints, newCostCNY, float64(newCostCNY)/float64(relaydomain.MicrosPerYuan), it.logID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE "KeyLedger" SET "micros" = ?
			WHERE "keyId" = ? AND "kind" = 'consume' AND "micros" = ? AND "createdAt" = ?
		`, -newPoints, it.keyID, -it.oldMicros, it.createdAt); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE "Reservation" SET "settledMicros" = ?
			WHERE "keyId" = ? AND "canonicalModelId" = ? AND "settledMicros" = ? AND "updatedAt" = ?
		`, newPoints, it.keyID, it.model, it.oldMicros, it.createdAt); err != nil {
			return err
		}
	}

	// 2.5 清理此前用错误 USD 汇率回填的 Comfly log_aitask_* 记录（使其按 CNY 重新精确回填）
	_, _ = tx.ExecContext(ctx, `
		DELETE FROM "RelayLog"
		WHERE "id" LIKE 'log_aitask_%'
		  AND "channelId" IN (SELECT "id" FROM "RelayChannel" WHERE "billingCurrency" = 'CNY' AND lower("baseUrl") LIKE '%comfly%')
		  AND "rawCurrency" = 'USD'
		  AND "costSource" = 'upstream_receipt'
	`)

	// 2.6 清零历史因 CreatedAt=0 产生的异常耗时（如 1796233603s）
	_, _ = tx.ExecContext(ctx, `
		UPDATE "RelayLog" SET "latencyMs" = 0 WHERE "latencyMs" < 0 OR "latencyMs" > 86400000
	`)

	// 3. 重新对齐所有企业 PlatformKey 的已用积分余额
	if _, err := tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "microsUsed" = COALESCE((
			SELECT SUM(-"micros") FROM "KeyLedger"
			WHERE "keyId" = "PlatformKey"."id" AND "kind" = 'consume' AND "micros" < 0
		), 0)
		WHERE "id" LIKE 'ent_key_%'
	`); err != nil {
		return err
	}

	return tx.Commit()
}

func isCalibrationSelfHostedChannel(proto, baseURL, name string) bool {
	if relaydomain.IsSelfHostedProtocolOrBase(proto, baseURL) {
		return true
	}
	n := strings.TrimSpace(name)
	return strings.Contains(n, "自建推理") || strings.Contains(n, "英伟达自建")
}
