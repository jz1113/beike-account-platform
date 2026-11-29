package migrate

import "context"

var workspaceTables = []string{
	"Product", "ImageTask", "PromptRecord", "StyleRecipe", "AssistantThread", "AssistantTurn", "AssistantTurnItem",
	"SceneAsset", "OutfitAsset", "ActionAsset", "PersonaAsset", "FullPromptAsset", "AssetProductCategory", "PromptAlbum",
	"WorkshopWorkspace", "WorkshopBatch", "WorkshopBatchState", "DeconstructReview", "PromptAssetRegistry",
	"PromptAssetCategoryLink", "PromptAssetUsageEvent", "WorkshopOutputReview", "WorkshopPipelineRun",
}

var dropWorkspaceIndexes = []string{
	"Product_platform_itemId_key", "ImageTask_taskId_key", "PromptAlbum_sourceKey_key",
	"PromptAssetRegistry_assetType_sourceAssetId_key", "PromptAssetCategoryLink_assetId_categoryId_scope_key",
}

var createWorkspaceIndexes = []string{
	`CREATE INDEX IF NOT EXISTS "Product_workspaceId_idx" ON "Product"("workspaceId")`,
	`CREATE UNIQUE INDEX IF NOT EXISTS "Product_workspaceId_platform_itemId_key" ON "Product"("workspaceId", "platform", "itemId")`,
	`CREATE INDEX IF NOT EXISTS "ImageTask_workspaceId_idx" ON "ImageTask"("workspaceId")`,
	`CREATE UNIQUE INDEX IF NOT EXISTS "ImageTask_workspaceId_taskId_key" ON "ImageTask"("workspaceId", "taskId")`,
	`CREATE INDEX IF NOT EXISTS "PromptRecord_workspaceId_idx" ON "PromptRecord"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "StyleRecipe_workspaceId_idx" ON "StyleRecipe"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "AssistantThread_workspaceId_idx" ON "AssistantThread"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "AssistantTurn_workspaceId_idx" ON "AssistantTurn"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "AssistantTurnItem_workspaceId_idx" ON "AssistantTurnItem"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "SceneAsset_workspaceId_idx" ON "SceneAsset"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "OutfitAsset_workspaceId_idx" ON "OutfitAsset"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "ActionAsset_workspaceId_idx" ON "ActionAsset"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "PersonaAsset_workspaceId_idx" ON "PersonaAsset"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "FullPromptAsset_workspaceId_idx" ON "FullPromptAsset"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "AssetProductCategory_workspaceId_idx" ON "AssetProductCategory"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "PromptAlbum_workspaceId_idx" ON "PromptAlbum"("workspaceId")`,
	`CREATE UNIQUE INDEX IF NOT EXISTS "PromptAlbum_workspaceId_sourceKey_key" ON "PromptAlbum"("workspaceId", "sourceKey")`,
	`CREATE INDEX IF NOT EXISTS "WorkshopWorkspace_workspaceId_idx" ON "WorkshopWorkspace"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "WorkshopBatch_workspaceId_idx" ON "WorkshopBatch"("workspaceId")`,
	`CREATE UNIQUE INDEX IF NOT EXISTS "WorkshopBatchState_workspaceId_key" ON "WorkshopBatchState"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "DeconstructReview_workspaceId_idx" ON "DeconstructReview"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "PromptAssetRegistry_workspaceId_idx" ON "PromptAssetRegistry"("workspaceId")`,
	`CREATE UNIQUE INDEX IF NOT EXISTS "PromptAssetRegistry_workspaceId_assetType_sourceAssetId_key" ON "PromptAssetRegistry"("workspaceId", "assetType", "sourceAssetId")`,
	`CREATE UNIQUE INDEX IF NOT EXISTS "PromptAssetCategoryLink_workspaceId_assetId_categoryId_scope_key" ON "PromptAssetCategoryLink"("workspaceId", "assetId", "categoryId", "scope")`,
	`CREATE INDEX IF NOT EXISTS "PromptAssetUsageEvent_workspaceId_idx" ON "PromptAssetUsageEvent"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "WorkshopOutputReview_workspaceId_idx" ON "WorkshopOutputReview"("workspaceId")`,
	`CREATE INDEX IF NOT EXISTS "WorkshopPipelineRun_workspaceId_idx" ON "WorkshopPipelineRun"("workspaceId")`,
}

const (
	localWorkspace    = "local"
	legacyWorkspace   = "legacy"
	officialWorkspace = "official"
)

func applyWorkspaceIsolation(ctx context.Context, db execer) error {
	for _, table := range workspaceTables {
		exists, err := tableExists(ctx, db, table)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		present, err := hasColumn(ctx, db, table, "workspaceId")
		if err != nil {
			return err
		}
		if present {
			continue
		}
		if err := exec(ctx, db, `ALTER TABLE `+ident(table)+` ADD COLUMN "workspaceId" TEXT NOT NULL DEFAULT 'legacy'`); err != nil {
			return err
		}
	}
	if err := rebuildPromptImportSource(ctx, db); err != nil {
		return err
	}
	for _, index := range dropWorkspaceIndexes {
		if err := exec(ctx, db, `DROP INDEX IF EXISTS `+ident(index)); err != nil {
			return err
		}
	}
	for _, statement := range createWorkspaceIndexes {
		if err := exec(ctx, db, statement); err != nil {
			return err
		}
	}
	return nil
}

func rebuildPromptImportSource(ctx context.Context, db execer) error {
	exists, err := tableExists(ctx, db, "PromptImportSource")
	if err != nil || !exists {
		return err
	}
	present, err := hasColumn(ctx, db, "PromptImportSource", "workspaceId")
	if err != nil {
		return err
	}
	if present {
		rows, err := db.QueryContext(ctx, `PRAGMA table_info("PromptImportSource")`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var cid, notNull, pk int
			var name string
			var typ, dflt sqlNull
			if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
				return err
			}
			if name == "workspaceId" && pk > 0 {
				return nil
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if err := exec(ctx, db, `CREATE TABLE "PromptImportSource_new" (
		"workspaceId" TEXT NOT NULL DEFAULT 'legacy',
		"sourceKey" TEXT NOT NULL,
		"requestId" TEXT NOT NULL,
		"state" TEXT NOT NULL,
		"albumName" TEXT NOT NULL DEFAULT '',
		"albumId" TEXT,
		"updatedAt" TEXT NOT NULL,
		PRIMARY KEY ("workspaceId", "sourceKey")
	)`); err != nil {
		return err
	}
	if present {
		err = exec(ctx, db, `INSERT OR IGNORE INTO "PromptImportSource_new" ("workspaceId", "sourceKey", "requestId", "state", "albumName", "albumId", "updatedAt")
			SELECT "workspaceId", "sourceKey", "requestId", "state", "albumName", "albumId", "updatedAt" FROM "PromptImportSource"`)
	} else {
		err = exec(ctx, db, `INSERT OR IGNORE INTO "PromptImportSource_new" ("workspaceId", "sourceKey", "requestId", "state", "albumName", "albumId", "updatedAt")
			SELECT 'legacy', "sourceKey", "requestId", "state", "albumName", "albumId", "updatedAt" FROM "PromptImportSource"`)
	}
	if err != nil {
		return err
	}
	if err := exec(ctx, db, `DROP TABLE "PromptImportSource"`); err != nil {
		return err
	}
	return exec(ctx, db, `ALTER TABLE "PromptImportSource_new" RENAME TO "PromptImportSource"`)
}

var adoptableWorkspaceTables = []string{
	// 先迁移子表再迁移父表，避免外键或级联清理产生悬空引用。
	"AssistantSessionOperation",
	"AssistantTurnItem",
	"AssistantTurn",
	"AssistantThread",
	"GenerationSubmission",
	"ImageTask",
	"PromptRecord",
	"Product",
	"StyleRecipe",
	"ActionAsset",
	"SceneAsset",
	"OutfitAsset",
	"PersonaAsset",
	"FullPromptImageReplacement",
	"FullPromptAsset",
	"PromptImportSource",
	"DeconstructJobItem",
	"DeconstructJob",
	"DeconstructReview",
	"WorkshopBatchState",
	"WorkshopBatch",
	"WorkshopWorkspace",
	"WorkshopOutputReview",
	"WorkshopPipelineRun",
	"PromptAssetUsageEvent",
	"PromptAssetCategoryLink",
	"PromptAssetRegistry",
	"PromptAlbum",
	"AssetProductCategory",
	"KeywordLookupCache",
	"KeywordReviewRuleRevision",
	"AvatarVideoTask",
	"AvatarCharacter",
	"AvatarVoice",
	"CoverMemoryUsage",
	"CoverMemoryRevision",
	"CoverMemorySample",
	"CoverMemoryEntry",
	"SkillRevision",
	"SkillImport",
	"SkillPreference",
	"SkillDocument",
	"CategorySkillEvent",
	"CategorySkillFeedback",
	"CategorySkillVersion",
	"CategorySkillSampleRole",
	"CategorySkillObservation",
	"CategorySkillScope",
	"CategorySkillNote",
	"SalesAssetViewJob",
	"SalesMediaJob",
	"SalesPromptOverride",
	"SalesProduct",
	"SalesReferenceScript",
	"SalesProductionPreset",
	"SalesScriptTaxonomy",
	"WorkspaceLibraryPreferences",
}

func AdoptLegacyWorkspaceRows(ctx context.Context, db execer) error {
	for _, table := range adoptableWorkspaceTables {
		if err := adoptWorkspaceColumn(ctx, db, table, "workspaceId"); err != nil {
			return err
		}
	}
	if err := adoptWorkspaceColumn(ctx, db, "canvas_drafts", "workspace"); err != nil {
		return err
	}
	numbers, err := tableExists(ctx, db, "FullPromptLibraryNumber")
	if err != nil || !numbers {
		return err
	}
	return adoptLegacyFullPromptNumbers(ctx, db)
}

func adoptWorkspaceColumn(ctx context.Context, db execer, table, col string) error {
	exists, err := tableExists(ctx, db, table)
	if err != nil || !exists {
		return err
	}
	present, err := hasColumn(ctx, db, table, col)
	if err != nil || !present {
		return err
	}
	// 使用 UPDATE OR IGNORE + DELETE 清理唯一索引冲突行，避免中断幂等迁移。
	if err := exec(ctx, db, `UPDATE OR IGNORE `+ident(table)+` SET `+ident(col)+` = ? WHERE `+ident(col)+` = ?`, localWorkspace, legacyWorkspace); err != nil {
		return err
	}
	return exec(ctx, db, `DELETE FROM `+ident(table)+` WHERE `+ident(col)+` = ?`, legacyWorkspace)
}

func applyAssistantThreadWorkspacePK(ctx context.Context, db execer) error {
	exists, err := tableExists(ctx, db, "AssistantThread")
	if err != nil || !exists {
		return err
	}
	present, err := hasColumn(ctx, db, "AssistantThread", "workspaceId")
	if err != nil {
		return err
	}
	if present {
		rows, err := db.QueryContext(ctx, `PRAGMA table_info("AssistantThread")`)
		if err != nil {
			return err
		}
		alreadyComposite := false
		for rows.Next() {
			var cid, notNull, pk int
			var name string
			var typ, dflt sqlNull
			if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
				_ = rows.Close()
				return err
			}
			if name == "workspaceId" && pk > 0 {
				alreadyComposite = true
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()
		if alreadyComposite {
			return nil
		}
	}
	if err := exec(ctx, db, `DROP TABLE IF EXISTS "AssistantThread_new"`); err != nil {
		return err
	}
	if err := exec(ctx, db, `CREATE TABLE "AssistantThread_new" (
		"id" TEXT NOT NULL,
		"workspaceId" TEXT NOT NULL DEFAULT 'legacy',
		"title" TEXT NOT NULL DEFAULT '新对话',
		"messagesJson" TEXT NOT NULL DEFAULT '[]',
		"allowedToolsJson" TEXT NOT NULL DEFAULT '[]',
		"createdAt" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		"updatedAt" DATETIME NOT NULL,
		PRIMARY KEY ("workspaceId", "id")
	)`); err != nil {
		return err
	}
	if present {
		err = exec(ctx, db, `INSERT OR IGNORE INTO "AssistantThread_new" ("id", "workspaceId", "title", "messagesJson", "allowedToolsJson", "createdAt", "updatedAt")
			SELECT "id", COALESCE(NULLIF("workspaceId", ''), 'legacy'), "title", "messagesJson", "allowedToolsJson", "createdAt", "updatedAt" FROM "AssistantThread"`)
	} else {
		err = exec(ctx, db, `INSERT OR IGNORE INTO "AssistantThread_new" ("id", "workspaceId", "title", "messagesJson", "allowedToolsJson", "createdAt", "updatedAt")
			SELECT "id", 'legacy', "title", "messagesJson", "allowedToolsJson", "createdAt", "updatedAt" FROM "AssistantThread"`)
	}
	if err != nil {
		return err
	}
	if err := exec(ctx, db, `DROP TABLE "AssistantThread"`); err != nil {
		return err
	}
	if err := exec(ctx, db, `ALTER TABLE "AssistantThread_new" RENAME TO "AssistantThread"`); err != nil {
		return err
	}
	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS "AssistantThread_workspaceId_idx" ON "AssistantThread"("workspaceId")`,
		`CREATE INDEX IF NOT EXISTS "AssistantThread_updatedAt_idx" ON "AssistantThread"("updatedAt")`,
		`CREATE INDEX IF NOT EXISTS "AssistantThread_createdAt_idx" ON "AssistantThread"("createdAt")`,
	} {
		if err := exec(ctx, db, stmt); err != nil {
			return err
		}
	}
	return nil
}
