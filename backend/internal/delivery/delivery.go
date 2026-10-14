package delivery

import (
	"beike/internal/importjob"
	"beike/internal/platform"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/xuri/excelize/v2"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func accountsFilter(r *http.Request) (filter string, args []any, err error) {
	start, end, err := platform.ParseDayRange(r.URL.Query().Get("start_date"), r.URL.Query().Get("end_date"))
	if err != nil {
		return "", nil, err
	}
	var parts []string
	if status := r.URL.Query().Get("status"); status != "" {
		args = append(args, status)
		parts = append(parts, fmt.Sprintf(`a.status=$%d`, len(args)))
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		clause := fmt.Sprintf(`(a.nickname ILIKE $%d OR a.account_id ILIKE $%d OR a.homepage ILIKE $%d OR a.url_key ILIKE $%d OR a.reporter ILIKE $%d`, n, n, n, n, n)
		if _, key, normErr := importjob.NormalizeURL(q); normErr == nil {
			args = append(args, key)
			clause += fmt.Sprintf(` OR a.url_key=$%d`, len(args))
		}
		parts = append(parts, clause+")")
	}
	if orgID := platform.QueryID(r, "org_id"); orgID > 0 {
		args = append(args, orgID)
		parts = append(parts, fmt.Sprintf(`a.org_id=$%d`, len(args)))
	}
	if groupID := platform.QueryID(r, "group_id"); groupID > 0 {
		args = append(args, groupID)
		parts = append(parts, fmt.Sprintf(`a.group_id=$%d`, len(args)))
	}
	if reporter := strings.TrimSpace(r.URL.Query().Get("reporter")); reporter != "" {
		args = append(args, "%"+reporter+"%")
		parts = append(parts, fmt.Sprintf(`a.reporter ILIKE $%d`, len(args)))
	}
	timeCol := "i.created_at"
	switch r.URL.Query().Get("time_basis") {
	case "storage":
		timeCol = "a.created_at"
	case "distribute":
		timeCol = "a.distribute_time"
	}
	if start != nil {
		args = append(args, start)
		parts = append(parts, fmt.Sprintf(`%s >= $%d`, timeCol, len(args)))
	}
	if end != nil {
		args = append(args, end)
		parts = append(parts, fmt.Sprintf(`%s < $%d`, timeCol, len(args)))
	}
	filter = " WHERE true"
	if len(parts) > 0 {
		filter = " WHERE " + strings.Join(parts, " AND ")
	}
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
	case "beike_approved":
		filter += ` AND a.review_state='APPROVED'`
	case "customer_approved":
		filter += ` AND a.customer_audit_status='审核通过'`
	case "customer_rejected":
		filter += ` AND a.customer_audit_status='审核不通过'`
	case "customer_pending":
		filter += ` AND a.customer_audit_status='待审核'`
	case "customer_any":
		filter += ` AND a.customer_audit_status IN ('审核通过','审核不通过','待审核')`
	case "pending_distribution":
		filter += ` AND a.status='EXPORTED' AND a.distribute_time IS NULL`
	case "", "total":
	default:
		return "", nil, platform.Invalid("无效的审核状态")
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
	if platformName := strings.TrimSpace(r.URL.Query().Get("platform")); platformName != "" {
		args = append(args, platformName)
		filter += fmt.Sprintf(` AND btrim(a.platform)=$%d`, len(args))
	}
	if category := strings.TrimSpace(r.URL.Query().Get("category")); category != "" {
		args = append(args, category)
		filter += fmt.Sprintf(` AND btrim(a.category)=$%d`, len(args))
	}
	switch {
	case r.URL.Query().Get("customer_reject_blank") == "true":
		filter += ` AND ` + blankRejectReasonSQL()
	default:
		if reason := strings.TrimSpace(r.URL.Query().Get("customer_reject_reason")); reason != "" {
			args = append(args, reason)
			filter += fmt.Sprintf(` AND btrim(a.customer_reject_reason)=$%d`, len(args))
		}
	}
	return filter, args, nil
}

func accountsTotalKey(u platform.User, r *http.Request) string {
	q := r.URL.Query()
	q.Del("after")
	q.Del("limit")
	return fmt.Sprintf("accounts|%d|%t|%s", u.OrgID, u.Global(), q.Encode())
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

func Accounts(w http.ResponseWriter, r *http.Request, u platform.User) error {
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
	totalKey := accountsTotalKey(u, r)
	totalValue, e := platform.LoadOrCompute(totalKey, func() (any, error) {
		var n int64
		err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
			if _, err := tx.Exec(r.Context(), `SELECT set_config('statement_timeout','15000',true)`); err != nil {
				return err
			}
			countSQL := `SELECT count(*) FROM accounts a JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id` + filter
			if !strings.Contains(filter, "i.") && !strings.Contains(filter, "s.") {
				countSQL = `SELECT count(*) FROM accounts a` + filter
			}
			return tx.QueryRow(r.Context(), countSQL, args...).Scan(&n)
		})
		return n, err
	})
	if e != nil {
		return e
	}
	total = totalValue.(int64)
	e = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if _, e := tx.Exec(r.Context(), `SELECT set_config('statement_timeout','15000',true)`); e != nil {
			return e
		}
		listArgs := append(append([]any{}, args...), platform.QueryID(r, "after"), limit+1)
		afterN, limitN := len(args)+1, len(args)+2
		listSQL := fmt.Sprintf(`SELECT a.id,o.name org_name,a.platform,a.nickname,a.account_id,a.homepage,a.followers,a.category,a.reporter,COALESCE(g.name,'') group_name,s.raw->>5 works,a.status,a.review_state,a.reason,a.created_at,i.created_at imported_at,a.customer_level,a.customer_audit_status,a.distribute_time,a.customer_reject_reason,a.customer_note,a.customer_manual,a.customer_manual_at,a.distributed_at FROM accounts a JOIN organizations o ON o.id=a.org_id LEFT JOIN groups g ON g.id=a.group_id JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id%s AND a.id>$%d ORDER BY a.id LIMIT $%d`, filter, afterN, limitN)
		if !strings.Contains(filter, "i.") && !strings.Contains(filter, "s.") {
			listSQL = fmt.Sprintf(`SELECT a.id,o.name org_name,a.platform,a.nickname,a.account_id,a.homepage,a.followers,a.category,a.reporter,COALESCE(g.name,'') group_name,s.raw->>5 works,a.status,a.review_state,a.reason,a.created_at,i.created_at imported_at,a.customer_level,a.customer_audit_status,a.distribute_time,a.customer_reject_reason,a.customer_note,a.customer_manual,a.customer_manual_at,a.distributed_at FROM (SELECT a.id FROM accounts a%s AND a.id>$%d ORDER BY a.id LIMIT $%d) page JOIN accounts a ON a.id=page.id JOIN organizations o ON o.id=a.org_id LEFT JOIN groups g ON g.id=a.group_id JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id ORDER BY a.id`, filter, afterN, limitN)
		}
		rows, e := tx.Query(r.Context(), listSQL, listArgs...)
		if e != nil {
			return e
		}
		out, e = platform.Records(rows)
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
	platform.Respond(w, 200, map[string]any{"items": out, "total": total, "next": next})
	return nil
}

func AccountsDownload(w http.ResponseWriter, r *http.Request, u platform.User) error {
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
	orgHeader := "机构"
	if u.Global() && platform.MaskSupplierOrgs {
		orgHeader = "组号"
	}
	if err = sw.SetRow("A1", []any{"提报时间", "分发数据时间", orgHeader, "平台", "类目", "账号昵称", "账号 ID", "主页链接", "提报人", "分组", "内审状态", "内审意见", "客户审核", "账号等级", "客户原因", "备注"}); err != nil {
		return err
	}
	err = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		alias, e := platform.SupplierNameAliases(r.Context(), tx, u.Global())
		if e != nil {
			return e
		}
		rows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT o.name,a.platform,a.category,a.nickname,a.account_id,a.homepage,a.reporter,COALESCE(g.name,''),a.status,a.review_state,a.reason,a.created_at,a.distribute_time,a.customer_audit_status,a.customer_level,a.customer_reject_reason,a.customer_note FROM accounts a JOIN organizations o ON o.id=a.org_id LEFT JOIN groups g ON g.id=a.group_id JOIN source_rows s ON s.id=a.source_row_id JOIN imports i ON i.id=s.batch_id%s ORDER BY a.id`, filter), args...)
		if e != nil {
			return e
		}
		defer rows.Close()
		n := 2
		for rows.Next() {
			var orgName, plat, category, nickname, accountID, homepage, reporter, groupName, status, reviewState, reason, customerAudit, customerLevel, customerReject, customerNote string
			var createdAt time.Time
			var distributeAt *time.Time
			if e = rows.Scan(&orgName, &plat, &category, &nickname, &accountID, &homepage, &reporter, &groupName, &status, &reviewState, &reason, &createdAt, &distributeAt, &customerAudit, &customerLevel, &customerReject, &customerNote); e != nil {
				return e
			}
			if n > 1048576 {
				return platform.Invalid("记录超过单个工作表容量，请缩小筛选范围后下载")
			}
			level := customerLevel
			if level != "" {
				level += " 级"
			}
			if label, ok := alias[orgName]; ok {
				orgName = label
			}
			distributed := ""
			if distributeAt != nil {
				distributed = distributeAt.In(platform.Beijing).Format("2006-01-02 15:04:05")
			}
			cell, _ := excelize.CoordinatesToCellName(1, n)
			if e = sw.SetRow(cell, []any{
				createdAt.In(platform.Beijing).Format("2006-01-02 15:04:05"),
				distributed,
				orgName, plat, category, nickname, accountID, homepage, reporter, groupName,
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
func Dashboard(w http.ResponseWriter, r *http.Request, u platform.User) error {
	start, end, err := platform.ParseDayRange(r.URL.Query().Get("start_date"), r.URL.Query().Get("end_date"))
	if err != nil {
		return err
	}
	timeBasis := r.URL.Query().Get("time_basis")
	timeCol := "created_at"
	if timeBasis == "distribute" {
		timeCol = "distribute_time"
	}
	orgID := int64(0)
	if u.Global() {
		if id := platform.QueryID(r, "org_id"); id > 0 {
			orgID = id
		}
	}
	groupID := platform.QueryID(r, "group_id")
	reporter := strings.TrimSpace(r.URL.Query().Get("reporter"))
	cacheKey := fmt.Sprintf("dashboard|%d|%t|%s|%s|%s|%d|%d|%s", u.OrgID, u.Global(), r.URL.Query().Get("start_date"), r.URL.Query().Get("end_date"), timeBasis, orgID, groupID, reporter)
	value, e := platform.LoadOrCompute(cacheKey, func() (any, error) {
		result := map[string]any{}
		e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
			if _, e := tx.Exec(r.Context(), `SELECT set_config('statement_timeout','15000',true)`); e != nil {
				return e
			}
			var total, ready, rejected, exported, pending, distributed, customerApproved, customerRejected, customerPending, pendingDistribution int64
			accountTimeFilter := fmt.Sprintf(`($1::timestamptz IS NULL OR a.%s >= $1) AND ($2::timestamptz IS NULL OR a.%s < $2) AND ($3::bigint=0 OR a.org_id=$3) AND ($4::bigint=0 OR a.group_id=$4) AND ($5='' OR a.reporter ILIKE '%%' || $5 || '%%')`, timeCol, timeCol)
			accountArgs := []any{start, end, orgID, groupID, reporter}
			if e := tx.QueryRow(r.Context(), fmt.Sprintf(`SELECT count(*),count(*) FILTER(WHERE a.status='READY' AND a.review_state='APPROVED'),count(*) FILTER(WHERE a.status='REJECTED'),count(*) FILTER(WHERE a.status='EXPORTED'),count(*) FILTER(WHERE a.status='READY' AND a.review_state='PENDING'),count(*) FILTER(WHERE a.distribute_time IS NOT NULL),count(*) FILTER(WHERE a.customer_audit_status='审核通过'),count(*) FILTER(WHERE a.customer_audit_status='审核不通过'),count(*) FILTER(WHERE a.customer_audit_status='待审核'),count(*) FILTER(WHERE a.status='EXPORTED' AND a.distribute_time IS NULL) FROM accounts a WHERE %s`, accountTimeFilter), accountArgs...).Scan(&total, &ready, &rejected, &exported, &pending, &distributed, &customerApproved, &customerRejected, &customerPending, &pendingDistribution); e != nil {
				return e
			}
			result["pending"] = pending
			result["total"], result["ready"], result["rejected"], result["exported"] = total, ready, rejected, exported
			result["distributed"], result["customer_approved"], result["customer_rejected"], result["customer_pending"], result["pending_distribution"] = distributed, customerApproved, customerRejected, customerPending, pendingDistribution
			levelStats := map[string]int64{}
			approvedLevelStats := map[string]int64{}
			levelRows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT a.customer_level,count(*) FILTER (WHERE a.distribute_time IS NOT NULL),count(*) FILTER (WHERE a.customer_audit_status='审核通过') FROM accounts a WHERE a.customer_level<>'' AND %s GROUP BY a.customer_level ORDER BY a.customer_level`, accountTimeFilter), accountArgs...)
			if e != nil {
				return e
			}
			for levelRows.Next() {
				var level string
				var distributedCount, approvedCount int64
				if e = levelRows.Scan(&level, &distributedCount, &approvedCount); e != nil {
					levelRows.Close()
					return e
				}
				if distributedCount > 0 {
					levelStats[level] = distributedCount
				}
				if approvedCount > 0 {
					approvedLevelStats[level] = approvedCount
				}
			}
			e = levelRows.Err()
			levelRows.Close()
			if e != nil {
				return e
			}
			result["level_stats"] = levelStats
			result["approved_level_stats"] = approvedLevelStats
			var importDuplicate, importRejected int64
			if e := tx.QueryRow(r.Context(), `SELECT COALESCE(sum(duplicates),0)::bigint,COALESCE(sum(rejected),0)::bigint FROM imports WHERE kind='SUPPLIER' AND state='COMPLETED' AND ($1::timestamptz IS NULL OR created_at >= $1) AND ($2::timestamptz IS NULL OR created_at < $2) AND ($3::bigint=0 OR org_id=$3) AND ($4::bigint=0 OR group_id=$4)`, start, end, orgID, groupID).Scan(&importDuplicate, &importRejected); e != nil {
				return e
			}
			result["import_duplicate"], result["import_rejected"], result["import_failed"] = importDuplicate, importRejected, importDuplicate+importRejected
			orgAccountTime := fmt.Sprintf(`($3::timestamptz IS NULL OR a.%s >= $3) AND ($4::timestamptz IS NULL OR a.%s < $4) AND ($6::bigint=0 OR a.group_id=$6) AND ($7='' OR a.reporter ILIKE '%%' || $7 || '%%')`, timeCol, timeCol)
			rows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT o.name,COALESCE(agg.total,0) total,COALESCE(agg.pending,0) pending,COALESCE(agg.ready,0) ready,COALESCE(agg.exported,0) exported,COALESCE(agg.rejected,0) rejected,COALESCE(agg.distributed,0) distributed,COALESCE(agg.customer_approved,0) customer_approved,COALESCE(agg.customer_rejected,0) customer_rejected,COALESCE(agg.customer_pending,0) customer_pending,COALESCE(agg.pending_distribution,0) pending_distribution,COALESCE(agg.customer_sa,0) customer_sa,COALESCE(agg.level_s,0) level_s,COALESCE(agg.level_a,0) level_a,COALESCE(agg.level_b,0) level_b,COALESCE(agg.level_c,0) level_c,COALESCE(agg.level_d,0) level_d,COALESCE(imp.failed,0) import_failed FROM organizations o LEFT JOIN (SELECT a.org_id,count(*) total,count(*) FILTER(WHERE a.status='READY' AND a.review_state='PENDING') pending,count(*) FILTER(WHERE a.status='READY' AND a.review_state='APPROVED') ready,count(*) FILTER(WHERE a.status='EXPORTED') exported,count(*) FILTER(WHERE a.status='REJECTED') rejected,count(*) FILTER(WHERE a.distribute_time IS NOT NULL) distributed,count(*) FILTER(WHERE a.customer_audit_status='审核通过') customer_approved,count(*) FILTER(WHERE a.customer_audit_status='审核不通过') customer_rejected,count(*) FILTER(WHERE a.customer_audit_status='待审核') customer_pending,count(*) FILTER(WHERE a.status='EXPORTED' AND a.distribute_time IS NULL) pending_distribution,count(*) FILTER(WHERE a.customer_audit_status='审核通过' AND a.customer_level IN ('S','A')) customer_sa,count(*) FILTER(WHERE a.customer_audit_status='审核通过' AND a.customer_level='S') level_s,count(*) FILTER(WHERE a.customer_audit_status='审核通过' AND a.customer_level='A') level_a,count(*) FILTER(WHERE a.customer_audit_status='审核通过' AND a.customer_level='B') level_b,count(*) FILTER(WHERE a.customer_audit_status='审核通过' AND a.customer_level='C') level_c,count(*) FILTER(WHERE a.customer_audit_status='审核通过' AND a.customer_level='D') level_d FROM accounts a WHERE %s GROUP BY a.org_id) agg ON agg.org_id=o.id LEFT JOIN (SELECT org_id,(COALESCE(sum(duplicates),0)+COALESCE(sum(rejected),0))::bigint failed FROM imports WHERE kind='SUPPLIER' AND state='COMPLETED' AND ($3::timestamptz IS NULL OR created_at >= $3) AND ($4::timestamptz IS NULL OR created_at < $4) AND ($6::bigint=0 OR group_id=$6) GROUP BY org_id) imp ON imp.org_id=o.id WHERE o.kind='SUPPLIER' AND ($1 OR o.id=$2) AND ($5::bigint=0 OR o.id=$5) ORDER BY o.id`, orgAccountTime), u.Global(), u.OrgID, start, end, orgID, groupID, reporter)
			if e != nil {
				return e
			}
			result["organizations"], e = platform.Records(rows)
			if e != nil {
				return e
			}
			if !u.Global() {
				groupRows, e := tx.Query(r.Context(), fmt.Sprintf(`SELECT COALESCE(g.name,'未分组') name,count(a.id) total,count(a.id) FILTER(WHERE a.distribute_time IS NOT NULL) distributed,count(a.id) FILTER(WHERE a.customer_audit_status='审核通过') customer_approved,count(a.id) FILTER(WHERE a.customer_audit_status='审核不通过') customer_rejected,count(a.id) FILTER(WHERE a.customer_audit_status='待审核') customer_pending FROM accounts a LEFT JOIN groups g ON g.id=a.group_id WHERE %s GROUP BY g.id, COALESCE(g.name,'未分组') ORDER BY count(a.id) DESC, COALESCE(g.name,'未分组')`, accountTimeFilter), accountArgs...)
				if e != nil {
					return e
				}
				result["groups"], e = platform.Records(groupRows)
				if e != nil {
					return e
				}
			}
			peopleStart, peopleEnd := start, end
			if start == nil && end == nil {
				day := time.Now().In(platform.Beijing)
				begin := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, platform.Beijing)
				next := begin.AddDate(0, 0, 1)
				peopleStart, peopleEnd = &begin, &next
			}
			peopleTime := `a.reporter<>'' AND ($1::timestamptz IS NULL OR a.created_at >= $1) AND ($2::timestamptz IS NULL OR a.created_at < $2) AND ($3::bigint=0 OR a.org_id=$3)`
			var people, outputAccounts, maxOutput, orgNamedTotal int64
			if e := tx.QueryRow(r.Context(), fmt.Sprintf(`SELECT count(*) FILTER (WHERE NOT is_org), COALESCE(sum(n) FILTER (WHERE NOT is_org),0), COALESCE(max(n) FILTER (WHERE NOT is_org),0), COALESCE(sum(n) FILTER (WHERE is_org),0) FROM (SELECT count(*) n, (trim(a.reporter)=trim(o.name)) is_org FROM accounts a JOIN organizations o ON o.id=a.org_id WHERE %s GROUP BY a.org_id, a.reporter, (trim(a.reporter)=trim(o.name))) t`, peopleTime), peopleStart, peopleEnd, orgID).Scan(&people, &outputAccounts, &maxOutput, &orgNamedTotal); e != nil {
				return e
			}
			avgOutput := 0.0
			if people > 0 {
				avgOutput = math.Round(float64(outputAccounts)/float64(people)*10) / 10
			}
			result["people"], result["avg_output"], result["max_output"], result["org_named_total"] = people, avgOutput, maxOutput, orgNamedTotal
			makerSQL := fmt.Sprintf(`SELECT a.reporter, o.id org_id, o.name org_name, (trim(a.reporter)=trim(o.name)) is_org_reporter, string_agg(DISTINCT COALESCE(NULLIF(g.name,''),'未分组'), '、' ORDER BY COALESCE(NULLIF(g.name,''),'未分组')) group_names, count(*) total, count(*) FILTER(WHERE a.status='EXPORTED') exported, count(*) FILTER(WHERE a.distribute_time IS NOT NULL) distributed, count(*) FILTER(WHERE a.customer_audit_status='审核通过') customer_approved, count(*) FILTER(WHERE a.customer_audit_status='待审核') customer_pending, count(*) FILTER(WHERE a.customer_audit_status='审核不通过') customer_rejected FROM accounts a JOIN organizations o ON o.id=a.org_id LEFT JOIN groups g ON g.id=a.group_id WHERE %s GROUP BY a.org_id, o.id, o.name, a.reporter ORDER BY total DESC, a.reporter LIMIT 100`, peopleTime)
			makerRows, e := tx.Query(r.Context(), makerSQL, peopleStart, peopleEnd, orgID)
			if e != nil {
				return e
			}
			result["makers"], e = platform.Records(makerRows)
			if e != nil {
				return e
			}
			orgMakerSQL := fmt.Sprintf(`WITH maker_stats AS (SELECT a.org_id, o.name org_name, a.reporter, (trim(a.reporter)=trim(o.name)) is_org_reporter, count(*) total FROM accounts a JOIN organizations o ON o.id=a.org_id WHERE %s GROUP BY a.org_id, o.name, a.reporter) SELECT org_id, org_name, count(*) FILTER(WHERE NOT is_org_reporter) people, COALESCE(sum(total) FILTER(WHERE NOT is_org_reporter),0) personal_total, CASE WHEN count(*) FILTER(WHERE NOT is_org_reporter)>0 THEN round(COALESCE(sum(total) FILTER(WHERE NOT is_org_reporter),0)::numeric/count(*) FILTER(WHERE NOT is_org_reporter),1) ELSE 0 END avg_output, COALESCE(max(total) FILTER(WHERE NOT is_org_reporter),0) max_output, (array_agg(reporter ORDER BY total DESC) FILTER(WHERE NOT is_org_reporter))[1] top_reporter, COALESCE(sum(total) FILTER(WHERE is_org_reporter),0) org_named_total FROM maker_stats GROUP BY org_id, org_name HAVING COALESCE(sum(total),0)>0 ORDER BY personal_total DESC, org_name`, peopleTime)
			orgMakerRows, e := tx.Query(r.Context(), orgMakerSQL, peopleStart, peopleEnd, orgID)
			if e != nil {
				return e
			}
			result["org_makers"], e = platform.Records(orgMakerRows)
			if e != nil {
				return e
			}
			if u.Global() {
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
			if e = appendDashboardInsights(r.Context(), tx, result, timeCol, accountTimeFilter, accountArgs, start, end); e != nil {
				return e
			}
			return nil
		})
		return result, e
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, value)
	return nil
}
func Exports(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	out, e := platform.QueryRecords(r.Context(), u, `SELECT id,accepted,rejected,auto_confirm,note,created_at,batch_no,org_name,to_char(batch_day,'YYYY-MM-DD') batch_day FROM (SELECT id,accepted,rejected,auto_confirm,note,created_at,org_name,batch_day,row_number() OVER (PARTITION BY org_name,batch_day ORDER BY created_at,id) AS batch_no FROM (SELECT e.id,e.accepted,e.rejected,e.auto_confirm,e.note,e.created_at,COALESCE((SELECT string_agg(DISTINCT o.name,'、' ORDER BY o.name) FROM export_items ei JOIN accounts a ON a.id=ei.account_id JOIN organizations o ON o.id=a.org_id WHERE ei.export_id=e.id),'') AS org_name,(e.created_at AT TIME ZONE 'Asia/Shanghai')::date AS batch_day FROM exports e WHERE e.accepted>0) named) numbered ORDER BY id DESC LIMIT 100`)
	if e != nil {
		return e
	}
	platform.Respond(w, 200, out)
	return nil
}
func CreateExport(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	var in struct {
		Auto bool   `json:"auto_confirm"`
		Note string `json:"note"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > 40 || strings.ContainsAny(note, "\r\n\t") {
		return platform.Invalid("批次描述不超过40字")
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 150 {
		return platform.Invalid("缺少有效操作标识")
	}
	var id, accepted, rejected int64
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		ctx := r.Context()
		// 导入和终审共用这把锁。先限制等待时间，避免前端把锁等待看成网络超时。
		if _, e := tx.Exec(ctx, `SELECT set_config('lock_timeout','15s',true)`); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811100)`); e != nil {
			return e
		}
		var original bool
		var originalNote string
		e := tx.QueryRow(ctx, `SELECT id,accepted,rejected,auto_confirm,note FROM exports WHERE actor_id=$1 AND request_key=$2`, u.ID, key).Scan(&id, &accepted, &rejected, &original, &originalNote)
		if e == nil {
			if original != in.Auto || originalNote != note {
				return platform.Invalid("操作标识重复但导出参数不同")
			}
			return nil
		}
		if e != pgx.ErrNoRows {
			return e
		}
		if e = tx.QueryRow(ctx, `INSERT INTO exports(actor_id,request_key,auto_confirm,note) VALUES($1,$2,$3,$4) RETURNING id`, u.ID, key, in.Auto, note).Scan(&id); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT a.id,a.source_row_id,a.platform,a.nickname,a.account_id,a.homepage,a.url_key FROM accounts a WHERE a.status='READY' AND a.review_state='APPROVED' ORDER BY a.id FOR UPDATE OF a`)
		if e != nil {
			return e
		}
		type row struct {
			id, source              int64
			pl, nick, aid, url, key string
		}
		data := []row{}
		for rows.Next() {
			var v row
			if e = rows.Scan(&v.id, &v.source, &v.pl, &v.nick, &v.aid, &v.url, &v.key); e != nil {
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
		if e = sw.SetRow("A1", []any{"平台", "账号昵称", "账号id", "主页链接"}); e != nil {
			return e
		}
		// 集合化查重：先一次性找出命中库内查重键（其他来源记录占用）的行，
		// 再在内存里按账号顺序处理本批内部互相重复的行（先到先得）。
		ids, sources, pls, aids, urls := []int64{}, []int64{}, []string{}, []string{}, []string{}
		for _, v := range data {
			ids, sources, pls, aids, urls = append(ids, v.id), append(sources, v.source), append(pls, v.pl), append(aids, v.aid), append(urls, v.key)
		}
		// ID 与主页分开查找，才能命中 dedup_keys 主键 (platform, kind, key)。
		dupRows, e := tx.Query(ctx, `SELECT v.id FROM unnest($1::bigint[],$2::bigint[],$3::text[],$4::text[],$5::text[]) AS v(id,source,pl,aid,url) WHERE EXISTS(SELECT 1 FROM dedup_keys d WHERE d.platform=v.pl AND d.kind='ID' AND d.key=v.aid AND d.source_row_id<>v.source) OR EXISTS(SELECT 1 FROM dedup_keys d WHERE d.platform=v.pl AND d.kind='URL' AND d.key=v.url AND d.source_row_id<>v.source)`, ids, sources, pls, aids, urls)
		if e != nil {
			return e
		}
		storeDup := map[int64]bool{}
		for dupRows.Next() {
			var id int64
			if e = dupRows.Scan(&id); e != nil {
				dupRows.Close()
				return e
			}
			storeDup[id] = true
		}
		e = dupRows.Err()
		dupRows.Close()
		if e != nil {
			return e
		}
		batchOwner := map[string]int64{}
		var okRows []row
		var dupIDs, dupSources []int64
		for _, v := range data {
			idKey, urlKey := v.pl+"|ID|"+v.aid, v.pl+"|URL|"+v.key
			duplicate := storeDup[v.id]
			if !duplicate {
				for _, k := range []string{idKey, urlKey} {
					if owner, taken := batchOwner[k]; taken && owner != v.source {
						duplicate = true
					}
				}
			}
			if duplicate {
				dupIDs, dupSources = append(dupIDs, v.id), append(dupSources, v.source)
				continue
			}
			batchOwner[idKey], batchOwner[urlKey] = v.source, v.source
			okRows = append(okRows, v)
		}
		rejected = int64(len(dupIDs))
		accepted = int64(len(okRows))
		if len(dupIDs) > 0 {
			if _, e = tx.Exec(ctx, `UPDATE accounts SET status='REJECTED',reason='ID 或主页链接命中历史查重库 / 已交付批次' WHERE id=ANY($1)`, dupIDs); e != nil {
				return e
			}
			// 释放导入时登记的键，供应商在导出驳回后可以重新提报。
			if _, e = tx.Exec(ctx, `DELETE FROM dedup_keys WHERE source_row_id=ANY($1) AND export_id IS NULL`, dupSources); e != nil {
				return e
			}
		}
		if len(okRows) > 0 {
			okIDs, okSources, okPls, okIDKeys, okURLKeys := []int64{}, []int64{}, []string{}, []string{}, []string{}
			for n, v := range okRows {
				okIDs, okSources, okPls, okIDKeys, okURLKeys = append(okIDs, v.id), append(okSources, v.source), append(okPls, v.pl), append(okIDKeys, v.aid), append(okURLKeys, v.key)
				if e = sw.SetRow(fmt.Sprintf("A%d", n+2), []any{v.pl, v.nick, v.aid, v.url}); e != nil {
					return e
				}
			}
			tag, err := tx.Exec(ctx, `INSERT INTO dedup_keys(platform,kind,key,source_row_id,export_id,confirmed) SELECT k.pl,k.kind,k.key,k.source,$1,$2 FROM (SELECT pl,'ID' AS kind,key,source FROM unnest($3::text[],$4::text[],$5::bigint[]) AS a(pl,key,source) UNION ALL SELECT pl,'URL',key,source FROM unnest($3::text[],$6::text[],$5::bigint[]) AS b(pl,key,source)) k ON CONFLICT(platform,kind,key) DO UPDATE SET export_id=EXCLUDED.export_id,confirmed=EXCLUDED.confirmed WHERE dedup_keys.source_row_id=EXCLUDED.source_row_id`, id, in.Auto, okPls, okIDKeys, okSources, okURLKeys)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != int64(2*len(okRows)) {
				return errors.New("查重数据发生变化，请重试导出")
			}
			if _, e = tx.Exec(ctx, `UPDATE accounts SET status='EXPORTED' WHERE id=ANY($1)`, okIDs); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO export_items(export_id,account_id) SELECT $1,unnest($2::bigint[])`, id, okIDs); e != nil {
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
		if accepted == 0 {
			if _, e = tx.Exec(ctx, `DELETE FROM exports WHERE id=$1`, id); e != nil {
				return e
			}
			return nil
		}
		if _, e = tx.Exec(ctx, `UPDATE exports SET accepted=$2,rejected=$3,content=$4 WHERE id=$1`, id, accepted, rejected, bytes); e != nil {
			return e
		}
		return platform.Audit(ctx, tx, u, "客户导出", map[string]any{"export_id": id, "accepted": accepted, "rejected": rejected, "note": note})
	})
	if e != nil {
		return exportLockError(e)
	}
	platform.InvalidateReadCache()
	platform.Respond(w, 200, map[string]any{"id": id, "accepted": accepted, "rejected": rejected})
	return nil
}

func exportLockError(e error) error {
	var pg *pgconn.PgError
	if errors.As(e, &pg) && pg.Code == "55P03" {
		return platform.Invalid("导出正在等待其他入库或审核操作，请稍后重试")
	}
	return e
}
func ExportFile(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	var data []byte
	if e := platform.DB.QueryRow(r.Context(), `SELECT content FROM exports WHERE id=$1 AND accepted>0`, platform.PathID(r)).Scan(&data); e != nil {
		return e
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="accounts.xlsx"`)
	w.Write(data)
	return nil
}
func ConfirmExport(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		tag, e := tx.Exec(r.Context(), `UPDATE exports SET auto_confirm=true WHERE id=$1`, platform.PathID(r))
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		if _, e = tx.Exec(r.Context(), `UPDATE dedup_keys SET confirmed=true WHERE export_id=$1`, platform.PathID(r)); e != nil {
			return e
		}
		return platform.Audit(r.Context(), tx, u, "查重登记确认", map[string]any{"export_id": platform.PathID(r)})
	})
	if e != nil {
		return e
	}
	platform.InvalidateReadCache()
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}
func Rejections(w http.ResponseWriter, r *http.Request, u platform.User) error {
	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != "HISTORY" {
		return platform.Invalid("无效的导出类型")
	}
	if kind == "HISTORY" && !u.Global() {
		return platform.ErrForbidden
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
	e = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT o.name,i.filename,s.row_no,s.platform,s.nickname,CASE WHEN i.kind='HISTORY' THEN s.raw->>3 ELSE s.raw->>2 END,CASE WHEN i.kind='HISTORY' THEN s.raw->>2 ELSE s.raw->>3 END,COALESCE(NULLIF(a.reason,''),s.reason),CASE WHEN i.kind='SUPPLIER' THEN s.raw->>0 ELSE '' END,to_char(i.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),CASE WHEN i.kind='SUPPLIER' THEN s.raw->>4 ELSE '' END,CASE WHEN i.kind='SUPPLIER' THEN s.raw->>5 ELSE '' END,CASE WHEN i.kind='SUPPLIER' THEN s.category ELSE '' END,CASE WHEN i.kind='SUPPLIER' THEN s.reporter ELSE '' END FROM source_rows s JOIN imports i ON i.id=s.batch_id JOIN organizations o ON o.id=s.org_id LEFT JOIN accounts a ON a.source_row_id=s.id WHERE (s.outcome<>'ACCEPTED' OR a.status='REJECTED') AND ($1::bigint=0 OR i.id=$1) AND ($2='' OR i.kind=$2) ORDER BY s.id`, platform.QueryID(r, "batch_id"), kind)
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
		failed, e := tx.Query(r.Context(), `SELECT o.name,i.filename,0,'','','','',i.error,'',to_char(i.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),'','' FROM imports i JOIN organizations o ON o.id=i.org_id WHERE i.state='FAILED' AND ($1::bigint=0 OR i.id=$1) AND ($2='' OR i.kind=$2) ORDER BY i.id`, platform.QueryID(r, "batch_id"), kind)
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
func HistoryTemplate(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() || !u.CanImport {
		return platform.ErrForbidden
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
func HistoryValidDownload(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	f := excelize.NewFile()
	defer f.Close()
	sw, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		return err
	}
	if err = sw.SetRow("A1", []any{"平台", "账号昵称", "账号 ID", "主页链接", "导入批次", "导入时间"}); err != nil {
		return err
	}
	err = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT s.platform,s.nickname,s.account_id,s.homepage,i.filename,to_char(i.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') FROM source_rows s JOIN imports i ON i.id=s.batch_id WHERE i.state='COMPLETED' AND i.kind IN ('HISTORY','SUPPLIER') AND s.outcome='ACCEPTED' ORDER BY s.id`)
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
