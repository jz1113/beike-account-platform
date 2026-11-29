package migrate

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

func TestSettlementUpgradePreservesEveryOpenLegacyReservation(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	items := mustMigrations()
	i := slices.IndexFunc(items, func(m migration) bool { return m.version == "20261120_02_relay_settlement_intent" })
	if i < 1 {
		t.Fatal("settlement migration missing")
	}
	if err = applyPending(ctx, db, items[:i]); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ id, status, task string }{
		{"pending", "reserved", ""}, {"accepted", "reserved", "task"}, {"paid", "settled", ""}, {"returned", "refunded", ""},
	} {
		if _, err = db.Exec(`INSERT INTO Reservation(id,submissionId,userId,keyId,channelId,createdAt,updatedAt,reservedMicros,status,upstreamTaskId)
			VALUES(?,?,'user','key','channel','2026-10-01','2026-10-01',100,?,?)`, row.id, row.id, row.status, row.task); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err = applyPending(ctx, db, items); err != nil {
			t.Fatal(err)
		}
	}
	var held, total int
	if err = db.QueryRow(`SELECT COUNT(*) FROM RelaySettlementIntent i JOIN Reservation r ON r.id=i.reservationId
		WHERE r.id IN ('pending','accepted') AND r.status='reserved' AND r.reservedMicros=100 AND i.outcome='awaiting'
		AND json_extract(i.details,'$.LegacyUnverified') AND i.reviewAfter=0`).Scan(&held); err != nil || held != 2 {
		t.Fatalf("legacy holds=%d err=%v", held, err)
	}
	if err = db.QueryRow(`SELECT COUNT(*) FROM RelaySettlementIntent`).Scan(&total); err != nil || total != held {
		t.Fatalf("total intents=%d err=%v", total, err)
	}
}
