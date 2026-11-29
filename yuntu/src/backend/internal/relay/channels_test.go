package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestAdminChannelEditPreservesOmittedBalances(t *testing.T) {
	cfg := setupRelayTestDB(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w := httptest.NewRecorder()
	AdminChannelCreate(cfg).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/admin/channels", strings.NewReader(`{
		"name":"original","baseUrl":"https://relay.example","apiKeys":["dummy-upstream-key"],
		"balanceRaw":20.5,"balanceCnyCents":2050
	}`)))
	var body struct {
		Channel RelayChannelRecord `json:"channel"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Channel.ID == "" {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	id := body.Channel.ID
	if _, err := db.Exec(`UPDATE "RelayChannel" SET "balanceCostRemainderMicros"=4000 WHERE "id"=?`, id); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, balances string
		wantRaw        float64
		wantCents      int64
		wantRemainder  int64
	}{
		{"ordinary edit", "", 20.5, 2050, 4000},
		{"explicit unchanged balance", `,"balanceCnyCents":2050`, 20.5, 2050, 4000},
		{"clear CNY balance only", `,"balanceCnyCents":0`, 20.5, 0, 0},
		{"clear raw balance only", `,"balanceRaw":0`, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPut, "/api/admin/channels/"+id, strings.NewReader(`{"name":"renamed","baseUrl":"https://relay.example"`+tc.balances+`}`))
			r.SetPathValue("id", id)
			w := httptest.NewRecorder()
			AdminChannelUpdate(cfg).ServeHTTP(w, r)
			var response struct {
				Channel RelayChannelRecord `json:"channel"`
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil {
				t.Fatalf("edit: %d %s", w.Code, w.Body.String())
			}
			var raw float64
			var cents, remainder int64
			if err := db.QueryRow(`SELECT "balanceRaw","balanceCnyCents","balanceCostRemainderMicros" FROM "RelayChannel" WHERE "id"=?`, id).Scan(&raw, &cents, &remainder); err != nil {
				t.Fatal(err)
			}
			if raw != tc.wantRaw || cents != tc.wantCents || remainder != tc.wantRemainder {
				t.Errorf("stored balances=(%v,%d,%d), want (%v,%d,%d)", raw, cents, remainder, tc.wantRaw, tc.wantCents, tc.wantRemainder)
			}
			ch := response.Channel
			if ch.Name != "renamed" || ch.KeyCount != 1 || ch.BalanceRaw != tc.wantRaw || ch.BalanceCNYCents != tc.wantCents {
				t.Errorf("unexpected edit response: %+v", ch)
			}
		})
	}
}

func TestAdminChannelRechargeRoundsToCents(t *testing.T) {
	cfg := setupRelayTestDB(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ch, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{Name: "recharge", BaseURL: "https://relay.example", APIKeys: []string{"dummy"}})
	if err != nil {
		t.Fatal(err)
	}
	var want int64
	for _, tc := range []struct {
		yuan  string
		cents int64
	}{{"0.29", 29}, {"0.57", 57}, {"1.13", 113}} {
		r := httptest.NewRequest(http.MethodPost, "/api/admin/channels/"+ch.ID+"/recharge", strings.NewReader(`{"amountYuan":`+tc.yuan+`}`))
		r.SetPathValue("id", ch.ID)
		w := httptest.NewRecorder()
		AdminChannelRecharge(cfg).ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("recharge: %d %s", w.Code, w.Body.String())
		}
		want += tc.cents
		var got int64
		if err := db.QueryRow(`SELECT "balanceCnyCents" FROM "RelayChannel" WHERE "id"=?`, ch.ID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("recharge %s: cumulative balance=%d cents, want %d", tc.yuan, got, want)
		}
	}
}

func TestChannelBalanceSyncTokenQuotaAndUserSelf(t *testing.T) {
	cfg := setupRelayTestDB(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// 启动模拟上游网关：同时验证 /v1/token/quota（API Key 鉴权）与 /api/user/self（系统令牌 + New-API-User）
	var gotSysAuth, gotUserHdr, gotTokenAuth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/token/quota":
			gotTokenAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":1,"name":"test","quota":10.5}`))
		case "/api/user/self":
			gotSysAuth = r.Header.Get("Authorization")
			gotUserHdr = r.Header.Get("New-API-User")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"id":42,"quota":1000000}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	// 1. 令牌余额模式（GET /v1/token/quota）
	chTok, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
		Name:             "TokenSync",
		BaseURL:          ts.URL + "/v1",
		APIKeys:          []string{"sk-channel-token-123"},
		BillingCurrency:  "CNY",
		BalanceQueryMode: "token_quota",
	})
	if err != nil {
		t.Fatal(err)
	}
	r1 := httptest.NewRequest(http.MethodPost, "/api/admin/channels/"+chTok.ID+"/sync-balance", nil).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client()))
	r1.SetPathValue("id", chTok.ID)
	w1 := httptest.NewRecorder()
	AdminChannelSyncBalance(cfg).ServeHTTP(w1, r1)
	if w1.Code != http.StatusOK {
		t.Fatalf("token sync failed: %d %s", w1.Code, w1.Body.String())
	}
	if gotTokenAuth != "Bearer sk-channel-token-123" {
		t.Fatalf("unexpected token auth header: %q", gotTokenAuth)
	}
	var resp1 struct {
		Channel RelayChannelRecord `json:"channel"`
	}
	_ = json.Unmarshal(w1.Body.Bytes(), &resp1)
	if resp1.Channel.BalanceRaw != 10.5 || resp1.Channel.BalanceCNYCents != 1050 {
		t.Fatalf("expected 10.5 CNY = 1050 cents, got %+v", resp1.Channel)
	}

	// 2. 账户余额模式（GET /api/user/self + 系统令牌 + New-API-User；quota=1000000 ÷ 500000 = 2.0 USD × 7.2 = ¥14.40）
	chSelf, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
		Name:             "UserSelfSync",
		BaseURL:          ts.URL,
		APIKeys:          []string{"sk-channel-only"},
		BillingCurrency:  "USD",
		QuotaPerUSD:      500000,
		CustomFXRate:     "7.2",
		BalanceQueryMode: "user_self",
		UpstreamUserID:   "42",
		SystemToken:      "sys-secret-token-xyz",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !chSelf.HasSystemToken || chSelf.MaskedSystemToken == "" || chSelf.UpstreamUserID != "42" {
		t.Fatalf("expected masked system token metadata, got %+v", chSelf)
	}
	// 普通编辑不传 systemToken 时应保留原加密系统令牌
	chEdited, err := SaveChannel(t.Context(), db, cfg, chSelf.ID, UpsertChannelInput{
		Name:             "UserSelfSyncRenamed",
		BaseURL:          ts.URL,
		BillingCurrency:  "USD",
		QuotaPerUSD:      500000,
		CustomFXRate:     "7.2",
		BalanceQueryMode: "user_self",
		UpstreamUserID:   "42",
	})
	if err != nil || !chEdited.HasSystemToken {
		t.Fatalf("expected system token preserved on edit, got %+v err=%v", chEdited, err)
	}

	wAll := httptest.NewRecorder()
	AdminChannelsSyncAll(cfg).ServeHTTP(wAll, httptest.NewRequest(http.MethodPost, "/api/admin/channels/sync-balances", nil).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client())))
	if wAll.Code != http.StatusOK {
		t.Fatalf("sync all failed: %d %s", wAll.Code, wAll.Body.String())
	}
	if gotSysAuth != "Bearer sys-secret-token-xyz" || gotUserHdr != "42" {
		t.Fatalf("unexpected user/self headers: auth=%q user=%q", gotSysAuth, gotUserHdr)
	}
	var allResp struct {
		Synced int `json:"synced"`
		Failed int `json:"failed"`
	}
	_ = json.Unmarshal(wAll.Body.Bytes(), &allResp)
	if allResp.Synced != 2 || allResp.Failed != 0 {
		t.Fatalf("expected synced=2 failed=0, got %+v (%s)", allResp, wAll.Body.String())
	}
	updatedSelf, err := GetChannelByID(t.Context(), db, cfg, chSelf.ID)
	if err != nil || updatedSelf.BalanceRaw != 2 || updatedSelf.BalanceCNYCents != 1440 {
		t.Fatalf("expected user_self balance 2.0 USD = 1440 cents, got %+v err=%v", updatedSelf, err)
	}
}

func TestChannelBalanceSyncApiUsageTokenAndUnlimitedAndProbe(t *testing.T) {
	cfg := setupRelayTestDB(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/usage/token":
			w.Header().Set("Content-Type", "application/json")
			authHdr := r.Header.Get("Authorization")
			if authHdr == "Bearer sk-finite" {
				_, _ = w.Write([]byte(`{"code":true,"message":"ok","data":{"total_granted":5000000,"total_used":1500000,"total_available":3500000,"unlimited_quota":false}}`))
				return
			}
			if authHdr == "Bearer sk-unlim" {
				_, _ = w.Write([]byte(`{"code":true,"message":"ok","data":{"total_granted":0,"total_used":2500000,"total_available":0,"unlimited_quota":true}}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	// 1. /api/usage/token 定额令牌（3,500,000 / 500,000 = 7.0 USD × 7.0 = ¥49.00）
	chFinite, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
		Name:             "NewApiFinite",
		BaseURL:          ts.URL + "/v1",
		APIKeys:          []string{"sk-finite"},
		BillingCurrency:  "USD",
		QuotaPerUSD:      500000,
		CustomFXRate:     "7.0",
		BalanceQueryMode: "token_quota",
	})
	if err != nil {
		t.Fatal(err)
	}
	r1 := httptest.NewRequest(http.MethodPost, "/api/admin/channels/"+chFinite.ID+"/sync-balance", nil).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client()))
	r1.SetPathValue("id", chFinite.ID)
	w1 := httptest.NewRecorder()
	AdminChannelSyncBalance(cfg).ServeHTTP(w1, r1)
	if w1.Code != http.StatusOK {
		t.Fatalf("finite usage/token sync failed: %d %s", w1.Code, w1.Body.String())
	}
	var resp1 struct {
		EndpointUsed string             `json:"endpointUsed"`
		Channel      RelayChannelRecord `json:"channel"`
	}
	_ = json.Unmarshal(w1.Body.Bytes(), &resp1)
	if resp1.EndpointUsed != "/api/usage/token" || resp1.Channel.BalanceRaw != 7 || resp1.Channel.BalanceCNYCents != 4900 || resp1.Channel.BalanceSyncError != "" {
		t.Fatalf("unexpected finite sync result: %+v", resp1)
	}

	// 2. 无限额度令牌不抹零原账面余额，并写入温和提示而非报错
	initialCents := int64(8800)
	chUnlim, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
		Name:             "NewApiUnlimited",
		BaseURL:          ts.URL,
		APIKeys:          []string{"sk-unlim"},
		BillingCurrency:  "CNY",
		QuotaPerUSD:      500000,
		BalanceCNYCents:  &initialCents,
		BalanceQueryMode: "token_quota",
	})
	if err != nil {
		t.Fatal(err)
	}
	r2 := httptest.NewRequest(http.MethodPost, "/api/admin/channels/"+chUnlim.ID+"/sync-balance", nil).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client()))
	r2.SetPathValue("id", chUnlim.ID)
	w2 := httptest.NewRecorder()
	AdminChannelSyncBalance(cfg).ServeHTTP(w2, r2)
	if w2.Code != http.StatusOK {
		t.Fatalf("unlimited token sync failed: %d %s", w2.Code, w2.Body.String())
	}
	var resp2 struct {
		UnlimitedToken bool               `json:"unlimitedToken"`
		UsedCNYYuan    float64            `json:"usedCnyYuan"`
		Channel        RelayChannelRecord `json:"channel"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	if !resp2.UnlimitedToken || resp2.UsedCNYYuan != 5 || resp2.Channel.BalanceCNYCents != 8800 || resp2.Channel.BalanceSyncError != "" || !strings.Contains(resp2.Channel.BalanceSyncNote, "无限额度") {
		t.Fatalf("expected preserved balance & unlimited note, got %+v", resp2)
	}

	// 3. 弹窗免落库探测 (_probe)
	probeBody := `{"baseUrl":"` + ts.URL + `","billingCurrency":"USD","quotaPerUsd":500000,"customFxRate":"7.0","balanceQueryMode":"token_quota","apiKeys":["sk-finite"],"dryRun":true}`
	r3 := httptest.NewRequest(http.MethodPost, "/api/admin/channels/_probe/sync-balance", strings.NewReader(probeBody)).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client()))
	r3.SetPathValue("id", "_probe")
	w3 := httptest.NewRecorder()
	AdminChannelSyncBalance(cfg).ServeHTTP(w3, r3)
	if w3.Code != http.StatusOK {
		t.Fatalf("_probe failed: %d %s", w3.Code, w3.Body.String())
	}
	var resp3 struct {
		EndpointUsed    string  `json:"endpointUsed"`
		BalanceRaw      float64 `json:"balanceRaw"`
		BalanceCNYCents int64   `json:"balanceCnyCents"`
	}
	_ = json.Unmarshal(w3.Body.Bytes(), &resp3)
	if resp3.EndpointUsed != "/api/usage/token" || resp3.BalanceRaw != 7 || resp3.BalanceCNYCents != 4900 {
		t.Fatalf("unexpected _probe output: %+v", resp3)
	}

	// 4. 切换至 usage_only 时保留合法状态并清空残留错误
	_, _ = db.Exec(`UPDATE "RelayChannel" SET "balanceSyncError" = 'stale error' WHERE "id" = ?`, chUnlim.ID)
	updatedUsageOnly, err := SaveChannel(t.Context(), db, cfg, chUnlim.ID, UpsertChannelInput{
		Name:             "NewApiUnlimited",
		BaseURL:          ts.URL,
		BillingCurrency:  "CNY",
		BalanceQueryMode: "usage_only",
	})
	if err != nil || updatedUsageOnly.BalanceQueryMode != "usage_only" || updatedUsageOnly.BalanceSyncError != "" {
		t.Fatalf("expected usage_only with cleared sync error, got %+v err=%v", updatedUsageOnly, err)
	}
}

func TestChannelBalanceSyncSoonStudioAccountAndCredits(t *testing.T) {
	cfg := setupRelayTestDB(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHdr := r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/user/self":
			w.WriteHeader(http.StatusUnauthorized)
		case "/api/usage/token":
			if authHdr == "Bearer sk-soon-capped" {
				_, _ = w.Write([]byte(`{"code":true,"message":"ok","data":{"object":"token_usage","unit":"credits","total_granted":100,"total_used":25,"total_available":75,"unlimited_quota":false}}`))
				return
			}
			if authHdr == "Bearer sk-soon_1" || authHdr == "Bearer sk-soon_2" {
				_, _ = w.Write([]byte(`{"code":true,"message":"ok","data":{"object":"token_usage","unit":"credits","total_granted":0,"total_used":12.5,"total_available":null,"unlimited_quota":true}}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		case "/v1/account/balance":
			if authHdr == "Bearer sk-soon-query_valid" || authHdr == "Bearer sk-soon_1" || authHdr == "Bearer sk-soon_2" {
				_, _ = w.Write([]byte(`{"object":"account_balance","unit":"credits","balance":125.5}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	// 1. /api/usage/token 带 unit="credits" 时直接按 1:1 折算，不被 500000 缩放
	chCapped, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
		Name:             "SoonStudioCapped",
		BaseURL:          ts.URL,
		APIKeys:          []string{"sk-soon-capped"},
		BillingCurrency:  "CNY",
		QuotaPerUSD:      500000,
		BalanceQueryMode: "token_quota",
	})
	if err != nil {
		t.Fatal(err)
	}
	r1 := httptest.NewRequest(http.MethodPost, "/api/admin/channels/"+chCapped.ID+"/sync-balance", nil).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client()))
	r1.SetPathValue("id", chCapped.ID)
	w1 := httptest.NewRecorder()
	AdminChannelSyncBalance(cfg).ServeHTTP(w1, r1)
	if w1.Code != http.StatusOK {
		t.Fatalf("capped credits sync failed: %d %s", w1.Code, w1.Body.String())
	}
	var resp1 struct {
		EndpointUsed string             `json:"endpointUsed"`
		Channel      RelayChannelRecord `json:"channel"`
	}
	_ = json.Unmarshal(w1.Body.Bytes(), &resp1)
	if resp1.EndpointUsed != "/api/usage/token" || resp1.Channel.BalanceRaw != 75 || resp1.Channel.BalanceCNYCents != 7500 {
		t.Fatalf("expected 75 credits = 7500 cents, got %+v", resp1)
	}

	// 2. 多把无限配额 sk-soon Key 自动穿透 /v1/account/balance，且不重复累加账户余额
	chMultiUnlim, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
		Name:             "SoonStudioMultiUnlim",
		BaseURL:          ts.URL,
		APIKeys:          []string{"sk-soon_1", "sk-soon_2"},
		BillingCurrency:  "CNY",
		QuotaPerUSD:      500000,
		BalanceQueryMode: "token_quota",
	})
	if err != nil {
		t.Fatal(err)
	}
	r2 := httptest.NewRequest(http.MethodPost, "/api/admin/channels/"+chMultiUnlim.ID+"/sync-balance", nil).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client()))
	r2.SetPathValue("id", chMultiUnlim.ID)
	w2 := httptest.NewRecorder()
	AdminChannelSyncBalance(cfg).ServeHTTP(w2, r2)
	if w2.Code != http.StatusOK {
		t.Fatalf("multi unlim credits sync failed: %d %s", w2.Code, w2.Body.String())
	}
	var resp2 struct {
		EndpointUsed string             `json:"endpointUsed"`
		Channel      RelayChannelRecord `json:"channel"`
	}
	_ = json.Unmarshal(w2.Body.Bytes(), &resp2)
	if resp2.EndpointUsed != "/v1/account/balance" || resp2.Channel.BalanceRaw != 125.5 || resp2.Channel.BalanceCNYCents != 12550 {
		t.Fatalf("expected non-duplicated account balance 125.5 = 12550 cents, got %+v", resp2)
	}

	// 3. user_self 模式：即便填写了无效 upstreamUserId（/api/user/self 返回 401），仍自动回退 /v1/account/balance
	// 3a) 使用 sk-soon-query_ 只读查询令牌探测成功
	probeQueryBody := `{"baseUrl":"` + ts.URL + `","billingCurrency":"CNY","quotaPerUsd":500000,"balanceQueryMode":"user_self","upstreamUserId":"e8bf532bc80402","systemToken":"sk-soon-query_valid","dryRun":true}`
	r3 := httptest.NewRequest(http.MethodPost, "/api/admin/channels/_probe/sync-balance", strings.NewReader(probeQueryBody)).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client()))
	r3.SetPathValue("id", "_probe")
	w3 := httptest.NewRecorder()
	AdminChannelSyncBalance(cfg).ServeHTTP(w3, r3)
	if w3.Code != http.StatusOK {
		t.Fatalf("query token fallback probe failed: %d %s", w3.Code, w3.Body.String())
	}
	var resp3 struct {
		EndpointUsed    string  `json:"endpointUsed"`
		BalanceRaw      float64 `json:"balanceRaw"`
		BalanceCNYCents int64   `json:"balanceCnyCents"`
	}
	_ = json.Unmarshal(w3.Body.Bytes(), &resp3)
	if resp3.EndpointUsed != "/v1/account/balance" || resp3.BalanceRaw != 125.5 || resp3.BalanceCNYCents != 12550 {
		t.Fatalf("unexpected query token fallback result: %+v", resp3)
	}

	// 3b) 系统令牌无效但 API Key 池内有 sk-soon_1 时，自动回退 API Key 查询 /v1/account/balance
	probeKeyFallbackBody := `{"baseUrl":"` + ts.URL + `","billingCurrency":"CNY","quotaPerUsd":500000,"balanceQueryMode":"user_self","upstreamUserId":"e8bf532bc80402","systemToken":"invalid-web-token","apiKeys":["sk-soon_1"],"dryRun":true}`
	r4 := httptest.NewRequest(http.MethodPost, "/api/admin/channels/_probe/sync-balance", strings.NewReader(probeKeyFallbackBody)).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client()))
	r4.SetPathValue("id", "_probe")
	w4 := httptest.NewRecorder()
	AdminChannelSyncBalance(cfg).ServeHTTP(w4, r4)
	if w4.Code != http.StatusOK {
		t.Fatalf("apiKey fallback probe failed: %d %s", w4.Code, w4.Body.String())
	}
	var resp4 struct {
		EndpointUsed    string  `json:"endpointUsed"`
		BalanceRaw      float64 `json:"balanceRaw"`
		BalanceCNYCents int64   `json:"balanceCnyCents"`
	}
	_ = json.Unmarshal(w4.Body.Bytes(), &resp4)
	if resp4.EndpointUsed != "/v1/account/balance" || resp4.BalanceRaw != 125.5 || resp4.BalanceCNYCents != 12550 {
		t.Fatalf("unexpected apiKey fallback result: %+v", resp4)
	}

	// 4. clearSystemToken=true 时，_probe 不得回退读取数据库中原有的加密系统令牌
	chSavedSys, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
		Name:             "SavedSysChannel",
		BaseURL:          ts.URL,
		APIKeys:          []string{"sk-not-for-balance"},
		BillingCurrency:  "CNY",
		QuotaPerUSD:      500000,
		BalanceQueryMode: "user_self",
		UpstreamUserID:   "106546",
		SystemToken:      "sys-secret-in-db",
	})
	if err != nil {
		t.Fatal(err)
	}
	probeClearedBody := `{"baseUrl":"` + ts.URL + `","billingCurrency":"CNY","quotaPerUsd":500000,"balanceQueryMode":"user_self","upstreamUserId":"106546","clearSystemToken":true,"dryRun":true}`
	r5 := httptest.NewRequest(http.MethodPost, "/api/admin/channels/"+chSavedSys.ID+"/sync-balance", strings.NewReader(probeClearedBody)).WithContext(gateway.WithModelHTTP(t.Context(), ts.Client()))
	r5.SetPathValue("id", chSavedSys.ID)
	w5 := httptest.NewRecorder()
	AdminChannelSyncBalance(cfg).ServeHTTP(w5, r5)
	if w5.Code == http.StatusOK {
		t.Fatalf("expected error when clearSystemToken=true clears stored system token without fallback token, got 200: %s", w5.Body.String())
	}
}
