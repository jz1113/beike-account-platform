package assistant

import (
	"beike.local/cloud/src/backend/internal/gateway"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
)

func deliveryConfig(t *testing.T) config.Config {
	t.Helper()
	t.Setenv("AZHUO_DATA_DIR", t.TempDir())
	t.Cleanup(FlushTelemetry)
	path := filepath.Join(t.TempDir(), "delivery.db")
	db, err := database.OpenWrite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE AssistantThread (id TEXT PRIMARY KEY, workspaceId TEXT, messagesJson TEXT)`,
		`CREATE TABLE AssistantTurn (id TEXT PRIMARY KEY, workspaceId TEXT, threadId TEXT, model TEXT, status TEXT, startedAt TEXT, completedAt TEXT, usageInputTokens INTEGER, usageOutputTokens INTEGER, snapshotJson TEXT)`,
		`CREATE TABLE AssistantTurnItem (id TEXT PRIMARY KEY, workspaceId TEXT, turnId TEXT, kind TEXT, status TEXT, startedAt TEXT, completedAt TEXT, content TEXT, reasoning TEXT, toolName TEXT, displayName TEXT, argsJson TEXT, summary TEXT, actionJson TEXT, visualImagesJson TEXT, metaJson TEXT)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return config.Config{DatabaseURL: "file:" + path}
}

func TestTurnSurvivesDeliveryDisconnectAndStillHonorsInterrupt(t *testing.T) {
	for _, interrupt := range []bool{false, true} {
		t.Run(fmt.Sprint("interrupt=", interrupt), func(t *testing.T) {
			cfg := deliveryConfig(t)
			started := make(chan struct{})
			release := make(chan struct{})
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				calls.Add(1)
				close(started)
				select {
				case <-r.Context().Done():
					return
				case <-release:
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, responsesTestText("完整分析结果"))
			}))
			defer upstream.Close()
			testCtx := gateway.WithModelHTTP(t.Context(), upstream.Client())
			body := `{"turnId":"delivery-turn","threadId":"delivery-thread","model":"gpt-6.1-sol","textProtocol":"openai","enableAgentTools":false,"customBaseUrl":"` + upstream.URL + `","customApiKey":"test-key","messages":[{"role":"user","content":"分析视频"}]}`
			ctx, cancel := context.WithCancel(testCtx)
			defer cancel()
			request := httptest.NewRequest(http.MethodPost, "/api/assistant/turn/start", strings.NewReader(body)).WithContext(ctx)
			response := httptest.NewRecorder()
			done := make(chan struct{})
			go func() { defer close(done); StartTurn(cfg).ServeHTTP(response, request) }()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("model request never started")
			}
			// Simulate the browser/proxy losing its streaming connection.
			cancel()
			if interrupt {
				interruptWorkspaceTurn(httpx.WorkspaceFrom(request), "delivery-turn")
			} else {
				close(release)
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("turn did not settle")
			}
			snapshot, err := readTurnSnapshot(context.Background(), cfg, httpx.WorkspaceFrom(request), "delivery-turn")
			if err != nil || snapshot == nil {
				t.Fatalf("missing snapshot: %v", err)
			}
			want := "completed"
			if interrupt {
				want = "interrupted"
				if snapshot["error"] != "用户已停止" {
					t.Fatalf("lost interrupt reason: %#v", snapshot)
				}
			}
			if snapshot["status"] != want || calls.Load() != 1 {
				t.Fatalf("status=%v, model calls=%d", snapshot["status"], calls.Load())
			}
			if !interrupt {
				wire, _ := json.Marshal(snapshot)
				if !strings.Contains(string(wire), "完整分析结果") {
					t.Fatal("completed reply was not saved for recovery")
				}
			}
		})
	}
}

func TestTurnDeliveryFailureKeepsCommittedStateAndRedactsProviderErrors(t *testing.T) {
	for _, scenario := range []struct {
		name, status, detail string
	}{
		{"truncated", "failed", "保留的半段正文"},
		{"key in upstream error", "failed", "[已隐藏]"},
		{"terminal write refused", "interrupted", "完整回复"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			cfg := deliveryConfig(t)
			if scenario.name == "terminal write refused" {
				db, err := database.OpenRequired(cfg.SQLiteFile())
				if err != nil {
					t.Fatal(err)
				}
				_, err = db.Exec(`CREATE TRIGGER refuse_completion BEFORE UPDATE ON AssistantTurn WHEN NEW.status = 'completed' BEGIN SELECT RAISE(FAIL, 'write refused'); END`)
				_ = db.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch scenario.name {
				case "key in upstream error":
					w.WriteHeader(http.StatusUnauthorized)
					fmt.Fprint(w, `{"error":{"message":"invalid credential fake-private-provider-key"}}`)
				case "truncated":
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, responsesTestStream(`{"type":"response.output_text.delta","delta":"保留的半段正文"}`))
				default:
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, responsesTestText("完整回复"))
				}
			}))
			defer upstream.Close()
			testCtx := gateway.WithModelHTTP(t.Context(), upstream.Client())
			request := httptest.NewRequestWithContext(testCtx, http.MethodPost, "/api/assistant/turn/start", strings.NewReader(
				`{"turnId":"probe","threadId":"test","model":"gpt-6.1-sol","textProtocol":"openai","enableAgentTools":false,"customBaseUrl":"`+
					upstream.URL+`","customApiKey":"fake-private-provider-key","messages":[{"role":"user","content":"测试"}]}`))
			response := httptest.NewRecorder()
			StartTurn(cfg).ServeHTTP(response, request)
			snapshot, err := readTurnSnapshot(request.Context(), cfg, httpx.WorkspaceFrom(request), "probe")
			wire, _ := json.Marshal(snapshot)
			if err != nil || snapshot["status"] != scenario.status || !strings.Contains(string(wire), scenario.detail) {
				t.Fatalf("snapshot=%s err=%v", wire, err)
			}
			if strings.Contains(response.Body.String(), `"type":"turn/completed"`) || strings.Contains(response.Body.String()+string(wire), "fake-private-provider-key") {
				t.Fatal("uncommitted success or unsanitized credential was delivered")
			}
		})
	}
}

func TestInterruptSealsAnUnclaimedTurn(t *testing.T) {
	cfg := deliveryConfig(t)
	request := httptest.NewRequest(http.MethodPost, "/api/assistant/turn/interrupt", strings.NewReader(`{"turnId":"late","threadId":"thread"}`))
	response := httptest.NewRecorder()
	InterruptTurn(cfg).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("stop failed: %s", response.Body)
	}
	claim, err := claimTurn(request.Context(), cfg, httpx.WorkspaceFrom(request), "late", "thread", "fingerprint", "gpt-6-luna")
	if err != nil || claim.outcome != "existing" || claim.status != "interrupted" {
		t.Fatalf("late POST could re-open stopped turn: %#v %v", claim, err)
	}
}

func TestTurnUsesResponsesForToolCallsAndResults(t *testing.T) {
	cfg := deliveryConfig(t)
	var calls atomic.Int32
	allowCompletion := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("unexpected provider path: %s", r.URL.Path)
		}
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		if request["stream"] != true {
			t.Error("Responses request omitted stream: true")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			tools, _ := request["tools"].([]any)
			if len(tools) != 1 || tools[0].(map[string]any)["name"] != "get_view_capabilities" {
				t.Errorf("unexpected Responses tool schema: %#v", tools)
			}
			fmt.Fprintf(w, "data: %s\n\n", `{"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","id":"fc_example","call_id":"call_example","name":"get_view_capabilities"}}`)
			fmt.Fprintf(w, "data: %s\n\n", `{"type":"response.function_call_arguments.delta","output_index":0,"item_id":"fc_example","delta":"{"}`)
			fmt.Fprintf(w, "data: %s\n\n", `{"type":"response.function_call_arguments.delta","output_index":0,"item_id":"fc_example","delta":"}"}`)
			fmt.Fprintf(w, "data: %s\n\n", `{"type":"response.completed","response":{"status":"completed"}}`)
			return
		}
		items, _ := request["input"].([]any)
		found := false
		for _, raw := range items {
			item, _ := raw.(map[string]any)
			if item["type"] == "function_call_output" && item["call_id"] == "call_example" {
				found = true
			}
		}
		if !found {
			t.Error("tool response did not retain the provider call ID")
		}
		fmt.Fprintf(w, "data: %s\n\n", `{"type":"response.output_text.delta","delta":"已读取"}`)
		w.(http.Flusher).Flush()
		select {
		case <-allowCompletion:
		case <-r.Context().Done():
			return
		case <-time.After(10 * time.Second):
			t.Error("assistant buffered the delta until upstream completion")
			return
		}
		fmt.Fprintf(w, "data: %s\n\n", `{"type":"response.output_text.delta","delta":"创作能力"}`)
		fmt.Fprintf(w, "data: %s\n\n", `{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":7,"output_tokens":4}}}`)
	}))
	defer upstream.Close()
	application := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		StartTurn(cfg).ServeHTTP(w, r.WithContext(gateway.WithModelHTTP(r.Context(), upstream.Client())))
	}))
	defer application.Close()
	payload := `{"turnId":"responses","threadId":"test","model":"gpt-6.1-sol","textProtocol":"openai","allowedTools":["get_view_capabilities"],"customBaseUrl":"` +
		upstream.URL + `/v1/chat/completions","customApiKey":"test-key","messages":[{"role":"user","content":"查看当前页面能力"}]}`
	client := application.Client()
	client.Timeout = 15 * time.Second
	response, err := client.Post(application.URL, "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	scanner := bufio.NewScanner(response.Body)
	var body strings.Builder
	var firstDelta, completed bool
	for scanner.Scan() {
		line := scanner.Text()
		body.WriteString(line)
		if strings.Contains(line, `"type":"item/agentMessage/delta"`) && strings.Contains(line, `"delta":"已读取"`) && !firstDelta {
			firstDelta = true
			close(allowCompletion)
		}
		completed = completed || strings.Contains(line, `"type":"turn/completed"`)
	}
	if scanner.Err() != nil || calls.Load() != 2 || !firstDelta || !completed || !strings.Contains(body.String(), "已读取创作能力") {
		t.Fatalf("unexpected streamed turn (calls=%d, err=%v): %s", calls.Load(), scanner.Err(), body.String())
	}
	snapshot := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/assistant/turns/responses/snapshot", nil)
	req.SetPathValue("turnId", "responses")
	TurnSnapshot(cfg).ServeHTTP(snapshot, req)
	if snapshot.Code != http.StatusOK || !strings.Contains(snapshot.Body.String(), "已读取创作能力") || calls.Load() != 2 {
		t.Fatalf("snapshot did not recover original Responses turn: %d %s", snapshot.Code, snapshot.Body.String())
	}
}

func TestTurnHeartbeatAndConcurrentEventsAreValidSSE(t *testing.T) {
	finish := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send, stop := turnEventStream(r.Context(), w, 5*time.Millisecond)
		defer stop()
		var workers sync.WaitGroup
		for i := 0; i < 30; i++ {
			workers.Add(1)
			go func(i int) { defer workers.Done(); send(map[string]any{"type": "item", "index": i}) }(i)
		}
		workers.Wait()
		<-finish
		send(map[string]any{"type": "done"})
	}))
	defer server.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Get(server.URL)
	if err != nil {
		close(finish)
		t.Fatal(err)
	}
	defer response.Body.Close()
	items, ping := 0, false
	scanner := bufio.NewScanner(response.Body)
	for scanner.Scan() {
		if !strings.HasPrefix(scanner.Text(), "data: ") {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(scanner.Text(), "data: ")), &event); err != nil {
			close(finish)
			t.Fatal("interleaved SSE records", err)
		}
		if event["type"] == "item" {
			items++
		}
		if event["type"] == "ping" && !ping {
			ping = true
			close(finish)
		}
	}
	if !ping {
		close(finish)
	}
	if scanner.Err() != nil || !ping || items != 30 {
		t.Fatalf("items=%d heartbeat=%v err=%v", items, ping, scanner.Err())
	}
}

type disconnectedWriter struct {
	header http.Header
	writes int
}

func (w *disconnectedWriter) Header() http.Header { return w.header }
func (w *disconnectedWriter) WriteHeader(int)     {}
func (w *disconnectedWriter) Write([]byte) (int, error) {
	w.writes++
	return 0, io.ErrClosedPipe
}

func TestTurnStopsWritingAfterDeliveryFailure(t *testing.T) {
	w := &disconnectedWriter{header: http.Header{}}
	send, stop := turnEventStream(context.Background(), w, time.Hour)
	send(map[string]any{"type": "status"})
	send(map[string]any{"type": "done"})
	stop()
	if w.writes != 1 {
		t.Fatalf("writes after disconnect: %d", w.writes)
	}
}

func TestMissingSnapshotDoesNotCancelOrDuplicateADelayedTurn(t *testing.T) {
	cfg := deliveryConfig(t)
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, responsesTestText("已收到迟到的请求"))
	}))
	defer upstream.Close()
	testCtx := gateway.WithModelHTTP(t.Context(), upstream.Client())
	const id = "delayed-start"
	snapshot := func() *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/api/assistant/turns/"+id+"/snapshot", nil)
		request.SetPathValue("turnId", id)
		TurnSnapshot(cfg).ServeHTTP(response, request)
		return response
	}
	if got := snapshot(); got.Code != http.StatusNotFound {
		t.Fatalf("expected missing snapshot before dispatch, got %d", got.Code)
	}
	payload := map[string]any{
		"turnId": id, "threadId": "delayed-thread", "model": "gpt-6.1-sol", "textProtocol": "openai",
		"customBaseUrl": upstream.URL, "customApiKey": "fixture-key", "enableAgentTools": false,
		"messages": []map[string]string{{"role": "user", "content": "只执行原请求"}},
	}
	original := func() *httptest.ResponseRecorder {
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		StartTurn(cfg).ServeHTTP(response, httptest.NewRequestWithContext(testCtx, http.MethodPost, "/api/assistant/turn/start", bytes.NewReader(body)))
		return response
	}
	for range 2 {
		if got := original(); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "已收到迟到的请求") {
			t.Fatalf("original turn and replay should return the same result: %d %s", got.Code, got.Body.String())
		}
	}
	if got := snapshot(); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "已收到迟到的请求") || requests.Load() != 1 {
		t.Fatalf("expected one model request and a recovered reply: %d calls, %d %s", requests.Load(), got.Code, got.Body.String())
	}
}

func TestSealUnclaimedTurnDoesNotWriteForDeletedThread(t *testing.T) {
	cfg := deliveryConfig(t)
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO AssistantThread (id, workspaceId, messagesJson) VALUES ('deleted-thread', 'local', ?)`, DeletedThreadMessages); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/assistant/turn/seal-unclaimed", strings.NewReader(`{"turnId":"late-seal","threadId":"deleted-thread"}`))
	response := httptest.NewRecorder()
	SealUnclaimedTurn(cfg).ServeHTTP(response, request)
	var count int
	err = db.QueryRow(`SELECT COUNT(*) FROM AssistantTurn WHERE id = 'late-seal'`).Scan(&count)
	if response.Code != http.StatusGone || !strings.Contains(response.Body.String(), `"sealed":false`) || err != nil || count != 0 {
		t.Fatalf("status=%d body=%s persisted=%d err=%v", response.Code, response.Body, count, err)
	}
}

func TestSealUnclaimedTurnAllowsReplacementAndRejectsLateOriginal(t *testing.T) {
	cfg := deliveryConfig(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, responsesTestText("replacement only"))
	}))
	defer upstream.Close()
	testCtx := gateway.WithModelHTTP(t.Context(), upstream.Client())
	seal := func(id string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/assistant/turn/seal-unclaimed", strings.NewReader(fmt.Sprintf(`{"turnId":%q,"threadId":"legacy-thread"}`, id)))
		response := httptest.NewRecorder()
		SealUnclaimedTurn(cfg).ServeHTTP(response, request)
		return response
	}
	start := func(id string) *httptest.ResponseRecorder {
		body, err := json.Marshal(map[string]any{
			"turnId": id, "threadId": "legacy-thread", "model": "gpt-6.1-sol", "textProtocol": "openai",
			"customBaseUrl": upstream.URL, "customApiKey": "fixture-key", "enableAgentTools": false,
			"messages": []map[string]string{{"role": "user", "content": "原来的提示词"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		StartTurn(cfg).ServeHTTP(response, httptest.NewRequestWithContext(testCtx, http.MethodPost, "/api/assistant/turn/start", bytes.NewReader(body)))
		return response
	}
	for range 2 {
		if got := seal("legacy-missing"); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"sealed":true`) {
			t.Fatalf("missing turn was not sealed idempotently: %d %s", got.Code, got.Body)
		}
	}
	if got := start("legacy-missing"); got.Code != http.StatusOK || calls.Load() != 0 {
		t.Fatalf("late original reached the provider: %d %s (%d calls)", got.Code, got.Body, calls.Load())
	}
	if got := start("legacy-replacement"); got.Code != http.StatusOK || calls.Load() != 1 || !strings.Contains(got.Body.String(), "replacement only") {
		t.Fatalf("replacement did not reach the provider once: %d %s (%d calls)", got.Code, got.Body, calls.Load())
	}
	claim, err := claimTurn(t.Context(), cfg, "local", "legacy-already-claimed", "legacy-thread", "fingerprint", "gpt-6.1-sol")
	if err != nil || claim.outcome != "claimed" {
		t.Fatalf("could not prepare claimed turn: %#v %v", claim, err)
	}
	if got := seal("legacy-already-claimed"); got.Code != http.StatusConflict {
		t.Fatalf("seal accepted an already claimed turn: %d %s", got.Code, got.Body)
	}
	claim, err = claimTurn(t.Context(), cfg, "local", "legacy-already-claimed", "legacy-thread", "fingerprint", "gpt-6.1-sol")
	if err != nil || claim.outcome != "existing" || claim.status != "running" {
		t.Fatalf("seal changed the claimed turn: %#v %v", claim, err)
	}
}
