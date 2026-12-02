package migrate

import (
	"context"
	"embed"
	"fmt"
	"strings"
)

//go:embed sources
var sourceFS embed.FS

func sourceText(name string) string {
	raw, err := sourceFS.ReadFile("sources/" + name)
	if err != nil {
		panic(err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

type migration struct {
	version    string
	checksum   string
	compatible []string
	apply      func(context.Context, execer) error
}

func mustMigrations() []migration {
	label := func(text string) string { return sha256Hex(text) }
	file := func(name string) string { return sha256Hex(sourceText(name)) }
	script := func(name string, skipAlter bool) func(context.Context, execer) error {
		return func(ctx context.Context, db execer) error {
			return execScript(ctx, db, sourceText(name), skipAlter)
		}
	}
	const cleanupVersion = "20261120_07_channel_credential_cleanup"
	originalCleanupHash := file("channel_credential_cleanup_original.sql")
	cleanupSQL := sourceText("channel_credential_cleanup.sql")
	cleanupUpgradeSQL := sourceText("channel_credential_cleanup_upgrade.sql") + cleanupSQL
	return []migration{
		{version: "20260913_01_desktop_baseline", checksum: file("baseline.sql"), apply: applyBaseline},
		{version: "20260913_02_library_order_indexes", checksum: file("library_indexes.sql"), apply: script("library_indexes.sql", false)},
		{version: "20260915_01_asset_organization", checksum: file("organization.txt"), apply: applyAssetOrganization},
		{version: "20260915_02_deconstruct_review", checksum: file("deconstruct_review.sql"), apply: script("deconstruct_review.sql", false)},
		{version: "20260916_01_prompt_import_sources", checksum: file("prompt_import_source.sql"), apply: script("prompt_import_source.sql", false)},
		{version: "20260916_02_workshop_workspace", checksum: file("workshop_workspace.sql"), apply: script("workshop_workspace.sql", false)},
		{version: "20260921_01_workshop_batches", checksum: file("workshop_batches.sql"), apply: script("workshop_batches.sql", false)},
		{version: "20260921_02_content_prompt_groups", checksum: file("content_prompt_groups.sql"), compatible: []string{"e8c0ef1abaac4c4d6155e1fdeea6a2345ab6745bfc5b1791ffccfe08e6fafe8e"}, apply: applyContentPromptGroups},
		{version: "20260921_03_content_prompt_groups_repair", checksum: label("content-prompt-groups-repair-v1"), apply: applyContentPromptGroups},
		{version: "20260922_01_workshop_pipeline_assets", checksum: file("workshop_pipeline.sql"), apply: script("workshop_pipeline.sql", true)},
		{version: "20260922_02_workspace_isolation", checksum: label("workspace-isolation-v1"), apply: applyWorkspaceIsolation},
		{version: "20260923_01_keyword_review_rule_revisions", checksum: file("keyword_rules.sql"), apply: script("keyword_rules.sql", false)},
		{version: "20260924_01_keyword_lookup_cache", checksum: file("keyword_cache.sql"), apply: script("keyword_cache.sql", false)},
		{version: "20260929_01_full_prompt_display_numbers", checksum: label("full-prompt-display-numbers-v1"), apply: applyFullPromptDisplayNumbers},
		{version: "20260929_02_full_prompt_image_replacements", checksum: file("image_replacement.sql"), apply: script("image_replacement.sql", false)},
		{version: "20260929_03_full_prompt_product_subcategory", checksum: file("product_subcategory.sql"), apply: applyProductSubcategory},
		{version: "20260929_04_full_prompt_product_subcategory_backfill", checksum: label("full-prompt-product-subcategory-four-shot-inference-v1"), apply: applySubcategoryBackfill},
		{version: "20260929_05_full_prompt_major_category_backfill", checksum: label("full-prompt-major-category-explicit-digital-v1"), apply: applyMajorCategoryBackfill},
		{version: "20260929_06_full_prompt_major_category_evidence", checksum: label("full-prompt-major-category-title-and-two-shots-v1"), apply: applyMajorCategoryEvidence},
		{version: "20260930_01_prompt_folder_archiving", checksum: label("AssetProductCategory.isArchived:v1"), apply: applyFolderArchiving},
		{version: "20260930_02_deconstruct_background_jobs", checksum: file("deconstruct_jobs.sql"), apply: script("deconstruct_jobs.sql", false)},
		{version: "20261001_01_workspace_full_prompt_numbers", checksum: label("workspace-full-prompt-library-numbers-v1"), apply: applyWorkspaceFullPromptNumbers},
		{version: "20261018_01_avatar_studio", checksum: file("avatar_studio.sql"), apply: script("avatar_studio.sql", false)},
		{version: "20261018_02_task_usage", checksum: file("task_usage.sql"), apply: script("task_usage.sql", true)},
		{version: "20261019_01_cover_memory", checksum: file("cover_memory.sql"), apply: script("cover_memory.sql", false)},
		{version: "20261022_01_skill_library", checksum: file("skill_library.sql"), apply: script("skill_library.sql", false)},
		{version: "20261022_02_category_skill_learning", checksum: file("category_skill_learning.sql"), apply: script("category_skill_learning.sql", false)},
		{version: "20261023_01_category_skill_memory", checksum: file("category_skill_memory.sql"), apply: script("category_skill_memory.sql", false)},
		{version: "20261023_02_workshop_repair", checksum: label("workshop-learning-and-shot-repair-v1"), apply: applyWorkshopRepair},
		{version: "20261023_03_reference_folder_repair", checksum: label("reference-primary-subject-folder-repair-v1"), apply: applyReferenceFolderRepair},
		{version: "20261026_01_cover_learning", checksum: file("cover_learning.sql"), apply: script("cover_learning.sql", false)},
		{version: "20261030_01_cover_template_indexes", checksum: file("cover_template_indexes.sql"), apply: script("cover_template_indexes.sql", false)},
		{version: "20261030_02_sales_reference_scripts", checksum: file("sales_reference_scripts.sql"), apply: script("sales_reference_scripts.sql", false)},
		{version: "20261031_01_sales_script_taxonomy", checksum: file("sales_script_taxonomy.sql"), apply: script("sales_script_taxonomy.sql", false)},
		{version: "20261031_02_action_media", checksum: file("action_media.sql"), apply: script("action_media.sql", false)},
		{version: "20261101_01_sales_prompts", checksum: file("sales_prompts.sql"), apply: script("sales_prompts.sql", false)},
		{version: "20261101_02_sales_grid_prompts", checksum: file("sales_grid_prompts.sql"), apply: script("sales_grid_prompts.sql", false)},
		{version: "20261101_03_sales_script_media", checksum: file("sales_script_media.sql"), apply: script("sales_script_media.sql", false)},
		// The published SQL also shipped without its final blank line; both schemas are identical.
		{version: "20261101_04_sales_products", checksum: file("sales_products.sql"), compatible: []string{"4302ee43d4b71f31bb17a7a359fcff9863688987cbe66e46f7e274404a8e2db3"}, apply: script("sales_products.sql", false)},
		{version: "20261102_01_sales_asset_view_jobs", checksum: file("sales_asset_view_jobs.sql"), apply: script("sales_asset_view_jobs.sql", false)},
		{version: "20261102_02_remove_atlas", checksum: label("remove-imported-atlas-assets-and-saved-references-v1"), apply: applyRemoveAtlas},
		{version: "20261103_01_sales_media_jobs", checksum: file("sales_media_jobs.sql"), apply: script("sales_media_jobs.sql", false)},
		{version: "20261103_02_sales_prompt_template_version", checksum: file("sales_prompt_template_version.sql"), apply: script("sales_prompt_template_version.sql", false)},
		{version: "20261103_03_library_preferences", checksum: file("library_preferences.sql"), apply: script("library_preferences.sql", false)},
		{version: "20261104_01_image_task_route", checksum: file("image_task_route.sql"), apply: script("image_task_route.sql", true)},
		{version: "20261105_01_generation_submissions", checksum: file("generation_submissions.sql"), apply: script("generation_submissions.sql", false)},
		{version: "20261106_01_canvas_drafts", checksum: file("canvas_drafts.sql"), apply: script("canvas_drafts.sql", false)},
		{version: "20261109_01_collection_cache", checksum: file("collection_cache.sql"), apply: script("collection_cache.sql", false)},
		{version: "20261113_01_assistant_session_operations", checksum: file("assistant_session_operations.sql"), apply: script("assistant_session_operations.sql", false)},
		{version: "20261114_01_assistant_thread_workspace_pk", checksum: label("assistant-thread-workspace-pk-v1"), apply: applyAssistantThreadWorkspacePK},
		{version: "20261115_01_saas_auth_and_relay_base", checksum: file("saas_auth_and_relay_base.sql"), apply: script("saas_auth_and_relay_base.sql", false)},
		{version: "20261115_02_auth_policy_and_admin_password", checksum: file("auth_policy_and_admin_password.sql"), apply: script("auth_policy_and_admin_password.sql", true)},
		{version: "20261115_03_reservation_route_snapshot", checksum: file("reservation_route_snapshot.sql"), apply: script("reservation_route_snapshot.sql", true)},
		{version: "20261116_01_pricing_weighted_avg", checksum: file("pricing_weighted_avg.sql"), apply: script("pricing_weighted_avg.sql", true)},
		{version: "20261116_02_channel_balance_precision", checksum: file("channel_balance_precision.sql"), apply: script("channel_balance_precision.sql", false)},
		{version: "20261117_01_relay_log_metadata", checksum: file("relay_log_metadata.sql"), apply: script("relay_log_metadata.sql", true)},
		{version: "20261117_02_relay_channel_quota_sync", checksum: file("relay_channel_quota_sync.sql"), apply: script("relay_channel_quota_sync.sql", true)},
		{version: "20261118_01_model_plaza_catalog", checksum: file("model_plaza_catalog.sql"), apply: script("model_plaza_catalog.sql", true)},
		{version: "20261119_01_phase0_schema_cleanup", checksum: file("phase0_schema_cleanup.sql"), apply: script("phase0_schema_cleanup.sql", false)},
		// An alternate release included the four columns now added by _05. Its
		// _02 already seeded the legacy holds, so keep its ledger and intents intact.
		{version: "20261120_01_relay_reservation_identity", checksum: file("relay_reservation_identity.sql"), compatible: []string{"338d09c5332fcaf7e10233e87f8e42764248363ee90acf96ab6966bc2aa7efeb"}, apply: script("relay_reservation_identity.sql", true)},
		{version: "20261120_02_relay_settlement_intent", checksum: file("relay_settlement_intent.sql"), compatible: []string{"be4045dd24a8909bcf4cd5f266eb4cfc0237485a74e92be8e10fb8a75ed9cdbc"}, apply: script("relay_settlement_intent.sql", false)},
		{version: "20261120_03_auth_password_login_attempts", checksum: file("auth_password_login_attempts.sql"), apply: script("auth_password_login_attempts.sql", false)},
		{version: "20261120_04_image_task_history_expiry", checksum: file("image_task_history_expiry.sql"), apply: script("image_task_history_expiry.sql", true)},
		{version: "20261120_05_relay_reconciliation_usage", checksum: file("relay_reconciliation_usage.sql"), apply: script("relay_reconciliation_usage.sql", true)},
		{version: "20261120_06_relay_diagnostic_privacy", checksum: file("relay_diagnostic_privacy.sql"), apply: script("relay_diagnostic_privacy.sql", false)},
		{version: cleanupVersion, checksum: sha256Hex(cleanupSQL), compatible: []string{originalCleanupHash}, apply: func(ctx context.Context, db execer) error {
			return exec(ctx, db, cleanupSQL)
		}},
		{version: "20261120_08_channel_credential_cleanup_upgrade", checksum: sha256Hex(cleanupUpgradeSQL), apply: func(ctx context.Context, db execer) error {
			// The expanded _07 already installed the guards. Preserve its cleanup
			// progress, including an empty marker table after a successful startup.
			var recorded string
			if err := db.QueryRowContext(ctx, `SELECT checksum FROM "_BeikeMigration" WHERE version=?`, cleanupVersion).Scan(&recorded); err != nil {
				return err
			}
			if recorded != originalCleanupHash {
				return nil
			}
			return exec(ctx, db, cleanupUpgradeSQL)
		}},
		{version: "20261120_09_channel_diagnostic_backfill", checksum: file("channel_diagnostic_backfill.sql"), apply: script("channel_diagnostic_backfill.sql", false)},
		{version: "20261121_01_media_task_identity", checksum: file("media_task_identity.sql"), apply: script("media_task_identity.sql", false)},
		{version: "20261122_01_retire_multimodal_bindings", checksum: file("retire_multimodal_bindings.sql"), apply: script("retire_multimodal_bindings.sql", false)},
		{version: "20261122_02_retire_image_bindings", checksum: file("retire_image_bindings.sql"), apply: script("retire_image_bindings.sql", false)},
		{version: "20261122_03_retire_video_bindings", checksum: file("retire_video_bindings.sql"), apply: script("retire_video_bindings.sql", false)},
		{version: "20261126_01_image_history_receipts", checksum: file("image_history_receipts.sql"), apply: script("image_history_receipts.sql", true)},
		{version: "20261126_02_canvas_task_project", checksum: file("canvas_task_project.sql"), apply: script("canvas_task_project.sql", true)},
		{version: "20261129_01_unified_ledger_and_redeem", checksum: file("unified_ledger_and_redeem.sql"), apply: script("unified_ledger_and_redeem.sql", true)},
		{version: "20261129_02_retire_sample_materials", checksum: file("retired_material_fingerprints.json"), apply: retireSampleMaterials},
		{version: "20261130_01_retire_public_registration", checksum: file("retire_public_registration.sql"), apply: script("retire_public_registration.sql", false)},
		{version: "20261201_01_binding_priority_override", checksum: file("binding_priority_override.sql"), apply: script("binding_priority_override.sql", true)},
	}
}

func checksumAccepted(item migration, recorded string) bool {
	if item.checksum == recorded {
		return true
	}
	for _, compatible := range item.compatible {
		if compatible == recorded {
			return true
		}
	}
	return false
}

func pendingMigrations(applied map[string]string, items []migration) ([]migration, error) {
	for version, checksum := range applied {
		var match *migration
		for i := range items {
			if items[i].version == version {
				match = &items[i]
				break
			}
		}
		if match == nil || !checksumAccepted(*match, checksum) {
			return nil, fmt.Errorf("Database migration version mismatch: %s; use the matching application version", version)
		}
	}
	var pending []migration
	for _, item := range items {
		if _, ok := applied[item.version]; !ok {
			pending = append(pending, item)
		}
	}
	return pending, nil
}
