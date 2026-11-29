package generate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
)

func Image(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			imagePoll(cfg, w, r)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
		if err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求数据格式异常或体积过大 ()"})
			return
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(body, &payload) != nil {
			if len(body) >= 8_000_000 {
				httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "参考图体积过大，请求在传输中被截断。请压缩垫图后重试，或减少同时传入的参考图数量。"})
				return
			}
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请求数据格式异常或体积过大 ()"})
			return
		}
		if status, fields := imagePayloadError(r.Context(), cfg, r.Header, payload); status != 0 {
			httpx.WriteJSON(w, status, fields)
			return
		}
		submitImage(cfg, w, r, payload)
	})
}

func imagePoll(cfg config.Config, w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if query.Get("taskId") == "" && query.Has("taskKey") {
		key := strings.TrimSpace(query.Get("taskKey"))
		if key == "" || len(key) > 256 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "任务标识无效"})
			return
		}
		row, err := lookupImageTaskByKey(r.Context(), cfg, key)
		if err == nil && !row.found && query.Get("closeMissing") == "true" {
			row, err = closeMissingImageSubmission(r.Context(), cfg, workspaceOf(r), key)
		}
		if err != nil {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"success": false, "submissionUnknown": true, "retryable": true, "error": "原任务提交记录暂时无法核对，请稍后查询"})
			return
		}
		if !row.found {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"status": "QUERY_FAILED", "retryable": true, "error": "尚未找到原任务记录，请稍后核对；不会自动重新提交"})
			return
		}
		if row.status == "HISTORY_REMOVED" {
			httpx.WriteJSON(w, http.StatusOK, removedGenerationReceipt(key, row.recordID, row.taskID, row.usage))
			return
		}
		r.Header.Set("x-task-record-id", row.recordID)
		if row.status == "SUBMISSION_UNKNOWN" {
			body := map[string]any{"success": false, "status": "QUERY_FAILED", "submissionUnknown": true, "retryable": false, "error": row.reason}
			body["recordId"] = row.recordID
			putStoredUsage(body, row.usage)
			if !imageTaskStillSubmitting(row.taskID) {
				body["taskId"] = row.taskID
			}
			httpx.WriteJSON(w, http.StatusOK, body)
			return
		}
		if strings.EqualFold(row.status, "FAILURE") {
			reason := row.reason
			if reason == "" {
				reason = "生图任务失败"
			}
			body := map[string]any{
				"recordId": row.recordID,
				"success":  true, "status": "FAILURE", "progress": "0%", "resultUrl": "", "failReason": reason,
				"submissionRejected": strings.HasPrefix(row.recordID, "closed_"),
			}
			if !imageTaskStillSubmitting(row.taskID) {
				body["taskId"] = row.taskID
			}
			putStoredUsage(body, row.usage)
			httpx.WriteJSON(w, http.StatusOK, body)
			return
		}
		if imageTaskStillSubmitting(row.taskID) {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{
				"success": true, "status": "IN_PROGRESS", "progress": "15%", "retryable": true, "submissionPending": true,
			})
			return
		}
		if strings.HasPrefix(row.taskID, "direct_") {
			writeDirectImagePoll(cfg, w, r, row.taskID)
			return
		}
		pollImageTask(cfg, w, r, row.taskID)
		return
	}
	if query.Get("taskId") == "" && !query.Has("taskKey") {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "缺少 taskId 参数"})
		return
	}
	if taskID := query.Get("taskId"); strings.HasPrefix(taskID, "direct_") {
		writeDirectImagePoll(cfg, w, r, taskID)
		return
	}
	pollImageTask(cfg, w, r, query.Get("taskId"))
}

func jsonString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return value, true
}

func jsString(raw json.RawMessage) string {
	if text, ok := jsonString(raw); ok {
		return text
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "null" || trimmed == "" {
		return "null"
	}
	if trimmed == "true" || trimmed == "false" {
		return trimmed
	}
	if number, err := strconv.ParseFloat(trimmed, 64); err == nil {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	return trimmed
}

func imagePayloadError(ctx context.Context, cfg config.Config, headers http.Header, payload map[string]json.RawMessage) (int, map[string]any) {
	prompt, ok := jsonString(payload["prompt"])
	if !ok || strings.TrimSpace(prompt) == "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "提示词不能为空"}
	}
	model := "gpt-image-2"
	if raw, exists := payload["model"]; exists {
		model = jsString(raw)
	}
	if strings.TrimSpace(model) == "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "模型名称不能为空"}
	}
	if status, fields := imageGatewayError(ctx, cfg, headers, payload, model); status != 0 {
		return status, fields
	}
	if message := workshopProductImageError(payload); message != "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": message}
	}
	if message := gateway.ImageModelRuleError(payload, model, referenceCount(payload)); message != "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": message}
	}
	return 0, nil
}

// Comfly uses tier-specific model IDs for Nano Banana 2 at these resolutions.

// Comfly's Pro Images endpoint uses the DALL-E-compatible aliases.

func OptionalEnum(obj map[string]any, key, choices string, allowed ...string) string {
	value, ok := obj[key]
	if !ok {
		return ""
	}
	text, isString := value.(string)
	if !isString {
		return "Expected " + choices + ", received " + ZodReceived(value)
	}
	for _, item := range allowed {
		if text == item {
			return ""
		}
	}
	return "Invalid enum value. Expected " + choices + ", received '" + text + "'"
}

func ZodReceived(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case []any:
		return "array"
	default:
		return "object"
	}
}
