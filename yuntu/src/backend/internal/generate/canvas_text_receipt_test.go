package generate

import (
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/submission"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCanvasTextReceiptOriginalKeyReplayAndWorkspace(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"original"}}]}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	handler := modelTestHandler(CanvasText(cfg), server.Client())
	request := func(method, workspace, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/generate/canvas-text?operationKey=original", strings.NewReader(body))
		r = r.WithContext(httpx.WithWorkspace(context.Background(), workspace))
		r.Header.Set("x-idempotency-key", "original")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	body := `{"model":"test","prompt":"original","customBaseUrl":"` + server.URL + `","customApiKey":"mock"}`
	if w := request("POST", "owner", body); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request("POST", "owner", body); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if calls.Load() != 1 {
		t.Fatalf("same operation dispatched %d times", calls.Load())
	}
	if w := request("GET", "owner", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "original") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request("GET", "other", ""); w.Code != 404 {
		t.Fatal("workspace leak", w.Code)
	}
	if w := request("POST", "owner", strings.Replace(body, `"prompt":"original"`, `"prompt":"changed"`, 1)); w.Code != 409 {
		t.Fatal("input conflict accepted", w.Code)
	}
}

func TestCanvasTextReceiptDisconnectAndConcurrentQuery(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		close(started)
		<-release
		if r.Context().Err() != nil {
			t.Error("browser cancellation reached model")
		}
		w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"done"}}]}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	handler := modelTestHandler(CanvasText(cfg), server.Client())
	body := `{"model":"test","prompt":"analyse","customBaseUrl":"` + server.URL + `","customApiKey":"mock"}`
	request := func(ctx context.Context, method string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/generate/canvas-text?operationKey=disconnect", strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("x-idempotency-key", "disconnect")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- request(ctx, "POST") }()
	select {
	case <-started:
	case w := <-done:
		t.Fatal(w.Code, w.Body.String())
	case <-time.After(5 * time.Second):
		t.Fatal("no dispatch")
	}
	cancel()
	for _, method := range []string{"POST", "GET"} {
		if w := request(context.Background(), method); w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	close(release)
	if w := <-done; w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request(context.Background(), "GET"); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

func TestCanvasTextObservationReceiptRecoversWithoutDispatchAfterInterruption(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("recovery dispatched model") }))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	for _, kind := range []string{"canvas-text", "canvas-text-result"} {
		if _, _, err := submission.Claim(gateway.WithModelHTTP(t.Context(), server.Client()), cfg.SQLiteFile(), "owner", kind, "interrupted", "fingerprint"); err != nil {
			t.Fatal(err)
		}
	}
	request := httptest.NewRequest("POST", "/api/generate/canvas-text", nil)
	request = request.WithContext(httpx.WithWorkspace(request.Context(), "owner"))
	request.Header.Set("x-idempotency-key", "interrupted")
	calls := 0
	stage := func(context.Context, string) (int, map[string]any) {
		calls++
		return 200, map[string]any{"success": true, "observation": "known observation", "storyboardEvidence": map[string]any{"duration": 15}}
	}
	for i := 0; i < 2; i++ {
		code, _ := canvasObservationReceipt(cfg, request, map[string]any{"model": "test"}, stage)
		if code != 200 {
			t.Fatal(code)
		}
	}
	r := httptest.NewRequest("GET", "/api/generate/canvas-text?operationKey=interrupted", nil)
	r = r.WithContext(httpx.WithWorkspace(r.Context(), "owner"))
	w := httptest.NewRecorder()
	modelTestHandler(CanvasText(cfg), server.Client()).ServeHTTP(w, r)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "known observation") || !strings.Contains(w.Body.String(), `"submissionUnknown":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if calls != 1 {
		t.Fatal("observation rerun", calls)
	}
}

func TestCanvasTextFinalStageSurvivesOuterSettlementFailure(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"durable result"}}]}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	db, err := database.OpenWrite(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TRIGGER fail_canvas_outer BEFORE UPDATE ON "GenerationSubmission" WHEN OLD.kind='canvas-text' BEGIN SELECT RAISE(ABORT,'injected'); END`); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/generate/canvas-text", strings.NewReader(`{"model":"test","prompt":"analyse","customBaseUrl":"`+server.URL+`","customApiKey":"mock"}`))
	r.Header.Set("x-idempotency-key", "outer-failed")
	w := httptest.NewRecorder()
	modelTestHandler(CanvasText(cfg), server.Client()).ServeHTTP(w, r)
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"submissionUnknown":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	modelTestHandler(CanvasText(cfg), server.Client()).ServeHTTP(w, httptest.NewRequest("GET", "/api/generate/canvas-text?operationKey=outer-failed", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "durable result") {
		t.Fatal(w.Code, w.Body.String())
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestCanvasTextMissingReceiptStorageNeverDispatches(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("called model without durable claim") }))
	defer server.Close()
	cfg := canvasTextTestConfig(t, "development")
	cfg.DatabaseURL = "file:" + filepath.Join(t.TempDir(), "missing", "db.sqlite")
	r := httptest.NewRequest("POST", "/api/generate/canvas-text", strings.NewReader(`{"model":"test","prompt":"analyse"}`))
	r.Header.Set("x-idempotency-key", "original")
	w := httptest.NewRecorder()
	CanvasText(cfg).ServeHTTP(w, r)
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"submissionUnknown":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestCanvasStoryboardLegacyImageRejectionIsTerminalOnRead(t *testing.T) {
	for _, detail := range []string{
		"文本模型 test 调用失败（协议 openai，HTTP 400）：text upstream HTTP 400: You uploaded an unsupported image.",
		"文本模型 test 调用失败（协议 openai，HTTP 400）：text upstream HTTP 400: Your input image may contain content that is not allowed by our content safety system.",
		"文本模型 test 调用失败（协议 openai，HTTP 502）：upstream result unavailable",
	} {
		w := httptest.NewRecorder()
		replyCanvasTextReceipt(w, submission.Receipt{Key: "original", Status: 502, Body: map[string]any{
			"stage": "result", "storyboardEvidence": map[string]any{"duration": 13}, "error": detail, "submissionUnknown": true,
		}})
		wantRejected := !strings.Contains(detail, "result unavailable")
		if w.Code != 502 || strings.Contains(w.Body.String(), `"submissionRejected":true`) != wantRejected ||
			strings.Contains(w.Body.String(), `"submissionUnknown":true`) == wantRejected {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestCanvasTextCloseMissingFencesDelayedSubmission(t *testing.T) {
	handler := CanvasText(canvasTextTestConfig(t, "development"))
	path := "/api/generate/canvas-text"
	closeRequest := httptest.NewRequest("POST", path+"?operationKey=late&closeMissing=1", nil)
	closed := httptest.NewRecorder()
	handler.ServeHTTP(closed, closeRequest)
	if closed.Code != 400 || !strings.Contains(closed.Body.String(), `"submissionClosed":true`) {
		t.Fatalf("close returned %d: %s", closed.Code, closed.Body.String())
	}

	delayed := httptest.NewRequest("POST", path, strings.NewReader(`{"model":"test","prompt":"delayed","clientTaskId":"late"}`))
	delayed.Header.Set("x-idempotency-key", "late")
	replay := httptest.NewRecorder()
	handler.ServeHTTP(replay, delayed)
	if replay.Code != 400 || !strings.Contains(replay.Body.String(), `"submissionClosed":true`) {
		t.Fatalf("delayed submission returned %d: %s", replay.Code, replay.Body.String())
	}
}

func TestCanvasTextUnauthorizedReceiptIsTerminal(t *testing.T) {
	for _, protocol := range []string{"openai", "gemini", "anthropic"} {
		t.Run(protocol, func(t *testing.T) {
			w := httptest.NewRecorder()
			replyCanvasTextReceipt(w, submission.Receipt{Key: "original", Status: 502, Body: map[string]any{
				"stage": "result", "submissionUnknown": true,
				"error": "文本模型 test 调用失败（协议 " + protocol + "，HTTP 401）：text upstream HTTP 401: invalid token",
			}})
			if !strings.Contains(w.Body.String(), `"submissionRejected":true`) || !strings.Contains(w.Body.String(), `"submissionUnknown":false`) {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
	for _, detail := range []string{
		"文本模型 test 调用失败（协议 gemini，HTTP 0）：timeout mentioning HTTP 401",
		"文本模型 test 调用失败（协议 gemini，HTTP 502）：text upstream HTTP 502: invalid token",
	} {
		w := httptest.NewRecorder()
		replyCanvasTextReceipt(w, submission.Receipt{Key: "original", Status: 502, Body: map[string]any{"error": detail, "submissionUnknown": true}})
		if strings.Contains(w.Body.String(), `"submissionRejected":true`) || !strings.Contains(w.Body.String(), `"submissionUnknown":true`) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestCanvasChatUnauthorizedDoesNotStayUnknown(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":{"message":"invalid token"}}`))
	}))
	defer server.Close()
	handler := modelTestHandler(CanvasText(videoSubmissionTestConfig(t)), server.Client())
	body := `{"model":"test","textProtocol":"openai","customBaseUrl":"` + server.URL + `","customApiKey":"mock","messages":[{"role":"user","content":"cover"}]}`
	for _, method := range []string{http.MethodPost, http.MethodGet} {
		r := httptest.NewRequest(method, "/api/generate/canvas-text?operationKey=unauthorized", strings.NewReader(body))
		r.Header.Set("x-idempotency-key", "unauthorized")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 502 || !strings.Contains(w.Body.String(), `"submissionRejected":true`) || strings.Contains(w.Body.String(), `"submissionUnknown":true`) {
			t.Fatal(method, w.Code, w.Body.String())
		}
	}
	if calls.Load() != 1 {
		t.Fatal("recovery called upstream", calls.Load())
	}
}

func TestCanvasTextRateLimitMarksSubmissionRejectedAndPreservesObservation(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit"}}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)

	r := httptest.NewRequest(http.MethodPost, "/api/generate/canvas-text", strings.NewReader(`{"model":"test","prompt":"write","customBaseUrl":"`+server.URL+`","customApiKey":"mock"}`))
	r.Header.Set("x-idempotency-key", "rate-limited")
	w := httptest.NewRecorder()
	modelTestHandler(CanvasText(cfg), server.Client()).ServeHTTP(w, r)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), `"submissionRejected":true`) || calls != 1 {
		t.Fatalf("429 should mark submissionRejected: %d %s calls=%d", w.Code, w.Body.String(), calls)
	}

	if _, _, err := submission.Claim(gateway.WithModelHTTP(t.Context(), server.Client()), cfg.SQLiteFile(), "local", "canvas-text", "obs-preserved", "fp"); err != nil {
		t.Fatal(err)
	}
	if _, owned, err := submission.Claim(gateway.WithModelHTTP(t.Context(), server.Client()), cfg.SQLiteFile(), "local", "canvas-text-observation", "obs-preserved", "fp"); err != nil || !owned {
		t.Fatal(err)
	}
	obsRow, _ := submission.Read(gateway.WithModelHTTP(t.Context(), server.Client()), cfg.SQLiteFile(), "local", "canvas-text-observation", "obs-preserved")
	if err := submission.Finish(gateway.WithModelHTTP(t.Context(), server.Client()), cfg.SQLiteFile(), obsRow, http.StatusOK, map[string]any{"success": true, "observation": "saved obs"}); err != nil {
		t.Fatal(err)
	}
	rootRow, _ := submission.Read(gateway.WithModelHTTP(t.Context(), server.Client()), cfg.SQLiteFile(), "local", "canvas-text", "obs-preserved")
	if err := submission.Finish(gateway.WithModelHTTP(t.Context(), server.Client()), cfg.SQLiteFile(), rootRow, http.StatusBadGateway, map[string]any{"success": false, "submissionUnknown": true, "stage": "result"}); err != nil {
		t.Fatal(err)
	}
	get := httptest.NewRecorder()
	modelTestHandler(CanvasText(cfg), server.Client()).ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/generate/canvas-text?operationKey=obs-preserved", nil))
	if !strings.Contains(get.Body.String(), "saved obs") {
		t.Fatalf("expected observation preserved when root settled 502: %d %s", get.Code, get.Body.String())
	}
}

func TestCanvasTextLegacyObservationOnlyEndsAfterAllReceiptsAreFinal(t *testing.T) {
	cfg := videoSubmissionTestConfig(t)
	handler := CanvasText(cfg)
	key := "legacy-observation"
	receipts := make([]submission.Receipt, 0, 3)
	for _, kind := range []string{"canvas-text-observation", "canvas-text-result", "canvas-text"} {
		row, owned, err := submission.Claim(t.Context(), cfg.SQLiteFile(), "local", kind, key, "fp")
		if err != nil || !owned {
			t.Fatalf("claim %s: %v", kind, err)
		}
		receipts = append(receipts, row)
	}
	for i, row := range receipts {
		body := map[string]any{"success": false, "stage": "observation", "submissionUnknown": true, "error": "05逐镜观察结果待核对，请查询原回执，不要重新分析"}
		if err := submission.Finish(t.Context(), cfg.SQLiteFile(), row, http.StatusBadGateway, body); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/generate/canvas-text?operationKey="+key, nil))
		got := w.Body.String()
		if strings.Contains(got, `"localExecutionEnded":true`) != (i == len(receipts)-1) ||
			!strings.Contains(got, `"submissionUnknown":true`) || strings.Contains(got, `"submissionRejected":true`) {
			t.Fatalf("after %d settled stages: %d %s", i+1, w.Code, got)
		}
	}
}
