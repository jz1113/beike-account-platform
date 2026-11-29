package delivery

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

type deliverPayload struct {
	TargetProject  string   `json:"targetProject"`
	IdempotencyKey string   `json:"idempotencyKey"`
	WorkOrderID    string   `json:"workOrderId"`
	Title          string   `json:"title"`
	BodyText       string   `json:"bodyText"`
	SkuID          string   `json:"skuId"`
	ProductName    string   `json:"productName"`
	ProductURL     string   `json:"productUrl"`
	Category       string   `json:"category"`
	Channel        string   `json:"channel"`
	BookID         string   `json:"bookId"`
	Tags           string   `json:"tags"`
	DurationSec    int      `json:"durationSec"`
	AspectRatio    string   `json:"aspectRatio"`
	MediaURLs      []string `json:"mediaUrls"`
}

// Targets 返回当前企业用户在 AIGC 管理平台中可投递的项目列表及美团小说书目候选。
func Targets(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ent := authorizeDelivery(w, r, cfg, true)
		if ent == nil {
			return
		}
		keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
		view, err := cfg.Enterprise.ListDeliveryTargets(r.Context(), ent.AIGCUserID, keyword)
		if err != nil {
			httpx.WriteJSON(w, http.StatusBadGateway, map[string]any{
				"success": false,
				"error":   "读取可投递项目失败: " + err.Error(),
			})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success":    true,
			"targets":    view.Targets,
			"novelBooks": view.NovelBooks,
		})
	})
}

// Deliver 将云图创作的图片或视频直接零拷贝投递到企业 AIGC 内容管理平台的对应业务项目中。
func Deliver(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ent := authorizeDelivery(w, r, cfg, true)
		if ent == nil {
			return
		}
		defer r.Body.Close()
		var body deliverPayload
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   "投递参数 JSON 格式无效",
			})
			return
		}
		result, err := submitDelivery(r.Context(), cfg, ent, body)
		if err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   err.Error(),
			})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"result":  result,
		})
	})
}

// WorkOrders 返回当前企业用户可访问的创作空间工单。
func WorkOrders(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ent := authorizeDelivery(w, r, cfg, true)
		if ent == nil {
			return
		}
		items := []config.WorkspaceWorkOrderItem{}
		if bridge, ok := cfg.Enterprise.(config.EnterpriseWorkOrderBridge); ok {
			targetProject := strings.TrimSpace(r.URL.Query().Get("targetProject"))
			orders, err := bridge.ListWorkspaceWorkOrders(r.Context(), ent.AIGCUserID, targetProject)
			if err != nil {
				writeDeliveryError(w, http.StatusBadGateway, "读取工单失败: "+err.Error())
				return
			}
			if orders != nil {
				items = orders
			}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success":    true,
			"workOrders": items,
			"items":      items,
		})
	})
}

type deliverBatchPayload struct {
	TargetProject  string           `json:"targetProject"`
	IdempotencyKey string           `json:"idempotencyKey"`
	WorkOrderID    string           `json:"workOrderId"`
	Items          []deliverPayload `json:"items"`
}

type deliverBatchItemResult struct {
	Index   int                           `json:"index"`
	Success bool                          `json:"success"`
	Error   string                        `json:"error"`
	Result  *config.ProjectDeliveryResult `json:"result"`
}

// DeliverBatch 按请求顺序投递各项并汇总每项结果。
func DeliverBatch(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ent := authorizeDelivery(w, r, cfg, false)
		if ent == nil {
			return
		}
		defer r.Body.Close()
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
		var body deliverBatchPayload
		if err := decoder.Decode(&body); err != nil || decoder.Decode(&struct{}{}) != io.EOF || body.Items == nil {
			writeDeliveryError(w, http.StatusBadRequest, "批量投递参数 JSON 格式无效或缺少 items 数组")
			return
		}
		if len(body.Items) > 50 {
			writeDeliveryError(w, http.StatusBadRequest, "单批最多支持投递 50 条")
			return
		}
		batchKey := strings.TrimSpace(body.IdempotencyKey)
		results := make([]deliverBatchItemResult, len(body.Items))
		succeeded := 0
		for i, item := range body.Items {
			results[i].Index = i
			item.TargetProject = cmp.Or(strings.TrimSpace(item.TargetProject), strings.TrimSpace(body.TargetProject))
			if item.TargetProject == "" {
				results[i].Error = "请选择待投递的目标项目"
				continue
			}
			item.WorkOrderID = cmp.Or(strings.TrimSpace(item.WorkOrderID), strings.TrimSpace(body.WorkOrderID))
			if strings.TrimSpace(item.IdempotencyKey) == "" && batchKey != "" {
				item.IdempotencyKey = batchKey + "#" + strconv.Itoa(i)
			}
			result, err := submitDelivery(r.Context(), cfg, ent, item)
			if err != nil {
				results[i].Error = err.Error()
				continue
			}
			results[i].Success = true
			results[i].Result = &result
			succeeded++
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success":   true,
			"results":   results,
			"succeeded": succeeded,
			"failed":    len(results) - succeeded,
		})
	})
}

func authorizeDelivery(w http.ResponseWriter, r *http.Request, cfg config.Config, requireManage bool) *config.EnterpriseIdentity {
	if cfg.Enterprise == nil {
		writeDeliveryError(w, http.StatusNotImplemented, "当前为独立运行模式，未连接企业内容管理平台")
		return nil
	}
	ent, err := cfg.Enterprise.AuthenticateRequest(r.Context(), r)
	if err != nil || ent == nil || !ent.YuntuEnabled {
		writeDeliveryError(w, http.StatusUnauthorized, "请先登录内部账号并确认已开通创作空间权限")
		return nil
	}
	if ent.AccountType == "c_user" || (requireManage && !ent.CanAccessManage) {
		writeDeliveryError(w, http.StatusForbidden, "当前公众创作者账号无权访问企业项目投递接口")
		return nil
	}
	return ent
}

func writeDeliveryError(w http.ResponseWriter, status int, message string) {
	httpx.WriteJSON(w, status, map[string]any{
		"success": false,
		"error":   message,
	})
}

func submitDelivery(ctx context.Context, cfg config.Config, ent *config.EnterpriseIdentity, body deliverPayload) (config.ProjectDeliveryResult, error) {
	items, err := ResolveMediaItems(ctx, cfg, ent.WorkspaceID, body.MediaURLs)
	if err != nil {
		return config.ProjectDeliveryResult{}, err
	}
	if len(items) == 0 {
		return config.ProjectDeliveryResult{}, errors.New("请至少选择一张图片或一段视频后再投递")
	}
	return cfg.Enterprise.DeliverToProject(ctx, ent.AIGCUserID, config.ProjectDeliveryInput{
		TargetProject:  strings.TrimSpace(body.TargetProject),
		IdempotencyKey: strings.TrimSpace(body.IdempotencyKey),
		WorkOrderID:    strings.TrimSpace(body.WorkOrderID),
		Title:          strings.TrimSpace(body.Title),
		BodyText:       strings.TrimSpace(body.BodyText),
		SkuID:          strings.TrimSpace(body.SkuID),
		ProductName:    strings.TrimSpace(body.ProductName),
		ProductURL:     strings.TrimSpace(body.ProductURL),
		Category:       strings.TrimSpace(body.Category),
		Channel:        strings.TrimSpace(body.Channel),
		BookID:         strings.TrimSpace(body.BookID),
		Tags:           strings.TrimSpace(body.Tags),
		DurationSec:    body.DurationSec,
		AspectRatio:    strings.TrimSpace(body.AspectRatio),
		MediaItems:     items,
	})
}
