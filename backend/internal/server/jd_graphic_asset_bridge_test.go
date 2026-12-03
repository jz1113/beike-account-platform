package server

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"meituan-novel-backend/internal/model"
)

func encodeSolidTestPNG(t *testing.T, w, h int, fg color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// 外圈留大量纯白底模拟 16:9 白底多视图
			if x > w/4 && x < w*3/4 && y > h/4 && y < h*3/4 {
				img.Set(x, y, fg)
			} else {
				img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png failed: %v", err)
	}
	return buf.Bytes()
}

func TestJdAssetBridgeRoutingAndColorSampling(t *testing.T) {
	headlamp := model.JdSkuPoolItem{
		ID:      1,
		SkuID:   "100085130578",
		SkuName: "探路蜂头灯挥手感应强光头戴式长续航钓鱼夜钓灯",
		CatL1:   "运动户外",
		CatL2:   "户外装备/旅行用品",
		CatL3:   "户外照明",
	}
	if !isJdObjectSku(headlamp) {
		t.Fatalf("expected headlamp SKU to take object route")
	}

	jacket := model.JdSkuPoolItem{
		ID:      2,
		SkuID:   "100099999999",
		SkuName: "男款三合一防水透气冲锋衣",
		CatL1:   "运动户外",
		CatL2:   "户外服饰",
		CatL3:   "冲锋衣裤",
	}
	if isJdObjectSku(jacket) {
		t.Fatalf("expected jacket SKU to take wearable route")
	}

	// 验证采样忽略白底，正确命中深暗色系
	darkMV := encodeSolidTestPNG(t, 160, 90, color.RGBA{R: 32, G: 36, B: 42, A: 255})
	hexDark, bucketDark := sampleJdMultiviewPrimaryColor(darkMV)
	if bucketDark != "dark_tone" || hexDark != "#20242A" {
		t.Fatalf("unexpected dark color sampling: hex=%s bucket=%s", hexDark, bucketDark)
	}

	// 验证构建多模态输入：器物绝对不包含人体线稿，服饰含线稿且严格遵守缺背不选背影
	srv := &Server{}
	mvNoBack := model.JdSkuMultiview{
		Status:  "ready",
		HasBack: false,
		Summary: "黑灰轻量外壳，正面感应开关",
	}
	objInput := srv.BuildJdMultimodalFourGridInput(headlamp, mvNoBack, darkMV, "data:image/png;base64,AAAA", 1)
	if !strings.HasPrefix(objInput.RouteMode, "object-") {
		t.Fatalf("unexpected object route mode: %s", objInput.RouteMode)
	}
	if len(objInput.Refs) > 2 {
		t.Fatalf("object route must not attach pose wireframe ref, got %d refs", len(objInput.Refs))
	}
	if !strings.Contains(objInput.Prompt, "器物路由") {
		t.Fatalf("expected object prompt clause, got: %s", objInput.Prompt)
	}

	wearInput := srv.BuildJdMultimodalFourGridInput(jacket, mvNoBack, darkMV, "data:image/png;base64,BBBB", 1)
	if wearInput.RouteMode == "wearable-3ref" {
		if len(wearInput.Refs) != 3 {
			t.Fatalf("wearable-3ref should attach 3 refs, got %d", len(wearInput.Refs))
		}
		if !strings.Contains(wearInput.Prompt, "缺背视角锁定") {
			t.Fatalf("wearable prompt missing has_back=false lock")
		}
	}
}
