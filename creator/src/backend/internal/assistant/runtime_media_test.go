package assistant

import (
	"beike.local/cloud/src/backend/internal/gateway"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/system"
)

func TestTurnSendsSelectedHistoryImageAndEarlierVideoToProvider(t *testing.T) {
	cfg := deliveryConfig(t)
	dir := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", dir)
	const prefix = "/storage/local/assistant-attachments/"
	var encodedImage bytes.Buffer
	if err := jpeg.Encode(&encodedImage, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	imageBytes := encodedImage.Bytes()
	first := append([]byte{0x1a, 0x45, 0xdf, 0xa3}, []byte("first video fixture")...)
	second := append([]byte{0x1a, 0x45, 0xdf, 0xa3}, []byte("second video fixture")...)
	for name, content := range map[string][]byte{"old.jpg": imageBytes, "first.webm": first, "second.webm": second} {
		path := filepath.Join(dir, "local", "assistant-attachments", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	requests := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		encoded, _ := json.Marshal(body)
		for _, content := range [][]byte{imageBytes, first} {
			if !strings.Contains(string(encoded), base64.StdEncoding.EncodeToString(content)) {
				t.Error("selected media missing from provider request")
			}
		}
		if strings.Contains(string(encoded), base64.StdEncoding.EncodeToString(second)) || body["tools"] == nil {
			t.Error("later unselected video reached the provider or workspace tools were disabled")
		}
		if !strings.Contains(string(encoded), "以下图片对应 @附件1") || !strings.Contains(string(encoded), "只按选定技能整理分镜") {
			t.Error("the image label or selected skill instructions did not reach the provider")
		}
		if !strings.Contains(r.URL.Path, "/models/gemini-3.8-flash:") || r.Header.Get("x-goog-api-key") != "fixture-route-key" {
			t.Error("request did not use the selected model route")
		}
		select {
		case requests <- struct{}{}:
		default:
			t.Error("unexpected additional model request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"已读取指定素材\"}]},\"finishReason\":\"STOP\"}]}\n\n")
	}))
	defer upstream.Close()
	testCtx := gateway.WithModelHTTP(t.Context(), upstream.Client())
	payload := map[string]any{
		"turnId": "media-route-turn", "threadId": "media-route-thread", "model": "gemini-3.8-flash", "textProtocol": "gemini",
		"customBaseUrl": upstream.URL, "customApiKey": "fixture-route-key", "enableAgentTools": true,
		"strictImageAttachments": true, "skillId": "beike-cinematic-storyboard", "systemPrompt": "只按选定技能整理分镜",
		"messages": []map[string]any{
			{"role": "user", "content": "已上传第一段视频和参考图"},
			{"role": "assistant", "content": "已分析第一段"},
			{"role": "user", "content": "已上传第二段视频"},
			{"role": "assistant", "content": "已分析第二段"},
			{"role": "user", "content": "把参考图和第一段视频进行对比并保存到资产库", "attachments": []map[string]any{
				{"type": "image", "url": prefix + "old.jpg", "mentionName": "附件1"},
				{"type": "video", "url": prefix + "first.webm"},
			}},
		},
	}
	start := func() *httptest.ResponseRecorder {
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		StartTurn(cfg).ServeHTTP(response, httptest.NewRequestWithContext(testCtx, http.MethodPost, "/api/assistant/turn/start", bytes.NewReader(body)))
		return response
	}
	response := start()
	if len(requests) != 1 || response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "已读取指定素材") {
		t.Fatalf("expected one successful request to the selected route: %d %s", response.Code, response.Body.String())
	}
	<-requests
	payload["turnId"] = "missing-media-turn"
	payload["messages"] = []map[string]any{{"role": "user", "content": "读取附件", "attachments": []map[string]any{
		{"type": "image", "url": prefix + "missing.jpg", "mentionName": "附件1"},
	}}}
	response = start()
	if len(requests) != 0 || !strings.Contains(response.Body.String(), "无法读取") {
		t.Fatalf("expected unreadable attachments to be rejected before calling the provider: %d %s", len(requests), response.Body.String())
	}
}

func TestVideoStoryboardCoversFullDurationAndKeepsFrames(t *testing.T) {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	binary, ok := system.FFmpegBinary(root)
	if !ok {
		t.Skip("ffmpeg unavailable")
	}
	dir := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", dir)
	path := filepath.Join(dir, "local", "assistant-attachments", "source.mp4")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-y", "-f", "lavfi", "-i", "color=c=red:s=64x48:d=2:r=10", "-f", "lavfi", "-i", "color=c=blue:s=64x48:d=2:r=10", "-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]", "-map", "[v]", "-c:v", "mpeg4", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create video: %v %s", err, output)
	}
	box := &toolBox{ctx: context.Background(), cfg: config.Config{Root: root}, workspace: "local"}
	var result struct {
		Success bool      `json:"success"`
		URLs    []string  `json:"frameUrls"`
		Images  []string  `json:"_visualImages"`
		Times   []float64 `json:"sampleTimes"`
	}
	output := box.extractStoryboard(map[string]any{"video_url": "/storage/local/assistant-attachments/source.mp4", "sample_count": 4})
	if err := json.Unmarshal([]byte(output), &result); err != nil || !result.Success || len(result.Images) != 4 || len(result.Times) != 4 || result.Times[3] < 3 {
		t.Fatalf("storyboard: %v %s", err, output)
	}
	for i, data := range []string{result.Images[0], result.Images[3]} {
		raw, err := base64.StdEncoding.DecodeString(strings.SplitN(data, ",", 2)[1])
		if err != nil {
			t.Fatal(err)
		}
		frame, err := jpeg.Decode(strings.NewReader(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		r, _, b, _ := frame.At(20, 20).RGBA()
		if (i == 0 && r <= b) || (i == 1 && b <= r) {
			t.Fatalf("sample %d did not cover expected red/blue scene: %d %d", i, r, b)
		}
	}
	if follow := visualFollowup(output); follow == nil {
		t.Fatal("extracted frames must be sent to the model as images")
	}
	t.Run("non-video protocol receives prepared frames in its first request", func(t *testing.T) {
		payload := map[string]json.RawMessage{"messages": json.RawMessage(`[{"role":"user","content":"分析视频","attachments":[{"type":"video","url":"/storage/local/assistant-attachments/source.mp4"}]}]`)}
		messages := []map[string]any{{"role": "user", "content": "分析视频"}}
		hasVideo, err := prepareVideoInput(context.Background(), config.Config{Root: root}, "local", "gpt-6.1-sol", gatewayCreds{protocol: "openai"}, payload, messages)
		if err != nil || !hasVideo {
			t.Fatalf("prepare direct vision: %v", err)
		}
		parts, _ := messages[0]["content"].([]any)
		images := 0
		for _, part := range parts {
			p, _ := part.(map[string]any)
			if p["type"] == "image_url" {
				images++
			}
			if p["type"] == "video_url" {
				t.Fatal("a non-video protocol must receive images")
			}
		}
		if images != 24 {
			t.Fatalf("expected full-video image context, got %d images", images)
		}
	})
	t.Run("Gemini receives actual frames after the signed tool call", func(t *testing.T) {
		calls := 0
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.Header().Set("Content-Type", "text/event-stream")
			if calls == 1 {
				fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"functionCall\":{\"name\":\"extract_video_storyboard\",\"args\":{\"video_url\":\"/storage/local/assistant-attachments/source.mp4\"}},\"thoughtSignature\":\"video-signature\"}]},\"finishReason\":\"STOP\"}]}\n\n")
				return
			}
			encoded, _ := json.Marshal(body)
			if strings.Count(string(encoded), `"inlineData"`) != 4 || !strings.Contains(string(encoded), "video-signature") || !strings.Contains(string(encoded), "sampleTimes") {
				t.Error("Gemini lost frame images, sampling times or tool signature")
			}
			fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"先红色场景，再蓝色场景。\"}]},\"finishReason\":\"STOP\"}]}\n\n")
		}))
		defer upstream.Close()
		testCtx := gateway.WithModelHTTP(t.Context(), upstream.Client())
		loop := testLoop(testCtx, upstream.URL, func(map[string]any) {})
		loop.models = []string{"gemini-3.8-flash"}
		loop.creds.protocol = "gemini"
		loop.results = &resultStore{}
		first, err := loop.complete(false, true)
		if err != nil || len(first.toolCalls) != 1 {
			t.Fatalf("video tool request: %v", err)
		}
		loop.pushToolMessage(first)
		loop.recordTool(first.toolCalls[0], output)
		loop.flushToolNotes()
		last, err := loop.complete(true, false)
		if err != nil || calls != 2 || last.content != "先红色场景，再蓝色场景。" {
			t.Fatalf("video reply: %v requests=%d content=%s", err, calls, last.content)
		}
	})
	var next map[string]any
	_ = json.Unmarshal([]byte(box.extractDetailedFrames(map[string]any{"video_url": "/storage/local/assistant-attachments/source.mp4", "start_time": 2, "end_time": 4, "frame_count": 2})), &next)
	urls, _ := next["frameUrls"].([]any)
	if next["success"] != true || len(urls) != 2 || urls[0] == result.URLs[0] {
		t.Fatalf("extraction must preserve previous frames: %#v", next)
	}
	bad := box.extractDetailedFrames(map[string]any{"video_url": "/storage/local/assistant-attachments/source.mp4", "start_time": 10, "end_time": 11})
	if !strings.Contains(bad, `"success":false`) {
		t.Fatalf("out-of-range extraction: %s", bad)
	}
}

func TestVideoAndSelectedSameNameDocumentsReachTheProvider(t *testing.T) {
	cfg := deliveryConfig(t)
	dir := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", dir)
	video := append([]byte{0x1a, 0x45, 0xdf, 0xa3}, []byte("selected video")...)
	path := filepath.Join(dir, "local", "assistant-attachments", "selected.webm")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, video, 0600); err != nil {
		t.Fatal(err)
	}
	calls := make(chan string, 3)
	var rounds atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request bytes.Buffer
		if _, err := request.ReadFrom(r.Body); err != nil {
			t.Error(err)
			return
		}
		select {
		case calls <- request.String():
		default:
			t.Error("unexpected extra model request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if rounds.Add(1) == 1 {
			fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"functionCall\":{\"name\":\"read_attached_document\",\"args\":{\"document_name\":\"文档2\"}}}]},\"finishReason\":\"STOP\"}]}\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"已读取第二份\"}]},\"finishReason\":\"STOP\"}]}\n\n")
	}))
	defer upstream.Close()
	testCtx := gateway.WithModelHTTP(t.Context(), upstream.Client())
	payload := map[string]any{
		"turnId": "video-document-selection", "threadId": "video-document-thread", "model": "gemini-3.8-flash", "textProtocol": "gemini",
		"customBaseUrl": upstream.URL, "customApiKey": "fixture-key", "enableAgentTools": false,
		"messages": []map[string]any{{"role": "user", "content": "对比两份同名文档和视频", "attachments": []map[string]any{
			{"type": "document", "name": "brief.pdf", "extractedText": "FIRST_SELECTED_DOCUMENT"},
			{"type": "document", "name": "brief.pdf", "extractedText": "SECOND_SELECTED_DOCUMENT"},
			{"type": "video", "url": "/storage/local/assistant-attachments/selected.webm"},
		}}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	StartTurn(cfg).ServeHTTP(response, httptest.NewRequestWithContext(testCtx, http.MethodPost, "/api/assistant/turn/start", bytes.NewReader(body)))
	if len(calls) != 2 || !strings.Contains(response.Body.String(), "已读取第二份") {
		t.Fatalf("expected one tool request and one final model request, got %d: %s", len(calls), response.Body.String())
	}
	initial, followup := <-calls, <-calls
	if !strings.Contains(initial, base64.StdEncoding.EncodeToString(video)) || !strings.Contains(initial, "文档2") ||
		!strings.Contains(initial, "read_attached_document") || strings.Contains(initial, "trigger_generate") ||
		!strings.Contains(followup, "SECOND_SELECTED_DOCUMENT") || strings.Contains(followup, "FIRST_SELECTED_DOCUMENT") {
		t.Fatal("the model did not receive the selected video and second document with a document-only tool")
	}
}
