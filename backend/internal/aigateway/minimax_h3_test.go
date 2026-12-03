package aigateway

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"meituan-novel-backend/internal/model"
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
	if w != 896 || h != 1152 || area == nil || *area != 1048576 {
		t.Fatalf("unexpected 1K 3:4 dims: %dx%d area=%v", w, h, area)
	}
	w2, h2, area2 := ResolveMiniMaxH3Dimensions("16:9", "2K", "", nil)
	if w2 != 2048 || h2 != 1152 || area2 != nil {
		t.Fatalf("unexpected 2K 16:9 dims: %dx%d area=%v", w2, h2, area2)
	}
	w3, h3, _ := ResolveMiniMaxH3Dimensions("1:1", "2K", "1530x1020", nil)
	if w3%64 != 0 || h3%64 != 0 || w3 != 1536 || h3 != 1024 {
		t.Fatalf("expected 64-aligned custom size 1536x1024, got %dx%d", w3, h3)
	}
	w4, h4, _ := ResolveMiniMaxH3Dimensions("3:4", "4K", "", nil)
	if w4 != 2400 || h4 != 3200 {
		t.Fatalf("unexpected 4K 3:4 dims: %dx%d, want 2400x3200", w4, h4)
	}
	w4sq, h4sq, _ := ResolveMiniMaxH3Dimensions("1:1", "4K", "", nil)
	if w4sq != 2880 || h4sq != 2880 {
		t.Fatalf("unexpected 4K 1:1 dims: %dx%d, want 2880x2880", w4sq, h4sq)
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
		Model:       "minimax-h3-image",
		Prompt:      "把 @图片1 中的人物替换成 @图片2 的角色",
		Refs:        []string{task1.ResultURLs[0], task2.ResultURLs[0]},
		AspectRatio: "16:9",
		Resolution:  "2K",
		Lora:        "character_swap",
		SiteID:      siteID,
		DisablePE:   true,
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
	loras, err := FetchMiniMaxH3Loras(context.Background(), base, "")
	if err != nil {
		t.Fatalf("live FetchMiniMaxH3Loras failed: %v", err)
	}
	t.Logf("live probe ok: %s | loras=%d", msg, len(loras.Loras))
}
