ALTER TABLE "Reservation" ADD COLUMN "mediaRecordId" TEXT NOT NULL DEFAULT '';
ALTER TABLE "RelayReconciliation" ADD COLUMN "actualUnits" REAL NOT NULL DEFAULT 0;
ALTER TABLE "RelayReconciliation" ADD COLUMN "promptTokens" INTEGER NOT NULL DEFAULT 0;
ALTER TABLE "RelayReconciliation" ADD COLUMN "completionTokens" INTEGER NOT NULL DEFAULT 0;
