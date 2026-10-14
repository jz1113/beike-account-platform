package delivery

import (
	"strings"
	"testing"
	"time"

	"beike/internal/platform"
)

func TestDashboardTrendBounds(t *testing.T) {
	now := time.Date(2026, 10, 14, 15, 0, 0, 0, platform.Beijing)
	from, to, bucket, bounded := dashboardTrendBounds(nil, nil, now)
	if !bounded || bucket != "day" {
		t.Fatalf("default bucket = %s bounded=%v", bucket, bounded)
	}
	if from.Format("2006-01-02") != "2026-09-15" {
		t.Fatalf("default from = %s", from.Format("2006-01-02"))
	}
	wantTo := time.Date(2026, 10, 15, 0, 0, 0, 0, platform.Beijing)
	if !to.Equal(wantTo) {
		t.Fatalf("default to = %s", to)
	}

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, platform.Beijing)
	end := start.AddDate(0, 0, 100)
	_, _, bucket, bounded = dashboardTrendBounds(&start, &end, now)
	if bucket != "week" || !bounded {
		t.Fatalf("long range bucket = %s bounded=%v", bucket, bounded)
	}
	end = start.AddDate(0, 0, 90)
	_, _, bucket, _ = dashboardTrendBounds(&start, &end, now)
	if bucket != "day" {
		t.Fatalf("90 day bucket = %s", bucket)
	}
	_, _, _, bounded = dashboardTrendBounds(&start, nil, now)
	if bounded {
		t.Fatal("open range should not gap-fill")
	}
}

func TestTruncateTrendBucketWeek(t *testing.T) {
	wednesday := time.Date(2026, 10, 14, 9, 0, 0, 0, platform.Beijing)
	sunday := time.Date(2026, 10, 18, 23, 0, 0, 0, platform.Beijing)
	monday := time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)
	if got := truncateTrendBucket(wednesday, "week"); !got.Equal(monday) {
		t.Fatalf("wednesday week = %s", got)
	}
	if got := truncateTrendBucket(sunday, "week"); !got.Equal(monday) {
		t.Fatalf("sunday week = %s", got)
	}
	if got := truncateTrendBucket(wednesday, "day"); !got.Equal(time.Date(2026, 10, 14, 0, 0, 0, 0, platform.Beijing)) {
		t.Fatalf("day = %s", got)
	}
}

func TestBlankRejectReasonSQL(t *testing.T) {
	sql := blankRejectReasonSQL()
	for _, item := range []string{"''", "'-'", "'—'", "'--'", "'无'", "'暂无'"} {
		if !strings.Contains(sql, item) {
			t.Fatalf("missing %s in %s", item, sql)
		}
	}
}

func TestFillTrendGaps(t *testing.T) {
	from := time.Date(2026, 10, 1, 0, 0, 0, 0, platform.Beijing)
	to := time.Date(2026, 10, 4, 0, 0, 0, 0, platform.Beijing)
	rows := []map[string]any{{
		"bucket":            "2026-10-02",
		"total":             int64(3),
		"exported":          int64(1),
		"distributed":       int64(1),
		"customer_approved": int64(1),
		"customer_rejected": int64(0),
	}}
	out := fillTrend(rows, from, to, "day")
	if len(out) != 3 {
		t.Fatalf("len = %d", len(out))
	}
	if out[0]["bucket"] != "2026-10-01" || out[0]["total"] != int64(0) {
		t.Fatalf("gap = %#v", out[0])
	}
	if out[1]["total"] != int64(3) {
		t.Fatalf("kept = %#v", out[1])
	}
	if out[2]["bucket"] != "2026-10-03" {
		t.Fatalf("last = %#v", out[2])
	}
}
