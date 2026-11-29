package library

import (
	"context"

	dbcatalog "beike.local/cloud/src/backend/internal/platform/database/catalog"
	dblibrary "beike.local/cloud/src/backend/internal/platform/database/library"
)

type libraryOrganization = dblibrary.AssetOrganization
type libraryCategorySave = dbcatalog.CategorySave
type libraryFolderRuleItem = dbcatalog.FolderRuleItem

func classifiableAssetType(assetType string) bool {
	return dblibrary.ClassifiableAssetType(assetType)
}

func (s libraryStore) classifyAssets(ctx context.Context, workspace, assetType string, ids, categories []string, universal bool) (dblibrary.AssetOrganization, error) {
	return dblibrary.ClassifyAssets(ctx, s.db, workspace, assetType, ids, categories, universal)
}

func (s libraryStore) movePromptGroups(ctx context.Context, workspace string, ids []string, categoryID, subcategory *string) (dbcatalog.PromptGroupMove, error) {
	return dbcatalog.MovePromptGroups(ctx, s.db, workspace, ids, categoryID, subcategory)
}

func (s libraryStore) archivePromptFolders(ctx context.Context, workspace string, ids []string, parentID *string) (dbcatalog.FolderArchive, error) {
	return dbcatalog.ArchivePromptFolders(ctx, s.db, workspace, ids, parentID)
}

func (s libraryStore) purgeSeedAssets(ctx context.Context, workspace string) (dblibrary.SeedPurge, error) {
	return dblibrary.PurgeSeedAssets(ctx, s.db, workspace)
}

func (s libraryStore) deduplicate(ctx context.Context, workspace string) (int, int, error) {
	return dblibrary.DeduplicateLibrary(ctx, s.db, workspace)
}

func (s libraryStore) clearType(ctx context.Context, workspace, target string) (int, error) {
	return dblibrary.ClearLibraryType(ctx, s.db, workspace, target)
}

func (s libraryStore) clearWorkspace(ctx context.Context, workspace string) (int, error) {
	return dblibrary.ClearLocalWorkspace(ctx, s.db, workspace)
}

func (s libraryStore) saveSubcategory(ctx context.Context, workspace, parentID, value, name string) (dblibrary.AssetOrganization, error) {
	return dbcatalog.SavePromptSubcategory(ctx, s.db, workspace, parentID, value, name)
}

func (s libraryStore) reorderCategories(ctx context.Context, workspace string, parentID *string, ids []string) (dblibrary.AssetOrganization, error) {
	return dblibrary.ReorderProductCategories(ctx, s.db, workspace, parentID, ids)
}

func (s libraryStore) saveCategory(ctx context.Context, workspace string, input libraryCategorySave) (dblibrary.AssetOrganization, error) {
	return dbcatalog.SaveProductCategory(ctx, s.db, workspace, input)
}

func (s libraryStore) classifyAlbums(ctx context.Context, workspace string, ids []string, categoryID *string) (dblibrary.AssetOrganization, error) {
	return dblibrary.ClassifyAlbums(ctx, s.db, workspace, ids, categoryID)
}

func (s libraryStore) saveFolderRules(ctx context.Context, workspace, id string, keywords, anatomy []string) (dblibrary.AssetOrganization, error) {
	return dbcatalog.SavePromptFolderRules(ctx, s.db, workspace, id, keywords, anatomy)
}

func (s libraryStore) importFolderRules(ctx context.Context, workspace, parentID, mode string, items []libraryFolderRuleItem) (dbcatalog.FolderImportResult, error) {
	return dbcatalog.ImportPromptFolderRules(ctx, s.db, workspace, parentID, mode, items)
}
