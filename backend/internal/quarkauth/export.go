package quarkauth

import (
	"fmt"
	"net/http"

	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

const authorizationExportColumns = `id::text, org_name, COALESCE(NULLIF(nature,''),'待认领'), platform,
	external_nickname, external_id, homepage, quark_nickname, quark_id, domain, reporter,
	account_level, submit_auth_at, linked_at, COALESCE(NULLIF(platform_auth,''),'授权中'),
	auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip, CASE WHEN has_screenshot THEN '有' ELSE '无' END`

// ExportAuthorizations exports all rows visible to the caller under the list filters.
func ExportAuthorizations(w http.ResponseWriter, r *http.Request, u platform.User) error {
	where, args, err := quarkFilters(r, u)
	if err != nil {
		return err
	}

	workbook := excelize.NewFile()
	defer workbook.Close()
	const sheet = "夸克授权库"
	if err := workbook.SetSheetName("Sheet1", sheet); err != nil {
		return err
	}
	headerStyle, err := workbook.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "233955"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"E7EFFA"}, Pattern: 1},
	})
	if err != nil {
		return err
	}
	writer, err := authorizationExportSheet(workbook, sheet, headerStyle)
	if err != nil {
		return err
	}

	ctx := r.Context()
	err = platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		sql := `SELECT ` + authorizationExportColumns + ` FROM (` + authViewSelect + ` WHERE ` + where + `) AS authorizations ORDER BY authorizations.id DESC`
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		sheetNumber, rowNumber := 1, 2
		for rows.Next() {
			if err := ctx.Err(); err != nil {
				return err
			}
			if rowNumber > excelize.TotalRows {
				if err := writer.Flush(); err != nil {
					return err
				}
				sheetNumber++
				name := fmt.Sprintf("%s %d", sheet, sheetNumber)
				if _, err := workbook.NewSheet(name); err != nil {
					return err
				}
				writer, err = authorizationExportSheet(workbook, name, headerStyle)
				if err != nil {
					return err
				}
				rowNumber = 2
			}
			values, err := rows.Values()
			if err != nil {
				return err
			}
			if err := writer.SetRow(fmt.Sprintf("A%d", rowNumber), values); err != nil {
				return err
			}
			rowNumber++
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	if err := writer.Flush(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="quark-authorizations.xlsx"`)
	return workbook.Write(w)
}

func authorizationExportSheet(workbook *excelize.File, name string, style int) (*excelize.StreamWriter, error) {
	// The stream has no final row count yet. Omit the default A1 used range.
	if err := workbook.SetSheetDimension(name, ""); err != nil {
		return nil, err
	}
	writer, err := workbook.NewStreamWriter(name)
	if err != nil {
		return nil, err
	}
	if err := writer.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, err
	}
	headers := []string{
		"档案 ID", "机构", "账号性质", "平台", "外站昵称", "外站 ID", "主页链接",
		"夸克昵称", "夸克 ID", "领域", "登记人", "账号等级", "提交授权时间", "后台关联时间",
		"渠道结果", "抖音授权状态", "小红书授权状态", "大众点评授权状态", "携程授权状态", "私信截图",
	}
	widths := []float64{12, 18, 14, 12, 22, 28, 58, 22, 24, 14, 16, 12, 22, 22, 14, 16, 18, 20, 16, 14}
	cells := make([]any, len(headers))
	for i, header := range headers {
		if err := writer.SetColWidth(i+1, i+1, widths[i]); err != nil {
			return nil, err
		}
		cells[i] = excelize.Cell{StyleID: style, Value: header}
	}
	return writer, writer.SetRow("A1", cells, excelize.RowOpts{Height: 23})
}
