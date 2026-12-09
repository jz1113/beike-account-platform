package relay

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// EnterpriseUserID 返回企业用户在云图库中的确定性 User ID。
func EnterpriseUserID(aigcID int64) string {
	return fmt.Sprintf("ent_u_%d", aigcID)
}

// EnterpriseWorkspaceID 返回企业用户在云图工作区的确定性隔离目录名。
func EnterpriseWorkspaceID(aigcID int64) string {
	return fmt.Sprintf("ent_ws_%d", aigcID)
}

// EnterpriseKeyID 返回企业用户在云图积分账本中的确定性 PlatformKey ID。
func EnterpriseKeyID(aigcID int64) string {
	return fmt.Sprintf("ent_key_%d", aigcID)
}

func enterpriseKeyCredential(cfg config.Config, aigcID int64) (keyID, keyHash, keyPrefix string) {
	keyID = EnterpriseKeyID(aigcID)
	keyHash = auth.EnterpriseKeyHash(cfg, aigcID)
	keyPrefix = fmt.Sprintf("ent_%d", aigcID)
	return keyID, keyHash, keyPrefix
}

func ensureEnterpriseEmail(identity *config.EnterpriseIdentity) string {
	if identity == nil {
		return ""
	}
	u := strings.TrimSpace(identity.Username)
	if u == "" {
		return fmt.Sprintf("emp_%d@internal.beike", identity.AIGCUserID)
	}
	if strings.Contains(u, "@") {
		return u
	}
	return u + "@internal.beike"
}

// SyncEnterpriseUser 将 AIGC 管理平台的用户开通状态与有限 AI 总额幂等同步至云图账本。
func SyncEnterpriseUser(ctx context.Context, cfg config.Config, identity *config.EnterpriseIdentity) (dbrelay.EnterpriseAccountSnapshot, error) {
	if identity == nil || identity.AIGCUserID <= 0 {
		return dbrelay.EnterpriseAccountSnapshot{}, errors.New("无效的企业用户身份")
	}
	if strings.TrimSpace(cfg.SQLiteFile()) == "" {
		return dbrelay.EnterpriseAccountSnapshot{}, errors.New("云图数据库路径未配置")
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return dbrelay.EnterpriseAccountSnapshot{}, err
	}
	defer db.Close()

	uid := strings.TrimSpace(identity.YuntuUserID)
	if uid == "" {
		uid = EnterpriseUserID(identity.AIGCUserID)
	}
	wsID := strings.TrimSpace(identity.WorkspaceID)
	if wsID == "" {
		wsID = EnterpriseWorkspaceID(identity.AIGCUserID)
	}
	keyID, keyHash, keyPrefix := enterpriseKeyCredential(cfg, identity.AIGCUserID)
	if strings.TrimSpace(identity.YuntuKeyID) != "" {
		keyID = strings.TrimSpace(identity.YuntuKeyID)
	}
	nickname := strings.TrimSpace(identity.Nickname)
	if nickname == "" {
		nickname = strings.TrimSpace(identity.Username)
	}
	return dbrelay.SyncEnterpriseAccount(
		ctx,
		db,
		uid,
		ensureEnterpriseEmail(identity),
		nickname,
		wsID,
		keyID,
		keyHash,
		keyPrefix,
		identity.YuntuEnabled,
		identity.AiQuotaMicros,
	)
}

// GetEnterpriseUserQuota 查询企业账号当前累计已用微积分与在途预扣微积分。
func GetEnterpriseUserQuota(ctx context.Context, cfg config.Config, aigcUserID int64) (usedMicros, reservedMicros int64, ok bool) {
	if aigcUserID <= 0 || strings.TrimSpace(cfg.SQLiteFile()) == "" {
		return 0, 0, false
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return 0, 0, false
	}
	defer db.Close()
	return dbrelay.ReadEnterpriseKeySummary(ctx, db, EnterpriseKeyID(aigcUserID))
}

// ConsumeEnterpriseUserQuota 从 AIGC 管理平台接口或内部 Agent 调用中实时校验并扣减统一 AI 额度。
func ConsumeEnterpriseUserQuota(
	ctx context.Context,
	cfg config.Config,
	identity *config.EnterpriseIdentity,
	amountMicros int64,
	opID, modelID, note string,
) error {
	if _, err := SyncEnterpriseUser(ctx, cfg, identity); err != nil {
		return err
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()

	uid := strings.TrimSpace(identity.YuntuUserID)
	if uid == "" {
		uid = EnterpriseUserID(identity.AIGCUserID)
	}
	keyID := EnterpriseKeyID(identity.AIGCUserID)
	return dbrelay.ConsumeEnterpriseQuota(ctx, db, uid, keyID, amountMicros, opID, modelID, note)
}

func inferEnterpriseBillingCurrency(region, baseURL string) string {
	low := strings.ToLower(strings.TrimSpace(baseURL))
	if strings.Contains(low, "api.openai.com") ||
		strings.Contains(low, "api.anthropic.com") ||
		strings.Contains(low, "generativelanguage.googleapis.com") ||
		strings.Contains(low, "api.x.ai") {
		return "USD"
	}
	if strings.Contains(low, "comfly") || strings.Contains(low, "soonstudio") || strings.Contains(low, "sandai") || relaydomain.IsSelfHostedProtocolOrBase("", baseURL) {
		return "CNY"
	}
	if strings.EqualFold(strings.TrimSpace(region), "global") {
		return "USD"
	}
	return "CNY"
}

func normalizeEnterpriseProtocol(raw, baseURL string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "minimax_h3", "minimax-h3-selfhost", "nvidia_selfhost", "nvidia-selfhost":
		return "minimax_h3"
	case "gemini", "google":
		return "gemini"
	case "anthropic", "claude":
		return "anthropic"
	case "volc_ark", "ark", "volcengine", "doubao":
		return "ark"
	case "kling":
		return "kling"
	case "vidu":
		return "vidu"
	case "sandai_cn", "openai", "openai_relay", "openai_official", "sora":
		return "openai"
	default:
		if gateway.IsMiniMaxH3SelfHostBase(baseURL) {
			return "minimax_h3"
		}
		lowURL := strings.ToLower(strings.TrimSpace(baseURL))
		if strings.Contains(lowURL, "volces.com") || strings.Contains(lowURL, "volcengine") || strings.Contains(lowURL, "ark.") {
			return "ark"
		}
		if strings.Contains(lowURL, "anthropic") {
			return "anthropic"
		}
		if strings.Contains(lowURL, "generativelanguage.googleapis") {
			return "gemini"
		}
		return "openai"
	}
}

func sharedChannelKeyRef(ctx context.Context, db *sql.DB, cfg config.Config, channelID, baseURL, keys string) (string, error) {
	base, ref, err := dbrelay.EnterpriseChannelCredential(ctx, db, channelID)
	if err != nil {
		return "", err
	}
	if ref != "" && strings.TrimRight(strings.TrimSpace(base), "/") == baseURL {
		saved, err := auth.LoadChannelCredential(cfg, channelID, base, auth.ChannelKeyPool, ref)
		if err != nil {
			return "", err
		}
		if saved == keys {
			return ref, nil
		}
	}
	return auth.StoreChannelCredential(cfg, channelID, baseURL, auth.ChannelKeyPool, keys)
}

// SyncEnterpriseChannels 从 AIGC 管理平台共享站点池全量同步通道与模型绑定至云图算力调度器。
func SyncEnterpriseChannels(ctx context.Context, cfg config.Config) error {
	if cfg.Enterprise == nil || strings.TrimSpace(cfg.SQLiteFile()) == "" {
		return nil
	}
	sites, catalogModels, err := cfg.Enterprise.ListSharedChannels(ctx)
	if err != nil {
		return err
	}
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		return err
	}
	defer db.Close()

	if err := EnsureCatalogPricesSeeded(ctx, db, cfg.Root); err != nil {
		return err
	}

	modelModality := make(map[string]string, len(catalogModels))
	enabledModels := make(map[string]bool, len(catalogModels))
	peStates := make(map[string]bool, len(catalogModels))
	modelPreferredSites := make(map[string][]int64, len(catalogModels))
	for _, m := range catalogModels {
		key := strings.ToLower(strings.TrimSpace(m.ModelID))
		if key == "" {
			continue
		}
		if norm := NormalizeModality(m.Modality); norm != "" {
			modelModality[key] = norm
		}
		enabledModels[key] = m.Enabled
		peStates[key] = m.PEEnabled
		if len(m.PreferredSiteIDs) > 0 {
			prefs := append([]int64(nil), m.PreferredSiteIDs...)
			modelPreferredSites[key] = prefs
			if canon, _ := CanonicalizeModelID(cfg.Root, m.ModelID, modelModality[key]); canon != "" {
				canonKey := strings.ToLower(strings.TrimSpace(canon))
				if _, exists := modelPreferredSites[canonKey]; !exists {
					modelPreferredSites[canonKey] = prefs
				}
			}
		}
	}
	if len(peStates) > 0 {
		gateway.SetModelPEStates(peStates)
	}
	for modelID, en := range enabledModels {
		enInt := 0
		if en {
			enInt = 1
		}
		_, _ = db.ExecContext(ctx, `UPDATE "ModelPrice" SET "enabled" = ? WHERE LOWER("modelId") = ?`, enInt, modelID)
	}

	presets := ComflyPresetByID()

	rows := make([]dbrelay.SharedChannelRow, 0, len(sites))
	for _, site := range sites {
		baseURL := strings.TrimRight(strings.TrimSpace(site.BaseURL), "/")
		isComfly := strings.Contains(strings.ToLower(baseURL), "comfly")
		isGLMDiscountGroup := isComfly && strings.Contains(site.Name, "GLM多模态组")
		proto := normalizeEnterpriseProtocol(site.ProtocolMode, baseURL)
		if proto == "minimax_h3" && strings.EqualFold(strings.TrimSpace(site.LastCheckStatus), "error") {
			continue
		}
		apiKey := strings.TrimSpace(site.APIKey)
		lowKey := strings.ToLower(apiKey)
		if proto == "minimax_h3" && (strings.HasPrefix(lowKey, "http://") || strings.HasPrefix(lowKey, "https://")) {
			apiKey = ""
		}
		if !site.Enabled || baseURL == "" || (apiKey == "" && proto != "minimax_h3") {
			continue
		}
		if apiKey == "" && proto == "minimax_h3" {
			apiKey = "none"
		}
		chID := fmt.Sprintf("ent_site_%d", site.ID)
		encodedKeys, _ := json.Marshal([]string{apiKey})
		keysRef, err := sharedChannelKeyRef(ctx, db, cfg, chID, baseURL, string(encodedKeys))
		if err != nil {
			return err
		}

		priority := site.Priority
		if priority <= 0 {
			priority = 100
		}
		// 统一兼容多模态、生图、生视频模型 ID：同时保留别名映射与原始模型标识。
		candidateModels := make([]string, 0, len(site.SupportedModels)+len(site.ModelMapping))
		seenRaw := map[string]bool{}
		for _, m := range site.SupportedModels {
			trimmed := strings.TrimSpace(m)
			if trimmed != "" && !seenRaw[strings.ToLower(trimmed)] {
				seenRaw[strings.ToLower(trimmed)] = true
				candidateModels = append(candidateModels, trimmed)
			}
		}
		for k := range site.ModelMapping {
			trimmed := strings.TrimSpace(k)
			if trimmed != "" && !seenRaw[strings.ToLower(trimmed)] {
				seenRaw[strings.ToLower(trimmed)] = true
				candidateModels = append(candidateModels, trimmed)
			}
		}
		if site.AllowAnyModel {
			for _, m := range catalogModels {
				trimmed := strings.TrimSpace(m.ModelID)
				if m.Enabled && trimmed != "" && !seenRaw[strings.ToLower(trimmed)] {
					seenRaw[strings.ToLower(trimmed)] = true
					candidateModels = append(candidateModels, trimmed)
				}
			}
		}

		bindings := make([]dbrelay.SharedBindingRow, 0, len(candidateModels))
		seenBinding := map[string]bool{}
		for _, rawModel := range candidateModels {
			fallbackMod := modelModality[strings.ToLower(rawModel)]
			canonical, mod := CanonicalizeModelID(cfg.Root, rawModel, fallbackMod)
			if canonical == "" {
				canonical = rawModel
			}
			canonKey := strings.ToLower(strings.TrimSpace(canonical))
			if len(enabledModels) > 0 && !enabledModels[canonKey] {
				continue
			}
			if mod == "" {
				mod = "multimodal"
			}
			upstream := rawModel
			if mapped := strings.TrimSpace(site.ModelMapping[rawModel]); mapped != "" {
				upstream = mapped
			}
			dedupeKey := mod + "|" + strings.ToLower(canonical)
			if seenBinding[dedupeKey] {
				continue
			}
			seenBinding[dedupeKey] = true
			priorityOverride := 0
			if prefs := modelPreferredSites[canonKey]; len(prefs) > 0 {
				for idx, prefID := range prefs {
					if prefID == site.ID {
						priorityOverride = max(1, 10000-idx*100)
						break
					}
				}
			}
			if priorityOverride == 0 && strings.EqualFold(strings.TrimSpace(site.LastCheckStatus), "error") {
				priorityOverride = -100
			}
			var costCur string
			var costInMic, costOutMic int64
			if isComfly {
				if preset, ok := presets[canonKey]; ok {
					costCur = "CNY"
					if mod == "multimodal" {
						costInMic = preset.InMicros
						costOutMic = preset.OutMicros
					} else {
						costInMic = preset.UnitMicros
					}
					if isGLMDiscountGroup {
						switch canonKey {
						case "glm-5.3-flash":
							costInMic, costOutMic = 384_000, 1_344_000
						case "glm-5.3":
							costInMic, costOutMic = 7_680_000, 26_880_000
						}
					}
				}
			}
			bindings = append(bindings, dbrelay.SharedBindingRow{
				ID:                        fmt.Sprintf("ent_b_%d_%s_%s", site.ID, mod, canonical),
				CanonicalModelID:          canonical,
				UpstreamModelID:           upstream,
				Modality:                  mod,
				PriorityOverride:          priorityOverride,
				UnitCostCurrency:          costCur,
				UnitCostOverrideMicros:    costInMic,
				UnitCostOutOverrideMicros: costOutMic,
			})
		}

		rows = append(rows, dbrelay.SharedChannelRow{
			ID:              chID,
			Name:            fmt.Sprintf("[平台共享] %s", strings.TrimSpace(site.Name)),
			Protocol:        normalizeEnterpriseProtocol(site.ProtocolMode, baseURL),
			BillingCurrency: inferEnterpriseBillingCurrency(site.Region, baseURL),
			BaseURL:         baseURL,
			KeysRef:         keysRef,
			Priority:        priority,
			Enabled:         true,
			Bindings:        bindings,
		})
	}
	if err := dbrelay.UpsertEnterpriseChannels(ctx, db, rows); err != nil {
		return err
	}
	if err := CalibrateEnterpriseHistoricalLogs(ctx, db, cfg.Root); err != nil {
		return err
	}
	return PruneUnreferencedChannelVault(ctx, db, cfg)
}
