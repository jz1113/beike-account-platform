package quarkauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
)

func queueConfirmation(ctx context.Context, tx pgx.Tx, batchID, orgID int64, kind string, rowNo int, homepage string, row any, candidates []int64) error {
	payload, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO quark_confirmations(batch_id,org_id,kind,row_no,homepage,payload,candidates) VALUES($1,$2,$3,$4,$5,$6,$7)`, batchID, orgID, kind, rowNo, homepage, payload, candidates)
	return err
}

// Confirmations 查询尚未处理的人工确认队列，返回当页记录及待确认总数。
func Confirmations(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var total int64
	var items []map[string]any
	err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `SELECT COUNT(*) FROM quark_confirmations WHERE resolved_at IS NULL`).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), `SELECT c.id,c.batch_id,c.kind,c.row_no,c.homepage,o.name AS org_name,
        c.payload->>'Nature' AS requested_nature,c.payload->>'SubmitAt' AS operation_time,
        COALESCE(c.payload->>'Platform','') AS platform,
        COALESCE(c.payload->>'ExternalNickname','') AS external_nickname,
        COALESCE(c.payload->>'QuarkNickname','') AS quark_nickname,
        COALESCE(c.payload->>'QuarkID','') AS quark_id,
        COALESCE(c.payload->>'Reporter','') AS reporter,
        (SELECT jsonb_agg(jsonb_build_object('id',a.id,'org_name',ao.name,'nature',a.nature,'quark_id',a.quark_id,'submit_auth_at',a.submit_auth_at) ORDER BY a.id)
         FROM quark_authorizations a JOIN organizations ao ON ao.id=a.org_id WHERE a.id=ANY(c.candidates)) AS choices
        FROM quark_confirmations c JOIN organizations o ON o.id=c.org_id WHERE c.resolved_at IS NULL ORDER BY c.id LIMIT 200`)
		if err != nil {
			return err
		}
		items, err = platform.Records(rows)
		return err
	})
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"items": items, "total": total})
	return nil
}

// resolveConfirmationTx 在事务内执行单条待确认记录的归属写入或放弃写入，并返回所属批次 ID 与业务原因。
func resolveConfirmationTx(ctx context.Context, tx pgx.Tx, u platform.User, store ObjectStore, id, targetID int64, dismiss bool, reason string) (int64, string, error) {
	var batch, orgID int64
	var kind string
	var raw []byte
	var candidates []int64
	if err := tx.QueryRow(ctx, `SELECT batch_id,org_id,kind,payload,candidates FROM quark_confirmations WHERE id=$1 AND resolved_at IS NULL FOR UPDATE`, id).Scan(&batch, &orgID, &kind, &raw, &candidates); err != nil {
		return 0, "", err
	}
	if !dismiss {
		if !slices.Contains(candidates, targetID) {
			return 0, "请选择本条记录列出的候选档案", nil
		}
		if kind == sourceSupplier {
			var row SupplierRow
			if err := json.Unmarshal(raw, &row); err != nil {
				return 0, "", err
			}
			cands, err := loadCandidates(ctx, tx, row.Platform, row.URLKey, row.ExternalID, row.QuarkID)
			if err != nil {
				return 0, "", err
			}
			action, target, why := supplierAction(cands, row, orgID)
			if why != "" {
				return 0, why, nil
			}
			if action != "pending" || target == nil || target.ID != targetID {
				return 0, "待认领档案已变化，请重新核对", nil
			}
			if _, _, why, err = saveSupplier(ctx, tx, u, orgID, batch, row, store, "claim", target); err != nil {
				return 0, "", err
			} else if why != "" {
				return 0, why, nil
			}
		} else {
			var row CustomerRow
			if err := json.Unmarshal(raw, &row); err != nil {
				return 0, "", err
			}
			hit, err := scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1 FOR UPDATE`, targetID))
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return 0, "目标档案已变化，请重新核对", nil
				}
				return 0, "", err
			}
			if len(customerHits([]record{hit}, row)) == 0 {
				return 0, "目标档案已变化，请重新核对", nil
			}
			why, err := applyNewerCustomer(ctx, tx, u, batch, hit, row)
			if err != nil {
				return 0, "", err
			}
			if why != "" {
				return 0, why, nil
			}
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE quark_confirmations SET resolved_at=now(),resolved_by=$2,target_id=NULLIF($3::bigint,0),payload=payload-'Image' WHERE id=$1`, id, u.ID, targetID); err != nil {
		return 0, "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE quark_batches SET pending=pending-1,matched=matched+CASE WHEN $2 THEN 0 ELSE 1 END,rejected=rejected+CASE WHEN $2 THEN 1 ELSE 0 END,
        exceptions=CASE WHEN $2 THEN COALESCE(NULLIF(exceptions,'null'::jsonb),'[]'::jsonb)||jsonb_build_array(jsonb_build_object('reason',$3::text,'row_no',c.row_no,'homepage',c.homepage)) ELSE exceptions END
        FROM quark_confirmations c WHERE quark_batches.id=$1 AND c.id=$4`, batch, dismiss, reason, id); err != nil {
		return 0, "", err
	}
	return batch, "", nil
}

func ResolveConfirmation(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var in struct {
		Target  int64  `json:"target_id"`
		Dismiss bool   `json:"dismiss"`
		Reason  string `json:"reason"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return err
	}
	reason := strings.TrimSpace(in.Reason)
	if in.Target < 0 || reason == "" || len([]rune(in.Reason)) > 500 || (in.Target > 0) == in.Dismiss {
		return platform.Invalid("请选择目标档案或放弃写入，并填写 1–500 字的原因")
	}
	if !beginWrite(w) {
		return nil
	}
	defer func() { <-writeSlots }()
	ctx := r.Context()
	id := platform.PathID(r)
	err := platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		if err := lockAuthorizationWrites(ctx, tx); err != nil {
			return err
		}
		batch, why, err := resolveConfirmationTx(ctx, tx, u, OpenStore(), id, in.Target, in.Dismiss, reason)
		if err != nil {
			return err
		}
		if why != "" {
			return platform.Invalid(why)
		}
		return platform.Audit(ctx, tx, u, "夸克授权人工确认", map[string]any{"confirmation_id": id, "batch_id": batch, "target_id": in.Target, "dismissed": in.Dismiss, "reason": reason})
	})
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}

type batchConfirmItem struct {
	ID       int64 `json:"id"`
	TargetID int64 `json:"target_id"`
}

type batchConfirmFailure struct {
	ID     int64  `json:"id"`
	Reason string `json:"reason"`
}

// BatchResolveConfirmations 批量批准认领归属或批量放弃写入待人工确认队列中的记录。
func BatchResolveConfirmations(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var in struct {
		Items   []batchConfirmItem `json:"items"`
		Dismiss bool               `json:"dismiss"`
		Reason  string             `json:"reason"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" || len([]rune(in.Reason)) > 500 {
		return platform.Invalid("请填写 1–500 字的批量处理原因")
	}
	if len(in.Items) == 0 || len(in.Items) > 500 {
		return platform.Invalid("每次最多批量处理 1–500 条待确认记录")
	}
	seen := make(map[int64]struct{}, len(in.Items))
	for _, item := range in.Items {
		if item.ID <= 0 {
			return platform.Invalid("存在无效的待确认记录编号")
		}
		if _, dup := seen[item.ID]; dup {
			return platform.Invalid("批量提交中存在重复的待确认记录")
		}
		seen[item.ID] = struct{}{}
		if !in.Dismiss && item.TargetID <= 0 {
			return platform.Invalid("请为每条待批准记录选择目标档案")
		}
		if in.Dismiss && item.TargetID != 0 {
			return platform.Invalid("批量放弃写入不能同时指定目标档案")
		}
	}
	if !beginWrite(w) {
		return nil
	}
	defer func() { <-writeSlots }()

	ctx := r.Context()
	store := OpenStore()
	succeededIDs := make([]int64, 0, len(in.Items))
	failures := []batchConfirmFailure{}

	err := platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		if err := lockAuthorizationWrites(ctx, tx); err != nil {
			return err
		}
		for i, item := range in.Items {
			var rowErr string
			err := withSavepoint(ctx, tx, fmt.Sprintf("confirm_%d", i), func() error {
				_, why, err := resolveConfirmationTx(ctx, tx, u, store, item.ID, item.TargetID, in.Dismiss, reason)
				if err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						rowErr = "待确认记录不存在或已被处理"
						return errRow(rowErr)
					}
					if cReason := constraintReason(err); cReason != "" {
						rowErr = cReason
						return errRow(cReason)
					}
					return err
				}
				if why != "" {
					rowErr = why
					return errRow(why)
				}
				return nil
			})
			if err != nil && rowErr == "" && !errors.Is(err, errBusinessRow) {
				return err
			}
			if rowErr != "" {
				failures = append(failures, batchConfirmFailure{ID: item.ID, Reason: rowErr})
				continue
			}
			succeededIDs = append(succeededIDs, item.ID)
		}
		if len(succeededIDs) > 0 {
			return platform.Audit(ctx, tx, u, "夸克授权批量人工确认", map[string]any{
				"count":         len(in.Items),
				"succeeded":     len(succeededIDs),
				"failed":        len(failures),
				"dismissed":     in.Dismiss,
				"reason":        reason,
				"confirmed_ids": succeededIDs,
			})
		}
		return nil
	})
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{
		"ok":        len(failures) == 0,
		"total":     len(in.Items),
		"succeeded": len(succeededIDs),
		"failed":    len(failures),
		"failures":  failures,
	})
	return nil
}
