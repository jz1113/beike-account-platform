package generate

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	"beike.local/cloud/src/backend/internal/httpx"
)

func imageReceiptRequest(t *testing.T, handler http.Handler, method, workspace, key string, payload map[string]any) map[string]any {
	t.Helper()
	path := "/api/generate/image"
	var body io.Reader
	if method == http.MethodPost {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = strings.NewReader(string(encoded))
	} else {
		path += "?taskKey=" + url.QueryEscape(key) + "&model=gpt-image-2"
	}
	request := httptest.NewRequest(method, path, body)
	request = request.WithContext(httpx.WithWorkspace(request.Context(), workspace))
	request.Header.Set("x-idempotency-key", key)
	if method == http.MethodGet {
		for field, name := range map[string]string{"customBaseUrl": "x-custom-base-url", "customApiKey": "x-custom-api-key", "customProtocol": "x-custom-protocol"} {
			if value, ok := payload[field].(string); ok {
				request.Header.Set(name, value)
			}
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var fields map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &fields); err != nil {
		t.Fatalf("invalid image response %d: %s", response.Code, response.Body.String())
	}
	return fields
}

func serviceImagePayload(base string) map[string]any {
	return map[string]any{"model": "gpt-image-2", "prompt": "海边九宫格", "customBaseUrl": base, "customApiKey": "test-only", "customProtocol": "openai"}
}

func TestImageHTTPRecoversPaidResultFromOriginalKey(t *testing.T) {
	var submits, polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-only" {
			t.Errorf("credentials lost for %s", r.Method)
		}
		if r.Method == http.MethodPost {
			submits.Add(1)
			_, _ = w.Write([]byte(`{"task_id":"service-image"}`))
			return
		}
		polls.Add(1)
		_, _ = w.Write([]byte(`{"status":"SUCCESS","url":"https://cdn.example.com/grid.jpg"}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	handler := modelTestHandler(Image(cfg), server.Client())
	payload := serviceImagePayload(server.URL)
	submitted := imageReceiptRequest(t, handler, http.MethodPost, "owner", "grid-key", payload)
	if submitted["success"] != true || submitted["taskId"] != "service-image" || submitted["recordId"] == "" || submits.Load() != 1 || polls.Load() != 0 {
		t.Fatalf("unexpected submit: %v, submits=%d polls=%d", submitted, submits.Load(), polls.Load())
	}
	for attempt := 0; attempt < 2; attempt++ {
		recovered := imageReceiptRequest(t, handler, http.MethodGet, "owner", "grid-key", payload)
		if recovered["status"] != "SUCCESS" || recovered["resultUrl"] != "https://cdn.example.com/grid.jpg" || recovered["recordId"] != submitted["recordId"] || submits.Load() != 1 || polls.Load() != 1 {
			t.Fatalf("recovered=%v submits=%d polls=%d", recovered, submits.Load(), polls.Load())
		}
	}
}

func TestImageHTTPUsesOriginalCustomTemplateForPolling(t *testing.T) {
	cfg := videoSubmissionTestConfig(t)
	var submits, polls atomic.Int32
	modelClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := `{"state":"ready","image":"https://cdn.example.com/template.jpg"}`
		if r.Method == http.MethodPost {
			submits.Add(1)
			if r.URL.String() != "https://template.example.com/submit" || r.Header.Get("x-api-key") != "test-only" {
				t.Errorf("template submit: url=%s x-api-key=%q", r.URL, r.Header.Get("x-api-key"))
			}
			body = `{"receipt":{"id":"template-job"}}`
		} else {
			polls.Add(1)
			if r.URL.String() != "https://template.example.com/poll/template-job" {
				t.Errorf("template poll URL: %s", r.URL)
			}
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	payload := serviceImagePayload("https://template.example.com")
	payload["customProtocol"] = "template"
	payload["requestTemplate"] = map[string]any{
		"submit": map[string]any{"url": "https://template.example.com/submit", "headers": map[string]any{"x-api-key": "{{apiKey}}"}, "body": `{"prompt":"{{prompt}}","model":"{{model}}"}`},
		"result": map[string]any{"taskIdPath": "receipt.id"},
		"poll":   map[string]any{"url": "https://template.example.com/poll/{{taskId}}", "statusPath": "state", "imageUrlPath": "image", "successValues": []string{"ready"}},
	}
	handler := modelTestHandler(Image(cfg), modelClient)
	submitted := imageReceiptRequest(t, handler, http.MethodPost, "owner", "template-key", payload)
	if submitted["taskId"] != "template-job" || submits.Load() != 1 {
		t.Fatalf("template submit=%v calls=%d", submitted, submits.Load())
	}
	result := imageReceiptRequest(t, handler, http.MethodGet, "owner", "template-key", payload)
	if result["resultUrl"] != "https://cdn.example.com/template.jpg" || submits.Load() != 1 || polls.Load() != 1 {
		t.Fatalf("template result=%v submits=%d polls=%d", result, submits.Load(), polls.Load())
	}
}

func TestImageHTTPRecoversSameProviderTaskNumberByOriginalKey(t *testing.T) {
	var submits, polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			submits.Add(1)
			_, _ = w.Write([]byte(`{"task_id":"same-provider-number"}`))
			return
		}
		polls.Add(1)
		_, _ = w.Write([]byte(`{"status":"SUCCESS","url":"https://cdn.example/result.jpg"}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	handler := modelTestHandler(Image(cfg), server.Client())
	channelA, channelB := serviceImagePayload(server.URL+"/channel-a"), serviceImagePayload(server.URL+"/channel-b")
	firstRecord := submitAndRecoverImage(t, handler, channelA, "operation-a")
	secondRecord := submitAndRecoverImage(t, handler, channelB, "operation-b")
	if firstRecord == secondRecord || submits.Load() != 2 || polls.Load() != 2 {
		t.Fatalf("receipt IDs=%v,%v submits=%d polls=%d", firstRecord, secondRecord, submits.Load(), polls.Load())
	}
	recovered := imageReceiptRequest(t, handler, http.MethodGet, "owner", "operation-b", channelB)
	if recovered["recordId"] != secondRecord || recovered["resultUrl"] == "" || submits.Load() != 2 || polls.Load() != 2 {
		t.Fatalf("recovery confused channels: %v submits=%d polls=%d", recovered, submits.Load(), polls.Load())
	}
}

func submitAndRecoverImage(t *testing.T, handler http.Handler, payload map[string]any, key string) any {
	t.Helper()
	submitted := imageReceiptRequest(t, handler, http.MethodPost, "owner", key, payload)
	if submitted["taskId"] != "same-provider-number" || submitted["recordId"] == "" {
		t.Fatalf("submit %s: %v", key, submitted)
	}
	recovered := imageReceiptRequest(t, handler, http.MethodGet, "owner", key, payload)
	if recovered["status"] != "SUCCESS" || recovered["resultUrl"] == "" || recovered["recordId"] != submitted["recordId"] {
		t.Fatalf("recover %s: %v", key, recovered)
	}
	return recovered["recordId"]
}

func TestImageRouteBindsTemplatePollURLAcrossRestart(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	template := `{"submit":{"url":"https://template.example/submit"},"result":{"taskIdPath":"id"},"poll":{"url":"https://template.example/poll/{{taskId}}","statusPath":"status","imageUrlPath":"url","successValues":["完成🎨"]}}`
	body, _ := json.Marshal(map[string]any{"model": "gpt-image-2", "prompt": "test", "customBaseUrl": server.URL, "customApiKey": "test-only", "customProtocol": "template", "requestTemplate": json.RawMessage(template)})
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/generate/image", strings.NewReader(string(body)))
	route := imageRouteFingerprint(server.URL, "test-only", "template", json.RawMessage(template))
	claim, status, message := claimImageSubmissionWithRoute(r.Context(), cfg, r.Header, payload, "gpt-image-2", "test", "high", "1024x1024", "template-key", route)
	if status != 0 {
		t.Fatalf("claim %d %s", status, message)
	}
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	err = settleImageSubmission(r.Context(), db, claim.recordID, imageTaskDraft{TaskID: "template-pinned", Status: "IN_PROGRESS"})
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	imageRequestTemplates.Delete(claim.recordID)
	check := func(rawTemplate string) (int, map[string]any) {
		query := httptest.NewRequest(http.MethodGet, "/api/generate/image?taskId=template-pinned&model=gpt-image-2", nil)
		query.Header.Set("x-custom-base-url", server.URL)
		query.Header.Set("x-custom-api-key", "test-only")
		query.Header.Set("x-custom-protocol", "template")
		query.Header.Set("x-request-template", rawTemplate)
		_, status, response := checkImageRoute(query.Context(), cfg, MediaInputFrom(query), "template-pinned")
		return status, response
	}
	status, changed := check(strings.ReplaceAll(template, "template.example", "other-template.example"))
	if status != http.StatusConflict {
		t.Fatalf("changed template allowed: %d %v", status, changed)
	}
	var parsed any
	_ = json.Unmarshal([]byte(template), &parsed)
	reordered, _ := json.Marshal(parsed)
	for _, header := range []string{string(reordered), "base64." + base64.StdEncoding.EncodeToString(reordered)} {
		if status, restored := check(header); status != 0 {
			t.Fatalf("equivalent template rejected: %d %v", status, restored)
		}
	}
}

func TestImageRoutePersistsAndBlocksChangedChannelBeforeUpstream(t *testing.T) {
	var posts, polls, otherCalls atomic.Int32
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-only" {
			t.Error("unexpected credential")
		}
		if r.Method == http.MethodPost {
			posts.Add(1)
			_, _ = w.Write([]byte(`{"task_id":"pinned-task"}`))
		} else {
			polls.Add(1)
			_, _ = w.Write([]byte(`{"data":{"status":"SUCCESS","url":"https://media.example/pinned.png"}}`))
		}
	}))
	defer original.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { otherCalls.Add(1); w.WriteHeader(http.StatusNotFound) }))
	defer other.Close()
	cfg := videoSubmissionTestConfig(t)
	submitted := imageSubmissionPost(modelTestHandler(Image(cfg), original.Client()), original.URL, "pinned-key", "test", "owner")
	if submitted.Code != http.StatusOK {
		t.Fatalf("submit %d %s", submitted.Code, submitted.Body.String())
	}
	db, err := openTaskDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var fingerprint string
	err = db.QueryRow(`SELECT "routeFingerprint" FROM "ImageTask" WHERE "taskId" = 'pinned-task'`).Scan(&fingerprint)
	_ = db.Close()
	if err != nil || len(fingerprint) != 64 || strings.Contains(fingerprint, "test-only") {
		t.Fatalf("invalid route digest: %v", err)
	}

	for _, tc := range []struct{ name, base, key, protocol, query string }{
		{"changed-address", other.URL, "test-only", "", "taskId=pinned-task"},
		{"rotated-key", original.URL, "new-account", "", "taskId=pinned-task"},
		{"changed-protocol", original.URL, "test-only", "dashscope", "taskId=pinned-task"},
		{"keyed-recovery", other.URL, "test-only", "", "taskKey=pinned-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/generate/image?"+tc.query+"&model=gpt-image-2", nil)
			r = r.WithContext(httpx.WithWorkspace(r.Context(), "owner"))
			r.Header.Set("x-custom-base-url", tc.base)
			r.Header.Set("x-custom-api-key", tc.key)
			r.Header.Set("x-custom-protocol", tc.protocol)
			w := httptest.NewRecorder()
			// A fresh handler and DB connection rely only on the persistent receipt.
			modelTestHandler(Image(cfg), original.Client()).ServeHTTP(w, r)
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"task_route_changed"`) || !strings.Contains(w.Body.String(), `"submissionUnknown":true`) {
				t.Fatalf("query %d %s", w.Code, w.Body.String())
			}
			if posts.Load() != 1 || polls.Load() != 0 || otherCalls.Load() != 0 {
				t.Fatal("route conflict contacted a provider")
			}
		})
	}
	r := httptest.NewRequest(http.MethodGet, "/api/generate/image?taskId=pinned-task&model=gpt-image-2", nil)
	r = r.WithContext(httpx.WithWorkspace(r.Context(), "owner"))
	r.Header.Set("x-custom-base-url", original.URL)
	r.Header.Set("x-custom-api-key", "test-only")
	w := httptest.NewRecorder()
	modelTestHandler(Image(cfg), original.Client()).ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "pinned.png") || polls.Load() != 1 || posts.Load() != 1 {
		t.Fatalf("restore original route: %d %s polls=%d posts=%d", w.Code, w.Body.String(), polls.Load(), posts.Load())
	}
}

func TestImageHTTPPreservesUsageAcrossPollFailureAndRecovery(t *testing.T) {
	var submits, polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			submits.Add(1)
			_, _ = w.Write([]byte(`{"task_id":"charged-image","usage":{"prompt_tokens":11}}`))
			return
		}
		polls.Add(1)
		_, _ = w.Write([]byte(`{"status":"FAILURE","message":"charged but failed","usage":{"completion_tokens":7}}`))
	}))
	defer server.Close()
	cfg := videoSubmissionTestConfig(t)
	db, openErr := openTaskDB(cfg)
	if openErr != nil {
		t.Fatal(openErr)
	}
	if _, err := db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	handler := modelTestHandler(Image(cfg), server.Client())
	payload := serviceImagePayload(server.URL)
	submitted := imageReceiptRequest(t, handler, http.MethodPost, "owner", "charged-op", payload)
	if submitted["taskId"] != "charged-image" {
		t.Fatalf("unexpected submit receipt: %v", submitted)
	}
	for attempt := 0; attempt < 2; attempt++ {
		receipt := imageReceiptRequest(t, handler, http.MethodGet, "owner", "charged-op", payload)
		usage := gatewaydomain.NormalizeUsage(receipt)
		if receipt["status"] != "FAILURE" || usage == nil || usage["promptTokens"] != float64(11) || usage["completionTokens"] != float64(7) || usage["totalTokens"] != float64(18) {
			t.Fatalf("paid usage lost: %v", receipt)
		}
		if submits.Load() != 1 || polls.Load() != 1 {
			t.Fatalf("terminal recovery called model: submits=%d polls=%d", submits.Load(), polls.Load())
		}
	}
}

func TestImageHTTPKeepsBilledSubmissionFailureOnSameKeyReplay(t *testing.T) {
	for _, status := range []int{200, 400, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var submits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				submits.Add(1)
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"message":"output unavailable","usage":{"total_tokens":23}}`))
			}))
			defer server.Close()
			cfg := videoSubmissionTestConfig(t)
			db, openErr := openTaskDB(cfg)
			if openErr != nil {
				t.Fatal(openErr)
			}
			if _, err := db.Exec(`ALTER TABLE "ImageTask" ADD COLUMN "usage" TEXT`); err != nil {
				t.Fatal(err)
			}
			db.Close()

			handler := modelTestHandler(Image(cfg), server.Client())
			payload := serviceImagePayload(server.URL)
			for attempt := 0; attempt < 2; attempt++ {
				receipt := imageReceiptRequest(t, handler, http.MethodPost, "owner", "paid-submit-failure", payload)
				if usage := gatewaydomain.NormalizeUsage(receipt); receipt["success"] != false || usage == nil || usage["totalTokens"] != float64(23) || (receipt["resultUrl"] != nil && receipt["resultUrl"] != "") {
					t.Fatalf("paid submission lost: %v", receipt)
				}
			}
			if submits.Load() != 1 {
				t.Fatal("paid submission repeated", submits.Load())
			}
		})
	}
}
