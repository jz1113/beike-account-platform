package quarknorm

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

const maxTemplateExpandedBytes uint64 = 16 << 20

type templateArchiveInspection struct {
	sharedStrings int
	usedStrings   map[int]bool
}

// SanitizeTemplateWorkbook 校验上传的 Excel 模板并在存在未使用的残留 sharedStrings 时就地清理，同时拦截第 2 行起的残留数据、公式、宏与隐藏列。
func SanitizeTemplateWorkbook(body []byte, kind string) ([]byte, []string, error) {
	if len(body) == 0 || len(body) > 2<<20 {
		return nil, nil, errors.New("模板工作簿须为 1B~2MB 的标准 .xlsx 文件")
	}
	inspection, err := validateTemplateArchive(body, kind)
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
	headers, err := readTemplateUploadHeaders(clean, kind)
	if err != nil {
		return nil, nil, err
	}
	return clean, headers, nil
}

// InspectTemplateHeaders 提取并校验上传的空白 .xlsx 首行表头（无残留数据时才允许读取）。
func InspectTemplateHeaders(body []byte, kind string) ([]string, error) {
	if len(body) == 0 || len(body) > 3<<20 {
		return nil, errors.New("模板工作簿大小超出限制（最大 3MB）")
	}
	_, headers, err := SanitizeTemplateWorkbook(body, kind)
	return headers, err
}

func readTemplateUploadHeaders(body []byte, kind string) ([]string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("无法读取 Excel，请上传标准 .xlsx 文件")
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) != 1 {
		return nil, errors.New("模板须只包含一个工作表")
	}
	sheet := sheets[0]
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, errors.New("无法读取模板表头")
	}
	if len(rows) == 0 {
		return nil, errors.New("模板第 1 行不能为空")
	}
	if len(rows) > 1 {
		for r := 1; r < len(rows); r++ {
			for _, cell := range rows[r] {
				if strings.TrimSpace(cell) != "" {
					return nil, fmt.Errorf("模板第 %d 行含数据，请清除表头下方的内容后上传", r+1)
				}
			}
		}
	}
	headers := make([]string, len(rows[0]))
	for i, h := range rows[0] {
		headers[i] = strings.TrimSpace(h)
	}
	for len(headers) > 0 && headers[len(headers)-1] == "" {
		headers = headers[:len(headers)-1]
	}
	if len(headers) == 0 {
		return nil, errors.New("模板第 1 行未找到有效列名")
	}
	for i, h := range headers {
		if h == "" {
			return nil, fmt.Errorf("模板第 %d 列名称不能为空，请清除空列后再试", i+1)
		}
		col, cErr := excelize.ColumnNumberToName(i + 1)
		if cErr != nil {
			return nil, errors.New("无法读取模板列")
		}
		visible, vErr := f.GetColVisible(sheet, col)
		if vErr != nil || !visible {
			return nil, errors.New("请取消隐藏模板字段所在的列")
		}
	}
	_ = kind
	return headers, nil
}

func validateTemplateArchive(body []byte, kind string) (templateArchiveInspection, error) {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(z.File) > 64 {
		return templateArchiveInspection{}, errors.New("无法读取 Excel，请上传标准 .xlsx 文件")
	}
	var expanded uint64
	seen := map[string]bool{}
	sheets := 0
	inspection := templateArchiveInspection{usedStrings: make(map[int]bool)}
	for _, file := range z.File {
		name := file.Name
		if file.FileInfo().IsDir() && slices.Contains([]string{"_rels/", "docProps/", "xl/", "xl/_rels/", "xl/theme/", "xl/worksheets/"}, name) {
			continue
		}
		if path.Clean(name) != name || !allowedTemplatePart(name) || seen[name] {
			return templateArchiveInspection{}, errors.New("模板仅支持普通 .xlsx，含嵌入对象、宏或扩展组件的文件请另存为普通模板")
		}
		seen[name] = true
		if file.UncompressedSize64 > maxTemplateExpandedBytes-expanded {
			return templateArchiveInspection{}, errors.New("模板解压后不能超过 16 MB")
		}
		expanded += file.UncompressedSize64
		sheet := strings.HasPrefix(name, "xl/worksheets/")
		if sheet {
			sheets++
		}
		if err := inspection.inspectPart(file, sheet); err != nil {
			return templateArchiveInspection{}, err
		}
	}
	if sheets != 1 {
		return templateArchiveInspection{}, errors.New("模板须只包含一个工作表")
	}
	if (kind == "SUPPLIER" || kind == "HISTORY") && !seen["xl/worksheets/sheet1.xml"] {
		return templateArchiveInspection{}, errors.New("请从系统下载模板，并在原工作表上编辑")
	}
	for index := range inspection.usedStrings {
		if index >= inspection.sharedStrings {
			return templateArchiveInspection{}, errors.New("模板表头引用了无效的文字记录")
		}
	}
	return inspection, nil
}

func allowedTemplatePart(name string) bool {
	switch name {
	case "[Content_Types].xml", "_rels/.rels", "docProps/core.xml", "docProps/app.xml",
		"docProps/custom.xml", "xl/workbook.xml", "xl/_rels/workbook.xml.rels",
		"xl/styles.xml", "xl/sharedStrings.xml":
		return true
	}
	return (path.Dir(name) == "xl/worksheets" || path.Dir(name) == "xl/theme") && path.Ext(name) == ".xml"
}

func (a *templateArchiveInspection) inspectPart(file *zip.File, sheet bool) error {
	part, err := file.Open()
	if err != nil {
		return errors.New("无法读取模板内容")
	}
	defer part.Close()
	dec := xml.NewDecoder(io.LimitReader(part, int64(maxTemplateExpandedBytes)+1))
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errors.New("模板内容格式不正确")
		}
		element, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch element.Name.Local {
		case "Relationship":
			for _, attr := range element.Attr {
				if attr.Name.Local == "TargetMode" && !strings.EqualFold(attr.Value, "Internal") {
					return errors.New("模板不能包含外部链接")
				}
			}
		case "Override":
			for _, attr := range element.Attr {
				if attr.Name.Local == "ContentType" && strings.Contains(strings.ToLower(attr.Value), "macroenabled") {
					return errors.New("模板不能包含宏")
				}
			}
		case "si":
			if file.Name == "xl/sharedStrings.xml" {
				a.sharedStrings++
			}
		case "mergeCell", "formula", "formula1", "formula2":
			if sheet {
				return errors.New("请清除模板中的合并单元格和公式规则")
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

func (a *templateArchiveInspection) inspectCell(dec *xml.Decoder, start xml.StartElement) error {
	var cell struct {
		Type    string    `xml:"t,attr"`
		Ref     string    `xml:"r,attr"`
		Formula *struct{} `xml:"f"`
		Value   string    `xml:"v"`
		Inline  *struct{} `xml:"is"`
	}
	if err := dec.DecodeElement(&cell, &start); err != nil {
		return errors.New("无法读取模板单元格")
	}
	if cell.Formula != nil {
		return errors.New("模板不能包含公式")
	}
	if strings.TrimSpace(cell.Value) == "" && cell.Inline == nil {
		return nil
	}
	_, row, err := excelize.CellNameToCoordinates(cell.Ref)
	if err != nil {
		return errors.New("无法识别模板单元格位置")
	}
	if row != 1 {
		return fmt.Errorf("模板第 %d 行含数据，请清除表头下方的内容后上传", row)
	}
	if cell.Type == "s" {
		index, convErr := strconv.Atoi(strings.TrimSpace(cell.Value))
		if convErr != nil || index < 0 {
			return errors.New("模板表头引用了无效的文字记录")
		}
		a.usedStrings[index] = true
	}
	return nil
}

func stripUnusedSharedStrings(body []byte, used map[int]bool) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, errors.New("无法读取 Excel，请上传标准 .xlsx 文件")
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
			return nil, errors.New("无法读取模板内容")
		}
		raw, err := io.ReadAll(io.LimitReader(rc, int64(maxTemplateExpandedBytes)+1))
		rc.Close()
		if err != nil {
			return nil, errors.New("无法读取模板内容")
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
			return nil, errors.New("模板共享字符串格式不正确")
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
				return nil, errors.New("模板共享字符串格式不正确")
			}
			siStart := prevOffset + int64(rel)
			if err := dec.Skip(); err != nil {
				return nil, errors.New("模板共享字符串格式不正确")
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
			return nil, errors.New("模板表头引用了无效的文字记录")
		}
		buf.Write(items[oldIdx])
	}
	buf.WriteString(`</sst>`)
	return buf.Bytes(), nil
}

type xmlBytePatch struct {
	start, end int64
	text       string
}

func remapWorksheetStringsXML(raw []byte, remap map[int]int) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var patches []xmlBytePatch
	inSharedCell := false
	inValue := false
	var valStart int64
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("模板工作表格式不正确")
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
				oldIdx, convErr := strconv.Atoi(strings.TrimSpace(string(t)))
				if convErr != nil {
					return nil, errors.New("模板表头引用了无效的文字记录")
				}
				newIdx, ok := remap[oldIdx]
				if !ok {
					return nil, errors.New("模板工作表引用了未登记的文字记录")
				}
				patches = append(patches, xmlBytePatch{start: valStart, end: valEnd, text: strconv.Itoa(newIdx)})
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
