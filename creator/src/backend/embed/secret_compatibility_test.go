package embed

import (
	"crypto/rand"
	"testing"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func TestEmbeddedCredentialKeyPreservesExistingIdentityAndMedia(t *testing.T) {
	host, primary, previous := rand.Text(), rand.Text(), rand.Text()
	legacy := config.Config{}
	configureEmbeddedSecrets(&legacy, host, t.TempDir())
	current := config.Config{RelaySecretKey: primary, PreviousRelayKeys: []string{previous}}
	configureEmbeddedSecrets(&current, host, t.TempDir())
	if current.RelaySecretKey != primary || legacy.RelaySecretKey != host {
		t.Fatal("显式主密钥和已有宿主回退来源有误")
	}
	if current.AdminToken != legacy.AdminToken || httpx.MediaSigningSecret(current) != httpx.MediaSigningSecret(legacy) ||
		auth.EnterpriseKeyHash(current, 7) != auth.EnterpriseKeyHash(legacy, 7) {
		t.Fatal("修改凭据主密钥不应影响访问令牌、媒体签名或企业身份")
	}
	for _, oldKey := range []string{host, previous} {
		legacyCipher, err := auth.EncryptSecret(oldKey, "旧值")
		if err != nil {
			t.Fatal(err)
		}
		currentFormat, err := auth.EncryptCredential(config.Config{RelaySecretKey: oldKey}, "旧值")
		if err != nil {
			t.Fatal(err)
		}
		for _, ciphertext := range []string{legacyCipher, currentFormat} {
			if got, err := auth.DecryptCredential(current, ciphertext); err != nil || got != "旧值" {
				t.Fatalf("未能读取历史格式：%v", err)
			}
		}
	}
	newCipher, err := auth.EncryptCredential(current, "新值")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.DecryptCredential(legacy, newCipher); err == nil {
		t.Fatal("新写入不能使用旧宿主材料解密")
	}
	if got, err := auth.DecryptCredential(config.Config{RelaySecretKey: primary}, newCipher); err != nil || got != "新值" {
		t.Fatalf("新主密钥未独立解开新写入：%v", err)
	}
}
