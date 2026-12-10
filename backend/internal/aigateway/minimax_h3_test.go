package aigateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func makeTinyPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode tiny png failed: %v", err)
	}
	return buf.Bytes()
}

func TestMiniMaxH3DimensionsAndPromptNormalization(t *testing.T) {
	w, h, area := ResolveMiniMaxH3Dimensions("3:4", "1K", "", nil)
	if w != 960 || h != 1280 || area == nil || *area != 1048576 {
		t.Fatalf("unexpected 1K 3:4 dims: %dx%d area=%v", w, h, area)
	}
	w2, h2, area2 := ResolveMiniMaxH3Dimensions("16:9", "2K", "", nil)
	if w2 != 2048 || h2 != 1152 || area2 != nil {
		t.Fatalf("unexpected 2K 16:9 dims: %dx%d area=%v", w2, h2, area2)
	}
	w3, h3, _ := ResolveMiniMaxH3Dimensions("1:1", "2K", "1530x1020", nil)
	if w3%32 != 0 || h3%32 != 0 || w3 != 1536 || h3 != 1024 {
		t.Fatalf("expected 32-aligned custom size 1536x1024, got %dx%d", w3, h3)
	}
	w4, h4, _ := ResolveMiniMaxH3Dimensions("3:4", "4K", "", nil)
	if w4 != 2400 || h4 != 3200 {
		t.Fatalf("unexpected 4K 3:4 dims: %dx%d, want 2400x3200", w4, h4)
	}
	w4sq, h4sq, _ := ResolveMiniMaxH3Dimensions("1:1", "4K", "", nil)
	if w4sq != 2880 || h4sq != 2880 {
		t.Fatalf("unexpected 4K 1:1 dims: %dx%d, want 2880x2880", w4sq, h4sq)
	}
	w4wide, h4wide, err := ResolveCloudSelfHostDimensions("minimax-h3-image", "16:9", "4K", "")
	if err != nil || w4wide != 3840 || h4wide != 2160 {
		t.Fatalf("unexpected 4K 16:9 dims: %dx%d err=%v, want 3840x2160", w4wide, h4wide, err)
	}
	w2ultra, h2ultra, err := ResolveCloudSelfHostDimensions("moss-image-sft", "21:9", "2K", "")
	if err != nil || w2ultra != 2560 || h2ultra != 1088 {
		t.Fatalf("unexpected 2K 21:9 dims: %dx%d err=%v, want 2560x1088", w2ultra, h2ultra, err)
	}
	w4tall, h4tall, err := ResolveCloudSelfHostDimensions("flux.2-klein-4b", "9:21", "4K", "")
	if err != nil || w4tall != 1648 || h4tall != 3840 {
		t.Fatalf("unexpected 4K 9:21 dims: %dx%d err=%v, want 1648x3840", w4tall, h4tall, err)
	}
	// 自定义尺寸：H3 32px 对齐，MOSS/Qwen/FLUX 16px 对齐；3840x3840 超过 8,294,400 上限应报错
	wCustomM, hCustomM, err := ResolveCloudSelfHostDimensions("moss-image-sft", "", "", "1001x1001")
	if err != nil || wCustomM%16 != 0 || hCustomM%16 != 0 {
		t.Fatalf("expected 16px aligned custom size for MOSS, got %dx%d err=%v", wCustomM, hCustomM, err)
	}
	if _, _, err := ResolveCloudSelfHostDimensions("minimax-h3-image", "1:1", "4K", "3840x3840"); err == nil {
		t.Fatal("expected 3840x3840 exceeding 8,294,400 max pixels to fail")
	}
	if _, _, err := ResolveCloudSelfHostDimensions("qwen-image-2.1-turbo", "", "", "4096x1024"); err == nil {
		t.Fatal("expected width > 3840 and ratio > 3.5 to fail")
	}
	if !IsMiniMaxH3SelfHostBase("http://127.0.0.1:16006") {
		t.Fatalf("expected 127.0.0.1:16006 to be recognized as self-hosted minimax base")
	}

	norm := NormalizeMiniMaxH3EditPrompt("把 @图片1 的人物替换成 @图片2 的角色", 2)
	if norm != "把 <Picture 1> 的人物替换成 <Picture 2> 的角色" {
		t.Fatalf("unexpected normalized prompt: %s", norm)
	}
	normAt := NormalizeMiniMaxH3EditPrompt("以 @图1 为商品锚点，@图2 为人设，@图3 为线稿，@图4 为场景（@图5 越界保留）", 4)
	if normAt != "以 <Picture 1> 为商品锚点，<Picture 2> 为人设，<Picture 3> 为线稿，<Picture 4> 为场景（@图5 越界保留）" {
		t.Fatalf("unexpected @图N normalized prompt: %s", normAt)
	}
	if !HasImageIndexMention("@图1 为商品锚点") || !HasImageIndexMention("<Picture 1> anchor") || HasImageIndexMention("普通文生图提示词") {
		t.Fatalf("HasImageIndexMention check failed")
	}
	prefixed := NormalizeMiniMaxH3EditPrompt("Extend seamlessly to the right", 1)
	if prefixed != "<Picture 1> Extend seamlessly to the right" {
		t.Fatalf("expected <Picture 1> prefix, got: %s", prefixed)
	}
}

func TestMiniMaxH3ProbeGenerateEditAndErrorHandling(t *testing.T) {
	pngBytes := makeTinyPNG(t, 16, 16)
	var mu sync.Mutex
	var capturedGenerate []map[string]any
	var capturedEditLora []string
	var capturedEditPrompt []string
	var capturedEditImageCount []int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","model":"/root/autodl-tmp/models/MiniMax-H3-Image","gpu":"NVIDIA RTX PRO 6000 Blackwell Server Edition"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/loras":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"lora_root":"/root/autodl-tmp/loras","active_lora":null,"loras":[{"alias":"character_swap","filename":"h3_image_character_swap_v1.safetensors","path":"/root/autodl-tmp/loras/character_swap/h3_image_character_swap_v1.safetensors","size_mb":147.92,"is_active":false},{"alias":"outpaint","filename":"minimax-h3-image-outpaint.safetensors","path":"/root/autodl-tmp/loras/outpaint/minimax-h3-image-outpaint.safetensors","size_mb":147.92,"is_active":false}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/generate":
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			if loraStr, ok := body["lora"].(string); ok && loraStr == "incompatible_lora" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"detail":"0 layers matched for incompatible_lora"}`))
				return
			}
			mu.Lock()
			capturedGenerate = append(capturedGenerate, body)
			mu.Unlock()
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("X-Inference-Time", "12.34s")
			w.Header().Set("X-Active-LoRA", "none")
			w.Header().Set("X-LoRA-Scale", "0.0")
			_, _ = w.Write(pngBytes)
		case r.Method == http.MethodPost && r.URL.Path == "/edit":
			if err := r.ParseMultipartForm(16 << 20); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			capturedEditLora = append(capturedEditLora, r.FormValue("lora"))
			capturedEditPrompt = append(capturedEditPrompt, r.FormValue("prompt"))
			capturedEditImageCount = append(capturedEditImageCount, len(r.MultipartForm.File["images"]))
			mu.Unlock()
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("X-Inference-Time", "15.01s")
			w.Header().Set("X-Active-LoRA", "/root/autodl-tmp/loras/character_swap/h3_image_character_swap_v1.safetensors")
			w.Header().Set("X-LoRA-Scale", "0.85")
			_, _ = w.Write(pngBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := openTestStore(t)
	siteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MiniMax-H3 自建测试",
		BaseURL:         srv.URL,
		ProtocolMode:    "minimax_h3",
		Region:          "cn",
		SupportedModels: []string{"minimax-h3-image"},
		AllowAnyModel:   false,
		Priority:        150,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite failed: %v", err)
	}

	sitePtr, err := st.GetAiProviderSite(siteID, true)
	if err != nil || sitePtr == nil {
		t.Fatalf("GetAiProviderSite failed: %v", err)
	}

	status, msg, models := ProbeSite(context.Background(), *sitePtr)
	if status != "ok" || len(models) != 1 || models[0] != "minimax-h3-image" || !strings.Contains(msg, "character_swap") {
		t.Fatalf("unexpected probe result: status=%s msg=%s models=%v", status, msg, models)
	}

	// 1. 文生图（挂载 LoRA）
	scale := 0.85
	seed := int64(123)
	task1, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:       "minimax-h3-image",
		Prompt:      "my_trigger, cinematic portrait",
		AspectRatio: "3:4",
		Resolution:  "2K",
		Lora:        "character_swap",
		LoraScale:   &scale,
		Seed:        &seed,
		SiteID:      siteID,
		DisablePE:   true,
	})
	if err != nil {
		t.Fatalf("SubmitImageGeneration(generate+lora) failed: %v", err)
	}
	if task1.Status != "SUCCEEDED" || len(task1.ResultURLs) != 1 || !strings.HasPrefix(task1.ResultURLs[0], "/api/open/v1/files/") {
		t.Fatalf("unexpected task1 result: %+v", task1)
	}

	// 2. 文生图（未传 LoRA，必须显式传 lora: null 卸载）
	task2, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:       "minimax-h3-image",
		Prompt:      "artisan coffee",
		AspectRatio: "1:1",
		Resolution:  "1K",
		SiteID:      siteID,
		DisablePE:   true,
	})
	if err != nil || task2.Status != "SUCCEEDED" {
		t.Fatalf("SubmitImageGeneration(generate without lora) failed: %v", err)
	}

	mu.Lock()
	if len(capturedGenerate) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 generate calls, got %d", len(capturedGenerate))
	}
	if capturedGenerate[0]["lora"] != "character_swap" || capturedGenerate[0]["lora_scale"] != 0.85 {
		mu.Unlock()
		t.Fatalf("unexpected first generate payload: %+v", capturedGenerate[0])
	}
	if v, exists := capturedGenerate[1]["lora"]; !exists || v != nil {
		mu.Unlock()
		t.Fatalf("expected explicit lora=nil to unload previous LoRA, got %+v", capturedGenerate[1])
	}
	mu.Unlock()

	// 3. 多图编辑（@图片1/@图片2 自动转 <Picture 1>/<Picture 2>）
	task3, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:              "minimax-h3-image",
		Prompt:             "把 @图片1 中的人物替换成 @图片2 的角色",
		Refs:               []string{task1.ResultURLs[0], task2.ResultURLs[0]},
		AspectRatio:        "16:9",
		Resolution:         "2K",
		Lora:               "character_swap",
		SiteID:             siteID,
		DisablePE:          true,
		AllowLocalRefPaths: true,
	})
	if err != nil || task3.Status != "SUCCEEDED" {
		t.Fatalf("SubmitImageGeneration(edit) failed: %v", err)
	}
	if capturedEditLora[0] != "character_swap" || capturedEditImageCount[0] != 2 || !strings.Contains(capturedEditPrompt[0], "<Picture 1>") || !strings.Contains(capturedEditPrompt[0], "<Picture 2>") {
		t.Fatalf("unexpected edit capture: lora=%v count=%v prompt=%v", capturedEditLora, capturedEditImageCount, capturedEditPrompt)
	}

	// 4. 不兼容 LoRA 返回 400 可读错误信息
	_, err = SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:  "minimax-h3-image",
		Prompt: "test",
		Lora:   "incompatible_lora",
		SiteID: siteID,
	})
	if err == nil || !strings.Contains(err.Error(), "0 layers matched") {
		t.Fatalf("expected '0 layers matched' error, got %v", err)
	}
}

func TestMiniMaxH3LiveTunnelSmoke(t *testing.T) {
	if os.Getenv("MINIMAX_H3_LIVE_TEST") != "1" {
		t.Skip("set MINIMAX_H3_LIVE_TEST=1 to probe live http://127.0.0.1:6006")
	}
	base := "http://127.0.0.1:6006"
	status, msg, models := ProbeSite(context.Background(), model.AiProviderSite{
		BaseURL:      base,
		ProtocolMode: "minimax_h3",
	})
	if status != "ok" || len(models) == 0 {
		t.Fatalf("live probe failed: status=%s msg=%s models=%v", status, msg, models)
	}
	loraCount := 0
	if loras, err := FetchMiniMaxH3Loras(context.Background(), base, ""); err == nil {
		loraCount = len(loras.Loras)
	}
	t.Logf("live probe ok: %s | models=%v | loras=%d", msg, models, loraCount)
}

func TestNvidiaSelfHostDualModelsOpenAIV1AndAsyncPolling(t *testing.T) {
	st := openTestStore(t)
	if err := EnsureBuiltinCatalog(st); err != nil {
		t.Fatalf("EnsureBuiltinCatalog failed: %v", err)
	}
	tinyPNG := makeTinyPNG(t, 64, 64)
	tinyB64 := base64.StdEncoding.EncodeToString(tinyPNG)

	var (
		mu          sync.Mutex
		v1Requests  []map[string]any
		v1Queries   []string
		polledPaths []string
	)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"qwen-image-2.1-turbo"},{"id":"Qwen/Qwen-Image-2.1-Turbo"},{"id":"minimax-h3-image"},{"id":"dall-e-3"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","gpu":"NVIDIA RTX PRO 6000 Blackwell Server Edition","model":"/root/autodl-tmp/models/Qwen-Image-2.1-Turbo"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			v1Requests = append(v1Requests, body)
			v1Queries = append(v1Queries, r.URL.RawQuery)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("async") == "true" {
				_, _ = w.Write([]byte(`{"code":"success","task_id":"task_qwen_async_1","data":"task_qwen_async_1","status":"SUBMITTED"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"created": 1796481547,
				"model":   body["model"],
				"data": []map[string]any{
					{"b64_json": tinyB64, "format": "png", "width": 1024, "height": 1024},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/tasks/task_qwen_async_1":
			mu.Lock()
			polledPaths = append(polledPaths, r.URL.Path)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":    "success",
				"task_id": "task_qwen_async_1",
				"status":  "SUCCESS",
				"data": map[string]any{
					"task_id": "task_qwen_async_1",
					"model":   "qwen-image-2.1-turbo",
					"status":  "SUCCESS",
					"data": []map[string]any{
						{"url": srv.URL + "/v1/images/files/qwen_out.png", "format": "png"},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/files/qwen_out.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(tinyPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. 验证旧名站点自动迁移为「英伟达自建」并补齐双模型，且 CalibrateProviderSites 不抹除双模型
	legacyID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "MiniMax-H3 自建推理",
		BaseURL:         srv.URL,
		ProtocolMode:    "minimax_h3",
		SupportedModels: []string{"minimax-h3-image"},
		Priority:        135,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite failed: %v", err)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("MINIMAX_H3_BASE_URL", "")
	t.Setenv("NVIDIA_SELFHOST_URL", "")
	if err := EnsureMiniMaxH3DefaultSite(st); err != nil {
		t.Fatalf("EnsureMiniMaxH3DefaultSite migration failed: %v", err)
	}
	if err := CalibrateProviderSites(st); err != nil {
		t.Fatalf("CalibrateProviderSites failed: %v", err)
	}
	migrated, err := st.GetAiProviderSite(legacyID, true)
	if err != nil || migrated == nil {
		t.Fatalf("GetAiProviderSite failed: %v", err)
	}
	if migrated.Name != "英伟达自建" {
		t.Fatalf("expected migrated name 英伟达自建, got %q", migrated.Name)
	}
	if len(migrated.SupportedModels) != 4 {
		t.Fatalf("expected 4 unified models preserved after calibration, got %v", migrated.SupportedModels)
	}

	// 2. 验证 /v1/models 探测双模型（过滤 dall-e-3）
	status, msg, discovered := ProbeSite(context.Background(), *migrated)
	if status != "ok" || !strings.Contains(msg, "qwen-image-2.1-turbo") {
		t.Fatalf("ProbeSite dual models failed: status=%s msg=%q models=%v", status, msg, discovered)
	}
	if len(discovered) != 2 {
		t.Fatalf("expected 2 real models discovered (excluding dall-e-3), got %v", discovered)
	}

	// 3. 验证 Qwen-Image-2.1-Turbo 同步图生图走 /v1/images/generations，且不强插 <Picture 1> 并透传参数
	refDataURI := "data:image/png;base64," + tinyB64
	taskSync, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:       "qwen-image-2.1-turbo",
		Prompt:      "Add fresh eucalyptus leaves beside the bottle",
		Refs:        []string{refDataURI},
		AspectRatio: "1:1",
		DisablePE:   true,
		Extra: map[string]any{
			"negative_prompt":     "blurry",
			"num_inference_steps": 8,
		},
	})
	if err != nil || taskSync.Status != "SUCCEEDED" || len(taskSync.ResultURLs) != 1 || !strings.HasPrefix(taskSync.ResultURLs[0], "/api/open/v1/files/") {
		t.Fatalf("Qwen sync generation failed: err=%v task=%+v", err, taskSync)
	}

	// 4. 验证异步模式 (?async=true) + 免密钥后台轮询 (/v1/images/tasks/{id}) 并自动转存本地文件
	wantAsync := true
	taskAsync, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:       "qwen-image-2.1-turbo",
		Prompt:      "A minimalist perfume bottle on natural stone",
		AspectRatio: "1:1",
		Async:       &wantAsync,
		DisablePE:   true,
	})
	if err != nil || taskAsync.Status != "RUNNING" || taskAsync.UpstreamTaskID != "task_qwen_async_1" {
		t.Fatalf("Qwen async submit failed: err=%v task=%+v", err, taskAsync)
	}
	polled, err := RefreshAiTask(context.Background(), st, taskAsync)
	if err != nil || polled.Status != "SUCCEEDED" || len(polled.ResultURLs) != 1 || !strings.HasPrefix(polled.ResultURLs[0], "/api/open/v1/files/") {
		t.Fatalf("Qwen async poll failed: err=%v task=%+v", err, polled)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(v1Requests) != 2 {
		t.Fatalf("expected 2 /v1/images/generations calls, got %d", len(v1Requests))
	}
	if p, _ := v1Requests[0]["prompt"].(string); strings.Contains(p, "<Picture") {
		t.Fatalf("Qwen prompt should not inject <Picture N>, got %q", p)
	}
	if v1Requests[0]["negative_prompt"] != "blurry" || v1Requests[0]["size"] != "2048x2048" || v1Requests[0]["image_size"] != "2K" {
		t.Fatalf("expected Qwen pass-through params and 2048x2048 default size, got %+v", v1Requests[0])
	}
	if _, hasOldImages := v1Requests[0]["images"]; hasOldImages {
		t.Fatalf("expected singular 'image' key rather than legacy 'images', got %+v", v1Requests[0])
	}
	if imgs, ok := v1Requests[0]["image"].([]any); !ok || len(imgs) != 1 {
		t.Fatalf("expected 'image' array with 1 ref, got %+v", v1Requests[0]["image"])
	}
	if v1Queries[1] != "async=true" || len(polledPaths) != 1 {
		t.Fatalf("expected async=true query and 1 poll call, got queries=%v polled=%v", v1Queries, polledPaths)
	}
}

func makeTinyJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 80, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode tiny jpeg failed: %v", err)
	}
	return buf.Bytes()
}

func TestGatewayIdempotencyAndNoDoubleBilling(t *testing.T) {
	// 1. ShouldFallbackRoute 严格拦截 500/502/504，仅允许 404/405 或明确无渠道/不支持模型提示回退
	for _, code := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusGatewayTimeout, http.StatusServiceUnavailable} {
		if ShouldFallbackRoute(code, []byte(`{"error":"upstream timeout"}`)) {
			t.Fatalf("HTTP %d 超时/服务端异常禁止回退", code)
		}
	}
	if !ShouldFallbackRoute(http.StatusNotFound, nil) || !ShouldFallbackRoute(http.StatusMethodNotAllowed, nil) {
		t.Fatalf("404/405 路由不匹配应允许回退")
	}
	if !ShouldFallbackRoute(http.StatusBadGateway, []byte(`{"message":"无可用渠道"}`)) {
		t.Fatalf("明确无可用渠道提示应允许回退")
	}
	if !ShouldFallbackRoute(http.StatusPaymentRequired, []byte(`{"error":"payment required"}`)) {
		t.Fatalf("HTTP 402 余额不足应允许回退下一站点")
	}
	for _, body := range []string{
		`{"error":{"message":"insufficient balance on current key"}}`,
		`{"message":"No available channel for model magi-2"}`,
		`{"error":"insufficient_quota"}`,
		`{"msg":"当前令牌余额不足"}`,
	} {
		if !ShouldFallbackRoute(http.StatusBadRequest, []byte(body)) {
			t.Fatalf("应允许回退余额/无渠道提示: %s", body)
		}
	}

	// 2. 502/504 禁止切下一付费站点或重试 /images/edits multipart
	var hitsA atomic.Int32
	var hitsB atomic.Int32
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsA.Add(1)
		w.WriteHeader(http.StatusGatewayTimeout)
		_, _ = w.Write([]byte(`{"error":"multipart upstream timeout"}`))
	}))
	defer srvA.Close()
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitsB.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"url":"https://cdn.example.com/should-not-hit.png"}]}`))
	}))
	defer srvB.Close()

	tinyB64 := base64.StdEncoding.EncodeToString(makeTinyPNG(t, 8, 8))
	st := openTestStore(t)
	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name: "PaidA", BaseURL: srvA.URL, APIKey: "sk-a", ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 100, Enabled: true,
	})
	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name: "PaidB", BaseURL: srvB.URL, APIKey: "sk-b", ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 90, Enabled: true,
	})
	if _, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model: "gpt-image-2", Prompt: "test", Refs: []string{"data:image/png;base64," + tinyB64}, DisablePE: true,
	}); err == nil {
		t.Fatalf("504 应返回失败而非成功")
	}
	if hitsA.Load() != 1 || hitsB.Load() != 0 {
		t.Fatalf("504 严禁重试第二端点或切付费站 B，实际 A=%d B=%d", hitsA.Load(), hitsB.Load())
	}

	// 3. 保存 b64_json 失败时严禁跨站二次生图
	var b64HitsA atomic.Int32
	var b64HitsB atomic.Int32
	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b64HitsA.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"b64_json": tinyB64}},
		})
	}))
	defer srvOK.Close()
	srvBackup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b64HitsB.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"url":"https://cdn.example.com/backup.png"}]}`))
	}))
	defer srvBackup.Close()

	st2 := openTestStore(t)
	_, _ = st2.SaveAiProviderSite(model.AiProviderSite{
		Name: "OKSite", BaseURL: srvOK.URL, APIKey: "sk-1", ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 100, Enabled: true,
	})
	_, _ = st2.SaveAiProviderSite(model.AiProviderSite{
		Name: "BackupSite", BaseURL: srvBackup.URL, APIKey: "sk-2", ProtocolMode: "openai_relay", AllowAnyModel: true, Priority: 90, Enabled: true,
	})
	t.Setenv("STORAGE_FALLBACK_LOCAL", "")
	SetObjectOutputUploader(func(ctx context.Context, filename, contentType string, raw []byte) (string, error) {
		return "", errors.New("mock tos upload failed")
	})
	defer SetObjectOutputUploader(nil)
	if _, err := SubmitImageGeneration(context.Background(), st2, ImageInvokeRequest{
		Model: "gpt-image-2", Prompt: "save fail test", DisablePE: true,
	}); err == nil || !strings.Contains(err.Error(), "mock tos upload failed") {
		t.Fatalf("保存失败应向上报错，实际=%v", err)
	}
	if b64HitsA.Load() != 1 || b64HitsB.Load() != 0 {
		t.Fatalf("保存失败严禁触发跨站二次生图，实际 A=%d B=%d", b64HitsA.Load(), b64HitsB.Load())
	}
	SetObjectOutputUploader(nil)

	// 4. SaveBase64ImageToOutputs 使用 http.DetectContentType 识别裸 JPEG
	jpgB64 := base64.StdEncoding.EncodeToString(makeTinyJPEG(t, 16, 16))
	savedJpg, err := SaveBase64ImageToOutputs(t.TempDir(), jpgB64)
	if err != nil || !strings.HasSuffix(savedJpg, ".jpg") {
		t.Fatalf("裸 JPEG Base64 应保存为 .jpg，实际=%q err=%v", savedJpg, err)
	}
}

func TestVideoUseNumberAndSandAiRecovery(t *testing.T) {
	// 1. 大整数 ID 使用 UseNumber() 无精度丢失提取
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "generations") && r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"id":9223372036854775801}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	st := openTestStore(t)
	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name: "SandMock", BaseURL: srv.URL, APIKey: "sk-sand", ProtocolMode: "sandai_cn", SupportedModels: []string{"magi-2"}, Priority: 120, Enabled: true,
	})
	task, err := SubmitVideoGeneration(context.Background(), st, VideoInvokeRequest{
		Model: "magi-2", Prompt: "mountains", DisablePE: true,
	})
	if err != nil {
		t.Fatalf("大整数 task_id 提交失败: %v", err)
	}
	if task.UpstreamTaskID != "9223372036854775801" {
		t.Fatalf("UseNumber 应无损提取 int64 id，实际=%q", task.UpstreamTaskID)
	}

	// 2. Sand AI 错误体中的 details.generation_id 恢复轮询
	srvErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"upstream timeout","details":{"generation_id":887766554433221100}}`))
	}))
	defer srvErr.Close()

	st2 := openTestStore(t)
	_, _ = st2.SaveAiProviderSite(model.AiProviderSite{
		Name: "SandErrRecovery", BaseURL: srvErr.URL, APIKey: "sk-sand", ProtocolMode: "sandai_cn", SupportedModels: []string{"magi-2"}, Priority: 120, Enabled: true,
	})
	recTask, err := SubmitVideoGeneration(context.Background(), st2, VideoInvokeRequest{
		Model: "magi-2", Prompt: "ocean", DisablePE: true,
	})
	if err != nil {
		t.Fatalf("Sand AI details.generation_id 恢复失败: %v", err)
	}
	if recTask.Status != "RUNNING" || recTask.UpstreamTaskID != "887766554433221100" || !strings.Contains(recTask.PollURL, "/v2/generations/887766554433221100") {
		t.Fatalf("Sand AI 恢复轮询字段异常: %+v", recTask)
	}
}

func TestPollerConcurrencyGuardAndDeadLinkBlock(t *testing.T) {
	st := openTestStore(t)
	tinyPNG := makeTinyPNG(t, 16, 16)
	var pollCount atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/images/tasks/up_rel_1":
			pollCount.Add(1)
			time.Sleep(40 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"SUCCEEDED","data":[{"url":"/v1/images/files/rel_out.png"}]}`))
		case "/v1/images/files/rel_out.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(tinyPNG)
		case "/v1/images/tasks/up_dead_1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"SUCCEEDED","data":[{"url":"http://127.0.0.1:1/unreachable.png"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	siteID, _ := st.SaveAiProviderSite(model.AiProviderSite{
		Name: "SelfHostTest", BaseURL: srv.URL, ProtocolMode: "minimax_h3", SupportedModels: []string{"qwen-image-2.1-turbo"}, Enabled: true,
	})

	// 1. 相对路径图片统一拉取持久化 + 按 taskID 互斥并发刷新
	relTask := model.AiTask{
		TaskID: "ai_poll_rel_1", Modality: "image", ModelID: "qwen-image-2.1-turbo",
		SiteID: siteID, UpstreamTaskID: "up_rel_1", PollURL: srv.URL + "/v1/images/tasks/up_rel_1", Status: "RUNNING",
	}
	_ = st.SaveAiTask(relTask)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := relTask
			_, _ = RefreshAiTask(context.Background(), st, &c)
		}()
	}
	wg.Wait()
	if pollCount.Load() != 1 {
		t.Fatalf("并发 RefreshAiTask 应互斥且只向上游轮询 1 次，实际=%d", pollCount.Load())
	}
	savedRel, _ := st.GetAiTask("ai_poll_rel_1")
	if savedRel == nil || savedRel.Status != "SUCCEEDED" || len(savedRel.ResultURLs) != 1 || !strings.HasPrefix(savedRel.ResultURLs[0], "/api/open/v1/files/") {
		t.Fatalf("自建相对路径图片应拉取落盘为站内路径，实际=%+v", savedRel)
	}

	// 2. SaveAiTask 防止已 SUCCEEDED 终态被旧 RUNNING 快照倒退
	stale := *savedRel
	stale.Status = "RUNNING"
	stale.ResultURLs = nil
	if err := st.SaveAiTask(stale); err != nil {
		t.Fatalf("SaveAiTask stale returned unexpected err: %v", err)
	}
	afterStale, _ := st.GetAiTask("ai_poll_rel_1")
	if afterStale.Status != "SUCCEEDED" || len(afterStale.ResultURLs) != 1 {
		t.Fatalf("已 SUCCEEDED 任务禁止被旧 RUNNING 快照倒退，实际=%+v", afterStale)
	}

	// 3. 127.0.0.1 下载失败绝不写入 ResultURLs 标为 SUCCEEDED
	deadTask := model.AiTask{
		TaskID: "ai_poll_dead_1", Modality: "image", ModelID: "qwen-image-2.1-turbo",
		SiteID: siteID, UpstreamTaskID: "up_dead_1", PollURL: srv.URL + "/v1/images/tasks/up_dead_1", Status: "RUNNING",
	}
	_ = st.SaveAiTask(deadTask)
	resDead, _ := RefreshAiTask(context.Background(), st, &deadTask)
	if resDead.Status != "FAILED" || len(resDead.ResultURLs) != 0 {
		t.Fatalf("下载失败绝不得将 127.0.0.1 写入 ResultURLs 并标为 SUCCEEDED，实际=%+v", resDead)
	}
}

func TestSelfHostDualPortAndSSRFValidation(t *testing.T) {
	// 1. 统一单端口网关下，全部 4 模型均路由至统一网关；仅当显式配置 :6007 或 QWEN_IMAGE_SELFHOST_URL 时 Qwen 走独立旧端口
	t.Setenv("CLOUD_BASE_URL", "")
	t.Setenv("CLOUD_GPU_BASE_URL", "")
	t.Setenv("QWEN_IMAGE_SELFHOST_URL", "")
	t.Setenv("QWEN_IMAGE_BASE_URL", "")
	t.Setenv("MINIMAX_H3_SELFHOST_URL", "")
	t.Setenv("NVIDIA_SELFHOST_URL", "http://127.0.0.1:16006")

	if got := resolveEffectiveSelfHostRoot("http://127.0.0.1:6007", "qwen-image-2.1-turbo"); got != "http://127.0.0.1:6007" {
		t.Fatalf("显式 :6007 端口的 Qwen 不应被 NVIDIA_SELFHOST_URL 覆盖，实际=%q", got)
	}
	for _, m := range []string{"minimax-h3-image", "moss-image-sft", "qwen-image-2.1-turbo", "flux.2-klein-4b"} {
		if got := resolveEffectiveSelfHostRoot("http://127.0.0.1:6006", m); got != "http://127.0.0.1:16006" {
			t.Fatalf("统一网关下模型 %s 应路由到 http://127.0.0.1:16006，实际=%q", m, got)
		}
	}
	t.Setenv("QWEN_IMAGE_SELFHOST_URL", "http://127.0.0.1:16007")
	if got := resolveEffectiveSelfHostRoot("http://127.0.0.1:6006", "qwen-image-2.1-turbo"); got != "http://127.0.0.1:16007" {
		t.Fatalf("显式 QWEN_IMAGE_SELFHOST_URL 应路由到 :16007，实际=%q", got)
	}

	// 1.5 显式配置的 AutoDL 公网域名不应被任何全局/模型环境变量劫持
	explicitAutoDL := "https://u1315441-newgpu.bjb3.seetacloud.com:8443"
	t.Setenv("CLOUD_BASE_URL", "https://u1315441-oldgpu.westb.seetacloud.com:8443")
	t.Setenv("CLOUD_GPU_BASE_URL", "https://u1315441-oldgpu.westb.seetacloud.com:8443")
	t.Setenv("MINIMAX_H3_SELFHOST_URL", "https://u1315441-oldgpu.westb.seetacloud.com:8443")
	for _, m := range []string{"minimax-h3-image", "moss-image-sft", "qwen-image-2.1-turbo", "flux.2-klein-4b"} {
		if got := resolveEffectiveSelfHostRoot(explicitAutoDL, m); got != explicitAutoDL {
			t.Fatalf("显式 AutoDL 域名(%s)不应被环境变量覆盖，实际=%q", m, got)
		}
	}

	// 2. loadH3RefImageBytes SSRF 校验阻断内网/元数据/回环 URL
	for _, bad := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://127.0.0.1:8080/internal.png",
		"https://10.0.0.1/secret.png",
		"https://metadata.internal/img.png",
	} {
		if _, _, err := loadH3RefImageBytes(context.Background(), t.TempDir(), bad, false); err == nil {
			t.Fatalf("期望 SSRF 校验拦截 %q，但未报错", bad)
		}
	}
}

func TestStoreSaveAiTaskTerminalGuard(t *testing.T) {
	st, err := store.New(t.TempDir() + "/guard.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveAiTask(model.AiTask{TaskID: "t_term", Status: "FAILED", ErrorMsg: "fatal"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAiTask(model.AiTask{TaskID: "t_term", Status: "RUNNING", Progress: "50%"}); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetAiTask("t_term")
	if got == nil || got.Status != "FAILED" {
		t.Fatalf("已 FAILED 终态不得被 RUNNING 覆盖，实际=%+v", got)
	}
}

func TestStrictSelfHostImageAndRedirectSSRF(t *testing.T) {
	var paidHits atomic.Int32
	paidSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paidHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"url":"https://example.invalid/paid.png"}]}`))
	}))
	defer paidSrv.Close()

	h3Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"task_id":"h3-task"}`))
	}))
	defer h3Srv.Close()

	st := openTestStore(t)
	_, _ = st.SaveAiProviderSite(model.AiProviderSite{
		Name: "CommercialSite", BaseURL: paidSrv.URL, APIKey: "sk-paid",
		ProtocolMode: "openai_relay", SupportedModels: []string{"minimax-h3-image"}, Priority: 100, Enabled: true,
	})
	h3ID, _ := st.SaveAiProviderSite(model.AiProviderSite{
		Name: "SelfHostSite", BaseURL: h3Srv.URL, APIKey: "none",
		ProtocolMode: "minimax_h3", SupportedModels: []string{"minimax-h3-image"}, Priority: 150, Enabled: true,
	})

	// StrictSelfHost=true 且将自建站写入 ExcludeSiteIDs 时，必须在源头直接拒绝且商业站收到 0 次调用
	if _, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:          "minimax-h3-image",
		Prompt:         "strict test",
		DisablePE:      true,
		ExcludeSiteIDs: []int64{h3ID},
		StrictSelfHost: true,
	}); err == nil {
		t.Fatalf("StrictSelfHost 排空自建站后应拒绝，绝不能回退商业站")
	}
	if paidHits.Load() != 0 {
		t.Fatalf("商业付费站不应被回退命中，实际=%d", paidHits.Load())
	}

	// 验证 NewSafeExternalHTTPClient 在开发模式下跨源重定向剥离 Authorization，且生产模式阻断重定向到回环地址
	var gotAuth atomic.Value
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetSrv.URL+"/landed", http.StatusFound)
	}))
	defer redirectSrv.Close()

	// 生产模式 (allowLoopbackForDev=false) 下禁止跨跳指向回环地址
	prodReq, _ := http.NewRequest(http.MethodGet, redirectSrv.URL+"/start", nil)
	if _, err := NewSafeExternalHTTPClient(5*time.Second, false, true).Do(prodReq); err == nil {
		t.Fatalf("生产模式 SSRF HTTPClient 应拦截重定向至回环地址")
	}

	// 开发模式允许回环，但跨端口/跨源重定向必须剥离 Authorization
	devReq, _ := http.NewRequest(http.MethodGet, redirectSrv.URL+"/start", nil)
	devReq.Header.Set("Authorization", "Bearer secret-token")
	resp, err := NewSafeExternalHTTPClient(5*time.Second, true, true).Do(devReq)
	if err != nil {
		t.Fatalf("开发模式本地重定向测试失败: %v", err)
	}
	_ = resp.Body.Close()
	if authVal, _ := gotAuth.Load().(string); authVal != "" {
		t.Fatalf("跨源重定向时必须剥离 Authorization 头，实际收到=%q", authVal)
	}
}

func TestCloudGpuUnifiedGatewayV1FullFlow(t *testing.T) {
	tinyPNG := makeTinyPNG(t, 16, 16)
	expectedKey := "sk-autodl-test-secret"

	var (
		mu              sync.Mutex
		loraPaths       []string
		genRequests     []map[string]any
		editMultipartOK bool
		pollCount       atomic.Int32
	)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"status":"ok",
				"mock_backend":false,
				"models":["minimax-h3-image","moss-image-sft","qwen-image-2.1-turbo","flux.2-klein-4b"],
				"workers":{
					"http://127.0.0.1:7001":{"status":"ok","worker_name":"card-0","gpu":"NVIDIA RTX PRO 6000","loaded_models":["minimax-h3-image","moss-image-sft"],"configured_models":["minimax-h3-image","moss-image-sft"],"inflight":1,"completed":5,"vram_used_mb":24000,"vram_total_mb":98304},
					"http://127.0.0.1:7002":{"status":"ok","worker_name":"card-1","gpu":"NVIDIA RTX 5090","loaded_models":["qwen-image-2.1-turbo","flux.2-klein-4b"],"configured_models":["qwen-image-2.1-turbo","flux.2-klein-4b"],"inflight":2,"completed":8,"vram_used_mb":16000,"vram_total_mb":32768}
				}
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			if r.Header.Get("Authorization") != "Bearer "+expectedKey {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"message":"invalid bearer key"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"minimax-h3-image"},{"id":"moss-image-sft"},{"id":"qwen-image-2.1-turbo"},{"id":"flux.2-klein-4b"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/loras":
			mu.Lock()
			loraPaths = append(loraPaths, r.URL.Path)
			mu.Unlock()
			if r.Header.Get("Authorization") != "Bearer "+expectedKey {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"lora_root":"/loras","loras":[{"alias":"jd_style","filename":"jd_style.safetensors","path":"/loras/jd_style.safetensors","size_mb":120.5,"is_active":false}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			if r.Header.Get("Authorization") != "Bearer "+expectedKey {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			genRequests = append(genRequests, body)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("async") == "true" {
				if r.URL.Query().Get("webhook") == "" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = w.Write([]byte(`{"task_id":"task_unified_99","status":"SUBMITTED"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": body["model"],
				"data":  []map[string]any{{"url": "http://127.0.0.1:6006/v1/files/out_ok.png", "format": "png"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/edits":
			if r.Header.Get("Authorization") != "Bearer "+expectedKey {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if err := r.ParseMultipartForm(16 << 20); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			refs := r.MultipartForm.File["image"]
			masks := r.MultipartForm.File["mask"]
			mu.Lock()
			editMultipartOK = len(refs) == 1 && len(masks) == 1 && r.FormValue("model") == "moss-image-sft"
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "moss-image-sft",
				"data":  []map[string]any{{"url": srv.URL + "/v1/files/edit_ok.png", "format": "png"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/tasks/task_unified_99":
			n := pollCount.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if n == 1 {
				_, _ = w.Write([]byte(`{"status":"IN_PROGRESS","data":{"status":"IN_PROGRESS","data":[]}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "SUCCESS",
				"data": map[string]any{
					"status": "SUCCESS",
					"data":   []map[string]any{{"url": srv.URL + "/v1/files/async_ok.png"}},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/tasks/task_unified_fail":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"FAILURE","fail_reason":"OOM on worker card-0","data":{"status":"FAILURE","fail_reason":"OOM on worker card-0"}}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/files/"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(tinyPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. 错误 Bearer Key 探测与拉取 LoRA 必须直接报鉴权失败，不能被 /health 掩盖
	badStatus, badMsg, _ := ProbeMiniMaxH3Site(context.Background(), srv.URL, "sk-wrong")
	if badStatus != "error" || !strings.Contains(badMsg, "鉴权") {
		t.Fatalf("expected auth error on wrong key, got status=%s msg=%q", badStatus, badMsg)
	}
	if _, err := FetchMiniMaxH3Loras(context.Background(), srv.URL, "sk-wrong"); err == nil || !strings.Contains(err.Error(), "鉴权") {
		t.Fatalf("expected FetchMiniMaxH3Loras auth error on 401, got %v", err)
	}

	// 2. 正确 Key：探测 4 模型 + 多卡状态聚合 + /v1/loras 读取
	okStatus, okMsg, models := ProbeMiniMaxH3Site(context.Background(), srv.URL, expectedKey)
	if okStatus != "ok" || len(models) != 4 || !strings.Contains(okMsg, "jd_style") {
		t.Fatalf("expected 4-model unified probe ok, got status=%s msg=%q models=%v", okStatus, okMsg, models)
	}
	nodeStatus, _, err := FetchMiniMaxH3RuntimeStatus(context.Background(), srv.URL, expectedKey)
	if err != nil || nodeStatus == nil || nodeStatus.VramTotalMiB != float64(98304+32768) || nodeStatus.QueuedJobs != 3 {
		t.Fatalf("expected multi-worker aggregated status (VRAM=131072, Queued=3), got err=%v node=%+v", err, nodeStatus)
	}

	// 3. Submit: moss-image-sft 不注入 <Picture 1>，参考图字段为 "image"，loopback 返回 /v1/files/ 可被重试抓取落盘
	st := openTestStore(t)
	siteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "英伟达自建",
		BaseURL:         srv.URL,
		APIKey:          expectedKey,
		ProtocolMode:    "minimax_h3",
		SupportedModels: DefaultSelfHostModels(),
		Priority:        150,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveAiProviderSite failed: %v", err)
	}

	refURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	mossTask, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:       "moss-image-sft",
		Prompt:      "第一张图中的背包放在露营桌上",
		Refs:        []string{refURI},
		AspectRatio: "3:4",
		Resolution:  "2K",
		SiteID:      siteID,
		DisablePE:   true,
	})
	if err != nil || mossTask.Status != "SUCCEEDED" || len(mossTask.ResultURLs) != 1 || !strings.HasPrefix(mossTask.ResultURLs[0], "/api/open/v1/files/") {
		t.Fatalf("MOSS generation failed: err=%v task=%+v", err, mossTask)
	}

	// 4. Mask 编辑走 POST /v1/images/edits multipart
	editTask, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:       "moss-image-sft",
		Prompt:      "把遮罩区域换成橘猫",
		Refs:        []string{refURI},
		Mask:        refURI,
		AspectRatio: "1:1",
		Resolution:  "1K",
		SiteID:      siteID,
		DisablePE:   true,
	})
	if err != nil || editTask.Status != "SUCCEEDED" || len(editTask.ResultURLs) != 1 {
		t.Fatalf("edits multipart with mask failed: err=%v task=%+v", err, editTask)
	}

	// 5. Async + Webhook + IN_PROGRESS -> SUCCESS (3层嵌套 data.data.data[]) + FAILURE fail_reason
	wantAsync := true
	asyncTask, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:     "flux.2-klein-4b",
		Prompt:    "minimalist poster",
		Webhook:   "https://example.invalid/hook",
		Async:     &wantAsync,
		SiteID:    siteID,
		DisablePE: true,
	})
	if err != nil || asyncTask.Status != "RUNNING" {
		t.Fatalf("async submit with webhook failed: err=%v task=%+v", err, asyncTask)
	}
	inProg, err := RefreshAiTask(context.Background(), st, asyncTask)
	if err != nil || inProg.Status != "RUNNING" {
		t.Fatalf("expected IN_PROGRESS to keep RUNNING, got err=%v task=%+v", err, inProg)
	}
	doneTask, err := RefreshAiTask(context.Background(), st, inProg)
	if err != nil || doneTask.Status != "SUCCEEDED" || len(doneTask.ResultURLs) != 1 {
		t.Fatalf("expected second poll SUCCESS to persist image, got err=%v task=%+v", err, doneTask)
	}
	failTask := &model.AiTask{
		TaskID: "ai_fail_check", Modality: "image", ModelID: "flux.2-klein-4b",
		SiteID: siteID, UpstreamTaskID: "task_unified_fail", PollURL: srv.URL + "/v1/images/tasks/task_unified_fail", Status: "RUNNING",
	}
	_ = st.SaveAiTask(*failTask)
	failedRes, _ := RefreshAiTask(context.Background(), st, failTask)
	if failedRes.Status != "FAILED" || !strings.Contains(failedRes.ErrorMsg, "OOM on worker card-0") {
		t.Fatalf("expected FAILURE fail_reason preserved, got %+v", failedRes)
	}

	mu.Lock()
	defer mu.Unlock()
	if !editMultipartOK {
		t.Fatal("expected /v1/images/edits to carry multipart image + mask for moss-image-sft")
	}
	if len(loraPaths) == 0 || loraPaths[0] != "/v1/loras" {
		t.Fatalf("expected /v1/loras queried first, got %v", loraPaths)
	}
	if len(genRequests) < 2 {
		t.Fatalf("expected at least 2 /v1/images/generations calls, got %d", len(genRequests))
	}
	if promptStr, _ := genRequests[0]["prompt"].(string); strings.Contains(promptStr, "<Picture") {
		t.Fatalf("MOSS prompt must not inject <Picture N>, got %q", promptStr)
	}
}
