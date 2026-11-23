package importtemplate

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"

	"beike/internal/platform"

	"github.com/xuri/excelize/v2"
)

const maxWorkbookBytes = 2 << 20
const maxExpandedBytes = 16 << 20

func buildWorkbook(s spec, columns []Column) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	const sheet = "Sheet1"
	headerStyles := map[bool]int{}
	for highlighted, fill := range map[bool]string{false: "#F2F4F7", true: "#FFFF00"} {
		id, err := f.NewStyle(&excelize.Style{
			Font:      &excelize.Font{Bold: true, Family: "Microsoft YaHei", Size: 11},
			Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{fill}},
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		})
		if err != nil {
			return nil, err
		}
		headerStyles[highlighted] = id
	}
	textStyle, err := f.NewStyle(&excelize.Style{NumFmt: 49})
	if err != nil {
		return nil, err
	}
	for i, column := range columns {
		field := slices.Index(s.fields, column.Field)
		if field < 0 {
			return nil, fmt.Errorf("unknown template field %q", column.Field)
		}
		letter, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return nil, err
		}
		if err := f.SetColWidth(sheet, letter, letter, s.widths[field]); err != nil {
			return nil, err
		}
		if slices.Contains(s.textFields, field) {
			if err := f.SetColStyle(sheet, letter, textStyle); err != nil {
				return nil, err
			}
		}
		if err := f.SetCellStr(sheet, letter+"1", column.Header); err != nil {
			return nil, err
		}
		if err := f.SetCellStyle(sheet, letter+"1", letter+"1", headerStyles[slices.Contains(s.highlight, field)]); err != nil {
			return nil, err
		}
	}
	if err := f.SetRowHeight(sheet, 1, 26); err != nil {
		return nil, err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func readUploadHeaders(body []byte, kind string) ([]string, error) {
	if err := validateArchive(body, kind); err != nil {
		return nil, err
	}
	f, err := excelize.OpenReader(bytes.NewReader(body), excelize.Options{
		RawCellValue: true, UnzipSizeLimit: maxExpandedBytes, UnzipXMLSizeLimit: maxExpandedBytes,
	})
	if err != nil {
		return nil, platform.Invalid("无法读取 Excel，请上传 .xlsx 文件")
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) != 1 {
		return nil, platform.Invalid("模板须只包含一个工作表")
	}
	sheet := sheets[0]
	visible, err := f.GetSheetVisible(sheet)
	if err != nil || !visible {
		return nil, platform.Invalid("模板工作表必须可见")
	}
	visible, err = f.GetRowVisible(sheet, 1)
	if err != nil || !visible {
		return nil, platform.Invalid("模板首行必须可见")
	}
	rows, err := f.Rows(sheet)
	if err != nil {
		return nil, platform.Invalid("无法读取模板工作表")
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, platform.Invalid("请在第一行填写模板表头")
	}
	headers, err := rows.Columns()
	if err != nil {
		return nil, platform.Invalid("无法读取模板表头")
	}
	if kind != Supplier && kind != History {
		for len(headers) > 0 && headers[len(headers)-1] == "" {
			headers = headers[:len(headers)-1]
		}
	}
	for i := range headers {
		col, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return nil, platform.Invalid("无法读取模板列")
		}
		visible, err := f.GetColVisible(sheet, col)
		if err != nil || !visible {
			return nil, platform.Invalid("请取消隐藏模板字段所在的列")
		}
	}
	return headers, nil
}

func validateArchive(body []byte, kind string) error {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(z.File) > 48 {
		return platform.Invalid("无法读取 Excel，请上传标准 .xlsx 文件")
	}
	var expanded uint64
	seen := map[string]bool{}
	sheets := 0
	inspection := archiveInspection{usedStrings: make(map[int]bool)}
	for _, file := range z.File {
		name := file.Name
		if file.FileInfo().IsDir() && slices.Contains([]string{"_rels/", "docProps/", "xl/", "xl/_rels/", "xl/theme/", "xl/worksheets/"}, name) {
			continue
		}
		if path.Clean(name) != name || !allowedPart(name) || seen[name] {
			return platform.Invalid("模板仅支持普通 .xlsx，含嵌入对象、宏或扩展组件的文件请另存为普通模板")
		}
		seen[name] = true
		if file.UncompressedSize64 > maxExpandedBytes-expanded {
			return platform.Invalid("模板解压后不能超过 16 MB")
		}
		expanded += file.UncompressedSize64
		sheet := strings.HasPrefix(name, "xl/worksheets/")
		if sheet {
			sheets++
		}
		if err := inspection.inspectPart(file, sheet); err != nil {
			return err
		}
	}
	if sheets != 1 {
		return platform.Invalid("模板须只包含一个工作表")
	}
	if (kind == Supplier || kind == History) && !seen["xl/worksheets/sheet1.xml"] {
		return platform.Invalid("请从系统下载模板，并在原工作表上编辑")
	}
	if len(inspection.usedStrings) != inspection.sharedStrings {
		return platform.Invalid("模板含未使用的文字记录，请将表头和格式复制到新的空白工作簿后上传")
	}
	for index := range inspection.usedStrings {
		if index >= inspection.sharedStrings {
			return platform.Invalid("模板表头引用了无效的文字记录")
		}
	}
	return nil
}

func allowedPart(name string) bool {
	switch name {
	case "[Content_Types].xml", "_rels/.rels", "docProps/core.xml", "docProps/app.xml",
		"docProps/custom.xml", "xl/workbook.xml", "xl/_rels/workbook.xml.rels",
		"xl/styles.xml", "xl/sharedStrings.xml":
		return true
	}
	return (path.Dir(name) == "xl/worksheets" || path.Dir(name) == "xl/theme") && path.Ext(name) == ".xml"
}

type archiveInspection struct {
	sharedStrings int
	usedStrings   map[int]bool
}

func (a *archiveInspection) inspectPart(file *zip.File, sheet bool) error {
	part, err := file.Open()
	if err != nil {
		return platform.Invalid("无法读取模板内容")
	}
	defer part.Close()
	dec := xml.NewDecoder(io.LimitReader(part, maxExpandedBytes+1))
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return platform.Invalid("模板内容格式不正确")
		}
		element, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch element.Name.Local {
		case "Relationship":
			for _, a := range element.Attr {
				if a.Name.Local == "TargetMode" && !strings.EqualFold(a.Value, "Internal") {
					return platform.Invalid("模板不能包含外部链接")
				}
			}
		case "Override":
			for _, a := range element.Attr {
				if a.Name.Local == "ContentType" && strings.Contains(strings.ToLower(a.Value), "macroenabled") {
					return platform.Invalid("模板不能包含宏")
				}
			}
		case "si":
			if file.Name == "xl/sharedStrings.xml" {
				a.sharedStrings++
			}
		case "mergeCell", "formula", "formula1", "formula2":
			if sheet {
				return platform.Invalid("请清除模板中的合并单元格和公式规则")
			}
		case "c":
			if sheet {
				if err := a.inspectCell(dec, element); err != nil {
					return err
				}
			}
		}
	}
}

func (a *archiveInspection) inspectCell(dec *xml.Decoder, start xml.StartElement) error {
	var cell struct {
		Type    string    `xml:"t,attr"`
		Ref     string    `xml:"r,attr"`
		Formula *struct{} `xml:"f"`
		Value   string    `xml:"v"`
		Inline  *struct{} `xml:"is"`
	}
	if err := dec.DecodeElement(&cell, &start); err != nil {
		return platform.Invalid("无法读取模板单元格")
	}
	if cell.Formula != nil {
		return platform.Invalid("模板不能包含公式")
	}
	if cell.Value == "" && cell.Inline == nil {
		return nil
	}
	_, row, err := excelize.CellNameToCoordinates(cell.Ref)
	if err != nil {
		return platform.Invalid("无法识别模板单元格位置")
	}
	if row != 1 {
		return platform.Invalid(fmt.Sprintf("模板第 %d 行含数据，请清除表头下方的内容后上传", row))
	}
	if cell.Type == "s" {
		index, err := strconv.Atoi(cell.Value)
		if err != nil || index < 0 {
			return platform.Invalid("模板表头引用了无效的文字记录")
		}
		a.usedStrings[index] = true
	}
	return nil
}
