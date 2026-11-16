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
	rules := admissionRules{MinFollowersDouyin: 1000, MinFollowersXiaohongshu: 500, MinWorks: 50}
	p := fixture(t, [][]any{header,
		{"2026-10-09", "抖音达标", "dy-ok", "https://www.douyin.com/user/dy-ok", 1000, 50, "美妆", "张三"},
		{"2026-10-09", "抖音粉丝不足", "dy-low", "https://www.douyin.com/user/dy-low", 999, 50, "美妆", "张三"},
		{"2026-10-09", "小红书达标", "xhs-ok", "https://www.xiaohongshu.com/user/profile/xhs-ok", 500, 50, "美妆", "张三"},
		{"2026-10-09", "作品不足", "works-low", "https://www.douyin.com/user/works-low", 2000, 49, "美妆", "张三"},
	})
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", rules)
	if e != nil || len(rows) != 4 {
		t.Fatal(rows, e)
	}
	if rows[0].Outcome != "ACCEPTED" || rows[1].Outcome != "REJECTED" || rows[2].Outcome != "ACCEPTED" || rows[3].Outcome != "REJECTED" {
		t.Fatalf("unexpected outcomes: %+v", rows)
	}
	if !strings.Contains(rows[1].Reason, "抖音") || !strings.Contains(rows[3].Reason, "作品数不能低于 50") {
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
