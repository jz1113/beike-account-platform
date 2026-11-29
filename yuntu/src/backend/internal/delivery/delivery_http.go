package delivery

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

type deliverPayload struct {
	TargetProject string   `json:"targetProject"`
	Title         string   `json:"title"`
	BodyText      string   `json:"bodyText"`
	SkuID         string   `json:"skuId"`
	ProductName   string   `json:"productName"`
	ProductURL    string   `json:"productUrl"`
	Category      string   `json:"category"`
	Channel       string   `json:"channel"`
	BookID        string   `json:"bookId"`
	Tags          string   `json:"tags"`
	DurationSec   int      `json:"durationSec"`
	AspectRatio   string   `json:"aspectRatio"`
	MediaURLs     []string `json:"mediaUrls"`
}

// Targets 返回当前企业用户在 AIGC 管理平台中可投递的项目列表及美团小说书目候选。
func Targets(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cfg.Enterprise == nil {
			httpx.WriteJSON(w, http.StatusNotImplemented, map[string]any{
				"success": false,
				"error":   "当前为独立运行模式，未连接企业内容管理平台",
			})
			return
		}
		ent, err := cfg.Enterprise.AuthenticateRequest(r.Context(), r)
		if err != nil || ent == nil || !ent.YuntuEnabled {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
				"success": false,
				"error":   "请先登录内部账号并确认已开通创作空间权限",
			})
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
		if cfg.Enterprise == nil {
			httpx.WriteJSON(w, http.StatusNotImplemented, map[string]any{
				"success": false,
				"error":   "当前为独立运行模式，未连接企业内容管理平台",
			})
			return
		}
		ent, err := cfg.Enterprise.AuthenticateRequest(r.Context(), r)
		if err != nil || ent == nil || !ent.YuntuEnabled {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{
				"success": false,
				"error":   "请先登录内部账号并确认已开通创作空间权限",
			})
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
		items, err := ResolveMediaItems(r.Context(), cfg, ent.WorkspaceID, body.MediaURLs)
		if err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   err.Error(),
			})
			return
		}
		if len(items) == 0 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
				"success": false,
				"error":   "请至少选择一张图片或一段视频后再投递",
			})
			return
		}
		result, err := cfg.Enterprise.DeliverToProject(r.Context(), ent.AIGCUserID, config.ProjectDeliveryInput{
			TargetProject: strings.TrimSpace(body.TargetProject),
			Title:         strings.TrimSpace(body.Title),
			BodyText:      strings.TrimSpace(body.BodyText),
			SkuID:         strings.TrimSpace(body.SkuID),
			ProductName:   strings.TrimSpace(body.ProductName),
			ProductURL:    strings.TrimSpace(body.ProductURL),
			Category:      strings.TrimSpace(body.Category),
			Channel:       strings.TrimSpace(body.Channel),
			BookID:        strings.TrimSpace(body.BookID),
			Tags:          strings.TrimSpace(body.Tags),
			DurationSec:   body.DurationSec,
			AspectRatio:   strings.TrimSpace(body.AspectRatio),
			MediaItems:    items,
		})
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
