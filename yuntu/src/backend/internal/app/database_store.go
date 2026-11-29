package app

import (
	"context"
	"errors"
	"fmt"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	migrations "beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func Migrate(ctx context.Context, cfg config.Config, path string) error {
	if path == "" {
		return errors.New("缺少数据库路径")
	}
	if err := migrations.Run(path, cfg.Root, false); err != nil {
		return err
	}
	return migrateCredentials(ctx, cfg, path)
}

func migrateCredentials(ctx context.Context, cfg config.Config, path string) error {
	cfg.DatabasePath = path
	db, err := database.OpenRequired(path)
	if err != nil {
		return err
	}
	defer db.Close()
	return auth.MigrateCredentials(ctx, db, cfg)
}

func initializeDatabase(ctx context.Context, cfg config.Config) error {
	path := cfg.DatabasePath
	if err := migrations.Run(path, cfg.Root, !cfg.Production()); err != nil {
		return fmt.Errorf("[API] 数据库升级未完成，已停止启动以保护现有数据: %w", err)
	}
	if err := migrateCredentials(ctx, cfg, cfg.SQLiteFile()); err != nil {
		return fmt.Errorf("[API] 凭据升级未完成，已停止启动以保护现有数据: %w", err)
	}
	return nil
}

const publicCatalogWorkspace = database.OfficialWorkspace

func checkpointDatabase(path string) error {
	return database.CheckpointTruncate(path)
}

func closeDatabases() {
	database.CloseAll()
}
