package relay

import (
	"beike.local/cloud/src/backend/internal/gateway"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

// ApprovedModel 描述从全站唯一真相源（src/shared/data/modelCatalog.json）加载的标准模型元数据。
type ApprovedModel struct {
	ID         string `json:"id"`
	Modality   string `json:"modality"` // image | video | multimodal | voice
	Vendor     string `json:"vendor"`
	Name       string `json:"name"`
	Adapter    string `json:"adapter"`
	IsThinking bool   `json:"isThinking"`
}

var cloudPrefixRe = regexp.MustCompile(`(?i)^cloud:`)

// LoadCatalog uses the compiled copy of the validated shared JSON source.
func LoadCatalog(_ string) ([]ApprovedModel, map[string]ApprovedModel, map[string]string) {
	catalog := catalogclient.Catalog()
	models := make([]ApprovedModel, 0, len(catalog.Models)+len(catalog.Voice))
	byID := make(map[string]ApprovedModel)
	for _, entry := range catalog.Models {
		item := ApprovedModel{ID: entry.ID, Modality: entry.Capability, Vendor: entry.Vendor, Name: entry.Name, Adapter: entry.Adapter, IsThinking: entry.IsThinking}
		if !catalogclient.IsRetiredModel(item.ID) {
			models = append(models, item)
		}
		byID[strings.ToLower(item.ID)] = item
	}
	for _, voice := range catalog.Voice {
		if _, exists := byID[strings.ToLower(voice.ModelID)]; exists {
			continue
		}
		item := ApprovedModel{ID: voice.ModelID, Modality: "voice", Vendor: voice.Vendor, Name: voice.Name, Adapter: "speech"}
		models = append(models, item)
		byID[strings.ToLower(item.ID)] = item
	}
	return models, byID, catalog.Aliases
}

// StripCloudRoutePrefix 去除前端「云图」渠道前缀 `cloud:` 并返回是否命中。
func StripCloudRoutePrefix(rawID string) (string, bool) {
	trimmed := strings.TrimSpace(rawID)
	if !cloudPrefixRe.MatchString(trimmed) {
		return trimmed, false
	}
	return strings.TrimSpace(cloudPrefixRe.ReplaceAllString(trimmed, "")), true
}

// CanonicalizeModelID 按 modelCatalog.ts 相同规则归一化上游别名与路由前缀，并解析归属模态。
func CanonicalizeModelID(root, rawID, fallbackModality string) (canonicalID string, modality string) {
	trimmed := strings.TrimSpace(rawID)
	if trimmed == "" {
		return "", NormalizeModality(fallbackModality)
	}
	_, byID, aliases := LoadCatalog(root)
	withoutProto := gateway.StripCatalogModelPrefix(trimmed)
	if mapped, ok := aliases[strings.ToLower(withoutProto)]; ok {
		canonicalID = mapped
	} else {
		leaf := withoutProto
		if slash := strings.LastIndex(leaf, "/"); slash >= 0 {
			leaf = leaf[slash+1:]
		}
		if len(leaf) > 4 && strings.EqualFold(leaf[:4], "net-") {
			leaf = leaf[4:]
		}
		if mapped, ok := aliases[strings.ToLower(leaf)]; ok {
			canonicalID = mapped
		} else {
			canonicalID = leaf
		}
	}

	if item, ok := byID[strings.ToLower(canonicalID)]; ok {
		canonicalID = item.ID
		modality = item.Modality
	}
	if modality == "" {
		modality = NormalizeModality(fallbackModality)
	}
	if modality == "" {
		modality = inferModalityByName(canonicalID)
	}
	return canonicalID, modality
}

// NormalizeModality 规范化模态枚举为 image | video | multimodal | voice。
func NormalizeModality(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "image", "img":
		return "image"
	case "video", "vid":
		return "video"
	case "voice", "audio", "tts":
		return "voice"
	case "text", "chat", "multimodal", "vision":
		return "multimodal"
	default:
		return ""
	}
}

func inferModalityByName(model string) string {
	lower := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(lower, "tts"),
		strings.Contains(lower, "voice"),
		strings.Contains(lower, "audio") && !strings.Contains(lower, "gpt-4o") && !strings.Contains(lower, "qwen-audio") && !strings.Contains(lower, "qwen2-audio") && !strings.Contains(lower, "gemini"),
		strings.Contains(lower, "suno"),
		strings.Contains(lower, "chirp"),
		strings.Contains(lower, "whisper"),
		strings.HasPrefix(lower, "speech-"),
		strings.HasPrefix(lower, "eleven"),
		strings.HasPrefix(lower, "music-0"),
		strings.Contains(lower, "sambert"):
		return "voice"
	case lower == gateway.SandVideoModel, strings.Contains(lower, "video"),
		strings.Contains(lower, "seedance"),
		strings.Contains(lower, "kling") && !strings.Contains(lower, "image") && !strings.Contains(lower, "try-on") && !strings.Contains(lower, "kolors"),
		strings.Contains(lower, "veo"),
		strings.Contains(lower, "vidu"),
		strings.Contains(lower, "sora"),
		strings.Contains(lower, "hailuo"),
		strings.Contains(lower, "runway"),
		strings.Contains(lower, "gen-3"),
		strings.Contains(lower, "gen-4"),
		strings.Contains(lower, "gen3"),
		strings.Contains(lower, "gen4"),
		strings.Contains(lower, "luma"),
		strings.Contains(lower, "dream-machine"),
		strings.Contains(lower, "ray-2"),
		strings.Contains(lower, "ray2"),
		strings.Contains(lower, "pika"),
		strings.Contains(lower, "cogvideo"),
		strings.Contains(lower, "t2v"),
		strings.Contains(lower, "i2v"),
		strings.Contains(lower, "s2v"),
		strings.Contains(lower, "omni_flash"),
		strings.Contains(lower, "gemini-omni-"):
		return "video"
	case strings.Contains(lower, "image"),
		strings.Contains(lower, "seedream"),
		strings.Contains(lower, "midjourney"),
		strings.Contains(lower, "niji"),
		tokenBoundaryMjRe.MatchString(lower),
		strings.Contains(lower, "flux"),
		strings.Contains(lower, "banana"),
		strings.Contains(lower, "jimeng"),
		strings.Contains(lower, "dall"),
		strings.Contains(lower, "ideogram"),
		strings.Contains(lower, "recraft"),
		strings.Contains(lower, "sd3"),
		strings.Contains(lower, "sd-3"),
		strings.Contains(lower, "sdxl"),
		strings.Contains(lower, "stable-diffusion"),
		strings.Contains(lower, "imagen"),
		strings.Contains(lower, "cogview"),
		strings.Contains(lower, "kolors"),
		strings.Contains(lower, "t2i"),
		strings.Contains(lower, "i2i"),
		strings.Contains(lower, "wanx"):
		return "image"
	default:
		return "multimodal"
	}
}

// InferModalityByModel 依据模型 ID 与可选兜底模态推断规范模态（image | video | voice | multimodal）。
func InferModalityByModel(modelID, fallback string) string {
	if norm := NormalizeModality(fallback); norm != "" {
		return norm
	}
	return inferModalityByName(modelID)
}

// DefaultPriceForModel 为尚未手工配置售价的模型提供保底标准售价和官方底价（以 ¥1=10 积分为面值基准）。
func DefaultPriceForModel(modelID, modality string) relaydomain.ModelPrice {
	mod := NormalizeModality(modality)
	if mod == "" {
		mod = inferModalityByName(modelID)
	}
	nowTS := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	vendor := InferVendorByModel(modelID, "")
	switch mod {
	case "image":
		return relaydomain.ModelPrice{
			ModelID:              modelID,
			Name:                 modelID,
			Vendor:               vendor,
			Modality:             "image",
			Billing:              "unit",
			Unit:                 "image",
			OfficialCostCurrency: "CNY",
			OfficialCostMicros:   200_000,   // ¥0.20 / 张（参考官方底价）
			PriceMicros:          4_000_000, // 4.00 积分 / 张（¥0.40，默认 50% 毛利）
			Source:               "system",
			Enabled:              true,
			UpdatedAt:            nowTS,
		}
	case "video":
		return relaydomain.ModelPrice{
			ModelID:              modelID,
			Name:                 modelID,
			Vendor:               vendor,
			Modality:             "video",
			Billing:              "unit",
			Unit:                 "second",
			OfficialCostCurrency: "CNY",
			OfficialCostMicros:   500_000,    // ¥0.50 / 秒
			PriceMicros:          10_000_000, // 10.00 积分 / 秒（¥1.00 / 秒）
			Source:               "system",
			Enabled:              true,
			UpdatedAt:            nowTS,
		}
	case "voice":
		return relaydomain.ModelPrice{
			ModelID:              modelID,
			Name:                 modelID,
			Vendor:               vendor,
			Modality:             "voice",
			Billing:              "unit",
			Unit:                 "request",
			OfficialCostCurrency: "CNY",
			OfficialCostMicros:   50_000,    // ¥0.05 / 次
			PriceMicros:          1_000_000, // 1.00 积分 / 次（¥0.10 / 次）
			Source:               "system",
			Enabled:              true,
			UpdatedAt:            nowTS,
		}
	default:
		return relaydomain.ModelPrice{
			ModelID:               modelID,
			Name:                  modelID,
			Vendor:                vendor,
			Modality:              "multimodal",
			Billing:               "token",
			Unit:                  "million_tokens",
			OfficialCostCurrency:  "CNY",
			OfficialCostMicros:    5_000_000,   // ¥5.00 / 1M input tokens 基准参考
			OfficialCostOutMicros: 15_000_000,  // ¥15.00 / 1M output tokens 基准参考
			PriceInMicros:         80_000_000,  // 80 积分 / 1M tokens（¥8.00）
			PriceOutMicros:        240_000_000, // 240 积分 / 1M tokens（¥24.00）
			Source:                "system",
			Enabled:               true,
			UpdatedAt:             nowTS,
		}
	}
}

// EnsureCatalogPricesSeeded 按唯一真相源与 Comfly 扩展目录幂等补齐缺失的 ModelPrice 默认行，并清理已下线的系统/Comfly遗留模型。
func EnsureCatalogPricesSeeded(ctx context.Context, db *sql.DB, root string) error {
	models, _, _ := LoadCatalog(root)
	if len(models) == 0 || db == nil {
		return nil
	}
	presets := ComflyPresetByID()
	allowed := make([]any, 0, len(models))
	placeholders := make([]string, 0, len(models))
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, m := range models {
		lowerID := strings.ToLower(strings.TrimSpace(m.ID))
		if lowerID == "" {
			continue
		}
		allowed = append(allowed, lowerID)
		placeholders = append(placeholders, "?")
		def := DefaultPriceForModel(m.ID, m.Modality)
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = def.ModelID
		}
		vendor := InferVendorByModel(m.ID, m.Vendor)
		desc, badge := "", ""
		costCurrency := def.OfficialCostCurrency
		costIn, costOut := def.OfficialCostMicros, def.OfficialCostOutMicros
		priceMicros, priceIn, priceOut := def.PriceMicros, def.PriceInMicros, def.PriceOutMicros
		if preset, ok := presets[lowerID]; ok {
			if strings.TrimSpace(preset.Name) != "" {
				name = preset.Name
			}
			if strings.TrimSpace(preset.Vendor) != "" {
				vendor = preset.Vendor
			}
			desc = preset.Description
			badge = preset.Badge
			costCurrency = "CNY"
			if def.Billing == "token" {
				costIn, costOut = preset.InMicros, preset.OutMicros
				priceIn = preset.InPoints * relaydomain.MicrosPerPoint
				priceOut = preset.OutPoints * relaydomain.MicrosPerPoint
			} else {
				costIn = preset.UnitMicros
				priceMicros = preset.UnitPoints * relaydomain.MicrosPerPoint
			}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO "ModelPrice" (
				"modelId", "name", "vendor", "modality", "billing", "unit", "officialCostCurrency",
				"officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
				"description", "badge", "archived", "source", "enabled", "updatedAt"
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 'system', 1, ?)
			ON CONFLICT("modelId") DO UPDATE SET
				"name" = excluded."name",
				"vendor" = excluded."vendor",
				"modality" = excluded."modality",
				"description" = CASE WHEN COALESCE("ModelPrice"."description", '') = '' THEN excluded."description" ELSE "ModelPrice"."description" END,
				"badge" = CASE WHEN excluded."badge" != '' OR "ModelPrice"."badge" = 'Deprecated' THEN excluded."badge" ELSE "ModelPrice"."badge" END,
				"officialCostCurrency" = CASE WHEN `+legacyPlaceholderMatchSQL()+` THEN excluded."officialCostCurrency" ELSE "ModelPrice"."officialCostCurrency" END,
				"officialCostMicros" = CASE WHEN `+legacyPlaceholderMatchSQL()+` THEN excluded."officialCostMicros" ELSE "ModelPrice"."officialCostMicros" END,
				"officialCostOutMicros" = CASE WHEN `+legacyPlaceholderMatchSQL()+` THEN excluded."officialCostOutMicros" ELSE "ModelPrice"."officialCostOutMicros" END,
				"priceMicros" = CASE WHEN `+legacyPlaceholderMatchSQL()+` THEN excluded."priceMicros" ELSE "ModelPrice"."priceMicros" END,
				"priceInMicros" = CASE WHEN `+legacyPlaceholderMatchSQL()+` THEN excluded."priceInMicros" ELSE "ModelPrice"."priceInMicros" END,
				"priceOutMicros" = CASE WHEN `+legacyPlaceholderMatchSQL()+` THEN excluded."priceOutMicros" ELSE "ModelPrice"."priceOutMicros" END
		`, def.ModelID, name, vendor, def.Modality, def.Billing, def.Unit, costCurrency,
			costIn, costOut, priceMicros, priceIn, priceOut, desc, badge, def.UpdatedAt); err != nil {
			return err
		}
	}
	if len(placeholders) > 0 {
		inClause := strings.Join(placeholders, ",")
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM "ModelPrice"
			WHERE COALESCE("source", 'system') IN ('system', 'comfly')
			  AND LOWER("modelId") NOT IN (`+inClause+`)
		`, allowed...); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM "ChannelModelBinding"
			WHERE "channelId" LIKE 'ent_%'
			  AND LOWER("canonicalModelId") NOT IN (`+inClause+`)
		`, allowed...); err != nil {
			// 测试场景下表结构若尚未建全不阻断定价播种
			_ = err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return SeedComflyPresetsIfNeeded(ctx, db)
}

// LoadPricingSetting 读取全站定价与汇率配置，缺失时回退安全默认值。
func LoadPricingSetting(ctx context.Context, db *sql.DB) (relaydomain.PricingSetting, error) {
	s := relaydomain.PricingSetting{
		PointsPerYuan:     relaydomain.DefaultPointsPerYuan,
		USDToCNYRate:      relaydomain.DefaultUSDToCNYRate,
		MinMarginBp:       relaydomain.DefaultMinMarginBp,
		Strategy:          "cost_first",
		CostAveragingMode: relaydomain.DefaultCostAveragingMode,
		LowBalanceCents:   5000,
	}
	if db == nil {
		return s, nil
	}
	err := db.QueryRowContext(ctx, `
		SELECT "pointsPerYuan", "usdToCnyRate", "minMarginBp", "strategy", "costAveragingMode", "lowBalanceCents", "updatedAt"
		FROM "PricingSetting" WHERE "id" = 1
	`).Scan(&s.PointsPerYuan, &s.USDToCNYRate, &s.MinMarginBp, &s.Strategy, &s.CostAveragingMode, &s.LowBalanceCents, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if s.PointsPerYuan <= 0 {
		s.PointsPerYuan = relaydomain.DefaultPointsPerYuan
	}
	if s.USDToCNYRate <= 0 {
		s.USDToCNYRate = relaydomain.DefaultUSDToCNYRate
	}
	if s.MinMarginBp < 0 {
		s.MinMarginBp = relaydomain.DefaultMinMarginBp
	}
	if s.Strategy != "priority_first" {
		s.Strategy = "cost_first"
	}
	s.CostAveragingMode = relaydomain.NormalizeCostAveragingMode(s.CostAveragingMode)
	return s, nil
}

func scanModelPriceRow(row interface{ Scan(...any) error }) (relaydomain.ModelPrice, error) {
	var p relaydomain.ModelPrice
	var enabledInt, archivedInt int
	err := row.Scan(
		&p.ModelID, &p.Name, &p.Vendor, &p.Modality, &p.Billing, &p.Unit, &p.OfficialCostCurrency,
		&p.OfficialCostMicros, &p.OfficialCostOutMicros, &p.PriceMicros, &p.PriceInMicros, &p.PriceOutMicros,
		&p.Description, &p.Badge, &archivedInt, &p.Source, &enabledInt, &p.UpdatedAt,
	)
	if err != nil {
		return relaydomain.ModelPrice{}, err
	}
	p.Archived = archivedInt != 0
	p.Enabled = enabledInt != 0
	return p, nil
}

// LoadModelPrice 读取指定模型的平台定价，优先精确匹配模型 ID，其次匹配归一化别名。
func LoadModelPrice(ctx context.Context, db *sql.DB, root, rawModelID, fallbackModality string) (relaydomain.ModelPrice, error) {
	stripped, _ := StripCloudRoutePrefix(rawModelID)
	canonical, modality := CanonicalizeModelID(root, stripped, fallbackModality)
	if canonical == "" && stripped == "" {
		return relaydomain.ModelPrice{}, errors.New("模型 ID 不能为空")
	}
	queryDirectSQL := `
		SELECT "modelId", COALESCE("name", ''), COALESCE("vendor", ''), "modality", "billing", "unit", "officialCostCurrency",
		       "officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
		       COALESCE("description", ''), COALESCE("badge", ''), COALESCE("archived", 0), COALESCE("source", 'system'), "enabled", "updatedAt"
		FROM "ModelPrice" WHERE lower("modelId") = lower(?) AND COALESCE("source", 'system') != 'system'
	`
	querySQL := `
		SELECT "modelId", COALESCE("name", ''), COALESCE("vendor", ''), "modality", "billing", "unit", "officialCostCurrency",
		       "officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
		       COALESCE("description", ''), COALESCE("badge", ''), COALESCE("archived", 0), COALESCE("source", 'system'), "enabled", "updatedAt"
		FROM "ModelPrice" WHERE lower("modelId") = lower(?)
	`
	if stripped != "" && !strings.EqualFold(stripped, canonical) {
		if direct, err := scanModelPriceRow(db.QueryRowContext(ctx, queryDirectSQL, stripped)); err == nil {
			return direct, nil
		}
	}
	target := canonical
	if target == "" {
		target = stripped
	}
	p, err := scanModelPriceRow(db.QueryRowContext(ctx, querySQL, target))
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultPriceForModel(target, modality), nil
	}
	if err != nil {
		return relaydomain.ModelPrice{}, err
	}
	return p, nil
}
