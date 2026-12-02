package server

import (
	"bytes"
	"database/sql"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/model"
)

func buildTestXlsxBytes(t *testing.T, sheetName string, rows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	defaultSheet := f.GetSheetName(0)
	if sheetName != "" && sheetName != defaultSheet {
		_ = f.SetSheetName(defaultSheet, sheetName)
	} else {
		sheetName = defaultSheet
	}
	for rIdx, row := range rows {
		for cIdx, val := range row {
			cell, err := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
			if err != nil {
				t.Fatalf("CoordinatesToCellName failed: %v", err)
			}
			if err := f.SetCellStr(sheetName, cell, val); err != nil {
				t.Fatalf("SetCellStr failed: %v", err)
			}
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("WriteToBuffer failed: %v", err)
	}
	return buf.Bytes()
}

func doMultipartUpload(t *testing.T, h http.Handler, path, token, fieldName, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile(fieldName, filename)
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write part failed: %v", err)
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

func TestQuarkDedupCheckRoutesAndFullLibraryCoverage(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 创建夸克业务负责人
	leadUser, err := st.CreateUser(model.User{
		Username:        "quark_dedup_lead",
		Nickname:        "夸克查重主管",
		Role:            "biz_lead",
		BizLine:         "quark_account",
		AllowedProjects: []string{"quark_account"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建测试账号失败: %v", err)
	}
	tokLead := makeAuthToken(t, secret, leadUser)

	// 创建供应商机构并导入：历史库 + 供应商在途提报库 + 官方客户授权库
	supOrgID, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "星海MCN", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatalf("创建供应商机构失败: %v", err)
	}
	histBatch, err := st.ImportAccountsWorkbook(
		1, 0, leadUser.ID, leadUser.Nickname, "HISTORY", "history.xlsx", "hist-hash-1",
		[][]string{
			{"平台", "账号昵称", "主页链接", "id"},
			{"抖音", "历史账号A", "https://www.douyin.com/user/MS4wLjABAAAA_HIST_A", "dy_hist_a"},
		},
		nil,
	)
	if err != nil || histBatch.Accepted != 1 {
		t.Fatalf("导入历史库失败: batch=%+v err=%v", histBatch, err)
	}
	supBatch, err := st.ImportAccountsWorkbook(
		supOrgID, 0, leadUser.ID, leadUser.Nickname, "SUPPLIER", "sup.xlsx", "sup-hash-1",
		[][]string{
			{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数", "类目", "提报人"},
			{"2026-12-01", "在途达人B", "xhs_sup_b", "https://www.xiaohongshu.com/user/profile/64b100000000000000000002", "50000", "80", "测评", "张三"},
		},
		nil,
	)
	if err != nil || supBatch.Accepted != 1 {
		t.Fatalf("导入供应商在途账号失败: batch=%+v err=%v", supBatch, err)
	}
	if _, _, _, err := st.SyncCustomerRowsChunk([]model.QuarkAuthItem{
		{
			Platform:         "抖音",
			URLKey:           "https://www.douyin.com/user/MS4wLjABAAAA_AUTH_LIB_C",
			Homepage:         "https://www.douyin.com/user/MS4wLjABAAAA_AUTH_LIB_C",
			ExternalID:       "dy_auth_c",
			ExternalNickname: "官方授权达人C",
			SubmitAuthAt:     "2026-12-01 10:00:00",
			AuthDouyin:       "授权成功",
		},
	}, 1, "auth-lib.xlsx", leadUser.Nickname); err != nil {
		t.Fatalf("写入官方客户授权库失败: %v", err)
	}

	// 构造含带星号模板表头、主页url、历史命中、在途命中、官方授权库命中、表内自重复、未重复与无效短链的待检工作簿
	inputXlsx := buildTestXlsxBytes(t, "待查重清单", [][]string{
		{"平台*", "账号ID*", "主页url"},
		{"抖音", "dy_hist_a", ""},
		{"", "", "https://www.xiaohongshu.com/user/profile/64b100000000000000000002?share_id=123"},
		{"", "", "https://www.douyin.com/user/MS4wLjABAAAA_AUTH_LIB_C"},
		{"抖音", "dy_fresh_001", "https://www.douyin.com/user/MS4wLjABAAAA_FRESH_001"},
		{"抖音", "dy_fresh_001", "https://www.douyin.com/user/MS4wLjABAAAA_FRESH_001"},
		{"", "", "https://v.douyin.com/shortlink"},
		{"", "id_without_platform", ""},
	})

	// 1. 验证新无后缀主路由与旧 .xlsx 路由均可正常导出查重结果
	for _, route := range []string{
		"/api/governance/databank/quark_account/dedup-check",
		"/api/quark/dedup-check",
		"/api/governance/databank/quark_account/dedup-check.xlsx",
	} {
		rec := doMultipartUpload(t, h, route, tokLead, "file", "1.xlsx", inputXlsx)
		if rec.Code != http.StatusOK {
			t.Fatalf("路由 %s 期望返回 200，实际=%d body=%s", route, rec.Code, rec.Body.String())
		}
		outBytes := rec.Body.Bytes()
		if cl := rec.Header().Get("Content-Length"); cl != strconv.Itoa(len(outBytes)) {
			t.Fatalf("路由 %s 响应头 Content-Length=%q 与实际字节数 %d 不符", route, cl, len(outBytes))
		}
		outBook, oErr := excelize.OpenReader(bytes.NewReader(outBytes))
		if oErr != nil {
			t.Fatalf("路由 %s 返回非有效 xlsx: %v", route, oErr)
		}
		rows, rErr := outBook.GetRows("待查重清单")
		_ = outBook.Close()
		if rErr != nil || len(rows) != 8 {
			t.Fatalf("路由 %s 结果行数异常: len=%d err=%v", route, len(rows), rErr)
		}
		if rows[0][3] != "查重结果" || rows[0][4] != "查重说明" || rows[0][5] != "命中机构" || rows[0][6] != "命中提报人" {
			t.Fatalf("结果表头错误: %+v", rows[0])
		}
		if rows[1][3] != "重复" || !strings.Contains(rows[1][4], "历史查重库") {
			t.Fatalf("第1行应命中历史库，实际: %+v", rows[1])
		}
		if rows[2][3] != "重复" || !strings.Contains(rows[2][4], "提报库") || rows[2][5] != "星海MCN" || rows[2][6] != "张三" {
			t.Fatalf("第2行应命中星海MCN在途提报库及提报人张三，实际: %+v", rows[2])
		}
		if rows[3][3] != "重复" || !strings.Contains(rows[3][4], "官方客户授权库") || rows[3][5] != "官方客户授权库" {
			t.Fatalf("第3行应命中官方客户授权库，实际: %+v", rows[3])
		}
		if rows[4][3] != "未重复" {
			t.Fatalf("第4行应为未重复，实际: %+v", rows[4])
		}
		if rows[5][3] != "重复" || rows[5][5] != "本表自重复" {
			t.Fatalf("第5行应为本表自重复，实际: %+v", rows[5])
		}
		if rows[6][3] != "格式异常" || rows[6][4] == "" {
			t.Fatalf("第6行无效短链应标记格式异常，实际: %+v", rows[6])
		}
		if rows[7][3] != "格式缺失" {
			t.Fatalf("第7行缺平台应标记格式缺失，实际: %+v", rows[7])
		}
	}

	// 2. 验证 .csv 上传也可直接导出 .xlsx 查重结果工作簿（含 external_id 大小写不敏感命中官方客户授权库）
	csvPayload := "\ufeff平台,账号ID*,主页链接*\n抖音,ms4wljabaaaa_auth_lib_c,\n抖音,dy_csv_new,https://www.douyin.com/user/MS4wLjABAAAA_CSV_NEW\n"
	csvRec := doMultipartUpload(t, h, "/api/quark/dedup-check", tokLead, "file", "1.csv", []byte(csvPayload))
	if csvRec.Code != http.StatusOK {
		t.Fatalf("CSV 只读查重应返回 200，实际=%d body=%s", csvRec.Code, csvRec.Body.String())
	}
	csvBook, cErr := excelize.OpenReader(bytes.NewReader(csvRec.Body.Bytes()))
	if cErr != nil {
		t.Fatalf("CSV 只读查重返回非有效 xlsx: %v", cErr)
	}
	csvRows, _ := csvBook.GetRows("CSV")
	_ = csvBook.Close()
	if len(csvRows) != 3 || csvRows[1][3] != "重复" || csvRows[1][5] != "官方客户授权库" || csvRows[2][3] != "未重复" {
		t.Fatalf("CSV 查重输出行异常: %+v", csvRows)
	}
}

func TestQuarkDedupCheckCustomerSheetAndSupplierAttribution(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()
	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(st.DataDir()), "srv.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	defer db.Close()

	leadUser, err := st.CreateUser(model.User{
		Username:        "quark_attr_lead",
		Nickname:        "夸克归属主管",
		Role:            "biz_lead",
		BizLine:         "quark_account",
		AllowedProjects: []string{"quark_account"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建测试账号失败: %v", err)
	}
	tokLead := makeAuthToken(t, secret, leadUser)

	supA, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "予安", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatalf("创建供应商予安失败: %v", err)
	}
	supB, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "思佰尔", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatalf("创建供应商思佰尔失败: %v", err)
	}

	const (
		urlSupDirect   = "https://www.xiaohongshu.com/user/profile/697b1fcd00000000210131bb"
		urlHistWithAcc = "https://www.xiaohongshu.com/user/profile/6880e23e000000001b0183f1"
		urlHistWithAu  = "https://www.xiaohongshu.com/user/profile/68b11c69000000001a00c5de"
		urlLibWithAu   = "https://www.douyin.com/user/MS4wLjABAAAA_LIB_CLAIMED_1"
		urlRejected    = "https://www.douyin.com/user/MS4wLjABAAAA_ONLY_REJECTED_1"
	)

	// 1. 历史库导入占键（org_id = 1 贝壳）
	if _, err := st.ImportAccountsWorkbook(
		1, 0, leadUser.ID, leadUser.Nickname, "HISTORY", "hist-attr.xlsx", "hist-attr-hash",
		[][]string{
			{"平台", "账号昵称", "主页链接", "id"},
			{"小红书", "历史占键账号1", urlHistWithAcc, "xhs_hist_acc_1"},
			{"小红书", "历史占键账号2", urlHistWithAu, "xhs_hist_au_2"},
		},
		nil,
	); err != nil {
		t.Fatalf("导入历史库失败: %v", err)
	}

	// 2. 供应商提报直接命中 & 历史占键但 quark_accounts 已有非驳回供应商记录 & 仅 REJECTED 驳回记录
	if _, err := st.ImportAccountsWorkbook(
		supA, 0, leadUser.ID, leadUser.Nickname, "SUPPLIER", "supA.xlsx", "sup-a-hash",
		[][]string{
			{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数", "类目", "提报人"},
			{"2026-12-01", "醒醒搞钱", "xhs_sup_a1", urlSupDirect, "5003", "103", "财经", "一组张慧"},
		},
		nil,
	); err != nil {
		t.Fatalf("导入供应商提报失败: %v", err)
	}
	// 模拟历史占键后通过其他导入/同步落入 quark_accounts（例如非驳回提报记录）
	if _, err := db.Exec(`
		INSERT INTO quark_source_rows (batch_id, org_id, row_no, platform, nickname, account_id, homepage, url_key, reporter, outcome)
		VALUES (2, ?, 99, '小红书', '白之珩Acme', 'xhs_hist_acc_1', ?, ?, '二组杨权福', 'ACCEPTED')`,
		supA, urlHistWithAcc, urlHistWithAcc,
	); err != nil {
		t.Fatalf("插入测试 source_row 失败: %v", err)
	}
	var supSrcID int64
	_ = db.QueryRow(`SELECT id FROM quark_source_rows WHERE org_id = ? AND url_key = ? LIMIT 1`, supA, urlHistWithAcc).Scan(&supSrcID)
	if _, err := db.Exec(`
		INSERT INTO quark_accounts (org_id, group_id, actor_id, batch_id, source_row_id, platform, nickname, account_id, homepage, url_key, reporter, status, review_state, created_at)
		VALUES (?, 0, ?, 2, ?, '小红书', '白之珩Acme', 'xhs_hist_acc_1', ?, ?, '二组杨权福', 'EXPORTED', 'APPROVED', 1000)`,
		supA, leadUser.ID, supSrcID, urlHistWithAcc, urlHistWithAcc,
	); err != nil {
		t.Fatalf("插入非驳回 quark_accounts 失败: %v", err)
	}

	// 模拟仅 REJECTED 状态的账号（不应被误判为重复）
	if _, err := db.Exec(`
		INSERT INTO quark_source_rows (batch_id, org_id, row_no, platform, nickname, account_id, homepage, url_key, reporter, outcome)
		VALUES (2, ?, 100, '抖音', '已驳回达人', 'dy_rej_1', ?, ?, '李四', 'REJECTED')`,
		supB, urlRejected, urlRejected,
	); err != nil {
		t.Fatalf("插入驳回 source_row 失败: %v", err)
	}
	var rejSrcID int64
	_ = db.QueryRow(`SELECT id FROM quark_source_rows WHERE org_id = ? AND url_key = ? LIMIT 1`, supB, urlRejected).Scan(&rejSrcID)
	if _, err := db.Exec(`
		INSERT INTO quark_accounts (org_id, group_id, actor_id, batch_id, source_row_id, platform, nickname, account_id, homepage, url_key, reporter, status, review_state, created_at)
		VALUES (?, 0, ?, 2, ?, '抖音', '已驳回达人', 'dy_rej_1', ?, ?, '李四', 'REJECTED', 'REJECTED', 1000)`,
		supB, leadUser.ID, rejSrcID, urlRejected, urlRejected,
	); err != nil {
		t.Fatalf("插入驳回 quark_accounts 失败: %v", err)
	}

	// 3. 官方客户授权库 + quark_authorizations 认领归属
	if _, _, _, err := st.SyncCustomerRowsChunk([]model.QuarkAuthItem{
		{
			Platform:         "抖音",
			URLKey:           urlLibWithAu,
			Homepage:         urlLibWithAu,
			ExternalID:       "dy_lib_claimed_1",
			ExternalNickname: "授权已认领达人",
			SubmitAuthAt:     "2026-12-01 10:00:00",
			AuthDouyin:       "授权成功",
		},
	}, 1, "auth-lib-claimed.xlsx", leadUser.Nickname); err != nil {
		t.Fatalf("写入官方客户授权库失败: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO quark_authorizations (org_id, supplier_name, reporter, platform, external_nickname, external_id, homepage, url_key, source, created_at, updated_at)
		VALUES (?, '思佰尔', '蔡', '小红书', '飞飞科普', 'xhs_hist_au_2', ?, ?, 'CUSTOMER_SYNC', 1000, 1000),
		       (?, '予安', '王五', '抖音', '授权已认领达人', 'dy_lib_claimed_1', ?, ?, 'CUSTOMER_SYNC', 1000, 1000)`,
		supB, urlHistWithAu, urlHistWithAu,
		supA, urlLibWithAu, urlLibWithAu,
	); err != nil {
		t.Fatalf("插入 quark_authorizations 失败: %v", err)
	}

	// 4. 按真实夸克下发 CSV 格式构造待检文件：账号ID 整列为空、主页url 带 http:// 协议、末尾含多行数据说明
	csvBody := strings.Join([]string{
		"下发时间,昵称,账号ID,主页url,平台,夸克等级,笔记数,粉丝数,跨平台重复,备注,,,公式",
		"2026.12.1,醒醒搞钱,," + urlSupDirect + ",小红书,B,103,5003,正常,,,,",
		"2026.12.1,白之珩Acme,," + strings.Replace(urlHistWithAcc, "https://", "http://", 1) + ",小红书,B,106,22000,正常,,,,",
		"2026.12.1,飞飞科普,," + urlHistWithAu + ",小红书,B,164,17324,正常,,,,",
		"2026.12.1,授权已认领达人,," + urlLibWithAu + ",抖音,A,100,50000,正常,,,,",
		"2026.12.1,已驳回达人,," + urlRejected + ",抖音,C,60,12000,正常,,,,",
		"\"数据说明：\n1. 提报机构为贝壳主体的...\"",
	}, "\n")

	rec := doMultipartUpload(t, h, "/api/quark/dedup-check", tokLead, "file", "下发名单.csv", []byte(csvBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("下发表 CSV 查重失败: status=%d body=%s", rec.Code, rec.Body.String())
	}
	book, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("解析下发表查重输出失败: %v", err)
	}
	defer book.Close()
	rows, err := book.GetRows("CSV")
	if err != nil {
		t.Fatalf("读取输出 Sheet 失败: %v", err)
	}
	if len(rows) < 6 {
		t.Fatalf("期望至少 6 行输出，实际 %d: %+v", len(rows), rows)
	}
	// 原表 13 列 (0..12)，写回列为 13..16
	if rows[0][13] != "查重结果" || rows[0][14] != "查重说明" || rows[0][15] != "命中机构" || rows[0][16] != "命中提报人" {
		t.Fatalf("下发表输出表头异常: %+v", rows[0])
	}
	if rows[1][13] != "重复" || rows[1][15] != "予安" || rows[1][16] != "一组张慧" {
		t.Fatalf("第1行应直接命中供应商予安/一组张慧，实际: %+v", rows[1][13:])
	}
	if rows[2][13] != "重复" || rows[2][15] != "予安" || rows[2][16] != "二组杨权福" {
		t.Fatalf("第2行(http://+历史占键)应提升为供应商予安/二组杨权福，实际: %+v", rows[2][13:])
	}
	if rows[3][13] != "重复" || rows[3][15] != "思佰尔" || rows[3][16] != "蔡" {
		t.Fatalf("第3行(历史占键+授权认领)应提升为供应商思佰尔/蔡，实际: %+v", rows[3][13:])
	}
	if rows[4][13] != "重复" || rows[4][15] != "予安" || rows[4][16] != "王五" {
		t.Fatalf("第4行(官方授权库+授权认领)应匹配供应商予安/王五，实际: %+v", rows[4][13:])
	}
	if rows[5][13] != "未重复" {
		t.Fatalf("第5行仅REJECTED记录不应拦截，实际: %+v", rows[5][13:])
	}

	// 5. 验证非首行表头（第2行才是表头）+ 无匹配列名时自动从数据探测 URL 列
	shiftedXlsx := buildTestXlsxBytes(t, "下发", [][]string{
		{"2026年12月1日下发名单说明"},
		{"序号", "昵称", "账号ID", "达人主页资料地址", "平台"},
		{"1", "醒醒搞钱", "", urlSupDirect, "小红书"},
	})
	recShifted := doMultipartUpload(t, h, "/api/governance/databank/quark_account/dedup-check", tokLead, "file", "shifted.xlsx", shiftedXlsx)
	if recShifted.Code != http.StatusOK {
		t.Fatalf("非首行表头查重应返回 200，实际=%d body=%s", recShifted.Code, recShifted.Body.String())
	}
	shiftedBook, sErr := excelize.OpenReader(bytes.NewReader(recShifted.Body.Bytes()))
	if sErr != nil {
		t.Fatalf("解析非首行表头结果失败: %v", sErr)
	}
	defer shiftedBook.Close()
	sRows, _ := shiftedBook.GetRows("下发")
	if len(sRows) != 3 || sRows[1][5] != "查重结果" || sRows[1][7] != "命中机构" || sRows[1][8] != "命中提报人" {
		t.Fatalf("非首行表头写回位置异常: %+v", sRows)
	}
	if sRows[2][5] != "重复" || sRows[2][7] != "予安" || sRows[2][8] != "一组张慧" {
		t.Fatalf("非首行表头+自定义主页列名应命中予安/一组张慧，实际: %+v", sRows[2])
	}
}

func TestHostGatewayAllowsOver16MBQuarkUpload(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	h := HostSwitchHandler(srv.Handler(), nil)

	// 构造 31MB 请求体（覆盖 28.7MiB / 30.05MB 实测文件）发往主要上传与查重路由（未登录也应由鉴权层返回 401，而非被 hostGateway 截断为 413）
	for _, route := range []string{
		"/api/quark/distribution/match",
		"/api/quark/dedup-check",
		"/api/governance/databank/quark_account/dedup-check",
	} {
		body := io.NopCloser(bytes.NewReader(bytes.Repeat([]byte("a"), 31<<20)))
		req := httptest.NewRequest(http.MethodPost, route, body)
		req.ContentLength = 31 << 20
		req.Header.Set("Content-Type", "multipart/form-data; boundary=test")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusRequestEntityTooLarge {
			t.Fatalf("31MB 上传请求不应被 hostGateway 误拦截为 413 (%s): body=%s", route, rec.Body.String())
		}
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("未登录请求应正常进入鉴权返回 401 (%s)，实际=%d body=%s", route, rec.Code, rec.Body.String())
		}
	}
}

type zeroChunkReader struct {
	rem int64
}

func (z *zeroChunkReader) Read(p []byte) (int, error) {
	if z.rem <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > z.rem {
		n = z.rem
	}
	clear(p[:n])
	z.rem -= n
	return int(n), nil
}

func TestHandlerRejectsOver128MBWith413AndFriendlyMessage(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := HostSwitchHandler(srv.Handler(), nil)
	leadUser, err := st.CreateUser(model.User{
		Username:        "quark_limit_lead",
		Nickname:        "夸克限流主管",
		Role:            "biz_lead",
		BizLine:         "quark_account",
		AllowedProjects: []string{"quark_account"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("创建测试账号失败: %v", err)
	}
	tokLead := makeAuthToken(t, secret, leadUser)

	boundary := "beikeBoundary128MB"
	head := "--" + boundary + "\r\nContent-Disposition: form-data; name=\"file\"; filename=\"oversized.xlsx\"\r\nContent-Type: application/vnd.openxmlformats-officedocument.spreadsheetml.sheet\r\n\r\n"
	tail := "\r\n--" + boundary + "--\r\n"

	for _, route := range []string{
		"/api/quark/dedup-check",
		"/api/quark/distribution/match",
	} {
		bodyReader := io.MultiReader(
			strings.NewReader(head),
			&zeroChunkReader{rem: MaxTabularUploadBytes + 1024},
			strings.NewReader(tail),
		)
		req := httptest.NewRequest(http.MethodPost, route, bodyReader)
		req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
		req.Header.Set("Authorization", "Bearer "+tokLead)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("超过 128MB 上传应返回 413 (%s)，实际=%d body=%s", route, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "上传文件体积超出限制（最大 128MB）") {
			t.Fatalf("413 响应缺少预期提示 (%s): %s", route, rec.Body.String())
		}
	}
}
