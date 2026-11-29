package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
	inserted, err := seedPromptAssets(ctx, db, filepath.Join(root, "src/shared/data/promptAssets.json"))
	if err != nil {
		return err
	}
	logging.From(ctx).InfoContext(ctx, "database.official_seed_synced", "recipe_count", upserted, "prompt_asset_count", inserted)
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

func seedPromptAssets(ctx context.Context, db execer, path string) (int, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var file struct {
		Data struct {
			ProductCategories []map[string]any `json:"productCategories"`
			Albums            []map[string]any `json:"albums"`
			Scenes            []map[string]any `json:"scenes"`
			Outfits           []map[string]any `json:"outfits"`
			Personas          []map[string]any `json:"personas"`
			FullPrompts       []map[string]any `json:"fullPrompts"`
			Actions           []map[string]any `json:"actions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return 0, err
	}
	inserted := 0
	inserted += insertMissing(ctx, db, "AssetProductCategory", file.Data.ProductCategories, []string{"id", "name", "parentId", "position"}, nil)
	inserted += insertMissing(ctx, db, "PromptAlbum", file.Data.Albums, []string{"id", "name", "sourceKey", "productCategoryId"}, nil)
	inserted += insertMissing(ctx, db, "SceneAsset", file.Data.Scenes, []string{"id", "title", "description", "lighting", "category", "spatialType", "suitableCategories", "tags", "coverUrl", "sourceImages", "reversePrompt", "dimensions", "sourceImageIndex", "imageType", "provenance", "usageCount", "isFavorite", "albumId", "productCategoryIds", "isUniversal"}, nil)
	inserted += insertMissing(ctx, db, "OutfitAsset", file.Data.Outfits, []string{"id", "title", "top", "bottom", "shoes", "colorPalette", "category", "suitableCategories", "tags", "coverUrl", "sourceImages", "reversePrompt", "dimensions", "sourceImageIndex", "imageType", "provenance", "usageCount", "isFavorite", "albumId", "productCategoryIds", "isUniversal"}, nil)
	inserted += insertMissing(ctx, db, "PersonaAsset", file.Data.Personas, []string{"id", "name", "description", "tags", "avatarUrl", "sourceImages", "reversePrompt", "dimensions", "sourceImageIndex", "imageType", "provenance", "usageCount", "isFavorite", "albumId", "productCategoryIds", "isUniversal"}, nil)
	inserted += insertMissing(ctx, db, "FullPromptAsset", file.Data.FullPrompts, []string{"id", "title", "albumName", "reversePromptZh", "reversePromptEn", "dimensions", "imageType", "sourceImageIndex", "sourceImageIndices", "groupIndex", "contentSummary", "architectureSummary", "replaceableSlots", "shotPromptsJson", "coverUrl", "sourceImages", "hasHuman", "shotFraming", "productFrameRatio", "sceneSummary", "outfitSummary", "actionSummary", "personaSummary", "tags", "category", "productSubcategory", "provenance", "usageCount", "isFavorite", "albumId", "productCategoryIds", "isUniversal"}, prepareFullPrompt)
	inserted += insertMissing(ctx, db, "ActionAsset", file.Data.Actions, []string{"id", "title", "action", "shotType", "spatialType", "camera", "suitableAnatomy", "tags", "coverUrl", "sourceImages", "reversePrompt", "dimensions", "sourceImageIndex", "imageType", "provenance", "sceneId", "shotOrder", "usageCount", "isFavorite", "albumId", "productCategoryIds", "isUniversal"}, nil)
	return inserted, nil
}

func prepareFullPrompt(ctx context.Context, db execer, fields map[string]any) error {
	if value, ok := fields["productSubcategory"]; ok && value != nil {
		text, _ := value.(string)
		if text != "" && !isPromptGroupSubcategory(text) {
			return errSkipRow
		}
	}
	shots, _ := fields["shotPromptsJson"].(string)
	if _, set := fields["productSubcategory"]; !set && len(parseGroupShots(shots)) == 4 {
		title, _ := fields["title"].(string)
		if subcategory := inferPromptGroupSubcategory(title, shots); subcategory != "" {
			fields["productSubcategory"] = subcategory
		}
	}
	if isLegacyFullPromptSingle(fields) {
		fields["provenance"] = "legacy_single"
	}
	if isFullPromptGroupVisible(fields) {
		number, err := nextFullPromptDisplayNumber(ctx, db)
		if err != nil {
			return err
		}
		fields["displayNumber"] = number
	}
	return nil
}

var errSkipRow = errSkip{}

type errSkip struct{}

func (errSkip) Error() string { return "skip" }

func isLegacyFullPromptSingle(fields map[string]any) bool {
	provenance, _ := fields["provenance"].(string)
	if provenance == "" {
		provenance = "deconstructed"
	}
	_, hasGroup := fields["groupIndex"]
	return provenance == "deconstructed" && !hasGroup && !hasSavedGroupStructure(fields["sourceImageIndices"]) && !hasSavedGroupStructure(fields["shotPromptsJson"])
}

func isFullPromptGroupVisible(fields map[string]any) bool {
	provenance, _ := fields["provenance"].(string)
	return provenance != "legacy_single" && !isLegacyFullPromptSingle(fields)
}

func hasSavedGroupStructure(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return typed != "" && typed != "[]" && typed != "null"
	case []any:
		return len(typed) > 0
	default:
		return true
	}
}

var boolKeys = map[string]bool{"isFavorite": true, "hasHuman": true, "isUniversal": true}
var intKeys = map[string]bool{"sourceImageIndex": true, "groupIndex": true, "usageCount": true, "shotOrder": true, "productFrameRatio": true, "position": true, "displayNumber": true}

func insertMissing(ctx context.Context, db execer, table string, rows []map[string]any, keys []string, prepare func(context.Context, execer, map[string]any) error) int {
	if len(rows) == 0 {
		return 0
	}
	existing := map[string]bool{}
	ids, err := queryStrings(ctx, db, `SELECT "id" FROM `+ident(table))
	if err != nil {
		logging.From(ctx).ErrorContext(ctx, "database.official_seed_read_failed", "table", table, "error", err)
		return 0
	}
	for _, id := range ids {
		existing[id] = true
	}
	inserted := 0
	for _, row := range rows {
		id, _ := row["id"].(string)
		if id != "" && existing[id] {
			continue
		}
		fields := pickRow(row, keys)
		if prepare != nil {
			if err := prepare(ctx, db, fields); err != nil {
				continue
			}
		}
		ensureTimestamps(ctx, db, table, fields)
		if err := insertRow(ctx, db, table, fields); err != nil {
			if !strings.Contains(err.Error(), "UNIQUE") {
				logging.From(ctx).WarnContext(ctx, "database.official_seed_insert_failed", "table", table, "record_id", id, "error", err)
			}
			continue
		}
		inserted++
	}
	return inserted
}

func ensureTimestamps(ctx context.Context, db execer, table string, fields map[string]any) {
	now := isoNow()
	for _, key := range []string{"createdAt", "updatedAt"} {
		if _, ok := fields[key]; ok {
			continue
		}
		present, err := hasColumn(ctx, db, table, key)
		if err == nil && present {
			fields[key] = now
		}
	}
}

func pickRow(row map[string]any, keys []string) map[string]any {
	out := map[string]any{"workspaceId": officialWorkspace}
	for _, key := range keys {
		value, ok := row[key]
		if !ok || value == nil {
			continue
		}
		switch {
		case boolKeys[key]:
			out[key] = asBool(value)
		case intKeys[key]:
			if number, ok := asInt(value); ok {
				out[key] = number
			}
		case key == "createdAt" || key == "updatedAt":
			continue
		default:
			out[key] = value
		}
	}
	return out
}

func asBool(value any) int {
	switch typed := value.(type) {
	case bool:
		if typed {
			return 1
		}
	case float64:
		if typed != 0 {
			return 1
		}
	case string:
		if typed == "1" || typed == "true" {
			return 1
		}
	}
	return 0
}

func asInt(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case string:
		var number int
		if _, err := fmt.Sscan(typed, &number); err == nil {
			return number, true
		}
	}
	return 0, false
}

func insertRow(ctx context.Context, db execer, table string, fields map[string]any) error {
	columns := make([]string, 0, len(fields))
	holders := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields))
	for key, value := range fields {
		if key != "workspaceId" && key != "displayNumber" && !safeKey(key) {
			continue
		}
		columns = append(columns, ident(key))
		holders = append(holders, "?")
		args = append(args, normalizeValue(value))
	}
	return exec(ctx, db, `INSERT INTO `+ident(table)+` (`+strings.Join(columns, ",")+`) VALUES (`+strings.Join(holders, ",")+`)`, args...)
}

func safeKey(key string) bool {
	for _, char := range key {
		if char != '_' && (char < 'A' || char > 'Z') && (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			return false
		}
	}
	return key != ""
}

func normalizeValue(value any) any {
	switch typed := value.(type) {
	case map[string]any, []any:
		body, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		return string(body)
	default:
		return typed
	}
}
