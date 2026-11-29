package auth

import (
	"context"
	"path/filepath"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestCredentialKeyVersionsAndLegacyFallback(t *testing.T) {
	cfg := config.Config{AdminPasswordHash: "legacy-hash", AccessToken: "stable-token"}
	for _, material := range []string{cfg.AdminPasswordHash, cfg.AccessToken} {
		sealed, err := EncryptSecret(material, "secret")
		if err != nil {
			t.Fatal(err)
		}
		if plain, err := DecryptCredential(cfg, sealed); err != nil || plain != "secret" {
			t.Fatalf("v1 compatibility: %v", err)
		}
	}
	sealed, err := EncryptCredential(cfg, "secret")
	if err != nil {
		t.Fatal(err)
	}
	cfg.AdminPasswordHash = cfg.AccessToken
	cfg.AccessToken = "different-stable-token"
	if _, err := DecryptCredential(cfg, sealed); err == nil {
		t.Fatal("v2 incorrectly accepted legacy password fallback")
	}
	cfg.RelaySecretKey = "explicit-stable-key"
	sealed, err = EncryptCredential(cfg, "secret")
	if err != nil {
		t.Fatal(err)
	}
	cfg.AccessToken = "rotated-access-token"
	cfg.AdminPasswordHash = "rotated-password-hash"
	if plain, err := DecryptCredential(cfg, sealed); err != nil || plain != "secret" {
		t.Fatalf("explicit key was not stable: %v", err)
	}
}

func TestCredentialMigrationRollsBackOnUnreadableChannel(t *testing.T) {
	t.Setenv("AZHUO_DATA_DIR", "")
	file := filepath.Join(t.TempDir(), "atomic-credentials.db")
	if err := migrate.Run(file, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Config{DatabasePath: file, AdminPasswordHash: "legacy-hash", AccessToken: "stable-token"}
	channel, err := EncryptSecret(cfg.AdminPasswordHash, `["channel-key"]`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "RelayChannel" ("id","name","baseUrl","apiKeysEncrypted","createdAt","updatedAt") VALUES ('good','good','https://example.test',?,'',''),('bad','bad','https://example.test','v1:invalid','','')`, channel); err != nil {
		t.Fatal(err)
	}
	if err := MigrateCredentials(context.Background(), db, cfg); err == nil {
		t.Fatal("accepted unreadable legacy secret")
	}
	var stored string
	if err := db.QueryRow(`SELECT "apiKeysEncrypted" FROM "RelayChannel" WHERE "id"='good'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != channel {
		t.Fatal("失败的迁移改写了原有渠道凭据")
	}
	if _, err := db.Exec(`DELETE FROM "RelayChannel" WHERE "id"='bad'`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateCredentials(context.Background(), db, cfg); err != nil {
		t.Fatal(err)
	}
	cfg.AdminPasswordHash = "changed-hash"
	if err := db.QueryRow(`SELECT "apiKeysEncrypted" FROM "RelayChannel" WHERE "id"='good'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if plain, err := LoadChannelCredential(cfg, "good", "https://example.test", ChannelKeyPool, stored); err != nil || plain != `["channel-key"]` {
		t.Fatalf("channel migration: %v", err)
	}
}
