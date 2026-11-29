package relay

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

func redeemJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	body := http.MaxBytesReader(w, r.Body, 8<<10)
	defer body.Close()
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(dst); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeRedeemError(w, http.StatusBadRequest, "请求体 JSON 格式错误")
		return false
	}
	return true
}

func writeRedeemError(w http.ResponseWriter, status int, message string) {
	httpx.WriteJSON(w, status, map[string]any{"success": false, "error": message})
}

func writeRedeemInternalError(w http.ResponseWriter, err error) {
	slog.Error("卡密操作失败", "error", err)
	writeRedeemError(w, http.StatusInternalServerError, "卡密服务暂不可用，请稍后再试")
}

// AdminRedeemBatchesList 返回卡密批次汇总。
func AdminRedeemBatchesList(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		store, err := openRelayStore(cfg)
		if err != nil {
			writeRedeemInternalError(w, err)
			return
		}
		defer store.close()
		batches, err := store.listRedeemBatches(r.Context())
		if err != nil {
			writeRedeemInternalError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "batches": batches})
	})
}

// AdminRedeemBatchCreate 签发卡密，明文只随本次响应返回。
func AdminRedeemBatchCreate(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var in redeemBatchInput
		if !redeemJSON(w, r, &in) {
			return
		}
		batch, micros, err := newRedeemBatch(in, auth.AdminActor(r.Context()))
		if errors.Is(err, errInvalidRedeemBatch) || errors.Is(err, errInvalidRedeemExpiry) {
			writeRedeemError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err != nil {
			writeRedeemInternalError(w, err)
			return
		}
		store, err := openRelayStore(cfg)
		if err != nil {
			writeRedeemInternalError(w, err)
			return
		}
		defer store.close()
		codes, err := store.createRedeemBatch(r.Context(), batch, micros)
		if err != nil {
			writeRedeemInternalError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, map[string]any{"success": true, "batch": batch, "codes": codes})
	})
}

// AdminRedeemBatchStatus 启用或停用整个批次。
func AdminRedeemBatchStatus(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Status string `json:"status"`
		}
		if !redeemJSON(w, r, &in) {
			return
		}
		if in.Status != "active" && in.Status != "disabled" {
			writeRedeemError(w, http.StatusBadRequest, "批次状态必须为 active 或 disabled")
			return
		}
		store, err := openRelayStore(cfg)
		if err != nil {
			writeRedeemInternalError(w, err)
			return
		}
		defer store.close()
		batch, err := store.setRedeemBatchStatus(r.Context(), r.PathValue("id"), in.Status)
		if errors.Is(err, errRelayNoRows) {
			writeRedeemError(w, http.StatusNotFound, "卡密批次不存在")
			return
		}
		if err != nil {
			writeRedeemInternalError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "batch": batch})
	})
}

// AdminRedeemBatchDelete 删除批次并保留已核销记录。
func AdminRedeemBatchDelete(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		store, err := openRelayStore(cfg)
		if err != nil {
			writeRedeemInternalError(w, err)
			return
		}
		defer store.close()
		id := r.PathValue("id")
		err = store.deleteRedeemBatch(r.Context(), id)
		if errors.Is(err, errRelayNoRows) {
			writeRedeemError(w, http.StatusNotFound, "卡密批次不存在")
			return
		}
		if err != nil {
			writeRedeemInternalError(w, err)
			return
		}
		slog.InfoContext(r.Context(), "已删除卡密批次", "batchId", id, "actor", auth.AdminActor(r.Context()))
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
	})
}

// UserRedeemCode 允许独立账号和企业 C 端账号兑换一次性卡密。
func UserRedeemCode(cfg config.Config) http.Handler {
	limiter := redeemFailureLimiter{attempts: make(map[string]*redeemAttemptWindow)}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		userID := httpx.UserIDFrom(ctx)
		if userID == "" {
			writeRedeemError(w, http.StatusUnauthorized, "请先登录账号后再兑换卡密")
			return
		}
		accountType := httpx.EnterpriseAccountType(ctx)
		_, enterpriseIdentity := httpx.EnterpriseAdmin(ctx)
		if accountType != "c_user" && (enterpriseIdentity || strings.HasPrefix(userID, "ent_u_")) {
			writeRedeemError(w, http.StatusForbidden, "当前账号类型不支持兑换卡密")
			return
		}

		finish, retry := limiter.start(userID, auth.ClientIP(r), time.Now())
		if retry > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int((retry+time.Second-1)/time.Second)))
			writeRedeemError(w, http.StatusTooManyRequests, "兑换尝试次数过多，请稍后再试")
			return
		}
		failed := false
		defer func() { finish(failed) }()
		var in struct {
			Code string `json:"code"`
		}
		if !redeemJSON(w, r, &in) {
			failed = true
			return
		}
		receipt, err := redeemCode(ctx, cfg, userID, strings.TrimSpace(in.Code))
		switch {
		case errors.Is(err, errRedeemUnavailable):
			failed = true
			writeRedeemError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, errRedeemKeyInactive):
			writeRedeemError(w, http.StatusConflict, err.Error())
		case errors.Is(err, errRelayNoRows):
			writeRedeemError(w, http.StatusForbidden, "当前账号不可兑换卡密")
		case err != nil:
			writeRedeemInternalError(w, err)
		default:
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "points": receipt.Points, "activeKey": receipt.ActiveKey})
		}
	})
}

const (
	redeemAttemptTTL = 10 * time.Minute
	redeemUserLimit  = 5
	redeemIPLimit    = 30
)

type redeemAttemptWindow struct {
	until    time.Time
	attempts int
}

type redeemFailureLimiter struct {
	mu        sync.Mutex
	attempts  map[string]*redeemAttemptWindow
	nextSweep time.Time
}

func (l *redeemFailureLimiter) start(userID, ip string, now time.Time) (func(bool), time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.nextSweep) {
		for key, window := range l.attempts {
			if !now.Before(window.until) {
				delete(l.attempts, key)
			}
		}
		l.nextSweep = now.Add(redeemAttemptTTL)
	}

	keys := [2]string{"user:" + userID, "ip:" + ip}
	limits := [2]int{redeemUserLimit, redeemIPLimit}
	var retry time.Duration
	for i, key := range keys {
		if window := l.attempts[key]; window != nil && window.attempts >= limits[i] {
			retry = max(retry, window.until.Sub(now))
		}
	}
	if retry > 0 {
		return nil, retry
	}

	// 先占用额度，防止并发请求越过失败次数上限；成功及服务端错误归还额度。
	var windows [2]*redeemAttemptWindow
	for i, key := range keys {
		window := l.attempts[key]
		if window == nil || !now.Before(window.until) {
			window = &redeemAttemptWindow{until: now.Add(redeemAttemptTTL)}
			l.attempts[key] = window
		}
		window.attempts++
		windows[i] = window
	}
	return func(failed bool) {
		if failed {
			return
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		for i, window := range windows {
			window.attempts--
			if window.attempts == 0 && l.attempts[keys[i]] == window {
				delete(l.attempts, keys[i])
			}
		}
	}, 0
}
