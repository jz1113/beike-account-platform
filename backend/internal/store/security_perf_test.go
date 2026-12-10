package store

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func openSecurityTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := New(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open test store failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestPerfCacheSingleflightPanicAndError(t *testing.T) {
	st := openSecurityTestStore(t)

	// 1. leader panic 不得造成其他等待协程永久死锁，且后续请求可正常加载
	started := make(chan struct{})
	release := make(chan struct{})
	var waiterErrs sync.Map
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() { _ = recover() }()
		_, _ = cacheLoadWithSeq[string](st, "panic_key", time.Minute, false, func() (string, error) {
			close(started)
			<-release
			panic("boom")
		})
	}()

	<-started
	for i := 0; i < 4; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := cacheLoadWithSeq[string](st, "panic_key", time.Minute, false, func() (string, error) {
				return "unexpected", nil
			})
			waiterErrs.Store(idx, err)
		}()
	}
	time.Sleep(25 * time.Millisecond)
	close(release)

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("singleflight waiter deadlocked after leader panic")
	}
	for i := 0; i < 4; i++ {
		v, ok := waiterErrs.Load(i)
		if !ok || v == nil {
			t.Fatalf("waiter %d expected non-nil error after leader panic", i)
		}
	}

	got, err := cacheLoadWithSeq[string](st, "panic_key", time.Minute, false, func() (string, error) {
		return "recovered-ok", nil
	})
	if err != nil || got != "recovered-ok" {
		t.Fatalf("subsequent load after panic failed: val=%q err=%v", got, err)
	}

	// 2. leader 返回 error 时，并发等待者直接复用错误，禁止惊群重复调用 loader
	var calls atomic.Int32
	errStarted := make(chan struct{})
	errRelease := make(chan struct{})
	wantErr := errors.New("upstream db error")

	var wg2 sync.WaitGroup
	wg2.Add(1)
	go func() {
		defer wg2.Done()
		_, _ = cacheLoadWithSeq[string](st, "err_key", time.Minute, false, func() (string, error) {
			calls.Add(1)
			close(errStarted)
			<-errRelease
			return "", wantErr
		})
	}()

	<-errStarted
	errCh := make(chan error, 5)
	for i := 0; i < 5; i++ {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			_, e := cacheLoadWithSeq[string](st, "err_key", time.Minute, false, func() (string, error) {
				calls.Add(1)
				return "should-not-run", nil
			})
			errCh <- e
		}()
	}
	time.Sleep(25 * time.Millisecond)
	close(errRelease)
	wg2.Wait()
	close(errCh)

	if calls.Load() != 1 {
		t.Fatalf("expected singleflight loader to run exactly once on error, ran %d times", calls.Load())
	}
	for e := range errCh {
		if !errors.Is(e, wantErr) {
			t.Fatalf("expected waiter error %v, got %v", wantErr, e)
		}
	}
}

func TestDeleteUserAtomicLastAdminGuard(t *testing.T) {
	st := openSecurityTestStore(t)

	users, err := st.ListUsers()
	if err != nil || len(users) == 0 {
		t.Fatalf("expected seeded admin user: %v", err)
	}
	var admin1ID int64
	for _, u := range users {
		if u.Role == "admin" {
			admin1ID = u.ID
			break
		}
	}
	if admin1ID == 0 {
		t.Fatal("missing initial admin")
	}

	admin2, err := st.CreateUser(model.User{
		Username: "second_admin",
		Nickname: "二号管理员",
		Role:     "admin",
		BizLine:  "all",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create second admin failed: %v", err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, id := range []int64{admin1ID, admin2.ID} {
		uid := id
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- st.DeleteUser(uid)
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var okCount, errCount int
	for e := range results {
		if e == nil {
			okCount++
		} else {
			errCount++
		}
	}
	if okCount != 1 || errCount != 1 {
		t.Fatalf("expected exactly 1 delete success and 1 last-admin refusal, got ok=%d err=%d", okCount, errCount)
	}

	after, _ := st.ListUsers()
	remainingAdmins := 0
	for _, u := range after {
		if u.Role == "admin" {
			remainingAdmins++
		}
	}
	if remainingAdmins != 1 {
		t.Fatalf("expected exactly 1 remaining admin, got %d", remainingAdmins)
	}
}

func TestFindActiveInboundKeyRejectsAppKeyAndMatchesSecretOnly(t *testing.T) {
	st := openSecurityTestStore(t)

	if err := st.SaveTechApiKey(model.TechApiKey{
		Direction: "inbound",
		ScopeType: "global",
		Channel:   "通用开放API",
		Name:      "test-inbound-key",
		AppKey:    "bk_app_aabbccddeeff",
		AppSecret: "bk_live_11223344556677889900",
		Enabled:   true,
	}); err != nil {
		t.Fatalf("SaveTechApiKey failed: %v", err)
	}

	if got, err := st.FindActiveInboundKey("bk_app_aabbccddeeff"); err != nil || got != nil {
		t.Fatalf("AppKey must NOT authenticate inbound OpenAPI requests, got=%+v err=%v", got, err)
	}
	got, err := st.FindActiveInboundKey("bk_live_11223344556677889900")
	if err != nil || got == nil || got.Name != "test-inbound-key" {
		t.Fatalf("AppSecret should authenticate inbound key, got=%+v err=%v", got, err)
	}

	// EnsureLocalTelemetryKey 的 appKey 与 appSecret 相互独立
	secret, err := st.EnsureLocalTelemetryKey()
	if err != nil || !strings.HasPrefix(secret, "bk_gpu_") {
		t.Fatalf("EnsureLocalTelemetryKey failed: secret=%q err=%v", secret, err)
	}
	keys, _ := st.ListTechApiKeys()
	for _, k := range keys {
		if k.AppSecret == secret {
			appKeyHex := strings.TrimPrefix(k.AppKey, "ak_gpu_")
			secretHex := strings.TrimPrefix(k.AppSecret, "bk_gpu_")
			if appKeyHex == "" || strings.HasPrefix(secretHex, appKeyHex) {
				t.Fatalf("telemetry appKey %q should be generated independently of secret %q", k.AppKey, k.AppSecret)
			}
		}
	}
}

func TestSaveTechApiKeyReturningValidatesIDAndPreservesSecret(t *testing.T) {
	st := openSecurityTestStore(t)

	if _, err := st.SaveTechApiKeyReturning(model.TechApiKey{
		ID:        -1,
		Direction: "inbound",
		Name:      "negative-id",
		AppSecret: "bk_live_neg_0001",
	}); err == nil {
		t.Fatalf("负 ID 应被 SaveTechApiKeyReturning 拒绝")
	}

	created, err := st.SaveTechApiKeyReturning(model.TechApiKey{
		Direction: "inbound",
		ScopeType: "global",
		Channel:   "通用开放API",
		Name:      "returning-id-key",
		AppKey:    "bk_app_ret01",
		AppSecret: "bk_live_returning_secret_8899",
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("SaveTechApiKeyReturning 创建失败: %v", err)
	}
	if created.ID <= 0 || !created.HasSecret || created.AppSecret != "bk_live_returning_secret_8899" {
		t.Fatalf("创建后应返回有效自增 ID 与明文，实际=%+v", created)
	}

	updated, err := st.SaveTechApiKeyReturning(model.TechApiKey{
		ID:        created.ID,
		Direction: "inbound",
		ScopeType: "global",
		Channel:   "通用开放API",
		Name:      "returning-id-key-v2",
		AppKey:    "bk_app_ret01",
		AppSecret: MaskTechApiSecret(created.AppSecret),
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("脱敏掩码更新失败: %v", err)
	}
	if updated.AppSecret != "bk_live_returning_secret_8899" {
		t.Fatalf("传入脱敏掩码更新时应保留原库明文，实际=%q", updated.AppSecret)
	}
}
