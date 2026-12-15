package server

import (
	"strings"
	"sync"
	"time"
)

// jdImageModelCircuitBreaker 为进程级生图模型健康熔断器：
// 当主力模型（如 gpt-image-2）遭遇大规模上游瘫痪（连续 3 次非安全/非配额故障）时，
// 自动熔断 5 分钟，后续并发 SKU 0 毫秒直切下一级容灾模型（seedream-v5.5 -> seedream-v5-flash），
// 冷却到期后放行单次半开探活请求，一旦成功立即恢复主力路由。
type jdImageModelCircuitBreaker struct {
	mu               sync.Mutex
	failureThreshold int
	cooldown         time.Duration
	nowFn            func() time.Time
	states           map[string]*jdModelCircuitState
}

type jdModelCircuitState struct {
	ConsecutiveFailures int       `json:"consecutiveFailures"`
	OpenUntil           time.Time `json:"openUntil,omitempty"`
	HalfOpenInFlight    bool      `json:"halfOpenInFlight"`
	LastError           string    `json:"lastError,omitempty"`
	UpdatedAt           time.Time `json:"updatedAt,omitempty"`
}

func newJdImageModelCircuitBreaker(threshold int, cooldown time.Duration) *jdImageModelCircuitBreaker {
	if threshold <= 0 {
		threshold = 3
	}
	if cooldown <= 0 {
		cooldown = 5 * time.Minute
	}
	return &jdImageModelCircuitBreaker{
		failureThreshold: threshold,
		cooldown:         cooldown,
		nowFn:            time.Now,
		states:           make(map[string]*jdModelCircuitState),
	}
}

// 全局京东四宫格生图模型熔断器（连续 3 次通道/5xx/超时故障熔断 5 分钟）
var jdGridModelBreaker = newJdImageModelCircuitBreaker(3, 5*time.Minute)

func normalizeCircuitModelKey(modelID string) string {
	return strings.ToLower(strings.TrimSpace(modelID))
}

// Allow 判断模型当前是否允许发起调用；返回 (允许调用, 是否半开探活, 剩余冷却时长)。
func (cb *jdImageModelCircuitBreaker) Allow(modelID string) (bool, bool, time.Duration) {
	key := normalizeCircuitModelKey(modelID)
	if cb == nil || key == "" {
		return true, false, 0
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	st, ok := cb.states[key]
	if !ok || st.OpenUntil.IsZero() {
		return true, false, 0
	}
	now := cb.nowFn()
	if now.Before(st.OpenUntil) {
		return false, false, st.OpenUntil.Sub(now)
	}
	// 冷却到期：仅放行 1 个半开探活请求，其余并发请求继续直接走备选模型避免雪崩
	if st.HalfOpenInFlight {
		return false, false, time.Second
	}
	st.HalfOpenInFlight = true
	st.UpdatedAt = now
	return true, true, 0
}

// RecordSuccess 记录模型调用成功：立即闭合熔断器并清零连续失败计数。
func (cb *jdImageModelCircuitBreaker) RecordSuccess(modelID string) {
	key := normalizeCircuitModelKey(modelID)
	if cb == nil || key == "" {
		return
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if st, ok := cb.states[key]; ok {
		st.ConsecutiveFailures = 0
		st.OpenUntil = time.Time{}
		st.HalfOpenInFlight = false
		st.LastError = ""
		st.UpdatedAt = cb.nowFn()
	}
}

// RecordOutageFailure 记录一次非内容安全、非额度耗尽类的上游瘫痪/5xx/超时故障；返回是否刚刚触发熔断打开。
func (cb *jdImageModelCircuitBreaker) RecordOutageFailure(modelID string, errMsg string) bool {
	key := normalizeCircuitModelKey(modelID)
	if cb == nil || key == "" {
		return false
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	now := cb.nowFn()
	st, ok := cb.states[key]
	if !ok {
		st = &jdModelCircuitState{}
		cb.states[key] = st
	}
	st.UpdatedAt = now
	st.LastError = strings.TrimSpace(errMsg)
	if st.HalfOpenInFlight {
		// 半开探活失败 -> 立即重开冷却窗口
		st.HalfOpenInFlight = false
		st.ConsecutiveFailures = cb.failureThreshold
		st.OpenUntil = now.Add(cb.cooldown)
		return true
	}
	st.ConsecutiveFailures++
	if st.ConsecutiveFailures >= cb.failureThreshold {
		st.OpenUntil = now.Add(cb.cooldown)
		return true
	}
	return false
}

// Reset 仅供单测或运维手动清空熔断状态。
func (cb *jdImageModelCircuitBreaker) Reset() {
	if cb == nil {
		return
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.states = make(map[string]*jdModelCircuitState)
}

// Snapshot 返回当前全部受监控模型的熔断快照（只读副本）。
func (cb *jdImageModelCircuitBreaker) Snapshot() map[string]jdModelCircuitState {
	out := make(map[string]jdModelCircuitState)
	if cb == nil {
		return out
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	for k, v := range cb.states {
		if v != nil {
			out[k] = *v
		}
	}
	return out
}
