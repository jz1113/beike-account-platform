package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
)

func redeemRequest(handler http.Handler, userID, accountType, ip, id, body string) *httptest.ResponseRecorder {
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	r := httptest.NewRequest(method, "/", strings.NewReader(body))
	r.RemoteAddr = ip + ":12345"
	r.SetPathValue("id", id)
	ctx := httpx.WithUserID(r.Context(), userID)
	if accountType != "" {
		ctx = httpx.WithEnterpriseIdentity(ctx, accountType, "")
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r.WithContext(ctx))
	return w
}

func assertRedeemStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("响应状态 = %d，预期 %d", w.Code, want)
	}
}

func issueTestRedeemBatch(t *testing.T, cfg config.Config, count int) (redeemBatch, []string) {
	t.Helper()
	w := redeemRequest(AdminRedeemBatchCreate(cfg), "", "", "203.0.113.1", "",
		fmt.Sprintf(`{"name":"测试批次","points":1.25,"count":%d,"paidCents":36,"note":"测试"}`, count))
	assertRedeemStatus(t, w, http.StatusCreated)
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("签发响应缺少 no-store")
	}
	var payload struct {
		Batch redeemBatch
		Codes []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Batch.ID == "" || payload.Batch.Count != count || len(payload.Codes) != count {
		t.Fatal("签发数量或批次标识错误")
	}
	return payload.Batch, payload.Codes
}

func TestRedeemBatchStoresOnlyDigests(t *testing.T) {
	cfg := setupRelayTestDB(t)
	batch, codes := issueTestRedeemBatch(t, cfg, 500)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()

	list := redeemRequest(AdminRedeemBatchesList(cfg), "", "", "203.0.113.1", "", "")
	assertRedeemStatus(t, list, http.StatusOK)
	var payload struct{ Batches []redeemBatch }
	if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil || len(payload.Batches) != 1 || payload.Batches[0] != batch {
		t.Fatal("批次列表应返回签发汇总")
	}

	format := regexp.MustCompile(`^bk_rdm_[A-Z2-7]{20}$`)
	seen := make(map[string]bool)
	var data [][]byte
	for _, path := range []string{cfg.SQLiteFile(), cfg.SQLiteFile() + "-wal"} {
		raw, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		data = append(data, raw)
	}
	for _, code := range codes {
		if !format.MatchString(code) || seen[code] {
			t.Fatal("卡密格式错误或发生重复")
		}
		seen[code] = true
		hash := auth.HashToken(code)
		var prefix string
		var micros, cents int64
		if err := store.db.QueryRow(`SELECT "codePrefix", "faceValueMicros", "paidCents" FROM "RedeemCode" WHERE "codeHash" = ? AND "batchId" = ?`,
			hash, batch.ID).Scan(&prefix, &micros, &cents); err != nil {
			t.Fatal(err)
		}
		if prefix != code[:len(redeemCodePrefix)+3] || micros != 1_250_000 || cents != 36 {
			t.Fatal("存储前缀、积分或实收金额错误")
		}
		if strings.Contains(list.Body.String(), code) || strings.Contains(list.Body.String(), hash) ||
			bytes.Contains(data[0], []byte(code)) || bytes.Contains(data[1], []byte(code)) {
			t.Fatal("已签发卡密或摘要泄露")
		}
	}
}

func TestRedeemBatchValidation(t *testing.T) {
	cfg := setupRelayTestDB(t)
	handler := AdminRedeemBatchCreate(cfg)
	for _, body := range []string{
		`{"name":" ","points":1,"count":1}`,
		`{"name":"批次","points":0.009,"count":1}`,
		`{"name":"批次","points":1e30,"count":1}`,
		`{"name":"批次","points":1,"count":0}`,
		`{"name":"批次","points":1,"count":501}`,
		`{"name":"批次","points":1,"count":1.5}`,
		`{"name":"批次","points":1,"count":1,"paidCents":-1}`,
		`{"name":"批次","points":1,"count":1,"expiresAt":"无效"}`,
		`{"name":"批次","points":1,"count":1,"expiresAt":"2000-01-01"}`,
		`{"name":"批次","points":1,"count":1,"note":"` + strings.Repeat("测", 501) + `"}`,
		`{"name":"批次","points":1,"count":1}{"extra":true}`,
	} {
		assertRedeemStatus(t, redeemRequest(handler, "", "", "203.0.113.1", "", body), http.StatusBadRequest)
	}
}

func TestRedeemStandaloneLifecycle(t *testing.T) {
	cfg := setupRelayTestDB(t)
	userID := seedTestUser(t, cfg, "redeem@example.test")
	batch, codes := issueTestRedeemBatch(t, cfg, 2)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()

	handler := UserRedeemCode(cfg)
	redeem := func(code string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := redeemRequest(handler, userID, "", "203.0.113.1", "", fmt.Sprintf(`{"code":%q}`, code))
		assertRedeemStatus(t, w, want)
		return w
	}
	setStatus := func(status string) {
		t.Helper()
		assertRedeemStatus(t, redeemRequest(AdminRedeemBatchStatus(cfg), "", "", "203.0.113.1", batch.ID,
			fmt.Sprintf(`{"status":%q}`, status)), http.StatusOK)
	}

	setStatus("disabled")
	redeem(codes[0], http.StatusBadRequest)
	setStatus("active")
	if _, err := store.db.Exec(`UPDATE "RedeemCode" SET "status" = 'unused' WHERE "codeHash" = ?`, auth.HashToken(codes[0])); err != nil {
		t.Fatal(err)
	}
	w := redeem("  "+codes[0]+"  ", http.StatusOK)
	var out redeemReceipt
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	key := out.ActiveKey
	if out.Points != 1.25 || key.BoundUserID != userID || key.GrantPoints != 0 || key.PurchasedPoints != 1.25 ||
		key.MicrosAvailable != 1_250_000 || key.PaidCents != 36 || key.Status != "active" {
		t.Fatalf("兑换回执错误：%+v", out)
	}
	redeem(codes[0], http.StatusBadRequest)
	redeem("bk_rdm_invalid", http.StatusBadRequest)

	// 批次与单张卡密的有效期均独立生效。
	for _, table := range []string{"RedeemBatch", "RedeemCode"} {
		if _, err := store.db.Exec(`UPDATE "` + table + `" SET "expiresAt" = '2000-01-01'`); err != nil {
			t.Fatal(err)
		}
		redeem(codes[1], http.StatusBadRequest)
		if _, err := store.db.Exec(`UPDATE "` + table + `" SET "expiresAt" = ''`); err != nil {
			t.Fatal(err)
		}
	}
	account := redeemRequest(UserAccount(cfg), userID, "", "203.0.113.1", "", "")
	assertRedeemStatus(t, account, http.StatusOK)
	var readBack struct{ ActiveKey PlatformKeyRecord }
	if err := json.Unmarshal(account.Body.Bytes(), &readBack); err != nil ||
		readBack.ActiveKey.ID != key.ID || readBack.ActiveKey.PurchasedPoints != 1.25 || readBack.ActiveKey.GrantPoints != 0 {
		t.Fatal("账户接口缺少已绑定账本及额度分项")
	}
}

func TestRedeemEnterpriseCustomerUsesSyncedLedger(t *testing.T) {
	cfg := setupRelayTestDB(t)
	cfg.Enterprise = accountingEnterpriseBridge{}
	ctx := t.Context()
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	const userID, keyID = "ent_u_42", "ent_key_42"
	syncGrant := func(grant int64) dbrelay.EnterpriseAccountSnapshot {
		t.Helper()
		result, err := dbrelay.SyncEnterpriseAccount(ctx, store.db, userID, "enterprise-redeem@example.test", "测试用户",
			"workspace", keyID, "fixture-redeem-hash", "fixture", true, grant)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	syncGrant(4_000_000)
	if _, _, err := TopupPlatformKey(ctx, store.db, keyID, 2, 10, "测试充值"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`UPDATE "PlatformKey" SET "microsUsed" = 100000, "microsReserved" = 200000 WHERE "id" = ?`, keyID); err != nil {
		t.Fatal(err)
	}
	_, codes := issueTestRedeemBatch(t, cfg, 1)
	handler := UserRedeemCode(cfg)
	body := fmt.Sprintf(`{"code":%q}`, codes[0])
	assertRedeemStatus(t, redeemRequest(handler, "", "", "203.0.113.1", "", body), http.StatusUnauthorized)
	for _, accountType := range []string{"internal", "supplier", ""} {
		assertRedeemStatus(t, redeemRequest(handler, userID, accountType, "203.0.113.1", "", body), http.StatusForbidden)
	}
	w := redeemRequest(handler, userID, "c_user", "203.0.113.1", "", body)
	assertRedeemStatus(t, w, http.StatusOK)
	var receipt redeemReceipt
	if err := json.Unmarshal(w.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	key := receipt.ActiveKey
	if key.ID != keyID || key.GrantPoints != 4 || key.PurchasedPoints != 3.25 || key.PointsTotal != 7.25 ||
		key.PointsAvailable != 6.95 || key.PaidCents != 46 {
		t.Fatalf("已同步账本叠加结果错误：%+v", key)
	}
	if snap := syncGrant(5_000_000); snap.MicrosTotal != 8_250_000 || snap.MicrosUsed != 100_000 || snap.MicrosReserved != 200_000 {
		t.Fatalf("同步后积分账本错误：%+v", snap)
	}
}

func TestRedeemConcurrentAndRollback(t *testing.T) {
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	userID := seedTestUser(t, cfg, "redeem-race@example.test")
	batch, codes := issueTestRedeemBatch(t, cfg, 2)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()

	if _, err := store.db.Exec(`CREATE TRIGGER "test_redeem_rollback" BEFORE INSERT ON "KeyLedger"
		WHEN NEW."kind" = 'redeem' BEGIN SELECT RAISE(ABORT, '模拟写入流水失败'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := redeemCode(ctx, cfg, userID, codes[0]); err == nil {
		t.Fatal("流水写入失败应回滚")
	}
	var activeKey, codeStatus string
	var keyCount int
	if err := store.db.QueryRow(`SELECT "activeKeyId", (SELECT COUNT(*) FROM "PlatformKey"),
		(SELECT "status" FROM "RedeemCode" WHERE "codeHash" = ?) FROM "User" WHERE "id" = ?`,
		auth.HashToken(codes[0]), userID).Scan(&activeKey, &keyCount, &codeStatus); err != nil {
		t.Fatal(err)
	}
	if activeKey != "" || keyCount != 0 || codeStatus != "active" {
		t.Fatal("事务失败后遗留了绑定、账本或核销状态")
	}
	if _, err := store.db.Exec(`DROP TRIGGER "test_redeem_rollback"`); err != nil {
		t.Fatal(err)
	}

	const attempts = 20
	var group sync.WaitGroup
	start := make(chan struct{})
	results := make(chan error, attempts)
	for i := range attempts {
		group.Go(func() {
			<-start
			_, err := redeemCode(ctx, cfg, userID, codes[i%len(codes)])
			results <- err
		})
	}
	close(start)
	group.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, errRedeemUnavailable) {
			t.Fatal(err)
		}
	}
	if success != len(codes) {
		t.Fatalf("预期每张卡仅核销一次，实际成功 %d 次", success)
	}

	var redeemedCount, ledgerCount, paidCents int
	var micros int64
	if err := store.db.QueryRow(`SELECT b."redeemedCount", COUNT(l."id"), SUM(l."micros"), SUM(l."paidCents"), COUNT(DISTINCT l."keyId")
		FROM "RedeemBatch" b JOIN "RedeemCode" c ON c."batchId" = b."id"
		JOIN "KeyLedger" l ON l."refId" = c."id" AND l."kind" = 'redeem' WHERE b."id" = ?`, batch.ID).
		Scan(&redeemedCount, &ledgerCount, &micros, &paidCents, &keyCount); err != nil {
		t.Fatal(err)
	}
	if redeemedCount != 2 || ledgerCount != 2 || micros != 2_500_000 || paidCents != 72 || keyCount != 1 {
		t.Fatal("并发核销后的批次或账本流水不一致")
	}
}

func TestRedeemFailureLimitsUserAndIP(t *testing.T) {
	cfg := setupRelayTestDB(t)
	userID := seedTestUser(t, cfg, "redeem-limit@example.test")
	handler := UserRedeemCode(cfg)
	check := func(user, ip string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := redeemRequest(handler, user, "", ip, "", `{"code":"无效卡密"}`)
		assertRedeemStatus(t, w, status)
		return w
	}
	for i := range redeemUserLimit {
		check(userID, "203.0.113."+strconv.Itoa(i+1), http.StatusBadRequest)
	}
	w := check(userID, "203.0.113.10", http.StatusTooManyRequests)
	if seconds, err := strconv.Atoi(w.Header().Get("Retry-After")); err != nil || seconds < 1 || seconds > int(redeemAttemptTTL.Seconds()) {
		t.Fatal("限流响应缺少有效 Retry-After")
	}
	for i := range redeemIPLimit {
		check("轮换用户"+strconv.Itoa(i), "203.0.113.20", http.StatusBadRequest)
	}
	check("新用户", "203.0.113.20", http.StatusTooManyRequests)
	check("新用户", "203.0.113.21", http.StatusBadRequest)

	limiter := redeemFailureLimiter{attempts: make(map[string]*redeemAttemptWindow)}
	now := time.Now()
	for range redeemUserLimit {
		finish, _ := limiter.start(userID, "203.0.113.30", now)
		if finish == nil {
			t.Fatal("并发占位过早限流")
		}
	}
	if _, wait := limiter.start(userID, "203.0.113.31", now); wait != redeemAttemptTTL {
		t.Fatal("并发请求绕过限流")
	}
	finish, _ := limiter.start(userID, "203.0.113.30", now.Add(redeemAttemptTTL))
	if finish == nil {
		t.Fatal("限流窗口到期后应恢复")
	}
	finish(false)
	if len(limiter.attempts) != 0 {
		t.Fatal("成功请求应归还失败额度")
	}
}
