package relay

import (
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"math"
	"strings"
)

func (s adminService) pricing(ctx context.Context) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	setting, models, err := BuildPricingMatrix(ctx, db, s.cfg.Root)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "构建定价矩阵失败: " + err.Error()}}
	}
	return adminResult{body: map[string]any{
		"success": true,
		"setting": setting,
		"models":  models,
	}}
}

type adminPricingInput struct {
	PointsPerYuan     int     `json:"pointsPerYuan"`
	USDToCNYRate      float64 `json:"usdToCnyRate"`
	MinMarginBp       int     `json:"minMarginBp"`
	Strategy          string  `json:"strategy"`
	CostAveragingMode string  `json:"costAveragingMode"`
	LowBalanceCents   int64   `json:"lowBalanceCents"`
}

func (s adminService) updatePricing(ctx context.Context, body adminPricingInput, strategy string) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	avgMode := strings.TrimSpace(body.CostAveragingMode)
	if avgMode == "" {
		if existing, err := LoadPricingSetting(ctx, db); err == nil {
			avgMode = existing.CostAveragingMode
		}
	}
	avgMode = relaydomain.NormalizeCostAveragingMode(avgMode)

	if _, err := db.ExecContext(ctx, `
		INSERT INTO "PricingSetting" (
			"id", "pointsPerYuan", "usdToCnyRate", "minMarginBp", "strategy", "costAveragingMode", "lowBalanceCents", "updatedAt"
		) VALUES (1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT("id") DO UPDATE SET
			"pointsPerYuan" = excluded."pointsPerYuan",
			"usdToCnyRate" = excluded."usdToCnyRate",
			"minMarginBp" = excluded."minMarginBp",
			"strategy" = excluded."strategy",
			"costAveragingMode" = excluded."costAveragingMode",
			"lowBalanceCents" = excluded."lowBalanceCents",
			"updatedAt" = excluded."updatedAt"
	`, body.PointsPerYuan, body.USDToCNYRate, body.MinMarginBp, strategy, avgMode, body.LowBalanceCents, nowTS()); err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "保存配置失败"}}
	}
	setting, _ := LoadPricingSetting(ctx, db)
	return adminResult{body: map[string]any{"success": true, "setting": setting}}
}

type adminModelPriceInput struct {
	ModelID               string   `json:"modelId"`
	Name                  *string  `json:"name"`
	Vendor                *string  `json:"vendor"`
	Description           *string  `json:"description"`
	Badge                 *string  `json:"badge"`
	Archived              *bool    `json:"archived"`
	Source                *string  `json:"source"`
	Modality              string   `json:"modality"`
	Billing               string   `json:"billing"`
	Unit                  string   `json:"unit"`
	OfficialCostCurrency  string   `json:"officialCostCurrency"`
	OfficialCostAmount    float64  `json:"officialCostAmount"`
	OfficialCostOutAmount *float64 `json:"officialCostOutAmount"`
	PricePoints           float64  `json:"pricePoints"`
	PriceInPoints         float64  `json:"priceInPoints"`
	PriceOutPoints        float64  `json:"priceOutPoints"`
	Enabled               *bool    `json:"enabled"`
}

func (s adminService) updateModelPrice(ctx context.Context, modelID string, body adminModelPriceInput) adminResult {
	if catalogclient.IsRetiredModel(modelID) {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": "该模型已下线"}}
	}
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	cur, err := LoadModelPrice(ctx, db, s.cfg.Root, modelID, body.Modality)
	if err != nil {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": err.Error()}}
	}
	if strings.TrimSpace(cur.Name) == "" || strings.EqualFold(cur.Name, cur.ModelID) {
		_, catalogByID, _ := LoadCatalog(s.cfg.Root)
		if cat, ok := catalogByID[strings.ToLower(cur.ModelID)]; ok && cat.Name != "" {
			cur.Name = cat.Name
			if strings.TrimSpace(cur.Vendor) == "" {
				cur.Vendor = cat.Vendor
			}
		}
	}
	if body.Name != nil {
		if trimmed := strings.TrimSpace(*body.Name); trimmed != "" {
			cur.Name = trimmed
		} else {
			cur.Name = cur.ModelID
		}
	}
	if body.Vendor != nil {
		cur.Vendor = InferVendorByModel(cur.ModelID, strings.TrimSpace(*body.Vendor))
	}
	if body.Description != nil {
		cur.Description = strings.TrimSpace(*body.Description)
	}
	if body.Badge != nil {
		cur.Badge = strings.TrimSpace(*body.Badge)
	}
	if body.Archived != nil {
		cur.Archived = *body.Archived
	}
	if body.Source != nil && strings.TrimSpace(*body.Source) != "" {
		cur.Source = strings.TrimSpace(*body.Source)
	} else if body.PricePoints > 0 || body.PriceInPoints > 0 || body.PriceOutPoints > 0 || body.OfficialCostAmount > 0 || body.OfficialCostOutAmount != nil {
		if cur.Source == "" || cur.Source == "system" || cur.Source == "comfly" {
			cur.Source = "manual"
		}
	}
	if strings.TrimSpace(cur.Name) == "" {
		cur.Name = cur.ModelID
	}
	cur.Vendor = InferVendorByModel(cur.ModelID, cur.Vendor)
	if strings.TrimSpace(cur.Source) == "" {
		cur.Source = "system"
	}

	if m := NormalizeModality(body.Modality); m != "" {
		cur.Modality = m
	}
	if body.Billing == "unit" || body.Billing == "token" {
		cur.Billing = body.Billing
	}
	if strings.TrimSpace(body.Unit) != "" {
		cur.Unit = strings.TrimSpace(body.Unit)
	}
	if strings.TrimSpace(body.OfficialCostCurrency) != "" {
		cur.OfficialCostCurrency = relaydomain.NormalizeBillingCurrency(body.OfficialCostCurrency)
	}
	if body.OfficialCostAmount > 0 {
		if cur.OfficialCostCurrency == "QUOTA" {
			cur.OfficialCostMicros = int64(math.Round(body.OfficialCostAmount))
		} else {
			cur.OfficialCostMicros = int64(math.Round(body.OfficialCostAmount * float64(relaydomain.MicrosPerYuan)))
		}
	}
	if body.OfficialCostOutAmount != nil {
		amt := *body.OfficialCostOutAmount
		if amt <= 0 {
			cur.OfficialCostOutMicros = 0
		} else if cur.OfficialCostCurrency == "QUOTA" {
			cur.OfficialCostOutMicros = int64(math.Round(amt))
		} else {
			cur.OfficialCostOutMicros = int64(math.Round(amt * float64(relaydomain.MicrosPerYuan)))
		}
	}
	if body.PricePoints > 0 {
		cur.PriceMicros = int64(math.Round(body.PricePoints * float64(relaydomain.MicrosPerPoint)))
	}
	if body.PriceInPoints > 0 {
		cur.PriceInMicros = int64(math.Round(body.PriceInPoints * float64(relaydomain.MicrosPerPoint)))
	}
	if body.PriceOutPoints > 0 {
		cur.PriceOutMicros = int64(math.Round(body.PriceOutPoints * float64(relaydomain.MicrosPerPoint)))
	}
	enabled := 0
	if cur.Enabled {
		enabled = 1
	}
	if body.Enabled != nil {
		if *body.Enabled {
			enabled = 1
		} else {
			enabled = 0
		}
	}
	archived := 0
	if cur.Archived {
		archived = 1
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO "ModelPrice" (
			"modelId", "name", "vendor", "modality", "billing", "unit", "officialCostCurrency",
			"officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
			"description", "badge", "archived", "source", "enabled", "updatedAt"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT("modelId") DO UPDATE SET
			"name" = excluded."name",
			"vendor" = excluded."vendor",
			"modality" = excluded."modality",
			"billing" = excluded."billing",
			"unit" = excluded."unit",
			"officialCostCurrency" = excluded."officialCostCurrency",
			"officialCostMicros" = excluded."officialCostMicros",
			"officialCostOutMicros" = excluded."officialCostOutMicros",
			"priceMicros" = excluded."priceMicros",
			"priceInMicros" = excluded."priceInMicros",
			"priceOutMicros" = excluded."priceOutMicros",
			"description" = excluded."description",
			"badge" = excluded."badge",
			"archived" = excluded."archived",
			"source" = excluded."source",
			"enabled" = excluded."enabled",
			"updatedAt" = excluded."updatedAt"
	`, cur.ModelID, cur.Name, cur.Vendor, cur.Modality, cur.Billing, cur.Unit, cur.OfficialCostCurrency,
		cur.OfficialCostMicros, cur.OfficialCostOutMicros, cur.PriceMicros, cur.PriceInMicros, cur.PriceOutMicros,
		cur.Description, cur.Badge, archived, cur.Source, enabled, nowTS()); err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "保存模型定价失败"}}
	}
	updated, _ := LoadModelPrice(ctx, db, s.cfg.Root, cur.ModelID, cur.Modality)
	return adminResult{body: map[string]any{"success": true, "model": updated}}
}

func (s adminService) raisePrices(ctx context.Context, targetSet map[string]bool) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	_, items, err := BuildPricingMatrix(ctx, db, s.cfg.Root)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": err.Error()}}
	}

	updatedCount := 0
	ts := nowTS()
	for _, item := range items {
		if len(targetSet) > 0 && !targetSet[strings.ToLower(item.ModelID)] {
			continue
		}
		if (item.Status != "loss" && item.Status != "low_margin") || item.SuggestedPoints <= 0 {
			continue
		}
		if item.Billing == "token" {
			curInMic := int64(math.Round(item.PriceInPoints * float64(relaydomain.MicrosPerPoint)))
			curOutMic := int64(math.Round(item.PriceOutPoints * float64(relaydomain.MicrosPerPoint)))
			sugIn := item.SuggestedInPoints
			if sugIn <= 0 {
				sugIn = item.SuggestedPoints
			}
			sugOut := item.SuggestedOutPoints
			if sugOut <= 0 {
				sugOut = item.SuggestedPoints
			}
			sugInMic := int64(math.Round(sugIn * float64(relaydomain.MicrosPerPoint)))
			sugOutMic := int64(math.Round(sugOut * float64(relaydomain.MicrosPerPoint)))
			nextInMic := curInMic
			if sugInMic > nextInMic {
				nextInMic = sugInMic
			}
			nextOutMic := curOutMic
			if sugOutMic > nextOutMic {
				nextOutMic = sugOutMic
			}
			if nextInMic > curInMic || nextOutMic > curOutMic {
				if _, err := db.ExecContext(ctx, `
					UPDATE "ModelPrice"
					SET "priceInMicros" = ?, "priceOutMicros" = ?,
					    "source" = CASE WHEN COALESCE("source", 'system') IN ('system', 'comfly') THEN 'manual' ELSE "source" END,
					    "updatedAt" = ?
					WHERE "modelId" = ?
				`, nextInMic, nextOutMic, ts, item.ModelID); err == nil {
					updatedCount++
				}
			}
		} else {
			curMic := int64(math.Round(item.PricePoints * float64(relaydomain.MicrosPerPoint)))
			suggestMic := int64(math.Round(item.SuggestedPoints * float64(relaydomain.MicrosPerPoint)))
			if suggestMic > curMic {
				if _, err := db.ExecContext(ctx, `
					UPDATE "ModelPrice"
					SET "priceMicros" = ?,
					    "source" = CASE WHEN COALESCE("source", 'system') IN ('system', 'comfly') THEN 'manual' ELSE "source" END,
					    "updatedAt" = ?
					WHERE "modelId" = ?
				`, suggestMic, ts, item.ModelID); err == nil {
					updatedCount++
				}
			}
		}
	}
	return adminResult{body: map[string]any{"success": true, "updatedCount": updatedCount}}
}
