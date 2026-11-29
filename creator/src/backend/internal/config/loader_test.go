package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadRejectsInvalidExplicitConfiguration(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"PORT", "abc"}, {"PORT", "0"}, {"NODE_ENV", "prod"},
		{"BEIKE_PUBLIC_WEB", "yes"}, {"DATABASE_URL", "https://example.invalid/db"},
		{"AI_DRAWING_BASE_URL", "https://secret@example.invalid"}, {"FAL_BASE_URL", "file:/tmp/fal"},
		{"STORAGE_ENABLED", "sometimes"}, {"S3_ENDPOINT", "https://secret@example.invalid"},
		{"BEIKE_IMAGE_POLL_INTERVAL", "0s"}, {"BEIKE_SETTLEMENT_TIMEOUT", "25h"},
		{"PUBLIC_WEB_ORIGIN", "https://example.invalid/path"},
	} {
		t.Run(tc.key+"_"+tc.value, func(t *testing.T) {
			_, err := loadValues(t.TempDir(), map[string]string{tc.key: tc.value})
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("expected field error for %s, got %v", tc.key, err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("configuration error leaked a value")
			}
		})
	}
}

func TestEmbeddedDatabaseIndependentOfHost(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://db.example.invalid/manage")
	name := filepath.Join(t.TempDir(), "创作资料 #1", "yuntu.db")
	cfg, err := LoadEmbedded(name)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabasePath != name || cfg.SQLiteFile() != name || cfg.Environment("DATABASE_URL") != cfg.DatabaseURL {
		t.Fatal("嵌入引擎没有统一使用宿主分配的创作库")
	}
	if _, err = Load(); err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatal("独立模式仍应校验自己的 DATABASE_URL")
	}
}

func TestLoadStorageConfigSources(t *testing.T) {
	file := filepath.Join(t.TempDir(), "runtime.json")
	if err := os.WriteFile(file, []byte(`{"S3_ENDPOINT":"oss-cn-beijing.aliyuncs.com","STORAGE_PROVIDER":"oss","S3_BUCKET_NAME":"file-bucket"}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BEIKE_CONFIG_FILE", file)
	t.Setenv("S3_BUCKET_NAME", "environment-bucket")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("S3_BUCKET_NAME", "changed")
	if cfg.Environment("S3_BUCKET_NAME") != "environment-bucket" || cfg.Environment("S3_ENDPOINT") != "oss-cn-beijing.aliyuncs.com" {
		t.Fatal("storage settings did not use the loaded snapshot")
	}
	sources := cfg.Sources()
	if sources["S3_BUCKET_NAME"] != "environment" || sources["S3_ENDPOINT"] != "file" {
		t.Fatalf("unexpected configuration origins: %v", sources)
	}
	sources["S3_ENDPOINT"] = "changed"
	if cfg.Sources()["S3_ENDPOINT"] != "file" {
		t.Fatal("caller could mutate configuration origins")
	}
}

func TestConfigFilePrecedenceAndSnapshot(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "runtime.json")
	if err := os.WriteFile(file, []byte(`{"PORT":"4100","SMTP_PORT":"587","BEIKE_SHUTDOWN_TIMEOUT":"8s"}`), 0600); err != nil {
		t.Fatal(err)
	}
	values := map[string]string{"BEIKE_CONFIG_FILE": file, "PORT": "4200", "AZHUO_DATA_DIR": root, "AZHUO_CACHE_DIR": filepath.Join(root, "cache")}
	if err := mergeConfigFile(root, values); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadValues(root, values)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 4200 || cfg.Environment("SMTP_PORT") != "" || cfg.Policy.ShutdownTimeout != 8*time.Second {
		t.Fatal("precedence/defaults changed")
	}
	t.Setenv("AZHUO_DATA_DIR", "changed")
	t.Setenv("AZHUO_CACHE_DIR", "changed")
	if cfg.DataDir() != root || cfg.StorageRoot() != filepath.Join(root, "cache") {
		t.Fatal("runtime paths changed after loading")
	}
	if err := os.WriteFile(file, []byte(`{"UNRECOGNIZED_KEY":"secret"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := mergeConfigFile(root, map[string]string{"BEIKE_CONFIG_FILE": file}); err == nil {
		t.Fatal("unknown file key accepted")
	}
}

func TestDefaultPolicyAndIPv6Address(t *testing.T) {
	cfg, err := loadValues(t.TempDir(), map[string]string{"HOSTNAME": "::1"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr() != "[::1]:3000" || cfg.Policy.SettlementTimeout != 15*time.Second || cfg.GatewayURL() != DefaultGatewayURL {
		t.Fatal("legacy defaults changed")
	}
}

func TestConfigFileRejectsOversizedValidPrefix(t *testing.T) {
	file := filepath.Join(t.TempDir(), "runtime.json")
	if err := os.WriteFile(file, []byte(`{"PORT":"3000"}`+strings.Repeat(" ", 1<<20)+`{"PORT":"4000"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := mergeConfigFile("", map[string]string{"BEIKE_CONFIG_FILE": file}); err == nil {
		t.Fatal("oversized configuration accepted")
	}
}

func TestLoadPreviousRelayKeys(t *testing.T) {
	t.Setenv("BEIKE_RELAY_PREVIOUS_SECRETS", `["previous-test-material","second,material"]`)
	cfg, err := Load()
	if err != nil || len(cfg.PreviousRelayKeys) != 2 || cfg.PreviousRelayKeys[1] != "second,material" {
		t.Fatalf("历史密钥数组解析异常：%v", err)
	}
	for _, invalid := range []string{`[""]`, `null`, `unquoted-test-material`, `[null]`} {
		t.Setenv("BEIKE_RELAY_PREVIOUS_SECRETS", invalid)
		if _, err := Load(); err == nil || strings.Contains(err.Error(), invalid) {
			t.Fatal("无效配置应返回不含配置值的错误")
		}
	}
}
