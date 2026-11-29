package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOptionalEnvKeepsPlatformSettingsWithHost(t *testing.T) {
	root := t.TempDir()
	creator := filepath.Join(root, "creator")
	if err := os.Mkdir(creator, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BEIKE_DATA_DIR", "")
	t.Setenv("BEIKE_ENV", "")
	t.Setenv("BEIKE_RELAY_PREVIOUS_SECRETS", "")
	child := filepath.Join(creator, ".env")
	host := filepath.Join(root, ".env")
	if err := os.WriteFile(child, []byte("BEIKE_ENV=development\nBEIKE_DATA_DIR=child-dir\nBEIKE_RELAY_PREVIOUS_SECRETS=[]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(host, []byte("BEIKE_DATA_DIR=host-dir\n"), 0600); err != nil {
		t.Fatal(err)
	}
	loadOptionalDotEnvFiles(child, host)
	if os.Getenv("BEIKE_DATA_DIR") != "host-dir" || os.Getenv("BEIKE_ENV") != "" || os.Getenv("BEIKE_RELAY_PREVIOUS_SECRETS") != "" {
		t.Fatal("旧创作配置覆盖了融合服务的设置")
	}
}
