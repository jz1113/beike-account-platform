package depth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
)

type depthReceipt struct {
	Fingerprint string `json:"fingerprint"`
	Kind        string `json:"kind"`
	Status      int    `json:"status,omitempty"`
	Body        string `json:"body,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
}

var depthInflight sync.Map

func guardDepth(ctx context.Context, cfg config.Config, workspace string, kind, operation, fingerprint string, submit func() (int, map[string]any)) (int, map[string]any) {
	operation = strings.TrimSpace(operation)
	if operation == "" {
		return submit()
	}
	if len(operation) > 256 {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "任务标识不合法", "submissionRejected": true}
	}
	key := depthReceiptKey(workspace, kind, operation)
	if existing, ok := depthInflight.Load(key); ok {
		flight := existing.(*depthFlight)
		select {
		case <-flight.done:
		case <-ctx.Done():
			return 408, map[string]any{"success": false, "error": "查询原任务已取消"}
		}
		result := flight.result
		if result.fingerprint != fingerprint {
			return http.StatusConflict, map[string]any{"success": false, "error": "同一任务标识不能用于不同的生成内容"}
		}
		return result.status, result.body
	}
	file, err := depthReceiptFile(cfg, workspace, key)
	if err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "submissionUnknown": true, "error": "深度任务提交记录暂时无法核对，请查询原任务"}
	}
	if saved, err := readDepthReceipt(file); err == nil {
		if saved.Fingerprint != fingerprint {
			return http.StatusConflict, map[string]any{"success": false, "error": "同一任务标识不能用于不同的生成内容"}
		}
		if saved.Status != 0 && saved.Body != "" {
			return decodeDepthBody(saved.Status, saved.Body)
		}
		return http.StatusConflict, map[string]any{"success": false, "error": "该任务正在提交或提交结果待核对，请查询原任务，不要重复提交", "submissionUnknown": true}
	}
	claim := depthReceipt{Fingerprint: fingerprint, Kind: kind, CreatedAt: time.Now().UnixMilli()}
	if err := writeDepthReceiptExclusive(file, claim); err != nil {
		if errors.Is(err, os.ErrExist) {
			return http.StatusConflict, map[string]any{"success": false, "error": "该任务正在提交或提交结果待核对，请查询原任务，不要重复提交", "submissionUnknown": true}
		}
		return http.StatusServiceUnavailable, map[string]any{"success": false, "submissionUnknown": true, "error": "深度任务提交记录暂时无法核对，请查询原任务"}
	}
	flight := &depthFlight{done: make(chan struct{}), result: depthResult{fingerprint: fingerprint, status: 503, body: map[string]any{"success": false, "submissionUnknown": true, "error": "原深度任务中断，请查询原任务"}}}
	depthInflight.Store(key, flight)
	defer close(flight.done)
	defer depthInflight.Delete(key)
	status, body := submit()
	raw, _ := json.Marshal(body)
	claim.Status = status
	claim.Body = string(raw)
	if err := writeDepthReceipt(file, claim); err != nil {
		logging.From(ctx).ErrorContext(ctx, "depth.receipt_write_failed", "operation_key", operation)
	}
	flight.result = depthResult{status: status, body: body, fingerprint: fingerprint}
	return status, body
}

type depthFlight struct {
	done   chan struct{}
	result depthResult
}

type depthResult struct {
	status      int
	body        map[string]any
	fingerprint string
}

func readDepthSubmission(cfg config.Config, r *http.Request, kind string) (int, map[string]any) {
	return readDepthSubmissionFor(httpx.WorkspaceFrom(r), cfg, r.URL.Query(), kind)
}

func readDepthSubmissionFor(workspace string, cfg config.Config, query url.Values, kind string) (int, map[string]any) {
	key := strings.TrimSpace(query.Get("taskKey"))
	if key == "" || len(key) > 256 {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "任务标识无效"}
	}
	file, err := depthReceiptFile(cfg, workspace, depthReceiptKey(workspace, kind, key))
	if err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "submissionUnknown": true, "retryable": true, "error": "原深度任务提交记录暂时无法查询"}
	}
	saved, err := readDepthReceipt(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return http.StatusOK, map[string]any{"status": "QUERY_FAILED", "operationNotFound": true, "retryable": true, "error": "尚未找到原深度任务回执"}
		}
		return http.StatusServiceUnavailable, map[string]any{"status": "QUERY_FAILED", "submissionUnknown": true, "retryable": true, "error": "原深度任务回执暂时无法读取；不会重新提交"}
	}
	if saved.Kind != "" && saved.Kind != kind || saved.Status == 0 || saved.Body == "" {
		_, running := depthInflight.Load(depthReceiptKey(workspace, kind, key))
		return http.StatusOK, map[string]any{"status": "QUERY_FAILED", "submissionUnknown": true, "submissionPending": running && saved.Kind == kind && saved.Status == 0, "retryable": true, "error": "原深度任务提交结果待核对；不会自动重新提交"}
	}
	return decodeDepthBody(saved.Status, saved.Body)
}

func depthReceiptKey(workspace, kind, operation string) string {
	sum := sha256.Sum256([]byte(workspace + "\x00" + kind + "\x00local-depth\x00" + operation))
	return hex.EncodeToString(sum[:])
}

func depthReceiptFile(cfg config.Config, workspace, key string) (string, error) {
	root := strings.TrimSpace(cfg.Environment("AZHUO_DATA_DIR"))
	if root == "" {
		if file := cfg.SQLiteFile(); file != "" {
			root = filepath.Dir(file)
		} else {
			root = filepath.Join(cfg.Root, ".local")
		}
	}
	dir := filepath.Join(root, "submission-receipts", workspace)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, key+".json"), nil
}

func readDepthReceipt(file string) (depthReceipt, error) {
	body, err := os.ReadFile(file)
	if err != nil {
		return depthReceipt{}, err
	}
	var saved depthReceipt
	if err := json.Unmarshal(body, &saved); err != nil {
		return depthReceipt{}, err
	}
	return saved, nil
}

func writeDepthReceiptExclusive(file string, receipt depthReceipt) error {
	body, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	handle, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer handle.Close()
	_, err = handle.Write(body)
	return err
}

func writeDepthReceipt(file string, receipt depthReceipt) error {
	body, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	temp := file + ".tmp"
	if err := os.WriteFile(temp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, file)
}

func decodeDepthBody(status int, raw string) (int, map[string]any) {
	var body map[string]any
	if json.Unmarshal([]byte(raw), &body) != nil {
		return status, map[string]any{"success": false, "error": raw}
	}
	return status, body
}

func depthFingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

func depthInputDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
