package assistant

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestMCPHandshakePaginatesDefersSchemaAndHidesHeaders(t *testing.T) {
	var mu sync.Mutex
	methods := []string{}
	sawAuth := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			sawAuth = false
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		method, _ := body["method"].(string)
		mu.Lock()
		methods = append(methods, method)
		mu.Unlock()
		w.Header().Set("Mcp-Session-Id", "sess-1")
		if method != "initialize" && r.Header.Get("Mcp-Session-Id") != "sess-1" {
			http.Error(w, "missing session", http.StatusBadRequest)
			return
		}
		switch method {
		case "initialize":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"protocolVersion": mcpProtocol}})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			params, _ := body["params"].(map[string]any)
			cursor, _ := params["cursor"].(string)
			if cursor == "" {
				tools := []any{}
				for i := 0; i < 9; i++ {
					tools = append(tools, map[string]any{
						"name": fmt.Sprintf("read_%d", i), "description": "读取",
						"inputSchema": map[string]any{"type": "object"},
						"annotations": map[string]any{"readOnlyHint": true},
					})
				}
				tools = append(tools, map[string]any{
					"name": "huge", "description": "大 schema",
					"inputSchema": map[string]any{"type": "object", "description": strings.Repeat("x", 9000)},
				})
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"tools": tools, "nextCursor": "p2"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"tools": []any{
				map[string]any{"name": "write", "description": "写入", "inputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"destructiveHint": true}},
			}}})
		default:
			http.Error(w, "unexpected", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	direct, bindings := listMCPToolsWithContext(t.Context(), server.Client(), []any{map[string]any{
		"name": "demo", "url": server.URL, "headers": map[string]any{"Authorization": "Bearer secret"},
	}})
	if !sawAuth {
		t.Fatal("auth header missing")
	}
	if strings.Join(methods, ",") != "initialize,notifications/initialized,tools/list,tools/list" {
		t.Fatalf("methods %v", methods)
	}
	if len(direct) != 8 {
		t.Fatalf("direct %d", len(direct))
	}
	encoded, _ := json.Marshal(direct)
	if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "huge") {
		t.Fatalf("direct leaked %s", encoded)
	}
	var huge, write mcpBinding
	var hugeOK, writeOK bool
	for _, binding := range bindings {
		switch binding.remote {
		case "huge":
			huge, hugeOK = binding, true
		case "write":
			write, writeOK = binding, true
		}
	}
	if !hugeOK || huge.exposed || huge.schemaBytes <= mcpSchemaLimit || !writeOK || write.exposed || !write.destructive {
		t.Fatalf("deferred huge=%v write=%v", huge, write)
	}
	if parallelSafe("mcp_demo__write", write, true) {
		t.Fatal("destructive tool grouped as parallel")
	}
	box := &toolBox{mcp: bindings, mcpEnabled: true}
	found := box.searchMCP(map[string]any{"query": "写入"})
	if !strings.Contains(found, "write") || strings.Contains(found, "secret") {
		t.Fatalf("search %s", found)
	}
	missing := box.loadMCP(map[string]any{"name": "mcp_demo__missing"})
	if !strings.Contains(missing, "search_mcp_tools") || !strings.Contains(missing, "demo") || strings.Contains(missing, "secret") {
		t.Fatalf("missing %s", missing)
	}
	loop := &agentLoop{tools: append([]map[string]any{}, direct...), names: []string{}, box: box}
	for _, tool := range direct {
		fn, _ := tool["function"].(map[string]any)
		name, _ := fn["name"].(string)
		loop.names = append(loop.names, name)
	}
	box.activateMCP = loop.activateMCPTool
	loaded := box.loadMCP(map[string]any{"name": advertisedName(bindings, "huge")})
	if !strings.Contains(loaded, "下一轮可以调用") || !containsTool(loop.names, advertisedName(bindings, "huge")) {
		t.Fatalf("load %s %#v", loaded, loop.names)
	}
}

func TestVisualBudgetOmitsOversizedImages(t *testing.T) {
	budget := &visualBudget{}
	if !budget.accept("data:image/png;base64,aaaa") {
		t.Fatal("small image rejected")
	}
	if budget.accept("data:image/png;base64," + strings.Repeat("a", visualByteCap)) {
		t.Fatal("oversized image accepted")
	}
	budget.count = visualImageCap
	box := &toolBox{visual: budget}
	raw := box.attachVisual(`{"success":true,"text":"ok","imageCount":1}`, []string{"data:image/png;base64," + strings.Repeat("b", 100)})
	if strings.Contains(raw, strings.Repeat("b", 40)) || !strings.Contains(raw, `"omittedImages":1`) {
		t.Fatalf("omitted %s", raw)
	}
}

func advertisedName(bindings map[string]mcpBinding, remote string) string {
	for name, binding := range bindings {
		if binding.remote == remote {
			return name
		}
	}
	return ""
}

func TestMCPCallSessionRotationRaceAndContextCancel(t *testing.T) {
	var seq atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := seq.Add(1)
		w.Header().Set("Mcp-Session-Id", fmt.Sprintf("sess-%d", n))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": 1,
			"result": map[string]any{"content": []any{map[string]any{"type": "text", "text": "ok"}}},
		})
	}))
	defer server.Close()

	state := &mcpServerState{client: server.Client(), name: "demo", url: server.URL, sessionID: "sess-0"}
	box := &toolBox{
		ctx: context.Background(),
		mcp: map[string]mcpBinding{"mcp_demo__ping": {remote: "ping", server: state, readOnly: true}},
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out := box.callMCP("mcp_demo__ping", map[string]any{})
			if !strings.Contains(out, `"ok"`) {
				t.Errorf("unexpected mcp output: %s", out)
			}
		}()
	}
	wg.Wait()
	if !strings.HasPrefix(state.getSessionID(), "sess-") {
		t.Fatalf("unexpected sessionID: %s", state.getSessionID())
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	canceledBox := &toolBox{
		ctx: canceledCtx,
		mcp: map[string]mcpBinding{"mcp_demo__ping": {remote: "ping", server: state, readOnly: true}},
	}
	if out := canceledBox.callMCP("mcp_demo__ping", map[string]any{}); !strings.Contains(out, "不可用") {
		t.Fatalf("expected canceled MCP call to fail fast, got %s", out)
	}
}

func TestTurnMessagesStripsProductWidgetAndStreamIncludesUsageAndBounds(t *testing.T) {
	raw := json.RawMessage(`[
		{"role":"assistant","content":"商品采集完成","productWidget":{"itemId":"123","imageSources":[{"url":"https://img.example/1.jpg","label":"主图"}]}},
		{"role":"user","content":"从上面挑一张做封面"}
	]`)
	messages, _, err := turnMessages(config.Config{}, httptest.NewRequest("POST", "/", nil), "strip-widget", map[string]json.RawMessage{"messages": raw})
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range messages {
		if _, leaked := msg["productWidget"]; leaked {
			t.Fatalf("productWidget leaked into upstream messages: %#v", msg)
		}
	}
	reused := reusedImagesFromRaw(raw)
	if len(reused) != 1 || reused[0].URL != "https://img.example/1.jpg" {
		t.Fatalf("reusedImagesFromRaw lost widget images: %#v", reused)
	}

	body, err := completionBody("gpt-4o", []map[string]any{
		{"role": "assistant", "content": "ok", "productWidget": map[string]any{"x": 1}, "native_content": []any{"sig"}},
		{"role": "user", "content": "hi"},
	}, nil, "", true)
	if err != nil {
		t.Fatal(err)
	}
	var wire string
	client := &http.Client{Transport: assistantRoundTripper(func(r *http.Request) (*http.Response, error) {
		encoded, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		wire = string(encoded)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(responsesTestText("ok")))}, nil
	})}
	loop := testLoop(gateway.WithModelHTTP(t.Context(), client), "https://gateway.example", nil)
	if _, err := loop.streamModel(body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(wire, "productWidget") || strings.Contains(wire, "native_content") || !strings.Contains(wire, `"stream":true`) {
		t.Fatalf("unexpected prepared Responses stream body: %s", wire)
	}

	ready := map[string]any{"kind": "workshop", "ready": true, "running": false, "ratio": "3:4", "hasProduct": true}
	canvas := readCanvasTurnContext(commerceWorkflowClient(ready), "asst-canvas:commerce:session")
	canvas.setTurnImageCount(0)
	if res := canvas.runWorkflow(map[string]any{"brief": "新品", "productImage": float64(1)}); !toolFailed(res) {
		t.Fatalf("expected rejection when 0 turn images attached: %s", res)
	}
	canvas.setTurnImageCount(1)
	if res := canvas.runWorkflow(map[string]any{"brief": "新品", "productImage": float64(2)}); !toolFailed(res) {
		t.Fatalf("expected rejection when productImage exceeds turnImageCount: %s", res)
	}
	if res := canvas.runWorkflow(map[string]any{"brief": "新品", "productImage": float64(1)}); toolFailed(res) {
		t.Fatalf("expected valid productImage=1 to succeed: %s", res)
	}
}

func TestMCPListToolsDetectsCursorCyclesAndCapsPages(t *testing.T) {
	var listCalls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["method"] {
		case "initialize":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{}})
		case "notifications/initialized":
			w.WriteHeader(http.StatusOK)
		case "tools/list":
			n := listCalls.Add(1)
			params, _ := body["params"].(map[string]any)
			cursor, _ := params["cursor"].(string)
			next := "c1"
			if cursor == "c1" {
				next = "c2"
			} else if cursor == "c2" {
				next = "c1"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": 1,
				"result": map[string]any{
					"tools":      []any{map[string]any{"name": fmt.Sprintf("tool_%d", n)}},
					"nextCursor": next,
				},
			})
		}
	}))
	defer server.Close()

	_, bindings := listMCPToolsWithContext(t.Context(), server.Client(), []any{
		map[string]any{"name": "cycle", "url": server.URL, "enabled": true},
	})
	if len(bindings) != 3 || listCalls.Load() != 3 {
		t.Fatalf("expected cycle detection to stop after 3 pages, got bindings=%d calls=%d", len(bindings), listCalls.Load())
	}
}
