package highvalue

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
)

const hvWriteLock int64 = 9811301

// ImportResult 返回一次高价值账号导入的完整统计与异常。
type ImportResult struct {
	BatchID    int64       `json:"batch_id"`
	Total      int         `json:"total"`
	Created    int         `json:"created"`
	Updated    int         `json:"updated"`
	Rejected   int         `json:"rejected"`
	Exceptions []Exception `json:"exceptions"`
}

// AssignResult 返回下发 / 改派 / 收回结果。
type AssignResult struct {
	Requested     int    `json:"requested"`
	Affected      int    `json:"affected"`
	Unchanged     int    `json:"unchanged"`
	TargetOrgID   int64  `json:"target_org_id"`
	TargetOrgName string `json:"target_org_name"`
}

// ImportAccounts 将已解析的高价值账号写入专用数据库，保留已存在账号的供应商下发状态不变。
func ImportAccounts(ctx context.Context, u platform.User, sourceType, filename string, rows []ImportRow, note string) (ImportResult, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 200 {
		return ImportResult{}, platform.Invalid("导入备注不能超过 200 个字符")
	}
	var result ImportResult
	exceptions := []Exception{}
	valid := make([]ImportRow, 0, len(rows))
	for _, row := range rows {
		if row.Reason != "" {
			exceptions = append(exceptions, Exception{
				RowNo:    row.RowNo,
				Nickname: row.Nickname,
				Homepage: row.Homepage,
				Reason:   row.Reason,
			})
			continue
		}
		valid = append(valid, row)
	}
	result.Total = len(rows)
	result.Rejected = len(exceptions)
	result.Exceptions = exceptions

	err := platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, hvWriteLock); err != nil {
			return err
		}
		exJSON, err := json.Marshal(exceptions)
		if err != nil {
			return err
		}
		var batchID int64
		err = tx.QueryRow(ctx, `INSERT INTO high_value_import_batches(actor_id,source_type,filename,total,rejected,exceptions) VALUES($1,$2,$3,$4,$5,$6::jsonb) RETURNING id`,
			u.ID, sourceType, filename, result.Total, result.Rejected, string(exJSON)).Scan(&batchID)
		if err != nil {
			return err
		}
		result.BatchID = batchID

		created, updated := 0, 0
		const chunkSize = 1000
		for start := 0; start < len(valid); start += chunkSize {
			end := start + chunkSize
			if end > len(valid) {
				end = len(valid)
			}
			chunk := valid[start:end]
			platforms := make([]string, len(chunk))
			nicknames := make([]string, len(chunk))
			homepages := make([]string, len(chunk))
			urlKeys := make([]string, len(chunk))
			externalIDs := make([]string, len(chunk))
			for i, row := range chunk {
				platforms[i] = row.Platform
				nicknames[i] = row.Nickname
				homepages[i] = row.Homepage
				urlKeys[i] = row.URLKey
				externalIDs[i] = row.ExternalID
			}
			rows, err := tx.Query(ctx, `INSERT INTO high_value_accounts(platform,nickname,homepage,url_key,external_id,imported_by,import_batch_id,note)
				SELECT v.platform,v.nickname,v.homepage,v.url_key,v.external_id,$6,$7,$8
				FROM unnest($1::text[],$2::text[],$3::text[],$4::text[],$5::text[]) AS v(platform,nickname,homepage,url_key,external_id)
				ON CONFLICT(platform,url_key) WHERE url_key<>''
				DO UPDATE SET
				  nickname=CASE WHEN EXCLUDED.nickname<>'' THEN EXCLUDED.nickname ELSE high_value_accounts.nickname END,
				  homepage=EXCLUDED.homepage,
				  external_id=CASE WHEN EXCLUDED.external_id<>'' THEN EXCLUDED.external_id ELSE high_value_accounts.external_id END,
				  note=CASE WHEN EXCLUDED.note<>'' THEN EXCLUDED.note ELSE high_value_accounts.note END,
				  updated_at=now()
				RETURNING id, (xmax=0) AS inserted`,
				platforms, nicknames, homepages, urlKeys, externalIDs, u.ID, batchID, note)
			if err != nil {
				return err
			}
			evIDs := make([]int64, 0, len(chunk))
			evActions := make([]string, 0, len(chunk))
			for rows.Next() {
				var accountID int64
				var inserted bool
				if err := rows.Scan(&accountID, &inserted); err != nil {
					rows.Close()
					return err
				}
				action := "更新资料"
				if inserted {
					created++
					action = "导入入库"
				} else {
					updated++
				}
				evIDs = append(evIDs, accountID)
				evActions = append(evActions, action)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return err
			}
			rows.Close()
			if len(evIDs) > 0 {
				if _, err := tx.Exec(ctx, `INSERT INTO high_value_events(account_id,actor_id,action,note)
					SELECT v.account_id,$1,v.action,$2
					FROM unnest($3::bigint[],$4::text[]) AS v(account_id,action)`,
					u.ID, note, evIDs, evActions); err != nil {
					return err
				}
			}
		}
		result.Created = created
		result.Updated = updated
		if _, err := tx.Exec(ctx, `UPDATE high_value_import_batches SET created_count=$2, updated_count=$3 WHERE id=$1`, batchID, created, updated); err != nil {
			return err
		}
		return platform.Audit(ctx, tx, u, "高价值账号导入", map[string]any{
			"batch_id": batchID, "source_type": sourceType, "filename": filename,
			"total": result.Total, "created": created, "updated": updated, "rejected": result.Rejected,
		})
	})
	return result, err
}

func uniquePositiveIDs(raw []int64) ([]int64, error) {
	if len(raw) == 0 {
		return nil, platform.Invalid("请至少选择一个高价值账号")
	}
	if len(raw) > 2000 {
		return nil, platform.Invalid("单次最多批量操作 2,000 个高价值账号")
	}
	seen := make(map[int64]struct{}, len(raw))
	out := make([]int64, 0, len(raw))
	for _, id := range raw {
		if id <= 0 {
			return nil, platform.Invalid("包含无效的账号 ID")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

// AssignOrReclaim 统一实现高价值账号的下发、改派和收回。orgID 为 0 时执行收回，> 0 时下发或从原供应商改派给目标供应商。
func AssignOrReclaim(ctx context.Context, u platform.User, rawIDs []int64, orgID int64, note string) (AssignResult, error) {
	ids, err := uniquePositiveIDs(rawIDs)
	if err != nil {
		return AssignResult{}, err
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 200 {
		return AssignResult{}, platform.Invalid("备注不能超过 200 个字符")
	}
	res := AssignResult{
		Requested:   len(ids),
		TargetOrgID: orgID,
	}

	err = platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, hvWriteLock); err != nil {
			return err
		}
		if orgID > 0 {
			var kind string
			var active bool
			err := tx.QueryRow(ctx, `SELECT name,kind,active FROM organizations WHERE id=$1`, orgID).Scan(&res.TargetOrgName, &kind, &active)
			if err != nil || !active || kind != "SUPPLIER" {
				return platform.Invalid("请选择启用的供应商机构")
			}
		}
		rows, err := tx.Query(ctx, `SELECT id, assigned_org_id FROM high_value_accounts WHERE id = ANY($1::bigint[]) FOR UPDATE`, ids)
		if err != nil {
			return err
		}
		type targetRow struct {
			id      int64
			prevOrg *int64
		}
		found := make([]targetRow, 0, len(ids))
		for rows.Next() {
			var item targetRow
			if err := rows.Scan(&item.id, &item.prevOrg); err != nil {
				rows.Close()
				return err
			}
			found = append(found, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(found) != len(ids) {
			return platform.Invalid("部分高价值账号不存在，请刷新列表后重试")
		}

		for _, item := range found {
			if orgID == 0 {
				if item.prevOrg == nil {
					res.Unchanged++
					continue
				}
				if _, err := tx.Exec(ctx, `UPDATE high_value_accounts SET assigned_org_id=NULL,assigned_by=NULL,assigned_at=NULL,updated_at=now() WHERE id=$1`, item.id); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO high_value_events(account_id,actor_id,action,from_org_id,to_org_id,note) VALUES($1,$2,'收回账号',$3,NULL,$4)`, item.id, u.ID, *item.prevOrg, note); err != nil {
					return err
				}
				res.Affected++
				continue
			}

			if item.prevOrg != nil && *item.prevOrg == orgID {
				res.Unchanged++
				continue
			}
			action := "下发供应商"
			if item.prevOrg != nil {
				action = "改派供应商"
			}
			if _, err := tx.Exec(ctx, `UPDATE high_value_accounts SET assigned_org_id=$2,assigned_by=$3,assigned_at=now(),updated_at=now() WHERE id=$1`, item.id, orgID, u.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO high_value_events(account_id,actor_id,action,from_org_id,to_org_id,note) VALUES($1,$2,$3,$4,$5,$6)`, item.id, u.ID, action, item.prevOrg, orgID, note); err != nil {
				return err
			}
			res.Affected++
		}

		if res.Affected == 0 {
			return nil
		}
		auditAction := "高价值账号收回"
		if orgID > 0 {
			auditAction = "高价值账号下发"
		}
		return platform.Audit(ctx, tx, u, auditAction, map[string]any{
			"ids": ids, "target_org_id": orgID, "target_org_name": res.TargetOrgName,
			"affected": res.Affected, "note": note,
		})
	})
	return res, err
}

// DeleteAccount 从高价值专用数据库移除尚未下发的误录账号。
func DeleteAccount(ctx context.Context, u platform.User, id int64) error {
	if id <= 0 {
		return platform.Invalid("无效的高价值账号 ID")
	}
	return platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, hvWriteLock); err != nil {
			return err
		}
		var assignedOrg *int64
		var nickname, homepage string
		err := tx.QueryRow(ctx, `SELECT assigned_org_id, nickname, homepage FROM high_value_accounts WHERE id=$1 FOR UPDATE`, id).Scan(&assignedOrg, &nickname, &homepage)
		if err != nil {
			return err
		}
		if assignedOrg != nil {
			return platform.Invalid("该账号已下发供应商，请先收回后再删除")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM high_value_accounts WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("unexpected delete count")
		}
		return platform.Audit(ctx, tx, u, "高价值账号删除", map[string]any{
			"account_id": id, "nickname": nickname, "homepage": homepage,
		})
	})
}
