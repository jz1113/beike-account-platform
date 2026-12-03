package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/auth"
)

func TestChannelCredentialReferencesSurviveRotationAndDatabaseRestore(t *testing.T) {
	cfg := setupRelayTestDB(t)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	ctx := t.Context()
	const base = "https://model.example.test/v1"
	oldKeys := []string{"fixture-upstream-key-original-full", "fixture-upstream-key-second-full"}
	const oldToken = "fixture-upstream-system-token-full"
	input := UpsertChannelInput{Name: "vault", BaseURL: base, APIKeys: oldKeys, SystemToken: oldToken}
	channel, err := SaveChannel(ctx, store.db, cfg, "", input)
	if err != nil {
		t.Fatal(err)
	}
	refPattern := regexp.MustCompile(`^vault:v1:[0-9a-f]{64}$`)
	readRefs := func() (pool, system string) {
		t.Helper()
		err := store.db.QueryRow(`SELECT apiKeysEncrypted, systemTokenEncrypted FROM RelayChannel WHERE id=?`, channel.ID).Scan(&pool, &system)
		if err != nil || !refPattern.MatchString(pool) || system != "" && !refPattern.MatchString(system) {
			t.Fatal("credential columns must contain opaque references")
		}
		return
	}
	pool, system := readRefs()
	public, err := json.Marshal(channel)
	if err != nil || system == "" || system == pool || channel.KeyCount != len(oldKeys) || !channel.HasSystemToken {
		t.Fatal("missing credential references or masked channel metadata")
	}
	for _, value := range []string{pool, system, oldKeys[0], oldKeys[1], oldToken} {
		if bytes.Contains(public, []byte(value)) {
			t.Fatal("admin record disclosed private credential material")
		}
	}
	for _, ref := range []string{pool, system} {
		sealed, err := os.ReadFile(filepath.Join(cfg.DataDir(), "channel-secrets", strings.TrimPrefix(ref, "vault:v1:")))
		if err != nil || len(sealed) == 0 {
			t.Fatal("referenced credentials missing")
		}
		for _, path := range []string{cfg.SQLiteFile(), cfg.SQLiteFile() + "-wal"} {
			data, err := os.ReadFile(path)
			if errors.Is(err, os.ErrNotExist) && strings.HasSuffix(path, "-wal") {
				continue
			}
			if err != nil || bytes.Contains(data, sealed) || bytes.Contains(data, []byte(oldKeys[0])) || bytes.Contains(data, []byte(oldToken)) {
				t.Fatal("SQLite file contained complete channel credential material")
			}
		}
	}

	input.BaseURL, input.APIKeys, input.SystemToken = "https://MODEL.example.test:443/v2", nil, ""
	if _, err := SaveChannel(ctx, store.db, cfg, channel.ID, input); err != nil {
		t.Fatal(err)
	}
	if p, s := readRefs(); pool != p || system != s {
		t.Fatal("metadata edit changed credential references")
	}
	input.APIKeys, input.ClearSystemToken = []string{"fixture-new-upstream-key-full"}, true
	if _, err := SaveChannel(ctx, store.db, cfg, channel.ID, input); err != nil {
		t.Fatal(err)
	}
	p, s := readRefs()
	if p == pool || s != "" {
		t.Fatal("rotation or clearing the system token left the old references active")
	}
	if keys, err := loadChannelKeys(cfg, channel.ID, base, p); err != nil || len(keys) != 1 || keys[0] != input.APIKeys[0] {
		t.Fatal("unable to load newly published credential")
	}
	// 换密钥或清除系统令牌后，旧加密引用文件必须从磁盘物理删除，防止旧密钥残留被盗用
	for _, retiredRef := range []string{pool, system} {
		if _, err := os.Stat(filepath.Join(cfg.DataDir(), "channel-secrets", strings.TrimPrefix(retiredRef, "vault:v1:"))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retired credential file still exists on disk: %s", retiredRef)
		}
	}
	if _, err := loadChannelKeys(cfg, channel.ID, base, pool); err == nil {
		t.Fatal("rotated old key pool reference should no longer be readable")
	}
	if _, err := auth.LoadChannelCredential(cfg, channel.ID, base, auth.ChannelSystemToken, system); err == nil {
		t.Fatal("cleared system token reference should no longer be readable")
	}
	removed := (adminService{cfg: cfg}).deleteChannel(ctx, channel.ID)
	if removed.body["success"] != true {
		t.Fatal("deleting test channel failed")
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir(), "channel-secrets", strings.TrimPrefix(p, "vault:v1:"))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted channel credential file still exists on disk: %s", p)
	}
}

func TestPersistedChannelCredentialScopeMismatchBlocksQuotaProbe(t *testing.T) {
	cfg := setupRelayTestDB(t)
	store, err := openRelayStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	ctx := t.Context()
	in := UpsertChannelInput{Name: "one", BaseURL: "https://first.example.test", APIKeys: []string{"fixture-upstream-key"}, SystemToken: "fixture-system-token", BalanceQueryMode: "auto"}
	one, err := SaveChannel(ctx, store.db, cfg, "", in)
	if err != nil {
		t.Fatal(err)
	}
	two, err := SaveChannel(ctx, store.db, cfg, "", in)
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.channelBalanceSettings(ctx, one.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.channelBalanceSettings(ctx, two.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, base, pool, token string }{
		{"channel", in.BaseURL, b.keysRef, a.systemTokenRef},
		{"origin", "https://second.example.test", a.keysRef, a.systemTokenRef},
		{"purpose", in.BaseURL, a.systemTokenRef, a.keysRef},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := store.db.Exec(`UPDATE RelayChannel SET baseUrl=?, apiKeysEncrypted=?, systemTokenEncrypted=? WHERE id=?`, tc.base, tc.pool, tc.token, one.ID); err != nil {
				t.Fatal(err)
			}
			_, err := ProbeChannelBalance(ctx, store.db, cfg, nil, one.ID, ChannelBalanceProbeInput{})
			if !errors.Is(err, errChannelKeyPoolUnavailable) {
				t.Fatalf("scope mismatch was not rejected before the network call: %v", err)
			}
		})
	}
}
