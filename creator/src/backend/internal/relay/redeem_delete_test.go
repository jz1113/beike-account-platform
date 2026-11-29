package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"beike.local/cloud/src/backend/internal/auth"
)

func TestRedeemBatchDeleteKeepsSettledCredit(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	userID := seedTestUser(t, cfg, "settled@example.test")
	active, _ := issueTestRedeemBatch(t, cfg, 1)
	batch, codes := issueTestRedeemBatch(t, cfg, 3)
	before, err := redeemCode(ctx, cfg, userID, codes[0])
	if err != nil {
		t.Fatal(err)
	}
	// 旧版签发记录使用 unused，新版使用 active，两种未兑记录都须清理。
	if _, err := store.db.Exec(`UPDATE "RedeemCode" SET "status" = 'unused' WHERE "codeHash" = ?`, auth.HashToken(codes[1])); err != nil {
		t.Fatal(err)
	}
	if _, err := store.setRedeemBatchStatus(ctx, batch.ID, "disabled"); err != nil {
		t.Fatal(err)
	}
	if err := store.deleteRedeemBatch(ctx, batch.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.deleteRedeemBatch(ctx, batch.ID); !errors.Is(err, errRelayNoRows) {
		t.Fatalf("已保留审计记录的批次再次删除应返回不存在，实际错误 %v", err)
	}

	list := redeemRequest(AdminRedeemBatchesList(cfg), "", "", "203.0.113.1", "", "")
	assertRedeemStatus(t, list, http.StatusOK)
	var out struct{ Batches []redeemBatch }
	if err := json.Unmarshal(list.Body.Bytes(), &out); err != nil || len(out.Batches) != 1 || out.Batches[0] != active {
		t.Fatal("列表应只剩未删除的批次")
	}
	restore := redeemRequest(AdminRedeemBatchStatus(cfg), "", "", "203.0.113.1", batch.ID, `{"status":"active"}`)
	assertRedeemStatus(t, restore, http.StatusNotFound)
	handler := UserRedeemCode(cfg)
	for _, code := range codes {
		w := redeemRequest(handler, userID, "", "203.0.113.1", "", fmt.Sprintf(`{"code":%q}`, code))
		assertRedeemStatus(t, w, http.StatusBadRequest)
	}

	var status string
	var redeemed, remaining, ledgers int
	if err := store.db.QueryRow(`SELECT "status", "redeemedCount",
		(SELECT COUNT(*) FROM "RedeemCode" WHERE "batchId" = b."id"),
		(SELECT COUNT(*) FROM "KeyLedger" WHERE "kind" = 'redeem')
		FROM "RedeemBatch" b WHERE "id" = ?`, batch.ID).Scan(&status, &redeemed, &remaining, &ledgers); err != nil {
		t.Fatal(err)
	}
	if status != "deleted" || redeemed != 1 || remaining != 1 || ledgers != 1 {
		t.Fatalf("删除后状态 %q，核销数 %d，剩余卡密 %d，流水 %d", status, redeemed, remaining, ledgers)
	}
	var micros, paidCents int64
	if err := store.db.QueryRow(`SELECT l."micros", l."paidCents" FROM "RedeemCode" c
		JOIN "KeyLedger" l ON l."refId" = c."id" AND l."keyId" = c."redeemedByKeyId" AND l."userId" = c."redeemedByUserId"
		WHERE c."batchId" = ? AND c."codeHash" = ? AND c."status" = 'redeemed' AND c."redeemedAt" <> ''
		AND l."kind" = 'redeem' AND l."keyId" = ? AND l."userId" = ?`,
		batch.ID, auth.HashToken(codes[0]), before.ActiveKey.ID, userID).Scan(&micros, &paidCents); err != nil {
		t.Fatal(err)
	}
	after, err := GetPlatformKeyByID(ctx, store.db, before.ActiveKey.ID)
	if err != nil || after != before.ActiveKey || micros != 1_250_000 || paidCents != 36 {
		t.Fatalf("删除影响已入账的余额或流水，流水积分微单位 %d，实收分 %d，读取错误 %v", micros, paidCents, err)
	}
}

func TestRedeemBatchDeleteRollsBackAndCanRetry(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	batch, _ := issueTestRedeemBatch(t, cfg, 2)
	if _, err := store.db.Exec(`CREATE TRIGGER "test_delete_rollback" BEFORE DELETE ON "RedeemBatch"
		BEGIN SELECT RAISE(ABORT, '模拟批次删除失败'); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.deleteRedeemBatch(ctx, batch.ID); err == nil {
		t.Fatal("数据库删除失败时应返回错误")
	}
	var status string
	var codes int
	if err := store.db.QueryRow(`SELECT b."status", COUNT(c."id") FROM "RedeemBatch" b
		JOIN "RedeemCode" c ON c."batchId" = b."id" AND c."status" = 'active' WHERE b."id" = ? GROUP BY b."id"`,
		batch.ID).Scan(&status, &codes); err != nil || status != "active" || codes != 2 {
		t.Fatalf("失败后批次及卡密应恢复原状，状态 %q，卡密 %d，读取错误 %v", status, codes, err)
	}
	if _, err := store.db.Exec(`DROP TRIGGER "test_delete_rollback"`); err != nil {
		t.Fatal(err)
	}
	if err := store.deleteRedeemBatch(ctx, batch.ID); err != nil {
		t.Fatal(err)
	}
	var batches int
	if err := store.db.QueryRow(`SELECT (SELECT COUNT(*) FROM "RedeemBatch" WHERE "id" = ?),
		(SELECT COUNT(*) FROM "RedeemCode" WHERE "batchId" = ?)`, batch.ID, batch.ID).Scan(&batches, &codes); err != nil || batches != 0 || codes != 0 {
		t.Fatalf("重试应清除整批未兑记录，批次 %d，卡密 %d，读取错误 %v", batches, codes, err)
	}
}

func TestRedeemBatchDeleteRacesWithRedemption(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	batch, codes := issueTestRedeemBatch(t, cfg, 1)
	userID := seedTestUser(t, cfg, "concurrent@example.test")
	start := make(chan struct{})
	redemption := make(chan error, 1)
	go func() {
		<-start
		_, err := redeemCode(ctx, cfg, userID, codes[0])
		redemption <- err
	}()
	close(start)
	deleteErr := store.deleteRedeemBatch(ctx, batch.ID)
	redeemErr := <-redemption
	if deleteErr != nil {
		t.Fatal(deleteErr)
	}
	want := 0
	if redeemErr == nil {
		want = 1
	} else if !errors.Is(redeemErr, errRedeemUnavailable) {
		t.Fatal(redeemErr)
	}
	if _, err := redeemCode(ctx, cfg, userID, codes[0]); !errors.Is(err, errRedeemUnavailable) {
		t.Fatalf("删除完成后应禁止再兑换，实际错误 %v", err)
	}
	var batches, remainingCodes, ledgerCount int
	var balance int64
	if err := store.db.QueryRow(`SELECT (SELECT COUNT(*) FROM "RedeemBatch" WHERE "status" = 'deleted' AND "redeemedCount" = 1),
		(SELECT COUNT(*) FROM "RedeemCode"), (SELECT COUNT(*) FROM "KeyLedger" WHERE "kind" = 'redeem'),
		(SELECT COALESCE(SUM("purchasedMicros"), 0) FROM "PlatformKey")`).Scan(&batches, &remainingCodes, &ledgerCount, &balance); err != nil {
		t.Fatal(err)
	}
	if batches != want || remainingCodes != want || ledgerCount != want || balance != int64(want)*1_250_000 {
		t.Fatalf("并发核销成功数 %d，封存批次 %d，剩余卡密 %d，流水 %d，余额 %d", want, batches, remainingCodes, ledgerCount, balance)
	}
}
