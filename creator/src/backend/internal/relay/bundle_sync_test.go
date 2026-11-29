package relay

import (
	"path/filepath"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func setupIsolatedRelayEnv(t *testing.T, relaySecret string) config.Config {
	t.Helper()
	root := filepath.Clean(filepath.Join("..", "..", "..", ".."))
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "relay.db")
	if err := migrate.Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AZHUO_DATA_DIR", dir)
	return config.Config{
		Root:           root,
		DatabaseURL:    "file:" + dbPath,
		DatabasePath:   dbPath,
		AccessToken:    "test-access-token-" + relaySecret,
		RelaySecretKey: relaySecret,
	}
}

func TestRelayBundleExportAndImportAcrossVaultSecrets(t *testing.T) {
	srcCfg := setupIsolatedRelayEnv(t, "source-secret-key-111111111111")
	srcStore, err := openRelayStore(srcCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer srcStore.close()

	ctx := httpx.WithWorkspace(t.Context(), "bundle-sync-test")
	srcBal := int64(50000)
	ch, err := SaveChannel(ctx, srcStore.db, srcCfg, "", UpsertChannelInput{
		Name:             "fixture-gateway",
		Protocol:         "openai",
		BillingCurrency:  "CNY",
		BaseURL:          "https://channel.example.test",
		APIKeys:          []string{"fixture-upstream-cred-0001"},
		SystemToken:      "fixture-sys-token-0001",
		BalanceQueryMode: "user_self",
		BalanceCNYCents:  &srcBal,
		Status:           "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertChannelBinding(ctx, srcStore.db, srcCfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6-luna",
		UpstreamModelID:  "gpt-6-luna",
		Modality:         "multimodal",
		VerifiedStatus:   "passed",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := srcStore.db.ExecContext(ctx, `
		INSERT INTO "ModelPrice" ("modelId", "name", "vendor", "modality", "billing", "unit", "priceInMicros", "priceOutMicros", "source", "enabled", "archived", "updatedAt")
		VALUES ('bundle-custom-model', 'Bundle Custom', 'openai', 'multimodal', 'token', 'million_tokens', 10000000, 20000000, 'custom', 1, 0, ?)
		ON CONFLICT("modelId") DO UPDATE SET "name" = excluded."name"
	`, nowTS()); err != nil {
		t.Fatal(err)
	}

	bundle, err := ExportRelayBundle(ctx, srcCfg)
	if err != nil {
		t.Fatalf("export failed: %v", err)
	}
	if bundle.Version != 1 || len(bundle.Channels) != 1 || len(bundle.Channels[0].APIKeys) != 1 || bundle.Channels[0].SystemToken != "fixture-sys-token-0001" {
		t.Fatalf("unexpected exported bundle: %+v", bundle)
	}

	// 导入到完全独立的另一服务端密钥环境中
	dstCfg := setupIsolatedRelayEnv(t, "target-secret-key-222222222222")
	summary, err := ImportRelayBundle(ctx, dstCfg, bundle)
	if err != nil {
		t.Fatalf("import failed: %v", err)
	}
	if summary.Channels != 1 || summary.Bindings != 1 || summary.ActiveCatalogModels != 1 {
		t.Fatalf("unexpected import summary: %+v", summary)
	}

	dstDB, err := database.OpenRequired(dstCfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer dstDB.Close()

	gotCh, err := GetChannelByID(ctx, dstDB, dstCfg, ch.ID)
	if err != nil {
		t.Fatalf("GetChannelByID failed in target env: %v", err)
	}
	if gotCh.KeyCount != 1 || !gotCh.HasSystemToken || gotCh.BalanceCNYCents != 50000 {
		t.Fatalf("unexpected target channel: %+v", gotCh)
	}
	_, catalogItems, err := LoadUserCatalog(ctx, dstDB, dstCfg.Root)
	if err != nil || len(catalogItems) != 1 || catalogItems[0].ModelID != "gpt-6-luna" {
		t.Fatalf("unexpected target catalog: %+v err=%v", catalogItems, err)
	}

	// 验证重复导入的幂等性与对目标端已有非零账面余额的保护
	if _, err := dstDB.ExecContext(ctx, `UPDATE "RelayChannel" SET "balanceCnyCents" = 32000 WHERE "id" = ?`, ch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportRelayBundle(ctx, dstCfg, bundle); err != nil {
		t.Fatalf("second import failed: %v", err)
	}
	gotAgain, err := GetChannelByID(ctx, dstDB, dstCfg, ch.ID)
	if err != nil || gotAgain.BalanceCNYCents != 32000 {
		t.Fatalf("expected existing target balance 32000 preserved, got %+v err=%v", gotAgain, err)
	}
	var count int
	if err := dstDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM "RelayChannel"`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected idempotent channel count 1, got %d err=%v", count, err)
	}
	_ = relaydomain.DefaultPointsPerYuan
}
