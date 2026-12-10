package relay

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	// 写入新引用并超过宽限期后，清理孤儿凭据应彻底物理删除旧凭据文件
	if err := dbrelay.UpsertEnterpriseChannels(ctx, db, []dbrelay.SharedChannelRow{{
		ID: id, Name: "测试渠道", Protocol: "openai", BaseURL: base, KeysRef: newRef, Enabled: true,
	}}); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(cfg.DataDir(), "channel-secrets", strings.TrimPrefix(oldRef, "vault:v1:"))
	pastGrace := time.Now().Add(-auth.DefaultChannelVaultPruneGrace - time.Minute)
	if err := os.Chtimes(oldPath, pastGrace, pastGrace); err != nil {
		t.Fatal(err)
	}
	if err := PruneUnreferencedChannelVault(ctx, db, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("旧企业渠道凭据文件未被清理: %s", oldRef)
	}

	// 移除企业渠道后，RelayChannel 应删除该行并在宽限期外清理对应凭据文件
	if err := dbrelay.UpsertEnterpriseChannels(ctx, db, nil); err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(cfg.DataDir(), "channel-secrets", strings.TrimPrefix(newRef, "vault:v1:"))
	if err := os.Chtimes(newPath, pastGrace, pastGrace); err != nil {
		t.Fatal(err)
	}
	if err := PruneUnreferencedChannelVault(ctx, db, cfg); err != nil {
		t.Fatal(err)
	}
	var remain int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "RelayChannel" WHERE "id" = ?`, id).Scan(&remain); err != nil || remain != 0 {
		t.Fatalf("已移除的企业渠道仍残留在 RelayChannel: remain=%d err=%v", remain, err)
	}
	if _, err := os.Stat(newPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("已移除企业渠道的凭据文件仍残留在磁盘: %s", newRef)
	}
}
