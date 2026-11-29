package relay

import (
	"database/sql"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func pendingTestReservation(t *testing.T) (config.Config, *sql.DB, relaydomain.ResolvedRoute) {
	t.Helper()
	cfg := setupRelayTestDB(t)
	ctx := t.Context()
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	user := seedTestUser(t, cfg, "settlement-intent@test.local")
	key, _, _, err := CreatePlatformKey(ctx, db, CreatePlatformKeyInput{Points: 100, PaidCents: 1000})
	if err != nil {
		t.Fatal(err)
	}
	route := relaydomain.ResolvedRoute{Mode: "platform", ReservationID: "res-intent", SubmissionID: "vid:op-intent", UserID: user, KeyID: key.ID, Modality: "video", CanonicalModel: "veo3", ReservedMicros: 1000}
	_, err = db.Exec(`INSERT INTO Reservation(id,submissionId,userId,keyId,channelId,canonicalModelId,modality,reservedMicros,createdAt,updatedAt) VALUES(?,?,?,?,'',?,?,?,?,?)`, route.ReservationID, route.SubmissionID, user, key.ID, route.CanonicalModel, route.Modality, route.ReservedMicros, nowTS(), nowTS())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE PlatformKey SET microsReserved=? WHERE id=?`, route.ReservedMicros, key.ID); err != nil {
		t.Fatal(err)
	}
	return cfg, db, route
}

func TestUnknownHoldNeedsEvidenceAndSettlesOnlyOnce(t *testing.T) {
	for _, outcome := range []string{"success", "failure"} {
		t.Run(outcome, func(t *testing.T) {
			cfg, db, route := pendingTestReservation(t)
			ctx := t.Context()
			if err := HoldForProvider(ctx, cfg, route, 6); err != nil {
				t.Fatal(err)
			}
			if err := HoldForProvider(ctx, cfg, route, 6); err == nil {
				t.Fatal("second dispatch acquired the same hold")
			}
			evidence := "provider_invoice:invoice123"
			reconcile := func(outcome, ref string) error {
				return ReconcileAwaitingSettlement(ctx, cfg, route.ReservationID, outcome, ref, "operator")
			}
			if err := reconcile(outcome, evidence); err == nil {
				t.Fatal("could manually close active dispatch")
			}
			if err := MarkProviderUnknown(ctx, cfg, route); err != nil {
				t.Fatal(err)
			}
			if n, err := RefundOrphanSyncReservations(ctx, cfg, time.Time{}); err != nil || n != 0 {
				t.Fatalf("startup refunded unknown %d %v", n, err)
			}
			if n, err := RetrySettlements(ctx, cfg); err != nil || n != 0 {
				t.Fatalf("unknown replayed %d %v", n, err)
			}
			for _, bad := range []string{"", "op-intent", "provider_receipt:op-intent"} {
				if err := reconcile(outcome, bad); err == nil {
					t.Fatal("missing provider evidence accepted")
				}
			}
			for range 2 {
				if err := reconcile(outcome, evidence); err != nil {
					t.Fatal(err)
				}
			}
			opposite := "success"
			if outcome == "success" {
				opposite = "failure"
			}
			if err := reconcile(opposite, evidence); err == nil {
				t.Fatal("contradictory manual outcome accepted")
			}
			var ledger, audit, pending int
			if err := db.QueryRow(`SELECT (SELECT count(*) FROM KeyLedger WHERE refId=?),(SELECT count(*) FROM RelayReconciliation WHERE reservationId=? AND actorId='operator' AND evidenceRef=?),(SELECT count(*) FROM RelaySettlementIntent)`, route.ReservationID, route.ReservationID, evidence).Scan(&ledger, &audit, &pending); err != nil || ledger != 1 || audit != 1 || pending != 0 {
				t.Fatalf("ledger=%d audit=%d pending=%d err=%v", ledger, audit, pending, err)
			}
		})
	}
}

func TestTerminalReceiptRetriesLedgerWithoutProvider(t *testing.T) {
	cfg, db, route := pendingTestReservation(t)
	ctx := t.Context()
	if err := HoldForProvider(ctx, cfg, route, 6); err != nil {
		t.Fatal(err)
	}
	// Isolated bookkeeping fault after accounting evidence has been journaled.
	if _, err := db.Exec(`CREATE TRIGGER fixture_ledger_unavailable BEFORE INSERT ON KeyLedger BEGIN SELECT RAISE(ABORT,'fixture'); END`); err != nil {
		t.Fatal(err)
	}
	outcome := relaydomain.Settlement{Success: true, RawUpstreamCost: 1.25, RawCurrency: "CNY"}
	if err := SettleCall(ctx, cfg, route, outcome); err == nil {
		t.Fatal("expected ledger write failure")
	}
	if n, err := RefundOrphanSyncReservations(ctx, cfg, time.Time{}); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := db.Exec("DROP TRIGGER fixture_ledger_unavailable"); err != nil {
		t.Fatal(err)
	}
	if n, err := RetrySettlements(ctx, cfg); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, err := RetrySettlements(ctx, cfg); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	var count int
	var cost, units float64
	if err := db.QueryRow("SELECT count(*),rawUpstreamCost,units FROM RelayLog WHERE keyId=?", route.KeyID).Scan(&count, &cost, &units); err != nil || count != 1 || cost != 1.25 || units != 6 {
		t.Fatal(count, cost, units, err)
	}
}

func TestLegacySettlementRequiresVerifiedMeterAndPreservesAudit(t *testing.T) {
	cfg, db, route := pendingTestReservation(t)
	ctx := t.Context()
	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		t.Fatal(err)
	}
	var model, modality string
	if err := db.QueryRow("SELECT modelId,modality FROM ModelPrice WHERE billing='unit' AND priceMicros>0 LIMIT 1").Scan(&model, &modality); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE Reservation SET canonicalModelId=?,modality=? WHERE id=?", model, modality, route.ReservationID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO RelaySettlementIntent(reservationId,outcome,details) VALUES(?,'awaiting','{"LegacyUnverified":true}')`, route.ReservationID); err != nil {
		t.Fatal(err)
	}
	if err := SettleCall(ctx, cfg, route, relaydomain.Settlement{Success: true}); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := db.QueryRow("SELECT outcome FROM RelaySettlementIntent WHERE reservationId=?", route.ReservationID).Scan(&state); err != nil || state != "awaiting" {
		t.Fatal(state, err)
	}
	manual := func(units float64, prompt int64) error {
		return ReconcileAwaitingSettlementUsage(ctx, cfg, route.ReservationID, "success", "provider_receipt:receipt085", "operator", units, prompt, 0)
	}
	if err := manual(0, 0); err == nil {
		t.Fatal("legacy success accepted without measured units")
	}
	if err := manual(0, 100); err == nil {
		t.Fatal("legacy unit billing accepted token count")
	}
	if err := manual(3, 0); err != nil {
		t.Fatal(err)
	}
	if err := manual(3, 0); err != nil {
		t.Fatal(err)
	}
	if err := manual(4, 0); err == nil {
		t.Fatal("changed measurement accepted on replay")
	}
	var audit, charged float64
	if err := db.QueryRow("SELECT actualUnits, (SELECT units FROM RelayLog WHERE keyId=?) FROM RelayReconciliation WHERE reservationId=?", route.KeyID, route.ReservationID).Scan(&audit, &charged); err != nil || charged != 3 || audit != 3 {
		t.Fatal(audit, charged, err)
	}
}
