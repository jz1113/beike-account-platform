package relay

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
)

// ProbeChannelBalance 不落库探测当前表单或已存渠道的上游剩余额度。
func ProbeChannelBalance(ctx context.Context, db *sql.DB, cfg config.Config, client *channelHTTPClient, channelID string, in ChannelBalanceProbeInput) (ChannelBalanceProbeOutcome, error) {
	return probeChannelBalance(ctx, relayStore{db: db}, cfg, client, channelID, in)
}

func syncChannelBalanceDetail(ctx context.Context, db *sql.DB, cfg config.Config, client *channelHTTPClient, channelID string, explicit bool) (RelayChannelRecord, ChannelBalanceProbeOutcome, error) {
	return syncChannelBalanceWithStore(ctx, relayStore{db: db}, cfg, client, channelID, explicit)
}

// SyncAllEnabledChannelBalances 并发同步所有已启用且绑定查额模式的算力渠道余额。
func SyncAllEnabledChannelBalances(ctx context.Context, db *sql.DB, cfg config.Config, client *channelHTTPClient) ([]ChannelBalanceSyncResult, int, int, int, error) {
	return syncAllEnabledChannelBalances(ctx, relayStore{db: db}, cfg, client)
}

func (s relayStore) effectiveChannelUsdRate(ctx context.Context, customFXRate string) float64 {
	if custom := strings.TrimSpace(customFXRate); custom != "" {
		if parsed, err := strconv.ParseFloat(custom, 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	if s.available() {
		if setting, err := LoadPricingSetting(ctx, s.db); err == nil && setting.USDToCNYRate > 0 {
			return setting.USDToCNYRate
		}
	}
	return 7.25
}

func (s relayStore) recordBalanceSyncErr(ctx context.Context, cfg config.Config, channelID, mode, msg string) (RelayChannelRecord, string, error) {
	cleaned := strings.TrimSpace(msg)
	if runes := []rune(cleaned); len(runes) > 180 {
		cleaned = string(runes[:180]) + "…"
	}
	ts := nowTS()
	_, _ = s.db.ExecContext(ctx, `
		UPDATE "RelayChannel"
		SET "balanceSyncAt" = ?, "balanceSyncError" = ?
		WHERE "id" = ?
	`, ts, cleaned, channelID)
	rec, _ := GetChannelByID(ctx, s.db, cfg, channelID)
	return rec, mode, errors.New(cleaned)
}

type channelBalanceSettings struct {
	baseURL, currency, customFX, keysRef, mode, upstreamUserID, systemTokenRef string
	quotaPerUSD                                                                int64
}

func (s relayStore) channelBalanceSettings(ctx context.Context, channelID string) (channelBalanceSettings, error) {
	var settings channelBalanceSettings
	err := s.db.QueryRowContext(ctx, `
			SELECT "baseUrl", "billingCurrency", "quotaPerUsd", "customFxRate",
			       "apiKeysEncrypted", "balanceQueryMode", "upstreamUserId", "systemTokenEncrypted"
			FROM "RelayChannel" WHERE "id" = ?
		`, channelID).Scan(&settings.baseURL, &settings.currency, &settings.quotaPerUSD, &settings.customFX, &settings.keysRef, &settings.mode, &settings.upstreamUserID, &settings.systemTokenRef)
	return settings, err
}

func (s relayStore) saveUnlimitedQuota(ctx context.Context, channelID, ts, note string) error {
	_, err := s.db.ExecContext(ctx, `
			UPDATE "RelayChannel"
			SET "balanceSyncAt" = ?, "balanceSyncError" = ?, "updatedAt" = ?
			WHERE "id" = ?
		`, ts, note, ts, channelID)
	return err
}

func (s relayStore) saveChannelQuota(ctx context.Context, channelID, ts, syncNote string, balRaw float64, balCents int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE "RelayChannel"
		SET "balanceRaw" = ?, "balanceCnyCents" = ?, "balanceCostRemainderMicros" = 0,
		    "balanceSyncAt" = ?, "balanceSyncError" = ?, "updatedAt" = ?
		WHERE "id" = ?
	`, balRaw, balCents, ts, syncNote, ts, channelID)
	return err
}

type balanceSyncTarget struct {
	id   string
	name string
	mode string
}

func (s relayStore) balanceSyncTargets(ctx context.Context) ([]balanceSyncTarget, int, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT "id", "name", "balanceQueryMode"
		FROM "RelayChannel"
		WHERE "status" = 'enabled'
		ORDER BY "priority" DESC, "createdAt" DESC
	`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var targets []balanceSyncTarget
	skipped := 0
	for rows.Next() {
		var t balanceSyncTarget
		if rows.Scan(&t.id, &t.name, &t.mode) == nil {
			normalized := normalizeBalanceQueryMode(t.mode)
			if normalized == "none" || normalized == "usage_only" {
				skipped++
				continue
			}
			targets = append(targets, t)
		}
	}

	return targets, skipped, nil
}
