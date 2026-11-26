package importtemplate

import (
	"archive/zip"
	"bytes"
	"io"
	"slices"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestSanitizeWorkbookStripsUnusedSharedStrings(t *testing.T) {
	// 构造一个带未使用共享字符串（模拟 Excel 删除第 2 行数据后残留的 sharedStrings）的 13 列模板
	f := excelize.NewFile()
	defer f.Close()
	headers := []string{
		"平台", "账号名称", "作者名称", "领域", "主页链接", "操作时间", "关联时间", "作者等级",
		"哔哩哔哩授权状态", "抖音授权状态", "小红书授权状态", "大众点评授权状态", "携程授权状态",
	}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		if err := f.SetCellStr("Sheet1", cell, h); err != nil {
			t.Fatal(err)
		}
	}
	// 先写入第 2 行再删除第 2 行内容，或直接注入未引用的 sharedStrings
	raw, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	withUnused := injectUnusedSharedString(t, raw.Bytes(), "残留的敏感数据行文字")

	clean, gotHeaders, err := sanitizeWorkbook(withUnused, QuarkCustomer)
	if err != nil {
		t.Fatalf("sanitizeWorkbook failed: %v", err)
	}
	if !slices.Equal(gotHeaders, headers) {
		t.Fatalf("headers mismatch: got=%v want=%v", gotHeaders, headers)
	}
	insp, err := validateArchive(clean, QuarkCustomer)
	if err != nil {
		t.Fatalf("validateArchive on clean failed: %v", err)
	}
	if insp.sharedStrings != len(insp.usedStrings) {
		t.Fatalf("expected unused strings stripped, got shared=%d used=%d", insp.sharedStrings, len(insp.usedStrings))
	}
	if bytes.Contains(clean, []byte("残留的敏感数据行文字")) {
		t.Fatal("cleaned workbook still contains unused shared string")
	}
	readBack, err := readUploadHeaders(clean, QuarkCustomer)
	if err != nil || !slices.Equal(readBack, headers) {
		t.Fatalf("readUploadHeaders after clean failed: %v %v", err, readBack)
	}

	// 验证未使用的文字在 sharedStrings 最前面时，单元格索引能够正确重映射。
	withFrontUnused := injectUnusedSharedString(t, raw.Bytes(), "头部残留旧数据")
	// 同步把 <v> 索引 +1 模拟原有 index 0 被占用的情况
	withShiftedIndex := shiftFirstSharedStringInTest(t, withFrontUnused, "头部残留旧数据")
	cleanFront, gotFront, err := sanitizeWorkbook(withShiftedIndex, QuarkCustomer)
	if err != nil || !slices.Equal(gotFront, headers) {
		t.Fatalf("sanitizeWorkbook front-unused failed: %v %v", err, gotFront)
	}
	if bytes.Contains(cleanFront, []byte("头部残留旧数据")) {
		t.Fatal("cleaned workbook still contains front unused string")
	}
}

func shiftFirstSharedStringInTest(t *testing.T, src []byte, extra string) []byte {
	t.Helper()
	// 把末尾的 <si><t>extra</t></si> 移到最前，并将 sheet1.xml 里的 sharedString 索引整体 +1
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "xl/sharedStrings.xml" {
			tag := []byte("<si><t>" + extra + "</t></si>")
			b = bytes.Replace(b, tag, nil, 1)
			b = bytes.Replace(b, []byte("<si>"), append(tag, []byte("<si>")...), 1)
		} else if f.Name == "xl/worksheets/sheet1.xml" {
			// 把 <v>12</v> ... <v>0</v> 倒序加 1，避免重复替换
			for i := 20; i >= 0; i-- {
				oldTag := []byte("<v>" + string(rune('0'+i)) + "</v>")
				if i >= 10 {
					oldTag = []byte("<v>1" + string(rune('0'+i-10)) + "</v>")
					if i == 20 {
						oldTag = []byte("<v>20</v>")
					}
				}
				newVal := i + 1
				var newTag []byte
				if newVal < 10 {
					newTag = []byte("<v>" + string(rune('0'+newVal)) + "</v>")
				} else {
					newTag = []byte("<v>" + string([]byte{'0' + byte(newVal/10), '0' + byte(newVal%10)}) + "</v>")
				}
				b = bytes.ReplaceAll(b, oldTag, newTag)
			}
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func injectUnusedSharedString(t *testing.T, src []byte, extra string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "xl/sharedStrings.xml" {
			b = bytes.Replace(b, []byte("</sst>"), []byte("<si><t>"+extra+"</t></si></sst>"), 1)
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestAddDeleteReorderColumnsAndCanonical(t *testing.T) {
	s, err := lookup(QuarkCustomer)
	if err != nil {
		t.Fatal(err)
	}
	// 添加自定义列「哔哩哔哩授权状态」，删除可选列「携程授权状态」，并调整顺序
	cols := []Column{
		{Field: "操作时间", Header: "操作时间"},
		{Field: "主页链接", Header: "主页链接"},
		{Field: "", Header: "哔哩哔哩授权状态"},
		{Field: "抖音授权状态", Header: "抖音授权状态"},
	}
	if err := s.validate(cols); err != nil {
		t.Fatalf("valid custom layout rejected: %v", err)
	}
	bookBytes, err := buildWorkbook(s, cols)
	if err != nil {
		t.Fatalf("buildWorkbook with custom/deleted columns failed: %v", err)
	}
	headers, err := readUploadHeaders(bookBytes, QuarkCustomer)
	if err != nil || !slices.Equal(headers, []string{"操作时间", "主页链接", "哔哩哔哩授权状态", "抖音授权状态"}) {
		t.Fatalf("readUploadHeaders mismatch: %v %v", err, headers)
	}

	ls := Layouts{spec: s, versions: [][]Column{cols}}
	order, matched := ls.Match(headers)
	if !matched {
		t.Fatal("Layouts.Match failed")
	}
	canonical := order.Canonical([]string{"2026-11-26 10:00:00", "https://www.douyin.com/user/u1", "B站授权成功", "授权成功"})
	if len(canonical) != len(s.fields) {
		t.Fatalf("unexpected canonical length: %d", len(canonical))
	}
	if canonical[4] != "https://www.douyin.com/user/u1" || canonical[5] != "2026-11-26 10:00:00" || canonical[8] != "授权成功" || canonical[11] != "" {
		t.Fatalf("unexpected canonical mapping: %+v", canonical)
	}

	// 删除必填系统字段（主页链接）必须被拒绝
	missingReq := []Column{
		{Field: "操作时间", Header: "操作时间"},
		{Field: "", Header: "自定义列"},
	}
	if err := s.validate(missingReq); err == nil {
		t.Fatal("expected missing required field to fail")
	}

	// 忽略列不能冒用系统字段保留名
	reserved := []Column{
		{Field: "操作时间", Header: "操作时间"},
		{Field: "主页链接", Header: "主页链接"},
		{Field: "", Header: "抖音授权状态"},
	}
	if err := s.validate(reserved); err == nil {
		t.Fatal("expected ignored column using reserved field name to fail")
	}
}
