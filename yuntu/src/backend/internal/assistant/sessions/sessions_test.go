package sessions

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/assistant"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestDeleteSessionRequiresID(t *testing.T) {
	response := httptest.NewRecorder()
	DeleteSession(config.Config{}).ServeHTTP(response, httptest.NewRequest(http.MethodDelete, "/api/assistant/sessions", nil))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "缺少 id") {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestSessionOperationOrdersDeletion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "operation.db")
	db, err := database.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE AssistantThread (id TEXT PRIMARY KEY, workspaceId TEXT, title TEXT, messagesJson TEXT, allowedToolsJson TEXT, createdAt TEXT, updatedAt TEXT)`,
		`CREATE TABLE AssistantSessionOperation (token TEXT PRIMARY KEY, workspaceId TEXT, threadId TEXT, expiresAt INTEGER)`,
		`CREATE TABLE AssistantTurn (id TEXT, workspaceId TEXT, threadId TEXT)`,
		`CREATE TABLE AssistantTurnItem (turnId TEXT, workspaceId TEXT)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{DatabaseURL: "file:" + path}
	callOperation := func(method, token string) int {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(method, "/", nil)
		request.SetPathValue("threadId", "shared")
		request.Header.Set("X-Assistant-Operation", token)
		assistant.ThreadOperation(cfg).ServeHTTP(response, request)
		return response.Code
	}
	remove := func() int {
		response := httptest.NewRecorder()
		DeleteSession(cfg).ServeHTTP(response, httptest.NewRequest(http.MethodDelete, "/api/assistant/sessions?id=shared", nil))
		return response.Code
	}
	first, second := strings.Repeat("1", 36), strings.Repeat("2", 36)
	if callOperation(http.MethodPost, first) != 200 || callOperation(http.MethodPost, second) != 200 || remove() != 409 {
		t.Fatal("deletion must wait for both operations")
	}
	if callOperation(http.MethodDelete, first) != 200 || remove() != 409 {
		t.Fatal("releasing one operation must not release the other")
	}
	if _, err = db.Exec(`UPDATE AssistantSessionOperation SET expiresAt = 0 WHERE token = ?`, second); err != nil {
		t.Fatal(err)
	}
	if remove() != 200 || callOperation(http.MethodPost, first) != 410 {
		t.Fatal("expired operation must permit deletion, which blocks new operations")
	}
}

func TestSaveSessionsSkipsEmptyDefault(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "assistant-put.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE AssistantThread (
		id TEXT, workspaceId TEXT, title TEXT, messagesJson TEXT, allowedToolsJson TEXT, createdAt TEXT, updatedAt TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO AssistantThread VALUES ('keep','local','保留','[{"role":"user"}]','[]','2026-01-01T00:00:00Z','2026-01-02T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	response := httptest.NewRecorder()
	SaveSessions(config.Config{DatabaseURL: "file:" + dbPath}).ServeHTTP(
		response, httptest.NewRequest(http.MethodPut, "/api/assistant/sessions", strings.NewReader(`{"sessions":[{"id":"new","title":"新对话","messages":[]}]}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "拒绝用空默认会话覆盖已有对话") {
		t.Fatalf("status %d body %s", response.Code, response.Body.String())
	}
}

func TestSaveSessionsSkipsOlderSnapshot(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "assistant-stale.db")
	stored := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	insertThread(t, dbPath, stored.Format(time.RFC3339), `[{"role":"user","content":"保留"}]`)
	incoming := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	body := fmt.Sprintf(`{"sessions":[{"id":"keep","title":"旧快照","updatedAt":%d,"messages":[{"role":"user","content":"覆盖"}]}],"currentId":"keep"}`, incoming)
	response := putSessions(t, dbPath, body)
	text := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(text, `"count":0`) || !strings.Contains(text, `"skippedCount":1`) || !strings.Contains(text, `"currentId":"keep"`) {
		t.Fatalf("status %d body %s", response.Code, text)
	}
	kept := threadMessages(t, dbPath)
	if kept != `[{"role":"user","content":"保留"}]` {
		t.Fatalf("messages changed: %s", kept)
	}
}

func TestSaveSessionsForwardsWritableSnapshot(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "assistant-forward.db")
	stored := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	insertThread(t, dbPath, stored.Format(time.RFC3339), `[{"role":"user","content":"保留"}]`)
	same := stored.UnixMilli()
	equal := putSessions(t, dbPath, fmt.Sprintf(`{"sessions":[{"id":"keep","title":"同期","updatedAt":%d,"messages":[{"role":"user","content":"同期"}]}]}`, same))
	if equal.Code != http.StatusOK || !strings.Contains(equal.Body.String(), `"count":1`) {
		t.Fatalf("equal status %d body %s", equal.Code, equal.Body.String())
	}
	if !strings.Contains(threadMessages(t, dbPath), "同期") {
		t.Fatalf("equal snapshot was not stored: %s", threadMessages(t, dbPath))
	}
	newer := putSessions(t, dbPath, fmt.Sprintf(`{"sessions":[{"id":"keep","title":"更新","updatedAt":%d,"messages":[{"role":"user","content":"更新"}]},{"id":"other","title":"新","updatedAt":1,"messages":[]}]}`, stored.Add(24*time.Hour).UnixMilli()))
	if newer.Code != http.StatusOK || !strings.Contains(newer.Body.String(), `"count":2`) {
		t.Fatalf("mixed status %d body %s", newer.Code, newer.Body.String())
	}
	invalid := putSessions(t, dbPath, fmt.Sprintf(`{"sessions":[{"id":"keep","title":"坏","updatedAt":%d,"messages":[{"role":"tool","content":"x"}]}]}`, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()))
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid status %d body %s", invalid.Code, invalid.Body.String())
	}
}

func TestFirstCanvasSessionSaveWaitsForConcurrentWrite(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "assistant-first-save.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE AssistantThread (id TEXT PRIMARY KEY, workspaceId TEXT, title TEXT, messagesJson TEXT, allowedToolsJson TEXT, createdAt TEXT, updatedAt TEXT)`,
		`CREATE TABLE AssistantSessionOperation (token TEXT PRIMARY KEY, workspaceId TEXT, threadId TEXT, expiresAt INTEGER)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	const threadID = "asst-canvas:project:first"
	writer, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()
	if _, err := writer.Exec(`INSERT INTO AssistantSessionOperation VALUES ('operation', 'local', ?, ?)`, threadID, time.Now().Add(time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}

	body := `{"sessions":[{"id":"` + threadID + `","title":"首尾帧","messages":[{"role":"user","content":"引用两张分镜图"}]}]}`
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	request := httptest.NewRequestWithContext(ctx, http.MethodPut, "/api/assistant/sessions", strings.NewReader(body))
	handler := SaveSessions(config.Config{DatabaseURL: "file:" + dbPath})
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		done <- response
	}()
	select {
	case response := <-done:
		t.Fatalf("save returned while writer was active: status %d body %s", response.Code, response.Body.String())
	case <-time.After(150 * time.Millisecond):
	}
	if err := writer.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case response := <-done:
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"count":1`) {
			t.Fatalf("first save: status %d body %s", response.Code, response.Body.String())
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var messages string
	if err := db.QueryRowContext(ctx, `SELECT messagesJson FROM AssistantThread WHERE id = ? AND workspaceId = 'local'`, threadID).Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(messages, "引用两张分镜图") {
		t.Fatalf("first snapshot missing: %s", messages)
	}
}

func insertThread(t *testing.T, dbPath, updatedAt, messages string) {
	t.Helper()
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS AssistantThread (
		id TEXT, workspaceId TEXT, title TEXT, messagesJson TEXT, allowedToolsJson TEXT, createdAt TEXT, updatedAt TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM AssistantThread WHERE id = 'keep'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO AssistantThread VALUES ('keep','local','保留',?,'[]','2026-01-01T00:00:00Z',?)`, messages, updatedAt); err != nil {
		t.Fatal(err)
	}
}

func threadMessages(t *testing.T, dbPath string) string {
	t.Helper()
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var messages string
	if err := db.QueryRow(`SELECT messagesJson FROM AssistantThread WHERE id = 'keep'`).Scan(&messages); err != nil {
		t.Fatal(err)
	}
	return messages
}

func putSessions(t *testing.T, dbPath, body string) *httptest.ResponseRecorder {
	t.Helper()
	response := httptest.NewRecorder()
	SaveSessions(config.Config{DatabaseURL: "file:" + dbPath}).ServeHTTP(
		response, httptest.NewRequest(http.MethodPut, "/api/assistant/sessions", strings.NewReader(body)))
	return response
}

func TestSessionsHideDeletedThreads(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "assistant.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE AssistantThread (
		id TEXT, workspaceId TEXT, title TEXT, messagesJson TEXT, allowedToolsJson TEXT, createdAt TEXT, updatedAt TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO AssistantThread VALUES ('keep','local','保留','[{"role":"user"}]','{"version":1,"tools":["search"]}','2026-01-01T00:00:00Z','2026-01-02T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO AssistantThread VALUES ('gone','local','已删除','{"version":1,"deleted":true}','[]','2026-01-01T00:00:00Z','2026-01-03T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO AssistantThread VALUES ('other','other-workspace','已删除','{"version":1,"deleted":true}','[]','2026-01-01T00:00:00Z','2026-01-03T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	response := httptest.NewRecorder()
	Sessions(config.Config{DatabaseURL: "file:" + dbPath}).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/assistant/sessions", nil))
	body := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(body, `"id":"keep"`) || strings.Contains(body, `"id":"gone"`) ||
		!strings.Contains(body, `"deletedIds":["gone"]`) || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d body %s", response.Code, body)
	}
}

func TestExpireSessionsUsesCreationTime(t *testing.T) {
	t.Setenv("AZHUO_DATA_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "expiry.db")
	db, err := database.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE AssistantThread (id TEXT PRIMARY KEY, workspaceId TEXT, title TEXT, messagesJson TEXT, allowedToolsJson TEXT, createdAt TEXT, updatedAt TEXT)`,
		`CREATE TABLE AssistantSessionOperation (token TEXT PRIMARY KEY, workspaceId TEXT, threadId TEXT, expiresAt INTEGER)`,
		`CREATE TABLE AssistantTurn (id TEXT, workspaceId TEXT, threadId TEXT)`,
		`CREATE TABLE AssistantTurnItem (turnId TEXT, workspaceId TEXT)`,
		`INSERT INTO AssistantThread VALUES ('old','local','old','[]','[]','2026-01-01T00:00:00Z','2026-01-02T12:00:00Z')`,
		`INSERT INTO AssistantThread VALUES ('new','local','new','[]','[]','2026-01-01T12:00:01Z','2026-01-01T12:00:01Z')`,
		`INSERT INTO AssistantThread VALUES ('asst-canvas:project:thread','local','project','[]','[]','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
		`INSERT INTO AssistantTurn VALUES ('turn','local','old')`,
		`INSERT INTO AssistantTurnItem VALUES ('turn','local')`,
	} {
		if _, err = db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	count, err := ExpireSessions(context.Background(), config.Config{DatabaseURL: "file:" + path}, time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC))
	if err != nil || count != 1 {
		t.Fatalf("expired %d: %v", count, err)
	}
	db, err = database.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var old, recent, canvas string
	var turns, items int
	if err = db.QueryRow(`SELECT messagesJson FROM AssistantThread WHERE id='old'`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT messagesJson FROM AssistantThread WHERE id='new'`).Scan(&recent); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT messagesJson FROM AssistantThread WHERE id='asst-canvas:project:thread'`).Scan(&canvas); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM AssistantTurn`).Scan(&turns); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(`SELECT count(*) FROM AssistantTurnItem`).Scan(&items); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(old, `"deleted":true`) || recent != "[]" || canvas != "[]" || turns != 0 || items != 0 {
		t.Fatalf("old=%s new=%s canvas=%s turns=%d items=%d", old, recent, canvas, turns, items)
	}
}

func TestThreadOperationIdempotentAndWorkspaceCompositeDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "composite.db")
	db, err := database.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(); database.ClosePath(path) })
	for _, stmt := range []string{
		`CREATE TABLE AssistantThread (id TEXT NOT NULL, workspaceId TEXT NOT NULL, title TEXT, messagesJson TEXT, allowedToolsJson TEXT, createdAt TEXT, updatedAt TEXT, PRIMARY KEY (workspaceId, id))`,
		`CREATE TABLE AssistantSessionOperation (token TEXT PRIMARY KEY, workspaceId TEXT, threadId TEXT, expiresAt INTEGER)`,
		`CREATE TABLE AssistantTurn (id TEXT, workspaceId TEXT, threadId TEXT)`,
		`CREATE TABLE AssistantTurnItem (turnId TEXT, workspaceId TEXT)`,
		`INSERT INTO AssistantThread VALUES ('shared','local','本地','[{"role":"user"}]','[]','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
		`INSERT INTO AssistantThread VALUES ('shared','team-b','团队B','[{"role":"user"}]','[]','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{DatabaseURL: "file:" + path}
	tok := strings.Repeat("a", 36)
	postOp := func(ws, threadID, token string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.SetPathValue("threadId", threadID)
		req.Header.Set("X-Assistant-Operation", token)
		req = req.WithContext(httpx.WithWorkspace(req.Context(), ws))
		assistant.ThreadOperation(cfg).ServeHTTP(rec, req)
		return rec.Code
	}
	if code := postOp("local", "shared", tok); code != http.StatusOK {
		t.Fatalf("initial op failed: %d", code)
	}
	// 同工作空间同会话幂等重试应返回 200，而非 503。
	if code := postOp("local", "shared", tok); code != http.StatusOK {
		t.Fatalf("idempotent retry failed: %d", code)
	}
	// 不同会话复用同一 token 应返回 409。
	if code := postOp("local", "other-thread", tok); code != http.StatusConflict {
		t.Fatalf("conflicting token should return 409, got %d", code)
	}
	// 释放租约后删除 local/shared，不应影响 team-b/shared。
	delOp := httptest.NewRecorder()
	delReq := httptest.NewRequest(http.MethodDelete, "/", nil)
	delReq.SetPathValue("threadId", "shared")
	delReq.Header.Set("X-Assistant-Operation", tok)
	assistant.ThreadOperation(cfg).ServeHTTP(delOp, delReq)
	if delOp.Code != http.StatusOK {
		t.Fatalf("release op failed: %d", delOp.Code)
	}
	delRec := httptest.NewRecorder()
	DeleteSession(cfg).ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/api/assistant/sessions?id=shared", nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete local/shared failed: %d %s", delRec.Code, delRec.Body.String())
	}
	var teamBMsg string
	if err := db.QueryRow(`SELECT messagesJson FROM AssistantThread WHERE workspaceId = 'team-b' AND id = 'shared'`).Scan(&teamBMsg); err != nil || teamBMsg != `[{"role":"user"}]` {
		t.Fatalf("team-b session altered: %q %v", teamBMsg, err)
	}
}
