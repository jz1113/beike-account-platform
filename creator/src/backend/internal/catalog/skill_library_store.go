package catalog

import (
	"context"

	dbcatalog "beike.local/cloud/src/backend/internal/platform/database/catalog"
)

type styleRecipeInput = dbcatalog.StyleRecipeInput

var errCatalogSkillConflict = dbcatalog.ErrSkillConflict

func (s catalogStore) listStyleRecipes(ctx context.Context, workspace, category string, page, pageSize int) (dbcatalog.StylePage, error) {
	return dbcatalog.ListStyleRecipes(ctx, s.db, workspace, category, page, pageSize)
}

func (s catalogStore) rememberSkillRevision(ctx context.Context, workspace, kind, id string, content map[string]any) (string, error) {
	return dbcatalog.RememberSkillRevision(ctx, s.db, workspace, kind, id, content)
}

func (s catalogStore) deleteStyleRecipe(ctx context.Context, workspace, id, expected string) error {
	return dbcatalog.DeleteStyleRecipe(ctx, s.db, workspace, id, expected)
}

func (s catalogStore) restoreOfficialStyleRecipe(ctx context.Context, workspace, id string) (string, error) {
	return dbcatalog.RestoreOfficialStyleRecipe(ctx, s.db, workspace, id)
}

func (s catalogStore) createStyleRecipe(ctx context.Context, workspace string, recipe styleRecipeInput) (map[string]any, error) {
	return dbcatalog.CreateStyleRecipe(ctx, s.db, workspace, recipe)
}

func (s catalogStore) listSkillDocuments(ctx context.Context, workspace string) ([]map[string]any, error) {
	return dbcatalog.ListSkillDocuments(ctx, s.db, workspace)
}

func (s catalogStore) skillFavorites(ctx context.Context, workspace string) (map[string]bool, error) {
	return dbcatalog.SkillFavorites(ctx, s.db, workspace)
}

func (s catalogStore) deleteSkillDocument(ctx context.Context, workspace, id, expected string) error {
	return dbcatalog.DeleteSkillDocument(ctx, s.db, workspace, id, expected)
}

func (s catalogStore) setSkillFavorite(ctx context.Context, workspace, kind, id string, favorite bool) error {
	return dbcatalog.SetSkillFavorite(ctx, s.db, workspace, kind, id, favorite)
}

func (s catalogStore) setExternalSkillFavorite(ctx context.Context, workspace, kind, id string, favorite bool) error {
	return dbcatalog.SetExternalSkillFavorite(ctx, s.db, workspace, kind, id, favorite)
}

func (s catalogStore) importSkillDocuments(ctx context.Context, workspace string, items []map[string]any) error {
	return dbcatalog.ImportSkillDocuments(ctx, s.db, workspace, items)
}

func (s catalogStore) saveSkillDocument(ctx context.Context, workspace string, content map[string]any, expected string, create bool) (map[string]any, error) {
	return dbcatalog.SaveSkillDocument(ctx, s.db, workspace, content, expected, create)
}
