package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

var _ YuntuQuotaReserver = (*YuntuBridge)(nil)

type mockQuotaSummaryHook struct {
	syncErr  error
	used     int64
	reserved int64
	ok       bool
}

func (m *mockQuotaSummaryHook) SyncUserQuota(context.Context, *model.User) error { return m.syncErr }
func (m *mockQuotaSummaryHook) GetUserQuotaSummary(context.Context, int64) (int64, int64, bool) {
	return m.used, m.reserved, m.ok
}
func (m *mockQuotaSummaryHook) SyncChannels(context.Context) error { return nil }
func (m *mockQuotaSummaryHook) ConsumeQuota(context.Context, *model.User, int64, string, string, string) error {
	return nil
}
func (m *mockQuotaSummaryHook) RecordHostAiTask(context.Context, any) error { return nil }

func TestCheckActorAiQuotaFailClosedWhenSummaryUnavailable(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	srv.SetYuntuHook(&mockQuotaSummaryHook{ok: false})

	finiteZero := &model.User{ID: 101, Username: "finite_zero", AiQuotaMicros: 0}
	if code, msg, _ := srv.checkActorAiQuotaAvailableForRoute(context.Background(), finiteZero, "gpt-image-2", 0, nil); code != http.StatusServiceUnavailable {
		t.Fatalf("有限额度(0)且账本不可用时必须 Fail-Closed 返回 503，实际=%d msg=%q", code, msg)
	}

	finitePos := &model.User{ID: 102, Username: "finite_pos", AiQuotaMicros: 5_000_000}
	if code, msg, _ := srv.checkActorAiQuotaAvailableForRoute(context.Background(), finitePos, "gpt-image-2", 0, nil); code != http.StatusServiceUnavailable {
		t.Fatalf("有限额度(>0)且账本不可用时必须 Fail-Closed 返回 503，实际=%d msg=%q", code, msg)
	}

	unlimited := &model.User{ID: 103, Username: "unlimited_admin", AiQuotaMicros: -1}
	if code, msg, _ := srv.checkActorAiQuotaAvailableForRoute(context.Background(), unlimited, "gpt-image-2", 0, nil); code != 0 {
		t.Fatalf("无限额度(AiQuotaMicros < 0)应直接放行返回 0，实际=%d msg=%q", code, msg)
	}

	// reserveActorAiQuota 同样遵循 Fail-Closed 与无限额度放行约定
	if code, msg, _, rel := srv.reserveActorAiQuota(context.Background(), finitePos, "gpt-image-2", 0, nil, "op-unavail"); code != http.StatusServiceUnavailable {
		rel()
		t.Fatalf("reserveActorAiQuota 在账本不可用时应返回 503，实际=%d msg=%q", code, msg)
	}
	if code, msg, _, rel := srv.reserveActorAiQuota(context.Background(), unlimited, "gpt-image-2", 0, nil, "op-unlim"); code != 0 {
		rel()
		t.Fatalf("reserveActorAiQuota 对无限额度账号应直接放行，实际=%d msg=%q", code, msg)
	} else {
		rel()
	}
}

func TestReserveActorAiQuotaConcurrentNoOverspend(t *testing.T) {
	srv, _, _ := setupTestServer(t)
	srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})
	srv.estimateQuotaFn = func(string) int64 { return 600_000 }

	user := &model.User{
		ID:            201,
		Username:      "concurrent_user",
		AiQuotaMicros: 1_000_000,
	}

	const goroutines = 8
	startCh := make(chan struct{})
	var (
		wg            sync.WaitGroup
		mu            sync.Mutex
		succeeded     int
		rejected402   int
		otherCodes    []int
		winnerRelease func()
	)

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		opID := fmt.Sprintf("concurrent-op-%d", i)
		go func(op string) {
			defer wg.Done()
			<-startCh
			code, _, _, rel := srv.reserveActorAiQuota(context.Background(), user, "gpt-image-2", 0, nil, op)
			mu.Lock()
			defer mu.Unlock()
			switch code {
			case 0:
				succeeded++
				winnerRelease = rel
			case http.StatusPaymentRequired:
				rejected402++
				rel()
			default:
				otherCodes = append(otherCodes, code)
				rel()
			}
		}(opID)
	}

	close(startCh)
	wg.Wait()

	if succeeded != 1 || rejected402 != goroutines-1 || len(otherCodes) != 0 {
		t.Fatalf("8 并发预占(总额 1,000,000 / 单次 600,000)期望仅 1 成功 + 7 次 402，实际 succeeded=%d rejected402=%d other=%v",
			succeeded, rejected402, otherCodes)
	}
	if winnerRelease == nil {
		t.Fatal("成功预占未返回有效的 release 函数")
	}

	// 幂等释放（连续调用两次不得 panic 也不得误清后续新预占）
	winnerRelease()
	winnerRelease()

	code, msg, _, rel2 := srv.reserveActorAiQuota(context.Background(), user, "gpt-image-2", 0, nil, "after-release-op")
	if code != 0 {
		t.Fatalf("释放预占后再次申请应成功，实际 code=%d msg=%q", code, msg)
	}
	rel2()

	// 验证小额余粮（0.1 积分 < 单次预估 0.6 积分）在无在途任务时允许单次请求，但并发第 2 个请求立即 402 拦断
	smallUser := &model.User{ID: 202, Username: "small_balance_user", AiQuotaMicros: 100_000}
	c1, m1, _, relSmall1 := srv.reserveActorAiQuota(context.Background(), smallUser, "gpt-image-2", 0, nil, "small-op-1")
	if c1 != 0 {
		t.Fatalf("小额正余额首次请求应放行，实际 code=%d msg=%q", c1, m1)
	}
	c2, _, _, relSmall2 := srv.reserveActorAiQuota(context.Background(), smallUser, "gpt-image-2", 0, nil, "small-op-2")
	relSmall2()
	if c2 != http.StatusPaymentRequired {
		relSmall1()
		t.Fatalf("小额正余额已有在途预占时并发第 2 次请求应返回 402，实际 code=%d", c2)
	}
	relSmall1()
}

func TestReserveActorAiQuotaWithYuntuBridgeReserver(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(dir, "bridge_reserve.db"), DataDir: dir})
	if err != nil {
		t.Fatalf("init store failed: %v", err)
	}
	defer st.Close()

	srv := New(st, "test-jwt-secret-bridge-reserve", "")
	srv.estimateQuotaFn = func(string) int64 { return 600_000 }
	bridge := NewYuntuBridge(srv)
	ctx := t.Context()
	rt, err := yuntuembed.NewEmbeddedRuntime(ctx, yuntuembed.Options{
		DataDir:        filepath.Join(dir, "yuntu"),
		ProjectRoot:    filepath.Join("..", "..", "..", "creator"),
		RelaySecretKey: "test-relay-secret-bridge-reserve",
		Enterprise:     bridge,
		Production:     false,
	})
	if err != nil {
		t.Fatalf("init embedded runtime failed: %v", err)
	}
	defer rt.Shutdown(context.Background())
	bridge.SetRuntime(rt)
	srv.SetYuntuHook(bridge)

	op := mustCreateTestUser(t, st, model.User{
		Username:         "bridge_concurrent_user",
		Nickname:         "桥接并发测试",
		Role:             "biz_uploader",
		DeptCode:         "jd",
		BizLine:          "jd_graphic",
		AllowedProjects:  []string{"jd_graphic"},
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    1_000_000,
	}, "Pass123456")
	if err := bridge.SyncUserQuota(ctx, op); err != nil {
		t.Fatalf("sync user quota failed: %v", err)
	}

	const goroutines = 8
	startCh := make(chan struct{})
	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		succeeded   int
		rejected402 int
		winnerRel   func()
	)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		opID := fmt.Sprintf("bridge-op-%d", i)
		go func(oid string) {
			defer wg.Done()
			<-startCh
			code, _, _, rel := srv.reserveActorAiQuota(ctx, op, "gpt-image-2", 0, nil, oid)
			mu.Lock()
			defer mu.Unlock()
			if code == 0 {
				succeeded++
				winnerRel = rel
			} else if code == http.StatusPaymentRequired {
				rejected402++
				rel()
			} else {
				rel()
			}
		}(opID)
	}
	close(startCh)
	wg.Wait()

	if succeeded != 1 || rejected402 != goroutines-1 || winnerRel == nil {
		t.Fatalf("YuntuBridge 8 并发预占期望 1 成功 + 7 次 402，实际 succeeded=%d rejected402=%d", succeeded, rejected402)
	}

	_, reservedDuring, ok := bridge.GetUserQuotaSummary(ctx, op.ID)
	if !ok || reservedDuring != 600_000 {
		winnerRel()
		t.Fatalf("预占期间 GetUserQuotaSummary 应反映 600,000 在途微积分，实际 reserved=%d ok=%v", reservedDuring, ok)
	}

	winnerRel()
	winnerRel()

	_, reservedAfter, ok := bridge.GetUserQuotaSummary(ctx, op.ID)
	if !ok || reservedAfter != 0 {
		t.Fatalf("释放预占后 GetUserQuotaSummary reserved 应回落至 0，实际 reserved=%d ok=%v", reservedAfter, ok)
	}

	code, msg, _, rel2 := srv.reserveActorAiQuota(ctx, op, "gpt-image-2", 0, nil, "bridge-after-release")
	if code != 0 {
		t.Fatalf("YuntuBridge 释放预占后再次申请应成功，实际 code=%d msg=%q", code, msg)
	}
	rel2()
}

func TestJdAiEndpointsRejectZeroQuotaSupplier(t *testing.T) {
	srv, st, jwtSecret := setupTestServer(t)
	handler := srv.Handler()
	srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

	var upstreamHits atomic.Int32
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"items\":[]}"}}],"data":[{"url":"https://example.invalid/out.png"}]}`))
	}))
	defer mockUpstream.Close()

	// 注册商业付费网关站点（覆盖对话、绘图、视频、TTS）
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "mock-paid-relay",
		BaseURL:         mockUpstream.URL,
		APIKey:          "sk-paid-test",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"glm-5.3-flash", "gemini-4-hydrogen", "gpt-image-2", "gpt-image-2.6-sunburst", "magi-2", "speech-2.8-hd"},
		AllowAnyModel:   true,
		Priority:        10,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("save mock relay site failed: %v", err)
	}

	// 创建 0 额度外部合作供应商账号（拥有 jd_graphic 与 jd_video 权限）
	supplier := mustCreateTestUser(t, st, model.User{
		Username:         "zero_quota_supplier",
		Nickname:         "零额度供应商",
		Role:             "biz_uploader",
		DeptCode:         "supplier",
		BizLine:          "jd_graphic",
		ProjectScopes:    "jd_graphic,jd_video",
		AllowedProjects:  []string{"jd_graphic", "jd_video"},
		OrgID:            2,
		OrgName:          "测试供应商机构",
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    0,
		Status:           1,
	}, "Pass1234!")
	if err := st.UpdateUserYuntuQuota(supplier.ID, true, 0); err != nil {
		t.Fatalf("force zero quota failed: %v", err)
	}
	supTok := mustSignToken(t, jwtSecret, supplier)

	var imgBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 120, G: 150, B: 200, A: 255})
		}
	}
	_ = jpeg.Encode(&imgBuf, img, &jpeg.Options{Quality: 85})
	sampleImgURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(imgBuf.Bytes())

	graphicSkuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "100990001111",
		SkuName:       "零额度测试防风冲锋衣",
		CatL1:         "运动户外",
		CatL2:         "户外服饰",
		CatL3:         "冲锋衣裤",
		MaxCount:      3,
		AssignDate:    "2026-12-10",
		CollectStatus: "manual",
		CoverURL:      sampleImgURI,
		MainImages:    []string{sampleImgURI},
		OrgID:         supplier.OrgID,
		OrgName:       supplier.OrgName,
	})
	if err != nil {
		t.Fatalf("save graphic sku failed: %v", err)
	}

	videoSkuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "video",
		SkuID:         "100990002222",
		SkuName:       "零额度测试视频跑鞋",
		CatL1:         "运动户外",
		CatL2:         "运动鞋",
		CatL3:         "跑步鞋",
		MaxCount:      3,
		AssignDate:    "2026-12-10",
		CollectStatus: "manual",
		CoverURL:      sampleImgURI,
		MainImages:    []string{sampleImgURI},
		OrgID:         supplier.OrgID,
		OrgName:       supplier.OrgName,
		Multiview: &model.JdSkuMultiview{
			Status:        "ready",
			LabelMode:     "none",
			HasSide:       true,
			HasBack:       false,
			VerifiedViews: []string{"front", "side"},
			Summary:       "测试视频跑鞋多视图",
			URL:           sampleImgURI,
		},
	})
	if err != nil {
		t.Fatalf("save video sku failed: %v", err)
	}

	cases := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{
			name:   "图文智能筛图",
			method: http.MethodPost,
			path:   fmt.Sprintf("/api/jd/graphic/skus/%d/filter-images", graphicSkuID),
			body:   map[string]any{"mode": "ai"},
		},
		{
			name:   "图文批量智能筛图",
			method: http.MethodPost,
			path:   "/api/jd/graphic/skus/filter-job",
			body:   map[string]any{"mode": "ai", "ids": []int64{graphicSkuID}},
		},
		{
			name:   "图文单品多视图生成",
			method: http.MethodPost,
			path:   fmt.Sprintf("/api/jd/graphic/skus/%d/multiview", graphicSkuID),
			body:   map[string]any{"labelMode": "none"},
		},
		{
			name:   "图文批量多视图生成",
			method: http.MethodPost,
			path:   "/api/jd/graphic/skus/multiview-job",
			body:   map[string]any{"ids": []int64{graphicSkuID}},
		},
		{
			name:   "图文 AI 选题策划",
			method: http.MethodPost,
			path:   fmt.Sprintf("/api/jd/graphic/skus/%d/ai-plan", graphicSkuID),
			body:   map[string]any{},
		},
		{
			name:   "图文 AI 辅助起稿(draft_copy)",
			method: http.MethodPost,
			path:   "/api/jd/graphic/ai-assist",
			body:   map[string]any{"mode": "draft_copy", "skuPoolId": graphicSkuID, "slotIndex": 1, "directionTag": "日常通勤"},
		},
		{
			name:   "图文 AI 辅助提示词(draft_prompts)",
			method: http.MethodPost,
			path:   "/api/jd/graphic/ai-assist",
			body:   map[string]any{"mode": "draft_prompts", "skuPoolId": graphicSkuID, "slotIndex": 1, "directionTag": "日常通勤"},
		},
		{
			name:   "图文 AI 辅助生图打样(sample_image)",
			method: http.MethodPost,
			path:   "/api/jd/graphic/ai-assist",
			body:   map[string]any{"mode": "sample_image", "skuPoolId": graphicSkuID, "slotIndex": 1, "directionTag": "日常通勤"},
		},
		{
			name:   "图文 AI 辅助审稿(audit_review)",
			method: http.MethodPost,
			path:   "/api/jd/graphic/ai-assist",
			body:   map[string]any{"mode": "audit_review", "skuPoolId": graphicSkuID, "title": "测试标题", "bodyText": "测试正文"},
		},
		{
			name:   "图文自动流水线入队",
			method: http.MethodPost,
			path:   "/api/jd/graphic/skus/auto-produce",
			body:   map[string]any{"ids": []int64{graphicSkuID}, "stage": "all"},
		},
		{
			name:   "视频智能筛图",
			method: http.MethodPost,
			path:   fmt.Sprintf("/api/jd/video/skus/%d/filter-images", videoSkuID),
			body:   map[string]any{"mode": "ai"},
		},
		{
			name:   "视频单品多视图生成",
			method: http.MethodPost,
			path:   fmt.Sprintf("/api/jd/video/skus/%d/multiview", videoSkuID),
			body:   map[string]any{"labelMode": "none"},
		},
		{
			name:   "视频单品生成",
			method: http.MethodPost,
			path:   fmt.Sprintf("/api/jd/video/skus/%d/generate-video", videoSkuID),
			body:   map[string]any{"audioMode": "voiceover"},
		},
		{
			name:   "视频批量队列生成",
			method: http.MethodPost,
			path:   "/api/jd/video/batch-job",
			body:   map[string]any{"skuPoolIds": []int64{videoSkuID}, "audioMode": "voiceover"},
		},
		{
			name:   "视频自动流水线入队",
			method: http.MethodPost,
			path:   "/api/jd/video/skus/auto-produce",
			body:   map[string]any{"ids": []int64{videoSkuID}, "stage": "all"},
		},
		{
			name:   "视频音色池 TTS 试听",
			method: http.MethodPost,
			path:   "/api/jd/video/voice-pool/preview",
			body:   map[string]any{"voicePoolId": "mm_f1", "text": "防风防水，通勤徒步都好穿。"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doJSONRequest(t, handler, tc.method, tc.path, supTok, tc.body)
			if rec.Code != http.StatusPaymentRequired {
				t.Fatalf("[%s] %s %s 期望 402 Payment Required，实际=%d body=%s", tc.name, tc.method, tc.path, rec.Code, rec.Body.String())
			}
			var reply apiReply
			if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
				t.Fatalf("[%s] 响应非合法 JSON: %v body=%s", tc.name, err, rec.Body.String())
			}
			if reply.Success || reply.Code != http.StatusPaymentRequired {
				t.Fatalf("[%s] 响应体 code/success 异常: %+v", tc.name, reply)
			}
		})
	}

	if got := upstreamHits.Load(); got != 0 {
		t.Fatalf("0 额度供应商被拦截后上游网关应收到 0 次调用，实际=%d", got)
	}
}
