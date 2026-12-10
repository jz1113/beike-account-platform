package relay

import (
	"beike.local/cloud/src/backend/internal/auth"
	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// AdminChannelsList 列出全部算力渠道及脱敏 Key 信息。
func AdminChannelsList(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeAdminReply(w, http.StatusOK, service.channels(r.Context()))
	})
}

// AdminChannelCreate 新增算力渠道。
func AdminChannelCreate(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in UpsertChannelInput
		if err := decodeJSON(r, &in); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeAdminReply(w, http.StatusCreated, service.createChannel(r.Context(), in))
	})
}

// AdminChannelUpdate 编辑指定算力渠道。
func AdminChannelUpdate(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		var in UpsertChannelInput
		if err := decodeJSON(r, &in); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeAdminReply(w, http.StatusOK, service.updateChannel(r.Context(), id, in))
	})
}

// AdminChannelDelete 删除算力渠道及关联绑定。
func AdminChannelDelete(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		writeAdminReply(w, http.StatusOK, service.deleteChannel(r.Context(), id))
	})
}

// AdminChannelRecharge 为指定渠道记录上游额度充值。
func AdminChannelRecharge(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		var body adminRechargeInput
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeAdminReply(w, http.StatusOK, service.rechargeChannel(r.Context(), id, body))
	})
}

// AdminChannelBindingUpsert 添加或更新渠道的三维（模态 × 模型）绑定。
func AdminChannelBindingUpsert(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		channelID := strings.TrimSpace(r.PathValue("id"))
		var in UpsertBindingInput
		if err := decodeJSON(r, &in); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeAdminReply(w, http.StatusOK, service.upsertBinding(r.Context(), channelID, in))
	})
}

// AdminChannelBindingVerify 对单个绑定发起真实探活验证。
func AdminChannelBindingVerify(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		channelID := strings.TrimSpace(r.PathValue("id"))
		bindingID := strings.TrimSpace(r.PathValue("bindingId"))
		writeAdminReply(w, http.StatusOK, service.verifyBinding(r.Context(), channelID, bindingID))
	})
}

// AdminChannelVerifyAll 批量探活指定渠道下所有启用中的绑定。
func AdminChannelVerifyAll(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		channelID := strings.TrimSpace(r.PathValue("id"))
		writeAdminReply(w, http.StatusOK, service.verifyChannel(r.Context(), channelID))
	})
}

// AdminChannelSyncBalance 从上游额度接口实时同步指定渠道剩余余额（或执行不落库探测）。
func AdminChannelSyncBalance(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		channelID := strings.TrimSpace(r.PathValue("id"))
		var probe ChannelBalanceProbeInput
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 256*1024))
			if err == nil && len(bytes.TrimSpace(raw)) > 0 {
				if err := json.Unmarshal(raw, &probe); err != nil {
					httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求参数格式不正确"})
					return
				}
			}
		}
		writeAdminReply(w, http.StatusOK, service.syncChannelBalance(r.Context(), channelID, probe))
	})
}

// AdminChannelsSyncAll 批量从上游额度接口同步所有已启用且绑定查额模式的渠道余额。
func AdminChannelsSyncAll(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeAdminReply(w, http.StatusOK, service.syncAllChannelBalances(r.Context()))
	})
}

// AdminChannelDiscoverModels 从算力渠道实时拉取上游可用模型并做分类整理（支持 _probe / dryRun 无副作用探测）。
func AdminChannelDiscoverModels(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		channelID := strings.TrimSpace(r.PathValue("id"))
		var probe ChannelDiscoveryProbeInput
		if r.Body != nil {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 256*1024))
			if err != nil {
				httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "读取请求体失败"})
				return
			}
			if len(bytes.TrimSpace(raw)) > 0 {
				if err := json.Unmarshal(raw, &probe); err != nil {
					httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求参数格式不正确"})
					return
				}
			}
		}
		writeAdminReply(w, http.StatusOK, service.discoverChannelModels(r.Context(), channelID, probe))
	})
}

// AdminKeysList 列出全部平台专属 Key 及绑定与余额明细。
func AdminKeysList(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeAdminReply(w, http.StatusOK, service.keys(r.Context()))
	})
}

// AdminKeyCreate 后台签发一把专属 Key，并仅在此次响应返回一次性明文。
func AdminKeyCreate(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var in CreatePlatformKeyInput
		if err := decodeJSON(r, &in); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeAdminReply(w, http.StatusCreated, service.createKey(r.Context(), in))
	})
}

// AdminKeyTopup 为已有 Key 直接追加积分与实收金额（推荐的日常续费方式）。
func AdminKeyTopup(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keyID := strings.TrimSpace(r.PathValue("id"))
		var body adminTopupInput
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeAdminReply(w, http.StatusOK, service.topupKey(r.Context(), keyID, body))
	})
}

// AdminKeyStatus 更新专属 Key 启停状态（active / disabled / revoked）。
func AdminKeyStatus(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keyID := strings.TrimSpace(r.PathValue("id"))
		var body struct {
			Status string `json:"status"`
		}
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		nextStatus := strings.ToLower(strings.TrimSpace(body.Status))
		if nextStatus != "active" && nextStatus != "disabled" && nextStatus != "revoked" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "状态仅支持 active | disabled | revoked"})
			return
		}
		writeAdminReply(w, http.StatusOK, service.setKeyStatus(r.Context(), keyID, nextStatus))
	})
}

// AdminKeyReplaceAndMigrate 后台原子作废旧 Key 并把剩余余额及待履约金额转入新 Key。
func AdminKeyReplaceAndMigrate(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		keyID := strings.TrimSpace(r.PathValue("id"))
		var body adminReplaceInput
		_ = decodeJSON(r, &body)
		writeAdminReply(w, http.StatusOK, service.replaceKey(r.Context(), keyID, body))
	})
}

// AdminKeyDelete 物理删除已吊销且无在途预扣的专属算力卡密。
func AdminKeyDelete(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keyID := strings.TrimSpace(r.PathValue("id"))
		res := service.deleteKey(r.Context(), keyID)
		if res.code == "" {
			slog.InfoContext(r.Context(), "已删除已吊销算力卡密", "keyId", keyID, "actor", auth.AdminActor(r.Context()))
		}
		writeAdminReply(w, http.StatusOK, res)
	})
}

// AdminUsersList 返回全站用户统计与列表（含绑定 Key、剩余积分、累计消耗、活跃分层）。
func AdminUsersList(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeAdminReply(w, http.StatusOK, service.users(r.Context()))
	})
}

// AdminUserStatus 停用或恢复指定用户账号。
func AdminUserStatus(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.PathValue("id"))
		var body struct {
			Status string `json:"status"`
		}
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		next := strings.ToLower(strings.TrimSpace(body.Status))
		if next != "active" && next != "disabled" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "状态仅支持 active | disabled"})
			return
		}
		writeAdminReply(w, http.StatusOK, service.setUserStatus(r.Context(), userID, next))
	})
}

// AdminUserUnlock 清除指定用户的登录失败锁定状态。
func AdminUserUnlock(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.PathValue("id"))
		writeAdminReply(w, http.StatusOK, service.unlockUserLogin(r.Context(), userID))
	})
}

// AdminUserPasswordReset 管理员直接重置指定用户的登录密码并解除登录限制。
func AdminUserPasswordReset(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.PathValue("id"))
		var body struct {
			Password string `json:"password"`
		}
		if err := decodeJSON(r, &body); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		writeAdminReply(w, http.StatusOK, service.resetUserPassword(r.Context(), userID, body.Password))
	})
}

// AdminLogsList 分页检索调用日志（仅保留脱敏调用统计元数据：时间、渠道分组、令牌、模型、接口、Token、用户、积分、IP、耗时与在途预扣）。
func AdminLogsList(cfg config.Config) http.Handler {
	service := adminService{cfg: cfg}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit := 80
		if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 && v <= 500 {
			limit = v
		}
		offset := 0
		if v, err := strconv.Atoi(q.Get("offset")); err == nil && v >= 0 {
			offset = v
		}
		filter := adminLogsFilter{
			Limit:     limit,
			Offset:    offset,
			Model:     strings.TrimSpace(q.Get("model")),
			ChannelID: strings.TrimSpace(q.Get("channelId")),
			Status:    strings.TrimSpace(q.Get("status")),
			Source:    strings.TrimSpace(q.Get("source")),
			UserID:    strings.TrimSpace(q.Get("userId")),
			TokenName: strings.TrimSpace(q.Get("tokenName")),
			StartAt:   strings.TrimSpace(q.Get("startAt")),
			EndAt:     strings.TrimSpace(q.Get("endAt")),
		}
		writeAdminReply(w, http.StatusOK, service.logs(r.Context(), filter))
	})
}

// AdminReservationRefund 管理员手动退回卡死或超时的预扣冻结订单。
func AdminReservationRefund(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resID := strings.TrimSpace(r.PathValue("id"))
		if err := AdminRefundReservation(r.Context(), cfg, resID); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": err.Error()})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "message": "已退回冻结积分至原专属 Key"})
	})
}

var evidenceNumber = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{1,95}$`)

func AdminReservationReconcile(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor := auth.AdminActor(r.Context())
		if actor == "" {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]any{"success": false, "error": "需要管理员会话"})
			return
		}
		var in struct {
			Outcome          string  `json:"outcome"`
			EvidenceSource   string  `json:"evidenceSource"`
			EvidenceID       string  `json:"evidenceId"`
			ActualUnits      float64 `json:"actualUnits"`
			PromptTokens     int64   `json:"promptTokens"`
			CompletionTokens int64   `json:"completionTokens"`
		}
		id := strings.TrimSpace(r.PathValue("id"))
		if err := decodeJSON(r, &in); err != nil || id == "" ||
			(in.Outcome != "success" && in.Outcome != "failure") ||
			(in.EvidenceSource != "provider_invoice" && in.EvidenceSource != "provider_receipt") ||
			in.ActualUnits < 0 || in.PromptTokens < 0 || in.CompletionTokens < 0 ||
			!evidenceNumber.MatchString(in.EvidenceID) || in.EvidenceID == id || strings.HasPrefix(strings.ToLower(in.EvidenceID), "sk-") {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请提供供应商账单或正式回执的公开编号，以及核实后的结论"})
			return
		}
		ref := in.EvidenceSource + ":" + in.EvidenceID
		if err := ReconcileAwaitingSettlementUsage(r.Context(), cfg, id, in.Outcome, ref, actor, in.ActualUnits, in.PromptTokens, in.CompletionTokens); err != nil {
			httpx.WriteJSON(w, http.StatusConflict, map[string]any{"success": false, "error": err.Error()})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "message": "已登记核对结论并处理原预扣"})
	})
}

func writeAdminReply(w http.ResponseWriter, successStatus int, result adminResult) {
	status := successStatus
	switch result.code {
	case apperrors.InvalidInput:
		status = http.StatusBadRequest
	case apperrors.NotFound:
		status = http.StatusNotFound
	case apperrors.Upstream:
		status = http.StatusBadGateway
	case apperrors.Internal:
		status = http.StatusInternalServerError
	}
	httpx.WriteJSON(w, status, result.body)
}
