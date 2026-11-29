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
	DB *sql.DB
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
	err := reader.QueryRowContext(ctx, `SELECT "id", "email", "nickname", "passwordHash", "legacyEnterpriseLogin", "status", "activeKeyId", "workspaceId", "lastActiveAt", "createdAt" FROM "User" WHERE "email" = ?`, email).Scan(&user.ID, &user.Email, &user.Nickname, &user.PasswordHash, &user.LegacyEnterpriseLogin, &user.Status, &user.ActiveKeyID, &user.WorkspaceID, &user.LastActiveAt, &user.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Account{}, false, nil
	}
	return user, err == nil, err
}

func (r *Accounts) AccountByEmail(ctx context.Context, email string) (domain.Account, bool, error) {
	return readAccount(ctx, r.DB, email)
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

func (t *accountTransaction) InsertSession(ctx context.Context, session domain.Session) error {
	_, err := t.tx.ExecContext(ctx, `INSERT INTO "UserSession" ("id", "userId", "tokenHash", "ip", "userAgent", "expiresAt", "createdAt") VALUES (?, ?, ?, ?, ?, ?, ?)`, session.ID, session.UserID, session.TokenHash, session.IP, session.UserAgent, timestamp(session.ExpiresAt), timestamp(session.CreatedAt))
	return err
}

func (t *accountTransaction) TouchAccount(ctx context.Context, id string, now time.Time) error {
	_, err := t.tx.ExecContext(ctx, `UPDATE "User" SET "lastActiveAt" = ?, "updatedAt" = ? WHERE "id" = ?`, timestamp(now), timestamp(now), id)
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

func timestamp(value time.Time) string { return value.UTC().Format("2006-01-02T15:04:05.000Z") }
