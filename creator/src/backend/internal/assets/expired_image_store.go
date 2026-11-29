package assets

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"beike.local/cloud/src/backend/internal/gateway"
)

const settledImage = `"status" = 'SUCCESS' AND COALESCE(NULLIF("mediaType", ''), 'image') = 'image'`

// Run before the first page is counted so expired rows never occupy a page slot.
// The partial index excludes inline images and local archives, including large originals.
func (s assetStore) expireSignedImageHistory(ctx context.Context, workspace string, now time.Time) error {
	rows, err := s.db.QueryContext(ctx, `SELECT "id", "resultUrl" FROM "ImageTask"
		WHERE "workspaceId" = ? AND "expiredHistoryUrl" IS NOT "resultUrl" AND `+settledImage+` AND "resultUrl" GLOB 'https://*[?]*'`, workspace)
	if err != nil {
		return err
	}
	defer rows.Close()
	type candidate struct{ id, source string }
	var expired []candidate
	for rows.Next() {
		var row candidate
		if err := rows.Scan(&row.id, &row.source); err != nil {
			return err
		}
		if gateway.ExpiredSignedImageURL(row.source, now) {
			expired = append(expired, row)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, row := range expired {
		if _, err := s.removeExpiredImageHistory(ctx, workspace, row.id, row.source); err != nil {
			return err
		}
	}
	return nil
}

// A preview failure can arrive after an archive has replaced the remote URL.
// Match the precise record and its current result, never an upstream batch task ID.
func (s assetStore) removeExpiredImageHistory(ctx context.Context, workspace, id, source string) (int64, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE "ImageTask" SET "expiredHistoryUrl" = "resultUrl"
		WHERE "workspaceId" = ? AND "id" = ? AND "resultUrl" = ? AND `+settledImage, workspace, id, source)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s assetStore) imageExpiryState(ctx context.Context, workspace, id, source string, now time.Time) (found, removed, old bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT "expiredHistoryUrl" IS "resultUrl", COALESCE(julianday("createdAt") <= julianday(?), 0) FROM "ImageTask"
		WHERE "workspaceId" = ? AND "id" = ? AND "resultUrl" = ? AND `+settledImage,
		now.Add(-24*time.Hour).UTC().Format(time.RFC3339Nano), workspace, id, source).Scan(&removed, &old)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, false, nil
	}
	return err == nil, removed, old, err
}
