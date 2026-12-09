package gateway

import (
	"testing"
)

func TestGeminiNanoBanana21OpenAICompatiblePayload(t *testing.T) {
	// Simulates the exact scenario where client sends 1152x1536 or 3072x4096 with quality=high (4K)
	adapted := buildImagePayloadWithAspect("gemini-nano-banana-2.1", "竖幅中华美食海报", "1152x1536", "3:4", "high", "", nil)
	if adapted.Family != "gemini-nano" {
		t.Fatalf("expected gemini-nano family, got %s", adapted.Family)
	}
	if _, hasSize := adapted.payload["size"]; hasSize {
		t.Fatalf("gemini-nano payload must omit size, got %#v", adapted.payload)
	}
	if _, hasN := adapted.payload["n"]; hasN {
		t.Fatalf("gemini-nano payload must omit n, got %#v", adapted.payload)
	}
	if _, hasQuality := adapted.payload["quality"]; hasQuality {
		t.Fatalf("gemini-nano payload must omit quality, got %#v", adapted.payload)
	}
	if adapted.payload["aspect_ratio"] != "3:4" || adapted.payload["aspectRatio"] != "3:4" {
		t.Fatalf("expected aspect_ratio=3:4, got %#v", adapted.payload)
	}
	if adapted.payload["image_size"] != "4K" || adapted.payload["imageSize"] != "4K" {
		t.Fatalf("expected image_size=4K, got %#v", adapted.payload)
	}
	if adapted.payload["response_format"] != "url" {
		t.Fatalf("expected response_format=url, got %#v", adapted.payload)
	}
	if adapted.Size != "3584x4800" {
		t.Fatalf("expected official 4K 3:4 size 3584x4800, got %s", adapted.Size)
	}
}

func TestGeminiNanoBananaExtendedAndAutoAspectRatios(t *testing.T) {
	// Nano Banana 2.1 supports all 14 official aspect ratios including 1:4, 4:1, 1:8, 8:1
	for _, ratio := range []string{"1:1", "1:4", "1:8", "2:3", "3:2", "3:4", "4:1", "4:3", "4:5", "5:4", "8:1", "9:16", "16:9", "21:9"} {
		adapted := buildImagePayloadWithAspect("gemini-nano-banana-2.1", "测试", ratio, ratio, "medium", "", nil)
		if adapted.payload["aspect_ratio"] != ratio {
			t.Fatalf("expected %s for gemini-nano-banana-2.1, got %v", ratio, adapted.payload["aspect_ratio"])
		}
		if adapted.payload["image_size"] != "2K" {
			t.Fatalf("expected 2K for medium quality, got %v", adapted.payload["image_size"])
		}
	}

	// Auto / default / smart omits aspect_ratio so Gemini matches reference image or defaults to 1:1
	for _, autoToken := range []string{"auto", "default", "smart"} {
		adapted := buildImagePayloadWithAspect("gemini-nano-banana-2.1", "测试", autoToken, autoToken, "low", "", nil)
		if _, exists := adapted.payload["aspect_ratio"]; exists {
			t.Fatalf("auto token %q must omit aspect_ratio, got %#v", autoToken, adapted.payload)
		}
		if _, exists := adapted.payload["aspectRatio"]; exists {
			t.Fatalf("auto token %q must omit aspectRatio, got %#v", autoToken, adapted.payload)
		}
		if adapted.payload["image_size"] != "1K" {
			t.Fatalf("expected 1K for low quality, got %v", adapted.payload["image_size"])
		}
	}

	// 10-ratio models (nano-banana-pro, gemini-3.1-flash-lite-image) map extreme ratios to closest supported
	pro := buildImagePayloadWithAspect("nano-banana-pro", "测试", "1:8", "1:8", "high", "", nil)
	if pro.payload["aspect_ratio"] != "9:16" {
		t.Fatalf("expected 1:8 on nano-banana-pro to map to 9:16, got %v", pro.payload["aspect_ratio"])
	}
	if pro.payload["image_size"] != "4K" {
		t.Fatalf("expected 4K on nano-banana-pro, got %v", pro.payload["image_size"])
	}

	// Lite model forces 1K resolution per official doc
	lite := buildImagePayloadWithAspect("gemini-3.1-flash-lite-image", "测试", "16:9", "16:9", "high", "", nil)
	if lite.payload["image_size"] != "1K" || lite.Size != "1376x768" {
		t.Fatalf("expected 1K (1376x768) on gemini-3.1-flash-lite-image, got %v (%s)", lite.payload["image_size"], lite.Size)
	}

	// Legacy 2.5 flash image (nano-banana v1) omits image_size and uses 2.5 resolution table
	legacy := buildImagePayloadWithAspect("nano-banana", "测试", "3:4", "3:4", "high", "", nil)
	if _, exists := legacy.payload["image_size"]; exists {
		t.Fatalf("nano-banana v1 must omit image_size, got %#v", legacy.payload)
	}
	if legacy.Size != "864x1184" {
		t.Fatalf("expected 864x1184 for nano-banana 3:4, got %s", legacy.Size)
	}

	// Nano Banana 3 keeps modern Gemini image_size and all 14 extended aspect ratios
	nb3 := buildImagePayloadWithAspect("gemini-nano-banana-3", "测试", "1:4", "1:4", "high", "", nil)
	if nb3.payload["image_size"] != "4K" || nb3.payload["aspect_ratio"] != "1:4" {
		t.Fatalf("gemini-nano-banana-3 must preserve image_size=4K and aspect_ratio=1:4, got %#v", nb3.payload)
	}
}
