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
