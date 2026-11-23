package distribution

import (
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"beike/internal/platform"
)

func TestDistributionInsertBoundsSplitsEvery400(t *testing.T) {
	if distributionInsertBounds(0, 400) != nil {
		t.Fatal("empty")
	}
	one := distributionInsertBounds(400, 400)
	if len(one) != 1 || one[0] != [2]int{0, 400} {
		t.Fatalf("exact %#v", one)
	}
	two := distributionInsertBounds(401, 400)
	if len(two) != 2 || two[0] != [2]int{0, 400} || two[1] != [2]int{400, 401} {
		t.Fatalf("overflow %#v", two)
	}
	full := distributionInsertBounds(800, 400)
	if len(full) != 2 || full[1] != [2]int{400, 800} {
		t.Fatalf("two full %#v", full)
	}
}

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
	if defaultAuditStatus("D", "-") != CustomerRejected || defaultAuditStatus("B", "-") != CustomerApproved || defaultAuditStatus("", "-") != "" || defaultAuditStatus("B", "内容不符") != CustomerRejected {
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
		{1, "", "", "甲账号", "https://www.xiaohongshu.com/user/profile/abc?xsec_token=AB-test&xsec_source=pc_user", "", "x1", "B", "", "", "", "", "", "", "", ""},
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
	if got[0].Platform != "小红书" || got[0].Homepage != "https://www.xiaohongshu.com/user/profile/abc" || got[0].AuditStatus != CustomerApproved || got[0].RejectReason != "-" || got[0].DistributeTime != "2026-10-09" || got[0].RowNo != 1 {
		t.Fatalf("row 1 defaults or URL truncation wrong: %+v", got[0])
	}
	if got[1].AuditStatus != CustomerRejected || got[1].RowNo != 2 || got[1].DistributeTime != "2026-10-09" {
		t.Fatalf("row 2 defaults wrong: %+v", got[1])
	}
}

func TestParseDistributionRowsAcceptsPendingAudit(t *testing.T) {
	build := func(audit, level string) *excelize.File {
		f := excelize.NewFile()
		sheet := f.GetSheetName(0)
		header := make([]any, len(distributionImportHeaders()))
		for i, h := range distributionImportHeaders() {
			header[i] = h
		}
		row := []any{1, "抖音", "", "甲", "https://www.douyin.com/user/a", "", "id", level, "", "", audit, "", "", "", "", ""}
		_ = f.SetSheetRow(sheet, "A1", &header)
		_ = f.SetSheetRow(sheet, "A2", &row)
		return f
	}
	pending := build("待审核", "未评级")
	defer pending.Close()
	got, err := parseDistributionRows(pending, "2026-10-09")
	if err != nil || len(got) != 1 || got[0].AuditStatus != CustomerPending || got[0].Level != "" {
		t.Fatalf("pending audit should be accepted with blank level, rows=%d err=%v got=%+v", len(got), err, got)
	}
	blank := build("", "")
	defer blank.Close()
	if _, err := parseDistributionRows(blank, "2026-10-09"); err == nil || !strings.Contains(err.Error(), "空") {
		t.Fatalf("blank audit without a level should be rejected, err=%v", err)
	}
	unknown := build("授权中", "A")
	defer unknown.Close()
	if _, err := parseDistributionRows(unknown, "2026-10-09"); err == nil || !strings.Contains(err.Error(), "授权中") {
		t.Fatalf("unknown audit should be rejected, err=%v", err)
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
	if _, err := parseDistributionRows(renamed, "2026-10-09"); err == nil || !strings.Contains(err.Error(), "模板") || !strings.Contains(err.Error(), "Sheet1") {
		t.Fatal(err)
	}
}

func distributionHeaderRow() []any {
	header := make([]any, len(distributionImportHeaders()))
	for i, h := range distributionImportHeaders() {
		header[i] = h
	}
	return header
}

func TestParseDistributionRowsImportsEveryMatchingSheet(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	first := f.GetSheetName(0)
	header := distributionHeaderRow()
	if err := f.SetSheetRow(first, "A1", &header); err != nil {
		t.Fatal(err)
	}
	firstRow := []any{1, "抖音", "", "甲", "https://www.douyin.com/user/a", "", "a1", "A", "", "", "", "", "", "", "", ""}
	if err := f.SetSheetRow(first, "A2", &firstRow); err != nil {
		t.Fatal(err)
	}
	if _, err := f.NewSheet("说明"); err != nil {
		t.Fatal(err)
	}
	note := []any{"这是说明", "不要导入"}
	if err := f.SetSheetRow("说明", "A1", &note); err != nil {
		t.Fatal(err)
	}
	if _, err := f.NewSheet("第二批"); err != nil {
		t.Fatal(err)
	}
	secondHeader := distributionHeaderRow()
	if err := f.SetSheetRow("第二批", "A1", &secondHeader); err != nil {
		t.Fatal(err)
	}
	secondRow := []any{1, "小红书", "", "乙", "", "", "b1", "B", "", "", "", "", "", "", "", ""}
	if err := f.SetSheetRow("第二批", "A2", &secondRow); err != nil {
		t.Fatal(err)
	}
	if _, err := f.NewSheet("空表"); err != nil {
		t.Fatal(err)
	}

	got, err := parseDistributionRows(f, "2026-10-09")
	if err != nil || len(got) != 2 {
		t.Fatalf("rows=%d err=%v", len(got), err)
	}
	if got[0].Nickname != "甲" || got[0].RowNo != 1 || got[0].Level != "A" {
		t.Fatalf("first sheet row wrong: %+v", got[0])
	}
	if got[1].Nickname != "乙" || got[1].RowNo != 2 || got[1].Level != "B" || got[1].AuditStatus != CustomerApproved {
		t.Fatalf("second sheet row wrong: %+v", got[1])
	}
}

func TestParseDistributionRowsRejectsWorkbookWithoutRatingSheet(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	note := []any{"说明", "没有评级表头"}
	if err := f.SetSheetRow(f.GetSheetName(0), "A1", &note); err != nil {
		t.Fatal(err)
	}
	if _, err := f.NewSheet("封面"); err != nil {
		t.Fatal(err)
	}
	_, err := parseDistributionRows(f, "2026-10-09")
	if err == nil || !strings.Contains(err.Error(), "Sheet1") || !strings.Contains(err.Error(), "封面") || !strings.Contains(err.Error(), "模板") {
		t.Fatal(err)
	}
}

func TestAccountIndexPrefersAccountOverHistoryURL(t *testing.T) {
	home := "https://www.douyin.com/user/abc"
	rawWithQuery := "https://www.douyin.com/user/abc?from_tab_name=main&vid=123456"
	otherHome := "https://www.douyin.com/user/different"
	key := distributionURLKey(home)
	otherKey := distributionURLKey(otherHome)
	if key == "" || otherKey == "" {
		t.Fatal("url key empty")
	}
	ix := &accountIndex{
		accounts: newLookupIndex(),
		history:  newLookupIndex(),
	}
	// 同主页在历史库与账号库同时存在时，accounts 优先。
	ix.history.byURL[key] = internalAccountInfo{id: 3, fromAccounts: false, urlKey: key}
	ix.accounts.byURL[key] = internalAccountInfo{id: 9, fromAccounts: true, platform: "抖音", accountId: "old-id", nickname: "旧昵称", urlKey: key}
	ix.accounts.byURL[otherKey] = internalAccountInfo{id: 10, fromAccounts: true, platform: "抖音", accountId: "same-id", nickname: "同名达人", urlKey: otherKey}

	// 即使达人改名且改了账号 ID，只要主页链接（含分享参数截断后）一致即精确命中 accounts。
	info, ok := ix.find(DistributionRow{Homepage: rawWithQuery, Platform: "抖音", AccountId: "new-id", Nickname: "新昵称"})
	if !ok || !info.fromAccounts || info.id != 9 {
		t.Fatalf("account URL match failed: ok=%v info=%+v", ok, info)
	}

	// 主页为空或主页不同时，仅凭相同账号 ID 或昵称绝不命中。
	if _, ok := ix.find(DistributionRow{Homepage: "", Platform: "抖音", AccountId: "same-id", Nickname: "同名达人"}); ok {
		t.Fatal("empty homepage must not match by ID or nickname")
	}
	if _, ok := ix.find(DistributionRow{Homepage: "https://www.douyin.com/user/unmatched", Platform: "抖音", AccountId: "same-id", Nickname: "同名达人"}); ok {
		t.Fatal("different homepage must not match by ID or nickname")
	}

	// 仅在历史库存在时回落历史库。
	onlyHistory := &accountIndex{accounts: newLookupIndex(), history: ix.history}
	historyOnly, ok := onlyHistory.find(DistributionRow{Homepage: rawWithQuery, Platform: "抖音", AccountId: "missing"})
	if !ok || historyOnly.fromAccounts || historyOnly.id != 3 {
		t.Fatalf("history URL fallback wrong: ok=%v info=%+v", ok, historyOnly)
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

func TestShouldSaveDistributionSnapshot(t *testing.T) {
	row := DistributionRow{Level: "B", AuditStatus: CustomerApproved, RejectReason: "-", Note: "正常"}
	if !shouldSaveDistributionSnapshot(row, CustomerState{}) {
		t.Fatal("first distribution should save snapshot")
	}
	same := CustomerState{Level: "B", AuditStatus: CustomerApproved, RejectReason: "-", Note: "正常"}
	if shouldSaveDistributionSnapshot(row, same) {
		t.Fatal("identical repeat distribution should not save duplicate snapshot")
	}
	for name, changed := range map[string]CustomerState{
		"level":         {Level: "A", AuditStatus: CustomerApproved, RejectReason: "-", Note: "正常"},
		"audit_status":  {Level: "B", AuditStatus: CustomerRejected, RejectReason: "-", Note: "正常"},
		"reject_reason": {Level: "B", AuditStatus: CustomerApproved, RejectReason: "不符", Note: "正常"},
		"note":          {Level: "B", AuditStatus: CustomerApproved, RejectReason: "-", Note: "改备注"},
	} {
		if !shouldSaveDistributionSnapshot(row, changed) {
			t.Fatalf("%s change should save snapshot", name)
		}
	}
}

func TestParseDistributionRowsNormalizesAndValidatesLevel(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	headers := distributionImportHeaders()
	headerRow := make([]any, len(headers))
	for i, h := range headers {
		headerRow[i] = h
	}
	if err := f.SetSheetRow("Sheet1", "A1", &headerRow); err != nil {
		t.Fatal(err)
	}
	// 小写 d 应自动规整为 D，且审核状态留空时默认为「审核不通过」。
	row1 := []any{1, "抖音", "正常", "测试号", "https://www.douyin.com/user/test-d", "正常", "id-d", "d", 100, 10, "", "正常", "", "未上传", "-", ""}
	if err := f.SetSheetRow("Sheet1", "A2", &row1); err != nil {
		t.Fatal(err)
	}
	got, err := parseDistributionRows(f, "2026-10-09")
	if err != nil {
		t.Fatalf("parse lowercase d failed: %v", err)
	}
	if len(got) != 1 || got[0].Level != "D" || got[0].AuditStatus != CustomerRejected {
		t.Fatalf("unexpected normalized row: %+v", got)
	}

	// 非法等级应直接报错。
	row2 := []any{2, "抖音", "正常", "非法等级号", "https://www.douyin.com/user/test-bad", "正常", "id-bad", "A级", 100, 10, "审核通过", "正常", "", "未上传", "-", ""}
	if err := f.SetSheetRow("Sheet1", "A3", &row2); err != nil {
		t.Fatal(err)
	}
	if _, err := parseDistributionRows(f, "2026-10-09"); err == nil || !strings.Contains(err.Error(), "账号等级只能是") {
		t.Fatalf("expected invalid level error, got: %v", err)
	}
}
