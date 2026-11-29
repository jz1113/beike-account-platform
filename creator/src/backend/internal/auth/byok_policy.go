package auth

import (
	"context"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
)

// RequiresMembershipForBYOK 读取自有密钥授权条件。配置不可读时仍要求会员资格。
func RequiresMembershipForBYOK(ctx context.Context, cfg config.Config) bool {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return true
	}
	defer db.Close()
	var required int
	err = db.QueryRowContext(ctx, `SELECT "requireMembershipForByok" FROM "PricingSetting" WHERE "id" = 1`).Scan(&required)
	return err != nil || required != 0
}
