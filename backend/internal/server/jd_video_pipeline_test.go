package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"

	"github.com/xuri/excelize/v2"
)

func buildTestPNGBytes(w, h int, c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func buildTestSineMP3OrWAVBytes(durSec float64) []byte {
	// 返回标准 RIFF WAV 字节并用 ffmpeg 转为 MP3（若测试环境无 libmp3lame 则回退 WAV）
	const sr = 24000
	frames := int(durSec * sr)
	pcm := make([]byte, frames*2)
	for i := 0; i < frames; i++ {
		v := int16(math.Sin(2*math.Pi*440*float64(i)/sr) * 8000)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	var hdr bytes.Buffer
	dataSize := uint32(len(pcm))
	hdr.WriteString("RIFF")
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(36+dataSize))
	hdr.WriteString("WAVE")
	hdr.WriteString("fmt ")
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(16))
	_ = binary.Write(&hdr, binary.LittleEndian, uint16(1))
	_ = binary.Write(&hdr, binary.LittleEndian, uint16(1))
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(sr))
	_ = binary.Write(&hdr, binary.LittleEndian, uint32(sr*2))
	_ = binary.Write(&hdr, binary.LittleEndian, uint16(2))
	_ = binary.Write(&hdr, binary.LittleEndian, uint16(16))
	hdr.WriteString("data")
	_ = binary.Write(&hdr, binary.LittleEndian, dataSize)
	hdr.Write(pcm)
	return hdr.Bytes()
}

func generateTestAnimated9x16MP4(t *testing.T, outPath string) []byte {
	t.Helper()
	ffmpegBin, err := resolveMediaBin("ffmpeg")
	if err != nil {
		t.Skip("系统未安装 ffmpeg，跳过真实混流端到端测试")
	}
	// 使用 testsrc2 (原生带运动色彩与计数器，保证 3 帧像素差高) + sine 音轨生成 15 秒 1080x1920 测试视频
	cmd := exec.Command(ffmpegBin,
		"-y",
		"-f", "lavfi", "-i", "testsrc2=size=540x960:rate=15:duration=15",
		"-f", "lavfi", "-i", "sine=frequency=220:sample_rate=24000:duration=15",
		"-vf", "scale=1080:1920",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "96k",
		outPath,
	)
	if out, runErr := cmd.CombinedOutput(); runErr != nil {
		t.Fatalf("生成测试 9:16 MP4 失败: %v\n%s", runErr, string(out))
	}
	b, rErr := os.ReadFile(outPath)
	if rErr != nil {
		t.Fatalf("读取测试 MP4 失败: %v", rErr)
	}
	return b
}

func TestJdVideoFullPipelineAndQuickRemux(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	_ = aigateway.EnsureBuiltinCatalog(st)

	tmpRaw := filepath.Join(t.TempDir(), "mock_magi_15s.mp4")
	mockRawMP4 := generateTestAnimated9x16MP4(t, tmpRaw)
	mockKeyPNG := buildTestPNGBytes(540, 960, color.RGBA{R: 70, G: 130, B: 180, A: 255})
	mockTTSBytes := buildTestSineMP3OrWAVBytes(14.1)

	var magiSubmitCount int32
	var ttsCallCount int32
	var capturedEnhancePrompt any = "unset"
	var capturedDuration int64
	var capturedRatio string

	var upstreamSrv *httptest.Server
	upstreamSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/images/generations" || r.URL.Path == "/v1/images/edits":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"b64_json": base64.StdEncoding.EncodeToString(mockKeyPNG)},
				},
			})
		case r.URL.Path == "/v1/assets":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 90001})
		case r.URL.Path == "/v2/generations" && r.Method == http.MethodPost:
			atomic.AddInt32(&magiSubmitCount, 1)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			capturedEnhancePrompt = body["enhancePrompt"]
			if d, ok := body["duration"].(float64); ok {
				capturedDuration = int64(d)
			}
			if ar, ok := body["aspectRatio"].(string); ok {
				capturedRatio = ar
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "magi-job-777"})
		case r.URL.Path == "/v2/generations/magi-job-777" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "magi-job-777",
				"status": "SUCCEEDED",
				"output": map[string]any{
					"videoUrl": upstreamSrv.URL + "/mock/magi_15s.mp4",
				},
			})
		case r.URL.Path == "/mock/magi_15s.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(mockRawMP4)
		case r.URL.Path == "/v1/chat/completions":
			respJSON := `{
				"title": "风大出门总抓这件，黑三合一真省心",
				"voiceover_segments": [
					{"slot": "0-3.5s", "text": "早晚起风出门总抓这件黑三合一"},
					{"slot": "3.5-10s", "text": "拉高立领直接护住脖子不漏风，内胆摇粒绒贴身穿暖得很快"},
					{"slot": "10-14.6s", "text": "外面单穿也很利落，日常通勤穿特别省心"}
				],
				"voiceover_text": "早晚起风出门总抓这件黑三合一，拉高立领直接护住脖子不漏风，内胆摇粒绒贴身穿暖得很快，外面单穿也很利落，日常通勤穿特别省心。",
				"overlay_badges": ["黑三合一防风", "立体护颈立领"]
			}`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": respJSON}},
				},
			})
		case r.URL.Path == "/minimax/v1/t2a_v2":
			atomic.AddInt32(&ttsCallCount, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"audio":  hex.EncodeToString(mockTTSBytes),
					"status": 2,
					"subtitles": []map[string]any{
						{"text": "早晚起风出门总抓这件黑三合一", "start_time": 120, "end_time": 4200},
						{"text": "拉高立领直接护住脖子不漏风", "start_time": 4350, "end_time": 9000},
						{"text": "日常通勤穿特别省心", "start_time": 9200, "end_time": 13900},
					},
				},
				"extra_info": map[string]any{"audio_length": 14100},
				"base_resp":  map[string]any{"status_code": 0, "status_msg": "success"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamSrv.Close()

	// 注册模拟 Comfly（绘图/对话/MiniMax TTS）和模拟 Sand AI（MAGI-2）
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Comfly",
		BaseURL:         upstreamSrv.URL,
		APIKey:          "sk-comfly-test",
		ProtocolMode:    "openai_relay",
		AllowAnyModel:   true,
		SupportedModels: []string{"gpt-image-2.6-sunburst", "gemini-4-argon", "speech-2.8-hd"},
		Priority:        120,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("保存 Comfly 测试站点失败: %v", err)
	}
	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "Sand AI",
		BaseURL:         upstreamSrv.URL,
		APIKey:          "sk-sand-test",
		ProtocolMode:    "sandai_cn",
		SupportedModels: []string{"magi-2"},
		Priority:        120,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("保存 Sand AI 测试站点失败: %v", err)
	}

	// 准备多视图 PNG 至 ai-outputs 目录，避免外网拉图
	mvOutDir := filepath.Join(st.DataDir(), "ai-outputs")
	_ = os.MkdirAll(mvOutDir, 0o755)
	_ = os.WriteFile(filepath.Join(mvOutDir, "mv_test.png"), buildTestPNGBytes(960, 540, color.RGBA{R: 30, G: 30, B: 30, A: 255}), 0o644)

	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:        "video",
		SkuID:          "10099887766",
		SkuName:        "户外男士三合一防风冲锋衣 黑色",
		CatL1:          "运动户外",
		CatL2:          "户外服饰",
		CatL3:          "冲锋衣裤",
		MaxCount:       5,
		AssignDate:     "2026-12-05",
		CollectedTitle: "户外男士三合一防风冲锋衣",
		CollectStatus:  "success",
		OrgID:          1,
		OrgName:        "平台自营",
		Multiview: &model.JdSkuMultiview{
			Status:        "ready",
			URL:           "/api/open/v1/files/mv_test.png",
			VerifiedViews: []string{"FRONT", "SIDE"},
			HasSide:       true,
			HasBack:       false,
			Summary:       "黑色立领冲锋衣正+侧两视角",
		},
	})
	if err != nil {
		t.Fatalf("保存测试 SKU 失败: %v", err)
	}

	jobID, err := st.CreateJdVideoJob(model.JdVideoJob{
		JobCode:     "JDV-TEST-1",
		SkuPoolID:   skuID,
		SkuID:       "10099887766",
		OrgID:       1,
		SlotIndex:   1,
		Status:      "PENDING",
		AudioMode:   "voiceover",
		CreatorID:   1,
		CreatorName: "测试运营",
	})
	if err != nil {
		t.Fatalf("创建测试视频任务失败: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	doneJob, execErr := srv.ExecuteJdVideoJob(ctx, jobID, JdVideoExecOptions{
		ImageModel:       "gpt-image-2.6-sunburst",
		CopywritingModel: "gemini-4-argon",
	})
	if execErr != nil {
		t.Fatalf("ExecuteJdVideoJob 失败: %v", execErr)
	}
	if doneJob.Status != "SUCCEEDED" || doneJob.ContentID <= 0 {
		t.Fatalf("任务未正常完成: %+v", doneJob)
	}
	if capturedEnhancePrompt != false {
		t.Fatalf("MAGI-2 请求必须关闭 enhancePrompt 以锁定时间轴，实际=%v", capturedEnhancePrompt)
	}
	if capturedDuration != 15 || capturedRatio != "9:16" {
		t.Fatalf("MAGI-2 参数异常: duration=%d ratio=%s", capturedDuration, capturedRatio)
	}
	if doneJob.DurationSec < 14 || doneJob.DurationSec > 15 {
		t.Fatalf("成片时长未落入 14~15s 甜区: %d", doneJob.DurationSec)
	}

	content, err := st.GetJdContent(doneJob.ContentID)
	if err != nil || content == nil {
		t.Fatalf("未读取到已生成的 jd_contents 视频记录: %v", err)
	}
	if content.BizType != "video" || content.AspectRatio != "9:16" || len(content.MediaFiles) < 2 {
		t.Fatalf("视频成片元数据异常: %+v", content)
	}
	hasVTT := false
	for _, mf := range content.MediaFiles {
		if strings.HasSuffix(mf.StoredName, ".vtt") {
			hasVTT = true
		}
	}
	if !hasVTT {
		t.Fatalf("口播模式成片应同时挂载 .vtt 字幕文件: %+v", content.MediaFiles)
	}

	// 验证零算力 5 秒重压接口：切换为无口播纯配乐模式，且上游 MAGI-2 提交次数保持为 1（绝不重调）
	lead := &model.User{ID: 1, Username: "lead", Role: "admin", Nickname: "测试主管", DeptCode: "jd", AllowedProjects: []string{"jd_video"}}
	rec, reply := callAs(t, srv.handleRemuxJdVideoItem, lead, http.MethodPost, "/api/jd/video/items/1/remux", map[string]any{
		"audioMode":     "ambient_bgm",
		"title":         "降温直接抓这件，黑三合一不闷汗",
		"overlayBadges": []string{"黑三合一外套", "立领防风实穿"},
	}, map[string]string{"id": "1"})
	if rec.Code != http.StatusOK || !reply.Success {
		t.Fatalf("/remux 切换无口播失败: code=%d msg=%s", rec.Code, reply.ErrorMessage)
	}
	if atomic.LoadInt32(&magiSubmitCount) != 1 {
		t.Fatalf("重压不应再次触发 MAGI-2 上游生成，实际调用次数=%d", magiSubmitCount)
	}
	if atomic.LoadInt32(&ttsCallCount) != 1 {
		t.Fatalf("切无口播不应新增 TTS 调用，实际调用次数=%d", ttsCallCount)
	}

	// 验证共享 SKU 池接口在 bizType=video 视角下正确聚合 ProducedCount=1
	skuRec, skuReply := callAs(t, srv.handleListJdVideoSkus, lead, http.MethodGet, "/api/jd/video/skus", nil, nil)
	if skuRec.Code != http.StatusOK || !skuReply.Success {
		t.Fatalf("GET /api/jd/video/skus 失败: code=%d msg=%s", skuRec.Code, skuReply.ErrorMessage)
	}
	var skuData struct {
		Items []model.JdSkuPoolItem `json:"items"`
	}
	_ = json.Unmarshal(skuReply.Data, &skuData)
	if len(skuData.Items) != 1 || skuData.Items[0].ProducedCount != 1 {
		t.Fatalf("视频 SKU 池应聚合 ProducedCount=1，实际=%+v", skuData.Items)
	}
}

func TestJdVideoAndGraphicSkuPoolStrictIsolation(t *testing.T) {
	srv, handler, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()
	const jwtSecret = "test-dual-surface-jwt-secret-key-0123456789"

	// 1. 同一 org_id + assign_date + sku_id 分别写入 graphic 与 video，唯一键不应冲突，生成两条隔离记录
	gID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "graphic",
		SkuID:         "10088776655",
		SkuName:       "图文专属商品A",
		AssignDate:    "2026-12-05",
		CollectStatus: "success",
		OrgID:         1,
	})
	if err != nil || gID <= 0 {
		t.Fatalf("写入图文 SKU 失败: %v", err)
	}
	vID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "video",
		SkuID:         "10088776655",
		SkuName:       "视频专属商品A",
		AssignDate:    "2026-12-05",
		CollectStatus: "success",
		OrgID:         1,
	})
	if err != nil || vID <= 0 || vID == gID {
		t.Fatalf("写入同日同编号视频 SKU 不应冲突且应生成独立记录: gID=%d vID=%d err=%v", gID, vID, err)
	}

	adminUser, _ := st.CreateUser(model.User{
		Username: "iso_admin",
		Nickname: "超管",
		Role:     "admin",
		Status:   1,
	}, "Pass1234!")
	adminTok := mustSignToken(t, jwtSecret, adminUser)

	// 2. 通过视频专属导表接口导入新视频 SKU，验证不进入图文列表
	impRec := doJSONRequest(t, handler, http.MethodPost, "/api/jd/video/skus/import", adminTok, map[string]any{
		"assignDate": "2026-12-05",
		"rawText":    "商品sku编号\tSku名称\t最大可制作\n10099001122\t视频导入专属品B\t3",
	})
	if impRec.Code != http.StatusOK {
		t.Fatalf("视频独立导表失败: code=%d body=%s", impRec.Code, impRec.Body.String())
	}

	// 3. 验证 GET /api/jd/graphic/skus 只能看到 graphic；GET /api/jd/video/skus 只能看到 video
	gListRec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/skus", adminTok, nil)
	if gListRec.Code != http.StatusOK {
		t.Fatalf("查询图文 SKU 失败: code=%d", gListRec.Code)
	}
	var gListResp struct {
		Success bool `json:"success"`
		Data    struct {
			Items []model.JdSkuPoolItem `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(gListRec.Body.Bytes(), &gListResp)
	if len(gListResp.Data.Items) != 1 || gListResp.Data.Items[0].ID != gID {
		t.Fatalf("图文 SKU 列表出现跨池串行数据，期望仅含 gID=%d，实际=%+v", gID, gListResp.Data.Items)
	}

	vListRec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/video/skus", adminTok, nil)
	if vListRec.Code != http.StatusOK {
		t.Fatalf("查询视频 SKU 失败: code=%d", vListRec.Code)
	}
	var vListResp struct {
		Success bool `json:"success"`
		Data    struct {
			Items []model.JdSkuPoolItem `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(vListRec.Body.Bytes(), &vListResp)
	if len(vListResp.Data.Items) != 2 {
		t.Fatalf("视频 SKU 列表应恰好有 2 条独立记录（vID + 导入B），实际=%d", len(vListResp.Data.Items))
	}
	for _, it := range vListResp.Data.Items {
		if it.BizType != "video" || it.ID == gID {
			t.Fatalf("视频 SKU 列表包含非法跨池记录: %+v", it)
		}
	}

	// 4. 验证跨池操作拦截：把图文 gID 传给视频生成，把视频 vID 传给图文发布/删除，均必须被拒绝
	crossVidRec := doJSONRequest(t, handler, http.MethodPost, "/api/jd/video/skus/"+strconvInt64(gID)+"/generate-video", adminTok, map[string]any{
		"autoMultiview": true,
	})
	if crossVidRec.Code == http.StatusOK {
		t.Fatalf("视频生片接口不应允许引用图文 SKU (id=%d)", gID)
	}

	crossGfxRec := doJSONRequest(t, handler, http.MethodPost, "/api/jd/graphic/skus/"+strconvInt64(vID)+"/generate-post", adminTok, map[string]any{
		"slotIndex": 1,
	})
	if crossGfxRec.Code == http.StatusOK {
		t.Fatalf("图文生帖接口不应允许引用视频 SKU (id=%d)", vID)
	}

	crossDelRec := doJSONRequest(t, handler, http.MethodDelete, "/api/jd/graphic/skus/"+strconvInt64(vID), adminTok, nil)
	if crossDelRec.Code == http.StatusOK {
		t.Fatalf("图文删除接口不应允许删除视频 SKU (id=%d)", vID)
	}

	// 5. 纯 jd_video 运营角色（无 jd_graphic 权限）无法调用图文 SKU 接口，且仅可读视频 SKU 参考图文件
	videoOnlyCreated, _ := st.CreateUser(model.User{
		Username:        "vid_op_iso",
		Nickname:        "视频运营",
		Role:            "biz_uploader",
		DeptCode:        "jd",
		BizLine:         "jd_video",
		OrgID:           1,
		AllowedProjects: []string{"jd_video"},
		Status:          1,
	}, "Pass1234!")
	videoTok := mustSignToken(t, jwtSecret, videoOnlyCreated)

	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/graphic/skus", videoTok, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("纯 jd_video 运营不应访问图文 SKU 列表: got=%d want=403", rec.Code)
	}
	if rec := doJSONRequest(t, handler, http.MethodGet, "/api/jd/video/skus", videoTok, nil); rec.Code != http.StatusOK {
		t.Fatalf("纯 jd_video 运营应可访问视频 SKU 列表: got=%d want=200 body=%s", rec.Code, rec.Body.String())
	}

	vidDir := filepath.Join(st.DataDir(), "jd_sku_pool", strconvInt64(vID))
	gfxDir := filepath.Join(st.DataDir(), "jd_sku_pool", strconvInt64(gID))
	_ = os.MkdirAll(vidDir, 0o755)
	_ = os.MkdirAll(gfxDir, 0o755)
	_ = os.WriteFile(filepath.Join(vidDir, "ref.png"), buildTestPNGBytes(16, 16, color.RGBA{R: 10, G: 20, B: 30, A: 255}), 0o644)
	_ = os.WriteFile(filepath.Join(gfxDir, "ref.png"), buildTestPNGBytes(16, 16, color.RGBA{R: 10, G: 20, B: 30, A: 255}), 0o644)

	reqVidImg, replyVidImg := callAs(t, srv.handleServeJdSkuRefImage, videoOnlyCreated, http.MethodGet, "/api/jd/graphic/sku-files/"+strconvInt64(vID)+"/ref.png", nil, map[string]string{"id": strconvInt64(vID), "name": "ref.png"})
	if reqVidImg.Code != http.StatusOK {
		t.Fatalf("纯 jd_video 运营应可读取视频 SKU 参考图: code=%d msg=%s", reqVidImg.Code, replyVidImg.ErrorMessage)
	}
	reqGfxImg, _ := callAs(t, srv.handleServeJdSkuRefImage, videoOnlyCreated, http.MethodGet, "/api/jd/graphic/sku-files/"+strconvInt64(gID)+"/ref.png", nil, map[string]string{"id": strconvInt64(gID), "name": "ref.png"})
	if reqGfxImg.Code != http.StatusForbidden {
		t.Fatalf("纯 jd_video 运营不应读取图文 SKU 参考图: got code=%d want=403", reqGfxImg.Code)
	}
}

func TestJdVideoZombieCleanupResumeAndSlotLock(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	_ = aigateway.EnsureBuiltinCatalog(st)

	tmpRaw := filepath.Join(t.TempDir(), "mock_magi_resume.mp4")
	mockRawMP4 := generateTestAnimated9x16MP4(t, tmpRaw)
	mockKeyPNG := buildTestPNGBytes(540, 960, color.RGBA{R: 50, G: 100, B: 150, A: 255})

	var imgCallCount int32
	var magiCallCount int32
	var upstreamSrv *httptest.Server
	upstreamSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/v1/images/"):
			atomic.AddInt32(&imgCallCount, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(mockKeyPNG)}},
			})
		case r.URL.Path == "/v2/generations" && r.Method == http.MethodPost:
			atomic.AddInt32(&magiCallCount, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "magi-unexpected-resubmit"})
		case r.URL.Path == "/v2/generations/magi-existing-888" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "magi-existing-888",
				"status": "SUCCEEDED",
				"output": map[string]any{"videoUrl": upstreamSrv.URL + "/mock/resume.mp4"},
			})
		case r.URL.Path == "/mock/resume.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(mockRawMP4)
		case r.URL.Path == "/v1/chat/completions":
			respJSON := `{
				"title": "风大出门总抓这件，黑三合一真省心",
				"voiceover_segments": [
					{"slot": "0-3.5s", "text": "早晚起风出门总抓这件黑三合一"},
					{"slot": "3.5-10s", "text": "拉高立领护住脖子不漏风，内胆贴身穿暖得很快"},
					{"slot": "10-14.6s", "text": "日常通勤穿特别省心"}
				],
				"voiceover_text": "早晚起风出门总抓这件黑三合一，拉高立领护住脖子不漏风，内胆贴身穿暖得很快，日常通勤穿特别省心。",
				"overlay_badges": ["黑三合一防风", "立体护颈立领"]
			}`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": respJSON}}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamSrv.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "ComflyResume",
		BaseURL:         upstreamSrv.URL,
		APIKey:          "sk-test",
		ProtocolMode:    "openai_relay",
		AllowAnyModel:   true,
		SupportedModels: []string{"gpt-image-2.6-sunburst", "gemini-4-argon"},
		Priority:        120,
		Enabled:         true,
	})
	sandSiteID, _ := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "SandResume",
		BaseURL:         upstreamSrv.URL,
		APIKey:          "sk-sand",
		ProtocolMode:    "sandai_cn",
		SupportedModels: []string{"magi-2"},
		Priority:        120,
		Enabled:         true,
	})

	mvOutDir := filepath.Join(st.DataDir(), "ai-outputs")
	_ = os.MkdirAll(mvOutDir, 0o755)
	_ = os.WriteFile(filepath.Join(mvOutDir, "mv_resume.png"), buildTestPNGBytes(960, 540, color.RGBA{R: 40, G: 40, B: 40, A: 255}), 0o644)

	skuPoolID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "video",
		SkuID:         "10077889900",
		SkuName:       "户外防风三合一冲锋衣",
		CatL1:         "运动户外",
		CatL2:         "户外服饰",
		CatL3:         "冲锋衣裤",
		MaxCount:      2,
		AssignDate:    "2026-12-05",
		CollectStatus: "success",
		OrgID:         1,
		Multiview: &model.JdSkuMultiview{
			Status:        "ready",
			URL:           "/api/open/v1/files/mv_resume.png",
			VerifiedViews: []string{"FRONT", "SIDE"},
			HasSide:       true,
			HasBack:       false,
			Summary:       "黑色立领冲锋衣正+侧两视角",
		},
	})
	if err != nil {
		t.Fatalf("保存测试 SKU 失败: %v", err)
	}
	sku, _ := st.GetJdSkuPoolItem(skuPoolID)

	// 1. 测试并发槽位互斥：先占位槽位 1 和槽位 2，再申请自动分配必须报冲突而非覆盖槽位 1
	s1, code1, err1 := srv.allocateAndMarkJdVideoSlot(*sku, 0)
	if err1 != nil || code1 != http.StatusOK || s1 != 1 {
		t.Fatalf("期望首次分配槽位 1，实际 s=%d code=%d err=%v", s1, code1, err1)
	}
	s2, code2, err2 := srv.allocateAndMarkJdVideoSlot(*sku, 0)
	if err2 != nil || code2 != http.StatusOK || s2 != 2 {
		t.Fatalf("期望第二次分配槽位 2，实际 s=%d code=%d err=%v", s2, code2, err2)
	}
	if s3, code3, err3 := srv.allocateAndMarkJdVideoSlot(*sku, 0); err3 == nil || code3 != http.StatusConflict || s3 != 0 {
		t.Fatalf("满槽/全部在途时应拒绝分配并返回 409，实际 s=%d code=%d err=%v", s3, code3, err3)
	}
	releaseVideoSlotInFlight(sku.ID, 1)
	releaseVideoSlotInFlight(sku.ID, 2)

	// 2. 构造重启遗留僵尸中间态任务（MAGI_SUBMITTED 且有已有 keyframe.png 与 MagiAiTaskID）
	aiTaskID := "ai_vid_resume_888"
	if err := st.SaveAiTask(model.AiTask{
		TaskID:         aiTaskID,
		Modality:       "video",
		ModelID:        "magi-2",
		SiteID:         sandSiteID,
		SiteName:       "SandResume",
		SiteBaseURL:    upstreamSrv.URL,
		UpstreamTaskID: "magi-existing-888",
		PollURL:        upstreamSrv.URL + "/v2/generations/magi-existing-888",
		Status:         "RUNNING",
	}); err != nil {
		t.Fatalf("创建预置 AiTask 失败: %v", err)
	}
	zombieID, err := st.CreateJdVideoJob(model.JdVideoJob{
		JobCode:        "JDV-ZOMBIE-1",
		SkuPoolID:      skuPoolID,
		SkuID:          sku.SkuID,
		OrgID:          1,
		SlotIndex:      1,
		Status:         "MAGI_SUBMITTED",
		AudioMode:      "ambient_bgm",
		KeyframeURL:    "/api/jd/video/jobs/1/keyframes/keyframe.png",
		MagiAiTaskID:   aiTaskID,
		MagiUpstreamID: "magi-existing-888",
		CreatorID:      1,
		CreatorName:    "tester",
	})
	if err != nil {
		t.Fatalf("创建僵尸 Job 失败: %v", err)
	}
	jobDir := filepath.Join(st.DataDir(), "jd_video_jobs", strconvInt64(zombieID))
	_ = os.MkdirAll(jobDir, 0o755)
	_ = os.WriteFile(filepath.Join(jobDir, "keyframe.png"), mockKeyPNG, 0o644)

	lead := &model.User{ID: 1, Username: "lead", Role: "admin", Nickname: "测试主管", DeptCode: "jd", AllowedProjects: []string{"jd_video"}}
	listRec, listReply := callAs(t, srv.handleListJdVideoJobs, lead, http.MethodGet, "/api/jd/video/jobs", nil, nil)
	if listRec.Code != http.StatusOK || !listReply.Success {
		t.Fatalf("查询视频任务失败: code=%d msg=%s", listRec.Code, listReply.ErrorMessage)
	}
	afterList, _ := st.GetJdVideoJob(zombieID)
	if afterList == nil || afterList.Status != "FAILED" {
		t.Fatalf("无活跃协程托管的僵尸 Job 应在查询时被清理为 FAILED，实际=%+v", afterList)
	}

	// 3. 传入 resumeJobId 断点续跑，必须零重复扣费（不重调生图与 MAGI-2 提交）并完成成片
	resRec, resReply := callAs(t, srv.handleGenerateJdSkuVideo, lead, http.MethodPost, "/api/jd/video/skus/"+strconvInt64(skuPoolID)+"/generate-video", map[string]any{
		"resumeJobId": zombieID,
		"audioMode":   "ambient_bgm",
	}, map[string]string{"id": strconvInt64(skuPoolID)})
	if resRec.Code != http.StatusOK || !resReply.Success {
		t.Fatalf("断点续跑请求失败: code=%d msg=%s", resRec.Code, resReply.ErrorMessage)
	}

	deadline := time.Now().Add(45 * time.Second)
	var finalJob *model.JdVideoJob
	for time.Now().Before(deadline) {
		j, _ := st.GetJdVideoJob(zombieID)
		if j != nil && (j.Status == "SUCCEEDED" || j.Status == "FAILED") {
			finalJob = j
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if finalJob == nil || finalJob.Status != "SUCCEEDED" || finalJob.ContentID <= 0 {
		t.Fatalf("断点续跑未成功完成: %+v", finalJob)
	}
	if atomic.LoadInt32(&imgCallCount) != 0 {
		t.Fatalf("断点续跑已有 KeyframeURL 不应再次调用生图扣费，实际=%d", imgCallCount)
	}
	if atomic.LoadInt32(&magiCallCount) != 0 {
		t.Fatalf("断点续跑已有 MagiAiTaskID 不应再次提交 MAGI-2 扣费，实际=%d", magiCallCount)
	}
}

func TestJdVideoRemuxPreservesCoverAndUpdatesTitleFirst(t *testing.T) {
	srv, st, _ := setupTestServer(t)
	tmpRaw := filepath.Join(t.TempDir(), "raw_clean.mp4")
	rawBytes := generateTestAnimated9x16MP4(t, tmpRaw)

	cloudCoverURL := "https://example-tos.volces.com/jd/cover.jpg"
	cid, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "video",
		SkuID:       "10066554433",
		ProductName: "测试防风外套",
		Title:       "重压前的旧视频标题",
		BodyText:    "旧标签",
		AspectRatio: "9:16",
		SlotIndex:   1,
		AuditStatus: "pending",
		OrgID:       1,
	})
	if err != nil {
		t.Fatalf("创建测试视频记录失败: %v", err)
	}
	_ = st.UpdateJdMediaFiles(cid, cloudCoverURL, []model.JdMediaFile{
		{Name: "video.mp4", StoredName: "video.mp4", URL: "/api/jd/files/" + strconvInt64(cid) + "/video.mp4", MimeType: "video/mp4"},
		{Name: "cover.jpg", StoredName: "cover.jpg", URL: cloudCoverURL, MimeType: "image/jpeg", Size: 12345},
	})

	composedDir := filepath.Join(st.DataDir(), "jd", strconvInt64(cid), "composed")
	_ = os.MkdirAll(composedDir, 0o755)
	_ = os.WriteFile(filepath.Join(composedDir, "raw_clean.mp4"), rawBytes, 0o644)
	recipeRaw, _ := json.Marshal(jdVideoRecipeMeta{
		AudioMode:     "ambient_bgm",
		Title:         "重压前的旧视频标题",
		OverlayBadges: []string{"旧标签"},
	})
	_ = os.WriteFile(filepath.Join(composedDir, "video_recipe.json"), recipeRaw, 0o644)

	lead := &model.User{ID: 1, Username: "lead", Role: "admin", Nickname: "测试主管", DeptCode: "jd", AllowedProjects: []string{"jd_video"}}
	rec, reply := callAs(t, srv.handleRemuxJdVideoItem, lead, http.MethodPost, "/api/jd/video/items/"+strconvInt64(cid)+"/remux", map[string]any{
		"audioMode":     "ambient_bgm",
		"title":         "重压后的全新种草标题",
		"overlayBadges": []string{"全新卖点"},
	}, map[string]string{"id": strconvInt64(cid)})
	if rec.Code != http.StatusOK || !reply.Success {
		t.Fatalf("remux 失败: code=%d msg=%s", rec.Code, reply.ErrorMessage)
	}

	copyTxt, rErr := os.ReadFile(filepath.Join(st.DataDir(), "jd", strconvInt64(cid), "文案.txt"))
	if rErr != nil || !strings.Contains(string(copyTxt), "重压后的全新种草标题") {
		t.Fatalf("remux 应先更新标题再同步归档 文案.txt，实际=%q err=%v", string(copyTxt), rErr)
	}

	updated, _ := st.GetJdContent(cid)
	if updated == nil || updated.CoverURL != cloudCoverURL {
		t.Fatalf("remux 后应保留原云端 CoverURL=%s，实际=%+v", cloudCoverURL, updated)
	}
	var hasVideoV, hasCover bool
	for _, mf := range updated.MediaFiles {
		if mf.StoredName == "video.mp4" && strings.Contains(mf.URL, "?v=") {
			hasVideoV = true
		}
		if mf.StoredName == "cover.jpg" && mf.URL == cloudCoverURL {
			hasCover = true
		}
	}
	if !hasVideoV || !hasCover {
		t.Fatalf("remux 后应为 video.mp4 附带 ?v= 防缓存并保留原 cover.jpg 条目: %+v", updated.MediaFiles)
	}
}

func TestJdVideoRejectedSlotReuseRecipeFallbackAndLongMux(t *testing.T) {
	if _, err := resolveMediaBin("ffmpeg"); err != nil {
		t.Skipf("本机未安装 ffmpeg，跳过测试: %v", err)
	}
	if _, err := resolveMediaBin("ffprobe"); err != nil {
		t.Skipf("本机未安装 ffprobe，跳过测试: %v", err)
	}

	srv, st, _ := setupTestServer(t)
	skuID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType:       "video",
		SkuID:         "10077889900",
		SkuName:       "户外圆领纯棉卫衣",
		MaxCount:      1,
		CollectStatus: "success",
		OrgID:         1,
	})
	if err != nil {
		t.Fatalf("save sku failed: %v", err)
	}
	sku, _ := st.GetJdSkuPoolItem(skuID)

	// 1. 满槽但状态为 rejected 时，允许自动分配和显式指定重做；pending/approved 时禁止覆盖
	rejCID, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "video",
		SkuPoolID:   skuID,
		SkuID:       sku.SkuID,
		ProductName: sku.SkuName,
		Title:       "被驳回的原槽位视频标题",
		SlotIndex:   1,
		AuditStatus: "rejected",
		OrgID:       1,
	})
	if err != nil {
		t.Fatalf("save rejected content failed: %v", err)
	}
	if slot, code, sErr := srv.allocateAndMarkJdVideoSlot(*sku, 0); sErr != nil || code != http.StatusOK || slot != 1 {
		t.Fatalf("expected auto slot allocation to reuse rejected slot 1, got slot=%d code=%d err=%v", slot, code, sErr)
	}
	releaseVideoSlotInFlight(sku.ID, 1)
	if slot, code, sErr := srv.allocateAndMarkJdVideoSlot(*sku, 1); sErr != nil || code != http.StatusOK || slot != 1 {
		t.Fatalf("expected explicit slot 1 allocation to reuse rejected slot 1, got slot=%d code=%d err=%v", slot, code, sErr)
	}
	releaseVideoSlotInFlight(sku.ID, 1)

	// 2. 即使 composed/ 目录被删除，也能通过 jd_video_jobs 兜底读取配方与 raw_clean.mp4
	jobDir := filepath.Join(st.DataDir(), "jd_video_jobs", "88")
	_ = os.MkdirAll(jobDir, 0o755)
	jobRaw := filepath.Join(jobDir, "raw_clean.mp4")
	_ = generateTestAnimated9x16MP4(t, jobRaw)
	recipeJSONBytes, _ := json.Marshal(jdVideoRecipeMeta{
		AudioMode:         "voiceover",
		VoicePoolID:       "v_m_25_urban",
		Title:             "被驳回的原槽位视频标题",
		VoiceoverText:     "早晚通勤穿这件圆领卫衣真的很舒服，透气又不起球，版型也够宽松。",
		VoiceoverSegments: []model.JdVideoVoiceoverSegment{{Slot: "0-5s", Text: "早晚通勤穿这件圆领卫衣真的很舒服"}, {Slot: "5-15s", Text: "透气又不起球，版型也够宽松"}},
		OverlayBadges:     []string{"圆领纯棉卫衣"},
	})
	_, err = st.CreateJdVideoJob(model.JdVideoJob{
		JobCode:      "JDV-FALLBACK-88",
		SkuPoolID:    skuID,
		SkuID:        sku.SkuID,
		OrgID:        1,
		SlotIndex:    1,
		Status:       "SUCCEEDED",
		AudioMode:    "voiceover",
		RawVideoPath: jobRaw,
		ContentID:    rejCID,
		RecipeJSON:   string(recipeJSONBytes),
	})
	if err != nil {
		t.Fatalf("create video job failed: %v", err)
	}

	lead := &model.User{ID: 1, Username: "lead", Role: "admin", Nickname: "测试主管", DeptCode: "jd", AllowedProjects: []string{"jd_video"}}
	recRecipe, repRecipe := callAs(t, srv.handleGetJdVideoContentRecipe, lead, http.MethodGet, "/api/jd/video/contents/"+strconvInt64(rejCID)+"/recipe", nil, map[string]string{"id": strconvInt64(rejCID)})
	if recRecipe.Code != http.StatusOK || !repRecipe.Success {
		t.Fatalf("recipe fallback failed: %d %s", recRecipe.Code, repRecipe.ErrorMessage)
	}
	var recipeData map[string]any
	_ = json.Unmarshal(repRecipe.Data, &recipeData)
	if canQuick, _ := recipeData["canQuickRemux"].(bool); !canQuick {
		t.Fatalf("expected canQuickRemux=true via jd_video_jobs fallback, got %+v", recipeData)
	}

	// 3. ambient_bgm 标题含违禁词应被 remux 拦截；合法标题重压后 rejected 应回流 pending；供应商重压 approved 应回流 pending
	recBad, _ := callAs(t, srv.handleRemuxJdVideoItem, lead, http.MethodPost, "/api/jd/video/items/"+strconvInt64(rejCID)+"/remux", map[string]any{
		"audioMode":     "ambient_bgm",
		"title":         "全网第一必买卫衣推荐",
		"overlayBadges": []string{"纯棉卫衣"},
	}, map[string]string{"id": strconvInt64(rejCID)})
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected ambient_bgm remux with forbidden word '全网第一' to return 400, got %d", recBad.Code)
	}

	recGood, repGood := callAs(t, srv.handleRemuxJdVideoItem, lead, http.MethodPost, "/api/jd/video/items/"+strconvInt64(rejCID)+"/remux", map[string]any{
		"audioMode":     "ambient_bgm",
		"title":         "秋日通勤穿这件圆领卫衣超省心",
		"overlayBadges": []string{"宽松落肩版型"},
	}, map[string]string{"id": strconvInt64(rejCID)})
	if recGood.Code != http.StatusOK || !repGood.Success {
		t.Fatalf("expected valid ambient_bgm remux to succeed, got %d %s", recGood.Code, repGood.ErrorMessage)
	}
	afterRejRemux, _ := st.GetJdContent(rejCID)
	if afterRejRemux == nil || afterRejRemux.AuditStatus != "pending" {
		t.Fatalf("expected rejected content remux to reset status to pending, got %+v", afterRejRemux)
	}

	// 4. 供应商重压已审核+已上线成片，必须重置为 pending 并下线
	if _, err := st.AuditJdContentsWithGrade("video", []int64{rejCID}, "approved", "normal", "ok", "审核员"); err != nil {
		t.Fatalf("audit approve failed: %v", err)
	}
	if err := st.SetJdContentOnline(rejCID, "video", true, "JD-LIVE-999"); err != nil {
		t.Fatalf("set online failed: %v", err)
	}
	supplier := &model.User{ID: 88, Username: "sup_op", Role: "biz_uploader", DeptCode: "supplier", OrgID: 1, AllowedProjects: []string{"jd_video"}}
	recSup, repSup := callAs(t, srv.handleRemuxJdVideoItem, supplier, http.MethodPost, "/api/jd/video/items/"+strconvInt64(rejCID)+"/remux", map[string]any{
		"audioMode":     "ambient_bgm",
		"title":         "供应商调整后的日常卫衣标题",
		"overlayBadges": []string{"换季百搭"},
	}, map[string]string{"id": strconvInt64(rejCID)})
	if recSup.Code != http.StatusOK || !repSup.Success {
		t.Fatalf("supplier remux failed: %d %s", recSup.Code, repSup.ErrorMessage)
	}
	afterSupRemux, _ := st.GetJdContent(rejCID)
	if afterSupRemux == nil || afterSupRemux.AuditStatus != "pending" || afterSupRemux.PublishedOnline {
		t.Fatalf("supplier remux must reset approved/online item back to pending & offline, got %+v", afterSupRemux)
	}

	// 5. 超长 TTS (>15s) 混流应自动使用 atempo 温和加速与字幕缩放而不失败或硬截断
	ttsBytes := buildTestSineMP3OrWAVBytes(16.8)
	muxRes, mErr := muxJdSeedVideo(context.Background(), JdVideoMuxOptions{
		RawVideoPath:  jobRaw,
		AudioMode:     "voiceover",
		OverlayBadges: []string{"超长口播防截断"},
		TTSAudioBytes: ttsBytes,
		TTSFormat:     "wav",
		TTSDurationMs: 16800,
		Cues: []aigateway.SubtitleCue{
			{StartMs: 0, EndMs: 8000, Text: "第一句超长口播测试"},
			{StartMs: 8100, EndMs: 16800, Text: "最后一句末尾绝不被硬截断"},
		},
		OutVideoPath: filepath.Join(t.TempDir(), "out_long.mp4"),
		OutVttPath:   filepath.Join(t.TempDir(), "out_long.vtt"),
	})
	if mErr != nil || muxRes == nil || muxRes.DurationSec > 15 {
		t.Fatalf("overlong TTS mux failed or exceeded 15s: res=%+v err=%v", muxRes, mErr)
	}
	vttData, _ := os.ReadFile(muxRes.VttPath)
	if !strings.Contains(string(vttData), "最后一句末尾绝不被硬截断") {
		t.Fatalf("expected scaled WebVTT to retain final cue, got %s", string(vttData))
	}
}

func TestJdRBACExportZipXlsxAndVideoAsyncCollectIsolation(t *testing.T) {
	srv, st, secret := setupTestServer(t)
	h := srv.Handler()

	// 创建供应商机构用户（OrgID=2, DeptCode=supplier）与内部业务主管用户（OrgID=1）
	supLead, err := st.CreateUser(model.User{
		Username:        "sup_lead_rbac",
		Nickname:        "外包团队主管",
		Role:            "biz_lead",
		DeptCode:        "supplier",
		BizLine:         "jd_graphic",
		ProjectScopes:   "jd_graphic,jd_video",
		OrgID:           2,
		AllowedProjects: []string{"jd_graphic", "jd_video"},
		Status:          1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("create supplier lead failed: %v", err)
	}
	intLead, err := st.CreateUser(model.User{
		Username:        "int_lead_rbac",
		Nickname:        "内部主管",
		Role:            "biz_lead",
		DeptCode:        "jd",
		BizLine:         "jd_graphic",
		ProjectScopes:   "jd_graphic,jd_video",
		OrgID:           1,
		AllowedProjects: []string{"jd_graphic", "jd_video"},
		Status:          1,
	}, "pass1234")
	if err != nil {
		t.Fatalf("create internal lead failed: %v", err)
	}
	supTok := makeAuthToken(t, secret, supLead)
	intTok := makeAuthToken(t, secret, intLead)

	// 1. 外部供应商主管严禁清空视觉资产库、导入资产包或修改排期配置
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodDelete, "/api/jd/graphic/visual-assets", ""},
		{http.MethodPost, "/api/jd/graphic/visual-assets/import-bundle", `{"localDir":"/tmp/nope"}`},
		{http.MethodPut, "/api/jd/graphic/schedule-config", `{"nodes":[]}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+supTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for supplier lead on %s %s, got %d (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// 2. 供应商调用单图删除若携带 poseDisposition=delete_asset 必须返回 403
	cid, err := st.SaveJdContent(model.JdContentItem{
		BizType:     "graphic",
		SkuID:       "10044556677",
		AssignDate:  "2026-12-06",
		ProductName: "户外徒步软壳裤",
		Title:       "过审测试图文标题十三个字",
		BodyText:    strings.Repeat("真实体验细节分享，", 10),
		SlotIndex:   2,
		AuditStatus: "approved",
		OrgID:       2,
	})
	if err != nil {
		t.Fatalf("save graphic content failed: %v", err)
	}
	imgBytes := buildTestPNGBytes(120, 160, color.RGBA{R: 50, G: 120, B: 80, A: 255})
	itemDir := filepath.Join(st.DataDir(), "jd", strconvInt64(cid))
	_ = os.MkdirAll(itemDir, 0o755)
	_ = os.WriteFile(filepath.Join(itemDir, "1.png"), imgBytes, 0o644)
	_ = os.WriteFile(filepath.Join(itemDir, "2.png"), imgBytes, 0o644)
	_ = os.WriteFile(filepath.Join(itemDir, "3.png"), imgBytes, 0o644)
	_ = os.WriteFile(filepath.Join(itemDir, "4.png"), imgBytes, 0o644)
	_ = st.UpdateJdMediaFiles(cid, "/api/jd/files/"+strconvInt64(cid)+"/1.png", []model.JdMediaFile{
		{Name: "1.png", StoredName: "1.png", URL: "/api/jd/files/" + strconvInt64(cid) + "/1.png", MimeType: "image/png"},
		{Name: "2.png", StoredName: "2.png", URL: "/api/jd/files/" + strconvInt64(cid) + "/2.png", MimeType: "image/png"},
		{Name: "3.png", StoredName: "3.png", URL: "/api/jd/files/" + strconvInt64(cid) + "/3.png", MimeType: "image/png"},
		{Name: "4.png", StoredName: "4.png", URL: "/api/jd/files/" + strconvInt64(cid) + "/4.png", MimeType: "image/png"},
	})

	reqDisp := httptest.NewRequest(http.MethodPatch, "/api/jd/graphic/items/"+strconvInt64(cid)+"/media", strings.NewReader(`{
		"mediaFiles":[
			{"name":"1.png","storedName":"1.png","url":"/api/jd/files/`+strconvInt64(cid)+`/1.png"},
			{"name":"2.png","storedName":"2.png","url":"/api/jd/files/`+strconvInt64(cid)+`/2.png"},
			{"name":"3.png","storedName":"3.png","url":"/api/jd/files/`+strconvInt64(cid)+`/3.png"}
		],
		"poseUid":"POSE-TEST-1",
		"poseDisposition":"delete_asset"
	}`))
	reqDisp.Header.Set("Authorization", "Bearer "+supTok)
	reqDisp.Header.Set("Content-Type", "application/json")
	recDisp := httptest.NewRecorder()
	h.ServeHTTP(recDisp, reqDisp)
	if recDisp.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when supplier sends poseDisposition=delete_asset, got %d (%s)", recDisp.Code, recDisp.Body.String())
	}

	// 3. 导出 Excel 包含 槽位 / 归属日期 / 媒体云端链接；打包 ZIP 返回合法压缩包且含 文案.txt 与 1.png
	reqXlsx := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/export.xlsx", nil)
	reqXlsx.Header.Set("Authorization", "Bearer "+intTok)
	recXlsx := httptest.NewRecorder()
	h.ServeHTTP(recXlsx, reqXlsx)
	if recXlsx.Code != http.StatusOK {
		t.Fatalf("export xlsx failed: %d", recXlsx.Code)
	}
	xf, xErr := excelize.OpenReader(bytes.NewReader(recXlsx.Body.Bytes()))
	if xErr != nil {
		t.Fatalf("open exported xlsx failed: %v", xErr)
	}
	rows, _ := xf.GetRows("京东内容台账")
	_ = xf.Close()
	if len(rows) < 2 || !strings.Contains(strings.Join(rows[0], ","), "媒体云端链接") || !strings.Contains(strings.Join(rows[0], ","), "槽位") || !strings.Contains(strings.Join(rows[0], ","), "归属日期") {
		t.Fatalf("exported xlsx missing expected columns, header=%v", rows)
	}

	reqZip := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/export-selected.zip?auditStatus=approved", nil)
	reqZip.Header.Set("Authorization", "Bearer "+intTok)
	recZip := httptest.NewRecorder()
	h.ServeHTTP(recZip, reqZip)
	if recZip.Code != http.StatusOK {
		t.Fatalf("export zip failed: %d (%s)", recZip.Code, recZip.Body.String())
	}
	zr, zErr := zip.NewReader(bytes.NewReader(recZip.Body.Bytes()), int64(recZip.Body.Len()))
	if zErr != nil {
		t.Fatalf("invalid zip payload: %v", zErr)
	}
	var hasCopyTxt, hasImg1 bool
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/文案.txt") {
			hasCopyTxt = true
		}
		if strings.HasSuffix(f.Name, "/1.png") {
			hasImg1 = true
		}
	}
	if !hasCopyTxt || !hasImg1 {
		t.Fatalf("expected zip to contain 文案.txt and 1.png, got %d files", len(zr.File))
	}

	// 4. 视频 SKU 自动筛图与异步 collect-job / filter-job 路由严格绑定 jd_video（即使 jd_graphic 停用 AI 也正常使用 jd_video）
	if _, err := st.UpdateProjectAiConfigWithMedia("jd_graphic", false, []string{"image"}, "disabled", &model.ProjectAiMediaConfig{}, "test"); err != nil {
		t.Fatalf("disable jd_graphic failed: %v", err)
	}
	if _, err := st.UpdateProjectAiConfigWithMedia("jd_video", true, []string{"multimodal", "image", "video"}, "enabled", &model.ProjectAiMediaConfig{
		ChatModel:        "glm-5.3-flash",
		ImageFilterModel: "glm-5.3-flash",
		VideoModel:       "magi-2",
	}, "test"); err != nil {
		t.Fatalf("enable jd_video failed: %v", err)
	}
	if resolved := srv.resolveJdProjectAiConfig("jd_video"); !resolved.AiEnabled {
		t.Fatalf("expected jd_video AiEnabled=true even when jd_graphic disabled")
	}

	// 启动空视频异步队列应仅扫描 video 池（不串采 graphic SKU）
	if _, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{BizType: "graphic", SkuID: "10011112222", SkuName: "图文待采测试", CollectStatus: "pending", OrgID: 1}); err != nil {
		t.Fatalf("save graphic sku failed: %v", err)
	}
	reqVidCol := httptest.NewRequest(http.MethodPost, "/api/jd/video/skus/collect-job", strings.NewReader(`{"onlyPending":true}`))
	reqVidCol.Header.Set("Authorization", "Bearer "+intTok)
	reqVidCol.Header.Set("Content-Type", "application/json")
	reqVidCol.Header.Set("x-wanbang-key", "wb-k")
	reqVidCol.Header.Set("x-wanbang-secret", "wb-s")
	recVidCol := httptest.NewRecorder()
	h.ServeHTTP(recVidCol, reqVidCol)
	if recVidCol.Code != http.StatusBadRequest {
		t.Fatalf("expected video collect-job not to pick graphic SKUs (expect 400 empty), got %d (%s)", recVidCol.Code, recVidCol.Body.String())
	}

	reqVidFlt := httptest.NewRequest(http.MethodGet, "/api/jd/video/skus/filter-job", nil)
	reqVidFlt.Header.Set("Authorization", "Bearer "+intTok)
	recVidFlt := httptest.NewRecorder()
	h.ServeHTTP(recVidFlt, reqVidFlt)
	if recVidFlt.Code != http.StatusOK {
		t.Fatalf("expected GET /api/jd/video/skus/filter-job 200, got %d", recVidFlt.Code)
	}

	_ = store.NormalizeJdSkuBizType("video")
}

func TestJdVideoRejectedCleanupOver50AndAmbientLintNoRawSkuName(t *testing.T) {
	padded := padAmbientSummaryForLint([]string{"实拍透气耐看"}, "全网第一清凉夏季爆款冲锋衣")
	if strings.Contains(padded, "第一") || strings.Contains(padded, "夏季") || strings.Contains(padded, "清凉") {
		t.Fatalf("padAmbientSummaryForLint should not embed raw merchant skuName trap words: %s", padded)
	}

	srv, st, _ := setupTestServer(t)
	_ = aigateway.EnsureBuiltinCatalog(st)

	tmpRaw := filepath.Join(t.TempDir(), "mock_magi_rej50.mp4")
	mockRawMP4 := generateTestAnimated9x16MP4(t, tmpRaw)
	mockKeyPNG := buildTestPNGBytes(540, 960, color.RGBA{R: 40, G: 90, B: 140, A: 255})
	mockTTSBytes := buildTestSineMP3OrWAVBytes(14.1)

	var upstreamSrv *httptest.Server
	upstreamSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/images/generations" || r.URL.Path == "/v1/images/edits":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(mockKeyPNG)}},
			})
		case r.URL.Path == "/v1/assets":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 90002})
		case r.URL.Path == "/v2/generations" && r.Method == http.MethodPost:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "magi-job-rej50"})
		case r.URL.Path == "/v2/generations/magi-job-rej50" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":     "magi-job-rej50",
				"status": "SUCCEEDED",
				"output": map[string]any{"videoUrl": upstreamSrv.URL + "/mock/magi_rej50.mp4"},
			})
		case r.URL.Path == "/mock/magi_rej50.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(mockRawMP4)
		case r.URL.Path == "/v1/chat/completions":
			respJSON := `{
				"title": "风大出门总抓这件，黑冲锋真省心",
				"voiceover_segments": [
					{"slot": "0-3.5s", "text": "早晚起风出门总抓这件防风外套"},
					{"slot": "3.5-10s", "text": "立领护颈不漏风，内里柔软贴身暖得快"},
					{"slot": "10-14.6s", "text": "日常通勤单穿就很利落省心"}
				],
				"voiceover_text": "早晚起风出门总抓这件防风外套，立领护颈不漏风，内里柔软贴身暖得快，日常通勤单穿就很利落省心。",
				"overlay_badges": ["黑外套防风", "立体护颈立领"]
			}`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": respJSON}}},
			})
		case r.URL.Path == "/minimax/v1/t2a_v2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"audio":  hex.EncodeToString(mockTTSBytes),
					"status": 2,
					"subtitles": []map[string]any{
						{"text": "早晚起风出门总抓这件防风外套", "start_time": 120, "end_time": 4200},
						{"text": "立领护颈不漏风", "start_time": 4350, "end_time": 9000},
						{"text": "日常通勤单穿就很利落省心", "start_time": 9200, "end_time": 13900},
					},
				},
				"extra_info": map[string]any{"audio_length": 14100},
				"base_resp":  map[string]any{"status_code": 0, "status_msg": "success"},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamSrv.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name: "Comfly", BaseURL: upstreamSrv.URL, APIKey: "[REDACTED]",
		ProtocolMode: "openai_relay", AllowAnyModel: true,
		SupportedModels: []string{"gpt-image-2.6-sunburst", "gemini-4-argon", "speech-2.8-hd"},
		Priority:        120, Enabled: true,
	})
	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name: "Sand AI", BaseURL: upstreamSrv.URL, APIKey: "[REDACTED]",
		ProtocolMode: "sandai_cn", SupportedModels: []string{"magi-2"},
		Priority: 120, Enabled: true,
	})

	mvOutDir := filepath.Join(st.DataDir(), "ai-outputs")
	_ = os.MkdirAll(mvOutDir, 0o755)
	_ = os.WriteFile(filepath.Join(mvOutDir, "mv_rej50.png"), buildTestPNGBytes(960, 540, color.RGBA{R: 30, G: 30, B: 30, A: 255}), 0o644)

	targetPoolID, err := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType: "video", SkuID: "10099887799", SkuName: "户外防风冲锋衣 黑色",
		CatL1: "运动户外", CatL2: "户外服饰", CatL3: "冲锋衣裤",
		MaxCount: 1, AssignDate: "2026-12-05", CollectStatus: "success", OrgID: 1, OrgName: "平台自营",
		Multiview: &model.JdSkuMultiview{Status: "ready", URL: "/api/open/v1/files/mv_rej50.png", VerifiedViews: []string{"FRONT", "SIDE"}, HasSide: true, Summary: "黑色立领冲锋衣"},
	})
	if err != nil {
		t.Fatalf("save target sku failed: %v", err)
	}
	rejID, err := st.SaveJdContent(model.JdContentItem{
		BizType: "video", SkuPoolID: targetPoolID, SkuID: "10099887799", ProductName: "户外防风冲锋衣 黑色",
		AssignDate: "2026-12-05", SlotIndex: 1, Title: "旧驳回视频", AuditStatus: "rejected",
		OrgID: 1, OrgName: "平台自营", UploaderID: 1, UploaderName: "测试运营", AspectRatio: "9:16",
	})
	if err != nil {
		t.Fatalf("save rejected content failed: %v", err)
	}

	// 插入 55 条其它 SKU 的视频成片，使目标 SKU 的旧驳回稿排在最新 50 条之外
	for i := 0; i < 55; i++ {
		otherSku := fmt.Sprintf("1009980%04d", i)
		otherPoolID, sErr := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
			BizType: "video", SkuID: otherSku, SkuName: "占位SKU",
			MaxCount: 5, AssignDate: "2026-12-06", CollectStatus: "success", OrgID: 1, OrgName: "平台自营",
		})
		if sErr != nil {
			t.Fatalf("save dummy sku failed: %v", sErr)
		}
		if _, cErr := st.SaveJdContent(model.JdContentItem{
			BizType: "video", SkuPoolID: otherPoolID, SkuID: otherSku, ProductName: "占位SKU",
			AssignDate: "2026-12-06", SlotIndex: 1, Title: "占位成片", AuditStatus: "approved",
			OrgID: 1, OrgName: "平台自营", UploaderID: 1, UploaderName: "测试运营", AspectRatio: "9:16",
		}); cErr != nil {
			t.Fatalf("save dummy content failed: %v", cErr)
		}
	}

	jobID, err := st.CreateJdVideoJob(model.JdVideoJob{
		JobCode: "JDV-REJ50-1", SkuPoolID: targetPoolID, SkuID: "10099887799",
		OrgID: 1, SlotIndex: 1, Status: "PENDING", AudioMode: "voiceover",
		CreatorID: 1, CreatorName: "测试运营",
	})
	if err != nil {
		t.Fatalf("create job failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	doneJob, execErr := srv.ExecuteJdVideoJob(ctx, jobID, JdVideoExecOptions{
		ImageModel:       "gpt-image-2.6-sunburst",
		CopywritingModel: "gemini-4-argon",
	})
	if execErr != nil {
		t.Fatalf("ExecuteJdVideoJob on >50 org videos with rejected slot failed: %v", execErr)
	}
	if doneJob.Status != "SUCCEEDED" || doneJob.ContentID <= 0 {
		t.Fatalf("expected SUCCEEDED job with new contentID, got %+v", doneJob)
	}
	if oldItem, _ := st.GetJdContent(rejID); oldItem != nil {
		t.Fatalf("expected old rejected content %d to be deleted before saving replacement", rejID)
	}
}

func TestJdVideoOrchestratorV110GatesAndHistory(t *testing.T) {
	srv, _, st, _, cleanup := setupDualSurfaceTestEnv(t)
	defer cleanup()

	if _, err := EnsureBuiltinCenterSkills(st, "vid-v11-test"); err != nil {
		t.Fatalf("EnsureBuiltinCenterSkills failed: %v", err)
	}
	if _, err := st.UpdateProjectAiConfig("jd_video", true, []string{"multimodal", "image", "video", "tts", "skill_agent"}, "开启视频测试", "admin"); err != nil {
		t.Fatalf("UpdateProjectAiConfig failed: %v", err)
	}

	var vidSubmitCalls atomic.Int32
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/images/generations"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(buildTestPNGBytes(90, 160, color.RGBA{R: 50, G: 60, B: 80, A: 255}))}},
			})
		case strings.Contains(r.URL.Path, "/v2/generations"):
			vidSubmitCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"generation_id": "999001"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstreamSrv.Close()

	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name: "MockImg", BaseURL: upstreamSrv.URL, APIKey: "sk-img", ProtocolMode: "openai_relay",
		SupportedModels: []string{"gpt-image-2.6-sunburst"}, Priority: 1, Enabled: true,
	})
	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name: "MockSand", BaseURL: upstreamSrv.URL, APIKey: "sk-sand", ProtocolMode: "sandai_cn",
		SupportedModels: []string{"magi-2"}, Priority: 1, Enabled: true,
	})

	mvOutDir := filepath.Join(st.DataDir(), "ai-outputs")
	_ = os.MkdirAll(mvOutDir, 0o755)
	_ = os.WriteFile(filepath.Join(mvOutDir, "mv_v110.png"), buildTestPNGBytes(160, 90, color.RGBA{R: 30, G: 40, B: 50, A: 255}), 0o644)

	hasFalse := false
	skuPoolID, _ := st.SaveJdSkuPoolItem(model.JdSkuPoolItem{
		BizType: "video", SkuID: "10088997711", SkuName: "男士纯素面软壳夹克 深灰 XL",
		CatL1: "运动户外", CatL2: "户外服饰", CatL3: "冲锋衣裤",
		MaxCount: 5, AssignDate: "2026-12-07", CollectStatus: "success", OrgID: 1,
		Multiview: &model.JdSkuMultiview{
			Status: "ready", URL: "/api/open/v1/files/mv_v110.png",
			VerifiedViews: []string{"front"}, HasSide: false, HasBack: false,
			HasVisibleLogo: &hasFalse, LogoFact: "纯素面无外露印花与胸标",
		},
	})

	// 1. 验证停用 jd-video-prompt-orchestrator 后立即拦截，零外部扣费
	var orchSkill *model.CenterSkill
	if skills, err := st.ListCenterSkills(); err == nil {
		for i := range skills {
			if skills[i].SkillCode == SkillCodeJdVideoPromptOrchestrator {
				cp := skills[i]
				orchSkill = &cp
				break
			}
		}
	}
	if orchSkill == nil {
		t.Fatalf("未找到已挂载的 %s", SkillCodeJdVideoPromptOrchestrator)
	}
	orchSkill.Enabled = false
	_, _ = st.SaveCenterSkill(*orchSkill)

	jobDisabledID, _ := st.CreateJdVideoJob(model.JdVideoJob{
		JobCode: "JDV-V110-DISABLED", SkuPoolID: skuPoolID, SkuID: "10088997711",
		OrgID: 1, SlotIndex: 1, Status: "PENDING", AudioMode: "voiceover", CreatorID: 1, CreatorName: "tester",
	})
	if _, dErr := srv.ExecuteJdVideoJob(context.Background(), jobDisabledID, JdVideoExecOptions{ImageModel: "gpt-image-2.6-sunburst"}); !isSkillDisabledOrForbiddenErr(dErr) {
		t.Fatalf("停用视频编排技能后应立即拦截任务，实际 err=%v", dErr)
	}
	orchSkill.Enabled = true
	_, _ = st.SaveCenterSkill(*orchSkill)

	// 2. 验证违规 TimelinePrompt（has_back=false 却含露背词）在提交 MAGI-2 前被 check-timeline 零扣费拦截
	badJobID, _ := st.CreateJdVideoJob(model.JdVideoJob{
		JobCode: "JDV-V110-BADTL", SkuPoolID: skuPoolID, SkuID: "10088997711",
		OrgID: 1, SlotIndex: 1, Status: "PENDING", AudioMode: "voiceover",
		TimelinePrompt: "[0.0s-3.5s] 转身露出后背大印花 [3.5s-10.0s] 面对镜头开口介绍 [10.0s-15.0s] 结束 严禁字幕，垂直 18%～76% 安全区，闭唇",
		CreatorID:      1, CreatorName: "tester",
	})
	_, badErr := srv.ExecuteJdVideoJob(context.Background(), badJobID, JdVideoExecOptions{ImageModel: "gpt-image-2.6-sunburst"})
	if badErr == nil || !strings.Contains(badErr.Error(), "防穿帮校验未通过") {
		t.Fatalf("违规时间轴应在提交 MAGI-2 前被阻断，实际 err=%v", badErr)
	}
	if vidSubmitCalls.Load() != 0 {
		t.Fatalf("时间轴未通过前严禁提交 MAGI-2 扣费，实际调用=%d", vidSubmitCalls.Load())
	}

	// 3. 验证 collectJdVideoSkuHistory 自动释放已驳回槽位的人设、空镜组与音色，而保留已通过/待审槽位占用
	cidApproved, _ := st.SaveJdContent(model.JdContentItem{
		BizType: "video", SkuPoolID: skuPoolID, SkuID: "10088997711",
		SlotIndex: 2, Title: "保留视频", AuditStatus: "approved", OrgID: 1, AspectRatio: "9:16",
	})
	cidRejected, _ := st.SaveJdContent(model.JdContentItem{
		BizType: "video", SkuPoolID: skuPoolID, SkuID: "10088997711",
		SlotIndex: 3, Title: "驳回视频", AuditStatus: "rejected", OrgID: 1, AspectRatio: "9:16",
	})
	_, _ = st.CreateJdVideoJob(model.JdVideoJob{
		JobCode: "JDV-HIST-KEEP", SkuPoolID: skuPoolID, SkuID: "10088997711", OrgID: 1,
		SlotIndex: 2, Status: "SUCCEEDED", ContentID: cidApproved, VoicePoolID: "voice-keep",
		RecipeJSON: `{"personaId":"p-keep","envGroupId":"env-keep"}`,
	})
	_, _ = st.CreateJdVideoJob(model.JdVideoJob{
		JobCode: "JDV-HIST-REJ", SkuPoolID: skuPoolID, SkuID: "10088997711", OrgID: 1,
		SlotIndex: 3, Status: "SUCCEEDED", ContentID: cidRejected, VoicePoolID: "voice-rej",
		RecipeJSON: `{"personaId":"p-rej","envGroupId":"env-rej"}`,
	})
	usedP, usedE, usedV := srv.collectJdVideoSkuHistory(1, skuPoolID, "10088997711", 4, 0)
	if len(usedP) != 1 || usedP[0] != "p-keep" || len(usedE) != 1 || usedE[0] != "env-keep" || len(usedV) != 1 || usedV[0] != "voice-keep" {
		t.Fatalf("应仅保留有效槽位历史并释放 rejected 槽位占用，实际 P=%v E=%v V=%v", usedP, usedE, usedV)
	}
}
