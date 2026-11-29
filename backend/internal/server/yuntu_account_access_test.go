package server

import (
	"database/sql"
	"encoding/json"
	"errors"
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
