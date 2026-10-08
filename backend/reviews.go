package main

import (
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

func reviewQueue(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() {
		return errForbidden
	}
	var start, end *time.Time
	zone := time.FixedZone("Beijing", 8*3600)
	for key, target := range map[string]**time.Time{"start_date": &start, "end_date": &end} {
		if raw := r.URL.Query().Get(key); raw != "" {
			parsed, err := time.ParseInLocation("2006-01-02", raw, zone)
			if err != nil {
				return invalid("日期格式应为 YYYY-MM-DD")
			}
			*target = &parsed
		}
	}
	if start != nil && end != nil && end.Before(*start) {
		return invalid("结束日期不能早于开始日期")
	}
	if end != nil {
		exclusive := end.AddDate(0, 0, 1)
		end = &exclusive
	}
	var out []map[string]any
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT a.id,a.nickname,a.account_id,a.homepage,a.platform,a.followers,a.category,a.reporter,s.raw->>5 works,o.name org_name,i.created_at imported_at FROM accounts a JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id JOIN organizations o ON o.id=a.org_id WHERE a.status='READY' AND a.review_state='PENDING' AND ($1::bigint=0 OR a.org_id=$1) AND ($2='' OR a.nickname ILIKE '%'||$2||'%' OR a.account_id ILIKE '%'||$2||'%') AND ($3::timestamptz IS NULL OR i.created_at >= $3) AND ($4::timestamptz IS NULL OR i.created_at < $4) ORDER BY a.id LIMIT 50`, queryID(r, "org_id"), r.URL.Query().Get("q"), start, end)
		if e != nil {
			return e
		}
		out, e = records(rows)
		return e
	})
	if e != nil {
		return e
	}
	respond(w, 200, out)
	return nil
}
func reviewAccount(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() {
		return errForbidden
	}
	var in struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if e := decode(r, &in); e != nil {
		return e
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Decision != "APPROVED" && in.Decision != "REJECTED" {
		return invalid("请选择通过或驳回")
	}
	if utf8.RuneCountInString(in.Note) > 1000 {
		return invalid("审核意见最多1000字")
	}
	if in.Decision == "REJECTED" && in.Note == "" {
		return invalid("请填写驳回原因")
	}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		ctx := r.Context()
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811100)`); e != nil {
			return e
		}
		var org int64
		var state, review string
		if e := tx.QueryRow(ctx, `SELECT org_id,status,review_state FROM accounts WHERE id=$1 FOR UPDATE`, pathID(r)).Scan(&org, &state, &review); e != nil {
			return e
		}
		if state != "READY" || review != "PENDING" {
			return invalid("该账号已处理，请刷新待审列表")
		}
		if _, e := tx.Exec(ctx, `UPDATE accounts SET review_state=$2,status=CASE WHEN $2='REJECTED' THEN 'REJECTED' ELSE status END,reason=$3 WHERE id=$1`, pathID(r), in.Decision, in.Note); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO account_reviews(account_id,org_id,actor_id,decision,note) VALUES($1,$2,$3,$4,$5)`, pathID(r), org, u.ID, in.Decision, in.Note); e != nil {
			return e
		}
		if in.Decision == "REJECTED" {
			// Supplier keys are registered at import time. Release them when
			// terminal review rejects the account so it does not block a later
			// legitimate submission. Preserve any already-exported keys.
			if _, e := tx.Exec(ctx, `DELETE FROM dedup_keys WHERE source_row_id=(SELECT source_row_id FROM accounts WHERE id=$1) AND export_id IS NULL`, pathID(r)); e != nil {
				return e
			}
		}
		return audit(ctx, tx, u, "账号终审", map[string]any{"account_id": pathID(r), "decision": in.Decision, "note": in.Note})
	})
	if e != nil {
		return e
	}
	respond(w, 200, map[string]bool{"ok": true})
	return nil
}
func reviewLogs(w http.ResponseWriter, r *http.Request, u User) error {
	decision := r.URL.Query().Get("decision")
	if decision != "" && decision != "APPROVED" && decision != "REJECTED" {
		return invalid("无效的审核结果")
	}
	var out []map[string]any
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT l.id,a.nickname,a.account_id,o.name org_name,u.nickname reviewer,l.decision,l.note,l.created_at FROM account_reviews l JOIN accounts a ON a.id=l.account_id JOIN organizations o ON o.id=l.org_id JOIN users u ON u.id=l.actor_id WHERE ($1::bigint=0 OR l.id<$1) AND ($2='' OR a.nickname ILIKE '%'||$2||'%' OR a.account_id ILIKE '%'||$2||'%') AND ($3='' OR l.decision=$3) ORDER BY l.id DESC LIMIT 50`, queryID(r, "before"), r.URL.Query().Get("q"), decision)
		if e != nil {
			return e
		}
		out, e = records(rows)
		return e
	})
	if e != nil {
		return e
	}
	respond(w, 200, out)
	return nil
}

func reviewLogsDownload(w http.ResponseWriter, r *http.Request, u User) error {
	decision := r.URL.Query().Get("decision")
	if decision != "" && decision != "APPROVED" && decision != "REJECTED" {
		return invalid("无效的审核结果")
	}
	f := excelize.NewFile()
	defer f.Close()
	sw, e := f.NewStreamWriter("Sheet1")
	if e != nil {
		return e
	}
	if e = sw.SetRow("A1", []interface{}{"账号昵称", "账号 ID", "机构", "审核人", "审核结果", "审核意见", "审核时间"}); e != nil {
		return e
	}
	e = transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT a.nickname,a.account_id,o.name,u.nickname,l.decision,l.note,l.created_at FROM account_reviews l JOIN accounts a ON a.id=l.account_id JOIN organizations o ON o.id=l.org_id JOIN users u ON u.id=l.actor_id WHERE ($1='' OR l.decision=$1) ORDER BY l.id DESC`, decision)
		if e != nil {
			return e
		}
		defer rows.Close()
		n := 2
		for rows.Next() {
			var nickname, id, org, reviewer, result, note string
			var at time.Time
			if e = rows.Scan(&nickname, &id, &org, &reviewer, &result, &note, &at); e != nil {
				return e
			}
			if n > 1048576 {
				return invalid("记录超过单个工作表容量，请按审核结果筛选后下载")
			}
			if result == "APPROVED" {
				result = "通过"
			} else {
				result = "驳回"
			}
			cell, _ := excelize.CoordinatesToCellName(1, n)
			if e = sw.SetRow(cell, []interface{}{nickname, id, org, reviewer, result, note, at.In(time.FixedZone("Beijing", 8*3600)).Format("2006-01-02 15:04:05")}); e != nil {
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
