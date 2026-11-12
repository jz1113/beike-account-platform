package quarkauth

import (
	"context"
	"encoding/json"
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

func Confirmations(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	items, err := platform.QueryRecords(r.Context(), u, `SELECT c.id,c.batch_id,c.kind,c.row_no,c.homepage,o.name AS org_name,
        c.payload->>'Nature' AS requested_nature,c.payload->>'SubmitAt' AS operation_time,
        (SELECT jsonb_agg(jsonb_build_object('id',a.id,'org_name',ao.name,'nature',a.nature,'quark_id',a.quark_id,'submit_auth_at',a.submit_auth_at) ORDER BY a.id)
         FROM quark_authorizations a JOIN organizations ao ON ao.id=a.org_id WHERE a.id=ANY(c.candidates)) AS choices
        FROM quark_confirmations c JOIN organizations o ON o.id=c.org_id WHERE c.resolved_at IS NULL ORDER BY c.id LIMIT 100`)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"items": items})
	return nil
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
	if in.Target < 0 || strings.TrimSpace(in.Reason) == "" || len([]rune(in.Reason)) > 500 || (in.Target > 0) == in.Dismiss {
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
		var batch, orgID int64
		var kind string
		var raw []byte
		var candidates []int64
		if err := tx.QueryRow(ctx, `SELECT batch_id,org_id,kind,payload,candidates FROM quark_confirmations WHERE id=$1 AND resolved_at IS NULL FOR UPDATE`, id).Scan(&batch, &orgID, &kind, &raw, &candidates); err != nil {
			return err
		}
		if !in.Dismiss {
			if !slices.Contains(candidates, in.Target) {
				return platform.Invalid("请选择本条记录列出的候选档案")
			}
			if kind == sourceSupplier {
				var row SupplierRow
				if err := json.Unmarshal(raw, &row); err != nil {
					return err
				}
				cands, err := loadCandidates(ctx, tx, row.Platform, row.URLKey, row.ExternalID, row.QuarkID)
				if err != nil {
					return err
				}
				action, target, _ := supplierAction(cands, row, orgID)
				if action != "pending" || target == nil || target.ID != in.Target {
					return platform.Invalid("待认领档案已变化，请重新核对")
				}
				if _, _, _, err = saveSupplier(ctx, tx, u, orgID, batch, row, OpenStore(), "claim", target); err != nil {
					return err
				}
			} else {
				var row CustomerRow
				if err := json.Unmarshal(raw, &row); err != nil {
					return err
				}
				hit, err := scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1 FOR UPDATE`, in.Target))
				if err != nil {
					return err
				}
				if len(customerHits([]record{hit}, row)) == 0 {
					return platform.Invalid("目标档案已变化，请重新核对")
				}
				reason, err := applyNewerCustomer(ctx, tx, u, batch, hit, row)
				if err != nil {
					return err
				}
				if reason != "" {
					return platform.Invalid(reason)
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE quark_confirmations SET resolved_at=now(),resolved_by=$2,target_id=NULLIF($3::bigint,0),payload=payload-'Image' WHERE id=$1`, id, u.ID, in.Target); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE quark_batches SET pending=pending-1,matched=matched+CASE WHEN $2 THEN 0 ELSE 1 END,rejected=rejected+CASE WHEN $2 THEN 1 ELSE 0 END,
        exceptions=CASE WHEN $2 THEN COALESCE(NULLIF(exceptions,'null'::jsonb),'[]'::jsonb)||jsonb_build_array(jsonb_build_object('reason',$3::text,'row_no',c.row_no,'homepage',c.homepage)) ELSE exceptions END
        FROM quark_confirmations c WHERE quark_batches.id=$1 AND c.id=$4`, batch, in.Dismiss, in.Reason, id); err != nil {
			return err
		}
		return platform.Audit(ctx, tx, u, "夸克授权人工确认", map[string]any{"confirmation_id": id, "batch_id": batch, "target_id": in.Target, "dismissed": in.Dismiss, "reason": in.Reason})
	})
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}
