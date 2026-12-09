package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestComflyImageWireFormats(t *testing.T) {

	for _, tc := range []struct {
		model, path, refs, size, wireModel string
		count                              int
	}{
		{"gpt-image-2.5-flare", "/v1/images/edits", "image", "4K", "", 1},
		{"grok-imagine-image", "/v1/images/edits", "image", "4K", "", 2},
		{"grok-imagine-image-quality", "/v1/images/edits", "images", "4K", "", 2},
		{"gemini-3.1-flash-image", "/v1/images/generations", "image", "512px", "gemini-3.1-flash-image-preview-512px", 2},
		{"gemini-3.1-flash-image", "/v1/images/generations", "image", "2K", "gemini-3.1-flash-image-preview-2k", 2},
		{"gemini-3.1-flash-image", "/v1/images/generations", "image", "4K", "gemini-3.1-flash-image-preview-4k", 2},
		{"gemini-nano-banana-2.1", "/v1/images/generations", "image", "4K", "gemini-nano-banana-2.1", 2},
		{"gemini-nano-banana-3", "/v1/images/generations", "image", "2K", "gemini-nano-banana-3-2k", 2},
		{"gemini-nano-banana-3", "/v1/images/generations", "image", "4K", "gemini-nano-banana-3-4k", 2},
		{"gemini-nano-banana-3-4k", "/v1/images/generations", "image", "4K", "gemini-nano-banana-3-4k", 2},
		{"gemini-3-pro-image", "/v1/images/generations", "image", "1K", "nano-banana-pro", 2},
		{"gemini-3-pro-image", "/v1/images/generations", "image", "2K", "nano-banana-pro-2k", 2},
		{"gemini-3-pro-image", "/v1/images/generations", "image", "4K", "nano-banana-pro-4k", 2},
		{"gemini-3-pro-image-4k", "/v1/images/generations", "image", "4K", "nano-banana-pro-4k", 2},
	} {
		t.Run(tc.model+"/"+tc.size, func(t *testing.T) {
			modelClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				var body map[string]any
				if r.URL.Host != "ai.comfly.org" || r.URL.Path != tc.path || r.URL.RawQuery != "async=true" || r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil || body[tc.refs] == nil {
					t.Fatalf("wrong wire format %s %#v", r.URL.Path, body)
				}
				if tc.count == 2 && len(body[tc.refs].([]any)) != 2 {
					t.Fatal("lost reference", body)
				}
				if tc.wireModel != "" && (body["model"] != tc.wireModel || body["image_size"] != tc.size) {
					t.Fatal("wrong tier", body)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":[{"url":"https://cdn.example/image.png"}]}`))}, nil
			})}
			refs := []string{"https://cdn.example/a.png", "https://cdn.example/b.png"}
			result, err := (openaiImageProtocol{}).Submit(ImageRequest{Ctx: WithModelHTTP(t.Context(), modelClient), Model: tc.model, Base: "https://ai.comfly.org/v1", Prompt: "scene", Size: tc.size, Refs: refs[:tc.count]})
			if err != nil || result.Direct == "" {
				t.Fatal(err, result)
			}
			if result.Adapted.ModelID != tc.model {
				t.Fatalf("lost selected route model: %s", result.Adapted.ModelID)
			}
		})
	}
}

func TestComflyGPTImage2QueuesMultipartOnTheFirstRequest(t *testing.T) {

	calls := 0
	modelClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		if r.URL.Host != "ai.comfly.org" || r.URL.Path != "/v1/images/edits" || r.URL.RawQuery != "async=true" ||
			r.FormValue("model") != "gpt-image-2" || r.FormValue("prompt") != "scene" || len(r.MultipartForm.File["image"]) != 1 {
			t.Fatal("incorrect GPT-Image-2 edit form")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"task_id":"accepted"}`))}, nil
	})}
	ref := "data:image/png;base64," + tinyPNG
	result, err := (openaiImageProtocol{}).Submit(ImageRequest{Ctx: WithModelHTTP(t.Context(), modelClient), Model: "gpt-image-2", Base: "https://ai.comfly.org", Prompt: "scene", Refs: []string{ref}})
	if err != nil || calls != 1 || result.TaskID != "accepted" {
		t.Fatal(err, calls, result.TaskID)
	}
}

func TestComflyImageDoesNotSwitchEndpointsAfterRejection(t *testing.T) {

	calls := []string{}
	modelClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Method+" "+r.URL.String())
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})}
	base := "https://ai.comfly.org/v1"
	protocol := openaiImageProtocol{}
	result, err := protocol.Submit(ImageRequest{Ctx: WithModelHTTP(t.Context(), modelClient), Base: base, Model: "gemini-3-pro-image", Size: "4K", Prompt: "test"})
	if err != nil || result.Status != http.StatusNotFound {
		t.Fatal(result, err)
	}
	if _, _, ok := protocol.Poll(ImagePollRequest{Ctx: WithModelHTTP(t.Context(), modelClient), Base: base, TaskID: "original-id"}); ok {
		t.Fatal("unexpected poll result")
	}
	if len(calls) != 2 || calls[0] != "POST https://ai.comfly.org/v1/images/generations?async=true" ||
		calls[1] != "GET https://ai.comfly.org/v1/images/tasks/original-id" {
		t.Fatalf("unexpected requests: %v", calls)
	}
}

func TestUnifiedVideoAlternatesPreserveInputs(t *testing.T) {
	base := "https://ai.comfly.org"
	for _, model := range []string{"doubao-seedance-2.5", "wan3.0-video-prime", "grok-imagine-video-1.5"} {
		raw := map[string]json.RawMessage{"ref_mode": protocolJSON(t, "first_last_frame"), "images": protocolJSON(t, []string{"first", "last"})}
		a := BuildVideoPayload(model, "shot", raw)
		alternates := VideoAlternateBodies(base, &a, "first_last_frame", nil)
		endpoint := ExpandVideoURLs(base, a.Endpoints, "")
		encoded := alternates[endpoint[len(endpoint)-1]]
		var body map[string]any
		if json.Unmarshal([]byte(encoded), &body) != nil || body["model"] != model || body["prompt"] != "shot" || body["content"] != nil || body["input"] != nil {
			t.Fatal(model, encoded)
		}
		switch a.Family {
		case "seedance":
			if len(body["images"].([]any)) != 2 {
				t.Fatal(body)
			}
		case "wan":
			if body["media"].([]any)[1].(map[string]any)["type"] != "last_frame" {
				t.Fatal(body)
			}
		case "grok-video":
			if body["last_frame"] != "last" || body["images"].([]any)[0] != "first" {
				t.Fatal(body)
			}
		}
	}
	h3 := map[string]any{"task": map[string]any{"id": "h3-task", "status": "succeeded", "content": map[string]any{"url": "https://cdn.example/h3.mp4"}}}
	if ReadVideoTaskID(h3, "minimax") != "h3-task" || ReadVideoPoll(h3).Result != "https://cdn.example/h3.mp4" {
		t.Fatal(h3)
	}
}

func TestComflyEditRecoversOnlyExplicitFormRejection(t *testing.T) {

	for _, tc := range []struct {
		model     string
		message   string
		wantCalls int
	}{
		{"gpt-image-2.5-flare", "failed to parse multipart form", 2},
		{"gpt-image-2.5-sunburst", "failed to parse multipart form", 2},
		{"gpt-image-2.5-flare", "upstream timed out", 1},
	} {
		t.Run(tc.model+"/"+tc.message, func(t *testing.T) {
			calls := 0
			modelClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return &http.Response{StatusCode: 502, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"` + tc.message + `"}}`))}, nil
				}
				if err := r.ParseMultipartForm(1 << 20); err != nil || len(r.MultipartForm.File["image[]"]) != 2 || r.FormValue("prompt") != "scene" {
					t.Fatalf("missing two product references or prompt: %v", err)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"task_id":"accepted"}`))}, nil
			})}
			ref := "data:image/png;base64," + tinyPNG
			result, err := (openaiImageProtocol{}).Submit(ImageRequest{Ctx: WithModelHTTP(t.Context(), modelClient), Model: tc.model, Base: "https://ai.comfly.org", Prompt: "scene", Refs: []string{ref, ref}})
			if err != nil || calls != tc.wantCalls || (tc.wantCalls == 2 && result.TaskID != "accepted") {
				t.Fatal(err, calls, result.TaskID)
			}
		})
	}
}

func TestTransparentImageOutputReachesJSONAndMultipart(t *testing.T) {
	for _, edits := range []bool{false, true} {
		modelClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if edits {
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					t.Fatal(err)
				}
				if r.FormValue("background") != "transparent" || r.FormValue("output_format") != "png" {
					t.Fatal("missing transparent PNG fields on image edit")
				}
			} else {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body["background"] != "transparent" || body["output_format"] != "png" {
					t.Fatalf("missing transparent PNG fields on image generation: %#v", body)
				}
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"task_id":"accepted"}`))}, nil
		})}
		req := ImageRequest{Ctx: WithModelHTTP(t.Context(), modelClient), Model: "gpt-image-2", Base: "https://ai.comfly.org", Prompt: "scene", ImageBackground: "transparent"}
		if edits {
			req.Refs = []string{"data:image/png;base64," + tinyPNG}
		}
		result, err := ImageAdapterFor(req.Base, "").Submit(req)
		if err != nil || result.TaskID != "accepted" {
			t.Fatal(err, result)
		}
	}
}
