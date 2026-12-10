package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type qianwenRoundTrip func(*http.Request) (*http.Response, error)

func (fn qianwenRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func TestQianwenCreateHostAndBalanceProbe(t *testing.T) {
	base := "https://open-api-create.qianwen.com"
	if !IsQianwenCreateBase(base) || !IsDashScopeGateway(base) {
		t.Fatalf("expected %s to match Qianwen Create and DashScope gateway", base)
	}
	if IsQianwenCreateBase("https://maas.qianwenaiapi.com") {
		t.Fatalf("maas.qianwenaiapi.com should not match Qianwen Create open-api host")
	}

	okClient := &http.Client{Transport: qianwenRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet || req.URL.String() != base+"/api/v1/account/credits/balance" {
			t.Fatalf("unexpected probe request: %s %s", req.Method, req.URL)
		}
		if req.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("missing bearer header: %q", req.Header.Get("Authorization"))
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"available_points":498,"used_points":2}`)),
			Request:    req,
		}, nil
	})}
	bal, status, err := ProbeQianwenCreateCredential(context.Background(), okClient, base, "test-key")
	if err != nil || status != http.StatusOK || bal.AvailablePoints == nil || *bal.AvailablePoints != 498 || bal.UsedPoints != 2 {
		t.Fatalf("unexpected balance probe: bal=%+v status=%d err=%v", bal, status, err)
	}

	authFailClient := &http.Client{Transport: qianwenRoundTrip(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Body:       io.NopCloser(strings.NewReader(`{"output":{"code":"InvalidApiKey","message":"Missing or invalid API Key"}}`)),
			Request:    req,
		}, nil
	})}
	_, status, err = ProbeQianwenCreateCredential(context.Background(), authFailClient, base, "bad-key")
	if err == nil || status != http.StatusUnauthorized {
		t.Fatalf("expected 401 auth failure, got status=%d err=%v", status, err)
	}
}

func TestQianwenCreateImageSubmitAndPoll(t *testing.T) {
	base := "https://open-api-create.qianwen.com"
	var sawBody map[string]any
	client := &http.Client{Transport: qianwenRoundTrip(func(req *http.Request) (*http.Response, error) {
		switch req.Method + " " + req.URL.Path {
		case "POST /api/v1/aigc/tasks":
			if req.Header.Get("X-DashScope-Async") != "" {
				t.Fatalf("unexpected X-DashScope-Async header on open-api-create")
			}
			raw, _ := io.ReadAll(req.Body)
			_ = json.Unmarshal(raw, &sawBody)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"request_id":"req_1","output":{"task_id":"tsk_img_1","task_status":"PENDING"}}`)),
				Request:    req,
			}, nil
		case "GET /api/v1/tasks/tsk_img_1":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"request_id":"req_2","output":{"task_id":"tsk_img_1","task_status":"SUCCEEDED","results":[{"url":"https://cdn.example/out.png"}]}}`)),
				Request:    req,
			}, nil
		default:
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL)
			return nil, nil
		}
	})}

	ctx := WithModelHTTP(context.Background(), client)
	res, err := (dashscopeImageProtocol{}).Submit(ImageRequest{
		Ctx:      ctx,
		Base:     base,
		APIKey:   "secret",
		Model:    "qwen-image-3.0-pro",
		Prompt:   "白猫坐在窗边",
		Size:     "1:1",
		Quality:  "low",
		Strength: "high",
		Refs:     []string{"https://cdn.example/ref1.png"},
	})
	if err != nil || res.TaskID != "tsk_img_1" || res.Status != http.StatusOK {
		t.Fatalf("unexpected submit result: res=%+v err=%v", res, err)
	}
	params, _ := sawBody["parameters"].(map[string]any)
	if _, hasThinking := params["enable_thinking"]; hasThinking {
		t.Fatalf("open-api-create must not send enable_thinking: %+v", params)
	}

	poll, _, ok := (dashscopeImageProtocol{}).Poll(ImagePollRequest{
		Ctx:    ctx,
		Base:   base,
		APIKey: "secret",
		TaskID: res.TaskID,
	})
	if !ok || poll.Status != "SUCCESS" || poll.Result != "https://cdn.example/out.png" {
		t.Fatalf("unexpected poll result: poll=%+v ok=%v", poll, ok)
	}
}

func TestQianwenCreateVideoRouteAndPollURL(t *testing.T) {
	base := "https://open-api-create.qianwen.com"
	submit, query := RouteWanEndpoints(base, "dashscope")
	if len(submit) != 1 || submit[0] != base+"/api/v1/aigc/tasks" {
		t.Fatalf("unexpected submit endpoints: %v", submit)
	}
	if len(query) != 1 || query[0] != base+"/api/v1/tasks/{taskId}" {
		t.Fatalf("unexpected query endpoints: %v", query)
	}

	adapted := BuildVideoPayload("wan3.0-video", "橘猫在草地上行走", map[string]json.RawMessage{
		"aspect_ratio": json.RawMessage(`"16:9"`),
		"resolution":   json.RawMessage(`"720P"`),
		"duration":     json.RawMessage(`5`),
	})
	resolved, err := ResolveVideoSubmitProtocol(adapted, "wan3.0-video", "橘猫在草地上行走", "dashscope", nil, VideoChannel{
		BaseURL:       base,
		APIKey:        "secret",
		Protocol:      "dashscope",
		UpstreamModel: "wan3.0-video",
		Platform:      true,
	})
	if err != nil {
		t.Fatalf("ResolveVideoSubmitProtocol failed: %v", err)
	}
	if resolved.Headers["X-DashScope-Async"] != "" {
		t.Fatalf("expected X-DashScope-Async to be removed for open-api-create")
	}
	params, _ := resolved.Payload["parameters"].(map[string]any)
	if _, hasPE := params["prompt_extend"]; hasPE {
		t.Fatalf("expected prompt_extend to be omitted for open-api-create")
	}
	if _, hasWM := params["watermark"]; hasWM {
		t.Fatalf("expected watermark to be omitted for open-api-create")
	}

	pollData := map[string]any{
		"output": map[string]any{
			"task_status": "SUCCEEDED",
			"results":     []any{map[string]any{"url": "https://cdn.example/video.mp4"}},
		},
	}
	if got := extractVideoResult(pollData); got != "https://cdn.example/video.mp4" {
		t.Fatalf("expected extractVideoResult to extract output.results[0].url, got %q", got)
	}
}

func TestQianwenCreateBalanceRejectsHTTP200ErrorsEmptyAndInvalidNumbers(t *testing.T) {
	base := "https://open-api-create.qianwen.com"
	badPayloads := []string{
		`{}`,
		`{"code":"InvalidApiKey","message":"bad key"}`,
		`{"error":"unauthorized"}`,
		`{"error":{"message":"quota service unavailable"}}`,
		`{"output":{"code":"Throttling","message":"rate limited"}}`,
		`{"available_points":-1,"used_points":0}`,
		`{"available_points":10,"used_points":-2}`,
		`{"available_points":1e20,"used_points":0}`,
		`{"available_points":"10","used_points":0}`,
	}
	for _, body := range badPayloads {
		client := &http.Client{Transport: qianwenRoundTrip(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
		})}
		if _, _, err := ProbeQianwenCreateCredential(context.Background(), client, base, "test-key"); err == nil {
			t.Fatalf("expected error for invalid HTTP 200 payload %s", body)
		}
	}

	// 允许明确返回 available_points:null + used_points 表示不限积分
	unlimitedClient := &http.Client{Transport: qianwenRoundTrip(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"available_points":null,"used_points":3.5}`)), Request: req}, nil
	})}
	bal, status, err := ProbeQianwenCreateCredential(context.Background(), unlimitedClient, base, "test-key")
	if err != nil || status != http.StatusOK || bal.AvailablePoints != nil || bal.UsedPoints != 3.5 {
		t.Fatalf("expected valid unlimited payload, got bal=%+v status=%d err=%v", bal, status, err)
	}
}

func TestQianwenCreateMediaRefsNormalizeAndRejectLoopbackOrPrivate(t *testing.T) {
	base := "https://open-api-create.qianwen.com"
	for _, badRef := range []string{
		"http://127.0.0.1:5173/storage/local/a.png",
		"http://localhost:3000/storage/local/a.png",
		"http://192.168.1.10/a.png",
		"http://169.254.169.254/latest/meta-data",
		"data:image/png;base64,AAAA",
		"/storage/local/a.png",
	} {
		if _, err := dashscopeImageRefs(ImageRequest{Base: base, Refs: []string{badRef}}); err == nil {
			t.Fatalf("expected image ref %q to be rejected for Qianwen Create", badRef)
		}
	}

	// PrepareWanMedia 对千问创作渠道避免内联 Base64，将本地图片经上传回调转为公网链接，并归一化回环参考视频
	uploadedVideoRef := ""
	body := WanOfficialPayload("wan3.0-video", "测试", "omni", "16:9", "720P", 5,
		[]string{"http://127.0.0.1:5173/storage/local/frame.png"},
		[]string{"http://localhost:5173/storage/local/clip.mp4"},
		true, true, false,
	)
	err := PrepareWanMedia(context.Background(), base, body, "local", false,
		func(ref string, _ int) (string, error) {
			if ref != "/storage/local/frame.png" {
				t.Fatalf("expected normalized /storage image ref, got %q", ref)
			}
			return "https://cdn.example/frame.png", nil
		},
		func(ref string) (string, error) {
			uploadedVideoRef = ref
			return "https://cdn.example/clip.mp4", nil
		},
		func(ref string) (string, error) { return ref, nil },
	)
	if err != nil {
		t.Fatalf("PrepareWanMedia failed: %v", err)
	}
	if uploadedVideoRef != "/storage/local/clip.mp4" {
		t.Fatalf("expected normalized /storage video ref, got %q", uploadedVideoRef)
	}
	mediaList := body["input"].(map[string]any)["media"].([]map[string]string)
	if mediaList[0]["url"] != "https://cdn.example/clip.mp4" || mediaList[1]["url"] != "https://cdn.example/frame.png" {
		t.Fatalf("unexpected prepared wan media: %+v", mediaList)
	}

	// 未配置对象存储上传回调时应返回明确 MediaPrepareError，而不是静默内联 data:image
	noUploadBody := WanOfficialPayload("wan3.0-video", "测试", "first_frame", "16:9", "720P", 5,
		[]string{"/storage/local/frame.png"}, nil, true, true, false,
	)
	if err := PrepareWanMedia(context.Background(), base, noUploadBody, "local", false, nil, nil, nil); err == nil {
		t.Fatal("expected MediaPrepareError when Qianwen Create has local image without uploader")
	}
}
