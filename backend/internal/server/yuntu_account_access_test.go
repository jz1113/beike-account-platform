package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func existingCUserSession(t *testing.T, handler http.Handler, st *store.Store, email string) string {
	t.Helper()
	const password = "UserPass123"
	mustCreateTestUser(t, st, model.User{
		Username: email, Email: email, Nickname: "现有创作者", Role: "c_user", YuntuEnabled: true,
	}, password)
	login := doJSONReq(t, handler, http.MethodPost, "/api/auth/login/password", "127.0.0.1:8080", "", nil, map[string]string{
		"account": email, "password": password,
	})
	if login.Code != http.StatusOK {
		t.Fatalf("现有创作者登录返回 %d", login.Code)
	}
	for _, cookie := range login.Result().Cookies() {
		if cookie.Name == ssoCookieName && cookie.Value != "" {
			return cookie.Name + "=" + cookie.Value
		}
	}
	t.Fatal("登录未签发同源会话")
	return ""
}

func TestExternalRegistrationAndSMTPRoutesRemoved(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	admin := mustCreateTestUser(t, st, model.User{Username: "account_admin", Nickname: "账号管理员", Role: "admin"}, "Pass123456")
	token := mustSignToken(t, srv.jwtSecret, admin)
	const email = "new-account@example.test"
	for _, tc := range []struct {
		method, path, token string
	}{
		{http.MethodGet, "/api/admin/system/auth-policy", token},
		{http.MethodPut, "/api/admin/system/auth-policy", token},
		{http.MethodGet, "/api/admin/system/smtp", token},
		{http.MethodPut, "/api/admin/system/smtp", token},
		{http.MethodPost, "/api/admin/system/smtp/test", token},
		{http.MethodPost, "/api/auth/email/send-code", ""},
		{http.MethodPost, "/api/auth/register", ""},
		{http.MethodPost, "/api/auth/login/code", ""},
		{http.MethodPost, "/api/auth/password/reset", ""},
	} {
		response := doJSONReq(t, handler, tc.method, tc.path, "127.0.0.1:8080", tc.token, nil, map[string]any{
			"allowPublicRegister": true, "email": email, "password": "Pass123456", "nickname": "外部访客",
		})
		if response.Code != http.StatusNotFound || len(response.Result().Cookies()) != 0 {
			t.Errorf("退役接口 %s %s 返回 %d，响应 Cookie 数量 %d", tc.method, tc.path, response.Code, len(response.Result().Cookies()))
		}
	}
	if _, err := st.GetUserByEmail(email); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("外部访客不应创建账号，查询错误 %v", err)
	}
}

func TestExistingCUserCustomKeyAccess(t *testing.T) {
	srv, handler, st, dataDir, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	cookie := existingCUserSession(t, handler, st, "creator@example.test")
	employee := mustCreateTestUser(t, st, model.User{Username: "staff", Nickname: "员工", Role: "biz_uploader", YuntuEnabled: true}, "Pass123456")
	token := mustSignToken(t, srv.jwtSecret, employee)
	db, err := sql.Open("sqlite3", filepath.Join(dataDir, "yuntu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	checkAccess := func(token, cookie string, want bool) {
		t.Helper()
		w := doJSONReq(t, handler, http.MethodGet, "/api/auth/me", "127.0.0.1:8080", token, map[string]string{"Cookie": cookie}, nil)
		var body struct {
			User struct{ CanUseCustomApiKey *bool }
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.User.CanUseCustomApiKey == nil || *body.User.CanUseCustomApiKey != want {
			t.Fatalf("应返回自配密钥权限 %t，响应状态 %d", want, w.Code)
		}
	}
	for _, required := range []bool{true, false} {
		if _, err := db.Exec(`UPDATE "PricingSetting" SET "requireMembershipForByok" = ? WHERE "id" = 1`, required); err != nil {
			t.Fatal(err)
		}
		checkAccess("", cookie, !required)
		checkAccess(token, "", true)
	}
	identity := NewYuntuBridge(srv).toEnterpriseIdentity(t.Context(), &model.User{Role: "c_user"})
	if identity.CanUseCustomApiKey {
		t.Fatal("运行时未绑定时不得向公众创作者授予自配密钥权限")
	}
}

func TestQuarkProjectCannotGrantCreativeStudio(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	// 模拟已上线的旧项目显式开放过创作工具、员工和供应商都在个人白名单中的情形。
	db, err := sql.Open("sqlite3", filepath.Join(filepath.Dir(st.DataDir()), "aigc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`UPDATE biz_project_registry SET ai_enabled = 1, ai_config_json = '{"creativeStudioEnabled":true,"chatModel":"legacy-model"}' WHERE project_key = 'quark_account'`); err != nil {
		t.Fatal(err)
	}
	project, err := st.GetProjectAiConfig("quark_account")
	if err != nil || project == nil || !project.CreativeStudioLocked || project.AiConfig.IsCreativeStudioOpen() || project.AiConfig.ChatModel != "legacy-model" {
		t.Fatalf("未正确读取夸克项目既有配置：%+v，错误 %v", project, err)
	}
	const host, password = "127.0.0.1:8080", "ProjectTest123"
	admin := mustCreateTestUser(t, st, model.User{Username: "studio_admin", Role: "admin"}, password)
	adminToken := mustSignToken(t, srv.jwtSecret, admin)
	res := doJSONReq(t, handler, http.MethodPut, "/api/datacenter/projects/quark_account", host, adminToken, nil, map[string]any{
		"aiEnabled": true, "aiConfig": map[string]bool{"creativeStudioEnabled": true},
	})
	if res.Code != http.StatusBadRequest {
		t.Fatalf("项目创作开关应拒绝开启，实际 %d", res.Code)
	}
	grant := doJSONReq(t, handler, http.MethodPost, "/api/users", host, adminToken, nil, map[string]any{
		"username": "quark_locked", "password": password, "role": "biz_lead", "deptCode": "ali", "projectScopes": "*", "yuntuEnabled": true,
	})
	if grant.Code != http.StatusBadRequest {
		t.Fatalf("新建夸克成员时不应允许开启个人创作权限，状态 %d", grant.Code)
	}
	if _, err := st.GetUserByUsername("quark_locked"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("拒绝开户时不应遗留账号，实际 %v", err)
	}
	key := model.TechApiKey{Name: "旧夸克开放接口", Direction: "inbound", ScopeType: "project", ProjectKeys: []string{model.QuarkProjectKey}, AppSecret: "fixture-quark-inbound", Enabled: true}
	if err := st.SaveTechApiKey(key); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/open/v1/images/generations", "/api/open/v1/videos/generations"} {
		denied := doJSONReq(t, handler, http.MethodPost, path, host, key.AppSecret, nil, map[string]string{"projectKey": "jd_video"})
		if denied.Code != http.StatusForbidden {
			t.Fatalf("夸克项目密钥调用 %s 状态 %d", path, denied.Code)
		}
	}
	orgID, err := st.SaveQuarkOrg(model.QuarkOrg{Name: "夸克合作机构", Kind: "SUPPLIER", BizLine: "quark_account", ProjectScopes: "quark_account", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, role, dept, biz, scopes string
		orgID                         int64
		want                          bool
	}{
		{"quark_lead", "biz_lead", "ali", "quark_account", "*", 1, false},
		{"quark_supplier", "biz_uploader", "supplier", "quark_supplier", "", orgID, false},
		{"quark_and_jd", "biz_auditor", "ali", "quark_account", "quark_account,jd_video", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := mustCreateTestUser(t, st, model.User{Username: tc.name, Role: tc.role, DeptCode: tc.dept, BizLine: tc.biz, ProjectScopes: tc.scopes, OrgID: tc.orgID}, password)
			if _, err := db.Exec("UPDATE users SET yuntu_enabled = 1 WHERE id = ?", u.ID); err != nil {
				t.Fatal(err)
			}
			token := mustSignToken(t, srv.jwtSecret, u)
			profile := doJSONReq(t, handler, http.MethodGet, "/api/currentUser", host, token, nil, nil)
			var current struct{ Data struct{ YuntuEnabled *bool } }
			if profile.Code != http.StatusOK || json.Unmarshal(profile.Body.Bytes(), &current) != nil || current.Data.YuntuEnabled == nil || *current.Data.YuntuEnabled != tc.want {
				t.Fatal("管理端入口与项目权限不符")
			}
			ticket := doJSONReq(t, handler, http.MethodPost, "/api/auth/sso-ticket", host, token, nil, nil)
			if tc.want {
				if ticket.Code != http.StatusOK {
					t.Fatalf("其他项目的独立创作授权失效，状态 %d", ticket.Code)
				}
				return
			}
			if ticket.Code != http.StatusForbidden {
				t.Fatalf("夸克成员不应获发创作票据，状态 %d", ticket.Code)
			}
			memberQuota := doJSONReq(t, handler, http.MethodPut, fmt.Sprintf("/api/governance/supplier-users/%d/ai-quota", u.ID), host, adminToken, nil, map[string]bool{"yuntuEnabled": true})
			if memberQuota.Code != http.StatusForbidden {
				t.Fatalf("个人白名单写接口应拒绝授权，状态 %d", memberQuota.Code)
			}
			login := doJSONReq(t, handler, http.MethodPost, "/api/auth/login/password", host, "", nil, map[string]string{"account": tc.name, "password": password})
			var result struct {
				Authenticated, YuntuDisabled bool
				User                         struct{ CanUseCustomApiKey bool }
			}
			if login.Code != http.StatusOK || json.Unmarshal(login.Body.Bytes(), &result) != nil || !result.Authenticated || !result.YuntuDisabled || result.User.CanUseCustomApiKey {
				t.Fatal("统一门户未保留管理身份并关闭创作权限")
			}
			assets := doJSONReq(t, handler, http.MethodGet, "/api/assets/tasks", host, token, nil, nil)
			if assets.Code != http.StatusUnauthorized && assets.Code != http.StatusForbidden {
				t.Fatalf("创作接口应拒绝已有会话，状态 %d", assets.Code)
			}
			generate := doJSONReq(t, handler, http.MethodPost, "/api/generate/image", host, token, map[string]string{"X-Custom-Api-Key": "fixture-provider"}, map[string]string{})
			if generate.Code != http.StatusUnauthorized && generate.Code != http.StatusForbidden {
				t.Fatalf("带自有密钥的创作请求应被拒绝，状态 %d", generate.Code)
			}
		})
	}
}

func TestLegacyStandaloneLoginRequiresAbsentHostAccount(t *testing.T) {
	_, handler, st, dataDir, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	db, err := sql.Open("sqlite3", filepath.Join(dataDir, "yuntu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const email, localPassword, hostPassword = "returning@example.test", "LegacyPass123", "EmployeePass123"
	_, err = db.Exec(`INSERT INTO "User" ("id", "email", "passwordHash", "legacyEnterpriseLogin", "createdAt", "updatedAt")
		VALUES ('legacy_test', ?, ?, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, email, auth.HashPassword(localPassword, ""))
	if err != nil {
		t.Fatal(err)
	}
	login := func(password string, want int, wantCookie string) {
		t.Helper()
		w := doJSONReq(t, handler, http.MethodPost, "/api/auth/login/password", "127.0.0.1:8080", "", nil, map[string]string{
			"account": email, "password": password,
		})
		if w.Code != want {
			t.Fatalf("登录状态 = %d，预期 %d", w.Code, want)
		}
		cookies := w.Result().Cookies()
		if wantCookie == "" && len(cookies) != 0 {
			t.Fatal("认证失败后仍签发了会话")
		}
		if wantCookie != "" {
			for _, cookie := range cookies {
				if cookie.Name == wantCookie && cookie.Value != "" {
					return
				}
			}
			t.Fatalf("缺少会话 Cookie %q", wantCookie)
		}
	}

	login("IncorrectPass123", http.StatusUnauthorized, "")
	// 连续成功登录超过宿主的六次失败阈值也不应被误锁。
	for range 7 {
		login(localPassword, http.StatusOK, "beike_user_session")
	}
	employee := mustCreateTestUser(t, st, model.User{Username: "employee", Email: email, Nickname: "员工", Role: "biz_uploader"}, hostPassword)
	login(localPassword, http.StatusUnauthorized, "")
	login(hostPassword, http.StatusOK, ssoCookieName)
	employee.Status = 0
	if _, err := st.AdminUpdateUser(employee.ID, *employee); err != nil {
		t.Fatal(err)
	}
	login(localPassword, http.StatusUnauthorized, "")
	login(hostPassword, http.StatusUnauthorized, "")
	employee.Status = 1
	if _, err := st.AdminUpdateUser(employee.ID, *employee); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		login(localPassword, http.StatusUnauthorized, "")
	}
	login(hostPassword, http.StatusUnauthorized, "")
}
