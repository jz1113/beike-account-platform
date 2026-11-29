-- 旧版本在首次读取策略时才建表，未显式开启的融合安装只由宿主认证。
CREATE TABLE IF NOT EXISTS "RuntimePolicy" (
    "id" INTEGER PRIMARY KEY,
    "allowPublicRegister" INTEGER NOT NULL DEFAULT -1,
    "requireMembershipForByok" INTEGER NOT NULL DEFAULT 0
);
ALTER TABLE "User" ADD COLUMN "legacyEnterpriseLogin" INTEGER NOT NULL DEFAULT 0;
UPDATE "User" SET "legacyEnterpriseLogin" = 1
WHERE substr("id", 1, 6) <> 'ent_u_' AND "passwordHash" <> ''
  AND EXISTS (SELECT 1 FROM "RuntimePolicy" WHERE "id" = 1 AND "allowPublicRegister" = 1);

ALTER TABLE "PricingSetting" ADD COLUMN "requireMembershipForByok" INTEGER NOT NULL DEFAULT 0;
INSERT OR IGNORE INTO "PricingSetting" ("id", "updatedAt") VALUES (1, CURRENT_TIMESTAMP);
UPDATE "PricingSetting" SET "requireMembershipForByok" =
    COALESCE((SELECT "requireMembershipForByok" FROM "RuntimePolicy" WHERE "id" = 1), 0)
WHERE "id" = 1;
DROP TABLE "RuntimePolicy";
DROP TABLE "EmailCode";
ALTER TABLE "PricingSetting" DROP COLUMN "registerRequireEmailCode";
ALTER TABLE "PricingSetting" DROP COLUMN "smtpPassEncrypted";
ALTER TABLE "PricingSetting" DROP COLUMN "smtpHost";
ALTER TABLE "PricingSetting" DROP COLUMN "smtpPort";
ALTER TABLE "PricingSetting" DROP COLUMN "smtpSecure";
ALTER TABLE "PricingSetting" DROP COLUMN "smtpUser";
ALTER TABLE "PricingSetting" DROP COLUMN "smtpFrom";
