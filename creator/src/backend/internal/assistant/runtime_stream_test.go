package assistant

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAssistantProductionGatewayRejectsPrivateAddresses(t *testing.T) {
	for _, base := range []string{"https://10.0.0.1", "https://192.168.1.1", "https://172.16.0.1", "https://[::1]", "https://[fd00::1]", "https://localhost.", "https://user:password@gateway.example", "https://gateway.example?target=private"} {
		r := httptest.NewRequest("POST", "/", nil)
		if _, err := resolveTurnRoute(config.Config{NodeEnv: "production"}, r, "gpt-6-luna", base, "test-key", "", "", ""); err == nil {
			t.Errorf("accepted production gateway %s", base)
		}
	}
	if _, err := resolveTurnRoute(config.Config{NodeEnv: "production"}, httptest.NewRequest("POST", "/", nil), "gpt-6-luna", "https://gateway.example/api", "test-key", "", "", ""); err != nil {
		t.Fatalf("valid public gateway rejected: %v", err)
	}
}

func TestAssistantModelClientRejectsPrivateTargetsAndRedirects(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	loop := testLoop(ctx, server.URL, nil)
	_, err := loop.complete(true, false)
	if err == nil || calls.Load() != 0 {
		t.Errorf("private target reached: calls=%d err=%v", calls.Load(), err)
	}
	client := assistantHTTP(t.Context())
	client.Transport = assistantRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "public.example" {
			calls.Add(1)
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {server.URL + "/private"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	calls.Store(0)
	response, err := client.Get("https://public.example/model")
	if response != nil {
		response.Body.Close()
	}
	if err == nil || calls.Load() != 0 {
		t.Fatalf("private redirect followed: calls=%d err=%v", calls.Load(), err)
	}
}

func TestResponsesDeltasKeepItemIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, responsesTestStream(
			`{"type":"response.reasoning_summary_text.delta","delta":"先想"}`,
			`{"type":"response.reasoning_summary_text.delta","delta":"清楚"}`,
			`{"type":"response.output_text.delta","delta":"你好"}`,
			`{"type":"response.output_text.delta","delta":"，贝壳"}`,
			`{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":3,"output_tokens":4}}}`,
		))
	}))
	defer server.Close()
	testCtx := gateway.WithModelHTTP(t.Context(), server.Client())

	events := []map[string]any{}
	loop := testLoop(testCtx, server.URL, func(event map[string]any) { events = append(events, event) })
	round, err := loop.complete(true, false)
	if err != nil {
		t.Fatal(err)
	}
	loop.noteMessage(round)

	reasonID := ""
	messageID := ""
	var reasonDeltas, messageDeltas []string
	for _, event := range events {
		switch event["type"] {
		case "item/started":
			if event["kind"] == "agentReasoning" {
				reasonID = event["itemId"].(string)
			}
			if event["kind"] == "agentMessage" {
				messageID = event["itemId"].(string)
			}
		case "item/agentReasoning/delta":
			if event["itemId"] != reasonID {
				t.Fatalf("reasoning item %v", event["itemId"])
			}
			reasonDeltas = append(reasonDeltas, event["delta"].(string))
		case "item/agentMessage/delta":
			if event["itemId"] != messageID {
				t.Fatalf("message item %v", event["itemId"])
			}
			messageDeltas = append(messageDeltas, event["delta"].(string))
		}
	}
	if reasonID == "" || messageID == "" || reasonID == messageID {
		t.Fatalf("ids reason=%s message=%s", reasonID, messageID)
	}
	if strings.Join(reasonDeltas, "") != "先想清楚" || strings.Join(messageDeltas, "") != "你好，贝壳" {
		t.Fatalf("deltas %v %v", reasonDeltas, messageDeltas)
	}
	if !hasCompleted(events, "item/agentReasoning/completed", reasonID, "先想清楚") || !hasCompleted(events, "item/agentMessage/completed", messageID, "你好，贝壳") {
		t.Fatalf("completed %#v", events)
	}
}

func TestStreamDoesNotRetryAfterFirstDelta(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, responsesTestStream(
			`{"type":"response.output_text.delta","delta":"半句"}`,
			`{"type":"response.incomplete","response":{"status":"incomplete","usage":{"input_tokens":5,"output_tokens":2}}}`,
		))
	}))
	defer server.Close()
	testCtx := gateway.WithModelHTTP(t.Context(), server.Client())

	loop := testLoop(testCtx, server.URL, func(map[string]any) {})
	_, err := loop.complete(true, false)
	if err == nil {
		t.Fatal("expected incomplete stream error")
	}
	if requests != 1 {
		t.Fatalf("retried after first delta: %d", requests)
	}
	if input, output := loop.budget.usageSnapshot(); input != 5 || output != 2 {
		t.Fatalf("incomplete response lost reported usage: %d input, %d output", input, output)
	}
}

func TestResponsesFailureDoesNotRetryOrSwitchToChat(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusTooManyRequests, http.StatusBadGateway} {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			if r.URL.Path != "/v1/responses" {
				t.Errorf("unexpected endpoint %s", r.URL.Path)
			}
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":{"message":"Responses unavailable"}}`)
		}))
		loop := testLoop(gateway.WithModelHTTP(t.Context(), server.Client()), server.URL, func(map[string]any) {})
		_, err := loop.complete(true, false)
		server.Close()
		if err == nil || !strings.Contains(err.Error(), "Responses unavailable") || requests.Load() != 1 {
			t.Fatalf("status=%d requests=%d error=%v", status, requests.Load(), err)
		}
	}
}

func TestCompletionBodyCapsHighEffort(t *testing.T) {
	cases := []struct {
		model, effort, key string
		want               int
	}{
		{"gemini-3.7-flash", "high", "max_tokens", 16384},
		{"gemini-3.7-flash", "xhigh", "max_tokens", 16384},
		{"gemini-3.7-flash", "medium", "max_tokens", 16384},
		{"gemini-3.7-flash", "low", "max_tokens", 8192},
		{"gpt-6-luna", "high", "max_completion_tokens", 16384},
		{"kimi-k3", "xhigh", "max_completion_tokens", 16384},
	}
	for _, item := range cases {
		body, err := completionBody(item.model, []map[string]any{{"role": "user", "content": "你好"}}, nil, item.effort, true)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if json.Unmarshal(body, &payload) != nil {
			t.Fatalf("json %s", item.model)
		}
		got, _ := payload[item.key].(float64)
		if int(got) != item.want {
			t.Fatalf("%s %s %s = %v, want %d", item.model, item.effort, item.key, payload[item.key], item.want)
		}
		for _, key := range []string{"max_tokens", "max_completion_tokens"} {
			if value, ok := payload[key].(float64); ok && int(value) > 16384 {
				t.Fatalf("%s %s = %v", item.model, key, value)
			}
		}
	}
}

func TestResponsesStreamUsesOutputTokenBudgetAndUpgradesEndpointOverride(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/compatible/v3/responses" || r.URL.Query().Get("version") != "stable" {
			t.Errorf("unexpected upstream endpoint: %s", r.URL)
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["max_output_tokens"] != float64(16384) || payload["max_tokens"] != nil || payload["messages"] != nil {
			t.Errorf("unexpected Responses payload: %#v, %v", payload, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, responsesTestText("好的"))
	}))
	defer server.Close()
	testCtx := gateway.WithModelHTTP(t.Context(), server.Client())

	loop := testLoop(testCtx, server.URL, func(map[string]any) {})
	loop.creds.endpointOverride = "/compatible/v3/chat/completions?version=stable"
	round, err := loop.complete(true, false)
	if err != nil || round.content != "好的" {
		t.Fatalf("content %q error %v", round.content, err)
	}
}

func responsesTestStream(events ...string) string {
	return "data: " + strings.Join(events, "\n\ndata: ") + "\n\n"
}

func responsesTestText(text string) string {
	encoded, _ := json.Marshal(text)
	return responsesTestStream(
		`{"type":"response.output_text.delta","delta":`+string(encoded)+`}`,
		`{"type":"response.completed","response":{"status":"completed"}}`,
	)
}

func testLoop(ctx context.Context, base string, send func(map[string]any)) *agentLoop {
	return &agentLoop{
		ctx:      ctx,
		creds:    gatewayCreds{baseURL: base, apiKey: "secret", protocol: "openai"},
		models:   []string{"gemini-3.7-flash"},
		messages: []map[string]any{{"role": "user", "content": "你好"}},
		budget:   newBudget(),
		turnID:   "turn-1",
		send:     send,
		persist:  func(map[string]any) {},
	}
}

func hasCompleted(events []map[string]any, kind, itemID, content string) bool {
	for _, event := range events {
		if event["type"] == kind && event["itemId"] == itemID && event["content"] == content {
			return true
		}
	}
	return false
}

func TestAssistantNeverFallsBackToEnvKeys(t *testing.T) {
	t.Setenv("AI_DRAWING_API_KEY", "env-key-forbidden")
	t.Setenv("AI_API_KEY", "env-key-forbidden")
	r := httptest.NewRequest("POST", "/", nil)
	if _, err := resolveTurnRoute(config.Config{NodeEnv: "development"}, r, "gpt-6-luna", "https://gateway.example", "", "", "", ""); err == nil {
		t.Fatal("expected error when no session or BYOK key is supplied even if env keys are set")
	}
}

func TestStreamReadsInputOutputTokensAndContextBudgetUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
		var request struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		if !request.Stream {
			_, _ = io.WriteString(w, `{"status":"completed","output_text":"压缩摘要","usage":{"input_tokens":110,"output_tokens":35}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, responsesTestStream(
			`{"type":"response.output_text.delta","delta":"你好"}`,
			`{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":42,"output_tokens":18}}}`,
		))
	}))
	defer server.Close()

	testCtx := gateway.WithModelHTTP(t.Context(), server.Client())
	loop := testLoop(testCtx, server.URL, func(map[string]any) {})
	round, err := loop.complete(true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !round.usageOK || round.prompt != 42 || round.completion != 18 {
		t.Fatalf("unexpected stream usage: ok=%v prompt=%d completion=%d", round.usageOK, round.prompt, round.completion)
	}

	budget := newBudget()
	budgetCtx := withUsageBudget(testCtx, budget)
	msgs := make([]map[string]any, 0, 42)
	msgs = append(msgs, map[string]any{"role": "system", "content": "规则"})
	for i := 0; i < 41; i++ {
		msgs = append(msgs, map[string]any{"role": "user", "content": "历史消息"})
	}
	_ = compressHistory(budgetCtx, msgs, gatewayCreds{baseURL: server.URL, apiKey: "secret", protocol: "openai"}, "gemini-3.7-flash", true)
	inTok, outTok := budget.usageSnapshot()
	if inTok != 110 || outTok != 35 {
		t.Fatalf("unexpected compressed history budget tokens: in=%d out=%d", inTok, outTok)
	}
}

func TestGLM53FlashCompletionBodyControlsThinking(t *testing.T) {
	cases := []struct {
		model, effort string
		wantThink     string
		wantEffort    string
	}{
		{"glm-5.3-flash", "low", "disabled", "low"},
		{"glm-5.3-flash", "auto", "disabled", "low"},
		{"glm-5.3-flash", "high", "enabled", "high"},
	}
	for _, tc := range cases {
		body, err := completionBody(tc.model, []map[string]any{{"role": "user", "content": "你好"}}, nil, tc.effort, true)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatal(err)
		}
		thinking, _ := payload["thinking"].(map[string]any)
		if thinking["type"] != tc.wantThink {
			t.Fatalf("%s effort=%s thinking=%v, want %s", tc.model, tc.effort, thinking, tc.wantThink)
		}
		if payload["reasoning_effort"] != tc.wantEffort {
			t.Fatalf("%s effort=%s reasoning_effort=%v, want %s", tc.model, tc.effort, payload["reasoning_effort"], tc.wantEffort)
		}
	}
	if !preserveReasoning("glm-5.3-flash") || !preserveReasoning("glm-5.3") || !preserveReasoning("kimi-k3.1-pro") || !preserveReasoning("deepseek-v4.1-flash-1017") {
		t.Fatal("expected GLM-5.3 / Kimi-K3.1 / DeepSeek-V4.1 to preserve reasoning across tool turns")
	}
}
