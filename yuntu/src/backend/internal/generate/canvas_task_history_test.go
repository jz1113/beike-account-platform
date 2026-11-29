package generate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database/workshop"
)

func TestImageSubmissionArchivesCanvasProjectForFreshHistoryClients(t *testing.T) {
	cfg, db := platformVideoTestDatabase(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("provider body: %v", err)
		}
		if _, exposed := body["canvasProjectId"]; exposed {
			t.Error("local project ID leaked into the provider request")
		}
		_, _ = w.Write([]byte(`{"task_id":"upstream-canvas-job"}`))
	}))
	defer upstream.Close()
	handler := modelTestHandler(Image(cfg), upstream.Client())
	response := imageChannelRequest(handler, http.MethodPost, "/api/generate/image", upstream.URL, "test-key", "history-operation", "",
		`{"model":"gpt-image-2","prompt":"test","canvasProjectId":"project-画布"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("submit %d %s", response.Code, response.Body)
	}
	var receipt struct{ RecordID string }
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil || receipt.RecordID == "" {
		t.Fatalf("invalid image receipt: %s", response.Body)
	}
	replay := imageChannelRequest(handler, http.MethodPost, "/api/generate/image", upstream.URL, "test-key", "history-operation", "",
		`{"model":"gpt-image-2","prompt":"test"}`)
	if replay.Code != http.StatusOK || readImageArchiveResponse(t, replay)["recordId"] != receipt.RecordID || calls.Load() != 1 {
		t.Fatalf("same operation replayed %d times: %d %s", calls.Load(), replay.Code, replay.Body)
	}
	workspace := workspaceOf(httptest.NewRequest(http.MethodGet, "/", nil))
	ctx := t.Context()
	total, tasks, err := workshop.ListImageTasks(ctx, db, workspace, workshop.TaskQuery{Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(tasks) != 1 || tasks[0]["id"] != receipt.RecordID || tasks[0]["canvasProjectId"] != "project-画布" {
		t.Fatalf("history total=%d tasks=%#v err=%v", total, tasks, err)
	}
	row, ok, err := workshop.FindImageTask(ctx, db, workspace, receipt.RecordID)
	if err != nil || !ok || row["canvasProjectId"] != "project-画布" {
		t.Fatalf("task detail %#v err=%v", row, err)
	}
}
