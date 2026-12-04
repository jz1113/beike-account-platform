package server

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"

	_ "github.com/mattn/go-sqlite3"
)

func TestHostAiTaskBackfillAndLiveObserverBilling(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "host.db")
	st, err := store.NewWithConfig(store.Config{DBPath: dbPath, DataDir: dir})
	if err != nil {
		t.Fatalf("init host store failed: %v", err)
	}
	defer st.Close()

	srv := New(st, "test-jwt-secret-billing-0001", "")
	op := mustCreateTestUser(t, st, model.User{
		Username:        "billing_emp",
		Nickname:        "账单测试员",
		Role:            "biz_uploader",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           1,
		OrgName:         "平台内部",
		YuntuEnabled:    true,
		AiQuotaMicros:   20_000_000, // 20 积分
	}, "Pass123456")

	comflyID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly",
		BaseURL:         "https://ai.comfly.org",
		APIKey:          "sk-test-comfly",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gpt-image-2", "glm-5.3-flash"},
		AllowAnyModel:   true,
		Priority:        100,
		Enabled:         true,
		LastCheckStatus: "ok",
	})
	if err != nil {
		t.Fatalf("save comfly site failed: %v", err)
	}
	h3ID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MiniMax-H3 自建推理",
		BaseURL:         "https://demo.seetacloud.com:8443",
		APIKey:          "none",
		ProtocolMode:    "minimax_h3",
		Region:          "cn",
		SupportedModels: []string{"minimax-h3-image"},
		Priority:        135,
		Enabled:         true,
		LastCheckStatus: "ok",
	})
	if err != nil {
		t.Fatalf("save h3 site failed: %v", err)
	}

	yuntuDir := filepath.Join(dir, "yuntu")
	bridge := NewYuntuBridge(srv)
	ctx := t.Context()
	rt, err := yuntuembed.NewEmbeddedRuntime(ctx, yuntuembed.Options{
		DataDir:        yuntuDir,
		ProjectRoot:    filepath.Join("..", "..", "..", "creator"),
		RelaySecretKey: "test-jwt-secret-billing-0001",
		Enterprise:     bridge,
		Production:     false,
	})
	if err != nil {
		t.Fatalf("init embedded runtime failed: %v", err)
	}
	defer rt.Shutdown(context.Background())
	bridge.SetRuntime(rt)

	// 在安装 Hook 前先写入一条历史已成功任务（不应被倒扣余额，但回填时应进入 RelayLog）
	if err := st.SaveAiTask(model.AiTask{
		TaskID:       "ai_hist_1",
		Modality:     "image",
		ProjectKey:   "jd_graphic",
		ModelID:      "gpt-image-2",
		SiteID:       comflyID,
		SiteName:     "Comfly",
		SiteBaseURL:  "https://ai.comfly.org",
		Status:       "SUCCEEDED",
		RequestJSON:  `{"size":"3840x2160","quality":"high"}`,
		RawResponse:  `{"code":"success","data":{"cost":0.06}}`,
		ResultURLs:   []string{"https://example.test/1.jpg"},
		DurationMs:   850,
		CreatedBy:    op.Nickname,
		OwnerSubject: fmt.Sprintf("user:%d", op.ID),
		CreatedAt:    1796190000000,
	}); err != nil {
		t.Fatalf("save historical task failed: %v", err)
	}

	srv.SetYuntuHook(bridge)
	if err := bridge.SyncUserQuota(ctx, op); err != nil {
		t.Fatalf("sync user quota failed: %v", err)
	}

	// 执行历史回填（仅入账不扣费）
	srv.BackfillHistoricalAiTaskLogs(ctx)
	used, reserved, ok := bridge.GetUserQuotaSummary(ctx, op.ID)
	if !ok || used != 0 || reserved != 0 {
		t.Fatalf("历史回填不应扣减积分余额，got used=%d reserved=%d ok=%v", used, reserved, ok)
	}

	// 安装 Hook 后写入新任务：1) Comfly 实扣 0.06 元 -> 0.6 积分；2) 自建 H3 -> 0 积分
	if err := st.SaveAiTask(model.AiTask{
		TaskID:       "ai_live_comfly_1",
		Modality:     "image",
		ProjectKey:   "jd_graphic",
		ModelID:      "gpt-image-2",
		SiteID:       comflyID,
		SiteName:     "Comfly",
		SiteBaseURL:  "https://ai.comfly.org",
		Status:       "SUCCEEDED",
		RequestJSON:  `{"size":"3840x2160","quality":"high"}`,
		RawResponse:  `{"code":"success","data":{"cost":0.06}}`,
		ResultURLs:   []string{"https://example.test/2.jpg"},
		DurationMs:   920,
		CreatedBy:    op.Nickname,
		OwnerSubject: fmt.Sprintf("user:%d", op.ID),
		CreatedAt:    1796191000000,
	}); err != nil {
		t.Fatalf("save live comfly task failed: %v", err)
	}
	if err := st.SaveAiTask(model.AiTask{
		TaskID:       "ai_live_h3_1",
		Modality:     "image",
		ProjectKey:   "jd_graphic",
		ModelID:      "minimax-h3-image",
		SiteID:       h3ID,
		SiteName:     "MiniMax-H3 自建推理",
		SiteBaseURL:  "https://demo.seetacloud.com:8443",
		Status:       "SUCCEEDED",
		RequestJSON:  `{"size":"1792x2432","quality":"high"}`,
		RawResponse:  `{"status":"success"}`,
		ResultURLs:   []string{"https://example.test/3.jpg"},
		DurationMs:   600,
		CreatedBy:    op.Nickname,
		OwnerSubject: fmt.Sprintf("user:%d", op.ID),
		CreatedAt:    1796192000000,
	}); err != nil {
		t.Fatalf("save live h3 task failed: %v", err)
	}

	usedAfter, _, ok := bridge.GetUserQuotaSummary(ctx, op.ID)
	if !ok || usedAfter != 600_000 {
		t.Fatalf("实时入账后应扣减 600,000 微积分（0.6 积分），实际 used=%d ok=%v", usedAfter, ok)
	}

	yuntuDB, err := sql.Open("sqlite3", filepath.Join(yuntuDir, "yuntu.db"))
	if err != nil {
		t.Fatalf("open yuntu db failed: %v", err)
	}
	defer yuntuDB.Close()

	var logCnt int
	if err := yuntuDB.QueryRow(`SELECT COUNT(1) FROM "RelayLog" WHERE "id" IN ('log_aitask_ai_hist_1','log_aitask_ai_live_comfly_1','log_aitask_ai_live_h3_1')`).Scan(&logCnt); err != nil || logCnt != 3 {
		t.Fatalf("RelayLog 应存在全部 3 条任务记录，实际 count=%d err=%v", logCnt, err)
	}
	var h3Pts int64
	var h3Src string
	_ = yuntuDB.QueryRow(`SELECT "pointsMicros", "costSource" FROM "RelayLog" WHERE "id" = 'log_aitask_ai_live_h3_1'`).Scan(&h3Pts, &h3Src)
	if h3Pts != 0 || h3Src != "self_hosted_free" {
		t.Fatalf("自建 H3 账单记录异常：pts=%d src=%q", h3Pts, h3Src)
	}

	// 2. 宿主生成任务从 RUNNING -> SUCCEEDED 应实时同步状态且仅在完成时扣费一次，FAILED 记为 refunded 不扣费
	if err := st.SaveAiTask(model.AiTask{
		TaskID:       "ai_live_lifecycle_1",
		Modality:     "image",
		ProjectKey:   "jd_graphic",
		ModelID:      "gpt-image-2",
		SiteID:       comflyID,
		SiteName:     "Comfly",
		SiteBaseURL:  "https://ai.comfly.org",
		Status:       "RUNNING",
		RequestJSON:  `{"size":"1024x1024","quality":"high"}`,
		CreatedBy:    op.Nickname,
		OwnerSubject: fmt.Sprintf("user:%d", op.ID),
		CreatedAt:    1796193000000,
	}); err != nil {
		t.Fatalf("save running lifecycle task failed: %v", err)
	}
	var runSt string
	var runPts int64
	_ = yuntuDB.QueryRow(`SELECT "status", "pointsMicros" FROM "RelayLog" WHERE "id" = 'log_aitask_ai_live_lifecycle_1'`).Scan(&runSt, &runPts)
	if runSt != "running" || runPts != 0 {
		t.Fatalf("RUNNING 任务应入账为 running 且不扣费，实际 status=%q pts=%d", runSt, runPts)
	}
	if err := st.SaveAiTask(model.AiTask{
		TaskID:       "ai_live_lifecycle_1",
		Modality:     "image",
		ProjectKey:   "jd_graphic",
		ModelID:      "gpt-image-2",
		SiteID:       comflyID,
		SiteName:     "Comfly",
		SiteBaseURL:  "https://ai.comfly.org",
		Status:       "SUCCEEDED",
		RequestJSON:  `{"size":"1024x1024","quality":"high"}`,
		RawResponse:  `{"code":"success","data":{"cost":0.06}}`,
		ResultURLs:   []string{"https://example.test/4.jpg"},
		DurationMs:   1200,
		CreatedBy:    op.Nickname,
		OwnerSubject: fmt.Sprintf("user:%d", op.ID),
		CreatedAt:    1796193000000,
	}); err != nil {
		t.Fatalf("save succeeded lifecycle task failed: %v", err)
	}
	var doneSt string
	var donePts, doneLat int64
	_ = yuntuDB.QueryRow(`SELECT "status", "pointsMicros", "latencyMs" FROM "RelayLog" WHERE "id" = 'log_aitask_ai_live_lifecycle_1'`).Scan(&doneSt, &donePts, &doneLat)
	if doneSt != "success" || donePts != 600_000 || doneLat != 1200 {
		t.Fatalf("SUCCEEDED 后应流转为 success 且扣费 600000、latency=1200，实际 status=%q pts=%d lat=%d", doneSt, donePts, doneLat)
	}
	usedFinal, _, _ := bridge.GetUserQuotaSummary(ctx, op.ID)
	if usedFinal != 1_200_000 {
		t.Fatalf("累计扣费应为 1,200,000 微积分（1.2 积分），实际 used=%d", usedFinal)
	}

	if err := st.SaveAiTask(model.AiTask{
		TaskID:       "ai_live_failed_1",
		Modality:     "image",
		ProjectKey:   "jd_graphic",
		ModelID:      "minimax-h3-image",
		SiteID:       h3ID,
		SiteName:     "MiniMax-H3 自建推理",
		SiteBaseURL:  "https://demo.seetacloud.com:8443",
		Status:       "FAILED",
		ErrorMsg:     "HTTP 404",
		DurationMs:   2100,
		CreatedBy:    op.Nickname,
		OwnerSubject: fmt.Sprintf("user:%d", op.ID),
		CreatedAt:    1796194000000,
	}); err != nil {
		t.Fatalf("save failed task failed: %v", err)
	}
	var failSt, failErr string
	var failPts int64
	_ = yuntuDB.QueryRow(`SELECT "status", "errorMessage", "pointsMicros" FROM "RelayLog" WHERE "id" = 'log_aitask_ai_live_failed_1'`).Scan(&failSt, &failErr, &failPts)
	if failSt != "refunded" || failErr != "HTTP 404" || failPts != 0 {
		t.Fatalf("FAILED 任务应入账为 refunded 且不扣费，实际 status=%q err=%q pts=%d", failSt, failErr, failPts)
	}
}
