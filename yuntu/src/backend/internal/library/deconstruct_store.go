package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dblibrary "beike.local/cloud/src/backend/internal/platform/database/library"
)

func resolveMajorCategory(ctx context.Context, cfg config.Config, workspace, category string) (string, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return "", err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `
		SELECT "id", "name", "aliases" FROM "AssetProductCategory"
		WHERE "workspaceId" = ? AND "parentId" IS NULL AND "isArchived" = 0`, workspace)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		var aliases sql.NullString
		if err := rows.Scan(&id, &name, &aliases); err != nil {
			return "", err
		}
		if strings.ToLower(id) == category || strings.ToLower(name) == category || aliasMatches(aliases.String, category) {
			return id, nil
		}
	}
	return "", rows.Err()
}

func subcategoryFolder(ctx context.Context, cfg config.Config, workspace, folderID string) (string, bool, bool, error) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return "", false, false, err
	}
	defer db.Close()
	var parent sql.NullString
	var archived sql.NullInt64
	err = db.QueryRowContext(ctx, `
		SELECT "parentId", "isArchived" FROM "AssetProductCategory"
		WHERE "id" = ? AND "workspaceId" = ?`, folderID, workspace).Scan(&parent, &archived)
	if err == sql.ErrNoRows {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	return parent.String, archived.Int64 != 0, true, nil
}

func aliasMatches(raw, category string) bool {
	var words []string
	if json.Unmarshal([]byte(raw), &words) != nil {
		return false
	}
	for _, word := range words {
		if strings.ToLower(strings.TrimSpace(word)) == category {
			return true
		}
	}
	return false
}

func (s libraryStore) insertReview(ctx context.Context, workspace, id, album, payload string) error {
	return dblibrary.InsertDeconstructReview(ctx, s.db, workspace, id, album, payload)
}

func (s libraryStore) review(ctx context.Context, workspace, id string) (payload, status string, found bool, err error) {
	_, payload, status, found, err = dblibrary.GetDeconstructReview(ctx, s.db, workspace, id)
	return payload, status, found, err
}

func (s libraryStore) commitDeconstructGroups(ctx context.Context, workspace, id string, drafts []map[string]any) ([]string, error) {
	return dblibrary.CommitDeconstructGroups(ctx, s.db, workspace, id, drafts)
}

func refineDeconstructShotType(kind, prompt string) string {
	return dblibrary.RefineShotType(kind, prompt)
}

func deconstructReferenceSubcategory(raw any) string {
	return dblibrary.ReferenceSubjectSubcategory(raw)
}

type libraryMotherReplacement = dblibrary.MotherReplacement

var (
	errLibraryNoRows            = sql.ErrNoRows
	errMotherAlreadyReplaced    = dblibrary.ErrMotherAlreadyReplaced
	errReplacementMotherChanged = dblibrary.ErrReplacementMotherChanged
	errReplacementReviewChanged = dblibrary.ErrReplacementReviewChanged
)

func (s libraryStore) updateReviewStatus(ctx context.Context, workspace, id, from, to string) error {
	return dblibrary.UpdateDeconstructReviewStatus(ctx, s.db, workspace, id, from, to)
}

func (s libraryStore) verifyMotherRegistry(ctx context.Context, workspace, parent string) error {
	return dblibrary.VerifyMotherRegistry(ctx, s.db, workspace, parent)
}

func (s libraryStore) approveSource(ctx context.Context, workspace, source string) error {
	return dblibrary.ApproveImportSource(ctx, s.db, workspace, source)
}

func (s libraryStore) existingMotherReplacement(ctx context.Context, workspace, motherID string) (string, error) {
	return dblibrary.ExistingMotherReplacement(ctx, s.db, workspace, motherID)
}

func (s libraryStore) motherReplacementSource(ctx context.Context, workspace, motherID string) (string, string, error) {
	return dblibrary.MotherReplacementSource(ctx, s.db, workspace, motherID)
}

func (s libraryStore) replaceMotherImages(ctx context.Context, input libraryMotherReplacement) error {
	return dblibrary.ReplaceMotherImages(ctx, s.db, input)
}
