package server

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDowngradeGridRequestForSafety_PoseCount124(t *testing.T) {
	for _, poseCount := range []int{1, 2, 3, 4} {
		t.Run(fmt.Sprintf("poseCount_%d", poseCount), func(t *testing.T) {
			refs := make([]string, 0, 5+poseCount)
			refs = append(refs, "data:image/jpeg;base64,MV")
			for p := 0; p < poseCount; p++ {
				refs = append(refs, fmt.Sprintf("data:image/png;base64,POSE_%d", p+1))
			}
			for e := 0; e < 4; e++ {
				refs = append(refs, fmt.Sprintf("data:image/jpeg;base64,ENV_%d", e+1))
			}

			envStart := 2 + poseCount
			envEnd := envStart + 3
			var pairDescs []string
			var shortPairs []string
			for p := 0; p < poseCount; p++ {
				qNames := []string{"左上", "右上", "左下", "右下"}
				pairDescs = append(pairDescs, fmt.Sprintf("@图%d→%s格", 2+p, qNames[p]))
				shortPairs = append(shortPairs, fmt.Sprintf("%s(@图%d)", qNames[p], 2+p))
			}
			prompt := fmt.Sprintf(
				"核心商品初中生儿童包（@图1）；%s 为对应格的动作走势与站位软参考（仅参考肢体重心，不画黑线）；@图%d～@图%d 对应四张空镜。\n"+
					"四格均同一位15岁青年，实景对齐 @图%d～@图%d。\n"+
					"其中 %s 柔和参考对应线稿动势，其余格自由生动抓拍，100%%满幅。\n"+
					"1. 左上格：动作 漫步，动作走势柔和参考 @图2（左上参考动势），实景融入 @图%d（左上实景环境）。\n"+
					"4. 右下格：无头局部特写，实景融入 @图%d（右下实景环境）。",
				strings.Join(pairDescs, "、"),
				envStart, envEnd,
				envStart, envEnd,
				strings.Join(shortPairs, "、"),
				envStart,
				envEnd,
			)

			gotPrompt, gotRefs := downgradeGridRequestForSafety(prompt, refs)
			if len(gotRefs) != 5 {
				t.Fatalf("expected 5 refs after safety downgrade, got %d (%v)", len(gotRefs), gotRefs)
			}
			if gotRefs[0] != "data:image/jpeg;base64,MV" {
				t.Fatalf("unexpected ref[0]=%q", gotRefs[0])
			}
			for e := 0; e < 4; e++ {
				want := fmt.Sprintf("data:image/jpeg;base64,ENV_%d", e+1)
				if gotRefs[1+e] != want {
					t.Fatalf("ref[%d]=%q want %q", 1+e, gotRefs[1+e], want)
				}
			}

			for _, forbidden := range []string{
				"初中生",
				"儿童",
				"无头局部",
				"动作走势与站位软参考",
				"柔和参考对应线稿动势",
				"动作走势柔和参考 @图",
				"@图6",
				"@图7",
				"@图8",
				"@图9",
				"左上格：动作 漫步，动作走势柔和参考 @图2",
			} {
				if strings.Contains(gotPrompt, forbidden) {
					t.Fatalf("prompt should not contain %q, got:\n%s", forbidden, gotPrompt)
				}
			}
			for _, required := range []string{
				"@图2～@图5",
				"实景融入 @图2（左上实景环境）",
				"实景融入 @图5（右下实景环境）",
				"【合规安全自愈重拍】",
			} {
				if !strings.Contains(gotPrompt, required) {
					t.Fatalf("prompt missing %q, got:\n%s", required, gotPrompt)
				}
			}
		})
	}
}

func TestIsAiContentSafetyError(t *testing.T) {
	cases := []struct {
		msg  string
		want bool
	}{
		{"request rejected by content safety policy", true},
		{"内容安全审核未通过", true},
		{"nsfw detected", true},
		{"[Comfly] Invalid token", false},
		{"context deadline exceeded (120s timeout)", false},
	}
	for _, tc := range cases {
		if got := isAiContentSafetyError(fmt.Errorf("%s", tc.msg)); got != tc.want {
			t.Fatalf("msg=%q got=%v want=%v", tc.msg, got, tc.want)
		}
	}
}

func TestServeLocalJdImageWithMemThumb_ZeroDiskCache(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "sample.png")
	im := image.NewRGBA(image.Rect(0, 0, 960, 1280))
	for y := 0; y < 1280; y += 8 {
		for x := 0; x < 960; x += 8 {
			im.Set(x, y, color.RGBA{R: 120, G: 160, B: 200, A: 255})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, im); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	st, err := os.Stat(imgPath)
	if err != nil {
		t.Fatal(err)
	}

	req1 := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/visual-assets/files/env_sheet/sample.png?thumb=1", nil)
	rec1 := httptest.NewRecorder()
	serveLocalJdImageWithMemThumb(rec1, req1, imgPath, st, true, "")
	if rec1.Code != http.StatusOK {
		t.Fatalf("first thumb status=%d", rec1.Code)
	}
	if ct := rec1.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("unexpected Content-Type=%q", ct)
	}
	if cc := rec1.Header().Get("Cache-Control"); !strings.Contains(cc, "max-age=604800") {
		t.Fatalf("unexpected Cache-Control=%q", cc)
	}
	if xc := rec1.Header().Get("X-Thumb-Cache"); xc != "MISS" {
		t.Fatalf("first X-Thumb-Cache=%q want MISS", xc)
	}
	etag := rec1.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected non-empty ETag")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/visual-assets/files/env_sheet/sample.png?thumb=1", nil)
	rec2 := httptest.NewRecorder()
	serveLocalJdImageWithMemThumb(rec2, req2, imgPath, st, true, "")
	if rec2.Code != http.StatusOK || rec2.Header().Get("X-Thumb-Cache") != "HIT" {
		t.Fatalf("second thumb status=%d cache=%q", rec2.Code, rec2.Header().Get("X-Thumb-Cache"))
	}

	req3 := httptest.NewRequest(http.MethodGet, "/api/jd/graphic/visual-assets/files/env_sheet/sample.png?thumb=1", nil)
	req3.Header.Set("If-None-Match", etag)
	rec3 := httptest.NewRecorder()
	serveLocalJdImageWithMemThumb(rec3, req3, imgPath, st, true, "")
	if rec3.Code != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", rec3.Code)
	}

	if _, sErr := os.Stat(filepath.Join(tmpDir, "jd_proxy_cache")); !os.IsNotExist(sErr) {
		t.Fatalf("jd_proxy_cache disk dir must not exist")
	}
}
