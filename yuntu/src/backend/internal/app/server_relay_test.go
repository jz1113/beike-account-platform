package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestAppRelayAdminAndUserHTTPRoutes(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app-relay.db")
	t.Setenv("AZHUO_DATA_DIR", filepath.Dir(dbPath))
	if err := migrate.Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	adminHash, err := auth.HashPassword("JinzhuoProd#999")
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	cfg := config.Config{
		Root:              root,
		NodeEnv:           "production",
		AccessToken:       "global-app-token",
		DatabaseURL:       "file:" + dbPath,
		DatabasePath:      dbPath,
		AdminUsername:     "jinzhuo",
		AdminPasswordHash: adminHash,
		RelaySecretKey:    "app-test-relay-secret-32-bytes-ok",
	}
	handler := New(cfg)

	// 1. 预置普通用户并登录获取 UserSessionCookie
	db, err := database.OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	userPassHash, err := auth.HashPassword("UserPass#123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO "User" ("id", "email", "nickname", "passwordHash", "status", "activeKeyId", "workspaceId", "lastActiveAt", "createdAt", "updatedAt")
		VALUES ('usr_relay_1', 'creator@beike.ai', '视觉设计师', ?, 'active', '', 'ws_relay_1', '', '2026-11-15T10:00:00.000Z', '2026-11-15T10:00:00.000Z')
	`, userPassHash); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	reqUserLogin := httptest.NewRequest(http.MethodPost, "/api/auth/login/password", strings.NewReader(`{"email":"creator@beike.ai","password":"UserPass#123"}`))
	rrUserLogin := httptest.NewRecorder()
	handler.ServeHTTP(rrUserLogin, reqUserLogin)
	if rrUserLogin.Code != http.StatusOK {
		t.Fatalf("user login failed: %d %s", rrUserLogin.Code, rrUserLogin.Body.String())
	}
	var userCookie *http.Cookie
	for _, c := range rrUserLogin.Result().Cookies() {
		if c.Name == auth.UserSessionCookieName {
			userCookie = c
		}
	}
	if userCookie == nil {
		t.Fatal("expected user session cookie")
	}

	// 2. 普通用户不能访问 /api/admin/channels、/api/admin/keys、/api/admin/overview
	for _, path := range []string{"/api/admin/channels", "/api/admin/keys", "/api/admin/overview"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(userCookie)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for non-admin on %s, got %d", path, rr.Code)
		}
	}

	// 3. 管理员 jinzhuo 登录后签发 2 把平台专属 Key 与新增 1 条 USD 渠道
	reqAdmin := httptest.NewRequest(http.MethodPost, "/api/admin/auth/login", strings.NewReader(`{"username":"jinzhuo","password":"JinzhuoProd#999"}`))
	rrAdmin := httptest.NewRecorder()
	handler.ServeHTTP(rrAdmin, reqAdmin)
	var adminCookie *http.Cookie
	for _, c := range rrAdmin.Result().Cookies() {
		if c.Name == auth.AdminSessionCookieName {
			adminCookie = c
		}
	}
	if adminCookie == nil {
		t.Fatal("expected admin cookie")
	}

	issueKey := func(points float64, paidCents int64) string {
		body := `{"points":100,"paidCents":9500,"note":"首充"}`
		if points < 50 {
			body = `{"points":20,"paidCents":2000,"note":"二号卡"}`
		}
		req := httptest.NewRequest(http.MethodPost, "/api/admin/keys", strings.NewReader(body))
		req.AddCookie(adminCookie)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusCreated {
			t.Fatalf("create key failed: %d %s", rr.Code, rr.Body.String())
		}
		var out struct {
			Success bool   `json:"success"`
			RawKey  string `json:"rawKey"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || !out.Success || !strings.HasPrefix(out.RawKey, "sk-"+"bk-") {
			t.Fatalf("unexpected create key body: %s", rr.Body.String())
		}
		return out.RawKey
	}
	k1 := issueKey(100, 9500)
	k2 := issueKey(20, 2000)

	// 管理员新增渠道（公网 HTTPS URL + 多 Key）
	reqChan := httptest.NewRequest(http.MethodPost, "/api/admin/channels", strings.NewReader(`{
		"name":"Comfly中转一区",
		"protocol":"openai",
		"billingCurrency":"USD",
		"quotaPerUsd":500000,
		"baseUrl":"https://api.example.com",
		"apiKeys":["up-k1","up-k2"],
		"costFactor":0.55,
		"priority":100
	}`))
	reqChan.AddCookie(adminCookie)
	rrChan := httptest.NewRecorder()
	handler.ServeHTTP(rrChan, reqChan)
	if rrChan.Code != http.StatusCreated {
		t.Fatalf("create channel failed: %d %s", rrChan.Code, rrChan.Body.String())
	}

	// 4. 用户端通过 Cookie 查询账号概览 -> 绑定第一把专属 Key -> 试图更换第二把被 409 拦截
	reqAcct := httptest.NewRequest(http.MethodGet, "/api/relay/account", nil)
	reqAcct.AddCookie(userCookie)
	rrAcct := httptest.NewRecorder()
	handler.ServeHTTP(rrAcct, reqAcct)
	if rrAcct.Code != http.StatusOK {
		t.Fatalf("get relay account failed: %d %s", rrAcct.Code, rrAcct.Body.String())
	}

	reqBind1 := httptest.NewRequest(http.MethodPost, "/api/relay/keys/bind", strings.NewReader(`{"key":"`+k1+`"}`))
	reqBind1.AddCookie(userCookie)
	rrBind1 := httptest.NewRecorder()
	handler.ServeHTTP(rrBind1, reqBind1)
	if rrBind1.Code != http.StatusOK {
		t.Fatalf("bind k1 failed: %d %s", rrBind1.Code, rrBind1.Body.String())
	}

	reqBind2 := httptest.NewRequest(http.MethodPost, "/api/relay/keys/bind", strings.NewReader(`{"key":"`+k2+`"}`))
	reqBind2.AddCookie(userCookie)
	rrBind2 := httptest.NewRecorder()
	handler.ServeHTTP(rrBind2, reqBind2)
	if rrBind2.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict switching key with remaining points, got %d body=%s", rrBind2.Code, rrBind2.Body.String())
	}
	t.Run("review original reservation using the verified administrator", func(t *testing.T) {
		db, err := database.OpenRequired(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		const reservationID = "reservation-review-fixture"
		const evidence = "receipt-20261120-01"
		if _, err := db.Exec(`INSERT INTO Reservation(id, submissionId, userId, keyId, channelId, createdAt, updatedAt)
			SELECT ?, 'op-review-fixture', id, activeKeyId, '', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP FROM User WHERE id='usr_relay_1'`, reservationID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO RelaySettlementIntent(reservationId, outcome) VALUES (?, 'awaiting')`, reservationID); err != nil {
			t.Fatal(err)
		}
		call := func(cookie *http.Cookie) int {
			body := `{"outcome":"failure","evidenceSource":"provider_receipt","evidenceId":"` + evidence + `"}`
			r := httptest.NewRequest(http.MethodPost, "/api/admin/logs/reservations/"+reservationID+"/reconcile", strings.NewReader(body))
			r.AddCookie(cookie)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, r)
			return response.Code
		}
		if code := call(userCookie); code != http.StatusUnauthorized {
			t.Fatalf("expected an administrator session, got %d", code)
		}
		for range 2 {
			if code := call(adminCookie); code != http.StatusOK {
				t.Fatalf("administrator could not record original reviewed receipt: %d", code)
			}
		}
		var status, actor, ref string
		if err := db.QueryRow(`SELECT r.status, a.actorId, a.evidenceRef FROM Reservation r JOIN RelayReconciliation a ON a.reservationId=r.id WHERE r.id=?`, reservationID).Scan(&status, &actor, &ref); err != nil {
			t.Fatal(err)
		}
		if status != "refunded" || actor != "jinzhuo" || ref != "provider_receipt:"+evidence {
			t.Fatalf("missing original reviewed refund and actor: %s %s %s", status, actor, ref)
		}
	})

}
