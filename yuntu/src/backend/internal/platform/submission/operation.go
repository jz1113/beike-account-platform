package submission

import (
	"context"
	"errors"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"
)

// OperationInput contains the receipt identity and validated JSON input. It is
// shared by HTTP adapters and background consumers without invoking a handler.
type OperationInput struct {
	Workspace, Key, BaseURL string
	Payload                 map[string]any
}

type Operation func(context.Context, string) (int, map[string]any)

// PrivateRouteBinding is persisted with the receipt for server-side polling.
const PrivateRouteBinding = "_beikePollRouteBinding"

func ReceiptResult(row Receipt) (int, map[string]any) {
	if row.Status == 0 {
		return 409, map[string]any{"success": false, "status": "QUERY_FAILED", "submissionUnknown": true,
			"operationKey": row.Key, "error": "原操作正在执行或结果待核对；不会重新提交，请稍后查询原操作"}
	}
	body := make(map[string]any, len(row.Body)+2)
	for key, value := range row.Body {
		if key != PrivateRouteBinding {
			body[key] = value
		}
	}
	body["replayed"], body["operationKey"] = true, row.Key
	return row.Status, body
}

// Execute claims the durable receipt before dispatch and never replays an
// unknown operation. Receipt finalization has its own cancellation budget.
func Execute(ctx context.Context, path, kind string, input OperationInput, options GuardOptions, run Operation) (int, map[string]any) {
	key := strings.TrimSpace(input.Key)
	if local, ok := input.Payload["clientTaskId"].(string); ok && strings.TrimSpace(local) != "" {
		if key != "" && key != strings.TrimSpace(local) {
			return 400, map[string]any{"success": false, "submissionRejected": true, "error": "客户端任务标识与幂等标识不一致"}
		}
		key = strings.TrimSpace(local)
	}
	if key == "" {
		key = NewKey()
	}
	if key == "" || len(key) > 256 {
		return 400, map[string]any{"success": false, "submissionRejected": true, "error": "操作标识无效"}
	}
	fingerprint := map[string]any{}
	for field, value := range input.Payload {
		if field != "customApiKey" && field != "storageConfig" && field != "clientTaskId" {
			fingerprint[field] = value
		}
	}
	fingerprint["baseHeader"] = input.BaseURL
	row, owned, err := claim(ctx, path, input.Workspace, kind, key, Hash(fingerprint))
	if err != nil {
		status, message := 503, "操作回执暂时无法核对；请保留原操作标识，恢复存储后查询，不要重新提交"
		if errors.Is(err, ErrConflict) {
			status, message = 409, "同一操作标识不能用于不同参数或渠道，请查询原操作"
		}
		return status, map[string]any{"success": false, "submissionRejected": false, "submissionUnknown": true, "operationKey": key, "error": message}
	}
	if !owned {
		return ReceiptResult(row)
	}
	status, body := dispatch(ctx, key, options.Timeout, run)
	if body == nil {
		status, body = 502, map[string]any{"success": false, "error": "操作响应未确认"}
	}
	body["operationKey"] = key
	knownDeliveryFailure := body["deliveryFailed"] == true && body["submissionOutcome"] == "accepted"
	if status >= 500 && body["submissionRejected"] != true && !knownDeliveryFailure {
		body["submissionUnknown"] = true
	}
	if status >= 400 && status < 500 && body["submissionUnknown"] != true && body["usage"] == nil {
		body["submissionRejected"] = true
	}
	settlement, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := finish(settlement, path, row, status, body); err != nil {
		logging.From(ctx).ErrorContext(ctx, "submission.receipt_finish_failed", "kind", kind, "operation_key", key)
		body["success"], body["submissionUnknown"], body["submissionRejected"] = false, true, false
		body["error"] = "操作已执行，但回执结算未确认；请核对原操作，不要重新提交"
		status = 503
	}
	delete(body, PrivateRouteBinding)
	return status, body
}

func dispatch(ctx context.Context, key string, timeout time.Duration, run Operation) (status int, body map[string]any) {
	if ctx.Err() != nil {
		return 400, map[string]any{"success": false, "submissionRejected": true, "error": "提交前已取消，未调用模型"}
	}
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	defer func() {
		if recover() != nil {
			logging.From(ctx).ErrorContext(ctx, "submission.operation_panic", "operation_key", key)
			status, body = 500, map[string]any{"success": false, "submissionUnknown": true, "error": "服务处理异常，请核对原操作，不要重新提交"}
		}
	}()
	return run(detached, key)
}
