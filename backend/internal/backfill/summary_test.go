package backfill

import (
	"os"
	"strings"
	"testing"
	"time"

	"beike/internal/platform"

	"github.com/xuri/excelize/v2"
)

func TestCleanLedgerDate(t *testing.T) {
	cases := map[string]string{
		"3.3 0":               "3.30",
		"4.1 0":               "4.10",
		"3.10.":               "3.10",
		"5，14":                "5.14",
		"6.3提交优先审核表":          "6.3",
		"7. 10":               "7.10",
		"2026.9.22":           "2026.9.22",
		"2026-07-05 00:00:00": "2026-07-05",
		"46174":               "46174",
	}
	for raw, want := range cases {
		if got := cleanLedgerDate(raw); got != want {
			t.Fatalf("%q -> %q，期望 %q", raw, got, want)
		}
	}
	_, ok, amb := parseSummaryDate("7.1")
	if !ok || !amb {
		t.Fatal("7.1 应解析并记为歧义", ok, amb)
	}
	if _, ok, amb = parseSummaryDate("7.10"); !ok || amb {
		t.Fatal("7.10 不是单位数", ok, amb)
	}
	got, ok, amb := parseSummaryDate("320")
	if !ok || amb || got.Format(platform.DateLayout) != "2026-03-20" {
		t.Fatal("320 应是 3 月 20 日", got, ok, amb)
	}
	serial, ok, _ := parseSummaryDate("46100")
	if !ok || serial.Year() != 2026 {
		t.Fatal("46100 仍应按 Excel 日期序列", serial, ok)
	}
}

func TestSummaryEdgeRows(t *testing.T) {
	today := time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)
	spec, _ := sheetSpec("", "小红书账号提报表")
	cols := make([]string, 14)
	cols[1] = "无日期"
	cols[2] = "16927 21674"
	cols[3] = "https://www.xiaohongshu.com/user/profile/undated"
	cols[9] = "/"
	cols[10] = "通过"
	cols[12] = "A"
	row := parseSummaryRow(1, 2, "小红书账号提报表", cols, today, spec)
	if row.AccountID != "1692721674" || !row.Undated || !row.SlashAsSubmit || row.CustomerAudit != customerApproved || row.Outcome != outcomeAccepted {
		t.Fatalf("%+v", row)
	}
	if row.SubmitDate.Format(platform.DateLayout) != "2026-01-01" {
		t.Fatal(row.SubmitDate)
	}
	intent, _ := sheetSpec("", "小红书意向提报")
	bad := make([]string, 14)
	bad[1] = "短链"
	bad[2] = "short-id"
	bad[3] = "https://xhslink.com/m/abc"
	bad[0] = "2026-07-05"
	bad[6] = "不通过"
	bad[8] = "不符合准入标准"
	kept := parseSummaryRow(2, 3, "小红书意向提报", bad, today, intent)
	if !kept.InternalRejected || !kept.BrokenKept || kept.Outcome != outcomeAccepted || kept.URLKey != "" {
		t.Fatalf("%+v", kept)
	}
}

func TestSummaryWorkbook(t *testing.T) {
	path := writeSummaryFixture(t)
	today := time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)
	rows, shape, err := ParseSummary(path, today, "summary")
	if err != nil {
		t.Fatal(err)
	}
	if !shape.Summary || len(rows) != 12 {
		t.Fatalf("shape=%+v rows=%d", shape, len(rows))
	}
	byName := map[string]Row{}
	seenNo := map[int]bool{}
	for _, row := range rows {
		byName[row.Nickname] = row
		if seenNo[row.No] {
			t.Fatal("行号重复", row.No)
		}
		seenNo[row.No] = true
	}
	pass := byName["通过号"]
	if pass.Outcome != outcomeAccepted || pass.CustomerAudit != customerApproved || pass.CustomerLevel != "A" || pass.Followers == nil || *pass.Followers != 12000 {
		t.Fatalf("通过号 %+v", pass)
	}
	if pass.uploadKey() != "2026-07-06" {
		t.Fatal(pass.uploadKey())
	}
	reject := byName["不通过号"]
	if !reject.InternalRejected || reject.RejectReason != "不符合准入标准" || reject.Delivered() || reject.Outcome != outcomeAccepted {
		t.Fatalf("不通过号 %+v", reject)
	}
	pending := byName["待终审号"]
	if pending.UploadOK || pending.InternalRejected || pending.Outcome != outcomeAccepted {
		t.Fatalf("待终审号 %+v", pending)
	}
	customerNo := byName["客户不过"]
	if customerNo.CustomerAudit != customerRejected || customerNo.CustomerReason != "干货不足" {
		t.Fatalf("客户不过 %+v", customerNo)
	}
	slash := byName["斜杠号"]
	if !slash.SlashAsSubmit || slash.CustomerLevel != "B" || slash.Followers != nil || slash.Reporter != "" || slash.uploadKey() != "2026-04-08" {
		t.Fatalf("斜杠号 %+v", slash)
	}
	wait := byName["待分发号"]
	if !wait.Delivered() || wait.CustomerAudit != "" || wait.SubmitDate.Format(platform.DateLayout) != "2026-03-30" {
		t.Fatalf("待分发号 %+v", wait)
	}
	lose := byName["较弱重复"]
	if lose.Outcome != outcomeDuplicate || !strings.Contains(lose.Reason, "抖音已建联，未审核名单") {
		t.Fatalf("较弱重复 %+v", lose)
	}
	win := byName["较强重复"]
	if win.Outcome != outcomeAccepted || win.CustomerLevel != "B" || !win.AmbiguousDate || win.uploadKey() != "2026-06-30" {
		t.Fatalf("较强重复 %+v", win)
	}
	plain := byName["无协议"]
	if plain.Platform != "抖音" || plain.URLKey != "https://www.douyin.com/user/MS4wLjABAAAA1" || plain.CustomerLevel != "S" {
		t.Fatalf("无协议 %+v", plain)
	}
	filled := byName["回补日期"]
	if filled.SubmitDate.Format(platform.DateLayout) != "2026-07-09" || !filled.AmbiguousDate || filled.UploadOK {
		t.Fatalf("回补日期 %+v", filled)
	}
	alias := byName["已通过号"]
	if alias.CustomerAudit != customerApproved || alias.CustomerLevel != "C" || alias.uploadKey() != "2026-08-20" {
		t.Fatalf("已通过号 %+v", alias)
	}
	blank := byName[""]
	if blank.Outcome != outcomeRejected || !strings.Contains(blank.Reason, "账号昵称不能为空") {
		t.Fatalf("空昵称 %+v", blank)
	}
	fillReporter(rows, "思佰尔")
	if byName["斜杠号"].Reporter != "" {
		t.Fatal("fillReporter 应改切片里的行，而不是拷贝")
	}
	for i := range rows {
		if rows[i].Nickname == "斜杠号" && (rows[i].Reporter != "思佰尔" || rows[i].Raw[7] != "思佰尔") {
			t.Fatalf("提报人未回填 %+v", rows[i])
		}
	}
	report := summarize(rows, Options{File: path}, shape, "hash")
	if report.InternalRejected != 1 || report.PendingReview != 2 || report.CustomerApproved != 5 || report.CustomerRejected != 1 || report.PendingDistribution != 1 || report.Rejected != 1 || report.DuplicateFile != 1 {
		t.Fatalf("%+v", report)
	}
	if len(report.Sheets) != 6 || report.Sheets[0].Name != "小红书意向提报" || report.Sheets[0].Total != 3 {
		t.Fatalf("%+v", report.Sheets)
	}
}

func TestSummaryHeaderMismatch(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	for i, name := range summarySheetOrder {
		if i == 0 {
			f.SetSheetName("Sheet1", name)
			continue
		}
		if _, err := f.NewSheet(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range summarySheetOrder {
		spec, _ := sheetSpec("", name)
		for idx, title := range spec.headers {
			cell, err := excelize.CoordinatesToCellName(idx+1, 1)
			if err != nil {
				t.Fatal(err)
			}
			titleToSet := title
			if name == summarySheetOrder[0] && idx == 0 {
				titleToSet = "错误表头"
			}
			if err = f.SetCellValue(name, cell, titleToSet); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := t.TempDir() + "/bad.xlsx"
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParseSummary(path, time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing), "summary"); err == nil || !strings.Contains(err.Error(), "错误表头") && !strings.Contains(err.Error(), "应为") {
		t.Fatal(err)
	}
}

func TestSummaryRealFile(t *testing.T) {
	path := "/Users/huayuzulin/Downloads/思佰尔夸克引入账号新流程汇总表.xlsx"
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	today := time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)
	rows, shape, err := ParseSummary(path, today, "summary")
	if err != nil {
		t.Fatal(err)
	}
	report := summarize(rows, Options{File: path}, shape, "hash")
	want := map[string]int{
		"小红书意向提报": 1729, "抖音意向提报": 78, "小红书账号提报表": 30606,
		"抖音账号提报表": 3992, "小红书已建联，未审核名单": 5365, "抖音已建联，未审核名单": 882,
	}
	if report.Total != 42652 || len(report.Sheets) != 6 {
		t.Fatalf("total %d sheets %d", report.Total, len(report.Sheets))
	}
	for _, sheet := range report.Sheets {
		if sheet.Total != want[sheet.Name] {
			t.Fatalf("%s 行数 %d，期望 %d", sheet.Name, sheet.Total, want[sheet.Name])
		}
		if sheet.Accepted+sheet.Rejected+sheet.DuplicateFile+sheet.DuplicateLibrary != sheet.Total {
			t.Fatalf("表内对账不一致 %+v", sheet)
		}
	}
	if report.Accepted != 40727 || report.Rejected != 2 || report.DuplicateFile != 1923 || report.PendingReview != 6 || report.InternalRejected != 1516 || report.Exported != 39205 || report.CustomerApproved != 14594 || report.CustomerRejected != 12374 || report.PendingDistribution != 12237 || report.Undated != 2063 {
		t.Fatalf("状态分布变化：\n%s", report.Text())
	}
	for _, item := range report.Anomalies {
		if !strings.Contains(item.Reason, "账号 ID 不能为空") {
			t.Fatalf("意外异常 %+v", item)
		}
	}
}

func writeSummaryFixture(t *testing.T) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, name := range summarySheetOrder {
		if i == 0 {
			f.SetSheetName("Sheet1", name)
			continue
		}
		if _, err := f.NewSheet(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range summarySheetOrder {
		spec, _ := sheetSpec("", name)
		for idx, title := range spec.headers {
			cell, err := excelize.CoordinatesToCellName(idx+1, 1)
			if err != nil {
				t.Fatal(err)
			}
			if err = f.SetCellValue(name, cell, title); err != nil {
				t.Fatal(err)
			}
		}
	}
	put := func(sheet string, row int, values map[int]any) {
		t.Helper()
		for idx, value := range values {
			cell, err := excelize.CoordinatesToCellName(idx+1, row)
			if err != nil {
				t.Fatal(err)
			}
			if err = f.SetCellValue(sheet, cell, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	xhs := "https://www.xiaohongshu.com/user/profile/"
	put("小红书意向提报", 2, map[int]any{0: "2026-07-05", 1: "通过号", 2: "id1", 3: xhs + "aaa", 4: "1.2万", 5: "张三", 6: "通过", 7: "7.6", 8: "默认通过", 9: "7.6", 10: "通过", 12: "A", 13: "2026.7.7"})
	put("小红书意向提报", 3, map[int]any{0: "2026-07-06", 1: "不通过号", 2: "id2", 3: xhs + "bbb", 4: "800", 5: "李四", 6: "不通过", 8: "不符合准入标准"})
	put("小红书意向提报", 4, map[int]any{0: "2026-07-07", 1: "待终审号", 2: "id3", 3: xhs + "ccc", 5: "王五", 6: "通过"})
	put("抖音意向提报", 2, map[int]any{0: "2026-07-08", 1: "客户不过", 2: "id4", 3: "https://www.douyin.com/user/ddd", 4: "5万", 5: "赵六", 6: "通过", 7: "7.8", 9: "7.8", 10: "不通过", 11: "干货不足"})
	put("小红书账号提报表", 2, map[int]any{0: "2026-04-08", 1: "斜杠号", 2: "id5", 3: xhs + "eee", 4: "知识", 5: "89", 9: "/", 10: "通过", 12: "b"})
	put("小红书账号提报表", 3, map[int]any{1: "待分发号", 2: "id6", 3: xhs + "fff", 5: "1万", 6: "钱七", 9: "3.3 0", 10: "待审核"})
	put("抖音账号提报表", 2, map[int]any{0: "2026-09-22", 1: "较弱重复", 2: "same-1", 3: "https://www.douyin.com/user/same", 4: "分享", 5: "2万", 6: "孙八", 9: "2026.9.22", 10: "待审核"})
	put("抖音账号提报表", 3, map[int]any{0: "2026-09-22", 1: "无协议", 2: "id7", 3: "douyin.com/user/MS4wLjABAAAA1", 4: "教程", 5: "3万", 6: "周九", 9: "2026.9.23", 10: "通过", 12: "S", 13: "2026.9.24"})
	put("小红书已建联，未审核名单", 2, map[int]any{1: "蔡", 2: "回补日期", 3: "id8", 4: xhs + "ggg", 5: "10", 7: "1.1万", 8: "通过", 9: "7.9"})
	put("小红书已建联，未审核名单", 3, map[int]any{0: "2026-08-01", 4: xhs + "hhh"})
	put("小红书已建联，未审核名单", 4, map[int]any{0: "2026-08-02", 1: "蔡", 2: "已通过号", 3: "id10", 4: xhs + "iii", 5: "3", 7: "2万", 8: "通过", 12: "已通过", 14: "C", 16: "8.2"})
	put("抖音已建联，未审核名单", 2, map[int]any{0: "2026-06-01", 1: "蔡", 2: "较强重复", 3: "same-1", 4: "https://www.douyin.com/user/same", 5: "数码", 6: "10", 8: "4万", 10: "通过", 12: "B", 13: "6.3提交优先审核表"})
	path := t.TempDir() + "/summary.xlsx"
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestYuanRealFile(t *testing.T) {
	path := "/Users/huayuzulin/Desktop/予安&账号提报表.xlsx"
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	today := time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)
	rows, shape, err := ParseSummary(path, today, "yuan")
	if err != nil {
		t.Fatal(err)
	}
	report := summarize(rows, Options{File: path}, shape, "hash")
	reasons := map[string]int{}
	for _, item := range report.Anomalies {
		reasons[item.Reason]++
	}
	t.Log(report.Text())
	for reason, n := range reasons {
		t.Logf("异常 %d %s", n, reason)
	}
	want := map[string]int{
		"抖音意向提报表": 1107, "小红书意向提报表": 10622, "小红书提报表": 63460, "抖音提报表": 1771,
	}
	if report.Total != 76960 || len(report.Sheets) != 4 || report.Accepted != 76894 || report.DuplicateFile != 64 || report.Rejected != 2 || report.PendingReview != 3676 || report.InternalRejected != 522 || report.Exported != 72696 || report.CustomerApproved != 10772 || report.CustomerRejected != 22478 || report.PendingDistribution != 39446 {
		t.Fatalf("状态分布变化：\n%s", report.Text())
	}
	for _, sheet := range report.Sheets {
		if sheet.Total != want[sheet.Name] {
			t.Fatalf("%s 行数 %d，期望 %d", sheet.Name, sheet.Total, want[sheet.Name])
		}
	}
	if len(report.Anomalies) != 2 {
		t.Fatalf("异常 %d", len(report.Anomalies))
	}
}

func TestYuanWorkbook(t *testing.T) {
	path := writeYuanFixture(t)
	today := time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)
	rows, shape, err := ParseSummary(path, today, "yuan")
	if err != nil {
		t.Fatal(err)
	}
	if !shape.Summary || len(rows) != 7 {
		t.Fatalf("shape=%+v rows=%d", shape, len(rows))
	}
	byName := map[string]Row{}
	for _, row := range rows {
		byName[row.Nickname] = row
	}
	placeholder := byName["占位粉"]
	if placeholder.Followers != nil || placeholder.FansRaw != "1019" || !placeholder.Delivered() || placeholder.CustomerAudit != "" {
		t.Fatalf("占位粉 %+v", placeholder)
	}
	locked := byName["锁定号"]
	if locked.Followers == nil || *locked.Followers != 12000 || !locked.Delivered() || locked.CustomerAudit != "" {
		t.Fatalf("锁定号 %+v", locked)
	}
	internal := byName["内审驳回"]
	if !internal.InternalRejected || internal.Delivered() || internal.RejectReason != "不符合准入标准" || internal.Followers != nil {
		t.Fatalf("内审驳回 %+v", internal)
	}
	pending := byName["待审号"]
	if pending.UploadOK || pending.Followers == nil || *pending.Followers != 2000 || pending.Outcome != outcomeAccepted {
		t.Fatalf("待审号 %+v", pending)
	}
	customerNo := byName["客户不过"]
	if customerNo.CustomerAudit != customerRejected || customerNo.CustomerReason != "干货不足" || customerNo.Followers == nil || *customerNo.Followers != 11000 {
		t.Fatalf("客户不过 %+v", customerNo)
	}
	passed := byName["通过号"]
	if passed.Followers != nil || passed.FansRaw != "1091.0" || passed.CustomerAudit != customerApproved || passed.CustomerLevel != "A" {
		t.Fatalf("通过号 %+v", passed)
	}
	wait := byName["待分发"]
	if !wait.Delivered() || wait.CustomerAudit != "" || wait.Followers == nil || *wait.Followers != 5000 {
		t.Fatalf("待分发 %+v", wait)
	}
	report := summarize(rows, Options{File: path}, shape, "hash")
	if report.Total != 7 || report.PendingReview != 1 || report.InternalRejected != 1 || report.Exported != 5 || report.CustomerApproved != 1 || report.CustomerRejected != 1 || report.PendingDistribution != 3 || report.FollowersParsed != 4 || report.FollowersBlank != 3 {
		t.Fatalf("%s", report.Text())
	}
}

func TestYuanBlankReclaim(t *testing.T) {
	day := time.Date(2026, 9, 6, 0, 0, 0, 0, platform.Beijing)
	rows := []Row{
		{No: 1, Outcome: outcomeAccepted, Platform: "小红书", AccountID: "y4", URLKey: "https://www.xiaohongshu.com/user/profile/y4", SubmitOK: true, SubmitDate: day},
		{No: 2, Outcome: outcomeAccepted, Platform: "小红书", AccountID: "rej", URLKey: "https://www.xiaohongshu.com/user/profile/rej", SubmitOK: true, SubmitDate: day, InternalRejected: true},
		{No: 3, Outcome: outcomeAccepted, Platform: "抖音", AccountID: "free", URLKey: "https://www.douyin.com/user/free", SubmitOK: true, SubmitDate: day},
		{No: 4, Outcome: outcomeAccepted, Platform: "抖音", AccountID: "live", URLKey: "https://www.douyin.com/user/live", SubmitOK: true, SubmitDate: day},
	}
	hits := map[string]libraryHit{
		hitKey("小红书", "ID", "y4"):                                           {HasKey: true, Existing: ExistingKey{ImportKind: "HISTORY", SourceRowID: 11}},
		hitKey("小红书", "URL", "https://www.xiaohongshu.com/user/profile/y4"): {HasKey: true, Existing: ExistingKey{ImportKind: "HISTORY", SourceRowID: 12}},
		hitKey("小红书", "ID", "rej"):                                          {HasKey: true, Existing: ExistingKey{ImportKind: "HISTORY", SourceRowID: 13}},
		hitKey("抖音", "ID", "live"):                                          {HasKey: true, Existing: ExistingKey{ImportKind: "SUPPLIER", SourceRowID: 20, LiveAccount: true}, AccountHit: true, AccountOrgs: []string{"其他"}},
	}
	applyLibrary(rows, hits, true)
	if !rows[0].BlankReclaimed || !rows[0].SlashAsSubmit || !rows[0].Delivered() || len(rows[0].Reclaim) != 2 || rows[0].uploadKey() != "2026-09-06" {
		t.Fatalf("待审捞回 %+v", rows[0])
	}
	if rows[1].Outcome != outcomeDuplicate || rows[1].BlankReclaimed || rows[1].UploadOK {
		t.Fatalf("内审驳回不应捞回 %+v", rows[1])
	}
	if rows[2].UploadOK || rows[2].Outcome != outcomeAccepted || len(rows[2].Reclaim) != 0 {
		t.Fatalf("未命中应保持待审 %+v", rows[2])
	}
	if rows[3].Outcome != outcomeDuplicate || rows[3].BlankReclaimed {
		t.Fatalf("有效账号挡住 %+v", rows[3])
	}
	report := summarize(rows, Options{}, Shape{Summary: true}, "hash")
	if report.BlankReclaimed != 1 || !strings.Contains(report.Text(), "未提报按 / 捞回 1 行") {
		t.Fatal(report.Text())
	}
}

func writeYuanFixture(t *testing.T) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, name := range yuanSheetOrder {
		if i == 0 {
			f.SetSheetName("Sheet1", name)
			continue
		}
		if _, err := f.NewSheet(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range yuanSheetOrder {
		spec, ok := sheetSpec("", name)
		if !ok {
			t.Fatal(name)
		}
		for idx, title := range spec.headers {
			cell, err := excelize.CoordinatesToCellName(idx+1, 1)
			if err != nil {
				t.Fatal(err)
			}
			if title == "提报人" {
				title = "  提报人"
			}
			if title == "账号等级" {
				title = " 账号等级"
			}
			if err = f.SetCellValue(name, cell, title); err != nil {
				t.Fatal(err)
			}
		}
	}
	put := func(sheet string, row int, values map[int]any) {
		t.Helper()
		for idx, value := range values {
			cell, err := excelize.CoordinatesToCellName(idx+1, row)
			if err != nil {
				t.Fatal(err)
			}
			if err = f.SetCellValue(sheet, cell, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	dy := "https://www.douyin.com/user/"
	xhs := "https://www.xiaohongshu.com/user/profile/"
	put("抖音意向提报表", 2, map[int]any{0: "2026-09-01", 1: "占位粉", 2: "dy1", 3: dy + "a", 4: "1019", 5: "美食", 6: "甲", 8: "通过", 11: "2026-09-02", 12: "待审核"})
	put("抖音意向提报表", 3, map[int]any{0: "2026-09-03", 1: "锁定号", 2: "dy2", 3: dy + "b", 4: "1.2万", 5: "科普", 6: "乙", 8: "通过", 11: "2026-09-04", 12: "锁定"})
	put("抖音意向提报表", 4, map[int]any{0: "2026-09-05", 1: "内审驳回", 2: "dy3", 3: dy + "c", 4: "800", 5: "旅游", 6: "丙", 8: "不通过", 10: "不符合准入标准"})
	put("小红书意向提报表", 2, map[int]any{0: "2026-09-06", 1: "待审号", 2: "xhs1", 3: xhs + "d", 4: "2000", 5: "职场", 6: "丁"})
	put("小红书意向提报表", 3, map[int]any{0: "2026-09-07", 1: "客户不过", 2: "xhs2", 3: xhs + "e", 4: "1.1w", 5: "美食", 6: "戊", 8: "通过", 11: "2026-09-08", 12: "不通过", 13: "干货不足"})
	put("小红书提报表", 2, map[int]any{0: "2026-09-09", 1: "通过号", 2: "xhs3", 3: xhs + "f", 4: "1091.0", 5: "己", 7: "2026-09-10", 8: "通过", 10: "A", 11: "2026-09-11"})
	put("抖音提报表", 2, map[int]any{0: "2026-09-12", 1: "待分发", 2: "dy4", 3: dy + "g", 4: "5000", 5: "庚", 7: "2026-09-13", 8: "待复审"})
	path := t.TempDir() + "/yuan.xlsx"
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSummaryRetrialStaysPending(t *testing.T) {
	today := time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)
	spec, ok := sheetSpec("", "抖音账号提报表")
	if !ok || spec.retrialRejected {
		t.Fatal("汇总表布局不应把待复审当成不通过")
	}
	cols := make([]string, 14)
	cols[0] = "2026-09-18"
	cols[1] = "复审号"
	cols[2] = "id-retrial"
	cols[3] = "https://www.douyin.com/user/retrial"
	cols[5] = "1万"
	cols[9] = "2026-09-18"
	cols[10] = "待复审"
	cols[11] = "系统审核不通过"
	row := parseSummaryRow(1, 2, "抖音账号提报表", cols, today, spec)
	if row.CustomerAudit != "" || !row.Delivered() || row.Outcome != outcomeAccepted {
		t.Fatalf("汇总表待复审应保持待分发 %+v", row)
	}
}

func TestSibaierDyWorkbook(t *testing.T) {
	path := writeSibaierDyFixture(t)
	today := time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)
	rows, shape, err := ParseSummary(path, today, "sibaier-dy")
	if err != nil {
		t.Fatal(err)
	}
	if !shape.Summary || len(rows) != 6 {
		t.Fatalf("shape=%+v rows=%d", shape, len(rows))
	}
	byName := map[string]Row{}
	for _, row := range rows {
		byName[row.Nickname] = row
		if row.Platform != "抖音" || row.Reporter != "蔡" || row.Outcome != outcomeAccepted {
			t.Fatalf("%+v", row)
		}
	}
	pass := byName["通过号"]
	if pass.CustomerAudit != customerApproved || pass.CustomerLevel != "A" || pass.Category != "分享" || pass.Followers == nil || *pass.Followers != 60000 {
		t.Fatalf("通过号 %+v", pass)
	}
	if pass.dayKey() != "2026-09-18" || pass.uploadKey() != "2026-09-18" || pass.DistributeAt.Format(platform.DateLayout) != "2026-09-20" {
		t.Fatalf("通过号日期 %+v %s", pass.SubmitDate, pass.DistributeAt)
	}
	reject := byName["不通过号"]
	if reject.CustomerAudit != customerRejected || reject.CustomerReason != "与其它MCN机构重复" || reject.Followers != nil || reject.uploadKey() != "2026-09-20" {
		t.Fatalf("不通过号 %+v", reject)
	}
	withReason := byName["复审有原因"]
	if withReason.CustomerAudit != customerRejected || withReason.CustomerReason != "系统审核不通过" {
		t.Fatalf("复审有原因 %+v", withReason)
	}
	noReason := byName["复审无原因"]
	if noReason.CustomerAudit != customerRejected || noReason.CustomerReason != "系统审核不通过" {
		t.Fatalf("复审无原因 %+v", noReason)
	}
	wait := byName["待审核号"]
	if !wait.Delivered() || wait.CustomerAudit != "" || wait.Followers == nil || *wait.Followers != 30000 {
		t.Fatalf("待审核号 %+v", wait)
	}
	badFans := byName["坏粉丝"]
	if badFans.Followers != nil || badFans.FansRaw != "40.9" || badFans.CustomerAudit != customerRejected {
		t.Fatalf("坏粉丝 %+v", badFans)
	}
	report := summarize(rows, Options{File: path}, shape, "hash")
	if report.Total != 6 || report.CustomerApproved != 1 || report.CustomerRejected != 4 || report.PendingDistribution != 1 || report.FollowersBlank != 2 || report.PendingReview != 0 {
		t.Fatalf("%s", report.Text())
	}
}

func TestSibaierDyRealFile(t *testing.T) {
	path := "/Users/huayuzulin/Downloads/思佰尔&账号提报表.xlsx"
	if _, err := os.Stat(path); err != nil {
		t.Skip(err)
	}
	today := time.Date(2026, 10, 12, 0, 0, 0, 0, platform.Beijing)
	rows, shape, err := ParseSummary(path, today, "sibaier-dy")
	if err != nil {
		t.Fatal(err)
	}
	report := summarize(rows, Options{File: path}, shape, "hash")
	if report.Total != 3772 || report.Accepted != 3772 || report.Rejected != 0 || report.DuplicateFile != 0 || report.PendingReview != 0 || report.InternalRejected != 0 || report.Exported != 3772 || report.CustomerApproved != 1076 || report.CustomerRejected != 2571 || report.PendingDistribution != 125 || report.FollowersBlank != 11 || report.AmbiguousDates != 0 {
		t.Fatalf("状态分布变化：\n%s", report.Text())
	}
	wantLevels := map[string]int{"S": 98, "A": 211, "B": 759, "C": 8}
	for level, n := range wantLevels {
		if report.CustomerLevels[level] != n {
			t.Fatalf("等级 %s 为 %d，期望 %d", level, report.CustomerLevels[level], n)
		}
	}
	for _, row := range rows {
		if row.Platform != "抖音" || !row.SubmitOK || !row.UploadOK || !row.SubmitDate.Equal(row.UploadDate) {
			t.Fatalf("行 %d %+v", row.SheetRow, row)
		}
	}
}

func writeSibaierDyFixture(t *testing.T) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", "抖音账号提报表"); err != nil {
		t.Fatal(err)
	}
	spec, ok := sheetSpec("sibaier-dy", "抖音账号提报表")
	if !ok {
		t.Fatal("缺少 sibaier-dy 列定义")
	}
	for idx, title := range spec.headers {
		cell, err := excelize.CoordinatesToCellName(idx+1, 1)
		if err != nil {
			t.Fatal(err)
		}
		if title == "粉丝数" {
			title = " 粉丝数"
		}
		if err = f.SetCellValue("抖音账号提报表", cell, title); err != nil {
			t.Fatal(err)
		}
	}
	put := func(row int, values map[int]any) {
		t.Helper()
		for idx, value := range values {
			cell, err := excelize.CoordinatesToCellName(idx+1, row)
			if err != nil {
				t.Fatal(err)
			}
			if err = f.SetCellValue("抖音账号提报表", cell, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	dy := "https://www.douyin.com/user/"
	put(2, map[int]any{0: "通过号", 1: "id1", 2: dy + "a", 3: "分享", 4: "6.0万", 5: "蔡", 7: "9.18", 8: "通过", 10: "A", 11: "2026.9.20"})
	put(3, map[int]any{0: "不通过号", 1: "id2", 2: dy + "b", 3: "舞蹈", 4: "万", 5: "蔡", 7: "2026.9.20", 8: "不通过", 9: "与其它MCN机构重复"})
	put(4, map[int]any{0: "复审有原因", 1: "id3", 2: dy + "c", 3: "分享", 4: "1万", 5: "蔡", 7: "9.18", 8: "待复审", 9: "系统审核不通过"})
	put(5, map[int]any{0: "复审无原因", 1: "id4", 2: dy + "d", 3: "知识", 4: "2万", 5: "蔡", 7: "9.18", 8: "待复审"})
	put(6, map[int]any{0: "待审核号", 1: "id5", 2: dy + "e", 3: "美食", 4: "3万", 5: "蔡", 7: "9.18", 8: "待审核"})
	put(7, map[int]any{0: "坏粉丝", 1: "id6", 2: dy + "f", 3: "游戏", 4: "40.9", 5: "蔡", 7: "9.18", 8: "不通过", 9: "跨平台昵称重复"})
	path := t.TempDir() + "/sibaier-dy.xlsx"
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}
