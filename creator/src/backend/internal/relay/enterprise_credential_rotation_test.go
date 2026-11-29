package relay

import (
	"context"
	"crypto/rand"
	"testing"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
)

func TestSharedChannelSyncRetainsUnchangedHistoricalReference(t *testing.T) {
	ctx := context.Background()
	old := setupRelayTestDB(t)
	old.RelaySecretKey = rand.Text()
	cfg := old
	cfg.RelaySecretKey, cfg.PreviousRelayKeys = rand.Text(), []string{old.RelaySecretKey}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const id, base = "ent_site_1", "https://relay.example"
	oldRef, err := auth.StoreChannelCredential(old, id, base, auth.ChannelKeyPool, "原始测试值")
	if err != nil {
		t.Fatal(err)
	}
	if err := dbrelay.UpsertEnterpriseChannels(ctx, db, []dbrelay.SharedChannelRow{{
		ID: id, Name: "测试渠道", Protocol: "openai", BaseURL: base, KeysRef: oldRef, Enabled: true,
	}}); err != nil {
		t.Fatal(err)
	}
	ref, err := sharedChannelKeyRef(ctx, db, cfg, id, base, "原始测试值")
	if err != nil || ref != oldRef {
		t.Fatalf("应复用原有加密引用：%v", err)
	}
	withoutOldKey := cfg
	withoutOldKey.PreviousRelayKeys = nil
	if _, err := sharedChannelKeyRef(ctx, db, withoutOldKey, id, base, "原始测试值"); err == nil {
		t.Fatal("无法读取既有凭据时应返回错误，保留原引用")
	}
	newRef, err := sharedChannelKeyRef(ctx, db, cfg, id, base, "更新的测试值")
	if err != nil || newRef == oldRef {
		t.Fatalf("更新后的凭据应使用新引用：%v", err)
	}
	if got, err := auth.LoadChannelCredential(withoutOldKey, id, base, auth.ChannelKeyPool, newRef); err != nil || got != "更新的测试值" {
		t.Fatalf("新引用应仅依赖新主密钥：%v", err)
	}
}
