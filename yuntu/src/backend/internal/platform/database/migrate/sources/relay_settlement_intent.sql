CREATE TABLE "RelaySettlementIntent" (
    "reservationId" TEXT PRIMARY KEY NOT NULL REFERENCES "Reservation"("id"),
    "outcome" TEXT NOT NULL CHECK ("outcome" IN ('awaiting', 'success', 'failure')),
    "details" TEXT NOT NULL DEFAULT '{}',
    "reviewAfter" INTEGER NOT NULL DEFAULT 0,
    "lastAttempt" TEXT NOT NULL DEFAULT ''
);
CREATE INDEX "RelaySettlementIntent_outcome_attempt" ON "RelaySettlementIntent" ("outcome", "lastAttempt");
-- Older versions recorded neither a dispatch hold nor definitive evidence that
-- an orphan was never sent. Preserve every outstanding balance for reconciliation.
INSERT INTO "RelaySettlementIntent" ("reservationId", "outcome", "details", "reviewAfter")
SELECT "id", 'awaiting', '{"LegacyUnverified":true}', 0 FROM "Reservation" WHERE "status" = 'reserved';
CREATE TABLE "RelayReconciliation" (
    "reservationId" TEXT PRIMARY KEY NOT NULL REFERENCES "Reservation"("id"),
    "outcome" TEXT NOT NULL CHECK ("outcome" IN ('success', 'failure')),
    "evidenceRef" TEXT NOT NULL,
    "actorId" TEXT NOT NULL,
    "createdAt" TEXT NOT NULL
);
