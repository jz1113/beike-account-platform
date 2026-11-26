package quarkauth

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"beike/internal/importtemplate"
	"beike/internal/platform"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

const pageSize = 50

func requireImporter(u platform.User) error {
	if u.Global() || u.CanImport {
		return nil
	}
	return platform.ErrForbidden
}

// Template 下载供应商导入模板（11 列，已移除账号性质列）。
func Template(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := requireImporter(u); err != nil {
		return err
	}
	return importtemplate.Download(w, r, importtemplate.QuarkSupplier)
}

func CustomerTemplate(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	return importtemplate.Download(w, r, importtemplate.QuarkCustomer)
}

// Limit synchronous writes before multipart parsing or waiting on the database lock.
var writeSlots = make(chan struct{}, 2)

func beginWrite(w http.ResponseWriter) bool {
	select {
	case writeSlots <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "3")
		platform.Respond(w, http.StatusTooManyRequests, map[string]string{"error": "授权登记或校准正在处理，请稍后重试"})
		return false
	}
}

// SupplierBatch 导入供应商批量模板，可选同时上传截图 zip。
func SupplierBatch(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := requireImporter(u); err != nil {
		return err
	}
	if !beginWrite(w) {
		return nil
	}
	defer func() { <-writeSlots }()

	orgID, err := supplierOrgID(r, u)
	if err != nil {
		return err
	}
	path, err := formAuthorizationFile(r, false)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	images, err := formImages(r)
	if err != nil {
		return err
	}
	layouts, err := importtemplate.Load(r.Context(), platform.DB, importtemplate.QuarkSupplier)
	if err != nil {
		return err
	}
	rows, err := ParseSupplier(r.Context(), path, images, layouts)
	if err != nil {
		return err
	}
	result, err := ApplySupplier(r.Context(), u, orgID, filenameOf(r, "file"), rows)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, result)
	return nil
}

// SupplierSingle 登记一条已提交授权账号，必须上传截图文件。
func SupplierSingle(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := requireImporter(u); err != nil {
		return err
	}
	if !beginWrite(w) {
		return nil
	}
	defer func() { <-writeSlots }()

	orgID, err := supplierOrgID(r, u)
	if err != nil {
		return err
	}
	file, header, err := r.FormFile("screenshot")
	if err != nil {
		return platform.Invalid("请上传私信截图")
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maxImage+1))
	if err != nil {
		return platform.Invalid("截图读取失败")
	}
	row := SupplierRow{
		RowNo: 1, Nature: natureNormal, Reporter: strings.TrimSpace(r.FormValue("reporter")),
		SupplierSubmitText: strings.TrimSpace(r.FormValue("supplier_submit_text")), QuarkNickname: strings.TrimSpace(r.FormValue("quark_nickname")),
		QuarkID: strings.TrimSpace(r.FormValue("quark_id")), Domain: strings.TrimSpace(r.FormValue("domain")),
		Platform: strings.TrimSpace(r.FormValue("platform")), ExternalNickname: strings.TrimSpace(r.FormValue("external_nickname")),
		ExternalID: strings.TrimSpace(r.FormValue("external_id")), Homepage: strings.TrimSpace(r.FormValue("homepage")),
		SupplierLevel: strings.TrimSpace(r.FormValue("supplier_level")), Screenshot: header.Filename,
	}
	images := map[string][]byte{strings.ToLower(header.Filename): body}
	if strings.Contains(header.Filename, "://") {
		return platform.Invalid("请上传图片文件")
	}
	if reason := validateSupplier(&row, images); reason != "" {
		return platform.Invalid(reason)
	}
	result, err := ApplySupplier(r.Context(), u, orgID, header.Filename, []SupplierRow{row})
	if err != nil {
		return err
	}
	if result.Created+result.Matched+result.Pending == 0 {
		return platform.Invalid(firstReason(result.BatchID, r, u))
	}
	platform.Respond(w, 200, result)
	return nil
}

func firstReason(batchID int64, r *http.Request, u platform.User) string {
	var raw string
	_ = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `SELECT COALESCE(exceptions->0->>'reason','') FROM quark_batches WHERE id=$1`, batchID).Scan(&raw)
	})
	if raw == "" {
		raw = "没有写入任何授权记录"
	}
	return raw
}

const authViewSelect = `SELECT a.id,o.name AS org_name,a.nature,a.reporter,a.quark_nickname,a.quark_id,a.domain,a.platform,a.external_nickname,a.external_id,a.homepage,a.supplier_level,COALESCE(to_char(a.submit_auth_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS'),'') AS submit_auth_at,CASE WHEN a.linked_at IS NULL THEN '' ELSE to_char(a.linked_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI:SS') END AS linked_at,CASE a.platform WHEN '抖音' THEN a.auth_douyin WHEN '小红书' THEN a.auth_xiaohongshu ELSE '' END AS platform_auth,a.auth_douyin,a.auth_xiaohongshu,a.auth_dianping,a.auth_ctrip,a.customer_level,a.account_level,a.updated_at,(a.screenshot_key<>'') AS has_screenshot FROM quark_authorizations a JOIN organizations o ON o.id=a.org_id`

func List(w http.ResponseWriter, r *http.Request, u platform.User) error {
	where, args, err := quarkFilters(r, u)
	if err != nil {
		return err
	}
	var total int64
	err = platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `SELECT count(*)::bigint FROM quark_authorizations a WHERE `+where, args...).Scan(&total)
	})
	if err != nil {
		return err
	}
	limit := pageSize
	if n := int(platform.QueryID(r, "limit")); n >= 1 && n <= 48 {
		limit = n
	}
	listArgs := append([]any{}, args...)
	listWhere := where
	if after := platform.QueryID(r, "after"); after > 0 {
		listArgs = append(listArgs, after)
		listWhere += fmt.Sprintf(" AND a.id<$%d", len(listArgs))
	}
	listArgs = append(listArgs, limit)
	sql := fmt.Sprintf(`%s WHERE %s ORDER BY a.id DESC LIMIT $%d`, authViewSelect, listWhere, len(listArgs))
	items, err := platform.QueryRecords(r.Context(), u, sql, listArgs...)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"items": items, "total": total})
	return nil
}

// UpdateAuthorization 供高级管理员人工修改单条授权状态、关联情况及业务时间。
func UpdateAuthorization(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	id := platform.PathID(r)
	if id <= 0 {
		return platform.Invalid("无效的授权记录 ID")
	}
	var in ManualUpdateInput
	if err := platform.Decode(r, &in); err != nil {
		return err
	}
	if !beginWrite(w) {
		return nil
	}
	defer func() { <-writeSlots }()
	if _, err := ManualUpdate(r.Context(), u, id, in); err != nil {
		return err
	}
	items, err := platform.QueryRecords(r.Context(), u, authViewSelect+` WHERE a.id=$1`, id)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return pgx.ErrNoRows
	}
	platform.Respond(w, 200, map[string]any{"item": items[0]})
	return nil
}

func quarkFilters(r *http.Request, u platform.User) (string, []any, error) {
	args := []any{}
	where := []string{"1=1"}
	if !u.Global() {
		where = append(where, "a.nature<>'' AND NOT (a.source='CUSTOMER' AND a.quark_id='')")
	}
	if orgID := platform.QueryID(r, "org_id"); orgID > 0 && u.Global() {
		args = append(args, orgID)
		where = append(where, fmt.Sprintf("a.org_id=$%d", len(args)))
	}
	if nature := strings.TrimSpace(r.URL.Query().Get("nature")); nature != "" {
		args = append(args, nature)
		where = append(where, fmt.Sprintf("a.nature=$%d", len(args)))
	}
	if plat := strings.TrimSpace(r.URL.Query().Get("platform")); plat != "" {
		args = append(args, plat)
		where = append(where, fmt.Sprintf("a.platform=$%d", len(args)))
	}
	// Keep legacy dashboard links working; each explicit dimension takes precedence.
	query := r.URL.Query()
	linked, result, tag := query.Get("linked"), query.Get("channel_result"), query.Get("tag")
	switch status := strings.TrimSpace(query.Get("status")); status {
	case "授权中":
		if !query.Has("linked") {
			linked = "pending"
		}
	case "授权成功", "授权失败", "解除授权":
		if !query.Has("channel_result") {
			result = status
		}
	case "25年账号":
		if !query.Has("tag") {
			tag = "year_2025"
		}
	}
	switch linked {
	case "pending":
		where = append(where, "a.linked_at IS NULL")
	case "linked":
		where = append(where, "a.linked_at IS NOT NULL")
	}
	if result == "uncalibrated" {
		result = ""
	} else if result == "" {
		result = "__all__"
	}
	if result != "__all__" {
		args = append(args, result)
		where = append(where, fmt.Sprintf(`CASE a.platform WHEN '抖音' THEN a.auth_douyin WHEN '小红书' THEN a.auth_xiaohongshu ELSE '' END=$%d`, len(args)))
	}
	if tag == "year_2025" {
		where = append(where, "a.customer_level='2'")
	}
	if acctLevel := strings.TrimSpace(r.URL.Query().Get("account_level")); acctLevel != "" {
		args = append(args, acctLevel)
		where = append(where, fmt.Sprintf("UPPER(TRIM(a.account_level))=UPPER($%d)", len(args)))
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		where = append(where, fmt.Sprintf("(a.quark_nickname ILIKE $%d OR a.quark_id ILIKE $%d OR a.external_nickname ILIKE $%d OR a.external_id ILIKE $%d OR a.homepage ILIKE $%d OR a.reporter ILIKE $%d)", n, n, n, n, n, n))
	}
	if err := appendQuarkDateFilters(query, &where, &args, "a.submit_auth_at", "a.linked_at"); err != nil {
		return "", nil, err
	}
	return strings.Join(where, " AND "), args, nil
}

func appendQuarkDateFilters(query url.Values, where *[]string, args *[]any, submitCol, linkedCol string) error {
	for _, date := range []struct {
		startParam, endParam, legacyParam, column, label string
	}{
		{"submit_auth_start", "submit_auth_end", "submit_auth_date", submitCol, "提交授权时间"},
		{"linked_start", "linked_end", "linked_date", linkedCol, "后台关联时间"},
	} {
		startRaw := strings.TrimSpace(query.Get(date.startParam))
		endRaw := strings.TrimSpace(query.Get(date.endParam))
		if startRaw == "" && endRaw == "" {
			if legacy := strings.TrimSpace(query.Get(date.legacyParam)); legacy != "" {
				startRaw = legacy
				endRaw = legacy
			}
		}
		if startRaw == "" && endRaw == "" {
			continue
		}
		start, end, err := platform.ParseDayRange(startRaw, endRaw)
		if err != nil {
			return platform.Invalid(date.label + "：" + err.Error())
		}
		if start != nil {
			*args = append(*args, *start)
			*where = append(*where, fmt.Sprintf("%s >= $%d", date.column, len(*args)))
		}
		if end != nil {
			*args = append(*args, *end)
			*where = append(*where, fmt.Sprintf("%s < $%d", date.column, len(*args)))
		}
	}
	return nil
}

func Summary(w http.ResponseWriter, r *http.Request, u platform.User) error {
	scope := "TRUE"
	args := []any{}
	if !u.Global() {
		scope = "nature<>'' AND NOT (source='CUSTOMER' AND quark_id='')"
	} else if raw := strings.TrimSpace(r.URL.Query().Get("org_id")); raw != "" {
		orgID, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || orgID <= 0 {
			return platform.Invalid("机构不正确")
		}
		scope = "org_id=$1"
		args = append(args, orgID)
	}
	sql := fmt.Sprintf(`SELECT count(*)::bigint,
count(*) FILTER (WHERE linked_at IS NULL)::bigint,
count(*) FILTER (WHERE CASE platform WHEN '抖音' THEN auth_douyin WHEN '小红书' THEN auth_xiaohongshu ELSE '' END='授权成功')::bigint,
count(*) FILTER (WHERE CASE platform WHEN '抖音' THEN auth_douyin WHEN '小红书' THEN auth_xiaohongshu ELSE '' END='授权失败')::bigint,
count(*) FILTER (WHERE CASE platform WHEN '抖音' THEN auth_douyin WHEN '小红书' THEN auth_xiaohongshu ELSE '' END='解除授权')::bigint,
count(*) FILTER (WHERE customer_level='2')::bigint,
count(*) FILTER (WHERE platform='抖音' AND auth_douyin='授权成功')::bigint,
count(*) FILTER (WHERE platform='抖音' AND auth_douyin='授权失败')::bigint,
count(*) FILTER (WHERE platform='小红书' AND auth_xiaohongshu='授权成功')::bigint,
count(*) FILTER (WHERE platform='小红书' AND auth_xiaohongshu='授权失败')::bigint
FROM quark_authorizations WHERE %s`, scope)
	var total, authorizing, success, failed, revoked, year, dyOK, dyBad, xhsOK, xhsBad int64
	err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), sql, args...).Scan(&total, &authorizing, &success, &failed, &revoked, &year, &dyOK, &dyBad, &xhsOK, &xhsBad)
	})
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{
		"total": total, "authorizing": authorizing, "success": success, "failed": failed, "revoked": revoked, "year_2025": year,
		"platforms": map[string]any{
			"抖音":  map[string]int64{"success": dyOK, "failed": dyBad},
			"小红书": map[string]int64{"success": xhsOK, "failed": xhsBad},
		},
	})
	return nil
}

func Events(w http.ResponseWriter, r *http.Request, u platform.User) error {
	id := platform.PathID(r)
	if err := visible(r, u, id); err != nil {
		return err
	}
	items, err := platform.QueryRecords(r.Context(), u, `SELECT id,action,before::text AS before,after::text AS after,batch_id,created_at FROM quark_auth_events WHERE authorization_id=$1 ORDER BY id DESC LIMIT 50`, id)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"items": items})
	return nil
}

func Screenshot(w http.ResponseWriter, r *http.Request, u platform.User) error {
	id := platform.PathID(r)
	var key string
	err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		if err := hideUnclaimed(tx, r, u, id); err != nil {
			return err
		}
		return tx.QueryRow(r.Context(), `SELECT screenshot_key FROM quark_authorizations WHERE id=$1`, id).Scan(&key)
	})
	if err != nil {
		return err
	}
	if key == "" {
		return platform.Invalid("这条记录没有截图")
	}
	if strings.HasPrefix(key, "http://") || strings.HasPrefix(key, "https://") {
		http.Redirect(w, r, key, http.StatusFound)
		return nil
	}
	body, kind, err := OpenStore().Get(r.Context(), key)
	if err != nil {
		return platform.Invalid("截图不存在或暂时无法读取")
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", "attachment; filename=\"screenshot\"")
	w.Header().Set("Cache-Control", "private, max-age=60")
	_, err = w.Write(body)
	return err
}

func Batches(w http.ResponseWriter, r *http.Request, u platform.User) error {
	items, err := platform.QueryRecords(r.Context(), u, `SELECT id,kind,filename,total,matched,created_count,rejected,pending,sheet_issues,truncated,created_at FROM quark_batches WHERE ($1::bigint=0 OR id<$1) ORDER BY id DESC LIMIT 21`, platform.QueryID(r, "before"))
	if err != nil {
		return err
	}
	next := int64(0)
	if len(items) > 20 {
		items = items[:20]
		next = items[19]["id"].(int64)
	}
	platform.Respond(w, 200, map[string]any{"items": items, "next": next})
	return nil
}

func Exceptions(w http.ResponseWriter, r *http.Request, u platform.User) error {
	id := platform.PathID(r)
	var raw []byte
	err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `SELECT exceptions FROM quark_batches WHERE id=$1`, id).Scan(&raw)
	})
	if err != nil {
		return err
	}
	f := excelize.NewFile()
	defer f.Close()
	header := []any{"工作表", "行号", "平台", "主页链接", "原因"}
	if err = f.SetSheetRow("Sheet1", "A1", &header); err != nil {
		return err
	}
	var items []Exception
	if err = json.Unmarshal(raw, &items); err != nil {
		return err
	}
	for i, item := range items {
		line := []any{item.Sheet, item.RowNo, item.Platform, item.Homepage, item.Reason}
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err = f.SetSheetRow("Sheet1", cell, &line); err != nil {
			return err
		}
	}
	if err = f.SetSheetDimension("Sheet1", fmt.Sprintf("A1:E%d", len(items)+1)); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="quark-exceptions-%d.xlsx"`, id))
	return f.Write(w)
}

func visible(r *http.Request, u platform.User, id int64) error {
	return platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		return hideUnclaimed(tx, r, u, id)
	})
}

func hideUnclaimed(tx pgx.Tx, r *http.Request, u platform.User, id int64) error {
	var nature, source, quarkID string
	if err := tx.QueryRow(r.Context(), `SELECT nature,source,quark_id FROM quark_authorizations WHERE id=$1`, id).Scan(&nature, &source, &quarkID); err != nil {
		return err
	}
	if (nature == "" || (source == sourceCustomer && quarkID == "")) && !u.Global() {
		return pgx.ErrNoRows
	}
	return nil
}

func supplierOrgID(r *http.Request, u platform.User) (int64, error) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		return 0, platform.Invalid("上传内容过大或格式不正确")
	}
	if !u.Global() {
		if !u.CanImport || u.OrgKind != "SUPPLIER" {
			return 0, platform.ErrForbidden
		}
		return u.OrgID, nil
	}
	orgID, _ := strconv.ParseInt(r.FormValue("org_id"), 10, 64)
	if orgID <= 0 {
		return 0, platform.Invalid("请选择供应商机构")
	}
	return orgID, nil
}

func formAuthorizationFile(r *http.Request, allowCSV bool) (string, error) {
	if r.MultipartForm == nil {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			return "", platform.Invalid("上传内容过大或格式不正确")
		}
	}
	message := "请上传 .xlsx 工作簿"
	if allowCSV {
		message = "请上传 .xlsx 或 .csv 客户授权表"
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		return "", platform.Invalid(message)
	}
	defer file.Close()
	extension := strings.ToLower(filepath.Ext(header.Filename))
	if extension != ".xlsx" && !(allowCSV && extension == ".csv") {
		return "", platform.Invalid(message)
	}
	tmp, err := os.CreateTemp("", "quark-*"+extension)
	if err != nil {
		return "", err
	}
	defer tmp.Close()
	n, err := io.Copy(tmp, io.LimitReader(file, (50<<20)+1))
	if err == nil && n > 50<<20 {
		err = platform.Invalid("授权表不能超过 50MB")
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

func formImages(r *http.Request) (map[string][]byte, error) {
	file, _, err := r.FormFile("images")
	if err != nil {
		return map[string][]byte{}, nil
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, 64<<20))
	if err != nil {
		return nil, platform.Invalid("截图压缩包读取失败")
	}
	return ReadImages(body)
}

func filenameOf(r *http.Request, field string) string {
	if r.MultipartForm == nil || len(r.MultipartForm.File[field]) == 0 {
		return ""
	}
	return r.MultipartForm.File[field][0].Filename
}
