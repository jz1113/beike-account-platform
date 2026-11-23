package quarkauth

import (
	"context"
	"fmt"
	"net/http"

	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
)

// HighValueConflict 描述因同主页已存在高价值记录而跳过的冲突项。
type HighValueConflict struct {
	ID       int64  `json:"id"`
	Platform string `json:"platform"`
	Nickname string `json:"nickname"`
	Homepage string `json:"homepage"`
	Reason   string `json:"reason"`
}

// HighValueSyncResult 汇总一次夸克授权高价值自动校准的执行结果。
type HighValueSyncResult struct {
	HVTotal       int                 `json:"hv_total"`
	Matched       int                 `json:"matched"`
	Updated       int                 `json:"updated"`
	AlreadyMarked int                 `json:"already_marked"`
	Skipped       int                 `json:"skipped"`
	Conflicts     []HighValueConflict `json:"conflicts"`
}

// CalibrateHighValue 从高价值账号管理专用数据库抓取记录，按规范主页匹配授权列表并将命中记录标记为高价值账号。
func CalibrateHighValue(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	if !beginWrite(w) {
		return nil
	}
	defer func() { <-writeSlots }()

	res, err := SyncHighValueFromDedicatedDB(r.Context(), u)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, res)
	return nil
}

// SyncHighValueFromDedicatedDB 在写锁事务内读取 high_value_accounts 专用表，安全升级匹配到的夸克授权性质。
func SyncHighValueFromDedicatedDB(ctx context.Context, u platform.User) (HighValueSyncResult, error) {
	res := HighValueSyncResult{Conflicts: []HighValueConflict{}}
	err := platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		if err := lockAuthorizationWrites(ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)::bigint FROM high_value_accounts`).Scan(&res.HVTotal); err != nil {
			return err
		}
		if res.HVTotal == 0 {
			return nil
		}

		// 先按「高价值 -> 空性质 -> 普通账号」顺序锁定，确保同主页冲突时优先保留既有高价值记录。
		rows, err := tx.Query(ctx, `SELECT `+recordCols+`
			FROM quark_authorizations
			WHERE url_key<>''
			  AND EXISTS (
			    SELECT 1 FROM high_value_accounts hv
			    WHERE hv.platform=quark_authorizations.platform AND hv.url_key=quark_authorizations.url_key
			  )
			ORDER BY CASE WHEN nature=$1 THEN 0 WHEN nature='' THEN 1 ELSE 2 END, id ASC
			FOR UPDATE`, natureHigh)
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

		res.Matched = len(candidates)
		hasHighValue := make(map[string]bool, len(candidates))

		for i, before := range candidates {
			key := before.Platform + "\x00" + before.URLKey
			if before.Nature == natureHigh {
				hasHighValue[key] = true
				res.AlreadyMarked++
				continue
			}
			if hasHighValue[key] {
				res.Skipped++
				if len(res.Conflicts) < 50 {
					res.Conflicts = append(res.Conflicts, HighValueConflict{
						ID:       before.ID,
						Platform: before.Platform,
						Nickname: before.ExternalNickname,
						Homepage: before.Homepage,
						Reason:   "同主页已存在高价值账号记录，为避免性质唯一键冲突已跳过",
					})
				}
				continue
			}
			err := withSavepoint(ctx, tx, fmt.Sprintf("hv_sync_%d", i), func() error {
				if err := execUpdate(ctx, tx, `UPDATE quark_authorizations SET nature=$2, updated_at=now() WHERE id=$1`, before.ID, natureHigh); err != nil {
					return err
				}
				saved := before
				saved.Nature = natureHigh
				return writeEvent(ctx, tx, saved.ID, saved.OrgID, u.ID, "高价值自动校准", snapshot(before), snapshot(saved), 0)
			})
			if err != nil {
				if reason := constraintReason(err); reason != "" {
					res.Skipped++
					if len(res.Conflicts) < 50 {
						res.Conflicts = append(res.Conflicts, HighValueConflict{
							ID:       before.ID,
							Platform: before.Platform,
							Nickname: before.ExternalNickname,
							Homepage: before.Homepage,
							Reason:   reason + "，已跳过",
						})
					}
					continue
				}
				return err
			}
			hasHighValue[key] = true
			res.Updated++
		}

		return platform.Audit(ctx, tx, u, "夸克授权高价值自动校准", map[string]any{
			"hv_total":       res.HVTotal,
			"matched":        res.Matched,
			"updated":        res.Updated,
			"already_marked": res.AlreadyMarked,
			"skipped":        res.Skipped,
		})
	})
	return res, err
}
