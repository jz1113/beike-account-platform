package distribution

import (
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"beike/internal/platform"
)

func TestParseDistributeTime(t *testing.T) {
	fallback := time.Date(2026, 1, 1, 0, 0, 0, 0, platform.Beijing)
	cases := map[string]time.Time{
		"2026-10-08 14:30:15": time.Date(2026, 10, 8, 14, 30, 15, 0, platform.Beijing),
		"2026-10-08 14:30":    time.Date(2026, 10, 8, 14, 30, 0, 0, platform.Beijing),
		"2026/10/08":          time.Date(2026, 10, 8, 0, 0, 0, 0, platform.Beijing),
		"2026-10-08":          time.Date(2026, 10, 8, 0, 0, 0, 0, platform.Beijing),
		"":                    fallback,
		"北京时间今天":              fallback,
		"乱写":                  fallback,
	}
	for raw, want := range cases {
		if got := parseDistributeTime(raw, fallback); !got.Equal(want) {
			t.Fatalf("%q: got %v want %v", raw, got, want)
		}
	}
}

func TestRatingValidate(t *testing.T) {
	ok := customerRatingInput{AuditStatus: CustomerApproved, Level: "b", Reason: "客户确认"}
	if err := ok.validate(); err != nil || ok.Level != "B" || ok.RejectReason != "-" {
		t.Fatalf("valid input rejected or not normalized: %v %+v", err, ok)
	}
	bad := []customerRatingInput{
		{AuditStatus: "随便", Reason: "x"},
		{AuditStatus: CustomerApproved, Level: "Z", Reason: "x"},
		{AuditStatus: CustomerRejected, Reason: "x"},
		{AuditStatus: CustomerRejected, RejectReason: "-", Reason: "x"},
		{AuditStatus: CustomerApproved},
	}
	for i, in := range bad {
		if in.validate() == nil {
			t.Fatalf("case %d should be rejected: %+v", i, in)
		}
	}
	rejected := customerRatingInput{AuditStatus: CustomerRejected, RejectReason: "内容不符", Reason: "复核"}
	if err := rejected.validate(); err != nil || rejected.RejectReason != "内容不符" {
		t.Fatalf("rejected input: %v", err)
	}
}

func TestRatingDiffers(t *testing.T) {
	row := DistributionRow{Level: "B", AuditStatus: CustomerApproved, RejectReason: "-", Note: ""}
	same := CustomerState{Level: "B", AuditStatus: CustomerApproved, RejectReason: "-", Note: ""}
	if ratingDiffers(row, same) {
		t.Fatal("identical rating reported as conflict")
	}
	changed := same
	changed.Level = "A"
	if !ratingDiffers(row, changed) {
		t.Fatal("different level not reported")
	}
}

func TestFilterDistributionRows(t *testing.T) {
	rows := []DistributionRow{
		{RowNo: 1, Matched: true, MatchedOrgName: "甲", AuditStatus: CustomerApproved, Level: "A"},
		{RowNo: 2, Matched: true, MatchedOrgName: "乙", AuditStatus: CustomerRejected, Level: "D"},
		{RowNo: 3, Matched: false, AuditStatus: CustomerApproved, Level: "B"},
	}
	count := func(org, status, level string) int { return len(filterDistributionRows(rows, org, status, level)) }
	if count("ALL", "ALL", "ALL") != 3 || count("", "", "") != 3 {
		t.Fatal("no filter should keep all rows")
	}
	if count("UNMATCHED", "", "") != 1 || count("甲", "", "") != 1 || count("", CustomerApproved, "") != 2 || count("", "", "D") != 1 {
		t.Fatal("filters mismatch")
	}
}

func TestDefaultAuditStatus(t *testing.T) {
	if defaultAuditStatus("D", "-") != CustomerRejected || defaultAuditStatus("B", "-") != CustomerApproved || defaultAuditStatus("", "-") != "待定" || defaultAuditStatus("B", "内容不符") != CustomerRejected {
		t.Fatal("default audit status rules changed")
	}
}

func TestParseDistributionRows(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	header := make([]any, len(distributionImportHeaders()))
	for i, h := range distributionImportHeaders() {
		header[i] = h
	}
	rows := [][]any{
		header,
		{1, "", "", "甲账号", "https://www.xiaohongshu.com/user/profile/abc", "", "x1", "B", "", "", "", "", "", "", "", ""},
		{nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil},
		{2, "抖音", "", "乙账号", "", "", "x2", "D", "", "", "", "", "", "", "内容不符", ""},
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow(sheet, cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	got, err := parseDistributionRows(f, "2026-10-09")
	if err != nil || len(got) != 2 {
		t.Fatalf("rows=%d err=%v", len(got), err)
	}
	if got[0].Platform != "小红书" || got[0].AuditStatus != CustomerApproved || got[0].RejectReason != "-" || got[0].DistributeTime != "2026-10-09" || got[0].RowNo != 1 {
		t.Fatalf("row 1 defaults wrong: %+v", got[0])
	}
	if got[1].AuditStatus != CustomerRejected || got[1].RowNo != 2 || got[1].DistributeTime != "2026-10-09" {
		t.Fatalf("row 2 defaults wrong: %+v", got[1])
	}
}

func TestParseDistributionRowsIgnoresLegacyDistributeTime(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	header := make([]any, len(distributionImportHeaders())+1)
	for i, name := range distributionImportHeaders() {
		header[i] = name
	}
	header[len(header)-1] = "分发时间"
	row := []any{1, "抖音", "", "甲账号", "", "", "x1", "B", "", "", "", "", "", "", "", "", "2020-01-01"}
	if err := f.SetSheetRow(sheet, "A1", &header); err != nil {
		t.Fatal(err)
	}
	if err := f.SetSheetRow(sheet, "A2", &row); err != nil {
		t.Fatal(err)
	}
	got, err := parseDistributionRows(f, "2026-10-09")
	if err != nil || len(got) != 1 || got[0].DistributeTime != "2026-10-09" {
		t.Fatalf("legacy column not ignored: rows=%d err=%v got=%+v", len(got), err, got)
	}
}

func TestParseDistributionRowsRejectsHeader(t *testing.T) {
	short := excelize.NewFile()
	defer short.Close()
	sheet := short.GetSheetName(0)
	row := []any{"序号", "平台", "账号昵称"}
	if err := short.SetSheetRow(sheet, "A1", &row); err != nil {
		t.Fatal(err)
	}
	if err := short.SetSheetRow(sheet, "A2", &[]any{1, "抖音", "甲"}); err != nil {
		t.Fatal(err)
	}
	if _, err := parseDistributionRows(short, "2026-10-09"); err == nil || !strings.Contains(err.Error(), "表头") {
		t.Fatal(err)
	}
	alias := make([]any, len(distributionImportHeaders()))
	for i, h := range distributionImportHeaders() {
		alias[i] = h
	}
	alias[3] = "昵称"
	renamed := excelize.NewFile()
	defer renamed.Close()
	if err := renamed.SetSheetRow(renamed.GetSheetName(0), "A1", &alias); err != nil {
		t.Fatal(err)
	}
	if err := renamed.SetSheetRow(renamed.GetSheetName(0), "A2", &[]any{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := parseDistributionRows(renamed, "2026-10-09"); err == nil || !strings.Contains(err.Error(), "账号昵称") {
		t.Fatal(err)
	}
}

func TestSummarizeDistribution(t *testing.T) {
	rows := []DistributionRow{
		{Matched: true, MatchedOrgId: 1, MatchedOrgName: "甲", AuditStatus: CustomerApproved, Level: "A"},
		{Matched: true, MatchedOrgId: 1, MatchedOrgName: "甲", AuditStatus: CustomerRejected, Level: "D", Conflict: true},
		{Matched: false, AuditStatus: CustomerApproved, Level: "A"},
	}
	s := summarizeDistribution(rows, "2026-10-09")
	if s.TotalRows != 3 || s.MatchedRows != 2 || s.UnmatchedRows != 1 || s.ApprovedRows != 2 || s.RejectedRows != 1 || s.ConflictRows != 1 {
		t.Fatalf("summary wrong: %+v", s)
	}
	if len(s.OrgStats) != 1 || s.OrgStats[0].Total != 2 || s.OrgStats[0].Approved != 1 || s.LevelStats["A"] != 2 {
		t.Fatalf("org/level stats wrong: %+v", s)
	}
}
