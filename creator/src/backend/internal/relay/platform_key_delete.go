package relay

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
)

const maxPlatformKeyPoints = float64(math.MaxInt64/relaydomain.MicrosPerPoint) / 2

func pointsToPositiveMicros(points float64, invalidMsg string) (int64, error) {
	if math.IsNaN(points) || math.IsInf(points, 0) || points <= 0 || points > maxPlatformKeyPoints {
		return 0, errors.New(invalidMsg)
	}
	micros := int64(math.Round(points * float64(relaydomain.MicrosPerPoint)))
	if micros <= 0 {
		return 0, errors.New(invalidMsg)
	}
	return micros, nil
}

func proportionalMigratedBalances(microsTotal, available, grantMicros, purchasedMicros int64) (migratedGrant, migratedPurchased int64) {
	if available <= 0 || microsTotal <= 0 {
		return 0, 0
	}
	effectiveGrant := min(max(0, grantMicros), microsTotal)
	effectivePurchased := max(0, purchasedMicros)
	if effectiveGrant+effectivePurchased == 0 {
		effectivePurchased = microsTotal
	}
	if effectiveGrant > 0 {
		migratedGrant = int64(math.Round(float64(effectiveGrant) * (float64(available) / float64(microsTotal))))
		migratedGrant = min(max(0, migratedGrant), min(available, effectiveGrant))
	}
	migratedPurchased = available - migratedGrant
	return migratedGrant, migratedPurchased
}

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
