package generate

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
)

func sandRequest(t *testing.T, handler http.Handler, base string, values map[string]any, taskID string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if taskID == "" {
		body, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		r = httptest.NewRequest(http.MethodPost, "/api/generate/video", bytes.NewReader(body))
		if values["clientTaskId"] == nil {
			r.Header.Set("x-idempotency-key", "sand-wire")
		}
	} else {
		r = httptest.NewRequest(http.MethodGet, "/api/generate/video?model=magi-2&taskId="+taskID, nil)
	}
	r.Header.Set("x-custom-base-url", base)
	r.Header.Set("x-custom-api-key", "Bearer fixture-key")
	r.Header.Set("x-custom-protocol", "sandai")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestSandVideoWireAndReceipts(t *testing.T) {
	const taskID = "9223372036854775805"
	const assetID = "9223372036854775806"
	const external = "https://example.com/last.png?signature=fixture"
	root := t.TempDir()
	t.Setenv("AZHUO_CACHE_DIR", root)
	_, image := writeViduReferencePNG(t, root, "local/reference.png", color.RGBA{R: 150, A: 255})
	inline := "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	for _, entry := range []struct{ mode, base string }{
		{"text", gateway.SandAIBaseURL},
		{"omni", gateway.SandAIChinaBaseURL},
		{"first_frame", gateway.SandAIBaseURL},
		{"first_last_frame", gateway.SandAIChinaBaseURL},
	} {
		mode, base := entry.mode, entry.base
		t.Run(mode, func(t *testing.T) {
			path := "/v2/generations"
			frames := mode == "first_frame" || mode == "first_last_frame"
			if frames {
				path = "/compatible/ark/api/v3/contents/generations/tasks"
			}
			uploads, submits, reads := 0, 0, 0
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Scheme+"://"+r.URL.Host != base || r.Header.Get("Authorization") != "Bearer fixture-key" {
					t.Fatal("incorrect provider or bearer authorization")
				}
				response := &http.Response{StatusCode: http.StatusOK}
				var reply string
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/v1/assets":
					uploads++
					file, info, err := r.FormFile("file")
					if err != nil {
						t.Fatal("missing multipart file", err)
					}
					defer file.Close()
					data, err := io.ReadAll(file)
					if err != nil || info.Filename != "reference.png" || !bytes.HasPrefix(data, []byte("\x89PNG")) {
						t.Fatal("wrong upload format")
					}
					reply = `{"id":` + assetID + "}"
				case r.Method == http.MethodPost && r.URL.Path == path:
					submits++
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					itemsKey, ratioKey, audioKey, enhanceKey := "parts", "aspectRatio", "generateAudio", "enhancePrompt"
					if frames {
						itemsKey, ratioKey, audioKey, enhanceKey = "content", "ratio", "generate_audio", "enhance_prompt"
					}
					items, ok := body[itemsKey].([]any)
					if !ok || len(body) != 8 || body["model"] != "magi-2" || body["duration"] != float64(12) || body[ratioKey] != "9:16" || body["resolution"] != "1080p" || body[audioKey] != false || body[enhanceKey] != false || body["seed"] != float64(4294967295) {
						t.Fatalf("unexpected wire fields: %#v", body)
					}
					if items[0].(map[string]any)["text"] != "总时长12秒，成片画幅9:16，镜头缓慢推进。" {
						t.Fatal("prompt changed on the wire")
					}
					expected := []map[string]string{}
					switch mode {
					case "omni":
						expected = []map[string]string{{"type": "reference_image", "key": "image", "url": "asset://" + assetID}, {"type": "reference_video", "key": "video", "url": "asset://2"}, {"type": "reference_audio", "key": "audio", "url": "https://example.com/sound.mp3"}}
					case "first_frame", "first_last_frame":
						expected = append(expected, map[string]string{"type": "image_url", "key": "image_url", "role": "first_frame", "url": "asset://" + assetID})
						if mode == "first_last_frame" {
							expected = append(expected, map[string]string{"type": "image_url", "key": "image_url", "role": "last_frame", "url": external})
						}
					}
					if len(items) != len(expected)+1 {
						t.Fatalf("wrong number of references: %v", items)
					}
					for i, want := range expected {
						item := items[i+1].(map[string]any)
						role, _ := item["role"].(string)
						if item["type"] != want["type"] || role != want["role"] || item[want["key"]].(map[string]any)["url"] != want["url"] {
							t.Fatalf("wrong item: %v", item)
						}
					}
					response.StatusCode, reply = http.StatusAccepted, `{"id":"`+taskID+`"}`
					if frames {
						response.StatusCode = http.StatusOK
					}
					if mode == "omni" {
						response.StatusCode = http.StatusBadRequest
						reply = `{"code":"content_policy_violation","message":"Under review","details":{"generation_id":"` + taskID + `"}}`
					}
				case r.Method == http.MethodGet && r.URL.Path == path+"/"+taskID:
					reads++
					media := `"output":{"videoUrl":"https://example.com/out.mp4"}`
					if frames {
						media = `"content":{"video_url":"https://example.com/out.mp4"}`
					}
					if reads == 3 {
						media = strings.ReplaceAll(media, "out.mp4", "out.mp4?signature=fresh")
					}
					if reads == 1 {
						media = `"output":{"videoUrl":null}`
					}
					reply = fmt.Sprintf(`{"id":"%s","status":"succeeded",%s}`, taskID, media)
				default:
					t.Fatalf("unexpected upstream endpoint %s %s", r.Method, r.URL)
				}
				response.Body = io.NopCloser(strings.NewReader(reply))
				return response, nil
			})
			cfg := videoSubmissionTestConfig(t)
			handler := modelTestHandler(Video(cfg), &http.Client{Transport: transport})
			values := map[string]any{"model": "magi-2", "prompt": "总时长12秒，成片画幅9:16，镜头缓慢推进。", "ref_mode": mode, "duration": 12, "aspect_ratio": "9:16", "resolution": "1080P", "seed": 4294967295, "audio": false, "preserve_prompt": true}
			wantUploads := 0
			if mode != "text" {
				wantUploads = 1
				values["images"] = []string{inline}
			}
			if mode == "first_last_frame" {
				values["images"] = []string{"/storage/local/reference.png", external}
			}
			if mode == "omni" {
				values["videos"], values["audios"] = []string{"asset://2"}, []string{"https://example.com/sound.mp3"}
			}
			first := sandRequest(t, handler, base, values, "")
			want := http.StatusOK
			if mode == "omni" {
				want = http.StatusServiceUnavailable
			}
			if first.Code != want || !strings.Contains(first.Body.String(), `"taskId":"`+taskID+`"`) {
				t.Fatalf("create: %d %s", first.Code, first.Body)
			}
			replayed := sandRequest(t, handler, base, values, "")
			if replayed.Code != want || !strings.Contains(replayed.Body.String(), `"reused":true`) || uploads != wantUploads || submits != 1 {
				t.Fatalf("duplicate create or upload: %d / %d / %s", uploads, submits, replayed.Body)
			}
			pending := sandRequest(t, handler, base, nil, taskID)
			if pending.Code != http.StatusOK || !strings.Contains(pending.Body.String(), `"status":"QUERY_FAILED"`) || !strings.Contains(pending.Body.String(), `"retryable":true`) {
				t.Fatalf("unavailable download must be recoverable by original ID: %d %s", pending.Code, pending.Body)
			}
			polled := sandRequest(t, handler, base, nil, taskID)
			if polled.Code != http.StatusOK || !strings.Contains(polled.Body.String(), `"resultUrl":"https://example.com/out.mp4"`) || !strings.Contains(polled.Body.String(), `"status":"SUCCESS"`) || reads != 2 {
				t.Fatalf("poll: %d %s", polled.Code, polled.Body)
			}
			fresh := sandRequest(t, handler, base, nil, taskID)
			if fresh.Code != http.StatusOK || !strings.Contains(fresh.Body.String(), "out.mp4?signature=fresh") || reads != 3 || submits != 1 {
				t.Fatalf("existing success must refresh through the original GET: %d %s", fresh.Code, fresh.Body)
			}
			replayed = sandRequest(t, handler, base, values, "")
			if replayed.Code != http.StatusOK || !strings.Contains(replayed.Body.String(), "out.mp4?signature=fresh") || reads != 3 || submits != 1 {
				t.Fatalf("refreshed URL missing from stored receipt: %d %s", replayed.Code, replayed.Body)
			}
			db, err := openTaskDB(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			_, err = db.Exec(`UPDATE "ImageTask" SET "resultUrl"='/storage/local/out.mp4' WHERE "taskId"=?`, taskID)
			if err != nil {
				t.Fatal(err)
			}
			archived := sandRequest(t, handler, base, nil, taskID)
			if archived.Code != http.StatusOK || !strings.Contains(archived.Body.String(), "/storage/local/out.mp4") || reads != 3 || submits != 1 {
				t.Fatalf("local result must remain readable without upstream: %d %s", archived.Code, archived.Body)
			}
		})
	}
}

func TestSandVideoRejectsUnsupportedFormatsBeforeDispatch(t *testing.T) {
	handler := modelTestHandler(Video(videoSubmissionTestConfig(t)), &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid input reached Sand")
		return nil, nil
	})})
	for i, sample := range []struct {
		key   string
		value any
	}{
		{"duration", nil}, {"duration", ""}, {"duration", "12"}, {"duration", true}, {"duration", -1}, {"duration", 3}, {"duration", 4.5}, {"duration", 31}, {"duration", "adaptive"}, {"aspect_ratio", "adaptive"}, {"aspect_ratio", "2:3"}, {"resolution", "720p"}, {"seed", 4294967296}, {"prompt", "总时长10秒，夕阳西下"}, {"prompt", "成片画幅9:16，夕阳西下"}, {"images", []string{"asset://01"}}, {"videos", []string{"asset://9223372036854775808"}}, {"images", []string{"/storage/other-workspace/file.png"}}, {"videos", []string{"http://example.com/clip.mp4"}},
	} {
		input := map[string]any{"model": "magi-2", "prompt": "风吹过草地", "ref_mode": "omni", "duration": 5, "aspect_ratio": "16:9"}
		input[sample.key] = sample.value
		input["clientTaskId"] = fmt.Sprintf("invalid-%d", i)
		response := sandRequest(t, handler, gateway.SandAIBaseURL, input, "")
		if response.Code != http.StatusBadRequest {
			t.Fatalf("accepted unsupported %s: %v: %s", sample.key, sample.value, response.Body)
		}
	}
}
