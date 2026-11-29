package generate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	"beike.local/cloud/src/backend/internal/httpx"
)

func TestP2OngoingUsageSurvivesDisconnectRestartAndEmptyTerminal(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()
	cfg := videoSubmissionTestConfig(t)
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT; INSERT INTO "ImageTask" (id,workspaceId,mediaType,taskId,status) VALUES ('owned','owner','video','same','IN_PROGRESS'),('other','other','video','same','IN_PROGRESS'),('image','owner','image','same','IN_PROGRESS'),('same-workspace-peer','owner','video','same','IN_PROGRESS')`)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(gateway.WithModelHTTP(t.Context(), s.Client()))
	cancel()
	scope := taskScope{workspace: "owner", media: "video", recordID: "owned"}
	body := polledTaskBody(ctx, cfg, scope, "same", gateway.MediaPollResult{Status: "IN_PROGRESS"}, map[string]any{"usage": map[string]any{"prompt_tokens": 5}}, "")
	if body["usage"] == nil {
		t.Fatal("observed usage dropped", body)
	}
	raw := readTaskUsage(gateway.WithModelHTTP(t.Context(), s.Client()), db, scope, "same")
	if gatewaydomain.DecodeUsage(raw) == nil {
		t.Fatal("ongoing usage was not persisted", raw)
	}
	body = polledTaskBody(gateway.WithModelHTTP(t.Context(), s.Client()), cfg, scope, "same", gateway.MediaPollResult{Status: "SUCCESS", Result: "/original.mp4"}, nil, "")
	if body["usage"] == nil {
		t.Fatal("terminal without usage lost durable usage", body)
	}
	var unrelated int
	if err = db.QueryRow(`SELECT COUNT(*) FROM "ImageTask" WHERE id!='owned' AND usage IS NOT NULL`).Scan(&unrelated); err != nil || unrelated != 0 {
		t.Fatal(unrelated, err)
	}
}

func TestP2ImageHTTPUsageSurvivesPartialUpdatesRestartAndReplay(t *testing.T) {
	var stage atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			w.Write([]byte(`{"task_id":"usage-original"}`))
			return
		}
		switch stage.Add(1) {
		case 1:
			w.Write([]byte(`{"status":"IN_PROGRESS","usage":{"prompt_tokens":5}}`))
		case 2:
			w.Write([]byte(`{"status":"IN_PROGRESS","usage":{"completion_tokens":7,"total_tokens":12}}`))
		default:
			w.Write([]byte(`{"status":"SUCCESS","url":"https://media.example/original.png"}`))
		}
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	raw := `{"prompt":"test","model":"gpt-image-2","clientTaskId":"usage-key","customApiKey":"fake","customBaseUrl":"` + server.URL + `"}`
	post := func() map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "/api/generate/image", strings.NewReader(raw))
		request.Header.Set("x-idempotency-key", "usage-key")
		modelTestHandler(Image(cfg), server.Client()).ServeHTTP(w, request)
		var body map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return body
	}
	initial := post()
	for i, want := range []float64{5, 12, 12} {
		r := httptest.NewRequest("GET", "/api/generate/image?taskId=usage-original&model=gpt-image-2", nil)
		r.Header.Set("x-custom-base-url", server.URL)
		r.Header.Set("x-custom-api-key", "fake")
		w := httptest.NewRecorder()
		modelTestHandler(Image(cfg), server.Client()).ServeHTTP(w, r)
		var body map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if usage := body["usage"].(map[string]any); usage["totalTokens"] != want || body["recordId"] != initial["recordId"] {
			t.Fatal(i, body)
		}
	}
	server.Close()
	w := httptest.NewRecorder()
	modelTestHandler(Image(cfg), server.Client()).ServeHTTP(w, httptest.NewRequest("GET", "/api/generate/image?taskKey=usage-key", nil))
	var recovered map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &recovered) != nil || gatewaydomain.NormalizeUsage(recovered) == nil || gatewaydomain.NormalizeUsage(recovered)["totalTokens"] != float64(12) || stage.Load() != 3 {
		t.Fatal(w.Code, w.Body.String(), stage.Load())
	}
	if replay := post(); replay["usage"].(map[string]any)["totalTokens"] != float64(12) {
		t.Fatal(replay)
	}
}

func TestP2UsageMergeIsCumulativeConcurrentAndRecordScoped(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()
	cfg := videoSubmissionTestConfig(t)
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT; INSERT INTO "ImageTask" (id,workspaceId,mediaType,taskId,status) VALUES ('channel-a','local','image','same','IN_PROGRESS'),('channel-b','local','image','same','IN_PROGRESS')`); err != nil {
		t.Fatal(err)
	}
	scope := taskScope{workspace: "local", media: "image", recordID: "channel-a"}
	var group sync.WaitGroup
	for i := 1; i <= 12; i++ {
		group.Add(1)
		go func(n int) {
			defer group.Done()
			_, err := mergeTaskUsage(gateway.WithModelHTTP(t.Context(), s.Client()), db, scope, "same", gatewaydomain.NormalizeUsage(map[string]any{"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": n, "total_tokens": 5 + n}}))
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	group.Wait()
	body := polledTaskBody(gateway.WithModelHTTP(t.Context(), s.Client()), cfg, scope, "same", gateway.MediaPollResult{Status: "SUCCESS", Result: "/a.png"}, map[string]any{"usage": map[string]any{"total_tokens": 3}}, "")
	usage := body["usage"].(map[string]any)
	if usage["totalTokens"] != float64(17) || usage["promptTokens"] != float64(5) || usage["completionTokens"] != float64(12) {
		t.Fatal(body)
	}
	if raw := readTaskUsage(gateway.WithModelHTTP(t.Context(), s.Client()), db, taskScope{workspace: "local", media: "image", recordID: "channel-b"}, "same"); raw != "" {
		t.Fatal("other channel was charged", raw)
	}
	// Without the immutable record ID, the API cannot guess which channel owns it.
	r := httptest.NewRequest("GET", "/?taskId=same", nil)
	if status, body := checkTaskPollInput(r.Context(), cfg, MediaInputFrom(r), "image", "same"); status != http.StatusConflict {
		t.Fatal("ambiguous task was accepted", status, body)
	}
	r.Header.Set("x-task-record-id", "channel-a")
	if status, body := checkTaskPollInput(r.Context(), cfg, MediaInputFrom(r), "image", "same"); status != 0 {
		t.Fatal(status, body)
	}
	r.Header.Set("x-task-record-id", "unowned")
	if status, body := checkTaskPollInput(r.Context(), cfg, MediaInputFrom(r), "image", "same"); status == 0 {
		t.Fatal("unowned record was accepted", body)
	}
}

func TestP2UsageWriteFailureKeepsObservedReceiptAndReportsUnconfirmedPersistence(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()
	cfg := videoSubmissionTestConfig(t)
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT; INSERT INTO "ImageTask" (id,workspaceId,mediaType,taskId,status) VALUES ('receipt','local','image','task','IN_PROGRESS'); CREATE TRIGGER no_usage BEFORE UPDATE OF "usage" ON "ImageTask" BEGIN SELECT RAISE(ABORT,'full'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	body := polledTaskBody(gateway.WithModelHTTP(t.Context(), s.Client()), cfg, taskScope{workspace: "local", media: "image", recordID: "receipt"}, "task", gateway.MediaPollResult{Status: "IN_PROGRESS"}, map[string]any{"usage": map[string]any{"total_tokens": 7}}, "")
	if body["usage"] == nil || body["usagePersisted"] != false || body["usagePersistenceError"] == nil {
		t.Fatal("storage failure hid observed usage", body)
	}
}

func TestP2ImageFailedKeyRecoveryIncludesStoredUsageAndIdentity(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method == "POST" {
			w.Write([]byte(`{"task_id":"charged-image"}`))
			return
		}
		w.Write([]byte(`{"status":"FAILURE","fail_reason":"paid failure","usage":{"prompt_tokens":5,"completion_tokens":7,"total_tokens":12}}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	// The original tab loses its first response; another observer settles the charged failure.
	post := imageSubmissionPost(modelTestHandler(Image(cfg), server.Client()), server.URL, "lost-first-receipt", "test", "owner")
	var initial map[string]any
	if post.Code != 200 || json.Unmarshal(post.Body.Bytes(), &initial) != nil {
		t.Fatal(post.Code, post.Body.String())
	}
	query := func(path string) map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r = r.WithContext(httpx.WithWorkspace(r.Context(), "owner"))
		r.Header.Set("x-custom-base-url", server.URL)
		r.Header.Set("x-custom-api-key", "test-only")
		w := httptest.NewRecorder()
		modelTestHandler(Image(cfg), server.Client()).ServeHTTP(w, r)
		var body map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return body
	}
	failed := query("/api/generate/image?taskId=charged-image&model=gpt-image-2")
	if failed["status"] != "FAILURE" || gatewaydomain.NormalizeUsage(failed) == nil {
		t.Fatal(failed)
	}
	server.Close()
	for i := 0; i < 2; i++ {
		restored := query("/api/generate/image?taskKey=lost-first-receipt&closeMissing=true")
		if restored["status"] != "FAILURE" || restored["taskId"] != "charged-image" || restored["recordId"] != initial["recordId"] || gatewaydomain.NormalizeUsage(restored) == nil || gatewaydomain.NormalizeUsage(restored)["totalTokens"] != float64(12) {
			t.Fatal(restored)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("terminal recovery called upstream: %d", calls.Load())
	}
}
