package library

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
)

func TestRetiredQueueRejectsSubmissionsAndPreservesOldJobs(t *testing.T) {
	t.Setenv("AZHUO_DATA_DIR", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "jobs.db")
	if err := migrate.Run(dbPath, "", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO "DeconstructJob"
		("id","workspaceId","jobId","inputHash","status","configJson","concurrency","reviewBeforeSave","updatedAt") VALUES
		('local-job','local','old-job','old-hash','queued','{}',4,1,CURRENT_TIMESTAMP),
		('other-job','other','old-job','other-hash','queued','{}',4,1,CURRENT_TIMESTAMP);
		INSERT INTO "DeconstructJobItem"
		("id","workspaceId","jobId","itemId","position","inputJson","status","progressJson","resultJson","updatedAt") VALUES
		('old-result','local','old-job','finished',0,'{"name":"旧图集"}','success','{"stage":"completed","startedAt":1,"updatedAt":2}','{"ok":true,"data":{"prompt":"历史反推结果"}}',CURRENT_TIMESTAMP),
		('old-pending','local','old-job','pending',1,'{"name":"旧待处理项"}','queued',NULL,NULL,CURRENT_TIMESTAMP),
		('other-pending','other','old-job','pending',0,'{"name":"另一工作区"}','queued',NULL,NULL,CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}

	const route = "/api/catalog/assets/deconstruct/jobs"
	cfg := config.Config{DatabaseURL: "file:" + dbPath}
	mux := http.NewServeMux()
	mux.Handle("GET "+route, DeconstructJobs(cfg))
	mux.Handle("POST "+route, DeconstructJobsPost(cfg))
	call := func(method, suffix, workspace, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, route+suffix, strings.NewReader(body))
		req = req.WithContext(httpx.WithWorkspace(req.Context(), workspace))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, suffix, rec.Code, status, rec.Body)
		}
		return rec.Body.String()
	}
	submit := call(http.MethodPost, "", "local", `{"jobId":"new-job","items":[{"id":"new-item","name":"新图集","images":["https://example.test/a.jpg"]}]}`, http.StatusGone)
	if !strings.Contains(submit, `"code":"job_submission_retired"`) {
		t.Fatalf("unexpected retirement response: %s", submit)
	}
	var jobs, items int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM "DeconstructJob"), (SELECT COUNT(*) FROM "DeconstructJobItem")`).Scan(&jobs, &items); err != nil || jobs != 2 || items != 3 {
		t.Fatalf("retired submission changed the queue: jobs=%d items=%d err=%v", jobs, items, err)
	}
	for _, suffix := range []string{"", "?jobId=old-job"} {
		body := call(http.MethodGet, suffix, "local", "", http.StatusOK)
		if !strings.Contains(body, `"jobId":"old-job"`) || !strings.Contains(body, `"stage":"completed"`) || strings.Contains(body, "另一工作区") {
			t.Fatalf("historical job query changed: %s", body)
		}
	}
	stopped := call(http.MethodPost, "", "local", `{"action":"stop","jobId":"old-job"}`, http.StatusOK)
	if !strings.Contains(stopped, `"status":"stopped"`) || !strings.Contains(stopped, "历史反推结果") {
		t.Fatalf("stop did not preserve existing results: %s", stopped)
	}
	detail := call(http.MethodGet, "?jobId=old-job", "other", "", http.StatusOK)
	if !strings.Contains(detail, `"status":"queued"`) || strings.Contains(detail, "历史反推结果") {
		t.Fatalf("stop affected another workspace: %s", detail)
	}
}
