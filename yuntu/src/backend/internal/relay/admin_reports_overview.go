package relay

import (
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"math"
	"time"
)

func (s adminService) overview(ctx context.Context, rangeParam string) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	dur := 7 * 24 * time.Hour
	switch rangeParam {
	case "24h":
		dur = 24 * time.Hour
	case "14d":
		dur = 14 * 24 * time.Hour
	case "30d":
		dur = 30 * 24 * time.Hour
	default:
		rangeParam = "7d"
	}
	cutoff := time.Now().UTC().Add(-dur).Format("2006-01-02T15:04:05.000Z")

	var totalReq, successReq int
	var ptsMicros, revMicros, costMicros int64
	_ = db.QueryRowContext(ctx, `
		SELECT COUNT(1),
		       COALESCE(SUM(CASE WHEN "status" = 'success' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN "status" = 'success' THEN "pointsMicros" ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN "status" = 'success' THEN "revenueCnyMicros" ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN "status" = 'success' THEN "costCnyMicros" ELSE 0 END), 0)
		FROM "RelayLog" WHERE "createdAt" >= ?
	`, cutoff).Scan(&totalReq, &successReq, &ptsMicros, &revMicros, &costMicros)

	// 全站 Key 资金池（累计实收、未消耗积分、按各 Key 实收单价折算的待履约人民币金额）。
	var totalPaidCents, remainingPointsMicros, deferredRevenueMicros int64
	keyRows, err := db.QueryContext(ctx, `
		SELECT "microsTotal", "microsUsed", "microsReserved", "paidCents", "status"
		FROM "PlatformKey" WHERE "status" != 'revoked'
	`)
	if err == nil {
		defer keyRows.Close()
		for keyRows.Next() {
			var tot, used, rsv, paid int64
			var st string
			if keyRows.Scan(&tot, &used, &rsv, &paid, &st) == nil {
				totalPaidCents += paid
				rem := tot - used
				if rem < 0 {
					rem = 0
				}
				remainingPointsMicros += rem
				if tot > 0 && paid > 0 && rem > 0 {
					deferredRevenueMicros += int64(math.Round(float64(paid*relaydomain.CentsToMicrosYuan) * (float64(rem) / float64(tot))))
				}
			}
		}
	}

	// 全站启用算力渠道账面汇总额度（排除仅统计消耗模式）
	var channelBalanceCents int64
	var enabledChannels, totalChannels int
	_ = db.QueryRowContext(ctx, `
		SELECT COUNT(1),
		       COALESCE(SUM(CASE WHEN "status" = 'enabled' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN "status" = 'enabled' AND COALESCE("balanceQueryMode", 'none') != 'usage_only' THEN "balanceCnyCents" ELSE 0 END), 0)
		FROM "RelayChannel"
	`).Scan(&totalChannels, &enabledChannels, &channelBalanceCents)

	// 按时间桶聚合真实趋势（24h 按小时，7d/14d/30d 按自然日）
	type overviewSeriesPoint struct {
		Bucket          string  `json:"bucket"`
		Requests        int     `json:"requests"`
		RequestsSuccess int     `json:"requestsSuccess"`
		Points          float64 `json:"points"`
		RevenueYuan     float64 `json:"revenueYuan"`
		CostYuan        float64 `json:"costYuan"`
	}
	bucketLen := 10 // YYYY-MM-DD
	if rangeParam == "24h" {
		bucketLen = 13 // YYYY-MM-DDTHH
	}
	bucketMap := map[string]*overviewSeriesPoint{}
	sRows, sErr := db.QueryContext(ctx, `
		SELECT substr("createdAt", 1, ?),
		       COUNT(1),
		       COALESCE(SUM(CASE WHEN "status" = 'success' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN "status" = 'success' THEN "pointsMicros" ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN "status" = 'success' THEN "revenueCnyMicros" ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN "status" = 'success' THEN "costCnyMicros" ELSE 0 END), 0)
		FROM "RelayLog" WHERE "createdAt" >= ?
		GROUP BY substr("createdAt", 1, ?)
		ORDER BY substr("createdAt", 1, ?) ASC
	`, bucketLen, cutoff, bucketLen, bucketLen)
	if sErr == nil {
		defer sRows.Close()
		for sRows.Next() {
			var b string
			var reqs, succ int
			var pm, rm, cm int64
			if sRows.Scan(&b, &reqs, &succ, &pm, &rm, &cm) == nil {
				bucketMap[b] = &overviewSeriesPoint{
					Bucket:          b,
					Requests:        reqs,
					RequestsSuccess: succ,
					Points:          float64(pm) / float64(relaydomain.MicrosPerPoint),
					RevenueYuan:     float64(rm) / float64(relaydomain.MicrosPerYuan),
					CostYuan:        float64(cm) / float64(relaydomain.MicrosPerYuan),
				}
			}
		}
	}
	nowUTC := time.Now().UTC()
	series := []overviewSeriesPoint{}
	if rangeParam == "24h" {
		for i := 23; i >= 0; i-- {
			t := nowUTC.Add(-time.Duration(i) * time.Hour)
			key := t.Format("2006-01-02T15")
			pt := overviewSeriesPoint{Bucket: key + ":00:00Z"}
			if hit, ok := bucketMap[key]; ok {
				pt = *hit
				pt.Bucket = key + ":00:00Z"
			}
			series = append(series, pt)
		}
	} else {
		days := 7
		if rangeParam == "14d" {
			days = 14
		} else if rangeParam == "30d" {
			days = 30
		}
		for i := days - 1; i >= 0; i-- {
			t := nowUTC.AddDate(0, 0, -i)
			key := t.Format("2006-01-02")
			pt := overviewSeriesPoint{Bucket: key}
			if hit, ok := bucketMap[key]; ok {
				pt = *hit
			}
			series = append(series, pt)
		}
	}

	// 按模态聚合调用占比
	type modalityShareRow struct {
		Modality    string  `json:"modality"`
		Requests    int     `json:"requests"`
		Points      float64 `json:"points"`
		RevenueYuan float64 `json:"revenueYuan"`
	}
	modalityBreakdown := []modalityShareRow{}
	mbRows, mbErr := db.QueryContext(ctx, `
		SELECT "modality", COUNT(1), COALESCE(SUM("pointsMicros"), 0), COALESCE(SUM("revenueCnyMicros"), 0)
		FROM "RelayLog" WHERE "createdAt" >= ? AND "status" = 'success'
		GROUP BY "modality"
		ORDER BY SUM("pointsMicros") DESC
	`, cutoff)
	if mbErr == nil {
		defer mbRows.Close()
		for mbRows.Next() {
			var row modalityShareRow
			var pm, rm int64
			if mbRows.Scan(&row.Modality, &row.Requests, &pm, &rm) == nil {
				row.Points = float64(pm) / float64(relaydomain.MicrosPerPoint)
				row.RevenueYuan = float64(rm) / float64(relaydomain.MicrosPerYuan)
				modalityBreakdown = append(modalityBreakdown, row)
			}
		}
	}

	// 模型消耗排行
	type modelRankRow struct {
		Model       string  `json:"model"`
		Modality    string  `json:"modality"`
		Requests    int     `json:"requests"`
		Points      float64 `json:"points"`
		RevenueYuan float64 `json:"revenueYuan"`
		CostYuan    float64 `json:"costYuan"`
	}
	topModels := []modelRankRow{}
	mRows, err := db.QueryContext(ctx, `
		SELECT "model", "modality", COUNT(1), COALESCE(SUM("pointsMicros"), 0), COALESCE(SUM("revenueCnyMicros"), 0), COALESCE(SUM("costCnyMicros"), 0)
		FROM "RelayLog" WHERE "createdAt" >= ? AND "status" = 'success'
		GROUP BY "model", "modality"
		ORDER BY SUM("pointsMicros") DESC LIMIT 10
	`, cutoff)
	if err == nil {
		defer mRows.Close()
		for mRows.Next() {
			var row modelRankRow
			var pm, rm, cm int64
			if mRows.Scan(&row.Model, &row.Modality, &row.Requests, &pm, &rm, &cm) == nil {
				row.Points = float64(pm) / float64(relaydomain.MicrosPerPoint)
				row.RevenueYuan = float64(rm) / float64(relaydomain.MicrosPerYuan)
				row.CostYuan = float64(cm) / float64(relaydomain.MicrosPerYuan)
				topModels = append(topModels, row)
			}
		}
	}

	// 待处理风险预警项
	setting, _ := LoadPricingSetting(ctx, db)
	alerts := []map[string]any{}
	lowRows, err := db.QueryContext(ctx, `
		SELECT "id", "name", "balanceCnyCents" FROM "RelayChannel"
		WHERE "status" = 'enabled' AND COALESCE("balanceQueryMode", 'none') != 'usage_only'
		  AND "balanceCnyCents" > 0 AND "balanceCnyCents" < ?
	`, setting.LowBalanceCents)
	if err == nil {
		defer lowRows.Close()
		for lowRows.Next() {
			var id, name string
			var cents int64
			if lowRows.Scan(&id, &name, &cents) == nil {
				alerts = append(alerts, map[string]any{
					"level":   "warning",
					"kind":    "low_channel_balance",
					"target":  name,
					"message": "渠道剩余记录余额低于告警阈值，请及时核对上游充值",
				})
			}
		}
	}
	if _, matrix, mErr := BuildPricingMatrix(ctx, db, s.cfg.Root); mErr == nil {
		for _, m := range matrix {
			if m.Status == "loss" || m.Status == "low_margin" {
				alerts = append(alerts, map[string]any{
					"level":   m.Status,
					"kind":    "margin_alert",
					"target":  m.ModelID,
					"message": "部分已绑定渠道成本高于预设红线，最差毛利率偏低或亏损",
				})
			}
		}
	}

	successRate := 100.0
	if totalReq > 0 {
		successRate = math.Round(float64(successReq)*1000.0/float64(totalReq)) / 10.0
	}
	profitMicros := revMicros - costMicros
	marginPct := 0.0
	if revMicros > 0 {
		marginPct = math.Round(float64(profitMicros)*1000.0/float64(revMicros)) / 10.0
	}

	return adminResult{body: map[string]any{
		"success": true,
		"range":   rangeParam,
		"metrics": map[string]any{
			"requestsTotal":      totalReq,
			"requestsSuccess":    successReq,
			"successRate":        successRate,
			"pointsConsumed":     float64(ptsMicros) / float64(relaydomain.MicrosPerPoint),
			"revenueYuan":        float64(revMicros) / float64(relaydomain.MicrosPerYuan),
			"costYuan":           float64(costMicros) / float64(relaydomain.MicrosPerYuan),
			"profitYuan":         float64(profitMicros) / float64(relaydomain.MicrosPerYuan),
			"marginPercent":      marginPct,
			"totalPaidYuan":      float64(totalPaidCents) / 100.0,
			"remainingPoints":    float64(remainingPointsMicros) / float64(relaydomain.MicrosPerPoint),
			"deferredYuan":       float64(deferredRevenueMicros) / float64(relaydomain.MicrosPerYuan),
			"channelBalanceYuan": float64(channelBalanceCents) / 100.0,
			"enabledChannels":    enabledChannels,
			"totalChannels":      totalChannels,
		},
		"series":            series,
		"modalityBreakdown": modalityBreakdown,
		"topModels":         topModels,
		"alerts":            alerts,
	}}
}
