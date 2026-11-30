package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func setupTestServer(t *testing.T) (*Server, *store.Store, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "srv.db")
	st, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("初始化测试 Store 失败: %v", err)
	}
	t.Cleanup(func() {
		_ = st.Close()
	})
	secret := "test-secret-key-at-least-32-characters-long"
	srv := New(st, secret, "")
	return srv, st, secret
}

func makeAuthToken(t *testing.T, secret string, u *model.User) string {
	t.Helper()
	tok, err := auth.SignTokenWithVer(secret, u.ID, u.Username, u.Role, u.BizLine, u.TokenVersion)
	if err != nil {
		t.Fatalf("签发测试 Token 失败: %v", err)
	}
	return tok
}

func TestQuarkScreenshotRouteRemovedAndJSONAuthSubmission(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	orgA, _ := st.SaveQuarkOrg(model.QuarkOrg{Name: "供应商A", Kind: "SUPPLIER", Active: true})
	userA, err := st.CreateUser(model.User{
		Username: "sup_a_user",
		Nickname: "A专员",
		Role:     "biz_uploader",
		BizLine:  "quark_supplier",
		OrgID:    orgA,
		Status:   1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建 userA 失败: %v", err)
	}

	tokA := makeAuthToken(t, secret, userA)

	// 1. 业务明确不留存私信截图：旧截图访问路由必须返回 404
	reqShot := httptest.NewRequest(http.MethodGet, "/api/quark/screenshots/anything.png", nil)
	reqShot.Header.Set("Authorization", "Bearer "+tokA)
	recShot := httptest.NewRecorder()
	h.ServeHTTP(recShot, reqShot)
	if recShot.Code != http.StatusNotFound {
		t.Fatalf("已下线的截图接口应返回 404，实际=%d body=%s", recShot.Code, recShot.Body.String())
	}

	// 2. 供应商纯 JSON 登记授权档案（无需上传截图），且入库与响应均不留存截图地址
	payload, _ := json.Marshal(map[string]any{
		"platform":         "抖音",
		"nature":           "普通账号",
		"reporter":         "A专员",
		"externalNickname": "无图测试达人",
		"externalId":       "NOSHOT001",
		"homepage":         "https://www.douyin.com/user/MS4wLjABAAAAnoshot001",
		"quarkNickname":    "夸克无图",
		"quarkId":          "QKNOSHOT001",
		"screenshotUrl":    "https://example.invalid/retired-screenshot",
	})
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/quark/authorizations", bytes.NewReader(payload))
	reqCreate.Header.Set("Authorization", "Bearer "+tokA)
	reqCreate.Header.Set("Content-Type", "application/json")
	recCreate := httptest.NewRecorder()
	h.ServeHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusOK {
		t.Fatalf("纯 JSON 创建授权档案应返回 200，实际=%d body=%s", recCreate.Code, recCreate.Body.String())
	}

	items, listErr := st.ListQuarkAuthsFiltered(store.QuarkAuthFilter{OrgID: orgA})
	if listErr != nil || len(items) != 1 {
		t.Fatalf("查询已创建授权档案失败: err=%v len=%d", listErr, len(items))
	}
	// 在临时库模拟历史版本遗留的列，确认授权列表不会读取或返回旧链接。
	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(st.DataDir()), "srv.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`ALTER TABLE quark_authorizations ADD COLUMN screenshot_url TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE quark_authorizations SET screenshot_url = ? WHERE id = ?`, "https://example.invalid/legacy-link", items[0].ID); err != nil {
		t.Fatal(err)
	}
	reqList := httptest.NewRequest(http.MethodGet, "/api/quark/authorizations", nil)
	reqList.Header.Set("Authorization", "Bearer "+tokA)
	recList := httptest.NewRecorder()
	h.ServeHTTP(recList, reqList)
	if recList.Code != http.StatusOK || !strings.Contains(recList.Body.String(), "NOSHOT001") {
		t.Fatal("列表应返回刚登记的授权档案")
	}
	if strings.Contains(recList.Body.String(), "screenshotUrl") || strings.Contains(recList.Body.String(), "example.invalid") {
		t.Fatal("授权列表不得返回旧截图字段或地址")
	}
}

func TestSupplierPeerBizLeadProtection(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	orgID, _ := st.SaveQuarkOrg(model.QuarkOrg{Name: "测试治理机构", Kind: "SUPPLIER", Active: true})
	lead1, _ := st.CreateUser(model.User{
		Username: "lead_one", Nickname: "主理人1", Role: "biz_lead",
		BizLine: "quark_supplier", OrgID: orgID, Status: 1,
	}, "pass1234")
	lead2, _ := st.CreateUser(model.User{
		Username: "lead_two", Nickname: "主理人2", Role: "biz_lead",
		BizLine: "quark_supplier", OrgID: orgID, Status: 1,
	}, "pass1234")

	tok1 := makeAuthToken(t, secret, lead1)
	payload, _ := json.Marshal(map[string]any{
		"nickname": "恶意篡改",
		"role":     "biz_uploader",
		"status":   0,
	})
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/quark/org-users/%d", lead2.ID), bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+tok1)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("同级 biz_lead 互相编辑应返回 403，实际=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSupplierBookPublishPrivilegeEscalation(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	orgID, err := st.SaveGovernanceOrg(model.QuarkOrg{
		Name:          "美团测试供应商",
		Kind:          "SUPPLIER",
		BizLine:       "meituan_novel",
		ProjectScopes: "meituan_novel",
		Active:        true,
	})
	if err != nil {
		t.Fatalf("创建美团机构失败: %v", err)
	}
	u, err := st.CreateUser(model.User{
		Username: "mt_sup_user", Nickname: "小说供应商", Role: "biz_uploader",
		BizLine: "meituan_novel", DeptCode: "supplier", ProjectScopes: "meituan_novel",
		OrgID: orgID, Status: 1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建美团供应商失败: %v", err)
	}
	if err := st.SaveBook(model.Book{
		BookID:   "book_test_1",
		BookName: "测试书籍",
		OrgID:    orgID,
		OrgName:  "美团测试供应商",
	}); err != nil {
		t.Fatalf("初始化书籍失败: %v", err)
	}

	tok := makeAuthToken(t, secret, u)
	body, _ := json.Marshal(map[string]any{
		"bookName":           "尝试提权自发布",
		"publishedToMeituan": true,
		"auditStatus":        "approved",
		"orgId":              999,
	})
	req := httptest.NewRequest(http.MethodPut, "/api/books/book_test_1", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("更新本人书籍应成功并剥离提权字段，实际=%d body=%s", rec.Code, rec.Body.String())
	}
	saved, _ := st.GetBook("book_test_1")
	if saved == nil || saved.PublishedToMeituan || saved.AuditStatus != "pending" || saved.OrgID != orgID {
		t.Fatalf("供应商更新书籍不应能自发布/篡改审态或OrgID，实际=%+v", saved)
	}
}

func TestPasswordChangeInvalidatesTokenAndLoginLimiter(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	h := srv.Handler()

	_, err := st.CreateUser(model.User{
		Username: "sec_user", Nickname: "安全测试", Role: "admin",
		BizLine: "ALL", DeptCode: "platform", Status: 1,
	}, "oldpass123")
	if err != nil {
		t.Fatalf("创建测试用户失败: %v", err)
	}

	// 1. 正常登录拿 Token
	loginBody, _ := json.Marshal(map[string]any{"username": "sec_user", "password": "oldpass123"})
	reqLogin := httptest.NewRequest(http.MethodPost, "/api/login/account", bytes.NewReader(loginBody))
	reqLogin.Header.Set("Content-Type", "application/json")
	recLogin := httptest.NewRecorder()
	h.ServeHTTP(recLogin, reqLogin)
	var loginRes struct {
		Status string `json:"status"`
		Token  string `json:"token"`
	}
	_ = json.Unmarshal(recLogin.Body.Bytes(), &loginRes)
	if loginRes.Status != "ok" || loginRes.Token == "" {
		t.Fatalf("首次登录失败: %s", recLogin.Body.String())
	}

	// 2. 修改密码 -> TokenVersion 自增 -> 旧 Token 必须失效 (401)
	pwdBody, _ := json.Marshal(map[string]string{
		"oldPassword": "oldpass123",
		"newPassword": "newpass456",
	})
	reqPwd := httptest.NewRequest(http.MethodPut, "/api/auth/password", bytes.NewReader(pwdBody))
	reqPwd.Header.Set("Authorization", "Bearer "+loginRes.Token)
	reqPwd.Header.Set("Content-Type", "application/json")
	recPwd := httptest.NewRecorder()
	h.ServeHTTP(recPwd, reqPwd)
	if recPwd.Code != http.StatusOK {
		t.Fatalf("修改密码失败: code=%d body=%s", recPwd.Code, recPwd.Body.String())
	}

	reqMeOld := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	reqMeOld.Header.Set("Authorization", "Bearer "+loginRes.Token)
	recMeOld := httptest.NewRecorder()
	h.ServeHTTP(recMeOld, reqMeOld)
	if recMeOld.Code != http.StatusUnauthorized {
		t.Fatalf("改密后旧 Token 必须返回 401，实际=%d", recMeOld.Code)
	}

	// 3. 连续 9 次错误密码触发登录限流锁定
	badBody, _ := json.Marshal(map[string]any{"username": "sec_user", "password": "wrong-password"})
	var lockedMsg string
	for i := 0; i < 9; i++ {
		rBad := httptest.NewRequest(http.MethodPost, "/api/login/account", bytes.NewReader(badBody))
		rBad.Header.Set("Content-Type", "application/json")
		rBad.RemoteAddr = "198.51.100.25:12345"
		wBad := httptest.NewRecorder()
		h.ServeHTTP(wBad, rBad)
		lockedMsg = wBad.Body.String()
	}
	if !strings.Contains(lockedMsg, "登录失败次数过多") {
		t.Fatalf("连续错误登录应触发限流提示，实际响应=%s", lockedMsg)
	}
}

func TestInternalUserCrossBizMultiProjectsAndSelfAdminProtection(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 1. 创建平台管理部超管（用于调用 /api/users 管理接口）
	adminUser, err := st.CreateUser(model.User{
		Username: "plat_admin_test",
		Nickname: "平台超管",
		Role:     "admin",
		DeptCode: "platform",
		BizLine:  "ALL",
		Status:   1,
	}, "admin1234")
	if err != nil {
		t.Fatalf("创建平台超管失败: %v", err)
	}
	adminToken := makeAuthToken(t, secret, adminUser)

	// 2. 创建跨业务多子项目内部员工（夸克引入 + 美团小说 + 京东视频）
	crossUser, err := st.CreateUser(model.User{
		Username:      "cross_internal_lead",
		Nickname:      "跨业务主管",
		Role:          "biz_lead",
		DeptCode:      "ali",
		ProjectScopes: "quark_account,meituan_novel,jd_video",
		Status:        1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建跨业务内部员工失败: %v", err)
	}

	wantProjects := []string{"quark_account", "meituan_novel", "jd_video"}
	if len(crossUser.AllowedProjects) != len(wantProjects) {
		t.Fatalf("跨业务内部员工 AllowedProjects 不应被单部门截断，期望=%v 实际=%v", wantProjects, crossUser.AllowedProjects)
	}
	for i, want := range wantProjects {
		if crossUser.AllowedProjects[i] != want {
			t.Fatalf("AllowedProjects[%d] 期望=%s 实际=%s", i, want, crossUser.AllowedProjects[i])
		}
	}
	if crossUser.OrgID != 1 || crossUser.DeptCode == "supplier" {
		t.Fatalf("含夸克引入的内部员工应保持 OrgID=1 且非供应商，实际 OrgID=%d DeptCode=%s", crossUser.OrgID, crossUser.DeptCode)
	}
	if crossUser.Department != "阿里业务部 / 美团业务部 / 京东业务部" {
		t.Fatalf("跨业务内部员工 Department 期望拼接名称，实际=%q", crossUser.Department)
	}

	// 3. 验证该员工携带 Token 访问已授权的夸克、美团、京东视频均通过，访问未授权的京东图文返回 403
	crossToken := makeAuthToken(t, secret, crossUser)
	checkRoute := func(path string, wantCode int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+crossToken)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != wantCode {
			t.Fatalf("请求 %s 状态码期望=%d 实际=%d body=%s", path, wantCode, rec.Code, rec.Body.String())
		}
	}
	checkRoute("/api/quark/summary", http.StatusOK)
	checkRoute("/api/biz/meituan_novel/dashboard", http.StatusOK)
	checkRoute("/api/jd/video/summary", http.StatusOK)
	checkRoute("/api/jd/graphic/summary", http.StatusForbidden)

	// 4. 通过 PUT /api/users/{id} 修改为仅授权美团小说 + 京东图文
	updateBody, _ := json.Marshal(map[string]any{
		"nickname":        "跨业务主管",
		"role":            "biz_lead",
		"deptCode":        "meituan",
		"projectScopes":   "meituan_novel,jd_graphic",
		"allowedProjects": []string{"meituan_novel", "jd_graphic"},
		"status":          1,
	})
	reqUpdate := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/users/%d", crossUser.ID), bytes.NewReader(updateBody))
	reqUpdate.Header.Set("Authorization", "Bearer "+adminToken)
	reqUpdate.Header.Set("Content-Type", "application/json")
	recUpdate := httptest.NewRecorder()
	h.ServeHTTP(recUpdate, reqUpdate)
	if recUpdate.Code != http.StatusOK {
		t.Fatalf("更新跨业务员工权限失败: code=%d body=%s", recUpdate.Code, recUpdate.Body.String())
	}
	updatedUser, err := st.GetUserByID(crossUser.ID)
	if err != nil || updatedUser == nil {
		t.Fatalf("读取更新后的员工失败: %v", err)
	}
	if updatedUser.OrgID != 0 {
		t.Fatalf("移除夸克引入后内部员工 OrgID 应回落为 0，实际=%d", updatedUser.OrgID)
	}
	if updatedUser.Department != "美团业务部 / 京东业务部" {
		t.Fatalf("更新后 Department 期望为 '美团业务部 / 京东业务部'，实际=%q", updatedUser.Department)
	}
	if strings.Join(updatedUser.AllowedProjects, ",") != "meituan_novel,jd_graphic" {
		t.Fatalf("更新后 AllowedProjects 期望=[meituan_novel jd_graphic]，实际=%v", updatedUser.AllowedProjects)
	}

	// 5. 验证当前登录超管不能将自身降权为非 admin
	selfDemoteBody, _ := json.Marshal(map[string]any{
		"nickname": "平台超管",
		"role":     "biz_lead",
		"status":   1,
	})
	reqSelf := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/users/%d", adminUser.ID), bytes.NewReader(selfDemoteBody))
	reqSelf.Header.Set("Authorization", "Bearer "+adminToken)
	reqSelf.Header.Set("Content-Type", "application/json")
	recSelf := httptest.NewRecorder()
	h.ServeHTTP(recSelf, reqSelf)
	if recSelf.Code != http.StatusBadRequest {
		t.Fatalf("当前登录超管尝试降权自身应返回 400，实际=%d body=%s", recSelf.Code, recSelf.Body.String())
	}
}

func TestQuarkOrgUserPrivilegeBoundaryAndHealthz(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 1. 创建夸克供应商机构、夸克内部审核员、夸克外部供应商管理员、以及美团内部员工
	qkOrgID, err := st.SaveGovernanceOrg(model.QuarkOrg{
		Name: "夸克测试供应商", Kind: "SUPPLIER", BizLine: "quark_account", ProjectScopes: "quark_account", Active: true,
	})
	if err != nil {
		t.Fatalf("创建夸克供应商机构失败: %v", err)
	}
	qkAuditor, err := st.CreateUser(model.User{
		Username: "qk_internal_auditor", Nickname: "夸克审核", Role: "biz_auditor",
		DeptCode: "ali", ProjectScopes: "quark_account", OrgID: 1, Status: 1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建夸克审核员失败: %v", err)
	}
	qkSupLead, err := st.CreateUser(model.User{
		Username: "qk_sup_lead", Nickname: "供应商管理员", Role: "biz_lead",
		BizLine: "quark_supplier", DeptCode: "supplier", ProjectScopes: "quark_account", OrgID: qkOrgID, Status: 1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建夸克供应商管理员失败: %v", err)
	}
	mtLead, err := st.CreateUser(model.User{
		Username: "mt_internal_lead", Nickname: "美团主管", Role: "biz_lead",
		DeptCode: "meituan", ProjectScopes: "meituan_novel", OrgID: 0, Status: 1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建美团内部主管失败: %v", err)
	}

	auditorTok := makeAuthToken(t, secret, qkAuditor)
	supLeadTok := makeAuthToken(t, secret, qkSupLead)

	// 2. 夸克内部审核员尝试通过供应商接口修改超管(id=1)或重置美团内部主管密码，必须返回 403
	tamperAdminBody, _ := json.Marshal(map[string]any{
		"nickname": "被篡改超管", "role": "biz_uploader", "orgId": qkOrgID, "status": 0,
	})
	req1 := httptest.NewRequest(http.MethodPut, "/api/quark/org-users/1", bytes.NewReader(tamperAdminBody))
	req1.Header.Set("Authorization", "Bearer "+auditorTok)
	req1.Header.Set("Content-Type", "application/json")
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusForbidden {
		t.Fatalf("通过 org-users 修改超级管理员应返回 403，实际=%d body=%s", rec1.Code, rec1.Body.String())
	}

	resetBody, _ := json.Marshal(map[string]any{"newPassword": "hacked123"})
	reqReset := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/quark/org-users/%d/reset-password", mtLead.ID), bytes.NewReader(resetBody))
	reqReset.Header.Set("Authorization", "Bearer "+auditorTok)
	reqReset.Header.Set("Content-Type", "application/json")
	recReset := httptest.NewRecorder()
	h.ServeHTTP(recReset, reqReset)
	if recReset.Code != http.StatusForbidden {
		t.Fatalf("夸克审核员重置美团内部员工密码应返回 403，实际=%d body=%s", recReset.Code, recReset.Body.String())
	}

	// 3. 夸克外部供应商管理员尝试注入 projectScopes 横向提权至美团小说/京东，必须被清洗，无法访问 /api/books
	escalateBody, _ := json.Marshal(map[string]any{
		"username":        "qk_sup_escalate",
		"nickname":        "越权测试员",
		"password":        "pass1234",
		"role":            "biz_uploader",
		"projectScopes":   "quark_account,meituan_novel,jd_graphic",
		"allowedProjects": []string{"quark_account", "meituan_novel", "jd_graphic"},
		"status":          1,
	})
	reqEsc := httptest.NewRequest(http.MethodPost, "/api/quark/org-users", bytes.NewReader(escalateBody))
	reqEsc.Header.Set("Authorization", "Bearer "+supLeadTok)
	reqEsc.Header.Set("Content-Type", "application/json")
	recEsc := httptest.NewRecorder()
	h.ServeHTTP(recEsc, reqEsc)
	if recEsc.Code != http.StatusOK {
		t.Fatalf("供应商创建本机构成员应成功，实际=%d body=%s", recEsc.Code, recEsc.Body.String())
	}
	newMember, err := st.GetUserByUsername("qk_sup_escalate")
	if err != nil || newMember == nil {
		t.Fatalf("查询新建成员失败: %v", err)
	}
	if newMember.HasProject("meituan_novel") || newMember.HasProject("jd_graphic") {
		t.Fatalf("外部供应商注入的跨业务 projectScopes 必须被剥离，实际=%v", newMember.AllowedProjects)
	}
	newMemberTok := makeAuthToken(t, secret, newMember)
	reqBooks := httptest.NewRequest(http.MethodGet, "/api/books", nil)
	reqBooks.Header.Set("Authorization", "Bearer "+newMemberTok)
	recBooks := httptest.NewRecorder()
	h.ServeHTTP(recBooks, reqBooks)
	if recBooks.Code != http.StatusForbidden {
		t.Fatalf("夸克供应商成员访问美团小说接口应返回 403，实际=%d", recBooks.Code)
	}

	// 4. 外部供应商调用开放 AI 接口 /api/open/v1/models 应被 403 拦截
	reqOpen := httptest.NewRequest(http.MethodGet, "/api/open/v1/models", nil)
	reqOpen.Header.Set("Authorization", "Bearer "+supLeadTok)
	recOpen := httptest.NewRecorder()
	h.ServeHTTP(recOpen, reqOpen)
	if recOpen.Code != http.StatusForbidden {
		t.Fatalf("外部供应商调用开放 AI 接口应返回 403，实际=%d body=%s", recOpen.Code, recOpen.Body.String())
	}

	// 5. GET /healthz 探针应返回 200 JSON
	reqHz := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	recHz := httptest.NewRecorder()
	h.ServeHTTP(recHz, reqHz)
	if recHz.Code != http.StatusOK || !strings.Contains(recHz.Body.String(), `"status":"ok"`) {
		t.Fatalf("/healthz 探针响应异常: code=%d body=%s", recHz.Code, recHz.Body.String())
	}
}

func TestQuarkAuthSummaryMatchesFilteredListForBeikeAndSupplier(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 创建内部审核员（贝壳 orgId=1）与外部供应商（orgId>1）
	internalUser, err := st.CreateUser(model.User{
		Username:      "beike_internal_auth",
		Nickname:      "贝壳内部专员",
		Role:          "biz_lead",
		BizLine:       "quark_account",
		DeptCode:      "ali",
		ProjectScopes: "quark_account",
		OrgID:         1,
		Status:        1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建内部专员失败: %v", err)
	}
	internalTok := makeAuthToken(t, secret, internalUser)

	supOrgID, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "供应商隔离测试", Kind: "SUPPLIER", Active: true})
	if err != nil {
		t.Fatalf("创建供应商机构失败: %v", err)
	}
	supUser, err := st.CreateUser(model.User{
		Username:      "sup_isolated_auth",
		Nickname:      "供应商专员",
		Role:          "biz_uploader",
		BizLine:       "quark_supplier",
		DeptCode:      "supplier",
		ProjectScopes: "quark_account",
		OrgID:         supOrgID,
		Status:        1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("创建供应商专员失败: %v", err)
	}
	supTok := makeAuthToken(t, secret, supUser)

	// 写入贝壳未认领客户表数据（抖音授权成功 + 小红书授权中 + 小红书授权失败 + 抖音解除授权）
	if _, _, _, err := st.SyncCustomerRowsChunk([]model.QuarkAuthItem{
		{
			Platform:         "抖音",
			Homepage:         "https://www.douyin.com/user/MS4wLjABAAAAhttp_dy_1",
			ExternalNickname: "HTTP抖音1",
			QuarkNickname:    "HTTP夸克1",
			AuthDouyin:       "授权成功",
			LinkedAt:         "2026-11-28 09:00:00",
		},
		{
			Platform:         "小红书",
			Homepage:         "https://www.xiaohongshu.com/user/profile/5f1111111111111111111111",
			ExternalNickname: "HTTP小红书2",
			QuarkNickname:    "HTTP夸克2",
			AuthXiaohongshu:  "授权中",
		},
		{
			Platform:         "小红书",
			Homepage:         "https://www.xiaohongshu.com/user/profile/5f2222222222222222222222",
			ExternalNickname: "HTTP小红书3",
			QuarkNickname:    "HTTP夸克3",
			AuthXiaohongshu:  "授权失败",
		},
		{
			Platform:         "抖音",
			Homepage:         "https://www.douyin.com/user/MS4wLjABAAAAhttp_dy_4",
			ExternalNickname: "HTTP抖音4",
			QuarkNickname:    "HTTP夸克4",
			AuthDouyin:       "解除授权",
		},
	}, 1, "cust_http.xlsx", "admin"); err != nil {
		t.Fatalf("同步客户表数据失败: %v", err)
	}

	// 供应商登记 1 条档案
	if _, err := st.SaveQuarkAuth(model.QuarkAuthItem{
		OrgID:            supOrgID,
		SupplierName:     "供应商隔离测试",
		Platform:         "小红书",
		Nature:           "普通账号",
		Reporter:         "供应商专员",
		ExternalNickname: "供应商小红书达人",
		ExternalID:       "SUP_XHS_1",
		Homepage:         "https://www.xiaohongshu.com/user/profile/5f3333333333333333333333",
		QuarkNickname:    "供应商夸克",
		QuarkID:          "QK_SUP_HTTP_1",
		Source:           "SUPPLIER",
	}, "供应商专员"); err != nil {
		t.Fatalf("创建供应商档案失败: %v", err)
	}

	getSummary := func(tok, query string) model.QuarkSummary {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/quark/summary"+query, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/quark/summary%s 状态异常=%d body=%s", query, rec.Code, rec.Body.String())
		}
		var env struct {
			Data model.QuarkSummary `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("解析 summary 失败: %v", err)
		}
		return env.Data
	}

	getListTotal := func(tok, query string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/quark/authorizations"+query, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/quark/authorizations%s 状态异常=%d body=%s", query, rec.Code, rec.Body.String())
		}
		var env struct {
			Data struct {
				Total int `json:"total"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("解析列表响应失败: %v", err)
		}
		return env.Data.Total
	}

	// 1. 内部员工选择贝壳 (orgId=1) 时：summary 必须非 0 且与列表 total 完全一致
	beikeSum := getSummary(internalTok, "?orgId=1")
	beikeListTotal := getListTotal(internalTok, "?orgId=1&page=1")
	if beikeSum.Total != 4 || beikeListTotal != 4 {
		t.Fatalf("选择贝壳(orgId=1)时统计与列表总数应均为 4，实际 summary=%d list=%d", beikeSum.Total, beikeListTotal)
	}
	if beikeSum.AuthSuccess != 1 || beikeSum.AuthPending != 1 || beikeSum.AuthFailed != 1 || beikeSum.AuthRevoked != 1 {
		t.Fatalf("贝壳状态分桶统计错误: %+v", beikeSum)
	}
	if beikeSum.DouyinTotal != 2 || beikeSum.XhsTotal != 2 {
		t.Fatalf("贝壳分平台总数错误: %+v", beikeSum)
	}

	// 2. 内部员工叠加 sourceFilter / platform 筛选时，summary 与列表 total 保持一致
	for _, q := range []string{
		"?sourceFilter=SUPPLIER",
		"?sourceFilter=CUSTOMER",
		"?orgId=1&platform=%E5%B0%8F%E7%BA%A2%E4%B9%A6",
	} {
		sumQ := getSummary(internalTok, q)
		listQ := getListTotal(internalTok, q+"&page=1")
		if sumQ.Total != listQ || sumQ.Total == 0 {
			t.Fatalf("筛选 %s 统计(%d)与列表(%d)不一致或为 0", q, sumQ.Total, listQ)
		}
	}

	// 3. 外部供应商即使传入 orgId=1，仍强制隔离在本机构(1条)且看不到未认领客户表数据
	supSum := getSummary(supTok, "?orgId=1")
	supListTotal := getListTotal(supTok, "?orgId=1&page=1")
	if supSum.Total != 1 || supListTotal != 1 {
		t.Fatalf("供应商传入 orgId=1 应隔离为本机构 1 条，实际 summary=%d list=%d", supSum.Total, supListTotal)
	}
}
