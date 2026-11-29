package relay

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

const redeemCodePrefix = "bk_rdm_"

var (
	errInvalidRedeemBatch  = errors.New("请填写批次名称、有效积分、1 至 500 的整数张数及非负实收金额，备注最多 500 字")
	errInvalidRedeemExpiry = errors.New("到期时间必须留空或填写未来的日期或 RFC3339 时间")
	errRedeemUnavailable   = errors.New("卡密无效、已使用、已过期或已停用")
	errRedeemKeyInactive   = errors.New("当前专属 Key 无法充值，请联系管理员处理")
)

type redeemBatchInput struct {
	Name      string  `json:"name"`
	Points    float64 `json:"points"`
	Count     int     `json:"count"`
	PaidCents int64   `json:"paidCents"`
	ExpiresAt string  `json:"expiresAt"`
	Note      string  `json:"note"`
}

type redeemBatch struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	BatchCode     string  `json:"batchCode"`
	Points        float64 `json:"points"`
	Count         int     `json:"count"`
	RedeemedCount int     `json:"redeemedCount"`
	PaidCents     int64   `json:"paidCents"`
	Status        string  `json:"status"`
	ExpiresAt     string  `json:"expiresAt"`
	Note          string  `json:"note"`
	CreatedBy     string  `json:"createdBy"`
	CreatedAt     string  `json:"createdAt"`
	UpdatedAt     string  `json:"updatedAt"`
}

const redeemBatchSelect = `SELECT "id", "name", "batchCode", "faceValueMicros", "count", "redeemedCount",
	"paidCents", "status", "expiresAt", "note", "createdBy", "createdAt", "updatedAt" FROM "RedeemBatch"`

func scanRedeemBatch(row interface{ Scan(...any) error }) (redeemBatch, error) {
	var batch redeemBatch
	var micros int64
	err := row.Scan(&batch.ID, &batch.Name, &batch.BatchCode, &micros, &batch.Count, &batch.RedeemedCount,
		&batch.PaidCents, &batch.Status, &batch.ExpiresAt, &batch.Note, &batch.CreatedBy, &batch.CreatedAt, &batch.UpdatedAt)
	batch.Points = float64(micros) / float64(relaydomain.MicrosPerPoint)
	return batch, err
}

func (s relayStore) listRedeemBatches(ctx context.Context) ([]redeemBatch, error) {
	rows, err := s.db.QueryContext(ctx, redeemBatchSelect+` WHERE "status" <> 'deleted' ORDER BY "createdAt" DESC, "id" DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	batches := []redeemBatch{}
	for rows.Next() {
		batch, err := scanRedeemBatch(rows)
		if err != nil {
			return nil, err
		}
		batches = append(batches, batch)
	}
	return batches, rows.Err()
}

func newRedeemBatch(in redeemBatchInput, actor string) (redeemBatch, int64, error) {
	name, note := strings.TrimSpace(in.Name), strings.TrimSpace(in.Note)
	micros := math.Round(in.Points * float64(relaydomain.MicrosPerPoint))
	if name == "" || utf8.RuneCountInString(name) > 100 || utf8.RuneCountInString(note) > 500 ||
		!(in.Points >= 0.01 && micros < float64(math.MaxInt64)) || in.Count < 1 || in.Count > 500 || in.PaidCents < 0 {
		return redeemBatch{}, 0, errInvalidRedeemBatch
	}
	expiry, err := normalizeKeyExpiry(in.ExpiresAt)
	if err != nil || isPlatformKeyExpired(expiry, time.Now()) {
		return redeemBatch{}, 0, errInvalidRedeemExpiry
	}
	id, err := auth.NewID("rdmb")
	if err != nil {
		return redeemBatch{}, 0, err
	}
	ts := nowTS()
	return redeemBatch{ID: id, BatchCode: id, Name: name, Note: note, Points: micros / float64(relaydomain.MicrosPerPoint),
		Count: in.Count, PaidCents: in.PaidCents, Status: "active", ExpiresAt: expiry, CreatedBy: actor, CreatedAt: ts, UpdatedAt: ts}, int64(micros), nil
}

func (s relayStore) createRedeemBatch(ctx context.Context, batch redeemBatch, micros int64) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "RedeemBatch" ("id", "name", "batchCode", "faceValueMicros", "count", "paidCents",
			"status", "expiresAt", "note", "createdBy", "createdAt", "updatedAt")
		VALUES (?, ?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?)
	`, batch.ID, batch.Name, batch.BatchCode, micros, batch.Count, batch.PaidCents,
		batch.ExpiresAt, batch.Note, batch.CreatedBy, batch.CreatedAt, batch.UpdatedAt); err != nil {
		return nil, err
	}

	codes := make([]string, 0, batch.Count)
	for range batch.Count {
		id, err := auth.NewID("rdmc")
		if err != nil {
			return nil, err
		}
		// 12 字节随机值包含 96 位熵，截取前 3 个字符后仍保留 81 位未知熵。
		var secret [12]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return nil, err
		}
		code := redeemCodePrefix + base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret[:])
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO "RedeemCode" ("id", "batchId", "codeHash", "codePrefix", "faceValueMicros", "paidCents",
				"status", "expiresAt", "createdAt", "updatedAt")
			VALUES (?, ?, ?, ?, ?, ?, 'active', ?, ?, ?)
		`, id, batch.ID, auth.HashToken(code), code[:len(redeemCodePrefix)+3], micros,
			batch.PaidCents, batch.ExpiresAt, batch.CreatedAt, batch.UpdatedAt); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return codes, nil
}

func (s relayStore) setRedeemBatchStatus(ctx context.Context, id, status string) (redeemBatch, error) {
	// 核销与停用共用批次状态，重新启用时已核销卡密仍保留原状态。
	return scanRedeemBatch(s.db.QueryRowContext(ctx, `UPDATE "RedeemBatch" SET "status" = ?, "updatedAt" = ?
		WHERE "id" = ? AND "status" <> 'deleted' RETURNING "id", "name", "batchCode", "faceValueMicros", "count", "redeemedCount",
		"paidCents", "status", "expiresAt", "note", "createdBy", "createdAt", "updatedAt"`, status, nowTS(), id))
}

func (s relayStore) deleteRedeemBatch(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// 与兑换共用写事务锁，先封存批次，再清理未核销的凭据。
	var redeemedCount int
	if err := tx.QueryRowContext(ctx, `UPDATE "RedeemBatch" SET "status" = 'deleted', "updatedAt" = ?
		WHERE "id" = ? AND "status" <> 'deleted' RETURNING "redeemedCount"`, nowTS(), id).Scan(&redeemedCount); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM "RedeemCode"
		WHERE "batchId" = ? AND "status" <> 'redeemed' AND "redeemedAt" = ''`, id); err != nil {
		return err
	}
	if redeemedCount == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM "RedeemBatch"
			WHERE "id" = ? AND NOT EXISTS (SELECT 1 FROM "RedeemCode" WHERE "batchId" = ?)`, id, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type redeemReceipt struct {
	Points    float64           `json:"points"`
	ActiveKey PlatformKeyRecord `json:"activeKey"`
}

func redeemCode(ctx context.Context, cfg config.Config, userID, code string) (redeemReceipt, error) {
	if len(code) == 0 || len(code) > 128 {
		return redeemReceipt{}, errRedeemUnavailable
	}
	// SQLite 池用 BEGIN IMMEDIATE 开启写事务，串行化核销、停用与余额更新。
	db, err := database.OpenWriteImmediate(cfg.SQLiteFile())
	if err != nil {
		return redeemReceipt{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return redeemReceipt{}, err
	}
	defer tx.Rollback()

	hash := auth.HashToken(code)
	var id, batchID, codeExpiry, batchExpiry string
	var micros, paidCents int64
	err = tx.QueryRowContext(ctx, `
		SELECT c."id", c."batchId", c."faceValueMicros", c."paidCents", c."expiresAt", b."expiresAt"
		FROM "RedeemCode" c JOIN "RedeemBatch" b ON b."id" = c."batchId"
		WHERE c."codeHash" = ? AND c."status" IN ('active', 'unused') AND b."status" = 'active'
	`, hash).Scan(&id, &batchID, &micros, &paidCents, &codeExpiry, &batchExpiry)
	if errors.Is(err, sql.ErrNoRows) {
		return redeemReceipt{}, errRedeemUnavailable
	}
	if err != nil {
		return redeemReceipt{}, err
	}
	now := time.Now().UTC()
	if redeemExpired(codeExpiry, now) || redeemExpired(batchExpiry, now) || micros <= 0 || paidCents < 0 {
		return redeemReceipt{}, errRedeemUnavailable
	}

	ts := nowTS()
	keyID, err := redeemAccountKey(ctx, tx, userID, ts)
	if err != nil {
		return redeemReceipt{}, err
	}
	if err := expectRedeemUpdate(tx.ExecContext(ctx, `UPDATE "RedeemCode"
		SET "status" = 'redeemed', "redeemedByUserId" = ?, "redeemedByKeyId" = ?, "redeemedAt" = ?, "updatedAt" = ?
		WHERE "codeHash" = ? AND "status" IN ('active', 'unused')`, userID, keyID, ts, ts, hash)); err != nil {
		return redeemReceipt{}, err
	}
	if err := creditRedeemKey(ctx, tx, keyID, userID, id, micros, paidCents, ts); err != nil {
		return redeemReceipt{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "RedeemBatch" SET "redeemedCount" = "redeemedCount" + 1, "updatedAt" = ? WHERE "id" = ?`, ts, batchID); err != nil {
		return redeemReceipt{}, err
	}
	key, err := GetPlatformKeyByID(ctx, tx, keyID)
	if err != nil {
		return redeemReceipt{}, err
	}
	if err := tx.Commit(); err != nil {
		return redeemReceipt{}, err
	}
	return redeemReceipt{Points: float64(micros) / float64(relaydomain.MicrosPerPoint), ActiveKey: key}, nil
}

func redeemExpired(expiry string, now time.Time) bool {
	normalized, err := normalizeKeyExpiry(expiry)
	return err != nil || isPlatformKeyExpired(normalized, now)
}

func expectRedeemUpdate(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errRedeemUnavailable
	}
	return nil
}

func redeemAccountKey(ctx context.Context, tx *sql.Tx, userID, ts string) (string, error) {
	var keyID string
	err := tx.QueryRowContext(ctx, `SELECT "activeKeyId" FROM "User" WHERE "id" = ? AND "status" = 'active'`, userID).Scan(&keyID)
	if err != nil {
		return "", err
	}
	if keyID != "" {
		var expiry string
		err := tx.QueryRowContext(ctx, `SELECT "expiresAt" FROM "PlatformKey"
			WHERE "id" = ? AND "boundUserId" = ? AND "status" IN ('active', 'depleted')`, keyID, userID).Scan(&expiry)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && redeemExpired(expiry, time.Now())) {
			return "", errRedeemKeyInactive
		}
		return keyID, err
	}

	keyID, err = auth.NewID("key")
	if err != nil {
		return "", err
	}
	_, hash, prefix, err := generatePlatformKey()
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO "PlatformKey"
		("id", "keyHash", "keyPrefix", "boundUserId", "microsTotal", "createdAt", "updatedAt")
		VALUES (?, ?, ?, ?, 0, ?, ?)`, keyID, hash, prefix, userID, ts, ts); err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `UPDATE "User" SET "activeKeyId" = ?, "updatedAt" = ? WHERE "id" = ?`, keyID, ts, userID)
	return keyID, err
}

func creditRedeemKey(ctx context.Context, tx *sql.Tx, keyID, userID, redeemID string, micros, paidCents int64, ts string) error {
	// 兼容迁移后由旧签发逻辑创建、分项尚未记录的专属 Key。
	err := expectRedeemUpdate(tx.ExecContext(ctx, `UPDATE "PlatformKey"
		SET "purchasedMicros" = max("purchasedMicros", "microsTotal" - "grantMicros") + ?,
		    "microsTotal" = max("microsTotal", "grantMicros" + "purchasedMicros") + ?,
		    "paidCents" = "paidCents" + ?, "status" = 'active', "updatedAt" = ?
		WHERE "id" = ? AND "microsTotal" <= ? AND "grantMicros" <= ? - "purchasedMicros" AND "paidCents" <= ?`,
		micros, micros, paidCents, ts, keyID, int64(math.MaxInt64)-micros, int64(math.MaxInt64)-micros, int64(math.MaxInt64)-paidCents))
	if errors.Is(err, errRedeemUnavailable) {
		return errRedeemKeyInactive
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO "KeyLedger"
		("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES (?, ?, ?, 'redeem', ?, ?, ?, '', ?)`, "kdg_"+redeemID, keyID, userID, micros, paidCents, redeemID, ts)
	return err
}
