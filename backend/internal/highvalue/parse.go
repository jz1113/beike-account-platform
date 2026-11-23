package highvalue

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"beike/internal/importtemplate"
	"beike/internal/normalize"
	"beike/internal/platform"
	"github.com/xuri/excelize/v2"
)

const (
	maxImportRows = 100000
	maxFileBytes  = 50 << 20
)

// ImportRow 表示管理员导入高价值账号专用数据库的一行解析结果。
type ImportRow struct {
	RowNo      int
	Nickname   string
	Homepage   string
	Platform   string
	URLKey     string
	ExternalID string
	Reason     string
}

// Exception 记录导入时未通过校验或重复的行。
type Exception struct {
	RowNo    int    `json:"row_no"`
	Nickname string `json:"nickname"`
	Homepage string `json:"homepage"`
	Reason   string `json:"reason"`
}

func workbookOptions() excelize.Options {
	return excelize.Options{RawCellValue: true, UnzipSizeLimit: 512 << 20, UnzipXMLSizeLimit: 16 << 20}
}

func extractExternalID(canonicalURL string) string {
	u := strings.TrimSuffix(canonicalURL, "/")
	if idx := strings.LastIndex(u, "/"); idx >= 0 {
		return u[idx+1:]
	}
	return ""
}

func detectColumns(header []string) (nickIdx, linkIdx int, isHeader bool) {
	nickIdx, linkIdx = -1, -1
	for i, col := range header {
		label := strings.TrimSpace(col)
		switch importtemplate.HighValueField(label) {
		case "昵称":
			if nickIdx < 0 {
				nickIdx = i
			}
		case "链接":
			if linkIdx < 0 {
				linkIdx = i
			}
		}
	}
	if nickIdx >= 0 && linkIdx >= 0 {
		return nickIdx, linkIdx, true
	}
	return -1, -1, false
}

func looksLikeHeaderPair(nickname, link string) bool {
	n := strings.TrimSpace(nickname)
	l := strings.TrimSpace(link)
	return (n == "昵称" || n == "账号昵称" || n == "达人昵称") &&
		(l == "链接" || l == "主页链接" || l == "外站主页链接" || l == "账号主页")
}

func rowLooksLikeURL(row []string) bool {
	for _, cell := range row {
		low := strings.ToLower(strings.TrimSpace(cell))
		if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") {
			return true
		}
	}
	return false
}

func validateRow(rowNo int, nickname, rawLink string, seen map[string]int) ImportRow {
	item := ImportRow{
		RowNo:    rowNo,
		Nickname: strings.TrimSpace(nickname),
		Homepage: strings.TrimSpace(rawLink),
	}
	if item.Nickname == "" {
		item.Reason = "昵称不能为空"
		return item
	}
	if utf8.RuneCountInString(item.Nickname) > 120 {
		item.Reason = "昵称不能超过 120 个字符"
		return item
	}
	if item.Homepage == "" {
		item.Reason = "链接不能为空"
		return item
	}
	site, key, err := normalize.HomepageURL(item.Homepage)
	if err != nil {
		item.Reason = err.Error()
		return item
	}
	dupKey := site + "\x00" + key
	if prev, ok := seen[dupKey]; ok {
		item.Reason = "与第 " + strconv.Itoa(prev) + " 行主页重复"
		return item
	}
	seen[dupKey] = rowNo
	item.Platform = site
	item.Homepage = key
	item.URLKey = key
	item.ExternalID = extractExternalID(key)
	return item
}

func parseRecords(rawRows [][]string, custom ...importtemplate.Layouts) ([]ImportRow, error) {
	if len(rawRows) == 0 {
		return nil, platform.Invalid("导入内容为空，请填写「昵称」和「链接」")
	}
	nickIdx, linkIdx, hasHeader := detectColumns(rawRows[0])
	if !hasHeader && len(custom) > 0 {
		if order, matched := custom[0].Match(rawRows[0]); matched {
			nickIdx, linkIdx, hasHeader = order.Position(0), order.Position(1), true
		}
	}
	start := 0
	if hasHeader {
		start = 1
	} else if rowLooksLikeURL(rawRows[0]) {
		// 若首行直接填入了网址且未写表头，默认按第 1 列昵称、第 2 列链接读取。
		nickIdx, linkIdx = 0, 1
	} else {
		return nil, platform.Invalid("表头须包含「昵称」和「链接」两列，可先下载标准模板")
	}
	out := []ImportRow{}
	seen := map[string]int{}
	for i := start; i < len(rawRows); i++ {
		raw := rawRows[i]
		if normalize.RowEmpty(raw) {
			continue
		}
		if len(out) >= maxImportRows {
			return nil, platform.Invalid("单次最多导入 10 万条高价值账号")
		}
		nick := normalize.TrimCell(raw, nickIdx)
		link := normalize.TrimCell(raw, linkIdx)
		out = append(out, validateRow(i+1, nick, link, seen))
	}
	if len(out) == 0 {
		return nil, platform.Invalid("没有检测到有效的数据行")
	}
	return out, nil
}

// ParseWorkbook 读取 .xlsx 文件中的高价值账号列表（支持「昵称」「链接」两列）。
func ParseWorkbook(ctx context.Context, path string, custom ...importtemplate.Layouts) ([]ImportRow, error) {
	f, err := excelize.OpenFile(path, workbookOptions())
	if err != nil {
		return nil, platform.Invalid("无法读取 Excel，请上传 .xlsx 工作簿")
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, platform.Invalid("Excel 工作簿未包含工作表")
	}
	for _, sheet := range sheets {
		rows, err := f.Rows(sheet)
		if err != nil {
			continue
		}
		rawRows := [][]string{}
		count := 0
		for rows.Next() {
			if ctx.Err() != nil {
				rows.Close()
				return nil, ctx.Err()
			}
			count++
			if count > maxImportRows+1 {
				rows.Close()
				return nil, platform.Invalid("单次最多导入 10 万条高价值账号")
			}
			cols, err := rows.Columns(excelize.Options{RawCellValue: true})
			if err != nil {
				rows.Close()
				return nil, platform.Invalid("读取工作表内容失败")
			}
			rawRows = append(rawRows, cols)
		}
		rows.Close()
		if len(rawRows) > 0 {
			return parseRecords(rawRows, custom...)
		}
	}
	return nil, platform.Invalid("Excel 工作簿没有可导入的数据行")
}

// ParseCSV 解析 UTF-8 CSV 字节流（自动剔除 UTF-8 BOM）。
func ParseCSV(body []byte, custom ...importtemplate.Layouts) ([]ImportRow, error) {
	trimmed := bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(trimmed) {
		return nil, platform.Invalid("CSV 文件须为 UTF-8 编码，建议另存为 UTF-8 CSV 或直接上传 .xlsx")
	}
	reader := csv.NewReader(bytes.NewReader(trimmed))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	rawRows := [][]string{}
	for {
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, platform.Invalid("CSV 格式无法解析：" + err.Error())
		}
		rawRows = append(rawRows, rec)
		if len(rawRows) > maxImportRows+1 {
			return nil, platform.Invalid("单次最多导入 10 万条高价值账号")
		}
	}
	return parseRecords(rawRows, custom...)
}

func splitTextLine(line string) (string, string) {
	low := strings.ToLower(line)
	for _, scheme := range []string{"https://", "http://"} {
		if idx := strings.Index(low, scheme); idx >= 0 {
			left := strings.TrimSpace(line[:idx])
			left = strings.TrimRight(left, ",，\t|;； ")
			right := strings.TrimSpace(line[idx:])
			right = strings.TrimRight(right, ",，\t ")
			return left, right
		}
	}
	for _, sep := range []string{"\t", "，", ","} {
		if parts := strings.SplitN(line, sep, 2); len(parts) == 2 {
			return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		}
	}
	return strings.TrimSpace(line), ""
}

// ParseText 解析逐行文本粘贴的「昵称,链接」数据。
func ParseText(text string) ([]ImportRow, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := []ImportRow{}
	seen := map[string]int{}
	for idx, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		nick, link := splitTextLine(line)
		if len(out) == 0 && looksLikeHeaderPair(nick, link) {
			continue
		}
		if len(out) >= maxImportRows {
			return nil, platform.Invalid("单次最多导入 10 万条高价值账号")
		}
		out = append(out, validateRow(idx+1, nick, link, seen))
	}
	if len(out) == 0 {
		return nil, platform.Invalid("请粘贴至少一行「昵称,链接」数据")
	}
	return out, nil
}

// BuildTemplate 返回标准两列模板（昵称、链接），仅含表头避免示例行误导入。
func BuildTemplate() (*excelize.File, error) {
	f := excelize.NewFile()
	header := importtemplate.Fields(importtemplate.HighValue)
	if err := f.SetSheetRow("Sheet1", "A1", &header); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// ExportExceptionsWorkbook 把导入异常明细生成 Excel。
func ExportExceptionsWorkbook(items []Exception) (*excelize.File, error) {
	f := excelize.NewFile()
	header := []any{"行号", "昵称", "链接", "原因"}
	if err := f.SetSheetRow("Sheet1", "A1", &header); err != nil {
		f.Close()
		return nil, err
	}
	for i, item := range items {
		line := []any{item.RowNo, item.Nickname, item.Homepage, item.Reason}
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := f.SetSheetRow("Sheet1", cell, &line); err != nil {
			f.Close()
			return nil, err
		}
	}
	if err := f.SetSheetDimension("Sheet1", fmt.Sprintf("A1:D%d", len(items)+1)); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
