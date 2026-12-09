package relay

import (
	"context"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func TestPresetCalibrationPreservesManualOverride(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ts := nowTS()
	// 写入模拟早期未校准的旧占位行（gpt-image-2 占位 4 积分、glm-5.3-flash 占位 80/240 积分）
	if _, err := db.ExecContext(ctx, `
		INSERT INTO "ModelPrice" (
			"modelId", "name", "vendor", "modality", "billing", "unit", "officialCostCurrency",
			"officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
			"source", "enabled", "updatedAt"
		) VALUES
		('gpt-image-2', 'GPT-Image-2', 'openai', 'image', 'unit', 'image', 'CNY', 200000, 0, 4000000, 0, 0, 'system', 1, ?),
		('glm-5.3-flash', 'GLM-5.3-Flash', 'zhipu', 'multimodal', 'token', 'million_tokens', 'CNY', 5000000, 15000000, 0, 80000000, 240000000, 'system', 1, ?),
		('gpt-image-2.6-sunburst', 'GPT-Image-2.6 Sunburst', 'openai', 'image', 'unit', 'image', 'CNY', 120000, 0, 5000000, 0, 0, 'manual', 1, ?)
	`, ts, ts, ts); err != nil {
		t.Fatal(err)
	}

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}

	var imgPrice, imgCost, glmIn, glmOut, manualPrice int64
	_ = db.QueryRowContext(ctx, `SELECT "priceMicros", "officialCostMicros" FROM "ModelPrice" WHERE "modelId" = 'gpt-image-2'`).Scan(&imgPrice, &imgCost)
	_ = db.QueryRowContext(ctx, `SELECT "priceInMicros", "priceOutMicros" FROM "ModelPrice" WHERE "modelId" = 'glm-5.3-flash'`).Scan(&glmIn, &glmOut)
	_ = db.QueryRowContext(ctx, `SELECT "priceMicros" FROM "ModelPrice" WHERE "modelId" = 'gpt-image-2.6-sunburst'`).Scan(&manualPrice)

	if imgPrice != 2_000_000 || imgCost != 72_000 {
		t.Fatalf("gpt-image-2 未被校准为预设单价，got price=%d cost=%d", imgPrice, imgCost)
	}
	if glmIn != 12_000_000 || glmOut != 45_000_000 {
		t.Fatalf("glm-5.3-flash 未被校准为预设单价，got in=%d out=%d", glmIn, glmOut)
	}
	if manualPrice != 5_000_000 {
		t.Fatalf("人工调价行被意外覆盖，got %d", manualPrice)
	}
}

func TestExtractNestedUpstreamCostAndUsage(t *testing.T) {
	payload := map[string]any{
		"code": "success",
		"data": map[string]any{
			"cost": 0.06,
			"data": map[string]any{
				"model": "gpt-image-2-4k",
				"usage": map[string]any{
					"input_tokens":  float64(3261),
					"output_tokens": float64(16512),
					"total_tokens":  float64(19773),
				},
			},
		},
	}
	cost, cur := relaydomain.ExtractUpstreamCost(payload)
	if cost != 0.06 || cur != "" {
		t.Fatalf("ExtractUpstreamCost got (%v, %q), want (0.06, \"\")", cost, cur)
	}
	inTok, outTok, totalTok := relaydomain.ExtractSettlementTokens(payload)
	if inTok != 3261 || outTok != 16512 || totalTok != 19773 {
		t.Fatalf("ExtractSettlementTokens got (%d, %d, %d), want (3261, 16512, 19773)", inTok, outTok, totalTok)
	}
	if units := relaydomain.ImageSpecUnits("3840x2160", "", "high", 1); units != 2.0 {
		t.Fatalf("ImageSpecUnits(4K) got %v, want 2.0", units)
	}
}

type billingTestEnterpriseBridge struct{ config.EnterpriseBridge }

func (billingTestEnterpriseBridge) RecordPlatformUsage(context.Context, config.UsageAuditEntry) {}

func TestEnterpriseSelfHostedFreeAndUpstreamReceiptBilling(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}
	const aigcUID = int64(2)
	entIdentity := &config.EnterpriseIdentity{
		AIGCUserID:    aigcUID,
		Username:      "jinzhuo",
		Nickname:      "金卓",
		YuntuEnabled:  true,
		AiQuotaMicros: 50_000_000, // 50 积分
	}
	if _, err := SyncEnterpriseUser(ctx, cfg, entIdentity); err != nil {
		t.Fatal(err)
	}
	cfg.Enterprise = struct {
		fakeEnterpriseBridge
	}{
		fakeEnterpriseBridge: fakeEnterpriseBridge{
			EnterpriseBridge: billingTestEnterpriseBridge{},
			sites: []config.SharedChannelSpec{
				{ID: 1, Name: "Comfly", BaseURL: "https://ai.comfly.org", APIKey: "sk-comfly", ProtocolMode: "openai_relay", Region: "relay", SupportedModels: []string{"gpt-image-2"}, AllowAnyModel: true, Priority: 100, Enabled: true, LastCheckStatus: "ok"},
				{ID: 8, Name: "MiniMax-H3 自建推理", BaseURL: "https://example.seetacloud.com:8443", APIKey: "none", ProtocolMode: "minimax_h3", Region: "cn", SupportedModels: []string{"minimax-h3-image"}, Priority: 135, Enabled: true, LastCheckStatus: "ok"},
			},
		},
	}
	if err := SyncEnterpriseChannels(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	userID := EnterpriseUserID(aigcUID)
	keyID := EnterpriseKeyID(aigcUID)

	ctx = httpx.WithEnterpriseIdentity(ctx, "internal", "")
	// 1. 自建推理通道应免扣积分并写入 RelayLog（pointsMicros = 0）
	h3Route, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID: userID, Modality: "image", RawModel: "minimax-h3-image", SubmissionID: "sub-h3-free", EstimatedUnits: 1.5,
	})
	if err != nil {
		t.Fatalf("ResolveRoute(minimax-h3-image) failed: %v", err)
	}
	if h3Route.ReservedMicros != 0 {
		t.Fatalf("自建渠道预扣应为 0，got %d", h3Route.ReservedMicros)
	}
	if err := SettleCall(ctx, cfg, h3Route, relaydomain.Settlement{Success: true, ActualUnits: 1.5}); err != nil {
		t.Fatalf("SettleCall(h3) failed: %v", err)
	}

	// 2. Comfly 有上游实扣 0.06 CNY，应按 ¥1=10积分 实扣 0.6 积分（600,000 微积分）
	imgRoute, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID: userID, Modality: "image", RawModel: "gpt-image-2", SubmissionID: "sub-comfly-img", EstimatedUnits: 2.0,
	})
	if err != nil {
		t.Fatalf("ResolveRoute(gpt-image-2) failed: %v", err)
	}
	if err := SettleCall(ctx, cfg, imgRoute, relaydomain.Settlement{
		Success: true,
		Usage: map[string]any{
			"code": "success",
			"data": map[string]any{"cost": 0.06},
		},
		ActualUnits: 2.0,
	}); err != nil {
		t.Fatalf("SettleCall(comfly) failed: %v", err)
	}

	used, reserved, ok := GetEnterpriseUserQuota(ctx, cfg, aigcUID)
	if !ok || reserved != 0 || used != 600_000 {
		t.Fatalf("企业账本余额异常：used=%d reserved=%d ok=%v, want used=600000", used, reserved, ok)
	}

	var h3Source string
	var h3Pts int64
	_ = db.QueryRowContext(ctx, `SELECT "costSource", "pointsMicros" FROM "RelayLog" WHERE "keyId" = ? AND "model" = 'minimax-h3-image'`, keyID).Scan(&h3Source, &h3Pts)
	if h3Source != "self_hosted_free" || h3Pts != 0 {
		t.Fatalf("H3 账单异常：source=%q pts=%d", h3Source, h3Pts)
	}

	// 3. 测试 HostAiTask 回填模式（DeductBalance=false 不扣余额）与实时模式（DeductBalance=true 扣余额）及幂等性
	backfillInput := HostAiTaskInput{
		TaskID:          "ai_img_backfill_1",
		Modality:        "image",
		ModelID:         "gpt-image-2",
		SiteID:          1,
		SiteName:        "Comfly",
		SiteBaseURL:     "https://ai.comfly.org",
		Endpoint:        "/jd_graphic/image",
		RequestJSON:     `{"size":"3840x2160","quality":"high"}`,
		RawResponseJSON: `{"code":"success","data":{"cost":0.06}}`,
		ResultCount:     1,
		DurationMs:      1200,
		CreatedAtUnixMs: 1796194208000,
		Identity:        entIdentity,
		DeductBalance:   false,
	}
	if err := RecordEnterpriseHostAiTask(ctx, cfg, backfillInput); err != nil {
		t.Fatalf("RecordEnterpriseHostAiTask(backfill) failed: %v", err)
	}
	usedAfterBackfill, _, _ := GetEnterpriseUserQuota(ctx, cfg, aigcUID)
	if usedAfterBackfill != 600_000 {
		t.Fatalf("历史回填不应扣减积分余额，got %d", usedAfterBackfill)
	}

	liveInput := backfillInput
	liveInput.TaskID = "ai_img_live_1"
	liveInput.DeductBalance = true
	for range 2 {
		if err := RecordEnterpriseHostAiTask(ctx, cfg, liveInput); err != nil {
			t.Fatalf("RecordEnterpriseHostAiTask(live) failed: %v", err)
		}
	}
	usedAfterLive, _, _ := GetEnterpriseUserQuota(ctx, cfg, aigcUID)
	if usedAfterLive != 1_200_000 {
		t.Fatalf("实时任务扣减（含幂等防重）应为 1,200,000 微积分，got %d", usedAfterLive)
	}

	// 4. 验证 CalibrateEnterpriseHistoricalLogs 对旧 4 积分错扣与 H3 误扣的校准退还
	if _, err := db.ExecContext(ctx, `
		INSERT INTO "RelayLog" ("id", "userId", "keyId", "model", "modality", "channelId", "units", "rawUpstreamCost", "rawCurrency", "costSource", "pointsMicros", "revenueCnyMicros", "costCnyMicros", "status", "createdAt")
		VALUES ('log_old_h3', ?, ?, 'minimax-h3-image', 'image', 'ent_site_8', 1, 0.2, 'CNY', 'calculated_by_usage', 4000000, 0, 200000, 'success', '2026-12-01T06:01:48.325Z'),
		       ('log_old_img', ?, ?, 'gpt-image-2', 'image', 'ent_site_1', 1, 0.2, 'CNY', 'calculated_by_usage', 4000000, 0, 200000, 'success', '2026-12-01T08:28:53.058Z');
	`, userID, keyID, userID, keyID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES ('kdg_old_h3', ?, ?, 'consume', -4000000, 0, 'rsv_old_1', 'minimax-h3-image', '2026-12-01T06:01:48.325Z'),
		       ('kdg_old_img', ?, ?, 'consume', -4000000, 0, 'rsv_old_2', 'gpt-image-2', '2026-12-01T08:28:53.058Z');
	`, keyID, userID, keyID, userID); err != nil {
		t.Fatal(err)
	}
	if err := CalibrateEnterpriseHistoricalLogs(ctx, db, cfg.Root); err != nil {
		t.Fatalf("CalibrateEnterpriseHistoricalLogs failed: %v", err)
	}
	var fixedH3Pts, fixedImgPts int64
	_ = db.QueryRowContext(ctx, `SELECT "pointsMicros" FROM "RelayLog" WHERE "id" = 'log_old_h3'`).Scan(&fixedH3Pts)
	_ = db.QueryRowContext(ctx, `SELECT "pointsMicros" FROM "RelayLog" WHERE "id" = 'log_old_img'`).Scan(&fixedImgPts)
	if fixedH3Pts != 0 || fixedImgPts != 720_000 {
		t.Fatalf("历史错账校准结果不符合预期：h3=%d img=%d", fixedH3Pts, fixedImgPts)
	}
	usedFinal, _, _ := GetEnterpriseUserQuota(ctx, cfg, aigcUID)
	if usedFinal != 1_920_000 {
		t.Fatalf("校准后总额度已用应为 1,920,000（2次0.6 + 1次历史校准0.72），got %d", usedFinal)
	}
	_ = dbrelay.SharedChannelRow{}
}
