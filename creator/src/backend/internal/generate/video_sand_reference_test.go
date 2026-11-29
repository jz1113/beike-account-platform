package generate

import (
	"fmt"
	"image/color"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/system"
)

func TestSandLocalReferenceDurationsBeforeUpload(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", root)
	writeViduReferencePNG(t, root, "local/first.png", color.RGBA{A: 255})
	project := audioTestProjectRoot(t)
	ffmpeg, ok := system.FFmpegBinary(project)
	if !ok {
		t.Fatal("FFmpeg is required for local video references")
	}
	video := func(seconds int) string { return fmt.Sprintf("/storage/local/%ds.mp4", seconds) }
	audio := func(seconds int) string { return fmt.Sprintf("/storage/local/%ds.wav", seconds) }
	for _, seconds := range []int{1, 2, 15, 20, 30, 31} {
		name := fmt.Sprintf("%ds.mp4", seconds)
		cmd := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-f", "lavfi", "-i", "color=size=32x32:rate=1",
			"-t", strconv.Itoa(seconds), "-c:v", "libx264", "-threads", "1", filepath.Join(root, "local", name))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("write video fixture: %v: %s", err, output)
		}
		writeReferenceWav(t, root, fmt.Sprintf("local/%ds.wav", seconds), seconds)
	}
	for _, tc := range []struct {
		name          string
		videos, audio []string
		failure       string
	}{
		{"video too short", []string{video(1)}, nil, "参考视频 1 的时长"},
		{"video too long", []string{video(31)}, nil, "参考视频 1 的时长"},
		{"audio too short", []string{video(2)}, []string{audio(1)}, "参考音频 1 的时长"},
		{"audio too long", nil, []string{audio(31)}, "参考音频 1 的时长"},
		{"repeated video exceeds total", []string{video(20), "http://localhost" + video(20)}, nil, "参考视频总时长"},
		{"repeated audio exceeds total", nil, []string{audio(20), audio(20)}, "参考音频总时长"},
		{"separate totals at upper boundary", []string{video(15), video(15)}, []string{audio(30)}, ""},
		{"video upper and audio lower boundary", []string{video(30)}, []string{audio(2)}, ""},
		{"external references with local minimum", []string{"https://cdn.example/clip.mp4", video(2)}, []string{"asset://42", audio(2)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uploads, submissions := 0, 0
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				var reply string
				switch r.Method + " " + r.URL.String() {
				case "POST https://api.sand.ai/v1/assets":
					uploads++
					reply = fmt.Sprintf("{\"id\":%d}", uploads)
				case "POST https://api.sand.ai/v2/generations":
					submissions++
					reply = `{"id":"100"}`
				default:
					t.Fatalf("unexpected upstream request %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply))}, nil
			})
			cfg := videoSubmissionTestConfig(t)
			cfg.Root = project
			handler := modelTestHandler(Video(cfg), &http.Client{Transport: transport})
			values := map[string]any{"model": "magi-2", "prompt": "测试参考素材", "ref_mode": "omni", "duration": 5, "aspect_ratio": "16:9", "images": []string{"/storage/local/first.png"}}
			if len(tc.videos) > 0 {
				values["videos"] = tc.videos
			}
			if len(tc.audio) > 0 {
				values["audios"] = tc.audio
			}
			response := sandRequest(t, handler, gateway.SandAIBaseURL, values, "")
			if tc.failure != "" {
				if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), tc.failure) || uploads != 0 || submissions != 0 {
					t.Fatalf("expected preflight rejection, got HTTP %d, %d uploads, %d submissions: %s", response.Code, uploads, submissions, response.Body)
				}
				return
			}
			wantUploads := 1
			for _, refs := range [][]string{tc.videos, tc.audio} {
				for _, ref := range refs {
					if strings.HasPrefix(ref, "/storage/") {
						wantUploads++
					}
				}
			}
			if response.Code != http.StatusOK || submissions != 1 || uploads != wantUploads {
				t.Fatalf("expected accepted references, got HTTP %d, %d uploads, %d submissions: %s", response.Code, uploads, submissions, response.Body)
			}
		})
	}
}
