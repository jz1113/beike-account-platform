package generate

import (
	"context"
	"database/sql"
	"time"
)

func UnconfirmedVideoRoute(ctx context.Context, db *sql.DB, workspace, key string) (model, route string, err error) {
	err = db.QueryRowContext(ctx, `
		SELECT COALESCE("model", ''), COALESCE("routeFingerprint", '') FROM "ImageTask"
		WHERE "workspaceId" = ? AND "idempotencyKey" = ? AND "mediaType" = 'video'
			AND "status" = 'SUBMISSION_UNKNOWN' LIMIT 1`, workspace, key).Scan(&model, &route)
	return
}

type VideoReceiptBinding struct {
	Workspace, Key, TaskID, Model, Route string
	At                                   time.Time
}

// BindUnconfirmedVideo only binds receipts that have no confirmed upstream ID.
func BindUnconfirmedVideo(ctx context.Context, db *sql.DB, binding VideoReceiptBinding) (bool, error) {
	result, err := db.ExecContext(ctx, `
		UPDATE "ImageTask" SET "taskId" = ?, "status" = 'IN_PROGRESS', "failReason" = NULL, "updatedAt" = ?,
			"model" = CASE WHEN COALESCE("model", '') = '' THEN ? ELSE "model" END,
			"routeFingerprint" = CASE WHEN COALESCE("routeFingerprint", '') = '' THEN ? ELSE "routeFingerprint" END
		WHERE "workspaceId" = ? AND "idempotencyKey" = ? AND "mediaType" = 'video'
			AND "status" = 'SUBMISSION_UNKNOWN' AND ("taskId" IS NULL OR "taskId" = '' OR "taskId" LIKE 'pending\_%' ESCAPE '\')`,
		binding.TaskID, binding.At.UTC().Format("2006-01-02T15:04:05.000Z"), binding.Model, binding.Route, binding.Workspace, binding.Key)
	if err != nil {
		return false, err
	}
	count, _ := result.RowsAffected()
	return count == 1, nil
}

func CompletedH3Video(ctx context.Context, db *sql.DB, workspace, recordID, taskID string) (source string, err error) {
	err = db.QueryRowContext(ctx, `SELECT "resultUrl" FROM "ImageTask" WHERE "workspaceId" = ? AND "id" = ? AND "taskId" = ? AND "mediaType" = 'video' AND "model" = 'MiniMax-H3' AND "status" = 'SUCCESS'`, workspace, recordID, taskID).Scan(&source)
	return
}
