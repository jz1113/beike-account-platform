package relay

import (
	"beike.local/cloud/src/backend/internal/common/str"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// Store only accounting fields. The provider response and route credentials never enter the journal.
type settlementDetails struct {
	LegacyUnverified               bool
	Prompt, Completion, Total      int64
	Units, Cost                    float64
	Currency, Endpoint, IP, Reason string
	Latency                        int
}

func accountingDetails(route relaydomain.ResolvedRoute, s relaydomain.Settlement) settlementDetails {
	in, out, total := relaydomain.ExtractSettlementTokens(s.Usage)
	if s.PromptTokens != 0 || s.CompletionTokens != 0 {
		in, out = s.PromptTokens, s.CompletionTokens
	}
	cost, currency := s.RawUpstreamCost, s.RawCurrency
	if cost <= 0 {
		cost, currency = relaydomain.ExtractUpstreamCost(s.Usage)
	}
	switch strings.ToUpper(currency) {
	case "USD", "CNY", "RMB", "QUOTA":
		currency = strings.ToUpper(currency)
	default:
		currency = ""
	}
	return settlementDetails{Prompt: in, Completion: out, Total: total, Units: s.ActualUnits, Cost: cost,
		Currency: currency, Endpoint: sanitizeLogEndpoint(route), IP: route.ClientIP, Reason: sanitizeLogErrorMessage(str.RedactCredential(s.ErrorMessage, route.APIKey)), Latency: s.LatencyMs}
}

// HoldForProvider claims the original reservation before a potentially billable dispatch.
// A duplicate dispatch or a reservation that was already released cannot acquire the hold.
func HoldForProvider(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute, units float64) error {
	if route.Mode != "platform" {
		return nil
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	details, err := json.Marshal(accountingDetails(route, relaydomain.Settlement{ActualUnits: units}))
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `INSERT INTO RelaySettlementIntent(reservationId,outcome,details,reviewAfter)
        SELECT id,'awaiting',?,? FROM Reservation WHERE id=? AND userId=? AND keyId=? AND status='reserved'`, string(details), time.Now().Add(24*time.Hour).Unix(), route.ReservationID, route.UserID, route.KeyID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("原预扣已变更，请核对原操作")
	}
	return err
}

// MarkProviderUnknown opens manual review as soon as dispatch has returned without definitive evidence.
func MarkProviderUnknown(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute) error {
	if route.Mode != "platform" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Budget("BEIKE_SETTLEMENT_TIMEOUT"))
	defer cancel()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `UPDATE RelaySettlementIntent SET reviewAfter=0 WHERE reservationId=? AND outcome='awaiting'`, route.ReservationID)
	return err
}

func recordSettlement(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute, s relaydomain.Settlement) error {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	if err := queueSettlement(ctx, db, route, s); err != nil {
		return err
	}
	return applySettlementIntent(ctx, db, cfg, route.ReservationID)
}

// QueueTaskSettlement records the accounting outcome in the same transaction as the task receipt.
func QueueTaskSettlement(ctx context.Context, tx *sql.Tx, route relaydomain.ResolvedRoute, s relaydomain.Settlement) error {
	return queueSettlement(ctx, tx, route, s)
}

func queueSettlement(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, route relaydomain.ResolvedRoute, s relaydomain.Settlement) error {
	details, err := json.Marshal(accountingDetails(route, s))
	if err != nil {
		return err
	}
	outcome := "failure"
	if s.Success {
		outcome = "success"
	}
	_, err = db.ExecContext(ctx, `INSERT INTO RelaySettlementIntent(reservationId,outcome,details)
      SELECT id,?,? FROM Reservation WHERE id=? AND userId=? AND keyId=? AND status='reserved'
      ON CONFLICT(reservationId) DO UPDATE SET outcome=excluded.outcome,details=json_set(excluded.details,'$.Units',
          CASE WHEN json_extract(excluded.details,'$.Units')>0 THEN json_extract(excluded.details,'$.Units')
               ELSE COALESCE(json_extract(RelaySettlementIntent.details,'$.Units'),0) END)
      WHERE RelaySettlementIntent.outcome='awaiting' AND (excluded.outcome='failure'
        OR COALESCE(json_extract(RelaySettlementIntent.details,'$.LegacyUnverified'),0)=0
        OR EXISTS(SELECT 1 FROM Reservation r JOIN ModelPrice m ON lower(m.modelId)=lower(r.canonicalModelId) AND m.modality=r.modality
              WHERE r.id=excluded.reservationId AND m.billing='token'
                AND (json_extract(excluded.details,'$.Prompt')>0 OR json_extract(excluded.details,'$.Completion')>0)))`,
		outcome, string(details), route.ReservationID, route.UserID, route.KeyID)
	return err
}

func reportEnterpriseSettlement(ctx context.Context, db *sql.DB, cfg config.Config, route relaydomain.ResolvedRoute, result relaydomain.Settlement, latencyMs int, settledCostMicros int64, costKnown bool) {
	if cfg.Enterprise == nil || !strings.HasPrefix(route.UserID, "ent_u_") {
		return
	}
	aigcUserID, err := strconv.ParseInt(strings.TrimPrefix(route.UserID, "ent_u_"), 10, 64)
	if err != nil || aigcUserID <= 0 {
		return
	}
	var settledMicros int64
	var reservationUpdatedAt string
	_ = db.QueryRowContext(ctx, `SELECT "settledMicros", COALESCE("updatedAt", '') FROM "Reservation" WHERE "id" = ?`, route.ReservationID).Scan(&settledMicros, &reservationUpdatedAt)
	var channelName string
	_ = db.QueryRowContext(ctx, `
		SELECT COALESCE(c."name", '')
		FROM "RelayChannel" c WHERE c."id" = ?
	`, route.ChannelID).Scan(&channelName)
	costCNYMicros := settledCostMicros
	if result.Success && !costKnown && reservationUpdatedAt != "" {
		// 仅在并发幂等接力结算未拿到直接成本时，按 keyId + channelId + model + Reservation.updatedAt 精确匹配单条流水。
		_ = db.QueryRowContext(ctx, `
			SELECT "costCnyMicros"
			FROM "RelayLog"
			WHERE "keyId" = ? AND "channelId" = ? AND "model" = ? AND "createdAt" = ? AND "status" = 'success'
			ORDER BY "id" DESC LIMIT 1
		`, route.KeyID, route.ChannelID, route.CanonicalModel, reservationUpdatedAt).Scan(&costCNYMicros)
	}
	cfg.Enterprise.RecordPlatformUsage(ctx, config.UsageAuditEntry{
		AIGCUserID:    aigcUserID,
		ModelID:       route.CanonicalModel,
		Modality:      route.Modality,
		ChannelName:   channelName,
		PointsMicros:  settledMicros,
		CostCNYMicros: costCNYMicros,
		LatencyMs:     int64(latencyMs),
		Success:       result.Success,
	})
}

func applySettlementIntent(ctx context.Context, db *sql.DB, cfg config.Config, id string) error {
	var route relaydomain.ResolvedRoute
	var outcome, raw string
	err := db.QueryRowContext(ctx, `SELECT i.outcome,i.details,r.id,r.userId,r.keyId,r.channelId,r.canonicalModelId,r.modality,r.reservedMicros
        FROM RelaySettlementIntent i JOIN Reservation r ON r.id=i.reservationId WHERE i.reservationId=? AND i.outcome!='awaiting'`, id).
		Scan(&outcome, &raw, &route.ReservationID, &route.UserID, &route.KeyID, &route.ChannelID, &route.CanonicalModel, &route.Modality, &route.ReservedMicros)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var d settlementDetails
	if err = json.Unmarshal([]byte(raw), &d); err != nil {
		return err
	}
	route.Mode, route.ClientIP, route.Endpoint = "platform", d.IP, d.Endpoint
	result := relaydomain.Settlement{Success: outcome == "success", PromptTokens: d.Prompt, CompletionTokens: d.Completion,
		Usage: map[string]any{"total_tokens": d.Total}, ActualUnits: d.Units, RawUpstreamCost: d.Cost, RawCurrency: d.Currency, LatencyMs: d.Latency, ErrorMessage: d.Reason}
	var settledCostMicros int64
	var costKnown bool
	if result.Success {
		settledCostMicros, costKnown, err = settleReservationDB(ctx, db, cfg.Root, route, result)
	} else {
		costKnown = true
		err = refundReservationDB(ctx, db, route, d.Prompt, d.Completion, d.Reason, d.Latency)
	}
	if err != nil {
		return err
	}
	expectedStatus := "refunded"
	if result.Success {
		expectedStatus = "settled"
	}
	res, err := db.ExecContext(ctx, `DELETE FROM RelaySettlementIntent WHERE reservationId=? AND outcome=?
        AND EXISTS(SELECT 1 FROM Reservation WHERE id=? AND status=?)`, id, outcome, id, expectedStatus)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil || count > 0 {
		if err == nil && count > 0 {
			reportEnterpriseSettlement(ctx, db, cfg, route, result, d.Latency, settledCostMicros, costKnown)
		}
		return err
	}
	var remains bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM RelaySettlementIntent WHERE reservationId=?)`, id).Scan(&remains); err != nil {
		return err
	}
	if remains {
		return errors.New("预扣状态与已确认回执不一致，请核对原流水")
	}
	return nil
}

// RetrySettlements only retries local ledger writes. Unknown submissions need an original provider receipt.
func RetrySettlements(ctx context.Context, cfg config.Config) (int, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return 0, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT reservationId FROM RelaySettlementIntent WHERE outcome!='awaiting' ORDER BY lastAttempt,reservationId LIMIT 100`)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	n := 0
	var first error
	for _, id := range ids {
		if _, err = db.ExecContext(ctx, `UPDATE RelaySettlementIntent SET lastAttempt=? WHERE reservationId=?`, nowTS(), id); err == nil {
			err = applySettlementIntent(ctx, db, cfg, id)
		}
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		n++
	}
	return n, first
}

func ReconcileAwaitingSettlementUsage(ctx context.Context, cfg config.Config, id, outcome, evidenceRef, actorID string, actualUnits float64, promptTokens, completionTokens int64) error {
	if math.IsInf(actualUnits, 0) || math.IsNaN(actualUnits) || actualUnits < 0 || actualUnits > 1e9 || promptTokens < 0 || completionTokens < 0 || promptTokens > 1e12 || completionTokens > 1e12 {
		return errors.New("回执用量超出有效范围")
	}
	evidenceRef, actorID = strings.TrimSpace(evidenceRef), strings.TrimSpace(actorID)
	source, reference, ok := strings.Cut(evidenceRef, ":")
	if !ok || (source != "provider_invoice" && source != "provider_receipt") || strings.TrimSpace(reference) == "" || strings.ContainsAny(reference, "\n\r\t ") {
		return errors.New("请提供已核对的供应商账单或回执编号")
	}
	if (outcome != "success" && outcome != "failure") || evidenceRef == "" || len(evidenceRef) > 180 || actorID == "" {
		return errors.New("需要核对结果、供应商凭据编号与审核人")
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var legacy bool
	var billing string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(json_extract(i.details,'$.LegacyUnverified'),0),
        COALESCE((SELECT billing FROM ModelPrice WHERE lower(modelId)=lower(r.canonicalModelId) AND modality=r.modality LIMIT 1),'')
        FROM RelaySettlementIntent i JOIN Reservation r ON r.id=i.reservationId WHERE i.reservationId=?`, id).Scan(&legacy, &billing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && (!legacy || outcome != "success") && (actualUnits != 0 || promptTokens != 0 || completionTokens != 0) {
		return errors.New("仅历史成功预扣需要补充账单计量")
	}
	if legacy && outcome == "success" {
		if (billing == "token" && (promptTokens+completionTokens == 0 || actualUnits != 0)) || (billing == "unit" && (actualUnits <= 0 || promptTokens+completionTokens != 0)) || (billing != "token" && billing != "unit") {
			return errors.New("历史预扣需核实原模型计价方式及供应商实际用量后方可结算")
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE RelaySettlementIntent SET outcome=?,details=CASE WHEN ? AND ?='success' THEN
        json_set(details,'$.Units',?,'$.Prompt',?,'$.Completion',?) ELSE details END WHERE reservationId=? AND outcome='awaiting' AND reviewAfter<=unixepoch()
        AND EXISTS(SELECT 1 FROM Reservation WHERE id=? AND status='reserved' AND id!=? AND submissionId!=? AND upstreamTaskId!=? AND substr(submissionId,instr(submissionId,':')+1)!=?)`, outcome, legacy, outcome, actualUnits, promptTokens, completionTokens, id, id, reference, reference, reference, reference)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var exists bool
		if e := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM RelayReconciliation WHERE reservationId=? AND outcome=? AND evidenceRef=?
            AND actualUnits=? AND promptTokens=? AND completionTokens=?)`, id, outcome, evidenceRef, actualUnits, promptTokens, completionTokens).Scan(&exists); e != nil || !exists {
			return errors.New("原预扣未处于待核对状态")
		}
	} else if _, err = tx.ExecContext(ctx, `INSERT INTO RelayReconciliation(reservationId,outcome,evidenceRef,actorId,createdAt,actualUnits,promptTokens,completionTokens) VALUES(?,?,?,?,?,?,?,?)`, id, outcome, evidenceRef, actorID, nowTS(), actualUnits, promptTokens, completionTokens); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return applySettlementIntent(ctx, db, cfg, id)
}

func ApplyQueuedSettlement(ctx context.Context, cfg config.Config, id string) error {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	return applySettlementIntent(ctx, db, cfg, id)
}
