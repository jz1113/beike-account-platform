CREATE TABLE IF NOT EXISTS "User" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "email" TEXT NOT NULL UNIQUE,
    "nickname" TEXT NOT NULL DEFAULT '',
    "passwordHash" TEXT NOT NULL DEFAULT '',
    "status" TEXT NOT NULL DEFAULT 'active',
    "activeKeyId" TEXT NOT NULL DEFAULT '',
    "workspaceId" TEXT NOT NULL DEFAULT '',
    "lastActiveAt" TEXT NOT NULL DEFAULT '',
    "createdAt" TEXT NOT NULL,
    "updatedAt" TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS "User_status_idx" ON "User"("status");
CREATE INDEX IF NOT EXISTS "User_activeKeyId_idx" ON "User"("activeKeyId");

CREATE TABLE IF NOT EXISTS "UserSession" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "userId" TEXT NOT NULL,
    "tokenHash" TEXT NOT NULL UNIQUE,
    "ip" TEXT NOT NULL DEFAULT '',
    "userAgent" TEXT NOT NULL DEFAULT '',
    "expiresAt" TEXT NOT NULL,
    "createdAt" TEXT NOT NULL,
    FOREIGN KEY ("userId") REFERENCES "User"("id") ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS "UserSession_userId_idx" ON "UserSession"("userId");
CREATE INDEX IF NOT EXISTS "UserSession_expiresAt_idx" ON "UserSession"("expiresAt");

CREATE TABLE IF NOT EXISTS "EmailCode" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "email" TEXT NOT NULL,
    "purpose" TEXT NOT NULL,
    "codeHash" TEXT NOT NULL,
    "attempts" INTEGER NOT NULL DEFAULT 0,
    "requestIp" TEXT NOT NULL DEFAULT '',
    "expiresAt" TEXT NOT NULL,
    "consumedAt" TEXT NOT NULL DEFAULT '',
    "createdAt" TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS "EmailCode_email_purpose_createdAt_idx" ON "EmailCode"("email", "purpose", "createdAt");
CREATE INDEX IF NOT EXISTS "EmailCode_requestIp_createdAt_idx" ON "EmailCode"("requestIp", "createdAt");

CREATE TABLE IF NOT EXISTS "AdminSession" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "username" TEXT NOT NULL,
    "tokenHash" TEXT NOT NULL UNIQUE,
    "ip" TEXT NOT NULL DEFAULT '',
    "expiresAt" TEXT NOT NULL,
    "createdAt" TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS "AdminSession_expiresAt_idx" ON "AdminSession"("expiresAt");

CREATE TABLE IF NOT EXISTS "AdminLoginAttempt" (
    "ip" TEXT NOT NULL PRIMARY KEY,
    "failures" INTEGER NOT NULL DEFAULT 0,
    "lockedUntil" TEXT NOT NULL DEFAULT '',
    "updatedAt" TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS "PlatformKey" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "keyHash" TEXT NOT NULL UNIQUE,
    "keyPrefix" TEXT NOT NULL,
    "boundUserId" TEXT NOT NULL DEFAULT '',
    "assignedEmail" TEXT NOT NULL DEFAULT '',
    "microsTotal" INTEGER NOT NULL DEFAULT 0,
    "microsUsed" INTEGER NOT NULL DEFAULT 0,
    "microsReserved" INTEGER NOT NULL DEFAULT 0,
    "paidCents" INTEGER NOT NULL DEFAULT 0,
    "note" TEXT NOT NULL DEFAULT '',
    "status" TEXT NOT NULL DEFAULT 'active',
    "expiresAt" TEXT NOT NULL DEFAULT '',
    "lastUsedAt" TEXT NOT NULL DEFAULT '',
    "createdAt" TEXT NOT NULL,
    "updatedAt" TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS "PlatformKey_boundUserId_idx" ON "PlatformKey"("boundUserId");
CREATE INDEX IF NOT EXISTS "PlatformKey_assignedEmail_idx" ON "PlatformKey"("assignedEmail");
CREATE INDEX IF NOT EXISTS "PlatformKey_status_idx" ON "PlatformKey"("status");

CREATE TABLE IF NOT EXISTS "KeyLedger" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "keyId" TEXT NOT NULL,
    "userId" TEXT NOT NULL DEFAULT '',
    "kind" TEXT NOT NULL,
    "micros" INTEGER NOT NULL DEFAULT 0,
    "paidCents" INTEGER NOT NULL DEFAULT 0,
    "refId" TEXT NOT NULL DEFAULT '',
    "note" TEXT NOT NULL DEFAULT '',
    "createdAt" TEXT NOT NULL,
    FOREIGN KEY ("keyId") REFERENCES "PlatformKey"("id") ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS "KeyLedger_keyId_createdAt_idx" ON "KeyLedger"("keyId", "createdAt");
CREATE INDEX IF NOT EXISTS "KeyLedger_userId_createdAt_idx" ON "KeyLedger"("userId", "createdAt");

CREATE TABLE IF NOT EXISTS "RelayChannel" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "name" TEXT NOT NULL,
    "protocol" TEXT NOT NULL DEFAULT 'openai',
    "billingCurrency" TEXT NOT NULL DEFAULT 'CNY',
    "quotaPerUsd" INTEGER NOT NULL DEFAULT 500000,
    "customFxRate" TEXT NOT NULL DEFAULT '',
    "baseUrl" TEXT NOT NULL,
    "apiKeysEncrypted" TEXT NOT NULL DEFAULT '',
    "costFactor" REAL NOT NULL DEFAULT 1.0,
    "balanceRaw" REAL NOT NULL DEFAULT 0,
    "balanceCnyCents" INTEGER NOT NULL DEFAULT 0,
    "priority" INTEGER NOT NULL DEFAULT 100,
    "weight" INTEGER NOT NULL DEFAULT 100,
    "status" TEXT NOT NULL DEFAULT 'enabled',
    "successRate" REAL NOT NULL DEFAULT 1.0,
    "avgLatencyMs" INTEGER NOT NULL DEFAULT 0,
    "createdAt" TEXT NOT NULL,
    "updatedAt" TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS "RelayChannel_status_priority_idx" ON "RelayChannel"("status", "priority");

CREATE TABLE IF NOT EXISTS "ChannelModelBinding" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "channelId" TEXT NOT NULL,
    "canonicalModelId" TEXT NOT NULL,
    "upstreamModelId" TEXT NOT NULL,
    "modality" TEXT NOT NULL,
    "protocolOverride" TEXT NOT NULL DEFAULT '',
    "endpointOverride" TEXT NOT NULL DEFAULT '',
    "unitCostCurrency" TEXT NOT NULL DEFAULT '',
    "unitCostOverrideMicros" INTEGER NOT NULL DEFAULT 0,
    "verifiedStatus" TEXT NOT NULL DEFAULT 'unverified',
    "lastProbeAt" TEXT NOT NULL DEFAULT '',
    "lastProbeError" TEXT NOT NULL DEFAULT '',
    "enabled" INTEGER NOT NULL DEFAULT 1,
    "createdAt" TEXT NOT NULL,
    "updatedAt" TEXT NOT NULL,
    UNIQUE("channelId", "canonicalModelId", "modality"),
    FOREIGN KEY ("channelId") REFERENCES "RelayChannel"("id") ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS "ChannelModelBinding_model_modality_idx" ON "ChannelModelBinding"("canonicalModelId", "modality", "enabled");

CREATE TABLE IF NOT EXISTS "ModelPrice" (
    "modelId" TEXT NOT NULL PRIMARY KEY,
    "modality" TEXT NOT NULL DEFAULT 'multimodal',
    "billing" TEXT NOT NULL DEFAULT 'unit',
    "unit" TEXT NOT NULL DEFAULT 'image',
    "officialCostCurrency" TEXT NOT NULL DEFAULT 'CNY',
    "officialCostMicros" INTEGER NOT NULL DEFAULT 0,
    "priceMicros" INTEGER NOT NULL DEFAULT 0,
    "priceInMicros" INTEGER NOT NULL DEFAULT 0,
    "priceOutMicros" INTEGER NOT NULL DEFAULT 0,
    "enabled" INTEGER NOT NULL DEFAULT 1,
    "updatedAt" TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS "PricingSetting" (
    "id" INTEGER NOT NULL PRIMARY KEY CHECK ("id" = 1),
    "pointsPerYuan" INTEGER NOT NULL DEFAULT 10,
    "usdToCnyRate" REAL NOT NULL DEFAULT 7.25,
    "minMarginBp" INTEGER NOT NULL DEFAULT 3000,
    "strategy" TEXT NOT NULL DEFAULT 'cost_first',
    "lowBalanceCents" INTEGER NOT NULL DEFAULT 5000,
    "smtpHost" TEXT NOT NULL DEFAULT '',
    "smtpPort" INTEGER NOT NULL DEFAULT 465,
    "smtpSecure" TEXT NOT NULL DEFAULT 'ssl',
    "smtpUser" TEXT NOT NULL DEFAULT '',
    "smtpPassEncrypted" TEXT NOT NULL DEFAULT '',
    "smtpFrom" TEXT NOT NULL DEFAULT '',
    "updatedAt" TEXT NOT NULL
);

INSERT OR IGNORE INTO "PricingSetting" (
    "id", "pointsPerYuan", "usdToCnyRate", "minMarginBp", "strategy", "lowBalanceCents", "updatedAt"
) VALUES (1, 10, 7.25, 3000, 'cost_first', 5000, CURRENT_TIMESTAMP);

CREATE TABLE IF NOT EXISTS "Reservation" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "submissionId" TEXT NOT NULL UNIQUE,
    "userId" TEXT NOT NULL,
    "keyId" TEXT NOT NULL,
    "channelId" TEXT NOT NULL,
    "channelKeyIndex" INTEGER NOT NULL DEFAULT 0,
    "upstreamTaskId" TEXT NOT NULL DEFAULT '',
    "pinnedQuery" TEXT NOT NULL DEFAULT '',
    "reservedMicros" INTEGER NOT NULL DEFAULT 0,
    "settledMicros" INTEGER NOT NULL DEFAULT 0,
    "status" TEXT NOT NULL DEFAULT 'reserved',
    "createdAt" TEXT NOT NULL,
    "updatedAt" TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS "Reservation_upstreamTaskId_idx" ON "Reservation"("upstreamTaskId");
CREATE INDEX IF NOT EXISTS "Reservation_keyId_status_idx" ON "Reservation"("keyId", "status");

CREATE TABLE IF NOT EXISTS "RelayLog" (
    "id" TEXT NOT NULL PRIMARY KEY,
    "userId" TEXT NOT NULL,
    "keyId" TEXT NOT NULL,
    "model" TEXT NOT NULL,
    "modality" TEXT NOT NULL,
    "channelId" TEXT NOT NULL,
    "usageJson" TEXT NOT NULL DEFAULT '{}',
    "rawUpstreamCost" REAL NOT NULL DEFAULT 0,
    "rawCurrency" TEXT NOT NULL DEFAULT '',
    "costSource" TEXT NOT NULL DEFAULT 'calculated_by_usage',
    "pointsMicros" INTEGER NOT NULL DEFAULT 0,
    "revenueCnyMicros" INTEGER NOT NULL DEFAULT 0,
    "costCnyMicros" INTEGER NOT NULL DEFAULT 0,
    "status" TEXT NOT NULL DEFAULT 'success',
    "errorMessage" TEXT NOT NULL DEFAULT '',
    "latencyMs" INTEGER NOT NULL DEFAULT 0,
    "createdAt" TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS "RelayLog_userId_createdAt_idx" ON "RelayLog"("userId", "createdAt");
CREATE INDEX IF NOT EXISTS "RelayLog_keyId_createdAt_idx" ON "RelayLog"("keyId", "createdAt");
CREATE INDEX IF NOT EXISTS "RelayLog_channelId_createdAt_idx" ON "RelayLog"("channelId", "createdAt");
CREATE INDEX IF NOT EXISTS "RelayLog_model_createdAt_idx" ON "RelayLog"("model", "createdAt");
