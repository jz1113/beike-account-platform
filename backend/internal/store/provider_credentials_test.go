package store

import (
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
