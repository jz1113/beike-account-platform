package relay

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// AdminPricingGet 返回全局积分汇率配置与模型毛利评估矩阵。
func AdminPricingGet(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeAdminReply(w, http.StatusOK, service.pricing(r.Context()))
	})
}

// AdminPricingSettingUpdate 更新积分汇率、USD 汇率、最低毛利红线、调度策略及多渠道成本平均口径。
func AdminPricingSettingUpdate(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body adminPricingInput
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		if body.PointsPerYuan <= 0 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "pointsPerYuan 必须大于 0"})
			return
		}
		if body.USDToCNYRate <= 0 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "usdToCnyRate 必须大于 0"})
			return
		}
		if body.MinMarginBp < 0 || body.MinMarginBp > 9500 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "minMarginBp 需在 0 到 9500 之间"})
			return
		}
		strategy := "cost_first"
		if body.Strategy == "priority_first" {
			strategy = "priority_first"
		}
		writeAdminReply(w, http.StatusOK, service.updatePricing(r.Context(), body, strategy))
	})
}

// AdminPricingModelUpdate 更新单个模型的定价、分类元数据、归档或启停状态。
func AdminPricingModelUpdate(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		modelID := strings.TrimSpace(r.PathValue("modelId"))
		if modelID == "" || modelID == "_" {
			modelID = strings.TrimSpace(r.URL.Query().Get("modelId"))
		}
		var body adminModelPriceInput
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		if modelID == "" && strings.TrimSpace(body.ModelID) != "" {
			modelID = strings.TrimSpace(body.ModelID)
		}
		writeAdminReply(w, http.StatusOK, service.updateModelPrice(r.Context(), modelID, body))
	})
}

// AdminPricingModelCreate 在模型广场新增平台模型并可选立即绑定算力渠道。
func AdminPricingModelCreate(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body adminCreateModelInput
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeAdminReply(w, http.StatusCreated, service.createModelPrice(r.Context(), body))
	})
}

// AdminPricingModelDelete 删除模型广场条目并清理关联渠道绑定（内置模型转为归档停用）。
func AdminPricingModelDelete(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		modelID := strings.TrimSpace(r.PathValue("modelId"))
		if modelID == "" || modelID == "_" {
			modelID = strings.TrimSpace(r.URL.Query().Get("modelId"))
		}
		writeAdminReply(w, http.StatusOK, service.deleteModelPrice(r.Context(), modelID))
	})
}

// AdminPricingImport 从上游渠道发现清单批量导入模型到模型广场，并可选绑定渠道。
func AdminPricingImport(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body adminImportModelsInput
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeAdminReply(w, http.StatusOK, service.importChannelModels(r.Context(), body))
	})
}

// AdminPricingAutoRaise 按全站最低毛利率红线与加权均价口径，一键上调亏损或低毛利模型的售价（只升不降）。
func AdminPricingAutoRaise(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ModelIDs []string `json:"modelIds"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body)
		}
		targetSet := map[string]bool{}
		for _, id := range body.ModelIDs {
			if trimmed := strings.ToLower(strings.TrimSpace(id)); trimmed != "" {
				targetSet[trimmed] = true
			}
		}
		writeAdminReply(w, http.StatusOK, service.raisePrices(r.Context(), targetSet))
	})
}

// AdminOverview 返回管理后台经营与资金概览看板（含确认收入、人民币成本、真实毛利、待履约金额及告警事项）。
func AdminOverview(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rangeParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("range")))
		writeAdminReply(w, http.StatusOK, service.overview(r.Context(), rangeParam))
	})
}
