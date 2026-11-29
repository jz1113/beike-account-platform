-- Every pre-vault database can have retired ciphertext on old pages, even with no live channels.
CREATE TABLE IF NOT EXISTS "ChannelCredentialCleanup" (
    "id" INTEGER PRIMARY KEY CHECK ("id" = 1),
    "stage" TEXT NOT NULL DEFAULT 'vacuum' CHECK ("stage" IN ('legacy', 'vacuum'))
);
INSERT OR IGNORE INTO "ChannelCredentialCleanup" ("id", "stage") VALUES (1, 'legacy');

CREATE TRIGGER "RelayChannel_private_credential_insert"
BEFORE INSERT ON "RelayChannel"
WHEN NOT EXISTS (SELECT 1 FROM "ChannelCredentialCleanup" WHERE "stage" = 'legacy')
 AND EXISTS (
    SELECT 1 FROM (SELECT NEW."apiKeysEncrypted" AS ref UNION ALL SELECT NEW."systemTokenEncrypted")
    WHERE ref <> '' AND (typeof(ref) <> 'text'
        OR length(CAST(ref AS BLOB)) <> 73 OR substr(ref, 1, 9) <> 'vault:v1:'
        OR instr(ref, char(0)) <> 0 OR substr(ref, 10) GLOB '*[^0-9a-f]*')
 )
BEGIN
    SELECT RAISE(ABORT, 'Channel credentials require a vault reference');
END;

CREATE TRIGGER "RelayChannel_private_credential_update"
BEFORE UPDATE OF "apiKeysEncrypted", "systemTokenEncrypted" ON "RelayChannel"
WHEN NOT EXISTS (SELECT 1 FROM "ChannelCredentialCleanup" WHERE "stage" = 'legacy')
 AND EXISTS (
    SELECT 1 FROM (SELECT NEW."apiKeysEncrypted" AS ref UNION ALL SELECT NEW."systemTokenEncrypted")
    WHERE ref <> '' AND (typeof(ref) <> 'text'
        OR length(CAST(ref AS BLOB)) <> 73 OR substr(ref, 1, 9) <> 'vault:v1:'
        OR instr(ref, char(0)) <> 0 OR substr(ref, 10) GLOB '*[^0-9a-f]*')
 )
BEGIN
    SELECT RAISE(ABORT, 'Channel credentials require a vault reference');
END;
