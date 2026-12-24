package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func doMultipartUploadWithFields(t *testing.T, h http.Handler, path, token, fieldName, filename string, content []byte, extra map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile(fieldName, filename)
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write file part failed: %v", err)
	}
	for k, v := range extra {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("WriteField failed: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer failed: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeOKData(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，实际=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
		Message string         `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v body=%s", err, rec.Body.String())
	}
	if !resp.Success {
		t.Fatalf("响应 success=false: %s", rec.Body.String())
	}
	return resp.Data
}

func TestQuarkHighValueBatchLinksNotesReassignAndSupplierVisibility(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	tokAdmin := makeAuthToken(t, secret, admin)

	orgYuAn, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "予安", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	orgBaiLe, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "佰乐", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	supUser, err := st.CreateUser(model.User{
		Username: "public_pool_sup_yuan", Nickname: "予安运营", Role: "biz_uploader",
		DeptCode: "supplier", BizLine: "quark_supplier", ProjectScopes: "quark_account",
		AllowedProjects: []string{"quark_account"}, OrgID: orgYuAn, OrgName: "予安", Status: 1,
	}, "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	tokYuAn := makeAuthToken(t, secret, supUser)

	urlA := "https://www.douyin.com/user/MS4wLjABAAAAHV_LINK_A"
	urlB := "https://www.xiaohongshu.com/user/profile/hv_link_b"
	urlC := "https://space.bilibili.com/123456789"
	entries := []store.HighValueBatchInput{
		{RowNo: 2, Item: model.QuarkHighValueItem{Nickname: "达人A", Homepage: urlA, AccountLevel: "S", Note: "重点跟进"}},
		{RowNo: 3, Item: model.QuarkHighValueItem{Nickname: "达人B", Homepage: urlB, AccountLevel: "A", Note: "重点跟进"}},
		{RowNo: 4, Item: model.QuarkHighValueItem{Nickname: "达人C", Homepage: urlC, AccountLevel: "B", Note: ""}},
	}
	if _, _, _, err := st.UpsertQuarkHighValueBatch(entries); err != nil {
		t.Fatal(err)
	}
	all, err := st.ListQuarkHighValueScoped(0)
	if err != nil || len(all) != 3 {
		t.Fatalf("初始高价值账号数量异常: len=%d err=%v", len(all), err)
	}
	byNick := map[string]model.QuarkHighValueItem{}
	for _, it := range all {
		byNick[it.Nickname] = it
	}
	idA, idB, idC := byNick["达人A"].ID, byNick["达人B"].ID, byNick["达人C"].ID

	// 服务端强制以机构表为准：前端伪造 supplierName 不应生效。
	assignRec := doJSONRequest(t, h, http.MethodPost, "/api/quark/high-value/assign", tokAdmin, map[string]any{
		"ids": []int64{idA}, "orgId": orgYuAn, "supplierName": "伪造机构", "note": "首次派单",
	})
	if assignRec.Code != http.StatusOK {
		t.Fatalf("派单失败: %d %s", assignRec.Code, assignRec.Body.String())
	}
	all, _ = st.ListQuarkHighValueScoped(0)
	for _, it := range all {
		if it.ID == idA && (it.AssignedOrgID != orgYuAn || it.AssignedSupplier != "予安") {
			t.Fatalf("派单机构名称为服务端机构表名称，实际=%+v", it)
		}
	}

	// 供应商可见备注（列表 + 导出）
	supListRec := doJSONRequest(t, h, http.MethodGet, "/api/quark/high-value", tokYuAn, nil)
	var supListResp struct {
		Success bool                       `json:"success"`
		Data    []model.QuarkHighValueItem `json:"data"`
	}
	if err := json.Unmarshal(supListRec.Body.Bytes(), &supListResp); err != nil || !supListResp.Success {
		t.Fatalf("供应商读取高价值账号失败: %d %s", supListRec.Code, supListRec.Body.String())
	}
	if len(supListResp.Data) != 1 || supListResp.Data[0].Note != "重点跟进" {
		t.Fatalf("供应商应可看到本机构高价值账号备注，实际=%+v", supListResp.Data)
	}
	supExportRec := doJSONRequest(t, h, http.MethodGet, "/api/quark/high-value.xlsx", tokYuAn, nil)
	supBook, err := excelize.OpenReader(bytes.NewReader(supExportRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("打开供应商导出工作簿失败: %v", err)
	}
	supRows, _ := supBook.GetRows(supBook.GetSheetList()[0])
	_ = supBook.Close()
	if len(supRows) != 2 || supRows[0][7] != "备注" || supRows[1][7] != "重点跟进" {
		t.Fatalf("供应商导出应包含备注列，实际=%+v", supRows)
	}

	// 批量查询多条链接（含带 share_id 参数的链接），并查看匹配明细
	queryRec := doJSONRequest(t, h, http.MethodPost, "/api/quark/high-value/query", tokAdmin, map[string]any{
		"links": []string{urlA + "?share_id=123&from=feed", urlC, "https://v.douyin.com/bad-short-link"},
	})
	queryData := decodeOKData(t, queryRec)
	items := queryData["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("多条链接应返回 A+C 并集 2 条，实际=%d data=%s", len(items), queryRec.Body.String())
	}
	matches := queryData["linkMatches"].([]any)
	if len(matches) != 3 {
		t.Fatalf("linkMatches 应包含 3 条输入，实际=%d", len(matches))
	}
	m0 := matches[0].(map[string]any)
	m2 := matches[2].(map[string]any)
	if m0["matched"] != true || m2["matched"] != false || m2["reason"] == "" {
		t.Fatalf("链接匹配明细异常: %+v", matches)
	}
	// 兼容旧 GET 接口：keyword 中同时包含多条主页链接时也应按链接并集查询。
	getQueryRec := doJSONRequest(t, h, http.MethodGet, "/api/quark/high-value?keyword="+url.QueryEscape(urlA+"\n"+urlC), tokAdmin, nil)
	var getQueryResp struct {
		Success bool                       `json:"success"`
		Data    []model.QuarkHighValueItem `json:"data"`
	}
	if err := json.Unmarshal(getQueryRec.Body.Bytes(), &getQueryResp); err != nil || !getQueryResp.Success {
		t.Fatalf("GET 多链接查询失败: %d %s", getQueryRec.Code, getQueryRec.Body.String())
	}
	if len(getQueryResp.Data) != 2 {
		t.Fatalf("GET 多链接查询应返回 2 条，实际=%d body=%s", len(getQueryResp.Data), getQueryRec.Body.String())
	}

	// 备注精确筛选 + 导出
	noteQueryRec := doJSONRequest(t, h, http.MethodPost, "/api/quark/high-value/query", tokAdmin, map[string]any{
		"note": "重点跟进",
	})
	if got := len(decodeOKData(t, noteQueryRec)["items"].([]any)); got != 2 {
		t.Fatalf("备注精确筛选应命中 2 条，实际=%d", got)
	}
	exportRec := doJSONRequest(t, h, http.MethodPost, "/api/quark/high-value/export.xlsx", tokAdmin, map[string]any{
		"links": []string{urlA, urlB},
		"note":  "重点跟进",
	})
	if exportRec.Code != http.StatusOK {
		t.Fatalf("批量条件导出失败: %d %s", exportRec.Code, exportRec.Body.String())
	}
	expBook, err := excelize.OpenReader(bytes.NewReader(exportRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("打开导出工作簿失败: %v", err)
	}
	expRows, _ := expBook.GetRows(expBook.GetSheetList()[0])
	_ = expBook.Close()
	if len(expRows) != 3 || expRows[0][7] != "备注" {
		t.Fatalf("按链接+备注导出结果异常: %+v", expRows)
	}

	// 批量备注
	noteRec := doJSONRequest(t, h, http.MethodPost, "/api/quark/high-value/notes/batch", tokAdmin, map[string]any{
		"ids": []int64{idA, idB}, "note": "统一覆盖备注",
	})
	if noteRec.Code != http.StatusOK {
		t.Fatalf("批量备注失败: %d %s", noteRec.Code, noteRec.Body.String())
	}
	all, _ = st.ListQuarkHighValueScoped(0)
	for _, it := range all {
		if (it.ID == idA || it.ID == idB) && it.Note != "统一覆盖备注" {
			t.Fatalf("批量备注未覆盖: %+v", it)
		}
	}
	events, err := st.ListQuarkHighValueEvents(idA)
	if err != nil || len(events) == 0 || events[0].Action != "批量备注" {
		t.Fatalf("批量备注应写入流转记录: %+v err=%v", events, err)
	}
	// 供应商可读到更新后的备注
	supListRec = doJSONRequest(t, h, http.MethodGet, "/api/quark/high-value", tokYuAn, nil)
	supListResp.Data = nil
	if err := json.Unmarshal(supListRec.Body.Bytes(), &supListResp); err != nil || len(supListResp.Data) != 1 || supListResp.Data[0].Note != "统一覆盖备注" {
		t.Fatalf("供应商应看到最新备注: %s", supListRec.Body.String())
	}

	// 批量改派（服务端生成新机构名称）
	reassignRec := doJSONRequest(t, h, http.MethodPost, "/api/quark/high-value/assign", tokAdmin, map[string]any{
		"ids": []int64{idA, idB}, "orgId": orgBaiLe, "supplierName": "伪造改派机构", "note": "批量改派说明",
	})
	if reassignRec.Code != http.StatusOK {
		t.Fatalf("批量改派失败: %d %s", reassignRec.Code, reassignRec.Body.String())
	}
	all, _ = st.ListQuarkHighValueScoped(orgBaiLe)
	if len(all) != 2 {
		t.Fatalf("批量改派后佰乐应有 2 条，实际=%d", len(all))
	}
	for _, it := range all {
		if it.AssignedSupplier != "佰乐" {
			t.Fatalf("改派后机构名应为佰乐，实际=%+v", it)
		}
	}
	_ = idC
}

func TestQuarkDedupCheckScopedLibraries(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	tokAdmin := makeAuthToken(t, secret, admin)

	supOrg, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "查重测试机构", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}

	urlH := "https://www.douyin.com/user/MS4wLjABAAAA_SCOPE_H"
	urlS := "https://www.xiaohongshu.com/user/profile/scope_s"
	urlA := "https://www.douyin.com/user/MS4wLjABAAAA_SCOPE_A"
	urlL := "https://www.douyin.com/user/MS4wLjABAAAA_SCOPE_L"

	if _, err := st.ImportAccountsWorkbook(
		1, 0, admin.ID, admin.Nickname, "HISTORY", "scope-history.xlsx", "scope-history-hash",
		[][]string{
			{"平台", "账号昵称", "主页链接", "id"},
			{"抖音", "历史范围达人", urlH, "scope_hist_1"},
		}, nil,
	); err != nil {
		t.Fatalf("导入历史库失败: %v", err)
	}
	if _, err := st.ImportAccountsWorkbook(
		supOrg, 0, admin.ID, admin.Nickname, "SUPPLIER", "scope-sup.xlsx", "scope-sup-hash",
		[][]string{
			{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数", "类目", "提报人"},
			{"2026-12-01", "在途范围达人", "scope_sup_1", urlS, "50000", "80", "测评", "张三"},
		}, nil,
	); err != nil {
		t.Fatalf("导入在途库失败: %v", err)
	}
	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(st.DataDir()), "srv.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO quark_authorizations (org_id, supplier_name, reporter, platform, external_nickname, external_id, homepage, url_key, source, created_at, updated_at)
		VALUES (?, '查重测试机构', '李四', '抖音', '授权范围达人', 'scope_auth_ext', ?, ?, 'SUPPLIER', 1000, 1000)`,
		supOrg, urlA, urlA,
	); err != nil {
		t.Fatalf("写入夸克授权失败: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO quark_auth_library (platform, url_key, homepage, external_id, account_name, author_name, updated_at)
		VALUES ('抖音', ?, ?, 'scope_lib_ext', '官方客户授权达人', '官方作者', 2000)`,
		urlL, urlL,
	); err != nil {
		t.Fatalf("写入官方客户授权库失败: %v", err)
	}
	csvBody := strings.Join([]string{
		"平台,账号ID,主页链接",
		"抖音,scope_hist_1,",
		",," + urlS,
		",," + urlA,
		",," + urlL,
	}, "\n")

	check := func(scopes string) [][]string {
		rec := doMultipartUploadWithFields(t, h, "/api/quark/dedup-check", tokAdmin, "file", "scope.csv", []byte(csvBody), map[string]string{
			"scopes": scopes,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("scopes=%q 查重失败: %d %s", scopes, rec.Code, rec.Body.String())
		}
		book, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("解析查重输出失败: %v", err)
		}
		defer book.Close()
		rows, _ := book.GetRows(book.GetSheetList()[0])
		if len(rows) < 5 {
			t.Fatalf("查重输出行数异常: %+v", rows)
		}
		return rows
	}

	// 单库：历史查重底库
	rows := check("history")
	if rows[1][3] != "重复" || !strings.Contains(rows[1][4], "历史查重库") ||
		rows[2][3] != "未重复" || rows[3][3] != "未重复" || rows[4][3] != "未重复" {
		t.Fatalf("仅选历史库结果异常: %+v", rows)
	}
	// 单库：在途/已交付提报库
	rows = check("submission")
	if rows[2][3] != "重复" || !strings.Contains(rows[2][4], "提报库") ||
		rows[1][3] != "未重复" || rows[3][3] != "未重复" || rows[4][3] != "未重复" {
		t.Fatalf("仅选提报库结果异常: %+v", rows)
	}
	// 单库：夸克授权库
	rows = check("authorization")
	if rows[3][3] != "重复" || !strings.Contains(rows[3][4], "夸克授权库") ||
		rows[1][3] != "未重复" || rows[2][3] != "未重复" || rows[4][3] != "未重复" {
		t.Fatalf("仅选夸克授权库结果异常: %+v", rows)
	}
	// 单库：官方客户授权库
	rows = check("customer_authorization")
	if rows[4][3] != "重复" || !strings.Contains(rows[4][4], "官方客户授权库") ||
		rows[1][3] != "未重复" || rows[2][3] != "未重复" || rows[3][3] != "未重复" {
		t.Fatalf("仅选官方客户授权库结果异常: %+v", rows)
	}
	// 多库 + 全库兼容
	rows = check("submission,history")
	if rows[1][3] != "重复" || rows[2][3] != "重复" || rows[3][3] != "未重复" || rows[4][3] != "未重复" {
		t.Fatalf("多库选择结果异常: %+v", rows)
	}
	rows = check("")
	if rows[1][3] != "重复" || rows[2][3] != "重复" || rows[3][3] != "重复" || rows[4][3] != "重复" {
		t.Fatalf("缺省全库查重应命中全部 4 条: %+v", rows)
	}
	// 非法范围应 400
	badRec := doMultipartUploadWithFields(t, h, "/api/quark/dedup-check", tokAdmin, "file", "scope.csv", []byte(csvBody), map[string]string{
		"scopes": "invalid_scope",
	})
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("非法 scopes 应返回 400，实际=%d body=%s", badRec.Code, badRec.Body.String())
	}
}

func TestQuarkPublicPoolImportApplyApproveRejectOffshelfAndExport(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	tokAdmin := makeAuthToken(t, secret, admin)

	orgYuAn, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "予安", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	orgBaiLe, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "佰乐", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	supBaiLe, err := st.CreateUser(model.User{
		Username: "public_pool_bai_le", Nickname: "佰乐运营", Role: "biz_uploader",
		DeptCode: "supplier", BizLine: "quark_supplier", ProjectScopes: "quark_account",
		AllowedProjects: []string{"quark_account"}, OrgID: orgBaiLe, OrgName: "佰乐", Status: 1,
	}, "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	tokBaiLe := makeAuthToken(t, secret, supBaiLe)

	url1 := "https://www.douyin.com/user/MS4wLjABAAAA_PP_1"
	url2 := "https://www.xiaohongshu.com/user/profile/pp_profile_2"
	urlAuth := "https://www.douyin.com/user/MS4wLjABAAAA_PP_AUTH_ONLY"
	extAuth := "pp_auth_ext_only"
	url3 := "https://www.douyin.com/user/MS4wLjABAAAA_PP_3"
	url4 := "https://www.douyin.com/user/MS4wLjABAAAA_PP_4"

	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(st.DataDir()), "srv.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO quark_authorizations (org_id, supplier_name, reporter, platform, external_nickname, external_id, homepage, url_key, source, created_at, updated_at)
		VALUES (?, '予安', '王五', '抖音', '授权库已有达人', ?, ?, ?, 'SUPPLIER', 1000, 1000)`,
		orgYuAn, extAuth, urlAuth, urlAuth,
	); err != nil {
		t.Fatalf("写入测试授权记录失败: %v", err)
	}

	// 1. 管理员导入公共账号池（含一条已存在夸克授权库的账号）
	header := []string{"序号", "平台", "是否失效数据", "账号昵称", "主页链接", "跨平台昵称重复", "平台Id", "账号等级", "粉丝总数", "作品总数", "审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因", "备注"}
	rows := [][]string{
		header,
		{"1", "抖音", "否", "公共达人1", url1, "否", "pp_ext_1", "S", "10000", "20", "通过", "否", "2026-12-01", "成功", "", "池备注1"},
		{"2", "抖音", "否", "授权库已有达人", urlAuth, "否", extAuth, "A", "5000", "10", "通过", "否", "2026-12-01", "成功", "", "不应入库"},
		{"3", "小红书", "否", "公共达人2", url2, "否", "pp_ext_2", "A", "20000", "30", "通过", "否", "2026-12-01", "成功", "", "池备注2"},
		{"4", "抖音", "否", "公共达人3", url3, "否", "pp_ext_3", "B", "8000", "12", "通过", "否", "2026-12-01", "成功", "", "池备注3"},
		{"5", "抖音", "否", "公共达人4", url4, "否", "pp_ext_4", "B", "9000", "15", "通过", "否", "2026-12-01", "成功", "", "池备注4"},
	}
	xlsx := buildTestXlsxBytes(t, "公共账号池", rows)
	impRec := doMultipartUploadWithFields(t, h, "/api/quark/public-pool/import", tokAdmin, "file", "public-pool.xlsx", xlsx, nil)
	impData := decodeOKData(t, impRec)
	if int(impData["created"].(float64)) != 4 || int(impData["rejected"].(float64)) != 1 {
		t.Fatalf("导入结果应 created=4 rejected=1，实际=%s", impRec.Body.String())
	}
	exList := impData["exceptions"].([]any)
	if len(exList) != 1 || exList[0].(map[string]any)["reason"] != "该账号已经存在于【夸克授权库】" {
		t.Fatalf("命中夸克授权库异常原因不精确: %+v", exList)
	}

	// 已有账号提报：先用予安创建 url2 的账号提报记录，供后续审批通过时验证自动改归属
	preBatch, err := st.SubmitSingleQuarkAccount(orgYuAn, 0, admin.ID, admin.Nickname, []string{
		"2026-12-01", "公共达人2", "pp_ext_2", url2, "50000", "80", "测评", "张三",
	})
	if err != nil || preBatch.Accepted != 1 {
		t.Fatalf("预置账号提报失败: batch=%+v err=%v", preBatch, err)
	}

	// 2. 供应商查看池内数据（不应看到已排除账号，且可见备注）
	listRec := doJSONRequest(t, h, http.MethodGet, "/api/quark/public-pool?limit=50", tokBaiLe, nil)
	listData := decodeOKData(t, listRec)
	items := listData["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("供应商应看到池内 4 个可展示账号，实际=%d data=%s", len(items), listRec.Body.String())
	}
	byHome := map[string]map[string]any{}
	for _, raw := range items {
		it := raw.(map[string]any)
		byHome[it["homepage"].(string)] = it
	}
	if byHome[url1]["note"] != "池备注1" {
		t.Fatalf("供应商应看到池备注，实际=%+v", byHome[url1])
	}
	id1 := int64(byHome[url1]["id"].(float64))
	id2 := int64(byHome[url2]["id"].(float64))
	id3 := int64(byHome[url3]["id"].(float64))
	id4 := int64(byHome[url4]["id"].(float64))

	// 供应商导出名单（仅可见字段，不泄露内部审核/下架备注与其他机构归属）
	expRec := doJSONRequest(t, h, http.MethodGet, "/api/quark/public-pool.xlsx", tokBaiLe, nil)
	if expRec.Code != http.StatusOK {
		t.Fatalf("供应商导出公共账号池失败: %d %s", expRec.Code, expRec.Body.String())
	}
	expBook, err := excelize.OpenReader(bytes.NewReader(expRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("打开公共账号池导出失败: %v", err)
	}
	expRows, _ := expBook.GetRows(expBook.GetSheetList()[0])
	_ = expBook.Close()
	if len(expRows) != 5 {
		t.Fatalf("供应商导出应有表头+4条，实际=%d", len(expRows))
	}
	joinedHeader := strings.Join(expRows[0], ",")
	if strings.Contains(joinedHeader, "最近审核备注") || strings.Contains(joinedHeader, "获配机构") || !strings.Contains(joinedHeader, "备注") {
		t.Fatalf("供应商导出列不符合可见字段要求: %s", joinedHeader)
	}

	// 3. 供应商申请分发 -> 管理员允许 -> 自动写入账号提报
	applyRec := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/%d/requests", id1), tokBaiLe, map[string]any{"requestNote": "申请分发达人1"})
	if applyRec.Code != http.StatusOK {
		t.Fatalf("供应商申请分发失败: %d %s", applyRec.Code, applyRec.Body.String())
	}
	// 同一机构重复申请应被拒绝
	dupRec := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/%d/requests", id1), tokBaiLe, map[string]any{"requestNote": "重复申请"})
	if dupRec.Code == http.StatusOK {
		t.Fatalf("重复申请不应成功: %s", dupRec.Body.String())
	}
	adminReqRec := doJSONRequest(t, h, http.MethodGet, "/api/quark/public-pool/requests?status=PENDING", tokAdmin, nil)
	var reqResp struct {
		Success bool                           `json:"success"`
		Data    []model.QuarkPublicPoolRequest `json:"data"`
	}
	if err := json.Unmarshal(adminReqRec.Body.Bytes(), &reqResp); err != nil || len(reqResp.Data) != 1 {
		t.Fatalf("管理员待审申请列表异常: %d %s", adminReqRec.Code, adminReqRec.Body.String())
	}
	req1ID := reqResp.Data[0].ID
	apprRec := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/requests/%d/approve", req1ID), tokAdmin, nil)
	apprData := decodeOKData(t, apprRec)
	if !strings.Contains(apprData["syncAction"].(string), "新建账号提报") {
		t.Fatalf("允许分发后应新建账号提报: %+v", apprData)
	}
	var newAcctOrg int64
	var newAcctStatus, newAcctReview string
	if err := db.QueryRow(`SELECT org_id, status, review_state FROM quark_accounts WHERE url_key = ?`, url1).Scan(&newAcctOrg, &newAcctStatus, &newAcctReview); err != nil {
		t.Fatalf("审批通过后应自动生成账号提报: %v", err)
	}
	if newAcctOrg != orgBaiLe || newAcctStatus != "READY" || newAcctReview != "PENDING" {
		t.Fatalf("新生成账号提报归属/状态异常: org=%d status=%s review=%s", newAcctOrg, newAcctStatus, newAcctReview)
	}

	// 4. 已存在于账号提报（原属予安）的 url2：申请通过后归属改为佰乐且不重复插入
	apply2 := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/%d/requests", id2), tokBaiLe, map[string]any{"requestNote": "申请已有达人2"})
	if apply2.Code != http.StatusOK {
		t.Fatalf("申请已有账号失败: %d %s", apply2.Code, apply2.Body.String())
	}
	reqsRec := doJSONRequest(t, h, http.MethodGet, "/api/quark/public-pool/requests?status=PENDING", tokAdmin, nil)
	if err := json.Unmarshal(reqsRec.Body.Bytes(), &reqResp); err != nil || len(reqResp.Data) != 1 {
		t.Fatalf("读取待审申请失败: %s", reqsRec.Body.String())
	}
	req2ID := reqResp.Data[0].ID
	appr2 := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/requests/%d/approve", req2ID), tokAdmin, nil)
	appr2Data := decodeOKData(t, appr2)
	if !strings.Contains(appr2Data["syncAction"].(string), "归属机构由「予安」改为「佰乐」") {
		t.Fatalf("已有账号审批通过应改归属机构: %+v", appr2Data)
	}
	var acctCount int
	var acctOrg int64
	_ = db.QueryRow(`SELECT COUNT(*) FROM quark_accounts WHERE url_key = ?`, url2).Scan(&acctCount)
	_ = db.QueryRow(`SELECT org_id FROM quark_accounts WHERE url_key = ?`, url2).Scan(&acctOrg)
	if acctCount != 1 || acctOrg != orgBaiLe {
		t.Fatalf("已有账号提报应改归属且不重复插入: count=%d org=%d", acctCount, acctOrg)
	}

	// 5. 拒绝分发 + 留池 + 下架 + 恢复上架
	apply3 := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/%d/requests", id3), tokBaiLe, map[string]any{"requestNote": "申请达人3"})
	if apply3.Code != http.StatusOK {
		t.Fatalf("申请达人3失败: %d %s", apply3.Code, apply3.Body.String())
	}
	reqsRec = doJSONRequest(t, h, http.MethodGet, "/api/quark/public-pool/requests?status=PENDING", tokAdmin, nil)
	_ = json.Unmarshal(reqsRec.Body.Bytes(), &reqResp)
	req3ID := reqResp.Data[0].ID
	// 拒绝必须填写备注
	emptyReject := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/requests/%d/reject", req3ID), tokAdmin, map[string]any{"reviewNote": "", "offshelf": false})
	if emptyReject.Code == http.StatusOK {
		t.Fatalf("空备注拒绝不应成功")
	}
	rejectRec := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/requests/%d/reject", req3ID), tokAdmin, map[string]any{"reviewNote": "不符合要求", "offshelf": false})
	if rejectRec.Code != http.StatusOK {
		t.Fatalf("拒绝分发失败: %d %s", rejectRec.Code, rejectRec.Body.String())
	}
	var statusAfterReject string
	_ = db.QueryRow(`SELECT distribution_status FROM quark_public_pool WHERE id = ?`, id3).Scan(&statusAfterReject)
	if statusAfterReject != "AVAILABLE" {
		t.Fatalf("拒绝后选择保留应仍为 AVAILABLE，实际=%s", statusAfterReject)
	}
	offRec := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/%d/offshelf", id3), tokAdmin, map[string]any{"offshelfNote": "违规下架"})
	if offRec.Code != http.StatusOK {
		t.Fatalf("下架账号失败: %d %s", offRec.Code, offRec.Body.String())
	}
	supAfterOff := decodeOKData(t, doJSONRequest(t, h, http.MethodGet, "/api/quark/public-pool?limit=50", tokBaiLe, nil))
	for _, raw := range supAfterOff["items"].([]any) {
		if int64(raw.(map[string]any)["id"].(float64)) == id3 {
			t.Fatalf("下架账号不应再对供应商展示")
		}
	}
	restoreRec := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/%d/restore", id3), tokAdmin, nil)
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("恢复上架失败: %d %s", restoreRec.Code, restoreRec.Body.String())
	}
	var statusAfterRestore string
	_ = db.QueryRow(`SELECT distribution_status FROM quark_public_pool WHERE id = ?`, id3).Scan(&statusAfterRestore)
	if statusAfterRestore != "AVAILABLE" {
		t.Fatalf("恢复上架后应为 AVAILABLE，实际=%s", statusAfterRestore)
	}

	// 6. 拒绝并同时下架
	apply4 := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/%d/requests", id4), tokBaiLe, map[string]any{"requestNote": "申请达人4"})
	if apply4.Code != http.StatusOK {
		t.Fatalf("申请达人4失败: %d %s", apply4.Code, apply4.Body.String())
	}
	reqsRec = doJSONRequest(t, h, http.MethodGet, "/api/quark/public-pool/requests?status=PENDING", tokAdmin, nil)
	_ = json.Unmarshal(reqsRec.Body.Bytes(), &reqResp)
	if len(reqResp.Data) != 1 {
		t.Fatalf("应剩 1 条待审申请，实际=%d", len(reqResp.Data))
	}
	rejectOffRec := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/requests/%d/reject", reqResp.Data[0].ID), tokAdmin, map[string]any{"reviewNote": "拒绝并下架", "offshelf": true})
	if rejectOffRec.Code != http.StatusOK {
		t.Fatalf("拒绝并下架失败: %d %s", rejectOffRec.Code, rejectOffRec.Body.String())
	}
	var statusRejectOff string
	_ = db.QueryRow(`SELECT distribution_status FROM quark_public_pool WHERE id = ?`, id4).Scan(&statusRejectOff)
	if statusRejectOff != "OFFLINE" {
		t.Fatalf("拒绝并下架后应为 OFFLINE，实际=%s", statusRejectOff)
	}

	// 供应商无权导入/审批
	noPermImp := doMultipartUploadWithFields(t, h, "/api/quark/public-pool/import", tokBaiLe, "file", "x.xlsx", xlsx, nil)
	if noPermImp.Code != http.StatusForbidden {
		t.Fatalf("供应商导入应被 403 拒绝，实际=%d", noPermImp.Code)
	}
}

func TestQuarkPublicPoolApproveOverHistoryDedupKey(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	tokAdmin := makeAuthToken(t, secret, admin)

	orgFanXin, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "泛芯", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	supFanXin, err := st.CreateUser(model.User{
		Username: "public_pool_fan_xin", Nickname: "泛芯运营", Role: "biz_uploader",
		DeptCode: "supplier", BizLine: "quark_supplier", ProjectScopes: "quark_account",
		AllowedProjects: []string{"quark_account"}, OrgID: orgFanXin, OrgName: "泛芯", Status: 1,
	}, "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	tokFanXin := makeAuthToken(t, secret, supFanXin)

	const (
		histURL = "https://www.douyin.com/user/MS4wLjABAAAA_PP_YQ_YANZU"
		histID  = "yqdzdyz"
	)
	histBatch, err := st.ImportAccountsWorkbook(
		1, 0, admin.ID, admin.Nickname, "HISTORY", "history-before-pool.xlsx", "hist-before-pool-hash",
		[][]string{
			{"平台", "账号昵称", "主页链接", "id"},
			{"抖音", "奥迪彦祖(奥迪工厂)", histURL, histID},
		},
		nil,
	)
	if err != nil || histBatch.Accepted != 1 {
		t.Fatalf("导入历史库失败: batch=%+v err=%v", histBatch, err)
	}

	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(st.DataDir()), "srv.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var histSrcID int64
	if err := db.QueryRow(`SELECT id FROM quark_source_rows WHERE batch_id = ?`, histBatch.ID).Scan(&histSrcID); err != nil {
		t.Fatalf("读取历史来源行失败: %v", err)
	}
	var histAccountCnt int
	if err := db.QueryRow(`SELECT COUNT(*) FROM quark_accounts WHERE platform = '抖音' AND LOWER(account_id) = ?`, histID).Scan(&histAccountCnt); err != nil {
		t.Fatal(err)
	}
	if histAccountCnt != 0 {
		t.Fatalf("历史库导入不应生成账号提报，实际=%d", histAccountCnt)
	}

	// 公共账号池导入同名账号：不因历史库占键而拒绝入池
	header := []string{"序号", "平台", "是否失效数据", "账号昵称", "主页链接", "跨平台昵称重复", "平台Id", "账号等级", "粉丝总数", "作品总数", "审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因", "备注"}
	xlsx := buildTestXlsxBytes(t, "公共账号池", [][]string{
		header,
		{"1", "抖音", "否", "奥迪彦祖(奥迪工厂)", histURL, "否", histID, "A", "66800", "88", "通过", "否", "2026-12-24", "成功", "", "历史库已有同名账号"},
	})
	impRec := doMultipartUploadWithFields(t, h, "/api/quark/public-pool/import", tokAdmin, "file", "public-pool-history.xlsx", xlsx, nil)
	impData := decodeOKData(t, impRec)
	if int(impData["created"].(float64)) != 1 || int(impData["rejected"].(float64)) != 0 {
		t.Fatalf("公共账号池导入应成功，实际=%s", impRec.Body.String())
	}
	var itemID int64
	if err := db.QueryRow(`SELECT id FROM quark_public_pool WHERE platform = '抖音' AND url_key = ?`, histURL).Scan(&itemID); err != nil {
		t.Fatal(err)
	}

	// 供应商申请分发，管理员允许分发：命中历史查重键也必须成功写入账号提报
	applyRec := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/%d/requests", itemID), tokFanXin, map[string]any{"requestNote": "申请分发历史库账号"})
	if applyRec.Code != http.StatusOK {
		t.Fatalf("供应商申请分发失败: %d %s", applyRec.Code, applyRec.Body.String())
	}
	var reqID int64
	if err := db.QueryRow(`SELECT id FROM quark_public_pool_requests WHERE item_id = ? AND status = 'PENDING'`, itemID).Scan(&reqID); err != nil {
		t.Fatal(err)
	}
	apprRec := doJSONRequest(t, h, http.MethodPost, fmt.Sprintf("/api/quark/public-pool/requests/%d/approve", reqID), tokAdmin, nil)
	if apprRec.Code != http.StatusOK {
		t.Fatalf("允许分发失败（历史库查重键不应阻断）: %d %s", apprRec.Code, apprRec.Body.String())
	}
	apprData := decodeOKData(t, apprRec)
	if !strings.Contains(apprData["syncAction"].(string), "新建账号提报") {
		t.Fatalf("允许分发后应新建账号提报: %+v", apprData)
	}

	var acctID, acctOrg, acctSrcID int64
	var acctStatus, acctReview string
	if err := db.QueryRow(`SELECT id, org_id, source_row_id, status, review_state FROM quark_accounts WHERE platform = '抖音' AND url_key = ?`, histURL).
		Scan(&acctID, &acctOrg, &acctSrcID, &acctStatus, &acctReview); err != nil {
		t.Fatalf("审批通过后应自动生成账号提报: %v", err)
	}
	if acctOrg != orgFanXin || acctStatus != "READY" || acctReview != "PENDING" || acctSrcID != histSrcID {
		t.Fatalf("新生成账号提报归属/状态/来源行异常: org=%d status=%s review=%s src=%d wantSrc=%d",
			acctOrg, acctStatus, acctReview, acctSrcID, histSrcID)
	}
	for _, kp := range []struct{ kind, val string }{{"ID", histID}, {"URL", histURL}} {
		var owner int64
		if err := db.QueryRow(`SELECT source_row_id FROM quark_dedup_keys WHERE platform = '抖音' AND kind = ? AND key_val = ?`, kp.kind, kp.val).Scan(&owner); err != nil {
			t.Fatalf("读取查重键 %s 失败: %v", kp.kind, err)
		}
		if owner != acctSrcID {
			t.Fatalf("查重键 %s 应归属新账号来源行 %d，实际=%d", kp.kind, acctSrcID, owner)
		}
	}
	histTotal, _, err := st.ListQuarkHistoryRecords("抖音", "奥迪彦祖", 1, 10)
	if err != nil || len(histTotal) != 1 {
		t.Fatalf("历史库记录不应因分发而丢失: len=%d err=%v", len(histTotal), err)
	}

	// 终审驳回：释放查重键时不能误删历史库占键，且可正常撤回待终审
	if err := st.ReviewSingleQuarkAccount(acctID, admin.ID, admin.Nickname, "REJECTED", "终审驳回测试"); err != nil {
		t.Fatalf("驳回账号失败: %v", err)
	}
	var retainedKeys int
	if err := db.QueryRow(`SELECT COUNT(*) FROM quark_dedup_keys WHERE platform = '抖音' AND ((kind = 'ID' AND key_val = ?) OR (kind = 'URL' AND key_val = ?)) AND source_row_id = ?`,
		histID, histURL, histSrcID).Scan(&retainedKeys); err != nil {
		t.Fatal(err)
	}
	if retainedKeys != 2 {
		t.Fatalf("历史库占键不应因终审驳回被释放，期望 2 实际=%d", retainedKeys)
	}
	if err := st.RevertQuarkAccountReview(acctID, admin.ID, admin.Nickname); err != nil {
		t.Fatalf("历史来源账号驳回后撤回待终审失败: %v", err)
	}
	if err := db.QueryRow(`SELECT status, review_state FROM quark_accounts WHERE id = ?`, acctID).Scan(&acctStatus, &acctReview); err != nil {
		t.Fatal(err)
	}
	if acctStatus != "READY" || acctReview != "PENDING" {
		t.Fatalf("撤回待终审后状态异常: status=%s review=%s", acctStatus, acctReview)
	}

	// 终审通过并交付导出：不应被历史查重键误判为导出冲突
	if err := st.ReviewSingleQuarkAccount(acctID, admin.ID, admin.Nickname, "APPROVED", "通过"); err != nil {
		t.Fatalf("终审通过失败: %v", err)
	}
	exp, err := st.CreateDeliveryExport(admin.ID, admin.Nickname, "public-pool-history-export", "", true)
	if err != nil || exp.Accepted != 1 || exp.Rejected != 0 {
		t.Fatalf("导出交付异常: exp=%+v err=%v", exp, err)
	}
	if err := db.QueryRow(`SELECT status FROM quark_accounts WHERE id = ?`, acctID).Scan(&acctStatus); err != nil {
		t.Fatal(err)
	}
	if acctStatus != "EXPORTED" {
		t.Fatalf("导出后账号状态应为 EXPORTED，实际=%s", acctStatus)
	}
}
