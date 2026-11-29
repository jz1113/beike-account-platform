package generate

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestViduAndGrokPayloadsFollowOfficialAPIs(t *testing.T) {
	first := "https://example.com/a.jpg"
	last := "https://example.com/b.jpg"
	clip := "https://example.com/clip.mp4"
	reference := gateway.BuildVideoPayload("viduq3", "海边", map[string]json.RawMessage{
		"ref_mode": rawJSON(t, "omni"), "images": rawJSON(t, []string{first, last}),
		"aspect_ratio": rawJSON(t, "9:16"), "resolution": rawJSON(t, "1080P"), "duration": rawJSON(t, 5),
		"audio": json.RawMessage(`false`),
	})
	if !strings.Contains(reference.Endpoints[0], "/reference2video") || reference.Payload["image"] != nil || reference.Payload["aspect_ratio"] != "9:16" {
		t.Fatalf("vidu reference: %#v %v", reference.Payload, reference.Endpoints)
	}
	if images, _ := reference.Payload["images"].([]string); len(images) != 2 || images[0] != first || reference.Payload["resolution"] != "1080p" || reference.Payload["audio"] != false {
		t.Fatalf("vidu reference body: %#v", reference.Payload)
	}
	frame := gateway.BuildVideoPayload("viduq3-pro", "海边", map[string]json.RawMessage{
		"ref_mode": rawJSON(t, "first_frame"), "images": rawJSON(t, []string{first}),
		"aspect_ratio": rawJSON(t, "9:16"), "resolution": rawJSON(t, "720P"), "duration": rawJSON(t, 5),
	})
	if !strings.Contains(frame.Endpoints[0], "/img2video") {
		t.Fatalf("vidu frame endpoint: %v", frame.Endpoints)
	}
	if _, ok := frame.Payload["aspect_ratio"]; ok {
		t.Fatalf("img2video includes aspect_ratio: %#v", frame.Payload)
	}
	if images, _ := frame.Payload["images"].([]string); len(images) != 1 || images[0] != first {
		t.Fatalf("vidu frame images: %#v", frame.Payload["images"])
	}
	grok := gateway.BuildVideoPayload("grok-imagine-video-1.5", "海边", map[string]json.RawMessage{
		"ref_mode": rawJSON(t, "omni"), "images": rawJSON(t, []string{first, last}),
		"aspect_ratio": rawJSON(t, "9:16"), "resolution": rawJSON(t, "720P"), "duration": rawJSON(t, 5),
	})
	if !strings.Contains(grok.Endpoints[0], "/xai/v1/videos/generations") || grok.Payload["image"] != nil {
		t.Fatalf("grok reference: %#v %v", grok.Payload, grok.Endpoints)
	}
	edited := gateway.BuildVideoPayload("grok-imagine-video-1.5", "改项链", map[string]json.RawMessage{
		"ref_mode": rawJSON(t, "edit"), "videos": rawJSON(t, []string{clip}),
		"duration": rawJSON(t, 5), "resolution": rawJSON(t, "720P"), "aspect_ratio": rawJSON(t, "16:9"),
	})
	if !strings.Contains(edited.Endpoints[0], "/xai/v1/videos/edits") || edited.Payload["duration"] != nil {
		t.Fatalf("grok edit: %#v %v", edited.Payload, edited.Endpoints)
	}
	extended := gateway.BuildVideoPayload("grok-imagine-video-1.5", "继续走", map[string]json.RawMessage{
		"ref_mode": rawJSON(t, "extend"), "videos": rawJSON(t, []string{clip}),
		"resolution": rawJSON(t, "720P"), "aspect_ratio": rawJSON(t, "16:9"),
	})
	if !strings.Contains(extended.Endpoints[0], "/xai/v1/videos/extensions") || extended.Payload["duration"] != 6 {
		t.Fatalf("grok extend: %#v %v", extended.Payload, extended.Endpoints)
	}
}

func TestWanRouteUsesNativeDashScopePath(t *testing.T) {
	submit, query := gateway.RouteWanEndpoints("https://maas.qianwenaiapi.com/compatible-mode/v1", "")
	if len(submit) != 1 || submit[0] != "https://maas.qianwenaiapi.com/api/v1/services/aigc/video-generation/video-synthesis" || strings.Contains(submit[0], "/qwen/") || strings.Contains(submit[0], "compatible-mode") {
		t.Fatalf("qianwen submit %v", submit)
	}
	if len(query) != 1 || !strings.HasPrefix(query[0], "https://maas.qianwenaiapi.com/api/v1/tasks/") {
		t.Fatalf("qianwen query %v", query)
	}
	protocolSubmit, _ := gateway.RouteWanEndpoints("https://gateway.example", "dashscope")
	if len(protocolSubmit) != 1 || strings.Contains(protocolSubmit[0], "/qwen/") || strings.Contains(protocolSubmit[0], "/wan/") {
		t.Fatalf("protocol submit %v", protocolSubmit)
	}
	gateway, _ := gateway.RouteWanEndpoints("https://gateway.example/v1", "")
	joined := strings.Join(gateway, " ")
	if len(gateway) != 3 || !strings.Contains(gateway[0], "/wan/api/v1/services/aigc/video-generation/video-synthesis") || !strings.Contains(gateway[1], "/qwen/api/v1/") || strings.Contains(joined, "/v1/videos") {
		t.Fatalf("gateway %v", gateway)
	}
}

func TestPrepareWanMediaConvertsStorageImages(t *testing.T) {
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join("local", "wan-ref.png")
	path := filepath.Join(".azhuo_storage", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, png, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(".azhuo_storage") })
	body := gateway.WanOfficialPayload("wan3.0-video", "展示卫衣", "omni", "9:16", "720P", 15, []string{"/storage/" + filepath.ToSlash(rel), "https://cdn.example/front.jpg"}, nil, true, true, false)
	if err := prepareWanMedia(context.Background(), "", body, "local", false, nil); err != nil {
		t.Fatal(err)
	}
	input, _ := body["input"].(map[string]any)
	media, _ := input["media"].([]map[string]string)
	if input["prompt"] != "展示卫衣" || len(media) != 2 || !strings.HasPrefix(media[0]["url"], "data:image/png;base64,") || media[1]["url"] != "https://cdn.example/front.jpg" {
		t.Fatalf("converted %#v", body)
	}
	rejected := gateway.WanOfficialPayload("wan3.0-video", "展示卫衣", "omni", "9:16", "720P", 15, []string{"/uploads/local.jpg"}, nil, true, true, false)
	if err := prepareWanMedia(context.Background(), "", rejected, "local", false, nil); err == nil {
		t.Fatal("relative image was accepted")
	}
}

func TestVideoPayloadRequestsNativeAudio(t *testing.T) {
	withAudio := gateway.BuildVideoPayload("doubao-seedance-2.5", "海边", map[string]json.RawMessage{
		"audio": json.RawMessage(`true`),
	})
	if _, ok := withAudio.Payload["audio"]; ok || withAudio.Payload["generate_audio"] != true {
		t.Fatalf("native audio flags: %#v", withAudio.Payload)
	}
	silent := gateway.BuildVideoPayload("doubao-seedance-2.5", "海边", map[string]json.RawMessage{})
	if _, ok := silent.Payload["generate_audio"]; ok {
		t.Fatalf("audio should stay unset: %#v", silent.Payload)
	}
}

func TestOfficialVideoFamiliesUseTheirRequestBodies(t *testing.T) {
	first := "https://example.com/a.jpg"
	last := "https://example.com/b.jpg"
	wan := gateway.BuildVideoPayload("wan3.0-video", "展示卫衣", map[string]json.RawMessage{
		"ref_mode": rawJSON(t, "omni"), "images": rawJSON(t, []string{first, last}),
		"aspect_ratio": rawJSON(t, "9:16"), "resolution": rawJSON(t, "480P"), "duration": rawJSON(t, 15),
		"audio": json.RawMessage(`true`),
	})
	input, _ := wan.Payload["input"].(map[string]any)
	media, _ := input["media"].([]map[string]string)
	parameters, _ := wan.Payload["parameters"].(map[string]any)
	if wan.Payload["prompt"] != nil || input["prompt"] != "展示卫衣" || len(media) != 2 || media[0]["type"] != "reference_image" || media[0]["url"] != first {
		t.Fatalf("wan input: %#v", wan.Payload)
	}
	if parameters["resolution"] != "480P" || parameters["duration"] != 15 || parameters["audio"] != true || parameters["ratio"] != "9:16" {
		t.Fatalf("wan parameters: %#v", parameters)
	}
	if !strings.Contains(wan.Endpoints[0], "/video-generation/video-synthesis") {
		t.Fatalf("wan endpoint: %v", wan.Endpoints)
	}
	seedance := gateway.BuildVideoPayload("doubao-seedance-2.5", "展示卫衣", map[string]json.RawMessage{
		"ref_mode": rawJSON(t, "omni"), "images": rawJSON(t, []string{first}),
		"aspect_ratio": rawJSON(t, "9:16"), "resolution": rawJSON(t, "480p"), "duration": rawJSON(t, 15),
		"audio": json.RawMessage(`true`),
	})
	content, _ := seedance.Payload["content"].([]map[string]any)
	if seedance.Payload["mode"] != nil || seedance.Payload["images"] != nil || len(content) != 2 || content[1]["role"] != "reference_image" {
		t.Fatalf("seedance content: %#v", seedance.Payload)
	}
	kling := gateway.BuildVideoPayload("kling-video-v3-omni", "展示卫衣", map[string]json.RawMessage{
		"ref_mode": rawJSON(t, "omni"), "images": rawJSON(t, []string{first, last}),
		"resolution": rawJSON(t, "1080P"), "duration": rawJSON(t, 5),
	})
	list, _ := kling.Payload["image_list"].([]map[string]string)
	if kling.Payload["model_name"] != "kling-v3-omni" || kling.Payload["mode"] != "pro" || len(list) != 2 || list[0]["image_url"] != first || kling.Payload["image"] != nil {
		t.Fatalf("kling omni: %#v", kling.Payload)
	}
	if !strings.Contains(kling.Endpoints[0], "/omni-video") {
		t.Fatalf("kling endpoint: %v", kling.Endpoints)
	}
	minimax := gateway.BuildVideoPayload("MiniMax-H3", "展示卫衣", map[string]json.RawMessage{
		"ref_mode": rawJSON(t, "omni"), "images": rawJSON(t, []string{first}),
		"resolution": rawJSON(t, "720P"), "duration": rawJSON(t, 6),
	})
	refs, _ := minimax.Payload["content"].([]map[string]any)
	if minimax.Payload["mode"] != nil || minimax.Payload["resolution"] != "768P" || len(refs) != 2 || refs[1]["role"] != "reference_image" || minimax.Payload["duration"] != 6 {
		t.Fatalf("minimax: %#v", minimax.Payload)
	}
}

func TestVideoBodyMatchesContract(t *testing.T) {
	handler := Video(config.Config{})
	cases := []struct {
		body    string
		message string
	}{
		{`{}`, "Required"},
		{`{"prompt":"  "}`, "视频提示词不能为空"},
		{`{"prompt":"ok","model":""}`, "String must contain at least 1 character(s)"},
		{`{"prompt":"ok","duration":"x"}`, "Expected number, received string"},
		{`{"prompt":"ok","images":[""]}`, "String must contain at least 1 character(s)"},
		{`{"prompt":"ok","fps":0}`, "Number must be greater than 0"},
		{`{"prompt":"ok","seed":1.5}`, "Expected integer, received float"},
	}
	for _, item := range cases {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/generate/video", strings.NewReader(item.body)))
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), item.message) {
			t.Fatalf("body %s status %d response %s", item.body, response.Code, response.Body.String())
		}
	}
}

func TestVideoRejectsUnknownModel(t *testing.T) {
	handler := Video(config.Config{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/generate/video", strings.NewReader(`{"prompt":"海边","model":"   "}`)))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "String must contain at least 1 character(s)") {
		t.Fatalf("model %d %s", response.Code, response.Body.String())
	}
}

func TestVideoInputModeRules(t *testing.T) {
	handler := Video(config.Config{})
	text := httptest.NewRecorder()
	handler.ServeHTTP(text, httptest.NewRequest(http.MethodPost, "/api/generate/video", strings.NewReader(`{"prompt":"海边","model":"veo3.1","ref_mode":"text","images":["https://example.com/a.jpg"]}`)))
	if text.Code != http.StatusBadRequest || !strings.Contains(text.Body.String(), "文生视频不使用参考素材") {
		t.Fatalf("text %d %s", text.Code, text.Body.String())
	}
	vidu := httptest.NewRecorder()
	handler.ServeHTTP(vidu, httptest.NewRequest(http.MethodPost, "/api/generate/video", strings.NewReader(`{"prompt":"海边","model":"viduq3"}`)))
	if vidu.Code != http.StatusBadRequest || !strings.Contains(vidu.Body.String(), "该模型需要参考图片") {
		t.Fatalf("vidu %d %s", vidu.Code, vidu.Body.String())
	}
}

func TestVideoDurationFollowsModel(t *testing.T) {
	handler := Video(config.Config{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/generate/video", strings.NewReader(`{"prompt":"海边","model":"veo3.1","duration":5}`)))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "不支持所选时长") {
		t.Fatalf("duration %d %s", response.Code, response.Body.String())
	}
	ratio := httptest.NewRecorder()
	handler.ServeHTTP(ratio, httptest.NewRequest(http.MethodPost, "/api/generate/video", strings.NewReader(`{"prompt":"海边","model":"veo3.1","duration":8,"aspect_ratio":"1:1"}`)))
	if ratio.Code != http.StatusBadRequest || !strings.Contains(ratio.Body.String(), "不支持所选比例") {
		t.Fatalf("ratio %d %s", ratio.Code, ratio.Body.String())
	}
}

func TestVideoPollRequiresTask(t *testing.T) {
	handler := Video(config.Config{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/generate/video?taskKey=%20", nil))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "任务标识无效") {
		t.Fatalf("poll %d %s", response.Code, response.Body.String())
	}
}

func TestVideoSubmitAndPollUseGateway(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"task_id":"vid-1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"SUCCESS","video_url":"https://cdn.example.com/a.mp4"}`))
	}))
	defer server.Close()

	modelClient := server.Client()

	dbPath := filepath.Join(t.TempDir(), "videos.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE TABLE "ImageTask" (
        "canvasProjectId" TEXT, "routeFingerprint" TEXT NOT NULL DEFAULT '',
		"id" TEXT, "workspaceId" TEXT, "productId" TEXT, "prompt" TEXT, "taskId" TEXT, "status" TEXT,
		"resultUrl" TEXT, "failReason" TEXT, "model" TEXT, "mediaType" TEXT, "size" TEXT, "quality" TEXT,
		"idempotencyKey" TEXT, "createdAt" TEXT, "updatedAt" TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	handler := modelTestHandler(Video(config.Config{DatabaseURL: "file:" + dbPath, NodeEnv: "development"}), modelClient)
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/video", strings.NewReader(`{"prompt":"海边","model":"veo3.1","duration":8,"customApiKey":"secret","customBaseUrl":"`+server.URL+`"}`)))
	if created.Code != http.StatusOK || !strings.Contains(created.Body.String(), `"taskId":"vid-1"`) || !strings.Contains(created.Body.String(), `"status":"IN_PROGRESS"`) {
		t.Fatalf("submit %d %s", created.Code, created.Body.String())
	}
	pending := httptest.NewRecorder()
	handler.ServeHTTP(pending, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodGet, "/api/generate/video?taskKey=known-key", nil))
	if pending.Code != http.StatusOK || !strings.Contains(pending.Body.String(), "QUERY_FAILED") {
		t.Fatalf("key %d %s", pending.Code, pending.Body.String())
	}
	polled := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodGet, "/api/generate/video?taskId=vid-1&model=veo3.1", nil)
	request.Header.Set("x-custom-base-url", server.URL)
	request.Header.Set("x-custom-api-key", "secret")
	handler.ServeHTTP(polled, request)
	if polled.Code != http.StatusOK || !strings.Contains(polled.Body.String(), "https://cdn.example.com/a.mp4") || !strings.Contains(polled.Body.String(), `"status":"SUCCESS"`) {
		t.Fatalf("poll %d %s", polled.Code, polled.Body.String())
	}
}

func TestComflyWanRouteUsesDocumentedQwenEndpoint(t *testing.T) {
	submit, query := gateway.RouteWanEndpoints("https://ai.comfly.org/v1", "")
	if len(submit) != 1 || submit[0] != "https://ai.comfly.org/qwen/api/v1/services/aigc/video-generation/video-synthesis" {
		t.Fatalf("undocumented submission route: %v", submit)
	}
	if len(query) != 1 || query[0] != "https://ai.comfly.org/qwen/api/v1/tasks/{taskId}" {
		t.Fatalf("query: %v", query)
	}
}

func TestVideoBindOnlyAttachesUnknownReceipts(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "videos.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	workspace := workspaceOf(httptest.NewRequest(http.MethodPost, "/", nil))
	if _, err = db.Exec(`CREATE TABLE "ImageTask" (
        "routeFingerprint" TEXT NOT NULL DEFAULT '',
		"id" TEXT, "workspaceId" TEXT, "productId" TEXT, "prompt" TEXT, "taskId" TEXT, "status" TEXT,
		"resultUrl" TEXT, "failReason" TEXT, "model" TEXT, "mediaType" TEXT, "size" TEXT, "quality" TEXT,
		"idempotencyKey" TEXT, "createdAt" TEXT, "updatedAt" TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]any{
		{"video_a_x", "pending_a", "SUBMISSION_UNKNOWN", "unknown-key"},
		{"video_b_x", "vid-ok", "IN_PROGRESS", "accepted-key"},
	} {
		if _, err = db.Exec(`INSERT INTO "ImageTask" ("id","workspaceId","prompt","taskId","status","failReason","mediaType","idempotencyKey","createdAt","updatedAt")
			VALUES (?, ?, 'p', ?, ?, '视频提交响应未确认', 'video', ?, '2026-01-01', '2026-01-01')`, row[0], workspace, row[1], row[2], row[3]); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	handler := VideoBind(config.Config{DatabaseURL: "file:" + dbPath, NodeEnv: "development"})
	bind := func(body string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/generate/video/bind", strings.NewReader(body)))
		return response
	}
	if response := bind(`{"taskKey":"unknown-key","taskId":"pending_x"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("pending id accepted %d %s", response.Code, response.Body.String())
	}
	if response := bind(`{"taskKey":"unknown-key","taskId":"vid-found"}`); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"taskId":"vid-found"`) || !strings.Contains(response.Body.String(), `"status":"IN_PROGRESS"`) {
		t.Fatalf("bind %d %s", response.Code, response.Body.String())
	}
	if response := bind(`{"taskKey":"unknown-key","taskId":"vid-other"}`); response.Code != http.StatusConflict {
		t.Fatalf("rebind %d %s", response.Code, response.Body.String())
	}
	if response := bind(`{"taskKey":"accepted-key","taskId":"vid-other"}`); response.Code != http.StatusConflict {
		t.Fatalf("accepted bind %d %s", response.Code, response.Body.String())
	}
}

func TestVideoBindPopulatesMissingRouteFingerprintForPoll(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"SUCCESS","video_url":"https://cdn.example.com/bound.mp4"}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO "ImageTask" ("id","workspaceId","prompt","taskId","status","model","failReason","mediaType","idempotencyKey","createdAt","updatedAt")
		VALUES ('video_bind_1', 'local', 'p', 'pending_bind', 'SUBMISSION_UNKNOWN', 'veo3.1', 'timeout', 'video', 'bind-key', '2026-01-01', '2026-01-01')`)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/generate/video/bind", strings.NewReader(`{"taskKey":"bind-key","taskId":"vid-bound"}`))
	req.Header.Set("x-custom-base-url", server.URL)
	req.Header.Set("x-custom-api-key", "secret")
	w := httptest.NewRecorder()
	modelTestHandler(VideoBind(cfg), server.Client()).ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"taskId":"vid-bound"`) {
		t.Fatalf("bind %d %s", w.Code, w.Body.String())
	}
	poll := httptest.NewRequest(http.MethodGet, "/api/generate/video?taskId=vid-bound&model=veo3.1", nil)
	poll.Header.Set("x-custom-base-url", server.URL)
	poll.Header.Set("x-custom-api-key", "secret")
	pw := httptest.NewRecorder()
	modelTestHandler(Video(cfg), server.Client()).ServeHTTP(pw, poll)
	if pw.Code != http.StatusOK || !strings.Contains(pw.Body.String(), "bound.mp4") {
		t.Fatalf("poll after bind failed: %d %s", pw.Code, pw.Body.String())
	}
}

func TestP1VideoRouteSurvivesRestartAndRejectsChangedChannel(t *testing.T) {
	var posts, polls, other atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			posts.Add(1)
			w.Write([]byte(`{"task_id":"shared"}`))
		} else {
			polls.Add(1)
			w.Write([]byte(`{"status":"SUCCESS","video_url":"https://original.example/video.mp4"}`))
		}
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.Add(1)
		w.Write([]byte(`{"status":"SUCCESS","video_url":"https://wrong.example/video.mp4"}`))
	}))
	defer b.Close()
	cfg := videoSubmissionTestConfig(t)
	cfg.Root = t.TempDir()
	initial := videoSubmissionTestPost(modelTestHandler(Video(cfg), a.Client()), a.URL, "route", "prompt", "local")
	if initial.Code != 200 {
		t.Fatal(initial.Code, initial.Body.String())
	}
	videoQueries = sync.Map{}
	for _, tc := range []struct{ base, key, model, protocol string }{{b.URL, "secret", "veo3.1", ""}, {a.URL, "changed", "veo3.1", ""}, {a.URL, "secret", "veo3.1", "other"}, {a.URL, "secret", "wan3.0-video", ""}} {
		r := httptest.NewRequest("GET", "/?taskId=shared&model="+tc.model, nil)
		r.Header.Set("x-custom-base-url", tc.base)
		r.Header.Set("x-custom-api-key", tc.key)
		r.Header.Set("x-custom-protocol", tc.protocol)
		w := httptest.NewRecorder()
		modelTestHandler(Video(cfg), a.Client()).ServeHTTP(w, r)
		if w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if polls.Load() != 0 || other.Load() != 0 {
		t.Fatal("changed route contacted upstream")
	}
	r := httptest.NewRequest("GET", "/?taskId=shared&model=veo3.1", nil)
	r.Header.Set("x-custom-base-url", a.URL)
	r.Header.Set("x-custom-api-key", "secret")
	w := httptest.NewRecorder()
	modelTestHandler(Video(cfg), a.Client()).ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "original.example") || polls.Load() != 1 || posts.Load() != 1 {
		t.Fatal(w.Code, w.Body.String(), polls.Load(), posts.Load())
	}
	// A finished, owned result remains readable without credentials or a live provider.
	w = httptest.NewRecorder()
	modelTestHandler(Video(cfg), a.Client()).ServeHTTP(w, httptest.NewRequest("GET", "/?taskId=shared&model=veo3.1", nil))
	if w.Code != 200 || polls.Load() != 1 {
		t.Fatal("lost completed receipt")
	}
}
