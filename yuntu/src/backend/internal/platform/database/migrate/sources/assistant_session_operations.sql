CREATE TABLE "AssistantSessionOperation" (
  "token" TEXT PRIMARY KEY,
  "workspaceId" TEXT NOT NULL,
  "threadId" TEXT NOT NULL,
  "expiresAt" INTEGER NOT NULL
);
CREATE INDEX "AssistantSessionOperation_thread" ON "AssistantSessionOperation" ("workspaceId", "threadId", "expiresAt");
