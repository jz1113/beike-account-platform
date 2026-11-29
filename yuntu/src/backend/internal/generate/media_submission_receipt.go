package generate

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"beike.local/cloud/src/backend/internal/common/str"
	"beike.local/cloud/src/backend/internal/platform/submission"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func mediaSubmissionKey(header http.Header, payload map[string]json.RawMessage) (string, error) {
	key := strings.TrimSpace(header.Get("x-idempotency-key"))
	if len(key) > 256 {
		return "", errors.New("任务标识无效")
	}
	for _, field := range []string{"clientTaskId", "idempotencyKey"} {
		raw, present := payload[field]
		if !present {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return "", errors.New("任务标识无效")
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if len(value) > 256 {
			return "", errors.New("任务标识无效")
		}
		if key != "" && key != value {
			return "", errors.New("客户端任务标识与幂等标识不一致")
		}
		key = value
	}
	if key == "" {
		// Legacy callers receive a generated receipt key, but are never submitted
		// until that receipt has been durably recorded too.
		return str.RandomHexID()
	}
	return key, nil
}

// A matching digest permits reading the original media receipt without obtaining
// credentials for a second dispatch. Secrets and operation identifiers are not retained.
func mediaReceiptFingerprint(route relaydomain.RouteRequest, payload map[string]json.RawMessage, template string) string {
	fields := make(map[string]any, len(payload))
	for field, raw := range payload {
		switch field {
		case "customApiKey", "storageConfig", "idempotencyKey", "clientTaskId", "canvasProjectId":
			continue
		}
		var value any
		if json.Unmarshal(raw, &value) == nil {
			fields[field] = value
		}
	}
	return submission.Hash([]any{route.RawModel, route.Modality, route.CustomBaseURL, route.CustomProtocol, template, fields})
}

func pendingMediaReceipt(key string) (int, map[string]any) {
	return http.StatusServiceUnavailable, map[string]any{"success": false, "taskKey": key, "submissionUnknown": true, "retryable": false, "error": "原操作已领取，请稍后按原任务标识核对回执"}
}

func removedGenerationReceipt(key, recordID, taskID, usage string) map[string]any {
	const message = "原生成历史已删除，任务标识已保留"
	body := map[string]any{"success": false, "reused": true, "status": "FAILURE", "retryable": false, "error": message, "failReason": message}
	if key != "" {
		body["taskKey"] = key
	}
	if recordID != "" {
		body["recordId"] = recordID
	}
	if !imageTaskStillSubmitting(taskID) {
		body["taskId"] = taskID
	}
	putStoredUsage(body, usage)
	return body
}
