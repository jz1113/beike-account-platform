package org

import (
	"beike/internal/platform"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func AdminReset(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if u.Role != "SUPER_ADMIN" {
		return platform.ErrForbidden
	}
	if r.Method != "POST" {
		return platform.Invalid("仅支持 POST 重置")
	}
	var body struct {
		Confirm string `json:"confirm"`
	}
	if e := platform.Decode(r, &body); e != nil {
		return e
	}
	if body.Confirm != "RESET_ALL_DATA" {
		return platform.Invalid("请传入 confirm=RESET_ALL_DATA 二次确认")
	}
	if e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		for _, q := range []string{
			`DELETE FROM distribution_items`,
			`DELETE FROM distribution_batches`,
			`DELETE FROM export_items`,
			`DELETE FROM dedup_keys`,
			`DELETE FROM account_reviews`,
			`DELETE FROM accounts`,
			`DELETE FROM source_rows`,
			`DELETE FROM exports`,
			`DELETE FROM imports`,
			`DELETE FROM audit_logs WHERE action NOT LIKE 'user%'`,
		} {
			if _, e := tx.Exec(r.Context(), q); e != nil {
				return e
			}
		}
		return platform.Audit(r.Context(), tx, u, "admin_reset_all", map[string]string{"confirm": "RESET_ALL_DATA"})
	}); e != nil {
		return e
	}
	platform.Respond(w, 200, map[string]string{"status": "ok"})
	return nil
}
