package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"beike.local/cloud/src/backend/internal/common/logging"
)

func seedOfficialCatalog(ctx context.Context, db execer, root, databasePath string) error {
	if _, err := os.Stat(databasePath + ".catalog-reset"); err == nil {
		logging.From(ctx).InfoContext(ctx, "database.official_seed_skipped", "reason", "catalog_reset")
		return nil
	}
	recipes, err := loadRecipes(filepath.Join(root, "src/shared/data/officialMasterRecipes.json"))
	upserted := 0
	if os.IsNotExist(err) {
		logging.From(ctx).WarnContext(ctx, "database.official_recipes_missing")
	} else {
		if err != nil {
			return err
		}
		upserted, err = upsertRecipes(ctx, db, recipes)
		if err != nil {
			return err
		}
	}
	logging.From(ctx).InfoContext(ctx, "database.official_seed_synced", "recipe_count", upserted)
	return nil
}

type recipeRow struct {
	ID, Name, Category, Tag, Desc, PromptSnippet string
	CoverURL, SampleImages                       *string
}

func loadRecipes(path string) ([]recipeRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var recipes []recipeRow
	if err := json.Unmarshal(raw, &recipes); err != nil {
		return nil, err
	}
	if recipes == nil {
		return nil, fmt.Errorf("官方架构种子必须是 JSON 数组：%s", path)
	}
	return recipes, nil
}

func upsertRecipes(ctx context.Context, db execer, recipes []recipeRow) (int, error) {
	if len(recipes) == 0 {
		if err := exec(ctx, db, `DELETE FROM "StyleRecipe" WHERE "workspaceId" = ?`, officialWorkspace); err != nil {
			return 0, err
		}
		return 0, nil
	}
	now := isoNow()
	for _, recipe := range recipes {
		var existing string
		err := db.QueryRowContext(ctx, `SELECT "workspaceId" FROM "StyleRecipe" WHERE "id" = ?`, recipe.ID).Scan(&existing)
		if err != nil && err != sql.ErrNoRows {
			return 0, err
		}
		if err == sql.ErrNoRows {
			if err := exec(ctx, db, `INSERT INTO "StyleRecipe"
				("id","workspaceId","name","category","tag","desc","promptSnippet","coverUrl","sampleImages","sourceUrl","isFavorite","createdAt","updatedAt")
				VALUES (?,?,?,?,?,?,?,?,?,NULL,1,?,?)`,
				recipe.ID, officialWorkspace, recipe.Name, recipe.Category, recipe.Tag, recipe.Desc, recipe.PromptSnippet,
				recipe.CoverURL, recipe.SampleImages, now, now); err != nil {
				return 0, err
			}
			continue
		}
		if existing != officialWorkspace {
			return 0, fmt.Errorf("官方架构 ID 与其他工作区记录冲突：%s", recipe.ID)
		}
		if err := exec(ctx, db, `UPDATE "StyleRecipe" SET "workspaceId" = ?, "name" = ?, "category" = ?, "tag" = ?, "desc" = ?, "promptSnippet" = ?, "coverUrl" = ?, "sampleImages" = ?, "isFavorite" = 1, "updatedAt" = ? WHERE "id" = ?`,
			officialWorkspace, recipe.Name, recipe.Category, recipe.Tag, recipe.Desc, recipe.PromptSnippet, recipe.CoverURL, recipe.SampleImages, now, recipe.ID); err != nil {
			return 0, err
		}
	}
	return len(recipes), nil
}
