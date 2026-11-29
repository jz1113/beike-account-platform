ALTER TABLE "Reservation" ADD COLUMN "canonicalModelId" TEXT NOT NULL DEFAULT '';
ALTER TABLE "Reservation" ADD COLUMN "upstreamModelId" TEXT NOT NULL DEFAULT '';
ALTER TABLE "Reservation" ADD COLUMN "modality" TEXT NOT NULL DEFAULT '';
ALTER TABLE "Reservation" ADD COLUMN "protocol" TEXT NOT NULL DEFAULT '';
ALTER TABLE "Reservation" ADD COLUMN "endpointOverride" TEXT NOT NULL DEFAULT '';
