package generate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
)

func TestVideoUnknownSubmissionReconcilesTerminalWithoutResubmit(t *testing.T) {
	cases := []struct {
		name, upstream, status, result string
		withUsage                      bool
	}{
		{"success", `{"status":"SUCCESS","video_url":"https://cdn.example/finished.mp4","usage":{"total_tokens":12}}`, "SUCCESS", "https://cdn.example/finished.mp4", true},
		{"failure", `{"status":"FAILED","fail_reason":"render rejected"}`, "FAILURE", "", false},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			var posts, gets atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					posts.Add(1)
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"task_id":"known-uncertain"}`))
					return
				}
				gets.Add(1)
				_, _ = w.Write([]byte(item.upstream))
			}))
			defer server.Close()
			cfg := videoSubmissionTestConfig(t)
			db, err := openTaskDB(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if item.withUsage {
				if _, err = db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT`); err != nil {
					t.Fatal(err)
				}
			}
			handler := modelTestHandler(Video(cfg), server.Client())
			initial := videoSubmissionTestPost(handler, server.URL, "reconcile", "海边", "local")
			if initial.Code != http.StatusServiceUnavailable {
				t.Fatalf("initial: %d %s", initial.Code, initial.Body.String())
			}
			// Deliberately collide upstream IDs: reconciliation must be scoped to
			// this workspace and video media, not every uncertain record with the ID.
			for _, scope := range []struct{ workspace, media, key string }{{"other", "video", "reconcile"}, {"local", "image", "image-key"}} {
				_, err = insertImageTask(context.Background(), db, scope.workspace, imageTaskDraft{
					Prompt: "untouched", TaskID: "known-uncertain", Status: "SUBMISSION_UNKNOWN", MediaType: scope.media, IdempotencyKey: scope.key,
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			request := httptest.NewRequest(http.MethodGet, "/api/generate/video?taskId=known-uncertain&model=veo3.1", nil)
			request.Header.Set("x-custom-base-url", server.URL)
			request.Header.Set("x-custom-api-key", "secret")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"`+item.status+`"`) {
				t.Fatalf("terminal poll: %d %s", response.Code, response.Body.String())
			}
			row, err := lookupVideoSubmission(request.Context(), cfg, "reconcile")
			if err != nil || row.status != item.status || row.result != item.result {
				t.Fatalf("persisted terminal: %+v %v", row, err)
			}
			var changed int
			err = db.QueryRow(`SELECT count(*) FROM "ImageTask" WHERE ("workspaceId" = 'other' OR "mediaType" = 'image') AND "status" != 'SUBMISSION_UNKNOWN'`).Scan(&changed)
			if err != nil || changed != 0 {
				t.Fatalf("unrelated receipts changed: %d %v", changed, err)
			}
			if item.withUsage && readTaskUsage(context.Background(), db, taskScope{workspace: "local", media: "video"}, "known-uncertain") == "" {
				t.Fatal("terminal usage was not saved")
			}
			keyed := videoSubmissionTestGet(handler, "reconcile", "local")
			if !strings.Contains(keyed.Body.String(), `"submissionOutcome":"accepted"`) || !strings.Contains(keyed.Body.String(), `"status":"`+item.status+`"`) || strings.Contains(keyed.Body.String(), `"submissionRejected":true`) {
				t.Fatalf("reconciled key: %s", keyed.Body.String())
			}
			repeated := videoSubmissionTestPost(handler, server.URL, "reconcile", "海边", "local")
			if repeated.Code != http.StatusOK || posts.Load() != 1 || gets.Load() != 1 {
				t.Fatalf("reconciliation resubmitted: %d %s posts=%d gets=%d", repeated.Code, repeated.Body.String(), posts.Load(), gets.Load())
			}
			// A later conflicting poll cannot overwrite the terminal receipt.
			late := polledTaskBody(request.Context(), cfg, MediaInputFrom(request).taskScope(request.Context(), "video"), "known-uncertain", gateway.MediaPollResult{Status: "FAILURE", Reason: "late response"}, nil, "")
			if late["status"] != row.status || late["resultUrl"] != row.result || late["failReason"] != row.reason {
				t.Fatalf("late poll contradicted stored receipt: %#v", late)
			}
			after, _ := lookupVideoSubmission(request.Context(), cfg, "reconcile")
			if after.status != row.status || after.reason != row.reason || after.result != row.result {
				t.Fatalf("terminal receipt overwritten: before=%+v after=%+v", row, after)
			}
		})
	}
}

func TestVideoUnknownSubmissionStaysUnknownWithoutTerminalEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, taskID := range []string{"known", "pending_placeholder"} {
		_, err := insertImageTask(context.Background(), db, "local", imageTaskDraft{
			Prompt: "uncertain", TaskID: taskID, Status: "SUBMISSION_UNKNOWN", MediaType: "video", IdempotencyKey: taskID,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/api/generate/video", nil)
	polledTaskBody(request.Context(), cfg, MediaInputFrom(request).taskScope(request.Context(), "video"), "known", gateway.ReadVideoPoll(map[string]any{"status": "SUCCESS"}), nil, "")
	polledTaskBody(request.Context(), cfg, MediaInputFrom(request).taskScope(request.Context(), "video"), "known", gateway.MediaPollResult{Status: "SUCCESS"}, nil, "")
	polledTaskBody(request.Context(), cfg, MediaInputFrom(request).taskScope(request.Context(), "video"), "known", gateway.MediaPollResult{Status: "IN_PROGRESS"}, nil, "")
	polledTaskBody(request.Context(), cfg, MediaInputFrom(request).taskScope(request.Context(), "video"), "pending_placeholder", gateway.MediaPollResult{Status: "FAILURE"}, nil, "")
	var changed int
	if err = db.QueryRow(`SELECT count(*) FROM "ImageTask" WHERE "status" != 'SUBMISSION_UNKNOWN'`).Scan(&changed); err != nil || changed != 0 {
		t.Fatalf("uncertain state changed without evidence: %d %v", changed, err)
	}
}

func TestVideoMissingIntentClosesKeyBeforeAllowingRetry(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		_, _ = w.Write([]byte(`{"task_id":"retried"}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	handler := modelTestHandler(Video(cfg), server.Client())
	request := httptest.NewRequest(http.MethodGet, "/api/generate/video?taskKey=before-enqueue&closeMissing=true", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if !strings.Contains(response.Body.String(), `"submissionRejected":true`) {
		t.Fatalf("intent stuck: %s", response.Body.String())
	}
	late := videoSubmissionTestPost(handler, server.URL, "before-enqueue", "海边", "local")
	if late.Code == http.StatusOK || posts.Load() != 0 {
		t.Fatalf("late request dispatched: %d posts=%d", late.Code, posts.Load())
	}
	retry := videoSubmissionTestPost(handler, server.URL, "fresh-retry", "海边", "local")
	if retry.Code != http.StatusOK || posts.Load() != 1 {
		t.Fatalf("retry failed: %d %s", retry.Code, retry.Body.String())
	}
	// Existing accepted receipts are never closed by refresh recovery.
	request = httptest.NewRequest(http.MethodGet, "/api/generate/video?taskKey=fresh-retry&closeMissing=true", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if !strings.Contains(response.Body.String(), `"taskId":"retried"`) {
		t.Fatal(response.Body.String())
	}
}

func TestVideoCloseMissingPreservesUnknownReceipt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("must not contact upstream") }))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = insertImageTask(context.Background(), db, "local", imageTaskDraft{Prompt: "paid", TaskID: "pending_paid", Status: "SUBMISSION_UNKNOWN", MediaType: "video", IdempotencyKey: "paid"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/generate/video?taskKey=paid&closeMissing=true", nil)
	response := httptest.NewRecorder()
	modelTestHandler(Video(cfg), server.Client()).ServeHTTP(response, req)
	if !strings.Contains(response.Body.String(), `"submissionUnknown":true`) || strings.Contains(response.Body.String(), `"submissionRejected":true`) {
		t.Fatal(response.Body.String())
	}
	row, err := lookupVideoSubmission(req.Context(), cfg, "paid")
	if err != nil || row.status != "SUBMISSION_UNKNOWN" {
		t.Fatalf("changed paid receipt: %+v %v", row, err)
	}
}
