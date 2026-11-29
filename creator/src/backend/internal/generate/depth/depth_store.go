package depth

import (
	"context"
	"database/sql"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
)

type depthVideoRow struct {
	id         string
	status     string
	resultURL  any
	failReason string
	quality    any
	createdAt  time.Time
}

func depthVideoRecord(ctx context.Context, cfg config.Config, workspace string, taskID string) (depthVideoRow, bool, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return depthVideoRow{}, false, err
	}
	defer db.Close()
	var row depthVideoRow
	var resultURL, failReason, quality, createdAt sql.NullString
	err = db.QueryRowContext(ctx, `
		SELECT "id", "status", "resultUrl", "failReason", "quality", "createdAt" FROM "ImageTask"
		WHERE "workspaceId" = ? AND "mediaType" = 'depth-video' AND ("id" = ? OR "taskId" = ?)
		ORDER BY ("id" = ?) DESC
		LIMIT 1`, workspace, taskID, taskID, taskID).Scan(&row.id, &row.status, &resultURL, &failReason, &quality, &createdAt)
	if err == sql.ErrNoRows {
		return depthVideoRow{}, false, nil
	}
	if err != nil {
		return depthVideoRow{}, false, err
	}
	if resultURL.Valid {
		row.resultURL = resultURL.String
	}
	row.failReason = failReason.String
	if quality.Valid {
		row.quality = quality.String
	}
	row.createdAt = parseDepthTime(createdAt.String)
	return row, true, nil
}

func parseDepthTime(raw string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed
		}
	}
	return time.Now()
}

func createDepthVideoRecord(ctx context.Context, cfg config.Config, workspace, quality, projectID string) (string, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return "", err
	}
	defer db.Close()
	id := depthTaskID()
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, err = db.ExecContext(ctx, `
		INSERT INTO "ImageTask" ("id","workspaceId","taskId","prompt","model","mediaType","quality","status","createdAt","updatedAt","canvasProjectId")
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		id, workspace, id, "深度动作捕捉", "video-depth-anything", "depth-video", quality, "IN_PROGRESS", now, now, database.NullIfEmpty(projectID))
	return id, err
}

type depthVideoStore struct {
	db *sql.DB
}

func openDepthVideoStore(cfg config.Config) (depthVideoStore, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	return depthVideoStore{db: db}, err
}

func (s depthVideoStore) close() {
	_ = s.db.Close()
}

func (s depthVideoStore) update(ctx context.Context, recordID, status, resultURL, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE "ImageTask" SET "status" = ?, "resultUrl" = ?, "failReason" = ? WHERE "id" = ? AND "status" = 'IN_PROGRESS'`,
		status, database.NullIfEmpty(resultURL), database.NullIfEmpty(reason), recordID)
	return err
}
