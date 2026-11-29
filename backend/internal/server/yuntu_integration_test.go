package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func setupDualSurfaceTestEnv(t *testing.T) (*Server, http.Handler, *store.Store, string, func()) {
	t.Helper()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "aigc.db")
	st, err := store.NewWithConfig(store.Config{
		DBPath:  dbPath,
		DataDir: tmpDir,
	})
	if err != nil {
		t.Fatalf("init store failed: %v", err)
	}
	manageDistDir := filepath.Join(tmpDir, "manage-dist")
	if err := os.MkdirAll(manageDistDir, 0o755); err != nil {
		t.Fatalf("mkdir manage-dist failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(manageDistDir, "index.html"), []byte("<!doctype html><title>贝壳AGI</title>"), 0o644); err != nil {
		t.Fatalf("write manage index.html failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(manageDistDir, "umi.test.js"), []byte("console.log('ok');"), 0o644); err != nil {
		t.Fatalf("write manage umi.test.js failed: %v", err)
	}
	jwtSecret := "test-dual-surface-jwt-secret-key-0123456789"
	srv := New(st, jwtSecret, manageDistDir)
	bridge := NewYuntuBridge(srv)

	yuntuDataDir := filepath.Join(tmpDir, "yuntu")
	rt, err := yuntuembed.NewEmbeddedRuntime(context.Background(), yuntuembed.Options{
		DataDir:        yuntuDataDir,
		RelaySecretKey: jwtSecret,
		Enterprise:     bridge,
		Production:     false,
	})
	if err != nil {
		st.Close()
		t.Fatalf("init embedded yuntu failed: %v", err)
	}
	bridge.SetRuntime(rt)
	srv.SetYuntuHook(bridge)
	handler := HostSwitchHandler(srv.Handler(), rt.Handler)
	cleanup := func() {
		_ = rt.Shutdown(context.Background())
		_ = st.Close()
	}
	return srv, handler, st, yuntuDataDir, cleanup
}

func doJSONReq(
	t *testing.T,
	h http.Handler,
	method, urlPath, host, token string,
	extraHeaders map[string]string,
	body any,
) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode json failed: %v", err)
		}
	}
	req := httptest.NewRequest(method, urlPath, &buf)
	if host != "" {
		req.Host = host
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func mustCreateTestUser(t *testing.T, st *store.Store, u model.User, pass string) *model.User {
	t.Helper()
	if u.Status == 0 {
		u.Status = 1
	}
	wantExplicit := u.YuntuEnabled || u.AiQuotaMicros > 0
	if wantExplicit {
		u.HasExplicitYuntu = true
	}
	created, err := st.CreateUser(u, pass)
	if err != nil {
		t.Fatalf("create user %s failed: %v", u.Username, err)
	}
	if wantExplicit {
		if err := st.UpdateUserYuntuQuota(created.ID, u.YuntuEnabled, u.AiQuotaMicros); err != nil {
			t.Fatalf("update yuntu quota for %s failed: %v", u.Username, err)
		}
		reloaded, rErr := st.GetUserByID(created.ID)
		if rErr != nil || reloaded == nil {
			t.Fatalf("reload user %d failed: %v", created.ID, rErr)
		}
		return reloaded
	}
	return created
}

func mustSignToken(t *testing.T, secret string, u *model.User) string {
	t.Helper()
	tok, err := auth.SignTokenWithVer(secret, u.ID, u.Username, u.Role, u.BizLine, u.TokenVersion)
	if err != nil {
		t.Fatalf("sign token failed: %v", err)
	}
	return tok
}

func TestYuntuDualSurfaceQuotaGovernanceAndDelivery(t *testing.T) {
	srv, handler, st, yuntuDataDir, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	// 1. 准备角色账号：内部员工、京东业务主管、美团业务主管、供应商机构管理员、外部供应商提报员
	internalEmp := mustCreateTestUser(t, st, model.User{
		Username:        "emp_internal",
		Nickname:        "内部运营",
		Role:            "biz_uploader",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic", "meituan_novel"},
		ProjectScopes:   "jd_graphic,meituan_novel",
		OrgID:           1,
		OrgName:         "平台内部",
		YuntuEnabled:    true,
		AiQuotaMicros:   100_000, // 有限额度：0.1 积分
	}, "Pass123456")

	jdLead := mustCreateTestUser(t, st, model.User{
		Username:        "lead_jd",
		Nickname:        "京东主管",
		Role:            "biz_lead",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic", "jd_video"},
		OrgID:           1,
		OrgName:         "京东业务部",
		YuntuEnabled:    true,
		AiQuotaMicros:   5_000_000,
	}, "Pass123456")

	mtLead := mustCreateTestUser(t, st, model.User{
		Username:        "lead_mt",
		Nickname:        "美团主管",
		Role:            "biz_lead",
		DeptCode:        "meituan",
		BizLine:         "meituan_novel",
		AllowedProjects: []string{"meituan_novel"},
		OrgID:           1,
		OrgName:         "美团业务部",
		YuntuEnabled:    true,
		AiQuotaMicros:   5_000_000,
	}, "Pass123456")

	// 确保存在外部供应商组织（OrgID >= 2）
	supplierOrgID, err := st.SaveQuarkOrg(model.QuarkOrg{
		Name:          "测试外部创作机构",
		Kind:          "SUPPLIER",
		BizLine:       "jd_graphic",
		ProjectScopes: "jd_graphic",
		Active:        true,
	})
	if err != nil {
		t.Fatalf("create org failed: %v", err)
	}

	supplierAdmin := mustCreateTestUser(t, st, model.User{
		Username:        "sup_admin",
		Nickname:        "供应商管理员",
		Role:            "biz_lead",
		DeptCode:        "supplier",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           supplierOrgID,
		OrgName:         "测试外部创作机构",
	}, "Pass123456")

	supplierMember := mustCreateTestUser(t, st, model.User{
		Username:        "sup_member",
		Nickname:        "外部供应商美工",
		Role:            "biz_uploader",
		DeptCode:        "supplier",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           supplierOrgID,
		OrgName:         "测试外部创作机构",
	}, "Pass123456")

	// 验证外部供应商默认无云图权限且配额为 0
	if supplierMember.YuntuEnabled || supplierMember.AiQuotaMicros != 0 {
		t.Fatalf("expected external supplier default denied & 0 quota, got enabled=%v quota=%d", supplierMember.YuntuEnabled, supplierMember.AiQuotaMicros)
	}

	// 2. 验证同源与双域名路由、默认关闭注册、及 yuntuEnabled=false 仅进管理后台边界
	regRes := doJSONReq(t, handler, http.MethodPost, "/api/auth/register", "127.0.0.1:8080", "", nil, map[string]string{
		"email":    "outsider@example.com",
		"password": "Password123",
	})
	if regRes.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disabled yuntu register, got %d: %s", regRes.Code, regRes.Body.String())
	}

	// 未授权云图的外部供应商仍可在同源门户登录以进入管理台，但不能使用云图 AI 创作目录
	supLoginRes := doJSONReq(t, handler, http.MethodPost, "/api/auth/login/password", "127.0.0.1:8080", "", nil, map[string]string{
		"account":  "sup_member",
		"password": "Pass123456",
	})
	if supLoginRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for yuntuDisabled enterprise login, got %d: %s", supLoginRes.Code, supLoginRes.Body.String())
	}
	var supLoginBody struct {
		Authenticated bool `json:"authenticated"`
		YuntuDisabled bool `json:"yuntuDisabled"`
		User          struct {
			Email           string `json:"email"`
			ManageEntryPath string `json:"manageEntryPath"`
			AccountType     string `json:"accountType"`
			CanAccessManage bool   `json:"canAccessManage"`
		} `json:"user"`
	}
	_ = json.Unmarshal(supLoginRes.Body.Bytes(), &supLoginBody)
	if !supLoginBody.Authenticated || !supLoginBody.YuntuDisabled || supLoginBody.User.ManageEntryPath != "/manage/jd/graphic" || supLoginBody.User.Email != "" || !supLoginBody.User.CanAccessManage {
		t.Fatalf("unexpected yuntuDisabled login payload: %+v", supLoginBody)
	}
	var supCookies []string
	for _, c := range supLoginRes.Result().Cookies() {
		supCookies = append(supCookies, c.Name+"="+c.Value)
	}
	supCookieStr := ""
	for i, kv := range supCookies {
		if i > 0 {
			supCookieStr += "; "
		}
		supCookieStr += kv
	}
	supProfileRes := doJSONReq(t, handler, http.MethodGet, "/api/auth/profile", "127.0.0.1:8080", "", map[string]string{"Cookie": supCookieStr}, nil)
	if supProfileRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for enterprise user accessing /api/auth/profile, got %d: %s", supProfileRes.Code, supProfileRes.Body.String())
	}
	supTasksRes := doJSONReq(t, handler, http.MethodGet, "/api/assets/tasks", "127.0.0.1:8080", "", map[string]string{"Cookie": supCookieStr}, nil)
	if supTasksRes.Code != http.StatusUnauthorized && supTasksRes.Code != http.StatusForbidden {
		t.Fatalf("expected 401/403 for yuntuDisabled enterprise user accessing /api/assets/tasks, got %d: %s", supTasksRes.Code, supTasksRes.Body.String())
	}

	// 验证同源路由下管理接口与云图 /api/auth/me 均正常工作
	ssoStatusRes := doJSONReq(t, handler, http.MethodGet, "/api/auth/sso-status", "127.0.0.1:8080", "", nil, nil)
	if ssoStatusRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for aigc sso-status, got %d", ssoStatusRes.Code)
	}
	yuntuMeRes := doJSONReq(t, handler, http.MethodGet, "/api/auth/me", "127.0.0.1:8080", "", nil, nil)
	if yuntuMeRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for yuntu me, got %d", yuntuMeRes.Code)
	}
	var yuntuMeBody map[string]any
	_ = json.Unmarshal(yuntuMeRes.Body.Bytes(), &yuntuMeBody)
	if yuntuMeBody["enterpriseMode"] != true {
		t.Fatalf("expected enterpriseMode=true on yuntu surface, got %v", yuntuMeBody)
	}

	// 3. 验证内部员工有限配额及耗尽拦截 (402)
	empTok := mustSignToken(t, srv.jwtSecret, internalEmp)
	if code, msg := srv.checkAndConsumeActorAiQuota(context.Background(), internalEmp, "op-1", "test-model", "call1"); code != 0 {
		t.Fatalf("expected first 0.1 point call to succeed, got %d: %s", code, msg)
	}
	if code, _ := srv.checkAndConsumeActorAiQuota(context.Background(), internalEmp, "op-2", "test-model", "call2"); code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 PaymentRequired when quota exhausted, got %d", code)
	}

	// 4. 验证供应商管理越权拦截 & 跨业务主管越权拦截 & 本业务主管特批成功
	supAdminTok := mustSignToken(t, srv.jwtSecret, supplierAdmin)
	selfGrant := doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/governance/supplier-users/%d/ai-quota", supplierMember.ID), "aigc.beike.test", supAdminTok, nil, map[string]any{
		"yuntuEnabled":  true,
		"aiQuotaPoints": 100,
	})
	if selfGrant.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when supplier org admin tries self-grant, got %d: %s", selfGrant.Code, selfGrant.Body.String())
	}

	mtLeadTok := mustSignToken(t, srv.jwtSecret, mtLead)
	crossGrant := doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/governance/supplier-users/%d/ai-quota", supplierMember.ID), "aigc.beike.test", mtLeadTok, nil, map[string]any{
		"yuntuEnabled":  true,
		"aiQuotaPoints": 100,
	})
	if crossGrant.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when unrelated biz_lead tries cross-project grant, got %d: %s", crossGrant.Code, crossGrant.Body.String())
	}

	jdLeadTok := mustSignToken(t, srv.jwtSecret, jdLead)
	validGrant := doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/governance/supplier-users/%d/ai-quota", supplierMember.ID), "aigc.beike.test", jdLeadTok, nil, map[string]any{
		"yuntuEnabled":  true,
		"aiQuotaPoints": 200,
	})
	if validGrant.Code != http.StatusOK {
		t.Fatalf("expected 200 when matching internal jd biz_lead grants quota, got %d: %s", validGrant.Code, validGrant.Body.String())
	}

	// 5. 验证跨端 SSO Ticket 兑换与白名单后登录云图成功
	supTok := mustSignToken(t, srv.jwtSecret, supplierMember)
	ticketRes := doJSONReq(t, handler, http.MethodPost, "/api/auth/sso-ticket", "aigc.beike.test", supTok, nil, nil)
	if ticketRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for sso-ticket, got %d: %s", ticketRes.Code, ticketRes.Body.String())
	}
	var ticketPayload struct {
		Data struct {
			Ticket string `json:"ticket"`
		} `json:"data"`
	}
	_ = json.Unmarshal(ticketRes.Body.Bytes(), &ticketPayload)
	if ticketPayload.Data.Ticket == "" {
		t.Fatalf("expected non-empty sso ticket")
	}
	exchangeRes := doJSONReq(t, handler, http.MethodGet, "/api/auth/me?ssoTicket="+ticketPayload.Data.Ticket, "yuntu.beike.test", "", nil, nil)
	if exchangeRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for ticket exchange, got %d", exchangeRes.Code)
	}
	var exchangeBody map[string]any
	_ = json.Unmarshal(exchangeRes.Body.Bytes(), &exchangeBody)
	if exchangeBody["authenticated"] != true {
		t.Fatalf("expected authenticated=true after SSO exchange, got %v", exchangeBody)
	}

	// 6. 验证 /storage/ 跨工作区隔离
	empWS := fmt.Sprintf("ent_ws_%d", internalEmp.ID)
	imgRel := fmt.Sprintf("%s/generated/demo.png", empWS)
	fullStoragePath := filepath.Join(yuntuDataDir, "storage", filepath.FromSlash(imgRel))
	if err := os.MkdirAll(filepath.Dir(fullStoragePath), 0o755); err != nil {
		t.Fatalf("mkdir storage failed: %v", err)
	}
	pngStub := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")
	if err := os.WriteFile(fullStoragePath, pngStub, 0o644); err != nil {
		t.Fatalf("write png stub failed: %v", err)
	}

	ownStorageRes := doJSONReq(t, handler, http.MethodGet, "/storage/"+imgRel, "yuntu.beike.test", empTok, nil, nil)
	if ownStorageRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner reading own /storage/ file, got %d: %s", ownStorageRes.Code, ownStorageRes.Body.String())
	}
	otherStorageRes := doJSONReq(t, handler, http.MethodGet, "/storage/"+imgRel, "yuntu.beike.test", jdLeadTok, nil, nil)
	if otherStorageRes.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for another user reading other workspace /storage/ file, got %d", otherStorageRes.Code)
	}

	// 7. 验证云图作品零拷贝投递到京东图文与美团小说封面
	if err := st.SaveBook(model.Book{
		BookID:     "MT_YUNTU_1",
		BookName:   "云图联合测试小说",
		AuthorName: "测试作者",
		OrgID:      1,
		OrgName:    "平台内部",
		BookStatus: 3,
	}); err != nil {
		t.Fatalf("seed book failed: %v", err)
	}

	deliverJD := doJSONReq(t, handler, http.MethodPost, "/api/workspace/deliver", "127.0.0.1:8080", empTok, nil, map[string]any{
		"targetProject": "jd_graphic",
		"title":         "云图直投京东种草图文",
		"bodyText":      "高品质实拍视觉测试正文",
		"skuId":         "SKU123456",
		"productName":   "测试商品",
		"mediaUrls":     []string{"/storage/" + imgRel},
	})
	if deliverJD.Code != http.StatusOK {
		t.Fatalf("expected 200 delivering to jd_graphic, got %d: %s", deliverJD.Code, deliverJD.Body.String())
	}
	var deliverJDBody struct {
		Result struct {
			ManagePath string `json:"managePath"`
		} `json:"result"`
	}
	_ = json.Unmarshal(deliverJD.Body.Bytes(), &deliverJDBody)
	if deliverJDBody.Result.ManagePath != "/manage/jd/graphic" {
		t.Fatalf("expected jd managePath /manage/jd/graphic, got %+v (%s)", deliverJDBody, deliverJD.Body.String())
	}

	deliverNovel := doJSONReq(t, handler, http.MethodPost, "/api/workspace/deliver", "127.0.0.1:8080", empTok, nil, map[string]any{
		"targetProject": "meituan_novel",
		"bookId":        "MT_YUNTU_1",
		"mediaUrls":     []string{"/storage/" + imgRel},
	})
	if deliverNovel.Code != http.StatusOK {
		t.Fatalf("expected 200 delivering to meituan_novel, got %d: %s", deliverNovel.Code, deliverNovel.Body.String())
	}
	var deliverNovelBody struct {
		Result struct {
			ManagePath string `json:"managePath"`
		} `json:"result"`
	}
	_ = json.Unmarshal(deliverNovel.Body.Bytes(), &deliverNovelBody)
	if deliverNovelBody.Result.ManagePath != "/manage/meituan/novel/books" {
		t.Fatalf("expected novel managePath /manage/meituan/novel/books, got %+v (%s)", deliverNovelBody, deliverNovel.Body.String())
	}
	updatedBook, err := st.GetBook("MT_YUNTU_1")
	if err != nil || updatedBook == nil || updatedBook.CoverImageURL == "" {
		t.Fatalf("expected book cover updated after delivery, got %+v err=%v", updatedBook, err)
	}

	// 8. 验证资料双端同步（PUT /api/auth/user/profile）
	profileUpdateRes := doJSONReq(t, handler, http.MethodPut, "/api/auth/user/profile", "127.0.0.1:8080", empTok, nil, map[string]string{
		"nickname":  "内部运营-新昵称",
		"signature": "专注于云图与AGI联调",
	})
	if profileUpdateRes.Code != http.StatusOK {
		t.Fatalf("expected 200 updating user profile, got %d: %s", profileUpdateRes.Code, profileUpdateRes.Body.String())
	}
	updatedEmp, err := st.GetUserByID(internalEmp.ID)
	if err != nil || updatedEmp == nil || updatedEmp.Nickname != "内部运营-新昵称" {
		t.Fatalf("expected host DB nickname updated, got %+v (err=%v)", updatedEmp, err)
	}

	// 9. 验证超级管理员放开 C 端注册后，C 端用户注册登录且被严格隔离于管理端与项目投递
	superAdmin := mustCreateTestUser(t, st, model.User{
		Username:      "super_admin_test",
		Nickname:      "系统超管",
		Role:          "admin",
		OrgID:         1,
		OrgName:       "平台内部",
		YuntuEnabled:  true,
		AiQuotaMicros: 5_000_000,
	}, "Pass123456")
	adminTok := mustSignToken(t, srv.jwtSecret, superAdmin)

	policyRes := doJSONReq(t, handler, http.MethodPut, "/api/admin/system/auth-policy", "127.0.0.1:8080", adminTok, nil, map[string]any{
		"allowPublicRegister":      true,
		"requireMembershipForByok": false,
	})
	if policyRes.Code != http.StatusOK {
		t.Fatalf("expected 200 enabling public register, got %d: %s", policyRes.Code, policyRes.Body.String())
	}

	cRegRes := doJSONReq(t, handler, http.MethodPost, "/api/auth/register", "127.0.0.1:8080", "", nil, map[string]string{
		"email":    "c_user_demo@example.com",
		"password": "Password123",
		"nickname": "C端体验官",
	})
	if cRegRes.Code != http.StatusOK && cRegRes.Code != http.StatusCreated {
		t.Fatalf("expected 200/201 for enabled C-end register, got %d: %s", cRegRes.Code, cRegRes.Body.String())
	}
	cCookieStr := ""
	for i, c := range cRegRes.Result().Cookies() {
		if i > 0 {
			cCookieStr += "; "
		}
		cCookieStr += c.Name + "=" + c.Value
	}
	if cCookieStr == "" {
		t.Fatalf("expected C-end session cookie after register")
	}

	cMeRes := doJSONReq(t, handler, http.MethodGet, "/api/auth/me", "127.0.0.1:8080", "", map[string]string{"Cookie": cCookieStr}, nil)
	if cMeRes.Code != http.StatusOK {
		t.Fatalf("expected 200 for C-end /api/auth/me, got %d", cMeRes.Code)
	}
	var cMeBody struct {
		Authenticated bool `json:"authenticated"`
		User          struct {
			AccountType     string `json:"accountType"`
			CanAccessManage bool   `json:"canAccessManage"`
		} `json:"user"`
	}
	_ = json.Unmarshal(cMeRes.Body.Bytes(), &cMeBody)
	if !cMeBody.Authenticated || cMeBody.User.AccountType != "c_user" || cMeBody.User.CanAccessManage {
		t.Fatalf("unexpected C-end /api/auth/me payload: %+v", cMeBody)
	}

	cBooksRes := doJSONReq(t, handler, http.MethodGet, "/api/books", "127.0.0.1:8080", "", map[string]string{"Cookie": cCookieStr}, nil)
	if cBooksRes.Code != http.StatusUnauthorized && cBooksRes.Code != http.StatusForbidden {
		t.Fatalf("expected 401/403 when C-end user calls /api/books, got %d: %s", cBooksRes.Code, cBooksRes.Body.String())
	}
	cDeliverTargetsRes := doJSONReq(t, handler, http.MethodGet, "/api/workspace/delivery-targets", "127.0.0.1:8080", "", map[string]string{"Cookie": cCookieStr}, nil)
	if cDeliverTargetsRes.Code != http.StatusForbidden && cDeliverTargetsRes.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401/403 when C-end user calls /api/workspace/delivery-targets, got %d: %s", cDeliverTargetsRes.Code, cDeliverTargetsRes.Body.String())
	}

	// 10. 验证 /manage/* 生产静态托管与 SPA 回退
	manageBareRes := doJSONReq(t, handler, http.MethodGet, "/manage", "127.0.0.1:8080", "", nil, nil)
	if manageBareRes.Code != http.StatusFound || manageBareRes.Header().Get("Location") != "/manage/" {
		t.Fatalf("expected 302 -> /manage/ for /manage, got %d loc=%q", manageBareRes.Code, manageBareRes.Header().Get("Location"))
	}
	manageIndexRes := doJSONReq(t, handler, http.MethodGet, "/manage/", "127.0.0.1:8080", "", nil, nil)
	if manageIndexRes.Code != http.StatusOK || !bytes.Contains(manageIndexRes.Body.Bytes(), []byte("贝壳AGI")) {
		t.Fatalf("expected 200 with 贝壳AGI HTML for /manage/, got %d: %s", manageIndexRes.Code, manageIndexRes.Body.String())
	}
	manageSpaRes := doJSONReq(t, handler, http.MethodGet, "/manage/dashboard/workplace", "127.0.0.1:8080", "", nil, nil)
	if manageSpaRes.Code != http.StatusOK || !bytes.Contains(manageSpaRes.Body.Bytes(), []byte("贝壳AGI")) {
		t.Fatalf("expected 200 SPA fallback for /manage/dashboard/workplace, got %d: %s", manageSpaRes.Code, manageSpaRes.Body.String())
	}
	manageAssetRes := doJSONReq(t, handler, http.MethodGet, "/manage/umi.test.js", "127.0.0.1:8080", "", nil, nil)
	if manageAssetRes.Code != http.StatusOK || !bytes.Contains(manageAssetRes.Body.Bytes(), []byte("console.log('ok')")) {
		t.Fatalf("expected 200 static asset for /manage/umi.test.js, got %d: %s", manageAssetRes.Code, manageAssetRes.Body.String())
	}
	legacyBookmarkRes := doJSONReq(t, handler, http.MethodGet, "/dashboard/workplace?tab=overview", "127.0.0.1:8080", "", nil, nil)
	if legacyBookmarkRes.Code != http.StatusFound || legacyBookmarkRes.Header().Get("Location") != "/manage/dashboard/workplace?tab=overview" {
		t.Fatalf("expected 302 -> /manage/dashboard/workplace?tab=overview for legacy bookmark, got %d loc=%q", legacyBookmarkRes.Code, legacyBookmarkRes.Header().Get("Location"))
	}
	for _, tc := range []struct {
		req  string
		want string
	}{
		{req: "/admin", want: "/manage/tech/ai/channels"},
		{req: "/admin/plaza?tab=video", want: "/manage/tech/ai/models?tab=video"},
		{req: "/admin/users", want: "/manage/admin/users"},
	} {
		adminRedirRes := doJSONReq(t, handler, http.MethodGet, tc.req, "127.0.0.1:8080", "", nil, nil)
		if adminRedirRes.Code != http.StatusFound || adminRedirRes.Header().Get("Location") != tc.want {
			t.Fatalf("expected 302 -> %s for %s, got %d loc=%q", tc.want, tc.req, adminRedirRes.Code, adminRedirRes.Header().Get("Location"))
		}
	}

	// 11. 验证防闪烁回归：当同时携带过期/伪造的 Authorization 头与有效的 SSO Cookie 时，仍能回退 Cookie 成功认证
	staleHeaderPlusValidCookieRes := doJSONReq(
		t,
		handler,
		http.MethodGet,
		"/api/currentUser",
		"127.0.0.1:8080",
		"stale.invalid.jwt.token",
		map[string]string{"Cookie": supCookieStr},
		nil,
	)
	if staleHeaderPlusValidCookieRes.Code != http.StatusOK {
		t.Fatalf("expected 200 when stale Authorization header coexists with valid SSO cookie, got %d: %s", staleHeaderPlusValidCookieRes.Code, staleHeaderPlusValidCookieRes.Body.String())
	}

	// 12. 回归验证：创建/编辑成员时 yuntuEnabled 与 aiQuotaPoints 不会被同层嵌入结构体 Tag 冲突吞掉
	createQuotaUserRes := doJSONReq(t, handler, http.MethodPost, "/api/users", "127.0.0.1:8080", adminTok, nil, map[string]any{
		"username":      "quota_regression_emp",
		"password":      "Pass123456",
		"nickname":      "配额校验员工",
		"role":          "biz_uploader",
		"deptCode":      "meituan",
		"bizLine":       "meituan_novel",
		"yuntuEnabled":  false,
		"aiQuotaPoints": 0,
	})
	if createQuotaUserRes.Code != http.StatusOK {
		t.Fatalf("expected 200 creating user with explicit yuntuEnabled=false & aiQuotaPoints=0, got %d: %s", createQuotaUserRes.Code, createQuotaUserRes.Body.String())
	}
	createdQuotaEmp, err := st.GetUserByUsername("quota_regression_emp")
	if err != nil || createdQuotaEmp == nil {
		t.Fatalf("lookup created user failed: %v", err)
	}
	if createdQuotaEmp.YuntuEnabled || createdQuotaEmp.AiQuotaMicros != 0 {
		t.Fatalf("expected explicit yuntuEnabled=false & aiQuotaMicros=0 after create, got enabled=%v micros=%d", createdQuotaEmp.YuntuEnabled, createdQuotaEmp.AiQuotaMicros)
	}
	updateQuotaUserRes := doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/users/%d", createdQuotaEmp.ID), "127.0.0.1:8080", adminTok, nil, map[string]any{
		"nickname":      "配额校验员工-已授权",
		"role":          "biz_uploader",
		"deptCode":      "meituan",
		"bizLine":       "meituan_novel",
		"status":        1,
		"yuntuEnabled":  true,
		"aiQuotaPoints": 350,
	})
	if updateQuotaUserRes.Code != http.StatusOK {
		t.Fatalf("expected 200 updating user quota, got %d: %s", updateQuotaUserRes.Code, updateQuotaUserRes.Body.String())
	}
	updatedQuotaEmp, err := st.GetUserByID(createdQuotaEmp.ID)
	if err != nil || updatedQuotaEmp == nil {
		t.Fatalf("lookup updated user failed: %v", err)
	}
	if !updatedQuotaEmp.YuntuEnabled || updatedQuotaEmp.AiQuotaMicros != 350*model.MicrosPerAiPoint {
		t.Fatalf("expected yuntuEnabled=true & aiQuotaMicros=350000000 after update, got enabled=%v micros=%d", updatedQuotaEmp.YuntuEnabled, updatedQuotaEmp.AiQuotaMicros)
	}
}
