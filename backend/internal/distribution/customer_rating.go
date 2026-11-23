package distribution

import (
	"beike/internal/platform"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type customerRatingInput struct {
	AuditStatus  string                 `json:"audit_status"`
	Level        string                 `json:"level"`
	RejectReason string                 `json:"reject_reason"`
	Note         string                 `json:"note"`
	Reason       string                 `json:"reason"`
	Expected     *customerRatingVersion `json:"expected"`
}

type customerRatingVersion struct {
	CustomerState
	ManualAt      *time.Time `json:"manual_at"`
	DistributedAt *time.Time `json:"distributed_at"`
}

// validate 校验并规整人工修正内容。
func (in *customerRatingInput) validate() error {
	in.Level = strings.ToUpper(strings.TrimSpace(in.Level))
	in.RejectReason = strings.TrimSpace(in.RejectReason)
	in.Note = strings.TrimSpace(in.Note)
	in.Reason = strings.TrimSpace(in.Reason)
	in.AuditStatus = strings.TrimSpace(in.AuditStatus)
	if in.AuditStatus != CustomerApproved && in.AuditStatus != CustomerRejected && in.AuditStatus != CustomerPending {
		return platform.Invalid("请选择「审核通过」、「审核不通过」或「待审核」")
	}
	if in.Level != "" && !customerLevels[in.Level] {
		return platform.Invalid("账号等级只能是 S / A / B / C / D 或留空")
	}
	if in.AuditStatus == CustomerRejected && (in.RejectReason == "" || in.RejectReason == "-") {
		return platform.Invalid("审核不通过时必须填写原因")
	}
	if in.AuditStatus != CustomerRejected {
		in.RejectReason = "-"
	}
	if in.Reason == "" {
		return platform.Invalid("请填写修改原因")
	}
	if utf8.RuneCountInString(in.RejectReason) > 500 || utf8.RuneCountInString(in.Note) > 500 || utf8.RuneCountInString(in.Reason) > 500 {
		return platform.Invalid("原因、备注、修改原因均最多 500 字")
	}
	return nil
}

// saveCustomerRating 高级管理员人工修正某个已分发账号的客户审核结果与等级。
func SaveCustomerRating(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var in customerRatingInput
	if err := platform.Decode(r, &in); err != nil {
		return err
	}
	if err := in.validate(); err != nil {
		return err
	}
	id := platform.PathID(r)
	if id <= 0 {
		return platform.Invalid("无效的账号 ID")
	}
	after := CustomerState{Level: in.Level, AuditStatus: in.AuditStatus, RejectReason: in.RejectReason, Note: in.Note}
	if err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		ctx := r.Context()
		var org int64
		var before CustomerState
		var manualAt, distributedAt *time.Time
		var distributed bool
		var plat, nickname, homepage, urlKey string
		if e := tx.QueryRow(ctx, `SELECT org_id,customer_level,customer_audit_status,customer_reject_reason,customer_note,distribute_time IS NOT NULL,platform,nickname,homepage,url_key,customer_manual_at,distributed_at FROM accounts WHERE id=$1 FOR UPDATE`, id).Scan(&org, &before.Level, &before.AuditStatus, &before.RejectReason, &before.Note, &distributed, &plat, &nickname, &homepage, &urlKey, &manualAt, &distributedAt); e != nil {
			return e
		}
		if expected := in.Expected; expected != nil && (expected.CustomerState != before ||
			!sameRatingTime(expected.ManualAt, manualAt) || !sameRatingTime(expected.DistributedAt, distributedAt)) {
			return platform.Invalid("客户评级已被修改，请刷新列表后重新打开修正窗口")
		}
		if !distributed {
			return platform.Invalid("该账号尚未分发，不能修改客户评级")
		}
		if before == after {
			return platform.Invalid("修改内容与当前一致")
		}
		if _, e := tx.Exec(ctx, `UPDATE accounts SET customer_level=$2,customer_audit_status=$3,customer_reject_reason=$4,customer_note=$5,customer_manual=true,customer_manual_by=$6,customer_manual_at=clock_timestamp() WHERE id=$1`, id, after.Level, after.AuditStatus, after.RejectReason, after.Note, u.ID); e != nil {
			return e
		}
		if urlKey == "" {
			urlKey = distributionURLKey(homepage)
		}
		if urlKey != "" {
			if _, e := tx.Exec(ctx, `INSERT INTO rating_calibration_levels(url_key,platform,homepage,nickname,level,audit_status,updated_at)
				VALUES($1,$2,$3,$4,$5,$6,now())
				ON CONFLICT (url_key) DO UPDATE SET
					platform=EXCLUDED.platform,
					homepage=EXCLUDED.homepage,
					nickname=EXCLUDED.nickname,
					level=EXCLUDED.level,
					audit_status=EXCLUDED.audit_status,
					updated_at=now()`, urlKey, plat, urlKey, nickname, after.Level, after.AuditStatus); e != nil {
				return e
			}
		}
		if _, e := tx.Exec(ctx, `INSERT INTO account_customer_edits(account_id,org_id,actor_id,source,before,after,reason) VALUES($1,$2,$3,'MANUAL',$4::jsonb,$5::jsonb,$6)`, id, org, u.ID, ratingJSON(before), ratingJSON(after), in.Reason); e != nil {
			return e
		}
		return platform.Audit(ctx, tx, u, "客户评级人工修正", map[string]any{"account_id": id, "before": before, "after": after, "reason": in.Reason})
	}); err != nil {
		return err
	}
	platform.InvalidateReadCache()
	platform.Respond(w, 200, map[string]any{"ok": true, "customer_manual": true})
	return nil
}

func sameRatingTime(expected, current *time.Time) bool {
	if expected == nil || current == nil {
		return expected == current
	}
	return expected.Equal(*current)
}

// customerRatingHistory 返回某账号客户评级的修改历史。
func CustomerRatingHistory(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var out []map[string]any
	if err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT e.id,e.source,e.before,e.after,e.reason,COALESCE(NULLIF(u.nickname,''),u.username) actor_name,e.created_at FROM account_customer_edits e JOIN users u ON u.id=e.actor_id WHERE e.account_id=$1 ORDER BY e.id DESC LIMIT 50`, platform.PathID(r))
		if e != nil {
			return e
		}
		out, e = platform.Records(rows)
		return e
	}); err != nil {
		return err
	}
	platform.Respond(w, 200, out)
	return nil
}
