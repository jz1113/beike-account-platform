-- The original _07 had only an optional id. Both its pending and completed
-- states require the first diagnostic scrub before the final page cleanup.
ALTER TABLE "ChannelCredentialCleanup" ADD COLUMN
    "stage" TEXT NOT NULL DEFAULT 'vacuum' CHECK ("stage" IN ('legacy', 'vacuum'));
UPDATE "ChannelCredentialCleanup" SET "stage" = 'legacy' WHERE "id" = 1;
