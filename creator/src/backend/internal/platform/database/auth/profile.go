package auth

import (
	"context"
	"database/sql"
	"errors"

	"beike.local/cloud/src/backend/internal/auth/domain"
)

func ensureUserProfileExtraTable(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS "UserProfileExtra" (
			"userId" TEXT PRIMARY KEY,
			"avatar" TEXT NOT NULL DEFAULT '',
			"signature" TEXT NOT NULL DEFAULT '',
			"updatedAt" TEXT NOT NULL DEFAULT ''
		);
	`)
	return err
}

// ReadUserProfileExtra 读取独立/C端用户在云图库中保存的扩展头像与个性签名。
func ReadUserProfileExtra(ctx context.Context, db *sql.DB, userID string) (avatar, signature string) {
	if db == nil || userID == "" {
		return "", ""
	}
	if err := ensureUserProfileExtraTable(ctx, db); err != nil {
		return "", ""
	}
	_ = db.QueryRowContext(ctx, `SELECT "avatar", "signature" FROM "UserProfileExtra" WHERE "userId"=?`, userID).Scan(&avatar, &signature)
	return avatar, signature
}

// SaveUserProfileExtra 更新独立/C端用户的昵称、头像与个性签名并返回最新档案。
func SaveUserProfileExtra(ctx context.Context, db *sql.DB, userID, nickname, avatar, signature, updatedAt string) (domain.Profile, error) {
	if err := ensureUserProfileExtraTable(ctx, db); err != nil {
		return domain.Profile{}, err
	}
	if nickname != "" {
		if _, err := db.ExecContext(ctx, `UPDATE "User" SET "nickname"=?, "updatedAt"=? WHERE "id"=?`, nickname, updatedAt, userID); err != nil {
			return domain.Profile{}, err
		}
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO "UserProfileExtra" ("userId", "avatar", "signature", "updatedAt") VALUES (?, ?, ?, ?)
		ON CONFLICT("userId") DO UPDATE SET
			"avatar" = CASE WHEN excluded."avatar" != '' THEN excluded."avatar" ELSE "UserProfileExtra"."avatar" END,
			"signature" = excluded."signature",
			"updatedAt" = excluded."updatedAt"
	`, userID, avatar, signature, updatedAt); err != nil {
		return domain.Profile{}, err
	}
	return (&Accounts{DB: db}).Profile(ctx, userID)
}

// ReadStandaloneUserPasswordHash 读取独立/C端用户的密码哈希用于改密校验。
func ReadStandaloneUserPasswordHash(ctx context.Context, db *sql.DB, userID string) (string, error) {
	var hash string
	err := db.QueryRowContext(ctx, `SELECT "passwordHash" FROM "User" WHERE "id"=?`, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("用户不存在")
	}
	return hash, err
}

// UpdateStandaloneUserPassword 更新独立/C端用户密码哈希。
func UpdateStandaloneUserPassword(ctx context.Context, db *sql.DB, userID, currentHash, nextHash, updatedAt string) (bool, error) {
	result, err := db.ExecContext(ctx, `UPDATE "User" SET "passwordHash"=?, "updatedAt"=? WHERE "id"=? AND "passwordHash"=?`, nextHash, updatedAt, userID, currentHash)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}
