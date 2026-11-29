package generate

import (
	"beike.local/cloud/src/backend/internal/common/str"

	"context"
	"database/sql"
	"errors"
	"time"

	"beike.local/cloud/src/backend/internal/config"
)

var errVideoSubmissionConflict = errors.New("该任务标识已用于其他视频参数，请查询原任务或使用新的标识")

type videoSubmission struct {
	usage                                                                           string
	recordID, key, taskID, status, result, reason, model, prompt, ratio, resolution string
	found, claimed                                                                  bool
	diagnostics                                                                     *videoSubmissionDiagnostics
}

func readVideoSubmission(ctx context.Context, db *sql.DB, workspace, key string) (videoSubmission, error) {
	row := videoSubmission{key: key}
	err := db.QueryRowContext(ctx, `
		SELECT "id", COALESCE("taskId", ''), "status", COALESCE("resultUrl", ''), COALESCE("failReason", ''),
			COALESCE("model", ''), "prompt", COALESCE("size", ''), COALESCE("quality", '')
		FROM "ImageTask" WHERE "workspaceId" = ? AND "idempotencyKey" = ? AND "mediaType" = 'video'
		ORDER BY "createdAt" DESC LIMIT 1`, workspace, key).Scan(
		&row.recordID, &row.taskID, &row.status, &row.result, &row.reason, &row.model, &row.prompt, &row.ratio, &row.resolution)
	if err == sql.ErrNoRows {
		return row, nil
	}
	row.found = err == nil
	if row.found {
		row.usage = readTaskUsage(ctx, db, taskScope{workspace: workspace, media: "video", recordID: row.recordID}, row.taskID)
	}
	return row, err
}

func settleVideoSubmission(ctx context.Context, cfg config.Config, recordID string, patch imageTaskDraft) error {
	// Persist the upstream receipt even if the caller disconnects after being charged.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	db, err := openTaskDB(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	return settleImageSubmission(ctx, db, recordID, patch)
}

func closeRejectedLegacyVideo(ctx context.Context, cfg config.Config, workspace string, row videoSubmission, reason string) (videoSubmission, error) {
	db, err := openTaskDB(cfg)
	if err != nil {
		return row, err
	}
	defer db.Close()
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, err = db.ExecContext(ctx, `UPDATE "ImageTask" SET "status"='FAILURE', "failReason"=?, "updatedAt"=?
		WHERE "id"=? AND "workspaceId"=? AND "mediaType"='video' AND "status"='SUBMISSION_UNKNOWN'
		  AND "taskId"=? AND "failReason"=? AND COALESCE("resultUrl",'')='' AND COALESCE("usage",'')=''`,
		reason, now, row.recordID, workspace, row.taskID, row.reason)
	if err != nil {
		return row, err
	}
	current, err := readVideoSubmission(ctx, db, workspace, row.key)
	if current.recordID == row.recordID {
		current.diagnostics = row.diagnostics
	}
	return current, err
}

func closeMissingVideoSubmission(ctx context.Context, cfg config.Config, workspace, key string) (videoSubmission, error) {
	db, err := openTaskDB(cfg)
	if err != nil {
		return videoSubmission{}, err
	}
	defer db.Close()
	nonce, err := str.RandomHexID()
	if err != nil {
		return videoSubmission{}, err
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, err = db.ExecContext(ctx, `INSERT INTO "ImageTask"
 ("id", "workspaceId", "prompt", "taskId", "status", "mediaType", "idempotencyKey", "failReason", "createdAt", "updatedAt")
 SELECT ?, ?, '', ?, 'FAILURE', 'video', ?, ?, ?, ?
 WHERE NOT EXISTS (SELECT 1 FROM "ImageTask" WHERE "workspaceId" = ? AND "idempotencyKey" = ? AND "mediaType" = 'video')`,
		"closed_"+nonce, workspace, "pending_"+nonce, key, "上次视频未提交，原任务标识已关闭；可重新生成", now, now, workspace, key)
	if err != nil {
		return videoSubmission{}, err
	}
	return readVideoSubmission(ctx, db, workspace, key)
}

func (s generationStore) videoSubmission(ctx context.Context, workspace, key string) (videoSubmission, error) {
	return readVideoSubmission(ctx, s.db, workspace, key)
}

func (s generationStore) claimVideo(ctx context.Context, workspace, id, now string, draft imageTaskDraft) (int64, error) {
	// SQLite serializes this single write statement across connections/processes.
	// The existence check and insertion are atomic, without a schema migration or
	// changing image submissions' existing idempotency behavior.
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO "ImageTask" (
			"id", "workspaceId", "productId", "prompt", "taskId", "status", "model", "mediaType",
			"size", "quality", "idempotencyKey", "createdAt", "updatedAt", "routeFingerprint", "canvasProjectId"
		) SELECT ?, ?, ?, ?, ?, 'IN_PROGRESS', ?, 'video', ?, ?, ?, ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM "ImageTask"
			WHERE "workspaceId" = ? AND "idempotencyKey" = ? AND "mediaType" = 'video')`,
		id, workspace, emptyNull(draft.ProductID), draft.Prompt, draft.TaskID, draft.Model,
		draft.Size, draft.Quality, draft.IdempotencyKey, now, now, draft.RouteFingerprint, emptyNull(draft.CanvasProjectID), workspace, draft.IdempotencyKey)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

// Scope the operation to the original local receipt even when accounts have
// independently issued the same upstream task ID.
func ownedPollOperation(ctx context.Context, cfg config.Config, scope taskScope, taskID string) (operation, model string, err error) {
	if scope.recordID == "" {
		return "", "", nil
	}
	store, err := openGenerationStore(cfg)
	if err != nil {
		return "", "", err
	}
	defer store.close()
	err = store.db.QueryRowContext(ctx, `SELECT COALESCE("idempotencyKey",''), COALESCE("model",'') FROM "ImageTask" WHERE `+taskScopeWhere,
		scope.workspace, scope.media, taskID, scope.recordID, scope.recordID).Scan(&operation, &model)
	return operation, model, err
}
