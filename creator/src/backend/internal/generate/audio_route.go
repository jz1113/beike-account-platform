package generate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/submission"
	"beike.local/cloud/src/backend/internal/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// Audio adapts the shared audio operation to the existing HTTP contract.
func Audio(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body := AudioResult(r.Context(), cfg, MediaInputFrom(r))
		httpx.WriteJSON(w, status, body)
	})
}

func AudioResult(ctx context.Context, cfg config.Config, input MediaInput) (int, map[string]any) {
	if input.Poll {
		return audioPollResultInput(ctx, cfg, input)
	}
	raw, err := io.ReadAll(http.MaxBytesReader(nil, input.Body, 8<<20))
	var hashPayload map[string]any
	if err != nil || json.Unmarshal(raw, &hashPayload) != nil || hashPayload == nil {
		return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "error": "请求数据格式异常"}
	}
	// Canvas ownership is local archive metadata. Clients with and without it must
	// be able to recover the same original receipt.
	delete(hashPayload, "canvasProjectId")
	return submission.Execute(ctx, cfg.SQLiteFile(), "audio", submission.OperationInput{Workspace: httpx.WorkspaceIn(ctx), Key: input.Header.Get("x-idempotency-key"), BaseURL: input.Header.Get("x-custom-base-url"), Payload: hashPayload}, submission.GuardOptions{},
		func(ctx context.Context, key string) (int, map[string]any) {
			header := input.Header.Clone()
			header.Set("x-idempotency-key", key)
			var payload map[string]json.RawMessage
			if json.Unmarshal(raw, &payload) != nil {
				return http.StatusBadRequest, map[string]any{"success": false, "error": "请求格式不正确"}
			}
			prompt := strings.TrimSpace(gateway.RawString(payload, "prompt"))
			if prompt == "" {
				prompt = strings.TrimSpace(gateway.RawString(payload, "text"))
			}
			if prompt == "" {
				return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "error": "音频生成文本不能为空"}
			}
			model := strings.TrimSpace(gateway.RawString(payload, "model"))
			if model == "" {
				model = "speech-2.8-hd"
			}
			return submitAudioResult(ctx, cfg, header, payload, model, prompt)
		})
}

func submitAudioResult(ctx context.Context, cfg config.Config, header http.Header, payload map[string]json.RawMessage, model, prompt string) (int, map[string]any) {
	format := strings.ToLower(strings.TrimSpace(gateway.RawString(payload, "format")))
	if format == "" {
		format = "mp3"
	}
	switch format {
	case "mp3", "wav", "ogg", "opus", "aac", "flac", "m4a", "pcm":
	default:
		return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "error": "不支持的音频格式"}
	}
	voice := gateway.RawString(payload, "voice")
	if voice == "" {
		voice = "zh-female-commercial"
	}
	taskID := fmt.Sprintf("task_aud_%d", time.Now().UnixNano())
	clientTaskID := gateway.RawString(payload, "clientTaskId")
	idempotencyKey := header.Get("x-idempotency-key")
	if idempotencyKey == "" {
		idempotencyKey = clientTaskID
	}
	subID := ""
	if strings.TrimSpace(idempotencyKey) != "" {
		subID = "aud:" + strings.TrimSpace(idempotencyKey)
	}
	resolvedRoute, routeStatus, routeBody := resolvePreparedGenerateRoute(ctx, cfg, rawRouteForHeaders(ctx, header, "voice", model, payload), subID, 1)
	if routeStatus != 0 {
		if routeBody["missingConfig"] == "apiKey" || routeBody["code"] == "NO_ACTIVE_KEY" {
			routeBody["submissionRejected"] = true
			routeBody["submissionUnknown"] = false
		}
		return routeStatus, routeBody

	}
	base, apiKey := resolvedRoute.BaseURL, resolvedRoute.APIKey
	upstreamModel := effectiveUpstreamModel(model, resolvedRoute)
	workspaceID := httpx.WorkspaceIn(ctx)
	started := time.Now()
	failResult := func(status int, message string, outcome gateway.SubmitOutcome, usage map[string]any) (int, map[string]any) {
		var accounting *relaydomain.Settlement
		unknown := outcome == gateway.Unknown
		if unknown {
			if err := relay.MarkProviderUnknown(ctx, cfg, resolvedRoute); err != nil {
				logging.From(ctx).ErrorContext(ctx, "audio.reconciliation_hold_update_failed", "reservation_id", resolvedRoute.ReservationID)
			}
		} else {
			accounting = mediaSettlement(outcome == gateway.Accepted, map[string]any{"usage": usage}, 1, int(time.Since(started).Milliseconds()), message)
		}
		state := "FAILED"
		if unknown {
			state = "QUERY_FAILED"
		}
		recordID, recordErr := saveMediaReceipt(ctx, cfg, workspaceID, "", imageTaskDraft{
			CanvasProjectID: gateway.RawString(payload, "canvasProjectId"), Prompt: prompt, TaskID: taskID, Model: model, Size: format, Quality: "high", Status: state,
			FailReason: message, MediaType: "audio", IdempotencyKey: idempotencyKey,
		}, resolvedRoute, accounting)
		body := map[string]any{"success": false, "error": message, "taskId": taskID, "recordId": recordID, "status": state, "retryable": false, "submissionUnknown": unknown, "submissionRejected": outcome == gateway.Rejected, "submissionOutcome": string(outcome)}
		if outcome == gateway.Accepted {
			body["deliveryFailed"] = true
		}
		if usage != nil {
			body["usage"] = usage
			settleAudioUsage(ctx, cfg, taskID, recordID, usage)
		}
		if recordErr != nil {
			logging.From(ctx).ErrorContext(ctx, "audio.failure_receipt_write_failed", "reservation_id", resolvedRoute.ReservationID)
			body["error"] = message + "；任务记录未确认，请查询原操作回执"
		}
		return status, body
	}
	fail := func(status int, message string) (int, map[string]any) {
		return failResult(status, message, gateway.Rejected, nil)
	}

	if apiKey == "" || base == "" {
		return fail(http.StatusBadRequest, "未配置音频接口。请前往「设置 → 服务接口配置」填入网关地址和密钥。")

	}
	if err := relay.HoldForProvider(ctx, cfg, resolvedRoute, 1); err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "submissionUnknown": true, "retryable": false, "error": "预扣状态未确认，请核对原操作"}
	}
	result, err := gateway.SynthesizeSpeech(ctx, gateway.SpeechRequest{
		Base: base, APIKey: apiKey, EndpointOverride: resolvedRoute.EndpointOverride, Model: upstreamModel, Text: prompt, Voice: voice, Format: format, Speed: rawFloat(payload, "speed"), Volume: rawFloat(payload, "volume"),
	})
	if err != nil {
		var upstream *gateway.SpeechSubmissionError
		unknown := !errors.As(err, &upstream) || upstream.Unknown
		outcome := gateway.Rejected
		if unknown {
			outcome = gateway.Unknown
		}
		return failResult(http.StatusBadGateway, err.Error(), outcome, result.Usage)

	}
	audioURL := result.RemoteURL
	if len(result.Bytes) > 0 {
		if ext := map[string]string{"audio/mpeg": "mp3", "audio/wav": "wav", "audio/aac": "aac", "audio/flac": "flac", "audio/mp4": "m4a", "audio/ogg": "ogg"}[result.ContentType]; ext != "" && !(format == "opus" && ext == "ogg") {
			format = ext
		}
		filename := taskID + "." + format
		localURL, publicURL, saveErr := SaveWorkspaceBytes(ctx, cfg, workspaceID, "audio", filename, result.ContentType, result.Bytes)
		if audioURL == "" && (saveErr != nil || (localURL == "" && publicURL == "")) {
			return failResult(http.StatusInternalServerError, "音频已生成，但保存失败，请凭原操作编号查询交付记录", gateway.Accepted, result.Usage)

		}
		if publicURL != "" {
			audioURL = publicURL
		} else if localURL != "" {
			audioURL = localURL
		}
	}
	if audioURL == "" {
		return failResult(http.StatusBadGateway, "音频接口未返回可播放地址", gateway.Unknown, result.Usage)

	}
	accounting := mediaSettlement(true, map[string]any{"usage": result.Usage}, 1, int(time.Since(started).Milliseconds()), "")
	recordID, recordErr := saveMediaReceipt(ctx, cfg, workspaceID, "", imageTaskDraft{
		CanvasProjectID: gateway.RawString(payload, "canvasProjectId"), Prompt: prompt, TaskID: taskID, Model: model, Size: format, Quality: "high",
		Status: "SUCCESS", ResultURL: audioURL, MediaType: "audio", IdempotencyKey: idempotencyKey,
	}, resolvedRoute, accounting)
	if recordErr != nil {
		return http.StatusInternalServerError, map[string]any{
			"success": false, "submissionUnknown": true, "error": "音频已生成，但写入任务记录失败", "taskId": taskID, "audioUrl": audioURL, "usage": result.Usage,
		}

	}
	body := map[string]any{
		"success": true, "taskId": taskID, "recordId": recordID, "model": model,
		"status": "SUCCESS", "audioUrl": audioURL, "prompt": prompt,
	}
	if result.Usage != nil {
		body["usage"] = result.Usage
		settleAudioUsage(ctx, cfg, taskID, recordID, result.Usage)
	}
	return http.StatusOK, body
}

func settleAudioUsage(ctx context.Context, cfg config.Config, taskID, recordID string, usage map[string]any) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	rememberTaskUsage(ctx, cfg, taskScope{workspace: httpx.WorkspaceIn(ctx), media: "audio", recordID: recordID}, taskID, usage)
}

func rawFloat(payload map[string]json.RawMessage, key string) float64 {
	raw, ok := payload[key]
	if !ok {
		return 0
	}
	var number float64
	if json.Unmarshal(raw, &number) == nil {
		return number
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		number, _ = strconv.ParseFloat(strings.TrimSpace(text), 64)
	}
	return number
}

func audioPollResultInput(ctx context.Context, cfg config.Config, input MediaInput) (int, map[string]any) {
	query := input.Query
	taskID := strings.TrimSpace(query.Get("taskId"))
	taskKey := strings.TrimSpace(query.Get("taskKey"))

	if taskID == "" && taskKey == "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "缺少 taskId 或 taskKey 参数"}

	}

	if len(taskKey) > 256 {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "任务标识无效"}

	}
	if taskID == "" && taskKey != "" && query.Get("closeMissing") == "true" {
		if err := closeMissingAudioSubmission(ctx, cfg, httpx.WorkspaceIn(ctx), taskKey); err != nil {
			return http.StatusServiceUnavailable, map[string]any{"success": false, "status": "QUERY_FAILED", "submissionUnknown": true, "error": "原音频操作暂时无法封闭，请继续核对原操作"}

		}
	}

	if taskID != "" {
		if status, body := checkTaskPollInput(ctx, cfg, input, "audio", taskID); status != 0 {
			return status, body
		}
	}
	var pendingReceipt *submission.Receipt
	var receiptReadErr error
	if taskKey != "" {
		receipt, err := submission.Read(ctx, cfg.SQLiteFile(), httpx.WorkspaceIn(ctx), "audio", taskKey)
		receiptReadErr = err
		if err == nil {
			if receipt.Status != 0 {
				return submission.ReceiptResult(receipt)

			}
			pendingReceipt = &receipt
		}
	}
	store, err := openGenerationStore(cfg)
	if err != nil {
		return http.StatusServiceUnavailable, map[string]any{"success": false, "status": "QUERY_FAILED", "retryable": true, "error": "音频任务记录暂时无法查询"}

	}
	defer store.close()

	if taskID != "" {
		status, result, reason, usage, ok, err := store.taskStatus(ctx, input.taskScope(ctx, "audio"), taskID)
		if err == nil && ok {
			body := map[string]any{
				"success":    true,
				"status":     status,
				"resultUrl":  result,
				"audioUrl":   result,
				"failReason": reason,
			}
			if status == "QUERY_FAILED" {
				body["submissionUnknown"] = true
				body["error"] = reason
			}
			putStoredUsage(body, usage)
			return http.StatusOK, body

		}
		if err != nil {
			return 503, map[string]any{"success": false, "status": "QUERY_FAILED", "submissionUnknown": true, "error": "音频任务记录暂时无法查询"}

		}
	}

	if taskKey != "" {
		id, result, status, reason, err := store.audioSubmission(ctx, httpx.WorkspaceIn(ctx), taskKey)
		if err == nil && id != "" {
			body := map[string]any{
				"success":   true,
				"taskId":    id,
				"status":    status,
				"resultUrl": result,
				"audioUrl":  result, "failReason": reason,
			}
			if status == "QUERY_FAILED" {
				body["submissionUnknown"] = true
				body["error"] = reason
			}
			putStoredUsage(body, store.taskUsage(ctx, input.taskScope(ctx, "audio"), id))
			return http.StatusOK, body

		}
		if err != nil {
			return 503, map[string]any{"success": false, "status": "QUERY_FAILED", "submissionUnknown": true, "error": "音频操作暂时无法核对"}

		}
	}
	if receiptReadErr != nil && !errors.Is(receiptReadErr, submission.ErrNotFound) {
		return 503, map[string]any{"success": false, "status": "QUERY_FAILED", "submissionUnknown": true, "error": "音频操作回执暂时无法核对"}

	}

	return http.StatusOK, map[string]any{
		"status": "QUERY_FAILED", "submissionUnknown": pendingReceipt != nil,
		"retryable": true, "error": "未找到已确认的音频结果，请查询原操作；不会重新提交",
	}
}
