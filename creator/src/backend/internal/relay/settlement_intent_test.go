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
				return ReconcileAwaitingSettlementUsage(ctx, cfg, route.ReservationID, outcome, ref, "operator", 0, 0, 0)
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

func TestSettlementPriceFallbackAndBalanceAdjustment(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		tokens, charge, overage int64
		units                   float64
		snapshot                string
	}{
		{"无 Token 时按已计量单位结算", 0, 600, 0, 2, "token"},
		{"退还多余预扣", 400, 400, 0, 0, "token"},
		{"余额充足时补扣", 1400, 1400, 0, 0, "token"},
		{"历史空快照回退实时价格", 400, 800, 0, 0, ""},
		{"无效快照回退实时价格", 400, 800, 0, 0, "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, db, route := pendingTestReservation(t)
			ctx := t.Context()
			if _, err := db.Exec(`INSERT INTO "ModelPrice" ("modelId","modality","billing","unit","priceOutMicros","source","updatedAt")
				VALUES ('gpt-6-luna','multimodal','token','million_tokens',2000000,'custom','')
				ON CONFLICT("modelId") DO UPDATE SET "priceOutMicros"=excluded."priceOutMicros","source"=excluded."source"`); err != nil {
				t.Fatal(err)
			}
			snapshot := tc.snapshot
			if snapshot == "token" {
				snapshot = `{"billing":"token","priceOutMicros":1000000,"priceMicros":300}`
			} else if snapshot == "invalid" {
				snapshot = `{"billing":"token","priceOutMicros":-1}`
			}
			if _, err := db.Exec(`UPDATE "Reservation" SET "priceSnapshotJson"=?,
				"canonicalModelId"='gpt-6-luna',"modality"='multimodal' WHERE "id"=?`, snapshot, route.ReservationID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE "PlatformKey" SET "microsTotal"=2300,"microsUsed"=200,
				"microsReserved"="microsReserved"+500 WHERE "id"=?`, route.KeyID); err != nil {
				t.Fatal(err)
			}
			result := relaydomain.Settlement{Success: true, CompletionTokens: tc.tokens, ActualUnits: tc.units}
			for range 2 {
				if err := SettleCall(ctx, cfg, route, result); err != nil {
					t.Fatal(err)
				}
			}
			var used, reserved, charge, overage, entries, delta int64
			err := db.QueryRow(`SELECT k."microsUsed",k."microsReserved",r."settledMicros",r."overageMicros",
				(SELECT COUNT(*) FROM "KeyLedger" WHERE "refId"=r."id"),
				(SELECT COALESCE(SUM("micros"),0) FROM "KeyLedger" WHERE "refId"=r."id")
				FROM "Reservation" r JOIN "PlatformKey" k ON k."id"=r."keyId" WHERE r."id"=?`, route.ReservationID).
				Scan(&used, &reserved, &charge, &overage, &entries, &delta)
			if err != nil || used != 200+tc.charge || reserved != 500 || charge != tc.charge ||
				overage != tc.overage || entries != 1 || delta != -tc.charge {
				t.Fatalf("已用=%d 在途=%d 实扣=%d 超额=%d 流水数=%d 变动=%d 错误=%v",
					used, reserved, charge, overage, entries, delta, err)
			}
		})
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
