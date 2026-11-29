ALTER TABLE "PricingSetting" ADD COLUMN "registerRequireEmailCode" INTEGER NOT NULL DEFAULT 0;
ALTER TABLE "PricingSetting" ADD COLUMN "adminPasswordHash" TEXT NOT NULL DEFAULT '';
