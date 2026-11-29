package migrate

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
)

func TestRetiredVideoMigrationRemovesOnlyRetiredRoutes(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "before.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	items := mustMigrations()
	index := slices.IndexFunc(items, func(row migration) bool { return row.version == "20261122_03_retire_video_bindings" })
	if index < 0 {
		t.Fatal("video retirement migration is missing")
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
		VALUES (?, ?, ?, ?, 'video', '', '')`
	var retired []string
	for _, id := range catalogclient.Catalog().RetiredVideoModels {
		// bare gemini-omni-1.1-flash 系后续 37 模型收敛下线，20261122_03 历史迁移仅覆盖 google/gemini-omni-1.1-flash
		if id != "gemini-omni-1.1-flash" {
			retired = append(retired, id)
		}
	}
	retired = append(retired,
		"cloud:GOOGLE/gemini-omni-1.1-flash", "vendor/omni-flash-10s", "openai/GROK-IMAGINE-VIDEO-1-5",
		"net-veo-3.1-components-4k")
	for _, id := range retired {
		exec(bind, id, "first", id, id)
		exec(`INSERT INTO ModelPrice(modelId,priceInMicros,updatedAt) VALUES (?, 12, '')`, id)
	}
	exec(bind, "upstream-only", "second", "custom-video", "vendor/veo3.1-components")
	exec(bind, "duplicate-channel", "second", "grok-imagine-video-1.5", "grok-imagine-video-1.5")
	retained := []string{"grok-1.5-video-15s", "kling-4.0", "gemini-omni-1.2-flash", "veo3.1-fast"}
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
