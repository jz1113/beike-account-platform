package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeConfigSelectsServerDatabase(t *testing.T) {
	data := t.TempDir()
	t.Setenv("BEIKE_DATA_DIR", data)
	t.Setenv("DB_PATH", "")
	t.Setenv("DATABASE_URL", "")
	canonical, legacy := filepath.Join(data, "beike_aigc.db"), filepath.Join(data, "novel.db")
	check := func(got Config, path, postgres string) {
		t.Helper()
		if got.DBPath != path || got.DatabaseURL != postgres || got.DataDir != data {
			t.Fatalf("数据库配置不匹配：%+v", got)
		}
	}
	check(RuntimeConfig("", ""), canonical, "")
	if err := os.WriteFile(legacy, nil, 0600); err != nil {
		t.Fatal(err)
	}
	check(RuntimeConfig("", ""), legacy, "")
	if err := os.WriteFile(canonical, nil, 0600); err != nil {
		t.Fatal(err)
	}
	check(RuntimeConfig("", ""), canonical, "")
	custom := filepath.Join(data, "custom.db")
	t.Setenv("DB_PATH", custom)
	check(RuntimeConfig("", ""), custom, "")
	check(RuntimeConfig(legacy, ""), legacy, "")
	t.Setenv("DATABASE_URL", "postgres://configured.invalid/test")
	check(RuntimeConfig("", ""), custom, "postgres://configured.invalid/test")
	check(RuntimeConfig(legacy, "postgres://explicit.invalid/test"), legacy, "postgres://explicit.invalid/test")
}
