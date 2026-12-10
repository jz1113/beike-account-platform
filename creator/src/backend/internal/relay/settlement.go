package relay

import (
	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/relay/application"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

type settlementRepository struct{ cfg config.Config }

func (r settlementRepository) Settle(ctx context.Context, route relaydomain.ResolvedRoute, result relaydomain.Settlement) error {
	return SettleCall(ctx, r.cfg, route, result)
}

// CompleteCall observes settlement failures without changing the model response.
// Reservation IDs let operators reconcile the original atomic transaction.
func CompleteCall(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute, result relaydomain.Settlement) {
	service := application.NewSettlementService(settlementRepository{cfg}, cfg.Budget("BEIKE_SETTLEMENT_TIMEOUT"))
	if err := service.Complete(ctx, route, result); err != nil {
		logging.From(ctx).ErrorContext(ctx, "relay.settlement_failed", "reservation_id", route.ReservationID,
			"submission_id", route.SubmissionID, "user_id", route.UserID, "model", route.CanonicalModel,
			"success", result.Success, "error_type", fmt.Sprintf("%T", err))
	}
}

// SettleCall 根据上游实际返回结算微积分（多退少补），失败则全额退回预扣并记录完整人民币成本审计日志。
func SettleCall(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute, s relaydomain.Settlement) error {
	if route.Mode != "platform" || route.ReservationID == "" {
		return nil
	}
	return recordSettlement(ctx, cfg, route, s)
}

func resolveSettlementTokens(s relaydomain.Settlement, price relaydomain.ModelPrice) (promptTok, compTok int64) {
	promptTok = s.PromptTokens
	compTok = s.CompletionTokens
	var totalTok int64
	if len(s.Usage) > 0 {
		exIn, exOut, exTotal := relaydomain.ExtractSettlementTokens(s.Usage)
		if promptTok == 0 && compTok == 0 {
			promptTok, compTok, totalTok = exIn, exOut, exTotal
		} else {
			totalTok = exTotal
		}
	}
	if promptTok == 0 && compTok == 0 && totalTok > 0 {
		if price.PriceOutMicros > 0 || price.PriceInMicros <= 0 {
			compTok = totalTok
		} else {
			promptTok = totalTok
		}
	}
	return promptTok, compTok
}

func stripEndpointQuery(raw string) string {
	ep := strings.TrimSpace(raw)
	if ep == "" {
		return ""
	}
	if idx := strings.IndexAny(ep, "?#"); idx >= 0 {
		ep = strings.TrimSpace(ep[:idx])
	}
	return ep
}

func sanitizeLogEndpoint(route relaydomain.ResolvedRoute) string {
	if ep := stripEndpointQuery(route.Endpoint); ep != "" {
		return ep
	}
	if ep := stripEndpointQuery(route.EndpointOverride); ep != "" {
		return ep
	}
	switch route.Modality {
	case "image":
		return "/api/generate/image"
	case "video":
		return "/api/generate/video"
	case "voice":
		return "/api/generate/audio"
	default:
		return "/api/assistant/turn/start"
	}
}

func sanitizeLogErrorMessage(msg string) string {
	cleaned := strings.TrimSpace(msg)
	if cleaned == "" {
		return ""
	}
	if idx := strings.IndexAny(cleaned, "\r\n"); idx >= 0 {
		cleaned = strings.TrimSpace(cleaned[:idx])
	}
	// 移除可能携带的用户内容、内联 base64 或长媒体链接，仅保留状态与简短错误说明。
	if strings.Contains(cleaned, "data:image") || strings.Contains(cleaned, "data:video") || strings.Contains(cleaned, "base64,") {
		return "上游接口调用失败"
	}
	if runes := []rune(cleaned); len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return cleaned
}

func buildSanitizedUsageJSON(promptTok, compTok int64, units float64) string {
	total := promptTok + compTok
	if total == 0 && units <= 0 {
		return "{}"
	}
	payload := map[string]any{}
	if promptTok > 0 {
		payload["prompt_tokens"] = promptTok
	}
	if compTok > 0 {
		payload["completion_tokens"] = compTok
	}
	if total > 0 {
		payload["total_tokens"] = total
	}
	if units > 0 {
		payload["units"] = units
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

func settleReservationDB(ctx context.Context, db *sql.DB, root string, route relaydomain.ResolvedRoute, s relaydomain.Settlement) (int64, bool, error) {
	ts := nowTS()
	setting, err := LoadPricingSetting(ctx, db)
	if err != nil {
		setting = relaydomain.PricingSetting{PointsPerYuan: relaydomain.DefaultPointsPerYuan, USDToCNYRate: relaydomain.DefaultUSDToCNYRate, MinMarginBp: relaydomain.DefaultMinMarginBp}
	}
	var snapshot, resModel, resModality string
	var reservedMicros int64
	err = db.QueryRowContext(ctx, `
		SELECT COALESCE("priceSnapshotJson", ''), COALESCE("canonicalModelId", ''), COALESCE("modality", ''), "reservedMicros" FROM "Reservation"
		WHERE "id" = ? AND "keyId" = ? AND "status" = 'reserved'
	`, route.ReservationID, route.KeyID).Scan(&snapshot, &resModel, &resModality, &reservedMicros)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	targetModel := strings.TrimSpace(resModel)
	if targetModel == "" {
		targetModel = route.CanonicalModel
	}
	targetModality := strings.TrimSpace(resModality)
	if targetModality == "" {
		targetModality = route.Modality
	}
	price, validSnapshot := parseSettlementPriceSnapshot(snapshot)
	if !validSnapshot {
		price, err = LoadModelPrice(ctx, db, root, targetModel, targetModality)
		if err != nil {
			price = DefaultPriceForModel(targetModel, targetModality)
		}
	}

	var chanProto, chanBaseURL, billingCurrency, customFX string
	var quotaPerUSD int64
	var costFactor float64
	_ = db.QueryRowContext(ctx, `
		SELECT "protocol", "baseUrl", "billingCurrency", "quotaPerUsd", "customFxRate", "costFactor" FROM "RelayChannel" WHERE "id" = ?
	`, route.ChannelID).Scan(&chanProto, &chanBaseURL, &billingCurrency, &quotaPerUSD, &customFX, &costFactor)

	var overrideCur string
	var overrideMicros, overrideOutMicros int64
	_ = db.QueryRowContext(ctx, `
		SELECT "unitCostCurrency", "unitCostOverrideMicros", "unitCostOutOverrideMicros" FROM "ChannelModelBinding"
		WHERE "channelId" = ? AND lower("canonicalModelId") = lower(?) AND "modality" = ?
	`, route.ChannelID, route.CanonicalModel, route.Modality).Scan(&overrideCur, &overrideMicros, &overrideOutMicros)

	promptTok, compTok := resolveSettlementTokens(s, price)
	rawCost := s.RawUpstreamCost
	rawCur := s.RawCurrency
	if rawCost <= 0 && len(s.Usage) > 0 {
		rawCost, rawCur = relaydomain.ExtractUpstreamCost(s.Usage)
	}

	actualUnits := s.ActualUnits
	if price.Billing == "token" && (promptTok > 0 || compTok > 0) {
		actualUnits = 0
	} else if price.Billing != "token" && actualUnits <= 0 {
		if price.Unit == "second" && price.PriceMicros > 0 && reservedMicros > 0 {
			actualUnits = float64(reservedMicros) / float64(price.PriceMicros)
		} else {
			actualUnits = 1
		}
	}
	fx := relaydomain.ChannelFX{
		BillingCurrency: billingCurrency,
		QuotaPerUSD:     quotaPerUSD,
		CustomFXRate:    relaydomain.ParseCustomFXRate(customFX),
		CostFactor:      costFactor,
	}

	var actualMicros, costCNYMicros int64
	var costSource, usedRawCur string
	var usedRawCost float64
	if relaydomain.IsSelfHostedProtocolOrBase(chanProto, chanBaseURL) {
		actualMicros = 0
		costCNYMicros = 0
		costSource = "self_hosted_free"
		usedRawCost = 0
		usedRawCur = "CNY"
	} else {
		actualMicros = relaydomain.CalculateUsagePointsMicros(price, actualUnits, promptTok, compTok)
		// 上游缺少 Token 用量时，按已知的计费用量或全额预扣结算。
		if price.Billing == "token" && promptTok == 0 && compTok == 0 {
			if actualUnits > 0 && price.PriceMicros > 0 {
				actualMicros = int64(math.Round(actualUnits * float64(price.PriceMicros)))
			} else {
				actualMicros = reservedMicros
			}
		}
		costCNYMicros, costSource, usedRawCost, usedRawCur = relaydomain.ComputeActualCostCNYMicrosWithOut(
			rawCost, rawCur, fx, setting.USDToCNYRate,
			overrideCur, overrideMicros, overrideOutMicros, price, actualUnits, promptTok, compTok,
		)
		// 企业内部账本（ent_key_*）优先按上游实扣金额折算积分（¥1 = PointsPerYuan 积分）。
		if strings.HasPrefix(route.KeyID, "ent_key_") && costSource == "upstream_receipt" && costCNYMicros > 0 {
			ptsPerYuan := setting.PointsPerYuan
			if ptsPerYuan <= 0 {
				ptsPerYuan = relaydomain.DefaultPointsPerYuan
			}
			actualMicros = costCNYMicros * int64(ptsPerYuan)
			if actualMicros <= 0 {
				actualMicros = 1
			}
		}
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE "Reservation"
		SET "status" = 'settled', "updatedAt" = ?
		WHERE "id" = ? AND "keyId" = ? AND "status" = 'reserved'
	`, ts, route.ReservationID, route.KeyID)
	if err != nil {
		return 0, false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, false, err
	}
	if affected == 0 {
		// 已被并发结算或退回，保持幂等直接结束。
		return 0, false, nil
	}

	var keyTotal, keyPaidCents, keyUsed, keyReserved int64
	if err := tx.QueryRowContext(ctx, `
		SELECT "microsTotal", "paidCents", "microsUsed", "microsReserved" FROM "PlatformKey" WHERE "id" = ?
	`, route.KeyID).Scan(&keyTotal, &keyPaidCents, &keyUsed, &keyReserved); err != nil {
		return 0, false, err
	}
	// 仅释放本单预扣，保留其他在途任务占用的余额。
	remainingReserved := max(0, keyReserved-reservedMicros)
	chargeMicros := min(max(0, actualMicros), max(0, keyTotal-keyUsed-remainingReserved))
	if _, err := tx.ExecContext(ctx, `
		UPDATE "Reservation" SET "settledMicros" = ?, "overageMicros" = ? WHERE "id" = ?
	`, chargeMicros, max(0, actualMicros-chargeMicros), route.ReservationID); err != nil {
		return 0, false, err
	}

	// 按该把专属 Key 的真实加权实收单价计算“确认收入”（人民币微元）。
	var revenueCNYMicros int64
	if keyTotal > 0 && keyPaidCents > 0 && chargeMicros > 0 {
		keyTotalPaidMicrosYuan := keyPaidCents * relaydomain.CentsToMicrosYuan
		revenueCNYMicros = int64(math.Round(float64(keyTotalPaidMicrosYuan) * (float64(chargeMicros) / float64(keyTotal))))
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "microsReserved" = ?,
		    "microsUsed" = "microsUsed" + ?,
		    "lastUsedAt" = ?,
		    "updatedAt" = ?
		WHERE "id" = ?
	`, remainingReserved, chargeMicros, ts, ts, route.KeyID); err != nil {
		return 0, false, err
	}

	if chargeMicros > 0 {
		ledgerID, _ := auth.NewID("kdg")
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
			VALUES (?, ?, ?, 'consume', ?, 0, ?, ?, ?)
		`, ledgerID, route.KeyID, route.UserID, -chargeMicros, route.ReservationID, route.CanonicalModel, ts); err != nil {
			return 0, false, err
		}
	}

	// 仅记录纯数值统计（Token 与用量数），绝不写入任何 prompt、对话正文或媒体内容。
	sanitizedUsage := buildSanitizedUsageJSON(promptTok, compTok, actualUnits)
	endpoint := sanitizeLogEndpoint(route)
	clientIP := strings.TrimSpace(route.ClientIP)
	logID, _ := auth.NewID("log")
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "RelayLog" (
			"id", "userId", "keyId", "model", "modality", "channelId", "endpoint", "clientIp",
			"promptTokens", "completionTokens", "units", "usageJson",
			"rawUpstreamCost", "rawCurrency", "costSource",
			"pointsMicros", "revenueCnyMicros", "costCnyMicros", "status", "errorMessage", "latencyMs", "createdAt"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'success', '', ?, ?)
	`, logID, route.UserID, route.KeyID, route.CanonicalModel, route.Modality, route.ChannelID, endpoint, clientIP,
		promptTok, compTok, actualUnits, sanitizedUsage,
		usedRawCost, usedRawCur, costSource, chargeMicros, revenueCNYMicros, costCNYMicros, s.LatencyMs, ts); err != nil {
		return 0, false, err
	}

	if route.ChannelID != "" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE "RelayChannel"
			SET "successRate" = MIN(1.0, ("successRate" * 0.9 + 0.1)),
			    "avgLatencyMs" = CASE WHEN ? > 0 THEN CASE WHEN "avgLatencyMs" = 0 THEN ? ELSE ("avgLatencyMs" * 4 + ?) / 5 END ELSE "avgLatencyMs" END,
			    "balanceCnyCents" = CASE WHEN "balanceCnyCents" > 0 AND ? > 0 THEN MAX(0, "balanceCnyCents" - ("balanceCostRemainderMicros" + ?) / 10000) ELSE "balanceCnyCents" END,
			    "balanceCostRemainderMicros" = CASE WHEN "balanceCnyCents" > 0 AND ? > 0 THEN
			        CASE WHEN "balanceCostRemainderMicros" + ? >= "balanceCnyCents" * 10000 THEN 0
			        ELSE ("balanceCostRemainderMicros" + ?) % 10000 END ELSE "balanceCostRemainderMicros" END,
			    "updatedAt" = ?
			WHERE "id" = ?
		`, s.LatencyMs, s.LatencyMs, s.LatencyMs, costCNYMicros, costCNYMicros, costCNYMicros, costCNYMicros, costCNYMicros, ts, route.ChannelID); err != nil {
			return 0, false, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return costCNYMicros, true, nil
}

func parseSettlementPriceSnapshot(snapshot string) (relaydomain.ModelPrice, bool) {
	var price relaydomain.ModelPrice
	err := json.Unmarshal([]byte(snapshot), &price)
	valid := err == nil && (price.Billing == "token" || price.Billing == "unit") &&
		price.PriceMicros >= 0 && price.PriceInMicros >= 0 && price.PriceOutMicros >= 0 &&
		price.OfficialCostMicros >= 0 && price.OfficialCostOutMicros >= 0
	return price, valid
}
