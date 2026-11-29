package relay

import (
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(dst); err != nil {
		return errors.New("请求体 JSON 格式错误")
	}
	return nil
}

// UserAccount 返回当前登录用户的专属 Key 绑定状态、余额及近期流水（挂载在 protect 中间件下）。
func UserAccount(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := httpx.UserIDFrom(r.Context())
		if userID == "" {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "请先登录账号后再查看平台算力账户"})
			return
		}
		status, body := readUserAccount(r.Context(), cfg, userID)
		httpx.WriteJSON(w, status, body)
	})
}

func readUserAccount(ctx context.Context, cfg config.Config, userID string) (int, map[string]any) {
	store, err := openRelayStore(cfg)
	if err != nil {
		return http.StatusInternalServerError, map[string]any{"success": false, "error": "读取数据库失败"}
	}
	defer store.close()

	activeKeyID, err := store.activeAccountKey(ctx, userID)
	if err != nil {
		return http.StatusNotFound, map[string]any{"success": false, "error": "未找到登录用户信息"}
	}

	var keyInfo *PlatformKeyRecord
	if activeKeyID != "" {
		if rec, kErr := store.platformKeyByID(ctx, activeKeyID); kErr == nil {
			keyInfo = &rec
		}
	}

	type usageRow struct {
		ID           string  `json:"id"`
		Model        string  `json:"model"`
		Modality     string  `json:"modality"`
		Points       float64 `json:"points"`
		PointsMicros int64   `json:"pointsMicros"`
		Status       string  `json:"status"`
		CreatedAt    string  `json:"createdAt"`
	}
	logs := []usageRow{}
	rows, _ := store.recentAccountUsage(ctx, userID)
	for _, row := range rows {
		logs = append(logs, usageRow{ID: row.ID, Model: row.Model, Modality: row.Modality,
			PointsMicros: row.PointsMicros, Points: float64(row.PointsMicros) / float64(relaydomain.MicrosPerPoint), Status: row.Status, CreatedAt: row.CreatedAt})
	}

	isEnterpriseAccount := strings.HasPrefix(userID, "ent_u_")
	canReplace := true
	if isEnterpriseAccount || (keyInfo != nil && (keyInfo.MicrosAvailable > 0 || keyInfo.MicrosReserved > 0) && keyInfo.Status == "active") {
		canReplace = false
	}
	return http.StatusOK, map[string]any{
		"success":        true,
		"enterpriseMode": cfg.Enterprise != nil && isEnterpriseAccount,
		"hasActiveKey":   keyInfo != nil,
		"activeKey":      keyInfo,
		"canReplaceKey":  canReplace,
		"recentLogs":     logs,
	}
}

// UserBindKey 允许已登录 C 端用户绑定平台专属 Key，并强制执行有余量/在途任务时防乱换保护；企业配额账号不可自主绑定卡密。
func UserBindKey(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := httpx.UserIDFrom(r.Context())
		if cfg.Enterprise != nil && strings.HasPrefix(userID, "ent_u_") {
			httpx.WriteJSON(w, http.StatusForbidden, map[string]any{
				"success": false,
				"error":   "企业内部算力配额由内容管理平台统一分配，不支持自主绑定卡密；如需使用个人测试 Key 请在「设置 → API 接入」中本地配置",
			})
			return
		}
		if userID == "" {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "请先登录账号后再绑定专属 Key"})
			return
		}
		var body struct {
			Key string `json:"key"`
		}
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		status, result := bindUserAccountKey(r.Context(), cfg, userID, body.Key)
		httpx.WriteJSON(w, status, result)
	})
}

func bindUserAccountKey(ctx context.Context, cfg config.Config, userID, key string) (int, map[string]any) {
	store, err := openRelayStore(cfg)
	if err != nil {
		return http.StatusInternalServerError, map[string]any{"success": false, "error": "读取数据库失败"}
	}
	defer store.close()

	email, err := store.accountEmail(ctx, userID)
	if errors.Is(err, errRelayNoRows) {
		return http.StatusNotFound, map[string]any{"success": false, "error": "当前用户不存在"}
	}
	if err != nil {
		return http.StatusInternalServerError, map[string]any{"success": false, "error": "读取用户信息失败"}
	}

	rec, err := store.bindUserKey(ctx, userID, email, key)
	if err != nil {
		if errors.Is(err, ErrKeyHasRemainingOrReserved) {
			return http.StatusConflict, map[string]any{
				"success": false,
				"code":    "KEY_HAS_BALANCE_OR_ACTIVE_RESERVATION",
				"error":   err.Error(),
			}
		}
		return http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()}
	}
	return http.StatusOK, map[string]any{
		"success":   true,
		"activeKey": rec,
	}
}

// UserCatalogItem 描述面向创作端公开展示的「云图」可用模型元数据与积分单价（严格脱敏，不含上游渠道名称/地址/密钥）。
type UserCatalogItem struct {
	ModelID        string   `json:"modelId"`
	Name           string   `json:"name"`
	Vendor         string   `json:"vendor"`
	Modality       string   `json:"modality"`
	Adapter        string   `json:"adapter"`
	IsThinking     bool     `json:"isThinking"`
	Billing        string   `json:"billing"`
	Unit           string   `json:"unit"`
	Points         float64  `json:"points"`
	PriceInPoints  float64  `json:"priceInPoints"`
	PriceOutPoints float64  `json:"priceOutPoints"`
	Protocols      []string `json:"protocols"`
	Description    string   `json:"description,omitempty"`
	Badge          string   `json:"badge,omitempty"`
}

func modalitySortRank(modality string) int {
	switch modality {
	case "multimodal":
		return 0
	case "image":
		return 1
	case "video":
		return 2
	case "voice":
		return 3
	default:
		return 9
	}
}

// UserCatalog 返回前端「云图」渠道可用的脱敏模型目录与参考积分定价。
func UserCatalog(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		store, err := openRelayStore(cfg)
		if err != nil {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{
				"success":       true,
				"pointsPerYuan": relaydomain.DefaultPointsPerYuan,
				"items":         []UserCatalogItem{},
			})
			return
		}
		defer store.close()

		pointsPerYuan, items, err := store.userCatalog(r.Context(), cfg.Root, cfg.Enterprise != nil)
		if err != nil {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{
				"success":       true,
				"pointsPerYuan": relaydomain.DefaultPointsPerYuan,
				"items":         []UserCatalogItem{},
			})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"success":       true,
			"pointsPerYuan": pointsPerYuan,
			"items":         items,
		})
	})
}
