package migrate

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
)

func TestRetiredMultimodalMigrationRemovesBindingsAndArchivesPrices(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "before.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	items := mustMigrations()
	index := slices.IndexFunc(items, func(row migration) bool { return row.version == "20261122_01_retire_multimodal_bindings" })
	if index < 0 {
		t.Fatal("retirement migration is missing")
	}
	ctx := t.Context()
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
		('comfly','Comfly','https://example.com','',''),
		('secondary','Secondary','https://example.com','','')`)
	const bind = `INSERT INTO ChannelModelBinding(id,channelId,canonicalModelId,upstreamModelId,modality,createdAt,updatedAt)
		VALUES (?, ?, ?, ?, 'multimodal', '', '')`
	models := catalogclient.Catalog().RetiredMultimodalModels
	for _, id := range models {
		exec(bind, id, "comfly", id, id)
		exec(`INSERT INTO ModelPrice(modelId,priceInMicros,updatedAt) VALUES (?, 12, '')`, id)
	}
	exec(bind, "other", "secondary", "gpt-6-sol", "openai-responses:vendor/net-GPT-5.6-SOL")
	exec(bind, "keep", "secondary", "deepseek-v4.1-flash-1017", "deepseek-v4.1-flash-1017")
	if err := applyPending(ctx, db, items); err != nil {
		t.Fatal(err)
	}
	var bindings, prices int
	if err := db.QueryRow(`SELECT count(*) FROM ChannelModelBinding`).Scan(&bindings); err != nil || bindings != 1 {
		t.Fatalf("expected only the retained DeepSeek variant, got %d bindings: %v", bindings, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM ModelPrice WHERE enabled=0 AND archived=1 AND priceInMicros=12`).Scan(&prices); err != nil || prices != len(models) {
		t.Fatalf("expected %d archived prices with their historical values, got %d: %v", len(models), prices, err)
	}
}
