package relay

import (
	"context"
	"database/sql"
)

type AccountUsageRow struct {
	ID, Model, Modality, Status, CreatedAt string
	PointsMicros                           int64
}

func ActiveAccountKey(ctx context.Context, db *sql.DB, userID string) (string, error) {
	var keyID string
	err := db.QueryRowContext(ctx, `SELECT "activeKeyId" FROM "User" WHERE "id" = ?`, userID).Scan(&keyID)
	return keyID, err
}

func AccountEmail(ctx context.Context, db *sql.DB, userID string) (string, error) {
	var email string
	err := db.QueryRowContext(ctx, `SELECT "email" FROM "User" WHERE "id" = ?`, userID).Scan(&email)
	return email, err
}

func RecentAccountUsage(ctx context.Context, db *sql.DB, userID string) ([]AccountUsageRow, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT "id", "model", "modality", "pointsMicros", "status", "createdAt"
		FROM "RelayLog" WHERE "userId" = ? ORDER BY "createdAt" DESC LIMIT 20`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []AccountUsageRow
	for rows.Next() {
		var item AccountUsageRow
		if rows.Scan(&item.ID, &item.Model, &item.Modality, &item.PointsMicros, &item.Status, &item.CreatedAt) == nil {
			result = append(result, item)
		}
	}
	return result, rows.Err()
}
