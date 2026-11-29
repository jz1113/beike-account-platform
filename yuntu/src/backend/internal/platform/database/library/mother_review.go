package library

import (
	"context"
	"database/sql"
	"errors"
)

var (
	ErrMotherAlreadyReplaced    = errors.New("mother already replaced")
	ErrReplacementReviewChanged = errors.New("replacement review changed")
	ErrReplacementMotherChanged = errors.New("replacement mother changed")
)

func VerifyMotherRegistry(ctx context.Context, db *sql.DB, workspace, parent string) error {
	var id string
	return db.QueryRowContext(ctx, `SELECT "id" FROM "PromptAssetRegistry" WHERE "workspaceId" = ? AND "assetType" = 'full_prompt' AND "sourceAssetId" = ?`, workspace, parent).Scan(&id)
}

func ApproveImportSource(ctx context.Context, db *sql.DB, workspace, source string) error {
	_, err := db.ExecContext(ctx, `UPDATE "PromptImportSource" SET "state" = 'approved', "updatedAt" = "updatedAt" WHERE "workspaceId" = ? AND "sourceKey" = ?`, workspace, source)
	return err
}

func ExistingMotherReplacement(ctx context.Context, db *sql.DB, workspace, motherID string) (string, error) {
	var review string
	err := db.QueryRowContext(ctx, `SELECT "reviewId" FROM "FullPromptImageReplacement" WHERE "workspaceId" = ? AND "motherAssetId" = ?`, workspace, motherID).Scan(&review)
	return review, err
}

func MotherReplacementSource(ctx context.Context, db *sql.DB, workspace, motherID string) (provenance, shots string, err error) {
	err = db.QueryRowContext(ctx, `SELECT "provenance","shotPromptsJson" FROM "FullPromptAsset" WHERE "id" = ? AND "workspaceId" = ?`, motherID, workspace).Scan(&provenance, &shots)
	return
}

type MotherReplacement struct {
	Workspace, MotherID, ReviewID    string
	Snapshot, Images, Shots, Summary string
}

func ReplaceMotherImages(ctx context.Context, db *sql.DB, change MotherReplacement) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO "FullPromptImageReplacement" ("motherAssetId","workspaceId","reviewId","sourceSnapshotJson","generatedImagesJson","createdAt")
		VALUES (?,?,?,?,?,datetime('now'))`, change.MotherID, change.Workspace, change.ReviewID, change.Snapshot, change.Images)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return ErrMotherAlreadyReplaced
	}
	updated, err := tx.ExecContext(ctx, `
		UPDATE "FullPromptAsset" SET "sourceImages" = ?, "sourceImageIndices" = ?, "shotPromptsJson" = ?, "contentSummary" = ?, "reversePromptZh" = ?
		WHERE "id" = ? AND "workspaceId" = ?`, change.Images, "[1,2,3,4]", change.Shots, change.Summary, change.Summary, change.MotherID, change.Workspace)
	if err != nil {
		return err
	}
	if changed, _ := updated.RowsAffected(); changed != 1 {
		return ErrReplacementMotherChanged
	}
	reviewed, err := tx.ExecContext(ctx, `UPDATE "DeconstructReview" SET "status" = 'approved' WHERE "workspaceId" = ? AND "id" = ? AND "status" = 'pending'`, change.Workspace, change.ReviewID)
	if err != nil {
		return err
	}
	if changed, _ := reviewed.RowsAffected(); changed != 1 {
		return ErrReplacementReviewChanged
	}
	return tx.Commit()
}
