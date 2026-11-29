package assets

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/database"
	"beike.local/cloud/src/backend/internal/platform/database/migrate"
	"beike.local/cloud/src/backend/internal/platform/network"
)

func setupExpiredHistoryTest(t *testing.T) (config.Config, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "history.db")
	if err := migrate.Run(path, "../../../..", false); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenRequired(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return config.Config{DatabaseURL: "file:" + path, Root: "../../../.."}, db
}

func addHistoryTask(t *testing.T, db *sql.DB, workspace, id, media, status, url string, age time.Duration) {
	t.Helper()
	date := time.Now().UTC().Add(-age).Format(time.RFC3339Nano)
	_, err := db.Exec(`INSERT INTO ImageTask (id,workspaceId,taskId,idempotencyKey,mediaType,status,resultUrl,prompt,createdAt,updatedAt)
		VALUES (?,?,?,?,?,?,?,'',?,?)`, id, workspace, "upstream-"+id, "operation-"+id, media, status, url, date, date)
	if err != nil {
		t.Fatal(err)
	}
}

type expiryTestTransport func(*http.Request) (*http.Response, error)

func (f expiryTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func requestExpiryCheck(t *testing.T, cfg config.Config, workspace, id, url string, transport expiryTestTransport) int {
	t.Helper()
	body, err := json.Marshal(map[string]any{"expiredImage": map[string]string{"id": id, "resultUrl": url}})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodDelete, "/api/assets/tasks", bytes.NewReader(body))
	ctx := network.WithMediaClient(httpx.WithWorkspace(request.Context(), workspace), &http.Client{Transport: transport})
	response := httptest.NewRecorder()
	DeleteTasks(cfg).ServeHTTP(response, request.WithContext(ctx))
	var result struct {
		Success bool
		Count   int
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil || !result.Success {
		t.Fatalf("expiry check HTTP %d: %s", response.Code, response.Body)
	}
	return result.Count
}

func readHistoryPage(t *testing.T, cfg config.Config, workspace string, page, size int) (int, []string) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/assets/tasks?page=%d&pageSize=%d", page, size), nil)
	ctx := httpx.WithWorkspace(request.Context(), workspace)
	ctx = network.WithMediaClient(ctx, &http.Client{Transport: expiryTestTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("listing generation history unexpectedly contacted a remote image host")
		return nil, nil
	})})
	response := httptest.NewRecorder()
	Tasks(cfg).ServeHTTP(response, request.WithContext(ctx))
	var result struct {
		Total int
		Tasks []struct{ ID string }
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil {
		t.Fatalf("history read HTTP %d: %s", response.Code, response.Body)
	}
	ids := make([]string, 0, len(result.Tasks))
	for _, task := range result.Tasks {
		ids = append(ids, task.ID)
	}
	return result.Total, ids
}

func TestExpiredHistoryListSkipsDeadSignaturesBeforePagination(t *testing.T) {
	cfg, db := setupExpiredHistoryTest(t)
	const cosURL = "https://output-42.cos.ap-guangzhou.myqcloud.com/a.png?q-sign-algorithm=sha1&q-ak=sample&q-signature=1234567890abcdef1234567890abcdef12345678&q-sign-time=1500000000;1500003600"
	addHistoryTask(t, db, "local", "expired", "image", "SUCCESS", cosURL, time.Hour)
	addHistoryTask(t, db, "local", "archived", "image", "SUCCESS", "/storage/local/ok.png", 2*time.Hour)
	addHistoryTask(t, db, "local", "embedded", "image", "SUCCESS", "data:image/png;base64,AA==", 3*time.Hour)
	for i, want := range []string{"archived", "embedded"} {
		total, ids := readHistoryPage(t, cfg, "local", i+1, 1)
		if total != 2 || !slices.Equal(ids, []string{want}) {
			t.Fatalf("page %d returned total %d, IDs %v; expected 2 and [%s]", i+1, total, ids, want)
		}
	}
	var taskID string
	if err := db.QueryRow(`SELECT taskId FROM ImageTask WHERE workspaceId='local' AND idempotencyKey='operation-expired' AND status='SUCCESS'`).Scan(&taskID); err != nil || taskID != "upstream-expired" {
		t.Fatalf("original image operation receipt: task %q, err %v", taskID, err)
	}
	if _, err := db.Exec(`UPDATE ImageTask SET resultUrl='/storage/local/recovered.png' WHERE id='expired'`); err != nil {
		t.Fatal(err)
	}
	total, ids := readHistoryPage(t, cfg, "local", 1, 1)
	if total != 3 || !slices.Equal(ids, []string{"expired"}) {
		t.Fatalf("archived replacement was not restored at its original timeline position: total %d, IDs %v", total, ids)
	}
}

func TestExpiredHistoryRequiresPermanentOriginFailureAndMatchingRecord(t *testing.T) {
	cfg, db := setupExpiredHistoryTest(t)
	const remote = "https://webstatic.aiproxy.vip/images/"
	const old = 48 * time.Hour
	addHistoryTask(t, db, "other", "outside", "image", "SUCCESS", remote+"outside.png", old)
	addHistoryTask(t, db, "local", "sibling", "image", "SUCCESS", remote+"gone.png", old)
	for _, tc := range []struct {
		id, media, status, storedURL, requestedURL string
		age                                        time.Duration
		originStatus, removed                      int
	}{
		{"gone", "image", "SUCCESS", remote + "gone.png", remote + "gone.png", time.Minute, 410, 1},
		{"old-missing", "image", "SUCCESS", remote + "missing.png", remote + "missing.png", old, 404, 1},
		{"fresh-missing", "image", "SUCCESS", remote + "fresh.png", remote + "fresh.png", time.Minute, 404, 0},
		{"unavailable", "image", "SUCCESS", remote + "unavailable.png", remote + "unavailable.png", old, 502, 0},
		{"denied", "image", "SUCCESS", remote + "denied.png", remote + "denied.png", old, 403, 0},
		{"changed-url", "image", "SUCCESS", remote + "new.png", remote + "old.png", old, 410, 0},
		{"archive", "image", "SUCCESS", "/storage/local/ok.png", "/storage/local/ok.png", old, 410, 0},
		{"pending", "image", "IN_PROGRESS", remote + "pending.png", remote + "pending.png", old, 410, 0},
		{"video", "video", "SUCCESS", remote + "video.mp4", remote + "video.mp4", old, 410, 0},
	} {
		t.Run(tc.id, func(t *testing.T) {
			addHistoryTask(t, db, "local", tc.id, tc.media, tc.status, tc.storedURL, tc.age)
			transport := func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != tc.storedURL || tc.storedURL != tc.requestedURL || !strings.HasPrefix(tc.storedURL, remote) || tc.media != "image" || tc.status != "SUCCESS" {
					t.Fatalf("unexpected origin check for %s: %s", tc.id, req.URL)
				}
				return &http.Response{StatusCode: tc.originStatus, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
			}
			if got := requestExpiryCheck(t, cfg, "local", tc.id, tc.requestedURL, transport); got != tc.removed {
				t.Fatalf("removed %d, expected %d", got, tc.removed)
			}
			if tc.removed == 1 {
				requestExpiryCheck(t, cfg, "local", tc.id, tc.requestedURL, transport)
			}
			_, ids := readHistoryPage(t, cfg, "local", 1, 100)
			if slices.Contains(ids, tc.id) == (tc.removed == 1) || !slices.Contains(ids, "sibling") {
				t.Fatalf("unexpected visible rows after expiry check: %v", ids)
			}
		})
	}
	requestExpiryCheck(t, cfg, "local", "outside", remote+"outside.png", func(*http.Request) (*http.Response, error) {
		t.Fatal("another workspace's result URL was probed")
		return nil, nil
	})
	total, ids := readHistoryPage(t, cfg, "other", 1, 100)
	if total != 1 || !slices.Equal(ids, []string{"outside"}) {
		t.Fatalf("other workspace's history changed: total %d, IDs %v", total, ids)
	}
}

func TestExpiredHistoryKeepsReplacementWrittenDuringOriginCheck(t *testing.T) {
	cfg, db := setupExpiredHistoryTest(t)
	const original = "https://webstatic.aiproxy.vip/images/old.png"
	const archived = "/storage/local/new.png"
	addHistoryTask(t, db, "local", "race", "image", "SUCCESS", original, 48*time.Hour)
	checked := false
	count := requestExpiryCheck(t, cfg, "local", "race", original, func(*http.Request) (*http.Response, error) {
		checked = true
		if _, err := db.Exec(`UPDATE ImageTask SET resultUrl=? WHERE id='race'`, archived); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: http.StatusGone, Header: http.Header{}, Body: http.NoBody}, nil
	})
	total, ids := readHistoryPage(t, cfg, "local", 1, 100)
	if !checked || count != 0 || total != 1 || !slices.Equal(ids, []string{"race"}) {
		t.Fatalf("origin checked %t, removed %d, visible total %d, IDs %v", checked, count, total, ids)
	}
}
