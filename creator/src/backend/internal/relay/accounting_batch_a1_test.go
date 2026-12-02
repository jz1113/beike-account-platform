package relay

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

type accountingEnterpriseBridge struct{ config.EnterpriseBridge }

func TestReservationMarginGuardUsesCallerAccountType(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const userID, keyID, model = "margin-user", "custom-ledger-key", "gpt-6-luna"
	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}
	if _, err := dbrelay.SyncEnterpriseAccount(ctx, db, userID, "margin@example.test", "测试账号",
		"workspace", keyID, "fixture-hash", "fixture", true, 100_000_000); err != nil {
		t.Fatal(err)
	}
	channel, err := SaveChannel(ctx, db, cfg, "", UpsertChannelInput{
		Name: "测试渠道", BaseURL: "https://relay.example", Protocol: "openai", BillingCurrency: "CNY", APIKeys: []string{"fixture-key"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertChannelBinding(ctx, db, cfg.Root, channel.ID, UpsertBindingInput{
		CanonicalModelID: model, UpstreamModelID: model, Modality: "multimodal", VerifiedStatus: "passed",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "ModelPrice" ("modelId","billing","unit","priceInMicros","priceOutMicros","source","updatedAt")
		VALUES (?, 'token', 'million_tokens', 80000000, 240000000, 'custom', ?)
		ON CONFLICT("modelId") DO NOTHING`, model, nowTS()); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, accountType string
		enterprise        bool
		cost              int64
		wantRoute         bool
	}{
		{"企业员工可走亏损渠道", "internal", true, 100_000_000, true},
		{"企业客户拒绝亏损渠道", "c_user", true, 100_000_000, false},
		{"企业客户拒绝未知成本", "c_user", true, 0, false},
		{"独立模式拒绝亏损渠道", "internal", false, 100_000_000, false},
		{"独立模式拒绝未知成本", "", false, 0, false},
		{"企业身份缺失时拒绝亏损渠道", "", true, 100_000_000, false},
		{"企业客户可走已知成本的健康渠道", "c_user", true, 1_000_000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec(`INSERT INTO "ModelPrice" ("modelId","modality","billing","unit","officialCostCurrency",
				"officialCostMicros","officialCostOutMicros","priceInMicros","priceOutMicros","source","updatedAt")
				VALUES (?,'multimodal','token','million_tokens','CNY',?,?,20000000,20000000,'custom','')
				ON CONFLICT("modelId") DO UPDATE SET "officialCostMicros"=excluded."officialCostMicros",
					"officialCostOutMicros"=excluded."officialCostOutMicros"`, model, tc.cost, tc.cost); err != nil {
				t.Fatal(err)
			}
			runCfg := cfg
			if tc.enterprise {
				runCfg.Enterprise = accountingEnterpriseBridge{}
			}
			ctx := httpx.WithEnterpriseIdentity(t.Context(), tc.accountType, "")
			route, err := ResolveRoute(ctx, runCfg, relaydomain.RouteRequest{
				UserID: userID, Modality: "multimodal", RawModel: model, SubmissionID: tc.name,
			})
			if tc.wantRoute {
				if err != nil || route.ReservationID == "" {
					t.Fatalf("预约标识 = %s，错误 = %v", route.ReservationID, err)
				}
				return
			}
			var routeErr *RouteError
			if !errors.As(err, &routeErr) || routeErr.Code != "NO_HEALTHY_CHANNEL" {
				t.Fatalf("预期拦截渠道，实际错误 = %v", err)
			}
		})
	}
}

func TestEnterpriseQuotaSyncAndReplay(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const userID, keyID = "ent_u_1", "ent_key_1"
	sync := func(grant int64) dbrelay.EnterpriseAccountSnapshot {
		t.Helper()
		snap, err := dbrelay.SyncEnterpriseAccount(ctx, db, userID, "ent@example.test", "企业用户", "ent_ws_1", keyID, "hash", "prefix", true, grant)
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	sync(50)
	if _, _, err := TopupPlatformKey(ctx, db, keyID, 0.000040, 1, "续费"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE "PlatformKey" SET "microsReserved"=10 WHERE "id"=?`, keyID); err != nil {
		t.Fatal(err)
	}
	if snap := sync(70); snap.MicrosTotal != 110 || snap.MicrosReserved != 10 {
		t.Fatalf("同步后账本异常 %+v", snap)
	}

	consume := func(amount int64, opID string) error {
		return dbrelay.ConsumeEnterpriseQuota(ctx, db, userID, keyID, amount, opID, "model", "")
	}
	if err := consume(1, "  "); err == nil {
		t.Fatal("接受了空操作标识")
	}
	if err := consume(101, "op"); err == nil {
		t.Fatal("超额扣减成功")
	}
	for range 2 {
		if err := consume(100, "op"); err != nil {
			t.Fatal(err)
		}
	}
	if snap := sync(70); snap.MicrosUsed != 100 || snap.MicrosTotal != 110 {
		t.Fatalf("扣减后账本异常 %+v", snap)
	}
}

func TestEnterpriseChannelSyncPreservesCosts(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ch := dbrelay.SharedChannelRow{ID: "ent_site_1", Name: "渠道", Protocol: "openai", BaseURL: "https://relay.example", Enabled: true,
		Bindings: []dbrelay.SharedBindingRow{
			{ID: "binding1", CanonicalModelID: "model1", UpstreamModelID: "old", Modality: "multimodal"},
			{ID: "binding2", CanonicalModelID: "model2", UpstreamModelID: "removed", Modality: "multimodal"},
		}}
	if err := dbrelay.UpsertEnterpriseChannels(ctx, db, []dbrelay.SharedChannelRow{ch}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE "ChannelModelBinding" SET "unitCostCurrency"='USD',"unitCostOverrideMicros"=10,"unitCostOutOverrideMicros"=20 WHERE "id"='binding1'`); err != nil {
		t.Fatal(err)
	}
	ch.Bindings = ch.Bindings[:1]
	ch.Bindings[0].UpstreamModelID = "new"
	if err := dbrelay.UpsertEnterpriseChannels(ctx, db, []dbrelay.SharedChannelRow{ch}); err != nil {
		t.Fatal(err)
	}
	var upstream, currency string
	var in, out, count int64
	if err := db.QueryRow(`SELECT "upstreamModelId","unitCostCurrency","unitCostOverrideMicros","unitCostOutOverrideMicros",
		(SELECT count(*) FROM "ChannelModelBinding" WHERE "channelId"=?) FROM "ChannelModelBinding" WHERE "id"='binding1'`, ch.ID).Scan(&upstream, &currency, &in, &out, &count); err != nil {
		t.Fatal(err)
	}
	if upstream != "new" || currency != "USD" || in != 10 || out != 20 || count != 1 {
		t.Fatalf("异常绑定 upstream=%s currency=%s in=%d out=%d count=%d", upstream, currency, in, out, count)
	}
}

type fakeEnterpriseBridge struct {
	config.EnterpriseBridge
	sites  []config.SharedChannelSpec
	models []config.SharedModelCatalogSpec
}

func (f fakeEnterpriseBridge) ListSharedChannels(context.Context) ([]config.SharedChannelSpec, []config.SharedModelCatalogSpec, error) {
	return f.sites, f.models, nil
}

func TestEnterpriseModelPreferredChannelOverridesCostFirstAndSkipsErroredH3(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// 先写入企业用户配额账号
	if _, err := dbrelay.SyncEnterpriseAccount(ctx, db, "ent_u_10", "u10@internal.beike", "Tester", "ent_ws_10", "ent_key_10", "hash10", "ent_10", true, 50_000_000); err != nil {
		t.Fatal(err)
	}
	// 设置全局策略为 cost_first（默认也是 cost_first）
	if _, err := db.ExecContext(ctx, `UPDATE "PricingSetting" SET "strategy"='cost_first' WHERE "id"=1`); err != nil {
		t.Fatal(err)
	}

	cfg.Enterprise = fakeEnterpriseBridge{
		sites: []config.SharedChannelSpec{
			{ID: 1, Name: "Comfly", BaseURL: "https://ai.comfly.org", APIKey: "sk-comfly", ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 100, Enabled: true, LastCheckStatus: "ok"},
			{ID: 2, Name: "Soon Studio", BaseURL: "https://api.soonstudio.ai", APIKey: "sk-soon", ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 90, Enabled: true, LastCheckStatus: "ok"},
			{ID: 8, Name: "MiniMax-H3 自建推理", BaseURL: "http://127.0.0.1:6006", ProtocolMode: "minimax_h3", SupportedModels: []string{"minimax-h3-image"}, Priority: 135, Enabled: true, LastCheckStatus: "error"},
		},
		models: []config.SharedModelCatalogSpec{
			{ModelID: "gpt-image-2", DisplayName: "GPT-Image-2", Modality: "image", Vendor: "openai", Enabled: true, PreferredSiteIDs: []int64{2, 1}},
			{ModelID: "minimax-h3-image", DisplayName: "MiniMax-H3-Image", Modality: "image", Vendor: "minimax", Enabled: true},
		},
	}

	if err := SyncEnterpriseChannels(ctx, cfg); err != nil {
		t.Fatalf("SyncEnterpriseChannels failed: %v", err)
	}

	// 验证即使 Comfly 权重更高，gpt-image-2 仍优先路由至模型指定的 Soon Studio (ent_site_2)
	route, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID:       "ent_u_10",
		Modality:     "image",
		RawModel:     "cloud:gpt-image-2",
		SubmissionID: "sub-pref-1",
	})
	if err != nil {
		t.Fatalf("ResolveRoute gpt-image-2 failed: %v", err)
	}
	if route.ChannelID != "ent_site_2" {
		t.Fatalf("期望优先路由至 ent_site_2 (Soon Studio)，实际=%s", route.ChannelID)
	}

	// 验证探测异常的 MiniMax-H3 自建推理 (ent_site_8) 已被跳过，minimax-h3-image 自动走聚合通道
	h3Route, err := ResolveRoute(ctx, cfg, relaydomain.RouteRequest{
		UserID:       "ent_u_10",
		Modality:     "image",
		RawModel:     "cloud:minimax-h3-image",
		SubmissionID: "sub-pref-h3",
	})
	if err != nil {
		t.Fatalf("ResolveRoute minimax-h3-image failed: %v", err)
	}
	if h3Route.ChannelID == "ent_site_8" {
		t.Fatalf("探活异常的 ent_site_8 不应参与调度，实际=%s", h3Route.ChannelID)
	}
}

func TestSettlementUsesSnapshotAndCapsCharge(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		tokens, charge, overage int64
	}{
		{"缺少用量全额预扣", 0, 1_000, 0},
		{"结算保留其他预扣", 30_000, 2_000, 28_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, db, route := pendingTestReservation(t)
			snapshot, err := json.Marshal(relaydomain.ModelPrice{Billing: "token", PriceInMicros: 1_000_000})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE "Reservation" SET "priceSnapshotJson"=? WHERE "id"=?`, string(snapshot), route.ReservationID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE "PlatformKey" SET "microsTotal"=2500,"microsReserved"=1500 WHERE "id"=?`, route.KeyID); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := SettleCall(t.Context(), cfg, route, relaydomain.Settlement{Success: true, PromptTokens: tc.tokens}); err != nil {
					t.Fatal(err)
				}
			}
			var settled, overage, used, reserved, charged int64
			if err := db.QueryRow(`SELECT r."settledMicros",r."overageMicros",k."microsUsed",k."microsReserved",
				(SELECT -SUM("micros") FROM "KeyLedger" WHERE "refId"=r."id")
				FROM "Reservation" r JOIN "PlatformKey" k ON k."id"=r."keyId" WHERE r."id"=?`, route.ReservationID).Scan(&settled, &overage, &used, &reserved, &charged); err != nil {
				t.Fatal(err)
			}
			if settled != tc.charge || overage != tc.overage || used != tc.charge || reserved != 500 || charged != tc.charge {
				t.Fatalf("结算=%d 超额=%d 已用=%d 预扣=%d 流水扣减=%d", settled, overage, used, reserved, charged)
			}
		})
	}
}
