package submission

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/httpx"
)

func Reply(w http.ResponseWriter, row Receipt) {
	status, body := ReceiptResult(row)
	httpx.WriteJSON(w, status, body)
}

func writeReceiptQuery(w http.ResponseWriter, r *http.Request, path, kind string) {
	key := strings.TrimSpace(r.Header.Get("x-idempotency-key"))
	if key == "" {
		key = strings.TrimSpace(r.URL.Query().Get("operationKey"))
	}
	row, err := Read(r.Context(), path, httpx.WorkspaceFrom(r), kind, key)
	if err == nil {
		Reply(w, row)
		return
	}
	if errors.Is(err, ErrNotFound) {
		httpx.WriteJSON(w, http.StatusNotFound, map[string]any{
			"success": false, "code": "operation_not_found", "submissionUnknown": false, "error": "尚未找到原操作回执",
		})
		return
	}
	httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{
		"success": false, "code": "operation_receipt_unavailable", "submissionUnknown": true,
		"error": "原操作回执暂时无法读取，请稍后查询；不会重新提交",
	})
}

type GuardInput struct {
	Header  http.Header
	Raw     json.RawMessage
	Payload map[string]any
}

type GuardOperation func(context.Context, GuardInput) (int, map[string]any)

// Guard allocates a durable receipt before invoking a billable operation.
func Guard(path, kind string, next GuardOperation) http.Handler {
	return GuardWithOptions(path, kind, GuardOptions{}, next)
}

// GuardOptions allows large image stages to retain their existing request and execution limits.
type GuardOptions struct {
	MaxBytes int64
	Timeout  time.Duration
}

func GuardWithOptions(path, kind string, options GuardOptions, next GuardOperation) http.Handler {
	if options.MaxBytes <= 0 {
		options.MaxBytes = 8 << 20
	}
	if options.Timeout <= 0 {
		options.Timeout = 3 * time.Minute
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeReceiptQuery(w, r, path, kind)
			return
		}
		key := strings.TrimSpace(r.Header.Get("x-idempotency-key"))

		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, options.MaxBytes))
		var payload map[string]any
		if err != nil || json.Unmarshal(raw, &payload) != nil || payload == nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "error": "请求数据格式异常"})
			return
		}
		status, body := Execute(r.Context(), path, kind, OperationInput{Workspace: httpx.WorkspaceFrom(r), Key: key, BaseURL: r.Header.Get("x-custom-base-url"), Payload: payload}, options,
			func(ctx context.Context, key string) (int, map[string]any) {
				headers := r.Header.Clone()
				headers.Set("x-idempotency-key", key)
				return next(ctx, GuardInput{Header: headers, Raw: raw, Payload: payload})
			})
		httpx.WriteJSON(w, status, body)
	})
}
