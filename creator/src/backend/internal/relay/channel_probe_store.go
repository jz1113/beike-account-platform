package relay

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
)

// DiscoverChannelModels 调用指定算力渠道的上游模型列表接口，并返回去重与自动分类后的模型清单。
func DiscoverChannelModels(ctx context.Context, db *sql.DB, cfg config.Config, client *channelHTTPClient, channelID string) (ChannelDiscoveryResult, error) {
	return discoverChannelModels(ctx, relayStore{db: db}, cfg, client, channelID)
}

// ProbeChannelModels 无副作用探测表单草稿或已有渠道的上游可用模型清单，不写入数据库。
func ProbeChannelModels(ctx context.Context, db *sql.DB, cfg config.Config, client *channelHTTPClient, channelID string, in ChannelDiscoveryProbeInput) (ChannelDiscoveryResult, error) {
	return probeChannelModels(ctx, relayStore{db: db}, cfg, client, channelID, in)
}

// VerifyChannelBinding 对指定（渠道 × 模态 × 模型）绑定执行模态级探活探测并持久化状态。
func VerifyChannelBinding(ctx context.Context, db *sql.DB, cfg config.Config, client *channelHTTPClient, channelID, bindingID string) (ChannelModelBinding, error) {
	return verifyChannelBinding(ctx, relayStore{db: db}, cfg, client, channelID, bindingID)
}

// VerifyChannelBindingsBatch 批量探活渠道下所有启用绑定（非多模态按协议+检测端点去重，多模态限并发探活）。
func VerifyChannelBindingsBatch(ctx context.Context, db *sql.DB, cfg config.Config, client *channelHTTPClient, channelID string) (checked int, passed int, results []ChannelModelBinding, err error) {
	return verifyChannelBindingsBatch(ctx, relayStore{db: db}, cfg, client, channelID)
}

func (s relayStore) bindingProbe(ctx context.Context, channelID, bindingID string) (chProto, baseURL, keysRef string, b ChannelModelBinding, err error) {
	var enabledInt int
	err = s.db.QueryRowContext(ctx, `
		SELECT c."protocol", c."baseUrl", c."apiKeysEncrypted",
		       b."id", b."channelId", b."canonicalModelId", b."upstreamModelId", b."modality",
		       b."protocolOverride", b."endpointOverride", b."unitCostCurrency", b."unitCostOverrideMicros", b."unitCostOutOverrideMicros",
		       b."verifiedStatus", b."enabled", b."createdAt"
		FROM "ChannelModelBinding" b
		JOIN "RelayChannel" c ON c."id" = b."channelId"
		WHERE b."id" = ? AND c."id" = ?
	`, bindingID, channelID).Scan(
		&chProto, &baseURL, &keysRef,
		&b.ID, &b.ChannelID, &b.CanonicalModelID, &b.UpstreamModelID, &b.Modality,
		&b.ProtocolOverride, &b.EndpointOverride, &b.UnitCostCurrency, &b.UnitCostOverrideMicros, &b.UnitCostOutOverrideMicros,
		&b.VerifiedStatus, &enabledInt, &b.CreatedAt,
	)
	b.Enabled = enabledInt != 0
	return chProto, baseURL, keysRef, b, err
}

func (s relayStore) batchProbeChannel(ctx context.Context, channelID string) (chProto, baseURL, keysRef string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT "protocol", "baseUrl", "apiKeysEncrypted" FROM "RelayChannel" WHERE "id" = ?`, channelID).
		Scan(&chProto, &baseURL, &keysRef)
	return chProto, baseURL, keysRef, err
}

func (s relayStore) recordBindingProbeOutcome(ctx context.Context, b ChannelModelBinding, latencyMs int, probeErr error) (ChannelModelBinding, error) {
	ts := nowTS()
	b.LastProbeAt = ts
	b.UpdatedAt = ts
	if probeErr != nil {
		bStatus := b.VerifiedStatus
		b.VerifiedStatus = "failed"
		if errors.As(probeErr, new(inconclusiveBindingProbe)) {
			b.VerifiedStatus = "unverified"
			if bStatus == "bypassed" {
				b.VerifiedStatus = bStatus
			}
		}
		b.LastProbeError = probeErr.Error()
		_, err := s.db.ExecContext(ctx, `
			UPDATE "ChannelModelBinding"
			SET "verifiedStatus" = ?, "lastProbeAt" = ?, "lastProbeError" = ?, "updatedAt" = ?
			WHERE "id" = ?
		`, b.VerifiedStatus, ts, b.LastProbeError, ts, b.ID)
		return b, err
	}

	b.VerifiedStatus = "passed"
	b.LastProbeError = ""
	if _, err := s.db.ExecContext(ctx, `
		UPDATE "ChannelModelBinding"
		SET "verifiedStatus" = 'passed', "lastProbeAt" = ?, "lastProbeError" = '', "updatedAt" = ?
		WHERE "id" = ?
	`, ts, ts, b.ID); err != nil {
		return b, err
	}
	_, _ = s.db.ExecContext(ctx, `
		UPDATE "RelayChannel" SET "avgLatencyMs" = CASE WHEN "avgLatencyMs" = 0 THEN ? ELSE ("avgLatencyMs" + ?) / 2 END, "updatedAt" = ?
		WHERE "id" = ?
	`, latencyMs, latencyMs, ts, b.ChannelID)
	return b, nil
}

func (s relayStore) discoveryChannel(ctx context.Context, channelID string) (chName, proto, baseURL, keysRef string, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT "name", "protocol", "baseUrl", "apiKeysEncrypted"
		FROM "RelayChannel"
		WHERE "id" = ?
	`, channelID).Scan(&chName, &proto, &baseURL, &keysRef)
	return chName, proto, baseURL, keysRef, err
}

type discoveryModel struct {
	name, vendor, modality, desc, badge string
	archived                            bool
}

func (s relayStore) discoveryPlazaState(ctx context.Context) map[string]discoveryModel {
	plazaState := map[string]discoveryModel{}
	if rows, qErr := s.db.QueryContext(ctx, `
		SELECT "modelId", COALESCE("name", ''), COALESCE("vendor", ''), "modality",
		       COALESCE("description", ''), COALESCE("badge", ''), COALESCE("archived", 0)
		FROM "ModelPrice"
	`); qErr == nil {
		defer rows.Close()
		for rows.Next() {
			var id, name, vendor, modality, desc, badge string
			var archivedInt int
			if rows.Scan(&id, &name, &vendor, &modality, &desc, &badge, &archivedInt) == nil {
				plazaState[strings.ToLower(id)] = discoveryModel{name: name, vendor: vendor, modality: modality, desc: desc, badge: badge, archived: archivedInt != 0}
			}
		}
	}

	return plazaState
}

func (s relayStore) discoveryBoundModels(ctx context.Context, channelID string) map[string]bool {
	boundSet := map[string]bool{}
	if bRows, bErr := s.db.QueryContext(ctx, `
		SELECT "canonicalModelId", "upstreamModelId"
		FROM "ChannelModelBinding"
		WHERE "channelId" = ?
	`, channelID); bErr == nil {
		defer bRows.Close()
		for bRows.Next() {
			var cID, uID string
			if bRows.Scan(&cID, &uID) == nil {
				boundSet[strings.ToLower(cID)] = true
				boundSet[strings.ToLower(uID)] = true
			}
		}
	}

	return boundSet
}
