package assistant

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssistantTurnValidation(t *testing.T) {
	cfg := config.Config{}
	start := StartTurn(cfg)
	missing := httptest.NewRecorder()
	start.ServeHTTP(missing, httptest.NewRequest(http.MethodPost, "/api/assistant/turn/start", strings.NewReader(`{}`)))
	if missing.Code != http.StatusBadRequest || !strings.Contains(missing.Body.String(), "messages: Required") ||
		!strings.Contains(missing.Body.String(), `"submissionNotDispatched":true`) {
		t.Fatalf("start %d %s", missing.Code, missing.Body.String())
	}
	noUser := httptest.NewRecorder()
	start.ServeHTTP(noUser, httptest.NewRequest(http.MethodPost, "/api/assistant/turn/start", strings.NewReader(`{"messages":[{"role":"assistant","content":"hi"}]}`)))
	if noUser.Code != http.StatusBadRequest || !strings.Contains(noUser.Body.String(), "缺少用户消息或附件") {
		t.Fatalf("user %d %s", noUser.Code, noUser.Body.String())
	}
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"non-object", `{"messages":["bad"]}`, "消息条目需为 JSON 对象"},
		{"missing-content", `{"messages":[{"role":"user"}]}`, "消息缺少有效的 role 或 content 字段"},
		{"bad-role", `{"messages":[{"role":"tool","content":"hi"}]}`, "不支持的消息角色：tool"},
		{"bad-text-protocol", `{"messages":[{"role":"user","content":"hi"}],"textProtocol":"azure"}`, "textProtocol: 不支持的文本协议"},
		{"too-long", `{"messages":[{"role":"user","content":"` + strings.Repeat("a", 100_001) + `"}]}`, "单条消息内容超过 100000 字符上限"},
	} {
		rec := httptest.NewRecorder()
		start.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/assistant/turn/start", strings.NewReader(tc.body)))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("%s: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	approve := ApproveTurn(cfg)
	decision := httptest.NewRecorder()
	approve.ServeHTTP(decision, httptest.NewRequest(http.MethodPost, "/api/assistant/turn/approve", strings.NewReader(`{"turnId":"t","approvalId":"a","decision":"no"}`)))
	if decision.Code != http.StatusBadRequest || !strings.Contains(decision.Body.String(), "Invalid enum value") {
		t.Fatalf("approve %d %s", decision.Code, decision.Body.String())
	}
	interrupt := InterruptTurn(cfg)
	blank := httptest.NewRecorder()
	interrupt.ServeHTTP(blank, httptest.NewRequest(http.MethodPost, "/api/assistant/turn/interrupt", strings.NewReader(`{"turnId":"  "}`)))
	if blank.Code != http.StatusBadRequest || !strings.Contains(blank.Body.String(), "turnId: String must contain at least 1 character(s)") {
		t.Fatalf("interrupt %d %s", blank.Code, blank.Body.String())
	}
}

func TestThreadStatusChecksWorkspaceAndAllowsUnsavedThreads(t *testing.T) {
	cfg := deliveryConfig(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO AssistantThread (id, workspaceId, messagesJson) VALUES ('gone', 'local', ?), ('live', 'local', '[]')`, DeletedThreadMessages); err != nil {
		t.Fatal(err)
	}
	handler := ThreadStatus(cfg)
	for _, test := range []struct {
		id, workspace string
		deleted       bool
	}{
		{"gone", "local", true},
		{"gone", "other", false},
		{"live", "local", false},
		{"unsaved", "local", false},
	} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/api/assistant/threads/"+test.id+"/status", nil)
		request.SetPathValue("threadId", test.id)
		handler.ServeHTTP(response, request.WithContext(httpx.WithWorkspace(request.Context(), test.workspace)))
		want := `"deleted":false`
		if test.deleted {
			want = `"deleted":true`
		}
		if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || !strings.Contains(response.Body.String(), want) {
			t.Fatalf("%s/%s status=%d body=%s", test.workspace, test.id, response.Code, response.Body.String())
		}
	}
}

func TestTurnSnapshotRequiresID(t *testing.T) {
	handler := TurnSnapshot(config.Config{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/assistant/turns//snapshot", nil))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "缺少 turnId") {
		t.Fatalf("snapshot %d %s", response.Code, response.Body.String())
	}
}

func TestSandboxPrintAndTimeout(t *testing.T) {
	output, err := runSandbox(t.Context(), "console.log(input.name)", map[string]any{"name": "贝壳"}, time.Second, nil)
	if err != nil || len(output) != 1 || output[0] != "贝壳" {
		t.Fatalf("output %v err %v", output, err)
	}
	if _, err := runSandbox(t.Context(), strings.Repeat("a", 32001), nil, time.Second, nil); err == nil || !strings.Contains(err.Error(), "32000") {
		t.Fatalf("length %v", err)
	}
	if _, err := runSandbox(t.Context(), "while (true) {}", nil, 50*time.Millisecond, nil); err == nil || !strings.Contains(err.Error(), "沙箱执行超时") {
		t.Fatalf("timeout %v", err)
	}
}

func TestSandboxToolAcceptsObjectLiteralAndContextCancel(t *testing.T) {
	var receivedObj, receivedJSON string
	tools := map[string]func(map[string]any) string{
		"echo": func(args map[string]any) string {
			v, _ := args["query"].(string)
			if receivedObj == "" {
				receivedObj = v
			} else {
				receivedJSON = v
			}
			return v
		},
	}
	out, err := runSandbox(context.Background(), `
		console.log(tools.echo({ query: "对象入参" }));
		console.log(tools.echo(JSON.stringify({ query: "字符串入参" })));
	`, nil, time.Second, tools)
	if err != nil || len(out) != 2 || receivedObj != "对象入参" || receivedJSON != "字符串入参" {
		t.Fatalf("unexpected tool args: out=%v err=%v obj=%q json=%q", out, err, receivedObj, receivedJSON)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	if _, err := runSandbox(ctx, "while (true) {}", nil, 10*time.Second, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestClaimTurnAndDeletionIsolateWorkspaces(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "ws-iso.db")
	db, err := database.OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(); database.ClosePath(dbPath) })
	for _, stmt := range []string{
		`CREATE TABLE AssistantThread (id TEXT NOT NULL, workspaceId TEXT NOT NULL, messagesJson TEXT NOT NULL, PRIMARY KEY (workspaceId, id))`,
		`CREATE TABLE AssistantTurn (id TEXT PRIMARY KEY, workspaceId TEXT, threadId TEXT, model TEXT, status TEXT, startedAt TEXT, completedAt TEXT, usageInputTokens INTEGER, usageOutputTokens INTEGER, snapshotJson TEXT)`,
		`INSERT INTO AssistantThread (id, workspaceId, messagesJson) VALUES ('shared-thread', 'other', '` + DeletedThreadMessages + `')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{DatabaseURL: "file:" + dbPath}
	claimed, err := claimTurn(context.Background(), cfg, "local", "turn-local-1", "shared-thread", "fp1", "gpt-4o")
	if err != nil || claimed.outcome != "claimed" {
		t.Fatalf("other workspace tombstone blocked local claimTurn: %+v err=%v", claimed, err)
	}
	blocked, err := claimTurn(context.Background(), cfg, "other", "turn-other-1", "shared-thread", "fp1", "gpt-4o")
	if err != nil || blocked.outcome != "deleted" {
		t.Fatalf("deleted workspace should report deleted: %+v err=%v", blocked, err)
	}

	if deleted, err := loadThreadDeletion(t.Context(), cfg, "local", "shared-thread"); err != nil || deleted {
		t.Fatalf("local workspace falsely marked deleted: deleted=%v err=%v", deleted, err)
	}
	if deleted, err := loadThreadDeletion(t.Context(), cfg, "other", "shared-thread"); err != nil || !deleted {
		t.Fatalf("other workspace should be marked deleted: deleted=%v err=%v", deleted, err)
	}

	ctxLocal, cancelLocal := context.WithCancel(context.Background())
	ctxOther, cancelOther := context.WithCancel(context.Background())
	t.Cleanup(func() { cancelLocal(); cancelOther() })
	activeMu.Lock()
	activeRuns[scopeKey("local", "t-local")] = &activeRun{workspace: "local", threadID: "shared-thread", cancel: cancelLocal}
	activeRuns[scopeKey("other", "t-other")] = &activeRun{workspace: "other", threadID: "shared-thread", cancel: cancelOther}
	activeMu.Unlock()
	t.Cleanup(func() {
		activeMu.Lock()
		delete(activeRuns, scopeKey("local", "t-local"))
		delete(activeRuns, scopeKey("other", "t-other"))
		activeMu.Unlock()
	})
	CancelThreadRuns("local", "shared-thread")
	if ctxLocal.Err() == nil {
		t.Fatal("CancelThreadRuns did not cancel local active run")
	}
	if ctxOther.Err() != nil {
		t.Fatal("CancelThreadRuns cancelled other workspace active run")
	}
}
