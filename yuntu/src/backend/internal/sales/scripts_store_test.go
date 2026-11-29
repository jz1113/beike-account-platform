package sales

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

const validScript = `{"title":"开衫穿搭","durationSec":6,"format":"presenter","voiceMode":"none","audioAvailable":true,"shots":[{"start":0,"end":6,"beats":[{"start":0,"end":2,"action":"坐姿看镜头"},{"start":2,"end":6,"action":"起身转身"}]}]}`

func setupSalesTestConfig(t *testing.T) config.Config {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "sales.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := `
CREATE TABLE "SalesReferenceScript" (
  "id" TEXT NOT NULL PRIMARY KEY, "workspaceId" TEXT NOT NULL, "title" TEXT NOT NULL,
  "depthVideoUrl" TEXT NOT NULL DEFAULT '', "depthTaskId" TEXT NOT NULL DEFAULT '', "depthOperationId" TEXT NOT NULL DEFAULT '',
  "videoUrl" TEXT NOT NULL DEFAULT '', "videoHash" TEXT NOT NULL DEFAULT '', "durationSec" REAL NOT NULL DEFAULT 0,
  "format" TEXT NOT NULL DEFAULT 'presenter', "voiceMode" TEXT NOT NULL DEFAULT 'speech', "status" TEXT NOT NULL DEFAULT 'draft',
  "analysisKey" TEXT NOT NULL DEFAULT '', "scriptJson" TEXT NOT NULL, "model" TEXT NOT NULL DEFAULT '', "promptVersion" TEXT NOT NULL DEFAULT '',
  "version" INTEGER NOT NULL DEFAULT 1, "useCount" INTEGER NOT NULL DEFAULT 0, "lastUsedAt" TEXT NOT NULL DEFAULT '',
  "createdAt" TEXT NOT NULL, "updatedAt" TEXT NOT NULL
);
CREATE TABLE "SalesProductionPreset" (
  "id" TEXT NOT NULL PRIMARY KEY, "workspaceId" TEXT NOT NULL, "name" TEXT NOT NULL,
  "category" TEXT NOT NULL DEFAULT 'all', "configJson" TEXT NOT NULL, "isDefault" INTEGER NOT NULL DEFAULT 0,
  "createdAt" TEXT NOT NULL, "updatedAt" TEXT NOT NULL
);
CREATE TABLE "AvatarCharacter" (
  "id" TEXT NOT NULL PRIMARY KEY, "workspaceId" TEXT NOT NULL DEFAULT 'legacy', "name" TEXT NOT NULL,
  "status" INTEGER NOT NULL DEFAULT 1, "coverUrl" TEXT NOT NULL DEFAULT '', "description" TEXT NOT NULL DEFAULT '',
  "createdAt" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO "AvatarCharacter" ("id","workspaceId","name","status","coverUrl","description") VALUES ('avatar_preset_01','legacy','车模·若曦',1,'/a.jpg','带货主播');
CREATE TABLE "AvatarVoice" (
  "id" TEXT NOT NULL PRIMARY KEY, "workspaceId" TEXT NOT NULL DEFAULT 'legacy', "name" TEXT NOT NULL,
  "status" INTEGER NOT NULL DEFAULT 1, "voiceId" TEXT NOT NULL DEFAULT '', "gender" TEXT NOT NULL DEFAULT 'female',
  "tags" TEXT NOT NULL DEFAULT '[]', "sampleAudioUrl" TEXT NOT NULL DEFAULT '', "promptText" TEXT NOT NULL DEFAULT '',
  "createdAt" DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO "AvatarVoice" ("id","workspaceId","name","status","voiceId","gender","tags") VALUES ('voice_preset_01','legacy','稳重男声',1,'v1','male','["沉稳"]');`
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	return config.Config{DatabaseURL: "file:" + dbPath}
}

func TestHistoricalReferenceScriptsRemainReadableAndDeletable(t *testing.T) {
	cfg := setupSalesTestConfig(t)
	db, err := sql.Open("sqlite", cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO "SalesReferenceScript"
		("id","workspaceId","title","videoUrl","videoHash","depthVideoUrl","depthTaskId","depthOperationId","status","scriptJson","version","useCount","createdAt","updatedAt")
		VALUES ('existing','local','历史脚本','/storage/local/reference.mp4','fixture-hash','/storage/local/depth.mp4','depth-task','depth-op','verified',?,2,3,'now','now')`,
		strings.Replace(validScript, `"action":"坐姿看镜头"`, `"action":"坐姿看镜头","previewFrameUrl":"/storage/local/old-preview.jpg"`, 1)); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /api/sales/scripts", Scripts(cfg))
	mux.Handle("DELETE /api/sales/scripts/{id}", ScriptByID(cfg))
	call := func(method, path, workspace string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		req = req.WithContext(httpx.WithWorkspace(req.Context(), workspace))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	const route = "/api/sales/scripts"
	body := call(http.MethodGet, route+"?status=verified&q=历史", "local", 200)
	var response struct{ Items []storedReferenceScript }
	if err := json.Unmarshal([]byte(body), &response); err != nil || len(response.Items) != 1 {
		t.Fatalf("history: %s (%v)", body, err)
	}
	item := response.Items[0]
	if item.ID != "existing" || item.Status != "verified" || item.VideoURL != "/storage/local/reference.mp4" ||
		item.DepthVideoURL != "/storage/local/depth.mp4" || item.DepthTaskID != "depth-task" ||
		item.DepthOperationID != "depth-op" || item.Version != 2 || item.UseCount != 3 || strings.Contains(body, "previewFrameUrl") {
		t.Fatalf("history was changed or included obsolete preview links: %s", body)
	}
	if got := call(http.MethodGet, route, "another", 200); !strings.Contains(got, `"items":[]`) {
		t.Fatalf("foreign workspace saw script: %s", got)
	}
	call(http.MethodDelete, route+"/existing", "another", 404)
	call(http.MethodDelete, route+"/existing", "local", 200)
	if got := call(http.MethodGet, route, "local", 200); !strings.Contains(got, `"items":[]`) {
		t.Fatalf("deleted script reappeared: %s", got)
	}
}
