package migrate

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

func TestMediaTaskIdentityMigrationKeepsExistingReceipts(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "before.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	items := mustMigrations()
	index := slices.IndexFunc(items, func(row migration) bool { return row.version == "20261121_01_media_task_identity" })
	if index < 0 {
		t.Fatal("media task identity migration is missing")
	}
	ctx := t.Context()
	if err := applyPending(ctx, db, items[:index]); err != nil {
		t.Fatal(err)
	}
	insert := func(id, typeName string) error {
		_, err := db.ExecContext(ctx, `INSERT INTO "ImageTask" ("id","workspaceId","taskId","mediaType","prompt","updatedAt")
			VALUES (?, 'fixture', 'shared-number', ?, '', '2026-11-21')`, id, typeName)
		return err
	}
	if err := insert("original", "image"); err != nil {
		t.Fatal(err)
	}
	if err := insert("second", "image"); err == nil {
		t.Fatal("old migration unexpectedly accepted a duplicate provider number")
	}
	if err := applyPending(ctx, db, items); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][2]string{{"second", "image"}, {"third", "video"}, {"voice", "audio"}} {
		if err := insert(row[0], row[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := insert("duplicate-local", "depth-video"); err == nil {
		t.Fatal("local ID uniqueness was removed")
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "ImageTask" WHERE "taskId"='shared-number'`).Scan(&count); err != nil || count != 4 {
		t.Fatalf("previous receipt or new work was lost: count=%d, err=%v", count, err)
	}
}
