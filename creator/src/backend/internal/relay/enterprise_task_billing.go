package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// HostAiTaskInput 描述宿主 AIGC 平台产生的 AI 调用任务计量入账参数。
type HostAiTaskInput struct {
	TaskID            string
	Modality          string
	ModelID           string
	SiteID            int64
	SiteName          string
	SiteBaseURL       string
	Protocol          string
	Endpoint          string
	ClientIP          string
	Status            string
	ErrorMessage      string
	RequestJSON       string
	RawResponseJSON   string
	ResultCount       int
	DurationMs        int64
	CreatedAtUnixMs   int64
	Identity          *config.EnterpriseIdentity
	FallbackUserLabel string
	DeductBalance     bool
}

type channelBillingSnapshot struct {
	protocol        string
	baseURL         string
	billingCurrency string
	quotaPerUSD     int64
	customFXRate    string
	costFactor      float64
}

// RecordEnterpriseHostAiTask 将单条宿主 AI 调用幂等写入 RelayLog，并在 DeductBalance=true 时实时扣减企业积分。
func RecordEnterpriseHostAiTask(ctx context.Context, cfg config.Config, rec HostAiTaskInput) error {
	return RecordEnterpriseHostAiTasks(ctx, cfg, []HostAiTaskInput{rec})
}

// RecordEnterpriseHostAiTasks 批量将宿主 AI 调用幂等写入 RelayLog，避免大量历史回填时反复开关数据库。
func RecordEnterpriseHostAiTasks(ctx context.Context, cfg config.Config, items []HostAiTaskInput) error {
	if len(items) == 0 || strings.TrimSpace(cfg.SQLiteFile()) == "" {
		return nil
	}

	syncedUsers := make(map[int64]bool)
	for _, rec := range items {
		if rec.DeductBalance && rec.Identity != nil && rec.Identity.AIGCUserID > 0 && !syncedUsers[rec.Identity.AIGCUserID] {
			if _, err := SyncEnterpriseUser(ctx, cfg, rec.Identity); err != nil {
				return err
			}
			syncedUsers[rec.Identity.AIGCUserID] = true
		}
	}

	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()

	existingStatus := make(map[string]string, len(items))
	seenTaskIDs := make(map[string]struct{}, len(items))
	logIDs := make([]string, 0, len(items))
	for _, rec := range items {
		tid := strings.TrimSpace(rec.TaskID)
		if tid == "" {
			continue
		}
		logID := "log_aitask_" + tid
		if _, dup := seenTaskIDs[logID]; dup {
			continue
		}
		seenTaskIDs[logID] = struct{}{}
		logIDs = append(logIDs, logID)
	}
	const chunkSize = 200
	for start := 0; start < len(logIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(logIDs) {
			end = len(logIDs)
		}
		chunk := logIDs[start:end]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, qErr := db.QueryContext(ctx, `SELECT "id", "status" FROM "RelayLog" WHERE "id" IN (`+placeholders+`)`, args...)
		if qErr != nil {
			return qErr
		}
		for rows.Next() {
			var id, st string
			if err := rows.Scan(&id, &st); err != nil {
				rows.Close()
				return err
			}
			existingStatus[id] = st
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
	}

	pending := make([]HostAiTaskInput, 0, len(items))
	for _, rec := range items {
		tid := strings.TrimSpace(rec.TaskID)
		if tid == "" {
			continue
		}
		logID := "log_aitask_" + tid
		prev := existingStatus[logID]
		if prev == "success" || prev == "refunded" {
			continue
		}
		normSt := strings.ToUpper(strings.TrimSpace(rec.Status))
		if prev == "running" && (normSt == "PENDING" || normSt == "RUNNING") {
			continue
		}
		pending = append(pending, rec)
	}
	if len(pending) == 0 {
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

	channelMap := make(map[string]channelBillingSnapshot)
	if cRows, cErr := db.QueryContext(ctx, `
		SELECT "id", "protocol", "baseUrl", "billingCurrency", "quotaPerUsd", "customFxRate", "costFactor"
		FROM "RelayChannel"
	`); cErr == nil {
		for cRows.Next() {
			var cid string
			var snap channelBillingSnapshot
			if cRows.Scan(&cid, &snap.protocol, &snap.baseURL, &snap.billingCurrency, &snap.quotaPerUSD, &snap.customFXRate, &snap.costFactor) == nil {
				channelMap[cid] = snap
			}
		}
		cRows.Close()
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	logStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO "RelayLog" (
			"id", "userId", "keyId", "model", "modality", "channelId", "endpoint", "clientIp",
			"promptTokens", "completionTokens", "units", "usageJson",
			"rawUpstreamCost", "rawCurrency", "costSource",
			"pointsMicros", "revenueCnyMicros", "costCnyMicros", "status", "errorMessage", "latencyMs", "createdAt"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?)
		ON CONFLICT("id") DO UPDATE SET
			"channelId" = CASE WHEN excluded."channelId" <> '' THEN excluded."channelId" ELSE "RelayLog"."channelId" END,
			"promptTokens" = excluded."promptTokens",
			"completionTokens" = excluded."completionTokens",
			"units" = excluded."units",
			"usageJson" = excluded."usageJson",
			"rawUpstreamCost" = excluded."rawUpstreamCost",
			"rawCurrency" = excluded."rawCurrency",
			"costSource" = excluded."costSource",
			"pointsMicros" = excluded."pointsMicros",
			"costCnyMicros" = excluded."costCnyMicros",
			"status" = excluded."status",
			"errorMessage" = excluded."errorMessage",
			"latencyMs" = excluded."latencyMs"
		WHERE "RelayLog"."status" = 'running'
	`)
	if err != nil {
		return err
	}
	defer logStmt.Close()

	keyUsageDelta := make(map[string]int64)
	keyLastTS := make(map[string]string)

	for _, rec := range pending {
		taskID := strings.TrimSpace(rec.TaskID)
		logID := "log_aitask_" + taskID
		normStatus := strings.ToUpper(strings.TrimSpace(rec.Status))
		logStatus := "success"
		errMsg := ""
		switch normStatus {
		case "PENDING", "RUNNING":
			logStatus = "running"
		case "FAILED":
			logStatus = "refunded"
			errMsg = sanitizeLogErrorMessage(strings.TrimSpace(rec.ErrorMessage))
			if errMsg == "" {
				errMsg = "上游生成失败"
			}
		}
		if prev := existingStatus[logID]; prev == "success" || prev == "refunded" || (prev == "running" && logStatus == "running") {
			continue
		}
		existingStatus[logID] = logStatus

		modality := NormalizeModality(rec.Modality)
		if modality == "" {
			modality = InferModalityByModel(rec.ModelID, "multimodal")
		}
		canonical, _ := CanonicalizeModelID(cfg.Root, rec.ModelID, modality)
		if canonical == "" {
			canonical = strings.TrimSpace(rec.ModelID)
		}
		price, ok := priceMap[strings.ToLower(strings.TrimSpace(canonical))]
		if !ok {
			price, ok = priceMap[strings.ToLower(strings.TrimSpace(rec.ModelID))]
		}
		if !ok {
			price = DefaultPriceForModel(canonical, modality)
		}

		var reqMap, respMap map[string]any
		if strings.TrimSpace(rec.RequestJSON) != "" {
			_ = json.Unmarshal([]byte(rec.RequestJSON), &reqMap)
		}
		if strings.TrimSpace(rec.RawResponseJSON) != "" {
			_ = json.Unmarshal([]byte(rec.RawResponseJSON), &respMap)
		}

		promptTok, compTok, totalTok := relaydomain.ExtractSettlementTokens(respMap)
		if promptTok == 0 && compTok == 0 && totalTok > 0 {
			compTok = totalTok
		}
		rawCost, rawCur := relaydomain.ExtractUpstreamCost(respMap)
		if rawCost > 0 && rawCur == "" && strings.EqualFold(strings.TrimSpace(rec.SiteName), "Comfly") {
			rawCur = "CNY"
		}

		channelID := ""
		if rec.SiteID > 0 {
			channelID = fmt.Sprintf("ent_site_%d", rec.SiteID)
		}
		chanSnap := channelBillingSnapshot{
			protocol:        rec.Protocol,
			baseURL:         rec.SiteBaseURL,
			billingCurrency: inferEnterpriseBillingCurrency("", rec.SiteBaseURL),
			quotaPerUSD:     relaydomain.DefaultQuotaPerUSD,
			costFactor:      1.0,
		}
		if found, hasChan := channelMap[channelID]; hasChan {
			chanSnap = found
		}

		var units float64
		switch modality {
		case "image":
			size, _ := reqMap["size"].(string)
			if size == "" {
				size, _ = reqMap["aspect_ratio"].(string)
			}
			quality, _ := reqMap["quality"].(string)
			resolution, _ := reqMap["resolution"].(string)
			if resolution == "" {
				if mStr, _ := nestedString(respMap, "data", "data", "model"); strings.Contains(strings.ToLower(mStr), "4k") {
					resolution = "4K"
				} else if strings.Contains(strings.ToLower(mStr), "2k") {
					resolution = "2K"
				}
			}
			cnt := rec.ResultCount
			if cnt <= 0 {
				cnt = 1
			}
			units = relaydomain.ImageSpecUnits(size, resolution, quality, cnt)
		case "video":
			units = relaydomain.NumberValue(reqMap["duration"])
			if units <= 0 {
				units = 5
			}
		default:
			if promptTok == 0 && compTok == 0 {
				units = 1
			}
		}

		var pointsMicros, costCNYMicros int64
		var costSource, usedRawCur string
		var usedRawCost float64
		if logStatus == "success" {
			if relaydomain.IsSelfHostedProtocolOrBase(chanSnap.protocol, chanSnap.baseURL) {
				costSource = "self_hosted_free"
				usedRawCur = "CNY"
			} else {
				fx := relaydomain.ChannelFX{
					BillingCurrency: chanSnap.billingCurrency,
					QuotaPerUSD:     chanSnap.quotaPerUSD,
					CustomFXRate:    relaydomain.ParseCustomFXRate(chanSnap.customFXRate),
					CostFactor:      chanSnap.costFactor,
				}
				costCNYMicros, costSource, usedRawCost, usedRawCur = relaydomain.ComputeActualCostCNYMicrosWithOut(
					rawCost, rawCur, fx, setting.USDToCNYRate,
					"", 0, 0, price, units, promptTok, compTok,
				)
				if costSource == "upstream_receipt" && costCNYMicros > 0 {
					pointsMicros = costCNYMicros * int64(ptsPerYuan)
				} else {
					pointsMicros = relaydomain.CalculateUsagePointsMicros(price, units, promptTok, compTok)
					if price.Billing == "token" && promptTok == 0 && compTok == 0 {
						pointsMicros = 100_000
					}
				}
			}
		}

		userID := strings.TrimSpace(rec.FallbackUserLabel)
		keyID := ""
		if rec.Identity != nil && rec.Identity.AIGCUserID > 0 {
			userID = EnterpriseUserID(rec.Identity.AIGCUserID)
			keyID = EnterpriseKeyID(rec.Identity.AIGCUserID)
		}
		if userID == "" {
			userID = "系统任务"
		}
		createdAt := nowTS()
		if rec.CreatedAtUnixMs > 0 {
			createdAt = time.UnixMilli(rec.CreatedAtUnixMs).UTC().Format("2006-01-02T15:04:05.000Z")
		}
		usageJSON := buildSanitizedUsageJSON(promptTok, compTok, units)
		endpoint := stripEndpointQuery(rec.Endpoint)
		if endpoint == "" {
			endpoint = "/api/tech/ai/invoke"
		}
		durationMs := rec.DurationMs
		if durationMs < 0 || durationMs > 86_400_000 {
			durationMs = 0
		}

		res, err := logStmt.ExecContext(ctx,
			logID, userID, keyID, canonical, modality, channelID, endpoint, strings.TrimSpace(rec.ClientIP),
			promptTok, compTok, units, usageJSON,
			usedRawCost, usedRawCur, costSource,
			pointsMicros, costCNYMicros, logStatus, errMsg, durationMs, createdAt,
		)
		if err != nil {
			return err
		}
		if inserted, _ := res.RowsAffected(); inserted == 0 {
			continue
		}

		if logStatus == "success" && rec.DeductBalance && keyID != "" && pointsMicros > 0 {
			kdgRes, kdgErr := tx.ExecContext(ctx, `
				INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
				VALUES (?, ?, ?, 'consume', ?, 0, ?, ?, ?)
				ON CONFLICT("id") DO NOTHING
			`, "kdg_aitask_"+taskID, keyID, userID, -pointsMicros, taskID, canonical, createdAt)
			if kdgErr != nil {
				return kdgErr
			}
			if kdgRows, _ := kdgRes.RowsAffected(); kdgRows > 0 {
				keyUsageDelta[keyID] += pointsMicros
				keyLastTS[keyID] = createdAt
			}
		}
	}

	for keyID, delta := range keyUsageDelta {
		if delta <= 0 {
			continue
		}
		ts := keyLastTS[keyID]
		if _, err := tx.ExecContext(ctx, `
			UPDATE "PlatformKey"
			SET "microsUsed" = "microsUsed" + ?, "lastUsedAt" = ?, "updatedAt" = ?
			WHERE "id" = ? AND "status" = 'active'
		`, delta, ts, ts, keyID); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func nestedString(root map[string]any, keys ...string) (string, bool) {
	cur := root
	for i, k := range keys {
		if cur == nil {
			return "", false
		}
		if i == len(keys)-1 {
			v, ok := cur[k].(string)
			return v, ok
		}
		next, ok := cur[k].(map[string]any)
		if !ok {
			return "", false
		}
		cur = next
	}
	return "", false
}
