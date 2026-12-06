package relay

import (
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestCalibrateEnterpriseHistoricalLogsPreservesPaidH3AndTightensKeyLedger(t *testing.T) {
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

	const aigcUID = int64(99)
	entIdentity := &config.EnterpriseIdentity{
		AIGCUserID:    aigcUID,
		Username:      "calib_tester",
		Nickname:      "校准测试员",
		YuntuEnabled:  true,
		AiQuotaMicros: 50_000_000,
	}
	if _, err := SyncEnterpriseUser(ctx, cfg, entIdentity); err != nil {
		t.Fatal(err)
	}
	userID := EnterpriseUserID(aigcUID)
	keyID := EnterpriseKeyID(aigcUID)
	ts := nowTS()

	// 准备付费渠道（Comfly）与多个自建免扣费渠道（nvidia_selfhost / 回环 :6007 / 名称含 英伟达自建）
	if _, err := db.ExecContext(ctx, `
		INSERT INTO "RelayChannel" (
			"id", "name", "protocol", "billingCurrency", "quotaPerUsd", "baseUrl",
			"costFactor", "priority", "weight", "status", "createdAt", "updatedAt"
		) VALUES
		('ent_site_paid', 'Comfly 商业中转', 'openai', 'CNY', 500000, 'https://ai.comfly.org', 1.0, 100, 100, 'enabled', ?, ?),
		('ent_site_self_nv', 'GPU-Worker', 'nvidia_selfhost', 'CNY', 500000, 'https://gpu.internal.example', 1.0, 130, 100, 'enabled', ?, ?),
		('ent_site_self_loop', '本地隧道', 'openai', 'CNY', 500000, 'http://127.0.0.1:6007', 1.0, 130, 100, 'enabled', ?, ?),
		('ent_site_self_name', '英伟达自建-备用', 'openai', 'CNY', 500000, 'https://custom-proxy.example', 1.0, 130, 100, 'enabled', ?, ?)
	`, ts, ts, ts, ts, ts, ts, ts, ts); err != nil {
		t.Fatal(err)
	}

	const (
		paidTS     = "2026-12-02T10:00:00.000Z"
		selfNvTS   = "2026-12-02T10:05:00.000Z"
		selfLoopTS = "2026-12-02T10:06:00.000Z"
		selfNameTS = "2026-12-02T10:07:00.000Z"
		deletedTS  = "2026-12-02T10:08:00.000Z"
	)

	// 写入：
	// 1. 付费渠道的 minimax-h3-image 消费 2 积分（2,000,000），严禁被清零；
	// 2. 同模型、同金额（-2,000,000）、不同时间的自建渠道误扣流水，验证 KeyLedger 不会因 OR "note" = ? 误伤付费记录；
	// 3. 已删除渠道（channelId 找不到记录）的 minimax-h3-image 消费，不得仅凭 model 名被清零。
	if _, err := db.ExecContext(ctx, `
		INSERT INTO "RelayLog" (
			"id", "userId", "keyId", "model", "modality", "channelId", "units",
			"rawUpstreamCost", "rawCurrency", "costSource", "pointsMicros",
			"revenueCnyMicros", "costCnyMicros", "status", "createdAt"
		) VALUES
		('log_paid_h3', ?, ?, 'minimax-h3-image', 'image', 'ent_site_paid', 1, 0.2, 'CNY', 'upstream_receipt', 2000000, 0, 200000, 'success', ?),
		('log_self_nv', ?, ?, 'minimax-h3-image', 'image', 'ent_site_self_nv', 1, 0.2, 'CNY', 'upstream_receipt', 2000000, 0, 200000, 'success', ?),
		('log_self_loop', ?, ?, 'qwen-image-2.1-turbo', 'image', 'ent_site_self_loop', 1, 0.1, 'CNY', 'upstream_receipt', 1000000, 0, 100000, 'success', ?),
		('log_self_name', ?, ?, 'minimax-h3-image', 'image', 'ent_site_self_name', 1, 0.1, 'CNY', 'upstream_receipt', 1000000, 0, 100000, 'success', ?),
		('log_deleted_paid_h3', ?, ?, 'minimax-h3-image', 'image', 'ent_site_gone', 1, 0.1, 'CNY', 'upstream_receipt', 1000000, 0, 100000, 'success', ?)
	`, userID, keyID, paidTS,
		userID, keyID, selfNvTS,
		userID, keyID, selfLoopTS,
		userID, keyID, selfNameTS,
		userID, keyID, deletedTS); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES
		('kdg_paid_h3', ?, ?, 'consume', -2000000, 0, 'rsv_paid_1', 'minimax-h3-image', ?),
		('kdg_self_nv', ?, ?, 'consume', -2000000, 0, 'rsv_self_1', 'minimax-h3-image', ?),
		('kdg_self_loop', ?, ?, 'consume', -1000000, 0, 'rsv_self_2', 'qwen-image-2.1-turbo', ?),
		('kdg_self_name', ?, ?, 'consume', -1000000, 0, 'rsv_self_3', 'minimax-h3-image', ?),
		('kdg_deleted_paid_h3', ?, ?, 'consume', -1000000, 0, 'rsv_paid_2', 'minimax-h3-image', ?)
	`, keyID, userID, paidTS,
		keyID, userID, selfNvTS,
		keyID, userID, selfLoopTS,
		keyID, userID, selfNameTS,
		keyID, userID, deletedTS); err != nil {
		t.Fatal(err)
	}

	if err := CalibrateEnterpriseHistoricalLogs(ctx, db, cfg.Root); err != nil {
		t.Fatalf("CalibrateEnterpriseHistoricalLogs failed: %v", err)
	}

	assertLog := func(id string, wantPts int64, wantSource string) {
		t.Helper()
		var pts int64
		var src string
		if err := db.QueryRowContext(ctx, `SELECT "pointsMicros", "costSource" FROM "RelayLog" WHERE "id" = ?`, id).Scan(&pts, &src); err != nil {
			t.Fatalf("query RelayLog(%s) failed: %v", id, err)
		}
		if pts != wantPts || src != wantSource {
			t.Fatalf("RelayLog(%s) got pts=%d source=%q, want pts=%d source=%q", id, pts, src, wantPts, wantSource)
		}
	}
	assertLedger := func(id string, wantMicros int64) {
		t.Helper()
		var micros int64
		if err := db.QueryRowContext(ctx, `SELECT "micros" FROM "KeyLedger" WHERE "id" = ?`, id).Scan(&micros); err != nil {
			t.Fatalf("query KeyLedger(%s) failed: %v", id, err)
		}
		if micros != wantMicros {
			t.Fatalf("KeyLedger(%s) got micros=%d, want %d", id, micros, wantMicros)
		}
	}

	// 付费渠道（含已删非自建渠道）消费完整保留
	assertLog("log_paid_h3", 2_000_000, "upstream_receipt")
	assertLedger("kdg_paid_h3", -2_000_000)
	assertLog("log_deleted_paid_h3", 1_000_000, "upstream_receipt")
	assertLedger("kdg_deleted_paid_h3", -1_000_000)

	// 自建渠道误扣全部校准清零
	assertLog("log_self_nv", 0, "self_hosted_free")
	assertLedger("kdg_self_nv", 0)
	assertLog("log_self_loop", 0, "self_hosted_free")
	assertLedger("kdg_self_loop", 0)
	assertLog("log_self_name", 0, "self_hosted_free")
	assertLedger("kdg_self_name", 0)

	used, _, ok := GetEnterpriseUserQuota(ctx, cfg, aigcUID)
	if !ok || used != 3_000_000 {
		t.Fatalf("PlatformKey.microsUsed 应仅保留付费消费 3,000,000，got used=%d ok=%v", used, ok)
	}
}
