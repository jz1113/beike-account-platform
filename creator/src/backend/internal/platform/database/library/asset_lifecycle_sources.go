package library

import (
	"context"
	"database/sql"
	"time"
)

func GetDeconstructReview(ctx context.Context, db *sql.DB, workspace, id string) (string, string, string, bool, error) {
	var album, payload, status string
	err := db.QueryRowContext(ctx, `
		SELECT "albumName", "payload", "status" FROM "DeconstructReview"
		WHERE "workspaceId" = ? AND "id" = ?`, workspace, id).Scan(&album, &payload, &status)
	if err == sql.ErrNoRows {
		return "", "", "", false, nil
	}
	return album, payload, status, err == nil, err
}

func InsertDeconstructReview(ctx context.Context, db *sql.DB, workspace, id, album, payload string) error {
	_, err := db.ExecContext(ctx, `
		INSERT OR IGNORE INTO "DeconstructReview" ("id","workspaceId","albumName","payload","status","createdAt")
		VALUES (?,?,?,?, 'pending', ?)`, id, workspace, album, payload, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func UpdateDeconstructReviewStatus(ctx context.Context, db *sql.DB, workspace, id, from, to string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE "DeconstructReview" SET "status" = ?
		WHERE "workspaceId" = ? AND "id" = ? AND "status" = ?`, to, workspace, id, from)
	return err
}
