package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const DefaultModelResponseLimit int64 = 32 << 20

var ErrResponseTooLarge = errors.New("model response exceeds size limit")

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// ModelHTTP owns bounded JSON transport; provider selection stays with callers.
// It never retries a request whose billing outcome may be unknown.
type ModelHTTP struct {
	transport HTTPDoer
	maxBytes  int64
}

func NewModelHTTP(transport HTTPDoer, maxBytes int64) *ModelHTTP {
	if maxBytes <= 0 {
		maxBytes = DefaultModelResponseLimit
	}
	return &ModelHTTP{transport: transport, maxBytes: maxBytes}
}

func (c *ModelHTTP) Call(ctx context.Context, method, endpoint, apiKey string, payload any, timeout time.Duration, headers map[string]string) (int, []byte, error) {
	if timeout <= 0 {
		return 0, nil, errors.New("model request requires a positive timeout")
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(encoded)
	}
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	r, err := http.NewRequestWithContext(bounded, method, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		if strings.EqualFold(key, "Host") || strings.EqualFold(key, "Cookie") || strings.TrimSpace(value) == "" {
			continue
		}
		r.Header.Set(key, value)
	}
	if apiKey != "" && r.Header.Get("Authorization") == "" {
		r.Header.Set("Authorization", "Bearer "+apiKey)
	}
	response, err := c.transport.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, c.maxBytes+1))
	if int64(len(raw)) > c.maxBytes {
		return response.StatusCode, nil, ErrResponseTooLarge
	}
	return response.StatusCode, raw, err
}
