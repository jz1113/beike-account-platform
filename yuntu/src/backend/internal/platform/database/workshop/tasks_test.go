package workshop

import (
	"beike.local/cloud/src/backend/internal/platform/storage"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestListImageTasksTruncatesAndFilters(t *testing.T) {
	db, err := database.OpenWrite(filepath.Join(t.TempDir(), "tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE "ImageTask" (
		"id" TEXT PRIMARY KEY, "workspaceId" TEXT NOT NULL, "productId" TEXT, "prompt" TEXT NOT NULL,
		"taskId" TEXT, "status" TEXT NOT NULL, "resultUrl" TEXT, "failReason" TEXT, "model" TEXT,
		"mediaType" TEXT, "size" TEXT, "quality" TEXT, "createdAt" TEXT NOT NULL, "canvasProjectId" TEXT, "expiredHistoryUrl" TEXT, "historyRemoved" INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE "Product" (
		"id" TEXT PRIMARY KEY, "workspaceId" TEXT NOT NULL, "platform" TEXT NOT NULL, "title" TEXT, "picUrl" TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	longPrompt := strings.Repeat("甲", 130)
	if _, err := db.Exec(`INSERT INTO "Product" ("id","workspaceId","platform","title") VALUES ('p1','local','jd','手机')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "ImageTask" ("id","workspaceId","productId","prompt","status","failReason","createdAt") VALUES
		('a','local','p1',?,'FAILURE',?,'2026-02-01T00:00:00.000Z'),
		('b','local',NULL,'别的提示词','SUCCESS',NULL,'2026-01-01T00:00:00.000Z')`, longPrompt, strings.Repeat("乙", 130)); err != nil {
		t.Fatal(err)
	}
	_, tasks, err := ListImageTasks(context.Background(), db, "local", TaskQuery{Search: "甲", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0]["id"] != "a" || tasks[0]["promptSnippet"] == longPrompt {
		t.Fatalf("tasks %#v", tasks)
	}
	if snippet, _ := tasks[0]["promptSnippet"].(string); !strings.HasSuffix(snippet, "…") || len([]rune(snippet)) != 121 {
		t.Fatalf("snippet %q", snippet)
	}
}

func TestRemoveImageTasksKeepsReferencedMedia(t *testing.T) {
	db, err := database.OpenWrite(filepath.Join(t.TempDir(), "tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE "ImageTask" (
		"id" TEXT PRIMARY KEY, "workspaceId" TEXT NOT NULL, "taskId" TEXT, "status" TEXT NOT NULL,
		"resultUrl" TEXT, "prompt" TEXT NOT NULL, "createdAt" TEXT NOT NULL, "idempotencyKey" TEXT, "mediaType" TEXT,
		"expiredHistoryUrl" TEXT, "failReason" TEXT, "historyRemoved" INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "ImageTask" ("id","workspaceId","taskId","status","resultUrl","prompt","createdAt") VALUES
		('a','local','task-a','SUCCESS','/storage/azhuo/a.jpg','提示','2026-01-01T00:00:00.000Z'),
		('b','local','a','SUCCESS','/storage/azhuo/a.jpg','提示','2026-01-02T00:00:00.000Z'),
		('c','local','task-c','FAILURE','/storage/azhuo/c.jpg','提示','2026-01-03T00:00:00.000Z'),
		('d','other','task-d','SUCCESS','/storage/azhuo/a.jpg','提示','2026-01-04T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	result, err := RemoveImageTasks(context.Background(), db, "local", TaskRemovalSelection{IDs: []string{"a"}, RecordIDs: []string{"a"}}, nil, storage.MediaReviewQueue(root, "local"), false)
	if err != nil || result.Count != 1 || result.MediaCleanup.Skipped != 1 || result.MediaCleanup.Deferred != 0 {
		t.Fatalf("referenced %#v err %v", result, err)
	}
	result, err = RemoveImageTasks(context.Background(), db, "local", TaskRemovalSelection{RecordIDs: []string{"a"}}, nil, nil, false)
	if err != nil || result.Count != 0 {
		t.Fatalf("retry removed another task: %#v err %v", result, err)
	}
	result, err = RemoveImageTasks(context.Background(), db, "local", TaskRemovalSelection{Failed: true}, nil, storage.MediaReviewQueue(root, "local"), false)
	if err != nil || result.Count != 1 || result.MediaCleanup.Deferred != 1 {
		t.Fatalf("failed %#v err %v", result, err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "local"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("reviews %v err %v", entries, err)
	}
	var left int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "ImageTask" WHERE "workspaceId" = 'other'`).Scan(&left); err != nil || left != 1 {
		t.Fatalf("other workspace %d err %v", left, err)
	}
}

func TestListDeconstructJobsOmitsItemPayload(t *testing.T) {
	db, err := database.OpenWrite(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE "DeconstructJob" (
		"jobId" TEXT NOT NULL, "workspaceId" TEXT NOT NULL, "status" TEXT NOT NULL, "configJson" TEXT NOT NULL,
		"concurrency" INTEGER NOT NULL, "reviewBeforeSave" INTEGER NOT NULL, "error" TEXT,
		"createdAt" TEXT NOT NULL, "updatedAt" TEXT NOT NULL, "finishedAt" TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE "DeconstructJobItem" (
		"workspaceId" TEXT NOT NULL, "jobId" TEXT NOT NULL, "position" INTEGER NOT NULL,
		"inputJson" TEXT NOT NULL, "status" TEXT NOT NULL, "progressJson" TEXT, "resultJson" TEXT,
		"error" TEXT, "startedAt" TEXT, "finishedAt" TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "DeconstructJob" ("jobId","workspaceId","status","configJson","concurrency","reviewBeforeSave","createdAt","updatedAt") VALUES
		('running-job','local','running','{"model":"vision"}',2,1,'2026-01-01T00:00:00.000Z','2026-01-01T00:00:00.000Z'),
		('done-job','local','completed','{"model":"vision"}',1,0,'2026-02-01T00:00:00.000Z','2026-02-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "DeconstructJobItem" ("workspaceId","jobId","position","inputJson","status","resultJson") VALUES
		('local','done-job',0,'{"id":"item","customSubCategories":["x"]}','completed','{"ok":true,"data":{"secret":1}}')`); err != nil {
		t.Fatal(err)
	}
	jobs, err := ListDeconstructJobs(context.Background(), db, "local", "")
	if err != nil || len(jobs) != 2 || jobs[0]["jobId"] != "running-job" {
		t.Fatalf("jobs %#v err %v", jobs, err)
	}
	done := jobs[1]
	items, _ := done["items"].([]any)
	item, _ := items[0].(map[string]any)
	result, _ := item["result"].(map[string]any)
	if _, hidden := item["customSubCategories"]; hidden || result["data"] != nil {
		t.Fatalf("item %#v", item)
	}
}

func TestImageTaskDoesNotJoinCrossWorkspaceProduct(t *testing.T) {
	db, err := database.OpenWrite(filepath.Join(t.TempDir(), "tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE "ImageTask" (
		"id" TEXT PRIMARY KEY, "workspaceId" TEXT NOT NULL, "productId" TEXT, "prompt" TEXT NOT NULL,
		"taskId" TEXT, "status" TEXT NOT NULL, "resultUrl" TEXT, "failReason" TEXT, "model" TEXT,
		"mediaType" TEXT, "size" TEXT, "quality" TEXT, "createdAt" TEXT NOT NULL, "canvasProjectId" TEXT, "expiredHistoryUrl" TEXT, "historyRemoved" INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE "Product" (
		"id" TEXT PRIMARY KEY, "workspaceId" TEXT NOT NULL, "platform" TEXT NOT NULL, "title" TEXT, "picUrl" TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "Product" ("id","workspaceId","platform","title","picUrl") VALUES ('p-other','ws-other','jd','他人隐私商品','https://example.com/secret.jpg')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "ImageTask" ("id","workspaceId","productId","prompt","taskId","status","createdAt") VALUES ('t1','ws-mine','p-other','测试','task-1','SUCCESS','2026-02-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	_, tasks, err := ListImageTasks(context.Background(), db, "ws-mine", TaskQuery{Page: 1, PageSize: 20})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("list err=%v tasks=%#v", err, tasks)
	}
	if tasks[0]["product"] != nil {
		t.Fatalf("cross-workspace product leaked in ListImageTasks: %#v", tasks[0]["product"])
	}
	found, ok, err := FindImageTask(context.Background(), db, "ws-mine", "t1")
	if err != nil || !ok {
		t.Fatalf("find err=%v ok=%v", err, ok)
	}
	if found["product"] != nil {
		t.Fatalf("cross-workspace product leaked in FindImageTask: %#v", found["product"])
	}
}
