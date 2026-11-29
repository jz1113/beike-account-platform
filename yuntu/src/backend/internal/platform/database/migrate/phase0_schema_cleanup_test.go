package migrate

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

func TestPhase0SchemaCleanup(t *testing.T) {
	const version = "20261119_01_phase0_schema_cleanup"
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))
	for _, name := range []string{"fresh", "upgrade"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			dbPath := filepath.Join(dir, "azhuo.db")
			if name == "upgrade" {
				items := mustMigrations()
				i := slices.IndexFunc(items, func(item migration) bool { return item.version == version })
				if i < 1 {
					t.Fatal("cleanup migration missing")
				}
				legacy, err := sql.Open("sqlite", dbPath)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = legacy.Close() })
				if err := applyPending(context.Background(), legacy, items[:i]); err != nil {
					t.Fatal(err)
				}
				if _, err := legacy.Exec(`INSERT INTO "CoverMemoryEntry"
					("id", "workspaceId", "branch", "rule", "sampleId", "createdAt", "updatedAt")
					VALUES ('legacy-entry', 'workspace', 'cover', 'keep this rule', 'sample', 'now', 'now')`); err != nil {
					t.Fatal(err)
				}
				if err := legacy.Close(); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := Run(dbPath, root, false); err != nil {
					t.Fatal(err)
				}
			}
			db, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for object, want := range map[string]int{
				"AvatarFont": 1, "AvatarVideoTask": 1,
				"CoverMemoryEntry_sample_idx": 0, "CoverMemoryEntry_sample_status_idx": 1,
			} {
				var count int
				if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_schema WHERE name = ?`, object).Scan(&count); err != nil || count != want {
					t.Fatalf("schema object %s count = %d, want %d, err = %v", object, count, want, err)
				}
			}
			var fontCount int
			if err := db.QueryRow(`SELECT COUNT(*) FROM "AvatarFont"`).Scan(&fontCount); err != nil || fontCount != 5 {
				t.Fatalf("built-in avatar font count = %d, want 5, err = %v", fontCount, err)
			}
			if name == "upgrade" {
				var rule string
				err := db.QueryRow(`SELECT "rule" FROM "CoverMemoryEntry" INDEXED BY "CoverMemoryEntry_sample_status_idx"
					WHERE "workspaceId" = 'workspace' AND "sampleId" = 'sample' AND "status" = 'pending'`).Scan(&rule)
				if err != nil || rule != "keep this rule" {
					t.Fatalf("legacy rule = %q, err = %v", rule, err)
				}
				backups, err := filepath.Glob(filepath.Join(dir, "database-backups", "before-"+version+"-*.db"))
				if err != nil || len(backups) != 1 {
					t.Fatalf("expected one pre-upgrade backup, got %d, err = %v", len(backups), err)
				}
			}
		})
	}
}
