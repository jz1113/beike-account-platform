package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestModelHTTPBoundsBodyAndDoesNotReplay(t *testing.T) {
	calls := 0
	client := NewModelHTTP(doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "Bearer explicit" {
			t.Fatal("unsafe header mapping")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("12345"))}, nil
	}), 4)
	status, raw, err := client.Call(context.Background(), "POST", "https://example.invalid/model", "fallback", map[string]string{"prompt": "sample"}, time.Second, map[string]string{"Cookie": "private", "Authorization": "Bearer explicit"})
	if status != 200 || raw != nil || !errors.Is(err, ErrResponseTooLarge) || calls != 1 {
		t.Fatalf("size/replay: %d %q %v %d", status, raw, err, calls)
	}
}

func TestModelHTTPDeadlineAndCancellation(t *testing.T) {
	calls := 0
	client := NewModelHTTP(doerFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		<-r.Context().Done()
		return nil, r.Context().Err()
	}), 4)
	_, _, err := client.Call(context.Background(), "POST", "https://example.invalid/model", "", nil, time.Millisecond, nil)
	if !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
		t.Fatalf("unbounded/replayed request: %v %d", err, calls)
	}
}
