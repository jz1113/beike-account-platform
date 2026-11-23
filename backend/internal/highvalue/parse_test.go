package highvalue

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestParseTextAndDeduplication(t *testing.T) {
	input := "昵称,链接\n" +
		"抖音达人A,https://www.douyin.com/user/abc-1?from=share\n" +
		"带逗号,达人B,https://www.xiaohongshu.com/user/profile/xhs123/\n" +
		"重复链接，https://douyin.com/user/abc-1\n" +
		"无效链接,https://evil.test/user/1\n" +
		",https://www.douyin.com/user/missing-name\n"

	rows, err := ParseText(input)
	if err != nil {
		t.Fatalf("ParseText error: %v", err)
	}
	if len(rows) != 5 {
		t.Fatalf("got %d rows, want 5", len(rows))
	}
	if rows[0].Platform != "抖音" || rows[0].URLKey != "https://www.douyin.com/user/abc-1" || rows[0].ExternalID != "abc-1" || rows[0].Reason != "" {
		t.Fatalf("unexpected row 0: %+v", rows[0])
	}
	if rows[1].Nickname != "带逗号,达人B" || rows[1].Platform != "小红书" || rows[1].URLKey != "https://www.xiaohongshu.com/user/profile/xhs123" || rows[1].Reason != "" {
		t.Fatalf("unexpected row 1: %+v", rows[1])
	}
	if rows[2].Reason == "" {
		t.Fatal("expected duplicate link to be flagged")
	}
	if rows[3].Reason == "" {
		t.Fatal("expected invalid domain to be rejected")
	}
	if rows[4].Reason != "昵称不能为空" {
		t.Fatalf("expected empty nickname error, got %q", rows[4].Reason)
	}
}

func TestParseCSVAndWorkbook(t *testing.T) {
	csvData := append([]byte{0xEF, 0xBB, 0xBF}, []byte("链接,昵称\nhttps://space.bilibili.com/987654?spm_id_from=1,B站UP主\n")...)
	csvRows, err := ParseCSV(csvData)
	if err != nil {
		t.Fatalf("ParseCSV error: %v", err)
	}
	if len(csvRows) != 1 || csvRows[0].Platform != "B站" || csvRows[0].Nickname != "B站UP主" || csvRows[0].URLKey != "https://space.bilibili.com/987654" {
		t.Fatalf("unexpected csv row: %+v", csvRows)
	}

	dir := t.TempDir()
	bookPath := filepath.Join(dir, "hv.xlsx")
	f := excelize.NewFile()
	if err := f.SetSheetRow("Sheet1", "A1", &[]any{"达人1", "https://www.douyin.com/user/u-1"}); err != nil {
		t.Fatal(err)
	}
	if err := f.SaveAs(bookPath); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	xlRows, err := ParseWorkbook(context.Background(), bookPath)
	if err != nil {
		t.Fatalf("ParseWorkbook headless fallback error: %v", err)
	}
	if len(xlRows) != 1 || xlRows[0].Nickname != "达人1" || xlRows[0].ExternalID != "u-1" {
		t.Fatalf("unexpected workbook row: %+v", xlRows)
	}
}

func TestBuildTemplateHeaderOnly(t *testing.T) {
	f, err := BuildTemplate()
	if err != nil {
		t.Fatalf("BuildTemplate error: %v", err)
	}
	defer f.Close()
	rows, err := f.GetRows("Sheet1")
	if err != nil {
		t.Fatalf("GetRows error: %v", err)
	}
	if len(rows) != 1 || len(rows[0]) != 2 || rows[0][0] != "昵称" || rows[0][1] != "链接" {
		t.Fatalf("template should contain header only, got: %+v", rows)
	}
}
