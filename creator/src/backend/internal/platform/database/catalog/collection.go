package catalog

import (
	"context"
	"database/sql"
	"time"

	"beike.local/cloud/src/backend/internal/catalog/domain"
	"beike.local/cloud/src/backend/internal/platform/database"
)

type CollectionStore struct {
	DB *sql.DB
}

func (s CollectionStore) Lock(ctx context.Context, ref domain.ProductRef) (string, func(), error) {
	return database.LockCollection(ctx, "product:"+ref.Platform+":"+ref.ItemID)
}

func (s CollectionStore) Shared(ctx context.Context, key string) (domain.ProductDetail, bool, error) {
	var detail domain.ProductDetail
	found, err := database.LoadCollection(ctx, s.DB, key, &detail)
	return detail, found, err
}

func (s CollectionStore) SaveShared(ctx context.Context, key string, detail domain.ProductDetail) error {
	return database.SaveCollection(ctx, s.DB, key, detail, 0)
}

func (s CollectionStore) Lookup(ctx context.Context, workspace string, ref domain.ProductRef) (domain.CollectedProduct, bool, error) {
	id, title, cover, detail, createdAt, found, err := loadCollectedProduct(ctx, s.DB, workspace, ref.Platform, ref.ItemID)
	return domain.CollectedProduct{
		ID: id, CreatedAt: createdAt,
		ProductDetail: domain.ProductDetail{Title: title, Cover: cover, Detail: detail},
	}, found, err
}

func (s CollectionStore) Save(ctx context.Context, workspace string, ref domain.ProductRef, detail domain.ProductDetail) (string, string, error) {
	return saveCollectDetail(ctx, s.DB, workspace, ref.Platform, ref.ItemID, detail.Title, detail.Cover, detail.Detail)
}

func loadCollectedProduct(ctx context.Context, db *sql.DB, workspace, platform, itemID string) (string, string, string, string, string, bool, error) {
	var id, createdAt string
	var title, picURL, detailURLs sql.NullString
	err := db.QueryRowContext(ctx, `
		SELECT "id", "title", "picUrl", "detailUrls", "createdAt" FROM "Product"
		WHERE "workspaceId" = ? AND "platform" = ? AND "itemId" = ?`, workspace, platform, itemID).Scan(&id, &title, &picURL, &detailURLs, &createdAt)
	if err == sql.ErrNoRows {
		return "", "", "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", "", "", false, err
	}
	return id, database.StringValue(title), database.StringValue(picURL), database.StringValue(detailURLs), database.FormatSQLiteTime(createdAt), true, nil
}

func saveCollectDetail(ctx context.Context, db *sql.DB, workspace, platform, itemID, title, picURL, detailURLs string) (string, string, error) {
	var id, createdAt string
	err := db.QueryRowContext(ctx, `
		SELECT "id", "createdAt" FROM "Product"
		WHERE "workspaceId" = ? AND "platform" = ? AND "itemId" = ?`, workspace, platform, itemID).Scan(&id, &createdAt)
	if err == sql.ErrNoRows {
		id, err = database.RandomHex()
		if err != nil {
			return "", "", err
		}
		createdAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		_, err = db.ExecContext(ctx, `
			INSERT INTO "Product" ("id", "workspaceId", "platform", "itemId", "title", "picUrl", "detailUrls", "createdAt")
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, workspace, platform, itemID, title, picURL, detailURLs, createdAt)
		return id, createdAt, err
	}
	if err != nil {
		return "", "", err
	}
	_, err = db.ExecContext(ctx, `
		UPDATE "Product" SET "title" = ?, "picUrl" = ?, "detailUrls" = ?
		WHERE "id" = ? AND "workspaceId" = ?`, title, picURL, detailURLs, id, workspace)
	return id, database.FormatSQLiteTime(createdAt), err
}
