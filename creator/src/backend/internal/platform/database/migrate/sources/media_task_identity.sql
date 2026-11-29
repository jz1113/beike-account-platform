DROP INDEX IF EXISTS "ImageTask_workspaceId_taskId_key";
CREATE INDEX IF NOT EXISTS "ImageTask_taskId_workspace_media_idx"
    ON "ImageTask" ("taskId", "workspaceId", "mediaType");
CREATE UNIQUE INDEX IF NOT EXISTS "ImageTask_local_taskId_key"
    ON "ImageTask" ("workspaceId", "taskId")
    WHERE "mediaType" NOT IN ('image', 'video', '');
