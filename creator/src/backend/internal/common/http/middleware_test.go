package httpmiddleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	requestcontext "beike.local/cloud/src/backend/internal/common/context"
)

func TestObserveCorrelatesAndPreservesResponse(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	for _, incoming := range []string{"trace-123", strings.Repeat("a", 129), "invalid id"} {
		r := httptest.NewRequest("POST", "/test?key=private", nil)
		r.Header.Set("x-request-id", incoming)
		w := httptest.NewRecorder()
		Observe(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if requestcontext.RequestID(r.Context()) != w.Header().Get("x-request-id") {
				t.Fatal("context ID missing")
			}
			w.WriteHeader(202)
			w.WriteHeader(500)
			_, _ = w.Write([]byte("accepted"))
		})).ServeHTTP(w, r)
		if w.Code != 202 || w.Body.String() != "accepted" {
			t.Fatal("response changed")
		}
		if incoming == "trace-123" && w.Header().Get("x-request-id") != incoming {
			t.Fatal("valid ID changed")
		}
		var entry map[string]any
		if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &entry); err != nil {
			t.Fatal(err)
		}
		if entry["status"] != float64(202) || entry["request_id"] != w.Header().Get("x-request-id") || strings.Contains(logs.String(), "private") {
			t.Fatal("invalid access log")
		}
		logs.Reset()
	}
}

func TestRecoverDoesNotAppendJSONToStream(t *testing.T) {
	for _, started := range []bool{false, true} {
		w := httptest.NewRecorder()
		handler := Observe(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if started {
				_, _ = w.Write([]byte("data: first\n\n"))
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Fatal(err)
				}
			}
			panic("private payload")
		}))
		var caught any
		func() {
			defer func() { caught = recover() }()
			handler.ServeHTTP(w, httptest.NewRequest("GET", "/stream", nil))
		}()
		if started {
			if caught != http.ErrAbortHandler || w.Body.String() != "data: first\n\n" || !w.Flushed {
				t.Fatal("partial stream corrupted")
			}
		} else if caught != nil || w.Code != 500 || strings.Contains(w.Body.String(), "private") {
			t.Fatal("panic not contained")
		}
	}
}
