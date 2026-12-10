package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestDiscoverChannelModelsProbeDoesNotPersistChannel(t *testing.T) {
	t.Run("openai probe returns models without persisting channel", func(t *testing.T) {
		cfg := setupRelayTestDB(t)
		db, err := database.OpenRequired(cfg.SQLiteFile())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()

		var gotAuth string
		mockTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/models" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			gotAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"probe-img-model","owned_by":"openai","supported_endpoint_types":["image"]},{"id":"probe-chat-model","owned_by":"openai"}]}`))
		}))
		defer mockTS.Close()

		body := `{"name":"临时探测渠道","protocol":"openai","baseUrl":"` + mockTS.URL + `","keys":["fixture-probe-key"]}`
		req := httptest.NewRequest(http.MethodPost, "/api/admin/channels/_probe/models/discover", strings.NewReader(body)).
			WithContext(gateway.WithModelHTTP(t.Context(), mockTS.Client()))
		req.SetPathValue("id", "_probe")
		rec := httptest.NewRecorder()
		AdminChannelDiscoverModels(cfg).ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for _probe discover, got %d: %s", rec.Code, rec.Body.String())
		}
		if gotAuth != "Bearer fixture-probe-key" {
			t.Fatalf("expected bearer probe key, got %q", gotAuth)
		}
		var resp struct {
			Success     bool                     `json:"success"`
			ChannelID   string                   `json:"channelId"`
			ChannelName string                   `json:"channelName"`
			Protocol    string                   `json:"protocol"`
			BaseURL     string                   `json:"baseUrl"`
			Models      []DiscoveredChannelModel `json:"models"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal response failed: %v", err)
		}
		if !resp.Success || resp.ChannelID != "_probe" || resp.ChannelName != "临时探测渠道" || resp.Protocol != "openai" || resp.BaseURL != mockTS.URL {
			t.Fatalf("unexpected probe response metadata: %+v", resp)
		}
		if len(resp.Models) != 2 {
			t.Fatalf("expected 2 discovered models, got %+v", resp.Models)
		}

		var channelCount int
		if err := db.QueryRow(`SELECT COUNT(*) FROM "RelayChannel"`).Scan(&channelCount); err != nil {
			t.Fatal(err)
		}
		if channelCount != 0 {
			t.Fatalf("expected 0 RelayChannel rows after _probe, got %d", channelCount)
		}
	})

	t.Run("qianwen create probe does not persist channel or balance snapshot", func(t *testing.T) {
		cfg := setupRelayTestDB(t)
		db, err := database.OpenRequired(cfg.SQLiteFile())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()

		qianwenBase := "https://open-api-create.qianwen.com"
		mockClient := &http.Client{Transport: catalogProbeTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodGet || req.URL.String() != qianwenBase+"/api/v1/account/credits/balance" {
				t.Fatalf("unexpected qianwen request: %s %s", req.Method, req.URL.String())
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"available_points":999,"used_points":11}`)),
				Request:    req,
			}, nil
		})}

		// 1. 新增态千问 _probe：不创建渠道
		reqNew := httptest.NewRequest(
			http.MethodPost,
			"/api/admin/channels/_probe/models/discover",
			strings.NewReader(`{"name":"千问探测","protocol":"dashscope","baseUrl":"https://open-api-create.qianwen.com","keys":["fixture-qwen-key"]}`),
		).WithContext(gateway.WithModelHTTP(t.Context(), mockClient))
		reqNew.SetPathValue("id", "_probe")
		recNew := httptest.NewRecorder()
		AdminChannelDiscoverModels(cfg).ServeHTTP(recNew, reqNew)
		if recNew.Code != http.StatusOK {
			t.Fatalf("expected 200 for qianwen _probe, got %d: %s", recNew.Code, recNew.Body.String())
		}
		var newResp struct {
			Success bool                     `json:"success"`
			Models  []DiscoveredChannelModel `json:"models"`
		}
		if err := json.Unmarshal(recNew.Body.Bytes(), &newResp); err != nil || !newResp.Success || len(newResp.Models) != 4 {
			t.Fatalf("expected 4 qianwen models, got err=%v resp=%+v", err, newResp)
		}
		var countAfterNew int
		if err := db.QueryRow(`SELECT COUNT(*) FROM "RelayChannel"`).Scan(&countAfterNew); err != nil {
			t.Fatal(err)
		}
		if countAfterNew != 0 {
			t.Fatalf("expected 0 RelayChannel rows after qianwen _probe, got %d", countAfterNew)
		}

		// 2. 编辑态千问 dryRun/probe：不回写余额快照
		initialRaw := 12.5
		initialCents := int64(125)
		ch, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
			Name:            "已有千问渠道",
			Protocol:        "dashscope",
			BaseURL:         qianwenBase,
			APIKeys:         []string{"fixture-saved-qwen-key"},
			BalanceRaw:      &initialRaw,
			BalanceCNYCents: &initialCents,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := UpsertChannelBinding(t.Context(), db, cfg.Root, ch.ID, UpsertBindingInput{
			CanonicalModelID: "qwen-image-3.0",
			UpstreamModelID:  "qwen-image-3.0",
			Modality:         "image",
		}); err != nil {
			t.Fatal(err)
		}

		reqDry := httptest.NewRequest(
			http.MethodPost,
			"/api/admin/channels/"+ch.ID+"/models/discover",
			strings.NewReader(`{"dryRun":true}`),
		).WithContext(gateway.WithModelHTTP(t.Context(), mockClient))
		reqDry.SetPathValue("id", ch.ID)
		recDry := httptest.NewRecorder()
		AdminChannelDiscoverModels(cfg).ServeHTTP(recDry, reqDry)
		if recDry.Code != http.StatusOK {
			t.Fatalf("expected 200 for qianwen dryRun discover, got %d: %s", recDry.Code, recDry.Body.String())
		}
		var dryResp struct {
			Success   bool                     `json:"success"`
			ChannelID string                   `json:"channelId"`
			Models    []DiscoveredChannelModel `json:"models"`
		}
		if err := json.Unmarshal(recDry.Body.Bytes(), &dryResp); err != nil {
			t.Fatal(err)
		}
		foundBound := false
		for _, m := range dryResp.Models {
			if m.ModelID == "qwen-image-3.0" && m.AlreadyBound {
				foundBound = true
			}
		}
		if !foundBound {
			t.Fatalf("expected qwen-image-3.0 marked alreadyBound=true, got %+v", dryResp.Models)
		}

		var storedRaw float64
		var storedCents int64
		var storedSyncAt, storedSyncErr string
		if err := db.QueryRow(`SELECT "balanceRaw", "balanceCnyCents", "balanceSyncAt", "balanceSyncError" FROM "RelayChannel" WHERE "id" = ?`, ch.ID).
			Scan(&storedRaw, &storedCents, &storedSyncAt, &storedSyncErr); err != nil {
			t.Fatal(err)
		}
		if storedRaw != initialRaw || storedCents != initialCents || storedSyncAt != "" || storedSyncErr != "" {
			t.Fatalf("expected dryRun qianwen probe not to mutate balance snapshot, got raw=%v cents=%d syncAt=%q syncErr=%q",
				storedRaw, storedCents, storedSyncAt, storedSyncErr)
		}
	})

	t.Run("edit probe reuses stored encrypted keys via channelId without mutating db and blocks cross-origin key reuse", func(t *testing.T) {
		cfg := setupRelayTestDB(t)
		db, err := database.OpenRequired(cfg.SQLiteFile())
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()

		var gotAuth string
		mockTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"saved-bound-model","owned_by":"openai"},{"id":"fresh-model","owned_by":"openai"}]}`))
		}))
		defer mockTS.Close()

		ch, err := SaveChannel(t.Context(), db, cfg, "", UpsertChannelInput{
			Name:     "已落库渠道",
			Protocol: "openai",
			BaseURL:  mockTS.URL,
			APIKeys:  []string{"fixture-stored-secret"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := UpsertChannelBinding(t.Context(), db, cfg.Root, ch.ID, UpsertBindingInput{
			CanonicalModelID: "saved-bound-model",
			UpstreamModelID:  "saved-bound-model",
			Modality:         "multimodal",
		}); err != nil {
			t.Fatal(err)
		}

		var beforeUpdatedAt string
		if err := db.QueryRow(`SELECT "updatedAt" FROM "RelayChannel" WHERE "id" = ?`, ch.ID).Scan(&beforeUpdatedAt); err != nil {
			t.Fatal(err)
		}

		req := httptest.NewRequest(
			http.MethodPost,
			"/api/admin/channels/_probe/models/discover",
			strings.NewReader(`{"channelId":"`+ch.ID+`"}`),
		).WithContext(gateway.WithModelHTTP(t.Context(), mockTS.Client()))
		req.SetPathValue("id", "_probe")
		rec := httptest.NewRecorder()
		AdminChannelDiscoverModels(cfg).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 when reusing stored keys via channelId, got %d: %s", rec.Code, rec.Body.String())
		}
		if gotAuth != "Bearer fixture-stored-secret" {
			t.Fatalf("expected stored key reused, got %q", gotAuth)
		}
		var resp struct {
			ChannelID   string                   `json:"channelId"`
			ChannelName string                   `json:"channelName"`
			Models      []DiscoveredChannelModel `json:"models"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.ChannelID != ch.ID || resp.ChannelName != "已落库渠道" || len(resp.Models) != 2 {
			t.Fatalf("unexpected edit probe response: %+v", resp)
		}
		boundMatched := false
		for _, m := range resp.Models {
			if m.ModelID == "saved-bound-model" && m.AlreadyBound {
				boundMatched = true
			}
		}
		if !boundMatched {
			t.Fatalf("expected saved-bound-model to be marked alreadyBound, got %+v", resp.Models)
		}

		var afterUpdatedAt string
		var totalRows int
		if err := db.QueryRow(`SELECT "updatedAt" FROM "RelayChannel" WHERE "id" = ?`, ch.ID).Scan(&afterUpdatedAt); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`SELECT COUNT(*) FROM "RelayChannel"`).Scan(&totalRows); err != nil {
			t.Fatal(err)
		}
		if afterUpdatedAt != beforeUpdatedAt || totalRows != 1 {
			t.Fatalf("expected db unchanged, before=%q after=%q rows=%d", beforeUpdatedAt, afterUpdatedAt, totalRows)
		}

		// 编辑态传新 keys 时优先使用新密钥，且不覆写数据库中原有加密密钥
		reqOverride := httptest.NewRequest(
			http.MethodPost,
			"/api/admin/channels/_probe/models/discover",
			strings.NewReader(`{"channelId":"`+ch.ID+`","keys":["fixture-override-key"]}`),
		).WithContext(gateway.WithModelHTTP(t.Context(), mockTS.Client()))
		reqOverride.SetPathValue("id", "_probe")
		recOverride := httptest.NewRecorder()
		AdminChannelDiscoverModels(cfg).ServeHTTP(recOverride, reqOverride)
		if recOverride.Code != http.StatusOK || gotAuth != "Bearer fixture-override-key" {
			t.Fatalf("expected override key used without persisting, code=%d auth=%q body=%s", recOverride.Code, gotAuth, recOverride.Body.String())
		}
		// 再次不传 keys 探测，确认库中仍为原加密密钥
		reqAfterOverride := httptest.NewRequest(
			http.MethodPost,
			"/api/admin/channels/_probe/models/discover",
			strings.NewReader(`{"channelId":"`+ch.ID+`"}`),
		).WithContext(gateway.WithModelHTTP(t.Context(), mockTS.Client()))
		reqAfterOverride.SetPathValue("id", "_probe")
		recAfterOverride := httptest.NewRecorder()
		AdminChannelDiscoverModels(cfg).ServeHTTP(recAfterOverride, reqAfterOverride)
		if recAfterOverride.Code != http.StatusOK || gotAuth != "Bearer fixture-stored-secret" {
			t.Fatalf("expected original stored key intact after override probe, code=%d auth=%q body=%s", recAfterOverride.Code, gotAuth, recAfterOverride.Body.String())
		}

		// POST /{existingId}/models/discover 在空请求体且非 _probe 时保持原有按 id 查库兼容
		reqLegacyPost := httptest.NewRequest(
			http.MethodPost,
			"/api/admin/channels/"+ch.ID+"/models/discover",
			nil,
		).WithContext(gateway.WithModelHTTP(t.Context(), mockTS.Client()))
		reqLegacyPost.SetPathValue("id", ch.ID)
		recLegacyPost := httptest.NewRecorder()
		AdminChannelDiscoverModels(cfg).ServeHTTP(recLegacyPost, reqLegacyPost)
		if recLegacyPost.Code != http.StatusOK || gotAuth != "Bearer fixture-stored-secret" {
			t.Fatalf("expected empty-body POST /{id}/models/discover to remain compatible, code=%d auth=%q body=%s",
				recLegacyPost.Code, gotAuth, recLegacyPost.Body.String())
		}

		// 更改不同源 baseUrl 且未传新 keys 时，不得泄漏旧密钥给新地址
		otherCalls := 0
		otherTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			otherCalls++
			w.WriteHeader(http.StatusOK)
		}))
		defer otherTS.Close()

		reqCross := httptest.NewRequest(
			http.MethodPost,
			"/api/admin/channels/_probe/models/discover",
			strings.NewReader(`{"channelId":"`+ch.ID+`","baseUrl":"`+otherTS.URL+`"}`),
		).WithContext(gateway.WithModelHTTP(t.Context(), otherTS.Client()))
		reqCross.SetPathValue("id", "_probe")
		recCross := httptest.NewRecorder()
		AdminChannelDiscoverModels(cfg).ServeHTTP(recCross, reqCross)
		if recCross.Code != http.StatusBadRequest || otherCalls != 0 {
			t.Fatalf("expected 400 and 0 upstream calls on cross-origin key reuse attempt, got code=%d calls=%d body=%s",
				recCross.Code, otherCalls, recCross.Body.String())
		}

		// 编辑态将已有 OpenAI 渠道覆写为 protocol="minimax_h3" 且不传新 keys 时，
		// 不得将原渠道加密密钥跨源发送到 MINIMAX_H3_SELFHOST_URL
		selfHostCalls := 0
		selfHostTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			selfHostCalls++
			w.WriteHeader(http.StatusOK)
		}))
		defer selfHostTS.Close()
		t.Setenv("MINIMAX_H3_SELFHOST_URL", selfHostTS.URL)

		reqH3Override := httptest.NewRequest(
			http.MethodPost,
			"/api/admin/channels/_probe/models/discover",
			strings.NewReader(`{"channelId":"`+ch.ID+`","protocol":"minimax_h3"}`),
		).WithContext(gateway.WithModelHTTP(t.Context(), selfHostTS.Client()))
		reqH3Override.SetPathValue("id", "_probe")
		recH3Override := httptest.NewRecorder()
		AdminChannelDiscoverModels(cfg).ServeHTTP(recH3Override, reqH3Override)
		if recH3Override.Code != http.StatusBadRequest || selfHostCalls != 0 {
			t.Fatalf("expected 400 and 0 selfhost calls when overriding non-h3 channel to minimax_h3 without keys, got code=%d calls=%d body=%s",
				recH3Override.Code, selfHostCalls, recH3Override.Body.String())
		}
	})

	t.Run("missing baseUrl or keys or unsafe production url returns 400 with chinese error", func(t *testing.T) {
		cfg := setupRelayTestDB(t)

		cases := []struct {
			name       string
			production bool
			body       string
			wantStatus int
			wantMsg    string
		}{
			{
				name:       "missing baseUrl",
				body:       `{"protocol":"openai","keys":["fixture-probe-key"]}`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "Base URL",
			},
			{
				name:       "missing keys",
				body:       `{"protocol":"openai","baseUrl":"https://api.example.test"}`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "API Key",
			},
			{
				name:       "blank keys only",
				body:       `{"protocol":"openai","baseUrl":"https://api.example.test","keys":["   ",""]}`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "API Key",
			},
			{
				name:       "invalid scheme",
				body:       `{"protocol":"openai","baseUrl":"file:///etc/passwd","keys":["fixture-probe-key"]}`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "Base URL",
			},
			{
				name:       "missing hostname",
				body:       `{"protocol":"openai","baseUrl":"https://:443","keys":["fixture-probe-key"]}`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "Base URL",
			},
			{
				name:       "invalid port",
				body:       `{"protocol":"openai","baseUrl":"https://api.example.test:99999","keys":["fixture-probe-key"]}`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "端口无效",
			},
			{
				name:       "query string rejected",
				body:       `{"protocol":"openai","baseUrl":"https://api.example.test/v1?token=1","keys":["fixture-probe-key"]}`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "查询参数",
			},
			{
				name:       "fragment rejected",
				body:       `{"protocol":"openai","baseUrl":"https://api.example.test/v1#section","keys":["fixture-probe-key"]}`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "锚点片段",
			},
			{
				name:       "production rejects loopback http url",
				production: true,
				body:       `{"protocol":"openai","baseUrl":"http://127.0.0.1:8080","keys":["fixture-probe-key"]}`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "公网安全 HTTPS",
			},
			{
				name:       "invalid json body",
				body:       `{bad-json`,
				wantStatus: http.StatusBadRequest,
				wantMsg:    "格式不正确",
			},
			{
				name:       "nonexistent channelId",
				body:       `{"channelId":"chn_does_not_exist"}`,
				wantStatus: http.StatusNotFound,
				wantMsg:    "未找到指定算力渠道",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				runCfg := cfg
				if tc.production {
					runCfg.NodeEnv = "production"
				}
				req := httptest.NewRequest(http.MethodPost, "/api/admin/channels/_probe/models/discover", strings.NewReader(tc.body))
				req.SetPathValue("id", "_probe")
				rec := httptest.NewRecorder()
				AdminChannelDiscoverModels(runCfg).ServeHTTP(rec, req)
				if rec.Code != tc.wantStatus {
					t.Fatalf("expected status %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
				}
				var errResp struct {
					Success bool   `json:"success"`
					Error   string `json:"error"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
					t.Fatalf("invalid json error body: %v", err)
				}
				if errResp.Success || !strings.Contains(errResp.Error, tc.wantMsg) {
					t.Fatalf("expected error containing %q, got %+v", tc.wantMsg, errResp)
				}
			})
		}
	})
}
