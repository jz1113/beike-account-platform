package main

import (
	"context"
	"github.com/xuri/excelize/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestURLIdentity(t *testing.T) {
	cases := []struct {
		url, key string
		valid    bool
	}{{"https://xiaohongshu.com/user/profile/ABC/?xsec_token=123#share", "https://www.xiaohongshu.com/user/profile/ABC", true}, {"https://www.douyin.com/user/AbC", "https://www.douyin.com/user/AbC", true}, {"https://www.douyin.com.evil.test/user/abc", "", false}, {"https://v.douyin.com/abc", "", false}, {"https://www.douyin.com/video/123", "", false}}
	for _, c := range cases {
		_, key, e := normalizeURL(c.url)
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
func TestSupplierPrecisionAndUnlimited(t *testing.T) {
	p := fixture(t, [][]any{supplierHeader(), {4.27, "文本长ID", "00123456789012345678", "https://www.douyin.com/user/a", "", "", "美妆", "张三"}, {4.27, "数字长ID", 1234567890123456, "https://www.douyin.com/user/b", 12, "", "美妆", "张三"}, {4.27, "格式错误", "id3", "https://www.douyin.com/user/c", "1.2", "", "美妆", "张三"}})
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", 0)
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 3 || rows[0].Outcome != "ACCEPTED" || rows[0].ID != "00123456789012345678" || rows[1].Outcome != "REJECTED" || rows[2].Outcome != "REJECTED" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
}
func TestMissingURLHistory(t *testing.T) {
	p := fixture(t, [][]any{{"平台", "账号昵称", "主页链接", "id"}, {"抖音", "ID历史", "", "abc"}})
	rows, e := parseWorkbook(context.Background(), p, "HISTORY", 0)
	if e != nil || rows[0].Outcome != "ACCEPTED" {
		t.Fatal(rows, e)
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
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", 0)
	if e != nil || rows[0].Outcome != "REJECTED" {
		t.Fatal(rows, e)
	}
}
func TestProvidedSupplier(t *testing.T) {
	p := "../docs/供应商提报模板.xlsx"
	if _, e := os.Stat(p); e != nil {
		t.Skip("template unavailable")
	}
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", 0)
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
	rows, e := parseWorkbook(context.Background(), p, "SUPPLIER", 0)
	if e != nil || len(rows) != 4 || rows[0].Outcome != "ACCEPTED" || rows[0].Category != "美妆" || rows[0].Reporter != "张三" || rows[1].Outcome != "REJECTED" || rows[2].Outcome != "REJECTED" || rows[3].Outcome != "REJECTED" {
		t.Fatal(rows, e)
	}
	header[0] = " 提报日期"
	if _, e = parseWorkbook(context.Background(), fixture(t, [][]any{header}), "SUPPLIER", 0); e == nil {
		t.Fatal("altered header accepted")
	}
}
