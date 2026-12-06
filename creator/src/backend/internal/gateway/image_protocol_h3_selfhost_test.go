package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/network"
)

func testPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 50, G: 100, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode failed: %v", err)
	}
	return buf.Bytes()
}

func TestH3SelfHostImageProtocolGenerateEditAndErrors(t *testing.T) {
	smallPNG := testPNGBytes(t, 64, 64)
	smallDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(smallPNG)

	var genPayloads []map[string]any
	var editLoras []string
	var editPrompts []string
	var editFileCount []int
	var outpaintCanvasSize [2]int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok","gpu":"NVIDIA RTX PRO 6000 Blackwell Server Edition"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/loras":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"lora_root":"/root/autodl-tmp/loras","active_lora":null,"loras":[{"alias":"character_swap","filename":"h3_image_character_swap_v1.safetensors","path":"/root/autodl-tmp/loras/character_swap/h3_image_character_swap_v1.safetensors","size_mb":147.92,"is_active":false}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/generate":
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			if body["lora"] == "bad_lora" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"detail":"0 layers matched for bad_lora"}`))
				return
			}
			genPayloads = append(genPayloads, body)
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("X-Inference-Time", "10.5s")
			_, _ = w.Write(smallPNG)
		case r.Method == http.MethodPost && r.URL.Path == "/edit":
			if err := r.ParseMultipartForm(16 << 20); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			editLoras = append(editLoras, r.FormValue("lora"))
			editPrompts = append(editPrompts, r.FormValue("prompt"))
			files := r.MultipartForm.File["images"]
			editFileCount = append(editFileCount, len(files))
			if r.FormValue("lora") == "outpaint" && len(files) == 1 {
				f, err := files[0].Open()
				if err == nil {
					defer f.Close()
					if cfg, _, decErr := image.DecodeConfig(f); decErr == nil {
						outpaintCanvasSize = [2]int{cfg.Width, cfg.Height}
					}
				}
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("X-Inference-Time", "14.2s")
			_, _ = w.Write(smallPNG)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx := WithModelHTTP(context.Background(), network.LoopbackOrSafeClient(true))
	proto := ImageAdapterFor(srv.URL, "minimax_h3")
	if proto.ID() != "minimax_h3" {
		t.Fatalf("expected minimax_h3 protocol, got %s", proto.ID())
	}

	health, err := ProbeH3SelfHostHealth(ctx, srv.URL, "")
	if err != nil || health["status"] != "ok" {
		t.Fatalf("ProbeH3SelfHostHealth failed: %v %+v", err, health)
	}
	loras, err := FetchH3SelfHostLoras(ctx, srv.URL, "")
	if err != nil || len(loras.Loras) != 1 || loras.Loras[0].Alias != "character_swap" {
		t.Fatalf("FetchH3SelfHostLoras failed: %v %+v", err, loras)
	}

	// 1. Generate with LoRA
	res1, err := proto.Submit(ImageRequest{
		Ctx: ctx, Base: srv.URL, Model: "minimax-h3-image",
		Prompt: "my_trigger, portrait", AspectRatio: "3:4", Size: "2K", Lora: "character_swap", LoraScale: "0.85", Seed: "99",
	})
	if err != nil || res1.Status != 200 || !strings.HasPrefix(res1.Direct, "data:image/png;base64,") {
		t.Fatalf("generate with lora failed: err=%v res=%+v", err, res1)
	}

	// 2. Generate without LoRA must pass explicit null
	res2, err := proto.Submit(ImageRequest{
		Ctx: ctx, Base: srv.URL, Model: "minimax-h3-image",
		Prompt: "coffee", AspectRatio: "1:1", Size: "1K",
	})
	if err != nil || res2.Status != 200 {
		t.Fatalf("generate without lora failed: err=%v res=%+v", err, res2)
	}
	if len(genPayloads) != 2 || genPayloads[0]["lora"] != "character_swap" || genPayloads[0]["lora_scale"] != 0.85 {
		t.Fatalf("unexpected first generate payload: %+v", genPayloads)
	}
	if v, ok := genPayloads[1]["lora"]; !ok || v != nil {
		t.Fatalf("expected lora=nil to unload previous LoRA, got %+v", genPayloads[1])
	}

	// 3. Edit with @图片1 & @图片2 -> <Picture 1> & <Picture 2>
	res3, err := proto.Submit(ImageRequest{
		Ctx: ctx, Base: srv.URL, Model: "minimax-h3-image",
		Prompt: "把 @图片1 的人物换成 @图片2 的角色", Refs: []string{smallDataURL, smallDataURL},
		AspectRatio: "16:9", Size: "2K", Lora: "character_swap",
	})
	if err != nil || res3.Status != 200 || editFileCount[0] != 2 || !strings.Contains(editPrompts[0], "<Picture 1>") || !strings.Contains(editPrompts[0], "<Picture 2>") {
		t.Fatalf("edit failed: err=%v res=%+v prompts=%v counts=%v", err, res3, editPrompts, editFileCount)
	}

	// 4. Outpaint builds gray canvas matching target dimensions
	res4, err := proto.Submit(ImageRequest{
		Ctx: ctx, Base: srv.URL, Model: "minimax-h3-image",
		Prompt: "extend right", Refs: []string{smallDataURL},
		AspectRatio: "16:9", Size: "1K", Lora: "outpaint", TaskType: "outpaint",
	})
	if err != nil || res4.Status != 200 || outpaintCanvasSize != [2]int{1344, 768} {
		t.Fatalf("outpaint failed: err=%v canvas=%v", err, outpaintCanvasSize)
	}

	// 5. Incompatible LoRA 400 rejection
	res5, err := proto.Submit(ImageRequest{
		Ctx: ctx, Base: srv.URL, Model: "minimax-h3-image", Prompt: "test", Lora: "bad_lora",
	})
	if err != nil || res5.Status != 400 || !strings.Contains(res5.Rejection, "0 layers matched") {
		t.Fatalf("expected 400 rejection, got err=%v res=%+v", err, res5)
	}
}

func TestLoopbackOrSafeClientSecurity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	// SafeClient still rejects 127.0.0.1
	if _, err := network.SafeClient().Get(srv.URL); err == nil {
		t.Fatal("SafeClient must reject loopback")
	}
	// LoopbackOrSafeClient(true) allows loopback test server
	resp, err := network.LoopbackOrSafeClient(true).Get(srv.URL)
	if err != nil {
		t.Fatalf("LoopbackOrSafeClient(true) should allow 127.0.0.1: %v", err)
	}
	_ = resp.Body.Close()
	// LoopbackOrSafeClient(true) still rejects metadata / private LAN IPs
	for _, blocked := range []string{"http://169.254.169.254/", "http://10.1.2.3/"} {
		if _, err := network.LoopbackOrSafeClient(true).Get(blocked); err == nil {
			t.Fatalf("LoopbackOrSafeClient(true) must still reject %s", blocked)
		}
	}
}

func TestSelfHostOpenAIV1DualModelsAndChannelRouting(t *testing.T) {
	smallPNG := testPNGBytes(t, 64, 64)
	smallB64 := base64.StdEncoding.EncodeToString(smallPNG)

	if !IsMiniMaxH3SelfHostBase("http://127.0.0.1:6006") || !IsMiniMaxH3SelfHostBase("http://127.0.0.1:6007") || !IsMiniMaxH3SelfHostBase("https://u123.westd.seetacloud.com:8443") {
		t.Fatal("expected AutoDL / 6006 / 6007 loopback base to be recognized as self-host")
	}
	if errMsg := ImageChannelError("http://127.0.0.1:6007", "minimax_h3", "qwen-image-2.1-turbo"); errMsg != "" {
		t.Fatalf("expected qwen-image-2.1-turbo allowed on minimax_h3 self-host channel, got %q", errMsg)
	}

	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"qwen-image-2.1-turbo"},{"id":"minimax-h3-image"},{"id":"dall-e-3"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"status":"ok","gpu":"NVIDIA RTX PRO 6000 Blackwell Server Edition"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/images/generations":
			_ = json.NewDecoder(r.Body).Decode(&gotPayload)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "qwen-image-2.1-turbo",
				"data":  []map[string]any{{"b64_json": smallB64, "format": "png"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/images/tasks/task_123":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "SUCCESS",
				"data": map[string]any{
					"status": "SUCCESS",
					"data":   []map[string]any{{"b64_json": smallB64}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx := WithModelHTTP(context.Background(), network.LoopbackOrSafeClient(true))
	discovered, err := DiscoverSelfHostModels(ctx, srv.URL, "")
	if err != nil || len(discovered) != 2 {
		t.Fatalf("DiscoverSelfHostModels expected 2 models, got err=%v models=%+v", err, discovered)
	}

	proto := ImageAdapterFor(srv.URL, "minimax_h3")
	res, err := proto.Submit(ImageRequest{
		Ctx: ctx, Base: srv.URL, Model: "qwen-image-2.1-turbo",
		Prompt: "A neon shop sign", Negative: "blurry",
	})
	if err != nil || !strings.HasPrefix(res.Direct, "data:image/png;base64,") {
		t.Fatalf("Qwen /v1/images/generations submit failed: err=%v res=%+v", err, res)
	}
	if gotPayload["model"] != "qwen-image-2.1-turbo" || gotPayload["negative_prompt"] != "blurry" {
		t.Fatalf("unexpected v1 payload: %+v", gotPayload)
	}

	pollRes, _, ok := proto.Poll(ImagePollRequest{Ctx: ctx, Base: srv.URL, Model: "qwen-image-2.1-turbo", TaskID: "task_123"})
	if !ok || pollRes.Status != "SUCCESS" || !strings.HasPrefix(pollRes.Result, "data:image/png;base64,") {
		t.Fatalf("self-host poll failed: ok=%v res=%+v", ok, pollRes)
	}
}

func TestSelfHost4KDimensionsAndEnvRoutingAndQwenEditFallbackAndPollErrors(t *testing.T) {
	// 1. 4K 分辨率对齐主后端
	expected4K := map[string][2]int{
		"1:1":  {2880, 2880},
		"3:4":  {2400, 3200},
		"4:3":  {3200, 2400},
		"16:9": {3840, 2160},
		"9:16": {2160, 3840},
	}
	for aspect, want := range expected4K {
		w, h, _ := resolveH3SelfHostDimensions(aspect, "4K", "", "")
		if w != want[0] || h != want[1] {
			t.Fatalf("4K %s dimensions got %dx%d, want %dx%d", aspect, w, h, want[0], want[1])
		}
	}

	// 2. NVIDIA_SELFHOST_URL 不劫持 Qwen :6007 / :16007，也不劫持测试/自定义端口
	t.Setenv("QWEN_IMAGE_SELFHOST_URL", "")
	t.Setenv("QWEN_IMAGE_BASE_URL", "")
	t.Setenv("MINIMAX_H3_SELFHOST_URL", "")
	t.Setenv("NVIDIA_SELFHOST_URL", "http://127.0.0.1:6006")
	if got := resolveSelfHostRootForModel("http://127.0.0.1:6007", "qwen-image-2.1-turbo"); got != "http://127.0.0.1:6007" {
		t.Fatalf("NVIDIA_SELFHOST_URL hijacked Qwen :6007: got %q", got)
	}
	if got := resolveSelfHostRootForModel("http://127.0.0.1:16007", "qwen-image-2.1-turbo"); got != "http://127.0.0.1:16007" {
		t.Fatalf("NVIDIA_SELFHOST_URL hijacked Qwen :16007: got %q", got)
	}
	if got := resolveSelfHostRootForModel("http://127.0.0.1:54321", "qwen-image-2.1-turbo"); got != "http://127.0.0.1:54321" {
		t.Fatalf("NVIDIA_SELFHOST_URL hijacked custom port: got %q", got)
	}

	// 3. FetchH3SelfHostLoras 走 resolveSelfHostRootForModel
	smallPNG := testPNGBytes(t, 32, 32)
	loraSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loras" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"lora_root":"/loras","active_lora":"","loras":[{"alias":"test_lora","filename":"test.safetensors","path":"/loras/test.safetensors","size_mb":10,"is_active":false}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer loraSrv.Close()
	t.Setenv("MINIMAX_H3_SELFHOST_URL", loraSrv.URL)
	ctx := WithModelHTTP(context.Background(), network.LoopbackOrSafeClient(true))
	loras, err := FetchH3SelfHostLoras(ctx, "https://unreachable.seetacloud.com:8443", "")
	if err != nil || len(loras.Loras) != 1 || loras.Loras[0].Alias != "test_lora" {
		t.Fatalf("FetchH3SelfHostLoras did not route through resolveSelfHostRootForModel: err=%v loras=%+v", err, loras)
	}
	t.Setenv("MINIMAX_H3_SELFHOST_URL", "")
	t.Setenv("NVIDIA_SELFHOST_URL", "")

	// 4. /edit 降级分支复用已加载参考图且区分 isQwen（不注入 lora/lora_scale/灰底扩图）
	var refFetchCount atomic.Int32
	refSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		refFetchCount.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(smallPNG)
	}))
	defer refSrv.Close()

	var (
		hasLoraField bool
		hasScale     bool
		hasMinArea   bool
		uploadedDims [2]int
	)
	qwenFallbackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/images/generations":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/edit":
			if err := r.ParseMultipartForm(16 << 20); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, hasLoraField = r.MultipartForm.Value["lora"]
			_, hasScale = r.MultipartForm.Value["lora_scale"]
			_, hasMinArea = r.MultipartForm.Value["min_generation_area"]
			files := r.MultipartForm.File["images"]
			if len(files) == 1 {
				f, fErr := files[0].Open()
				if fErr == nil {
					defer f.Close()
					if cfg, _, decErr := image.DecodeConfig(f); decErr == nil {
						uploadedDims = [2]int{cfg.Width, cfg.Height}
					}
				}
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(smallPNG)
		case r.URL.Path == "/v1/images/tasks/task_nested_only":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": "success",
				"data": map[string]any{
					"status": "SUCCEEDED",
					"data":   []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(smallPNG)}},
				},
			})
		case r.URL.Path == "/v1/images/tasks/task_dead_img":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"status": "SUCCESS",
					"data":   []map[string]any{{"url": "/v1/images/files/missing.png"}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer qwenFallbackSrv.Close()

	proto := ImageAdapterFor(qwenFallbackSrv.URL, "minimax_h3")
	res, err := proto.Submit(ImageRequest{
		Ctx: ctx, Base: qwenFallbackSrv.URL, Model: "qwen-image-2.1-turbo",
		Prompt: "change background", Refs: []string{refSrv.URL + "/ref.png"},
		AspectRatio: "16:9", Size: "1K", Lora: "outpaint", TaskType: "outpaint",
	})
	if err != nil || res.Status != 200 || !strings.HasPrefix(res.Direct, "data:image/png;base64,") {
		t.Fatalf("Qwen /edit fallback failed: err=%v res=%+v", err, res)
	}
	if refFetchCount.Load() != 1 {
		t.Fatalf("expected ref image fetched once and reused in /edit fallback, got %d", refFetchCount.Load())
	}
	if hasLoraField || hasScale || hasMinArea {
		t.Fatalf("Qwen /edit must not inject lora/lora_scale/min_generation_area, got lora=%v scale=%v minArea=%v", hasLoraField, hasScale, hasMinArea)
	}
	if uploadedDims != [2]int{32, 32} {
		t.Fatalf("Qwen /edit must not apply H3 gray outpaint canvas padding, got dims=%v", uploadedDims)
	}

	// 5. Poll 兼容仅 parsed["data"]["status"]，且本地图拉取失败时报错而非返回 127.0.0.1 死链
	nestedPoll, _, ok := proto.Poll(ImagePollRequest{Ctx: ctx, Base: qwenFallbackSrv.URL, Model: "qwen-image-2.1-turbo", TaskID: "task_nested_only"})
	if !ok || nestedPoll.Status != "SUCCESS" || !strings.HasPrefix(nestedPoll.Result, "data:image/png;base64,") {
		t.Fatalf("Poll failed for nested data.status: ok=%v res=%+v", ok, nestedPoll)
	}
	deadPoll, _, ok := proto.Poll(ImagePollRequest{Ctx: ctx, Base: qwenFallbackSrv.URL, Model: "qwen-image-2.1-turbo", TaskID: "task_dead_img"})
	if !ok || deadPoll.Status != "FAILURE" || deadPoll.Result != "" {
		t.Fatalf("Poll must fail when local image download fails instead of returning dead link: ok=%v res=%+v", ok, deadPoll)
	}
}

type selfHostRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn selfHostRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestSelfHostExternalImageStripsAPIKeyAndBlocksSSRF(t *testing.T) {
	smallPNG := testPNGBytes(t, 8, 8)
	var sawUpstreamAuth string
	var sawExternalAuth string
	var externalCalled atomic.Int32

	mockClient := &http.Client{
		Transport: selfHostRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Host {
			case "selfhost.example.com":
				sawUpstreamAuth = req.Header.Get("Authorization")
				body, _ := json.Marshal(map[string]any{
					"data": []map[string]any{{"url": "https://cdn.example.com/out.png"}},
				})
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(bytes.NewReader(body)),
				}, nil
			case "cdn.example.com":
				externalCalled.Add(1)
				sawExternalAuth = req.Header.Get("Authorization")
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"image/png"}},
					Body:       io.NopCloser(bytes.NewReader(smallPNG)),
				}, nil
			default:
				t.Fatalf("unexpected external request to %s", req.URL.String())
				return nil, nil
			}
		}),
	}

	ctx := WithModelHTTP(context.Background(), mockClient)
	proto := ImageAdapterFor("https://selfhost.example.com", "minimax_h3")
	res, err := proto.Submit(ImageRequest{
		Ctx:    ctx,
		Base:   "https://selfhost.example.com",
		APIKey: "secret-upstream-key",
		Model:  "minimax-h3-image",
		Prompt: "sunset",
	})
	if err != nil || !strings.HasPrefix(res.Direct, "data:image/png;base64,") {
		t.Fatalf("expected external image DataURL success, got err=%v res=%+v", err, res)
	}
	if externalCalled.Load() != 1 {
		t.Fatalf("expected external image fetch once, got %d", externalCalled.Load())
	}
	if sawUpstreamAuth != "Bearer secret-upstream-key" {
		t.Fatalf("expected upstream request to carry apiKey, got %q", sawUpstreamAuth)
	}
	if sawExternalAuth != "" {
		t.Fatalf("expected external CDN fetch to strip Authorization header, got %q", sawExternalAuth)
	}

	ssrfTargets := []string{
		"http://169.254.169.254/latest/meta-data",
		"http://127.0.0.1:18080/internal.png",
		"http://10.0.0.8/secret.png",
		"file:///etc/passwd",
	}
	for _, target := range ssrfTargets {
		blockedCalled := false
		ssrfClient := &http.Client{
			Transport: selfHostRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host == "selfhost.example.com" {
					body, _ := json.Marshal(map[string]any{
						"data": []map[string]any{{"url": target}},
					})
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       io.NopCloser(bytes.NewReader(body)),
					}, nil
				}
				blockedCalled = true
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(smallPNG))}, nil
			}),
		}
		res, sErr := proto.Submit(ImageRequest{
			Ctx:    WithModelHTTP(context.Background(), ssrfClient),
			Base:   "https://selfhost.example.com",
			APIKey: "secret-upstream-key",
			Model:  "minimax-h3-image",
			Prompt: "ssrf test",
		})
		if res.Direct != "" || (sErr == nil && (res.Status < 400 || res.Rejection == "")) {
			t.Fatalf("expected SSRF target %q to be rejected, got err=%v res=%+v", target, sErr, res)
		}
		if blockedCalled {
			t.Fatalf("SSRF target %q should be rejected before dialing transport", target)
		}
	}
}

func TestResolveSelfHostRootProductionDisablesLocalTunnelHijack(t *testing.T) {
	t.Setenv("BEIKE_ENV", "production")
	t.Setenv("BEIKE_SELFHOST_LOCAL_TUNNEL", "")
	remoteBase := "https://u12345.bjb1.seetacloud.com:8443"
	if allowSelfHostLocalTunnel() {
		t.Fatal("expected allowSelfHostLocalTunnel()=false in production")
	}
	if shouldProbeSelfHostTunnelForURL(remoteBase) {
		t.Fatal("expected remote cloud URL not to probe local tunnel in production")
	}
	if got := resolveSelfHostRootForModel(remoteBase, "qwen-image-2.1-turbo"); got != remoteBase {
		t.Fatalf("expected remote base unchanged in production, got %q", got)
	}
	if !shouldProbeSelfHostTunnelForURL("http://127.0.0.1:6006") {
		t.Fatal("expected explicit loopback base to remain tunnel-probeable")
	}

	t.Setenv("BEIKE_SELFHOST_LOCAL_TUNNEL", "1")
	if !allowSelfHostLocalTunnel() {
		t.Fatal("expected BEIKE_SELFHOST_LOCAL_TUNNEL=1 to re-enable local tunnel fallback")
	}
	if !shouldProbeSelfHostTunnelForURL(remoteBase) {
		t.Fatal("expected remote URL tunnel probe enabled when BEIKE_SELFHOST_LOCAL_TUNNEL=1")
	}
}
