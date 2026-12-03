package relay

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	"beike.local/cloud/src/backend/internal/platform/network"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// SaveChannel 先将新凭据写入独立凭据库，再提交渠道引用。历史引用随旧数据库备份保留。
func SaveChannel(ctx context.Context, db *sql.DB, cfg config.Config, existingID string, in UpsertChannelInput) (RelayChannelRecord, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return RelayChannelRecord{}, errors.New("请填写渠道名称")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if baseURL == "" {
		return RelayChannelRecord{}, errors.New("请填写上游渠道 Base URL")
	}
	if cfg.Production() && !network.SafeURL(baseURL) {
		return RelayChannelRecord{}, errors.New("生产模式下渠道 Base URL 必须为公网安全 HTTPS 地址")
	}
	protocol := strings.ToLower(strings.TrimSpace(in.Protocol))
	if protocol == "" {
		protocol = "openai"
	}
	currency := relaydomain.NormalizeBillingCurrency(in.BillingCurrency)
	quotaPerUSD := in.QuotaPerUSD
	if quotaPerUSD <= 0 {
		quotaPerUSD = relaydomain.DefaultQuotaPerUSD
	}
	costFactor := in.CostFactor
	if costFactor <= 0 {
		costFactor = 1.0
	}
	priority := in.Priority
	if priority <= 0 {
		priority = 100
	}
	weight := in.Weight
	if weight <= 0 {
		weight = 100
	}
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status != "disabled" {
		status = "enabled"
	}

	cleanedKeys := make([]string, 0, len(in.APIKeys))
	for _, k := range in.APIKeys {
		if trimmed := strings.TrimSpace(k); trimmed != "" {
			cleanedKeys = append(cleanedKeys, trimmed)
		}
	}

	ts := nowTS()
	id := strings.TrimSpace(existingID)
	balanceQueryMode := normalizeBalanceQueryMode(in.BalanceQueryMode)
	upstreamUserID := strings.TrimSpace(in.UpstreamUserID)
	var savedBase, savedKeys, savedSystemToken string
	if id != "" {
		err := db.QueryRowContext(ctx, `SELECT "baseUrl", "apiKeysEncrypted", "systemTokenEncrypted" FROM "RelayChannel" WHERE "id" = ?`, id).Scan(&savedBase, &savedKeys, &savedSystemToken)
		if errors.Is(err, sql.ErrNoRows) {
			return RelayChannelRecord{}, errors.New("未找到要编辑的算力渠道")
		}
		if err != nil {
			return RelayChannelRecord{}, err
		}
		if !sameChannelOrigin(savedBase, baseURL) {
			if len(cleanedKeys) == 0 {
				return RelayChannelRecord{}, errors.New("更改渠道域名、协议或端口时，请填写新地址的上游 API Key")
			}
			if savedSystemToken != "" && strings.TrimSpace(in.SystemToken) == "" && !in.ClearSystemToken {
				return RelayChannelRecord{}, errors.New("更改渠道地址时，请替换或清除原有系统令牌")
			}
		}
	} else {
		var err error
		id, err = auth.NewID("chn")
		if err != nil {
			return RelayChannelRecord{}, err
		}
	}

	keysRef, systemTokenRef := savedKeys, savedSystemToken
	var createdKeysRef, createdSystemTokenRef string
	cleanupCreated := func() {
		if createdKeysRef != "" {
			_ = auth.DeleteChannelCredential(cfg, createdKeysRef)
		}
		if createdSystemTokenRef != "" {
			_ = auth.DeleteChannelCredential(cfg, createdSystemTokenRef)
		}
	}
	if len(cleanedKeys) > 0 {
		encoded, _ := json.Marshal(cleanedKeys)
		newKeysRef, err := auth.StoreChannelCredential(cfg, id, baseURL, auth.ChannelKeyPool, string(encoded))
		if err != nil {
			return RelayChannelRecord{}, err
		}
		createdKeysRef = newKeysRef
		keysRef = newKeysRef
	} else if keysRef == "" {
		return RelayChannelRecord{}, errors.New("请至少配置一把上游 API Key")
	} else if _, err := loadChannelKeys(cfg, id, baseURL, keysRef); err != nil {
		cleanupCreated()
		return RelayChannelRecord{}, errChannelKeyPoolUnavailable
	}

	if in.ClearSystemToken {
		systemTokenRef = ""
	} else if trimmedSys := strings.TrimSpace(in.SystemToken); trimmedSys != "" {
		newSystemTokenRef, err := auth.StoreChannelCredential(cfg, id, baseURL, auth.ChannelSystemToken, trimmedSys)
		if err != nil {
			cleanupCreated()
			return RelayChannelRecord{}, err
		}
		createdSystemTokenRef = newSystemTokenRef
		systemTokenRef = newSystemTokenRef
	} else if _, err := auth.LoadChannelCredential(cfg, id, baseURL, auth.ChannelSystemToken, systemTokenRef); err != nil {
		cleanupCreated()
		return RelayChannelRecord{}, errors.New("无法从独立凭据库读取原有系统令牌，请重新填写或清除")
	}

	if existingID == "" {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO "RelayChannel" (
				"id", "name", "protocol", "billingCurrency", "quotaPerUsd", "customFxRate",
				"baseUrl", "apiKeysEncrypted", "costFactor", "balanceRaw", "balanceCnyCents",
				"balanceQueryMode", "upstreamUserId", "systemTokenEncrypted",
				"priority", "weight", "status", "successRate", "avgLatencyMs", "createdAt", "updatedAt"
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(?, 0), COALESCE(?, 0), ?, ?, ?, ?, ?, ?, 1.0, 0, ?, ?)
		`, id, name, protocol, currency, quotaPerUSD, strings.TrimSpace(in.CustomFXRate),
			baseURL, keysRef, costFactor, in.BalanceRaw, in.BalanceCNYCents,
			balanceQueryMode, upstreamUserID, systemTokenRef, priority, weight, status, ts, ts); err != nil {
			cleanupCreated()
			return RelayChannelRecord{}, err
		}
	} else {
		result, err := db.ExecContext(ctx, `
			UPDATE "RelayChannel"
			SET "name" = ?, "protocol" = ?, "billingCurrency" = ?, "quotaPerUsd" = ?, "customFxRate" = ?,
			    "baseUrl" = ?, "apiKeysEncrypted" = ?, "costFactor" = ?,
			    "balanceCostRemainderMicros" = CASE WHEN "balanceRaw" != COALESCE(?, "balanceRaw") OR "balanceCnyCents" != COALESCE(?, "balanceCnyCents") THEN 0 ELSE "balanceCostRemainderMicros" END,
			    "balanceRaw" = COALESCE(?, "balanceRaw"), "balanceCnyCents" = COALESCE(?, "balanceCnyCents"),
			    "balanceQueryMode" = ?, "upstreamUserId" = ?, "systemTokenEncrypted" = ?,
			    "balanceSyncError" = CASE WHEN ? IN ('none', 'usage_only') THEN '' ELSE "balanceSyncError" END,
			    "priority" = ?, "weight" = ?, "status" = ?, "updatedAt" = ?
			WHERE "id" = ? AND "baseUrl" = ? AND "apiKeysEncrypted" = ? AND "systemTokenEncrypted" = ?
		`, name, protocol, currency, quotaPerUSD, strings.TrimSpace(in.CustomFXRate),
			baseURL, keysRef, costFactor, in.BalanceRaw, in.BalanceCNYCents, in.BalanceRaw, in.BalanceCNYCents,
			balanceQueryMode, upstreamUserID, systemTokenRef, balanceQueryMode, priority, weight, status, ts, id, savedBase, savedKeys, savedSystemToken)
		if err != nil {
			cleanupCreated()
			return RelayChannelRecord{}, err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			cleanupCreated()
			return RelayChannelRecord{}, errors.New("渠道地址或密钥已更新，请刷新渠道后重新编辑")
		}
		if savedKeys != "" && savedKeys != keysRef {
			_ = auth.DeleteChannelCredential(cfg, savedKeys)
		}
		if savedSystemToken != "" && savedSystemToken != systemTokenRef {
			_ = auth.DeleteChannelCredential(cfg, savedSystemToken)
		}
	}
	_ = PruneUnreferencedChannelVault(ctx, db, cfg)

	return GetChannelByID(ctx, db, cfg, id)
}

// PruneUnreferencedChannelVault 清理 channel-secrets 中已不再被任何 RelayChannel 引用的历史密钥文件，并截断 WAL。
func PruneUnreferencedChannelVault(ctx context.Context, db *sql.DB, cfg config.Config) error {
	if db == nil {
		return nil
	}
	rows, err := db.QueryContext(ctx, `SELECT "apiKeysEncrypted", "systemTokenEncrypted" FROM "RelayChannel"`)
	if err != nil {
		return err
	}
	activeRefs := make(map[string]struct{})
	for rows.Next() {
		var keysRef, sysRef string
		if rows.Scan(&keysRef, &sysRef) == nil {
			if strings.TrimSpace(keysRef) != "" {
				activeRefs[strings.TrimSpace(keysRef)] = struct{}{}
			}
			if strings.TrimSpace(sysRef) != "" {
				activeRefs[strings.TrimSpace(sysRef)] = struct{}{}
			}
		}
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := auth.PruneChannelCredentials(cfg, activeRefs); err != nil {
		return err
	}
	_, _ = db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return nil
}

// GetChannelByID 返回脱敏后的渠道详情及名下模型绑定列表。
func GetChannelByID(ctx context.Context, db *sql.DB, cfg config.Config, channelID string) (RelayChannelRecord, error) {
	var rec RelayChannelRecord
	var keysRef, systemTokenRef string
	err := db.QueryRowContext(ctx, `
		SELECT "id", "name", "protocol", "billingCurrency", "quotaPerUsd", "customFxRate",
		       "baseUrl", "apiKeysEncrypted", "costFactor", "balanceRaw", "balanceCnyCents",
		       "balanceQueryMode", "upstreamUserId", "systemTokenEncrypted", "balanceSyncAt", "balanceSyncError",
		       "priority", "weight", "status", "successRate", "avgLatencyMs", "createdAt", "updatedAt"
		FROM "RelayChannel" WHERE "id" = ?
	`, channelID).Scan(
		&rec.ID, &rec.Name, &rec.Protocol, &rec.BillingCurrency, &rec.QuotaPerUSD, &rec.CustomFXRate,
		&rec.BaseURL, &keysRef, &rec.CostFactor, &rec.BalanceRaw, &rec.BalanceCNYCents,
		&rec.BalanceQueryMode, &rec.UpstreamUserID, &systemTokenRef, &rec.BalanceSyncAt, &rec.BalanceSyncError,
		&rec.Priority, &rec.Weight, &rec.Status, &rec.SuccessRate, &rec.AvgLatencyMs, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return RelayChannelRecord{}, err
	}
	rec.BalanceQueryMode = normalizeBalanceQueryMode(rec.BalanceQueryMode)
	if strings.HasPrefix(rec.BalanceSyncError, "[INFO] ") {
		rec.BalanceSyncNote = strings.TrimPrefix(rec.BalanceSyncError, "[INFO] ")
		rec.BalanceSyncError = ""
	}
	var spentMicros int64
	if err := db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM("costCnyMicros"), 0)
		FROM "RelayLog"
		WHERE "channelId" = ? AND "status" = 'success'
	`, channelID).Scan(&spentMicros); err == nil && spentMicros > 0 {
		rec.SpentYuan = math.Round((float64(spentMicros)/float64(relaydomain.MicrosPerYuan))*10000) / 10000
	}
	if keys, err := loadChannelKeys(cfg, channelID, rec.BaseURL, keysRef); err == nil {
		rec.KeyCount = len(keys)
		rec.MaskedKeys = make([]string, 0, len(keys))
		for _, k := range keys {
			rec.MaskedKeys = append(rec.MaskedKeys, maskUpstreamKey(k))
		}
	}
	if strings.TrimSpace(systemTokenRef) != "" {
		if sysPlain, err := auth.LoadChannelCredential(cfg, channelID, rec.BaseURL, auth.ChannelSystemToken, systemTokenRef); err == nil && strings.TrimSpace(sysPlain) != "" {
			rec.HasSystemToken = true
			rec.MaskedSystemToken = maskUpstreamKey(sysPlain)
		}
	}
	bindings, err := ListChannelBindings(ctx, db, channelID)
	if err == nil {
		rec.Bindings = bindings
	}
	return rec, nil
}

// ListChannelBindings 列出指定渠道下的全部（模态 × 模型）三维映射。
func ListChannelBindings(ctx context.Context, db *sql.DB, channelID string) ([]ChannelModelBinding, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT "id", "channelId", "canonicalModelId", "upstreamModelId", "modality",
		       "protocolOverride", "endpointOverride", "unitCostCurrency", "unitCostOverrideMicros", "unitCostOutOverrideMicros",
		       "verifiedStatus", "lastProbeAt", "lastProbeError", "enabled", "createdAt", "updatedAt"
		FROM "ChannelModelBinding"
		WHERE "channelId" = ?
		ORDER BY "modality" ASC, "canonicalModelId" ASC
	`, channelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChannelModelBinding{}
	for rows.Next() {
		var b ChannelModelBinding
		var enabledInt int
		if err := rows.Scan(
			&b.ID, &b.ChannelID, &b.CanonicalModelID, &b.UpstreamModelID, &b.Modality,
			&b.ProtocolOverride, &b.EndpointOverride, &b.UnitCostCurrency, &b.UnitCostOverrideMicros, &b.UnitCostOutOverrideMicros,
			&b.VerifiedStatus, &b.LastProbeAt, &b.LastProbeError, &enabledInt, &b.CreatedAt, &b.UpdatedAt,
		); err != nil {
			return nil, err
		}
		b.Enabled = enabledInt != 0
		out = append(out, b)
	}
	return out, rows.Err()
}

// UpsertChannelBinding 创建或更新三维模型绑定；若 ModelPrice 已明确配置该模型 ID 则保留其准确标识与模态。
func UpsertChannelBinding(ctx context.Context, db *sql.DB, root, channelID string, in UpsertBindingInput) (ChannelModelBinding, error) {
	rawTrimmed, _ := StripCloudRoutePrefix(in.CanonicalModelID)
	canonical, resolvedModality := CanonicalizeModelID(root, in.CanonicalModelID, in.Modality)
	if rawTrimmed != "" && !strings.EqualFold(rawTrimmed, canonical) {
		var exactID, exactMod string
		if qErr := db.QueryRowContext(ctx, `
			SELECT "modelId", "modality"
			FROM "ModelPrice"
			WHERE lower("modelId") = lower(?)
			  AND COALESCE("source", 'system') != 'system'
		`, rawTrimmed).Scan(&exactID, &exactMod); qErr == nil && exactID != "" {
			canonical = exactID
			if strings.TrimSpace(in.Modality) == "" {
				resolvedModality = NormalizeModality(exactMod)
			}
		}
	}
	if canonical == "" {
		return ChannelModelBinding{}, errors.New("请选择或填写标准模型 ID（canonicalModelId）")
	}
	mod := NormalizeModality(in.Modality)
	if mod == "" {
		mod = resolvedModality
	}
	if mod == "" {
		return ChannelModelBinding{}, errors.New("模态类型仅支持 multimodal | image | video | voice")
	}
	upstream := strings.TrimSpace(in.UpstreamModelID)
	if upstream == "" {
		upstream = canonical
	}
	if catalogclient.IsRetiredModel(rawTrimmed) || catalogclient.IsRetiredModel(canonical) ||
		catalogclient.IsRetiredModel(upstream) {
		return ChannelModelBinding{}, errors.New("该模型已下线，无法绑定")
	}
	rawVerified := strings.ToLower(strings.TrimSpace(in.VerifiedStatus))
	explicitVerified := ""
	switch rawVerified {
	case "passed", "failed", "bypassed", "unverified":
		explicitVerified = rawVerified
	}
	verified := explicitVerified
	if verified == "" {
		verified = "unverified"
	}
	enabled := 1
	if in.Enabled != nil && !*in.Enabled {
		enabled = 0
	}
	id, err := auth.NewID("cmb")
	if err != nil {
		return ChannelModelBinding{}, err
	}
	ts := nowTS()
	var unitCur string
	if strings.TrimSpace(in.UnitCostCurrency) != "" {
		unitCur = relaydomain.NormalizeBillingCurrency(in.UnitCostCurrency)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ChannelModelBinding{}, err
	}
	defer tx.Rollback()
	if strings.TrimSpace(in.EndpointOverride) != "" {
		var baseURL string
		if err := tx.QueryRowContext(ctx, `SELECT "baseUrl" FROM "RelayChannel" WHERE "id"=?`, channelID).Scan(&baseURL); err != nil {
			return ChannelModelBinding{}, err
		}
		if !channelEndpointAllowed(baseURL, in.EndpointOverride) {
			return ChannelModelBinding{}, errChannelEndpoint
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "ChannelModelBinding" (
			"id", "channelId", "canonicalModelId", "upstreamModelId", "modality",
			"protocolOverride", "endpointOverride", "unitCostCurrency", "unitCostOverrideMicros", "unitCostOutOverrideMicros",
			"verifiedStatus", "lastProbeAt", "lastProbeError", "enabled", "createdAt", "updatedAt"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', ?, ?, ?)
		ON CONFLICT("channelId", "canonicalModelId", "modality") DO UPDATE SET
			"upstreamModelId" = excluded."upstreamModelId",
			"protocolOverride" = excluded."protocolOverride",
			"endpointOverride" = excluded."endpointOverride",
			"unitCostCurrency" = excluded."unitCostCurrency",
			"unitCostOverrideMicros" = excluded."unitCostOverrideMicros",
			"unitCostOutOverrideMicros" = excluded."unitCostOutOverrideMicros",
			"verifiedStatus" = CASE
				WHEN ? IN ('passed', 'bypassed') THEN ?
				WHEN "ChannelModelBinding"."upstreamModelId" != excluded."upstreamModelId"
				  OR "ChannelModelBinding"."protocolOverride" != excluded."protocolOverride"
				  OR "ChannelModelBinding"."endpointOverride" != excluded."endpointOverride" THEN 'unverified'
				WHEN ? != '' THEN ?
				ELSE "ChannelModelBinding"."verifiedStatus"
			END,
			"enabled" = excluded."enabled",
			"updatedAt" = excluded."updatedAt"
	`, id, channelID, canonical, upstream, mod,
		strings.ToLower(strings.TrimSpace(in.ProtocolOverride)), strings.TrimSpace(in.EndpointOverride),
		unitCur, in.UnitCostOverrideMicros, in.UnitCostOutOverrideMicros, verified, enabled, ts, ts,
		explicitVerified, explicitVerified, explicitVerified, explicitVerified); err != nil {
		return ChannelModelBinding{}, err
	}

	var b ChannelModelBinding
	var enabledInt int
	err = tx.QueryRowContext(ctx, `
		SELECT "id", "channelId", "canonicalModelId", "upstreamModelId", "modality",
		       "protocolOverride", "endpointOverride", "unitCostCurrency", "unitCostOverrideMicros", "unitCostOutOverrideMicros",
		       "verifiedStatus", "lastProbeAt", "lastProbeError", "enabled", "createdAt", "updatedAt"
		FROM "ChannelModelBinding"
		WHERE "channelId" = ? AND "canonicalModelId" = ? AND "modality" = ?
	`, channelID, canonical, mod).Scan(
		&b.ID, &b.ChannelID, &b.CanonicalModelID, &b.UpstreamModelID, &b.Modality,
		&b.ProtocolOverride, &b.EndpointOverride, &b.UnitCostCurrency, &b.UnitCostOverrideMicros, &b.UnitCostOutOverrideMicros,
		&b.VerifiedStatus, &b.LastProbeAt, &b.LastProbeError, &enabledInt, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		return ChannelModelBinding{}, err
	}
	if err := tx.Commit(); err != nil {
		return ChannelModelBinding{}, err
	}
	b.Enabled = enabledInt != 0
	return b, nil
}

func (s relayStore) channelByID(ctx context.Context, cfg config.Config, channelID string) (RelayChannelRecord, error) {
	return GetChannelByID(ctx, s.db, cfg, channelID)
}

func (s relayStore) channelBindings(ctx context.Context, channelID string) ([]ChannelModelBinding, error) {
	return ListChannelBindings(ctx, s.db, channelID)
}
