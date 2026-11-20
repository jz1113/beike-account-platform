package highvalue

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

const listSelect = `SELECT a.id,a.platform,a.nickname,a.homepage,a.url_key,a.external_id,
COALESCE(a.assigned_org_id,0) AS assigned_org_id,
COALESCE(o.name,'') AS assigned_org_name,
CASE WHEN a.assigned_at IS NULL THEN '' ELSE to_char(a.assigned_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') END AS assigned_at,
to_char(a.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') AS created_at,
to_char(a.updated_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') AS updated_at,
a.note
FROM high_value_accounts a
LEFT JOIN organizations o ON o.id=a.assigned_org_id`

// Template 下载高价值账号标准导入模板（昵称、链接）。
func Template(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	f, err := BuildTemplate()
	if err != nil {
		return err
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="high-value-template.xlsx"`)
	return f.Write(w)
}

// Import 支持管理员通过文件（.xlsx/.csv）或文本粘贴（昵称,链接）批量导入高价值专用数据库。
func Import(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			return platform.Invalid("上传内容过大或格式不正确")
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			return platform.Invalid("请选择 .xlsx 或 .csv 文件")
		}
		defer file.Close()
		lower := strings.ToLower(header.Filename)
		note := r.FormValue("note")
		var rows []ImportRow
		if strings.HasSuffix(lower, ".csv") {
			body, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
			if err != nil {
				return platform.Invalid("读取 CSV 文件失败")
			}
			if len(body) > maxFileBytes {
				return platform.Invalid("文件不能超过 50MB")
			}
			rows, err = ParseCSV(body)
			if err != nil {
				return err
			}
		} else if strings.HasSuffix(lower, ".xlsx") {
			tmp, err := os.CreateTemp("", "hv-*.xlsx")
			if err != nil {
				return err
			}
			tmpPath := tmp.Name()
			defer os.Remove(tmpPath)
			n, copyErr := io.Copy(tmp, io.LimitReader(file, maxFileBytes+1))
			closeErr := tmp.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			if n > maxFileBytes {
				return platform.Invalid("文件不能超过 50MB")
			}
			rows, err = ParseWorkbook(r.Context(), tmpPath)
			if err != nil {
				return err
			}
		} else {
			return platform.Invalid("仅支持上传 .xlsx 或 .csv 文件")
		}
		res, err := ImportAccounts(r.Context(), u, "FILE", header.Filename, rows, note)
		if err != nil {
			return err
		}
		platform.Respond(w, 200, res)
		return nil
	}

	var in struct {
		Text string `json:"text"`
		Note string `json:"note"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return err
	}
	rows, err := ParseText(in.Text)
	if err != nil {
		return err
	}
	res, err := ImportAccounts(r.Context(), u, "TEXT", "文本粘贴导入", rows, in.Note)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, res)
	return nil
}

func buildFilters(r *http.Request, u platform.User) (string, []any) {
	where := []string{"1=1"}
	args := []any{}
	q := r.URL.Query()
	if plat := strings.TrimSpace(q.Get("platform")); plat != "" {
		args = append(args, plat)
		where = append(where, fmt.Sprintf("a.platform=$%d", len(args)))
	}
	if u.Global() {
		switch strings.TrimSpace(q.Get("status")) {
		case "unassigned":
			where = append(where, "a.assigned_org_id IS NULL")
		case "assigned":
			where = append(where, "a.assigned_org_id IS NOT NULL")
		}
		if orgID := platform.QueryID(r, "org_id"); orgID > 0 {
			args = append(args, orgID)
			where = append(where, fmt.Sprintf("a.assigned_org_id=$%d", len(args)))
		}
	}
	if keyword := strings.TrimSpace(q.Get("q")); keyword != "" {
		args = append(args, "%"+keyword+"%")
		n := len(args)
		where = append(where, fmt.Sprintf("(a.nickname ILIKE $%d OR a.homepage ILIKE $%d OR a.external_id ILIKE $%d)", n, n, n))
	}
	return strings.Join(where, " AND "), args
}

// List 查询高价值账号列表（管理员看全库，供应商受 RLS 隔离仅看已下发给本机构的记录）。
func List(w http.ResponseWriter, r *http.Request, u platform.User) error {
	where, args := buildFilters(r, u)
	var total, allCount, unassignedCount, assignedCount int64
	err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `SELECT count(*)::bigint FROM high_value_accounts a WHERE `+where, args...).Scan(&total); err != nil {
			return err
		}
		return tx.QueryRow(r.Context(), `SELECT count(*)::bigint,
			count(*) FILTER (WHERE assigned_org_id IS NULL)::bigint,
			count(*) FILTER (WHERE assigned_org_id IS NOT NULL)::bigint
			FROM high_value_accounts`).Scan(&allCount, &unassignedCount, &assignedCount)
	})
	if err != nil {
		return err
	}

	limit := 24
	if n := int(platform.QueryID(r, "limit")); n == 12 || n == 24 || n == 48 || n == 100 {
		limit = n
	}
	listArgs := append([]any{}, args...)
	listWhere := where
	if after := platform.QueryID(r, "after"); after > 0 {
		listArgs = append(listArgs, after)
		listWhere += fmt.Sprintf(" AND a.id<$%d", len(listArgs))
	}
	listArgs = append(listArgs, limit)
	sql := fmt.Sprintf(`%s WHERE %s ORDER BY a.id DESC LIMIT $%d`, listSelect, listWhere, len(listArgs))
	items, err := platform.QueryRecords(r.Context(), u, sql, listArgs...)
	if err != nil {
		return err
	}
	summary := map[string]any{"total": allCount}
	if u.Global() {
		summary["unassigned"] = unassignedCount
		summary["assigned"] = assignedCount
	}
	platform.Respond(w, 200, map[string]any{
		"items":   items,
		"total":   total,
		"summary": summary,
	})
	return nil
}

// Export 按当前筛选导出高价值账号 Excel。供应商仅导出已下发给本机构的账号。
func Export(w http.ResponseWriter, r *http.Request, u platform.User) error {
	where, args := buildFilters(r, u)
	items, err := platform.QueryRecords(r.Context(), u, listSelect+` WHERE `+where+` ORDER BY a.id DESC`, args...)
	if err != nil {
		return err
	}
	f := excelize.NewFile()
	defer f.Close()
	sw, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		return err
	}
	if u.Global() {
		if err := sw.SetRow("A1", []any{"平台", "昵称", "外站ID", "主页链接", "分配状态", "所属供应商", "下发时间", "入库时间"}); err != nil {
			return err
		}
		for i, item := range items {
			status := "待下发"
			if orgName, _ := item["assigned_org_name"].(string); orgName != "" {
				status = "已下发"
			}
			cell, _ := excelize.CoordinatesToCellName(1, i+2)
			if err := sw.SetRow(cell, []any{
				item["platform"], item["nickname"], item["external_id"], item["homepage"],
				status, item["assigned_org_name"], item["assigned_at"], item["created_at"],
			}); err != nil {
				return err
			}
		}
	} else {
		if err := sw.SetRow("A1", []any{"平台", "昵称", "外站ID", "主页链接", "下发时间"}); err != nil {
			return err
		}
		for i, item := range items {
			cell, _ := excelize.CoordinatesToCellName(1, i+2)
			if err := sw.SetRow(cell, []any{
				item["platform"], item["nickname"], item["external_id"], item["homepage"], item["assigned_at"],
			}); err != nil {
				return err
			}
		}
	}
	if err := sw.Flush(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="high-value-accounts.xlsx"`)
	return f.Write(w)
}

// Assign 由贝壳高级管理员将高价值账号下发或改派给指定供应商。
func Assign(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var in struct {
		IDs   []int64 `json:"ids"`
		OrgID int64   `json:"org_id"`
		Note  string  `json:"note"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return err
	}
	if in.OrgID <= 0 {
		return platform.Invalid("请选择目标供应商机构")
	}
	res, err := AssignOrReclaim(r.Context(), u, in.IDs, in.OrgID, in.Note)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, res)
	return nil
}

// Reclaim 由贝壳高级管理员将已下发给供应商的高价值账号收回至专用数据库池。
func Reclaim(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	var in struct {
		IDs  []int64 `json:"ids"`
		Note string  `json:"note"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return err
	}
	res, err := AssignOrReclaim(r.Context(), u, in.IDs, 0, in.Note)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, res)
	return nil
}

// Delete 移除未下发的高价值账号记录。
func Delete(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	if err := DeleteAccount(r.Context(), u, platform.PathID(r)); err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}

// Events 查询单条高价值账号的导入、下发、改派与收回历史。
func Events(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	id := platform.PathID(r)
	if id <= 0 {
		return platform.Invalid("无效的高价值账号 ID")
	}
	items, err := platform.QueryRecords(r.Context(), u, `SELECT e.id,e.action,COALESCE(fo.name,'') AS from_org_name,COALESCE(to_o.name,'') AS to_org_name,e.note,
		COALESCE(u.nickname,u.username) AS actor_name,
		to_char(e.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') AS created_at
		FROM high_value_events e
		JOIN users u ON u.id=e.actor_id
		LEFT JOIN organizations fo ON fo.id=e.from_org_id
		LEFT JOIN organizations to_o ON to_o.id=e.to_org_id
		WHERE e.account_id=$1 ORDER BY e.id DESC LIMIT 50`, id)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"items": items})
	return nil
}

// Batches 查询最近的高价值导入批次回执。
func Batches(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	items, err := platform.QueryRecords(r.Context(), u, `SELECT b.id,b.source_type,b.filename,b.total,b.created_count,b.updated_count,b.rejected,
		COALESCE(u.nickname,u.username) AS actor_name,
		to_char(b.created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') AS created_at
		FROM high_value_import_batches b JOIN users u ON u.id=b.actor_id ORDER BY b.id DESC LIMIT 30`)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"items": items})
	return nil
}

// BatchExceptions 下载指定高价值导入批次的异常明细 Excel。
func BatchExceptions(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	id := platform.PathID(r)
	var raw []byte
	err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `SELECT exceptions FROM high_value_import_batches WHERE id=$1`, id).Scan(&raw)
	})
	if err != nil {
		return err
	}
	var items []Exception
	if err = json.Unmarshal(raw, &items); err != nil {
		return err
	}
	f, err := ExportExceptionsWorkbook(items)
	if err != nil {
		return err
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="high-value-exceptions-%s.xlsx"`, strconv.FormatInt(id, 10)))
	return f.Write(w)
}
