package importjob

import (
	"beike/internal/normalize"
	"context"
	"github.com/xuri/excelize/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportBlockExpr(t *testing.T) {
	aliased := importBlockExpr("i")
	if !strings.Contains(aliased, "i.kind='HISTORY'") || !strings.Contains(aliased, "i.filename LIKE '台账回填 %'") {
		t.Fatal(aliased)
	}
	plain := importBlockExpr("")
	if strings.Contains(plain, ".") || !strings.Contains(plain, "ELSE 'SUPPLIER'") {
		t.Fatal(plain)
	}
}

func TestURLIdentity(t *testing.T) {
	cases := []struct {
		url, key string
		valid    bool
	}{{"https://xiaohongshu.com/user/profile/ABC/?xsec_token=123#share", "https://www.xiaohongshu.com/user/profile/ABC", true}, {"https://www.douyin.com/user/AbC", "https://www.douyin.com/user/AbC", true}, {"https://www.douyin.com.evil.test/user/abc", "", false}, {"https://v.douyin.com/abc", "", false}, {"https://www.douyin.com/video/123", "", false}}
	for _, c := range cases {
		_, key, e := normalize.HomepageURL(c.url)
		if (e == nil) != c.valid || key != c.key {
			t.Fatalf("%s: %q %v", c.url, key, e)
		}
	}
}
func TestFollowers(t *testing.T) {
	for input, want := range map[string]int64{"48W": 480000, "1.2万": 12000, "0": 0, "1234": 1234} {
		v, e := followers(input)
		if e != nil || v == nil || *v != want {
			t.Fatal(input, v, e)
		}
	}
	for _, input := range []string{"1.2", "-1", "abc", "1.00001万"} {
		if _, e := followers(input); e == nil {
			t.Fatal("accepted", input)
		}
	}
	if v, e := followers(""); v != nil || e != nil {
		t.Fatal("empty should be allowed")
	}
}
func fixture(t *testing.T, values [][]any) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, row := range values {
		axis, _ := excelize.CoordinatesToCellName(1, i+1)
		if e := f.SetSheetRow("Sheet1", axis, &row); e != nil {
			t.Fatal(e)
		}
	}
	path := filepath.Join(t.TempDir(), "fixture.xlsx")
	if e := f.SaveAs(path); e != nil {
		t.Fatal(e)
	}
	return path
}
func supplierHeader() []any {
	return []any{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数", "类目", "提报人"}
}
func TestSingleWorkbookUsesSupplierRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "single.xlsx")
	cells := []string{"4.27", "单条账号", "abc123", "https://www.douyin.com/user/abc123", "1.2万", "", "美妆", "张三"}
	if e := writeSupplierWorkbook(path, cells); e != nil {
		t.Fatal(e)
	}
	rows, e := parseWorkbook(context.Background(), path, "SUPPLIER", admissionRules{})
	if e != nil || len(rows) != 1 || rows[0].Outcome != "ACCEPTED" || rows[0].Platform != "抖音" {
		t.Fatalf("%v %+v", e, rows)
	}
	bad := filepath.Join(t.TempDir(), "bad.xlsx")
	cells[3] = "https://v.douyin.com/abc"
	if e = writeSupplierWorkbook(bad, cells); e != nil {
		t.Fatal(e)
	}
	rows, e = parseWorkbook(context.Background(), bad, "SUPPLIER", admissionRules{})
	if e != nil || rows[0].Outcome != "REJECTED" || !strings.Contains(rows[0].Reason, "链接") {
		t.Fatalf("%v %+v", e, rows)
	}
}
func TestSupplierPrecisionAndUnlimited(t *testing.T) {
	p := fixture(t, [][]any{supplierHeader(), {4.27, "文本长ID", "00123456789012345678", "https://www.douyin.com/user/a", "", "", "美妆", "张三"}, {4.27, "数字长ID", 1234567890123456, "https://www.douyin.com/user/b", 12, "", "美妆", "张三"}, {4.27, "格式错误", "id3", "https://www.douyin.com/user/c", "1.2", "", "美妆", "张三"}})
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", admissionRules{})
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 3 || rows[0].Outcome != "ACCEPTED" || rows[0].ID != "00123456789012345678" || rows[1].Outcome != "REJECTED" || rows[2].Outcome != "REJECTED" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
}
func TestMissingURLHistory(t *testing.T) {
	p := fixture(t, [][]any{{"平台", "账号昵称", "主页链接", "id"}, {"抖音", "ID历史", "", "abc"}})
	rows, e := parseWorkbook(context.Background(), p, "HISTORY", admissionRules{})
	if e != nil || rows[0].Outcome != "ACCEPTED" {
		t.Fatal(rows, e)
	}
}
func historyFixture(t *testing.T) string {
	t.Helper()
	return fixture(t, [][]any{{"平台", "账号昵称", "主页链接", "id"}, {"小红书", "历史账号", "https://www.xiaohongshu.com/user/profile/abc", "abc"}})
}
func TestHistoryIgnoresHiddenSheet(t *testing.T) {
	p := historyFixture(t)
	f, e := excelize.OpenFile(p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.NewSheet("大众点评+携程"); e != nil {
		t.Fatal(e)
	}
	if e = f.SetCellValue("大众点评+携程", "A1", "空表残留"); e != nil {
		t.Fatal(e)
	}
	if e = f.SetSheetVisible("大众点评+携程", false); e != nil {
		t.Fatal(e)
	}
	if e = f.Save(); e != nil {
		t.Fatal(e)
	}
	f.Close()
	rows, e := parseWorkbook(context.Background(), p, "HISTORY", admissionRules{})
	if e != nil || len(rows) != 1 || rows[0].Outcome != "ACCEPTED" || rows[0].ID != "abc" {
		t.Fatal(rows, e)
	}
}
func TestHistoryRejectsTwoVisibleSheets(t *testing.T) {
	p := historyFixture(t)
	f, e := excelize.OpenFile(p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.NewSheet("第二张"); e != nil {
		t.Fatal(e)
	}
	if e = f.SetCellValue("第二张", "A1", "平台"); e != nil {
		t.Fatal(e)
	}
	if e = f.Save(); e != nil {
		t.Fatal(e)
	}
	f.Close()
	_, e = parseWorkbook(context.Background(), p, "HISTORY", admissionRules{})
	if e == nil || e.Error() != "请仅保留一张数据工作表" {
		t.Fatal(e)
	}
}
func TestFormulaRejected(t *testing.T) {
	p := fixture(t, [][]any{supplierHeader(), {4.27, "作者", "abc", "https://www.douyin.com/user/a", 0, "", "美妆", "张三"}})
	f, e := excelize.OpenFile(p)
	if e != nil {
		t.Fatal(e)
	}
	f.SetCellFormula("Sheet1", "E2", "1+1")
	f.Save()
	f.Close()
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", admissionRules{})
	if e != nil || rows[0].Outcome != "REJECTED" {
		t.Fatal(rows, e)
	}
}
func TestProvidedSupplier(t *testing.T) {
	p := "../docs/供应商提报模板.xlsx"
	if _, e := os.Stat(p); e != nil {
		t.Skip("template unavailable")
	}
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", admissionRules{})
	if e != nil {
		if strings.Contains(e.Error(), "表头") {
			t.Skip(e.Error())
		}
		t.Fatal(e)
	}
	if len(rows) != 119 {
		t.Fatalf("expected 119 rows, got %d", len(rows))
	}
}

func TestStrictSupplierFields(t *testing.T) {
	header := supplierHeader()
	p := fixture(t, [][]any{header, {"1999-01-01", "有效", "good", "https://www.douyin.com/user/good", 0, 0, "美妆", "张三"}, {"", "作品错误", "badworks", "https://www.douyin.com/user/badworks", 0, "-1", "美妆", "张三"}, {"", "粉丝错误", "badfans", "https://www.douyin.com/user/badfans", "1/2W", 0, "美妆", "张三"}, {"", "缺提报人", "noreporter", "https://www.douyin.com/user/noreporter", 0, 0, "美妆", ""}})
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", admissionRules{})
	if e != nil || len(rows) != 4 || rows[0].Outcome != "ACCEPTED" || rows[0].Category != "美妆" || rows[0].Reporter != "张三" || rows[1].Outcome != "REJECTED" || rows[2].Outcome != "REJECTED" || rows[3].Outcome != "REJECTED" {
		t.Fatal(rows, e)
	}
	header[0] = " 提报日期"
	if _, e = parseWorkbook(context.Background(), fixture(t, [][]any{header}), "SUPPLIER", admissionRules{}); e == nil {
		t.Fatal("altered header accepted")
	}
}

func TestHeaderMustMatchTemplate(t *testing.T) {
	six := []any{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数"}
	if _, e := parseWorkbook(context.Background(), fixture(t, [][]any{six, {"", "a", "id", "https://www.douyin.com/user/a", 0, 0}}), "SUPPLIER", admissionRules{}); e == nil || !strings.Contains(e.Error(), "表头") {
		t.Fatal(e)
	}
	history := []any{"平台", "账号昵称", "主页链接", "id", "上传时间"}
	if _, e := parseWorkbook(context.Background(), fixture(t, [][]any{history, {"抖音", "a", "https://www.douyin.com/user/a", "id", "2026-10-10"}}), "HISTORY", admissionRules{}); e == nil || !strings.Contains(e.Error(), "表头") {
		t.Fatal(e)
	}
}

func TestAdmissionByPlatform(t *testing.T) {
	header := supplierHeader()
	rules := admissionRules{MinFollowersDouyin: 1000, MinFollowersXiaohongshu: 500, MinFollowersBilibili: 800, MinWorks: 50}
	p := fixture(t, [][]any{header,
		{"2026-10-09", "抖音达标", "dy-ok", "https://www.douyin.com/user/dy-ok", 1000, 50, "美妆", "张三"},
		{"2026-10-09", "抖音粉丝不足", "dy-low", "https://www.douyin.com/user/dy-low", 999, 50, "美妆", "张三"},
		{"2026-10-09", "小红书达标", "xhs-ok", "https://www.xiaohongshu.com/user/profile/xhs-ok", 500, 50, "美妆", "张三"},
		{"2026-10-09", "作品不足", "works-low", "https://www.douyin.com/user/works-low", 2000, 49, "美妆", "张三"},
		{"2026-10-09", "B站达标", "bili-ok", "https://space.bilibili.com/10001", 800, 50, "美妆", "张三"},
		{"2026-10-09", "B站粉丝不足", "bili-low", "https://space.bilibili.com/10002", 799, 50, "美妆", "张三"},
	})
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", rules)
	if e != nil || len(rows) != 6 {
		t.Fatal(rows, e)
	}
	if rows[0].Outcome != "ACCEPTED" || rows[1].Outcome != "REJECTED" || rows[2].Outcome != "ACCEPTED" || rows[3].Outcome != "REJECTED" || rows[4].Outcome != "ACCEPTED" || rows[5].Outcome != "REJECTED" {
		t.Fatalf("unexpected outcomes: %+v", rows)
	}
	if !strings.Contains(rows[1].Reason, "抖音") || !strings.Contains(rows[3].Reason, "作品数不能低于 50") || !strings.Contains(rows[5].Reason, "B站") {
		t.Fatalf("unexpected reasons: %+v", rows)
	}
}

func TestBilibiliPlatform(t *testing.T) {
	for _, alias := range []string{"B站", " BiLiBiLi ", "哔哩哔哩"} {
		if got := normalize.Platform(alias); got != "B站" {
			t.Errorf("Platform(%q) = %q", alias, got)
		}
	}
	site, key, err := normalize.HomepageURL("https://space.bilibili.com/123/?spm_id_from=test")
	if err != nil || site != "B站" || key != "https://space.bilibili.com/123" {
		t.Fatalf("unexpected B站 homepage result: %q %q %v", site, key, err)
	}
	for _, raw := range []string{"https://space.bilibili.com/abc", "https://www.bilibili.com/video/BV123"} {
		if _, _, err := normalize.HomepageURL(raw); err == nil {
			t.Errorf("accepted invalid homepage %q", raw)
		}
	}
}

func TestSupplierURLTruncatedAndEmojiRejected(t *testing.T) {
	dyRaw := "https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN?from_tab_name=main&vid=7676796725859749139"
	dyWant := "https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN"
	xhsRaw := "https://www.xiaohongshu.com/user/profile/6904e69f0000000037033b4b?xsec_token=AB-3GDICTZQHlXhYM8BF6pkppkX7J39EB0ZBZeG3TEPPU=&xsec_source=pc_user"
	xhsWant := "https://www.xiaohongshu.com/user/profile/6904e69f0000000037033b4b"

	p := fixture(t, [][]any{
		supplierHeader(),
		{"2026-11-20", "黑俊❤️(六郎）", "id-emoji-1", dyRaw, 1000, 10, "生活", "张三"},
		{"2026-11-20", "黑俊(六郎）", "id-clean-1", dyRaw, 1000, 10, "生活", "张三"},
		{"2026-11-20", "正常小红书", "id-clean-2", xhsRaw, 1000, 10, "生活", "张三"},
	})
	rows, err := parseWorkbook(context.Background(), p, "SUPPLIER", admissionRules{})
	if err != nil || len(rows) != 3 {
		t.Fatalf("parseWorkbook failed: %v %+v", err, rows)
	}
	if rows[0].Outcome != "REJECTED" || !strings.Contains(rows[0].Reason, "表情符号") {
		t.Fatalf("emoji row should be rejected, got: %+v", rows[0])
	}
	if rows[1].Outcome != "ACCEPTED" || rows[1].URL != dyWant || rows[1].Key != dyWant {
		t.Fatalf("douyin clean row failed or URL not truncated: %+v", rows[1])
	}
	if rows[2].Outcome != "ACCEPTED" || rows[2].URL != xhsWant || rows[2].Key != xhsWant {
		t.Fatalf("xiaohongshu row failed or URL not truncated: %+v", rows[2])
	}

	// 单条提报底层同样写入工作簿并走 parseWorkbook。
	singleBad := filepath.Join(t.TempDir(), "single_emoji.xlsx")
	if err := writeSupplierWorkbook(singleBad, []string{"2026-11-20", "黑俊❤️(六郎）", "id-s1", dyRaw, "1000", "10", "生活", "张三"}); err != nil {
		t.Fatal(err)
	}
	sRows, err := parseWorkbook(context.Background(), singleBad, "SUPPLIER", admissionRules{})
	if err != nil || len(sRows) != 1 || sRows[0].Outcome != "REJECTED" || !strings.Contains(sRows[0].Reason, "表情符号") {
		t.Fatalf("single emoji should be rejected: %v %+v", err, sRows)
	}
	singleOK := filepath.Join(t.TempDir(), "single_ok.xlsx")
	if err := writeSupplierWorkbook(singleOK, []string{"2026-11-20", "黑俊(六郎）", "id-s2", xhsRaw, "1000", "10", "生活", "张三"}); err != nil {
		t.Fatal(err)
	}
	sOKRows, err := parseWorkbook(context.Background(), singleOK, "SUPPLIER", admissionRules{})
	if err != nil || len(sOKRows) != 1 || sOKRows[0].Outcome != "ACCEPTED" || sOKRows[0].URL != xhsWant {
		t.Fatalf("single clean should be accepted with truncated URL: %v %+v", err, sOKRows)
	}
}
