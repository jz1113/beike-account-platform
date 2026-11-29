package migrate

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
)

func TestRetiredImageMigrationRemovesOnlyRetiredRoutes(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "before.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	items := mustMigrations()
	index := slices.IndexFunc(items, func(row migration) bool { return row.version == "20261122_02_retire_image_bindings" })
	if index < 0 {
		t.Fatal("image retirement migration is missing")
	}
	if err := applyPending(ctx, db, items[:index]); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO RelayChannel(id,name,baseUrl,createdAt,updatedAt) VALUES
		('first','First','https://example.com','',''),
		('second','Second','https://example.net','','')`)
	const bind = `INSERT INTO ChannelModelBinding(id,channelId,canonicalModelId,upstreamModelId,modality,createdAt,updatedAt)
		VALUES (?, ?, ?, ?, 'image', '', '')`
	retired := append(catalogclient.Catalog().RetiredImageModels,
		"cloud:alibaba/QWEN-IMAGE-3/edit", "fal-ai/nano-banana-pro/edit", "google/nano-banana-lite",
		"net-gemini-3.1-flash-image-preview-512px")
	for _, id := range retired {
		exec(bind, id, "first", id, id)
		exec(`INSERT INTO ModelPrice(modelId,priceInMicros,updatedAt) VALUES (?, 12, '')`, id)
	}
	exec(bind, "upstream-only", "second", "custom-drawing", "alibaba/qwen-image-3/text-to-image")
	exec(bind, "duplicate-channel", "second", "gemini-3-pro-image", "gemini-3-pro-image")
	retained := []string{"gpt-image-2", "gemini-nano-banana-2.1", "qwen-image-3.0-pro", "wan2.7-t2v"}
	for _, id := range retained {
		exec(bind, id, "second", id, id)
	}
	if err := applyPending(ctx, db, items); err != nil {
		t.Fatal(err)
	}
	var bindings, prices int
	if err := db.QueryRow(`SELECT count(*) FROM ChannelModelBinding`).Scan(&bindings); err != nil || bindings != len(retained) {
		t.Fatalf("expected %d retained bindings, got %d: %v", len(retained), bindings, err)
	}
	for _, id := range retained {
		var actual string
		if err := db.QueryRow(`SELECT upstreamModelId FROM ChannelModelBinding WHERE id=?`, id).Scan(&actual); err != nil || actual != id {
			t.Fatalf("retained model %q has upstream %q: %v", id, actual, err)
		}
	}
	if err := db.QueryRow(`SELECT count(*) FROM ModelPrice WHERE enabled=0 AND archived=1 AND priceInMicros=12`).Scan(&prices); err != nil || prices != len(retired) {
		t.Fatalf("expected %d archived prices with historical values, got %d: %v", len(retired), prices, err)
	}
}
