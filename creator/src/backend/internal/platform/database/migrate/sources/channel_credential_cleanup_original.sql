-- A committed migration may need to resume physical page cleanup after a crash.
CREATE TABLE IF NOT EXISTS "ChannelCredentialCleanup" (
    "id" INTEGER PRIMARY KEY CHECK ("id" = 1)
);
