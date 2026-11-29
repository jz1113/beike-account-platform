package auth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"beike.local/cloud/src/backend/internal/auth/application"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
)

type AdminSessions struct{ DB *sql.DB }

func (s AdminSessions) Close() error { return s.DB.Close() }

func (s AdminSessions) PasswordHash(ctx context.Context) string {
	var hash string
	if err := s.DB.QueryRowContext(ctx, `SELECT "adminPasswordHash" FROM "PricingSetting" WHERE "id"=1`).Scan(&hash); err != nil {
		return ""
	}
	return hash
}

func (s AdminSessions) Attempt(ctx context.Context, ip string) (application.LoginAttempt, error) {
	return readAdminAttempt(ctx, s.DB, ip)
}

func readAdminAttempt(ctx context.Context, reader accountReader, ip string) (application.LoginAttempt, error) {
	var attempt application.LoginAttempt
	var until string
	err := reader.QueryRowContext(ctx, `SELECT "failures", "lockedUntil" FROM "AdminLoginAttempt" WHERE "ip"=?`, ip).Scan(&attempt.Failures, &until)
	if errors.Is(err, sql.ErrNoRows) {
		return attempt, nil
	}
	attempt.LockedUntil = parseTimestamp(until)
	return attempt, err
}

func (s AdminSessions) UpdateAttempt(ctx context.Context, ip string, now time.Time, update func(application.LoginAttempt) application.LoginAttempt) (application.LoginAttempt, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return application.LoginAttempt{}, err
	}
	defer tx.Rollback()
	attempt, err := readAdminAttempt(ctx, tx, ip)
	if err != nil {
		return application.LoginAttempt{}, err
	}
	attempt = update(attempt)
	until := ""
	if !attempt.LockedUntil.IsZero() {
		until = attempt.LockedUntil.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO "AdminLoginAttempt" ("ip","failures","lockedUntil","updatedAt") VALUES (?,?,?,?)
		ON CONFLICT("ip") DO UPDATE SET "failures"=excluded."failures", "lockedUntil"=excluded."lockedUntil", "updatedAt"=excluded."updatedAt"
	`, ip, attempt.Failures, until, now.UTC().Format("2006-01-02T15:04:05.000Z"))
	if err != nil {
		return application.LoginAttempt{}, err
	}
	return attempt, tx.Commit()
}

func (s AdminSessions) FindSession(ctx context.Context, tokenHash string) (application.AdminSession, error) {
	var session application.AdminSession
	err := s.DB.QueryRowContext(ctx, `SELECT "username", "expiresAt" FROM "AdminSession" WHERE "tokenHash"=?`, tokenHash).Scan(&session.Username, &session.ExpiresAt)
	session.Expiry = parseTimestamp(session.ExpiresAt)
	return session, err
}

func (s AdminSessions) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM "AdminSession" WHERE "tokenHash"=?`, tokenHash)
	return err
}

func (s AdminSessions) CreateSession(ctx context.Context, session application.AdminSession) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return adminStorageError("启动管理员登录事务失败", err)
	}
	defer tx.Rollback()
	attempt, err := readAdminAttempt(ctx, tx, session.IP)
	if err != nil {
		return adminStorageError("检查管理员登录锁定状态失败", err)
	}
	now := parseTimestamp(session.CreatedAt)
	if attempt.LockedUntil.After(now) {
		return &apperrors.Error{Code: apperrors.RateLimited, Message: "连续登录失败次数过多，该 IP 已被锁定 15 分钟，请稍后再试", RetryAfterSec: max(1, int(attempt.LockedUntil.Sub(now).Seconds()))}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM "AdminLoginAttempt" WHERE "ip"=?`, session.IP); err != nil {
		return adminStorageError("写入管理员会话失败", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "AdminSession" ("id","username","tokenHash","ip","expiresAt","createdAt") VALUES (?,?,?,?,?,?)
	`, session.ID, session.Username, session.TokenHash, session.IP, session.ExpiresAt, session.CreatedAt); err != nil {
		return adminStorageError("写入管理员会话失败", err)
	}
	if err := tx.Commit(); err != nil {
		return adminStorageError("提交管理员会话失败", err)
	}
	return nil
}

func (s AdminSessions) ChangePassword(ctx context.Context, hash, currentTokenHash, updatedAt string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return adminStorageError("启动改密事务失败", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "PricingSetting" ("id","adminPasswordHash","updatedAt") VALUES (1,?,?)
		ON CONFLICT("id") DO UPDATE SET "adminPasswordHash"=excluded."adminPasswordHash", "updatedAt"=excluded."updatedAt"
	`, hash, updatedAt); err != nil {
		return adminStorageError("保存新管理员密码失败", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM "AdminSession" WHERE "tokenHash" != ?`, currentTokenHash); err != nil {
		return adminStorageError("吊销旧管理员会话失败", err)
	}
	if err := tx.Commit(); err != nil {
		return adminStorageError("提交管理员密码修改失败", err)
	}
	return nil
}

func adminStorageError(message string, err error) error {
	return &apperrors.Error{Code: apperrors.Internal, Message: message, Cause: err}
}
