ALTER TABLE "ImageTask" ADD COLUMN "historyRemoved" INTEGER NOT NULL DEFAULT 0;
CREATE INDEX "ImageTask_visible_workspace_created" ON "ImageTask" ("workspaceId", "createdAt" DESC) WHERE "historyRemoved" = 0;
