package generate

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/assets"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database/workshop"
)

func TestVideoHistoryRemovalPreservesOperation(t *testing.T) {
	cfg, db := platformVideoTestDatabase(t)
	const workspace = "video-owner"
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"task_id":"video-%d"}`, calls.Add(1))
	}))
	defer provider.Close()
	handler := modelTestHandler(Video(cfg), provider.Client())
	for _, stage := range []string{"active", "completed"} {
		t.Run(stage, func(t *testing.T) {
			before := calls.Load()
			key := "history-" + stage
			post := func() *httptest.ResponseRecorder {
				return videoSubmissionTestPost(handler, provider.URL, key, "海边", workspace)
			}
			created := post()
			var receipt struct{ RecordID, TaskID string }
			if created.Code != http.StatusOK || json.Unmarshal(created.Body.Bytes(), &receipt) != nil || receipt.RecordID == "" || receipt.TaskID == "" {
				t.Fatalf("video submit: %d %s", created.Code, created.Body)
			}
			if stage == "completed" {
				scope := taskScope{workspace: workspace, media: "video", recordID: receipt.RecordID}
				if err := updateTaskTerminal(t.Context(), db, scope, receipt.TaskID, "SUCCESS", "/storage/video.mp4", "", ""); err != nil {
					t.Fatal(err)
				}
			}
			removed, err := workshop.RemoveImageTasks(t.Context(), db, workspace, workshop.TaskRemovalSelection{RecordIDs: []string{receipt.RecordID}}, nil, nil, false)
			if err != nil || removed.Count != 1 {
				t.Fatalf("history removal: %+v %v", removed, err)
			}
			if _, visible, err := workshop.FindImageTask(t.Context(), db, workspace, receipt.RecordID); err != nil || visible {
				t.Fatalf("history still visible: %v %v", visible, err)
			}
			repeated := post()
			if calls.Load() != before+1 || !strings.Contains(repeated.Body.String(), receipt.RecordID) {
				t.Fatalf("old video key dispatched again: %d %s calls=%d", repeated.Code, repeated.Body, calls.Load())
			}
			recovered := videoSubmissionTestGet(handler, key, workspace)
			if !strings.Contains(recovered.Body.String(), receipt.TaskID) || recovered.Code != http.StatusOK {
				t.Fatalf("original provider receipt lost: %d %s", recovered.Code, recovered.Body)
			}
			if stage == "completed" && (repeated.Code != http.StatusGone || strings.Contains(recovered.Body.String(), "/storage/video.mp4")) {
				t.Fatalf("removed terminal video leaked: %d %s", repeated.Code, recovered.Body)
			}
			if stage == "active" {
				scope := taskScope{workspace: workspace, media: "video", recordID: receipt.RecordID}
				if err := updateTaskTerminal(t.Context(), db, scope, receipt.TaskID, "SUCCESS", "/storage/finished.mp4", "", ""); err != nil {
					t.Fatal(err)
				}
				if _, imageCount, err := assets.ExpireImages(t.Context(), cfg, time.Now().Add(25*time.Hour), false); err != nil || imageCount != 0 {
					t.Fatalf("hidden video counted as an expired image: %d %v", imageCount, err)
				}
				if replay := post(); replay.Code != http.StatusGone || calls.Load() != before+1 {
					t.Fatalf("compacted video receipt: %d calls=%d", replay.Code, calls.Load())
				}
			}
		})
	}
}

func TestImageHistoryRemovalPreservesOperation(t *testing.T) {
	cfg, db := platformVideoTestDatabase(t)
	var submits, polls atomic.Int32
	var unknown atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			number := submits.Add(1)
			if unknown.Load() {
				fmt.Fprint(w, `{}`)
				return
			}
			fmt.Fprintf(w, `{"task_id":"provider-%d"}`, number)
			return
		}
		polls.Add(1)
		fmt.Fprintf(w, `{"status":"SUCCESS","url":"data:image/png;base64,%s"}`, tinyPNG)
	}))
	defer server.Close()
	handler := modelTestHandler(Image(cfg), server.Client())

	for _, stage := range []string{"active", "unknown", "completed", "retention"} {
		t.Run(stage, func(t *testing.T) {
			const workspace = "owner"
			key := "original-" + stage
			before := submits.Load()
			unknown.Store(stage == "unknown")
			payload := serviceImagePayload(server.URL)
			payload["clientTaskId"] = key
			post := func(headerKey string) (int, map[string]any) {
				body, err := json.Marshal(payload)
				if err != nil {
					t.Fatal(err)
				}
				request := httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(string(body)))
				request = request.WithContext(httpx.WithWorkspace(request.Context(), workspace))
				request.Header.Set("x-idempotency-key", headerKey)
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, request)
				var result map[string]any
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				return response.Code, result
			}
			recover := func() map[string]any {
				return imageReceiptRequest(t, handler, http.MethodGet, workspace, key, payload)
			}
			if code, body := post("different-key"); code != http.StatusBadRequest || body["submissionRejected"] != true || submits.Load() != before {
				t.Fatalf("conflicting task keys: %d %v calls=%d", code, body, submits.Load())
			}
			payload["clientTaskId"] = 42
			if code, body := post(""); code != http.StatusBadRequest || body["submissionRejected"] != true || submits.Load() != before {
				t.Fatalf("invalid task key: %d %v calls=%d", code, body, submits.Load())
			}
			payload["clientTaskId"] = key
			code, submitted := post("")
			id, _ := submitted["recordId"].(string)
			if stage == "unknown" {
				if code != http.StatusBadGateway || submitted["submissionUnknown"] != true {
					t.Fatalf("unknown provider reply: %d %v", code, submitted)
				}
			} else if code != http.StatusOK {
				t.Fatalf("submit: %d %v", code, submitted)
			}
			if submitted["taskKey"] != key || id == "" {
				t.Fatalf("body-only submission: %d %v", code, submitted)
			}
			if stage == "completed" || stage == "retention" {
				if result := recover(); result["status"] != "SUCCESS" {
					t.Fatalf("original receipt: %v", result)
				}
			}
			if stage == "retention" {
				if _, err := db.Exec(`UPDATE ImageTask SET updatedAt = ? WHERE id=?`, time.Now().Add(-48*time.Hour).UTC().Format(time.RFC3339Nano), id); err != nil {
					t.Fatal(err)
				}
				if _, records, err := assets.ExpireImages(t.Context(), cfg, time.Now(), false); err != nil || records != 1 {
					t.Fatalf("expired records=%d err=%v", records, err)
				}
			} else {
				request := httptest.NewRequest(http.MethodDelete, "/api/assets/tasks?id="+id, nil)
				request = request.WithContext(httpx.WithWorkspace(request.Context(), workspace))
				response := httptest.NewRecorder()
				assets.DeleteTasks(cfg).ServeHTTP(response, request)
				if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"count":1`) {
					t.Fatalf("delete: %d %s", response.Code, response.Body)
				}
			}
			if _, visible, err := workshop.FindImageTask(t.Context(), db, workspace, id); err != nil || visible {
				t.Fatalf("removed history visible=%v err=%v", visible, err)
			}
			delete(payload, "clientTaskId")
			payload["idempotencyKey"] = key
			code, repeated := post("")
			if repeated["recordId"] != id || repeated["reused"] != true || submits.Load() != before+1 {
				t.Fatalf("original key was lost: %d %v calls=%d", code, repeated, submits.Load())
			}
			if stage == "active" {
				if result := recover(); result["status"] != "SUCCESS" || result["recordId"] != id {
					t.Fatalf("hidden active task could not settle: %v", result)
				}
			} else if stage == "unknown" {
				if result := recover(); code != http.StatusServiceUnavailable || result["submissionUnknown"] != true || result["retryable"] != false {
					t.Fatalf("hidden unknown receipt: %d %v", code, result)
				}
			} else {
				if code != http.StatusGone || repeated["resultUrl"] != nil || recover()["retryable"] != false {
					t.Fatalf("removed terminal receipt: %d %v", code, repeated)
				}
				scope := taskScope{workspace: workspace, media: "image", recordID: id}
				late := polledTaskBody(t.Context(), cfg, scope, submitted["taskId"].(string), gateway.MediaPollResult{Status: "SUCCESS", Result: "/late.png"}, nil, "")
				if late["retryable"] != false || late["resultUrl"] != nil || late["success"] != false {
					t.Fatalf("late provider reply restored a deleted result: %v", late)
				}
				beforePoll := polls.Load()
				request := httptest.NewRequest(http.MethodGet, "/api/generate/image?taskId="+submitted["taskId"].(string), nil)
				request = request.WithContext(httpx.WithWorkspace(request.Context(), workspace))
				request.Header.Set("x-task-record-id", id)
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, request)
				if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "历史已删除") || polls.Load() != beforePoll {
					t.Fatalf("removed result reached provider: %d %s polls=%d", response.Code, response.Body, polls.Load())
				}
			}
		})
	}
}
