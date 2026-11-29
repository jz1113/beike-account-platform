package generate

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
)

func TestComflyFalPoolRejectionClosesOriginalReceipt(t *testing.T) {
	const key = "fal-pool-rejected"
	const path = "/fal/alibaba/wan-3.0/reference-to-video"
	const reason = "No fal API key is available in the pool."
	var calls int
	cfg := videoSubmissionTestConfig(t)
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.Host != "ai.comfly.org" || req.URL.Path != path {
			t.Fatalf("unexpected provider request: %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: http.Header{},
			Body: io.NopCloser(strings.NewReader(`{"error":{"message":"` + reason + `"}}`))}, nil
	})}
	handler := modelTestHandler(Video(cfg), client)
	request := httptest.NewRequest(http.MethodPost, "/api/generate/video", strings.NewReader(`{
		"prompt":"人物在室内转身","model":"wan3.0-video","ref_mode":"omni","images":["https://cdn.example/first.jpg"],
		"customBaseUrl":"https://ai.comfly.org/fal","customApiKey":"secret","clientTaskId":"fal-pool-rejected"
	}`))
	submitted := httptest.NewRecorder()
	handler.ServeHTTP(submitted, request)
	if !strings.Contains(submitted.Body.String(), `"submissionRejected":true`) {
		t.Fatalf("expected definite rejection: %d %s", submitted.Code, submitted.Body.String())
	}
	row, err := lookupVideoSubmission(request.Context(), cfg, key)
	if err != nil || row.status != "FAILURE" || row.diagnostics == nil {
		t.Fatalf("rejection was not stored: status=%s error=%v", row.status, err)
	}
	legacyReason := safeVideoSubmitReason("视频提交结果不确定，请核对上游任务记录："+reason, "", http.StatusServiceUnavailable, 1)
	if err := settleVideoSubmission(request.Context(), cfg, row.recordID, imageTaskDraft{Status: "SUBMISSION_UNKNOWN", FailReason: legacyReason}); err != nil {
		t.Fatal(err)
	}
	row.diagnostics.SubmissionOutcome = string(gateway.Unknown)
	if err := writeVideoSubmissionDiagnostics(cfg, "local", row.recordID, row.diagnostics); err != nil {
		t.Fatal(err)
	}
	legacy, err := lookupVideoSubmission(request.Context(), cfg, key)
	if err != nil || legacy.status != "SUBMISSION_UNKNOWN" || !strings.HasPrefix(legacy.taskID, "pending_") || legacy.usage != "" {
		t.Fatalf("invalid legacy fixture: status=%s task=%q usage=%q error=%v", legacy.status, legacy.taskID, legacy.usage, err)
	}
	for range 2 {
		polled := videoSubmissionTestGet(handler, key, "local")
		if !strings.Contains(polled.Body.String(), `"submissionRejected":true`) || !strings.Contains(polled.Body.String(), `"status":"FAILURE"`) {
			t.Fatalf("legacy rejection was not restored: %d %s", polled.Code, polled.Body.String())
		}
	}
	row, err = lookupVideoSubmission(request.Context(), cfg, key)
	if err != nil || row.status != "FAILURE" || calls != 1 {
		t.Fatalf("unexpected persisted state: status=%s provider calls=%d error=%v", row.status, calls, err)
	}
}

func TestFalOmniSubmissionUsesQueueAndRecoversByOriginalTask(t *testing.T) {
	const base = "https://ai.comfly.org/fal"
	const endpoint = "/fal" + gateway.FalOmniPath + "/v1.2/image-to-video"
	const resultPath = gateway.FalOmniPath + "/v1.2/requests/fal-video-task"
	const resultURL = "https://v3.fal.media/files/result.mp4"
	var submissions atomic.Int32
	var statusCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("wrong fal authentication: %s", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == endpoint:
			submissions.Add(1)
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body["image_url"] != "https://cdn.example/first.jpg" || body["end_image_url"] != "https://cdn.example/last.jpg" ||
				body["duration"] != float64(12) || body["resolution"] != "360p" || body["aspect_ratio"] != "9:16" || body["model"] != nil {
				t.Errorf("invalid image-to-video payload: %#v", body)
			}
			json.NewEncoder(w).Encode(map[string]any{
				"request_id": "fal-video-task", "status_url": "https://queue.fal.run" + resultPath + "/status",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/fal"+resultPath+"/status":
			if statusCalls.Add(1) == 1 {
				w.WriteHeader(http.StatusAccepted)
				w.Write([]byte(`{"status":"IN_QUEUE"}`))
			} else {
				w.Write([]byte(`{"status":"COMPLETED"}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/fal"+resultPath:
			json.NewEncoder(w).Encode(map[string]any{"video": map[string]string{"url": resultURL}})
		default:
			t.Errorf("unexpected fal request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cfg := videoSubmissionTestConfig(t)
	target, _ := url.Parse(server.URL)
	modelClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "ai.comfly.org" {
			t.Errorf("unexpected upstream %s", req.URL.Host)
		}
		local := req.Clone(req.Context())
		local.URL.Scheme, local.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(local)
	})}

	body := map[string]any{
		"model": gateway.FalOmni12Model, "prompt": "人物在画面中自然转身", "duration": 12, "resolution": "360P", "aspect_ratio": "9:16",
		"ref_mode": "first_last_frame", "clientTaskId": "fal-omni-run",
		"first_frame_image": "https://cdn.example/first.jpg", "last_frame_image": "https://cdn.example/last.jpg",
	}
	for range 2 {
		res := veoRequest(modelTestHandler(Video(cfg), modelClient), http.MethodPost, "/api/generate/video", base, body)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "fal-video-task") {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	videoQueries = sync.Map{}
	pollPath := "/api/generate/video?taskId=fal-video-task&model=" + gateway.FalOmni12Model
	if res := veoRequest(modelTestHandler(Video(cfg), modelClient), http.MethodGet, pollPath, "https://queue.fal.run", nil); res.Code != http.StatusConflict {
		t.Fatal(res.Code, res.Body.String())
	}
	if res := veoRequest(modelTestHandler(Video(cfg), modelClient), http.MethodGet, pollPath, base, nil); !strings.Contains(res.Body.String(), "IN_PROGRESS") {
		t.Fatal(res.Code, res.Body.String())
	}
	if res := veoRequest(modelTestHandler(Video(cfg), modelClient), http.MethodGet, pollPath, base, nil); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), resultURL) {
		t.Fatal(res.Code, res.Body.String())
	}
	if submissions.Load() != 1 || statusCalls.Load() != 2 {
		t.Fatal("unexpected number of upstream requests", submissions.Load(), statusCalls.Load())
	}
}

func TestFalOmni10UsesUnversionedEndpointAndItsOwnParameters(t *testing.T) {
	payload := map[string]json.RawMessage{
		"prompt":       json.RawMessage(`"小猫跳上沙发"`),
		"ref_mode":     json.RawMessage(`"omni"`),
		"duration":     json.RawMessage(`10`),
		"aspect_ratio": json.RawMessage(`"9:16"`),
		"images":       json.RawMessage(`["https://cdn.example/subject.jpg"]`),
	}
	if reason := videoInputError(payload, gateway.FalOmni10Model, "https://queue.fal.run"); reason != "" {
		t.Fatal(reason)
	}
	adapted := gateway.BuildVideoPayload(gateway.FalOmni10Model, "小猫跳上沙发", payload)
	if adapted.Payload["resolution"] != nil || adapted.Payload["duration"] != 10 || adapted.Payload["aspect_ratio"] != "9:16" {
		t.Fatalf("unexpected Omni 1.0 payload: %#v", adapted.Payload)
	}
	if path := gateway.FalOmniEndpoint(gateway.FalOmni10Model, "omni"); path != gateway.FalOmniPath+"/reference-to-video" {
		t.Fatal(path)
	}
	payload["duration"] = json.RawMessage(`11`)
	if reason := videoInputError(payload, gateway.FalOmni10Model, "https://queue.fal.run"); reason == "" {
		t.Fatal("11 seconds is outside Omni 1.0's supported range")
	}
}

func TestFalVideoRoutesSubmitAndRecoverOnOriginalChannel(t *testing.T) {
	const image = "https://cdn.example/first.jpg"
	const source = "https://cdn.example/reference.mp4"
	const result = "https://v3.fal.media/files/result.mp4"
	tests := []struct {
		model, endpoint, queue, mode, resolution string
		input, wire                              map[string]any
	}{
		{"gemini-omni-1.2-flash", "/google/gemini-omni-flash/v1.2/reference-to-video", "/google/gemini-omni-flash", "omni", "720P",
			map[string]any{"images": []string{image}, "videos": []string{source}},
			map[string]any{"image_urls": []any{image}, "reference_video_urls": []any{source}, "duration": float64(8), "resolution": "720p"}},
		{"wan3.0-video", "/alibaba/wan-3.0/image-to-video", "/alibaba/wan-3.0", "first_frame", "720P",
			map[string]any{"images": []string{image}, "duration": -1, "audio": false},
			map[string]any{"start_image_url": image, "duration": nil, "audio": false, "resolution": "720p"}},
		{"wan3.0-video-prime", "/alibaba/wan-3.0-prime/reference-to-video", "/alibaba/wan-3.0-prime", "omni", "720P",
			map[string]any{"images": []string{image}, "videos": []string{source}},
			map[string]any{"reference_image_urls": []any{image}, "reference_video_urls": []any{source}, "resolution": "720p"}},
		{"kling-4.0", "/kling/v4/reference-to-video", "/kling/v4", "omni", "1080P",
			map[string]any{"images": []string{image}, "videos": []string{source}, "aspect_ratio": "adaptive"},
			map[string]any{"image_urls": []any{image}, "video_urls": []any{source}, "aspect_ratio": "auto", "resolution": "1080p"}},
		{"kling-4.0", "/kling/v4/video-to-video/edit", "/kling/v4", "edit", "1080P",
			map[string]any{"images": []string{image}, "videos": []string{source}, "aspect_ratio": "9:16", "duration": 12},
			map[string]any{"image_urls": []any{image}, "video_url": source, "aspect_ratio": "9:16", "duration": float64(12), "resolution": "1080p"}},
		{"doubao-seedance-2.5-flash", "/bytedance/seedance-2.5/flash/reference-to-video", "/bytedance/seedance-2.5", "omni", "480P",
			map[string]any{"images": []string{image}, "videos": []string{source}, "audios": []string{"https://cdn.example/voice.mp3"}, "audio": true, "duration": 7, "aspect_ratio": "adaptive"},
			map[string]any{"image_urls": []any{image}, "video_urls": []any{source}, "audio_urls": []any{"https://cdn.example/voice.mp3"}, "duration": "7", "aspect_ratio": "auto", "generate_audio": true, "resolution": "480p"}},
		{"doubao-seedance-2.5-flash", "/bytedance/seedance-2.5/flash/image-to-video", "/bytedance/seedance-2.5", "first_last_frame", "720P",
			map[string]any{"images": []string{image, "https://cdn.example/end.jpg"}, "audio": false, "duration": 9},
			map[string]any{"image_url": image, "end_image_url": "https://cdn.example/end.jpg", "duration": "9", "aspect_ratio": "auto", "generate_audio": false, "resolution": "720p"}},
		{"doubao-seedance-2.5-flash", "/bytedance/seedance-2.5/flash/reference-to-video", "/bytedance/seedance-2.5", "edit", "720P",
			map[string]any{"videos": []string{source}},
			map[string]any{"video_urls": []any{source}, "task": "editing", "duration": "auto", "aspect_ratio": "auto"}},
		{"doubao-seedance-2.5-flash", "/bytedance/seedance-2.5/flash/reference-to-video", "/bytedance/seedance-2.5", "extend", "720P",
			map[string]any{"videos": []string{source}, "duration": 8},
			map[string]any{"video_urls": []any{source}, "task": "extension", "duration": "8", "aspect_ratio": "auto"}},
		{"minimax-h3-max", "/minimax/h3-max/reference-to-video", "/minimax/h3-max", "omni", "768P",
			map[string]any{"images": []string{image}, "videos": []string{source}, "audios": []string{"https://cdn.example/voice.mp3"}},
			map[string]any{"reference_image_urls": []any{image}, "reference_video_urls": []any{source}, "reference_audio_urls": []any{"https://cdn.example/voice.mp3"}, "resolution": "768P", "prompt_expansion_mode": "balanced"}},
	}
	for _, tc := range tests {
		for _, channel := range []struct{ host, prefix, auth string }{
			{"queue.fal.run", "", "Key"},
			{"ai.comfly.org", "/fal", "Bearer"},
		} {
			t.Run(tc.model+"/"+tc.mode+"/"+channel.host, func(t *testing.T) {
				base := "https://" + channel.host + channel.prefix
				queue := tc.queue
				reply := map[string]any{"request_id": "fal-new-model-task"}
				explicitRelay := channel.auth == "Bearer" && tc.model == "minimax-h3-max"
				if explicitRelay {
					base = "https://" + channel.host
				}
				if channel.auth == "Bearer" {
					reply["response_url"] = "https://elsewhere.example" + queue + "/requests/fal-new-model-task"
					if tc.model == "gemini-omni-1.2-flash" {
						queue += "/v1.2"
						reply["response_url"] = "https://queue.fal.run" + queue + "/requests/fal-new-model-task"
					}
				}
				var calls []string
				server := httptest.NewServer(http.NotFoundHandler())
				defer server.Close()
				cfg := videoSubmissionTestConfig(t)
				modelClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					if req.URL.Scheme != "https" || req.URL.Host != channel.host || req.Header.Get("Authorization") != channel.auth+" secret" {
						t.Fatalf("unexpected Fal request %s %s", req.Method, req.URL)
					}
					calls = append(calls, req.Method+" "+req.URL.Path)
					w := httptest.NewRecorder()
					switch {
					case req.Method == http.MethodPost && req.URL.Path == channel.prefix+tc.endpoint:
						var sent map[string]any
						if err := json.NewDecoder(req.Body).Decode(&sent); err != nil {
							t.Fatal(err)
						}
						for k, value := range tc.wire {
							if actual, ok := sent[k]; !ok || !reflect.DeepEqual(actual, value) {
								t.Errorf("%s: got %#v, want %#v", k, actual, value)
							}
						}
						if sent["model"] != nil {
							t.Errorf("Fal selects the model by endpoint: %#v", sent)
						}
						json.NewEncoder(w).Encode(reply)
					case req.Method == http.MethodGet && req.URL.Path == channel.prefix+queue+"/requests/fal-new-model-task/status":
						w.WriteString(`{"status":"COMPLETED"}`)
					case req.Method == http.MethodGet && req.URL.Path == channel.prefix+queue+"/requests/fal-new-model-task":
						json.NewEncoder(w).Encode(map[string]any{"video": map[string]string{"url": result}})
					default:
						t.Errorf("unexpected request %s %s", req.Method, req.URL)
						w.WriteHeader(http.StatusNotFound)
					}
					return w.Result(), nil
				})}
				body := map[string]any{
					"model": tc.model, "prompt": "人物在画面中自然转身", "ref_mode": tc.mode,
					"resolution": tc.resolution, "clientTaskId": "fal-new-model",
				}
				for k, v := range tc.input {
					body[k] = v
				}
				handler := modelTestHandler(Video(cfg), modelClient)
				if explicitRelay {
					next := handler
					handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						r.Header.Set("x-custom-protocol", "fal")
						next.ServeHTTP(w, r)
					})
				}
				res := veoRequest(handler, http.MethodPost, "/api/generate/video", base, body)
				if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"model":"`+tc.model+`"`) {
					t.Fatal(res.Code, res.Body.String())
				}
				videoQueries = sync.Map{}
				poll := "/api/generate/video?taskId=fal-new-model-task&model=" + tc.model
				if res := veoRequest(handler, http.MethodGet, poll, "https://another.example", nil); res.Code != http.StatusConflict {
					t.Fatal(res.Code, res.Body.String())
				}
				if res := veoRequest(handler, http.MethodGet, poll, base, nil); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), result) {
					t.Fatal(res.Code, res.Body.String())
				}
				if len(calls) != 3 {
					t.Fatalf("expected one submission and two queue reads, got %v", calls)
				}
			})
		}
	}
}

func TestHistoricalGeminiOmniFlashRelayStillPollsOriginalRoute(t *testing.T) {
	const base = "https://ai.comfly.org"
	const model = "gemini-omni-1.1-flash"
	cfg := videoSubmissionTestConfig(t)
	modelClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.Path != "/v1/videos/omni-task-1" {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		w := httptest.NewRecorder()
		w.WriteString(`{"status":"SUCCESS","video_url":"https://cdn.example/omni.mp4"}`)
		return w.Result(), nil
	})}
	videoQueries = sync.Map{}
	request := httptest.NewRequest(http.MethodGet, "/api/generate/video?taskId=omni-task-1", nil)
	request.Header.Set("x-custom-base-url", base)
	request.Header.Set("x-custom-api-key", "test-key")
	seedHistoricalVideoRoute(t, cfg, request, model, "omni-task-1", base+"/v1/videos/{taskId}")
	poll := httptest.NewRecorder()
	modelTestHandler(Video(cfg), modelClient).ServeHTTP(poll, request)
	if poll.Code != http.StatusOK || !strings.Contains(poll.Body.String(), "https://cdn.example/omni.mp4") {
		t.Fatalf("poll failed: %d %s", poll.Code, poll.Body.String())
	}
}

func TestApplyFalVideoRouteHonorsExplicitFalProtocolOnComflyRoot(t *testing.T) {
	baseAdapted := gateway.VideoRequest{Family: "video", Ratio: "16:9", Resolution: "720p", Duration: 5}
	gateway.ApplyFalVideoRoute("https://ai.comfly.org", "sk-test", "openai", "kling-4.0", "cinematic shot", map[string]json.RawMessage{}, &baseAdapted)
	if baseAdapted.Family == "fal-video" {
		t.Fatalf("openai protocol on comfly root must not switch kling-4.0 to fal-video")
	}

	falAdapted := gateway.VideoRequest{Family: "video", Ratio: "16:9", Resolution: "720p", Duration: 5}
	gateway.ApplyFalVideoRoute("https://ai.comfly.org", "sk-test", "fal", "kling-4.0", "cinematic shot", map[string]json.RawMessage{
		"ref_mode": json.RawMessage(`"text"`),
	}, &falAdapted)
	if falAdapted.Family != "fal-video" {
		t.Fatalf("expected fal-video family, got %s", falAdapted.Family)
	}
	if len(falAdapted.Endpoints) == 0 || falAdapted.Endpoints[0] != "https://ai.comfly.org/fal/kling/v4/text-to-video" {
		t.Fatalf("unexpected endpoints: %v", falAdapted.Endpoints)
	}
	if len(falAdapted.Queries) == 0 || falAdapted.Queries[0] != "https://ai.comfly.org/fal/kling/v4/requests/{taskId}" {
		t.Fatalf("unexpected queries: %v", falAdapted.Queries)
	}
	if falAdapted.Headers["Authorization"] != "Bearer sk-test" {
		t.Fatalf("unexpected auth header: %v", falAdapted.Headers)
	}
}
