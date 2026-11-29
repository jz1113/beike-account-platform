package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/auth/application"
)

type EmailCodes struct{ DB *sql.DB }
type emailCodeLimits struct{ reader accountReader }

func (r *EmailCodes) LastSent(ctx context.Context, email, purpose string) (time.Time, error) {
	return (emailCodeLimits{r.DB}).LastSent(ctx, email, purpose)
}

func (r *EmailCodes) CountIP(ctx context.Context, ip string, cutoff time.Time) (int, error) {
	return (emailCodeLimits{r.DB}).CountIP(ctx, ip, cutoff)
}

func (r *EmailCodes) Close() error { return r.DB.Close() }

func (r emailCodeLimits) Account(ctx context.Context, email string) (bool, string, error) {
	var id, status string
	err := r.reader.QueryRowContext(ctx, `SELECT "id", "status" FROM "User" WHERE "email" = ?`, email).Scan(&id, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	return err == nil, status, err
}

func (r emailCodeLimits) LastSent(ctx context.Context, email, purpose string) (time.Time, error) {
	var raw string
	err := r.reader.QueryRowContext(ctx, `SELECT "createdAt" FROM "EmailCode" WHERE "email" = ? AND "purpose" = ? AND "deliveryFailed"=0 ORDER BY "createdAt" DESC LIMIT 1`, email, purpose).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05"} {
		if value, err := time.Parse(layout, strings.TrimSpace(raw)); err == nil {
			return value.UTC(), nil
		}
	}
	return time.Time{}, nil
}

func (r emailCodeLimits) CountIP(ctx context.Context, ip string, cutoff time.Time) (int, error) {
	var count int
	err := r.reader.QueryRowContext(ctx, `SELECT COUNT(1) FROM "EmailCode" WHERE "requestIp" = ? AND "createdAt" >= ?`, ip, timestamp(cutoff)).Scan(&count)
	return count, err
}

func (r *EmailCodes) Reserve(ctx context.Context, code application.EmailCodeRecord, eligible func(application.EmailCodeEligibility) (bool, error)) (bool, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	send, err := eligible(emailCodeLimits{tx})
	if err != nil {
		return false, err
	}
	consumed := ""
	if !send {
		// Ineligible addresses share the public cooldown but receive no usable code.
		consumed, code.CodeHash = timestamp(code.CreatedAt), ""
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO "EmailCode" ("id", "email", "purpose", "codeHash", "attempts", "requestIp", "expiresAt", "consumedAt", "createdAt") VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?)`, code.ID, code.Email, code.Purpose, code.CodeHash, code.RequestIP, timestamp(code.ExpiresAt), consumed, timestamp(code.CreatedAt))
	if err != nil {
		return false, err
	}
	return send, tx.Commit()
}

func (r *EmailCodes) DiscardFailed(ctx context.Context, id string, now time.Time) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE "EmailCode" SET "deliveryFailed"=1,"codeHash"='',"consumedAt"=? WHERE "id"=?`, timestamp(now), id)
	return err
}

func timestamp(value time.Time) string { return value.UTC().Format("2006-01-02T15:04:05.000Z") }
