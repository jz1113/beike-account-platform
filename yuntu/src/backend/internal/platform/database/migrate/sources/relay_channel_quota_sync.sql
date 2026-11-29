ALTER TABLE "RelayChannel" ADD COLUMN "balanceQueryMode" TEXT NOT NULL DEFAULT 'none';
ALTER TABLE "RelayChannel" ADD COLUMN "upstreamUserId" TEXT NOT NULL DEFAULT '';
ALTER TABLE "RelayChannel" ADD COLUMN "systemTokenEncrypted" TEXT NOT NULL DEFAULT '';
ALTER TABLE "RelayChannel" ADD COLUMN "balanceSyncAt" TEXT NOT NULL DEFAULT '';
ALTER TABLE "RelayChannel" ADD COLUMN "balanceSyncError" TEXT NOT NULL DEFAULT '';
