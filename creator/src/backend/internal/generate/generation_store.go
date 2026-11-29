package generate

import (
	"context"
	"database/sql"

	"beike.local/cloud/src/backend/internal/config"
)

// generationStore scopes an open task database to persistence operations.
type generationStore struct {
	db *sql.DB
}

func openGenerationStore(cfg config.Config) (generationStore, error) {
	db, err := openTaskDB(cfg)
	return generationStore{db: db}, err
}

func (s generationStore) close() {
	_ = s.db.Close()
}

func (s generationStore) productExists(ctx context.Context, workspace, product string) bool {
	return productExists(ctx, s.db, workspace, product)
}

func (s generationStore) taskStatus(ctx context.Context, scope taskScope, taskID string) (string, string, string, string, bool, error) {
	return taskStatus(ctx, s.db, scope, taskID)
}

func (s generationStore) taskUsage(ctx context.Context, scope taskScope, taskID string) string {
	return readTaskUsage(ctx, s.db, scope, taskID)
}

func (s generationStore) taskOwnership(ctx context.Context, scope taskScope, taskID string) (owned int, recordID string, recorded bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MIN("id"), ''),
		EXISTS(SELECT 1 FROM "ImageTask" WHERE "taskId" = ?)
		FROM "ImageTask" WHERE `+taskScopeWhere, taskID, scope.workspace, scope.media, taskID, scope.recordID, scope.recordID).
		Scan(&owned, &recordID, &recorded)
	return
}

func (s generationStore) replaceCompletedResultURL(ctx context.Context, scope taskScope, taskID, oldURL, newURL string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE "ImageTask" SET "resultUrl"=? WHERE `+taskScopeWhere+` AND "status"='SUCCESS' AND "resultUrl"=?`,
		newURL, scope.workspace, scope.media, taskID, scope.recordID, scope.recordID, oldURL)
	return err
}
