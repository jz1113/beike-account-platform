ALTER TABLE "ChannelCredentialCleanup" ADD COLUMN "diagnosticsPending"
    INTEGER NOT NULL DEFAULT 0 CHECK ("diagnosticsPending" IN (0, 1));

-- The expanded _07 checksum was also used before diagnostic redaction shipped.
-- Keep its vault-only triggers enabled while checking a completed or vacuum-stage database.
INSERT INTO "ChannelCredentialCleanup" ("id", "stage", "diagnosticsPending")
SELECT 1, 'vacuum', 1 FROM "_BeikeMigration"
WHERE "version" = '20261120_07_channel_credential_cleanup'
  AND "checksum" = '4bd4cfc5a5c7ee6e9d066213dde8fa80d41eee003e044bd712cabe623634cfe3'
ON CONFLICT ("id") DO UPDATE SET "diagnosticsPending" = 1 WHERE "stage" = 'vacuum';
