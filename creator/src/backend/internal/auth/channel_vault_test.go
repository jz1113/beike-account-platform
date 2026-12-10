package auth

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestChannelVaultPrivateImmutableScope(t *testing.T) {
	t.Setenv("AZHUO_DATA_DIR", t.TempDir())
	t.Setenv("AZHUO_CACHE_DIR", "")
	cfg := config.Config{RelaySecretKey: "synthetic-vault-master"}
	const id, base, secret = "channel-1", "https://example.test/v1", "synthetic-upstream-value"
	store := func() string {
		t.Helper()
		ref, err := StoreChannelCredential(cfg, id, base, ChannelKeyPool, secret)
		if err != nil || !validChannelRef(ref) {
			t.Fatalf("store failed: %v", err)
		}
		return ref
	}
	ref := store()
	if store() == ref {
		t.Fatal("references reused")
	}
	dir := filepath.Join(cfg.DataDir(), "channel-secrets")
	path := filepath.Join(dir, strings.TrimPrefix(ref, channelRefPrefix))
	sealed, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(sealed, []byte("v2:")) || bytes.Contains(sealed, []byte(secret)) {
		t.Fatal("invalid on-disk envelope")
	}
	if runtime.GOOS != "windows" {
		for name, mode := range map[string]os.FileMode{dir: 0o700, path: 0o600} {
			info, err := os.Stat(name)
			if err != nil || info.Mode().Perm() != mode {
				t.Fatalf("unexpected file permissions: %v", err)
			}
		}
	}
	if got, err := LoadChannelCredential(cfg, id, "https://EXAMPLE.test:443/path", ChannelKeyPool, ref); err != nil || got != secret {
		t.Fatalf("same origin load failed: %v", err)
	}
	for _, tc := range []struct{ id, base, purpose, ref string }{
		{"channel-2", base, ChannelKeyPool, ref},
		{id, base, ChannelSystemToken, ref},
		{id, "http://example.test", ChannelKeyPool, ref},
		{id, "https://other.test", ChannelKeyPool, ref},
		{id, "https://example.test:444", ChannelKeyPool, ref},
		{id, base, ChannelKeyPool, "vault:v1:../something"},
		{id, base, ChannelKeyPool, string(sealed)},
	} {
		if got, err := LoadChannelCredential(cfg, tc.id, tc.base, tc.purpose, tc.ref); err == nil || got != "" {
			t.Fatal("invalid scope or reference accepted")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		target := filepath.Join(t.TempDir(), "copy")
		if err := os.WriteFile(target, sealed, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := LoadChannelCredential(cfg, id, base, ChannelKeyPool, ref); err == nil {
		t.Fatal("missing or symlinked credential accepted")
	}
}

func TestChannelVaultRejectsPublicPaths(t *testing.T) {
	dataDir := t.TempDir()
	t.Setenv("AZHUO_DATA_DIR", dataDir)
	cfg := config.Config{RelaySecretKey: "synthetic-vault-master"}
	for _, test := range []struct{ media, web string }{
		{dataDir, ""}, {"", filepath.Join(dataDir, "channel-secrets")}, {"", filepath.Dir(dataDir)},
	} {
		t.Setenv("AZHUO_CACHE_DIR", test.media)
		cfg.WebDistDir = test.web
		if _, err := StoreChannelCredential(cfg, "id", "https://example.test", ChannelSystemToken, "secret"); err == nil {
			t.Fatal("overlapping public directory accepted")
		}
	}
	if _, err := os.Lstat(filepath.Join(dataDir, "channel-secrets")); !os.IsNotExist(err) {
		t.Fatal("vault created despite public directory overlap")
	}
}

func TestChannelCredentialMigrationPhysicalCleanupAndRetry(t *testing.T) {
	t.Setenv("AZHUO_DATA_DIR", "")
	t.Setenv("AZHUO_CACHE_DIR", "")
	path := filepath.Join(t.TempDir(), "legacy.db")
	if err := migrate.Run(path, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Config{DatabasePath: path, RelaySecretKey: "synthetic-migration-master"}
	ctx := t.Context()
	const id, base = "channel", "https://example.test"
	pool := `["` + strings.Repeat("synthetic-long-key", 512) + `"]`
	const token = "synthetic-system-token"
	oldPool, err := EncryptCredential(cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	oldToken, err := EncryptSecret(cfg.RelaySecretKey, token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO RelayChannel(id,name,baseUrl,apiKeysEncrypted,systemTokenEncrypted,createdAt,updatedAt)
		VALUES (?,?,?,?,?,'','')`, id, id, base, oldPool, oldToken); err != nil {
		t.Fatal(err)
	}
	if err := MigrateCredentials(ctx, db, cfg); err != nil {
		t.Fatal(err)
	}
	var poolRef, tokenRef string
	if err := db.QueryRowContext(ctx, `SELECT apiKeysEncrypted,systemTokenEncrypted FROM RelayChannel WHERE id=?`, id).Scan(&poolRef, &tokenRef); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ purpose, ref, value string }{{ChannelKeyPool, poolRef, pool}, {ChannelSystemToken, tokenRef, token}} {
		if value, err := LoadChannelCredential(cfg, id, base, tc.purpose, tc.ref); err != nil || value != tc.value {
			t.Fatalf("migration changed value: %v", err)
		}
	}
	for _, name := range []string{path, path + "-wal"} {
		raw, err := os.ReadFile(name)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		for _, canary := range []string{oldPool[100:180], oldPool[6000:6100], oldToken[4:]} {
			if bytes.Contains(raw, []byte(canary)) {
				t.Fatal("legacy ciphertext bytes remained in active SQLite files")
			}
		}
	}
	// Simulate interruption after committing references but before the WAL checkpoint.
	if _, err := db.ExecContext(ctx, `INSERT INTO ChannelCredentialCleanup(id) VALUES(1)`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateCredentials(ctx, db, cfg); err != nil {
		t.Fatal(err)
	}
	var pending int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM ChannelCredentialCleanup`).Scan(&pending); err != nil || pending != 0 {
		t.Fatal("pending physical cleanup not completed")
	}
	if err := os.Remove(filepath.Join(cfg.DataDir(), "channel-secrets", strings.TrimPrefix(poolRef, channelRefPrefix))); err != nil {
		t.Fatal(err)
	}
	if err := MigrateCredentials(ctx, db, cfg); err == nil {
		t.Fatal("accepted restored DB without matching credential files")
	}
}

func TestRetiredChannelCleanupAndVaultOnlyWrites(t *testing.T) {
	t.Setenv("AZHUO_DATA_DIR", "")
	path := filepath.Join(t.TempDir(), "deleted-channel.db")
	if err := migrate.Run(path, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	cfg := config.Config{DatabasePath: path, RelaySecretKey: "synthetic-master"}
	secret, err := EncryptCredential(cfg, strings.Repeat("retired-value", 8192))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA secure_delete=OFF`); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO RelayChannel(id,name,baseUrl,apiKeysEncrypted,systemTokenEncrypted,createdAt,updatedAt)
		VALUES ('id','name','https://example.test',?,?,'','')`
	if _, err := conn.ExecContext(ctx, insert, secret, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM RelayChannel`); err != nil {
		t.Fatal(err)
	}
	if err := MigrateCredentials(ctx, db, cfg); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{path, path + "-wal"} {
		raw, err := os.ReadFile(name)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte(secret[10000:10080])) {
			t.Fatal("retired channel ciphertext survived")
		}
	}
	valid := channelRefPrefix + strings.Repeat("a", 64)
	for _, value := range []string{secret, "plaintext", strings.ToUpper(valid), valid[:72], valid + "\x00", valid[:72] + "g"} {
		if _, err := db.Exec(insert, value, ""); err == nil {
			t.Fatal("insert accepted an inline or malformed credential")
		}
	}
	if _, err := db.Exec(insert, valid, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE RelayChannel SET systemTokenEncrypted=?`, "plaintext"); err == nil {
		t.Fatal("update accepted an inline token")
	}
}

func TestPruneChannelCredentialsRespectsGracePeriodAndConcurrentStores(t *testing.T) {
	t.Setenv("AZHUO_DATA_DIR", t.TempDir())
	t.Setenv("AZHUO_CACHE_DIR", "")
	cfg := config.Config{RelaySecretKey: "synthetic-prune-master"}

	freshRef, err := StoreChannelCredential(cfg, "ch-1", "https://example.test", ChannelKeyPool, "fresh-secret")
	if err != nil {
		t.Fatal(err)
	}
	// 默认宽限期内，尚未提交引用的新文件不会被 Prune 误删。
	removed, err := PruneChannelCredentials(cfg, map[string]struct{}{})
	if err != nil || removed != 0 {
		t.Fatalf("expected fresh vault file within grace period to be kept, got removed=%d err=%v", removed, err)
	}
	if got, err := LoadChannelCredential(cfg, "ch-1", "https://example.test", ChannelKeyPool, freshRef); err != nil || got != "fresh-secret" {
		t.Fatalf("fresh credential should remain readable: got=%q err=%v", got, err)
	}

	// 将 mtime 调整到宽限期外后，未引用文件应被物理擦除。
	stalePath := filepath.Join(cfg.DataDir(), "channel-secrets", strings.TrimPrefix(freshRef, channelRefPrefix))
	expired := time.Now().Add(-DefaultChannelVaultPruneGrace - time.Minute)
	if err := os.Chtimes(stalePath, expired, expired); err != nil {
		t.Fatal(err)
	}
	removed, err = PruneChannelCredentials(cfg, map[string]struct{}{})
	if err != nil || removed != 1 {
		t.Fatalf("expected expired unreferenced file to be pruned, got removed=%d err=%v", removed, err)
	}

	// 并发写入与清理不应相互竞争或误删新写入的凭据。
	var wg sync.WaitGroup
	refs := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			ref, sErr := StoreChannelCredential(cfg, "ch-race", "https://example.test", ChannelKeyPool, "race-secret")
			if sErr == nil {
				refs <- ref
			}
		}()
		go func() {
			defer wg.Done()
			_, _ = PruneChannelCredentials(cfg, map[string]struct{}{})
		}()
	}
	wg.Wait()
	close(refs)
	for ref := range refs {
		if got, err := LoadChannelCredential(cfg, "ch-race", "https://example.test", ChannelKeyPool, ref); err != nil || got != "race-secret" {
			t.Fatalf("concurrent prune deleted freshly stored credential %s: err=%v", ref, err)
		}
	}
}
