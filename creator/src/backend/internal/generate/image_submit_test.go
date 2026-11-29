package generate

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestFalH3ImageQueueAndReceiptRecovery(t *testing.T) {
	cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}

	submits := 0
	upstream := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "queue.fal.run" || r.Header.Get("Authorization") != "Key fixture-fal" {
			t.Fatalf("unexpected endpoint or auth: %s", r.URL)
		}
		var output string
		switch r.URL.Path {
		case "/minimax/h3-image/text-to-image", "/minimax/h3-image/edit":
			submits++
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			size, _ := body["image_size"].(map[string]any)
			if size["width"] != float64(1536) || size["height"] != float64(2048) || body["quality"] != nil {
				t.Fatalf("invalid fal body: %#v", body)
			}
			if strings.HasSuffix(r.URL.Path, "/edit") {
				refs, _ := body["image_urls"].([]any)
				if len(refs) != 1 || refs[0] != "https://media.example/a.png" {
					t.Fatalf("invalid edit references: %#v", refs)
				}
			}
			output = `{"request_id":"fal-` + Itoa(submits) + `"}`
		case "/minimax/h3-image/requests/fal-2/status":
			output = `{"status":"COMPLETED"}`
		case "/minimax/h3-image/requests/fal-2":
			output = `{"images":[{"url":"https://cdn.example/result.png"}]}`
		default:
			t.Fatalf("unexpected fal path: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(output))}, nil
	})}
	modelClient := upstream
	do := func(method, path, key, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), method, path, strings.NewReader(body))
		r.Header.Set("x-custom-base-url", "https://queue.fal.run")
		r.Header.Set("x-custom-api-key", "fixture-fal")
		r.Header.Set("x-idempotency-key", key)
		w := httptest.NewRecorder()
		modelTestHandler(Image(cfg), modelClient).ServeHTTP(w, r)
		return w
	}
	const imagePath = "/api/generate/image"
	const baseBody = `{"model":"minimax-h3-image","prompt":"画一只猫","size":"1536x2048"`
	if w := do("POST", imagePath, "fal-text", baseBody+"}"); w.Code != 200 || !strings.Contains(w.Body.String(), "fal-1") {
		t.Fatalf("text submit: %d %s", w.Code, w.Body)
	}
	for range 2 {
		w := do("POST", imagePath, "fal-edit", baseBody+`,"images":["https://media.example/a.png"]}`)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "fal-2") {
			t.Fatalf("edit submit: %d %s", w.Code, w.Body)
		}
	}
	if w := do("GET", imagePath+"?taskKey=fal-edit", "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "https://cdn.example/result.png") || submits != 2 {
		t.Fatalf("receipt: %d %s, submissions: %d", w.Code, w.Body, submits)
	}
}

func TestFalImageQueueStaysOnSelectedChannel(t *testing.T) {
	for _, tc := range []struct {
		name, base, host, auth, model, postPath, root, ref string
		fields                                             map[string]any
	}{
		{"Banana relay", "https://ai.comfly.org/fal", "ai.comfly.org", "Bearer fixture-key", "gemini-nano-banana-2.1", "/fal/google/nano-banana-2.1/edit", "/fal/google/nano-banana-2.1", "https://media.example/ref.png", map[string]any{"aspect_ratio": "3:4", "resolution": "4K"}},
		{"Banana direct", "https://queue.fal.run", "queue.fal.run", "Key fixture-key", "gemini-nano-banana-2.1", "/google/nano-banana-2.1", "/google/nano-banana-2.1", "", map[string]any{"aspect_ratio": "3:4", "resolution": "4K"}},
		{"GPT direct", "https://queue.fal.run", "queue.fal.run", "Key fixture-key", "gpt-image-2.6-flare", "/openai/gpt-image-2.6/flare/edit", "/openai/gpt-image-2.6", "https://media.example/ref.png", map[string]any{"quality": "xhigh", "image_size": map[string]any{"width": float64(1536), "height": float64(2048)}}},
		{"GPT 2.5 relay", "https://ai.comfly.org/fal", "ai.comfly.org", "Bearer fixture-key", "gpt-image-2.5-sunburst", "/fal/openai/gpt-image-2.5/sunburst/text-to-image", "/fal/openai/gpt-image-2.5", "", map[string]any{"quality": "xhigh"}},
		{"Banana preview alias", "https://queue.fal.run", "queue.fal.run", "Key fixture-key", "nano-banana-2.1-preview", "/google/nano-banana-2.1", "/google/nano-banana-2.1", "", map[string]any{"aspect_ratio": "3:4", "resolution": "4K"}},
		{"Muse direct edit", "https://queue.fal.run", "queue.fal.run", "Key fixture-key", "muse-image", "/meta/muse-image/edit", "/meta/muse-image", "https://media.example/ref.png", map[string]any{"aspect_ratio": "3:4", "resolution": nil}},
		{"Muse relay", "https://ai.comfly.org/fal", "ai.comfly.org", "Bearer fixture-key", "muse-image", "/fal/meta/muse-image/text-to-image", "/fal/meta/muse-image", "", map[string]any{"aspect_ratio": "3:4", "resolution": nil}},
		{"H3 direct", "https://queue.fal.run", "queue.fal.run", "Key fixture-key", "minimax-h3-image", "/minimax/h3-image/edit", "/minimax/h3-image", "https://media.example/ref.png", map[string]any{"image_size": map[string]any{"width": float64(1536), "height": float64(2048)}}},
		{"Seedream relay", "https://ai.comfly.org/fal", "ai.comfly.org", "Bearer fixture-key", "doubao-seedream-5-0-pro-260628", "/fal/bytedance/seedream/v5/pro/text-to-image", "/fal/bytedance/seedream", "", map[string]any{"image_size": map[string]any{"width": float64(1536), "height": float64(2048)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}

			var calls []string
			modelClient := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
				call := r.Method + " " + r.URL.Path
				calls = append(calls, call)
				if r.URL.Host != tc.host || r.Header.Get("Authorization") != tc.auth {
					t.Fatalf("queue request went to the wrong channel: %s", r.URL)
				}
				var output string
				switch call {
				case "POST " + tc.postPath:
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if body["model"] != nil || body["size"] != nil {
						t.Fatalf("wrong Fal payload: %#v", body)
					}
					for key, want := range tc.fields {
						if !reflect.DeepEqual(body[key], want) {
							t.Fatalf("wrong Fal %s: got %#v, want %#v", key, body[key], want)
						}
					}
					if tc.ref != "" {
						refs, ok := body["image_urls"].([]any)
						if !ok || len(refs) != 1 || refs[0] != tc.ref {
							t.Fatalf("wrong Fal edit payload: %#v", body)
						}
					} else if body["image_urls"] != nil {
						t.Fatalf("text request contained references: %#v", body)
					}
					output = `{"request_id":"banana-job","status_url":"https://queue.fal.run/other/requests/banana-job/status"}`
				case "GET " + tc.root + "/requests/banana-job/status":
					output = `{"status":"COMPLETED","response_url":"https://queue.fal.run/other/requests/banana-job"}`
				case "GET " + tc.root + "/requests/banana-job":
					output = `{"images":[{"url":"https://cdn.example/banana.png"}]}`
				default:
					t.Fatalf("unexpected queue request: %s", call)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(output))}, nil
			})}
			do := func(method, target, base string, body []byte) *httptest.ResponseRecorder {
				r := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), method, "/api/generate/image"+target, bytes.NewReader(body))
				r.Header.Set("x-custom-base-url", base)
				r.Header.Set("x-custom-api-key", "fixture-key")
				r.Header.Set("x-custom-protocol", "fal")
				r.Header.Set("x-idempotency-key", "fal-banana")
				w := httptest.NewRecorder()
				modelTestHandler(Image(cfg), modelClient).ServeHTTP(w, r)
				return w
			}
			payload := map[string]any{"model": tc.model, "prompt": "product cover", "aspectRatio": "3:4", "size": "1536x2048", "imageQuality": "high", "quality": "xhigh"}
			if tc.ref != "" {
				payload["images"] = []string{tc.ref}
			}
			body, _ := json.Marshal(payload)
			if w := do("POST", "", tc.base, body); w.Code != 200 || !strings.Contains(w.Body.String(), "banana-job") {
				t.Fatalf("submit: %d %s", w.Code, w.Body)
			}
			if w := do("GET", "?taskKey=fal-banana&requireRoute=true", "https://elsewhere.example", nil); w.Code != 409 || len(calls) != 1 {
				t.Fatalf("different channel was allowed: %d %s %v", w.Code, w.Body, calls)
			}
			if w := do("GET", "?taskKey=fal-banana&model=qwen-image-3&requireRoute=true", tc.base, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "https://cdn.example/banana.png") || len(calls) != 3 {
				t.Fatalf("original route did not recover: %d %s %v", w.Code, w.Body, calls)
			}
		})
	}
}

func TestArkSeedreamImageUsesNativeEndpointAndActualSize(t *testing.T) {

	calls := 0
	modelClient := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path != "/api/v3/images/generations" || r.URL.RawQuery != "" || body["size"] != "1536x2730" || body["n"] != nil || body["quality"] != nil {
			t.Fatalf("invalid Ark request: %s %#v", r.URL, body)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"url":"https://cdn.example/seedream.png","size":"1536x2720"}]}`))}, nil
	})}
	base := "https://ark.cn-beijing.volces.com/api/v3"
	protocol := gateway.ImageAdapterFor(base, "")
	req := gateway.ImageRequest{Ctx: gateway.WithModelHTTP(t.Context(), modelClient), Base: base, APIKey: "fixture-ark", Model: "doubao-seedream-5-0-260128", Prompt: "画一只猫", Size: "864x1536"}
	if _, err := protocol.Submit(req); err == nil || calls != 0 {
		t.Fatalf("out-of-range size sent to Ark: %v, %d calls", err, calls)
	}
	req.Size = "1536x2730"
	result, err := protocol.Submit(req)
	if err != nil || result.Direct != "https://cdn.example/seedream.png" || result.Adapted.Size != "1536x2720" {
		t.Fatalf("Ark response: %+v, %v", result, err)
	}
}

func TestComflySeedreamImageSubmitsChannelModelAndRecoversResult(t *testing.T) {
	cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}

	for _, tc := range []struct {
		requested, wire string
	}{
		{"doubao-seedream-5-0-pro-260628", "seedream-v5-pro"},
		{"doubao-seedream-5-0-flash-260915", "seedream-v5-flash"},
		{"seedream-v5-pro", "seedream-v5-pro"},
	} {
		t.Run(tc.requested, func(t *testing.T) {
			submits := 0
			modelClient := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "ai.comfly.org" || r.Header.Get("Authorization") != "Bearer fixture-comfly" {
					t.Fatalf("unexpected route: %s", r.URL)
				}
				var response string
				switch {
				case r.Method == http.MethodPost && r.URL.RequestURI() == "/v1/images/generations?async=true":
					submits++
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					refs, _ := body["image"].([]any)
					if body["model"] != tc.wire || body["size"] != "1152x2048" ||
						body["response_format"] != "url" || body["output_format"] != "png" || body["n"] != nil || body["quality"] != nil ||
						len(refs) != 1 || refs[0] != "https://media.example/ref.png" {
						t.Fatalf("unexpected Seedream payload: %#v", body)
					}
					response = `{"task_id":"task-` + tc.requested + `"}`
				case r.Method == http.MethodGet && r.URL.Path == "/v1/images/tasks/task-"+tc.requested:
					response = `{"code":"success","data":{"status":"SUCCESS","data":{"data":[{"url":"https://cdn.example/seedream.png"}]}}}`
				default:
					t.Fatalf("unexpected endpoint: %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
			})}
			handler := modelTestHandler(Image(cfg), modelClient)
			do := func(method, path, body string) *httptest.ResponseRecorder {
				r := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), method, path, strings.NewReader(body))
				r.Header.Set("x-custom-base-url", "https://ai.comfly.org")
				r.Header.Set("x-custom-api-key", "fixture-comfly")
				r.Header.Set("x-idempotency-key", tc.requested)
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				return w
			}
			size := "1530x2720"
			if tc.requested == tc.wire {
				size = "1152x2048"
			}
			body := `{"model":"` + tc.requested + `","prompt":"一只小马","size":"` + size + `","images":["https://media.example/ref.png"]}`
			const path = "/api/generate/image"
			w := do(http.MethodPost, path, body)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"model":"`+tc.requested+`"`) {
				t.Fatalf("submit: %d %s", w.Code, w.Body)
			}
			w = do(http.MethodPost, path, body)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reused":true`) {
				t.Fatalf("reuse: %d %s", w.Code, w.Body)
			}
			w = do(http.MethodGet, path+"?taskKey="+tc.requested, "")
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"resultUrl":"https://cdn.example/seedream.png"`) || submits != 1 {
				t.Fatalf("recovery: %d %s, %d submits", w.Code, w.Body, submits)
			}
		})
	}
}

func TestXAIImageEditUsesOfficialJSON(t *testing.T) {

	modelClient := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path != "/v1/images/edits" || r.URL.RawQuery != "" || body["size"] != nil || body["quality"] != nil {
			t.Fatalf("invalid xAI request: %s %#v", r.URL, body)
		}
		refs, _ := body["images"].([]any)
		if len(refs) != 2 || refs[1].(map[string]any)["url"] != "https://cdn.example/b.jpg" {
			t.Fatalf("incorrect xAI references: %#v", refs)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"url":"https://cdn.example/grok.png"}]}`))}, nil
	})}
	base := "https://api.x.ai/v1"
	protocol := gateway.ImageAdapterFor(base, "")
	result, err := protocol.Submit(gateway.ImageRequest{
		Ctx: gateway.WithModelHTTP(t.Context(), modelClient), Base: base, APIKey: "fixture-xai", Model: "grok-imagine-image-2.0", Prompt: "合并参考图", Size: "1536x2048",
		Refs: []string{"https://cdn.example/a.jpg", "https://cdn.example/b.jpg"},
	})
	if err != nil || result.Direct != "https://cdn.example/grok.png" {
		t.Fatalf("xAI response: %+v, %v", result, err)
	}
}

func TestImageRejectsEmptyPromptAndUnknownModel(t *testing.T) {
	handler := Image(config.Config{})
	empty := httptest.NewRecorder()
	handler.ServeHTTP(empty, httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"  "}`)))
	if empty.Code != http.StatusBadRequest || !strings.Contains(empty.Body.String(), "提示词不能为空") {
		t.Fatalf("empty prompt %d %s", empty.Code, empty.Body.String())
	}
	unknown := httptest.NewRecorder()
	handler.ServeHTTP(unknown, httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"   "}`)))
	if unknown.Code != http.StatusBadRequest || !strings.Contains(unknown.Body.String(), "模型名称不能为空") {
		t.Fatalf("model %d %s", unknown.Code, unknown.Body.String())
	}
}

func TestImageRequiresAccessCredentials(t *testing.T) {
	t.Setenv("AI_DRAWING_API_KEY", "")
	t.Setenv("AI_API_KEY", "")
	handler := Image(config.Config{NodeEnv: "development"})
	missingKey := httptest.NewRecorder()
	handler.ServeHTTP(missingKey, httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"gpt-image-2"}`)))
	var body struct {
		Success       bool   `json:"success"`
		Error         string `json:"error"`
		MissingConfig string `json:"missingConfig"`
	}
	if err := json.Unmarshal(missingKey.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid missing-credential response: %v", err)
	}
	if missingKey.Code != http.StatusBadRequest || body.Success || body.MissingConfig != "apiKey" || strings.TrimSpace(body.Error) == "" {
		t.Fatalf("missingKey %d %s", missingKey.Code, missingKey.Body.String())
	}
}

func TestWorkshopOriginalRequiresProductImage(t *testing.T) {
	handler := Image(config.Config{NodeEnv: "development"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"gpt-image-2","customApiKey":"secret","workshopMode":"storyboard_generate"}`)))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "原创生图缺少商品垫图") {
		t.Fatalf("product %d %s", response.Code, response.Body.String())
	}
}

func TestImageModelRules(t *testing.T) {
	handler := Image(config.Config{NodeEnv: "development"})
	qwen := httptest.NewRecorder()
	handler.ServeHTTP(qwen, httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"改成白底","model":"qwen-image-edit","customApiKey":"secret"}`)))
	if qwen.Code != http.StatusBadRequest || !strings.Contains(qwen.Body.String(), "Qwen 图像编辑需要至少一张参考图") {
		t.Fatalf("qwen %d %s", qwen.Code, qwen.Body.String())
	}
	seedream := httptest.NewRecorder()
	handler.ServeHTTP(seedream, httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"seedream-v5-pro","customApiKey":"secret","size":"4K"}`)))
	if seedream.Code != http.StatusBadRequest || !strings.Contains(seedream.Body.String(), "仅支持 1K～2K") {
		t.Fatalf("seedream %d %s", seedream.Code, seedream.Body.String())
	}
	many := httptest.NewRecorder()
	handler.ServeHTTP(many, httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"改背景","model":"qwen-image-edit","customApiKey":"secret","images":["https://example.com/a.jpg","https://example.com/b.jpg"]}`)))
	if many.Code != http.StatusBadRequest || !strings.Contains(many.Body.String(), "仅支持一张参考图") {
		t.Fatalf("many %d %s", many.Code, many.Body.String())
	}
	wide := httptest.NewRecorder()
	handler.ServeHTTP(wide, httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"seedream-v5-pro","customApiKey":"secret","size":"21:9"}`)))
	if wide.Code != http.StatusBadRequest || !strings.Contains(wide.Body.String(), "超出已验证的 1K～2K") {
		t.Fatalf("wide %d %s", wide.Code, wide.Body.String())
	}
}

func TestImageTaskKeyResolvesDirectPoll(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "images.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE ImageTask (
		taskId TEXT, workspaceId TEXT, idempotencyKey TEXT, resultUrl TEXT, status TEXT, failReason TEXT, createdAt TEXT, mediaType TEXT, id TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ImageTask VALUES ('direct_from_key','local','idem-1','https://example.com/b.jpg','SUCCESS',NULL,'2026-01-01','image','receipt')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	handler := Image(config.Config{DatabaseURL: "file:" + dbPath})
	found := httptest.NewRecorder()
	handler.ServeHTTP(found, httptest.NewRequest(http.MethodGet, "/api/generate/image?taskKey=idem-1", nil))
	if found.Code != http.StatusOK || !strings.Contains(found.Body.String(), "direct_from_key") || !strings.Contains(found.Body.String(), "https://example.com/b.jpg") {
		t.Fatalf("key %d %s", found.Code, found.Body.String())
	}
}

func TestDirectImagePollReadsRecord(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "images.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE ImageTask (taskId TEXT, resultUrl TEXT, status TEXT, failReason TEXT, workspaceId TEXT, mediaType TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ImageTask VALUES ('direct_ok','https://example.com/a.jpg','SUCCESS',NULL,'local','image')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	handler := Image(config.Config{DatabaseURL: "file:" + dbPath})
	found := httptest.NewRecorder()
	handler.ServeHTTP(found, httptest.NewRequest(http.MethodGet, "/api/generate/image?taskId=direct_ok", nil))
	if found.Code != http.StatusOK || !strings.Contains(found.Body.String(), `"status":"SUCCESS"`) || !strings.Contains(found.Body.String(), "https://example.com/a.jpg") {
		t.Fatalf("found %d %s", found.Code, found.Body.String())
	}
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/generate/image?taskId=direct_missing", nil))
	if missing.Code != http.StatusNotFound || !strings.Contains(missing.Body.String(), "未找到同步任务记录") {
		t.Fatalf("missing %d %s", missing.Code, missing.Body.String())
	}
}

func TestImagePollRequiresTask(t *testing.T) {
	handler := Image(config.Config{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/generate/image", nil))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "缺少 taskId 参数") {
		t.Fatalf("poll %d %s", response.Code, response.Body.String())
	}
}

func TestImageSubmitAndPollUseGateway(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"task_id":"img-task-1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"status":"SUCCESS","url":"https://cdn.example.com/out.jpg"}}`))
	}))
	defer server.Close()

	modelClient := server.Client()

	dbPath := filepath.Join(t.TempDir(), "images.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE "ImageTask" (
		"id" TEXT, "workspaceId" TEXT, "productId" TEXT, "prompt" TEXT, "taskId" TEXT, "status" TEXT,
		"resultUrl" TEXT, "failReason" TEXT, "model" TEXT, "mediaType" TEXT, "size" TEXT, "quality" TEXT,
		"idempotencyKey" TEXT, "createdAt" TEXT, "updatedAt" TEXT, "canvasProjectId" TEXT, "routeFingerprint" TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + dbPath, NodeEnv: "development"}), modelClient)
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"gpt-image-2","customApiKey":"secret","customBaseUrl":"`+server.URL+`"}`)))
	if created.Code != http.StatusOK || !strings.Contains(created.Body.String(), `"taskId":"img-task-1"`) || !strings.Contains(created.Body.String(), `"status":"IN_PROGRESS"`) {
		t.Fatalf("submit %d %s", created.Code, created.Body.String())
	}
	polled := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodGet, "/api/generate/image?taskId=img-task-1", nil)
	request.Header.Set("x-custom-base-url", server.URL)
	request.Header.Set("x-custom-api-key", "secret")
	handler.ServeHTTP(polled, request)
	if polled.Code != http.StatusOK || !strings.Contains(polled.Body.String(), `"status":"SUCCESS"`) || !strings.Contains(polled.Body.String(), "https://cdn.example.com/out.jpg") {
		t.Fatalf("poll %d %s", polled.Code, polled.Body.String())
	}
}

const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func TestImageEditSubmitsMultipart(t *testing.T) {
	expected, err := base64.StdEncoding.DecodeString(tinyPNG)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
			t.Errorf("content-type %s", r.Header.Get("Content-Type"))
		}
		raw, readErr := io.ReadAll(r.Body)
		if readErr != nil {
			t.Error(readErr)
			return
		}
		form, formErr := multipart.NewReader(bytes.NewReader(raw), boundaryOf(r.Header.Get("Content-Type"))).ReadForm(8 << 20)
		if formErr != nil {
			t.Errorf("form %v", formErr)
			return
		}
		if form.Value["model"][0] != "gpt-image-2" || form.Value["prompt"][0] != "改封面" {
			t.Errorf("fields %#v", form.Value)
		}
		if _, ok := form.Value["image"]; ok {
			t.Errorf("image must be a file, got %v", form.Value["image"])
		}
		files := form.File["image"]
		if len(files) != 1 || files[0].Header.Get("Content-Type") != "image/png" {
			t.Errorf("files %#v", files)
			return
		}
		opened, openErr := files[0].Open()
		if openErr != nil {
			t.Error(openErr)
			return
		}
		defer opened.Close()
		got, _ := io.ReadAll(opened)
		if !bytes.Equal(got, expected) {
			t.Errorf("image bytes %d", len(got))
		}
		_, _ = w.Write([]byte(`{"task_id":"edit-1"}`))
	}))
	defer server.Close()

	modelClient := server.Client()

	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}), modelClient)
	response := httptest.NewRecorder()
	body := `{"prompt":"改封面","model":"gpt-image-2","size":"1024x1024","quality":"high","customApiKey":"secret","customBaseUrl":"` + server.URL + `","images":["data:image/png;base64,` + tinyPNG + `"]}`
	handler.ServeHTTP(response, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(body)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"taskId":"edit-1"`) {
		t.Fatalf("submit %d %s", response.Code, response.Body.String())
	}
}

func TestImageGenerationStaysJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content-type %s", r.Header.Get("Content-Type"))
		}
		raw, _ := io.ReadAll(r.Body)
		if !bytes.Contains(raw, []byte(`"prompt":"一只猫"`)) || bytes.Contains(raw, []byte(`"image"`)) {
			t.Errorf("body %s", raw)
		}
		_, _ = w.Write([]byte(`{"task_id":"json-1"}`))
	}))
	defer server.Close()

	modelClient := server.Client()

	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}), modelClient)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"gpt-image-2","customApiKey":"secret","customBaseUrl":"`+server.URL+`"}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"taskId":"json-1"`) {
		t.Fatalf("submit %d %s", response.Code, response.Body.String())
	}
}

func TestImageEditRejectsBadDataURL(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	modelClient := server.Client()

	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}), modelClient)
	response := httptest.NewRecorder()
	body := `{"prompt":"改封面","model":"gpt-image-2","customApiKey":"secret","customBaseUrl":"` + server.URL + `","images":["data:image/png;base64,%%%"]}`
	handler.ServeHTTP(response, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(body)))
	if hits != 0 || response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "第 1 张参考图无法读取") {
		t.Fatalf("hits %d status %d body %s", hits, response.Code, response.Body.String())
	}
}

func imageTaskDatabase(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "images.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE "ImageTask" (
		"id" TEXT, "workspaceId" TEXT, "productId" TEXT, "prompt" TEXT, "taskId" TEXT, "status" TEXT,
		"resultUrl" TEXT, "failReason" TEXT, "model" TEXT, "mediaType" TEXT, "size" TEXT, "quality" TEXT,
		"idempotencyKey" TEXT, "createdAt" TEXT, "updatedAt" TEXT, "canvasProjectId" TEXT, "routeFingerprint" TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(submissionSchemaForTest(t)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	return dbPath
}

func boundaryOf(contentType string) string {
	_, value, _ := strings.Cut(contentType, "boundary=")
	return strings.Trim(value, `"`)
}

func TestNativeQwenImageRejectsNonDashscopeGateway(t *testing.T) {
	called := false

	modelClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, errors.New("unexpected upstream request")
	})}

	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}), modelClient)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"qwen-image-3.0-pro","customApiKey":"secret","customBaseUrl":"https://ai.comfly.org"}`)))
	if response.Code != http.StatusBadRequest || called {
		t.Fatalf("status %d called %v body %s", response.Code, called, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"submissionRejected":true`) || !strings.Contains(response.Body.String(), "千问原生生图接口") {
		t.Fatalf("body %s", response.Body.String())
	}
}

func TestGatewayQwenImageIsNotForcedToDashscope(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"令牌不合法"}}`))
	}))
	defer server.Close()

	modelClient := server.Client()

	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}), modelClient)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"qwen-image","customApiKey":"secret","customBaseUrl":"`+server.URL+`"}`)))
	if !called || strings.Contains(response.Body.String(), "千问原生生图接口") {
		t.Fatalf("status %d called %v body %s", response.Code, called, response.Body.String())
	}
}

func TestComflyImageNoOriginIsRejectedWithoutAnotherSubmission(t *testing.T) {
	cfg := config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}

	calls := 0
	modelClient := &http.Client{Transport: specializedTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "ai.comfly.org" || r.URL.Path != "/v1/images/generations" || r.URL.Query().Get("async") != "true" {
			t.Fatalf("unexpected submit: %s", r.URL)
		}
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"当前模型分组没可用源站，请稍后再试 (request id: fixture)","retryable":false}}`))}, nil
	})}
	handler := modelTestHandler(Image(cfg), modelClient)
	submit := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(`{"model":"gpt-image-2","prompt":"画一只猫","size":"1536x2048"}`))
	submit.Header.Set("x-custom-base-url", "https://ai.comfly.org")
	submit.Header.Set("x-custom-api-key", "fixture-key")
	submit.Header.Set("x-idempotency-key", "comfly-no-origin")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, submit)
	if !strings.Contains(w.Body.String(), `"submissionRejected":true`) || calls != 1 {
		t.Fatalf("submit should be rejected after one call: %d %s; calls=%d", w.Code, w.Body, calls)
	}
	poll := httptest.NewRecorder()
	handler.ServeHTTP(poll, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodGet, "/api/generate/image?taskKey=comfly-no-origin", nil))
	if !strings.Contains(poll.Body.String(), `"status":"FAILURE"`) || calls != 1 {
		t.Fatalf("receipt should remain failed: %d %s; calls=%d", poll.Code, poll.Body, calls)
	}
}

func TestImageUpstreamRejectionReturns400WithSubmissionRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_request","message":"令牌不合法","type":"new_api_error"}}`))
	}))
	defer server.Close()

	modelClient := server.Client()

	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}), modelClient)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"gpt-image-2","customApiKey":"invalid-key","customBaseUrl":"`+server.URL+`"}`)))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got %d", response.Code)
	}
	body := response.Body.String()
	if !strings.Contains(body, `"submissionRejected":true`) || !strings.Contains(body, "令牌不合法") {
		t.Fatalf("expected submissionRejected and upstream error message, got %s", body)
	}
}

func TestImageTaskKeySeesPendingSubmission(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			once.Do(func() { close(started) })
			<-release
			_, _ = w.Write([]byte(`{"task_id":"img-later"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	modelClient := server.Client()

	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}), modelClient)
	created := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"gpt-image-2","customApiKey":"secret","customBaseUrl":"`+server.URL+`"}`))
	request.Header.Set("x-idempotency-key", "idem-pending")
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(created, request)
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("upstream submit did not start")
	}
	found := httptest.NewRecorder()
	handler.ServeHTTP(found, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodGet, "/api/generate/image?taskKey=idem-pending", nil))
	if found.Code != http.StatusOK || !strings.Contains(found.Body.String(), `"submissionPending":true`) || !strings.Contains(found.Body.String(), `"status":"IN_PROGRESS"`) || strings.Contains(found.Body.String(), "尚未找到原任务记录") {
		t.Fatalf("pending %d %s", found.Code, found.Body.String())
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("submit did not finish")
	}
	if created.Code != http.StatusOK || !strings.Contains(created.Body.String(), `"taskId":"img-later"`) {
		t.Fatalf("submit %d %s", created.Code, created.Body.String())
	}
}

func TestImageTaskKeyReturnsUpstreamFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"尺寸不合法"}}`))
	}))
	defer server.Close()

	modelClient := server.Client()

	handler := modelTestHandler(Image(config.Config{DatabaseURL: "file:" + imageTaskDatabase(t), NodeEnv: "development"}), modelClient)
	created := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodPost, "/api/generate/image", strings.NewReader(`{"prompt":"一只猫","model":"gpt-image-2","customApiKey":"secret","customBaseUrl":"`+server.URL+`"}`))
	request.Header.Set("x-idempotency-key", "idem-fail")
	handler.ServeHTTP(created, request)
	if created.Code != http.StatusBadRequest || !strings.Contains(created.Body.String(), "尺寸不合法") {
		t.Fatalf("submit %d %s", created.Code, created.Body.String())
	}
	found := httptest.NewRecorder()
	handler.ServeHTTP(found, httptest.NewRequestWithContext(gateway.WithModelHTTP(context.Background(), modelClient), http.MethodGet, "/api/generate/image?taskKey=idem-fail", nil))
	body := found.Body.String()
	if found.Code != http.StatusOK || !strings.Contains(body, `"status":"FAILURE"`) || !strings.Contains(body, "尺寸不合法") || strings.Contains(body, "尚未找到原任务记录") {
		t.Fatalf("key %d %s", found.Code, body)
	}
}
