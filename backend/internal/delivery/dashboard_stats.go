package delivery

import (
	"context"
	"fmt"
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
