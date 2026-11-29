package generate

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
)

func TestGeneratedImageArchivesOriginalBeforeReturningHistoryReceipt(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	const remote = "https://files.metaso.cn/result.png?signature=fixture%2Fsignature"

	for _, tc := range []struct {
		name       string
		poll       bool
		cdnStatus  int
		wantStored bool
	}{
		{name: "embedded submit", wantStored: true},
		{name: "signed poll", poll: true, cdnStatus: http.StatusOK, wantStored: true},
		{name: "unavailable poll keeps original receipt", poll: true, cdnStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("AZHUO_CACHE_DIR", root)
			cfg := videoSubmissionTestConfig(t)
			var submitted, polled, downloaded atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					polled.Add(1)
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "SUCCESS", "url": remote})
					return
				}
				submitted.Add(1)
				if tc.poll {
					_, _ = io.WriteString(w, `{"task_id":"archive-original"}`)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{
					map[string]string{"b64_json": base64.StdEncoding.EncodeToString(encoded.Bytes())},
				}})
			}))
			defer upstream.Close()
			mediaClient := &http.Client{Transport: videoReceiptRoundTripper(func(r *http.Request) (*http.Response, error) {
				downloaded.Add(1)
				if r.URL.String() != remote || r.Header.Get("Authorization") != "" {
					t.Errorf("download did not preserve signed address or carried gateway credentials")
				}
				return &http.Response{StatusCode: tc.cdnStatus, Body: io.NopCloser(bytes.NewReader(encoded.Bytes()))}, nil
			})}
			imageRoute := Image(cfg)
			handler := modelTestHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := network.WithMediaClient(r.Context(), mediaClient)
				imageRoute.ServeHTTP(w, r.WithContext(ctx))
			}), upstream.Client())
			submit := func() map[string]any {
				return readImageArchiveResponse(t, imageSubmissionPost(handler, upstream.URL, "archive-key", "原图", "owner"))
			}
			result := submit()
			if tc.poll {
				r := httptest.NewRequest(http.MethodGet, "/api/generate/image?taskId=archive-original&model=gpt-image-2", nil)
				r.Header.Set("x-custom-base-url", upstream.URL)
				r.Header.Set("x-custom-api-key", "test-only")
				r.Header.Set("x-task-record-id", result["recordId"].(string))
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r.WithContext(httpx.WithWorkspace(r.Context(), "owner")))
				result = readImageArchiveResponse(t, w)
			}
			if result["status"] != "SUCCESS" {
				t.Fatalf("unexpected receipt: %v", result)
			}
			got := result["resultUrl"].(string)
			if tc.wantStored {
				if !strings.HasPrefix(got, "/storage/owner/") {
					t.Fatalf("receipt did not use workspace archive: %s", got)
				}
				raw, err := os.ReadFile(filepath.Join(root, strings.TrimPrefix(got, "/storage/")))
				if err != nil || !bytes.Equal(raw, encoded.Bytes()) {
					t.Fatalf("archived file did not preserve original bytes: %v", err)
				}
			} else if got != remote {
				t.Fatalf("archive failure lost original receipt: %s", got)
			}
			if resumed := submit(); resumed["resultUrl"] != got || resumed["recordId"] != result["recordId"] {
				t.Fatalf("same operation did not recover the persisted result: %v", resumed)
			}
			wantPoll := int32(0)
			if tc.poll {
				wantPoll = 1
			}
			if submitted.Load() != 1 || polled.Load() != wantPoll || downloaded.Load() != wantPoll {
				t.Fatalf("submit=%d poll=%d download=%d", submitted.Load(), polled.Load(), downloaded.Load())
			}
		})
	}
}

func readImageArchiveResponse(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var result map[string]any
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil {
		t.Fatalf("unexpected response %d: %s", response.Code, response.Body)
	}
	return result
}
