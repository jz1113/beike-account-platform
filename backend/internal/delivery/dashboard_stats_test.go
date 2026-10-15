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

func TestFoldAccountBucketsKeepsHeadlineAndOrgLevels(t *testing.T) {
	headline, levels, approved, byOrg := foldAccountBuckets([]accountBucket{
		{orgID: 1, level: "S", total: 3, ready: 1, distributed: 2, customerApproved: 2},
		{orgID: 1, level: "A", total: 1, distributed: 1, customerApproved: 1},
		{orgID: 1, level: "", total: 4, pending: 4},
		{orgID: 2, level: "B", total: 2, customerApproved: 2},
	})
	if headline.total != 10 || headline.ready != 1 || headline.pending != 4 || headline.distributed != 3 || headline.customerApproved != 5 {
		t.Fatalf("headline %+v", headline)
	}
	if levels["S"] != 2 || levels["A"] != 1 || levels["B"] != 0 {
		t.Fatalf("levels %#v", levels)
	}
	if approved["S"] != 2 || approved["A"] != 1 || approved["B"] != 2 {
		t.Fatalf("approved %#v", approved)
	}
	org := byOrg[1]
	if org.total != 8 || org.customerSA != 3 || org.levelS != 2 || org.levelA != 1 || org.levelB != 0 {
		t.Fatalf("org %+v", org)
	}
}

func TestFoldPeopleUsesOnePassForSummaryAndMakers(t *testing.T) {
	people, output, maxOutput, orgNamed, avg, makers, orgMakers := foldPeople([]peoplePiece{
		{orgID: 1, orgName: "甲机构", reporter: "甲", groupName: "B组", total: 2, exported: 1},
		{orgID: 1, orgName: "甲机构", reporter: "甲", groupName: "A组", total: 3, exported: 2, customerApproved: 1},
		{orgID: 1, orgName: "甲机构", reporter: "甲机构", isOrg: true, groupName: "A组", total: 4},
		{orgID: 2, orgName: "乙机构", reporter: "乙", groupName: "未分组", total: 1},
	})
	if people != 2 || output != 6 || maxOutput != 5 || orgNamed != 4 || avg != 3 {
		t.Fatalf("summary %d %d %d %d %v", people, output, maxOutput, orgNamed, avg)
	}
	if len(makers) != 3 || makers[0]["reporter"] != "甲" || makers[0]["total"] != int64(5) || makers[0]["group_names"] != "A组、B组" || makers[0]["exported"] != int64(3) {
		t.Fatalf("makers %#v", makers)
	}
	if len(orgMakers) != 2 || orgMakers[0]["org_name"] != "甲机构" || orgMakers[0]["people"] != int64(1) || orgMakers[0]["personal_total"] != int64(5) || orgMakers[0]["top_reporter"] != "甲" || orgMakers[0]["org_named_total"] != int64(4) {
		t.Fatalf("org makers %#v", orgMakers)
	}
	if dashboardCacheTTL("", "", "", 0, 0, "") != 60*time.Second {
		t.Fatal("default dashboard cache")
	}
	if dashboardCacheTTL("2026-10-01", "", "", 0, 0, "") != 10*time.Second {
		t.Fatal("filtered dashboard cache")
	}
}
