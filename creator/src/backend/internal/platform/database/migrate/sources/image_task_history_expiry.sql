ALTER TABLE "ImageTask" ADD COLUMN "expiredHistoryUrl" TEXT;
CREATE INDEX "ImageTask_signed_history_candidates" ON "ImageTask" ("workspaceId", "id")
WHERE "expiredHistoryUrl" IS NOT "resultUrl" AND "status" = 'SUCCESS'
  AND COALESCE(NULLIF("mediaType", ''), 'image') = 'image' AND "resultUrl" GLOB 'https://*[?]*';
