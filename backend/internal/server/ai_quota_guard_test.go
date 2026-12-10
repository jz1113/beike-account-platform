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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	yuntuembed "beike.local/cloud/src/backend/embed"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

var (
	_ YuntuQuotaReserver = (*YuntuBridge)(nil)
	_ yuntuQuotaRebinder = (*YuntuBridge)(nil)
)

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

	// 额外创建 1 条已就绪多视图但未写视觉摘要的图文 SKU + 1 条环境空镜资产，用于验证 generate-post 与未命中缓存的 preview-prompt VLM 门禁
	envFilePath := filepath.Join(st.JdVisualAssetsDir(), model.JdVisualAssetKindEnvSheet, "env_zero_quota.jpg")
	if mkErr := os.MkdirAll(filepath.Dir(envFilePath), 0o755); mkErr != nil {
		t.Fatalf("mkdir env asset dir failed: %v", mkErr)
	}
	if wErr := os.WriteFile(envFilePath, imgBuf.Bytes(), 0o644); wErr != nil {
		t.Fatalf("write env asset failed: %v", wErr)
	}
	if _, _, vErr := st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{
		{
			AssetUID:     "env_zero_quota_1",
			AssetKind:    model.JdVisualAssetKindEnvSheet,
			Title:        "城市街头日景空镜",
			Slot:         "ENV_CLEAN",
			FilePath:     envFilePath,
			FileURL:      "/api/jd/graphic/visual-assets/files/env_sheet/env_zero_quota.jpg",
			SceneGroupID: "sg_zero_quota",
			ViewIndex:    1,
			EnvVariant:   "single",
			SpaceEnv:     "outdoor",
			SceneUsage:   "human",
			LightingTag:  "daylight",
			ProductMode:  "wearable",
			Enabled:      true,
		},
	}); vErr != nil {
		t.Fatalf("upsert env asset failed: %v", vErr)
	}
	if _, sErr := st.RefreshJdVisualAssetsSnapshot(); sErr != nil {
		t.Fatalf("refresh visual snapshot failed: %v", sErr)
	}

	graphicReadySkuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "100990003333",
		SkuName:       "零额度测试已有多视图冲锋衣",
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
		Multiview: &model.JdSkuMultiview{
			Status:        "ready",
			LabelMode:     "none",
			HasSide:       true,
			HasBack:       false,
			VerifiedViews: []string{"front", "side"},
			Summary:       "",
			URL:           sampleImgURI,
		},
	})
	if err != nil {
		t.Fatalf("save graphic ready sku failed: %v", err)
	}

	// 创建 1 条归属该供应商的视频成片 + 本地 raw_clean.mp4，用于验证 POST /api/jd/video/items/{id}/remux 口播 402 门禁
	remuxContentID, err := st.SaveJdContent(model.JdContentItem{
		BizType:      "video",
		SkuPoolID:    videoSkuID,
		SkuID:        "100990002222",
		ProductName:  "零额度测试视频跑鞋",
		Title:        "日常通勤跑鞋上脚实测",
		BodyText:     "这双跑鞋回弹轻便，通勤快走和周末慢跑都很跟脚。",
		Category:     "运动户外/运动鞋/跑步鞋",
		SlotIndex:    1,
		OrgID:        supplier.OrgID,
		OrgName:      supplier.OrgName,
		UploaderID:   supplier.ID,
		UploaderName: supplier.Nickname,
	})
	if err != nil {
		t.Fatalf("save video content for remux failed: %v", err)
	}
	remuxDir := filepath.Join(st.DataDir(), "jd", fmt.Sprintf("%d", remuxContentID), "composed")
	if mkErr := os.MkdirAll(remuxDir, 0o755); mkErr != nil {
		t.Fatalf("mkdir remux dir failed: %v", mkErr)
	}
	if wErr := os.WriteFile(filepath.Join(remuxDir, "raw_clean.mp4"), make([]byte, 2048), 0o644); wErr != nil {
		t.Fatalf("write raw_clean.mp4 failed: %v", wErr)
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
			name:   "图文单品成篇(generate-post)",
			method: http.MethodPost,
			path:   fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", graphicReadySkuID),
			body:   map[string]any{"slotIndex": 1, "mode": "grid", "useVisualAssets": false, "imageModel": "gpt-image-2"},
		},
		{
			name:   "图文编排预演未命中缓存VLM(preview-prompt)",
			method: http.MethodPost,
			path:   fmt.Sprintf("/api/jd/graphic/skus/%d/preview-prompt", graphicReadySkuID),
			body:   map[string]any{"slotIndex": 1, "mode": "grid", "useVisualAssets": true},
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
		{
			name:   "视频口播重压(remux)",
			method: http.MethodPost,
			path:   fmt.Sprintf("/api/jd/video/items/%d/remux", remuxContentID),
			body: map[string]any{
				"audioMode":     "voiceover",
				"title":         "日常通勤跑鞋上脚实测真轻便",
				"voiceoverText": "平时早晚通勤要走不少路，这双跑鞋穿在脚上轻便贴脚，鞋底回弹软硬合适，上下楼梯或者赶公交都不容易觉得累脚，鞋面透气日常配长裤也很耐看。",
				"overlayBadges": []string{"通勤轻弹跑鞋"},
			},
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

func TestAsyncSampleImageHoldsReservationUntilObserverTerminal(t *testing.T) {
	t.Run("普通Hook异步在途持锁并在SUCCEEDED与FAILED终态自动释放", func(t *testing.T) {
		srv, st, jwtSecret := setupTestServer(t)
		handler := srv.Handler()
		srv.estimateQuotaFn = func(string) int64 { return 600_000 }
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

		var (
			submitHits atomic.Int32
			pollModeMu sync.Mutex
			pollStatus = "RUNNING"
		)
		setPollStatus := func(s string) {
			pollModeMu.Lock()
			pollStatus = s
			pollModeMu.Unlock()
		}
		getPollStatus := func() string {
			pollModeMu.Lock()
			defer pollModeMu.Unlock()
			return pollStatus
		}

		mockAsyncGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v1/images/generations"):
				n := submitHits.Add(1)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"task_id": fmt.Sprintf("up-async-%d", n),
				})
			case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/v1/images/tasks/"):
				switch getPollStatus() {
				case "SUCCEEDED":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status": "SUCCEEDED",
						"data":   []map[string]any{{"url": "https://example.invalid/async-ok.png"}},
					})
				case "FAILED":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status": "FAILED",
						"error":  map[string]any{"message": "mock upstream failure"},
					})
				default:
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status": "RUNNING",
					})
				}
			default:
				http.NotFound(w, r)
			}
		}))
		defer mockAsyncGW.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "mock-async-image-relay",
			BaseURL:         mockAsyncGW.URL,
			APIKey:          "sk-async-test",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"gpt-image-2", "gpt-image-2.6-sunburst"},
			AllowAnyModel:   true,
			Priority:        1,
			Enabled:         true,
		}); err != nil {
			t.Fatalf("save async site failed: %v", err)
		}

		user := mustCreateTestUser(t, st, model.User{
			Username:         "async_sample_user",
			Nickname:         "异步打样用户",
			Role:             "biz_uploader",
			DeptCode:         "jd",
			BizLine:          "jd_graphic",
			AllowedProjects:  []string{"jd_graphic"},
			OrgID:            1,
			OrgName:          "平台内部",
			HasExplicitYuntu: true,
			YuntuEnabled:     true,
			AiQuotaMicros:    1_000_000,
			Status:           1,
		}, "Pass1234!")
		tok := mustSignToken(t, jwtSecret, user)

		// 1. 首次提交异步 sample_image，HTTP 200 返回 RUNNING，预占不得在 HTTP 返回时提前释放
		rec1 := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/ai-assist", tok, map[string]any{
			"mode":        "sample_image",
			"imagePrompt": "实拍防风外套通勤场景",
		})
		if rec1.Code != http.StatusOK {
			t.Fatalf("首次异步 sample_image 期望 200，实际=%d body=%s", rec1.Code, rec1.Body.String())
		}
		var reply1 struct {
			Success bool         `json:"success"`
			Data    model.AiTask `json:"data"`
		}
		if err := json.Unmarshal(rec1.Body.Bytes(), &reply1); err != nil || !reply1.Success {
			t.Fatalf("解析首次响应失败: err=%v body=%s", err, rec1.Body.String())
		}
		if reply1.Data.Status != "RUNNING" || reply1.Data.TaskID == "" {
			t.Fatalf("期望返回 RUNNING 异步任务，实际 status=%q taskId=%q", reply1.Data.Status, reply1.Data.TaskID)
		}
		if gotPending := srv.getLocalPendingQuotaMicros(user.ID); gotPending != 600_000 {
			t.Fatalf("异步 sample_image 返回后应持续持有 600,000 预占，实际=%d", gotPending)
		}

		// 2. 在首个异步任务仍为 RUNNING 期间，连续发起第 2 次请求必须被 402 拦断且不发上游请求
		rec2 := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/ai-assist", tok, map[string]any{
			"mode":        "sample_image",
			"imagePrompt": "连续超支试探请求",
		})
		if rec2.Code != http.StatusPaymentRequired {
			t.Fatalf("在途异步任务未终态前第 2 次请求应被 402 拦截，实际=%d body=%s", rec2.Code, rec2.Body.String())
		}
		if submitHits.Load() != 1 {
			t.Fatalf("被拦截后上游生图接口不应收到第 2 次调用，实际=%d", submitHits.Load())
		}

		// 3. 推进任务至 SUCCEEDED，通过任务查询接口触发 RefreshAiTask -> InstallAiTaskBillingObserver 自动释放
		setPollStatus("SUCCEEDED")
		pollRec1 := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/ai-tasks/"+reply1.Data.TaskID, tok, nil)
		if pollRec1.Code != http.StatusOK {
			t.Fatalf("轮询异步任务失败: code=%d body=%s", pollRec1.Code, pollRec1.Body.String())
		}
		if gotPending := srv.getLocalPendingQuotaMicros(user.ID); gotPending != 0 {
			t.Fatalf("任务进入 SUCCEEDED 后观察者应自动释放预占至 0，实际=%d", gotPending)
		}

		// 4. 释放后再次提交第 2 个异步任务，随后推进至 FAILED，同样验证观察者幂等释放
		setPollStatus("RUNNING")
		rec3 := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/ai-assist", tok, map[string]any{
			"mode":        "sample_image",
			"imagePrompt": "释放后再次打样",
		})
		if rec3.Code != http.StatusOK {
			t.Fatalf("SUCCEEDED 释放后再次提交应成功，实际=%d body=%s", rec3.Code, rec3.Body.String())
		}
		var reply3 struct {
			Data model.AiTask `json:"data"`
		}
		_ = json.Unmarshal(rec3.Body.Bytes(), &reply3)
		if gotPending := srv.getLocalPendingQuotaMicros(user.ID); gotPending != 600_000 {
			t.Fatalf("第 2 个异步任务在途应持有 600,000 预占，实际=%d", gotPending)
		}

		setPollStatus("FAILED")
		pollRec3 := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/ai-tasks/"+reply3.Data.TaskID, tok, nil)
		if pollRec3.Code != http.StatusOK {
			t.Fatalf("轮询 FAILED 任务失败: code=%d body=%s", pollRec3.Code, pollRec3.Body.String())
		}
		if gotPending := srv.getLocalPendingQuotaMicros(user.ID); gotPending != 0 {
			t.Fatalf("任务进入 FAILED 后观察者应自动释放预占至 0，实际=%d", gotPending)
		}
	})

	t.Run("YuntuBridge异步重绑定与观察者终态释放", func(t *testing.T) {
		dir := t.TempDir()
		st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(dir, "async_bridge.db"), DataDir: dir})
		if err != nil {
			t.Fatalf("init store failed: %v", err)
		}
		defer st.Close()

		const secret = "test-jwt-secret-async-bridge"
		srv := New(st, secret, "")
		srv.estimateQuotaFn = func(string) int64 { return 600_000 }
		bridge := NewYuntuBridge(srv)
		ctx := t.Context()
		rt, err := yuntuembed.NewEmbeddedRuntime(ctx, yuntuembed.Options{
			DataDir:        filepath.Join(dir, "yuntu"),
			ProjectRoot:    filepath.Join("..", "..", "..", "creator"),
			RelaySecretKey: "test-relay-secret-async-bridge",
			Enterprise:     bridge,
			Production:     false,
		})
		if err != nil {
			t.Fatalf("init embedded runtime failed: %v", err)
		}
		defer rt.Shutdown(context.Background())
		bridge.SetRuntime(rt)
		srv.SetYuntuHook(bridge)
		handler := srv.Handler()

		var doneFlag atomic.Bool
		mockAsyncGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v1/images/generations") {
				_ = json.NewEncoder(w).Encode(map[string]any{"task_id": "up-bridge-async-1"})
				return
			}
			if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/v1/images/tasks/") {
				if doneFlag.Load() {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status": "FAILED",
						"error":  map[string]any{"message": "async failed"},
					})
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "RUNNING"})
				}
				return
			}
			http.NotFound(w, r)
		}))
		defer mockAsyncGW.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "mock-bridge-async",
			BaseURL:         mockAsyncGW.URL,
			APIKey:          "sk-bridge-async",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"gpt-image-2", "gpt-image-2.6-sunburst"},
			AllowAnyModel:   true,
			Priority:        1,
			Enabled:         true,
		}); err != nil {
			t.Fatalf("save site failed: %v", err)
		}

		op := mustCreateTestUser(t, st, model.User{
			Username:         "bridge_async_user",
			Nickname:         "桥接异步测试员",
			Role:             "biz_uploader",
			DeptCode:         "jd",
			BizLine:          "jd_graphic",
			AllowedProjects:  []string{"jd_graphic"},
			OrgID:            1,
			OrgName:          "平台内部",
			HasExplicitYuntu: true,
			YuntuEnabled:     true,
			AiQuotaMicros:    1_000_000,
			Status:           1,
		}, "Pass1234!")
		if err := bridge.SyncUserQuota(ctx, op); err != nil {
			t.Fatalf("sync quota failed: %v", err)
		}
		tok := mustSignToken(t, secret, op)

		rec1 := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/ai-assist", tok, map[string]any{
			"mode":        "sample_image",
			"imagePrompt": "桥接异步生图",
		})
		if rec1.Code != http.StatusOK {
			t.Fatalf("桥接异步提交失败: code=%d body=%s", rec1.Code, rec1.Body.String())
		}
		var reply1 struct {
			Data model.AiTask `json:"data"`
		}
		_ = json.Unmarshal(rec1.Body.Bytes(), &reply1)

		_, reservedDuring, ok := bridge.GetUserQuotaSummary(ctx, op.ID)
		if !ok || reservedDuring != 600_000 {
			t.Fatalf("桥接异步在途期间 reserved 应保持 600,000，实际=%d ok=%v", reservedDuring, ok)
		}

		// 并发/连续第 2 次请求应返回 402
		rec2 := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/ai-assist", tok, map[string]any{
			"mode":        "sample_image",
			"imagePrompt": "桥接并发拦截验证",
		})
		if rec2.Code != http.StatusPaymentRequired {
			t.Fatalf("桥接在途期间第 2 次请求应返回 402，实际=%d body=%s", rec2.Code, rec2.Body.String())
		}

		// 推进终态并刷新，观察者应自动释放 YuntuBridge 预占
		doneFlag.Store(true)
		pollRec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/ai-tasks/"+reply1.Data.TaskID, tok, nil)
		if pollRec.Code != http.StatusOK {
			t.Fatalf("轮询桥接异步任务失败: code=%d body=%s", pollRec.Code, pollRec.Body.String())
		}
		_, reservedAfter, ok := bridge.GetUserQuotaSummary(ctx, op.ID)
		if !ok || reservedAfter != 0 {
			t.Fatalf("桥接任务终态后观察者应释放 reserved 至 0，实际=%d ok=%v", reservedAfter, ok)
		}
	})
}

func TestStrictSelfHostPropagationAndAutoBuildMultiviewQuotaStatus(t *testing.T) {
	makeSampleImgURI := func() string {
		var buf bytes.Buffer
		im := image.NewRGBA(image.Rect(0, 0, 120, 120))
		for y := 0; y < 120; y++ {
			for x := 0; x < 120; x++ {
				im.SetRGBA(x, y, color.RGBA{R: 130, G: 160, B: 210, A: 255})
			}
		}
		_ = jpeg.Encode(&buf, im, &jpeg.Options{Quality: 85})
		return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	}

	t.Run("filterJdSkuImagesByBiz透传forcedSiteID不穿透高优先级商业付费站", func(t *testing.T) {
		srv, st, jwtSecret := setupTestServer(t)
		handler := srv.Handler()
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

		var paidHits, selfHostHits atomic.Int32
		paidGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			paidHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": `{"items":[{"index":1,"keep":true,"role":"primary","reason":"ok"}]}`}}},
			})
		}))
		defer paidGW.Close()

		selfHostGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/health" {
				_, _ = w.Write([]byte(`{"status":"ok","model":"minimax-h3-image"}`))
				return
			}
			selfHostHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": `{"items":[{"index":1,"keep":true,"role":"primary","reason":"自建核验通过"}],"summary":"ok"}`}}},
			})
		}))
		defer selfHostGW.Close()

		// 商业站优先级更低(数值更小=优先级更高=200 vs 100，按 MatchSitesForModel 降序取最大 Priority，故给自建站设为 150、商业站设 100 让自建站被 isSelfHostRouteLiveForModel 选中，
		// 同时把项目默认 ImageFilterSiteID 指到商业付费站，验证 forcedSiteID 必须覆盖项目默认商业站点！)
		paidSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "商业付费筛图站",
			BaseURL:         paidGW.URL,
			APIKey:          "sk-paid-filter",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"minimax-h3-image"},
			AllowAnyModel:   true,
			Priority:        100,
			Enabled:         true,
		})
		if err != nil {
			t.Fatalf("save paid site failed: %v", err)
		}
		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "自建免费筛图站",
			BaseURL:         selfHostGW.URL,
			APIKey:          "none",
			ProtocolMode:    "minimax_h3",
			Region:          "cn",
			SupportedModels: []string{"minimax-h3-image"},
			Priority:        150,
			Enabled:         true,
		}); err != nil {
			t.Fatalf("save self-host site failed: %v", err)
		}

		// 配置项目筛图模型指向 minimax-h3-image，默认绑定站点有意指向商业付费站（测试 0 额度能否通过 forcedSiteID 纠偏至自建站）
		admin := mustCreateTestUser(t, st, model.User{
			Username: "filter_cfg_admin", Nickname: "超管", Role: "admin", Status: 1,
		}, "Pass1234!")
		_, _ = callAs(t, srv.handleUpdateAiProject, admin, http.MethodPut, "/api/datacenter/projects/jd_graphic", map[string]any{
			"aiEnabled":      true,
			"aiCapabilities": []string{"multimodal", "image"},
			"aiConfig": map[string]any{
				"imageFilterModel":  "minimax-h3-image",
				"imageFilterSiteId": paidSiteID,
			},
		}, map[string]string{"projectKey": "jd_graphic"})

		zeroUser := mustCreateTestUser(t, st, model.User{
			Username:         "zero_filter_selfhost",
			Nickname:         "零额度自建筛图",
			Role:             "biz_uploader",
			DeptCode:         "jd",
			BizLine:          "jd_graphic",
			AllowedProjects:  []string{"jd_graphic"},
			OrgID:            1,
			OrgName:          "平台内部",
			HasExplicitYuntu: true,
			YuntuEnabled:     true,
			AiQuotaMicros:    0,
			Status:           1,
		}, "Pass1234!")
		if err := st.UpdateUserYuntuQuota(zeroUser.ID, true, 0); err != nil {
			t.Fatalf("set zero quota failed: %v", err)
		}
		// 让自建站成为默认优先路由（preferredSiteID=0 匹配到 selfHost，因此将项目配置中的 imageFilterSiteId 清 0，而商业站设为更高优先级但非 preferred，
		// 等等：为直接验证 filterJdSkuImagesByBiz 将 forcedSiteID 透传至 FilterOneJdSkuWithAIForProject，确保商业站绝不被命中）
		_, _ = callAs(t, srv.handleUpdateAiProject, admin, http.MethodPut, "/api/datacenter/projects/jd_graphic", map[string]any{
			"aiEnabled":      true,
			"aiCapabilities": []string{"multimodal", "image"},
			"aiConfig": map[string]any{
				"imageFilterModel": "minimax-h3-image",
			},
		}, map[string]string{"projectKey": "jd_graphic"})

		imgURI := makeSampleImgURI()
		skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			BizType:       "graphic",
			SkuID:         "10077001122",
			SkuName:       "自建筛图透传测试外套",
			MaxCount:      2,
			AssignDate:    "2026-12-10",
			CollectStatus: "manual",
			CoverURL:      imgURI,
			MainImages:    []string{imgURI},
			OrgID:         1,
			OrgName:       "平台内部",
		})
		if err != nil {
			t.Fatalf("save sku failed: %v", err)
		}

		tok := mustSignToken(t, jwtSecret, zeroUser)
		rec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/filter-images", skuID), tok, map[string]any{"mode": "ai"})
		if rec.Code != http.StatusOK {
			t.Fatalf("0 额度命中在线自建站筛图期望 200，实际=%d body=%s", rec.Code, rec.Body.String())
		}
		if paidHits.Load() != 0 {
			t.Fatalf("商业付费站不应被 0 额度用户穿透，实际 paidHits=%d", paidHits.Load())
		}
		if selfHostHits.Load() == 0 {
			t.Fatalf("期望路由命中自建站，实际 selfHostHits=%d", selfHostHits.Load())
		}

		// 进一步反向证明：将商业付费站设为更高优先级并绑定为项目默认 ImageFilterSiteID，
		// 在已预占且注入 StrictSelfHostRoute(自建站) 的上下文中调用 FilterOneJdSkuWithAIForProject，
		// 仍必须严格命中自建站且绝不穿透商业付费站。
		highPaidSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "更高优先级商业筛图站",
			BaseURL:         paidGW.URL,
			APIKey:          "sk-paid-high",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"minimax-h3-image"},
			AllowAnyModel:   true,
			Priority:        999,
			Enabled:         true,
		})
		if err != nil {
			t.Fatalf("save high priority paid site failed: %v", err)
		}
		_, _ = callAs(t, srv.handleUpdateAiProject, admin, http.MethodPut, "/api/datacenter/projects/jd_graphic", map[string]any{
			"aiEnabled":      true,
			"aiCapabilities": []string{"multimodal", "image"},
			"aiConfig": map[string]any{
				"imageFilterModel":  "minimax-h3-image",
				"imageFilterSiteId": highPaidSiteID,
			},
		}, map[string]string{"projectKey": "jd_graphic"})

		sitesAfter, _ := st.ListAiProviderSites(true)
		var selfSiteID int64
		for _, stItem := range sitesAfter {
			if stItem.Name == "自建免费筛图站" {
				selfSiteID = stItem.ID
				break
			}
		}
		skuFresh, _ := st.GetJdSkuPoolItem(skuID)
		beforeSelf := selfHostHits.Load()
		forcedCtx := withJdStrictSelfHostRoute(withJdQuotaAlreadyReserved(context.Background()), selfSiteID, srv.nonSelfHostSiteIDs())
		if _, _, _, _, _, fErr := srv.FilterOneJdSkuWithAIForProject(forcedCtx, "jd_graphic", skuFresh, "minimax-h3-image", "tester", "127.0.0.1"); fErr != nil {
			t.Fatalf("带 StrictSelfHostRoute 调用筛图失败: %v", fErr)
		}
		if paidHits.Load() != 0 {
			t.Fatalf("StrictSelfHostRoute 应覆盖项目默认高优商业站，实际 paidHits=%d", paidHits.Load())
		}
		if selfHostHits.Load() <= beforeSelf {
			t.Fatalf("期望继续命中自建站，before=%d after=%d", beforeSelf, selfHostHits.Load())
		}
	})

	t.Run("ExecuteJdVideoJob读取StrictSelfHost阻断穿透商业付费站", func(t *testing.T) {
		srv, st, _ := setupTestServer(t)

		var paidHits atomic.Int32
		paidGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			paidHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"url": "https://example.invalid/paid.png"}},
			})
		}))
		defer paidGW.Close()

		selfHostGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/health" {
				_, _ = w.Write([]byte(`{"status":"ok","model":"minimax-h3-image"}`))
				return
			}
			http.NotFound(w, r)
		}))
		defer selfHostGW.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "商业视频与首镜站",
			BaseURL:         paidGW.URL,
			APIKey:          "sk-paid-video",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"gpt-image-2.6-sunburst", "magi-2"},
			AllowAnyModel:   true,
			Priority:        100,
			Enabled:         true,
		}); err != nil {
			t.Fatalf("save paid video site failed: %v", err)
		}
		selfHostSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "自建H3站",
			BaseURL:         selfHostGW.URL,
			APIKey:          "none",
			ProtocolMode:    "minimax_h3",
			Region:          "cn",
			SupportedModels: []string{"minimax-h3-image"},
			Priority:        150,
			Enabled:         true,
		})
		if err != nil {
			t.Fatalf("save selfhost site failed: %v", err)
		}

		imgURI := makeSampleImgURI()
		skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			BizType:       "video",
			SkuID:         "10077009988",
			SkuName:       "StrictSelfHost视频隔离测试夹克",
			CatL1:         "运动户外",
			CatL2:         "户外服饰",
			CatL3:         "冲锋衣裤",
			MaxCount:      2,
			AssignDate:    "2026-12-10",
			CollectStatus: "manual",
			CoverURL:      imgURI,
			MainImages:    []string{imgURI},
			OrgID:         1,
			OrgName:       "平台内部",
			Multiview: &model.JdSkuMultiview{
				Status:        "ready",
				LabelMode:     "none",
				HasSide:       true,
				HasBack:       false,
				VerifiedViews: []string{"front", "side"},
				Summary:       "测试夹克多视图",
				URL:           imgURI,
			},
		})
		if err != nil {
			t.Fatalf("save video sku failed: %v", err)
		}

		jobID, err := st.CreateJdVideoJob(model.JdVideoJob{
			JobCode:     "JDV-STRICT-1",
			SkuPoolID:   skuID,
			SkuID:       "10077009988",
			OrgID:       1,
			SlotIndex:   1,
			Status:      "PENDING",
			AudioMode:   "voiceover",
			CreatorID:   1,
			CreatorName: "tester",
		})
		if err != nil {
			t.Fatalf("create video job failed: %v", err)
		}

		strictCtx := withJdStrictSelfHostRoute(context.Background(), selfHostSiteID, srv.nonSelfHostSiteIDs())
		strictCtx = withJdQuotaAlreadyReserved(strictCtx)
		_, execErr := srv.ExecuteJdVideoJob(strictCtx, jobID, JdVideoExecOptions{
			ImageModel: "gpt-image-2.6-sunburst",
			ClientIP:   "127.0.0.1",
		})
		if execErr == nil {
			t.Fatal("StrictSelfHost 模式下商业模型请求必须失败拦截，但 ExecuteJdVideoJob 返回 nil")
		}
		if paidHits.Load() != 0 {
			t.Fatalf("StrictSelfHost 模式下 ExecuteJdVideoJob Stage1 绝不能穿透调用商业付费站，实际 paidHits=%d", paidHits.Load())
		}

		// 预置 Stage 1 keyframe.png，直达 Stage 2 SubmitVideoGeneration，同样验证绝不穿透商业视频站
		job2ID, err := st.CreateJdVideoJob(model.JdVideoJob{
			JobCode:     "JDV-STRICT-2",
			SkuPoolID:   skuID,
			SkuID:       "10077009988",
			OrgID:       1,
			SlotIndex:   2,
			Status:      "PENDING",
			AudioMode:   "ambient_bgm",
			CreatorID:   1,
			CreatorName: "tester",
		})
		if err != nil {
			t.Fatalf("create video job2 failed: %v", err)
		}
		job2Dir := filepath.Join(st.DataDir(), "jd_video_jobs", fmt.Sprintf("%d", job2ID))
		if mkErr := os.MkdirAll(job2Dir, 0o755); mkErr != nil {
			t.Fatalf("mkdir job2Dir failed: %v", mkErr)
		}
		rawKF, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(imgURI, "data:image/jpeg;base64,"))
		if wErr := os.WriteFile(filepath.Join(job2Dir, "keyframe.png"), rawKF, 0o644); wErr != nil {
			t.Fatalf("write keyframe failed: %v", wErr)
		}
		job2, _ := st.GetJdVideoJob(job2ID)
		job2.KeyframeURL = fmt.Sprintf("/api/jd/video/jobs/%d/keyframes/keyframe.png", job2ID)
		if uErr := st.UpdateJdVideoJob(*job2); uErr != nil {
			t.Fatalf("update job2 keyframe failed: %v", uErr)
		}
		_, execErr2 := srv.ExecuteJdVideoJob(strictCtx, job2ID, JdVideoExecOptions{
			ImageModel: "gpt-image-2.6-sunburst",
			ClientIP:   "127.0.0.1",
		})
		if execErr2 == nil {
			t.Fatal("StrictSelfHost 模式下 Stage 2 商业视频模型必须失败拦截，但 ExecuteJdVideoJob 返回 nil")
		}
		if paidHits.Load() != 0 {
			t.Fatalf("StrictSelfHost 模式下 ExecuteJdVideoJob Stage2 绝不能穿透调用商业付费站，实际 paidHits=%d", paidHits.Load())
		}
	})

	t.Run("GenerateOneJdSkuPost自动补全多视图保留402与503状态码", func(t *testing.T) {
		srv, st, _ := setupTestServer(t)

		user := mustCreateTestUser(t, st, model.User{
			Username:         "post_mv_quota_user",
			Nickname:         "补多视图额度测试",
			Role:             "biz_uploader",
			DeptCode:         "jd",
			BizLine:          "jd_graphic",
			AllowedProjects:  []string{"jd_graphic"},
			OrgID:            1,
			OrgName:          "平台内部",
			HasExplicitYuntu: true,
			YuntuEnabled:     true,
			AiQuotaMicros:    0,
			Status:           1,
		}, "Pass1234!")
		if err := st.UpdateUserYuntuQuota(user.ID, true, 0); err != nil {
			t.Fatalf("set zero quota failed: %v", err)
		}

		imgURI := makeSampleImgURI()
		skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			BizType:       "graphic",
			SkuID:         "10077005544",
			SkuName:       "自动补全多视图状态码测试",
			MaxCount:      3,
			AssignDate:    "2026-12-10",
			CollectStatus: "manual",
			CoverURL:      imgURI,
			MainImages:    []string{imgURI},
			OrgID:         1,
			OrgName:       "平台内部",
		})
		if err != nil {
			t.Fatalf("save sku failed: %v", err)
		}
		sku, _ := st.GetJdSkuPoolItem(skuID)

		// 场景 1：账本可用且 0 额度，传入预检 route 跳过外层直达 AutoBuildMultiview -> 必须返回 402 而非 502
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})
		ctx402 := withJdPostResolvedRoute(context.Background(), jdPostImageRoute{imageModel: "gpt-image-2"})
		_, status402, err402 := srv.GenerateOneJdSkuPost(ctx402, *sku, JdAutoGeneratePostReq{
			SlotIndex:          1,
			AutoBuildMultiview: true,
		}, user.ID, user.OrgID, user.OrgName, user.Nickname, "127.0.0.1", false)
		if err402 == nil || status402 != http.StatusPaymentRequired {
			t.Fatalf("AutoBuildMultiview 命中额度不足应返回 402，实际 status=%d err=%v", status402, err402)
		}

		// 场景 2：账本不可用（ok=false），传入预检 route 直达 AutoBuildMultiview -> 必须返回 503 而非 502
		srv.SetYuntuHook(&mockQuotaSummaryHook{ok: false})
		ctx503 := withJdPostResolvedRoute(context.Background(), jdPostImageRoute{imageModel: "gpt-image-2"})
		_, status503, err503 := srv.GenerateOneJdSkuPost(ctx503, *sku, JdAutoGeneratePostReq{
			SlotIndex:          2,
			AutoBuildMultiview: true,
		}, user.ID, user.OrgID, user.OrgName, user.Nickname, "127.0.0.1", false)
		if err503 == nil || status503 != http.StatusServiceUnavailable {
			t.Fatalf("AutoBuildMultiview 命中额度服务不可用应返回 503，实际 status=%d err=%v", status503, err503)
		}
	})
}

type blockingUserQuotaHook struct {
	blockUID  int64
	enteredCh chan struct{}
	releaseCh chan struct{}
}

func (h *blockingUserQuotaHook) SyncUserQuota(context.Context, *model.User) error { return nil }
func (h *blockingUserQuotaHook) GetUserQuotaSummary(_ context.Context, userID int64) (int64, int64, bool) {
	if userID == h.blockUID {
		select {
		case h.enteredCh <- struct{}{}:
		default:
		}
		<-h.releaseCh
	}
	return 0, 0, true
}
func (h *blockingUserQuotaHook) SyncChannels(context.Context) error { return nil }
func (h *blockingUserQuotaHook) ConsumeQuota(context.Context, *model.User, int64, string, string, string) error {
	return nil
}
func (h *blockingUserQuotaHook) RecordHostAiTask(context.Context, any) error { return nil }

type zeroQuotaLiveCollectHook struct {
	sampleURI string
}

func (h *zeroQuotaLiveCollectHook) SyncUserQuota(context.Context, *model.User) error { return nil }
func (h *zeroQuotaLiveCollectHook) GetUserQuotaSummary(context.Context, int64) (int64, int64, bool) {
	return 0, 0, true
}
func (h *zeroQuotaLiveCollectHook) SyncChannels(context.Context) error { return nil }
func (h *zeroQuotaLiveCollectHook) ConsumeQuota(context.Context, *model.User, int64, string, string, string) error {
	return nil
}
func (h *zeroQuotaLiveCollectHook) RecordHostAiTask(context.Context, any) error { return nil }
func (h *zeroQuotaLiveCollectHook) CollectEcommerceProduct(_ context.Context, _ *http.Request, _ string, _, _ string, _ bool) (*model.JdSkuPoolItem, int, error) {
	return &model.JdSkuPoolItem{
		CollectedTitle: "零额度采集自动筛图防绕过外套",
		CoverURL:       h.sampleURI,
		MainImages:     []string{h.sampleURI},
		CollectStatus:  "success",
		CollectSource:  "wanbang-live",
		CollectedAt:    time.Now().UnixMilli(),
	}, http.StatusOK, nil
}

func TestCodeReviewHardeningChecks(t *testing.T) {
	makeSampleImgBytes := func() ([]byte, string) {
		var buf bytes.Buffer
		im := image.NewRGBA(image.Rect(0, 0, 120, 160))
		for y := 0; y < 160; y++ {
			for x := 0; x < 120; x++ {
				im.SetRGBA(x, y, color.RGBA{R: 135, G: 165, B: 205, A: 255})
			}
		}
		_ = jpeg.Encode(&buf, im, &jpeg.Options{Quality: 85})
		b := buf.Bytes()
		return b, "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b)
	}

	t.Run("Critical1_ChatStrictSelfHost故障不回退商业付费站", func(t *testing.T) {
		srv, st, jwtSecret := setupTestServer(t)
		handler := srv.Handler()
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

		var paidHits, selfChatHits atomic.Int32
		paidGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			paidHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"items\":[{\"index\":1,\"keep\":true,\"role\":\"primary\"}]}"}}]}`))
		}))
		defer paidGW.Close()

		selfHostGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/health" {
				_, _ = w.Write([]byte(`{"status":"ok","model":"minimax-h3-image"}`))
				return
			}
			selfChatHits.Add(1)
			http.Error(w, "self-host chat 500", http.StatusInternalServerError)
		}))
		defer selfHostGW.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "商业付费对话站",
			BaseURL:         paidGW.URL,
			APIKey:          "sk-paid-fallback",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"minimax-h3-image"},
			AllowAnyModel:   true,
			Priority:        100,
			Enabled:         true,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "自建免费对话站",
			BaseURL:         selfHostGW.URL,
			APIKey:          "none",
			ProtocolMode:    "minimax_h3",
			Region:          "cn",
			SupportedModels: []string{"minimax-h3-image"},
			Priority:        150,
			Enabled:         true,
		}); err != nil {
			t.Fatal(err)
		}

		admin := mustCreateTestUser(t, st, model.User{Username: "c1_admin", Nickname: "超管", Role: "admin", Status: 1}, "Pass1234!")
		_, _ = callAs(t, srv.handleUpdateAiProject, admin, http.MethodPut, "/api/datacenter/projects/jd_graphic", map[string]any{
			"aiEnabled":      true,
			"aiCapabilities": []string{"multimodal", "image"},
			"aiConfig": map[string]any{
				"imageFilterModel": "minimax-h3-image",
				"copywritingModel": "minimax-h3-image",
				"promptGenModel":   "minimax-h3-image",
			},
		}, map[string]string{"projectKey": "jd_graphic"})

		zeroUser := mustCreateTestUser(t, st, model.User{
			Username:         "c1_zero_user",
			Nickname:         "零额度自建故障测试",
			Role:             "biz_uploader",
			DeptCode:         "jd",
			BizLine:          "jd_graphic",
			AllowedProjects:  []string{"jd_graphic"},
			OrgID:            1,
			OrgName:          "平台内部",
			HasExplicitYuntu: true,
			YuntuEnabled:     true,
			AiQuotaMicros:    0,
			Status:           1,
		}, "Pass1234!")
		_ = st.UpdateUserYuntuQuota(zeroUser.ID, true, 0)
		tok := mustSignToken(t, jwtSecret, zeroUser)

		_, imgURI := makeSampleImgBytes()
		skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			BizType: "graphic", SkuID: "10088001111", SkuName: "自建故障隔离测试商品",
			MaxCount: 2, AssignDate: "2026-12-10", CollectStatus: "manual",
			CoverURL: imgURI, MainImages: []string{imgURI}, OrgID: 1, OrgName: "平台内部",
		})
		if err != nil {
			t.Fatal(err)
		}

		// filter-images 与 ai-assist 在自建站返回 500 时都不得回退到商业付费站
		rec1 := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/filter-images", skuID), tok, map[string]any{"mode": "ai"})
		if rec1.Code == http.StatusOK {
			t.Fatalf("自建站返回 500 时 filter-images 不应成功，body=%s", rec1.Body.String())
		}
		rec2 := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/ai-assist", tok, map[string]any{
			"mode": "draft_copy", "skuPoolId": skuID, "slotIndex": 1, "directionTag": "日常通勤",
		})
		if rec2.Code == http.StatusOK {
			t.Fatalf("自建站返回 500 时 ai-assist 不应成功，body=%s", rec2.Body.String())
		}
		if selfChatHits.Load() == 0 {
			t.Fatal("期望至少尝试过自建站，实际 selfChatHits=0")
		}
		if paidHits.Load() != 0 {
			t.Fatalf("自建站故障后商业付费站必须收到 0 次调用，实际 paidHits=%d", paidHits.Load())
		}
	})

	t.Run("Critical2_GeneratePost严格自建模式阻断商业VLM与文案并返回402", func(t *testing.T) {
		srv, st, jwtSecret := setupTestServer(t)
		handler := srv.Handler()
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

		imgBytes, imgURI := makeSampleImgBytes()
		b64Img := base64.StdEncoding.EncodeToString(imgBytes)

		var paidChatHits atomic.Int32
		paidChatGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			paidChatHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"title\":\"不该被调用\",\"body_text\":\"不该被调用\"}"}}]}`))
		}))
		defer paidChatGW.Close()

		selfHostImgGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/health":
				_, _ = w.Write([]byte(`{"status":"ok","model":"minimax-h3-image"}`))
			case "/v1/images/generations":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{{"b64_json": b64Img}},
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer selfHostImgGW.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "商业付费VLM与文案站",
			BaseURL:         paidChatGW.URL,
			APIKey:          "sk-paid-copy",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"glm-5.3-flash", "claude-fable-5-2", "gemini-4-neon"},
			AllowAnyModel:   true,
			Priority:        100,
			Enabled:         true,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "自建免费生图站",
			BaseURL:         selfHostImgGW.URL,
			APIKey:          "none",
			ProtocolMode:    "minimax_h3",
			Region:          "cn",
			SupportedModels: []string{"minimax-h3-image"},
			Priority:        150,
			Enabled:         true,
		}); err != nil {
			t.Fatal(err)
		}

		// 准备空镜视觉资产，确保 Stage-2 VLM 路径会被走到并在 StrictSelfHost 下被跳过
		envPath := filepath.Join(st.JdVisualAssetsDir(), model.JdVisualAssetKindEnvSheet, "c2_env.jpg")
		_ = os.MkdirAll(filepath.Dir(envPath), 0o755)
		_ = os.WriteFile(envPath, imgBytes, 0o644)
		_, _, _ = st.UpsertJdVisualAssetsBatch([]model.JdVisualAssetItem{{
			AssetUID: "c2_env_1", AssetKind: model.JdVisualAssetKindEnvSheet, Title: "户外日景空镜",
			Slot: "ENV_CLEAN", FilePath: envPath, FileURL: "/api/jd/graphic/visual-assets/files/env_sheet/c2_env.jpg",
			SceneGroupID: "sg_c2", ViewIndex: 1, EnvVariant: "single", SpaceEnv: "outdoor", SceneUsage: "human",
			LightingTag: "daylight", ProductMode: "wearable", Enabled: true,
		}})
		_, _ = st.RefreshJdVisualAssetsSnapshot()

		zeroUser := mustCreateTestUser(t, st, model.User{
			Username:         "c2_zero_post_user",
			Nickname:         "零额度成篇测试",
			Role:             "biz_uploader",
			DeptCode:         "jd",
			BizLine:          "jd_graphic",
			AllowedProjects:  []string{"jd_graphic"},
			OrgID:            1,
			OrgName:          "平台内部",
			HasExplicitYuntu: true,
			YuntuEnabled:     true,
			AiQuotaMicros:    0,
			Status:           1,
		}, "Pass1234!")
		_ = st.UpdateUserYuntuQuota(zeroUser.ID, true, 0)
		tok := mustSignToken(t, jwtSecret, zeroUser)

		skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			BizType: "graphic", SkuID: "10088002222", SkuName: "灰蓝通勤防风夹克",
			CatL1: "运动户外", CatL2: "户外服饰", CatL3: "冲锋衣裤",
			MaxCount: 3, AssignDate: "2026-12-10", CollectStatus: "manual",
			CoverURL: imgURI, MainImages: []string{imgURI}, OrgID: 1, OrgName: "平台内部",
			Multiview: &model.JdSkuMultiview{
				Status: "ready", LabelMode: "none", HasSide: true, HasBack: false,
				VerifiedViews: []string{"front", "side"}, Summary: "", URL: imgURI,
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		rec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuID), tok, map[string]any{
			"slotIndex":       1,
			"mode":            "grid",
			"useVisualAssets": true,
			"imageModel":      "minimax-h3-image",
		})
		if rec.Code != http.StatusPaymentRequired {
			t.Fatalf("0 额度 StrictSelfHost 成篇在文案阶段应返回 402，实际=%d body=%s", rec.Code, rec.Body.String())
		}
		if paidChatHits.Load() != 0 {
			t.Fatalf("商业 VLM 与文案站必须收到 0 次调用，实际 paidChatHits=%d", paidChatHits.Load())
		}
	})

	t.Run("Important1_孤儿预占TTL过期惰性淘汰", func(t *testing.T) {
		// 1. Server 本地预占表 TTL 过期自动清理
		srv, _, _ := setupTestServer(t)
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})
		srv.estimateQuotaFn = func(string) int64 { return 600_000 }
		srv.pendingQuotaTTL = 40 * time.Millisecond

		u := &model.User{ID: 701, Username: "ttl_user", AiQuotaMicros: 1_000_000}
		c1, msg1, _, _ := srv.reserveActorAiQuota(context.Background(), u, "gpt-image-2", 0, nil, "orphan-op-1")
		if c1 != 0 {
			t.Fatalf("首次预占应成功，实际 code=%d msg=%q", c1, msg1)
		}
		// 故意不调用 release() 模拟孤儿异步任务；TTL 未过期前第 2 次请求必须返回 402
		c2, _, _, rel2 := srv.reserveActorAiQuota(context.Background(), u, "gpt-image-2", 0, nil, "orphan-op-2")
		rel2()
		if c2 != http.StatusPaymentRequired {
			t.Fatalf("TTL 过期前应拦截第 2 次预占返回 402，实际=%d", c2)
		}

		time.Sleep(60 * time.Millisecond)

		// 过期后应惰性淘汰并清理 opMap，新请求立即成功
		if got := srv.getLocalPendingQuotaMicros(u.ID); got != 0 {
			t.Fatalf("TTL 过期后在途预占应自动归零，实际=%d", got)
		}
		srv.pendingQuotaMu.Lock()
		_, orphanStillTracked := srv.pendingQuotaOpMap["orphan-op-1"]
		srv.pendingQuotaMu.Unlock()
		if orphanStillTracked {
			t.Fatal("TTL 过期后 pendingQuotaOpMap 中的孤儿映射应同步清理")
		}
		c3, msg3, _, rel3 := srv.reserveActorAiQuota(context.Background(), u, "gpt-image-2", 0, nil, "after-ttl-op")
		if c3 != 0 {
			t.Fatalf("TTL 过期后再次预占应成功，实际 code=%d msg=%q", c3, msg3)
		}
		rel3()

		// 2. YuntuBridge 预占表 TTL 过期自动清理
		dir := t.TempDir()
		st, err := store.NewWithConfig(store.Config{DBPath: filepath.Join(dir, "ttl_bridge.db"), DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		srvB := New(st, "jwt-ttl-bridge", "")
		srvB.estimateQuotaFn = func(string) int64 { return 600_000 }
		bridge := NewYuntuBridge(srvB)
		bridge.pendingQuotaTTL = 40 * time.Millisecond
		ctx := t.Context()
		rt, err := yuntuembed.NewEmbeddedRuntime(ctx, yuntuembed.Options{
			DataDir: filepath.Join(dir, "yuntu"), ProjectRoot: filepath.Join("..", "..", "..", "creator"),
			RelaySecretKey: "relay-ttl-bridge", Enterprise: bridge, Production: false,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer rt.Shutdown(context.Background())
		bridge.SetRuntime(rt)
		srvB.SetYuntuHook(bridge)
		op := mustCreateTestUser(t, st, model.User{
			Username: "bridge_ttl_user", Nickname: "桥接TTL测试", Role: "biz_uploader",
			DeptCode: "jd", BizLine: "jd_graphic", AllowedProjects: []string{"jd_graphic"},
			HasExplicitYuntu: true, YuntuEnabled: true, AiQuotaMicros: 1_000_000, Status: 1,
		}, "Pass1234!")
		_ = bridge.SyncUserQuota(ctx, op)

		bc1, bmsg1, _, _ := srvB.reserveActorAiQuota(ctx, op, "gpt-image-2", 0, nil, "bridge-orphan-1")
		if bc1 != 0 {
			t.Fatalf("YuntuBridge 首次预占失败: code=%d msg=%q", bc1, bmsg1)
		}
		time.Sleep(60 * time.Millisecond)
		_, resAfter, ok := bridge.GetUserQuotaSummary(ctx, op.ID)
		if !ok || resAfter != 0 {
			t.Fatalf("YuntuBridge 预占 TTL 过期后 reserved 应归零，实际=%d ok=%v", resAfter, ok)
		}
		bc2, bmsg2, _, relB2 := srvB.reserveActorAiQuota(ctx, op, "gpt-image-2", 0, nil, "bridge-after-ttl")
		if bc2 != 0 {
			t.Fatalf("YuntuBridge 过期后新预占应成功，实际 code=%d msg=%q", bc2, bmsg2)
		}
		relB2()
	})

	t.Run("Important2_按userID分片锁不阻塞不同用户并发预占", func(t *testing.T) {
		srv, _, _ := setupTestServer(t)
		hook := &blockingUserQuotaHook{
			blockUID:  1,
			enteredCh: make(chan struct{}, 1),
			releaseCh: make(chan struct{}),
		}
		srv.SetYuntuHook(hook)
		srv.estimateQuotaFn = func(string) int64 { return 600_000 }

		userA := &model.User{ID: 1, Username: "shard_user_a", AiQuotaMicros: 1_000_000}
		userB := &model.User{ID: 2, Username: "shard_user_b", AiQuotaMicros: 1_000_000}

		doneA := make(chan int, 1)
		go func() {
			code, _, _, rel := srv.reserveActorAiQuota(context.Background(), userA, "gpt-image-2", 0, nil, "op-a")
			rel()
			doneA <- code
		}()

		select {
		case <-hook.enteredCh:
		case <-time.After(2 * time.Second):
			t.Fatal("userA 未能进入 GetUserQuotaSummary")
		}

		// userA 正持分片锁阻塞在慢查询中，不同分片的 userB 必须无阻塞立即完成预占
		doneB := make(chan int, 1)
		go func() {
			code, _, _, rel := srv.reserveActorAiQuota(context.Background(), userB, "gpt-image-2", 0, nil, "op-b")
			rel()
			doneB <- code
		}()

		select {
		case codeB := <-doneB:
			if codeB != 0 {
				close(hook.releaseCh)
				t.Fatalf("不同分片用户 userB 期望立即成功，实际 code=%d", codeB)
			}
		case <-time.After(500 * time.Millisecond):
			close(hook.releaseCh)
			t.Fatal("不同分片用户 userB 被 userA 的慢查询阻塞（未实现按 userID 分片隔离）")
		}

		close(hook.releaseCh)
		if codeA := <-doneA; codeA != 0 {
			t.Fatalf("userA 释放后应返回 0，实际=%d", codeA)
		}
	})

	t.Run("Important3_prepareJdPostImageRoute无条件覆写非零商业targetSiteID", func(t *testing.T) {
		srv, st, _ := setupTestServer(t)
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

		selfHostGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/health" {
				_, _ = w.Write([]byte(`{"status":"ok","model":"minimax-h3-image"}`))
				return
			}
			http.NotFound(w, r)
		}))
		defer selfHostGW.Close()

		paidSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name: "非零商业生图站", BaseURL: "https://paid.example.invalid", APIKey: "sk-paid",
			ProtocolMode: "openai_relay", SupportedModels: []string{"minimax-h3-image"}, Priority: 50, Enabled: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		selfSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name: "在线自建生图站", BaseURL: selfHostGW.URL, APIKey: "none",
			ProtocolMode: "minimax_h3", SupportedModels: []string{"minimax-h3-image"}, Priority: 150, Enabled: true,
		})
		if err != nil {
			t.Fatal(err)
		}

		zeroUser := mustCreateTestUser(t, st, model.User{
			Username: "imp3_zero", Nickname: "覆写站点测试", Role: "biz_uploader",
			DeptCode: "jd", BizLine: "jd_graphic", AllowedProjects: []string{"jd_graphic"},
			HasExplicitYuntu: true, YuntuEnabled: true, AiQuotaMicros: 0, Status: 1,
		}, "Pass1234!")
		_ = st.UpdateUserYuntuQuota(zeroUser.ID, true, 0)

		// 构造一个带非零商业 ImageSiteID 且使用 grid 模式（避免 resolveJdPostImageModelRoute 自动覆盖 targetSiteID）的 resolved 配置
		resolved := resolvedJdGraphicAiConfig{
			ProjectKey:  "jd_graphic",
			AiEnabled:   true,
			ImageModel:  "minimax-h3-image",
			ImageSiteID: paidSiteID,
		}
		// 显式指定模型为 minimax-h3-image 但先给 preferredSiteID 传非零 paidSiteID 的情形：
		// 用普通模型别名或让 resolveJdPostImageModelRoute 落到 ImageSiteID=paidSiteID：
		// 注意 resolveJdPostImageModelRoute 在 wantModel=="minimax-h3-image" 时已选 selfSite，
		// 故用 auto + grid 且 resolved.ImageModel="minimax-h3-image" + ImageSiteID=paidSiteID 触发非零 targetSiteID 覆写！
		// 先让 selfSiteID 支持 "minimax-h3-image" 且作为高优先级匹配站点：
		route, rel, status, rErr := srv.prepareJdPostImageRouteAndQuota(context.Background(), JdAutoGeneratePostReq{
			Mode:       "grid",
			ImageModel: "auto",
		}, resolved, "grid", zeroUser.ID)
		rel()
		// 注意当 resolved.ImageSiteID=paidSiteID 时，isSelfHostRouteLiveForModel(preferredSiteID=paidSiteID) 会优先排 paidSiteID，
		// 但若 paidSiteID 未启用/未匹配或仅自建站匹配，forcedSiteID 会等于 selfSiteID 并强制覆写非零 targetSiteID：
		_ = status
		_ = rErr
		// 将项目默认 ImageSiteID 绑定到一个锁定不支持 minimax-h3-image 的非零商业站点（或停用旧站点 ID），
		// 使 resolveJdPostImageModelRoute 留下非零 route.targetSiteID=otherPaidID，
		// 再由 prepareJdPostImageRouteAndQuota 命中自建站后无条件覆写为 selfSiteID。
		_ = st.DeleteAiProviderSite(paidSiteID)
		otherPaidID, _ := st.SaveAiProviderSite(model.AiProviderSite{
			Name: "其他模型锁定商业站", BaseURL: "https://other.example.invalid", APIKey: "sk-other",
			ProtocolMode: "openai_relay", SupportedModels: []string{"gpt-image-2"}, LockModels: true, Priority: 50, Enabled: true,
		})
		resolved.ImageSiteID = otherPaidID
		route, rel2, status2, rErr2 := srv.prepareJdPostImageRouteAndQuota(context.Background(), JdAutoGeneratePostReq{
			Mode:       "grid",
			ImageModel: "auto",
		}, resolved, "grid", zeroUser.ID)
		defer rel2()
		if rErr2 != nil || status2 != http.StatusOK {
			t.Fatalf("命中在线自建站期望成功返回，实际 status=%d err=%v", status2, rErr2)
		}
		if !route.strictSelfHost || !route.quotaForcedSelfHost || route.targetSiteID != selfSiteID {
			t.Fatalf("期望无条件覆写 targetSiteID=%d 且 strictSelfHost=true、quotaForcedSelfHost=true，实际 targetSiteID=%d strict=%v quotaForced=%v",
				selfSiteID, route.targetSiteID, route.strictSelfHost, route.quotaForcedSelfHost)
		}
	})

	t.Run("Important4_TTS禁止自建兜底且remux校验AiEnabled", func(t *testing.T) {
		srv, st, jwtSecret := setupTestServer(t)
		handler := srv.Handler()
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

		// 即使存在 AllowAnyModel=true 的在线 minimax_h3 站点，商业 TTS 入口也必须拒绝 0 额度返回 402
		selfHostGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/health" {
				_, _ = w.Write([]byte(`{"status":"ok"}`))
				return
			}
			http.NotFound(w, r)
		}))
		defer selfHostGW.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name: "通配自建站", BaseURL: selfHostGW.URL, APIKey: "none",
			ProtocolMode: "minimax_h3", AllowAnyModel: true, Priority: 200, Enabled: true,
		}); err != nil {
			t.Fatal(err)
		}

		zeroUser := mustCreateTestUser(t, st, model.User{
			Username: "imp4_zero_tts", Nickname: "零额度TTS测试", Role: "biz_uploader",
			DeptCode: "jd", BizLine: "jd_video", AllowedProjects: []string{"jd_video"},
			OrgID: 1, OrgName: "平台内部", HasExplicitYuntu: true, YuntuEnabled: true, AiQuotaMicros: 0, Status: 1,
		}, "Pass1234!")
		_ = st.UpdateUserYuntuQuota(zeroUser.ID, true, 0)
		tokZero := mustSignToken(t, jwtSecret, zeroUser)

		cid, err := st.SaveJdContent(model.JdContentItem{
			BizType: "video", SkuID: "10088004444", ProductName: "防风外套",
			Title: "防风外套实测", BodyText: "通勤好穿。", OrgID: 1, OrgName: "平台内部",
			UploaderID: zeroUser.ID, UploaderName: zeroUser.Nickname,
		})
		if err != nil {
			t.Fatal(err)
		}
		remuxDir := filepath.Join(st.DataDir(), "jd", fmt.Sprintf("%d", cid), "composed")
		_ = os.MkdirAll(remuxDir, 0o755)
		_ = os.WriteFile(filepath.Join(remuxDir, "raw_clean.mp4"), make([]byte, 2048), 0o644)

		recPreview := doJSONRequest(t, handler, http.MethodPost, "/api/jd/video/voice-pool/preview", tokZero, map[string]any{
			"voicePoolId": "mm_f1", "text": "试听文本",
		})
		if recPreview.Code != http.StatusPaymentRequired {
			t.Fatalf("TTS 试听即使命中自建兜底也应返回 402，实际=%d body=%s", recPreview.Code, recPreview.Body.String())
		}
		validRemuxPayload := map[string]any{
			"audioMode":     "voiceover",
			"title":         "早晚通勤常穿这件防风外套省心",
			"voiceoverText": "早上出门遇到起风降温，随手抓起这件防风外套穿在身上很利落，领口拉高挡风不勒脖子，平时上下班走动也不闷汗，日常搭卫衣或长裤都很实用耐看。",
			"overlayBadges": []string{"通勤防风外套"},
		}
		recRemux := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/video/items/%d/remux", cid), tokZero, validRemuxPayload)
		if recRemux.Code != http.StatusPaymentRequired {
			t.Fatalf("remux 口播即使命中自建兜底也应返回 402，实际=%d body=%s", recRemux.Code, recRemux.Body.String())
		}

		// 关闭 jd_video 项目 AiEnabled 后，即使有额度的用户调用 remux 口播也应返回 403
		admin := mustCreateTestUser(t, st, model.User{Username: "imp4_admin", Nickname: "超管", Role: "admin", Status: 1}, "Pass1234!")
		_, _ = callAs(t, srv.handleUpdateAiProject, admin, http.MethodPut, "/api/datacenter/projects/jd_video", map[string]any{
			"aiEnabled": false,
		}, map[string]string{"projectKey": "jd_video"})
		richUser := mustCreateTestUser(t, st, model.User{
			Username: "imp4_rich_tts", Nickname: "有额度用户", Role: "biz_uploader",
			DeptCode: "jd", BizLine: "jd_video", AllowedProjects: []string{"jd_video"},
			OrgID: 1, OrgName: "平台内部", HasExplicitYuntu: true, YuntuEnabled: true, AiQuotaMicros: 10_000_000, Status: 1,
		}, "Pass1234!")
		tokRich := mustSignToken(t, jwtSecret, richUser)
		recDisabled := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/video/items/%d/remux", cid), tokRich, validRemuxPayload)
		if recDisabled.Code != http.StatusForbidden {
			t.Fatalf("jd_video 关闭 AiEnabled 后 remux 口播应返回 403，实际=%d body=%s", recDisabled.Code, recDisabled.Body.String())
		}
	})

	t.Run("Important5_后台查库找不到明确uid时FailClosed返回503", func(t *testing.T) {
		srv, _, _ := setupTestServer(t)
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

		if code, _, _, rel := srv.reserveActorAiQuotaForRequest(context.Background(), nil, 999999, "gpt-image-2", 0, nil, ""); code != http.StatusServiceUnavailable {
			rel()
			t.Fatalf("显式 uid=999999 不存在时必须 Fail-Closed 返回 503，实际=%d", code)
		}
		if code, _, _, rel := srv.reserveActorAiQuotaForOwnerSubject(context.Background(), "user:999999", "gpt-image-2", 0, nil, ""); code != http.StatusServiceUnavailable {
			rel()
			t.Fatalf("显式 ownerSubject=user:999999 不存在时必须 Fail-Closed 返回 503，实际=%d", code)
		}
		// 系统无操作者（uid=0 / ownerSubject=""）仍正常放行
		if code, _, _, rel := srv.reserveActorAiQuotaForRequest(context.Background(), nil, 0, "gpt-image-2", 0, nil, ""); code != 0 {
			rel()
			t.Fatalf("系统无操作者(uid=0)应放行返回 0，实际=%d", code)
		} else {
			rel()
		}
		if code, _, _, rel := srv.reserveActorAiQuotaForOwnerSubject(context.Background(), "", "gpt-image-2", 0, nil, ""); code != 0 {
			rel()
			t.Fatalf("系统无操作者(ownerSubject空)应放行返回 0，实际=%d", code)
		} else {
			rel()
		}
	})

	t.Run("Important6_0额度供应商采集不触发商业AI筛图也不以uid0入队自动产线", func(t *testing.T) {
		srv, st, jwtSecret := setupTestServer(t)
		handler := srv.Handler()
		_, imgURI := makeSampleImgBytes()
		srv.SetYuntuHook(&zeroQuotaLiveCollectHook{sampleURI: imgURI})

		var aiHits atomic.Int32
		paidAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			aiHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"items\":[{\"index\":1,\"keep\":true,\"role\":\"primary\"}]}"}}]}`))
		}))
		defer paidAI.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name: "商业自动筛图与生图站", BaseURL: paidAI.URL, APIKey: "sk-paid-auto",
			ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 100, Enabled: true,
		}); err != nil {
			t.Fatal(err)
		}
		_ = st.SaveJdWanbangConfig(store.JdWanbangConfig{APIKey: "wb-k", APISecret: "wb-s", UpdatedBy: "tester"})

		autoCtx, autoCancel := context.WithCancel(context.Background())
		defer autoCancel()
		srv.StartJdAutoProduceWorker(autoCtx)

		supplier := mustCreateTestUser(t, st, model.User{
			Username: "imp6_zero_collect_sup", Nickname: "零额度采集供应商", Role: "biz_uploader",
			DeptCode: "supplier", BizLine: "jd_graphic", ProjectScopes: "jd_graphic",
			AllowedProjects: []string{"jd_graphic"}, OrgID: 2, OrgName: "外部机构",
			HasExplicitYuntu: true, YuntuEnabled: true, AiQuotaMicros: 0, Status: 1,
		}, "Pass1234!")
		_ = st.UpdateUserYuntuQuota(supplier.ID, true, 0)
		tok := mustSignToken(t, jwtSecret, supplier)

		skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			BizType: "graphic", SkuID: "10088006666", SkuName: "零额度采集防绕过夹克",
			MaxCount: 2, AssignDate: "2026-12-10", CollectStatus: "pending",
			OrgID: supplier.OrgID, OrgName: supplier.OrgName,
		})
		if err != nil {
			t.Fatal(err)
		}

		rec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/collect", skuID), tok, map[string]any{})
		if rec.Code != http.StatusOK {
			t.Fatalf("采集本身应成功落库返回 200，实际=%d body=%s", rec.Code, rec.Body.String())
		}
		time.Sleep(80 * time.Millisecond)

		if aiHits.Load() != 0 {
			t.Fatalf("0 额度供应商触发采集时，自动 AI 筛图与自动流水线均不得穿透调用商业 AI 网关，实际 aiHits=%d", aiHits.Load())
		}
		skuAfter, _ := st.GetJdSkuPoolItem(skuID)
		if skuAfter == nil || skuAfter.CollectStatus != "success" {
			t.Fatalf("采集状态应落库为 success，实际=%+v", skuAfter)
		}
		if srv.isJdSkuAutoProducing(*skuAfter) {
			t.Fatal("0 额度供应商采集不应绕过额度门禁入队自动流水线")
		}
	})
}

func TestGeneratePostStrictSelfHostDistinguishesExplicitFlagFromZeroQuota(t *testing.T) {
	srv, st, jwtSecret := setupTestServer(t)
	handler := srv.Handler()
	srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

	var gridBuf bytes.Buffer
	gridImg := image.NewRGBA(image.Rect(0, 0, 120, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 120; x++ {
			gridImg.SetRGBA(x, y, color.RGBA{R: 150, G: 175, B: 205, A: 255})
		}
	}
	_ = jpeg.Encode(&gridBuf, gridImg, &jpeg.Options{Quality: 90})
	imgBytes := gridBuf.Bytes()
	b64Img := base64.StdEncoding.EncodeToString(imgBytes)
	mvURI := "data:image/jpeg;base64," + b64Img

	var paidChatHits, selfImgHits atomic.Int32
	mockCopyDrafts := []string{
		`{"title":"早晚通勤常穿，这件灰蓝夹克真省心","body_text":"　　早上出门赶地铁遇到起风降温，随手抓起这件灰蓝色立领外套配深色长裤就很利落。\n　　高领拉起来挡风不勒脖子，两侧口袋拉链顺滑不卡顿，哑光面料日常穿也不容易显皱。\n　　连续穿了一周上下班都很顺眼，算是衣柜里留用率很高的一件通勤外套。","overlay_headline":"灰蓝通勤夹克","overlay_tags":["通勤穿搭"]}`,
		`{"title":"周末城郊徒步穿它挡风又不闷汗","body_text":"　　周六去郊外公园走步道遇到阵风，这件灰蓝防风夹克穿在身上轻便顺滑，走快了也不会觉得闷热。\n　　袖口收边利落不灌风，手机和门禁卡放进拉链袋里很稳当，微凉天气单穿叠穿都合身。\n　　回来简单抖一抖表面灰尘就干净了，日常换季穿确实很省事。","overlay_headline":"城郊防风实测","overlay_tags":["周末出游"]}`,
		`{"title":"微凉阴天出差带这件外套够利落","body_text":"　　临时跨城出差早晚温差大，把这件灰蓝立领外套叠进登机包几乎不占地方，拿出来抖开挺括有型。\n　　赶高铁和小雨天行走时外层挡风够用，内搭卫衣或针织衫都不会显得臃肿，整体版型简洁大方。\n　　从候车室到街头步行穿了一整天都自在，是换季出行的实用常备款。","overlay_headline":"出差轻量外套","overlay_tags":["轻装出行"]}`,
	}
	paidChatGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := paidChatHits.Add(1)
		draftJSON := mockCopyDrafts[(int(n)-1)%len(mockCopyDrafts)]
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": draftJSON,
				},
			}},
		})
	}))
	defer paidChatGW.Close()

	selfHostGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok","model":"minimax-h3-image"}`))
		case "/v1/images/generations":
			selfImgHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"b64_json": b64Img}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer selfHostGW.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "商业文案站",
		BaseURL:         paidChatGW.URL,
		APIKey:          "sk-paid-copy",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"glm-5.3-flash", "claude-fable-5-2", "gemini-4-neon"},
		AllowAnyModel:   true,
		Priority:        100,
		Enabled:         true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "自建免费生图站",
		BaseURL:         selfHostGW.URL,
		APIKey:          "none",
		ProtocolMode:    "minimax_h3",
		Region:          "cn",
		SupportedModels: []string{"minimax-h3-image"},
		Priority:        150,
		Enabled:         true,
	}); err != nil {
		t.Fatal(err)
	}

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "10088997766",
		SkuName:       "灰蓝防风通勤夹克",
		CatL1:         "运动户外",
		CatL2:         "户外服饰",
		CatL3:         "冲锋衣裤",
		MaxCount:      5,
		AssignDate:    "2026-12-10",
		CollectStatus: "manual",
		CoverURL:      mvURI,
		MainImages:    []string{mvURI},
		OrgID:         1,
		OrgName:       "平台内部",
		Multiview: &model.JdSkuMultiview{
			Status:        "ready",
			LabelMode:     "none",
			HasSide:       true,
			HasBack:       false,
			VerifiedViews: []string{"front", "side"},
			Summary:       "灰蓝防风立领夹克",
			URL:           mvURI,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 有额度用户显式携带 strictSelfHost=true 应正常完成自建生图 + 商业文案成篇（200）
	richUser := mustCreateTestUser(t, st, model.User{
		Username:         "explicit_selfhost_rich",
		Nickname:         "有额度自建用户",
		Role:             "biz_uploader",
		DeptCode:         "jd",
		BizLine:          "jd_graphic",
		AllowedProjects:  []string{"jd_graphic"},
		OrgID:            1,
		OrgName:          "平台内部",
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    50_000_000,
		Status:           1,
	}, "Pass1234!")
	richTok := mustSignToken(t, jwtSecret, richUser)

	recRich := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuID), richTok, map[string]any{
		"slotIndex":       1,
		"mode":            "grid",
		"useVisualAssets": false,
		"strictSelfHost":  true,
	})
	if recRich.Code != http.StatusOK {
		t.Fatalf("有额度用户显式 strictSelfHost=true 成篇应返回 200，实际=%d body=%s", recRich.Code, recRich.Body.String())
	}
	if selfImgHits.Load() == 0 || paidChatHits.Load() == 0 {
		t.Fatalf("有额度用户显式 strictSelfHost=true 应走自建生图并正常调用商业文案，selfImgHits=%d paidChatHits=%d", selfImgHits.Load(), paidChatHits.Load())
	}

	// 2. 无限额度用户（AiQuotaMicros < 0）显式携带 strictSelfHost=true 同样应正常返回 200
	unlimUser := mustCreateTestUser(t, st, model.User{
		Username:        "explicit_selfhost_admin",
		Nickname:        "无限额度超管",
		Role:            "admin",
		DeptCode:        "admin",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           1,
		OrgName:         "平台内部",
		Status:          1,
	}, "Pass1234!")
	unlimCopy := *unlimUser
	unlimCopy.AiQuotaMicros = -1
	recUnlim, _ := callAs(t, srv.handleGenerateJdSkuPost, &unlimCopy, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuID), map[string]any{
		"slotIndex":       2,
		"mode":            "grid",
		"useVisualAssets": false,
		"strictSelfHost":  true,
	}, map[string]string{"id": fmt.Sprintf("%d", skuID)})
	if recUnlim.Code != http.StatusOK {
		t.Fatalf("无限额度用户显式 strictSelfHost=true 成篇应返回 200，实际=%d body=%s", recUnlim.Code, recUnlim.Body.String())
	}

	// 2b. CLI / 无 yuntuHook 模式下显式 strictSelfHost=true 同样应正常返回 200
	srv.SetYuntuHook(nil)
	skuObj, _ := st.GetJdSkuPoolItem(skuID)
	_, cliStatus, cliErr := srv.GenerateOneJdSkuPost(context.Background(), *skuObj, JdAutoGeneratePostReq{
		SlotIndex:       3,
		Mode:            "grid",
		UseVisualAssets: func() *bool { b := false; return &b }(),
		StrictSelfHost:  true,
	}, 0, 1, "平台内部", "cli-runner", "127.0.0.1", false)
	if cliErr != nil || cliStatus != http.StatusOK {
		t.Fatalf("CLI/无 yuntuHook 模式显式 strictSelfHost=true 成篇应返回 200，实际 status=%d err=%v", cliStatus, cliErr)
	}
	srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

	// 3. 0 额度用户无论携带或不携带 strictSelfHost=true，仍严格拦截商业 VLM/文案返回 402 且 0 次新增商业对话调用
	zeroUser := mustCreateTestUser(t, st, model.User{
		Username:         "explicit_selfhost_zero",
		Nickname:         "零额度成篇拦截",
		Role:             "biz_uploader",
		DeptCode:         "jd",
		BizLine:          "jd_graphic",
		AllowedProjects:  []string{"jd_graphic"},
		OrgID:            1,
		OrgName:          "平台内部",
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    0,
		Status:           1,
	}, "Pass1234!")
	_ = st.UpdateUserYuntuQuota(zeroUser.ID, true, 0)
	zeroTok := mustSignToken(t, jwtSecret, zeroUser)

	beforePaid := paidChatHits.Load()
	recZeroExplicit := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuID), zeroTok, map[string]any{
		"slotIndex":       4,
		"mode":            "grid",
		"useVisualAssets": false,
		"strictSelfHost":  true,
	})
	if recZeroExplicit.Code != http.StatusPaymentRequired {
		t.Fatalf("0 额度用户携带 strictSelfHost=true 应在商业文案阶段返回 402，实际=%d body=%s", recZeroExplicit.Code, recZeroExplicit.Body.String())
	}

	recZeroImplicit := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuID), zeroTok, map[string]any{
		"slotIndex":       5,
		"mode":            "grid",
		"useVisualAssets": false,
		"imageModel":      "minimax-h3-image",
	})
	if recZeroImplicit.Code != http.StatusPaymentRequired {
		t.Fatalf("0 额度用户不带 strictSelfHost 但命中自建生图应在商业文案阶段返回 402，实际=%d body=%s", recZeroImplicit.Code, recZeroImplicit.Body.String())
	}
	if paidChatHits.Load() != beforePaid {
		t.Fatalf("0 额度用户调用成篇期间商业文案站不得收到新增调用，before=%d after=%d", beforePaid, paidChatHits.Load())
	}
}

func TestOpenGatewayConcurrentAtomicQuotaAndFailureRelease(t *testing.T) {
	srv, st, jwtSecret := setupTestServer(t)
	h := srv.Handler()
	srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})
	srv.estimateQuotaFn = func(string) int64 { return 600_000 }

	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "text", "image", "video"}, "开放网关并发预占测试", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai failed: %v", err)
	}

	var (
		upstreamHits atomic.Int32
		shouldFail   atomic.Bool
		enteredCh    = make(chan struct{}, 1)
		releaseCh    = make(chan struct{})
	)
	shouldFail.Store(true)

	mockChatGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := upstreamHits.Add(1)
		if n == 1 {
			select {
			case enteredCh <- struct{}{}:
			default:
			}
			<-releaseCh
		}
		if shouldFail.Load() {
			http.Error(w, "upstream chat failure", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "chat-open-ok",
			"choices": []map[string]any{{"message": map[string]any{"content": "ok"}}},
		})
	}))
	defer mockChatGW.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "mock-open-chat",
		BaseURL:         mockChatGW.URL,
		APIKey:          "sk-open-chat",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"glm-5.3-flash"},
		Priority:        100,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("save chat site failed: %v", err)
	}

	user := mustCreateTestUser(t, st, model.User{
		Username:         "open_concurrent_user",
		Nickname:         "开放网关并发用户",
		Role:             "biz_uploader",
		DeptCode:         "jd",
		BizLine:          "jd_graphic",
		AllowedProjects:  []string{"jd_graphic"},
		OrgID:            1,
		OrgName:          "平台内部",
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    1_000_000,
		Status:           1,
	}, "Pass1234!")
	tok := mustSignToken(t, jwtSecret, user)

	const goroutines = 6
	startCh := make(chan struct{})
	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		rejected402 int
		upstreamErr int
		otherCodes  []int
	)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh
			rec := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/chat/completions", tok, map[string]any{
				"model":      "glm-5.3-flash",
				"prompt":     "并发配额原子预占测试",
				"projectKey": "jd_graphic",
			})
			mu.Lock()
			defer mu.Unlock()
			switch rec.Code {
			case http.StatusPaymentRequired:
				rejected402++
			case http.StatusBadGateway, http.StatusInternalServerError:
				upstreamErr++
			default:
				otherCodes = append(otherCodes, rec.Code)
			}
		}()
	}

	close(startCh)
	select {
	case <-enteredCh:
	case <-time.After(5 * time.Second):
		close(releaseCh)
		t.Fatal("等待首个开放对话请求进入上游超时")
	}
	// 等待其余并发请求完成 402 判定后再放行在途失败请求
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got402 := rejected402
		mu.Unlock()
		if got402 == goroutines-1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 600_000 {
		close(releaseCh)
		wg.Wait()
		t.Fatalf("在途开放对话期间应持有 600,000 预占，实际=%d", pending)
	}
	close(releaseCh)
	wg.Wait()

	if upstreamHits.Load() != 1 || upstreamErr != 1 || rejected402 != goroutines-1 || len(otherCodes) != 0 {
		t.Fatalf("期望 1 次进入上游(失败)+%d 次 402，实际 hits=%d upstreamErr=%d rejected402=%d other=%v",
			goroutines-1, upstreamHits.Load(), upstreamErr, rejected402, otherCodes)
	}
	if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
		t.Fatalf("上游失败返回后开放对话预占必须立即释放至 0，实际=%d", pending)
	}

	// 失败释放后再次请求成功，返回后预占同样归零
	shouldFail.Store(false)
	recOK := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/chat/completions", tok, map[string]any{
		"model":      "glm-5.3-flash",
		"prompt":     "失败释放后的正常请求",
		"projectKey": "jd_graphic",
	})
	if recOK.Code != http.StatusOK {
		t.Fatalf("失败释放后再次调用开放对话应返回 200，实际=%d body=%s", recOK.Code, recOK.Body.String())
	}
	if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
		t.Fatalf("成功返回后开放对话预占应归零，实际=%d", pending)
	}

	// 纯入站 AppKey（caller.user == nil）仍可正常调用（安全 no-op release）
	if err := st.SaveTechApiKey(model.TechApiKey{
		Name:        "开放并发测试Key",
		AppSecret:   "open-noop-key-123",
		Direction:   "inbound",
		ScopeType:   "project",
		ProjectKeys: []string{"jd_graphic"},
		Enabled:     true,
	}); err != nil {
		t.Fatalf("save inbound key failed: %v", err)
	}
	recKey := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/chat/completions", "open-noop-key-123", map[string]any{
		"model":      "glm-5.3-flash",
		"prompt":     "AppKey 调用测试",
		"projectKey": "jd_graphic",
	})
	if recKey.Code != http.StatusOK {
		t.Fatalf("纯 AppKey 调用开放对话应返回 200，实际=%d body=%s", recKey.Code, recKey.Body.String())
	}
}

func TestOpenGatewayAsyncImageAndVideoQuotaRebindAndRelease(t *testing.T) {
	srv, st, jwtSecret := setupTestServer(t)
	h := srv.Handler()
	srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})
	srv.estimateQuotaFn = func(modelID string) int64 {
		if strings.Contains(strings.ToLower(modelID), "magi") {
			return 700_000
		}
		return 600_000
	}

	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "text", "image", "video"}, "异步重绑定测试", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai failed: %v", err)
	}

	var (
		imgSubmitHits atomic.Int32
		vidSubmitHits atomic.Int32
		stateMu       sync.Mutex
		imgPollStatus = "RUNNING"
		vidPollStatus = "RUNNING"
		imgShouldFail = false
	)
	setStates := func(imgSt, vidSt string, failImg bool) {
		stateMu.Lock()
		imgPollStatus = imgSt
		vidPollStatus = vidSt
		imgShouldFail = failImg
		stateMu.Unlock()
	}

	mockMediaGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stateMu.Lock()
		curImgSt := imgPollStatus
		curVidSt := vidPollStatus
		failImg := imgShouldFail
		stateMu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v1/images/generations"):
			if failImg {
				http.Error(w, "mock image submit error", http.StatusInternalServerError)
				return
			}
			n := imgSubmitHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"task_id": fmt.Sprintf("open-img-%d", n)})
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/v1/images/tasks/"):
			switch curImgSt {
			case "SUCCEEDED":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status": "SUCCEEDED",
					"data":   []map[string]any{{"url": "https://example.invalid/open-img.png"}},
				})
			case "FAILED":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status": "FAILED",
					"error":  map[string]any{"message": "mock image failed"},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "RUNNING"})
			}
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v2/generations"):
			n := vidSubmitHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"generation_id": fmt.Sprintf("open-vid-%d", n)})
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/v2/generations/"):
			switch curVidSt {
			case "SUCCEEDED":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status":    "SUCCEEDED",
					"video_url": "https://example.invalid/open-vid.mp4",
				})
			case "FAILED":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status": "FAILED",
					"error":  map[string]any{"message": "mock video failed"},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"status": "RUNNING"})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockMediaGW.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "mock-open-media",
		BaseURL:         mockMediaGW.URL,
		APIKey:          "sk-open-media",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gpt-image-2", "magi-2"},
		Priority:        100,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("save media site failed: %v", err)
	}

	user := mustCreateTestUser(t, st, model.User{
		Username:         "open_async_user",
		Nickname:         "开放异步预占用户",
		Role:             "biz_uploader",
		DeptCode:         "jd",
		BizLine:          "jd_graphic",
		AllowedProjects:  []string{"jd_graphic"},
		OrgID:            1,
		OrgName:          "平台内部",
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    1_000_000,
		Status:           1,
	}, "Pass1234!")
	tok := mustSignToken(t, jwtSecret, user)

	// 1. 异步图片生成：提交返回 RUNNING 时预占应重绑定到 task.TaskID 并持续持锁
	recImg1 := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/images/generations", tok, map[string]any{
		"model":      "gpt-image-2",
		"prompt":     "异步开放生图测试",
		"projectKey": "jd_graphic",
		"disablePe":  true,
	})
	if recImg1.Code != http.StatusOK {
		t.Fatalf("首次开放异步生图期望 200，实际=%d body=%s", recImg1.Code, recImg1.Body.String())
	}
	var imgResp1 struct {
		Data model.AiTask `json:"data"`
	}
	_ = json.Unmarshal(recImg1.Body.Bytes(), &imgResp1)
	if imgResp1.Data.TaskID == "" || imgResp1.Data.Status != "RUNNING" {
		t.Fatalf("期望返回 RUNNING 异步生图任务，实际=%+v", imgResp1.Data)
	}
	if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 600_000 {
		t.Fatalf("异步生图在途应持续持有 600,000 预占，实际=%d", pending)
	}

	// 2. 在途期间发起第 2 次开放生图应立即被 402 拦断
	recImg2 := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/images/generations", tok, map[string]any{
		"model":      "gpt-image-2",
		"prompt":     "在途超支测试",
		"projectKey": "jd_graphic",
		"disablePe":  true,
	})
	if recImg2.Code != http.StatusPaymentRequired {
		t.Fatalf("异步生图在途期间第 2 次请求应返回 402，实际=%d body=%s", recImg2.Code, recImg2.Body.String())
	}
	if imgSubmitHits.Load() != 1 {
		t.Fatalf("被拦截后上游生图不应收到第 2 次提交，实际=%d", imgSubmitHits.Load())
	}

	// 3. 通过 /api/open/v1/tasks/{taskId} 推进至 SUCCEEDED，观察者自动释放预占
	setStates("SUCCEEDED", "RUNNING", false)
	recPollImg := doJSONRequest(t, h, http.MethodGet, "/api/open/v1/tasks/"+imgResp1.Data.TaskID, tok, nil)
	if recPollImg.Code != http.StatusOK {
		t.Fatalf("轮询开放生图任务失败: %d %s", recPollImg.Code, recPollImg.Body.String())
	}
	if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
		t.Fatalf("开放生图进入 SUCCEEDED 后预占应自动释放至 0，实际=%d", pending)
	}

	// 4. 上游生图提交失败时，defer releaseQuota 立即释放预占
	setStates("RUNNING", "RUNNING", true)
	recImgFail := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/images/generations", tok, map[string]any{
		"model":      "gpt-image-2",
		"prompt":     "上游失败释放测试",
		"projectKey": "jd_graphic",
		"disablePe":  true,
	})
	if recImgFail.Code == http.StatusOK {
		t.Fatalf("上游返回 500 时开放生图不应返回 200")
	}
	if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
		t.Fatalf("开放生图提交失败后预占应立即释放至 0，实际=%d", pending)
	}

	// 5. 异步视频生成：提交返回 RUNNING 时预占重绑定到 task.TaskID，终态 FAILED 时自动释放
	setStates("RUNNING", "RUNNING", false)
	recVid1 := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/videos/generations", tok, map[string]any{
		"model":      "magi-2",
		"prompt":     "异步开放视频测试",
		"projectKey": "jd_graphic",
		"disablePe":  true,
	})
	if recVid1.Code != http.StatusOK {
		t.Fatalf("首次开放异步视频期望 200，实际=%d body=%s", recVid1.Code, recVid1.Body.String())
	}
	var vidResp1 struct {
		Data model.AiTask `json:"data"`
	}
	_ = json.Unmarshal(recVid1.Body.Bytes(), &vidResp1)
	if vidResp1.Data.TaskID == "" || vidResp1.Data.Status != "RUNNING" {
		t.Fatalf("期望返回 RUNNING 异步视频任务，实际=%+v", vidResp1.Data)
	}
	if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 700_000 {
		t.Fatalf("异步视频在途应持续持有 700,000 预占，实际=%d", pending)
	}

	// 在途期间第 2 次视频提交被 402 拦断
	recVid2 := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/videos/generations", tok, map[string]any{
		"model":      "magi-2",
		"prompt":     "视频在途超支测试",
		"projectKey": "jd_graphic",
		"disablePe":  true,
	})
	if recVid2.Code != http.StatusPaymentRequired {
		t.Fatalf("异步视频在途期间第 2 次提交应返回 402，实际=%d body=%s", recVid2.Code, recVid2.Body.String())
	}
	if vidSubmitHits.Load() != 1 {
		t.Fatalf("被拦截后上游视频不应收到第 2 次提交，实际=%d", vidSubmitHits.Load())
	}

	// 推进至 FAILED 终态，验证观察者自动释放预占
	setStates("RUNNING", "FAILED", false)
	recPollVid := doJSONRequest(t, h, http.MethodGet, "/api/open/v1/tasks/"+vidResp1.Data.TaskID, tok, nil)
	if recPollVid.Code != http.StatusOK {
		t.Fatalf("轮询开放视频任务失败: %d %s", recPollVid.Code, recPollVid.Body.String())
	}
	if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
		t.Fatalf("开放视频进入 FAILED 后预占应自动释放至 0，实际=%d", pending)
	}
}

func TestOpenChatZeroQuotaStrictSelfHostNeverFallsBackToPaidSite(t *testing.T) {
	srv, st, jwtSecret := setupTestServer(t)
	h := srv.Handler()
	srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})

	if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "text"}, "开放对话自建锁测试", "admin"); err != nil {
		t.Fatalf("enable jd_graphic ai failed: %v", err)
	}

	var paidHits, selfHostChatHits atomic.Int32
	paidGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paidHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"paid-chat","choices":[{"message":{"content":"paid fallback"}}]}`))
	}))
	defer paidGW.Close()

	selfHostGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","model":"minimax-h3-image"}`))
		default:
			selfHostChatHits.Add(1)
			http.Error(w, "self-host chat route not found", http.StatusNotFound)
		}
	}))
	defer selfHostGW.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "商业付费对话站",
		BaseURL:         paidGW.URL,
		APIKey:          "sk-paid-open",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"minimax-h3-image"},
		AllowAnyModel:   true,
		Priority:        100,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("save paid site failed: %v", err)
	}
	selfHostID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "自建对话故障站",
		BaseURL:         selfHostGW.URL,
		APIKey:          "none",
		ProtocolMode:    "minimax_h3",
		Region:          "cn",
		SupportedModels: []string{"minimax-h3-image"},
		Priority:        150,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("save self-host site failed: %v", err)
	}

	zeroUser := mustCreateTestUser(t, st, model.User{
		Username:         "open_chat_zero_selfhost",
		Nickname:         "零额度开放对话用户",
		Role:             "biz_uploader",
		DeptCode:         "jd",
		BizLine:          "jd_graphic",
		AllowedProjects:  []string{"jd_graphic"},
		OrgID:            1,
		OrgName:          "平台内部",
		HasExplicitYuntu: true,
		YuntuEnabled:     true,
		AiQuotaMicros:    0,
		Status:           1,
	}, "Pass1234!")
	if err := st.UpdateUserYuntuQuota(zeroUser.ID, true, 0); err != nil {
		t.Fatalf("force zero quota failed: %v", err)
	}
	tok := mustSignToken(t, jwtSecret, zeroUser)

	// 1. 0 额度用户命中连通自建站但自建对话返回 404（可回退状态码）：必须失败且绝不回退至在线商业付费站
	recFail := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/chat/completions", tok, map[string]any{
		"model":      "minimax-h3-image",
		"prompt":     "零额度自建对话失败不得回退商业站",
		"projectKey": "jd_graphic",
	})
	if recFail.Code == http.StatusOK {
		t.Fatalf("自建站返回 404 时开放对话不应返回 200，body=%s", recFail.Body.String())
	}
	if selfHostChatHits.Load() == 0 {
		t.Fatalf("期望先请求自建站点，实际 selfHostChatHits=0")
	}
	if paidHits.Load() != 0 {
		t.Fatalf("0 额度用户自建站失败时商业付费站必须收到 0 次调用，实际=%d", paidHits.Load())
	}

	// 2. 0 额度用户传入 excludeSiteIds 排除自建站点时，authorizeOpenSubmission 必须直接 402 拦断
	recExcl := doJSONRequest(t, h, http.MethodPost, "/api/open/v1/chat/completions", tok, map[string]any{
		"model":          "minimax-h3-image",
		"prompt":         "排除自建站测试",
		"projectKey":     "jd_graphic",
		"excludeSiteIds": []int64{selfHostID},
	})
	if recExcl.Code != http.StatusPaymentRequired {
		t.Fatalf("0 额度用户排除自建站后应返回 402，实际=%d body=%s", recExcl.Code, recExcl.Body.String())
	}
	if paidHits.Load() != 0 {
		t.Fatalf("排除自建站后商业付费站仍必须收到 0 次调用，实际=%d", paidHits.Load())
	}
}

func TestInternalAgentAtomicQuotaConcurrentAndMediaTools(t *testing.T) {
	t.Run("并发调用Agent受主LLM原子预占保护且失败自动释放", func(t *testing.T) {
		srv, st, jwtSecret := setupTestServer(t)
		h := srv.Handler()
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})
		srv.estimateQuotaFn = func(string) int64 { return 100_000 }

		if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "text", "skill_agent", "ai_databank"}, "Agent并发预占测试", "admin"); err != nil {
			t.Fatalf("enable jd_graphic ai failed: %v", err)
		}

		var (
			llmHits    atomic.Int32
			shouldFail atomic.Bool
			enteredCh  = make(chan struct{}, 1)
			releaseCh  = make(chan struct{})
		)
		shouldFail.Store(true)
		mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := llmHits.Add(1)
			if n == 1 {
				select {
				case enteredCh <- struct{}{}:
				default:
				}
				<-releaseCh
			}
			if shouldFail.Load() {
				http.Error(w, "mock agent llm fail", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{"role": "assistant", "content": "Agent 并发测试完成"},
				}},
			})
		}))
		defer mockLLM.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "mock-agent-llm-conc",
			BaseURL:         mockLLM.URL,
			APIKey:          "sk-agent-conc",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"glm-5.3-flash"},
			Priority:        200,
			Enabled:         true,
		}); err != nil {
			t.Fatalf("save llm site failed: %v", err)
		}

		user := mustCreateTestUser(t, st, model.User{
			Username:         "agent_conc_user",
			Nickname:         "Agent并发用户",
			Role:             "biz_lead",
			DeptCode:         "jd",
			BizLine:          "jd_graphic",
			AllowedProjects:  []string{"jd_graphic"},
			OrgID:            1,
			OrgName:          "平台内部",
			HasExplicitYuntu: true,
			YuntuEnabled:     true,
			AiQuotaMicros:    150_000,
			Status:           1,
		}, "Pass1234!")
		tok := mustSignToken(t, jwtSecret, user)

		const goroutines = 5
		startCh := make(chan struct{})
		var (
			wg          sync.WaitGroup
			mu          sync.Mutex
			rejected402 int
			upstreamErr int
			otherCodes  []int
		)
		for i := 0; i < goroutines; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-startCh
				rec := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tok, map[string]any{
					"prompt":     "并发执行检查",
					"projectKey": "jd_graphic",
				})
				mu.Lock()
				defer mu.Unlock()
				switch rec.Code {
				case http.StatusPaymentRequired:
					rejected402++
				case http.StatusBadGateway, http.StatusInternalServerError:
					upstreamErr++
				default:
					otherCodes = append(otherCodes, rec.Code)
				}
			}()
		}

		close(startCh)
		select {
		case <-enteredCh:
		case <-time.After(5 * time.Second):
			close(releaseCh)
			t.Fatal("等待首个 Agent 请求进入 mock LLM 超时")
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			got402 := rejected402
			mu.Unlock()
			if got402 == goroutines-1 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 100_000 {
			close(releaseCh)
			wg.Wait()
			t.Fatalf("Agent 主 LLM 在途期间应持有 100,000 预占，实际=%d", pending)
		}
		close(releaseCh)
		wg.Wait()

		if llmHits.Load() != 1 || upstreamErr != 1 || rejected402 != goroutines-1 || len(otherCodes) != 0 {
			t.Fatalf("Agent 并发期望 1 次进入上游(失败)+%d 次 402，实际 hits=%d upstreamErr=%d rejected402=%d other=%v",
				goroutines-1, llmHits.Load(), upstreamErr, rejected402, otherCodes)
		}
		if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
			t.Fatalf("Agent 上游失败返回后预占应释放至 0，实际=%d", pending)
		}

		shouldFail.Store(false)
		recOK := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tok, map[string]any{
			"prompt":     "释放后再次执行",
			"projectKey": "jd_graphic",
		})
		if recOK.Code != http.StatusOK {
			t.Fatalf("释放后再次调用 Agent 应返回 200，实际=%d body=%s", recOK.Code, recOK.Body.String())
		}
		if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
			t.Fatalf("Agent 成功返回后预占应归零，实际=%d", pending)
		}
	})

	t.Run("Agent图像与视频工具原子预占重绑定及失败释放", func(t *testing.T) {
		srv, st, jwtSecret := setupTestServer(t)
		h := srv.Handler()
		srv.SetYuntuHook(&mockQuotaSummaryHook{used: 0, reserved: 0, ok: true})
		srv.estimateQuotaFn = func(modelID string) int64 {
			low := strings.ToLower(modelID)
			if strings.Contains(low, "magi") {
				return 700_000
			}
			if strings.Contains(low, "image") {
				return 600_000
			}
			return 100_000
		}

		if _, err := st.UpdateProjectAiConfig("jd_graphic", true, []string{"multimodal", "text", "image", "video", "skill_agent", "ai_databank"}, "Agent媒体工具测试", "admin"); err != nil {
			t.Fatalf("enable jd_graphic ai failed: %v", err)
		}

		skillID, err := st.SaveCenterSkill(model.CenterSkill{
			SkillCode:     "agent-media-quota-skill",
			Name:          "媒体额度测试技能",
			ScopeType:     "project",
			ProjectKeys:   []string{"jd_graphic"},
			BuiltinTools:  []string{"generate_image", "generate_video"},
			PromptContent: "# 测试技能",
			Enabled:       true,
			UpdatedBy:     "admin",
		})
		if err != nil {
			t.Fatalf("save skill failed: %v", err)
		}

		var (
			modeMu        sync.Mutex
			llmScenario   = "double_image"
			llmRound      = 0
			imgPollStatus = "RUNNING"
			vidPollStatus = "RUNNING"
			imgFailSubmit = false
			imgSubmitHits atomic.Int32
			vidSubmitHits atomic.Int32
		)
		setScenario := func(sc string, failImg bool) {
			modeMu.Lock()
			llmScenario = sc
			llmRound = 0
			imgFailSubmit = failImg
			modeMu.Unlock()
		}

		mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Tools []any `json:"tools"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.Header().Set("Content-Type", "application/json")
			// 非 Agent 工具调用（例如上游 PE 扩写）直接放行返回纯文本
			if len(body.Tools) == 0 {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "enhanced"}}},
				})
				return
			}
			modeMu.Lock()
			sc := llmScenario
			round := llmRound
			llmRound++
			modeMu.Unlock()

			if round == 0 {
				var tcs []map[string]any
				switch sc {
				case "double_image":
					tcs = []map[string]any{
						{
							"id": "call_img_1", "type": "function",
							"function": map[string]any{
								"name":      "generate_image",
								"arguments": `{"skill_code":"agent-media-quota-skill","prompt":"第一张图","model":"gpt-image-2"}`,
							},
						},
						{
							"id": "call_img_2", "type": "function",
							"function": map[string]any{
								"name":      "generate_image",
								"arguments": `{"skill_code":"agent-media-quota-skill","prompt":"第二张图超支测试","model":"gpt-image-2"}`,
							},
						},
					}
				case "image_fail":
					tcs = []map[string]any{{
						"id": "call_img_fail", "type": "function",
						"function": map[string]any{
							"name":      "generate_image",
							"arguments": `{"skill_code":"agent-media-quota-skill","prompt":"触发失败释放","model":"gpt-image-2"}`,
						},
					}}
				case "video_async":
					tcs = []map[string]any{{
						"id": "call_vid_1", "type": "function",
						"function": map[string]any{
							"name":      "generate_video",
							"arguments": `{"skill_code":"agent-media-quota-skill","prompt":"异步视频测试","model":"magi-2","duration":5}`,
						},
					}}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"role":       "assistant",
							"content":    "",
							"tool_calls": tcs,
						},
					}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{"role": "assistant", "content": "工具执行完毕"},
				}},
			})
		}))
		defer mockLLM.Close()

		mockMedia := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			modeMu.Lock()
			curImgSt := imgPollStatus
			curVidSt := vidPollStatus
			failImg := imgFailSubmit
			modeMu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v1/images/generations"):
				if failImg {
					http.Error(w, "mock image submit error", http.StatusInternalServerError)
					return
				}
				n := imgSubmitHits.Add(1)
				_ = json.NewEncoder(w).Encode(map[string]any{"task_id": fmt.Sprintf("agent-img-%d", n)})
			case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/v1/images/tasks/"):
				if curImgSt == "SUCCEEDED" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status": "SUCCEEDED",
						"data":   []map[string]any{{"url": "https://example.invalid/agent-img.png"}},
					})
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "RUNNING"})
				}
			case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/v2/generations"):
				n := vidSubmitHits.Add(1)
				_ = json.NewEncoder(w).Encode(map[string]any{"generation_id": fmt.Sprintf("agent-vid-%d", n)})
			case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/v2/generations/"):
				if curVidSt == "FAILED" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status": "FAILED",
						"error":  map[string]any{"message": "mock video fail"},
					})
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "RUNNING"})
				}
			default:
				http.NotFound(w, r)
			}
		}))
		defer mockMedia.Close()

		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "mock-agent-llm-media",
			BaseURL:         mockLLM.URL,
			APIKey:          "sk-agent-llm",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"glm-5.3-flash"},
			Priority:        200,
			Enabled:         true,
		}); err != nil {
			t.Fatalf("save llm site failed: %v", err)
		}
		if _, err := st.SaveAiProviderSite(model.AiProviderSite{
			Name:            "mock-agent-media-site",
			BaseURL:         mockMedia.URL,
			APIKey:          "sk-agent-media",
			ProtocolMode:    "openai_relay",
			Region:          "relay",
			SupportedModels: []string{"gpt-image-2", "magi-2"},
			Priority:        100,
			Enabled:         true,
		}); err != nil {
			t.Fatalf("save media site failed: %v", err)
		}

		user := mustCreateTestUser(t, st, model.User{
			Username:         "agent_media_user",
			Nickname:         "Agent媒体用户",
			Role:             "biz_lead",
			DeptCode:         "jd",
			BizLine:          "jd_graphic",
			AllowedProjects:  []string{"jd_graphic"},
			OrgID:            1,
			OrgName:          "平台内部",
			HasExplicitYuntu: true,
			YuntuEnabled:     true,
			AiQuotaMicros:    1_000_000,
			Status:           1,
		}, "Pass1234!")
		tok := mustSignToken(t, jwtSecret, user)

		// 1. 同轮两次 generate_image：总额 1,000,000（主 LLM 占 100,000 + 首图占 600,000 后仅余 300,000），第 2 次必须被额度拦断
		setScenario("double_image", false)
		recImg := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tok, map[string]any{
			"prompt":     "连续生两张图",
			"projectKey": "jd_graphic",
			"skillId":    skillID,
		})
		if recImg.Code != http.StatusOK {
			t.Fatalf("Agent 图像工具调用应返回 200，实际=%d body=%s", recImg.Code, recImg.Body.String())
		}
		var runResp1 struct {
			Data agentRunResponse `json:"data"`
		}
		_ = json.Unmarshal(recImg.Body.Bytes(), &runResp1)
		if imgSubmitHits.Load() != 1 {
			t.Fatalf("同轮第 2 次 generate_image 应被原子预占拦断，期望上游生图 1 次，实际=%d toolCalls=%+v", imgSubmitHits.Load(), runResp1.Data.ToolCalls)
		}
		var imgTaskID string
		var okImgCount, blockedImgCount int
		for _, tc := range runResp1.Data.ToolCalls {
			if tc.Tool != "generate_image" {
				continue
			}
			if tc.Success {
				okImgCount++
				// Output 格式: "任务 <taskId> (RUNNING)"
				fields := strings.Fields(tc.Output)
				if len(fields) >= 2 {
					imgTaskID = fields[1]
				}
			} else if strings.Contains(tc.Output, "额度不足") {
				blockedImgCount++
			}
		}
		if okImgCount != 1 || blockedImgCount != 1 || imgTaskID == "" {
			t.Fatalf("期望 1 次 generate_image 成功 + 1 次额度不足拦截，实际 ok=%d blocked=%d taskID=%q toolCalls=%+v",
				okImgCount, blockedImgCount, imgTaskID, runResp1.Data.ToolCalls)
		}
		// HTTP 返回后主 LLM 的 100,000 已释放，但异步图片任务的 600,000 仍应由观察者持有
		if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 600_000 {
			t.Fatalf("Agent 返回后主 LLM 预占应已释放且异步图片任务持续持有 600,000，实际=%d", pending)
		}

		// 推进异步图片任务至 SUCCEEDED，验证观察者释放
		modeMu.Lock()
		imgPollStatus = "SUCCEEDED"
		modeMu.Unlock()
		recPollImg := doJSONRequest(t, h, http.MethodGet, "/api/open/v1/tasks/"+imgTaskID, tok, nil)
		if recPollImg.Code != http.StatusOK {
			t.Fatalf("轮询 Agent 生成的图片任务失败: %d %s", recPollImg.Code, recPollImg.Body.String())
		}
		if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
			t.Fatalf("Agent 图片任务进入 SUCCEEDED 后预占应释放至 0，实际=%d", pending)
		}

		// 2. generate_image 上游提交失败：闭包内 defer 准确释放预占，不泄漏
		setScenario("image_fail", true)
		recImgFail := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tok, map[string]any{
			"prompt":     "触发失败的生图",
			"projectKey": "jd_graphic",
			"skillId":    skillID,
		})
		if recImgFail.Code != http.StatusOK {
			t.Fatalf("Agent 失败工具调用仍应返回 200，实际=%d body=%s", recImgFail.Code, recImgFail.Body.String())
		}
		if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
			t.Fatalf("Agent 图片工具失败后不得泄漏预占，实际=%d", pending)
		}

		// 3. generate_video 异步任务：重绑定至 task.TaskID 并持续持锁，FAILED 终态自动释放
		setScenario("video_async", false)
		recVid := doJSONRequest(t, h, http.MethodPost, "/api/datacenter/agent/run", tok, map[string]any{
			"prompt":     "生成一段视频",
			"projectKey": "jd_graphic",
			"skillId":    skillID,
		})
		if recVid.Code != http.StatusOK {
			t.Fatalf("Agent 视频工具调用应返回 200，实际=%d body=%s", recVid.Code, recVid.Body.String())
		}
		var runRespVid struct {
			Data agentRunResponse `json:"data"`
		}
		_ = json.Unmarshal(recVid.Body.Bytes(), &runRespVid)
		var vidTaskID string
		for _, tc := range runRespVid.Data.ToolCalls {
			if tc.Tool == "generate_video" && tc.Success {
				fields := strings.Fields(tc.Output)
				if len(fields) >= 2 {
					vidTaskID = fields[1]
				}
			}
		}
		if vidTaskID == "" || vidSubmitHits.Load() != 1 {
			t.Fatalf("期望 generate_video 成功提交 1 次，实际 taskID=%q hits=%d toolCalls=%+v", vidTaskID, vidSubmitHits.Load(), runRespVid.Data.ToolCalls)
		}
		if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 700_000 {
			t.Fatalf("Agent 返回后异步视频任务应持续持有 700,000 预占，实际=%d", pending)
		}

		modeMu.Lock()
		vidPollStatus = "FAILED"
		modeMu.Unlock()
		recPollVid := doJSONRequest(t, h, http.MethodGet, "/api/open/v1/tasks/"+vidTaskID, tok, nil)
		if recPollVid.Code != http.StatusOK {
			t.Fatalf("轮询 Agent 视频任务失败: %d %s", recPollVid.Code, recPollVid.Body.String())
		}
		if pending := srv.getLocalPendingQuotaMicros(user.ID); pending != 0 {
			t.Fatalf("Agent 视频任务进入 FAILED 后预占应释放至 0，实际=%d", pending)
		}
	})
}
