package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

const localTelemetryKeyName = "内置云卡异步日志上报密钥"

const staleCloudGpuJobTimeoutMs int64 = 90_000

// CloudGpuQueryFilter 描述云卡节点、异步任务与日志的过滤条件
type CloudGpuQueryFilter struct {
	JobID          string
	NodeID         string
	Source         string
	Level          string
	AfterLogID     int64
	Limit          int
	IncludeHistory bool
}

func (s *Store) expireStaleCloudGpuJobs(nowMs int64) {
	if s == nil || s.db == nil {
		return
	}
	cutoff := nowMs - staleCloudGpuJobTimeoutMs
	_, _ = s.db.Exec(`
		UPDATE cloud_gpu_jobs
		SET status = 'STOPPED',
			finished_at = CASE WHEN finished_at > 0 THEN finished_at ELSE updated_at END,
			rate_per_min = 0,
			eta_sec = 0
		WHERE status IN ('RUNNING', 'QUEUED')
			AND updated_at > 0
			AND updated_at < ?
	`, cutoff)
}

func marshalJSONFallback(v any, empty string) string {
	if v == nil {
		return empty
	}
	raw, err := json.Marshal(v)
	if err != nil || len(raw) == 0 || string(raw) == "null" {
		return empty
	}
	return string(raw)
}

// UpsertCloudGpuNode 写入或刷新云卡节点实时硬件状态、排队数与活跃批次信息
func (s *Store) UpsertCloudGpuNode(node model.CloudGpuNodeStatus) error {
	if strings.TrimSpace(node.NodeID) == "" {
		node.NodeID = "autodl-5090"
	}
	if strings.TrimSpace(node.NodeName) == "" {
		node.NodeName = node.NodeID
	}
	if strings.TrimSpace(node.Status) == "" {
		if node.Online {
			node.Status = "idle"
		} else {
			node.Status = "offline"
		}
	}
	now := time.Now().UnixMilli()
	if node.HeartbeatAt <= 0 {
		node.HeartbeatAt = now
	}
	if node.UpdatedAt <= 0 {
		node.UpdatedAt = now
	}
	if strings.TrimSpace(node.SourceMode) == "" {
		node.SourceMode = "push_telemetry"
	}
	activeJSON := marshalJSONFallback(node.ActiveBatch, "{}")
	statsJSON := marshalJSONFallback(node.Stats, "{}")

	_, err := s.db.Exec(`
		INSERT INTO cloud_gpu_nodes (
			node_id, node_name, gpu_name, endpoint, status, online,
			vram_used_mib, vram_total_mib, peak_vram_mib, gpu_util_pct, temp_c, power_w,
			queued_jobs, active_batch_json, stats_json, source_mode, heartbeat_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(node_id) DO UPDATE SET
			node_name = CASE WHEN excluded.node_name <> '' THEN excluded.node_name ELSE cloud_gpu_nodes.node_name END,
			gpu_name = CASE WHEN excluded.gpu_name <> '' THEN excluded.gpu_name ELSE cloud_gpu_nodes.gpu_name END,
			endpoint = CASE WHEN excluded.endpoint <> '' THEN excluded.endpoint ELSE cloud_gpu_nodes.endpoint END,
			status = excluded.status,
			online = excluded.online,
			vram_used_mib = excluded.vram_used_mib,
			vram_total_mib = CASE WHEN excluded.vram_total_mib > 0 THEN excluded.vram_total_mib ELSE cloud_gpu_nodes.vram_total_mib END,
			peak_vram_mib = CASE WHEN excluded.peak_vram_mib > 0 THEN excluded.peak_vram_mib ELSE cloud_gpu_nodes.peak_vram_mib END,
			gpu_util_pct = excluded.gpu_util_pct,
			temp_c = CASE WHEN excluded.temp_c > 0 THEN excluded.temp_c ELSE cloud_gpu_nodes.temp_c END,
			power_w = CASE WHEN excluded.power_w > 0 THEN excluded.power_w ELSE cloud_gpu_nodes.power_w END,
			queued_jobs = excluded.queued_jobs,
			active_batch_json = excluded.active_batch_json,
			stats_json = CASE WHEN excluded.stats_json <> '{}' THEN excluded.stats_json ELSE cloud_gpu_nodes.stats_json END,
			source_mode = excluded.source_mode,
			heartbeat_at = excluded.heartbeat_at,
			updated_at = excluded.updated_at
	`,
		node.NodeID, node.NodeName, node.GpuName, node.Endpoint, node.Status, boolToInt(node.Online),
		node.VramUsedMiB, node.VramTotalMiB, node.PeakVramMiB, node.GpuUtilPct, node.TempC, node.PowerW,
		node.QueuedJobs, activeJSON, statsJSON, node.SourceMode, node.HeartbeatAt, node.UpdatedAt,
	)
	return err
}

// UpsertCloudGpuJob 写入或刷新异步批处理/清洗任务进度
func (s *Store) UpsertCloudGpuJob(job model.CloudGpuJob) error {
	if strings.TrimSpace(job.JobID) == "" {
		return fmt.Errorf("jobId 不能为空")
	}
	now := time.Now().UnixMilli()
	if job.StartedAt <= 0 {
		job.StartedAt = now
	}
	if job.UpdatedAt <= 0 {
		job.UpdatedAt = now
	}
	status := strings.ToUpper(strings.TrimSpace(job.Status))
	if status == "" {
		status = "RUNNING"
	}
	job.Status = status
	if (status == "SUCCEEDED" || status == "FAILED" || status == "STOPPED") && job.FinishedAt <= 0 {
		job.FinishedAt = now
	}
	detailJSON := marshalJSONFallback(job.Detail, "{}")

	_, err := s.db.Exec(`
		INSERT INTO cloud_gpu_jobs (
			job_id, node_id, job_type, title, stage, status,
			done_count, total_count, cached_count, gpu_count, failed_count, concurrency,
			rate_per_min, eta_sec, detail_json, error_msg, started_at, finished_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(job_id) DO UPDATE SET
			node_id = CASE WHEN excluded.node_id <> '' THEN excluded.node_id ELSE cloud_gpu_jobs.node_id END,
			job_type = CASE WHEN excluded.job_type <> '' THEN excluded.job_type ELSE cloud_gpu_jobs.job_type END,
			title = CASE WHEN excluded.title <> '' THEN excluded.title ELSE cloud_gpu_jobs.title END,
			stage = excluded.stage,
			status = excluded.status,
			done_count = excluded.done_count,
			total_count = excluded.total_count,
			cached_count = excluded.cached_count,
			gpu_count = excluded.gpu_count,
			failed_count = excluded.failed_count,
			concurrency = CASE WHEN excluded.concurrency > 0 THEN excluded.concurrency ELSE cloud_gpu_jobs.concurrency END,
			rate_per_min = excluded.rate_per_min,
			eta_sec = excluded.eta_sec,
			detail_json = CASE WHEN excluded.detail_json <> '{}' THEN excluded.detail_json ELSE cloud_gpu_jobs.detail_json END,
			error_msg = excluded.error_msg,
			started_at = CASE WHEN cloud_gpu_jobs.started_at > 0 THEN cloud_gpu_jobs.started_at ELSE excluded.started_at END,
			finished_at = CASE
				WHEN cloud_gpu_jobs.finished_at > 0 AND excluded.status IN ('SUCCEEDED', 'FAILED', 'STOPPED') THEN cloud_gpu_jobs.finished_at
				WHEN excluded.status IN ('SUCCEEDED', 'FAILED', 'STOPPED') THEN excluded.finished_at
				ELSE 0
			END,
			updated_at = excluded.updated_at
	`,
		job.JobID, job.NodeID, job.JobType, job.Title, job.Stage, job.Status,
		job.DoneCount, job.TotalCount, job.CachedCount, job.GpuCount, job.FailedCount, job.Concurrency,
		job.RatePerMin, job.EtaSec, detailJSON, job.ErrorMsg, job.StartedAt, job.FinishedAt, job.UpdatedAt,
	)
	return err
}

// AppendCloudGpuLogs 批量追加异步实时日志并自动裁剪保留最近 5000 条记录
func (s *Store) AppendCloudGpuLogs(entries []model.CloudGpuLogEntry) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	if len(entries) > 200 {
		entries = entries[:200]
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	now := time.Now().UnixMilli()
	written := 0
	for _, item := range entries {
		msg := strings.TrimSpace(item.Message)
		if msg == "" {
			continue
		}
		if len(msg) > 4000 {
			msg = msg[:4000]
		}
		src := strings.TrimSpace(item.Source)
		if src == "" {
			src = "system"
		}
		lvl := strings.ToUpper(strings.TrimSpace(item.Level))
		if lvl == "" {
			lvl = "INFO"
		}
		ts := item.CreatedAt
		if ts <= 0 {
			ts = now
		}
		metaJSON := marshalJSONFallback(item.Meta, "{}")
		if _, execErr := tx.Exec(`
			INSERT INTO cloud_gpu_logs (job_id, node_id, source, level, stage, message, meta_json, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			strings.TrimSpace(item.JobID), strings.TrimSpace(item.NodeID), src, lvl, strings.TrimSpace(item.Stage), msg, metaJSON, ts,
		); execErr != nil {
			return 0, execErr
		}
		written++
	}
	if written > 0 {
		_, _ = tx.Exec(`
			DELETE FROM cloud_gpu_logs
			WHERE id <= COALESCE((SELECT id FROM cloud_gpu_logs ORDER BY id DESC LIMIT 1 OFFSET 5000), 0)
		`)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return written, nil
}

// QueryCloudGpuOverview 聚合查询云卡节点、异步任务进度与增量日志流
func (s *Store) QueryCloudGpuOverview(filter CloudGpuQueryFilter) (*model.CloudGpuOverviewResponse, error) {
	now := time.Now().UnixMilli()
	s.expireStaleCloudGpuJobs(now)

	limit := filter.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}

	// 1. 读取云卡节点并计算在线超时（>45s 未心跳视为 offline）
	nodeRows, err := s.db.Query(`
		SELECT node_id, node_name, gpu_name, endpoint, status, online,
			vram_used_mib, vram_total_mib, peak_vram_mib, gpu_util_pct, temp_c, power_w,
			queued_jobs, active_batch_json, stats_json, source_mode, heartbeat_at, updated_at
		FROM cloud_gpu_nodes
		ORDER BY updated_at DESC, node_id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer nodeRows.Close()

	nodes := make([]model.CloudGpuNodeStatus, 0)
	hasActiveNode := false
	var earliestNodeActiveMs int64
	for nodeRows.Next() {
		var n model.CloudGpuNodeStatus
		var onlineInt int
		var activeRaw, statsRaw string
		if scanErr := nodeRows.Scan(
			&n.NodeID, &n.NodeName, &n.GpuName, &n.Endpoint, &n.Status, &onlineInt,
			&n.VramUsedMiB, &n.VramTotalMiB, &n.PeakVramMiB, &n.GpuUtilPct, &n.TempC, &n.PowerW,
			&n.QueuedJobs, &activeRaw, &statsRaw, &n.SourceMode, &n.HeartbeatAt, &n.UpdatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		n.Online = onlineInt != 0
		if now-n.HeartbeatAt > 45_000 {
			n.Online = false
			n.Status = "offline"
		}
		if activeRaw != "" && activeRaw != "{}" {
			var batch model.CloudGpuActiveBatch
			if json.Unmarshal([]byte(activeRaw), &batch) == nil && (batch.Stage != "" || batch.BatchID != "" || batch.BatchSize > 0) {
				n.ActiveBatch = &batch
			}
		}
		if statsRaw != "" && statsRaw != "{}" {
			var stMap map[string]any
			if json.Unmarshal([]byte(statsRaw), &stMap) == nil {
				n.Stats = stMap
			}
		}
		if n.Online && (n.Status == "running" || n.QueuedJobs > 0 || n.ActiveBatch != nil) {
			hasActiveNode = true
			elapsedMs := int64(60_000)
			if n.ActiveBatch != nil && n.ActiveBatch.ElapsedSec > 0 {
				cand := int64(n.ActiveBatch.ElapsedSec * 1000)
				if cand > elapsedMs {
					elapsedMs = cand
				}
			}
			nodeSince := now - elapsedMs - 15_000
			if earliestNodeActiveMs == 0 || nodeSince < earliestNodeActiveMs {
				earliestNodeActiveMs = nodeSince
			}
		}
		nodes = append(nodes, n)
	}

	// 2. 读取异步任务进度（默认仅返回活跃任务 RUNNING/QUEUED；includeHistory=true 时返回最近 30 条）
	jobQuerySQL := `
		SELECT job_id, node_id, job_type, title, stage, status,
			done_count, total_count, cached_count, gpu_count, failed_count, concurrency,
			rate_per_min, eta_sec, detail_json, error_msg, started_at, finished_at, updated_at
		FROM cloud_gpu_jobs
		WHERE status IN ('RUNNING', 'QUEUED')
		ORDER BY updated_at DESC
		LIMIT 30
	`
	if filter.IncludeHistory {
		jobQuerySQL = `
			SELECT job_id, node_id, job_type, title, stage, status,
				done_count, total_count, cached_count, gpu_count, failed_count, concurrency,
				rate_per_min, eta_sec, detail_json, error_msg, started_at, finished_at, updated_at
			FROM cloud_gpu_jobs
			ORDER BY CASE WHEN status IN ('RUNNING', 'QUEUED') THEN 0 ELSE 1 END ASC, updated_at DESC
			LIMIT 30
		`
	}
	jobRows, err := s.db.Query(jobQuerySQL)
	if err != nil {
		return nil, err
	}
	defer jobRows.Close()

	jobs := make([]model.CloudGpuJob, 0)
	hasActiveJob := false
	var earliestJobStartedMs int64
	for jobRows.Next() {
		var j model.CloudGpuJob
		var detailRaw string
		if scanErr := jobRows.Scan(
			&j.JobID, &j.NodeID, &j.JobType, &j.Title, &j.Stage, &j.Status,
			&j.DoneCount, &j.TotalCount, &j.CachedCount, &j.GpuCount, &j.FailedCount, &j.Concurrency,
			&j.RatePerMin, &j.EtaSec, &detailRaw, &j.ErrorMsg, &j.StartedAt, &j.FinishedAt, &j.UpdatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		if detailRaw != "" && detailRaw != "{}" {
			var dm map[string]any
			if json.Unmarshal([]byte(detailRaw), &dm) == nil {
				j.Detail = dm
			}
		}
		if j.Status == "RUNNING" || j.Status == "QUEUED" {
			hasActiveJob = true
			if j.StartedAt > 0 && (earliestJobStartedMs == 0 || j.StartedAt < earliestJobStartedMs) {
				earliestJobStartedMs = j.StartedAt
			}
		}
		jobs = append(jobs, j)
	}

	// 3. 查询全局最新日志 ID
	var latestID int64
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM cloud_gpu_logs`).Scan(&latestID)

	// 默认实时模式且当前无任何活跃任务或运行中节点：不展示历史残留日志
	if !filter.IncludeHistory && !hasActiveJob && !hasActiveNode {
		return &model.CloudGpuOverviewResponse{
			Nodes:       nodes,
			Jobs:        []model.CloudGpuJob{},
			Logs:        []model.CloudGpuLogEntry{},
			LatestLogID: latestID,
			ServerTime:  now,
		}, nil
	}

	// 4. 按过滤条件查询日志流（增量模式升序，首次加载取最新 N 条再反转为正序）
	whereParts := []string{"1=1"}
	args := make([]any, 0, 8)
	if !filter.IncludeHistory {
		var activeSinceMs int64
		if earliestJobStartedMs > 0 {
			activeSinceMs = earliestJobStartedMs - 10_000
		}
		if earliestNodeActiveMs > 0 && (activeSinceMs == 0 || earliestNodeActiveMs < activeSinceMs) {
			activeSinceMs = earliestNodeActiveMs
		}
		if activeSinceMs > 0 {
			whereParts = append(whereParts, "created_at >= ?")
			args = append(args, activeSinceMs)
		}
		whereParts = append(whereParts, `NOT EXISTS (
			SELECT 1 FROM cloud_gpu_jobs j
			WHERE j.job_id = cloud_gpu_logs.job_id
				AND j.status NOT IN ('RUNNING', 'QUEUED')
		)`)
	}
	if jid := strings.TrimSpace(filter.JobID); jid != "" {
		whereParts = append(whereParts, "job_id = ?")
		args = append(args, jid)
	}
	if nid := strings.TrimSpace(filter.NodeID); nid != "" {
		whereParts = append(whereParts, "node_id = ?")
		args = append(args, nid)
	}
	if src := strings.TrimSpace(filter.Source); src != "" && src != "ALL" {
		whereParts = append(whereParts, "source = ?")
		args = append(args, src)
	}
	if lvl := strings.ToUpper(strings.TrimSpace(filter.Level)); lvl != "" && lvl != "ALL" {
		whereParts = append(whereParts, "level = ?")
		args = append(args, lvl)
	}
	isIncremental := filter.AfterLogID > 0
	if isIncremental {
		whereParts = append(whereParts, "id > ?")
		args = append(args, filter.AfterLogID)
	}

	orderDir := "DESC"
	if isIncremental {
		orderDir = "ASC"
	}
	querySQL := `
		SELECT id, job_id, node_id, source, level, stage, message, meta_json, created_at
		FROM cloud_gpu_logs
		WHERE ` + strings.Join(whereParts, " AND ") + `
		ORDER BY id ` + orderDir + `
		LIMIT ?`
	args = append(args, limit)

	logRows, err := s.db.Query(querySQL, args...)
	if err != nil {
		return nil, err
	}
	defer logRows.Close()

	logs := make([]model.CloudGpuLogEntry, 0)
	for logRows.Next() {
		var item model.CloudGpuLogEntry
		var metaRaw string
		if scanErr := logRows.Scan(
			&item.ID, &item.JobID, &item.NodeID, &item.Source, &item.Level, &item.Stage, &item.Message, &metaRaw, &item.CreatedAt,
		); scanErr != nil {
			return nil, scanErr
		}
		if metaRaw != "" && metaRaw != "{}" {
			var mm map[string]any
			if json.Unmarshal([]byte(metaRaw), &mm) == nil {
				item.Meta = mm
			}
		}
		if item.ID > latestID {
			latestID = item.ID
		}
		logs = append(logs, item)
	}

	if !isIncremental && len(logs) > 1 {
		for l, r := 0, len(logs)-1; l < r; l, r = l+1, r-1 {
			logs[l], logs[r] = logs[r], logs[l]
		}
	}

	return &model.CloudGpuOverviewResponse{
		Nodes:       nodes,
		Jobs:        jobs,
		Logs:        logs,
		LatestLogID: latestID,
		ServerTime:  now,
	}, nil
}

// ClearCloudGpuLogs 清理历史云卡异步日志，可选同步清除已结束的历史任务记录
func (s *Store) ClearCloudGpuLogs(clearFinishedJobs bool) error {
	s.expireStaleCloudGpuJobs(time.Now().UnixMilli())
	if _, err := s.db.Exec(`DELETE FROM cloud_gpu_logs`); err != nil {
		return err
	}
	if clearFinishedJobs {
		if _, err := s.db.Exec(`DELETE FROM cloud_gpu_jobs WHERE status NOT IN ('RUNNING', 'QUEUED')`); err != nil {
			return err
		}
	}
	return nil
}

// EnsureLocalTelemetryKey 幂等签发并返回本机守护采集器专用的入站遥测密钥
func (s *Store) EnsureLocalTelemetryKey() (string, error) {
	keys, err := s.ListTechApiKeys()
	if err != nil {
		return "", err
	}
	for _, k := range keys {
		if k.Direction == "inbound" && k.Name == localTelemetryKeyName && k.Enabled && strings.TrimSpace(k.AppSecret) != "" {
			return strings.TrimSpace(k.AppSecret), nil
		}
	}
	secretBuf := make([]byte, 24)
	if _, rErr := rand.Read(secretBuf); rErr != nil {
		return "", rErr
	}
	keyBuf := make([]byte, 6)
	if _, rErr := rand.Read(keyBuf); rErr != nil {
		return "", rErr
	}
	secret := "bk_gpu_" + hex.EncodeToString(secretBuf)
	appKey := "ak_gpu_" + hex.EncodeToString(keyBuf)
	if saveErr := s.SaveTechApiKey(model.TechApiKey{
		Direction: "inbound",
		ScopeType: "global",
		Channel:   "cloud_gpu_telemetry",
		Name:      localTelemetryKeyName,
		Endpoint:  "/api/open/v1/cloud-gpu/telemetry",
		AppKey:    appKey,
		AppSecret: secret,
		Enabled:   true,
		Remark:    "本地云卡与清洗任务异步日志采集专用内部凭证",
	}); saveErr != nil {
		return "", saveErr
	}
	return secret, nil
}
