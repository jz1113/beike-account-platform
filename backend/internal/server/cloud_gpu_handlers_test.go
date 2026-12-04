package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

func TestCloudGpuTelemetryLifecycleAndAuth(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	adminUser, err := st.CreateUser(model.User{
		Username: "gpu_admin",
		Nickname: "超管",
		Role:     "admin",
		BizLine:  "meituan_novel",
		Status:   1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create admin failed: %v", err)
	}
	adminTok := makeAuthToken(t, secret, adminUser)

	jdLead, err := st.CreateUser(model.User{
		Username:        "gpu_jd_lead",
		Nickname:        "非超管",
		Role:            "biz_lead",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		Status:          1,
	}, "Pass1234!")
	if err != nil {
		t.Fatalf("create non-admin failed: %v", err)
	}
	leadTok := makeAuthToken(t, secret, jdLead)

	telemetryKey, err := st.EnsureLocalTelemetryKey()
	if err != nil || telemetryKey == "" {
		t.Fatalf("EnsureLocalTelemetryKey failed: %v", err)
	}
	// 再次调用应幂等返回同一个密钥
	telemetryKey2, err := st.EnsureLocalTelemetryKey()
	if err != nil || telemetryKey2 != telemetryKey {
		t.Fatalf("EnsureLocalTelemetryKey not idempotent: %q != %q", telemetryKey2, telemetryKey)
	}

	// 1. 越权拦截：非管理员 JWT 不能上报遥测或查看云卡概览
	if rec := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/cloud-gpu/telemetry", leadTok, model.CloudGpuTelemetryReport{}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin telemetry push, got %d", rec.Code)
	}
	if rec := doJSONRequest(t, h, http.MethodGet, "/api/tech/ai/cloud-gpu/overview?probe=0", leadTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin overview, got %d", rec.Code)
	}

	// 2. 使用内置遥测密钥上报节点、任务与两批增量日志
	now := time.Now().UnixMilli()
	report1 := model.CloudGpuTelemetryReport{
		Node: &model.CloudGpuNodeStatus{
			NodeID:       "autodl-5090",
			NodeName:     "AutoDL RTX 5090",
			GpuName:      "NVIDIA GeForce RTX 5090",
			Endpoint:     "http://127.0.0.1:6006",
			Status:       "running",
			Online:       true,
			VramUsedMiB:  20640,
			VramTotalMiB: 32607,
			PeakVramMiB:  27672.4,
			GpuUtilPct:   94,
			QueuedJobs:   3,
			ActiveBatch: &model.CloudGpuActiveBatch{
				BatchID:     "b-001",
				Kind:        "edit",
				BatchSize:   8,
				Canvas:      "1536x2048",
				Stage:       "dit_denoise",
				StepCurrent: 4,
				StepTotal:   6,
				ElapsedSec:  112.5,
				EtaSec:      56.2,
			},
			HeartbeatAt: now,
		},
		Job: &model.CloudGpuJob{
			JobID:       "distill-poses-001",
			NodeID:      "autodl-5090",
			JobType:     "distill",
			Title:       "运动户外_动态资产库 · poses",
			Stage:       "poses",
			Status:      "RUNNING",
			DoneCount:   18,
			TotalCount:  120,
			CachedCount: 10,
			GpuCount:    8,
			FailedCount: 0,
			Concurrency: 8,
			RatePerMin:  2.8,
			EtaSec:      2180,
		},
		Logs: []model.CloudGpuLogEntry{
			{JobID: "distill-poses-001", NodeID: "autodl-5090", Source: "cloud_gpu", Level: "STEP", Stage: "dit_denoise", Message: "DiT 去噪 Step 4/6 Token=bk_gpu_secretvalue123456"},
			{JobID: "distill-poses-001", NodeID: "autodl-5090", Source: "distiller", Level: "INFO", Stage: "poses", Message: "[poses] done=18/120 cached=10 gpu=8"},
		},
	}
	recPush := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/cloud-gpu/telemetry", telemetryKey, report1)
	if recPush.Code != http.StatusOK {
		t.Fatalf("push telemetry failed: %d %s", recPush.Code, recPush.Body.String())
	}

	// 3. 首次读取概览：验证脱敏、节点状态、任务进度与日志数量
	recOverview := doJSONRequest(t, h, http.MethodGet, "/api/tech/ai/cloud-gpu/overview?probe=0", adminTok, nil)
	if recOverview.Code != http.StatusOK {
		t.Fatalf("get overview failed: %d %s", recOverview.Code, recOverview.Body.String())
	}
	var ovResp struct {
		Success bool                           `json:"success"`
		Data    model.CloudGpuOverviewResponse `json:"data"`
	}
	if err := json.Unmarshal(recOverview.Body.Bytes(), &ovResp); err != nil {
		t.Fatalf("unmarshal overview failed: %v", err)
	}
	if len(ovResp.Data.Nodes) != 1 || ovResp.Data.Nodes[0].ActiveBatch == nil || ovResp.Data.Nodes[0].ActiveBatch.StepCurrent != 4 {
		t.Fatalf("unexpected nodes payload: %+v", ovResp.Data.Nodes)
	}
	if len(ovResp.Data.Jobs) != 1 || ovResp.Data.Jobs[0].DoneCount != 18 {
		t.Fatalf("unexpected jobs payload: %+v", ovResp.Data.Jobs)
	}
	if len(ovResp.Data.Logs) != 2 {
		t.Fatalf("expected 2 logs, got %d", len(ovResp.Data.Logs))
	}
	if ovResp.Data.Logs[0].Message != "DiT 去噪 Step 4/6 Token=bk_gpu_***" {
		t.Fatalf("expected sanitized secret token, got %q", ovResp.Data.Logs[0].Message)
	}

	// 4. 增量拉取测试：仅返回 afterLogId 之后新增的第 3 条日志
	lastID := ovResp.Data.LatestLogID
	recPush2 := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/cloud-gpu/telemetry", telemetryKey, model.CloudGpuTelemetryReport{
		Logs: []model.CloudGpuLogEntry{
			{JobID: "distill-poses-001", NodeID: "autodl-5090", Source: "cloud_gpu", Level: "SUCCESS", Stage: "batch_done", Message: "[BATCH_DONE] B=8 dit=187.2s"},
		},
	})
	if recPush2.Code != http.StatusOK {
		t.Fatalf("push2 failed: %d", recPush2.Code)
	}
	recInc := doJSONRequest(t, h, http.MethodGet, "/api/tech/ai/cloud-gpu/overview?probe=0&afterLogId="+jsonNumberStr(lastID), adminTok, nil)
	var incResp struct {
		Data model.CloudGpuOverviewResponse `json:"data"`
	}
	_ = json.Unmarshal(recInc.Body.Bytes(), &incResp)
	if len(incResp.Data.Logs) != 1 || incResp.Data.Logs[0].Level != "SUCCESS" {
		t.Fatalf("expected 1 incremental log, got %+v", incResp.Data.Logs)
	}

	// 5. 节点心跳超时 >45s 后自动判定 offline
	if err := st.UpsertCloudGpuNode(model.CloudGpuNodeStatus{
		NodeID:      "autodl-5090",
		Status:      "running",
		Online:      true,
		HeartbeatAt: now - 60_000,
		UpdatedAt:   now - 60_000,
	}); err != nil {
		t.Fatalf("upsert stale node failed: %v", err)
	}
	recStale := doJSONRequest(t, h, http.MethodGet, "/api/tech/ai/cloud-gpu/overview?probe=0", adminTok, nil)
	var staleResp struct {
		Data model.CloudGpuOverviewResponse `json:"data"`
	}
	_ = json.Unmarshal(recStale.Body.Bytes(), &staleResp)
	if staleResp.Data.Nodes[0].Online || staleResp.Data.Nodes[0].Status != "offline" {
		t.Fatalf("expected stale node to become offline, got online=%v status=%s", staleResp.Data.Nodes[0].Online, staleResp.Data.Nodes[0].Status)
	}

	// 6. 清理历史日志
	recClear := doJSONRequest(t, h, http.MethodDelete, "/api/tech/ai/cloud-gpu/logs", adminTok, nil)
	if recClear.Code != http.StatusOK {
		t.Fatalf("clear logs failed: %d", recClear.Code)
	}
	recAfterClear := doJSONRequest(t, h, http.MethodGet, "/api/tech/ai/cloud-gpu/overview?probe=0", adminTok, nil)
	var clrResp struct {
		Data model.CloudGpuOverviewResponse `json:"data"`
	}
	_ = json.Unmarshal(recAfterClear.Body.Bytes(), &clrResp)
	if len(clrResp.Data.Logs) != 0 {
		t.Fatalf("expected 0 logs after clear, got %d", len(clrResp.Data.Logs))
	}

	// 7. 失联超时的 RUNNING 任务自动收敛为 STOPPED，且默认实时视图隐藏历史任务与旧日志
	if err := st.UpsertCloudGpuJob(model.CloudGpuJob{
		JobID:     "distill-poses-001",
		NodeID:    "autodl-5090",
		Status:    "RUNNING",
		UpdatedAt: now - 120_000,
	}); err != nil {
		t.Fatalf("upsert stale job failed: %v", err)
	}
	if _, err := st.AppendCloudGpuLogs([]model.CloudGpuLogEntry{
		{JobID: "distill-poses-001", NodeID: "autodl-5090", Source: "distiller", Level: "INFO", Stage: "poses", Message: "已结束任务残留日志"},
	}); err != nil {
		t.Fatalf("append stale job log failed: %v", err)
	}
	recIdle := doJSONRequest(t, h, http.MethodGet, "/api/tech/ai/cloud-gpu/overview?probe=0", adminTok, nil)
	var idleResp struct {
		Data model.CloudGpuOverviewResponse `json:"data"`
	}
	_ = json.Unmarshal(recIdle.Body.Bytes(), &idleResp)
	if len(idleResp.Data.Jobs) != 0 || len(idleResp.Data.Logs) != 0 {
		t.Fatalf("expected empty active jobs and logs when idle, got jobs=%d logs=%d", len(idleResp.Data.Jobs), len(idleResp.Data.Logs))
	}
	recHist := doJSONRequest(t, h, http.MethodGet, "/api/tech/ai/cloud-gpu/overview?probe=0&includeHistory=1", adminTok, nil)
	var histResp struct {
		Data model.CloudGpuOverviewResponse `json:"data"`
	}
	_ = json.Unmarshal(recHist.Body.Bytes(), &histResp)
	if len(histResp.Data.Jobs) != 1 || histResp.Data.Jobs[0].Status != "STOPPED" {
		t.Fatalf("expected stale job converged to STOPPED in history, got %+v", histResp.Data.Jobs)
	}
	recClearJobs := doJSONRequest(t, h, http.MethodDelete, "/api/tech/ai/cloud-gpu/logs?clearJobs=1", adminTok, nil)
	if recClearJobs.Code != http.StatusOK {
		t.Fatalf("clear logs+jobs failed: %d", recClearJobs.Code)
	}
	recHistAfter := doJSONRequest(t, h, http.MethodGet, "/api/tech/ai/cloud-gpu/overview?probe=0&includeHistory=1", adminTok, nil)
	var histAfterResp struct {
		Data model.CloudGpuOverviewResponse `json:"data"`
	}
	_ = json.Unmarshal(recHistAfter.Body.Bytes(), &histAfterResp)
	if len(histAfterResp.Data.Jobs) != 0 {
		t.Fatalf("expected 0 jobs after clearJobs=1, got %d", len(histAfterResp.Data.Jobs))
	}
}

func TestFetchMiniMaxH3RuntimeStatusFallbackAndTasksStatus(t *testing.T) {
	// 1. 支持 /tasks/status 的新版服务端
	srvNew := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tasks/status" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"status":"ok",
				"gpu":"NVIDIA GeForce RTX 5090",
				"queued_jobs":2,
				"total_vram_mib":32607,
				"current_vram_mib":21000,
				"peak_vram_mib":27600,
				"active_batch":{"batch_id":"b8","kind":"edit","batch_size":8,"canvas":"1536x2048","stage":"dit_denoise","step_current":3,"step_total":6,"elapsed_sec":90,"eta_sec":90}
			}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srvNew.Close()

	node, _, err := aigateway.FetchMiniMaxH3RuntimeStatus(context.Background(), srvNew.URL, "")
	if err != nil || node == nil || node.ActiveBatch == nil || node.ActiveBatch.StepCurrent != 3 || node.QueuedJobs != 2 {
		t.Fatalf("expected /tasks/status runtime parsed, got node=%+v err=%v", node, err)
	}

	// 2. 仅支持 /health 的旧版服务端降级兼容
	srvOld := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","gpu":"NVIDIA GeForce RTX 5090","total_vram_mib":32607,"current_vram_mib":20640,"peak_vram_mib":27672}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srvOld.Close()

	nodeOld, _, errOld := aigateway.FetchMiniMaxH3RuntimeStatus(context.Background(), srvOld.URL, "")
	if errOld != nil || nodeOld == nil || nodeOld.Status != "running" || nodeOld.VramUsedMiB != 20640 {
		t.Fatalf("expected /health fallback parsed, got node=%+v err=%v", nodeOld, errOld)
	}
}

func jsonNumberStr(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
