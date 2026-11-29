package relay

import (
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"math"
	"strings"
)

type adminCreateModelInput struct {
	ModelID               string   `json:"modelId"`
	Name                  string   `json:"name"`
	Vendor                string   `json:"vendor"`
	Modality              string   `json:"modality"`
	Billing               string   `json:"billing"`
	Unit                  string   `json:"unit"`
	OfficialCostCurrency  string   `json:"officialCostCurrency"`
	OfficialCostAmount    float64  `json:"officialCostAmount"`
	OfficialCostOutAmount *float64 `json:"officialCostOutAmount"`
	PricePoints           float64  `json:"pricePoints"`
	PriceInPoints         float64  `json:"priceInPoints"`
	PriceOutPoints        float64  `json:"priceOutPoints"`
	Description           string   `json:"description"`
	Badge                 string   `json:"badge"`
	Source                string   `json:"source"`
	Enabled               *bool    `json:"enabled"`
	ChannelID             string   `json:"channelId"`
	UpstreamModelID       string   `json:"upstreamModelId"`
	VerifiedStatus        string   `json:"verifiedStatus"`
}

func (s adminService) createModelPrice(ctx context.Context, body adminCreateModelInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	modelID, _ := StripCloudRoutePrefix(body.ModelID)
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": "模型 ID 不能为空"}}
	}
	if catalogclient.IsRetiredModel(modelID) || catalogclient.IsRetiredModel(body.UpstreamModelID) {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": "该模型已下线，无法添加"}}
	}

	var existCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM "ModelPrice" WHERE lower("modelId") = lower(?)`, modelID).Scan(&existCount); err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "检查模型唯一性失败"}}
	}
	if existCount > 0 {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": "模型 ID 已存在于广场目录，请直接编辑原模型卡片"}}
	}

	mod := NormalizeModality(body.Modality)
	if mod == "" {
		mod = InferModalityByModel(modelID, "multimodal")
	}
	cur := DefaultPriceForModel(modelID, mod)
	if preset, ok := ComflyPresetByID()[strings.ToLower(modelID)]; ok {
		if strings.TrimSpace(body.Name) == "" && preset.Name != "" {
			cur.Name = preset.Name
		}
		if strings.TrimSpace(body.Vendor) == "" && preset.Vendor != "" {
			cur.Vendor = preset.Vendor
		}
		if strings.TrimSpace(body.Description) == "" {
			cur.Description = preset.Description
		}
		if strings.TrimSpace(body.Badge) == "" {
			cur.Badge = preset.Badge
		}
	}
	if name := strings.TrimSpace(body.Name); name != "" {
		cur.Name = name
	}
	if strings.TrimSpace(cur.Name) == "" {
		cur.Name = modelID
	}
	cur.Vendor = InferVendorByModel(modelID, strings.TrimSpace(body.Vendor))
	if desc := strings.TrimSpace(body.Description); desc != "" {
		cur.Description = desc
	}
	if badge := strings.TrimSpace(body.Badge); badge != "" {
		cur.Badge = badge
	}
	cur.Source = strings.TrimSpace(body.Source)
	if cur.Source == "" {
		cur.Source = "custom"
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
	enabled := 1
	if body.Enabled != nil && !*body.Enabled {
		enabled = 0
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO "ModelPrice" (
			"modelId", "name", "vendor", "modality", "billing", "unit", "officialCostCurrency",
			"officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
			"description", "badge", "archived", "source", "enabled", "updatedAt"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?)
	`, cur.ModelID, cur.Name, cur.Vendor, cur.Modality, cur.Billing, cur.Unit, cur.OfficialCostCurrency,
		cur.OfficialCostMicros, cur.OfficialCostOutMicros, cur.PriceMicros, cur.PriceInMicros, cur.PriceOutMicros,
		cur.Description, cur.Badge, cur.Source, enabled, nowTS()); err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "创建模型目录条目失败"}}
	}

	var boundResult *ChannelModelBinding
	if cid := strings.TrimSpace(body.ChannelID); cid != "" {
		upstream := strings.TrimSpace(body.UpstreamModelID)
		if upstream == "" {
			upstream = cur.ModelID
		}
		if b, bErr := UpsertChannelBinding(ctx, db, s.cfg.Root, cid, UpsertBindingInput{
			CanonicalModelID: cur.ModelID,
			UpstreamModelID:  upstream,
			Modality:         cur.Modality,
			VerifiedStatus:   strings.TrimSpace(body.VerifiedStatus),
		}); bErr == nil {
			boundResult = &b
		}
	}

	created, _ := LoadModelPrice(ctx, db, s.cfg.Root, cur.ModelID, cur.Modality)
	out := map[string]any{"success": true, "model": created}
	if boundResult != nil {
		out["binding"] = boundResult
	}
	return adminResult{body: out}
}

func (s adminService) deleteModelPrice(ctx context.Context, rawModelID string) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	modelID, _ := StripCloudRoutePrefix(rawModelID)
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": "模型 ID 不能为空"}}
	}

	var storedID, storedSource string
	err = db.QueryRowContext(ctx, `SELECT "modelId", COALESCE("source", 'system') FROM "ModelPrice" WHERE lower("modelId") = lower(?)`, modelID).Scan(&storedID, &storedSource)
	if err != nil {
		return adminResult{code: apperrors.NotFound, body: map[string]any{"success": false, "error": "未找到该模型目录记录"}}
	}

	_, catalogByID, _ := LoadCatalog(s.cfg.Root)
	_, isBuiltInSeed := catalogByID[strings.ToLower(storedID)]

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "开启事务失败"}}
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM "ChannelModelBinding" WHERE lower("canonicalModelId") = lower(?)`, storedID); err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "解绑关联渠道失败"}}
	}

	archivedFallback := false
	if isBuiltInSeed && strings.ToLower(storedSource) == "system" {
		// 内置系统目录模型在重启后会幂等检查；将其解绑并归档停用即可确保前台彻底下线且不重复复活。
		archivedFallback = true
		if _, err := tx.ExecContext(ctx, `
			UPDATE "ModelPrice"
			SET "archived" = 1, "enabled" = 0, "updatedAt" = ?
			WHERE lower("modelId") = lower(?)
		`, nowTS(), storedID); err != nil {
			return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "归档模型失败"}}
		}
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM "ModelPrice" WHERE lower("modelId") = lower(?)`, storedID); err != nil {
			return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "删除模型失败"}}
		}
	}
	if err := tx.Commit(); err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "提交删除事务失败"}}
	}
	return adminResult{body: map[string]any{"success": true, "deletedModelId": storedID, "archivedInsteadOfDeleted": archivedFallback}}
}

type adminImportModelItem struct {
	ModelID         string `json:"modelId"`
	Name            string `json:"name"`
	Vendor          string `json:"vendor"`
	Modality        string `json:"modality"`
	Billing         string `json:"billing"`
	Unit            string `json:"unit"`
	Description     string `json:"description"`
	Badge           string `json:"badge"`
	UpstreamModelID string `json:"upstreamModelId"`
	VerifiedStatus  string `json:"verifiedStatus"`
}

type adminImportModelsInput struct {
	ChannelID   string                 `json:"channelId"`
	BindChannel bool                   `json:"bindChannel"`
	Models      []adminImportModelItem `json:"models"`
}

func (s adminService) importChannelModels(ctx context.Context, body adminImportModelsInput) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	if len(body.Models) == 0 {
		return adminResult{code: apperrors.InvalidInput, body: map[string]any{"success": false, "error": "请至少选择一个要导入的模型"}}
	}

	presets := ComflyPresetByID()
	ts := nowTS()
	createdCount := 0
	skippedCount := 0
	boundCount := 0

	for _, item := range body.Models {
		modelID, _ := StripCloudRoutePrefix(item.ModelID)
		modelID = strings.TrimSpace(modelID)
		if modelID == "" {
			continue
		}
		if catalogclient.IsRetiredModel(modelID) || catalogclient.IsRetiredModel(item.UpstreamModelID) {
			skippedCount++
			continue
		}
		mod := NormalizeModality(item.Modality)
		if mod == "" {
			mod = InferModalityByModel(modelID, "multimodal")
		}
		def := DefaultPriceForModel(modelID, mod)
		if p, ok := presets[strings.ToLower(modelID)]; ok {
			if p.Name != "" {
				def.Name = p.Name
			}
			if p.Vendor != "" {
				def.Vendor = p.Vendor
			}
			if p.Description != "" {
				def.Description = p.Description
			}
			if p.Badge != "" {
				def.Badge = p.Badge
			}
			if p.InMicros > 0 {
				def.OfficialCostMicros = p.InMicros
			}
			if p.OutMicros > 0 {
				def.OfficialCostOutMicros = p.OutMicros
			}
			if p.UnitMicros > 0 && def.Billing == "unit" {
				def.OfficialCostMicros = p.UnitMicros
			}
			if p.UnitPoints > 0 {
				def.PriceMicros = p.UnitPoints * relaydomain.MicrosPerPoint
			}
			if p.InPoints > 0 {
				def.PriceInMicros = p.InPoints * relaydomain.MicrosPerPoint
			}
			if p.OutPoints > 0 {
				def.PriceOutMicros = p.OutPoints * relaydomain.MicrosPerPoint
			}
		}
		if name := strings.TrimSpace(item.Name); name != "" {
			def.Name = name
		}
		if strings.TrimSpace(def.Name) == "" {
			def.Name = modelID
		}
		def.Vendor = InferVendorByModel(modelID, strings.TrimSpace(item.Vendor))
		if desc := strings.TrimSpace(item.Description); desc != "" {
			def.Description = desc
		}
		if badge := strings.TrimSpace(item.Badge); badge != "" {
			def.Badge = badge
		}
		if item.Billing == "unit" || item.Billing == "token" {
			def.Billing = item.Billing
		}
		if strings.TrimSpace(item.Unit) != "" {
			def.Unit = strings.TrimSpace(item.Unit)
		}

		res, insErr := db.ExecContext(ctx, `
			INSERT OR IGNORE INTO "ModelPrice" (
				"modelId", "name", "vendor", "modality", "billing", "unit", "officialCostCurrency",
				"officialCostMicros", "officialCostOutMicros", "priceMicros", "priceInMicros", "priceOutMicros",
				"description", "badge", "archived", "source", "enabled", "updatedAt"
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 'channel_import', 1, ?)
		`, modelID, def.Name, def.Vendor, mod, def.Billing, def.Unit, def.OfficialCostCurrency,
			def.OfficialCostMicros, def.OfficialCostOutMicros, def.PriceMicros, def.PriceInMicros, def.PriceOutMicros,
			def.Description, def.Badge, ts)
		if insErr != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			createdCount++
		} else {
			skippedCount++
			// 若原本归档，重新导入激活使其回到在售广场
			_, _ = db.ExecContext(ctx, `
				UPDATE "ModelPrice" SET "archived" = 0, "enabled" = 1, "updatedAt" = ?
				WHERE lower("modelId") = lower(?) AND "archived" = 1
			`, ts, modelID)
		}

		if body.BindChannel && strings.TrimSpace(body.ChannelID) != "" {
			upstream := strings.TrimSpace(item.UpstreamModelID)
			if upstream == "" {
				upstream = modelID
			}
			verified := strings.TrimSpace(item.VerifiedStatus)
			if verified == "" {
				verified = "unverified"
			}
			if _, bErr := UpsertChannelBinding(ctx, db, s.cfg.Root, strings.TrimSpace(body.ChannelID), UpsertBindingInput{
				CanonicalModelID: modelID,
				UpstreamModelID:  upstream,
				Modality:         mod,
				VerifiedStatus:   verified,
			}); bErr == nil {
				boundCount++
			}
		}
	}

	return adminResult{body: map[string]any{
		"success":      true,
		"createdCount": createdCount,
		"skippedCount": skippedCount,
		"boundCount":   boundCount,
	}}
}
