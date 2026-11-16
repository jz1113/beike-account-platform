package importjob

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"beike/internal/normalize"
	"beike/internal/platform"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

const maxDedupRows = 300000

var dedupResultHeaders = []string{"查重结果", "查重说明", "命中机构"}

var errDedupCheckHeaders = errors.New("第一行须包含「账号ID」或「主页链接」表头")

type dedupCheckRow struct {
	number                   int
	platform, id, url, issue string
}

type dedupCheckKey struct {
	platform, kind, value string
}

// CheckDuplicates 只读取跨机构账号和历史查重键，将结果写入上传工作簿的副本。
func CheckDuplicates(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.Global() {
		return platform.ErrForbidden
	}
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return platform.Invalid("文件上传失败，请检查文件大小")
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		return platform.Invalid("请选择 Excel 文件")
	}
	defer file.Close()
	if !strings.EqualFold(filepath.Ext(header.Filename), ".xlsx") || header.Size > 50<<20 {
		return platform.Invalid("仅支持不超过 50MB 的 .xlsx 文件")
	}

	book, err := excelize.OpenReader(file, excelize.Options{
		RawCellValue: true, UnzipSizeLimit: 512 << 20, UnzipXMLSizeLimit: 256 << 20,
	})
	if err != nil {
		return platform.Invalid("无法读取工作簿，请检查文件格式和大小")
	}
	defer book.Close()
	ctx := r.Context()
	sheets, rows, err := readDedupCheckWorkbook(ctx, book)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return platform.Invalid(err.Error())
	}
	hits, err := queryDedupCheckHits(ctx, rows)
	if err != nil {
		return err
	}
	for _, sheet := range sheets {
		if err := writeDedupCheckResults(ctx, book, sheet.name, sheet.lastCol, rows[sheet.start:sheet.end], hits); err != nil {
			return err
		}
	}
	result, err := book.WriteToBuffer()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="dedup-check.xlsx"`)
	_, _ = result.WriteTo(w)
	return nil
}

func dedupCheckColumns(headers []string) (map[string]int, error) {
	columns := make(map[string]int, 3)
	for i, header := range headers {
		var key string
		switch strings.ToLower(strings.TrimSpace(header)) {
		case "平台", "账号平台":
			key = "平台"
		case "id", "账号id", "账号 id", "账号uid", "uid", "抖音号", "小红书号", "小红书号/抖音号", "抖音号/小红书号":
			key = "账号ID"
		case "主页链接", "账号主页", "账号主页链接", "主页地址", "主页url", "主页":
			key = "主页链接"
		default:
			continue
		}
		if _, exists := columns[key]; exists {
			return nil, fmt.Errorf("识别到多列%s，请仅保留一个用于查重的%s列", key, key)
		}
		columns[key] = i + 1
	}
	if columns["账号ID"] == 0 && columns["主页链接"] == 0 {
		return nil, errDedupCheckHeaders
	}
	if columns["主页链接"] == 0 && columns["平台"] == 0 {
		return nil, errors.New("只有账号 ID 时，第一行还须包含「平台」表头")
	}
	return columns, nil
}

type dedupCheckSheet struct {
	name                string
	lastCol, start, end int
}

func readDedupCheckWorkbook(ctx context.Context, book *excelize.File) ([]dedupCheckSheet, []dedupCheckRow, error) {
	var sheets []dedupCheckSheet
	var rows []dedupCheckRow
	recognized := false
	for _, name := range book.GetSheetList() {
		visible, err := book.GetSheetVisible(name)
		if err != nil {
			return nil, nil, err
		}
		if !visible {
			continue
		}
		entries, lastCol, err := readDedupCheckRows(ctx, book, name, maxDedupRows-len(rows))
		if errors.Is(err, errDedupCheckHeaders) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("工作表「%s」：%w", name, err)
		}
		recognized = true
		if len(entries) > 0 {
			sheets = append(sheets, dedupCheckSheet{name, lastCol, len(rows), len(rows) + len(entries)})
			rows = append(rows, entries...)
		}
	}
	if !recognized {
		return nil, nil, errDedupCheckHeaders
	}
	if len(rows) == 0 {
		return nil, nil, errors.New("工作簿中没有待查重的数据行")
	}
	return sheets, rows, nil
}

func readDedupCheckRows(ctx context.Context, book *excelize.File, sheet string, remaining int) ([]dedupCheckRow, int, error) {
	rows, err := book.Rows(sheet)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Error(); err != nil {
			return nil, 0, err
		}
		return nil, 0, errDedupCheckHeaders
	}
	headers, err := rows.Columns()
	if err != nil {
		return nil, 0, err
	}
	columns, err := dedupCheckColumns(headers)
	if err != nil {
		return nil, 0, err
	}
	lastCol := len(headers)
	merges, err := book.GetMergeCells(sheet, true)
	if err != nil {
		return nil, 0, err
	}
	for _, merge := range merges {
		col, _, err := excelize.CellNameToCoordinates(merge.GetEndAxis())
		if err != nil {
			return nil, 0, err
		}
		lastCol = max(lastCol, col)
	}

	var out []dedupCheckRow
	for row := 2; rows.Next(); row++ {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		values, err := rows.Columns()
		if err != nil {
			return nil, 0, err
		}
		lastCol = max(lastCol, len(values))
		if len(values) == 0 {
			continue
		}
		if len(out) >= remaining {
			return nil, 0, errors.New("单次最多查重 30 万行，请分批上传")
		}
		entry, err := parseDedupCheckRow(book, sheet, row, values, columns)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, entry)
	}
	if err := rows.Error(); err != nil {
		return nil, 0, err
	}
	if len(out) > 0 && lastCol > excelize.MaxColumns-len(dedupResultHeaders) {
		return nil, 0, errors.New("工作表右侧不足三列，无法添加查重结果")
	}
	return out, lastCol, nil
}

func parseDedupCheckRow(book *excelize.File, sheet string, row int, values []string, columns map[string]int) (dedupCheckRow, error) {
	entry := dedupCheckRow{number: row}
	var issues []string
	field := func(name string) (string, string, error) {
		col := columns[name]
		if col == 0 || col > len(values) {
			return "", "", nil
		}
		cell, err := excelize.CoordinatesToCellName(col, row)
		if err != nil {
			return "", "", err
		}
		formula, err := book.GetCellFormula(sheet, cell)
		if err != nil {
			return "", "", err
		}
		if formula != "" {
			issues = append(issues, name+"含公式，请转为值")
			return "", "", nil
		}
		return strings.TrimSpace(values[col-1]), cell, nil
	}

	rawPlatform, _, err := field("平台")
	if err != nil {
		return entry, err
	}
	id, idCell, err := field("账号ID")
	if err != nil {
		return entry, err
	}
	link, _, err := field("主页链接")
	if err != nil {
		return entry, err
	}
	declared := normalize.Platform(rawPlatform)
	linkPlatform, urlKey, linkErr := normalize.HomepageURL(link)
	if link != "" && linkErr != nil {
		issues = append(issues, linkErr.Error())
	}
	switch {
	case declared != "" && !normalize.IsSupportedPlatform(declared):
		issues = append(issues, "平台须为抖音、小红书或B站")
	case declared != "" && linkPlatform != "" && declared != linkPlatform:
		issues = append(issues, "平台与主页链接不一致")
	default:
		entry.platform = declared
		if entry.platform == "" {
			entry.platform = linkPlatform
		}
		entry.url = urlKey
	}

	if id != "" {
		cellType, err := book.GetCellType(sheet, idCell)
		if err != nil {
			return entry, err
		}
		switch {
		case !normalize.IsValidAccountID(id):
			issues = append(issues, "账号 ID 格式无效")
		case (cellType == excelize.CellTypeUnset || cellType == excelize.CellTypeNumber) && normalize.NumericIDHasPrecisionRisk(id):
			issues = append(issues, "数字 ID 存在精度风险，请填写准确的文本 ID")
		case entry.platform == "" && len(issues) == 0:
			issues = append(issues, "缺少平台，无法按账号 ID 查重")
		default:
			entry.id = id
		}
	}
	if entry.id == "" && entry.url == "" && len(issues) == 0 {
		issues = append(issues, "账号 ID 与主页链接均为空")
	}
	entry.issue = strings.Join(issues, "；")
	return entry, nil
}

func queryDedupCheckHits(ctx context.Context, rows []dedupCheckRow) (map[dedupCheckKey][]string, error) {
	var platforms, kinds, values []string
	wanted := make(map[dedupCheckKey]bool)
	for _, row := range rows {
		for _, key := range []dedupCheckKey{{row.platform, "ID", row.id}, {row.platform, "URL", row.url}} {
			if key.platform == "" || key.value == "" || wanted[key] {
				continue
			}
			wanted[key] = true
			platforms = append(platforms, key.platform)
			kinds = append(kinds, key.kind)
			values = append(values, key.value)
		}
	}
	hits := make(map[dedupCheckKey][]string)
	if len(values) == 0 {
		return hits, nil
	}

	// 包含已入库后被驳回的账号。查重库也保留独立导入的历史键。
	tx, err := platform.DB.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT set_config('app.global','true',true)`); err != nil {
		return nil, err
	}
	found, err := tx.Query(ctx, `
		WITH wanted AS (
			SELECT * FROM unnest($1::text[], $2::text[], $3::text[]) AS k(platform, kind, value)
		), matched AS (
			SELECT w.platform, w.kind, w.value, s.org_id FROM wanted w
			JOIN dedup_keys d ON (d.platform, d.kind, d.key) = (w.platform, w.kind, w.value)
			JOIN source_rows s ON s.id = d.source_row_id
			UNION
			SELECT w.platform, w.kind, w.value, a.org_id FROM wanted w
			JOIN accounts a ON (a.platform, a.account_id) = (w.platform, w.value)
			WHERE w.kind = 'ID'
			UNION
			SELECT w.platform, w.kind, w.value, a.org_id FROM wanted w
			JOIN accounts a ON (a.platform, a.url_key) = (w.platform, w.value)
			WHERE w.kind = 'URL'
		)
		SELECT m.platform, m.kind, m.value, o.name FROM matched m
		JOIN organizations o ON o.id = m.org_id`, platforms, kinds, values)
	if err != nil {
		return nil, err
	}
	defer found.Close()
	for found.Next() {
		var key dedupCheckKey
		var org string
		if err := found.Scan(&key.platform, &key.kind, &key.value, &org); err != nil {
			return nil, err
		}
		hits[key] = append(hits[key], org)
	}
	if err := found.Err(); err != nil {
		return nil, err
	}
	return hits, tx.Commit(ctx)
}

func (row dedupCheckRow) result(hits map[dedupCheckKey][]string) []string {
	idOrgs := hits[dedupCheckKey{row.platform, "ID", row.id}]
	urlOrgs := hits[dedupCheckKey{row.platform, "URL", row.url}]
	var reasons []string
	if len(idOrgs) > 0 {
		reasons = append(reasons, "账号 ID 命中")
	}
	if len(urlOrgs) > 0 {
		reasons = append(reasons, "主页链接命中")
	}
	status := "未命中"
	if len(reasons) > 0 {
		status = "重复"
	} else if row.issue != "" {
		status = "待核对"
	}
	if row.issue != "" {
		reasons = append(reasons, row.issue)
	}
	orgs := slices.Concat(idOrgs, urlOrgs)
	slices.Sort(orgs)
	return []string{status, strings.Join(reasons, "；"), strings.Join(slices.Compact(orgs), "、")}
}

func writeDedupCheckResults(ctx context.Context, book *excelize.File, sheet string, lastCol int, rows []dedupCheckRow, hits map[dedupCheckKey][]string) error {
	statusCol, err := excelize.ColumnNumberToName(lastCol + 1)
	if err != nil {
		return err
	}
	reasonCol, err := excelize.ColumnNumberToName(lastCol + 2)
	if err != nil {
		return err
	}
	orgCol, err := excelize.ColumnNumberToName(lastCol + 3)
	if err != nil {
		return err
	}
	if err := book.SetSheetRow(sheet, statusCol+"1", &dedupResultHeaders); err != nil {
		return err
	}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		cells := row.result(hits)
		if err := book.SetSheetRow(sheet, fmt.Sprintf("%s%d", statusCol, row.number), &cells); err != nil {
			return err
		}
	}
	if err := book.SetColWidth(sheet, statusCol, statusCol, 14); err != nil {
		return err
	}
	if err := book.SetColWidth(sheet, reasonCol, reasonCol, 46); err != nil {
		return err
	}
	if err := book.SetColWidth(sheet, orgCol, orgCol, 36); err != nil {
		return err
	}
	// The used range must cover the added columns in readers that rely on it.
	return book.SetSheetDimension(sheet, fmt.Sprintf("A1:%s%d", orgCol, rows[len(rows)-1].number))
}
