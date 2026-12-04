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

func sanitizeCloudLogText(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// 脱敏可能误入日志的 Bearer Token 或 sk-/bk_gpu_ 密钥片段
	for _, prefix := range []string{"Bearer ", "bk_gpu_", "sk-"} {
		if idx := strings.Index(s, prefix); idx >= 0 {
			end := idx + len(prefix)
			for end < len(s) && s[end] != ' ' && s[end] != '\n' && s[end] != '"' && s[end] != '\'' {
				end++
			}
			if end-idx > len(prefix)+6 {
				s = s[:idx+len(prefix)] + "***" + s[end:]
			}
		}
	}
	return s
}

func (s *Server) handlePostCloudGpuTelemetry(w http.ResponseWriter, r *http.Request, caller openAPICaller) {
	if !caller.admin && caller.user != nil {
		writeErr(w, http.StatusForbidden, "仅平台管理员或遥测专用密钥可上报云卡日志")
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
