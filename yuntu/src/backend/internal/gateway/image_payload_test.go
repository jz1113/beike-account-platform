package gateway

import (
	"bytes"
	"io"
	"mime/multipart"
	"testing"
)

func TestGptImageSizeStaysInsidePixelBudget(t *testing.T) {
	model, size, quality := normalizeGptImageRequest("gpt-image-2", "3072x3072", "high")
	if model != "gpt-image-2" || size != "2880x2880" || quality != "high" {
		t.Fatalf("budget %s %s %s", model, size, quality)
	}
	model, size, quality = normalizeGptImageRequest("gpt-image-2-4k", "3072x3072", "high")
	if model != "gpt-image-2-4k" || size != "2880x2880" || quality != "" {
		t.Fatalf("suffix %s %s %q", model, size, quality)
	}
	adapted := buildImagePayloadWithAspect("gpt-image-2", "一只猫", "3072x3072", "", "high", "", nil)
	if adapted.payload["size"] != "2880x2880" || adapted.payload["quality"] != "high" {
		t.Fatalf("payload %#v", adapted.payload)
	}
	if _, ok := buildImagePayloadWithAspect("gpt-image-2-4k", "一只猫", "3072x3072", "", "high", "high", nil).payload["quality"]; ok {
		t.Fatal("4k suffix must omit quality")
	}
	chosen := buildImagePayloadWithAspect("gpt-image-2", "一只猫", "1024x1024", "", "low", "high", nil)
	if chosen.payload["quality"] != "high" || chosen.payload["size"] != "1024x1024" {
		t.Fatalf("imageQuality %#v", chosen.payload)
	}
	for _, model := range []string{"doubao-seedream-4-0-250828", "nano-banana-pro", "qwen-image-max"} {
		payload := buildImagePayloadWithAspect(model, "一只猫", "1024x1024", "", "high", "high", nil).payload
		if _, ok := payload["quality"]; ok {
			t.Fatalf("%s sent quality %#v", model, payload)
		}
	}
}

func TestRetiredImageRatiosUseDefaultDimensions(t *testing.T) {
	for _, ratio := range []string{"1:2", "2:1", "9:21"} {
		adapted := buildImagePayloadWithAspect("gpt-image-2", "画一只猫", ratio, ratio, "medium", "", nil)
		if adapted.payload["size"] != "1536x2048" {
			t.Fatalf("%s used %v", ratio, adapted.payload["size"])
		}
	}
}

func TestGptImageMultipleRefsUsesImageArrayField(t *testing.T) {
	multiple, contentType, err := buildImageEditBody(t.Context(), map[string]any{
		"model": "gpt-image-2", "prompt": "细节", "size": "1024x1024", "quality": "high",
		"image": []string{"data:image/png;base64," + tinyPNG, "data:image/png;base64," + tinyPNG},
	}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(multiple)
	if err != nil {
		t.Fatal(err)
	}
	multiForm, err := multipart.NewReader(bytes.NewReader(raw), boundaryOf(contentType)).ReadForm(8 << 20)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := multiForm.File["image"]; ok || len(multiForm.File["image[]"]) != 2 {
		t.Fatalf("gpt-image multiple files %#v", multiForm.File)
	}
	if NormalizeImageRef("//cdn.example.com/hoodie.jpg") != "https://cdn.example.com/hoodie.jpg" {
		t.Fatal("protocol-relative reference was not normalized")
	}
}

func TestGptImageQualitiesAndGeminiSpecs(t *testing.T) {
	flare := buildImagePayloadWithAspect("gpt-image-2.5-flare", "一只猫", "4:5", "", "max", "max", nil)
	if flare.payload["quality"] != "max" || flare.payload["size"] != "2560x3200" {
		t.Fatalf("flare max: %#v", flare.payload)
	}
	sunburst := buildImagePayloadWithAspect("gpt-image-2.5-sunburst", "一只猫", "4096x3072", "", "xhigh", "xhigh", nil)
	if sunburst.payload["quality"] != "xhigh" || sunburst.payload["size"] != "3312x2480" {
		t.Fatalf("sunburst xhigh: %#v", sunburst.payload)
	}
	v26 := buildImagePayloadWithAspect("gpt-image-2.6-flare", "一只猫", "1024x1024", "", "low", "max", nil)
	if v26.payload["quality"] != "max" {
		t.Fatalf("2.6 flare max: %#v", v26.payload)
	}
	legacy := buildImagePayloadWithAspect("gpt-image-1.5", "一只猫", "2448x3264", "", "high", "medium", nil)
	if legacy.payload["size"] != "1024x1536" || legacy.payload["quality"] != "medium" {
		t.Fatalf("1.5 standard sizes: %#v", legacy.payload)
	}
	if automatic := buildImagePayloadWithAspect("gpt-image-1.5", "一只猫", "auto", "", "high", "medium", nil); automatic.payload["size"] != "auto" {
		t.Fatalf("1.5 auto size: %#v", automatic.payload)
	}
	gpt2 := buildImagePayloadWithAspect("gpt-image-2", "一只猫", "5:4", "", "high", "max", nil)
	if gpt2.payload["quality"] != "high" || gpt2.payload["size"] != "3200x2560" {
		t.Fatalf("gpt2 clamp max->high: %#v", gpt2.payload)
	}
	banana := buildImagePayloadWithAspect("gemini-nano-banana-2.1", "一只猫", "4K", "1:4", "high", "high", nil)
	if banana.payload["aspect_ratio"] != "1:4" || banana.payload["image_size"] != "4K" || banana.Size != "2048x8192" {
		t.Fatalf("banana 2.1: %#v size=%s", banana.payload, banana.Size)
	}
	lite := buildImagePayloadWithAspect("gemini-3.1-flash-lite-image", "一只猫", "4K", "3:4", "high", "high", nil)
	if lite.payload["image_size"] != "1K" || lite.Size != "896x1200" {
		t.Fatalf("lite 1K lock: %#v size=%s", lite.payload, lite.Size)
	}
	if resolveGeminiImageThinkingLevel("gemini-nano-banana-2.1", "max") != "high" || resolveGeminiImageThinkingLevel("gemini-3.1-flash-image", "low") != "minimal" {
		t.Fatal("gemini image thinking level mismatch")
	}
}

func TestFalQwenImage3AcceptsPresetSizesAndRejectsInvalid(t *testing.T) {
	for _, tc := range []struct {
		name         string
		size         string
		aspectRatio  string
		imageQuality string
		wantOK       bool
	}{
		{"explicit pixels", "1536x2048", "", "", true},
		{"1K preset", "1K", "", "", true},
		{"2K preset", "2K", "3:4", "", true},
		{"ratio with quality", "3:4", "", "high", true},
		{"invalid text", "invalid-size", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h, ok := falQwenImagePixelSize("qwen-image-3", tc.size, tc.aspectRatio, tc.imageQuality, "")
			if ok != tc.wantOK {
				t.Fatalf("got ok=%v (%dx%d), want %v", ok, w, h, tc.wantOK)
			}
			if ok && (int64(w)*int64(h) < 262144 || int64(w)*int64(h) > 4194304) {
				t.Fatalf("out of pixel bounds: %dx%d", w, h)
			}
		})
	}
}
