package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"beike.local/cloud/src/backend/internal/auth/application"
)

func (r *Accounts) PasswordAttempt(ctx context.Context, email, ip string) (application.LoginAttempt, error) {
	return readPasswordAttempt(ctx, r.DB, email, ip)
}

func (t *accountTransaction) PasswordAttempt(ctx context.Context, email, ip string) (application.LoginAttempt, error) {
	return readPasswordAttempt(ctx, t.tx, email, ip)
}

func readPasswordAttempt(ctx context.Context, reader accountReader, email, ip string) (application.LoginAttempt, error) {
	var a application.LoginAttempt
	var until string
	err := reader.QueryRowContext(ctx, `SELECT failures,lockedUntil FROM PasswordLoginAttempt WHERE email=? AND ip=?`, email, ip).Scan(&a.Failures, &until)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil
	}
	a.LockedUntil = parseTimestamp(until)
	return a, err
}

func (t *accountTransaction) SavePasswordAttempt(ctx context.Context, email, ip string, attempt application.LoginAttempt) error {
	if attempt.Failures == 0 {
		_, err := t.tx.ExecContext(ctx, `DELETE FROM PasswordLoginAttempt WHERE email=? AND ip=?`, email, ip)
		return err
	}
	until := ""
	if !attempt.LockedUntil.IsZero() {
		until = timestamp(attempt.LockedUntil)
	}
	if _, err := t.tx.ExecContext(ctx, `INSERT INTO PasswordLoginAttempt (email,ip,failures,lockedUntil) VALUES (?,?,?,?) ON CONFLICT(email,ip) DO UPDATE SET failures=excluded.failures, lockedUntil=excluded.lockedUntil`, email, ip, attempt.Failures, until); err != nil {
		return err
	}
	if !attempt.LockedUntil.IsZero() {
		staleCutoff := timestamp(attempt.LockedUntil.Add(-48 * time.Hour))
		_, _ = t.tx.ExecContext(ctx, `DELETE FROM PasswordLoginAttempt WHERE lockedUntil != '' AND lockedUntil < ?`, staleCutoff)
	}
	return nil
}

func (t *accountTransaction) ClearPasswordAttemptsByEmail(ctx context.Context, email string) error {
	_, err := t.tx.ExecContext(ctx, `DELETE FROM PasswordLoginAttempt WHERE email=?`, email)
	return err
}

// ClearEmailPasswordAttempts 清除指定邮箱在所有来源 IP 下的登录失败锁定记录。
func ClearEmailPasswordAttempts(ctx context.Context, db *sql.DB, email string) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM PasswordLoginAttempt WHERE email=?`, email)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ClearAllPasswordAttempts 清除全部用户密码登录失败锁定记录。
func ClearAllPasswordAttempts(ctx context.Context, db *sql.DB) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM PasswordLoginAttempt`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PurgeExpiredAuthRecords 清理已过期的用户/管理员会话及陈旧登录锁定记录。
func PurgeExpiredAuthRecords(ctx context.Context, db *sql.DB, now time.Time) error {
	nowTS := timestamp(now.UTC())
	staleAttemptTS := timestamp(now.UTC().Add(-24 * time.Hour))
	if _, err := db.ExecContext(ctx, `DELETE FROM "UserSession" WHERE "expiresAt" != '' AND "expiresAt" < ?`, nowTS); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM "AdminSession" WHERE "expiresAt" != '' AND "expiresAt" < ?`, nowTS); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM PasswordLoginAttempt WHERE lockedUntil != '' AND lockedUntil < ?`, staleAttemptTS); err != nil {
		return err
	}
	return nil
}

// ResetUserPasswordAndUnlock 在同一事务内更新用户密码、吊销旧会话并解除登录失败锁定。
func ResetUserPasswordAndUnlock(ctx context.Context, db *sql.DB, email, passwordHash string, now time.Time) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	nowTS := timestamp(now.UTC())
	var userID string
	err = tx.QueryRowContext(ctx, `SELECT "id" FROM "User" WHERE "email" = ?`, email).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "User" SET "passwordHash" = ?, "updatedAt" = ? WHERE "id" = ?`, passwordHash, nowTS, userID); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM "UserSession" WHERE "userId" = ?`, userID); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM PasswordLoginAttempt WHERE email = ?`, email); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
