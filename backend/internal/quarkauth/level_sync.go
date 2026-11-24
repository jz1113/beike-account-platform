package quarkauth

import (
	"context"
	"net/http"

	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
)

// AccountLevelSyncResult 汇总一次夸克授权账号等级自动校准的执行结果。
type AccountLevelSyncResult struct {
	RatingTotal    int `json:"rating_total"`
	Matched        int `json:"matched"`
	Updated        int `json:"updated"`
	Cleared        int `json:"cleared"`
	AlreadyMatched int `json:"already_matched"`
	SkippedManual  int `json:"skipped_manual"`
}

// CalibrateAccountLevel 自动抓取「账号评级校准数据库」中的等级数据，严格按规范主页链接匹配并更新夸克授权账号等级。
func CalibrateAccountLevel(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	if !beginWrite(w) {
		return nil
	}
	defer func() { <-writeSlots }()

	res, err := SyncAccountLevelFromRatingDB(r.Context(), u)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, res)
	return nil
}

// SyncAccountLevelFromRatingDB 在写锁事务内联合读取账号评级校准库（rating_calibration_levels + accounts），按 url_key 自动更新 quark_authorizations.account_level。
func SyncAccountLevelFromRatingDB(ctx context.Context, u platform.User) (AccountLevelSyncResult, error) {
	var res AccountLevelSyncResult
	err := platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		if err := lockAuthorizationWrites(ctx, tx); err != nil {
			return err
		}

		// 统一读取最近一次评级校准数据库记录，优先最近时间，其次人工修正 > 评级分发汇总表 > 账号库表。
		ratingRows, err := tx.Query(ctx, `
			WITH merged AS (
				SELECT url_key, UPPER(TRIM(level)) AS lvl, updated_at, 2 AS prio, 0::bigint AS id
				FROM rating_calibration_levels
				WHERE url_key<>''
				UNION ALL
				SELECT url_key, UPPER(TRIM(customer_level)) AS lvl,
				       COALESCE(CASE WHEN customer_manual THEN customer_manual_at END, distributed_at, created_at) AS updated_at,
				       CASE WHEN customer_manual THEN 3 ELSE 1 END AS prio,
				       id
				FROM accounts
				WHERE url_key<>'' AND status<>'REJECTED'
				  AND (TRIM(customer_level)<>'' OR (status='EXPORTED' AND distributed_at IS NOT NULL AND customer_audit_status<>''))
			)
			SELECT DISTINCT ON (url_key) url_key, lvl
			FROM merged
			ORDER BY url_key, updated_at DESC, prio DESC, id DESC`)
		if err != nil {
			return err
		}
		ratingMap := make(map[string]string)
		for ratingRows.Next() {
			var urlKey, lvl string
			if err := ratingRows.Scan(&urlKey, &lvl); err != nil {
				ratingRows.Close()
				return err
			}
			ratingMap[urlKey] = lvl
			if lvl != "" {
				res.RatingTotal++
			}
		}
		if err := ratingRows.Err(); err != nil {
			ratingRows.Close()
			return err
		}
		ratingRows.Close()

		urlKeys := make([]string, 0, len(ratingMap))
		for k := range ratingMap {
			urlKeys = append(urlKeys, k)
		}

		rows, err := tx.Query(ctx, `SELECT `+recordCols+`
			FROM quark_authorizations
			WHERE url_key=ANY($1) OR (NOT account_level_manual AND account_level<>'')
			ORDER BY id ASC
			FOR UPDATE`, urlKeys)
		if err != nil {
			return err
		}
		candidates := []record{}
		for rows.Next() {
			item, err := scanRecord(rows)
			if err != nil {
				rows.Close()
				return err
			}
			candidates = append(candidates, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for _, before := range candidates {
			targetLevel, matched := ratingMap[before.URLKey]
			if matched {
				res.Matched++
			}
			if before.AccountLevelManual {
				res.SkippedManual++
				continue
			}
			if before.AccountLevel == targetLevel {
				res.AlreadyMatched++
				continue
			}
			if err := execUpdate(ctx, tx, `UPDATE quark_authorizations SET account_level=$2, updated_at=now() WHERE id=$1`, before.ID, targetLevel); err != nil {
				return err
			}
			saved := before
			saved.AccountLevel = targetLevel
			if err := writeEvent(ctx, tx, saved.ID, saved.OrgID, u.ID, "账号等级自动校准", snapshot(before), snapshot(saved), 0); err != nil {
				return err
			}
			res.Updated++
			if targetLevel == "" {
				res.Cleared++
			}
		}

		return platform.Audit(ctx, tx, u, "夸克授权账号等级自动校准", map[string]any{
			"rating_total":    res.RatingTotal,
			"matched":         res.Matched,
			"updated":         res.Updated,
			"cleared":         res.Cleared,
			"already_matched": res.AlreadyMatched,
			"skipped_manual":  res.SkippedManual,
		})
	})
	return res, err
}
