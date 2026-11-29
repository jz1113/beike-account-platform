ALTER TABLE "PlatformKey" ADD COLUMN "grantMicros" INTEGER NOT NULL DEFAULT 0;
ALTER TABLE "PlatformKey" ADD COLUMN "purchasedMicros" INTEGER NOT NULL DEFAULT 0;

UPDATE "PlatformKey"
SET "grantMicros" = CASE WHEN "id" LIKE 'ent_key_%' THEN "microsTotal" ELSE 0 END,
    "purchasedMicros" = CASE WHEN "id" LIKE 'ent_key_%' THEN 0 ELSE "microsTotal" END
WHERE "microsTotal" > 0 AND "grantMicros" = 0 AND "purchasedMicros" = 0;

ALTER TABLE "Reservation" ADD COLUMN "priceSnapshotJson" TEXT NOT NULL DEFAULT '';
ALTER TABLE "Reservation" ADD COLUMN "overageMicros" INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS "RedeemBatch" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "name" TEXT NOT NULL,
    "batchCode" TEXT NOT NULL UNIQUE,
    "faceValueMicros" INTEGER NOT NULL,
    "count" INTEGER NOT NULL,
    "redeemedCount" INTEGER NOT NULL DEFAULT 0,
    "paidCents" INTEGER NOT NULL DEFAULT 0,
    "status" TEXT NOT NULL DEFAULT 'active',
    "expiresAt" TEXT NOT NULL DEFAULT '',
    "note" TEXT NOT NULL DEFAULT '',
    "createdBy" TEXT NOT NULL,
    "createdAt" TEXT NOT NULL,
    "updatedAt" TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS "RedeemCode" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "batchId" TEXT NOT NULL REFERENCES "RedeemBatch"("id"),
    "codeHash" TEXT NOT NULL UNIQUE,
    "codePrefix" TEXT NOT NULL,
    "faceValueMicros" INTEGER NOT NULL,
    "paidCents" INTEGER NOT NULL DEFAULT 0,
    "status" TEXT NOT NULL DEFAULT 'active',
    "redeemedByUserId" TEXT NOT NULL DEFAULT '',
    "redeemedByKeyId" TEXT NOT NULL DEFAULT '',
    "redeemedAt" TEXT NOT NULL DEFAULT '',
    "expiresAt" TEXT NOT NULL DEFAULT '',
    "createdAt" TEXT NOT NULL,
    "updatedAt" TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS "RedeemBatch_status_expiresAt_idx" ON "RedeemBatch"("status", "expiresAt");
CREATE INDEX IF NOT EXISTS "RedeemCode_batchId_status_idx" ON "RedeemCode"("batchId", "status");
CREATE INDEX IF NOT EXISTS "RedeemCode_status_expiresAt_idx" ON "RedeemCode"("status", "expiresAt");
CREATE INDEX IF NOT EXISTS "RedeemCode_redeemedByUserId_idx" ON "RedeemCode"("redeemedByUserId");
CREATE INDEX IF NOT EXISTS "RedeemCode_redeemedByKeyId_idx" ON "RedeemCode"("redeemedByKeyId");
