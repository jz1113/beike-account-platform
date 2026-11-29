package migrate

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

func TestMigrationRedactsHistoricalChannelDiagnostics(t *testing.T) {
	items := mustMigrations()
	next := slices.IndexFunc(items, func(m migration) bool { return m.version == "20261120_06_relay_diagnostic_privacy" })
	if next < 0 {
		t.Fatal("diagnostic migration missing")
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if err := applyPending(ctx, db, items[:next]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO RelayChannel(id,name,baseUrl,createdAt,updatedAt,balanceCnyCents,balanceSyncError)
		VALUES ('ch','channel','https://example.test','created','updated',43,'[INFO] synthetic-old-token')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ChannelModelBinding(id,channelId,canonicalModelId,upstreamModelId,modality,createdAt,updatedAt,verifiedStatus,lastProbeError)
		VALUES ('binding','ch','model','model','multimodal','created','updated','failed','探活返回 HTTP 401: synthetic-old-token')`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := applyPending(ctx, db, items); err != nil {
			t.Fatal(err)
		}
	}
	var rows int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM RelayChannel c JOIN ChannelModelBinding b ON b.channelId=c.id
		WHERE c.balanceCnyCents=43 AND c.balanceSyncError='[INFO] 历史查额详情已隐藏，可重新同步' AND c.updatedAt='updated'
		AND b.verifiedStatus='failed' AND b.lastProbeError='探活返回 HTTP 401' AND b.updatedAt='updated'`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("preserved channel diagnostics: rows=%d, err=%v", rows, err)
	}
}
