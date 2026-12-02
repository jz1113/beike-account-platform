package relay

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

var (
	// ErrPlatformKeyNotFound 表示指定的专属算力卡密不存在或已被删除。
	ErrPlatformKeyNotFound = errors.New("算力卡密不存在")
	// ErrPlatformKeyNotRevoked 表示卡密尚未吊销，不允许直接物理删除。
	ErrPlatformKeyNotRevoked = errors.New("仅支持删除已吊销的算力卡密，请先吊销后再删除")
	// ErrPlatformKeyHasPendingReservation 表示该卡密仍有关联的在途预扣任务。
	ErrPlatformKeyHasPendingReservation = errors.New("该卡密仍有未完结的预扣任务，暂不可删除")
)

// DeleteRevokedPlatformKey 物理删除已吊销且无在途预扣的算力卡密，同时清理关联 User.activeKeyId 与 KeyLedger（保留 RelayLog 供审计）。
func DeleteRevokedPlatformKey(ctx context.Context, db *sql.DB, keyID string) error {
	trimmedID := strings.TrimSpace(keyID)
	if trimmedID == "" {
		return ErrPlatformKeyNotFound
	}
	if db == nil {
		return errors.New("数据库未初始化")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	var microsReserved int64
	err = tx.QueryRowContext(ctx, `
		SELECT "status", "microsReserved" FROM "PlatformKey" WHERE "id" = ?
	`, trimmedID).Scan(&status, &microsReserved)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPlatformKeyNotFound
	}
	if err != nil {
		return err
	}
	if status != "revoked" {
		return ErrPlatformKeyNotRevoked
	}
	if microsReserved > 0 {
		return ErrPlatformKeyHasPendingReservation
	}

	var pendingReservations int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM "Reservation"
		WHERE "keyId" = ? AND "status" IN ('reserved', 'holding_for_provider', 'provider_unknown')
	`, trimmedID).Scan(&pendingReservations); err != nil {
		return err
	}
	if pendingReservations > 0 {
		return ErrPlatformKeyHasPendingReservation
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE "User" SET "activeKeyId" = '', "updatedAt" = ? WHERE "activeKeyId" = ?
	`, nowTS(), trimmedID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM "KeyLedger" WHERE "keyId" = ?`, trimmedID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `
		DELETE FROM "PlatformKey" WHERE "id" = ? AND "status" = 'revoked'
	`, trimmedID)
	if err != nil {
		return err
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return ErrPlatformKeyNotFound
	}
	return tx.Commit()
}
