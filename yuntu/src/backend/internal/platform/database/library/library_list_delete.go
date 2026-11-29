package library

import (
	"beike.local/cloud/src/backend/internal/platform/database"
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

func DeleteLibraryAssets(ctx context.Context, db *sql.DB, workspace, assetType string, ids []string, queue func([]string, []string) error) (int, error) {
	table, column, ok := libraryDeleteTarget(assetType)
	if !ok {
		return 0, errUnsupportedAsset
	}
	if assetType == "full_prompt" {
		return deleteFullPromptAssets(ctx, db, workspace, ids)
	}
	urls, err := libraryMediaURLs(ctx, db, workspace, table, column, ids)
	if err != nil {
		return 0, err
	}
	if len(urls) > 0 {
		if err := queue(urls, ids); err != nil {
			return 0, err
		}
	}
	return deleteCurrentAssets(ctx, db, workspace, table, ids)
}

func libraryDeleteTarget(assetType string) (string, string, bool) {
	switch assetType {
	case "scene":
		return "SceneAsset", "coverUrl,sourceImages", true
	case "outfit", "action":
		return assetTableName(assetType), "coverUrl", true
	case "persona":
		return "PersonaAsset", "avatarUrl", true
	case "full_prompt":
		return "FullPromptAsset", "", true
	default:
		return "", "", false
	}
}

func assetTableName(assetType string) string {
	switch assetType {
	case "outfit":
		return "OutfitAsset"
	default:
		return "ActionAsset"
	}
}

func libraryMediaURLs(ctx context.Context, db *sql.DB, workspace, table, columns string, ids []string) ([]string, error) {
	if !libraryTable(table) {
		return nil, errUnsupportedAsset
	}
	query := `SELECT ` + quotedColumns(columns) + ` FROM "` + table + `" WHERE "workspaceId" IN (?, ?) AND "id" IN (` + database.QuestionMarks(len(ids)) + `)`
	args := []any{workspace, database.OfficialWorkspace}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	urls := []string{}
	fields := strings.Split(columns, ",")
	for rows.Next() {
		values := make([]sql.NullString, len(fields))
		dest := make([]any, len(fields))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		for i, value := range values {
			if !value.Valid || value.String == "" {
				continue
			}
			if fields[i] == "sourceImages" {
				urls = append(urls, jsonStringItems(value.String)...)
				continue
			}
			urls = append(urls, value.String)
		}
	}
	return urls, rows.Err()
}

func deleteCurrentAssets(ctx context.Context, db *sql.DB, workspace, table string, ids []string) (int, error) {
	if !libraryTable(table) {
		return 0, errUnsupportedAsset
	}
	result, err := db.ExecContext(ctx, `
		DELETE FROM "`+table+`" WHERE "workspaceId" = ? AND "id" IN (`+database.QuestionMarks(len(ids))+`)`,
		append([]any{workspace}, database.StringsToAny(ids)...)...)
	if err != nil {
		return 0, err
	}
	count, _ := result.RowsAffected()
	return int(count), nil
}

func deleteFullPromptAssets(ctx context.Context, db *sql.DB, workspace string, ids []string) (int, error) {
	unique := database.UniqueIDs(ids)
	var count int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM "FullPromptAsset" WHERE "workspaceId" = ? AND "id" IN (`+database.QuestionMarks(len(unique))+`)`,
		append([]any{workspace}, database.StringsToAny(unique)...)...).Scan(&count); err != nil {
		return 0, err
	}
	if count != len(unique) {
		return 0, errMotherMissing
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM "FullPromptImageReplacement" WHERE "workspaceId" = ? AND "motherAssetId" IN (`+database.QuestionMarks(len(ids))+`)`,
		append([]any{workspace}, database.StringsToAny(ids)...)...); err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `
		DELETE FROM "FullPromptAsset" WHERE "workspaceId" = ? AND "id" IN (`+database.QuestionMarks(len(ids))+`)`,
		append([]any{workspace}, database.StringsToAny(ids)...)...)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	committed = true
	deleted, _ := result.RowsAffected()
	return int(deleted), nil
}

func libraryTable(table string) bool {
	switch table {
	case "SceneAsset", "OutfitAsset", "ActionAsset", "PersonaAsset", "FullPromptAsset":
		return true
	default:
		return false
	}
}

func quotedColumns(columns string) string {
	parts := strings.Split(columns, ",")
	for i, part := range parts {
		parts[i] = `"` + part + `"`
	}
	return strings.Join(parts, ", ")
}

func jsonStringItems(raw string) []string {
	var parsed []any
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return nil
	}
	items := []string{}
	for _, item := range parsed {
		if text, ok := item.(string); ok && text != "" {
			items = append(items, text)
		}
	}
	return items
}

type outfitSignature struct {
	fullText string
	colors   map[string]struct{}
	garments map[string]struct{}
	crafts   map[string]struct{}
	ngrams   map[string]struct{}
}

type outfitFields struct {
	title, top, bottom, shoes, colorPalette, tags string
}

func outfitSimilarity(left, right outfitFields) float64 {
	return signatureSimilarity(outfitSignatureOf(left), outfitSignatureOf(right))
}

func outfitSignatureOf(outfit outfitFields) outfitSignature {
	parts := []string{}
	for _, part := range []string{outfit.title, outfit.top, outfit.bottom, outfit.shoes, outfit.colorPalette, outfit.tags} {
		part = strings.TrimSpace(part)
		if part != "" {
			parts = append(parts, part)
		}
	}
	full := strings.ToLower(strings.Join(parts, " "))
	signature := outfitSignature{
		fullText: full,
		colors:   map[string]struct{}{},
		garments: map[string]struct{}{},
		crafts:   map[string]struct{}{},
		ngrams:   map[string]struct{}{},
	}
	for _, color := range outfitColors {
		if color.pattern.MatchString(full) {
			signature.colors[color.name] = struct{}{}
		}
	}
	for _, garment := range outfitGarments {
		if garment.pattern.MatchString(full) {
			signature.garments[garment.name] = struct{}{}
		}
	}
	for _, craft := range outfitCrafts {
		if strings.Contains(full, craft) {
			signature.crafts[craft] = struct{}{}
		}
	}
	clean := []rune(outfitNgramClean.ReplaceAllString(full, ""))
	for index := 0; index < len(clean)-1; index++ {
		signature.ngrams[string(clean[index:index+2])] = struct{}{}
		if index < len(clean)-2 {
			signature.ngrams[string(clean[index:index+3])] = struct{}{}
		}
	}
	return signature
}

func signatureSimilarity(left, right outfitSignature) float64 {
	if left.fullText == "" || right.fullText == "" {
		return 0
	}
	sharedColors := overlapCount(left.colors, right.colors)
	maxColors := max(len(left.colors), len(right.colors))
	colorOverlap := 0.0
	if maxColors > 0 {
		colorOverlap = float64(sharedColors) / float64(maxColors)
	}
	if len(left.colors) > 0 && len(right.colors) > 0 && sharedColors == 0 {
		return 0.15
	}
	sharedGarments := overlapCount(left.garments, right.garments)
	maxGarments := max(len(left.garments), len(right.garments))
	garmentOverlap := 0.0
	if maxGarments > 0 {
		garmentOverlap = float64(sharedGarments) / float64(maxGarments)
	}
	sharedCrafts := overlapCount(left.crafts, right.crafts)
	minCrafts := min(len(left.crafts), len(right.crafts))
	craftOverlap := 0.0
	if minCrafts > 0 {
		craftOverlap = float64(sharedCrafts) / float64(minCrafts)
	}
	sharedNgrams := overlapCount(left.ngrams, right.ngrams)
	minNgrams := min(len(left.ngrams), len(right.ngrams))
	ngramScore := 0.0
	if minNgrams > 0 {
		ngramScore = float64(sharedNgrams) / float64(minNgrams)
	}
	if sharedColors >= 1 && sharedGarments >= 1 && (ngramScore >= 0.2 || sharedCrafts >= 1) {
		return maxFloat(0.75, 0.4+colorOverlap*0.3+ngramScore*0.3)
	}
	if _, leftWhite := left.colors["white"]; leftWhite {
		if _, rightWhite := right.colors["white"]; rightWhite && sharedCrafts >= 1 && ngramScore >= 0.2 {
			return maxFloat(0.72, 0.4+craftOverlap*0.3+ngramScore*0.3)
		}
	}
	return colorOverlap*0.35 + garmentOverlap*0.35 + craftOverlap*0.15 + ngramScore*0.15
}

func overlapCount(left, right map[string]struct{}) int {
	count := 0
	for key := range left {
		if _, ok := right[key]; ok {
			count++
		}
	}
	return count
}

func maxFloat(left, right float64) float64 {
	if left > right {
		return left
	}
	return right
}
