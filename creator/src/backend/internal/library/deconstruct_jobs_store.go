package library

import (
	"context"

	"beike.local/cloud/src/backend/internal/config"
	dbworkshop "beike.local/cloud/src/backend/internal/platform/database/workshop"
)

var errJobMissing = dbworkshop.ErrJobMissing

func (s libraryStore) stopDeconstructJob(ctx context.Context, workspace, jobID string) error {
	return dbworkshop.StopDeconstructJob(ctx, s.db, workspace, jobID)
}

func (s libraryStore) deconstructJob(ctx context.Context, workspace, root, jobID string) (map[string]any, bool, error) {
	return dbworkshop.GetDeconstructJob(ctx, s.db, workspace, root, jobID)
}

func (s libraryStore) listDeconstructJobs(ctx context.Context, workspace, root string) ([]map[string]any, error) {
	return dbworkshop.ListDeconstructJobs(ctx, s.db, workspace, root)
}

func (s libraryStore) recoverDeconstructJobs(ctx context.Context) (int, error) {
	return dbworkshop.RecoverDeconstructJobs(ctx, s.db)
}

func RecoverDeconstructJobs(cfg config.Config) (int, error) {
	store, err := openLibraryStore(cfg)
	if err != nil {
		return 0, err
	}
	defer store.close()
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Budget("BEIKE_DECONSTRUCT_STORE_TIMEOUT"))
	defer cancel()
	return store.recoverDeconstructJobs(ctx)
}
