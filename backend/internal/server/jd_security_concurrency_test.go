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
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func TestJdGraphicExplicitSlotConcurrencyConflict409(t *testing.T) {
	srv, st, jwtSecret := setupTestServer(t)
	handler := srv.Handler()

	op := mustCreateTestUser(t, st, model.User{
		Username:        "jd_slot_conflict_op",
		Nickname:        "并发槽位测试员",
		Role:            "biz_uploader",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           1,
		OrgName:         "平台内部",
		Status:          1,
	}, "Pass1234!")
	tok := mustSignToken(t, jwtSecret, op)

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "10088990011",
		SkuName:       "户外防风保暖冲锋衣",
		MaxCount:      5,
		AssignDate:    "2026-12-06",
		CollectStatus: "manual",
		OrgID:         1,
		OrgName:       "平台内部",
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}
	sku, err := st.GetJdSkuPoolItem(skuID)
	if err != nil || sku == nil {
		t.Fatalf("get sku failed: %v", err)
	}

	const targetSlot = 2
	if !tryMarkAutoSlotInFlight(sku.ID, targetSlot) {
		t.Fatalf("initial tryMarkAutoSlotInFlight failed")
	}
	defer releaseAutoSlotInFlight(sku.ID, targetSlot)

	// 1. 直接调用 GenerateOneJdSkuPost 指定同一槽位必须拦截并返回 409，且不得释放原持锁方槽位锁
	_, status, gErr := srv.GenerateOneJdSkuPost(
		context.Background(),
		*sku,
		JdAutoGeneratePostReq{SlotIndex: targetSlot},
		op.ID, op.OrgID, op.OrgName, op.Nickname, "127.0.0.1", false,
	)
	if status != http.StatusConflict || gErr == nil || !strings.Contains(gErr.Error(), "正在并发制作中") {
		t.Fatalf("expected 409 conflict on concurrent slot, got status=%d err=%v", status, gErr)
	}
	if !isAutoSlotInFlight(sku.ID, targetSlot) {
		t.Fatalf("409 rejected caller must NOT release the active holder's slot lock")
	}

	// 2. 通过 HTTP POST /api/jd/graphic/skus/{id}/generate-post 同样返回 409 且不释放持锁方槽位锁
	rec := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", sku.ID), tok, map[string]any{
		"slotIndex": targetSlot,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected HTTP 409 on concurrent explicit slot, got %d body=%s", rec.Code, rec.Body.String())
	}
	if !isAutoSlotInFlight(sku.ID, targetSlot) {
		t.Fatalf("HTTP 409 rejected caller must NOT release the active holder's slot lock")
	}
}

func TestJdVideoKeyframeProjectIsolationAndReadOnlyGet(t *testing.T) {
	srv, st, jwtSecret := setupTestServer(t)
	handler := srv.Handler()

	gfxUser := mustCreateTestUser(t, st, model.User{
		Username:        "jd_gfx_only_viewer",
		Nickname:        "图文专员",
		Role:            "biz_uploader",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           1,
		OrgName:         "平台内部",
		Status:          1,
	}, "Pass1234!")
	gfxTok := mustSignToken(t, jwtSecret, gfxUser)

	vidUser := mustCreateTestUser(t, st, model.User{
		Username:        "jd_vid_viewer",
		Nickname:        "视频专员",
		Role:            "biz_uploader",
		DeptCode:        "jd",
		BizLine:         "jd_video",
		AllowedProjects: []string{"jd_video"},
		OrgID:           1,
		OrgName:         "平台内部",
		Status:          1,
	}, "Pass1234!")
	vidTok := mustSignToken(t, jwtSecret, vidUser)

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "video",
		SkuID:         "10088990022",
		SkuName:       "冬季保暖羽绒服",
		MaxCount:      5,
		AssignDate:    "2026-12-06",
		CollectStatus: "manual",
		OrgID:         1,
		OrgName:       "平台内部",
	})
	if err != nil {
		t.Fatalf("save video sku failed: %v", err)
	}
	jobID, err := st.CreateJdVideoJob(model.JdVideoJob{
		JobCode:     "JDV-AUTH-TEST-1",
		SkuPoolID:   skuID,
		SkuID:       "10088990022",
		OrgID:       1,
		SlotIndex:   1,
		Status:      "RUNNING",
		AudioMode:   "voiceover",
		CreatorID:   vidUser.ID,
		CreatorName: vidUser.Nickname,
	})
	if err != nil {
		t.Fatalf("create video job failed: %v", err)
	}

	kfPath := filepath.Join(st.DataDir(), "jd_video_jobs", strconvInt64(jobID), "kf_1.png")
	if err := os.MkdirAll(filepath.Dir(kfPath), 0o755); err != nil {
		t.Fatalf("mkdir keyframe dir failed: %v", err)
	}
	pngBytes := []byte("\x89PNG\r\n\x1a\nfakepng")
	if err := os.WriteFile(kfPath, pngBytes, 0o644); err != nil {
		t.Fatalf("write keyframe failed: %v", err)
	}

	// 1. 仅具备 jd_graphic 权限的账号越权访问关键帧应被 403 拦截
	gfxRec := doJSONRequest(t, handler, http.MethodGet, fmt.Sprintf("/api/jd/video/jobs/%d/keyframes/kf_1.png", jobID), gfxTok, nil)
	if gfxRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-jd_video user, got %d body=%s", gfxRec.Code, gfxRec.Body.String())
	}

	// 2. 具备 jd_video 权限的账号可正常读取关键帧，且只读 GET 不得触发写库把 RUNNING 改判为 FAILED
	vidRec := doJSONRequest(t, handler, http.MethodGet, fmt.Sprintf("/api/jd/video/jobs/%d/keyframes/kf_1.png", jobID), vidTok, nil)
	if vidRec.Code != http.StatusOK || string(vidRec.Body.Bytes()) != string(pngBytes) {
		t.Fatalf("expected 200 with keyframe bytes for jd_video user, got %d body=%q", vidRec.Code, vidRec.Body.String())
	}
	afterJob, gErr := st.GetJdVideoJob(jobID)
	if gErr != nil || afterJob == nil || afterJob.Status != "RUNNING" {
		t.Fatalf("keyframe GET must not mutate job status via reconcileZombieJdVideoJobs, got job=%+v err=%v", afterJob, gErr)
	}
}

func TestJdAssetCacheSingleflightLeaderCancelDoesNotAbortFollower(t *testing.T) {
	srv, st, _ := setupTestServer(t)

	reqArrived := make(chan struct{})
	releaseResp := make(chan struct{})
	var arriveOnce sync.Once
	imgPayload := buildTestPNGBytes(8, 8, color.RGBA{R: 10, G: 20, B: 30, A: 255})

	mockCDN := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arriveOnce.Do(func() { close(reqArrived) })
		<-releaseResp
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(imgPayload)
	}))
	defer mockCDN.Close()

	// 允许测试内网回环地址用于单测回源 mockCDN（若受 SSRF 客户端阻断则跳过本地 HTTP 测试，改用直接 singleflight helper 验证）
	asset := model.JdVisualAssetItem{
		AssetUID:  "va_sf_test_01",
		AssetKind: model.JdVisualAssetKindPoseSingle,
		FileURL:   mockCDN.URL + "/pose_sf.png",
	}
	localPath := srv.resolveVisualAssetCachePath(asset)
	if localPath == "" {
		t.Fatalf("resolveVisualAssetCachePath returned empty")
	}
	_ = os.Remove(localPath)

	var gotPath1, gotPath2 string
	var err1, err2 error
	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		gotPath1, err1 = srv.runAssetCacheSingleflight(ctx1, localPath, func(dlCtx context.Context) ([]byte, error) {
			req, _ := http.NewRequestWithContext(dlCtx, http.MethodGet, asset.FileURL, nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			if dlCtx.Err() != nil {
				return nil, dlCtx.Err()
			}
			return imgPayload, nil
		})
	}()

	select {
	case <-reqArrived:
	case <-time.After(3 * time.Second):
		close(releaseResp)
		t.Fatalf("leader request did not reach mock server")
	}

	// 第二个等待方进入同一 singleflight key，随后取消第一个请求
	wg.Add(1)
	go func() {
		defer wg.Done()
		gotPath2, err2 = srv.runAssetCacheSingleflight(context.Background(), localPath, func(dlCtx context.Context) ([]byte, error) {
			return nil, fmt.Errorf("follower must reuse leader singleflight")
		})
	}()

	time.Sleep(30 * time.Millisecond)
	cancel1()
	time.Sleep(30 * time.Millisecond)
	close(releaseResp)
	wg.Wait()

	if err1 == nil || gotPath1 != "" {
		t.Fatalf("expected cancelled leader to return ctx error, got path=%q err=%v", gotPath1, err1)
	}
	if err2 != nil || gotPath2 != localPath {
		t.Fatalf("expected follower to succeed after leader cancelled, got path=%q err=%v", gotPath2, err2)
	}
	if stInfo, sErr := os.Stat(filepath.Join(st.JdVisualAssetsDir(), model.JdVisualAssetKindPoseSingle, "pose_sf.png")); sErr != nil || stInfo.Size() == 0 {
		t.Fatalf("expected cached file persisted on disk, stat err=%v", sErr)
	}
}

type testQuotaOnlyHook struct{}

func (h testQuotaOnlyHook) SyncUserQuota(context.Context, *model.User) error { return nil }
func (h testQuotaOnlyHook) GetUserQuotaSummary(context.Context, int64) (int64, int64, bool) {
	return 0, 0, true
}
func (h testQuotaOnlyHook) SyncChannels(context.Context) error { return nil }
func (h testQuotaOnlyHook) ConsumeQuota(context.Context, *model.User, int64, string, string, string) error {
	return nil
}
func (h testQuotaOnlyHook) RecordHostAiTask(context.Context, any) error { return nil }

func TestJdGraphicQuotaGateAndOwnerSubject(t *testing.T) {
	srv, st, jwtSecret := setupTestServer(t)
	handler := srv.Handler()

	srv.SetYuntuHook(testQuotaOnlyHook{})

	// 1. 0 额度测试账号 + 同昵称干扰账号（验证 OwnerSubject 使用 user:<uid> 而非昵称反查）
	_ = mustCreateTestUser(t, st, model.User{
		Username:        "jd_dup_nick_other",
		Nickname:        "同名昵称",
		Role:            "biz_uploader",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           1,
		OrgName:         "平台内部",
		AiQuotaMicros:   10_000_000,
		Status:          1,
	}, "Pass1234!")
	zeroUser := mustCreateTestUser(t, st, model.User{
		Username:        "jd_zero_quota_user",
		Nickname:        "同名昵称",
		Role:            "biz_uploader",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           1,
		OrgName:         "平台内部",
		AiQuotaMicros:   0,
		Status:          1,
	}, "Pass1234!")
	if err := st.UpdateUserYuntuQuota(zeroUser.ID, true, 0); err != nil {
		t.Fatalf("set zero quota failed: %v", err)
	}
	zeroTok := mustSignToken(t, jwtSecret, zeroUser)

	richUser := mustCreateTestUser(t, st, model.User{
		Username:        "jd_rich_quota_user",
		Nickname:        "同名昵称",
		Role:            "biz_uploader",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		AllowedProjects: []string{"jd_graphic"},
		OrgID:           1,
		OrgName:         "平台内部",
		AiQuotaMicros:   50_000_000,
		Status:          1,
	}, "Pass1234!")
	richTok := mustSignToken(t, jwtSecret, richUser)

	var gridBuf bytes.Buffer
	gridImg := image.NewRGBA(image.Rect(0, 0, 120, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 120; x++ {
			gridImg.SetRGBA(x, y, color.RGBA{R: 180, G: 190, B: 200, A: 255})
		}
	}
	_ = jpeg.Encode(&gridBuf, gridImg, &jpeg.Options{Quality: 90})
	b64Img := base64.StdEncoding.EncodeToString(gridBuf.Bytes())

	mockGW := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/images/generations":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"b64_json": b64Img}},
			})
		case "/v1/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": `{"title":"早晚通勤常穿，这件灰蓝夹克真省心","body_text":"　　早上出门赶地铁遇到起风降温，随手抓起这件灰蓝色立领外套配深色长裤就很利落。\n　　高领拉起来挡风不勒脖子，两侧口袋拉链顺滑不卡顿，哑光面料日常穿也不容易显皱。\n　　连续穿了一周上下班都很顺眼，算是衣柜里留用率很高的一件通勤外套。","overlay_headline":"灰蓝通勤夹克","overlay_tags":["通勤穿搭"]}`,
					},
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockGW.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "mock-quota-relay",
		BaseURL:         mockGW.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "openai_relay",
		Region:          "relay",
		SupportedModels: []string{"gpt-image-2", "glm-5.3-flash"},
		AllowAnyModel:   true,
		Priority:        1,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("save mock site failed: %v", err)
	}

	mvURI := "data:image/jpeg;base64," + b64Img
	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "10088990033",
		SkuName:       "灰蓝防风通勤夹克",
		MaxCount:      5,
		AssignDate:    "2026-12-06",
		CollectStatus: "manual",
		OrgID:         1,
		OrgName:       "平台内部",
		Multiview: &model.JdSkuMultiview{
			Status:        "ready",
			LabelMode:     "none",
			HasSide:       true,
			HasBack:       false,
			VerifiedViews: []string{"front", "side"},
			Summary:       "灰蓝防风夹克",
			URL:           mvURI,
		},
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}

	// 2. 0 额度账号请求非自建外部模型必须被前置 402 拦截
	recZero := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuID), zeroTok, map[string]any{
		"slotIndex":       1,
		"mode":            "grid",
		"useVisualAssets": false,
		"imageModel":      "gpt-image-2",
	})
	if recZero.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for 0-quota user on non-self-host model, got %d body=%s", recZero.Code, recZero.Body.String())
	}

	// 3. 有额度账号请求成功，且记录的 AiTask 统一填入 OwnerSubject=user:<uid>
	recRich := doJSONRequest(t, handler, http.MethodPost, fmt.Sprintf("/api/jd/graphic/skus/%d/generate-post", skuID), richTok, map[string]any{
		"slotIndex":       1,
		"mode":            "grid",
		"useVisualAssets": false,
		"imageModel":      "gpt-image-2",
	})
	if recRich.Code != http.StatusOK {
		t.Fatalf("expected 200 for rich-quota user, got %d body=%s", recRich.Code, recRich.Body.String())
	}
	tasks, err := st.ListAiTasks("", "", "", 20)
	if err != nil || len(tasks) == 0 {
		t.Fatalf("list ai tasks failed: len=%d err=%v", len(tasks), err)
	}
	wantSubj := fmt.Sprintf("user:%d", richUser.ID)
	for _, tk := range tasks {
		if tk.OwnerSubject != wantSubj {
			t.Fatalf("expected task %s (%s) OwnerSubject=%q, got %q", tk.TaskID, tk.Modality, wantSubj, tk.OwnerSubject)
		}
	}
}
