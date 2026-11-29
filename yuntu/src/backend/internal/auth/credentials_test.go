package auth

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestLegacySMTPRemainsReadableAfterUpgrade(t *testing.T) {
	file := filepath.Join(t.TempDir(), "credentials.db")
	if err := migrate.Run(file, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Config{AdminPasswordHash: "legacy-admin-hash", AccessToken: "stable-access-token"}
	sealed, err := EncryptSecret(cfg.AdminPasswordHash, "legacy-smtp-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE "PricingSetting" SET "smtpHost"='smtp.example.com', "smtpPassEncrypted"=? WHERE "id"=1`, sealed); err != nil {
		t.Fatal(err)
	}
	smtp, err := LoadSMTPConfig(context.Background(), db, cfg)
	if err != nil || smtp.Pass != "legacy-smtp-password" {
		t.Fatalf("existing SMTP password lost after upgrade: %v", err)
	}
	if err := MigrateCredentials(context.Background(), db, cfg); err != nil {
		t.Fatal(err)
	}
	cfg.AdminPasswordHash = "changed-admin-password-hash"
	smtp, err = LoadSMTPConfig(context.Background(), db, cfg)
	if err != nil || smtp.Pass != "legacy-smtp-password" {
		t.Fatalf("migrated SMTP still depends on administrator password: %v", err)
	}
	var migrated string
	if err := db.QueryRow(`SELECT "smtpPassEncrypted" FROM "PricingSetting" WHERE "id"=1`).Scan(&migrated); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(migrated, "v2:") {
		t.Fatal("missing stable key version")
	}
	if err := MigrateCredentials(context.Background(), db, cfg); err != nil {
		t.Fatal(err)
	}
	var second string
	if err := db.QueryRow(`SELECT "smtpPassEncrypted" FROM "PricingSetting" WHERE "id"=1`).Scan(&second); err != nil {
		t.Fatal(err)
	}
	if second != migrated {
		t.Fatal("migration is not idempotent")
	}
}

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
	smtp, err := EncryptSecret(cfg.AdminPasswordHash, "smtp")
	if err != nil {
		t.Fatal(err)
	}
	channel, err := EncryptSecret(cfg.AdminPasswordHash, `["channel-key"]`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE "PricingSetting" SET "smtpPassEncrypted"=? WHERE "id"=1`, smtp); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "RelayChannel" ("id","name","baseUrl","apiKeysEncrypted","createdAt","updatedAt") VALUES ('good','good','https://example.test',?,'',''),('bad','bad','https://example.test','v1:invalid','','')`, channel); err != nil {
		t.Fatal(err)
	}
	if err := MigrateCredentials(context.Background(), db, cfg); err == nil {
		t.Fatal("accepted unreadable legacy secret")
	}
	var stored string
	if err := db.QueryRow(`SELECT "smtpPassEncrypted" FROM "PricingSetting" WHERE "id"=1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != smtp {
		t.Fatal("failed migration partially committed SMTP")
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
