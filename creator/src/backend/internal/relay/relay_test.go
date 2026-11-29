package relay

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestResponsesBindingProbeRequiresCompletedOutput(t *testing.T) {
	for _, status := range []string{"completed", "incomplete"} {
		t.Run(status, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/compat/responses" || r.Header.Get("Authorization") != "Bearer binding-key" {
					t.Errorf("wrong binding target: %s", r.URL.Path)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["model"] != "bound-model" || body["input"] == nil {
					t.Errorf("wrong Responses request: %#v, %v", body, err)
				}
				fmt.Fprintf(w, `{"status":%q,"output_text":"PONG"}`, status)
			}))
			defer upstream.Close()
			err := runModalProbe(t.Context(), upstream.Client(), upstream.URL, "binding-key", "openai-responses",
				ChannelModelBinding{Modality: "multimodal", UpstreamModelID: "bound-model", EndpointOverride: "/compat/chat/completions"})
			if calls.Load() != 1 || (err == nil) != (status == "completed") {
				t.Fatalf("status=%s, calls=%d, error=%v", status, calls.Load(), err)
			}
		})
	}
}

func setupRelayTestDB(t *testing.T) config.Config {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "relay.db")
	t.Setenv("AZHUO_DATA_DIR", filepath.Dir(dbPath))
	if err := migrate.Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	return config.Config{
		Root:           root,
		DatabaseURL:    "file:" + dbPath,
		DatabasePath:   dbPath,
		AccessToken:    "test-access-token",
		RelaySecretKey: "test-relay-master-secret-key-for-unit-tests",
		AdminUsername:  "jinzhuo",
	}
}

func seedTestUser(t *testing.T, cfg config.Config, email string) string {
	t.Helper()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	uid, err := auth.NewID("usr")
	if err != nil {
		t.Fatal(err)
	}
	ts := nowTS()
	if _, err := db.ExecContext(context.Background(), `
		INSERT INTO "User" ("id", "email", "nickname", "passwordHash", "status", "activeKeyId", "workspaceId", "lastActiveAt", "createdAt", "updatedAt")
		VALUES (?, ?, '创作者', 'hash', 'active', '', 'ws-test', ?, ?, ?)
	`, uid, email, ts, ts, ts); err != nil {
		t.Fatal(err)
	}
	return uid
}

func TestMultiCurrencyFXAndDualTrackCost(t *testing.T) {
	// 1. USD 渠道：$0.04 × 7.25 × 0.55 = ¥0.1595 => 159500 微元
	usdFX := relaydomain.ChannelFX{BillingCurrency: "USD", QuotaPerUSD: 500_000, CostFactor: 0.55}
	gotUSD := relaydomain.ConvertAmountToCNYMicros(0.04, "USD", usdFX, 7.25)
	if gotUSD != 159500 {
		t.Fatalf("expected 159500 micros for $0.04*7.25*0.55, got %d", gotUSD)
	}

	// 2. QUOTA 渠道：250000 / 500000 * 7.25 * 0.80 = $0.5 * 7.25 * 0.80 = ¥2.90 => 2900000 微元
	quotaFX := relaydomain.ChannelFX{BillingCurrency: "QUOTA", QuotaPerUSD: 500_000, CostFactor: 0.80}
	gotQuota := relaydomain.ConvertAmountToCNYMicros(250_000, "", quotaFX, 7.25)
	if gotQuota != 2_900_000 {
		t.Fatalf("expected 2900000 micros for 250000 quota, got %d", gotQuota)
	}

	// 3. 渠道自定义汇率覆盖全局汇率：CNY 渠道保持 ¥1.20，USD 走 customFxRate = 7.50
	customFX := relaydomain.ChannelFX{BillingCurrency: "USD", CustomFXRate: 7.50, CostFactor: 1.0}
	gotCustom := relaydomain.ConvertAmountToCNYMicros(2.0, "USD", customFX, 7.25)
	if gotCustom != 15_000_000 {
		t.Fatalf("expected 15000000 micros with custom FX 7.50, got %d", gotCustom)
	}

	// 4. 轨道 A：提取 usage.cost_usd
	rawCost, rawCur := relaydomain.ExtractUpstreamCost(map[string]any{
		"usage": map[string]any{
			"prompt_tokens":     1000,
			"completion_tokens": 500,
			"cost_usd":          0.02,
		},
	})
	if rawCur != "USD" || rawCost != 0.02 {
		t.Fatalf("expected ExtractUpstreamCost (0.02, USD), got (%v, %q)", rawCost, rawCur)
	}
	costA, srcA, _, _ := relaydomain.ComputeActualCostCNYMicrosWithOut(rawCost, rawCur, relaydomain.ChannelFX{BillingCurrency: "USD", CostFactor: 0.5}, 7.25, "", 0, 0, relaydomain.ModelPrice{}, 1, 1000, 500)
	if srcA != "upstream_receipt" || costA != 72500 {
		t.Fatalf("expected upstream_receipt 72500, got (%q, %d)", srcA, costA)
	}

	// 5. 轨道 B：无上游回执时按实际用量 × 渠道/官方单价折算
	tokenPrice := relaydomain.ModelPrice{
		ModelID:              "deepseek-chat",
		Modality:             "multimodal",
		Billing:              "token",
		Unit:                 "million_tokens",
		OfficialCostCurrency: "CNY",
		OfficialCostMicros:   4_000_000, // ¥4 / 1M tokens
		PriceInMicros:        5 * relaydomain.MicrosPerPoint,
		PriceOutMicros:       12 * relaydomain.MicrosPerPoint,
	}
	costB, srcB, _, _ := relaydomain.ComputeActualCostCNYMicrosWithOut(0, "", relaydomain.ChannelFX{BillingCurrency: "CNY", CostFactor: 0.5}, 7.25, "", 0, 0, tokenPrice, 1, 500_000, 500_000)
	if srcB != "calculated_by_usage" || costB != 2_000_000 {
		t.Fatalf("expected calculated_by_usage 2000000, got (%q, %d)", srcB, costB)
	}
}

func TestKeyLifecycleAntiChurnAndAdminMigration(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	userA := seedTestUser(t, cfg, "alice@beike.test")
	userB := seedTestUser(t, cfg, "bob@beike.test")

	// 管理员签发第 1 把 Key：100 积分（¥1 = 10 积分，实收 90 元 = 9000 分，九折优惠）
	k1Rec, k1Raw, warn, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{
		Points:        100,
		PaidCents:     9000,
		AssignedEmail: "alice@beike.test",
		Note:          "测试首充",
	})
	if err != nil {
		t.Fatalf("CreatePlatformKey failed: %v", err)
	}
	if !strings.HasPrefix(k1Raw, "sk-"+"bk-") || warn != "" {
		t.Fatalf("unexpected key prefix %q or warning %q", k1Raw, warn)
	}

	// 签发第 2 把 Key：10 积分
	_, k2Raw, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{
		Points:    10,
		PaidCents: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1) 非指定邮箱用户试图抢绑 -> 被拒绝
	if _, err := BindUserKey(ctx, db, userB, "bob@beike.test", k1Raw); err == nil {
		t.Fatal("expected email restriction failure when Bob binds Alice's key")
	}

	// 2) Alice 成功绑定 k1
	bound, err := BindUserKey(ctx, db, userA, "alice@beike.test", k1Raw)
	if err != nil {
		t.Fatalf("Alice bind k1 failed: %v", err)
	}
	if bound.BoundUserID != userA || bound.PointsAvailable != 100 {
		t.Fatalf("unexpected bound record: %+v", bound)
	}

	// 3) 一对一锁定：Bob 即使持有明文也无法绑定已被 Alice 绑定的 Key
	if _, err := BindUserKey(ctx, db, userB, "bob@beike.test", k1Raw); err == nil {
		t.Fatal("expected error when Bob tries to steal already-bound key")
	}

	// 4) 防套利规则：Alice 当前 Key 仍有 100 积分余额，用户端试图通过 HTTP 接口自行更换 k2 -> 必须返回 409
	req := httptest.NewRequest(http.MethodPost, "/api/relay/keys/bind", strings.NewReader(`{"key":"`+k2Raw+`"}`))
	req = req.WithContext(httpx.WithUserID(req.Context(), userA))
	rr := httptest.NewRecorder()
	UserBindKey(cfg).ServeHTTP(rr, req)
	if rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when switching non-empty key, got %d body=%s", rr.Code, rr.Body.String())
	}

	// 5) 管理员追加积分 50 点，实收 4500 分 -> 总额 150 积分、实收 13500 分
	topupRec, _, err := TopupPlatformKey(ctx, db, k1Rec.ID, 50, 4500, "续费追加")
	if err != nil {
		t.Fatalf("TopupPlatformKey failed: %v", err)
	}
	if topupRec.MicrosTotal != 150*relaydomain.MicrosPerPoint || topupRec.PaidCents != 13500 {
		t.Fatalf("unexpected topup record: %+v", topupRec)
	}

	// 6) 模拟已消费 30 积分后管理员作废换发并迁移剩余 120 积分与按比例 10800 分实收
	if _, err := db.ExecContext(ctx, `UPDATE "PlatformKey" SET "microsUsed" = ? WHERE "id" = ?`, 30*relaydomain.MicrosPerPoint, k1Rec.ID); err != nil {
		t.Fatal(err)
	}
	newRec, newRaw, migratedMicros, err := ReplaceAndMigrateKey(ctx, db, k1Rec.ID, "Key 泄露换发")
	if err != nil {
		t.Fatalf("ReplaceAndMigrateKey failed: %v", err)
	}
	if migratedMicros != 120*relaydomain.MicrosPerPoint || newRec.PaidCents != 10800 || newRec.BoundUserID != userA {
		t.Fatalf("unexpected migrated key: micros=%d newRec=%+v", migratedMicros, newRec)
	}
	if newRaw == k1Raw {
		t.Fatal("expected new raw key after replace")
	}

	// 确认旧 Key 状态变为 revoked 且 User.activeKeyId 已切换至 newRec.ID
	oldRec, err := GetPlatformKeyByID(ctx, db, k1Rec.ID)
	if err != nil || oldRec.Status != "revoked" {
		t.Fatalf("expected old key revoked, got status=%q err=%v", oldRec.Status, err)
	}
	var activeKeyID string
	_ = db.QueryRowContext(ctx, `SELECT "activeKeyId" FROM "User" WHERE "id" = ?`, userA).Scan(&activeKeyID)
	if activeKeyID != newRec.ID {
		t.Fatalf("expected user activeKeyId=%q, got %q", newRec.ID, activeKeyID)
	}

	// 7) 余额清零后允许用户绑定新 Key k2
	if _, err := db.ExecContext(ctx, `UPDATE "PlatformKey" SET "microsUsed" = "microsTotal" WHERE "id" = ?`, newRec.ID); err != nil {
		t.Fatal(err)
	}
	bound2, err := BindUserKey(ctx, db, userA, "alice@beike.test", k2Raw)
	if err != nil {
		t.Fatalf("expected Alice can bind new key after balance depleted, got %v", err)
	}
	if bound2.BoundUserID != userA || bound2.PointsAvailable != 10 {
		t.Fatalf("unexpected bound2: %+v", bound2)
	}
}

func TestChannelVerifyLossGuardStrategyPinAndSettle(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// 启动模拟上游服务，响应 /v1/chat/completions 与 /v1/models
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/v1/chat/completions"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"chat-1","choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":100,"completion_tokens":50}}`))
		case strings.HasSuffix(r.URL.Path, "/v1/models"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"nano-banana-2.1"},{"id":"nano-banana-2.1-upstream"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}
	userID := seedTestUser(t, cfg, "creator@beike.test")
	_, rawKey, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{
		Points:    20,
		PaidCents: 2000, // ¥20 = 20 积分 => 每积分确认收入 ¥1.00 = 100 分
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BindUserKey(ctx, db, userID, "creator@beike.test", rawKey); err != nil {
		t.Fatal(err)
	}

	// 设置一个统一售价：gemini-nano-banana-2.1（别名 nano-banana-2.1）售价 2 积分（= ¥0.20 = 200000 微元人民币）
	if _, err := db.ExecContext(ctx, `
		UPDATE "ModelPrice"
		SET "officialCostCurrency" = 'CNY', "officialCostMicros" = 100000, "priceMicros" = ?
		WHERE "modelId" = 'gemini-nano-banana-2.1'
	`, 2*relaydomain.MicrosPerPoint); err != nil {
		t.Fatal(err)
	}

	// 创建渠道 A（亏损渠道：单张成本 0.30 CNY > 售价 ¥0.20）
	chLoss, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "亏损渠道A",
		Protocol:        "openai",
		BillingCurrency: "CNY",
		BaseURL:         srv.URL,
		APIKeys:         []string{"upstream-key-loss"},
		CostFactor:      1.0,
		Priority:        200, // 故意给更高优先级
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	bindLoss, err := UpsertChannelBinding(ctx, db, cfg.Root, chLoss.ID, UpsertBindingInput{
		CanonicalModelID:       "nano-banana-2.1",
		UpstreamModelID:        "nano-banana-2.1",
		Modality:               "image",
		UnitCostCurrency:       "CNY",
		UnitCostOverrideMicros: 300_000, // ¥0.30 > 售价 ¥0.20 -> IsLoss = true
		VerifiedStatus:         "unverified",
	})
	if err != nil {
		t.Fatal(err)
	}
	verifiedLoss, err := VerifyChannelBinding(ctx, db, cfg, srv.Client(), chLoss.ID, bindLoss.ID)
	if err != nil || verifiedLoss.VerifiedStatus != "passed" {
		t.Fatalf("expected image verify passed via /v1/models, got status=%q err=%v", verifiedLoss.VerifiedStatus, err)
	}

	// 若目前只有亏损渠道，ResolveRoute 必须拦截且绝不扣积分
	_, err = ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID:       userID,
		Modality:     "image",
		RawModel:     "nano-banana-2.1",
		SubmissionID: "sub-loss-only",
	})
	var routeErr *RouteError
	if !errors.As(err, &routeErr) || routeErr.Code != "NO_HEALTHY_CHANNEL" {
		t.Fatalf("expected NO_HEALTHY_CHANNEL when only loss channel exists, got %v", err)
	}

	// 创建渠道 B（低成本渠道：USD 渠道 $0.02 * 7.25 * 0.50 = ¥0.0725）& 渠道 C（中等成本 ¥0.12）
	chCheap, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "优质低价渠道B",
		Protocol:        "openai",
		BillingCurrency: "USD",
		BaseURL:         srv.URL,
		APIKeys:         []string{"upstream-key-b1", "upstream-key-b2"},
		CostFactor:      0.5,
		Priority:        50,
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	bindCheap, err := UpsertChannelBinding(ctx, db, cfg.Root, chCheap.ID, UpsertBindingInput{
		CanonicalModelID:       "nano-banana-2.1",
		UpstreamModelID:        "nano-banana-2.1-upstream",
		Modality:               "image",
		UnitCostCurrency:       "USD",
		UnitCostOverrideMicros: 20_000, // $0.02
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyChannelBinding(ctx, db, cfg, srv.Client(), chCheap.ID, bindCheap.ID); err != nil {
		t.Fatal(err)
	}

	// 同时测试 multimodal chat 真实探活
	chChat, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "对话渠道C",
		Protocol:        "openai",
		BillingCurrency: "CNY",
		BaseURL:         srv.URL,
		APIKeys:         []string{"upstream-key-chat"},
		CostFactor:      1.0,
		Priority:        100,
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	bindChat, err := UpsertChannelBinding(ctx, db, cfg.Root, chChat.ID, UpsertBindingInput{
		CanonicalModelID: "deepseek-chat",
		UpstreamModelID:  "deepseek-chat",
		Modality:         "multimodal",
	})
	if err != nil {
		t.Fatal(err)
	}
	verifiedChat, err := VerifyChannelBinding(ctx, db, cfg, srv.Client(), chChat.ID, bindChat.ID)
	if err != nil || verifiedChat.VerifiedStatus != "passed" {
		t.Fatalf("expected chat probe passed, got %q err=%v", verifiedChat.VerifiedStatus, err)
	}

	// BuildPricingMatrix 检查：默认加权(weighted+cost_first)模式下，chCheap 为主渠道(100%)、chLoss 被标记为单渠道亏损，状态为 partial_risk
	_, matrix, err := BuildPricingMatrix(ctx, db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	foundBanana := false
	for _, item := range matrix {
		if item.ModelID == "gemini-nano-banana-2.1" {
			foundBanana = true
			if item.Status != "partial_risk" || item.LossChannelCount != 1 || item.HealthyChannelCount != 1 || item.WorstMarginPct >= 0 || item.SuggestedPoints != 2 {
				t.Fatalf("expected gemini-nano-banana-2.1 matrix item in partial_risk with weighted suggestedPoints=2, got %+v", item)
			}
		}
	}
	if !foundBanana {
		t.Fatal("expected gemini-nano-banana-2.1 in pricing matrix")
	}

	// 切换为 worst(最贵渠道保底) 时，矩阵应立即判为 loss 且建议整数积分 > 2
	if _, err := db.ExecContext(ctx, `UPDATE "PricingSetting" SET "costAveragingMode" = 'worst' WHERE "id" = 1`); err != nil {
		t.Fatal(err)
	}
	_, worstMatrix, err := BuildPricingMatrix(ctx, db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range worstMatrix {
		if item.ModelID == "gemini-nano-banana-2.1" {
			if item.Status != "loss" || item.SuggestedPoints <= 2.0 {
				t.Fatalf("expected worst mode gemini-nano-banana-2.1 in loss with suggestedPoints > 2, got %+v", item)
			}
		}
	}
	_, _ = db.ExecContext(ctx, `UPDATE "PricingSetting" SET "costAveragingMode" = 'weighted' WHERE "id" = 1`)

	// 正常调度应自动跳过亏损渠道 A 并选中渠道 B，且使用上游映射名 nano-banana-2.1-upstream
	route, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID:         userID,
		Modality:       "image",
		RawModel:       "nano-banana-2.1",
		SubmissionID:   "sub-ok-1",
		EstimatedUnits: 1,
	})
	if err != nil {
		t.Fatalf("ResolveRoute failed: %v", err)
	}
	if route.ChannelID != chCheap.ID || route.UpstreamModel != "nano-banana-2.1-upstream" || route.ReservedMicros != 2*relaydomain.MicrosPerPoint {
		t.Fatalf("unexpected resolved route: %+v", route)
	}

	// Pin 异步任务并通过 upstreamTaskId 精准找回同一渠道与 Key
	if err := PinAsyncTask(ctx, cfg, route, "upstream-task-999", "endpoint=query"); err != nil {
		t.Fatal(err)
	}
	pinned, ok := ResolvePinnedRoute(httpx.WithUserID(ctx, userID), cfg, "", "upstream-task-999")
	if !ok || pinned.ChannelID != chCheap.ID || pinned.APIKey != route.APIKey || pinned.PinnedQuery != "endpoint=query" {
		t.Fatalf("expected ResolvePinnedRoute match, got ok=%v pinned=%+v", ok, pinned)
	}

	// SettleCall 正常结算（含幂等重复调用验证）
	err = SettleCall(ctx, cfg, route, relaydomain.Settlement{
		Success:         true,
		RawUpstreamCost: 0.02,
		RawCurrency:     "USD",
		ActualUnits:     1,
		LatencyMs:       320,
	})
	if err != nil {
		t.Fatalf("SettleCall failed: %v", err)
	}
	// 第二次调用 SettleCall 必须幂等不再扣费
	if err := SettleCall(ctx, cfg, route, relaydomain.Settlement{Success: true, ActualUnits: 1}); err != nil {
		t.Fatal(err)
	}

	// 校验 PlatformKey 扣费、RelayLog 确认收入与折算人民币成本
	var usedMicros, reservedMicros int64
	_ = db.QueryRowContext(ctx, `SELECT "microsUsed", "microsReserved" FROM "PlatformKey" WHERE "id" = ?`, route.KeyID).Scan(&usedMicros, &reservedMicros)
	if usedMicros != 2*relaydomain.MicrosPerPoint || reservedMicros != 0 {
		t.Fatalf("expected used=2000000 reserved=0, got used=%d reserved=%d", usedMicros, reservedMicros)
	}
	var revCNY, costCNY int64
	var costSource string
	_ = db.QueryRowContext(ctx, `
		SELECT "revenueCnyMicros", "costCnyMicros", "costSource"
		FROM "RelayLog" WHERE "channelId" = ? ORDER BY "createdAt" DESC LIMIT 1
	`, chCheap.ID).Scan(&revCNY, &costCNY, &costSource)
	// $0.02 * 7.25 * 0.5 = ¥0.0725 = 72500 微元；2积分 * (¥20 / 20积分) = ¥2.00 = 2000000 微元
	if costSource != "upstream_receipt" || costCNY != 72500 || revCNY != 2_000_000 {
		t.Fatalf("unexpected RelayLog settlement: src=%q cost=%d rev=%d", costSource, costCNY, revCNY)
	}

	// 失败退款验证
	routeFail, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID:         userID,
		Modality:       "image",
		RawModel:       "nano-banana-2.1",
		SubmissionID:   "sub-fail-1",
		EstimatedUnits: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := SettleCall(ctx, cfg, routeFail, relaydomain.Settlement{Success: false, ErrorMessage: "upstream 502", LatencyMs: 500}); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRowContext(ctx, `SELECT "microsUsed", "microsReserved" FROM "PlatformKey" WHERE "id" = ?`, route.KeyID).Scan(&usedMicros, &reservedMicros)
	if usedMicros != 2*relaydomain.MicrosPerPoint || reservedMicros != 0 {
		t.Fatalf("expected full refund keeping used=2000000 reserved=0, got used=%d reserved=%d", usedMicros, reservedMicros)
	}

	// 校验绝不回退环境变量 .env Key
	t.Setenv("AI_DRAWING_API_KEY", "env-should-never-be-used")
	t.Setenv("AI_API_KEY", "env-should-never-be-used")
	_, envErr := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		Modality: "image",
		RawModel: "nano-banana-2.1",
	})
	if envErr == nil {
		t.Fatal("expected error when neither user session nor BYOK key is provided even if env vars exist")
	}

	// BYOK 显式请求头直接放行
	byokRoute, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		Modality:      "image",
		RawModel:      "nano-banana-2.1",
		CustomBaseURL: srv.URL,
		CustomAPIKey:  "custom-byok-secret",
	})
	if err != nil || byokRoute.Mode != "byok" || byokRoute.APIKey != "custom-byok-secret" {
		t.Fatalf("expected BYOK route, got route=%+v err=%v", byokRoute, err)
	}
}

func TestAutoRaiseOnlyRaisesUpward(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}
	ch, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "高成本渠道",
		Protocol:        "openai",
		BillingCurrency: "CNY",
		BaseURL:         "https://upstream.example.com",
		APIKeys:         []string{"k-high"},
		CostFactor:      1.0,
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	// gemini-nano-banana-2.1 官方/渠道成本设为 ¥0.28（最低 30% 毛利 => ¥0.40 => 4.00 积分）
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID:       "nano-banana-2.1",
		UpstreamModelID:        "nano-banana-2.1",
		Modality:               "image",
		UnitCostCurrency:       "CNY",
		UnitCostOverrideMicros: 280_000,
		VerifiedStatus:         "passed",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE "ModelPrice" SET "priceMicros" = ? WHERE "modelId" = 'gemini-nano-banana-2.1'`, 2*relaydomain.MicrosPerPoint); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/admin/pricing/auto-raise", strings.NewReader(`{"modelIds":["gemini-nano-banana-2.1"]}`))
	rr := httptest.NewRecorder()
	AdminPricingAutoRaise(cfg).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from auto-raise, got %d body=%s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Success      bool `json:"success"`
		UpdatedCount int  `json:"updatedCount"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil || !resp.Success || resp.UpdatedCount < 1 {
		t.Fatalf("unexpected auto-raise response: %s", rr.Body.String())
	}
	var newPriceMicros int64
	_ = db.QueryRowContext(ctx, `SELECT "priceMicros" FROM "ModelPrice" WHERE "modelId" = 'gemini-nano-banana-2.1'`).Scan(&newPriceMicros)
	if newPriceMicros != 4*relaydomain.MicrosPerPoint {
		t.Fatalf("expected gemini-nano-banana-2.1 auto-raised to 4.00 points (4000000 micros), got %d", newPriceMicros)
	}

	// 若当前价格设为更高（10 积分），再次调用 auto-raise 绝对不允许降价
	if _, err := db.ExecContext(ctx, `UPDATE "ModelPrice" SET "priceMicros" = ? WHERE "modelId" = 'gemini-nano-banana-2.1'`, 10*relaydomain.MicrosPerPoint); err != nil {
		t.Fatal(err)
	}
	req2 := httptest.NewRequest(http.MethodPost, "/api/admin/pricing/auto-raise", strings.NewReader(`{"modelIds":["gemini-nano-banana-2.1"]}`))
	rr2 := httptest.NewRecorder()
	AdminPricingAutoRaise(cfg).ServeHTTP(rr2, req2)
	_ = db.QueryRowContext(ctx, `SELECT "priceMicros" FROM "ModelPrice" WHERE "modelId" = 'gemini-nano-banana-2.1'`).Scan(&newPriceMicros)
	if newPriceMicros != 10*relaydomain.MicrosPerPoint {
		t.Fatalf("expected upward-only auto-raise to preserve 10 points, got %d", newPriceMicros)
	}
}

func TestChannelBalanceDeductionAndAdminReservationLogs(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}
	uid := seedTestUser(t, cfg, "trace@beike.test")
	_, rawKey, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{
		Points:        50,
		PaidCents:     500,
		AssignedEmail: "trace@beike.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BindUserKey(ctx, db, uid, "trace@beike.test", rawKey); err != nil {
		t.Fatal(err)
	}

	initialCents := int64(1000)
	ch, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "余额追踪渠道",
		Protocol:        "openai",
		BillingCurrency: "CNY",
		BaseURL:         "https://example.com",
		APIKeys:         []string{"k-balance"},
		CostFactor:      1.0,
		BalanceCNYCents: &initialCents, // 初始余额 ¥10.00
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID: "nano-banana-2.1",
		UpstreamModelID:  "nano-banana-2.1",
		Modality:         "image",
		VerifiedStatus:   "passed",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 发起并结算一次（上游实际成本 ¥0.50 = 50 分），渠道余额应自动扣减为 950 分
	route1, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID:         uid,
		Modality:       "image",
		RawModel:       "nano-banana-2.1",
		SubmissionID:   "sub-bal-1",
		EstimatedUnits: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := SettleCall(ctx, cfg, route1, relaydomain.Settlement{
		Success:         true,
		RawUpstreamCost: 0.50,
		RawCurrency:     "CNY",
		ActualUnits:     1,
		LatencyMs:       320,
	}); err != nil {
		t.Fatal(err)
	}
	var balCents int64
	_ = db.QueryRowContext(ctx, `SELECT "balanceCnyCents" FROM "RelayChannel" WHERE "id" = ?`, ch.ID).Scan(&balCents)
	if balCents != 950 {
		t.Fatalf("expected channel balanceCnyCents to be auto-deducted to 950, got %d", balCents)
	}

	// 2. 再发起一笔未完成结算的预扣（停留在 reserved），验证 AdminLogsList 能查到该冻结订单并支持管理员人工核退
	route2, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID:         uid,
		Modality:       "image",
		RawModel:       "nano-banana-2.1",
		SubmissionID:   "sub-freeze-1",
		EstimatedUnits: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = PinAsyncTask(ctx, cfg, route2, "up_task_freeze_99", "/v1/tasks/up_task_freeze_99")

	logReq := httptest.NewRequest(http.MethodGet, "/api/admin/logs?status=reserved", nil)
	logRR := httptest.NewRecorder()
	AdminLogsList(cfg).ServeHTTP(logRR, logReq)
	if logRR.Code != http.StatusOK {
		t.Fatalf("expected 200 from AdminLogsList, got %d body=%s", logRR.Code, logRR.Body.String())
	}
	var logResp struct {
		Success bool `json:"success"`
		Logs    []struct {
			RecordType     string  `json:"recordType"`
			ReservationID  string  `json:"reservationId"`
			UpstreamTaskID string  `json:"upstreamTaskId"`
			Status         string  `json:"status"`
			ReservedPoints float64 `json:"reservedPoints"`
		} `json:"logs"`
	}
	if err := json.Unmarshal(logRR.Body.Bytes(), &logResp); err != nil || !logResp.Success || len(logResp.Logs) != 1 {
		t.Fatalf("expected 1 reserved row in AdminLogsList, got %s", logRR.Body.String())
	}
	if logResp.Logs[0].RecordType != "reservation" || logResp.Logs[0].UpstreamTaskID != "up_task_freeze_99" {
		t.Fatalf("unexpected reserved log payload: %+v", logResp.Logs[0])
	}

	// 3. 管理员手动退回超时预扣订单
	refundReq := httptest.NewRequest(http.MethodPost, "/api/admin/logs/reservations/"+route2.ReservationID+"/refund", nil)
	refundReq.SetPathValue("id", route2.ReservationID)
	refundRR := httptest.NewRecorder()
	AdminReservationRefund(cfg).ServeHTTP(refundRR, refundReq)
	if refundRR.Code != http.StatusOK {
		t.Fatalf("expected 200 from AdminReservationRefund, got %d body=%s", refundRR.Code, refundRR.Body.String())
	}

	var reservedAfter int64
	_ = db.QueryRowContext(ctx, `SELECT "microsReserved" FROM "PlatformKey" WHERE "id" = ?`, route2.KeyID).Scan(&reservedAfter)
	if reservedAfter != 0 {
		t.Fatalf("expected PlatformKey microsReserved=0 after admin refund, got %d", reservedAfter)
	}
}

func TestResolvePinnedRoutePreservesBindingProtocolAndEndpointOverride(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}
	ch, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "Comfly-Fal",
		Protocol:        "openai",
		BillingCurrency: "CNY",
		BaseURL:         "https://ai.comfly.org",
		APIKeys:         []string{"sk-fal-pin-test"},
		CostFactor:      1.0,
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID: "kling-4.0",
		UpstreamModelID:  "kling-v4-upstream",
		Modality:         "video",
		ProtocolOverride: "fal",
		EndpointOverride: "/fal/custom/kling-v4",
		VerifiedStatus:   "passed",
	}); err != nil {
		t.Fatal(err)
	}
	uid := seedTestUser(t, cfg, "pin-route@test.local")
	_, rawKey, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{
		Points:        100,
		PaidCents:     1000,
		AssignedEmail: "pin-route@test.local",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BindUserKey(ctx, db, uid, "pin-route@test.local", rawKey); err != nil {
		t.Fatal(err)
	}

	route, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID:         uid,
		Modality:       "video",
		RawModel:       "kling-4.0",
		SubmissionID:   "sub-pin-override-1",
		EstimatedUnits: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := PinAsyncTask(ctx, cfg, route, "up-kling-1", "https://ai.comfly.org/fal/kling/v4/requests/{taskId}"); err != nil {
		t.Fatal(err)
	}
	pinned, ok := ResolvePinnedRoute(httpx.WithUserID(ctx, uid), cfg, "", "up-kling-1")
	if !ok {
		t.Fatal("expected pinned route to resolve")
	}
	if pinned.Protocol != "fal" || pinned.EndpointOverride != "/fal/custom/kling-v4" || pinned.CanonicalModel != "kling-4.0" || pinned.UpstreamModel != "kling-v4-upstream" || pinned.Modality != "video" {
		t.Fatalf("unexpected pinned route metadata: %+v", pinned)
	}
}

func TestVerifyChannelBindingUsesMaxCompletionTokensForReasoningGPT(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var seen map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"id":"chatcmpl-1","choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()

	ch, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "OpenAI-Probe",
		Protocol:        "openai",
		BillingCurrency: "USD",
		BaseURL:         srv.URL,
		APIKeys:         []string{"sk-probe-test"},
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6-luna",
		UpstreamModelID:  "gpt-6-luna",
		Modality:         "multimodal",
	})
	if err != nil {
		t.Fatal(err)
	}
	verified, err := VerifyChannelBinding(ctx, db, cfg, srv.Client(), ch.ID, b.ID)
	if err != nil {
		t.Fatalf("VerifyChannelBinding failed: %v", err)
	}
	if verified.VerifiedStatus != "passed" {
		t.Fatalf("expected passed, got %s", verified.VerifiedStatus)
	}
	if seen["max_tokens"] != nil || seen["max_completion_tokens"] != float64(256) {
		t.Fatalf("expected max_completion_tokens=256 without max_tokens, got %#v", seen)
	}
}

func TestVerifyChannelBindingsBatchDeduplicatesMediaAndProbesChat(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var modelsCalls, chatCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			modelsCalls.Add(1)
			_, _ = w.Write([]byte(`{"data":[{"id":"gpt-image-2"},{"id":"sora-2"}]}`))
		case "/v1/chat/completions":
			chatCalls.Add(1)
			_, _ = w.Write([]byte(`{"id":"chat-1","choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	ch, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "Batch-Probe",
		Protocol:        "openai",
		BillingCurrency: "CNY",
		BaseURL:         srv.URL,
		APIKeys:         []string{"sk-batch-test"},
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []UpsertBindingInput{
		{CanonicalModelID: "gpt-image-2", UpstreamModelID: "gpt-image-2", Modality: "image"},
		{CanonicalModelID: "seedream-v5-pro", UpstreamModelID: "seedream-v5-pro", Modality: "image"},
		{CanonicalModelID: "sora-2", UpstreamModelID: "sora-2", Modality: "video"},
		{CanonicalModelID: "gemini-3.8-flash", UpstreamModelID: "gemini-3.8-flash", Modality: "multimodal"},
	} {
		if _, err := UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, item); err != nil {
			t.Fatal(err)
		}
	}

	checked, passed, results, err := VerifyChannelBindingsBatch(ctx, db, cfg, srv.Client(), ch.ID)
	if err != nil || checked != 4 || passed != 3 || len(results) != 4 {
		t.Fatalf("unexpected batch result: checked=%d passed=%d len=%d err=%v", checked, passed, len(results), err)
	}
	for _, binding := range results {
		if binding.UpstreamModelID == "seedream-v5-pro" && binding.VerifiedStatus != "unverified" {
			t.Fatalf("missing model inherited another model's probe: %+v", binding)
		}
	}
	if modelsCalls.Load() != 1 || chatCalls.Load() != 1 {
		t.Fatalf("expected /v1/models called once and chat called once, got models=%d chat=%d", modelsCalls.Load(), chatCalls.Load())
	}
}

func TestRefundOrphanSyncReservationsPreservesAsyncTasks(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}
	ch, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "Orphan-Chan",
		Protocol:        "openai",
		BillingCurrency: "CNY",
		BaseURL:         "https://relay.example",
		APIKeys:         []string{"sk-orphan"},
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []UpsertBindingInput{
		{CanonicalModelID: "gpt-6-luna", UpstreamModelID: "gpt-6-luna", Modality: "multimodal", VerifiedStatus: "passed"},
		{CanonicalModelID: "sora-2", UpstreamModelID: "sora-2", Modality: "video", VerifiedStatus: "passed"},
	} {
		if _, err := UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, item); err != nil {
			t.Fatal(err)
		}
	}

	uid := seedTestUser(t, cfg, "orphan@test.local")
	_, rawKey, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{Points: 100, PaidCents: 1000, AssignedEmail: "orphan@test.local"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BindUserKey(ctx, db, uid, "orphan@test.local", rawKey); err != nil {
		t.Fatal(err)
	}

	syncRoute, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID: uid, Modality: "multimodal", RawModel: "gpt-6-luna", SubmissionID: "sub-sync-orphan",
	})
	if err != nil {
		t.Fatal(err)
	}
	asyncRoute, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID: uid, Modality: "video", RawModel: "sora-2", SubmissionID: "sub-async-pinned", EstimatedUnits: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := PinAsyncTask(ctx, cfg, asyncRoute, "upstream-video-777", "https://relay.example/v1/videos/upstream-video-777"); err != nil {
		t.Fatal(err)
	}

	// 启动自愈（zero updatedBefore）：只核退无 upstreamTaskId 的同步冻结，保留已挂载上游任务的异步视频单。
	refunded, err := RefundOrphanSyncReservations(ctx, cfg, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if refunded != 1 {
		t.Fatalf("expected 1 refunded orphan sync reservation, got %d", refunded)
	}

	var syncStatus, asyncStatus, logModel string
	_ = db.QueryRowContext(ctx, `SELECT "status" FROM "Reservation" WHERE "id" = ?`, syncRoute.ReservationID).Scan(&syncStatus)
	_ = db.QueryRowContext(ctx, `SELECT "status" FROM "Reservation" WHERE "id" = ?`, asyncRoute.ReservationID).Scan(&asyncStatus)
	_ = db.QueryRowContext(ctx, `SELECT "model" FROM "RelayLog" WHERE "userId" = ? ORDER BY "createdAt" DESC LIMIT 1`, uid).Scan(&logModel)
	if syncStatus != "refunded" || asyncStatus != "reserved" || logModel != "gpt-6-luna" {
		t.Fatalf("unexpected statuses: sync=%q async=%q logModel=%q", syncStatus, asyncStatus, logModel)
	}
}

func TestUserCatalogAndStrictRouteIsolation(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}
	chHealthy, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "SecretVendorAlpha",
		Protocol:        "openai",
		BillingCurrency: "CNY",
		BaseURL:         "https://secret-alpha.example",
		APIKeys:         []string{"sk-secret-alpha-key"},
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	chFal, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "SecretFalPool",
		Protocol:        "fal",
		BillingCurrency: "USD",
		BaseURL:         "https://queue.fal.run",
		APIKeys:         []string{"fal-secret-key"},
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []UpsertBindingInput{
		{CanonicalModelID: "gpt-6-luna", UpstreamModelID: "gpt-6-luna", Modality: "multimodal", VerifiedStatus: "passed"},
		{CanonicalModelID: "sora-2", UpstreamModelID: "sora-2", Modality: "video", VerifiedStatus: "bypassed"},
		{CanonicalModelID: "gemini-3.8-flash", UpstreamModelID: "gemini-3.8-flash", Modality: "multimodal", VerifiedStatus: "failed"},
	} {
		if _, err := UpsertChannelBinding(ctx, db, cfg.Root, chHealthy.ID, b); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, chFal.ID, UpsertBindingInput{
		CanonicalModelID: "sora-2", UpstreamModelID: "sora-2", Modality: "video", ProtocolOverride: "fal", VerifiedStatus: "passed",
	}); err != nil {
		t.Fatal(err)
	}

	// 验证公开目录聚合、去重、健康过滤及脱敏隔离
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/relay/catalog", nil)
	UserCatalog(cfg).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	bodyStr := rec.Body.String()
	for _, forbidden := range []string{"SecretVendorAlpha", "SecretFalPool", "secret-alpha.example", "queue.fal.run", "sk-secret", "fal-secret"} {
		if strings.Contains(bodyStr, forbidden) {
			t.Fatalf("catalog leaked sensitive upstream info %q: %s", forbidden, bodyStr)
		}
	}
	var catResp struct {
		Success bool              `json:"success"`
		Items   []UserCatalogItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &catResp); err != nil || !catResp.Success {
		t.Fatalf("decode catalog failed: err=%v body=%s", err, bodyStr)
	}
	if len(catResp.Items) != 2 {
		t.Fatalf("expected 2 healthy catalog items (excluding failed gemini-3.8-flash), got %d: %#v", len(catResp.Items), catResp.Items)
	}
	var sora *UserCatalogItem
	for i := range catResp.Items {
		if catResp.Items[i].ModelID == "sora-2" {
			sora = &catResp.Items[i]
		}
	}
	if sora == nil || len(sora.Protocols) != 2 || sora.Protocols[0] != "fal" || sora.Protocols[1] != "openai" {
		t.Fatalf("expected sora-2 deduplicated with protocols [fal openai], got %#v", sora)
	}

	// 验证 strict platform_only / byok_only 与 cloud: 前缀剥离
	uid := seedTestUser(t, cfg, "strict@test.local")
	_, rawKey, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{Points: 100, PaidCents: 1000, AssignedEmail: "strict@test.local"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BindUserKey(ctx, db, uid, "strict@test.local", rawKey); err != nil {
		t.Fatal(err)
	}

	// 1. byok_only 即使登录用户有平台积分，无自有 Key 时也绝不静默扣平台积分
	if _, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID: uid, Modality: "multimodal", RawModel: "gpt-6-luna", RelayMode: "byok_only",
	}); err == nil {
		t.Fatalf("expected byok_only without BYOK key to error instead of charging platform points")
	}

	// 2. byok_only 有自有 Key 时强制走 BYOK，不消耗平台通道
	byokRoute, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID: uid, Modality: "multimodal", RawModel: "gpt-6-luna",
		CustomBaseURL: "https://api.openai.com/v1", CustomAPIKey: "sk-user-byok", RelayMode: "byok_only",
	})
	if err != nil || byokRoute.Mode != "byok" || byokRoute.APIKey != "sk-user-byok" {
		t.Fatalf("expected strict byok route, got route=%#v err=%v", byokRoute, err)
	}

	// 3. platform_only / cloud: 前缀即使携带 BYOK Key 也强制走平台池并剥离 cloud: 前缀
	platRoute, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID: uid, Modality: "multimodal", RawModel: "cloud:gpt-6-luna",
		CustomBaseURL: "https://api.openai.com/v1", CustomAPIKey: "sk-user-byok", RelayMode: "platform_only",
		SubmissionID: "sub-strict-platform",
	})
	if err != nil || platRoute.Mode != "platform" || platRoute.UpstreamModel != "gpt-6-luna" || platRoute.ChannelName != "SecretVendorAlpha" {
		t.Fatalf("expected strict platform route with stripped cloud prefix, got route=%#v err=%v", platRoute, err)
	}

	// 4. platform_only 若平台积分/绑定不足，绝不静默回退到 BYOK
	unboundUID := seedTestUser(t, cfg, "unbound-strict@test.local")
	if _, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID: unboundUID, Modality: "multimodal", RawModel: "cloud:gpt-6-luna",
		CustomBaseURL: "https://api.openai.com/v1", CustomAPIKey: "sk-user-byok", RelayMode: "platform_only",
	}); err == nil {
		t.Fatalf("expected platform_only with unbound user not to fall back to BYOK")
	}
}

func TestWeightedMultiChannelAveragingIntegerRoundingAndVoiceSeed(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}

	// 1. 确认音频(voice)默认已收敛下线，且核心 37 模型已全部补齐入库
	_, initMatrix, err := BuildPricingMatrix(ctx, db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	voiceCount := 0
	for _, item := range initMatrix {
		if item.Modality == "voice" {
			voiceCount++
		}
	}
	if voiceCount != 0 {
		t.Fatalf("expected 0 voice models seeded in ModelPrice after convergence, got %d", voiceCount)
	}

	// 2. 配置两个生图渠道（不同成本与权重），验证整数积分取整与 4 种平均口径
	chA, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name: "主力渠道A", Protocol: "openai", BillingCurrency: "CNY",
		BaseURL: "https://a.example", APIKeys: []string{"k-a"},
		CostFactor: 1.0, Priority: 100, Weight: 300, Status: "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	chB, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name: "备用渠道B", Protocol: "openai", BillingCurrency: "CNY",
		BaseURL: "https://b.example", APIKeys: []string{"k-b"},
		CostFactor: 1.0, Priority: 50, Weight: 100, Status: "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, chA.ID, UpsertBindingInput{
		CanonicalModelID: "seedream-v5.5", UpstreamModelID: "seedream-v5.5", Modality: "image",
		UnitCostCurrency: "CNY", UnitCostOverrideMicros: 150_000, VerifiedStatus: "passed", // ¥0.15
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, chB.ID, UpsertBindingInput{
		CanonicalModelID: "seedream-v5.5", UpstreamModelID: "seedream-v5.5", Modality: "image",
		UnitCostCurrency: "CNY", UnitCostOverrideMicros: 350_000, VerifiedStatus: "passed", // ¥0.35
	}); err != nil {
		t.Fatal(err)
	}
	// 设置售价 3 积分（¥0.30/张）
	if _, err := db.ExecContext(ctx, `UPDATE "ModelPrice" SET "priceMicros" = ? WHERE "modelId" = 'seedream-v5.5'`, 3*relaydomain.MicrosPerPoint); err != nil {
		t.Fatal(err)
	}

	// 2a) weighted + cost_first 无流水：仅取最低价主力渠道 ¥0.15 -> 建议积分 ceil(0.15*10/0.7) = ceil(2.14) = 3（整数）
	_, mWeighted, err := BuildPricingMatrix(ctx, db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	findSeedream := func(list []ModelPricingMatrixItem) ModelPricingMatrixItem {
		for _, it := range list {
			if it.ModelID == "seedream-v5.5" {
				return it
			}
		}
		t.Fatal("seedream-v5.5 missing")
		return ModelPricingMatrixItem{}
	}
	fluxW := findSeedream(mWeighted)
	if fluxW.AvgCostCNYYuan != 0.15 || fluxW.SuggestedPoints != 3 || fluxW.Status != "partial_risk" {
		t.Fatalf("unexpected weighted cost_first seedream-v5.5: %+v", fluxW)
	}

	// 2b) simple_avg 按权重 300:100 加权算术平均：(3*0.15 + 1*0.35)/4 = ¥0.20 -> 建议积分 ceil(0.20*10/0.7) = ceil(2.86) = 3（整数）
	if _, err := db.ExecContext(ctx, `UPDATE "PricingSetting" SET "costAveragingMode" = 'simple_avg' WHERE "id" = 1`); err != nil {
		t.Fatal(err)
	}
	_, mSimple, err := BuildPricingMatrix(ctx, db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	fluxS := findSeedream(mSimple)
	if fluxS.AvgCostCNYYuan != 0.2 || fluxS.SuggestedPoints != 3 {
		t.Fatalf("unexpected simple_avg seedream-v5.5: %+v", fluxS)
	}

	// 2c) 有近 7 天调用记录时，weighted 模式按实际流量加权（A=1次，B=3次 => (0.15 + 3*0.35)/4 = ¥0.30 => 建议 ceil(0.30*10/0.7)=5 点）
	_, _ = db.ExecContext(ctx, `UPDATE "PricingSetting" SET "costAveragingMode" = 'weighted' WHERE "id" = 1`)
	uid := seedTestUser(t, cfg, "traffic@test.local")
	tsNow := nowTS()
	for idx, cid := range []string{chA.ID, chB.ID, chB.ID, chB.ID} {
		lid, _ := auth.NewID("log")
		if _, err := db.ExecContext(ctx, `
			INSERT INTO "RelayLog" ("id", "userId", "keyId", "model", "modality", "channelId", "pointsMicros", "revenueCnyMicros", "costCnyMicros", "status", "createdAt")
			VALUES (?, ?, 'k1', 'seedream-v5.5', 'image', ?, 3000000, 300000, 150000, 'success', ?)
		`, lid+string(rune('a'+idx)), uid, cid, tsNow); err != nil {
			t.Fatal(err)
		}
	}
	_, mTraffic, err := BuildPricingMatrix(ctx, db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	fluxT := findSeedream(mTraffic)
	if fluxT.AvgWeightSource != "recent_traffic" || fluxT.AvgCostCNYYuan != 0.3 || fluxT.SuggestedPoints != 5 || fluxT.Status != "loss" {
		t.Fatalf("unexpected traffic-weighted seedream-v5.5: %+v", fluxT)
	}

	// 2d) 一键防亏损调价仅上调加权亏损模型，并按整数积分（5 点）落地
	rr := httptest.NewRecorder()
	AdminPricingAutoRaise(cfg).ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/api/admin/pricing/auto-raise", strings.NewReader(`{"modelIds":["seedream-v5.5"]}`)))
	if rr.Code != http.StatusOK {
		t.Fatalf("auto-raise failed: %d %s", rr.Code, rr.Body.String())
	}
	var updatedFluxMic int64
	_ = db.QueryRowContext(ctx, `SELECT "priceMicros" FROM "ModelPrice" WHERE "modelId" = 'seedream-v5.5'`).Scan(&updatedFluxMic)
	if updatedFluxMic != 5*relaydomain.MicrosPerPoint {
		t.Fatalf("expected seedream-v5.5 auto-raised to 5 integer points, got %d", updatedFluxMic)
	}

	// 3. 验证对话(token)模型分离输入/输出成本覆写与轨道 B 结算
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, chA.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6.2-sol", UpstreamModelID: "gpt-6.2-sol", Modality: "multimodal",
		UnitCostCurrency: "CNY", UnitCostOverrideMicros: 2_000_000, UnitCostOutOverrideMicros: 10_000_000, VerifiedStatus: "passed",
	}); err != nil {
		t.Fatal(err)
	}
	// 1M 输入 (¥2) + 1M 输出 (¥10) = ¥12 = 12_000_000 微元
	costTok, srcTok, _, _ := relaydomain.ComputeActualCostCNYMicrosWithOut(
		0, "", relaydomain.ChannelFX{BillingCurrency: "CNY", CostFactor: 1.0}, 7.25,
		"CNY", 2_000_000, 10_000_000,
		relaydomain.ModelPrice{ModelID: "gpt-6.2-sol", Billing: "token"}, 1, 1_000_000, 1_000_000,
	)
	if srcTok != "calculated_by_usage" || costTok != 12_000_000 {
		t.Fatalf("expected separated in/out token cost 12000000, got src=%q cost=%d", srcTok, costTok)
	}

	// 4. 验证更新其他全局参数时不传 costAveragingMode 会保留已有设置
	_, _ = db.ExecContext(ctx, `UPDATE "PricingSetting" SET "costAveragingMode" = 'simple_avg' WHERE "id" = 1`)
	putReq := httptest.NewRequest(http.MethodPut, "/api/admin/pricing/setting", strings.NewReader(`{"pointsPerYuan":10,"usdToCnyRate":7.2,"minMarginBp":3000,"strategy":"cost_first","lowBalanceCents":5000}`))
	putRR := httptest.NewRecorder()
	AdminPricingSettingUpdate(cfg).ServeHTTP(putRR, putReq)
	if putRR.Code != http.StatusOK {
		t.Fatalf("setting update failed: %d %s", putRR.Code, putRR.Body.String())
	}
	loaded, err := LoadPricingSetting(ctx, db)
	if err != nil || loaded.CostAveragingMode != "simple_avg" {
		t.Fatalf("expected costAveragingMode preserved as simple_avg, got %+v err=%v", loaded, err)
	}
}

func TestComflyPresetSeedingCategorizesAndDoesNotResurrectAfterDelete(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, items, err := BuildPricingMatrix(ctx, db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]ModelPricingMatrixItem{}
	for _, it := range items {
		byID[strings.ToLower(it.ModelID)] = it
	}

	expectations := map[string]struct {
		modality string
		vendor   string
	}{
		"gpt-6.2-sol":         {modality: "multimodal", vendor: "openai"},
		"gpt-image-2.6-flare": {modality: "image", vendor: "openai"},
		"seedream-v5.5":       {modality: "image", vendor: "bytedance"},
		"kling-4.0":           {modality: "video", vendor: "kuaishou"},
		"magi-2":              {modality: "video", vendor: "sandai"},
		"viduq4-preview":      {modality: "video", vendor: "vidu"},
	}
	for id, want := range expectations {
		got, ok := byID[id]
		if !ok {
			t.Fatalf("expected catalog preset %q in pricing matrix", id)
		}
		if got.Modality != want.modality || got.Vendor != want.vendor {
			t.Fatalf("preset %q got (%s, %s), want (%s, %s)", id, got.Modality, got.Vendor, want.modality, want.vendor)
		}
	}

	// 删除一条预置模型，再重建矩阵不应重新复活。
	delReq := httptest.NewRequest(http.MethodDelete, "/api/admin/pricing/models/viduq4-preview", nil)
	delReq.SetPathValue("modelId", "viduq4-preview")
	delRR := httptest.NewRecorder()
	AdminPricingModelDelete(cfg).ServeHTTP(delRR, delReq)
	if delRR.Code != http.StatusOK {
		t.Fatalf("delete viduq4-preview failed: %d %s", delRR.Code, delRR.Body.String())
	}

	_, itemsAfter, err := BuildPricingMatrix(ctx, db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range itemsAfter {
		if strings.EqualFold(it.ModelID, "viduq4-preview") && (!it.Archived || it.Enabled) {
			t.Fatalf("deleted Comfly preset viduq4-preview resurrected as active: %+v", it)
		}
	}
}

func TestAdminCreateDiscoverImportAndDynamicPlatformRoute(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// 1. 模拟上游渠道目录（含内置目录未收录的模型以及带斜杠模型）
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"comfly-custom-vid","owned_by":"comfly","supported_endpoint_types":["video"]},{"id":"google/gemini-2.5-pro-exp","owned_by":"google"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	ch, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name:            "Comfly 动态渠道",
		Protocol:        "openai",
		BillingCurrency: "CNY",
		BaseURL:         upstream.URL,
		APIKeys:         []string{"sk-comfly-upstream"},
		CostFactor:      1.0,
		Status:          "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2. 渠道拉取与智能分类探测（使用测试服务器 Client 绕过测试环回地址拦截，并校验 HTTP 包装器参数校验）
	discResp, err := DiscoverChannelModels(ctx, db, cfg, upstream.Client(), ch.ID)
	if err != nil {
		t.Fatalf("discover failed: %v", err)
	}
	if len(discResp.Models) != 2 || discResp.Models[0].Modality == "" {
		t.Fatalf("unexpected discovered models: %+v", discResp.Models)
	}
	discHandlerReq := httptest.NewRequest(http.MethodGet, "/api/admin/channels/missing-id/models", nil)
	discHandlerReq.SetPathValue("id", "missing-id")
	discHandlerRR := httptest.NewRecorder()
	AdminChannelDiscoverModels(cfg).ServeHTTP(discHandlerRR, discHandlerReq)
	if discHandlerRR.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 for missing channel discovery, got %d", discHandlerRR.Code)
	}

	// 3. 批量导入并自动绑定到当前渠道
	impBody := `{"channelId":"` + ch.ID + `","bindChannel":true,"models":[{"modelId":"comfly-custom-vid","name":"Comfly 自定义视频","vendor":"kuaishou","modality":"video","badge":"测试通道","description":"动态导入视频模型","verifiedStatus":"passed"},{"modelId":"google/gemini-2.5-pro-exp","name":"Gemini 2.5 Pro Exp","vendor":"google","modality":"multimodal","verifiedStatus":"passed"}]}`
	impRR := httptest.NewRecorder()
	AdminPricingImport(cfg).ServeHTTP(impRR, httptest.NewRequest(http.MethodPost, "/api/admin/pricing/import", strings.NewReader(impBody)))
	if impRR.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", impRR.Code, impRR.Body.String())
	}

	// 4. 更新带斜杠模型（经 ?modelId= 查询参数兜底）并手动新增任意新模型
	putReq := httptest.NewRequest(http.MethodPut, "/api/admin/pricing/models/_?modelId=google%2Fgemini-2.5-pro-exp", strings.NewReader(`{"name":"Gemini Exp 已改名","description":"自定义简介"}`))
	putReq.SetPathValue("modelId", "_")
	putRR := httptest.NewRecorder()
	AdminPricingModelUpdate(cfg).ServeHTTP(putRR, putReq)
	if putRR.Code != http.StatusOK {
		t.Fatalf("slash model update failed: %d %s", putRR.Code, putRR.Body.String())
	}

	// 5. 验证用户侧 /api/relay/catalog 动态暴露导入的非白名单模型，且平台调度可通过 ResolveRoute 直通该动态模型
	_, userCatalog, err := LoadUserCatalog(ctx, db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	foundCustomVid := false
	foundSlashExp := false
	for _, item := range userCatalog {
		if item.ModelID == "comfly-custom-vid" && item.Name == "Comfly 自定义视频" && item.Badge == "测试通道" {
			foundCustomVid = true
		}
		if item.ModelID == "google/gemini-2.5-pro-exp" && item.Name == "Gemini Exp 已改名" {
			foundSlashExp = true
		}
	}
	if !foundCustomVid || !foundSlashExp {
		t.Fatalf("expected dynamically imported models in UserCatalog, got %+v", userCatalog)
	}

	uid := seedTestUser(t, cfg, "dyn-platform@beike.test")
	_, rawKey, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{Points: 100, PaidCents: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := BindUserKey(ctx, db, uid, "dyn-platform@beike.test", rawKey); err != nil {
		t.Fatal(err)
	}

	route, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID:       uid,
		RelayMode:    "platform_only",
		RawModel:     "cloud:comfly-custom-vid",
		Modality:     "video",
		SubmissionID: "sub-dyn-vid-1",
	})
	if err != nil || route.Mode != "platform" || route.UpstreamModel != "comfly-custom-vid" {
		t.Fatalf("expected dynamic platform route to succeed, got route=%+v err=%v", route, err)
	}

	// 6. 验证 BYOK 模式下任何非内置自由模型名均可直接路由放行
	byokRoute, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		RelayMode:     "byok_only",
		RawModel:      "my-private-fine-tune-v9",
		Modality:      "multimodal",
		CustomBaseURL: upstream.URL,
		CustomAPIKey:  "sk-own-byok-key",
	})
	if err != nil || byokRoute.Mode != "byok" || byokRoute.UpstreamModel != "my-private-fine-tune-v9" {
		t.Fatalf("expected unconstrained BYOK route, got route=%+v err=%v", byokRoute, err)
	}
}

func TestAdminUsersUnlockAndPasswordReset(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := context.Background()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	uid := seedTestUser(t, cfg, "locked@beike.test")
	lockedUntil := time.Now().UTC().Add(5 * time.Minute).Format("2006-01-02T15:04:05.000Z")
	if _, err := db.ExecContext(ctx, `INSERT INTO PasswordLoginAttempt (email, ip, failures, lockedUntil) VALUES (?, ?, ?, ?)`, "locked@beike.test", "198.51.100.99", 5, lockedUntil); err != nil {
		t.Fatal(err)
	}

	// 1. AdminUsersList 应返回 loginLockedUntil 与 loginFailures。
	listRR := httptest.NewRecorder()
	AdminUsersList(cfg).ServeHTTP(listRR, httptest.NewRequest(http.MethodGet, "/api/admin/users", nil))
	if listRR.Code != http.StatusOK {
		t.Fatalf("list users failed: %d %s", listRR.Code, listRR.Body.String())
	}
	var listPayload struct {
		Users []struct {
			ID               string `json:"id"`
			LoginLockedUntil string `json:"loginLockedUntil"`
			LoginFailures    int    `json:"loginFailures"`
		} `json:"users"`
	}
	if err := json.Unmarshal(listRR.Body.Bytes(), &listPayload); err != nil {
		t.Fatal(err)
	}
	if len(listPayload.Users) != 1 || listPayload.Users[0].LoginLockedUntil != lockedUntil || listPayload.Users[0].LoginFailures != 5 {
		t.Fatalf("expected locked user state in list, got %+v", listPayload.Users)
	}

	// 2. AdminUserUnlock 解除锁定。
	unlockReq := httptest.NewRequest(http.MethodPost, "/api/admin/users/"+uid+"/unlock", nil)
	unlockReq.SetPathValue("id", uid)
	unlockRR := httptest.NewRecorder()
	AdminUserUnlock(cfg).ServeHTTP(unlockRR, unlockReq)
	if unlockRR.Code != http.StatusOK {
		t.Fatalf("unlock failed: %d %s", unlockRR.Code, unlockRR.Body.String())
	}

	// 3. AdminUserPasswordReset 校验短密码并返回 400，合法密码返回 200 并更新哈希。
	badPassReq := httptest.NewRequest(http.MethodPost, "/api/admin/users/"+uid+"/password", strings.NewReader(`{"password":"123"}`))
	badPassReq.SetPathValue("id", uid)
	badPassRR := httptest.NewRecorder()
	AdminUserPasswordReset(cfg).ServeHTTP(badPassRR, badPassReq)
	if badPassRR.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short password, got %d", badPassRR.Code)
	}

	goodPassReq := httptest.NewRequest(http.MethodPost, "/api/admin/users/"+uid+"/password", strings.NewReader(`{"password":"ResetPass#2026"}`))
	goodPassReq.SetPathValue("id", uid)
	goodPassRR := httptest.NewRecorder()
	AdminUserPasswordReset(cfg).ServeHTTP(goodPassRR, goodPassReq)
	if goodPassRR.Code != http.StatusOK {
		t.Fatalf("expected 200 on password reset, got %d %s", goodPassRR.Code, goodPassRR.Body.String())
	}
	var storedHash string
	if err := db.QueryRowContext(ctx, `SELECT "passwordHash" FROM "User" WHERE "id" = ?`, uid).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if !auth.VerifyPassword(storedHash, "ResetPass#2026") {
		t.Fatalf("expected updated password hash to verify")
	}
}
