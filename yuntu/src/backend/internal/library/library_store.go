package library

import (
	"context"
	"database/sql"
	"encoding/json"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dblibrary "beike.local/cloud/src/backend/internal/platform/database/library"
)

type libraryStore struct {
	db *sql.DB
}

func openLibraryStore(cfg config.Config) (libraryStore, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	return libraryStore{db: db}, err
}

func (s libraryStore) close() {
	_ = s.db.Close()
}

type libraryUpdateError = dblibrary.LibraryUpdateError
type libraryFailure = dblibrary.LibraryFailure

var (
	errLibraryDetailMissing = dblibrary.ErrLibraryDetailMissing
	errLibraryEditConflict  = dblibrary.ErrLibraryEditConflict
	errLibraryRecordMissing = dblibrary.ErrLibraryRecordMissing
)

func (s libraryStore) organization(ctx context.Context, workspace string) (dblibrary.AssetOrganization, error) {
	return dblibrary.ListAssetOrganization(ctx, s.db, workspace)
}

func (s libraryStore) allAssets(ctx context.Context, workspace string, page int, slim bool) (dblibrary.LibraryAll, error) {
	return dblibrary.ListAllLibraryAssets(ctx, s.db, workspace, page, slim)
}

func (s libraryStore) bulkImport(ctx context.Context, workspace string, items []any, registries, replacements, categories, albums any) (dblibrary.LibraryImport, error) {
	return dblibrary.BulkImportLibrary(ctx, s.db, workspace, items, registries, replacements, categories, albums)
}

func (s libraryStore) createAsset(ctx context.Context, workspace, assetType string, data map[string]any) (json.RawMessage, error) {
	return dblibrary.CreateLibraryAsset(ctx, s.db, workspace, assetType, data)
}

func (s libraryStore) deleteAssets(ctx context.Context, workspace, assetType string, ids []string, queue func([]string, []string) error) (int, error) {
	return dblibrary.DeleteLibraryAssets(ctx, s.db, workspace, assetType, ids, queue)
}

func (s libraryStore) sceneDetail(ctx context.Context, workspace, id string) (json.RawMessage, error) {
	return dblibrary.LibrarySceneDetail(ctx, s.db, workspace, id)
}

func (s libraryStore) promptDetail(ctx context.Context, workspace, id string) (json.RawMessage, error) {
	return dblibrary.LibraryPromptDetail(ctx, s.db, workspace, id)
}

func (s libraryStore) assetDetail(ctx context.Context, workspace, assetType, id string) (json.RawMessage, error) {
	return dblibrary.LibraryDetail(ctx, s.db, workspace, assetType, id)
}

func (s libraryStore) exportAssets(ctx context.Context, workspace string) (dblibrary.LibraryExport, error) {
	return dblibrary.ExportLibrary(ctx, s.db, workspace)
}

func (s libraryStore) listAssets(ctx context.Context, workspace, assetType string, page, pageSize int, keyword string, favorite bool, albumID, categoryID string, includeUniversal bool, style string) (dblibrary.LibraryList, error) {
	return dblibrary.ListLibraryAssets(ctx, s.db, workspace, assetType, page, pageSize, keyword, favorite, albumID, categoryID, includeUniversal, style)
}

func (s libraryStore) updateAssetIfCurrent(ctx context.Context, workspace, assetType, id string, data map[string]any, expected map[string]string) (json.RawMessage, error) {
	return dblibrary.UpdateLibraryAssetIfCurrent(ctx, s.db, workspace, assetType, id, data, expected)
}
