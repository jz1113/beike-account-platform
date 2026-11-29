package generate

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/common/str"
	"beike.local/cloud/src/backend/internal/gateway"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"

	"beike.local/cloud/src/backend/internal/config"
	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	"beike.local/cloud/src/backend/internal/relay"
)

func putStoredUsage(body map[string]any, raw string) {
	if usage := gatewaydomain.DecodeUsage(raw); usage != nil {
		body["usage"] = usage
	}
}

func attachUsage(body, source map[string]any) {
	if usage := gatewaydomain.NormalizeUsage(source); usage != nil {
		body["usage"] = usage
	}
}

func polledTaskBody(ctx context.Context, cfg config.Config, scope taskScope, taskID string, parsed gateway.MediaPollResult, upstream map[string]any, apiKey string) map[string]any {
	parsed.Reason = str.RedactCredential(parsed.Reason, apiKey)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	usage := gatewaydomain.NormalizeUsage(upstream)
	body := map[string]any{"success": true, "taskId": taskID, "status": parsed.Status, "progress": parsed.Progress, "resultUrl": parsed.Result, "failReason": parsed.Reason}
	terminal := parsed.Status == "FAILURE" || (parsed.Status == "SUCCESS" && parsed.Result != "")
	var route relaydomain.ResolvedRoute
	if terminal && !imageTaskStillSubmitting(taskID) && scope.pollRoute != nil {
		route = *scope.pollRoute
	}
	store, err := openGenerationStore(cfg)
	if err == nil {
		defer store.close()
		err = store.savePoll(ctx, scope, taskID, parsed, terminal, upstream, route, body)
	}
	if err != nil && (route.Mode == "platform" || !errors.Is(err, sql.ErrNoRows)) {
		logging.From(ctx).WarnContext(ctx, "generate.poll_receipt_write_failed", "record_id", scope.recordID)
		body["receiptPersisted"] = false
		if route.Mode == "platform" {
			body["status"], body["resultUrl"], body["retryable"] = "QUERY_FAILED", "", true
			body["error"] = "原任务的回执与结算记录尚未保存，请稍后查询原任务"
		}
	}
	if _, ok := body["usage"]; !ok && usage != nil && (err != nil || body["status"] == parsed.Status) {
		body["usage"] = usage
		body["usagePersisted"] = false
		body["usagePersistenceError"] = "已收到用量，但保存尚未确认，请保留原回执"
	}
	// A crash before this point leaves the terminal receipt and its settlement queued together.
	if route.Mode == "platform" && err == nil {
		if err := relay.ApplyQueuedSettlement(ctx, cfg, route.ReservationID); err != nil {
			logging.From(ctx).ErrorContext(ctx, "generate.poll_settlement_pending", "reservation_id", route.ReservationID)
		}
	}
	return body
}

func (s generationStore) savePoll(ctx context.Context, scope taskScope, taskID string, parsed gateway.MediaPollResult, terminal bool, upstream map[string]any, route relaydomain.ResolvedRoute, body map[string]any) error {
	if scope.recordID == "" {
		return sql.ErrNoRows
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if terminal && !imageTaskStillSubmitting(taskID) {
		if err = updateTaskTerminal(ctx, tx, scope, taskID, parsed.Status, parsed.Result, parsed.Reason, ""); err != nil {
			return err
		}
	}
	var id, status, result, reason string
	if err = tx.QueryRowContext(ctx, `SELECT id,status,COALESCE(resultUrl,''),COALESCE(failReason,'') FROM ImageTask WHERE `+taskScopeWhere+` LIMIT 1`,
		scope.workspace, scope.media, taskID, scope.recordID, scope.recordID).Scan(&id, &status, &result, &reason); err != nil {
		return err
	}
	rawUsage := readTaskUsage(ctx, tx, scope, taskID)
	if status == "HISTORY_REMOVED" {
		// Another poll can finish and the user can remove its result while this
		// provider request is still in flight. The stored receipt wins.
		clear(body)
		maps.Copy(body, removedGenerationReceipt("", id, taskID, rawUsage))
		return nil
	}
	storedTerminal := status == "SUCCESS" || status == "FAILURE"
	matches := !storedTerminal || (status == parsed.Status && (status != "SUCCESS" || result == parsed.Result))
	usage := gatewaydomain.DecodeUsage(rawUsage)
	if incoming := gatewaydomain.NormalizeUsage(upstream); matches && incoming != nil {
		merged, usageErr := mergeTaskUsage(ctx, tx, scope, taskID, incoming)
		if usageErr != nil && route.Mode == "platform" {
			return usageErr
		}
		if usageErr == nil {
			usage = merged
		}
	}
	if route.Mode == "platform" && storedTerminal {
		evidence := upstream
		if !matches {
			evidence = nil
		}
		cost, cur := relaydomain.ExtractUpstreamCost(evidence)
		outcome := relaydomain.Settlement{Success: status == "SUCCESS", Usage: usage, RawUpstreamCost: cost, RawCurrency: cur, ErrorMessage: reason}
		if err = relay.QueueTaskSettlement(ctx, tx, route, outcome); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	body["recordId"] = id
	if storedTerminal {
		body["status"], body["resultUrl"], body["failReason"] = status, result, reason
		body["progress"] = "0%"
		if status == "SUCCESS" {
			body["progress"] = "100%"
		}
	}
	if usage != nil {
		body["usage"], body["usagePersisted"] = usage, true
	}
	return nil
}
