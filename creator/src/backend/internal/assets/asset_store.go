package assets

import (
	"context"
	"database/sql"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbworkshop "beike.local/cloud/src/backend/internal/platform/database/workshop"
)

type assetStore struct {
	db *sql.DB
}

func openAssetStore(cfg config.Config) (assetStore, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	return assetStore{db: db}, err
}

func (s assetStore) close() {
	_ = s.db.Close()
}

type assetTaskQuery = dbworkshop.TaskQuery
type assetTaskRemovalSelection = dbworkshop.TaskRemovalSelection

func (s assetStore) findTask(ctx context.Context, workspace, id string) (map[string]any, bool, error) {
	return dbworkshop.FindImageTask(ctx, s.db, workspace, id)
}

func (s assetStore) listTasks(ctx context.Context, workspace string, query assetTaskQuery) (int, []map[string]any, error) {
	if query.Page == 1 {
		if err := s.expireSignedImageHistory(ctx, workspace, time.Now()); err != nil {
			return 0, nil, err
		}
	}
	return dbworkshop.ListImageTasks(ctx, s.db, workspace, query)
}

func (s assetStore) removeTasks(ctx context.Context, workspace string, selection assetTaskRemovalSelection, protect []string, queue func([]string, []string) error, production bool) (dbworkshop.TaskRemoval, error) {
	return dbworkshop.RemoveImageTasks(ctx, s.db, workspace, selection, protect, queue, production)
}

func (s assetStore) listMigrationTasks(ctx context.Context, workspace, cursor string, limit int) ([]dbworkshop.MigrationTask, error) {
	return dbworkshop.ListMigrationTasks(ctx, s.db, workspace, cursor, limit)
}

func (s assetStore) updateTaskResultURL(ctx context.Context, workspace, id, resultURL string) error {
	return dbworkshop.UpdateTaskResultURL(ctx, s.db, workspace, id, resultURL)
}

func (s assetStore) taskOwners(ctx context.Context, resultURL string) ([]string, error) {
	return database.ImageTaskOwners(ctx, s.db, resultURL)
}
