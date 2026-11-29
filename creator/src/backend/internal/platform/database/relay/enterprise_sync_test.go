package relay_test

import (
	"database/sql"
	"path/filepath"
	"sync"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
)

const enterpriseUserID = "ent_u_42"
const enterpriseKeyID = "ent_key_42"

func enterpriseLedger(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "enterprise.db")
	if err := migrate.Run(path, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	syncEnterpriseLedger(t, db, 1_000_000)
	return db
}

func syncEnterpriseLedger(t *testing.T, db *sql.DB, grant int64) dbrelay.EnterpriseAccountSnapshot {
	t.Helper()
	snap, err := dbrelay.SyncEnterpriseAccount(t.Context(), db, enterpriseUserID, "staff@example.test",
		"员工", "workspace", enterpriseKeyID, "fixture-hash", "fixture", true, grant)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestSyncEnterpriseAccountPreservesPurchasedAndInFlightQuota(t *testing.T) {
	db := enterpriseLedger(t)
	if _, err := db.Exec(`UPDATE "PlatformKey" SET "purchasedMicros"=300000, "microsTotal"=1300000,
		"paidCents"=30, "microsUsed"=500000, "microsReserved"=200000 WHERE "id"=?`, enterpriseKeyID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		snap := syncEnterpriseLedger(t, db, 2_000_000)
		if snap.MicrosTotal != 2_300_000 || snap.MicrosUsed != 500_000 || snap.MicrosReserved != 200_000 {
			t.Fatalf("同步后账本 = %+v", snap)
		}
	}
	var grant, purchased, paid int64
	err := db.QueryRow(`SELECT "grantMicros","purchasedMicros","paidCents" FROM "PlatformKey" WHERE "id"=?`,
		enterpriseKeyID).Scan(&grant, &purchased, &paid)
	if err != nil || grant != 2_000_000 || purchased != 300_000 || paid != 30 {
		t.Fatalf("发放=%d 购买=%d 实付=%d 错误=%v", grant, purchased, paid, err)
	}
}

func TestConsumeEnterpriseQuotaReplaysOnce(t *testing.T) {
	db := enterpriseLedger(t)
	consume := func(opID string, amount int64) error {
		return dbrelay.ConsumeEnterpriseQuota(t.Context(), db, enterpriseUserID, enterpriseKeyID, amount, opID, "fixture-model", "单测")
	}
	if err := consume("operation", 1_000_001); err == nil {
		t.Fatal("余额不足时扣减成功")
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := consume("operation", 1_000_000); err != nil {
				t.Errorf("扣减或重放失败：%v", err)
			}
		})
	}
	wg.Wait()
	if err := consume("another-operation", 1); err == nil {
		t.Fatal("余额耗尽后仍能扣减")
	}
	var used, entries, delta int64
	err := db.QueryRow(`SELECT "microsUsed", (SELECT COUNT(*) FROM "KeyLedger" WHERE "keyId"=?),
		(SELECT COALESCE(SUM("micros"),0) FROM "KeyLedger" WHERE "keyId"=?)
		FROM "PlatformKey" WHERE "id"=?`, enterpriseKeyID, enterpriseKeyID, enterpriseKeyID).Scan(&used, &entries, &delta)
	if err != nil || used != 1_000_000 || entries != 1 || delta != -1_000_000 {
		t.Fatalf("已用=%d 流水数=%d 流水变动=%d 错误=%v", used, entries, delta, err)
	}
}
