package quarkauth

import (
	"fmt"
	"net/http"
	"strings"

	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

const libraryViewSelect = `SELECT l.id,l.platform,l.homepage,l.external_id,l.account_name,l.author_name,l.domain,l.customer_level,
COALESCE(to_char(l.submit_auth_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),'') AS submit_auth_at,
CASE WHEN l.linked_at IS NULL THEN '' ELSE to_char(l.linked_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') END AS linked_at,
CASE l.platform WHEN '抖音' THEN l.auth_douyin WHEN '小红书' THEN l.auth_xiaohongshu ELSE '' END AS platform_auth,
l.auth_douyin,l.auth_xiaohongshu,l.auth_dianping,l.auth_ctrip,
COALESCE(l.batch_id,0) AS batch_id,l.filename,
to_char(l.updated_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') AS updated_at
FROM quark_auth_library l`

func libraryFilters(r *http.Request) (string, []any, error) {
	query := r.URL.Query()
	args := []any{}
	where := []string{"1=1"}
	if plat := strings.TrimSpace(query.Get("platform")); plat != "" {
		args = append(args, plat)
		where = append(where, fmt.Sprintf("l.platform=$%d", len(args)))
	}
	switch strings.TrimSpace(query.Get("linked")) {
	case "pending":
		where = append(where, "l.linked_at IS NULL")
	case "linked":
		where = append(where, "l.linked_at IS NOT NULL")
	}
	result := strings.TrimSpace(query.Get("channel_result"))
	if result == "uncalibrated" {
		result = ""
	} else if result == "" {
		result = "__all__"
	}
	if result != "__all__" {
		args = append(args, result)
		where = append(where, fmt.Sprintf(`CASE l.platform WHEN '抖音' THEN l.auth_douyin WHEN '小红书' THEN l.auth_xiaohongshu ELSE '' END=$%d`, len(args)))
	}
	if q := strings.TrimSpace(query.Get("q")); q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		where = append(where, fmt.Sprintf("(l.account_name ILIKE $%d OR l.author_name ILIKE $%d OR l.external_id ILIKE $%d OR l.homepage ILIKE $%d OR l.domain ILIKE $%d OR l.filename ILIKE $%d)", n, n, n, n, n, n))
	}
	if err := appendQuarkDateFilters(query, &where, &args, "l.submit_auth_at", "l.linked_at"); err != nil {
		return "", nil, err
	}
	return strings.Join(where, " AND "), args, nil
}

// LibraryList 查询夸克授权库数据（仅贝壳全局管理员可访问）。
func LibraryList(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	where, args, err := libraryFilters(r)
	if err != nil {
		return err
	}
	var total, sumTotal, sumSuccess, sumAuthorizing, sumFailed, sumRevoked int64
	err = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `SELECT count(*)::bigint FROM quark_auth_library l WHERE `+where, args...).Scan(&total); err != nil {
			return err
		}
		return tx.QueryRow(r.Context(), `SELECT count(*)::bigint,
			count(*) FILTER (WHERE CASE platform WHEN '抖音' THEN auth_douyin WHEN '小红书' THEN auth_xiaohongshu ELSE '' END='授权成功')::bigint,
			count(*) FILTER (WHERE CASE platform WHEN '抖音' THEN auth_douyin WHEN '小红书' THEN auth_xiaohongshu ELSE '' END='')::bigint,
			count(*) FILTER (WHERE CASE platform WHEN '抖音' THEN auth_douyin WHEN '小红书' THEN auth_xiaohongshu ELSE '' END='授权失败')::bigint,
			count(*) FILTER (WHERE CASE platform WHEN '抖音' THEN auth_douyin WHEN '小红书' THEN auth_xiaohongshu ELSE '' END='解除授权')::bigint
			FROM quark_auth_library`).Scan(&sumTotal, &sumSuccess, &sumAuthorizing, &sumFailed, &sumRevoked)
	})
	if err != nil {
		return err
	}
	limit := pageSize
	if n := int(platform.QueryID(r, "limit")); n >= 1 && n <= 100 {
		limit = n
	}
	listArgs := append([]any{}, args...)
	listWhere := where
	if after := platform.QueryID(r, "after"); after > 0 {
		listArgs = append(listArgs, after)
		listWhere += fmt.Sprintf(" AND l.id<$%d", len(listArgs))
	}
	listArgs = append(listArgs, limit+1)
	sql := fmt.Sprintf(`%s WHERE %s ORDER BY l.id DESC LIMIT $%d`, libraryViewSelect, listWhere, len(listArgs))
	items, err := platform.QueryRecords(r.Context(), u, sql, listArgs...)
	if err != nil {
		return err
	}
	next := int64(0)
	if len(items) > limit {
		items = items[:limit]
		if id, ok := items[limit-1]["id"].(int64); ok {
			next = id
		}
	}
	platform.Respond(w, 200, map[string]any{
		"items": items,
		"total": total,
		"next":  next,
		"summary": map[string]int64{
			"total":       sumTotal,
			"success":     sumSuccess,
			"authorizing": sumAuthorizing,
			"failed":      sumFailed,
			"revoked":     sumRevoked,
		},
	})
	return nil
}

const libraryExportColumns = `id::text, platform, account_name, author_name, domain, homepage, external_id,
	CASE WHEN linked_at <> '' THEN '已关联' ELSE '待关联' END,
	COALESCE(NULLIF(platform_auth,''),'授权中'),
	auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
	customer_level, submit_auth_at, linked_at, filename, updated_at`

// ExportLibrary 导出当前筛选条件下的夸克授权库 Excel。
func ExportLibrary(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	where, args, err := libraryFilters(r)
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
	writer, err := libraryExportSheet(workbook, sheet, headerStyle)
	if err != nil {
		return err
	}
	ctx := r.Context()
	err = platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		sql := `SELECT ` + libraryExportColumns + ` FROM (` + libraryViewSelect + ` WHERE ` + where + `) AS lib ORDER BY lib.id DESC`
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
				writer, err = libraryExportSheet(workbook, name, headerStyle)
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
	w.Header().Set("Content-Disposition", `attachment; filename="quark-auth-library.xlsx"`)
	return workbook.Write(w)
}

func libraryExportSheet(workbook *excelize.File, name string, style int) (*excelize.StreamWriter, error) {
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
		"记录 ID", "平台", "账号名称", "作者名称", "领域", "主页链接", "外站 ID",
		"关联情况", "渠道结果", "抖音授权状态", "小红书授权状态", "大众点评授权状态", "携程授权状态",
		"作者等级", "提交授权时间", "后台关联时间", "同步文件", "更新时间",
	}
	widths := []float64{12, 12, 22, 22, 14, 58, 28, 12, 14, 16, 18, 20, 16, 12, 22, 22, 28, 22}
	cells := make([]any, len(headers))
	for i, header := range headers {
		if err := writer.SetColWidth(i+1, i+1, widths[i]); err != nil {
			return nil, err
		}
		cells[i] = excelize.Cell{StyleID: style, Value: header}
	}
	return writer, writer.SetRow("A1", cells, excelize.RowOpts{Height: 23})
}
