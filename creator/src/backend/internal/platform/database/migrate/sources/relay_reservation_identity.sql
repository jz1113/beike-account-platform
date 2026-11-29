ALTER TABLE "Reservation" ADD COLUMN "workspaceId" TEXT NOT NULL DEFAULT '';
ALTER TABLE "Reservation" ADD COLUMN "requestUserId" TEXT NOT NULL DEFAULT '';
ALTER TABLE "Reservation" ADD COLUMN "credentialFingerprint" TEXT NOT NULL DEFAULT '';
ALTER TABLE "Reservation" ADD COLUMN "requestFingerprint" TEXT NOT NULL DEFAULT '';
