package generate

import (
	"context"

	"beike.local/cloud/src/backend/internal/config"
)

func promoteArchivedImage(ctx context.Context, cfg config.Config, scope taskScope, taskID, original, archived string) (bool, error) {
	store, err := openGenerationStore(cfg)
	if err != nil {
		return false, err
	}
	defer store.close()
	result, err := store.db.ExecContext(ctx, `
		UPDATE "ImageTask" SET "resultUrl"=?
		WHERE "workspaceId"=? AND "id"=? AND "taskId"=? AND COALESCE(NULLIF("mediaType",''),'image')='image'
		AND "status"='SUCCESS' AND "resultUrl" IN (?, ?)`,
		archived, scope.workspace, scope.recordID, taskID, original, archived)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
