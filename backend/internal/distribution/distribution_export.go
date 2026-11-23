package distribution

import (
	"beike/internal/platform"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

const distributionSheet = "Sheet1"

func distributionImportHeaders() []string {
	return []string{
		"序号", "平台", "是否失效数据", "账号昵称", "主页链接",
		"跨平台昵称重复", "小红书号/抖音号", "账号等级", "粉丝总数", "作品总数",
		"审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因",
		"备注",
	}
}

// distributionYellowHeaderCols 是客户要求标黄的重点列（从 1 开始）。
func distributionYellowHeaderCols() map[int]bool {
	return map[int]bool{
		4: true, 5: true, 7: true, 8: true, 11: true, 12: true, 15: true, 16: true, 17: true,
	}
}

// distributionColWidths 是导入模板的列宽，不含分发时间。
var distributionColWidths = []float64{10, 12, 14, 22, 36, 16, 20, 12, 14, 14, 16, 14, 22, 14, 32, 30}

const distributionTimeColWidth = 18

func distributionHeaderStyle(f *excelize.File, fill string) (int, error) {
	grey := excelize.Border{Color: "#D0D0D0", Style: 1}
	return f.NewStyle(&excelize.Style{
		Fill:      excelize.Fill{Type: "pattern", Color: []string{fill}, Pattern: 1},
		Font:      &excelize.Font{Bold: true, Family: "Microsoft YaHei", Size: 11},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		Border: []excelize.Border{
			{Type: "left", Color: grey.Color, Style: grey.Style}, {Type: "top", Color: grey.Color, Style: grey.Style},
			{Type: "bottom", Color: grey.Color, Style: grey.Style}, {Type: "right", Color: grey.Color, Style: grey.Style},
		},
	})
}

// newDistributionWriter 创建流式工作表并写入带黄色标记的表头。
func newDistributionWriter(f *excelize.File, headers []string, extraWidths ...float64) (*excelize.StreamWriter, error) {
	sw, err := f.NewStreamWriter(distributionSheet)
	if err != nil {
		return nil, err
	}
	yellow, err := distributionHeaderStyle(f, "#FFFF00")
	if err != nil {
		return nil, err
	}
	normal, err := distributionHeaderStyle(f, "#F2F4F7")
	if err != nil {
		return nil, err
	}
	widths := append(append([]float64{}, distributionColWidths...), extraWidths...)
	for i, w := range widths {
		if err = sw.SetColWidth(i+1, i+1, w); err != nil {
			return nil, err
		}
	}
	yellowCols := distributionYellowHeaderCols()
	cells := make([]any, len(headers))
	for i, h := range headers {
		style := normal
		if yellowCols[i+1] {
			style = yellow
		}
		cells[i] = excelize.Cell{StyleID: style, Value: h}
	}
	if err = sw.SetRow("A1", cells, excelize.RowOpts{Height: 26}); err != nil {
		return nil, err
	}
	return sw, nil
}

func writeWorkbook(w http.ResponseWriter, f *excelize.File, filename string) error {
	buf, err := f.WriteToBuffer()
	if err != nil {
		return fmt.Errorf("生成 Excel 数据流失败: %w", err)
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(200)
	_, err = w.Write(buf.Bytes())
	return err
}

func Template(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	f := excelize.NewFile()
	defer f.Close()
	sw, err := newDistributionWriter(f, distributionImportHeaders())
	if err != nil {
		return err
	}
	if err = sw.Flush(); err != nil {
		return err
	}
	return writeWorkbook(w, f, "distribution-template.xlsx")
}

// distributionExport 生成与客户标准格式（含标黄表头）一致的 Excel。
func Export(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var req DistributionExportRequest
	if err := platform.Decode(r, &req); err != nil {
		return err
	}
	var exportRows []DistributionRow
	if req.SyncOnExport {
		if err := platform.HeavyTransaction(r.Context(), u, platform.Invalid("已有分发正在写入"), func(tx pgx.Tx) error {
			confirmResult, e := confirmDistributionData(r.Context(), tx, u, req.DistributionSyncRequest)
			if e != nil {
				return e
			}
			matchedAccounts := 0
			for _, row := range confirmResult.rows {
				if row.Matched && row.MatchedFromAccounts && row.MatchedInternalId > 0 {
					matchedAccounts++
				}
			}
			if confirmResult.Synced == 0 && matchedAccounts > 0 && confirmResult.SkippedManual == 0 && confirmResult.SkippedUnexported == 0 {
				return platform.Invalid("导出同步失败：没有可写回的库内账号")
			}
			exportRows = filterDistributionRows(confirmResult.rows, req.FilterOrg, req.FilterStatus, req.FilterLevel)
			return nil
		}); err != nil {
			return err
		}
		platform.InvalidateReadCache()
	} else {
		if req.IncludeOrgCol {
			// 导出「匹配机构」列时必须使用服务端的匹配结果。
			if err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
				return applyMatches(r.Context(), tx, req.Rows, false)
			}); err != nil {
				return err
			}
		}
		exportRows = filterDistributionRows(req.Rows, req.FilterOrg, req.FilterStatus, req.FilterLevel)
	}
	currentDayStr := platform.CurrentDay()

	f := excelize.NewFile()
	defer f.Close()
	headers := append(distributionImportHeaders(), "分发时间")
	extra := []float64{distributionTimeColWidth}
	if req.IncludeOrgCol {
		headers = append(headers, "匹配机构", "提报人")
		extra = append(extra, 20, 20)
	}
	sw, err := newDistributionWriter(f, headers, extra...)
	if err != nil {
		return err
	}
	for i, row := range exportRows {
		distTime := row.DistributeTime
		if distTime == "" || strings.Contains(distTime, "北京时间") {
			distTime = currentDayStr
		}
		vals := []any{
			i + 1, row.Platform, row.InvalidStatus, row.Nickname, row.Homepage,
			row.DupAcrossPlatform, row.AccountId, row.Level, row.Followers, row.Works,
			row.AuditStatus, row.DupStatus, row.SubmitTime, row.UploadStatus, row.RejectReason,
			row.Note, distTime,
		}
		if req.IncludeOrgCol {
			org := row.MatchedOrgName
			if !row.Matched {
				org = "库外未匹配"
			}
			vals = append(vals, org, row.MatchedReporter)
		}
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err = sw.SetRow(cell, vals); err != nil {
			return err
		}
	}
	if err = sw.Flush(); err != nil {
		return err
	}
	name := fmt.Sprintf("账号数据分发表-%s.xlsx", currentDayStr)
	if req.FilterOrg != "" && req.FilterOrg != "ALL" {
		name = fmt.Sprintf("账号数据分发-%s-%s.xlsx", req.FilterOrg, currentDayStr)
	}
	return writeWorkbook(w, f, name)
}
