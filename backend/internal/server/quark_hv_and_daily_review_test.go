package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/quarknorm"
	"meituan-novel-backend/internal/store"
)

func uploadMultipartXlsx(t *testing.T, handler http.Handler, token, targetPath, fieldName, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile(fieldName, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, targetPath, &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST %s 返回状态 %d: %s", targetPath, rec.Code, rec.Body.String())
	}
	return rec
}

func TestQuarkHighValueLevelImportAndExport(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	token := makeAuthToken(t, secret, admin)

	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "高价值测试机构", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 默认高价值模板应包含「昵称」「链接」「等级」3 列
	tplBytes, _, err := st.BuildTemplateWorkbookBytes("HIGH_VALUE")
	if err != nil {
		t.Fatalf("生成高价值模板失败: %v", err)
	}
	tplBook, err := excelize.OpenReader(bytes.NewReader(tplBytes))
	if err != nil {
		t.Fatalf("解析高价值模板失败: %v", err)
	}
	defer tplBook.Close()
	tplRows, err := tplBook.GetRows(tplBook.GetSheetList()[0])
	if err != nil || len(tplRows) == 0 {
		t.Fatalf("读取高价值模板首行失败: %v", err)
	}
	if !slices.Equal(tplRows[0], []string{"昵称", "链接", "等级"}) {
		t.Fatalf("高价值模板表头不符合预期: %v", tplRows[0])
	}

	// 2. 兼容历史 2 列导入（无等级），派单后重导补齐等级不应丢失派单归属
	legacyXL := excelize.NewFile()
	defer legacyXL.Close()
	shLegacy := legacyXL.GetSheetList()[0]
	_ = legacyXL.SetSheetRow(shLegacy, "A1", &[]string{"昵称", "链接"})
	_ = legacyXL.SetSheetRow(shLegacy, "A2", &[]string{"老高价值号", "https://www.douyin.com/user/MS4wLjABAAAAlegacyhv01"})
	legacyBuf, err := legacyXL.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	uploadMultipartXlsx(t, h, token, "/api/quark/high-value", "file", "legacy-hv.xlsx", legacyBuf.Bytes())

	items, err := st.ListQuarkHighValueScoped(0)
	if err != nil || len(items) != 1 {
		t.Fatalf("旧版 2 列导入后查询异常: len=%d err=%v", len(items), err)
	}
	if err := st.AssignQuarkHighValueToOrg([]int64{items[0].ID}, orgID, "高价值测试机构", "定向跟进", "测试管理员"); err != nil {
		t.Fatalf("派单失败: %v", err)
	}

	// 3. 新版含「账号等级」列 Excel 导入（1 条补齐已派单记录等级，1 条新增）
	newXL := excelize.NewFile()
	defer newXL.Close()
	shNew := newXL.GetSheetList()[0]
	_ = newXL.SetSheetRow(shNew, "A1", &[]string{"达人昵称", "主页链接", "账号等级"})
	_ = newXL.SetSheetRow(shNew, "A2", &[]string{"老高价值号", "https://www.douyin.com/user/MS4wLjABAAAAlegacyhv01", "S"})
	_ = newXL.SetSheetRow(shNew, "A3", &[]string{"新导入达人", "https://www.xiaohongshu.com/user/profile/hvprofile002", "A"})
	newBuf, err := newXL.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	uploadMultipartXlsx(t, h, token, "/api/quark/high-value", "file", "hv-with-level.xlsx", newBuf.Bytes())

	// 4. 多行文本粘贴导入第 3 列等级
	pastePayload, _ := json.Marshal(map[string]any{
		"batchText": "文本贴入达人\thttps://space.bilibili.com/987654321\tB\n空格贴入达人 https://www.douyin.com/user/MS4wLjABAAAApaste004 S+",
	})
	pasteReq := httptest.NewRequest(http.MethodPost, "/api/quark/high-value", bytes.NewReader(pastePayload))
	pasteReq.Header.Set("Authorization", "Bearer "+token)
	pasteReq.Header.Set("Content-Type", "application/json")
	pasteRec := httptest.NewRecorder()
	h.ServeHTTP(pasteRec, pasteReq)
	if pasteRec.Code != http.StatusOK {
		t.Fatalf("文本粘贴导入失败: %d %s", pasteRec.Code, pasteRec.Body.String())
	}

	// 验证不带等级重导时不清空已有等级，且已派单归属保留
	reimportEmptyLevel, _ := json.Marshal(map[string]any{
		"batchText": "老高价值号 https://www.douyin.com/user/MS4wLjABAAAAlegacyhv01",
	})
	reReq := httptest.NewRequest(http.MethodPost, "/api/quark/high-value", bytes.NewReader(reimportEmptyLevel))
	reReq.Header.Set("Authorization", "Bearer "+token)
	reReq.Header.Set("Content-Type", "application/json")
	reRec := httptest.NewRecorder()
	h.ServeHTTP(reRec, reReq)
	if reRec.Code != http.StatusOK {
		t.Fatalf("重导空等级失败: %d %s", reRec.Code, reRec.Body.String())
	}

	allItems, err := st.ListQuarkHighValueScoped(0)
	if err != nil || len(allItems) != 4 {
		t.Fatalf("高价值账号总数应为 4，实际=%d err=%v", len(allItems), err)
	}
	byNick := map[string]model.QuarkHighValueItem{}
	for _, it := range allItems {
		byNick[it.Nickname] = it
	}
	if byNick["老高价值号"].AccountLevel != "S" || byNick["老高价值号"].AssignedOrgID != orgID {
		t.Fatalf("老高价值号等级或派单保留异常: %+v", byNick["老高价值号"])
	}
	if byNick["新导入达人"].AccountLevel != "A" {
		t.Fatalf("新导入达人等级应为 A，实际=%q", byNick["新导入达人"].AccountLevel)
	}
	if byNick["文本贴入达人"].AccountLevel != "B" || byNick["空格贴入达人"].AccountLevel != "S+" {
		t.Fatalf("文本导入等级异常: %q / %q", byNick["文本贴入达人"].AccountLevel, byNick["空格贴入达人"].AccountLevel)
	}

	// 5. 验证导出名单包含「等级」列且数值与导入一致
	expReq := httptest.NewRequest(http.MethodGet, "/api/quark/high-value.xlsx", nil)
	expReq.Header.Set("Authorization", "Bearer "+token)
	expRec := httptest.NewRecorder()
	h.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("导出高价值名单失败: %d %s", expRec.Code, expRec.Body.String())
	}
	expBook, err := excelize.OpenReader(bytes.NewReader(expRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("打开导出工作簿失败: %v", err)
	}
	defer expBook.Close()
	expRows, err := expBook.GetRows(expBook.GetSheetList()[0])
	if err != nil || len(expRows) != 5 {
		t.Fatalf("导出行数应为 5（表头+4行），实际=%d err=%v", len(expRows), err)
	}
	expectedHeaders := []string{"ID", "平台", "达人昵称", "等级", "规范主页链接", "外站ID", "定向分配供应商", "备注"}
	if !slices.Equal(expRows[0], expectedHeaders) {
		t.Fatalf("导出表头不符合预期: %v", expRows[0])
	}
	exportedLevels := map[string]string{}
	for _, row := range expRows[1:] {
		if len(row) >= 4 {
			exportedLevels[row[2]] = row[3]
		}
	}
	if exportedLevels["老高价值号"] != "S" || exportedLevels["新导入达人"] != "A" || exportedLevels["文本贴入达人"] != "B" || exportedLevels["空格贴入达人"] != "S+" {
		t.Fatalf("导出等级映射不符合预期: %+v", exportedLevels)
	}

	// 验证按等级筛选导出
	fltReq := httptest.NewRequest(http.MethodGet, "/api/quark/high-value.xlsx?level=S", nil)
	fltReq.Header.Set("Authorization", "Bearer "+token)
	fltRec := httptest.NewRecorder()
	h.ServeHTTP(fltRec, fltReq)
	if fltRec.Code != http.StatusOK {
		t.Fatalf("按等级筛选导出失败: %d", fltRec.Code)
	}
	fltBook, err := excelize.OpenReader(bytes.NewReader(fltRec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer fltBook.Close()
	fltRows, _ := fltBook.GetRows(fltBook.GetSheetList()[0])
	if len(fltRows) != 2 || fltRows[1][2] != "老高价值号" || fltRows[1][3] != "S" {
		t.Fatalf("按等级 S 筛选导出内容异常: %v", fltRows)
	}
}

func TestQuarkReviewDailyStatsEndpoint(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	admin, err := st.GetUserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	token := makeAuthToken(t, secret, admin)

	orgA, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "机构甲", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	orgB, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "机构乙", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatal(err)
	}

	submitAndFindID := func(orgID int64, nick, accID, url string) int64 {
		t.Helper()
		res, sErr := st.SubmitSingleQuarkAccount(orgID, 0, 1, "提报员", []string{
			"2026-12-02", nick, accID, url, "3w", "80", "数码", "提报员",
		})
		if sErr != nil || res.Accepted != 1 {
			t.Fatalf("提报测试账号失败: %+v %v", res, sErr)
		}
		items, _, lErr := st.ListQuarkAccounts(store.QuarkAccountFilter{Keyword: accID, Page: 1, Limit: 5})
		if lErr != nil || len(items) != 1 {
			t.Fatalf("查询测试账号失败: %v len=%d", lErr, len(items))
		}
		return items[0].ID
	}

	// 机构甲：2 通过 + 1 驳回
	a1 := submitAndFindID(orgA, "甲达人1", "A_ACC_1", "https://www.douyin.com/user/MS4wLjABAAAAstatA01")
	a2 := submitAndFindID(orgA, "甲达人2", "A_ACC_2", "https://www.douyin.com/user/MS4wLjABAAAAstatA02")
	a3 := submitAndFindID(orgA, "甲达人3", "A_ACC_3", "https://www.douyin.com/user/MS4wLjABAAAAstatA03")
	if err := st.ReviewSingleQuarkAccount(a1, 1, "终审员", "APPROVED", "通过"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReviewSingleQuarkAccount(a2, 1, "终审员", "APPROVED", "通过"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReviewSingleQuarkAccount(a3, 1, "终审员", "REJECTED", "粉丝数不符合要求"); err != nil {
		t.Fatal(err)
	}

	// 机构乙：1 通过 + 2 驳回 + 1 条（先通过 -> 撤回 -> 再驳回，最终只计入驳回）
	b1 := submitAndFindID(orgB, "乙达人1", "B_ACC_1", "https://www.douyin.com/user/MS4wLjABAAAAstatB01")
	b2 := submitAndFindID(orgB, "乙达人2", "B_ACC_2", "https://www.douyin.com/user/MS4wLjABAAAAstatB02")
	b3 := submitAndFindID(orgB, "乙达人3", "B_ACC_3", "https://www.douyin.com/user/MS4wLjABAAAAstatB03")
	b4 := submitAndFindID(orgB, "乙达人4", "B_ACC_4", "https://www.douyin.com/user/MS4wLjABAAAAstatB04")
	if err := st.ReviewSingleQuarkAccount(b1, 1, "终审员", "APPROVED", "通过"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReviewSingleQuarkAccount(b2, 1, "终审员", "REJECTED", "主页链接无法访问；作品数不符合要求"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReviewSingleQuarkAccount(b3, 1, "终审员", "REJECTED", "主页链接无法访问"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReviewSingleQuarkAccount(b4, 1, "终审员", "APPROVED", "误通过"); err != nil {
		t.Fatal(err)
	}
	if err := st.RevertQuarkAccountReview(b4, 1, "终审员"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReviewSingleQuarkAccount(b4, 1, "终审员", "REJECTED", "账号内容不符合要求"); err != nil {
		t.Fatal(err)
	}

	today := time.Now().In(quarknorm.BeijingLocation()).Format("2006-01-02")
	req := httptest.NewRequest(http.MethodGet, "/api/quark/reviews/daily-stats?date="+today, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/quark/reviews/daily-stats 返回 %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Success bool                        `json:"success"`
		Data    model.QuarkReviewDailyStats `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应 JSON 失败: %v", err)
	}
	stats := resp.Data
	if stats.Date != today || stats.ApprovedCount != 3 || stats.RejectedCount != 4 || stats.ReviewedCount != 7 {
		t.Fatalf("今日终审汇总计数不符合预期: %+v", stats)
	}
	if stats.TopRejectedOrg == nil || stats.TopRejectedOrg.OrgName != "机构乙" || stats.TopRejectedOrg.Rejected != 3 || stats.TopRejectedOrg.ApproveRate != 25 {
		t.Fatalf("今日驳回最多机构应为机构乙(3条, 当日通过率25%%)，实际: %+v", stats.TopRejectedOrg)
	}
	if stats.TopApprovedOrg == nil || stats.TopApprovedOrg.OrgName != "机构甲" || stats.TopApprovedOrg.Approved != 2 || stats.TopApprovedOrg.ApproveRate != 66.7 {
		t.Fatalf("今日通过最多机构应为机构甲(2条, 当日通过率66.7%%)，实际: %+v", stats.TopApprovedOrg)
	}
	if len(stats.Orgs) != 2 || stats.Orgs[0].OrgName != "机构乙" {
		t.Fatalf("机构排行顺序异常: %+v", stats.Orgs)
	}
	if len(stats.Orgs[0].TopReasons) == 0 || stats.Orgs[0].TopReasons[0].Reason != "主页链接无法访问" || stats.Orgs[0].TopReasons[0].Count != 2 {
		t.Fatalf("机构乙高频驳回原因不符合预期: %+v", stats.Orgs[0].TopReasons)
	}
}

func TestQuarkRejectReasonsManageAndIsolation(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	auditor, err := st.CreateUser(model.User{
		Username: "quark_auditor_reasons", Nickname: "终审员", Role: "biz_auditor",
		BizLine: "quark_account", OrgID: 1, Status: 1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建内部终审员失败: %v", err)
	}
	auditorTok := makeAuthToken(t, secret, auditor)

	supOrg, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "外部机构X", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatalf("创建供应商机构失败: %v", err)
	}
	supplier, err := st.CreateUser(model.User{
		Username: "quark_sup_reasons", Nickname: "供应商", Role: "biz_lead",
		BizLine: "quark_supplier", OrgID: supOrg, Status: 1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建外部供应商失败: %v", err)
	}
	supplierTok := makeAuthToken(t, secret, supplier)

	// 1. 初始读取返回默认 8 项
	reqGet := httptest.NewRequest(http.MethodGet, "/api/quark/reject-reasons", nil)
	reqGet.Header.Set("Authorization", "Bearer "+auditorTok)
	recGet := httptest.NewRecorder()
	h.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /api/quark/reject-reasons 返回 %d: %s", recGet.Code, recGet.Body.String())
	}
	var getResp struct {
		Success bool `json:"success"`
		Data    struct {
			Reasons []string `json:"reasons"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recGet.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("解析默认响应失败: %v", err)
	}
	if !slices.Equal(getResp.Data.Reasons, store.DefaultQuarkRejectReasons) {
		t.Fatalf("默认快捷驳回原因不匹配: got=%v want=%v", getResp.Data.Reasons, store.DefaultQuarkRejectReasons)
	}

	// 2. 外部供应商禁止修改（返回 403）
	supBody, _ := json.Marshal(map[string]any{"reasons": []string{"越权修改"}})
	reqSupPut := httptest.NewRequest(http.MethodPut, "/api/quark/reject-reasons", bytes.NewReader(supBody))
	reqSupPut.Header.Set("Authorization", "Bearer "+supplierTok)
	reqSupPut.Header.Set("Content-Type", "application/json")
	recSupPut := httptest.NewRecorder()
	h.ServeHTTP(recSupPut, reqSupPut)
	if recSupPut.Code != http.StatusForbidden {
		t.Fatalf("外部供应商修改快捷驳回原因应返回 403，实际=%d body=%s", recSupPut.Code, recSupPut.Body.String())
	}

	// 3. 非法输入校验：包含分号、重复项、空列表均返回 400
	for _, bad := range [][]string{
		{"包含分号；不允许"},
		{"重复项", "重复项"},
		{},
	} {
		b, _ := json.Marshal(map[string]any{"reasons": bad})
		reqBad := httptest.NewRequest(http.MethodPut, "/api/quark/reject-reasons", bytes.NewReader(b))
		reqBad.Header.Set("Authorization", "Bearer "+auditorTok)
		reqBad.Header.Set("Content-Type", "application/json")
		recBad := httptest.NewRecorder()
		h.ServeHTTP(recBad, reqBad)
		if recBad.Code != http.StatusBadRequest {
			t.Fatalf("非法原因 %v 应返回 400，实际=%d body=%s", bad, recBad.Code, recBad.Body.String())
		}
	}

	// 4. 内部终审员保存添加/修改/删除后的快捷驳回原因
	updatedReasons := []string{"粉丝量未达准入线", "作品数不符合要求", "近期断更严重"}
	putBody, _ := json.Marshal(map[string]any{"reasons": updatedReasons})
	reqPut := httptest.NewRequest(http.MethodPut, "/api/quark/reject-reasons", bytes.NewReader(putBody))
	reqPut.Header.Set("Authorization", "Bearer "+auditorTok)
	reqPut.Header.Set("Content-Type", "application/json")
	recPut := httptest.NewRecorder()
	h.ServeHTTP(recPut, reqPut)
	if recPut.Code != http.StatusOK {
		t.Fatalf("PUT /api/quark/reject-reasons 返回 %d: %s", recPut.Code, recPut.Body.String())
	}

	// 5. 修改准入阈值不会覆盖快捷驳回原因
	if err := st.SaveQuarkSettings(model.QuarkAdmissionSettings{
		MinFollowersDouyin:      2000,
		MinFollowersXiaohongshu: 1500,
		MinFollowersBilibili:    1200,
		MinWorks:                60,
	}); err != nil {
		t.Fatalf("SaveQuarkSettings 失败: %v", err)
	}
	gotAfterSettings, err := st.GetQuarkRejectReasons()
	if err != nil {
		t.Fatalf("GetQuarkRejectReasons 失败: %v", err)
	}
	if !slices.Equal(gotAfterSettings, updatedReasons) {
		t.Fatalf("SaveQuarkSettings 不应覆盖快捷驳回原因: got=%v want=%v", gotAfterSettings, updatedReasons)
	}
	gotSettings, err := st.GetQuarkSettings()
	if err != nil || gotSettings.MinWorks != 60 || gotSettings.MinFollowersDouyin != 2000 {
		t.Fatalf("准入设置未正确保留: err=%v settings=%+v", err, gotSettings)
	}

	// 6. reset: true 恢复默认 8 项
	resetBody, _ := json.Marshal(map[string]any{"reset": true})
	reqReset := httptest.NewRequest(http.MethodPut, "/api/quark/reject-reasons", bytes.NewReader(resetBody))
	reqReset.Header.Set("Authorization", "Bearer "+auditorTok)
	reqReset.Header.Set("Content-Type", "application/json")
	recReset := httptest.NewRecorder()
	h.ServeHTTP(recReset, reqReset)
	if recReset.Code != http.StatusOK {
		t.Fatalf("重置快捷驳回原因返回 %d: %s", recReset.Code, recReset.Body.String())
	}
	gotAfterReset, err := st.GetQuarkRejectReasons()
	if err != nil || !slices.Equal(gotAfterReset, store.DefaultQuarkRejectReasons) {
		t.Fatalf("reset 后应恢复默认 8 项: err=%v got=%v", err, gotAfterReset)
	}
}
