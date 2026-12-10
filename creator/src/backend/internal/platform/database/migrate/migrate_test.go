package migrate

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestMain(m *testing.M) {
	// 迁移包自身单测默认禁用 SQLite 模板缓存，确保所有建库与升级测试始终执行真实全量 SQL 迁移。
	// 模板快路径专项测试会在 test_template_test.go 中通过 t.Setenv 显式开启。
	_ = os.Setenv(disableTestTemplateEnv, "1")
	os.Exit(m.Run())
}

func TestChecksumsMatchNodeLedger(t *testing.T) {
	want := map[string]string{
		"20261201_01_binding_priority_override":                "f59d677c31b090addadd0f13b037180d06ae6fe0aa9514cdf65799194b8c819f",
		"20261130_01_retire_public_registration":               "0a9fe5ebaa381fc1f70c15745835adeefa71a22f436a6732695e8622789a9b2b",
		"20261129_02_retire_sample_materials":                  "64b74581f40242ce454e535ca887889df8dc3d89b31b049481d68a3c43bb3a9d",
		"20261126_01_image_history_receipts":                   "c1dccdbe4e1995b73a2bcc3130a461e24f33c83be72fdd66ae31e5791b1e02ef",
		"20261122_01_retire_multimodal_bindings":               "214cae17a523cfa258a05f72d1e71a30293a9bb866327efe0364c866eace38ef",
		"20261122_02_retire_image_bindings":                    "9ead3e1776c03181e7ea918bf5e7bf50f4f1f987e14aa165f7b3e5fee666c816",
		"20261122_03_retire_video_bindings":                    "bc6db3ab5018c849e05d29cd4753291ede5570999bec76ee9dfe71b800ad1d2d",
		"20261121_01_media_task_identity":                      "382d95c99ebb3104cd6ae14619914d0c5dc00101b352118a7b970eabd4b95709",
		"20261114_01_assistant_thread_workspace_pk":            "e5052a34d5fe5230c4b1907e6606396c599479252b17279d26e0a55e07a0bff1",
		"20261113_01_assistant_session_operations":             "9fc546c6b86ce9be42fa3d32defd9b2493e4cf302792b3d6072bbb8ebb1dca0e",
		"20261109_01_collection_cache":                         "075a20d403a4283bc66d8a80d43936c1dcb75596b74b17b6e500012ed3adab45",
		"20261106_01_canvas_drafts":                            "7bf64d99a09af2b82c5d34ff7f1111d109fc0069d1f711640e375d518ac7c199",
		"20261105_01_generation_submissions":                   "9b700ddd9bc3ba80c3e5cdc60a7ce8006d684b7cac00205a427981239e086afd",
		"20261104_01_image_task_route":                         "536671fc3240544f8581cdb8b25c30a604ca48f9e9d5e948572221a557e011a9",
		"20261103_03_library_preferences":                      "3ae477a30011696caa2e67383d612bffa8bb2f85fb7bb12760186675740e6f96",
		"20261103_02_sales_prompt_template_version":            "a986f484fd3d7455a55bb0119de20215aaa0c6c3413d863b2457a69872256d5d",
		"20261103_01_sales_media_jobs":                         "3b2499942888b499b4bb895d9ffd28b5c99fc831dff4daf8fd8712c61b293faf",
		"20261102_02_remove_atlas":                             "4ae029ca1c1a74be21ffcffd0f42f8af20b45b56fcc130d1291b32aded3cab1e",
		"20261102_01_sales_asset_view_jobs":                    "5291ef17d11a41be8bd79b0bee78940ce62bd10e4e459d07bcabe7478a7ef81e",
		"20261101_04_sales_products":                           "d4d1662678a00d3637cefdc74d70ac4bfc3e7ce099a9fd12b5f5543916f69c31",
		"20261101_03_sales_script_media":                       "0e259cdd77c813e2ea1c50f16a9abd0f040f9edf90fb3f2bdfed2639637b8bd5",
		"20261101_02_sales_grid_prompts":                       "131b7abc0ca82ae007394d63123ae458fd0951b3f1bf1df68bc24da434c8a2ba",
		"20261101_01_sales_prompts":                            "f41659e85ca8793570d57619e12a27dfdefa08649ad8105c67fd0fa0250e07eb",
		"20261031_02_action_media":                             "00a2eabcd2a10b5c3f2c5c47b16f63af8c21fd49c190e4ea31eefcf857deb130",
		"20261031_01_sales_script_taxonomy":                    "1da66df040f272eebfcf9d22b527f27d525c109f627940b784f99d6f78c353b3",
		"20261030_02_sales_reference_scripts":                  "86ffde137634f32639abbed2b3bc28491dd1b2cd0cf4874b9cc827c61fffc6cf",
		"20261030_01_cover_template_indexes":                   "eb070422916d1f8d4cd17eec747ab272f9d0ec997dae4241795591c0b6268860",
		"20261026_01_cover_learning":                           "bd3c97e8cabc8b50cd383bb9adeb5206c49898d468886c113f965e7c550c585d",
		"20261023_03_reference_folder_repair":                  "94e470dda4794de5fc6fc5063179dbd7c9fc6bfabacded305c3942828cc5505f",
		"20261023_02_workshop_repair":                          "0b8bbd17d7b1855a7da951442a9a9efcae6422db39d4479ca49ce85398386645",
		"20261023_01_category_skill_memory":                    "0c80824b6c90b1470efda4c793964a8794f62b0ad1fb99c6188865ab2065e12b",
		"20261022_02_category_skill_learning":                  "b20605ae7eb2e506603ecfce03658b2d6515868bdbcc9b0a6ee009f5df8b75eb",
		"20260913_01_desktop_baseline":                         "c108512db8bd1bd145787d220ac013bb1d7533c6170ff3b130df9d8faf7a7962",
		"20260913_02_library_order_indexes":                    "5be8c7031bb2191647e9a6747a82bb16dc83f05718c943140406eb57d040c446",
		"20260915_01_asset_organization":                       "fb09704a01fc01da213b2989d98e6604c588fb9935bb09a0f4680a46f3897cc2",
		"20260915_02_deconstruct_review":                       "64907fd47bb7ca53ce19174984e071aa3ce258d52ea2aff8e86ed48e87fc67ea",
		"20260916_01_prompt_import_sources":                    "e1d50b41097fa74c5066c5c2568ffeb36ee0e5922b9bfcf7ee15bf81f611e52b",
		"20260916_02_workshop_workspace":                       "7643f033ade126cc73ecab1465b1600d5b3efa240263fb2f792782fa715816fd",
		"20260921_01_workshop_batches":                         "1e90f09cfde832529480eb6f244db65cfe83a0d33610b7637e5d5d7910a3609e",
		"20260921_02_content_prompt_groups":                    "21884f5fbb8c217137f7aa5e7fe7d8bcdd027a6c089c10ccae1c56f7a2b20670",
		"20260921_03_content_prompt_groups_repair":             "da413aadf95df4281525d930877c1d22648bb835cabc873051ad80feaf366bdb",
		"20260922_01_workshop_pipeline_assets":                 "2bc8634999379346d00f7026159469707497d675d16121786641872fbe3bbdfd",
		"20260922_02_workspace_isolation":                      "ab6bdec1826129a4d7223a47ad023664dd5d2e01dce474282e3806a6e8a7d73a",
		"20260923_01_keyword_review_rule_revisions":            "3be49e90388552ad3ee0304908a20b70d7051f6a40d42df00d704f4301609f7a",
		"20260924_01_keyword_lookup_cache":                     "1f41b0ab5843837345ae1c2ebc95ce0d420a371723138f7334f3459efc91f2a6",
		"20260929_01_full_prompt_display_numbers":              "07822473037847feb6fb2c39b87b0adda89218472fb984fdd345f6562770b513",
		"20260929_02_full_prompt_image_replacements":           "9e579a8331c8c495540bf4ffb9b840ac6350bf1b51ab32548f9befd32f8225ab",
		"20260929_03_full_prompt_product_subcategory":          "38fa728593148f8fdcd8cd35003a351a86d87ef7fd6482d1cc249e844061b672",
		"20260929_04_full_prompt_product_subcategory_backfill": "04567c47b3d6c86599191335b991f2ce6565faeab2c159632e0df910be2b34f7",
		"20260929_05_full_prompt_major_category_backfill":      "00a065fe3b41440acf17d730fbcc973ff1de469815bec454f7d68407c574da1a",
		"20260929_06_full_prompt_major_category_evidence":      "a2bb47477eefb4fcfe07ded2e981a0ef227e74fd3d3ae3b0b5112ff0e71b2aa6",
		"20260930_01_prompt_folder_archiving":                  "2f379136ca702bbf3702179f4cba83179538243a35a88869ada6029443d24f22",
		"20260930_02_deconstruct_background_jobs":              "18575b9cc31c8ab45645cba2564c85ce7dd63629071743cf5f6460af2c3fcd0f",
		"20261001_01_workspace_full_prompt_numbers":            "50b40901efbbb90f00694abde3a3ea0c6a8ca56353974698aa53f9929c4dae0d",
		"20261018_01_avatar_studio":                            "67904d61ea56444e812df3abb9eff00867ce1e27f458a729db6b5490db9e941b",
		"20261018_02_task_usage":                               "7a252a01e2e6f478d9dbd817b30ad4829d74f626c3f94100f08d4398fadf90d2",
		"20261019_01_cover_memory":                             "9759d310bb51c550b68479b04ca4770984a2ba7a4c0a3fcdfc3c48cd8fffa85a",
		"20261022_01_skill_library":                            "96b1132fa80e6b6a132545e7963703aae8606d6ac3ce8fd7dbb9df8bb0130042",
		"20261115_01_saas_auth_and_relay_base":                 "f183d2d40161504ac8ce72aac51998272a3ab38849756f16ab7c36a8a6b8ad4c",
		"20261115_02_auth_policy_and_admin_password":           "182d103793f5a1757ab7463efddb2fa39f67c8b4ed1e4aa1d65932fd6e282d59",
		"20261115_03_reservation_route_snapshot":               "9c920a15fdd5c96fd6e069795b0082bdde05b723491149b14f0acf07ea46ff14",
		"20261116_01_pricing_weighted_avg":                     "97a3328d38ca2c341da100146580beed6373d03327c2cec41b05b17792253982",
		"20261116_02_channel_balance_precision":                "3fc814db4d8b35ecde60328cd78ec3874bfa17e32a136b061073220abf708043",
		"20261117_01_relay_log_metadata":                       "0682fa6d9ecde6e4b4e3c4415bcb137c9126cc1f0f603649a10ef41b5fb50f16",
		"20261117_02_relay_channel_quota_sync":                 "11a6428515817a2ccc33cb15e3d2c685e16cd932684304adeb40da3a05165054",
		"20261118_01_model_plaza_catalog":                      "f1c20ccf222e7f388dfdb760e3183378dc0e3dec608b6194dd136fc1a0db43c2",
		"20261119_01_phase0_schema_cleanup":                    "77e42b5c04c060a69531649c6d83ee1da6c4ceea8b4a1c45f55af589192bd1e8",
		"20261120_01_relay_reservation_identity":               "df60fd04be4e53b7a57cef8be4c92ab93e0c64fe212608716bf8cc6531999083",
		"20261120_02_relay_settlement_intent":                  "d86d8f83ccf05eacd48dc3a4a917718510645a1d7a03f5f6eb9fab8a6575eeab",
		"20261120_03_auth_password_login_attempts":             "0ad569954291d9e3c526524a47f2ad17374509bc44f63e3c57d9bdec1add324c",
		"20261120_04_image_task_history_expiry":                "860491e706071ffe82c9c77ad5fcce2d295b1c617e47c4ee386fc846e40ff7b4",
		"20261120_05_relay_reconciliation_usage":               "8e06d07ab3894bc77f4c45465135d58067e0538e6c78ad2e2b8c738cf6e76bc7",
		"20261120_06_relay_diagnostic_privacy":                 "b2ac9285caaa4c4f6244ab7d932fc0064a45a077b1ff875465b7338793ef6e58",
		"20261120_07_channel_credential_cleanup":               "4bd4cfc5a5c7ee6e9d066213dde8fa80d41eee003e044bd712cabe623634cfe3",
		"20261120_08_channel_credential_cleanup_upgrade":       "41124551e73a89256ea62d8059611620b1b0e7e9619550231885bff384f3d70b",
		"20261120_09_channel_diagnostic_backfill":              "efcaba8841945088fb360163ee33bf51a5652d7c5e34db8f688a8d91eed086c3",
		"20261126_02_canvas_task_project":                      "e1df1b753d50c4e09a2935a15e3615a753841a1768d1331f5bad078495174cdb",
		"20261129_01_unified_ledger_and_redeem":                "b1f76c2a969976a6f0df123818cecddb47e644154ffea3d68eb39dd09df31120",
	}
	items := mustMigrations()
	if len(items) != len(want) {
		t.Fatalf("versions %d", len(items))
	}
	for _, item := range items {
		if item.checksum != want[item.version] {
			t.Errorf("%s checksum %s", item.version, item.checksum)
		}
	}
	if !checksumAccepted(items[7], "e8c0ef1abaac4c4d6155e1fdeea6a2345ab6745bfc5b1791ffccfe08e6fafe8e") {
		t.Fatal("compatible checksum rejected")
	}
}

func TestEmptyDatabaseMigrates(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.db")
	if err := Run(path, root, false); err != nil {
		t.Fatal(err)
	}
	if err := Run(path, root, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationAndApplicationShareSpecialFilePaths(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))
	for _, name := range []string{"normal", "has#hash", "has?question", "has%23escape", "中文%23#?目录"} {
		t.Run(name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), name, "azhuo.db")
			if err := Run(dbPath, root, false); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(dbPath); err != nil {
				t.Fatalf("migration did not create the requested file: %v", err)
			}
			if err := database.Check(dbPath); err != nil {
				t.Fatalf("application cannot read migrated schema: %v", err)
			}
			if err := Run(dbPath, root, false); err != nil {
				t.Fatalf("reopening migrations changed the target: %v", err)
			}
		})
	}
}

func TestLegacyDatabaseGetsLearningTablesWithBackupAndRetainsUserRows(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	items := mustMigrations()
	firstNew := 0
	for i, item := range items {
		if item.version == "20261018_01_avatar_studio" {
			firstNew = i
			break
		}
	}
	if firstNew == 0 {
		t.Fatal("legacy boundary missing")
	}
	if err := applyPending(context.Background(), db, items[:firstNew]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE "UserSentinel" ("value" TEXT); INSERT INTO "UserSentinel" VALUES ('keep user data')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err := Run(path, root, false); err != nil {
		t.Fatal(err)
	}
	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name LIKE 'CategorySkill%'`).Scan(&count); err != nil || count != 7 {
		t.Fatalf("learning schema not migrated: %d %v", count, err)
	}
	var value string
	if err := db.QueryRow(`SELECT "value" FROM "UserSentinel"`).Scan(&value); err != nil || value != "keep user data" {
		t.Fatal("user data changed during upgrade")
	}
	backups, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "database-backups", "before-20261018_01_avatar_studio-*.db"))
	if len(backups) != 1 {
		t.Fatal("pre-upgrade backup missing")
	}
}

func TestReplaceSnapshotNumbersPreservesOffsetsAfterLengthChanges(t *testing.T) {
	old := 1
	input := `{"items":[{"appliedFullPromptId":"a","appliedFullPromptDisplayNumber":1},{"appliedFullPromptId":"b","appliedFullPromptDisplayNumber":1}]}`
	want := `{"items":[{"appliedFullPromptId":"a","appliedFullPromptDisplayNumber":123},{"appliedFullPromptId":"b","appliedFullPromptDisplayNumber":456}]}`
	got := replaceSnapshotNumbers(input, "workshop", map[string]numberChange{
		"a": {old: &old, new: 123},
		"b": {old: &old, new: 456},
	})
	if got != want {
		t.Fatalf("snapshot = %s, want %s", got, want)
	}
}

func TestAdoptLegacyWorkspaceRowsHandlesNewTablesAndUniqueConflicts(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))
	path := filepath.Join(t.TempDir(), "adopt.db")
	if err := Run(path, root, false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(); database.ClosePath(path) })

	// 写入新表的 legacy 数据，以及存在主键/唯一索引冲突的 local+legacy 双份记录。
	stmts := []string{
		`INSERT INTO "SalesProduct" ("id","workspaceId","title","createdAt","updatedAt") VALUES ('sp-legacy','legacy','护手霜','2026-01-01','2026-01-01')`,
		`INSERT INTO "SalesReferenceScript" ("id","workspaceId","title","scriptJson","createdAt","updatedAt") VALUES ('srs-legacy','legacy','参考脚本','{}','2026-01-01','2026-01-01')`,
		`INSERT INTO "SalesPromptOverride" ("workspaceId","promptId","prompt","templateVersion","updatedAt") VALUES ('local','script-analysis','local-text','v1','2026-01-02')`,
		`INSERT INTO "SalesPromptOverride" ("workspaceId","promptId","prompt","templateVersion","updatedAt") VALUES ('legacy','script-analysis','legacy-text','v1','2026-01-01')`,
		`INSERT INTO "SalesPromptOverride" ("workspaceId","promptId","prompt","templateVersion","updatedAt") VALUES ('legacy','persona-design','legacy-persona','v1','2026-01-01')`,
		`INSERT INTO "CategorySkillScope" ("workspaceId","folderId","minSamples","autoAnalyze") VALUES ('local','f1',3,1)`,
		`INSERT INTO "CategorySkillScope" ("workspaceId","folderId","minSamples","autoAnalyze") VALUES ('legacy','f1',5,0)`,
		`INSERT INTO "canvas_drafts" ("workspace","id","revision","graph","prompt_changes","created_at","updated_at") VALUES ('local','draft-1',1,'{}','{}',100,200)`,
		`INSERT INTO "canvas_drafts" ("workspace","id","revision","graph","prompt_changes","created_at","updated_at") VALUES ('legacy','draft-1',1,'{}','{}',100,150)`,
		`INSERT INTO "canvas_drafts" ("workspace","id","revision","graph","prompt_changes","created_at","updated_at") VALUES ('legacy','draft-2',1,'{"name":"待认领草稿"}','{}',100,150)`,
		`INSERT INTO "SceneAsset" ("id","workspaceId","title","description","lighting","category","tags","provenance","createdAt","updatedAt") VALUES ('official-s1','official','官方场景','','','general','[]','manual','2026-01-01','2026-01-01')`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed stmt failed (%s): %v", stmt, err)
		}
	}

	if err := AdoptLegacyWorkspaceRows(context.Background(), db); err != nil {
		t.Fatalf("AdoptLegacyWorkspaceRows failed: %v", err)
	}

	var spWS, srsWS string
	if err := db.QueryRow(`SELECT "workspaceId" FROM "SalesProduct" WHERE "id" = 'sp-legacy'`).Scan(&spWS); err != nil || spWS != localWorkspace {
		t.Fatalf("SalesProduct not adopted: ws=%q err=%v", spWS, err)
	}
	if err := db.QueryRow(`SELECT "workspaceId" FROM "SalesReferenceScript" WHERE "id" = 'srs-legacy'`).Scan(&srsWS); err != nil || srsWS != localWorkspace {
		t.Fatalf("SalesReferenceScript not adopted: ws=%q err=%v", srsWS, err)
	}
	var promptText string
	if err := db.QueryRow(`SELECT "prompt" FROM "SalesPromptOverride" WHERE "workspaceId" = 'local' AND "promptId" = 'script-analysis'`).Scan(&promptText); err != nil || promptText != "local-text" {
		t.Fatalf("local SalesPromptOverride overwritten on conflict: %q %v", promptText, err)
	}
	if err := db.QueryRow(`SELECT "prompt" FROM "SalesPromptOverride" WHERE "workspaceId" = 'local' AND "promptId" = 'persona-design'`).Scan(&promptText); err != nil || promptText != "legacy-persona" {
		t.Fatalf("non-conflicting legacy SalesPromptOverride not adopted: %q %v", promptText, err)
	}
	var draftGraph string
	if err := db.QueryRow(`SELECT "graph" FROM "canvas_drafts" WHERE "workspace" = 'local' AND "id" = 'draft-2'`).Scan(&draftGraph); err != nil || draftGraph != `{"name":"待认领草稿"}` {
		t.Fatalf("canvas_drafts legacy row not adopted: %q %v", draftGraph, err)
	}
	var leftover int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "canvas_drafts" WHERE "workspace" = 'legacy'`).Scan(&leftover); err != nil || leftover != 0 {
		t.Fatalf("conflicting legacy canvas_drafts remained: %d %v", leftover, err)
	}
	var officialCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "SceneAsset" WHERE "id" = 'official-s1' AND "workspaceId" = 'official'`).Scan(&officialCount); err != nil || officialCount != 1 {
		t.Fatalf("official row touched: %d %v", officialCount, err)
	}
	// 验证 AssistantThread 复合主键支持不同工作空间使用相同会话 ID。
	for _, ws := range []string{"local", "team-b"} {
		if _, err := db.Exec(`INSERT INTO "AssistantThread" ("id","workspaceId","title","messagesJson","allowedToolsJson","createdAt","updatedAt") VALUES ('shared-id',?,'标题','[]','[]','2026-01-01','2026-01-01')`, ws); err != nil {
			t.Fatalf("insert composite AssistantThread for %s failed: %v", ws, err)
		}
	}
}
