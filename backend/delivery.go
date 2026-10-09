package main

import (
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func accountsFilter(r *http.Request) (filter string, args []any, err error) {
	var start, end *time.Time
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	for key, target := range map[string]**time.Time{"start_date": &start, "end_date": &end} {
		if value := r.URL.Query().Get(key); value != "" {
			parsed, parseErr := time.ParseInLocation("2006-01-02", value, zone)
			if parseErr != nil {
				return "", nil, invalid("导入日期格式应为 YYYY-MM-DD")
			}
			*target = &parsed
		}
	}
	if start != nil && end != nil && end.Before(*start) {
		return "", nil, invalid("结束日期不能早于开始日期")
	}
	if end != nil {
		exclusive := end.AddDate(0, 0, 1)
		end = &exclusive
	}
	args = []any{r.URL.Query().Get("status")}
	filter = ` WHERE ($1='' OR a.status=$1)`
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		filter += fmt.Sprintf(` AND (a.nickname ILIKE $%d OR a.account_id ILIKE $%d OR a.homepage ILIKE $%d OR a.url_key ILIKE $%d`, n, n, n, n)
		if _, key, normErr := normalizeURL(q); normErr == nil {
			args = append(args, key)
			filter += fmt.Sprintf(` OR a.url_key=$%d`, len(args))
		}
		filter += `)`
	}
	args = append(args, queryID(r, "org_id"), start, end)
	orgN, startN, endN := len(args)-2, len(args)-1, len(args)
	timeCol := "i.created_at"
	switch r.URL.Query().Get("time_basis") {
	case "storage":
		timeCol = "a.created_at"
	case "distribute":
		timeCol = "a.distribute_time"
	}
	filter += fmt.Sprintf(` AND ($%d::bigint=0 OR a.org_id=$%d) AND ($%d::timestamptz IS NULL OR %s >= $%d) AND ($%d::timestamptz IS NULL OR %s < $%d)`, orgN, orgN, startN, timeCol, startN, endN, timeCol, endN)
	if r.URL.Query().Get("pending_only") == "true" {
		filter += ` AND a.status='READY' AND a.review_state='PENDING'`
	}
	switch r.URL.Query().Get("review_filter") {
	case "pending":
		filter += ` AND a.status='READY' AND a.review_state='PENDING'`
	case "ready":
		filter += ` AND a.status='READY' AND a.review_state='APPROVED'`
	case "exported":
		filter += ` AND a.status='EXPORTED'`
	case "rejected":
		filter += ` AND a.status='REJECTED'`
	case "distributed":
		filter += ` AND a.distribute_time IS NOT NULL`
	case "customer_approved":
		filter += ` AND a.customer_audit_status='审核通过'`
	case "customer_rejected":
		filter += ` AND a.customer_audit_status='审核不通过'`
	case "pending_distribution":
		filter += ` AND a.status='EXPORTED' AND a.distribute_time IS NULL`
	case "", "total":
	default:
		return "", nil, invalid("无效的审核状态")
	}
	switch r.URL.Query().Get("customer_distributed") {
	case "true":
		filter += ` AND a.distribute_time IS NOT NULL`
	case "false":
		filter += ` AND a.distribute_time IS NULL`
	}
	if customerStatus := strings.TrimSpace(r.URL.Query().Get("customer_audit_status")); customerStatus != "" {
		args = append(args, customerStatus)
		filter += fmt.Sprintf(` AND a.customer_audit_status=$%d`, len(args))
	}
	if customerLevel := strings.TrimSpace(r.URL.Query().Get("customer_level")); customerLevel != "" {
		args = append(args, customerLevel)
		filter += fmt.Sprintf(` AND a.customer_level=$%d`, len(args))
	}
	return filter, args, nil
}

func accountStateLabel(status, reviewState string) string {
	switch {
	case status == "EXPORTED":
		return "已导出"
	case status == "REJECTED":
		return "未通过"
	case reviewState == "APPROVED":
		return "待导出"
	default:
		return "待终审"
	}
}

func accounts(w http.ResponseWriter, r *http.Request, u User) error {
	var out []map[string]any
	var total int64
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit != 12 && limit != 24 && limit != 48 && limit != 100 {
		limit = 100
	}
	filter, args, err := accountsFilter(r)
	if err != nil {
		return err
	}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		if e := tx.QueryRow(r.Context(), `SELECT count(*) FROM accounts a JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id`+filter, args...).Scan(&total); e != nil {
			return e
		}
		listArgs := append(append([]any{}, args...), queryID(r, "after"), limit+1)
		rows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT a.id,o.name org_name,a.platform,a.nickname,a.account_id,a.homepage,a.followers,a.category,a.reporter,s.raw->>5 works,a.status,a.review_state,a.reason,a.created_at,i.created_at imported_at,a.customer_level,a.customer_audit_status,a.distribute_time,a.customer_reject_reason,a.customer_note,a.distributed_at FROM accounts a JOIN organizations o ON o.id=a.org_id JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id%s AND a.id>$%d ORDER BY a.id LIMIT $%d`, filter, len(args)+1, len(args)+2), listArgs...)
		if e != nil {
			return e
		}
		out, e = records(rows)
		return e
	})
	if e != nil {
		return e
	}
	next := int64(0)
	if len(out) > limit {
		out = out[:limit]
		next = out[limit-1]["id"].(int64)
	}
	respond(w, 200, map[string]any{"items": out, "total": total, "next": next})
	return nil
}

func accountsDownload(w http.ResponseWriter, r *http.Request, u User) error {
	filter, args, err := accountsFilter(r)
	if err != nil {
		return err
	}
	f := excelize.NewFile()
	defer f.Close()
	sw, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		return err
	}
	if err = sw.SetRow("A1", []any{"入库时间", "机构", "平台", "类目", "账号名称", "ID", "主页链接", "提报人", "内审状态", "内审意见", "客户审核", "账号等级", "客户原因", "备注"}); err != nil {
		return err
	}
	zone := time.FixedZone("Asia/Shanghai", 8*3600)
	err = transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT o.name,a.platform,a.category,a.nickname,a.account_id,a.homepage,a.reporter,a.status,a.review_state,a.reason,a.created_at,a.customer_audit_status,a.customer_level,a.customer_reject_reason,a.customer_note FROM accounts a JOIN organizations o ON o.id=a.org_id JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id%s ORDER BY a.id`, filter), args...)
		if e != nil {
			return e
		}
		defer rows.Close()
		n := 2
		for rows.Next() {
			var orgName, platform, category, nickname, accountID, homepage, reporter, status, reviewState, reason, customerAudit, customerLevel, customerReject, customerNote string
			var createdAt time.Time
			if e = rows.Scan(&orgName, &platform, &category, &nickname, &accountID, &homepage, &reporter, &status, &reviewState, &reason, &createdAt, &customerAudit, &customerLevel, &customerReject, &customerNote); e != nil {
				return e
			}
			if n > 1048576 {
				return invalid("记录超过单个工作表容量，请缩小筛选范围后下载")
			}
			level := customerLevel
			if level != "" {
				level += " 级"
			}
			cell, _ := excelize.CoordinatesToCellName(1, n)
			if e = sw.SetRow(cell, []any{
				createdAt.In(zone).Format("2006-01-02 15:04:05"),
				orgName, platform, category, nickname, accountID, homepage, reporter,
				accountStateLabel(status, reviewState), reason, customerAudit, level, customerReject, customerNote,
			}); e != nil {
				return e
			}
			n++
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	if err = sw.Flush(); err != nil {
		return err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="数据明细.xlsx"`)
	_, err = w.Write(buf.Bytes())
	return err
}
func dashboard(w http.ResponseWriter, r *http.Request, u User) error {
	var start, end *time.Time
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	for key, target := range map[string]**time.Time{"start_date": &start, "end_date": &end} {
		if value := r.URL.Query().Get(key); value != "" {
			parsed, err := time.ParseInLocation("2006-01-02", value, zone)
			if err != nil {
				return invalid("导入日期格式应为 YYYY-MM-DD")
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
	timeBasis := r.URL.Query().Get("time_basis")
	timeCol := "created_at"
	if timeBasis == "distribute" {
		timeCol = "distribute_time"
	}
	result := map[string]any{}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		var total, ready, rejected, exported, pending, distributed, customerApproved, customerRejected, pendingDistribution int64
		accountTimeFilter := fmt.Sprintf(`($1::timestamptz IS NULL OR %s >= $1) AND ($2::timestamptz IS NULL OR %s < $2)`, timeCol, timeCol)
		if e := tx.QueryRow(r.Context(), fmt.Sprintf(`SELECT count(*),count(*) FILTER(WHERE status='READY' AND review_state='APPROVED'),count(*) FILTER(WHERE status='REJECTED'),count(*) FILTER(WHERE status='EXPORTED'),count(*) FILTER(WHERE status='READY' AND review_state='PENDING'),count(*) FILTER(WHERE distribute_time IS NOT NULL),count(*) FILTER(WHERE customer_audit_status='审核通过'),count(*) FILTER(WHERE customer_audit_status='审核不通过'),count(*) FILTER(WHERE status='EXPORTED' AND distribute_time IS NULL) FROM accounts WHERE %s`, accountTimeFilter), start, end).Scan(&total, &ready, &rejected, &exported, &pending, &distributed, &customerApproved, &customerRejected, &pendingDistribution); e != nil {
			return e
		}
		result["pending"] = pending
		result["total"], result["ready"], result["rejected"], result["exported"] = total, ready, rejected, exported
		result["distributed"], result["customer_approved"], result["customer_rejected"], result["pending_distribution"] = distributed, customerApproved, customerRejected, pendingDistribution
		levelStats := map[string]int64{}
		levelRows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT customer_level,count(*) FROM accounts WHERE customer_level<>'' AND distribute_time IS NOT NULL AND %s GROUP BY customer_level ORDER BY customer_level`, accountTimeFilter), start, end)
		if e != nil {
			return e
		}
		for levelRows.Next() {
			var level string
			var count int64
			if e = levelRows.Scan(&level, &count); e != nil {
				return e
			}
			levelStats[level] = count
		}
		levelRows.Close()
		result["level_stats"] = levelStats
		approvedLevelStats := map[string]int64{}
		approvedRows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT customer_level,count(*) FROM accounts WHERE customer_level<>'' AND customer_audit_status='审核通过' AND %s GROUP BY customer_level ORDER BY customer_level`, accountTimeFilter), start, end)
		if e != nil {
			return e
		}
		for approvedRows.Next() {
			var level string
			var count int64
			if e = approvedRows.Scan(&level, &count); e != nil {
				return e
			}
			approvedLevelStats[level] = count
		}
		approvedRows.Close()
		result["approved_level_stats"] = approvedLevelStats
		var importDuplicate, importRejected int64
		if e := tx.QueryRow(r.Context(), `SELECT COALESCE(sum(duplicates),0)::bigint,COALESCE(sum(rejected),0)::bigint FROM imports WHERE kind='SUPPLIER' AND state='COMPLETED' AND ($1::timestamptz IS NULL OR created_at >= $1) AND ($2::timestamptz IS NULL OR created_at < $2)`, start, end).Scan(&importDuplicate, &importRejected); e != nil {
			return e
		}
		result["import_duplicate"], result["import_rejected"], result["import_failed"] = importDuplicate, importRejected, importDuplicate+importRejected
		orgAccountTime := fmt.Sprintf(`($3::timestamptz IS NULL OR a.%s >= $3) AND ($4::timestamptz IS NULL OR a.%s < $4)`, timeCol, timeCol)
		rows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT o.name,count(a.id) total,count(a.id) FILTER(WHERE a.status='READY' AND a.review_state='PENDING') pending,count(a.id) FILTER(WHERE a.status='READY' AND a.review_state='APPROVED') ready,count(a.id) FILTER(WHERE a.status='EXPORTED') exported,count(a.id) FILTER(WHERE a.status='REJECTED') rejected,count(a.id) FILTER(WHERE a.distribute_time IS NOT NULL) distributed,count(a.id) FILTER(WHERE a.customer_audit_status='审核通过') customer_approved,count(a.id) FILTER(WHERE a.customer_audit_status='审核不通过') customer_rejected,count(a.id) FILTER(WHERE a.status='EXPORTED' AND a.distribute_time IS NULL) pending_distribution,COALESCE((SELECT (sum(i.duplicates)+sum(i.rejected))::bigint FROM imports i WHERE i.org_id=o.id AND i.kind='SUPPLIER' AND i.state='COMPLETED' AND ($3::timestamptz IS NULL OR i.created_at >= $3) AND ($4::timestamptz IS NULL OR i.created_at < $4)),0) import_failed FROM organizations o LEFT JOIN accounts a ON a.org_id=o.id AND %s WHERE o.kind='SUPPLIER' AND ($1 OR o.id=$2) GROUP BY o.id ORDER BY o.id`, orgAccountTime), u.global(), u.OrgID, start, end)
		if e != nil {
			return e
		}
		result["organizations"], e = records(rows)
		if e != nil {
			return e
		}
		if u.global() {
			var keys int64
			if e = tx.QueryRow(r.Context(), `SELECT count(*) FROM dedup_keys`).Scan(&keys); e != nil {
				return e
			}
			var ht, ha, hd, hr int64
			if e = tx.QueryRow(r.Context(), `SELECT COALESCE(sum(total),0),COALESCE(sum(accepted),0),COALESCE(sum(duplicates),0),COALESCE(sum(rejected),0) FROM imports WHERE state='COMPLETED' AND kind IN ('HISTORY','SUPPLIER') AND ($1::timestamptz IS NULL OR created_at >= $1) AND ($2::timestamptz IS NULL OR created_at < $2)`, start, end).Scan(&ht, &ha, &hd, &hr); e != nil {
				return e
			}
			result["history_keys"], result["history_rows"] = keys, ht
			result["history"] = map[string]int64{"total": ht, "accepted": ha, "duplicate": hd, "rejected": hr}

		}
		return nil
	})
	if e != nil {
		return e
	}
	respond(w, 200, result)
	return nil
}
func exports(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() {
		return errForbidden
	}
	rows, e := db.Query(r.Context(), `SELECT id,accepted,rejected,auto_confirm,created_at FROM exports ORDER BY id DESC LIMIT 100`)
	if e != nil {
		return e
	}
	out, e := records(rows)
	if e != nil {
		return e
	}
	respond(w, 200, out)
	return nil
}
func createExport(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() {
		return errForbidden
	}
	var in struct {
		Auto bool `json:"auto_confirm"`
	}
	if e := decode(r, &in); e != nil {
		return e
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 150 {
		return invalid("缺少有效操作标识")
	}
	var id, accepted, rejected int64
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		ctx := r.Context()
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811100)`); e != nil {
			return e
		}
		var original bool
		e := tx.QueryRow(ctx, `SELECT id,accepted,rejected,auto_confirm FROM exports WHERE actor_id=$1 AND request_key=$2`, u.ID, key).Scan(&id, &accepted, &rejected, &original)
		if e == nil {
			if original != in.Auto {
				return invalid("操作标识重复但导出参数不同")
			}
			return nil
		}
		if e != pgx.ErrNoRows {
			return e
		}
		if e = tx.QueryRow(ctx, `INSERT INTO exports(actor_id,request_key,auto_confirm) VALUES($1,$2,$3) RETURNING id`, u.ID, key, in.Auto).Scan(&id); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT a.id,a.source_row_id,a.platform,a.nickname,a.account_id,a.homepage,a.url_key,o.name FROM accounts a JOIN organizations o ON o.id=a.org_id WHERE a.status='READY' AND a.review_state='APPROVED' ORDER BY a.id LIMIT 5000 FOR UPDATE OF a`)
		if e != nil {
			return e
		}
		type row struct {
			id, source                   int64
			pl, nick, aid, url, key, org string
		}
		data := []row{}
		for rows.Next() {
			var v row
			if e = rows.Scan(&v.id, &v.source, &v.pl, &v.nick, &v.aid, &v.url, &v.key, &v.org); e != nil {
				rows.Close()
				return e
			}
			data = append(data, v)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		f := excelize.NewFile()
		defer f.Close()
		f.SetSheetName("Sheet1", "工作表1")
		if e = f.SetSheetDimension("工作表1", ""); e != nil {
			return e
		}
		sw, e := f.NewStreamWriter("工作表1")
		if e != nil {
			return e
		}
		if e = sw.SetRow("A1", []any{"平台", "账号昵称", " 账号id", " 主页链接", "机构"}); e != nil {
			return e
		}
		for _, v := range data {
			var duplicate bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dedup_keys WHERE platform=$1 AND source_row_id<>$4 AND ((kind='ID' AND key=$2) OR(kind='URL' AND key=$3)))`, v.pl, v.aid, v.key, v.source).Scan(&duplicate); e != nil {
				return e
			}
			if duplicate {
				if _, e = tx.Exec(ctx, `UPDATE accounts SET status='REJECTED',reason='ID 或主页链接命中历史查重库 / 已交付批次' WHERE id=$1`, v.id); e != nil {
					return e
				}
				// Release import-time keys so the supplier can resubmit after export-time rejection.
				if _, e = tx.Exec(ctx, `DELETE FROM dedup_keys WHERE source_row_id=$1 AND export_id IS NULL`, v.source); e != nil {
					return e
				}
				rejected++
				continue
			}
			for i, k := range []string{v.aid, v.key} {
				tag, err := tx.Exec(ctx, `INSERT INTO dedup_keys(platform,kind,key,source_row_id,export_id,confirmed) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(platform,kind,key) DO UPDATE SET export_id=EXCLUDED.export_id,confirmed=EXCLUDED.confirmed WHERE dedup_keys.source_row_id=EXCLUDED.source_row_id`, v.pl, []string{"ID", "URL"}[i], k, v.source, id, in.Auto)
				if err != nil {
					return err
				}
				if tag.RowsAffected() == 0 {
					return errors.New("查重数据发生变化，请重试导出")
				}
			}
			accepted++
			if e = sw.SetRow(fmt.Sprintf("A%d", accepted+1), []any{v.pl, v.nick, v.aid, v.url, v.org}); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `UPDATE accounts SET status='EXPORTED' WHERE id=$1`, v.id); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO export_items(export_id,account_id) VALUES($1,$2)`, id, v.id); e != nil {
				return e
			}
		}
		if e = sw.Flush(); e != nil {
			return e
		}
		var bytes []byte
		if accepted > 0 {
			b, e := f.WriteToBuffer()
			if e != nil {
				return e
			}
			bytes = b.Bytes()
		}
		if _, e = tx.Exec(ctx, `UPDATE exports SET accepted=$2,rejected=$3,content=$4 WHERE id=$1`, id, accepted, rejected, bytes); e != nil {
			return e
		}
		return audit(ctx, tx, u, "客户导出", map[string]any{"export_id": id, "accepted": accepted, "rejected": rejected})
	})
	if e != nil {
		return e
	}
	respond(w, 200, map[string]any{"id": id, "accepted": accepted, "rejected": rejected})
	return nil
}
func exportFile(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() {
		return errForbidden
	}
	var data []byte
	if e := db.QueryRow(r.Context(), `SELECT content FROM exports WHERE id=$1 AND accepted>0`, pathID(r)).Scan(&data); e != nil {
		return e
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="accounts.xlsx"`)
	w.Write(data)
	return nil
}
func confirmExport(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() {
		return errForbidden
	}
	e := transaction(r.Context(), u, func(tx pgx.Tx) error {
		tag, e := tx.Exec(r.Context(), `UPDATE exports SET auto_confirm=true WHERE id=$1`, pathID(r))
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		if _, e = tx.Exec(r.Context(), `UPDATE dedup_keys SET confirmed=true WHERE export_id=$1`, pathID(r)); e != nil {
			return e
		}
		return audit(r.Context(), tx, u, "查重登记确认", map[string]any{"export_id": pathID(r)})
	})
	if e != nil {
		return e
	}
	respond(w, 200, map[string]bool{"ok": true})
	return nil
}
func rejections(w http.ResponseWriter, r *http.Request, u User) error {
	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != "HISTORY" {
		return invalid("无效的导出类型")
	}
	if kind == "HISTORY" && !u.global() {
		return errForbidden
	}
	f := excelize.NewFile()
	defer f.Close()
	if e := f.SetSheetDimension("Sheet1", ""); e != nil {
		return e
	}
	sw, e := f.NewStreamWriter("Sheet1")
	if e != nil {
		return e
	}
	if e = sw.SetRow("A1", []any{"来源机构", "原文件", "原始行号", "平台", "账号昵称", "账号ID原值", "主页链接原值", "失败原因", "原提报日期", "系统提报时间（北京时间）", "粉丝量原值", "作品数原值", "类目", "提报人"}); e != nil {
		return e
	}
	e = transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT o.name,i.filename,s.row_no,s.platform,s.nickname,CASE WHEN i.kind='HISTORY' THEN s.raw->>3 ELSE s.raw->>2 END,CASE WHEN i.kind='HISTORY' THEN s.raw->>2 ELSE s.raw->>3 END,COALESCE(NULLIF(a.reason,''),s.reason),CASE WHEN i.kind='SUPPLIER' THEN s.raw->>0 ELSE '' END,to_char(i.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),CASE WHEN i.kind='SUPPLIER' THEN s.raw->>4 ELSE '' END,CASE WHEN i.kind='SUPPLIER' THEN s.raw->>5 ELSE '' END,CASE WHEN i.kind='SUPPLIER' THEN s.category ELSE '' END,CASE WHEN i.kind='SUPPLIER' THEN s.reporter ELSE '' END FROM source_rows s JOIN imports i ON i.id=s.batch_id JOIN organizations o ON o.id=s.org_id LEFT JOIN accounts a ON a.source_row_id=s.id WHERE (s.outcome<>'ACCEPTED' OR a.status='REJECTED') AND ($1::bigint=0 OR i.id=$1) AND ($2='' OR i.kind=$2) ORDER BY s.id`, queryID(r, "batch_id"), kind)
		if e != nil {
			return e
		}
		defer rows.Close()
		n := 2
		for rows.Next() {
			v, e := rows.Values()
			if e != nil {
				return e
			}
			if e = sw.SetRow(fmt.Sprintf("A%d", n), v); e != nil {
				return e
			}
			n++
		}
		if e = rows.Err(); e != nil {
			return e
		}
		rows.Close()
		failed, e := tx.Query(r.Context(), `SELECT o.name,i.filename,0,'','','','',i.error,'',to_char(i.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),'','' FROM imports i JOIN organizations o ON o.id=i.org_id WHERE i.state='FAILED' AND ($1::bigint=0 OR i.id=$1) AND ($2='' OR i.kind=$2) ORDER BY i.id`, queryID(r, "batch_id"), kind)
		if e != nil {
			return e
		}
		defer failed.Close()
		for failed.Next() {
			v, e := failed.Values()
			if e != nil {
				return e
			}
			if e = sw.SetRow(fmt.Sprintf("A%d", n), v); e != nil {
				return e
			}
			n++
		}
		return failed.Err()
	})
	if e != nil {
		return e
	}
	if e = sw.Flush(); e != nil {
		return e
	}
	b, e := f.WriteToBuffer()
	if e != nil {
		return e
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="rejections.xlsx"`)
	w.Write(b.Bytes())
	return nil
}

// historyTemplate contains headers only, never existing account data.
func historyTemplate(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() || !u.CanImport {
		return errForbidden
	}
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetRow("Sheet1", "A1", &[]string{"平台", "账号昵称", "主页链接", "id"}); err != nil {
		return err
	}
	style, err := f.NewStyle(&excelize.Style{NumFmt: 49})
	if err != nil {
		return err
	}
	if err = f.SetColStyle("Sheet1", "A:D", style); err != nil {
		return err
	}
	if err = f.SetColWidth("Sheet1", "A", "B", 22); err != nil {
		return err
	}
	if err = f.SetColWidth("Sheet1", "C", "C", 65); err != nil {
		return err
	}
	if err = f.SetColWidth("Sheet1", "D", "D", 30); err != nil {
		return err
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="history-template.xlsx"`)
	_, err = w.Write(b.Bytes())
	return err
}

// Read-only download: does not register a customer export or change account status.
func historyValidDownload(w http.ResponseWriter, r *http.Request, u User) error {
	if !u.global() {
		return errForbidden
	}
	f := excelize.NewFile()
	defer f.Close()
	sw, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		return err
	}
	if err = sw.SetRow("A1", []any{"平台", "账号昵称", "主页链接", "id"}); err != nil {
		return err
	}
	err = transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT s.platform,s.nickname,s.homepage,s.account_id FROM source_rows s JOIN imports i ON i.id=s.batch_id WHERE i.state='COMPLETED' AND i.kind IN ('HISTORY','SUPPLIER') AND s.outcome='ACCEPTED' ORDER BY s.id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 2
		for rows.Next() {
			values, err := rows.Values()
			if err != nil {
				return err
			}
			if err = sw.SetRow(fmt.Sprintf("A%d", n), values); err != nil {
				return err
			}
			n++
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	if err = sw.Flush(); err != nil {
		return err
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="history-valid.xlsx"`)
	_, err = w.Write(b.Bytes())
	return err
}
