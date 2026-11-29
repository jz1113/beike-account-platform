package export

import (
	"context"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func exportTaskOwners(ctx context.Context, cfg config.Config, resultURL string) ([]string, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return database.ImageTaskOwners(ctx, db, resultURL)
}
