package server

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/store"
)

func TestHandoffExchangeOnceAcrossInstances(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) {
		cfg := store.Config{DBPath: filepath.Join(t.TempDir(), "test.db")}
		checkHandoffExchangeOnce(t, cfg)
	})
	t.Run("PostgreSQL", func(t *testing.T) {
		dsn := os.Getenv("TEST_POSTGRES_URL")
		if dsn == "" {
			t.Skip("未配置独立测试 PostgreSQL")
		}
		checkHandoffExchangeOnce(t, store.Config{DatabaseURL: dsn, DataDir: t.TempDir()})
	})
}

func checkHandoffExchangeOnce(t *testing.T, cfg store.Config) {
	t.Helper()
	st, err := store.NewWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	other, err := store.NewWithConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	const secret = "unit-test-handoff-key"
	u, err := st.GetUserByID(1)
	if err != nil || u == nil {
		t.Fatal("测试用户未就绪", err)
	}
	ticket, err := auth.SignHandoffTicket(secret, u.ID, u.TokenVersion)
	if err != nil {
		t.Fatal(err)
	}
	bridges := []*YuntuBridge{NewYuntuBridge(New(st, secret, "")), NewYuntuBridge(New(other, secret, ""))}
	var wg sync.WaitGroup
	var success atomic.Int32
	ready := make(chan struct{})
	for i := 0; i < 12; i++ {
		bridge := bridges[i%len(bridges)]
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-ready
			if ent, token, err := bridge.ExchangeSSOTicket(context.Background(), ticket); err == nil && ent != nil && token != "" {
				success.Add(1)
			}
		}()
	}
	close(ready)
	wg.Wait()
	if success.Load() != 1 {
		t.Fatalf("期望一次兑换成功，实际 %d", success.Load())
	}
	if _, _, err := bridges[0].ExchangeSSOTicket(context.Background(), ticket); err == nil {
		t.Fatal("重复兑换应被拒绝")
	}
	next, err := auth.SignHandoffTicket(secret, u.ID, u.TokenVersion)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := bridges[1].ExchangeSSOTicket(context.Background(), next); err != nil {
		t.Fatal("新票据兑换失败", err)
	}
}
