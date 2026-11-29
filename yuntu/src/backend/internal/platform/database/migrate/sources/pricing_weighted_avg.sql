ALTER TABLE "PricingSetting" ADD COLUMN "costAveragingMode" TEXT NOT NULL DEFAULT 'weighted';
ALTER TABLE "ModelPrice" ADD COLUMN "officialCostOutMicros" INTEGER NOT NULL DEFAULT 0;
ALTER TABLE "ChannelModelBinding" ADD COLUMN "unitCostOutOverrideMicros" INTEGER NOT NULL DEFAULT 0;
