package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"meituan-novel-backend/internal/model"
)

func TestProviderKeyStaysWithStoredOrigin(t *testing.T) {
	st, err := New(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	site := model.AiProviderSite{Name: "测试", BaseURL: "https://a.example", APIKey: "fixture-original"}
	id, err := st.SaveAiProviderSite(site)
	if err != nil {
		t.Fatal(err)
	}
	site.ID = id
	site.APIKey = ""
	site.BaseURL = "https://A.example:443/v1"
	if _, err := st.SaveAiProviderSite(site); err != nil {
		t.Fatal(err)
	}
	site.BaseURL = "https://b.example"
	if _, err := st.SaveAiProviderSite(site); err == nil {
		t.Fatal("跨来源修改需要填写新密钥")
	}
	saved, err := st.GetAiProviderSite(id, true)
	if err != nil || saved.APIKey != "fixture-original" || saved.BaseURL == site.BaseURL {
		t.Fatal("被拒绝的编辑修改了原站点")
	}
	site.APIKey = "fixture-replacement"
	if _, err := st.SaveAiProviderSite(site); err != nil {
		t.Fatal(err)
	}
	if err := st.CalibrateAiSiteModels(*saved); err != nil {
		t.Fatal(err)
	}
	updated, err := st.GetAiProviderSite(id, true)
	if err != nil || updated.BaseURL != site.BaseURL || updated.APIKey != site.APIKey {
		t.Fatal("旧校准快照覆盖了新站点")
	}
}

func TestMiniMaxH3KeyOptionalSanitizationAndCrossOriginUpdate(t *testing.T) {
	st, err := New(filepath.Join(t.TempDir(), "h3_key.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// 1. 误粘贴进 api_key 的 URL 在保存、读取与 CleanupLegacyAiSites 时应自动清空
	site := model.AiProviderSite{
		Name:         "MiniMax-H3 自建推理",
		BaseURL:      "http://127.0.0.1:6006",
		APIKey:       "http://127.0.0.1:6006",
		ProtocolMode: "minimax_h3",
		Enabled:      true,
	}
	id, err := st.SaveAiProviderSite(site)
	if err != nil {
		t.Fatalf("保存 minimax_h3 站点失败: %v", err)
	}
	got, err := st.GetAiProviderSite(id, true)
	if err != nil || got == nil {
		t.Fatalf("读取站点失败: %v", err)
	}
	if got.APIKey != "" || got.HasAPIKey {
		t.Fatalf("误填的 URL 密钥应被自动清空，实际 key=%q hasKey=%v", got.APIKey, got.HasAPIKey)
	}

	// 模拟历史脏库记录中残留了 URL 字符串与真实密钥后再切跨来源
	if _, err := st.db.Exec(`UPDATE ai_provider_sites SET api_key = ? WHERE id = ?`, "http://127.0.0.1:6006", id); err != nil {
		t.Fatal(err)
	}
	if err := st.CleanupLegacyAiSites(); err != nil {
		t.Fatalf("CleanupLegacyAiSites 失败: %v", err)
	}
	cleaned, _ := st.GetAiProviderSite(id, true)
	if cleaned.APIKey != "" {
		t.Fatalf("CleanupLegacyAiSites 未清理误存的 URL 密钥: %q", cleaned.APIKey)
	}

	// 2. 设置了可选密钥后，从 127.0.0.1:6006 跨来源切换到 AutoDL HTTPS 地址且不传新密钥，应允许保存并清空旧密钥
	got.APIKey = "optional-token-123"
	if _, err := st.SaveAiProviderSite(*got); err != nil {
		t.Fatalf("写入可选密钥失败: %v", err)
	}
	got.BaseURL = "https://uu1.seetacloud.com:8443"
	got.APIKey = ""
	if _, err := st.SaveAiProviderSite(*got); err != nil {
		t.Fatalf("minimax_h3 跨来源免密切换应允许保存: %v", err)
	}
	switched, _ := st.GetAiProviderSite(id, true)
	if switched.BaseURL != "https://uu1.seetacloud.com:8443" || switched.APIKey != "" {
		t.Fatalf("跨来源免密切换后期望清空旧密钥并更新地址，实际 url=%q key=%q", switched.BaseURL, switched.APIKey)
	}
}

func TestBadDatabaseURLCannotCreateFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fallback.db")
	s, err := NewWithConfig(Config{DBPath: path, DatabaseURL: "invalid-dsn"})
	if err == nil {
		s.Close()
		t.Fatal("无效的数据库配置不应降级")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("显式选择 PostgreSQL 后不应创建 SQLite 文件")
	}
}

func TestReplacedAndClearedSiteKeysArePhysicallyPurged(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "purge.db")
	st, err := New(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	const oldCanary = "canary-old-secret-token-99887766"
	const newCanary = "canary-new-secret-token-11223344"

	id, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:    "轮换测试",
		BaseURL: "https://rotate.example.test",
		APIKey:  oldCanary,
		Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	assertNoBytes := func(canary string, stage string) {
		t.Helper()
		for _, p := range []string{dbPath, dbPath + "-wal"} {
			raw, rErr := os.ReadFile(p)
			if os.IsNotExist(rErr) {
				continue
			}
			if rErr != nil {
				t.Fatal(rErr)
			}
			if bytes.Contains(raw, []byte(canary)) {
				t.Fatalf("%s 后 %s 仍残留明文密钥 %q", stage, filepath.Base(p), canary)
			}
		}
	}

	// 1. 更换为新密钥后，旧密钥不能残留在 DB 或 WAL
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		ID:      id,
		Name:    "轮换测试",
		BaseURL: "https://rotate.example.test",
		APIKey:  newCanary,
		Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	assertNoBytes(oldCanary, "更换新密钥")

	// 2. 显式清除密钥后，站点自动禁用且新密钥也从 DB 与 WAL 彻底清除
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		ID:          id,
		Name:        "轮换测试",
		BaseURL:     "https://rotate.example.test",
		ClearAPIKey: true,
		Enabled:     true,
	}); err != nil {
		t.Fatal(err)
	}
	cleared, err := st.GetAiProviderSite(id, true)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.APIKey != "" || cleared.HasAPIKey || cleared.Enabled {
		t.Fatalf("清除密钥后应清空凭据并停用站点: key=%q hasKey=%v enabled=%v", cleared.APIKey, cleared.HasAPIKey, cleared.Enabled)
	}
	assertNoBytes(newCanary, "清空密钥")

	// 3. 重新写入密钥后删除站点，DB 与 WAL 均不得残留
	const thirdCanary = "canary-deleted-secret-token-55667788"
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		ID:      id,
		Name:    "轮换测试",
		BaseURL: "https://rotate.example.test",
		APIKey:  thirdCanary,
		Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteAiProviderSite(id); err != nil {
		t.Fatal(err)
	}
	assertNoBytes(thirdCanary, "删除站点")
}
