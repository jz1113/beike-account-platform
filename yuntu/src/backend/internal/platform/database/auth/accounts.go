package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/auth/application"
	"beike.local/cloud/src/backend/internal/auth/domain"
)

type Accounts struct {
	DB             *sql.DB
	SMTPConfigured bool
}

var _ application.AccountRepository = (*Accounts)(nil)
var _ application.AccountTransaction = (*accountTransaction)(nil)

func (r *Accounts) Close() error { return r.DB.Close() }
func (r *Accounts) Begin(ctx context.Context) (application.AccountTransaction, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &accountTransaction{tx: tx}, nil
}

type accountReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readAccount(ctx context.Context, reader accountReader, email string) (domain.Account, bool, error) {
	var user domain.Account
	err := reader.QueryRowContext(ctx, `SELECT "id", "email", "nickname", "passwordHash", "status", "activeKeyId", "workspaceId", "lastActiveAt", "createdAt" FROM "User" WHERE "email" = ?`, email).Scan(&user.ID, &user.Email, &user.Nickname, &user.PasswordHash, &user.Status, &user.ActiveKeyID, &user.WorkspaceID, &user.LastActiveAt, &user.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Account{}, false, nil
	}
	return user, err == nil, err
}

func (r *Accounts) AccountByEmail(ctx context.Context, email string) (domain.Account, bool, error) {
	return readAccount(ctx, r.DB, email)
}

func (r *Accounts) Policy(ctx context.Context) domain.RegistrationPolicy {
	policy := domain.RegistrationPolicy{SMTPConfigured: r.SMTPConfigured}
	var host string
	if err := r.DB.QueryRowContext(ctx, `SELECT "smtpHost" FROM "PricingSetting" WHERE "id" = 1`).Scan(&host); err == nil && strings.TrimSpace(host) != "" {
		policy.SMTPConfigured = true
	}
	var flag int
	if err := r.DB.QueryRowContext(ctx, `SELECT "registerRequireEmailCode" FROM "PricingSetting" WHERE "id" = 1`).Scan(&flag); err == nil {
		policy.RequireEmailCodeOnRegister = flag != 0
	}
	return policy
}

func (r *Accounts) Profile(ctx context.Context, id string) (domain.Profile, error) {
	var user domain.Profile
	err := r.DB.QueryRowContext(ctx, `SELECT "id", "email", "nickname", "status", "activeKeyId", "workspaceId", "lastActiveAt", "createdAt" FROM "User" WHERE "id" = ?`, id).Scan(&user.ID, &user.Email, &user.Nickname, &user.Status, &user.ActiveKeyID, &user.WorkspaceID, &user.LastActiveAt, &user.CreatedAt)
	return user, err
}

func (r *Accounts) Quota(ctx context.Context, key string) (domain.KeyQuota, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return domain.KeyQuota{}, nil
	}
	q := domain.KeyQuota{KeyID: key}
	err := r.DB.QueryRowContext(ctx, `SELECT "keyPrefix", "status", "microsTotal", "microsUsed", "microsReserved", "expiresAt" FROM "PlatformKey" WHERE "id" = ?`, key).Scan(&q.KeyPrefix, &q.Status, &q.MicrosTotal, &q.MicrosUsed, &q.MicrosReserved, &q.ExpiresAt)
	if err != nil {
		return domain.KeyQuota{}, err
	}
	q.HasActiveKey = true
	return q, nil
}

func (r *Accounts) Session(ctx context.Context, hash string) (domain.SessionIdentity, bool, error) {
	var session domain.SessionIdentity
	var expires string
	err := r.DB.QueryRowContext(ctx, `SELECT u."id", u."email", u."workspaceId", u."activeKeyId", u."status", s."expiresAt" FROM "UserSession" s JOIN "User" u ON u."id" = s."userId" WHERE s."tokenHash" = ?`, hash).Scan(&session.UserID, &session.Email, &session.WorkspaceID, &session.ActiveKeyID, &session.Status, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.SessionIdentity{}, false, nil
	}
	session.ExpiresAt = parseTimestamp(expires)
	return session, err == nil, err
}

func (r *Accounts) DeleteSession(ctx context.Context, hash string) error {
	_, err := r.DB.ExecContext(ctx, `DELETE FROM "UserSession" WHERE "tokenHash" = ?`, hash)
	return err
}

type accountTransaction struct{ tx *sql.Tx }

func (t *accountTransaction) Commit() error   { return t.tx.Commit() }
func (t *accountTransaction) Rollback() error { return t.tx.Rollback() }
func (t *accountTransaction) AccountByEmail(ctx context.Context, email string) (domain.Account, bool, error) {
	return readAccount(ctx, t.tx, email)
}

func (t *accountTransaction) CountEmail(ctx context.Context, email string) (int, error) {
	var count int
	err := t.tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM "User" WHERE "email" = ?`, email).Scan(&count)
	return count, err
}

func (t *accountTransaction) InsertAccount(ctx context.Context, user domain.Account) error {
	_, err := t.tx.ExecContext(ctx, `INSERT INTO "User" ("id", "email", "nickname", "passwordHash", "status", "activeKeyId", "workspaceId", "lastActiveAt", "createdAt", "updatedAt") VALUES (?, ?, ?, ?, 'active', '', ?, ?, ?, ?)`, user.ID, user.Email, user.Nickname, user.PasswordHash, user.WorkspaceID, user.LastActiveAt, user.CreatedAt, user.LastActiveAt)
	return err
}

func (t *accountTransaction) LatestCode(ctx context.Context, email, purpose string) (domain.VerificationCode, bool, error) {
	var code domain.VerificationCode
	var expires, consumed string
	err := t.tx.QueryRowContext(ctx, `SELECT "id", "codeHash", "attempts", "expiresAt", "consumedAt" FROM "EmailCode" WHERE "email" = ? AND "purpose" = ? AND "deliveryFailed" = 0 ORDER BY "createdAt" DESC, rowid DESC LIMIT 1`, email, purpose).Scan(&code.ID, &code.Hash, &code.Attempts, &expires, &consumed)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && consumed != "") {
		return domain.VerificationCode{}, false, nil
	}
	code.ExpiresAt = parseTimestamp(expires)
	return code, err == nil, err
}

func (t *accountTransaction) IncrementCodeAttempts(ctx context.Context, id string) error {
	_, err := t.tx.ExecContext(ctx, `UPDATE "EmailCode" SET "attempts" = "attempts" + 1 WHERE "id" = ?`, id)
	return err
}

func (t *accountTransaction) ConsumeCode(ctx context.Context, id string, now time.Time) error {
	_, err := t.tx.ExecContext(ctx, `UPDATE "EmailCode" SET "consumedAt" = ? WHERE "id" = ?`, timestamp(now), id)
	return err
}

func (t *accountTransaction) InsertSession(ctx context.Context, session domain.Session) error {
	_, err := t.tx.ExecContext(ctx, `INSERT INTO "UserSession" ("id", "userId", "tokenHash", "ip", "userAgent", "expiresAt", "createdAt") VALUES (?, ?, ?, ?, ?, ?, ?)`, session.ID, session.UserID, session.TokenHash, session.IP, session.UserAgent, timestamp(session.ExpiresAt), timestamp(session.CreatedAt))
	return err
}

func (t *accountTransaction) TouchAccount(ctx context.Context, id string, now time.Time) error {
	_, err := t.tx.ExecContext(ctx, `UPDATE "User" SET "lastActiveAt" = ?, "updatedAt" = ? WHERE "id" = ?`, timestamp(now), timestamp(now), id)
	return err
}

func (t *accountTransaction) UpdatePassword(ctx context.Context, id, hash string, now time.Time) error {
	_, err := t.tx.ExecContext(ctx, `UPDATE "User" SET "passwordHash" = ?, "lastActiveAt" = ?, "updatedAt" = ? WHERE "id" = ?`, hash, timestamp(now), timestamp(now), id)
	return err
}

func (t *accountTransaction) DeleteUserSessions(ctx context.Context, id string) error {
	_, err := t.tx.ExecContext(ctx, `DELETE FROM "UserSession" WHERE "userId" = ?`, id)
	return err
}

func parseTimestamp(raw string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05"} {
		if value, err := time.Parse(layout, strings.TrimSpace(raw)); err == nil {
			return value.UTC()
		}
	}
	return time.Time{}
}
