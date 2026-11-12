package delivery

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"beike/internal/platform"

	"github.com/jackc/pgx/v5"
)

// 评级表里用这些占位表示没有填写驳回原因。
var blankRejectReasons = []string{"", "-", "—", "--", "无", "暂无"}

func blankRejectReasonSQL() string {
	quoted := make([]string, len(blankRejectReasons))
	for i, item := range blankRejectReasons {
		quoted[i] = "'" + strings.ReplaceAll(item, "'", "''") + "'"
	}
	return "btrim(a.customer_reject_reason) IN (" + strings.Join(quoted, ",") + ")"
}

// dashboardTrendBounds 决定趋势图的分桶。未选日期时只展示近 30 天；跨度超过 90 天按周。
// bounded 为真时 from/to 是可补齐空档的闭开区间。
func dashboardTrendBounds(start, end *time.Time, now time.Time) (from, to time.Time, bucket string, bounded bool) {
	bucket = "day"
	if start == nil && end == nil {
		day := now.In(platform.Beijing)
		begin := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, platform.Beijing).AddDate(0, 0, -29)
		next := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, platform.Beijing).AddDate(0, 0, 1)
		return begin, next, "day", true
	}
	if start != nil && end != nil {
		if end.Sub(*start) > 90*24*time.Hour {
			bucket = "week"
		}
		return *start, *end, bucket, true
	}
	return time.Time{}, time.Time{}, bucket, false
}

// truncateTrendBucket 对齐到北京时间当天或当周周一，与 PostgreSQL date_trunc('week') 一致。
func truncateTrendBucket(t time.Time, bucket string) time.Time {
	local := t.In(platform.Beijing)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, platform.Beijing)
	if bucket != "week" {
		return day
	}
	offset := (int(day.Weekday()) + 6) % 7
	return day.AddDate(0, 0, -offset)
}

func fillTrend(rows []map[string]any, from, to time.Time, bucket string) []map[string]any {
	index := map[string]map[string]any{}
	for _, row := range rows {
		index[fmt.Sprint(row["bucket"])] = row
	}
	out := []map[string]any{}
	cursor := truncateTrendBucket(from, bucket)
	end := to.In(platform.Beijing)
	for cursor.Before(end) && len(out) < 400 {
		key := cursor.Format("2006-01-02")
		if row, ok := index[key]; ok {
			out = append(out, row)
		} else {
			out = append(out, map[string]any{
				"bucket":            key,
				"total":             int64(0),
				"exported":          int64(0),
				"distributed":       int64(0),
				"customer_approved": int64(0),
				"customer_rejected": int64(0),
			})
		}
		if bucket == "week" {
			cursor = cursor.AddDate(0, 0, 7)
		} else {
			cursor = cursor.AddDate(0, 0, 1)
		}
	}
	return out
}

func appendDashboardInsights(ctx context.Context, tx pgx.Tx, result map[string]any, timeCol, accountTimeFilter string, accountArgs []any, start, end *time.Time) error {
	if timeCol != "created_at" && timeCol != "distribute_time" {
		return platform.Invalid("无效的时间维度")
	}
	from, to, bucket, bounded := dashboardTrendBounds(start, end, time.Now())
	var extraStart, extraEnd *time.Time
	if start == nil && end == nil {
		extraStart, extraEnd = &from, &to
	}
	trendArgs := make([]any, 0, len(accountArgs)+2)
	trendArgs = append(trendArgs, accountArgs...)
	trendArgs = append(trendArgs, extraStart, extraEnd)
	trendSQL := fmt.Sprintf(`SELECT to_char(date_trunc('%s', a.%s AT TIME ZONE 'Asia/Shanghai'), 'YYYY-MM-DD') AS bucket,
count(*)::bigint AS total,
count(*) FILTER (WHERE a.status='EXPORTED')::bigint AS exported,
count(*) FILTER (WHERE a.distribute_time IS NOT NULL)::bigint AS distributed,
count(*) FILTER (WHERE a.customer_audit_status='审核通过')::bigint AS customer_approved,
count(*) FILTER (WHERE a.customer_audit_status='审核不通过')::bigint AS customer_rejected
FROM accounts a
WHERE %s AND ($6::timestamptz IS NULL OR a.%s >= $6) AND ($7::timestamptz IS NULL OR a.%s < $7)
GROUP BY 1 ORDER BY 1`, bucket, timeCol, accountTimeFilter, timeCol, timeCol)
	trendRows, err := tx.Query(ctx, trendSQL, trendArgs...)
	if err != nil {
		return err
	}
	trends, err := platform.Records(trendRows)
	if err != nil {
		return err
	}
	if bounded {
		trends = fillTrend(trends, from, to, bucket)
		result["trend_from"] = from.In(platform.Beijing).Format("2006-01-02")
		result["trend_to"] = to.In(platform.Beijing).AddDate(0, 0, -1).Format("2006-01-02")
	}
	result["daily_trend"] = trends
	result["trend_bucket"] = bucket

	var blankCount int64
	blankSQL := fmt.Sprintf(`SELECT count(*)::bigint FROM accounts a WHERE a.customer_audit_status='审核不通过' AND %s AND %s`, blankRejectReasonSQL(), accountTimeFilter)
	if err = tx.QueryRow(ctx, blankSQL, accountArgs...).Scan(&blankCount); err != nil {
		return err
	}
	result["reject_reason_blank"] = blankCount
	reasonSQL := fmt.Sprintf(`SELECT btrim(a.customer_reject_reason) AS reason, count(*)::bigint AS total
FROM accounts a
WHERE a.customer_audit_status='审核不通过' AND NOT (%s) AND %s
GROUP BY 1 ORDER BY total DESC, reason LIMIT 10`, blankRejectReasonSQL(), accountTimeFilter)
	reasonRows, err := tx.Query(ctx, reasonSQL, accountArgs...)
	if err != nil {
		return err
	}
	result["reject_reasons"], err = platform.Records(reasonRows)
	if err != nil {
		return err
	}

	platformSQL := fmt.Sprintf(`SELECT btrim(a.platform) AS platform,
count(*)::bigint AS total,
count(*) FILTER (WHERE a.customer_audit_status='审核通过')::bigint AS customer_approved,
count(*) FILTER (WHERE a.distribute_time IS NOT NULL)::bigint AS distributed
FROM accounts a WHERE %s GROUP BY 1 ORDER BY total DESC, platform`, accountTimeFilter)
	platformRows, err := tx.Query(ctx, platformSQL, accountArgs...)
	if err != nil {
		return err
	}
	result["platform_stats"], err = platform.Records(platformRows)
	if err != nil {
		return err
	}

	categorySQL := fmt.Sprintf(`SELECT CASE WHEN btrim(a.category)='' THEN '' ELSE btrim(a.category) END AS category,
count(*)::bigint AS total,
count(*) FILTER (WHERE a.customer_audit_status='审核通过')::bigint AS customer_approved
FROM accounts a WHERE %s GROUP BY 1 ORDER BY total DESC, category LIMIT 8`, accountTimeFilter)
	categoryRows, err := tx.Query(ctx, categorySQL, accountArgs...)
	if err != nil {
		return err
	}
	result["category_stats"], err = platform.Records(categoryRows)
	return err
}

func dashboardCacheTTL(startDate, endDate, timeBasis string, orgID, groupID int64, reporter string) time.Duration {
	if startDate == "" && endDate == "" && timeBasis != "distribute" && orgID == 0 && groupID == 0 && reporter == "" {
		return 60 * time.Second
	}
	return 10 * time.Second
}

type accountBucket struct {
	orgID                 int64
	level                 string
	total                 int64
	ready                 int64
	rejected              int64
	exported              int64
	pending               int64
	distributed           int64
	customerApproved      int64
	customerRejected      int64
	customerPending       int64
	pendingDistribution   int64
	customerReviewPending int64
}

type orgTotals struct {
	total                 int64
	pending               int64
	ready                 int64
	exported              int64
	rejected              int64
	distributed           int64
	customerApproved      int64
	customerRejected      int64
	customerPending       int64
	pendingDistribution   int64
	customerReviewPending int64
	customerSA            int64
	levelS                int64
	levelA                int64
	levelB                int64
	levelC                int64
	levelD                int64
}

func foldAccountBuckets(rows []accountBucket) (headline orgTotals, levelStats, approvedLevelStats map[string]int64, byOrg map[int64]orgTotals) {
	levelStats = map[string]int64{}
	approvedLevelStats = map[string]int64{}
	byOrg = map[int64]orgTotals{}
	for _, row := range rows {
		headline.total += row.total
		headline.ready += row.ready
		headline.rejected += row.rejected
		headline.exported += row.exported
		headline.pending += row.pending
		headline.distributed += row.distributed
		headline.customerApproved += row.customerApproved
		headline.customerRejected += row.customerRejected
		headline.customerPending += row.customerPending
		headline.pendingDistribution += row.pendingDistribution
		headline.customerReviewPending += row.customerReviewPending
		org := byOrg[row.orgID]
		org.total += row.total
		org.pending += row.pending
		org.ready += row.ready
		org.exported += row.exported
		org.rejected += row.rejected
		org.distributed += row.distributed
		org.customerApproved += row.customerApproved
		org.customerRejected += row.customerRejected
		org.customerPending += row.customerPending
		org.pendingDistribution += row.pendingDistribution
		if row.level == "S" || row.level == "A" {
			org.customerSA += row.customerApproved
		}
		switch row.level {
		case "S":
			org.levelS += row.customerApproved
		case "A":
			org.levelA += row.customerApproved
		case "B":
			org.levelB += row.customerApproved
		case "C":
			org.levelC += row.customerApproved
		case "D":
			org.levelD += row.customerApproved
		}
		byOrg[row.orgID] = org
		if row.level == "" {
			continue
		}
		if row.distributed > 0 {
			levelStats[row.level] += row.distributed
		}
		if row.customerApproved > 0 {
			approvedLevelStats[row.level] += row.customerApproved
		}
	}
	return headline, levelStats, approvedLevelStats, byOrg
}

type peoplePiece struct {
	orgID            int64
	orgName          string
	reporter         string
	isOrg            bool
	groupName        string
	total            int64
	exported         int64
	distributed      int64
	customerApproved int64
	customerPending  int64
	customerRejected int64
}

func foldPeople(rows []peoplePiece) (people, outputAccounts, maxOutput, orgNamedTotal int64, avg float64, makers, orgMakers []map[string]any) {
	type acc struct {
		orgName          string
		isOrg            bool
		groups           map[string]struct{}
		total            int64
		exported         int64
		distributed      int64
		customerApproved int64
		customerPending  int64
		customerRejected int64
	}
	type key struct {
		orgID    int64
		reporter string
	}
	grouped := map[key]*acc{}
	order := []key{}
	for _, row := range rows {
		id := key{row.orgID, row.reporter}
		item := grouped[id]
		if item == nil {
			item = &acc{orgName: row.orgName, isOrg: row.isOrg, groups: map[string]struct{}{}}
			grouped[id] = item
			order = append(order, id)
		}
		item.groups[row.groupName] = struct{}{}
		item.total += row.total
		item.exported += row.exported
		item.distributed += row.distributed
		item.customerApproved += row.customerApproved
		item.customerPending += row.customerPending
		item.customerRejected += row.customerRejected
	}
	makers = []map[string]any{}
	for _, id := range order {
		item := grouped[id]
		if item.isOrg {
			orgNamedTotal += item.total
		} else {
			people++
			outputAccounts += item.total
			if item.total > maxOutput {
				maxOutput = item.total
			}
		}
		names := make([]string, 0, len(item.groups))
		for name := range item.groups {
			names = append(names, name)
		}
		sort.Strings(names)
		makers = append(makers, map[string]any{
			"reporter":          id.reporter,
			"org_id":            id.orgID,
			"org_name":          item.orgName,
			"is_org_reporter":   item.isOrg,
			"group_names":       strings.Join(names, "、"),
			"total":             item.total,
			"exported":          item.exported,
			"distributed":       item.distributed,
			"customer_approved": item.customerApproved,
			"customer_pending":  item.customerPending,
			"customer_rejected": item.customerRejected,
		})
	}
	sort.Slice(makers, func(i, j int) bool {
		left, right := makers[i]["total"].(int64), makers[j]["total"].(int64)
		if left != right {
			return left > right
		}
		return makers[i]["reporter"].(string) < makers[j]["reporter"].(string)
	})
	if len(makers) > 100 {
		makers = makers[:100]
	}
	if people > 0 {
		avg = math.Round(float64(outputAccounts)/float64(people)*10) / 10
	}
	type orgAcc struct {
		name          string
		people        int64
		personalTotal int64
		maxOutput     int64
		topReporter   string
		orgNamedTotal int64
	}
	orgs := map[int64]*orgAcc{}
	orgOrder := []int64{}
	for _, id := range order {
		item := grouped[id]
		org := orgs[id.orgID]
		if org == nil {
			org = &orgAcc{name: item.orgName}
			orgs[id.orgID] = org
			orgOrder = append(orgOrder, id.orgID)
		}
		if item.isOrg {
			org.orgNamedTotal += item.total
			continue
		}
		org.people++
		org.personalTotal += item.total
		if item.total > org.maxOutput || (item.total == org.maxOutput && (org.topReporter == "" || id.reporter < org.topReporter)) {
			org.maxOutput = item.total
			org.topReporter = id.reporter
		}
	}
	orgMakers = []map[string]any{}
	for _, id := range orgOrder {
		org := orgs[id]
		orgAvg := 0.0
		if org.people > 0 {
			orgAvg = math.Round(float64(org.personalTotal)/float64(org.people)*10) / 10
		}
		var top any
		if org.topReporter != "" {
			top = org.topReporter
		}
		orgMakers = append(orgMakers, map[string]any{
			"org_id": id, "org_name": org.name, "people": org.people,
			"personal_total": org.personalTotal, "avg_output": orgAvg, "max_output": org.maxOutput,
			"top_reporter": top, "org_named_total": org.orgNamedTotal,
		})
	}
	sort.Slice(orgMakers, func(i, j int) bool {
		left, right := orgMakers[i]["personal_total"].(int64), orgMakers[j]["personal_total"].(int64)
		if left != right {
			return left > right
		}
		return orgMakers[i]["org_name"].(string) < orgMakers[j]["org_name"].(string)
	})
	return people, outputAccounts, maxOutput, orgNamedTotal, avg, makers, orgMakers
}

func fillDashboardAggregates(ctx context.Context, tx pgx.Tx, result map[string]any, u platform.User, timeCol, accountTimeFilter string, accountArgs []any, start, end *time.Time, orgID, groupID int64) error {
	bucketRows, err := tx.Query(ctx, fmt.Sprintf(`SELECT a.org_id, a.customer_level,
count(*)::bigint,
count(*) FILTER(WHERE a.status='READY' AND a.review_state='APPROVED')::bigint,
count(*) FILTER(WHERE a.status='REJECTED')::bigint,
count(*) FILTER(WHERE a.status='EXPORTED')::bigint,
count(*) FILTER(WHERE a.status='READY' AND a.review_state='PENDING')::bigint,
count(*) FILTER(WHERE a.distribute_time IS NOT NULL)::bigint,
count(*) FILTER(WHERE a.customer_audit_status='审核通过')::bigint,
count(*) FILTER(WHERE a.customer_audit_status='审核不通过')::bigint,
count(*) FILTER(WHERE a.customer_audit_status='待审核')::bigint,
count(*) FILTER(WHERE a.status='EXPORTED' AND a.distribute_time IS NULL)::bigint,
count(*) FILTER(WHERE %s)::bigint
FROM accounts a WHERE %s GROUP BY a.org_id, a.customer_level`, customerReviewPendingFilter, accountTimeFilter), accountArgs...)
	if err != nil {
		return err
	}
	var buckets []accountBucket
	for bucketRows.Next() {
		var row accountBucket
		if err = bucketRows.Scan(&row.orgID, &row.level, &row.total, &row.ready, &row.rejected, &row.exported, &row.pending, &row.distributed, &row.customerApproved, &row.customerRejected, &row.customerPending, &row.pendingDistribution, &row.customerReviewPending); err != nil {
			bucketRows.Close()
			return err
		}
		buckets = append(buckets, row)
	}
	if err = bucketRows.Err(); err != nil {
		bucketRows.Close()
		return err
	}
	bucketRows.Close()
	headline, levelStats, approvedLevelStats, byOrg := foldAccountBuckets(buckets)
	result["pending"] = headline.pending
	result["total"], result["ready"], result["rejected"], result["exported"] = headline.total, headline.ready, headline.rejected, headline.exported
	result["distributed"], result["customer_approved"], result["customer_rejected"], result["customer_pending"], result["pending_distribution"] = headline.distributed, headline.customerApproved, headline.customerRejected, headline.customerPending, headline.pendingDistribution
	result["customer_review_pending"] = headline.customerReviewPending
	result["level_stats"] = levelStats
	result["approved_level_stats"] = approvedLevelStats

	var importDuplicate, importRejected int64
	if err = tx.QueryRow(ctx, `SELECT COALESCE(sum(duplicates),0)::bigint,COALESCE(sum(rejected),0)::bigint FROM imports WHERE kind='SUPPLIER' AND state='COMPLETED' AND ($1::timestamptz IS NULL OR created_at >= $1) AND ($2::timestamptz IS NULL OR created_at < $2) AND ($3::bigint=0 OR org_id=$3) AND ($4::bigint=0 OR group_id=$4)`, start, end, orgID, groupID).Scan(&importDuplicate, &importRejected); err != nil {
		return err
	}
	result["import_duplicate"], result["import_rejected"], result["import_failed"] = importDuplicate, importRejected, importDuplicate+importRejected
	failedRows, err := tx.Query(ctx, `SELECT org_id,(COALESCE(sum(duplicates),0)+COALESCE(sum(rejected),0))::bigint FROM imports WHERE kind='SUPPLIER' AND state='COMPLETED' AND ($1::timestamptz IS NULL OR created_at >= $1) AND ($2::timestamptz IS NULL OR created_at < $2) AND ($3::bigint=0 OR group_id=$3) GROUP BY org_id`, start, end, groupID)
	if err != nil {
		return err
	}
	failedByOrg := map[int64]int64{}
	for failedRows.Next() {
		var id, failed int64
		if err = failedRows.Scan(&id, &failed); err != nil {
			failedRows.Close()
			return err
		}
		failedByOrg[id] = failed
	}
	if err = failedRows.Err(); err != nil {
		failedRows.Close()
		return err
	}
	failedRows.Close()
	orgRows, err := tx.Query(ctx, `SELECT o.id, o.name FROM organizations o WHERE o.kind='SUPPLIER' AND ($1 OR o.id=$2) AND ($3::bigint=0 OR o.id=$3) ORDER BY o.id`, u.Global(), u.OrgID, orgID)
	if err != nil {
		return err
	}
	organizations := []map[string]any{}
	for orgRows.Next() {
		var id int64
		var name string
		if err = orgRows.Scan(&id, &name); err != nil {
			orgRows.Close()
			return err
		}
		totals := byOrg[id]
		organizations = append(organizations, map[string]any{
			"name": name, "total": totals.total, "pending": totals.pending, "ready": totals.ready,
			"exported": totals.exported, "rejected": totals.rejected, "distributed": totals.distributed,
			"customer_approved": totals.customerApproved, "customer_rejected": totals.customerRejected,
			"customer_pending": totals.customerPending, "pending_distribution": totals.pendingDistribution,
			"customer_sa": totals.customerSA, "level_s": totals.levelS, "level_a": totals.levelA,
			"level_b": totals.levelB, "level_c": totals.levelC, "level_d": totals.levelD,
			"import_failed": failedByOrg[id],
		})
	}
	if err = orgRows.Err(); err != nil {
		orgRows.Close()
		return err
	}
	orgRows.Close()
	result["organizations"] = organizations

	if !u.Global() {
		groupRows, err := tx.Query(ctx, fmt.Sprintf(`SELECT COALESCE(g.name,'未分组') name,count(a.id) total,count(a.id) FILTER(WHERE a.distribute_time IS NOT NULL) distributed,count(a.id) FILTER(WHERE a.customer_audit_status='审核通过') customer_approved,count(a.id) FILTER(WHERE a.customer_audit_status='审核不通过') customer_rejected,count(a.id) FILTER(WHERE a.customer_audit_status='待审核') customer_pending FROM accounts a LEFT JOIN groups g ON g.id=a.group_id WHERE %s GROUP BY g.id, COALESCE(g.name,'未分组') ORDER BY count(a.id) DESC, COALESCE(g.name,'未分组')`, accountTimeFilter), accountArgs...)
		if err != nil {
			return err
		}
		result["groups"], err = platform.Records(groupRows)
		if err != nil {
			return err
		}
	}

	peopleStart, peopleEnd := start, end
	if start == nil && end == nil {
		day := time.Now().In(platform.Beijing)
		begin := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, platform.Beijing)
		next := begin.AddDate(0, 0, 1)
		peopleStart, peopleEnd = &begin, &next
	}
	peopleRows, err := tx.Query(ctx, `SELECT a.org_id, o.name, a.reporter, (trim(a.reporter)=trim(o.name)),
COALESCE(NULLIF(g.name,''),'未分组'),
count(*)::bigint,
count(*) FILTER(WHERE a.status='EXPORTED')::bigint,
count(*) FILTER(WHERE a.distribute_time IS NOT NULL)::bigint,
count(*) FILTER(WHERE a.customer_audit_status='审核通过')::bigint,
count(*) FILTER(WHERE a.customer_audit_status='待审核')::bigint,
count(*) FILTER(WHERE a.customer_audit_status='审核不通过')::bigint
FROM accounts a JOIN organizations o ON o.id=a.org_id LEFT JOIN groups g ON g.id=a.group_id
WHERE a.reporter<>'' AND ($1::timestamptz IS NULL OR a.created_at >= $1) AND ($2::timestamptz IS NULL OR a.created_at < $2) AND ($3::bigint=0 OR a.org_id=$3)
GROUP BY a.org_id, o.name, a.reporter, (trim(a.reporter)=trim(o.name)), COALESCE(NULLIF(g.name,''),'未分组')`, peopleStart, peopleEnd, orgID)
	if err != nil {
		return err
	}
	var pieces []peoplePiece
	for peopleRows.Next() {
		var row peoplePiece
		if err = peopleRows.Scan(&row.orgID, &row.orgName, &row.reporter, &row.isOrg, &row.groupName, &row.total, &row.exported, &row.distributed, &row.customerApproved, &row.customerPending, &row.customerRejected); err != nil {
			peopleRows.Close()
			return err
		}
		pieces = append(pieces, row)
	}
	if err = peopleRows.Err(); err != nil {
		peopleRows.Close()
		return err
	}
	peopleRows.Close()
	people, _, maxOutput, orgNamedTotal, avgOutput, makers, orgMakers := foldPeople(pieces)
	result["people"], result["avg_output"], result["max_output"], result["org_named_total"] = people, avgOutput, maxOutput, orgNamedTotal
	result["makers"], result["org_makers"] = makers, orgMakers

	if u.Global() {
		var keys int64
		if err = tx.QueryRow(ctx, `SELECT count(*) FROM dedup_keys`).Scan(&keys); err != nil {
			return err
		}
		var ht, ha, hd, hr int64
		if err = tx.QueryRow(ctx, `SELECT COALESCE(sum(total),0),COALESCE(sum(accepted),0),COALESCE(sum(duplicates),0),COALESCE(sum(rejected),0) FROM imports WHERE state='COMPLETED' AND kind IN ('HISTORY','SUPPLIER') AND ($1::timestamptz IS NULL OR created_at >= $1) AND ($2::timestamptz IS NULL OR created_at < $2)`, start, end).Scan(&ht, &ha, &hd, &hr); err != nil {
			return err
		}
		result["history_keys"], result["history_rows"] = keys, ht
		result["history"] = map[string]int64{"total": ht, "accepted": ha, "duplicate": hd, "rejected": hr}
	}
	return appendDashboardInsights(ctx, tx, result, timeCol, accountTimeFilter, accountArgs, start, end)
}
