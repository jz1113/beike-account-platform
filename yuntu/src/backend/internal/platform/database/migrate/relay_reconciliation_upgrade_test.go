package migrate

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

func TestRelayReconciliationUsageUpgradesBothPublishedLedgers(t *testing.T) {
	items := mustMigrations()
	next := slices.IndexFunc(items, func(m migration) bool { return m.version == "20261120_05_relay_reconciliation_usage" })
	if next < 0 {
		t.Fatal("reconciliation usage migration missing")
	}
	const delta = "relay_reconciliation_usage.sql"
	for _, variant := range []string{"original", "expanded"} {
		t.Run(variant, func(t *testing.T) {
			db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "history.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx := t.Context()
			if err := applyPending(ctx, db, items[:next]); err != nil {
				t.Fatal(err)
			}
			execSQL := func(query string, args ...any) {
				t.Helper()
				if _, err := db.ExecContext(ctx, query, args...); err != nil {
					t.Fatal(err)
				}
			}
			execSQL(`INSERT INTO Reservation(id,submissionId,userId,keyId,channelId,createdAt,updatedAt,reservedMicros,status)
				VALUES ('sent','submit','user','key','channel','2026-11-20','2026-11-20',100,'reserved'),
				       ('unsent','fresh','user','key','channel','2026-11-20','2026-11-20',200,'reserved')`)
			execSQL(`INSERT INTO RelaySettlementIntent VALUES ('sent','success','{"Units":3}',42,'last')`)
			execSQL(`INSERT INTO RelayReconciliation(reservationId,outcome,evidenceRef,actorId,createdAt)
				VALUES ('sent','success','evidence','actor','2026-11-20')`)

			wantRecord := ""
			var wantUnits float64
			var wantIn, wantOut int
			if variant == "expanded" {
				if err := execScript(ctx, db, sourceText(delta), false); err != nil {
					t.Fatal(err)
				}
				execSQL(`UPDATE _BeikeMigration SET checksum=? WHERE version='20261120_01_relay_reservation_identity'`, "338d09c5332fcaf7e10233e87f8e42764248363ee90acf96ab6966bc2aa7efeb")
				execSQL(`UPDATE _BeikeMigration SET checksum=? WHERE version='20261120_02_relay_settlement_intent'`, "be4045dd24a8909bcf4cd5f266eb4cfc0237485a74e92be8e10fb8a75ed9cdbc")
				wantRecord, wantUnits, wantIn, wantOut = "record", 2.5, 3, 4
				execSQL(`UPDATE Reservation SET mediaRecordId=? WHERE id='sent'`, wantRecord)
				execSQL(`UPDATE RelayReconciliation SET actualUnits=?,promptTokens=?,completionTokens=?`, wantUnits, wantIn, wantOut)
			}
			for range 2 {
				if err := applyPending(ctx, db, items); err != nil {
					t.Fatal(err)
				}
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM RelaySettlementIntent`).Scan(&count); err != nil || count != 1 {
				t.Fatalf("intents=%d err=%v", count, err)
			}
			if err := db.QueryRow(`SELECT COUNT(*) FROM RelaySettlementIntent i JOIN Reservation r ON r.id=i.reservationId
				JOIN RelayReconciliation a ON a.reservationId=r.id WHERE i.reservationId='sent' AND i.outcome='success'
				AND i.details='{"Units":3}' AND i.reviewAfter=42 AND i.lastAttempt='last' AND r.mediaRecordId=?
				AND a.actualUnits=? AND a.promptTokens=? AND a.completionTokens=? AND a.evidenceRef='evidence'`,
				wantRecord, wantUnits, wantIn, wantOut).Scan(&count); err != nil || count != 1 {
				t.Fatalf("preserved receipt=%d err=%v", count, err)
			}
		})
	}
}
