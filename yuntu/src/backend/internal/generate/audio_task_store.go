package generate

import (
	"context"
	"database/sql"
)

func (s generationStore) audioSubmission(ctx context.Context, workspace, taskKey string) (id, result, status, reason string, err error) {

	err = s.db.QueryRowContext(ctx, `
			SELECT COALESCE("taskId",''), COALESCE("resultUrl",''), "status", COALESCE("failReason",'') FROM "ImageTask"
			WHERE "workspaceId" = ? AND "idempotencyKey" = ? AND "mediaType" = 'audio'
			ORDER BY "createdAt" DESC LIMIT 1`, workspace, taskKey).Scan(&id, &result, &status, &reason)
	if err == sql.ErrNoRows {
		return "", "", "", "", nil
	}
	return id, result, status, reason, err
}
