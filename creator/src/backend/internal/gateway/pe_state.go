package gateway

import (
	"strings"
	"sync"
)

var (
	modelPEMu    sync.RWMutex
	modelPEState = map[string]bool{}
)

// SetModelPEStates 同步全平台模型的提示词增强 (PE) 开关映射。
func SetModelPEStates(states map[string]bool) {
	next := make(map[string]bool, len(states))
	for k, v := range states {
		key := strings.ToLower(strings.TrimSpace(k))
		if key != "" {
			next[key] = v
		}
	}
	modelPEMu.Lock()
	modelPEState = next
	modelPEMu.Unlock()
}

// IsModelPEEnabled 返回指定模型当前是否开启提示词增强 PE（默认开启）。
func IsModelPEEnabled(modelID string) bool {
	key := strings.ToLower(strings.TrimSpace(modelID))
	if key == "" {
		return true
	}
	modelPEMu.RLock()
	enabled, ok := modelPEState[key]
	modelPEMu.RUnlock()
	if !ok {
		return true
	}
	return enabled
}
