package relay

import (
	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/common/str"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// AdminRefundReservation 由管理员手动核退超时或卡死的预扣冻结订单，释放 Key 冻结微积分并补写退回日志。
func AdminRefundReservation(ctx context.Context, cfg config.Config, reservationID string) error {
	id := strings.TrimSpace(reservationID)
	if id == "" {
		return fmt.Errorf("预扣订单 ID 不能为空")
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()

	var userID, keyID, chanID, canonicalModel, modality, endpoint, clientIP, status string
	var reservedMicros int64
	err = db.QueryRowContext(ctx, `
		SELECT "userId", "keyId", "channelId", COALESCE("canonicalModelId", ''), COALESCE("modality", ''),
		       COALESCE("endpoint", ''), COALESCE("clientIp", ''), "reservedMicros", "status"
		FROM "Reservation" WHERE "id" = ?
	`, id).Scan(&userID, &keyID, &chanID, &canonicalModel, &modality, &endpoint, &clientIP, &reservedMicros, &status)
	if err != nil {
		return fmt.Errorf("未找到指定预扣记录")
	}
	if status != "reserved" {
		return fmt.Errorf("该预扣记录当前状态为 %s，无法重复退回", status)
	}

	note := "管理员核对上游后手动退回冻结积分"
	if canonicalModel == "" {
		canonicalModel = "预扣冻结退回"
	}
	if modality == "" {
		modality = "async_task"
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	applied, err := refundReservationTx(ctx, tx, id, userID, keyID, chanID, canonicalModel, modality, endpoint, clientIP, reservedMicros, "管理员人工核退超时预扣", "admin_refund", note, nil)
	if err != nil {
		return err
	}
	if !applied {
		return fmt.Errorf("当前记录尚无可退款的失败回执，或已完成结算，请核对原任务")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM "RelaySettlementIntent" WHERE "reservationId"=? AND "outcome"='failure'`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// RefundOrphanSyncReservations 在服务端启动或巡检时核退无上游异步任务 ID 的孤立同步预扣冻结订单。
// updatedBefore 为零值表示启动阶段全部未绑定异步任务的同步冻结均已中断，可直接核退。
func RefundOrphanSyncReservations(ctx context.Context, cfg config.Config, updatedBefore time.Time) (int, error) {
	if strings.TrimSpace(cfg.SQLiteFile()) == "" {
		return 0, nil
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return 0, err
	}
	defer db.Close()

	type orphanRow struct {
		id, userID, keyID, chanID, model, modality, endpoint, clientIP string
		reservedMicros                                                 int64
	}
	condition, args := autoRefundConditions(updatedBefore)
	query := `
		SELECT "id", "userId", "keyId", "channelId", COALESCE("canonicalModelId", ''), COALESCE("modality", ''),
		       COALESCE("endpoint", ''), COALESCE("clientIp", ''), "reservedMicros"
		FROM "Reservation" WHERE "status" = 'reserved'` + condition
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	var orphans []orphanRow
	for rows.Next() {
		var row orphanRow
		if err := rows.Scan(&row.id, &row.userID, &row.keyID, &row.chanID, &row.model, &row.modality, &row.endpoint, &row.clientIP, &row.reservedMicros); err != nil {
			rows.Close()
			return 0, err
		}
		orphans = append(orphans, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	refunded := 0
	for _, o := range orphans {
		if o.model == "" {
			o.model = "同步预扣自愈退回"
		}
		if o.modality == "" {
			o.modality = "multimodal"
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return refunded, err
		}
		applied, err := refundReservationTx(ctx, tx, o.id, o.userID, o.keyID, o.chanID, o.model, o.modality, o.endpoint, o.clientIP, o.reservedMicros, "服务中断或超时自动核退冻结", "refunded", "系统自动释放未关联上游任务的中断预扣冻结", &updatedBefore)
		if err != nil || !applied {
			_ = tx.Rollback()
			if err != nil {
				return refunded, err
			}
			continue
		}
		if err := tx.Commit(); err != nil {
			return refunded, err
		}
		refunded++
	}
	return refunded, nil
}

func autoRefundConditions(cutoff time.Time) (string, []any) {
	condition := ` AND COALESCE("upstreamTaskId", '') = ''
		AND NOT EXISTS (SELECT 1 FROM "RelaySettlementIntent" WHERE "reservationId" = "Reservation"."id")`
	if cutoff.IsZero() {
		return condition, nil
	}
	return condition + ` AND "updatedAt" < ?`, []any{cutoff.UTC().Format("2006-01-02T15:04:05.000Z")}
}

func refundReservationTx(
	ctx context.Context,
	tx *sql.Tx,
	resID, userID, keyID, chanID, canonicalModel, modality, endpoint, clientIP string,
	reservedMicros int64,
	ledgerNote, logCostSource, logNote string, autoCutoff *time.Time,
) (bool, error) {
	ts := nowTS()
	args := []any{ts, resID}
	condition := ` AND NOT EXISTS (SELECT 1 FROM "RelaySettlementIntent" WHERE "reservationId" = "Reservation"."id" AND "outcome" <> 'failure')`
	if autoCutoff != nil {
		var cutoffArgs []any
		condition, cutoffArgs = autoRefundConditions(*autoCutoff)
		args = append(args, cutoffArgs...)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE "Reservation"
		SET "status" = 'refunded', "settledMicros" = 0, "updatedAt" = ?
		WHERE "id" = ? AND "status" = 'reserved'`+condition, args...)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "microsReserved" = MAX(0, "microsReserved" - ?), "updatedAt" = ?
		WHERE "id" = ?
	`, reservedMicros, ts, keyID); err != nil {
		return false, err
	}

	ledgerID, _ := auth.NewID("kdg")
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES (?, ?, ?, 'refund', ?, 0, ?, ?, ?)
	`, ledgerID, keyID, userID, reservedMicros, resID, ledgerNote, ts); err != nil {
		return false, err
	}

	logID, _ := auth.NewID("log")
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "RelayLog" (
			"id", "userId", "keyId", "model", "modality", "channelId", "endpoint", "clientIp",
			"promptTokens", "completionTokens", "units", "usageJson",
			"rawUpstreamCost", "rawCurrency", "costSource",
			"pointsMicros", "revenueCnyMicros", "costCnyMicros", "status", "errorMessage", "latencyMs", "createdAt"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 0, '{}', 0, '', ?, 0, 0, 0, 'refunded', ?, 0, ?)
	`, logID, userID, keyID, canonicalModel, modality, chanID, endpoint, clientIP, logCostSource, sanitizeLogErrorMessage(logNote), ts); err != nil {
		return false, err
	}
	return true, nil
}

func refundReservationDB(ctx context.Context, db *sql.DB, route relaydomain.ResolvedRoute, promptTok, compTok int64, errMsg string, latencyMs int) error {
	ts := nowTS()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE "Reservation"
		SET "status" = 'refunded', "settledMicros" = 0, "updatedAt" = ?
		WHERE "id" = ? AND "status" = 'reserved'
	`, ts, route.ReservationID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return nil
	}

	var reservedMicros int64
	if err := tx.QueryRowContext(ctx, `SELECT r.reservedMicros FROM Reservation r JOIN PlatformKey k ON k.id=r.keyId WHERE r.id=? AND k.id=?`, route.ReservationID, route.KeyID).Scan(&reservedMicros); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "microsReserved" = MAX(0, "microsReserved" - ?), "updatedAt" = ?
		WHERE "id" = ?
	`, reservedMicros, ts, route.KeyID); err != nil {
		return err
	}

	ledgerID, _ := auth.NewID("kdg")
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES (?, ?, ?, 'refund', ?, 0, ?, ?, ?)
	`, ledgerID, route.KeyID, route.UserID, reservedMicros, route.ReservationID, "失败全额退回", ts); err != nil {
		return err
	}

	endpoint := sanitizeLogEndpoint(route)
	clientIP := strings.TrimSpace(route.ClientIP)
	sanitizedUsage := buildSanitizedUsageJSON(promptTok, compTok, 0)
	logID, _ := auth.NewID("log")
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "RelayLog" (
			"id", "userId", "keyId", "model", "modality", "channelId", "endpoint", "clientIp",
			"promptTokens", "completionTokens", "units", "usageJson",
			"rawUpstreamCost", "rawCurrency", "costSource",
			"pointsMicros", "revenueCnyMicros", "costCnyMicros", "status", "errorMessage", "latencyMs", "createdAt"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 0, '', 'refunded', 0, 0, 0, 'refunded', ?, ?, ?)
	`, logID, route.UserID, route.KeyID, route.CanonicalModel, route.Modality, route.ChannelID, endpoint, clientIP, promptTok, compTok, sanitizedUsage, sanitizeLogErrorMessage(str.RedactCredential(errMsg, route.APIKey)), latencyMs, ts); err != nil {
		return err
	}

	if route.ChannelID != "" {
		_, _ = tx.ExecContext(ctx, `
			UPDATE "RelayChannel"
			SET "successRate" = MAX(0.0, "successRate" * 0.9), "updatedAt" = ?
			WHERE "id" = ?
		`, ts, route.ChannelID)
	}
	return tx.Commit()
}
