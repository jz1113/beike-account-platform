package review

import (
	"beike/internal/platform"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xuri/excelize/v2"
)

func parseIDSlice(raw string) []int64 {
	if raw == "" {
		return nil
	}
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if id, err := strconv.ParseInt(part, 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

func parseStringSlice(raw string) []string {
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func Queue(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	start, end, err := platform.ParseDayRange(r.URL.Query().Get("start_date"), r.URL.Query().Get("end_date"))
	if err != nil {
		return err
	}

	groupID := platform.QueryID(r, "group_id")
	actorIDs := parseIDSlice(r.URL.Query().Get("actor_ids"))
	dates := parseStringSlice(r.URL.Query().Get("dates"))

	var out []map[string]any
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT a.id,a.nickname,a.account_id,a.homepage,a.platform,a.followers,a.category,a.reporter,s.raw->>5 works,o.name org_name,COALESCE(g.name,'') group_name,COALESCE(NULLIF(u.nickname,''),u.username,'') creator_name,i.created_at imported_at,a.group_id,a.actor_id FROM accounts a JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id JOIN organizations o ON o.id=a.org_id LEFT JOIN groups g ON g.id=a.group_id LEFT JOIN users u ON u.id=a.actor_id WHERE a.status='READY' AND a.review_state='PENDING' AND ($1::bigint=0 OR a.org_id=$1) AND ($2::bigint=0 OR a.group_id=$2) AND ($3::bigint[] IS NULL OR cardinality($3::bigint[])=0 OR a.actor_id=ANY($3)) AND ($4='' OR a.nickname ILIKE '%'||$4||'%' OR a.account_id ILIKE '%'||$4||'%') AND ($5::timestamptz IS NULL OR i.created_at >= $5) AND ($6::timestamptz IS NULL OR i.created_at < $6) AND ($7::text[] IS NULL OR cardinality($7::text[])=0 OR to_char(i.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD')=ANY($7)) ORDER BY a.id LIMIT 50`, platform.QueryID(r, "org_id"), groupID, actorIDs, r.URL.Query().Get("q"), start, end, dates)
		if e != nil {
			return e
		}
		out, e = platform.Records(rows)
		return e
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, out)
	return nil
}

func FilterOptions(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	orgID := platform.QueryID(r, "org_id")
	groupID := platform.QueryID(r, "group_id")

	type UserCount struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Count int64  `json:"count"`
	}
	type DateCount struct {
		Date  string `json:"date"`
		Count int64  `json:"count"`
	}
	var res struct {
		Total int64       `json:"total"`
		Users []UserCount `json:"users"`
		Dates []DateCount `json:"dates"`
	}
	res.Users = []UserCount{}
	res.Dates = []DateCount{}

	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		ctx := r.Context()
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM accounts a WHERE a.status='READY' AND a.review_state='PENDING' AND ($1::bigint=0 OR a.org_id=$1) AND ($2::bigint=0 OR a.group_id=$2)`, orgID, groupID).Scan(&res.Total); err != nil {
			return err
		}

		uRows, err := tx.Query(ctx, `SELECT u.id, COALESCE(NULLIF(u.nickname,''), u.username) AS name, count(a.id) AS cnt FROM accounts a JOIN users u ON u.id = a.actor_id WHERE a.status='READY' AND a.review_state='PENDING' AND ($1::bigint=0 OR a.org_id=$1) AND ($2::bigint=0 OR a.group_id=$2) GROUP BY u.id, u.nickname, u.username ORDER BY cnt DESC, name ASC`, orgID, groupID)
		if err != nil {
			return err
		}
		defer uRows.Close()
		for uRows.Next() {
			var uc UserCount
			if err := uRows.Scan(&uc.ID, &uc.Name, &uc.Count); err != nil {
				return err
			}
			res.Users = append(res.Users, uc)
		}

		dRows, err := tx.Query(ctx, `SELECT to_char(i.created_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD') AS dt, count(a.id) AS cnt FROM accounts a JOIN source_rows s ON s.id = a.source_row_id JOIN imports i ON i.id = s.batch_id WHERE a.status='READY' AND a.review_state='PENDING' AND ($1::bigint=0 OR a.org_id=$1) AND ($2::bigint=0 OR a.group_id=$2) GROUP BY dt ORDER BY dt DESC`, orgID, groupID)
		if err != nil {
			return err
		}
		defer dRows.Close()
		for dRows.Next() {
			var dc DateCount
			if err := dRows.Scan(&dc.Date, &dc.Count); err != nil {
				return err
			}
			res.Dates = append(res.Dates, dc)
		}
		return nil
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, res)
	return nil
}
func Account(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	var in struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Decision != "APPROVED" && in.Decision != "REJECTED" {
		return platform.Invalid("请选择通过或驳回")
	}
	if utf8.RuneCountInString(in.Note) > 1000 {
		return platform.Invalid("审核意见最多1000字")
	}
	if in.Decision == "REJECTED" && in.Note == "" {
		return platform.Invalid("请填写驳回原因")
	}
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		ctx := r.Context()
		if _, e := tx.Exec(ctx, `SELECT set_config('lock_timeout','15s',true)`); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811100)`); e != nil {
			return e
		}
		var org int64
		var state, review string
		if e := tx.QueryRow(ctx, `SELECT org_id,status,review_state FROM accounts WHERE id=$1 FOR UPDATE`, platform.PathID(r)).Scan(&org, &state, &review); e != nil {
			return e
		}
		if state != "READY" || review != "PENDING" {
			return platform.Invalid("该账号已处理，请刷新待审列表")
		}
		if _, e := tx.Exec(ctx, `UPDATE accounts SET review_state=$2,status=CASE WHEN $2='REJECTED' THEN 'REJECTED' ELSE status END,reason=$3 WHERE id=$1`, platform.PathID(r), in.Decision, in.Note); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO account_reviews(account_id,org_id,actor_id,decision,note) VALUES($1,$2,$3,$4,$5)`, platform.PathID(r), org, u.ID, in.Decision, in.Note); e != nil {
			return e
		}
		if in.Decision == "REJECTED" {
			// Supplier keys are registered at import time. Release them when
			// terminal review rejects the account so it does not block a later
			// legitimate submission. Preserve any already-exported keys.
			if _, e := tx.Exec(ctx, `DELETE FROM dedup_keys WHERE source_row_id=(SELECT source_row_id FROM accounts WHERE id=$1) AND export_id IS NULL`, platform.PathID(r)); e != nil {
				return e
			}
		}
		return platform.Audit(ctx, tx, u, "账号终审", map[string]any{"account_id": platform.PathID(r), "decision": in.Decision, "note": in.Note})
	})
	if e != nil {
		return reviewLockError(e)
	}
	platform.InvalidateReadCache()
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}
func reviewLockError(e error) error {
	var pg *pgconn.PgError
	if errors.As(e, &pg) && pg.Code == "55P03" {
		return platform.Invalid("终审正在等待其他入库或导出操作，请稍后重试")
	}
	return e
}

func reviewDecision(r *http.Request) (string, error) {
	decision := r.URL.Query().Get("decision")
	if decision != "" && decision != "APPROVED" && decision != "REJECTED" {
		return "", platform.Invalid("无效的审核结果")
	}
	return decision, nil
}

func reviewLogLimit(r *http.Request) int {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit != 20 && limit != 50 && limit != 100 {
		return 50
	}
	return limit
}

func reviewOrgID(r *http.Request, u platform.User) int64 {
	if !u.Global() {
		return 0
	}
	return platform.QueryID(r, "org_id")
}

func Logs(w http.ResponseWriter, r *http.Request, u platform.User) error {
	decision, err := reviewDecision(r)
	if err != nil {
		return err
	}
	start, end, err := platform.ParseDayRange(r.URL.Query().Get("start_date"), r.URL.Query().Get("end_date"))
	if err != nil {
		return err
	}
	var out []map[string]any
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT l.id,a.platform,a.nickname,a.account_id,a.homepage,o.name org_name,u.nickname reviewer,l.decision,l.note,l.created_at FROM account_reviews l JOIN accounts a ON a.id=l.account_id JOIN organizations o ON o.id=l.org_id JOIN users u ON u.id=l.actor_id WHERE ($1::bigint=0 OR l.id<$1) AND ($2='' OR a.nickname ILIKE '%'||$2||'%' OR a.account_id ILIKE '%'||$2||'%') AND ($3='' OR l.decision=$3) AND ($4::timestamptz IS NULL OR l.created_at >= $4) AND ($5::timestamptz IS NULL OR l.created_at < $5) AND ($6::bigint=0 OR l.org_id=$6) ORDER BY l.id DESC LIMIT $7`, platform.QueryID(r, "before"), r.URL.Query().Get("q"), decision, start, end, reviewOrgID(r, u), reviewLogLimit(r))
		if e != nil {
			return e
		}
		out, e = platform.Records(rows)
		return e
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, out)
	return nil
}

func LogsDownload(w http.ResponseWriter, r *http.Request, u platform.User) error {
	decision, err := reviewDecision(r)
	if err != nil {
		return err
	}
	start, end, err := platform.ParseDayRange(r.URL.Query().Get("start_date"), r.URL.Query().Get("end_date"))
	if err != nil {
		return err
	}
	f := excelize.NewFile()
	defer f.Close()
	sw, e := f.NewStreamWriter("Sheet1")
	if e != nil {
		return e
	}
	orgHeader := "机构"
	if u.Global() && platform.MaskSupplierOrgs {
		orgHeader = "组号"
	}
	if e = sw.SetRow("A1", []interface{}{"平台", orgHeader, "账号昵称", "账号 ID", "主页链接", "审核人", "审核结果", "审核意见", "审核时间"}); e != nil {
		return e
	}
	e = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		alias, e := platform.SupplierNameAliases(r.Context(), tx, u.Global())
		if e != nil {
			return e
		}
		rows, e := tx.Query(r.Context(), `SELECT a.platform,o.name,a.nickname,a.account_id,a.homepage,u.nickname,l.decision,l.note,l.created_at FROM account_reviews l JOIN accounts a ON a.id=l.account_id JOIN organizations o ON o.id=l.org_id JOIN users u ON u.id=l.actor_id WHERE ($1='' OR l.decision=$1) AND ($2::timestamptz IS NULL OR l.created_at >= $2) AND ($3::timestamptz IS NULL OR l.created_at < $3) AND ($4::bigint=0 OR l.org_id=$4) AND ($5='' OR a.nickname ILIKE '%'||$5||'%' OR a.account_id ILIKE '%'||$5||'%') ORDER BY l.id DESC`, decision, start, end, reviewOrgID(r, u), strings.TrimSpace(r.URL.Query().Get("q")))
		if e != nil {
			return e
		}
		defer rows.Close()
		n := 2
		for rows.Next() {
			var plat, org, nickname, id, homepage, reviewer, result, note string
			var at time.Time
			if e = rows.Scan(&plat, &org, &nickname, &id, &homepage, &reviewer, &result, &note, &at); e != nil {
				return e
			}
			if n > 1048576 {
				return platform.Invalid("记录超过单个工作表容量，请按审核结果筛选后下载")
			}
			if result == "APPROVED" {
				result = "通过"
			} else {
				result = "驳回"
			}
			if label, ok := alias[org]; ok {
				org = label
			}
			cell, _ := excelize.CoordinatesToCellName(1, n)
			if e = sw.SetRow(cell, []interface{}{plat, org, nickname, id, homepage, reviewer, result, note, at.In(platform.Beijing).Format("2006-01-02 15:04:05")}); e != nil {
				return e
			}
			n++
		}
		return rows.Err()
	})
	if e != nil {
		return e
	}
	if e = sw.Flush(); e != nil {
		return e
	}
	buf, e := f.WriteToBuffer()
	if e != nil {
		return e
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="review-logs.xlsx"`)
	_, e = w.Write(buf.Bytes())
	return e
}

type BatchReviewRequest struct {
	Decision      string   `json:"decision"`
	Note          string   `json:"note"`
	AccountIDs    []int64  `json:"account_ids"`
	OrgID         int64    `json:"org_id"`
	GroupID       int64    `json:"group_id"`
	ActorIDs      []int64  `json:"actor_ids"`
	Dates         []string `json:"dates"`
	StartDate     string   `json:"start_date"`
	EndDate       string   `json:"end_date"`
	ExpectedCount *int     `json:"expected_count,omitempty"`
}

const batchReviewLimit = 2000
const batchReviewScope = ` FROM accounts a JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id WHERE a.status='READY' AND a.review_state='PENDING' AND ($1::bigint=0 OR a.org_id=$1) AND ($2::bigint=0 OR a.group_id=$2) AND ($3::bigint[] IS NULL OR cardinality($3::bigint[])=0 OR a.actor_id=ANY($3)) AND ($4::timestamptz IS NULL OR i.created_at >= $4) AND ($5::timestamptz IS NULL OR i.created_at < $5) AND ($6::text[] IS NULL OR cardinality($6::text[])=0 OR to_char(i.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD')=ANY($6))`

// BatchPreview returns a bounded, explicit set of accounts. New arrivals after
// confirmation cannot enter this set; a changed set is rejected atomically.
func BatchPreview(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	var in BatchReviewRequest
	if err := platform.Decode(r, &in); err != nil {
		return err
	}
	start, end, err := platform.ParseDayRange(in.StartDate, in.EndDate)
	if err != nil {
		return err
	}
	ids := []int64{}
	var total int64
	err = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT a.id,count(*) OVER()`+batchReviewScope+` ORDER BY a.id LIMIT 2000`, in.OrgID, in.GroupID, in.ActorIDs, start, end, in.Dates)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id, &total); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"account_ids": ids, "total": total, "count": len(ids), "limit": batchReviewLimit})
	return nil
}

func validateBatchSnapshot(in BatchReviewRequest) error {
	if in.ExpectedCount == nil {
		return nil
	} // Older clients retain their existing behavior.
	if *in.ExpectedCount <= 0 || *in.ExpectedCount > batchReviewLimit || *in.ExpectedCount != len(in.AccountIDs) {
		return platform.Invalid("请重新预览批量审核范围")
	}
	seen := make(map[int64]bool, len(in.AccountIDs))
	for _, id := range in.AccountIDs {
		if id <= 0 || seen[id] {
			return platform.Invalid("请重新预览批量审核范围")
		}
		seen[id] = true
	}
	return nil
}

func Batch(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	var in BatchReviewRequest
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	if err := validateBatchSnapshot(in); err != nil {
		return err
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Decision != "APPROVED" && in.Decision != "REJECTED" {
		return platform.Invalid("请选择通过或驳回")
	}
	if utf8.RuneCountInString(in.Note) > 1000 {
		return platform.Invalid("审核意见最多1000字")
	}
	if in.Decision == "REJECTED" && in.Note == "" {
		return platform.Invalid("请填写驳回原因")
	}

	start, end, err := platform.ParseDayRange(in.StartDate, in.EndDate)
	if err != nil {
		return err
	}

	var processedCount int
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		ctx := r.Context()
		if _, e := tx.Exec(ctx, `SELECT set_config('lock_timeout','15s',true)`); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811100)`); e != nil {
			return e
		}

		var rows pgx.Rows
		var err error
		if len(in.AccountIDs) > 0 {
			rows, err = tx.Query(ctx, `SELECT a.id, a.org_id, a.source_row_id FROM accounts a WHERE a.status='READY' AND a.review_state='PENDING' AND a.id = ANY($1) FOR UPDATE OF a`, in.AccountIDs)
		} else {
			rows, err = tx.Query(ctx, `SELECT a.id, a.org_id, a.source_row_id`+batchReviewScope+` ORDER BY a.id LIMIT 2000 FOR UPDATE OF a`, in.OrgID, in.GroupID, in.ActorIDs, start, end, in.Dates)
		}
		if err != nil {
			return err
		}
		defer rows.Close()

		var targetIDs []int64
		var sourceRowIDs []int64
		for rows.Next() {
			var id, orgID, sourceRowID int64
			if err := rows.Scan(&id, &orgID, &sourceRowID); err != nil {
				return err
			}
			targetIDs = append(targetIDs, id)
			sourceRowIDs = append(sourceRowIDs, sourceRowID)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		processedCount = len(targetIDs)
		if in.ExpectedCount != nil && processedCount != *in.ExpectedCount {
			return platform.Invalid("预览中的账号已被其他操作处理，本次未写入，请重新预览后确认")
		}
		if processedCount == 0 {
			return nil
		}

		if _, err := tx.Exec(ctx, `UPDATE accounts SET review_state=$1, status=CASE WHEN $1='REJECTED' THEN 'REJECTED' ELSE status END, reason=$2 WHERE id = ANY($3)`, in.Decision, in.Note, targetIDs); err != nil {
			return err
		}

		if _, err := tx.Exec(ctx, `INSERT INTO account_reviews(account_id, org_id, actor_id, decision, note) SELECT a.id, a.org_id, $1, $2, $3 FROM accounts a WHERE a.id = ANY($4)`, u.ID, in.Decision, in.Note, targetIDs); err != nil {
			return err
		}

		if in.Decision == "REJECTED" {
			if _, err := tx.Exec(ctx, `DELETE FROM dedup_keys WHERE source_row_id = ANY($1) AND export_id IS NULL`, sourceRowIDs); err != nil {
				return err
			}
		}

		return platform.Audit(ctx, tx, u, "账号抽查批量审核", map[string]any{"decision": in.Decision, "count": processedCount, "note": in.Note, "org_id": in.OrgID, "group_id": in.GroupID, "actor_ids": in.ActorIDs, "dates": in.Dates, "start_date": in.StartDate, "end_date": in.EndDate, "account_ids": targetIDs})
	})
	if e != nil {
		return reviewLockError(e)
	}
	platform.InvalidateReadCache()
	platform.Respond(w, 200, map[string]any{"ok": true, "count": processedCount, "decision": in.Decision})
	return nil
}
