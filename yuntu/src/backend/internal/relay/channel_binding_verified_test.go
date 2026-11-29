package relay

import (
	"testing"

	"beike.local/cloud/src/backend/internal/httpx"
)

func TestUpsertChannelBindingVerifiedStatusTransitions(t *testing.T) {
	cfg := setupRelayTestDB(t)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()

	ctx := httpx.WithWorkspace(t.Context(), "binding-verified-test")
	ch, err := SaveChannel(ctx, store.db, cfg, "", UpsertChannelInput{
		Name:    "test-channel",
		BaseURL: "https://channel.example.test",
		APIKeys: []string{"sk-test-channel"},
		Status:  "enabled",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 初次绑定未指定 VerifiedStatus 时默认为 unverified，用户侧目录为空
	b, err := UpsertChannelBinding(ctx, store.db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6-luna",
		UpstreamModelID:  "gpt-6-luna",
		Modality:         "multimodal",
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.VerifiedStatus != "unverified" {
		t.Fatalf("expected initial verifiedStatus=unverified, got %q", b.VerifiedStatus)
	}
	_, catalog, err := LoadUserCatalog(ctx, store.db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) != 0 {
		t.Fatalf("expected 0 catalog items while unverified, got %d", len(catalog))
	}

	// 2. 同一绑定显式传入 passed 后生效并在用户侧目录展示
	b, err = UpsertChannelBinding(ctx, store.db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6-luna",
		UpstreamModelID:  "gpt-6-luna",
		Modality:         "multimodal",
		VerifiedStatus:   "passed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.VerifiedStatus != "passed" {
		t.Fatalf("expected passed after explicit update, got %q", b.VerifiedStatus)
	}
	_, catalog, err = LoadUserCatalog(ctx, store.db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) != 1 || catalog[0].ModelID != "gpt-6-luna" {
		t.Fatalf("expected gpt-6-luna in catalog after passed, got %+v", catalog)
	}

	// 3. 仅修改单价且 VerifiedStatus 为空时保留原 passed 状态
	b, err = UpsertChannelBinding(ctx, store.db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID:       "gpt-6-luna",
		UpstreamModelID:        "gpt-6-luna",
		Modality:               "multimodal",
		UnitCostOverrideMicros: 120_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.VerifiedStatus != "passed" {
		t.Fatalf("expected passed preserved when cost changes, got %q", b.VerifiedStatus)
	}

	// 4. 修改上游模型 ID 且未显式指定状态时自动降级为 unverified
	b, err = UpsertChannelBinding(ctx, store.db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6-luna",
		UpstreamModelID:  "gpt-6-luna-v2",
		Modality:         "multimodal",
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.VerifiedStatus != "unverified" {
		t.Fatalf("expected unverified after upstreamModelId change, got %q", b.VerifiedStatus)
	}

	// 5. 显式设为 bypassed 上架，再显式恢复 unverified 下架
	b, err = UpsertChannelBinding(ctx, store.db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6-luna",
		UpstreamModelID:  "gpt-6-luna-v2",
		Modality:         "multimodal",
		VerifiedStatus:   "bypassed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.VerifiedStatus != "bypassed" {
		t.Fatalf("expected bypassed, got %q", b.VerifiedStatus)
	}
	_, catalog, err = LoadUserCatalog(ctx, store.db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) != 1 {
		t.Fatalf("expected 1 catalog item when bypassed, got %d", len(catalog))
	}

	b, err = UpsertChannelBinding(ctx, store.db, cfg.Root, ch.ID, UpsertBindingInput{
		CanonicalModelID: "gpt-6-luna",
		UpstreamModelID:  "gpt-6-luna-v2",
		Modality:         "multimodal",
		VerifiedStatus:   "unverified",
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.VerifiedStatus != "unverified" {
		t.Fatalf("expected unverified after revoking bypass, got %q", b.VerifiedStatus)
	}
	_, catalog, err = LoadUserCatalog(ctx, store.db, cfg.Root)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) != 0 {
		t.Fatalf("expected 0 catalog items after revoking bypass, got %d", len(catalog))
	}
}
