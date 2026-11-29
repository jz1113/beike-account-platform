package workshop

import (
	"context"
	"database/sql"
	"time"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func deleteImageTasks(ctx context.Context, db *sql.DB, workspace string, ids []string) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	filter := `"workspaceId" = ? AND "historyRemoved" = 0 AND "id" IN (` + database.QuestionMarks(len(ids)) + `)`
	affected, err := removeImageTaskHistory(ctx, tx, filter, append([]any{workspace}, database.StringsToAny(ids)...)...)
	if err != nil {
		return 0, err
	}
	return affected, tx.Commit()
}

const scrubTerminalTask = `UPDATE "ImageTask" SET "historyRemoved"=1, "status"='HISTORY_REMOVED', "prompt"='',
	"resultUrl"=NULL, "expiredHistoryUrl"=NULL, "failReason"=NULL WHERE "status" IN ('SUCCESS','FAILURE') AND `

func ExpireImageTaskHistory(ctx context.Context, tx *sql.Tx, cutoff time.Time) (int64, error) {
	expiry := cutoff.UTC().Format(time.RFC3339Nano)
	// Hidden video claims may have finished after the user removed their history.
	// Compact those receipts without including them in the expired-image count.
	if _, err := tx.ExecContext(ctx, scrubTerminalTask+`"mediaType" = 'video' AND "historyRemoved" = 1
		AND julianday("updatedAt") <= julianday(?)`, expiry); err != nil {
		return 0, err
	}
	const filter = `COALESCE(NULLIF("mediaType", ''), 'image') = 'image' AND "status" IN ('SUCCESS','FAILURE')
		AND julianday("updatedAt") <= julianday(?)`
	return removeImageTaskHistory(ctx, tx, filter, expiry)
}

// Hiding an active claim preserves its provider receipt for polling and settlement.
// A terminal claim needs only its identity and usage to block another submission.
func removeImageTaskHistory(ctx context.Context, tx *sql.Tx, filter string, args ...any) (int64, error) {
	const keyedMedia = `(COALESCE(NULLIF("mediaType", ''), 'image') IN ('image','video') AND COALESCE("idempotencyKey", '') != '')`
	statements := []string{
		scrubTerminalTask + filter + ` AND ` + keyedMedia,
		`UPDATE "ImageTask" SET "historyRemoved"=1 WHERE ` + filter + ` AND ` + keyedMedia + ` AND "historyRemoved"=0`,
		`DELETE FROM "ImageTask" WHERE ` + filter + ` AND NOT ` + keyedMedia,
	}
	var count int64
	for _, statement := range statements {
		result, err := tx.ExecContext(ctx, statement, args...)
		if err != nil {
			return 0, err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		count += affected
	}
	return count, nil
}
