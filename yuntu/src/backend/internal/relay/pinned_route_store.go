package relay

import (
	"context"
	"errors"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

type pinnedReservation struct {
	resID, subID, userID, keyID, chanID, pinnedQuery, status                             string
	canonicalModel, upstreamModel, modality, proto, endpointOverride, endpoint, clientIP string
	fingerprint, createdAt, upstreamTaskID, mediaRecordID, requestFingerprint            string
	keyIdx                                                                               int
	reserved                                                                             int64
}

// PinAsyncTask 记录上游返回的任务 ID 与固定查询端点，保证异步轮询永不跨渠道。
func PinAsyncTask(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute, upstreamTaskID, pinnedQuery string) error {
	if route.Mode != "platform" || route.ReservationID == "" {
		return nil
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := db.ExecContext(ctx, `
		UPDATE "Reservation"
		SET "upstreamTaskId" = ?, "pinnedQuery" = ?, "updatedAt" = ?
		WHERE "id" = ? AND "status" = 'reserved' AND ("upstreamTaskId" = '' OR "upstreamTaskId" = ?)
	`, strings.TrimSpace(upstreamTaskID), strings.TrimSpace(pinnedQuery), nowTS(), route.ReservationID, strings.TrimSpace(upstreamTaskID))
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err == nil && affected != 1 {
		return errors.New("预扣状态或原任务已变更，请核对原回执")
	}
	return err
}

func (s relayStore) pinnedChannel(ctx context.Context, chanID string) (chName, chProto, baseURL, keysRef, updatedAt string, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT "name", "protocol", "baseUrl", "apiKeysEncrypted", "updatedAt" FROM "RelayChannel" WHERE "id" = ?
	`, chanID).Scan(&chName, &chProto, &baseURL, &keysRef, &updatedAt)
	return chName, chProto, baseURL, keysRef, updatedAt, err
}

func (s relayStore) lookupPinnedReservation(ctx context.Context, submissionID, upstreamTaskID, workspace, owner string) (pinnedReservation, bool, error) {
	var row pinnedReservation
	const cols = `"id", "submissionId", "userId", "keyId", "channelId", "channelKeyIndex", "pinnedQuery", "canonicalModelId", "upstreamModelId", "modality", "protocol", "endpointOverride", "endpoint", "clientIp", "reservedMicros", "credentialFingerprint", "createdAt", "upstreamTaskId", "mediaRecordId", "requestFingerprint"`
	query := `SELECT ` + cols + ` FROM "Reservation" WHERE `
	args := []any{}
	if sub := strings.TrimSpace(submissionID); sub != "" {
		query += `"submissionId" = ?`
		args = append(args, sub)
	} else if task := strings.TrimSpace(upstreamTaskID); task != "" {
		query += `"upstreamTaskId" = ?`
		args = append(args, task)
	} else {
		return pinnedReservation{}, false, nil
	}
	// Legacy rows have no workspace identity. Only their authenticated billing
	// user, in that user's registered workspace, can recover them.
	query += ` AND (("workspaceId" = ? AND "requestUserId" = ?) OR
	  ("workspaceId" = '' AND "userId" = ? AND ? <> '' AND
	   EXISTS (SELECT 1 FROM "User" u WHERE u."id" = "Reservation"."userId" AND u."workspaceId" = ?)))`
	args = append(args, workspace, owner, owner, owner, workspace)
	// Upstream IDs belong to a provider account, so several reservations can
	// legitimately share one. Never use arrival order to select another task.
	rows, err := s.db.QueryContext(ctx, query+` LIMIT 2`, args...)
	if err != nil {
		return pinnedReservation{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return pinnedReservation{}, false, rows.Err()
	}
	if err := rows.Scan(&row.resID, &row.subID, &row.userID, &row.keyID, &row.chanID, &row.keyIdx, &row.pinnedQuery, &row.canonicalModel, &row.upstreamModel, &row.modality, &row.proto, &row.endpointOverride, &row.endpoint, &row.clientIP, &row.reserved, &row.fingerprint, &row.createdAt, &row.upstreamTaskID, &row.mediaRecordID, &row.requestFingerprint); err != nil {
		return pinnedReservation{}, false, err
	}
	if rows.Next() || (upstreamTaskID != "" && row.upstreamTaskID != upstreamTaskID) {
		return pinnedReservation{}, false, errPinnedRouteUnavailable
	}
	if err := rows.Err(); err != nil {
		return pinnedReservation{}, false, err
	}
	return row, true, nil
}
