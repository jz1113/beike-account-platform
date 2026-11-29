package generate

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
	"beike.local/cloud/src/backend/internal/relay"
)

func platformVideoTestDatabase(t *testing.T) (config.Config, *sql.DB) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "platform-video.db")
	t.Setenv("AZHUO_DATA_DIR", filepath.Dir(file))
	cfg := config.Config{Root: root, DatabasePath: file, DatabaseURL: "file:" + file, AccessToken: "fixture-access", RelaySecretKey: "fixture-relay-secret"}
	if err := migrate.Run(file, root, false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return cfg, db
}

func TestPlatformVideoPollKeepsReservationForEachRecord(t *testing.T) {
	cfg, db := platformVideoTestDatabase(t)
	root := cfg.Root
	ctx := t.Context()

	const taskID = "provider-local-task-1"
	var records []string
	var channels []string
	var platformKeys []string
	var submitCalls, pollCalls [2]atomic.Int32
	var modelClients [2]*http.Client
	for i := range 2 {
		userID, workspace := fmt.Sprintf("video-user-%d", i), fmt.Sprintf("video-workspace-%d", i)
		email := fmt.Sprintf("video-%d@example.test", i)
		requestCtx := httpx.WithUserID(httpx.WithWorkspace(ctx, workspace), userID)
		if _, err := db.Exec(`INSERT INTO "User" ("id","email","workspaceId","createdAt","updatedAt") VALUES (?,?,?,'','')`, userID, email, workspace); err != nil {
			t.Fatal(err)
		}
		platformKey, rawKey, _, err := relay.CreatePlatformKey(ctx, db, relay.CreatePlatformKeyInput{Points: 1000, PaidCents: 10000})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := relay.BindUserKey(ctx, db, userID, email, rawKey); err != nil {
			t.Fatal(err)
		}
		platformKeys = append(platformKeys, platformKey.ID)
		secret := fmt.Sprintf("provider-secret-%d", i)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Header.Get("Authorization") != "Bearer "+secret {
				t.Errorf("provider %d received another provider's credentials", i)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.Method == http.MethodPost {
				submitCalls[i].Add(1)
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["model"] != "provider-veo" {
					t.Errorf("wrong upstream model: %v, err=%v", body["model"], err)
				}
				_, _ = fmt.Fprintf(w, `{"task_id":%q}`, taskID)
				return
			}
			pollCalls[i].Add(1)
			// An original credential can be retired while the verified GET is in
			// flight. Its authenticated answer still belongs to this reservation.
			if _, err := db.Exec(`UPDATE RelayChannel SET apiKeysEncrypted='' WHERE name=?`, fmt.Sprintf("provider-%d", i)); err != nil {
				t.Errorf("retire fixture credential: %v", err)
			}
			_, _ = fmt.Fprintf(w, `{"status":"SUCCESS","video_url":"https://cdn.example.test/video-%d.mp4"}`, i)
		}))
		t.Cleanup(upstream.Close)
		modelClient := upstream.Client()
		modelClients[i] = modelClient
		ch, err := relay.SaveChannel(ctx, db, cfg, "", relay.UpsertChannelInput{Name: fmt.Sprintf("provider-%d", i), BaseURL: upstream.URL, APIKeys: []string{secret}})
		if err != nil {
			t.Fatal(err)
		}
		channels = append(channels, ch.ID)
		if _, err := relay.UpsertChannelBinding(ctx, db, root, ch.ID, relay.UpsertBindingInput{CanonicalModelID: "veo3.1", UpstreamModelID: "provider-veo", Modality: "video", VerifiedStatus: "passed"}); err != nil {
			t.Fatal(err)
		}

		r := httptest.NewRequestWithContext(gateway.WithModelHTTP(requestCtx, modelClient), http.MethodPost, "/api/generate/video", strings.NewReader(`{"model":"veo3.1","prompt":"海边","duration":8}`))
		r.Header.Set("x-relay-mode", "platform_only")
		r.Header.Set("x-idempotency-key", fmt.Sprintf("platform-video-%d", i))
		w := httptest.NewRecorder()
		modelTestHandler(Video(cfg), modelClient).ServeHTTP(w, r)
		var response struct {
			RecordID string `json:"recordId"`
			TaskID   string `json:"taskId"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.TaskID != taskID || response.RecordID == "" {
			t.Fatalf("submit %d: %d %s", i, w.Code, w.Body.String())
		}
		retry := httptest.NewRequestWithContext(r.Context(), http.MethodPost, "/api/generate/video", strings.NewReader(`{"prompt":"海边","duration":8,"model":"veo3.1"}`))
		retry.Header = r.Header.Clone()
		recovered := httptest.NewRecorder()
		modelTestHandler(Video(cfg), modelClient).ServeHTTP(recovered, retry)
		var prior struct {
			RecordID string `json:"recordId"`
			TaskID   string `json:"taskId"`
		}
		if recovered.Code != http.StatusOK || json.Unmarshal(recovered.Body.Bytes(), &prior) != nil || prior.RecordID != response.RecordID || prior.TaskID != taskID || submitCalls[i].Load() != 1 {
			t.Fatalf("platform POST must recover the original receipt once: %d %s", recovered.Code, recovered.Body.String())
		}
		var bound string
		if err := db.QueryRow(`SELECT mediaRecordId FROM Reservation WHERE submissionId=?`, "vid:"+r.Header.Get("x-idempotency-key")).Scan(&bound); err != nil || bound != response.RecordID {
			t.Fatalf("expected reservation to reference its claimed local media record, got %q: %v", bound, err)
		}
		records = append(records, response.RecordID)
		// Stop new submissions selecting this channel; its accepted task must remain queryable.
		if _, err := db.Exec(`UPDATE "RelayChannel" SET "status"='disabled' WHERE "id"=?`, ch.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE "Reservation" SET "createdAt"=? WHERE "submissionId"=?`, fmt.Sprintf("2026-11-16T00:00:0%d.000Z", i), fmt.Sprintf("vid:platform-video-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := relay.ResolvePinnedRoute(ctx, cfg, "", taskID); ok {
		t.Fatal("an unscoped colliding task ID must not pick a reservation")
	}
	for i := range records {
		subID := fmt.Sprintf("vid:platform-video-%d", i)
		owner := httpx.WithUserID(httpx.WithWorkspace(ctx, fmt.Sprintf("video-workspace-%d", i)), fmt.Sprintf("video-user-%d", i))
		pinned, ok := relay.ResolvePinnedRoute(owner, cfg, subID, taskID)
		if !ok || pinned.ChannelID != channels[i] {
			t.Errorf("submission identity did not select its own channel: %+v", pinned)
		}
		if _, ok := relay.ResolvePinnedRoute(owner, cfg, subID, "different-task"); ok {
			t.Error("mismatched task ID must not resolve a submission")
		}
		wrongUser := httpx.WithUserID(owner, fmt.Sprintf("video-user-%d", 1-i))
		if _, ok := relay.ResolvePinnedRoute(wrongUser, cfg, subID, taskID); ok {
			t.Error("another user must not resolve the reservation by submission ID")
		}
	}
	// Recreate handlers and clear the process cache, as after a restart. Poll the
	// older receipt first while a newer reservation has the same upstream task ID.
	videoQueries.Clear()
	for i, recordID := range records {
		requestCtx := httpx.WithUserID(httpx.WithWorkspace(ctx, fmt.Sprintf("video-workspace-%d", i)), fmt.Sprintf("video-user-%d", i))
		if i == 0 {
			checkIndependentBYOKReceipt(t, cfg, db, requestCtx)
		} else {
			// An older platform receipt has no explicit local record ID. Its
			// stored route digest must still prove the provider account.
			if _, err := db.Exec(`UPDATE Reservation SET mediaRecordId='',requestFingerprint='' WHERE submissionId='vid:platform-video-1'`); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequestWithContext(gateway.WithModelHTTP(requestCtx, modelClients[i]), http.MethodGet, "/api/generate/video?taskId="+taskID+"&model=veo3.1", nil)
		r.Header.Set("x-task-record-id", recordID)
		var original string
		if err := db.QueryRow(`SELECT apiKeysEncrypted FROM RelayChannel WHERE id=?`, channels[i]).Scan(&original); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE RelayChannel SET apiKeysEncrypted='' WHERE id=?`, channels[i]); err != nil {
			t.Fatal(err)
		}
		unavailable := httptest.NewRecorder()
		Video(cfg).ServeHTTP(unavailable, r)
		if unavailable.Code != http.StatusConflict || !strings.Contains(unavailable.Body.String(), "task_route_unavailable") || pollCalls[i].Load() != 0 {
			t.Fatalf("unavailable original channel must wait: %d %s polls=%d", unavailable.Code, unavailable.Body.String(), pollCalls[i].Load())
		}
		var held int
		if err := db.QueryRow(`SELECT count(*) FROM Reservation r JOIN RelaySettlementIntent i ON i.reservationId=r.id
			WHERE r.channelId=? AND r.status='reserved' AND i.outcome='awaiting'`, channels[i]).Scan(&held); err != nil || held != 1 {
			t.Fatalf("original funding hold=%d err=%v", held, err)
		}
		if _, err := db.Exec(`UPDATE RelayChannel SET apiKeysEncrypted=? WHERE id=?`, original, channels[i]); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		Video(cfg).ServeHTTP(w, r)
		var response map[string]any
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response["status"] != "SUCCESS" || response["resultUrl"] != fmt.Sprintf("https://cdn.example.test/video-%d.mp4", i) {
			t.Errorf("poll record %d: %d %s", i, w.Code, w.Body.String())
		}
		var status, channelID string
		if err := db.QueryRow(`SELECT "status","channelId" FROM "Reservation" WHERE "submissionId"=?`, fmt.Sprintf("vid:platform-video-%d", i)).Scan(&status, &channelID); err != nil {
			t.Fatal(err)
		}
		if status != "settled" || channelID != channels[i] {
			t.Errorf("record %d reservation: status=%s channel=%s", i, status, channelID)
		}
		// A refreshed client can read the durable result without querying or billing again.
		repeated := httptest.NewRecorder()
		Video(cfg).ServeHTTP(repeated, r)
		if repeated.Code != http.StatusOK || !strings.Contains(repeated.Body.String(), `"status":"SUCCESS"`) || submitCalls[i].Load() != 1 || pollCalls[i].Load() != 1 {
			t.Errorf("record %d replay: %d %s submits=%d polls=%d", i, repeated.Code, repeated.Body.String(), submitCalls[i].Load(), pollCalls[i].Load())
		}
	}
	for _, keyID := range platformKeys {
		key, err := relay.GetPlatformKeyByID(ctx, db, keyID)
		if err != nil || key.MicrosReserved != 0 || key.MicrosUsed <= 0 {
			t.Errorf("tasks did not settle independently: %+v err=%v", key, err)
		}
	}
	var logs int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "RelayLog" WHERE "status"='success'`).Scan(&logs); err != nil || logs != 2 {
		t.Errorf("want two settlement logs, got %d err=%v", logs, err)
	}
}

// A second original request in the same workspace may get the same task ID
// from an independently authenticated provider account.
func checkIndependentBYOKReceipt(t *testing.T, cfg config.Config, db *sql.DB, ctx context.Context) {
	t.Helper()
	const taskID = "two-provider-accounts"
	// The platform has an upstream receipt while its local write is still pending.
	// The production schema permits one ImageTask with a given ID per workspace.
	if _, err := db.Exec(`INSERT INTO Reservation(id,submissionId,userId,keyId,workspaceId,requestUserId,channelId,createdAt,updatedAt,
		upstreamTaskId,credentialFingerprint,canonicalModelId,upstreamModelId,modality)
		SELECT 'pending-platform-fixture','vid:pending-other',userId,keyId,workspaceId,requestUserId,channelId,createdAt,updatedAt,
		?,credentialFingerprint,canonicalModelId,upstreamModelId,modality FROM Reservation WHERE submissionId='vid:platform-video-0'`, taskID); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer own-secret" {
			t.Error("expected the BYOK credential")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			fmt.Fprintf(w, `{"task_id":%q}`, taskID)
			return
		}
		fmt.Fprint(w, `{"status":"SUCCESS","video_url":"https://cdn.example.test/byok.mp4"}`)
	}))
	defer provider.Close()
	ctx = gateway.WithModelHTTP(ctx, provider.Client())
	body := fmt.Sprintf(`{"prompt":"工作室短片","model":"veo3.1","duration":8,"customBaseUrl":%q,"customApiKey":"own-secret"}`, provider.URL)
	post := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/generate/video", strings.NewReader(body))
	post.Header.Set("x-idempotency-key", "own-video")
	post.Header.Set("x-relay-mode", "byok_only")
	submitted := httptest.NewRecorder()
	Video(cfg).ServeHTTP(submitted, post)
	var receipt struct{ RecordID, TaskID string }
	if submitted.Code != http.StatusOK || json.Unmarshal(submitted.Body.Bytes(), &receipt) != nil || receipt.RecordID == "" || receipt.TaskID != taskID {
		t.Fatalf("BYOK submit: %d %s", submitted.Code, submitted.Body.String())
	}
	get := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/generate/video?taskId="+taskID+"&model=veo3.1", nil)
	get.Header.Set("x-task-record-id", receipt.RecordID)
	get.Header.Set("x-custom-base-url", provider.URL)
	get.Header.Set("x-custom-api-key", "own-secret")
	response := httptest.NewRecorder()
	Video(cfg).ServeHTTP(response, get)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "byok.mp4") || calls.Load() != 2 {
		t.Fatalf("BYOK poll: %d %s calls=%d", response.Code, response.Body.String(), calls.Load())
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM Reservation WHERE id='pending-platform-fixture'`).Scan(&status); err != nil || status != "reserved" {
		t.Fatalf("independent BYOK receipt changed a platform reservation: %q %v", status, err)
	}
}
