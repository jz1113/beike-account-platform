package generate

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/relay"
)

func TestSandVideoPollScopesBYOKAndPlatformWithSameUpstreamID(t *testing.T) {
	cfg, db := platformVideoTestDatabase(t)
	ctx := t.Context()
	const taskID = "9223372036854775703"
	const owner = "sand-owner"
	const email = "sand@example.test"
	key, raw, _, err := relay.CreatePlatformKey(ctx, db, relay.CreatePlatformKeyInput{Points: 1000, PaidCents: 10000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO "User" ("id","email","workspaceId","createdAt","updatedAt") VALUES (?,?,'sand-workspace','','')`, owner, email); err != nil {
		t.Fatal(err)
	}
	if _, err := relay.BindUserKey(ctx, db, owner, email, raw); err != nil {
		t.Fatal(err)
	}
	ch, err := relay.SaveChannel(ctx, db, cfg, "", relay.UpsertChannelInput{Name: "Sand platform", Protocol: "sandai", BaseURL: gateway.SandAIBaseURL, APIKeys: []string{"platform-fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := relay.UpsertChannelBinding(ctx, db, cfg.Root, ch.ID, relay.UpsertBindingInput{CanonicalModelID: gateway.SandVideoModel, UpstreamModelID: gateway.SandVideoModel, Modality: "video", VerifiedStatus: "passed"}); err != nil {
		t.Fatal(err)
	}

	type receipt struct{ mode, operation, workspace, record string }
	cloud := receipt{mode: "platform_only", operation: "sand-cloud", workspace: "sand-workspace"}
	byok := receipt{mode: "byok_only", operation: "sand-byok", workspace: "byok-workspace"}
	other := receipt{mode: "byok_only", operation: "sand-other", workspace: "other-workspace"}
	read := map[string]int{}
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		credential := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if credential != "platform-fixture" && credential != "byok-fixture" {
			t.Fatal("wrong provider credential")
		}
		status, body := http.StatusAccepted, `{"id":"`+taskID+`"}`
		if r.Method == http.MethodGet {
			read[credential]++
			status, body = http.StatusOK, fmt.Sprintf(`{"id":%q,"status":"succeeded","output":{"videoUrl":"https://cdn.example/%s.mp4"}}`, taskID, credential)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	call := func(rec receipt, submit bool) *httptest.ResponseRecorder {
		t.Helper()
		method, path, payload := http.MethodGet, "/api/generate/video?taskId="+taskID, ""
		if submit {
			method, path, payload = http.MethodPost, "/api/generate/video", `{"model":"magi-2","prompt":"海边","duration":8,"aspect_ratio":"16:9"}`
		}
		requestCtx := httpx.WithUserID(httpx.WithWorkspace(ctx, rec.workspace), owner)
		r := httptest.NewRequestWithContext(requestCtx, method, path, strings.NewReader(payload))
		r.Header.Set("x-relay-mode", rec.mode)
		r.Header.Set("x-idempotency-key", rec.operation)
		if rec.record != "" {
			r.Header.Set("x-task-record-id", rec.record)
		}
		if rec.mode == "byok_only" {
			r.Header.Set("x-custom-api-key", "byok-fixture")
			r.Header.Set("x-custom-base-url", gateway.SandAIBaseURL)
		}
		w := httptest.NewRecorder()
		modelTestHandler(Video(cfg), client).ServeHTTP(w, r)
		return w
	}
	for _, rec := range []*receipt{&cloud, &byok, &other} {
		w := call(*rec, true)
		var body struct {
			RecordID string `json:"recordId"`
			TaskID   string `json:"taskId"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.RecordID == "" || body.TaskID != taskID {
			t.Fatalf("submit %s: %d %s", rec.operation, w.Code, w.Body)
		}
		rec.record = body.RecordID
	}

	for _, rec := range []receipt{other, byok} {
		w := call(rec, false)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "byok-fixture.mp4") {
			t.Fatalf("BYOK receipt %s: %d %s", rec.operation, w.Code, w.Body)
		}
		bal, err := relay.GetPlatformKeyByID(ctx, db, key.ID)
		if err != nil || bal.MicrosUsed != 0 || bal.MicrosReserved <= 0 {
			t.Fatalf("BYOK changed the pending platform charge: %+v %v", bal, err)
		}
	}
	wrong := cloud
	wrong.workspace = other.workspace
	if w := call(wrong, false); w.Code != 404 {
		t.Fatalf("cross-workspace receipt: %d %s", w.Code, w.Body)
	}
	w := call(cloud, false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "platform-fixture.mp4") || read["platform-fixture"] != 1 || read["byok-fixture"] != 2 {
		t.Fatalf("cloud receipt: %d %s, reads=%v", w.Code, w.Body, read)
	}
	bal, err := relay.GetPlatformKeyByID(ctx, db, key.ID)
	if err != nil || bal.MicrosReserved != 0 || bal.MicrosUsed != 80_000_000 {
		t.Fatalf("expected eight seconds of usage on the platform key: %+v %v", bal, err)
	}
}
