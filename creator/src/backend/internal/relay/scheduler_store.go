package relay

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func userHasBoundActiveKey(ctx context.Context, cfg config.Config, userID string) bool {
	if strings.TrimSpace(cfg.SQLiteFile()) == "" {
		return false
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return false
	}
	defer db.Close()
	var activeKeyID string
	if err := db.QueryRowContext(ctx, `
		SELECT COALESCE(k."id", '')
		FROM "User" u
		JOIN "PlatformKey" k ON k."id" = u."activeKeyId"
		WHERE u."id" = ? AND u."status" = 'active' AND k."status" = 'active'
	`, userID).Scan(&activeKeyID); err != nil {
		return false
	}
	return activeKeyID != ""
}

type submissionReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func checkSubmission(ctx context.Context, db submissionReader, submission, workspace, owner, key, fingerprint string) error {
	var matches bool
	var record, state string
	err := db.QueryRowContext(ctx, `SELECT ? <> '' AND "workspaceId"=? AND "requestUserId"=? AND "keyId"=? AND "requestFingerprint"=?,
        "mediaRecordId","status" FROM "Reservation" WHERE "submissionId"=?`, fingerprint, workspace, owner, key, fingerprint, submission).Scan(&matches, &record, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if matches && (record != "" || state == "reserved") {
		return &RouteError{Status: 409, Code: "ORIGINAL_MEDIA_RECEIPT", Message: "请查询原操作回执", MediaRecordID: record}
	}
	return reservationConflict()
}

// BindMediaRecord links only the local task actually claimed by this reservation.
func BindMediaRecord(ctx context.Context, cfg config.Config, route relaydomain.ResolvedRoute, recordID string) error {
	if route.Mode != "platform" {
		return nil
	}
	store, err := openRelayStore(cfg)
	if err != nil {
		return err
	}
	defer store.close()
	res, err := store.db.ExecContext(ctx, `UPDATE Reservation SET mediaRecordId=? WHERE id=? AND submissionId=? AND keyId=? AND status='reserved' AND mediaRecordId=''
        AND EXISTS (SELECT 1 FROM ImageTask t WHERE t.id=? AND t.workspaceId=Reservation.workspaceId
        AND t.idempotencyKey=substr(Reservation.submissionId,instr(Reservation.submissionId,':')+1)
        AND t.mediaType=Reservation.modality)`, recordID, route.ReservationID, route.SubmissionID, route.KeyID, recordID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("无法核对原预扣与本地任务")
	}
	return err
}

type reservationWrite struct {
	id, submissionID, userID, keyID, channelID                                    string
	workspace, requestUser, credentialFingerprint, requestFingerprint             string
	channelKeyIndex                                                               int
	canonical, upstream, modality, protocol, endpointOverride, endpoint, clientIP string
	micros                                                                        int64
	at, priceSnapshotJSON                                                         string
}

func (s relayStore) directCanonicalModel(ctx context.Context, rawTrimmed, modality string) (string, error) {
	var directID string
	err := s.db.QueryRowContext(ctx, `
			SELECT b."canonicalModelId"
			FROM "ChannelModelBinding" b
			JOIN "RelayChannel" c ON c."id" = b."channelId"
			WHERE lower(b."canonicalModelId") = lower(?)
			  AND b."modality" = ?
			  AND b."enabled" = 1
			  AND c."status" = 'enabled'
			LIMIT 1
		`, rawTrimmed, modality).Scan(&directID)
	return directID, err
}

type reservationTx struct {
	tx *sql.Tx
}

func (s relayStore) beginReservation(ctx context.Context) (reservationTx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	return reservationTx{tx: tx}, err
}

func (t reservationTx) rollback() {
	_ = t.tx.Rollback()
}

func (t reservationTx) commit() error {
	return t.tx.Commit()
}

type platformKeyBalance struct {
	total, used, reserved                         int64
	status, expiresAt, boundUserID, assignedEmail string
}

func (t reservationTx) keyBalance(ctx context.Context, keyID string) (platformKeyBalance, error) {
	var balance platformKeyBalance
	err := t.tx.QueryRowContext(ctx, `
		SELECT "microsTotal", "microsUsed", "microsReserved", "status", "expiresAt", "boundUserId", "assignedEmail"
		FROM "PlatformKey" WHERE "id" = ?
	`, keyID).Scan(&balance.total, &balance.used, &balance.reserved, &balance.status, &balance.expiresAt, &balance.boundUserID, &balance.assignedEmail)
	return balance, err
}

func (t reservationTx) reserveBalance(ctx context.Context, keyID, ts string, estimatedMicros int64) error {
	_, err := t.tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "microsReserved" = "microsReserved" + ?, "lastUsedAt" = ?, "updatedAt" = ?
		WHERE "id" = ?
	`, estimatedMicros, ts, ts, keyID)
	return err
}

func (t reservationTx) insertReservation(ctx context.Context, input reservationWrite) error {
	result, err := t.tx.ExecContext(ctx, `
		INSERT INTO "Reservation" (
			"id", "submissionId", "userId", "keyId", "channelId", "channelKeyIndex",
			"upstreamTaskId", "pinnedQuery", "canonicalModelId", "upstreamModelId",
			"modality", "protocol", "endpointOverride", "endpoint", "clientIp", "reservedMicros", "settledMicros",
			"status", "createdAt", "updatedAt", "workspaceId", "requestUserId", "credentialFingerprint", "requestFingerprint", "priceSnapshotJson"
		) VALUES (?, ?, ?, ?, ?, ?, '', '', ?, ?, ?, ?, ?, ?, ?, ?, 0, 'reserved', ?, ?, ?, ?, ?, ?, ?) ON CONFLICT("submissionId") DO NOTHING
	`, input.id, input.submissionID, input.userID, input.keyID, input.channelID, input.channelKeyIndex, input.canonical, input.upstream, input.modality, input.protocol, input.endpointOverride, input.endpoint, input.clientIP, input.micros, input.at, input.at, input.workspace, input.requestUser, input.credentialFingerprint, input.requestFingerprint, input.priceSnapshotJSON)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed != 1 {
		return reservationConflict()
	}
	return err
}

func (s relayStore) platformKeyByHash(ctx context.Context, hash string) (keyID, boundUserID, assignedEmail, status, expiresAt string, err error) {
	err = s.db.QueryRowContext(ctx, `
			SELECT "id", "boundUserId", "assignedEmail", "status", "expiresAt" FROM "PlatformKey" WHERE "keyHash" = ?
		`, hash).Scan(&keyID, &boundUserID, &assignedEmail, &status, &expiresAt)
	return keyID, boundUserID, assignedEmail, status, expiresAt, err
}

func (s relayStore) activePlatformKey(ctx context.Context, userID string) (string, error) {
	var keyID string
	err := s.db.QueryRowContext(ctx, `SELECT "activeKeyId" FROM "User" WHERE "id" = ? AND "status" = 'active'`, userID).Scan(&keyID)
	return keyID, err
}

func (s relayStore) scanCandidateBindings(ctx context.Context, canonical, modality string, visit func(candidateBinding)) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c."id", c."name", c."protocol", c."billingCurrency", c."quotaPerUsd", c."customFxRate",
		       c."baseUrl", c."apiKeysEncrypted", c."costFactor", c."priority", COALESCE(b."priorityOverride", 0), c."weight", c."successRate", c."avgLatencyMs",
		       b."upstreamModelId", b."protocolOverride", b."endpointOverride", b."unitCostCurrency", b."unitCostOverrideMicros", b."unitCostOutOverrideMicros"
		FROM "ChannelModelBinding" b
		JOIN "RelayChannel" c ON c."id" = b."channelId"
		WHERE lower(b."canonicalModelId") = lower(?)
		  AND b."modality" = ?
		  AND b."enabled" = 1
		  AND b."verifiedStatus" IN ('passed', 'bypassed')
		  AND c."status" = 'enabled'
	`, canonical, modality)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var c candidateBinding
		if err := rows.Scan(
			&c.channelID, &c.channelName, &c.channelProtocol, &c.billingCurrency, &c.quotaPerUSD, &c.customFXRate,
			&c.baseURL, &c.keysRef, &c.costFactor, &c.priority, &c.priorityOverride, &c.weight, &c.successRate, &c.avgLatencyMs,
			&c.upstreamModelID, &c.protocolOverride, &c.endpointOverride, &c.unitCostCurrency, &c.unitCostOverrideMicros, &c.unitCostOutOverrideMicros,
		); err != nil {
			return err
		}
		visit(c)
	}
	return rows.Err()
}

func (s relayStore) pricingSetting(ctx context.Context) (relaydomain.PricingSetting, error) {
	return LoadPricingSetting(ctx, s.db)
}

func (s relayStore) modelPrice(ctx context.Context, root, model, modality string) (relaydomain.ModelPrice, error) {
	return LoadModelPrice(ctx, s.db, root, model, modality)
}
