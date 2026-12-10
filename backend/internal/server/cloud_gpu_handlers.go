package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

var (
	cloudGpuProbeMu   sync.Mutex
	cloudGpuLastProbe time.Time
)

func syncLocalTelemetryRuntimeConfig(st *store.Store) {
	if st == nil {
		return
	}
	envMode := strings.ToLower(strings.TrimSpace(os.Getenv("BEIKE_ENV")))
	if envMode == "" {
		envMode = strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	}
	if envMode == "production" {
		return
	}
	token, err := st.EnsureLocalTelemetryKey()
	if err != nil || strings.TrimSpace(token) == "" {
		return
	}
	// 探测仓库根 .runtime 目录（兼容在 backend/ 或仓库根启动）
	candidates := []string{
		filepath.Join("..", ".runtime"),
		".runtime",
	}
	var targetDir string
	for _, c := range candidates {
		parent := filepath.Dir(c)
		if info, statErr := os.Stat(filepath.Join(parent, "package.json")); statErr == nil && !info.IsDir() {
			targetDir = c
			break
		}
	}
	if targetDir == "" {
		return
	}
	if mkErr := os.MkdirAll(targetDir, 0o700); mkErr != nil {
		return
	}
	payload := map[string]string{
		"endpoint": "http://127.0.0.1:8080/api/open/v1/cloud-gpu/telemetry",
		"token":    token,
	}
	raw, _ := json.MarshalIndent(payload, "", "  ")
	raw = append(raw, '\n')
	tmp := filepath.Join(targetDir, "telemetry.json.tmp")
	dst := filepath.Join(targetDir, "telemetry.json")
	if wErr := os.WriteFile(tmp, raw, 0o600); wErr == nil {
		_ = os.Rename(tmp, dst)
	}
}

func (s *Server) maybeProbeMiniMaxH3Node(ctx context.Context) {
	cloudGpuProbeMu.Lock()
	if time.Since(cloudGpuLastProbe) < 2*time.Second {
		cloudGpuProbeMu.Unlock()
		return
	}
	cloudGpuLastProbe = time.Now()
	cloudGpuProbeMu.Unlock()

	sites, err := s.store.ListAiProviderSites(true)
	if err != nil {
		return
	}
	var target *model.AiProviderSite
	for i := range sites {
		if aigateway.ResolveProtocol(sites[i]) == "minimax_h3" && sites[i].Enabled {
			target = &sites[i]
			break
		}
	}
	if target == nil {
		return
	}

	probeCtx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
	defer cancel()
	node, _, pErr := aigateway.FetchMiniMaxH3RuntimeStatus(probeCtx, target.BaseURL, target.APIKey)
	if pErr != nil || node == nil {
		return
	}

	// 若近 15s 内已有伴随采集器推入过更完整的 GPU 利用率/温控或步进信息，避免降级 /health 覆盖
	if existing, qErr := s.store.QueryCloudGpuOverview(store.CloudGpuQueryFilter{Limit: 1}); qErr == nil && existing != nil {
		for _, prev := range existing.Nodes {
			if prev.NodeID != node.NodeID {
				continue
			}
			recentPush := time.Now().UnixMilli()-prev.HeartbeatAt < 15_000
			if recentPush {
				if node.GpuUtilPct == 0 && prev.GpuUtilPct > 0 {
					node.GpuUtilPct = prev.GpuUtilPct
				}
				if node.TempC == 0 && prev.TempC > 0 {
					node.TempC = prev.TempC
				}
				if node.PowerW == 0 && prev.PowerW > 0 {
					node.PowerW = prev.PowerW
				}
				if node.ActiveBatch == nil && prev.ActiveBatch != nil {
					node.ActiveBatch = prev.ActiveBatch
					node.Status = "running"
				}
				if node.VramUsedMiB == 0 && prev.VramUsedMiB > 0 {
					node.VramUsedMiB = prev.VramUsedMiB
				}
			}
			break
		}
	}
	_ = s.store.UpsertCloudGpuNode(*node)
}

func (s *Server) handleGetCloudGpuOverview(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("probe") != "0" {
		s.maybeProbeMiniMaxH3Node(r.Context())
	}
	q := r.URL.Query()
	afterLogID, _ := strconv.ParseInt(strings.TrimSpace(q.Get("afterLogId")), 10, 64)
	limit, _ := strconv.Atoi(strings.TrimSpace(q.Get("limit")))
	includeHistory := strings.EqualFold(strings.TrimSpace(q.Get("includeHistory")), "1") ||
		strings.EqualFold(strings.TrimSpace(q.Get("includeHistory")), "true")
	overview, err := s.store.QueryCloudGpuOverview(store.CloudGpuQueryFilter{
		JobID:          q.Get("jobId"),
		NodeID:         q.Get("nodeId"),
		Source:         q.Get("source"),
		Level:          q.Get("level"),
		AfterLogID:     afterLogID,
		Limit:          limit,
		IncludeHistory: includeHistory,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询云卡异步日志失败")
		return
	}
	writeOK(w, overview)
}

func (s *Server) handleClearCloudGpuLogs(w http.ResponseWriter, r *http.Request) {
	clearJobs := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("clearJobs")), "1") ||
		strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("clearJobs")), "true")
	if err := s.store.ClearCloudGpuLogs(clearJobs); err != nil {
		writeErr(w, http.StatusInternalServerError, "清理云卡日志失败")
		return
	}
	writeOK(w, map[string]any{"cleared": true, "clearJobs": clearJobs})
}

func isCloudLogTokenDelimiter(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '"', '\'', ',', ';', ')', ']', '}', '&':
		return true
	default:
		return false
	}
}

func sanitizeCloudLogText(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// 全局循环脱敏可能误入日志的 Bearer Token 及 bk_gpu_/bk_live_/bk_app_/ak_gpu_/sk- 密钥片段
	prefixes := []string{"Bearer ", "bearer ", "bk_gpu_", "bk_live_", "bk_app_", "ak_gpu_", "sk-"}
	for _, prefix := range prefixes {
		pos := 0
		for pos < len(s) {
			rel := strings.Index(s[pos:], prefix)
			if rel < 0 {
				break
			}
			idx := pos + rel
			valStart := idx + len(prefix)
			end := valStart
			for end < len(s) && !isCloudLogTokenDelimiter(s[end]) {
				end++
			}
			tokenVal := s[valStart:end]
			if len(tokenVal) >= 6 && tokenVal != "***" {
				s = s[:valStart] + "***" + s[end:]
				pos = valStart + 3
			} else {
				pos = end
			}
		}
	}
	return s
}

func hasCloudGpuExtraScope(extraConfig string) bool {
	raw := strings.TrimSpace(extraConfig)
	if raw == "" {
		return false
	}
	var cfg struct {
		Scopes []string `json:"scopes"`
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return false
	}
	for _, sc := range cfg.Scopes {
		v := strings.ToLower(strings.TrimSpace(sc))
		if v == "cloud_gpu" || v == "cloud_gpu_telemetry" {
			return true
		}
	}
	return false
}

func canCallerPushCloudGpuTelemetry(caller openAPICaller) bool {
	if caller.admin {
		return true
	}
	if caller.user != nil {
		return false
	}
	// 入站 API Key：仅允许无项目限定的全局 Key，或显式包含 cloud_gpu 作用域/遥测通道的 Key
	scopeType := strings.ToLower(strings.TrimSpace(caller.scopeType))
	if len(caller.projectKeys) == 0 && (scopeType == "" || scopeType == "global") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(caller.channel), "cloud_gpu_telemetry") {
		return true
	}
	if openProjectContains(caller.projectKeys, "cloud_gpu") || hasCloudGpuExtraScope(caller.extraConfig) {
		return true
	}
	return false
}

func (s *Server) handlePostCloudGpuTelemetry(w http.ResponseWriter, r *http.Request, caller openAPICaller) {
	if !canCallerPushCloudGpuTelemetry(caller) {
		writeErr(w, http.StatusForbidden, "仅平台管理员、全局密钥或具备 cloud_gpu 作用域的遥测密钥可上报云卡日志")
		return
	}
	var report model.CloudGpuTelemetryReport
	if err := decodeJSON(r, &report); err != nil {
		writeErr(w, http.StatusBadRequest, "遥测载荷解析失败: "+err.Error())
		return
	}
	if report.Node != nil {
		if strings.TrimSpace(report.Node.SourceMode) == "" {
			report.Node.SourceMode = "push_telemetry"
		}
		if err := s.store.UpsertCloudGpuNode(*report.Node); err != nil {
			writeErr(w, http.StatusInternalServerError, "保存云卡节点状态失败: "+err.Error())
			return
		}
	}
	if report.Job != nil {
		if err := s.store.UpsertCloudGpuJob(*report.Job); err != nil {
			writeErr(w, http.StatusBadRequest, "保存异步任务进度失败: "+err.Error())
			return
		}
	}
	for i := range report.Logs {
		report.Logs[i].Message = sanitizeCloudLogText(report.Logs[i].Message)
	}
	written, err := s.store.AppendCloudGpuLogs(report.Logs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "追加异步日志失败: "+err.Error())
		return
	}
	writeOK(w, map[string]any{
		"ok":          true,
		"writtenLogs": written,
	})
}
