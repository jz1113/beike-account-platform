package relay

import (
	"errors"
	"math"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
)

func TestDeleteRevokedPlatformKeyGuardsAndSyncBehavior(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// 1. 先开通企业账号，生成 User + PlatformKey + 一条流水
	if _, err := dbrelay.SyncEnterpriseAccount(
		ctx, db, "ent_u_7", "mapp@internal.beike", "马培培", "ent_ws_7",
		"ent_key_7", "hash_ent_7", "ent_7", true, 2_000_000_000,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES ('kdg_test_7', 'ent_key_7', 'ent_u_7', 'grant', 2000000000, 0, '', '测试发放', ?)
	`, nowTS()); err != nil {
		t.Fatal(err)
	}

	// 2. 未吊销前禁止删除
	if err := DeleteRevokedPlatformKey(ctx, db, "ent_key_7"); !errors.Is(err, ErrPlatformKeyNotRevoked) {
		t.Fatalf("未吊销卡密预期返回 ErrPlatformKeyNotRevoked，实际: %v", err)
	}

	// 3. 吊销但存在在途预扣（microsReserved > 0）时禁止删除
	if _, err := db.ExecContext(ctx, `
		UPDATE "PlatformKey" SET "status" = 'revoked', "microsReserved" = 1000 WHERE "id" = 'ent_key_7'
	`); err != nil {
		t.Fatal(err)
	}
	if err := DeleteRevokedPlatformKey(ctx, db, "ent_key_7"); !errors.Is(err, ErrPlatformKeyHasPendingReservation) {
		t.Fatalf("有在途预扣时预期返回 ErrPlatformKeyHasPendingReservation，实际: %v", err)
	}

	// 4. microsReserved 清零但仍有未完结 Reservation 记录时禁止删除
	if _, err := db.ExecContext(ctx, `
		UPDATE "PlatformKey" SET "microsReserved" = 0 WHERE "id" = 'ent_key_7'
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO "Reservation" ("id", "submissionId", "userId", "keyId", "channelId", "reservedMicros", "status", "createdAt", "updatedAt")
		VALUES ('res_7', 'sub_7', 'ent_u_7', 'ent_key_7', 'ch_1', 100, 'holding_for_provider', ?, ?)
	`, nowTS(), nowTS()); err != nil {
		t.Fatal(err)
	}
	if err := DeleteRevokedPlatformKey(ctx, db, "ent_key_7"); !errors.Is(err, ErrPlatformKeyHasPendingReservation) {
		t.Fatalf("存在在途 Reservation 时预期返回 ErrPlatformKeyHasPendingReservation，实际: %v", err)
	}

	// 5. 预扣结清后删除成功，且关联 User.activeKeyId 清空、KeyLedger 清理
	if _, err := db.ExecContext(ctx, `UPDATE "Reservation" SET "status" = 'settled' WHERE "id" = 'res_7'`); err != nil {
		t.Fatal(err)
	}
	if err := DeleteRevokedPlatformKey(ctx, db, "ent_key_7"); err != nil {
		t.Fatalf("已吊销卡密删除失败: %v", err)
	}
	if err := DeleteRevokedPlatformKey(ctx, db, "ent_key_7"); !errors.Is(err, ErrPlatformKeyNotFound) {
		t.Fatalf("重复删除预期返回 ErrPlatformKeyNotFound，实际: %v", err)
	}

	var keyCount, ledgerCount int
	var activeKeyID string
	_ = db.QueryRowContext(ctx, `SELECT COUNT(1) FROM "PlatformKey" WHERE "id" = 'ent_key_7'`).Scan(&keyCount)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(1) FROM "KeyLedger" WHERE "keyId" = 'ent_key_7'`).Scan(&ledgerCount)
	_ = db.QueryRowContext(ctx, `SELECT "activeKeyId" FROM "User" WHERE "id" = 'ent_u_7'`).Scan(&activeKeyID)
	if keyCount != 0 || ledgerCount != 0 || activeKeyID != "" {
		t.Fatalf("删除残留异常: keyCount=%d ledgerCount=%d activeKeyID=%q", keyCount, ledgerCount, activeKeyID)
	}

	// 6. 未开通云图权限再次同步时，不会自动复活已删掉的 PlatformKey；仅当重新开通时才新建
	if _, err := dbrelay.SyncEnterpriseAccount(
		ctx, db, "ent_u_7", "mapp@internal.beike", "马培培", "ent_ws_7",
		"ent_key_7", "hash_ent_7", "ent_7", false, 2_000_000_000,
	); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRowContext(ctx, `SELECT COUNT(1) FROM "PlatformKey" WHERE "id" = 'ent_key_7'`).Scan(&keyCount)
	if keyCount != 0 {
		t.Fatalf("未开通权限的企业账号同步不应重新创建已删除卡密，实际数量=%d", keyCount)
	}

	if _, err := dbrelay.SyncEnterpriseAccount(
		ctx, db, "ent_u_7", "mapp@internal.beike", "马培培", "ent_ws_7",
		"ent_key_7", "hash_ent_7", "ent_7", true, 2_000_000_000,
	); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRowContext(ctx, `SELECT COUNT(1) FROM "PlatformKey" WHERE "id" = 'ent_key_7'`).Scan(&keyCount)
	if keyCount != 1 {
		t.Fatalf("重新开通云图权限后应能重建账本卡密，实际数量=%d", keyCount)
	}
}

func TestPlatformKeyNumericGuardsAndProportionalGrantMigration(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, bad := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1), 1e-9, 1e15} {
		if _, _, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{Points: bad}); err == nil {
			t.Fatalf("CreatePlatformKey accepted invalid points=%v", bad)
		}
	}
	for _, bad := range []adminRechargeInput{
		{AmountRaw: 0, AmountYuan: 0},
		{AmountRaw: -1, AmountYuan: 1},
		{AmountYuan: math.NaN()},
		{AmountYuan: math.Inf(1)},
		{AmountYuan: 1e15},
		{AmountYuan: 0.0001},
	} {
		if _, err := validateChannelRecharge(bad); err == nil {
			t.Fatalf("validateChannelRecharge accepted invalid input=%+v", bad)
		}
	}

	// 验证 ReplaceAndMigrateKey 按比例同步迁移 grantMicros 与 purchasedMicros
	created, _, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{Points: 200, PaidCents: 1500})
	if err != nil {
		t.Fatal(err)
	}
	// 设为 50 赠额 + 150 实购 = 200 总积分，已消耗 100 积分 -> 剩余 100 积分应迁出 25 赠额 + 75 实购
	if _, err := db.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "grantMicros" = 50000000, "purchasedMicros" = 150000000, "microsUsed" = 100000000
		WHERE "id" = ?
	`, created.ID); err != nil {
		t.Fatal(err)
	}
	migrated, _, migratedMicros, err := ReplaceAndMigrateKey(ctx, db, created.ID, "比例迁移测试")
	if err != nil {
		t.Fatal(err)
	}
	if migratedMicros != 100_000_000 || migrated.GrantMicros != 25_000_000 || migrated.PurchasedMicros != 75_000_000 {
		t.Fatalf("unexpected migrated split: micros=%d grant=%d purchased=%d", migratedMicros, migrated.GrantMicros, migrated.PurchasedMicros)
	}
	oldRec, err := GetPlatformKeyByID(ctx, db, created.ID)
	if err != nil || oldRec.GrantMicros != 25_000_000 || oldRec.PurchasedMicros != 75_000_000 {
		t.Fatalf("unexpected remaining old key split: %+v err=%v", oldRec, err)
	}
}
