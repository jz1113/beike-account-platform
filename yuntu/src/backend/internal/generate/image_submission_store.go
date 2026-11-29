package generate

import (
	"context"
	"database/sql"

	"beike.local/cloud/src/backend/internal/gateway"
)

type keyedImageTask struct {
	recordID, taskID, status, result, reason, usage string
	found                                           bool
}

func readImageSubmission(ctx context.Context, db *sql.DB, workspace, key string) (keyedImageTask, error) {
	var recordID, taskID, status, result, reason sql.NullString
	err := db.QueryRowContext(ctx, `
		SELECT "id", "taskId", "status", "resultUrl", "failReason" FROM "ImageTask"
		WHERE "workspaceId" = ? AND "idempotencyKey" = ?
			AND COALESCE(NULLIF("mediaType", ''), 'image') = 'image'
		ORDER BY "createdAt" DESC LIMIT 1`, workspace, key).Scan(&recordID, &taskID, &status, &result, &reason)
	if err == sql.ErrNoRows {
		return keyedImageTask{}, nil
	}
	if err != nil {
		return keyedImageTask{}, err
	}
	usage := readTaskUsage(ctx, db, taskScope{workspace: workspace, media: "image", recordID: recordID.String}, taskID.String)
	if status.String == "SUBMISSION_UNKNOWN" && result.String == "" && imageTaskStillSubmitting(taskID.String) {
		if gateway.ImageGatewayRouteRejected(reason.String) {
			status.String = "FAILURE"
		}
		if message := gateway.StoredFalImagePoolRejection(reason.String); message != "" && usage == "" {
			status.String, reason.String = "FAILURE", message
		}
	}
	return keyedImageTask{recordID: recordID.String, taskID: taskID.String, status: status.String, result: result.String, reason: reason.String, found: true, usage: usage}, nil
}

func (s generationStore) imageSubmission(ctx context.Context, workspace, key string) (keyedImageTask, error) {
	return readImageSubmission(ctx, s.db, workspace, key)
}

func (s generationStore) claimImage(ctx context.Context, workspace, id, now string, draft imageTaskDraft) (int64, error) {
	// A single SQLite write serializes the existence check and claim across
	// connections/processes. Existing receipts, including unknown ones, block
	// resubmission. No unique-index migration or deletion of old duplicates.
	result, err := s.db.ExecContext(ctx, `INSERT INTO "ImageTask" (
		"id","workspaceId","productId","prompt","taskId","status","model","mediaType",
		"size","quality","idempotencyKey","createdAt","updatedAt","routeFingerprint","canvasProjectId")
		SELECT ?,?,?,?,?,'IN_PROGRESS',?,'image',?,?,?,?,?,?,?
		WHERE NOT EXISTS (SELECT 1 FROM "ImageTask" WHERE "workspaceId" = ? AND "idempotencyKey" = ?
			AND COALESCE(NULLIF("mediaType", ''), 'image') = 'image')`,
		id, workspace, emptyNull(draft.ProductID), draft.Prompt, draft.TaskID, draft.Model,
		draft.Size, draft.Quality, draft.IdempotencyKey, now, now, draft.RouteFingerprint, emptyNull(draft.CanvasProjectID), workspace, draft.IdempotencyKey)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s generationStore) imageRoute(ctx context.Context, workspace, taskID, recordID string) (fingerprint, model string, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT "routeFingerprint", COALESCE("model", '') FROM "ImageTask"
  WHERE "workspaceId" = ? AND COALESCE(NULLIF("mediaType", ''), 'image') = 'image' AND "taskId" = ? AND (?='' OR "id"=?) LIMIT 1`, workspace, taskID, recordID, recordID).Scan(&fingerprint, &model)
	if err == sql.ErrNoRows {
		return fingerprint, model, false, nil
	}
	return fingerprint, model, err == nil, err
}
