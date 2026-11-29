package migrate

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
)

const (
	credentialCleanup07 = "20261120_07_channel_credential_cleanup"
	credentialCleanup08 = "20261120_08_channel_credential_cleanup_upgrade"
	credentialCleanup09 = "20261120_09_channel_diagnostic_backfill"
	firstCleanupHash    = "ce7efa99c81330a8cb89f07308deac3655a2e5017c0ede8ded0cf0836020f2ec"
	expandedCleanupHash = "4bd4cfc5a5c7ee6e9d066213dde8fa80d41eee003e044bd712cabe623634cfe3"
)

func TestChannelCredentialCleanupUpgradeFromPublished07(t *testing.T) {
	for _, tc := range []struct {
		label, hash, stage string
		inline             bool
	}{
		{"original completed", firstCleanupHash, "", false},
		{"original pending vacuum", firstCleanupHash, "pending", false},
		{"original inline", firstCleanupHash, "", true},
		{"expanded completed", expandedCleanupHash, "", false},
		{"expanded pending conversion", expandedCleanupHash, "legacy", true},
		{"expanded pending vacuum", expandedCleanupHash, "vacuum", false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			ctx := t.Context()
			db, cfg := credentialCleanupHistory(t, tc.hash, tc.stage)
			const id, base = "fixture-channel", "https://example.test/v1"
			const keyPool = `["synthetic-private-credential"]`
			var stored string
			var err error
			if tc.inline {
				stored, err = auth.EncryptCredential(cfg, keyPool)
			} else {
				stored, err = auth.StoreChannelCredential(cfg, id, base, auth.ChannelKeyPool, keyPool)
			}
			if err != nil {
				t.Fatal(err)
			}
			const insertChannel = `INSERT INTO RelayChannel(id,name,baseUrl,apiKeysEncrypted,createdAt,updatedAt) VALUES (?,?,?,?,'','')`
			cleanupSQL(t, db, insertChannel, id, "channel", base, stored)
			const oldReason = "denied synthetic-private-credential"
			cleanupSQL(t, db, `INSERT INTO ImageTask(id,prompt,failReason,updatedAt) VALUES ('record','prompt unchanged',?,'')`, oldReason)
			items := mustMigrations()
			index08 := slices.IndexFunc(items, func(m migration) bool { return m.version == credentialCleanup08 })
			if index08 < 0 {
				t.Fatal("published 08 missing")
			}
			if err := applyPending(ctx, db, items[:index08+1]); err != nil {
				t.Fatal(err)
			}
			var checksum, appliedAt string
			if err := db.QueryRow(`SELECT checksum,appliedAt FROM _BeikeMigration WHERE version=?`, credentialCleanup07).Scan(&checksum, &appliedAt); err != nil || checksum != tc.hash || appliedAt != "original-date" {
				t.Fatalf("original ledger changed: %v", err)
			}
			var count int
			if err := db.QueryRow(`SELECT count(*) FROM _BeikeMigration WHERE version=?`, credentialCleanup08).Scan(&count); err != nil || count != 1 {
				t.Fatalf("upgrade ledger rows=%d, err=%v", count, err)
			}
			wantStage := tc.stage
			if tc.hash == firstCleanupHash {
				wantStage = "legacy"
			}
			checkCredentialUpgradeStage(t, db, wantStage)
			if err := migrateDatabase(ctx, db, cfg.DatabasePath); err != nil {
				t.Fatal(err)
			}
			if wantStage == "" {
				wantStage = "vacuum"
			}
			checkCredentialUpgradeStage(t, db, wantStage)
			var diagnosticsPending bool
			if err := db.QueryRow(`SELECT diagnosticsPending FROM ChannelCredentialCleanup WHERE id=1`).Scan(&diagnosticsPending); err != nil || diagnosticsPending != (wantStage == "vacuum") {
				t.Fatalf("unexpected diagnostic backfill flag: pending=%t err=%v", diagnosticsPending, err)
			}
			if err := db.QueryRow(`SELECT count(*) FROM _BeikeMigration WHERE version=?`, credentialCleanup09).Scan(&count); err != nil || count != 1 {
				t.Fatalf("diagnostic backfill ledger rows=%d, err=%v", count, err)
			}
			if err := auth.MigrateCredentials(ctx, db, cfg); err != nil {
				t.Fatal(err)
			}
			checkCredentialUpgradeStage(t, db, "")
			var reason, prompt, ref string
			if err := db.QueryRow(`SELECT failReason,prompt,apiKeysEncrypted FROM ImageTask,RelayChannel WHERE ImageTask.id='record' AND RelayChannel.id=?`, id).Scan(&reason, &prompt, &ref); err != nil {
				t.Fatal(err)
			}
			if reason != "denied [redacted]" {
				t.Fatal("missed historical diagnostic containing the actual channel credential")
			}
			if prompt != "prompt unchanged" || (!tc.inline && ref != stored) {
				t.Fatal("upgrade changed prompt or existing vault reference")
			}
			if plain, err := auth.LoadChannelCredential(cfg, id, base, auth.ChannelKeyPool, ref); err != nil || plain != keyPool {
				t.Fatalf("failed to retain channel credentials: %v", err)
			}
			cleanupSQL(t, db, `UPDATE ImageTask SET failReason=? WHERE id='record'`, oldReason)
			if err := migrateDatabase(ctx, db, cfg.DatabasePath); err != nil {
				t.Fatal(err)
			}
			if err := auth.MigrateCredentials(ctx, db, cfg); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT count(*) FROM ChannelCredentialCleanup`).Scan(&count); err != nil || count != 0 {
				t.Fatalf("cleanup did not finish: count=%d err=%v", count, err)
			}
			if err := db.QueryRow(`SELECT failReason FROM ImageTask WHERE id='record'`).Scan(&reason); err != nil || reason != oldReason {
				t.Fatal("completed migration reran historical cleanup")
			}
			checkCredentialUpgradeStage(t, db, "")
		})
	}
}

// Empty and vacuum stages must enforce both guards even before auth resumes.
func checkCredentialUpgradeStage(t *testing.T, db *sql.DB, want string) {
	t.Helper()
	var actual string
	err := db.QueryRow(`SELECT stage FROM ChannelCredentialCleanup WHERE id=1`).Scan(&actual)
	if want == "" {
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("expected no cleanup marker, got %q, err=%v", actual, err)
		}
	} else if err != nil || actual != want {
		t.Fatalf("expected stage %q, got %q, err=%v", want, actual, err)
	}
	if want == "legacy" {
		return
	}
	if _, err := db.Exec(`INSERT INTO RelayChannel(id,name,baseUrl,apiKeysEncrypted,createdAt,updatedAt) VALUES ('bad','bad','https://example.test','inline-value','','')`); err == nil || !strings.Contains(err.Error(), "require a vault reference") {
		t.Fatalf("missing credential insert guard: %v", err)
	}
	if _, err := db.Exec(`UPDATE RelayChannel SET systemTokenEncrypted='inline-value' WHERE id='fixture-channel'`); err == nil || !strings.Contains(err.Error(), "require a vault reference") {
		t.Fatalf("missing token update guard: %v", err)
	}
}

func TestChannelCredentialCleanupUpgradeRejectsUnknown07(t *testing.T) {
	db, cfg := credentialCleanupHistory(t, firstCleanupHash, "pending")
	unknown := strings.Repeat("0", 64)
	cleanupSQL(t, db, `UPDATE _BeikeMigration SET checksum=? WHERE version=?`, unknown, credentialCleanup07)
	err := migrateDatabase(t.Context(), db, cfg.DatabasePath)
	if err == nil || !strings.Contains(err.Error(), credentialCleanup07) {
		t.Fatal("unexpected checksum was accepted")
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM _BeikeMigration WHERE version IN (?,?) OR (version=? AND checksum<>?)`, credentialCleanup08, credentialCleanup09, credentialCleanup07, unknown).Scan(&count); err != nil || count != 0 {
		t.Fatal("unknown ledger was modified")
	}
	if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info('ChannelCredentialCleanup')`).Scan(&count); err != nil || count != 1 {
		t.Fatal("schema changed despite unknown checksum")
	}
	if err := db.QueryRow(`SELECT count(*) FROM ChannelCredentialCleanup WHERE id=1`).Scan(&count); err != nil || count != 1 {
		t.Fatal("pending cleanup marker changed despite unknown checksum")
	}
}

func credentialCleanupHistory(t *testing.T, hash, stage string) (*sql.DB, config.Config) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AZHUO_DATA_DIR", dir)
	t.Setenv("AZHUO_CACHE_DIR", "")
	cfg := config.Config{DatabasePath: filepath.Join(dir, "history.db"), RelaySecretKey: "synthetic-master-material"}
	db, err := sql.Open("sqlite", cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	cleanupSQL(t, db, `PRAGMA journal_mode=WAL`)
	items := mustMigrations()
	index := slices.IndexFunc(items, func(m migration) bool { return m.version == credentialCleanup07 })
	if index < 0 || items[index].checksum != expandedCleanupHash {
		t.Fatal("unexpected published 07 migration")
	}
	if err := applyPending(t.Context(), db, items[:index]); err != nil {
		t.Fatal(err)
	}
	script := sourceText("channel_credential_cleanup.sql")
	if hash == firstCleanupHash {
		script = sourceText("channel_credential_cleanup_original.sql")
	}
	if sha256Hex(script) != hash {
		t.Fatal("07 fixture differs from published bytes")
	}
	cleanupSQL(t, db, script)
	cleanupSQL(t, db, `INSERT INTO _BeikeMigration(version,checksum,appliedAt) VALUES (?,?,'original-date')`, credentialCleanup07, hash)
	if hash == firstCleanupHash {
		if stage == "pending" {
			cleanupSQL(t, db, `INSERT INTO ChannelCredentialCleanup(id) VALUES(1)`)
		}
	} else if stage == "" {
		cleanupSQL(t, db, `DELETE FROM ChannelCredentialCleanup`)
	} else {
		cleanupSQL(t, db, `UPDATE ChannelCredentialCleanup SET stage=?`, stage)
	}
	return db, cfg
}

func cleanupSQL(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), q, args...); err != nil {
		t.Fatal(err)
	}
}
