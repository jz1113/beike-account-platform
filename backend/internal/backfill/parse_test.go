package backfill

import (
	"os"
	"testing"
	"time"

	"beike/internal/platform"

	"github.com/xuri/excelize/v2"
)

func TestLedgerDates(t *testing.T) {
	cases := map[string]string{
		"9.3":       "2026-09-30",
		"9.30":      "2026-09-30",
		"10.4":      "2026-10-04",
		"10.9":      "2026-10-09",
		"10.90":     "2026-10-09",
		"9.18":      "2026-09-18",
		"2026.9.20": "2026-09-20",
		"2026.10.9": "2026-10-09",
	}
	for raw, want := range cases {
		got, ok := parseLedgerDate(raw, true)
		if !ok || got.Format(platform.DateLayout) != want {
			t.Fatalf("%s -> %s %v，期望 %s", raw, got.Format(platform.DateLayout), ok, want)
		}
	}
	if _, ok := parseLedgerDate("未审核", true); ok {
		t.Fatal("未审核不是日期")
	}
	if _, ok := parseMonthDay("10.32"); ok {
		t.Fatal("10 月 32 日应无效")
	}
}

func TestFollowers(t *testing.T) {
	if got := parseFollowers("56.4w"); got == nil || *got != 564000 {
		t.Fatal(got)
	}
	if got := parseFollowers("1.2万"); got == nil || *got != 12000 {
		t.Fatal(got)
	}
	if got := parseFollowers("21000"); got == nil || *got != 21000 {
		t.Fatal(got)
	}
	for _, raw := range []string{"", "89", "89.3", "8600个", "8.4k", "2.2.万", "8000+", "6q"} {
		if parseFollowers(raw) != nil {
			t.Fatal("应记为—", raw)
		}
	}
}

func TestHomepageRepair(t *testing.T) {
	home, key, site, pgy, broken := resolveHomepage("https://pgy.xiaohongshu.com/solar/pre-trade/blogger-detail/6004ddc5000000000101e58d?track_id=1", "小红书", false)
	if !pgy || broken || site != "小红书" || key != "https://www.xiaohongshu.com/user/profile/6004ddc5000000000101e58d" || home != key {
		t.Fatal(home, key, site, pgy, broken)
	}
	home, key, _, pgy, broken = resolveHomepage("https://www.douyin.com/user/MS4wLjABAAAA1@2.com :4pm", "抖音", true)
	if !broken || pgy || key != "" || home == "" {
		t.Fatal(home, key, broken)
	}
	_, key, _, _, broken = resolveHomepage("https://www.xiaohongshu.com/explore/67c69c0d0000000029018a86", "小红书", false)
	if key != "" || broken {
		t.Fatal("未提报的无效主页不能保留", key, broken)
	}
}

func TestFileDedupKeepsSubmitted(t *testing.T) {
	rows := []Row{
		{No: 2, Outcome: outcomeAccepted, Platform: "抖音", AccountID: "a", URLKey: "https://www.douyin.com/user/a"},
		{No: 3, Outcome: outcomeAccepted, Platform: "抖音", AccountID: "a", URLKey: "https://www.douyin.com/user/a", UploadOK: true},
	}
	applyFileDedup(rows)
	if rows[0].Outcome != outcomeDuplicate || rows[1].Outcome != outcomeAccepted {
		t.Fatalf("应保留已提报的后一行: %+v", rows)
	}
}

func TestLibraryReclaimOnlySubmitted(t *testing.T) {
	rows := []Row{
		{No: 2, Outcome: outcomeAccepted, Platform: "抖音", AccountID: "old", URLKey: "https://www.douyin.com/user/old", UploadOK: true},
		{No: 3, Outcome: outcomeAccepted, Platform: "抖音", AccountID: "fresh", URLKey: "https://www.douyin.com/user/fresh"},
		{No: 4, Outcome: outcomeAccepted, Platform: "小红书", AccountID: "hist", URLKey: "https://www.xiaohongshu.com/user/profile/hist"},
		{No: 5, Outcome: outcomeAccepted, Platform: "抖音", AccountID: "live", URLKey: "https://www.douyin.com/user/live", UploadOK: true},
	}
	hits := map[string]libraryHit{
		hitKey("抖音", "ID", "old"):                                             {HasKey: true, Existing: ExistingKey{ImportKind: "HISTORY", SourceRowID: 11}},
		hitKey("抖音", "URL", "https://www.douyin.com/user/old"):                {HasKey: true, Existing: ExistingKey{ImportKind: "HISTORY", SourceRowID: 12}},
		hitKey("小红书", "ID", "hist"):                                           {HasKey: true, Existing: ExistingKey{ImportKind: "HISTORY", SourceRowID: 13}},
		hitKey("小红书", "URL", "https://www.xiaohongshu.com/user/profile/hist"): {HasKey: true, Existing: ExistingKey{ImportKind: "HISTORY", SourceRowID: 13}},
		hitKey("抖音", "ID", "live"):                                            {HasKey: true, Existing: ExistingKey{ImportKind: "SUPPLIER", SourceRowID: 20, LiveAccount: true}},
	}
	applyLibrary(rows, hits)
	if rows[0].Outcome != outcomeAccepted || len(rows[0].Reclaim) != 2 {
		t.Fatalf("已提报应捞回: %+v", rows[0])
	}
	if rows[1].Outcome != outcomeAccepted || len(rows[1].Reclaim) != 0 {
		t.Fatal(rows[1])
	}
	if rows[2].Outcome != outcomeDuplicate {
		t.Fatal(rows[2])
	}
	if rows[3].Outcome != outcomeDuplicate || len(rows[3].Reclaim) != 0 {
		t.Fatalf("有效账号占用不能捞回: %+v", rows[3])
	}
}

func TestParseWorkbook(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	header := []any{"提报日期", "平台", "账号昵称", "账号id", "主页链接", "粉丝量", "提报人", "备注", "上传日期", "后台审核", "备注", " 账号等级", "同步等级时间"}
	if err := f.SetSheetRow("Sheet1", "A1", &header); err != nil {
		t.Fatal(err)
	}
	style, err := f.NewStyle(&excelize.Style{NumFmt: 14})
	if err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"9.3", "抖音", "九月", "id-sep", "https://www.douyin.com/user/sep", "1.5w", "荭芯", "", "9.18", "不通过", "原因", "", ""},
		{"10.4", "小红书", "十月", "id-oct", "https://www.xiaohongshu.com/user/profile/oct", "89", "红帆", "", "未审核", "", "", "", ""},
		{time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), "抖音", "日期", "id-date", "https://www.douyin.com/user/date", 21000, "荭芯", "", "2026.10.9", "通过", "", "\nS", "2026.10.9"},
		{"10.9", "抖音", "", "id-empty", "https://www.douyin.com/user/empty", "", "荭芯", "", "", "", "", "", ""},
	}
	for i, row := range rows {
		axis, _ := excelize.CoordinatesToCellName(1, i+2)
		if err = f.SetSheetRow("Sheet1", axis, &row); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.SetCellStyle("Sheet1", "A4", "A4", style); err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/ledger.xlsx"
	if err = f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseFile(path, time.Date(2026, 10, 10, 0, 0, 0, 0, platform.Beijing))
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 4 {
		t.Fatal(len(parsed))
	}
	if parsed[0].SubmitDate.Format(platform.DateLayout) != "2026-09-30" || parsed[0].CustomerAudit != customerRejected || parsed[0].Followers == nil || *parsed[0].Followers != 15000 {
		t.Fatalf("%+v", parsed[0])
	}
	if !parsed[1].PendingReview || parsed[1].Followers != nil || parsed[1].SubmitDate.Format(platform.DateLayout) != "2026-10-04" {
		t.Fatalf("%+v", parsed[1])
	}
	if parsed[2].SubmitDate.Format(platform.DateLayout) != "2026-10-05" || parsed[2].CustomerLevel != "S" || parsed[2].CustomerAudit != customerApproved || parsed[2].Followers == nil || *parsed[2].Followers != 21000 {
		t.Fatalf("%+v", parsed[2])
	}
	if parsed[3].Outcome != outcomeRejected {
		t.Fatal(parsed[3])
	}
	if parsed[0].Raw[5] != "" || parsed[0].Raw[7] != "荭芯" || parsed[0].Raw[11] != "不通过" {
		t.Fatal(parsed[0].Raw)
	}
}

func TestHongxinLedgerShape(t *testing.T) {
	path := "/Users/huayuzulin/Desktop/荭芯.xlsx"
	if _, err := os.Stat(path); err != nil {
		t.Skip(path)
	}
	rows, err := ParseFile(path, time.Date(2026, 10, 10, 0, 0, 0, 0, platform.Beijing))
	if err != nil {
		t.Fatal(err)
	}
	accepted, rejected, fileDup, libraryDup := countOutcomes(rows)
	if len(rows) != 11366 || accepted != 11351 || rejected != 4 || fileDup != 11 || libraryDup != 0 {
		for _, row := range rows {
			if row.Outcome == outcomeRejected {
				t.Log(row.No, row.Reason, row.AccountID, row.Homepage)
			}
		}
		t.Fatalf("行数 %d 接受 %d 异常 %d 文件重复 %d 库重复 %d", len(rows), accepted, rejected, fileDup, libraryDup)
	}
	var submitted, pending, blank, pgy, broken int
	days := map[string]int{}
	for _, row := range rows {
		if row.SubmitOK {
			days[row.dayKey()]++
		}
		if row.Pgy {
			pgy++
		}
		if row.Outcome != outcomeAccepted {
			continue
		}
		switch {
		case row.UploadOK:
			submitted++
		case row.PendingReview:
			pending++
		default:
			blank++
		}
		if row.BrokenKept {
			broken++
		}
	}
	if submitted != 8094 || pending != 46 || blank != 3211 || pgy != 8 || broken != 166 {
		t.Fatalf("已提报 %d 未审核 %d 空白 %d 蒲公英 %d 损坏主页 %d", submitted, pending, blank, pgy, broken)
	}
	for _, row := range rows {
		if row.AccountID == "9770080970" {
			if !row.PlatformFromLink || row.Platform != "小红书" || row.Outcome != outcomeAccepted || row.Raw[8] != "抖音" {
				t.Fatalf("平台与主页不一致的行未按主页更正: %+v", row)
			}
		}
	}
	if days["2026-09-30"] != 8 || days["2026-10-04"] != 1004 {
		t.Fatalf("9.3 与 10.4 的日期归并不对: %v", days)
	}
}
