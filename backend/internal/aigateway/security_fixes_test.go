package aigateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func TestSharedSafeExternalTransportReusedWithoutLeak(t *testing.T) {
	c1 := NewSafeExternalHTTPClient(10*time.Second, false, true)
	c2 := NewSafeExternalHTTPClient(25*time.Second, false, false)
	if c1.Transport != c2.Transport {
		t.Fatal("NewSafeExternalHTTPClient must reuse package-level singleton strict transport")
	}
	dev1 := NewSafeExternalHTTPClient(10*time.Second, true, true)
	dev2 := NewSafeExternalHTTPClient(25*time.Second, true, true)
	if dev1.Transport != dev2.Transport {
		t.Fatal("NewSafeExternalHTTPClient must reuse package-level singleton dev transport")
	}
	if c1.Transport == dev1.Transport {
		t.Fatal("strict and dev safe transports must remain distinct")
	}
}

func TestProbeSiteInvalidURLNoPanic(t *testing.T) {
	for _, proto := range []string{"sandai_cn", "vidu", "kling"} {
		status, msg, _ := ProbeSite(context.Background(), model.AiProviderSite{
			Name:         "bad-" + proto,
			BaseURL:      "http://example.com/\x7fbad",
			APIKey:       "sk-test",
			ProtocolMode: proto,
		})
		if status != "error" || msg == "" {
			t.Fatalf("proto %s expected error status for invalid URL, got status=%q msg=%q", proto, status, msg)
		}
	}
}

func TestStrictSelfHostAndH3WithRefsSkipPaidPE(t *testing.T) {
	st := openTestStore(t)
	_ = EnsureBuiltinCatalog(st)

	var peHits atomic.Int32
	peSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"expanded prompt"}}]}`))
	}))
	defer peSrv.Close()

	tinyPNG := makeTinyPNG(t, 16, 16)
	var h3Srv *httptest.Server
	h3Srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/images/generations", "/v1/images/edits":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"url": h3Srv.URL + "/v1/files/ok.png", "format": "png"}},
			})
		case "/v1/files/ok.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(tinyPNG)
		case "/v1/videos/generations":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"task_id":"vid_self_1","status":"SUBMITTED"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer h3Srv.Close()

	if _, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "CommercialPE",
		BaseURL:         peSrv.URL,
		APIKey:          "sk-commercial-pe",
		ProtocolMode:    "openai_relay",
		SupportedModels: []string{"gemini-2.5-flash", "gpt-4o-mini"},
		Priority:        100,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("save commercial PE site failed: %v", err)
	}
	selfSiteID, err := st.SaveAiProviderSite(model.AiProviderSite{
		Name:            "SelfHostH3",
		BaseURL:         h3Srv.URL,
		APIKey:          "sk-self-key",
		ProtocolMode:    "minimax_h3",
		SupportedModels: []string{"minimax-h3-image", "ltx-2.3"},
		Priority:        90,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("save selfhost site failed: %v", err)
	}

	// 1. StrictSelfHost=true 生图必须跳过商业 PE 扩写
	if _, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:          "minimax-h3-image",
		Prompt:         "户外冲锋衣实拍",
		SiteID:         selfSiteID,
		StrictSelfHost: true,
	}); err != nil {
		t.Fatalf("StrictSelfHost image generation failed: %v", err)
	}
	if peHits.Load() != 0 {
		t.Fatalf("StrictSelfHost=true must not invoke paid PE LLM, got %d hits", peHits.Load())
	}

	// 2. 非 StrictSelfHost 但纯自建站点且携带参考图（H3 会丢弃 PE 结果）也应跳过商业 PE
	if _, err := SubmitImageGeneration(context.Background(), st, ImageInvokeRequest{
		Model:  "minimax-h3-image",
		Prompt: "户外冲锋衣参考图编辑",
		SiteID: selfSiteID,
		Refs:   []string{"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="},
	}); err != nil {
		t.Fatalf("H3 image generation with refs failed: %v", err)
	}
	if peHits.Load() != 0 {
		t.Fatalf("H3 with refs must not invoke paid PE LLM, got %d hits", peHits.Load())
	}

	// 3. StrictSelfHost=true 视频生成必须跳过商业 PE 扩写（即使上游返回 404，也不得先调用商业 LLM）
	_, _ = SubmitVideoGeneration(context.Background(), st, VideoInvokeRequest{
		Model:          "ltx-2.3",
		Prompt:         "海边日落慢镜头",
		SiteID:         selfSiteID,
		StrictSelfHost: true,
	})
	if peHits.Load() != 0 {
		t.Fatalf("StrictSelfHost=true video generation must not invoke paid PE LLM, got %d hits", peHits.Load())
	}
}

func TestFetchSelfHostImageToOutputsSameOriginVsCrossOrigin(t *testing.T) {
	dataDir := t.TempDir()
	tinyPNG := makeTinyPNG(t, 12, 12)

	var sameAuth atomic.Value
	sameSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sameAuth.Store(r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(tinyPNG)
	}))
	defer sameSrv.Close()

	var crossHits atomic.Int32
	crossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		crossHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(tinyPNG)
	}))
	defer crossSrv.Close()

	// 同源下载应附带 site APIKey 并成功持久化
	saved, err := fetchSelfHostImageToOutputs(context.Background(), dataDir, sameSrv.URL, sameSrv.URL+"/v1/files/ok.png", "sk-selfhost-secret")
	if err != nil || saved == "" {
		t.Fatalf("same-origin fetchSelfHostImageToOutputs failed: saved=%q err=%v", saved, err)
	}
	if got, _ := sameAuth.Load().(string); got != "Bearer sk-selfhost-secret" {
		t.Fatalf("expected same-origin Authorization header, got %q", got)
	}

	// 跨源下载（指向不同端口的回环地址）必须拦截且不发出请求、不泄露 APIKey
	if _, err := fetchSelfHostImageToOutputs(context.Background(), dataDir, sameSrv.URL, crossSrv.URL+"/v1/files/leak.png", "sk-selfhost-secret"); err == nil {
		t.Fatal("expected cross-origin loopback download to be rejected by SSRF validation")
	}
	if crossHits.Load() != 0 {
		t.Fatalf("cross-origin blocked server must never receive request, got %d hits", crossHits.Load())
	}
}

func TestTTSDownloadRejectsCrossOriginLoopbackSSRF(t *testing.T) {
	var hits atomic.Int32
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`[{"text":"secret","start_time":0,"end_time":1000}]`))
	}))
	defer localSrv.Close()

	if _, err := resolveMiniMaxAudioBytes(context.Background(), localSrv.URL+"/audio.mp3", "https://api.minimax.chat"); err == nil || !strings.Contains(err.Error(), "安全校验") {
		t.Fatalf("expected SSRF rejection for cross-origin loopback audio URL, got err=%v", err)
	}
	cues := parseMiniMaxSubtitleNode(context.Background(), map[string]any{
		"subtitle_file": localSrv.URL + "/sub.json",
	}, "https://api.minimax.chat")
	if len(cues) != 0 {
		t.Fatalf("expected no cues from blocked loopback subtitle_file, got %+v", cues)
	}
	if hits.Load() != 0 {
		t.Fatalf("blocked SSRF target must receive 0 requests, got %d", hits.Load())
	}
}
