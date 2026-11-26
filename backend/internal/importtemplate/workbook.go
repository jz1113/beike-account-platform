package importtemplate

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"slices"
	"sort"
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
		field := -1
		width := 20.0
		highlighted := false
		if column.Field != "" {
			field = slices.Index(s.fields, column.Field)
			if field < 0 {
				return nil, fmt.Errorf("unknown template field %q", column.Field)
			}
			width = s.widths[field]
			highlighted = slices.Contains(s.highlight, field)
		}
		letter, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return nil, err
		}
		if err := f.SetColWidth(sheet, letter, letter, width); err != nil {
			return nil, err
		}
		if field >= 0 && slices.Contains(s.textFields, field) {
			if err := f.SetColStyle(sheet, letter, textStyle); err != nil {
				return nil, err
			}
		}
		if err := f.SetCellStr(sheet, letter+"1", column.Header); err != nil {
			return nil, err
		}
		if err := f.SetCellStyle(sheet, letter+"1", letter+"1", headerStyles[highlighted]); err != nil {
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
	if _, err := validateArchive(body, kind); err != nil {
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

// sanitizeWorkbook 校验上传的 Excel 模板并在存在残留的未使用 sharedStrings 时就地清理，同时保持样式与结构完整。
func sanitizeWorkbook(body []byte, kind string) ([]byte, []string, error) {
	inspection, err := validateArchive(body, kind)
	if err != nil {
		return nil, nil, err
	}
	clean := body
	if inspection.sharedStrings > len(inspection.usedStrings) {
		clean, err = stripUnusedSharedStrings(body, inspection.usedStrings)
		if err != nil {
			return nil, nil, err
		}
	}
	headers, err := readUploadHeaders(clean, kind)
	if err != nil {
		return nil, nil, err
	}
	return clean, headers, nil
}

func validateArchive(body []byte, kind string) (archiveInspection, error) {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(z.File) > 48 {
		return archiveInspection{}, platform.Invalid("无法读取 Excel，请上传标准 .xlsx 文件")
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
			return archiveInspection{}, platform.Invalid("模板仅支持普通 .xlsx，含嵌入对象、宏或扩展组件的文件请另存为普通模板")
		}
		seen[name] = true
		if file.UncompressedSize64 > maxExpandedBytes-expanded {
			return archiveInspection{}, platform.Invalid("模板解压后不能超过 16 MB")
		}
		expanded += file.UncompressedSize64
		sheet := strings.HasPrefix(name, "xl/worksheets/")
		if sheet {
			sheets++
		}
		if err := inspection.inspectPart(file, sheet); err != nil {
			return archiveInspection{}, err
		}
	}
	if sheets != 1 {
		return archiveInspection{}, platform.Invalid("模板须只包含一个工作表")
	}
	if (kind == Supplier || kind == History) && !seen["xl/worksheets/sheet1.xml"] {
		return archiveInspection{}, platform.Invalid("请从系统下载模板，并在原工作表上编辑")
	}
	for index := range inspection.usedStrings {
		if index >= inspection.sharedStrings {
			return archiveInspection{}, platform.Invalid("模板表头引用了无效的文字记录")
		}
	}
	return inspection, nil
}

func stripUnusedSharedStrings(body []byte, used map[int]bool) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, platform.Invalid("无法读取 Excel，请上传标准 .xlsx 文件")
	}
	usedList := make([]int, 0, len(used))
	for idx := range used {
		usedList = append(usedList, idx)
	}
	sort.Ints(usedList)
	remap := make(map[int]int, len(usedList))
	for newIdx, oldIdx := range usedList {
		remap[oldIdx] = newIdx
	}

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, file := range z.File {
		if file.FileInfo().IsDir() {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return nil, platform.Invalid("无法读取模板内容")
		}
		raw, err := io.ReadAll(io.LimitReader(rc, maxExpandedBytes+1))
		rc.Close()
		if err != nil {
			return nil, platform.Invalid("无法读取模板内容")
		}
		switch {
		case file.Name == "xl/sharedStrings.xml":
			raw, err = rebuildSharedStringsXML(raw, usedList)
		case strings.HasPrefix(file.Name, "xl/worksheets/") && strings.HasSuffix(file.Name, ".xml"):
			raw, err = remapWorksheetStringsXML(raw, remap)
		}
		if err != nil {
			return nil, err
		}
		w, err := zw.Create(file.Name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(raw); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func rebuildSharedStringsXML(raw []byte, usedOrder []int) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	items := make([][]byte, 0)
	var prevOffset int64
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, platform.Invalid("模板共享字符串格式不正确")
		}
		elem, ok := tok.(xml.StartElement)
		if !ok {
			prevOffset = dec.InputOffset()
			continue
		}
		if elem.Name.Local == "si" {
			tagEnd := dec.InputOffset()
			rel := bytes.LastIndexByte(raw[prevOffset:tagEnd], '<')
			if rel < 0 {
				return nil, platform.Invalid("模板共享字符串格式不正确")
			}
			siStart := prevOffset + int64(rel)
			if err := dec.Skip(); err != nil {
				return nil, platform.Invalid("模板共享字符串格式不正确")
			}
			siEnd := dec.InputOffset()
			items = append(items, raw[siStart:siEnd])
		}
		prevOffset = dec.InputOffset()
	}

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	fmt.Fprintf(&buf, `<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="%d" uniqueCount="%d">`, len(usedOrder), len(usedOrder))
	for _, oldIdx := range usedOrder {
		if oldIdx < 0 || oldIdx >= len(items) {
			return nil, platform.Invalid("模板表头引用了无效的文字记录")
		}
		buf.Write(items[oldIdx])
	}
	buf.WriteString(`</sst>`)
	return buf.Bytes(), nil
}

type bytePatch struct {
	start, end int64
	text       string
}

func remapWorksheetStringsXML(raw []byte, remap map[int]int) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	patches := []bytePatch{}
	inSharedCell := false
	inValue := false
	var valStart int64
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, platform.Invalid("模板工作表格式不正确")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "c":
				inSharedCell = false
				for _, a := range t.Attr {
					if a.Name.Local == "t" && a.Value == "s" {
						inSharedCell = true
						break
					}
				}
			case "v":
				if inSharedCell {
					inValue = true
					valStart = dec.InputOffset()
				}
			}
		case xml.CharData:
			if inSharedCell && inValue {
				valEnd := dec.InputOffset()
				oldIdx, err := strconv.Atoi(strings.TrimSpace(string(t)))
				if err != nil {
					return nil, platform.Invalid("模板表头引用了无效的文字记录")
				}
				newIdx, ok := remap[oldIdx]
				if !ok {
					return nil, platform.Invalid("模板工作表引用了未登记的文字记录")
				}
				patches = append(patches, bytePatch{start: valStart, end: valEnd, text: strconv.Itoa(newIdx)})
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inValue = false
			case "c":
				inSharedCell = false
				inValue = false
			}
		}
	}
	if len(patches) == 0 {
		return raw, nil
	}
	var out bytes.Buffer
	var cursor int64
	for _, p := range patches {
		out.Write(raw[cursor:p.start])
		out.WriteString(p.text)
		cursor = p.end
	}
	out.Write(raw[cursor:])
	return out.Bytes(), nil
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
