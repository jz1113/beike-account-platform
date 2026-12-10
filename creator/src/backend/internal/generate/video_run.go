package generate

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/common/str"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/storage"
	"beike.local/cloud/src/backend/internal/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func submitVideoInput(ctx context.Context, cfg config.Config, header http.Header, payload map[string]json.RawMessage) (int, map[string]any) {
	key, err := mediaSubmissionKey(header, payload)
	if err != nil {
		return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "retryable": false, "error": err.Error()}
	}
	model := videoRequestedModel(payload)
	prompt := strings.TrimSpace(gateway.RawString(payload, "prompt"))
	if gateway.RawBool(payload, "preserve_prompt") {
		_ = json.Unmarshal(payload["prompt"], &prompt)
	}
	var storageHeader map[string]any
	if allowCustomStorageConfig(ctx, cfg, nil) {
		storageHeader = storageConfigForHeaders(header)
	}
	command := videoSubmitCommand{
		payload: payload, model: model, prompt: prompt, key: key, workspace: httpx.WorkspaceIn(ctx),
		routing:       rawRouteForHeaders(ctx, header, "video", model, payload),
		identity:      videoIdentityForHeaders(header),
		storageHeader: storageHeader,
	}
	return runVideoSubmission(ctx, cfg, command)
}

type videoSubmitCommand struct {
	payload                       map[string]json.RawMessage
	model, prompt, key, workspace string
	routing                       relaydomain.RouteRequest
	identity                      videoRouteIdentity
	storageHeader                 map[string]any
}

func runVideoSubmission(ctx context.Context, cfg config.Config, command videoSubmitCommand) (int, map[string]any) {
	flow := videoSubmitFlow{cfg: cfg, videoSubmitCommand: command}
	if status, body := flow.claimRequest(ctx); status != 0 {
		return status, body
	}
	if flow.route.APIKey == "" {
		status, body := flow.rejectBeforeDispatch(ctx, "未配置视频生成接口密钥 (API Key)。请前往「⚙️ 设置 -> 服务接口配置」中填入凭证。")
		body["missingConfig"] = "apiKey"
		return status, body
	}
	attempt, status, body := flow.prepare(ctx)
	if status != 0 {
		return status, body
	}
	return flow.dispatch(ctx, attempt)
}

type videoSubmitFlow struct {
	audioPreparation []videoAudioPreparation
	cfg              config.Config
	videoSubmitCommand
	estimate float64
	route    relaydomain.ResolvedRoute
	adapted  gateway.VideoRequest
	claim    videoSubmission
}

func (f *videoSubmitFlow) claimRequest(ctx context.Context) (int, map[string]any) {
	initial := gateway.BuildVideoPayload(f.model, f.prompt, f.payload)
	f.estimate = float64(initial.Duration)
	if f.estimate <= 0 {
		f.estimate = 5
	}
	f.routing.ReceiptFingerprint = mediaReceiptFingerprint(f.routing, f.payload, f.identity.template)
	route, status, body := resolvePreparedGenerateRoute(ctx, f.cfg, f.routing, "vid:"+f.key, f.estimate)
	if status != 0 {
		if body["code"] == "ORIGINAL_MEDIA_RECEIPT" {
			row, err := lookupVideoSubmission(ctx, f.cfg, f.key)
			if err == nil && row.found && row.recordID != "" && row.recordID == body["recordId"] {
				return videoSubmissionResult(row, true)
			}
			return pendingMediaReceipt(f.key)
		}
		return status, body
	}
	f.route = route
	adapted, err := resolveVideoSubmitProtocol(initial, f.model, f.prompt, f.identity.protocol, f.payload, route)
	if err != nil {
		f.refundPreparation(ctx, err.Error())
		return http.StatusBadRequest, map[string]any{"success": false, "error": err.Error(), "submitted": false, "submissionRejected": true, "retryable": false}
	}
	f.adapted = adapted
	routeFP := f.identity.submissionRoute(route.BaseURL, route.APIKey, adapted.ModelID, "")
	claim, err := claimVideoSubmissionWithRoute(ctx, f.cfg, f.workspace, f.payload, adapted, route.BaseURL, f.key, routeFP)
	if err != nil {
		f.refundPreparation(ctx, "视频任务保存失败")
		// This failed before dispatch, so an unavailable database can be retried.
		body := map[string]any{"success": false, "taskKey": f.key, "submitted": false, "submissionUnknown": false, "submissionOutcome": "rejected", "submissionRejected": true, "retryable": true, "error": "视频任务保存失败，尚未向上游提交，可以重试"}
		if err == errVideoSubmissionConflict {
			body["retryable"], body["idempotencyConflict"], body["error"] = false, true, err.Error()
			return http.StatusConflict, body
		}
		return http.StatusBadRequest, body
	}
	f.claim = claim
	if !claim.claimed {
		if route.Mode == "platform" {
			message := "此任务标识已有其他提交记录，请查询原任务"
			f.refundPreparation(ctx, message)
			return http.StatusConflict, map[string]any{"success": false, "error": message, "idempotencyConflict": true}
		}
		claim.diagnostics = readVideoSubmissionDiagnostics(f.cfg, f.workspace, claim.recordID)
		return videoSubmissionResult(claim, true)
	}
	if err := relay.BindMediaRecord(ctx, f.cfg, route, claim.recordID); err != nil {
		message := "无法保存原预扣与本地任务关联，尚未提交至上游"
		f.refundPreparation(ctx, message)
		f.writeReceipt(ctx, imageTaskDraft{Status: "FAILURE", FailReason: message})
		return http.StatusServiceUnavailable, map[string]any{"success": false, "error": message, "submissionRejected": true, "recordId": claim.recordID}
	}
	return 0, nil
}

func resolveVideoSubmitProtocol(adapted gateway.VideoRequest, model, prompt, preferredProtocol string, payload map[string]json.RawMessage, route relaydomain.ResolvedRoute) (gateway.VideoRequest, error) {
	return gateway.ResolveVideoSubmitProtocol(adapted, model, prompt, preferredProtocol, payload, gateway.VideoChannel{
		BaseURL: route.BaseURL, APIKey: route.APIKey, Protocol: route.Protocol, EndpointOverride: route.EndpointOverride,
		UpstreamModel: effectiveUpstreamModel(model, route), Platform: route.Mode == "platform",
	})
}

type videoSubmitAttempt struct {
	body            []byte
	endpointBodies  map[string]string
	multipartFields map[string][]string
	form            *gateway.VideoForm
	diagnostics     *videoSubmissionDiagnostics
	started         time.Time
}

func (f *videoSubmitFlow) prepare(ctx context.Context) (videoSubmitAttempt, int, map[string]any) {
	form, err := f.prepareReferences(ctx)
	if err != nil {
		status, body := f.rejectBeforeDispatch(ctx, err.Error())
		return videoSubmitAttempt{}, status, body
	}
	cfg, model, payload, base := f.cfg, f.model, f.payload, f.route.BaseURL
	adapted := &f.adapted
	var nativeH3 map[string]any
	var multipartFields map[string][]string
	moark := gateway.IsMoarkBase(base)
	if moark {
		wireModel, _ := adapted.Payload["model"].(string)
		mode := gateway.VideoRefMode(payload)
		adapted.Payload = gateway.MoarkVideoPayload(wireModel, adapted.Payload, mode == "edit" || mode == "extend")
	} else if adapted.Family != "fal-video" {
		gateway.ApplyKlingMotionChannel(base, adapted)
		if gateway.MinimaxH3(model) {
			nativeH3 = adapted.Payload
			multipartFields = gateway.RouteMinimaxH3Submission(base, adapted)
		}
	}
	mode := gateway.ResolveVideoMode(model, gateway.VideoRefMode(payload), len(adapted.Images), len(gateway.RawStringList(payload["videos"])))
	var alternateBodies map[string]string
	if !moark {
		alternateBodies = gateway.VideoAlternateBodies(base, adapted, mode, nativeH3)
	}
	diagnostics, err := prepareVideoSubmissionDiagnostics(ctx, cfg, f.workspace, f.claim.recordID, payload, *adapted, f.audioPreparation)
	if err != nil {
		f.refundPreparation(ctx, "视频诊断数据准备失败")
		status, body := rejectVideoDiagnosticResult(ctx, cfg, f.claim.recordID, f.key)
		return videoSubmitAttempt{}, status, body
	}
	encoded, _ := json.Marshal(adapted.Payload)
	if ctx.Err() != nil {
		status, body := f.rejectBeforeDispatch(ctx, "视频提交已取消，尚未向上游提交")
		return videoSubmitAttempt{}, status, body
	}
	return videoSubmitAttempt{body: encoded, endpointBodies: alternateBodies, multipartFields: multipartFields, form: form, diagnostics: diagnostics}, 0, nil
}

func (f *videoSubmitFlow) prepareReferences(ctx context.Context) (*gateway.VideoForm, error) {
	cfg, model, payload := f.cfg, f.model, f.payload
	base, apiKey := f.route.BaseURL, f.route.APIKey
	adapted := &f.adapted
	workspace := f.workspace
	if adapted.Family == "sandai" {
		return nil, f.prepareSandReferences(ctx)
	}
	var storageConfig *storage.ObjectConfig
	if allowCustomStorageConfig(ctx, cfg, nil) {
		storageConfig = storage.ResolveObjectConfig(cfg, f.storageHeader)
		if storageConfig == nil {
			storageConfig = videoPayloadStorageConfig(cfg, payload)
		}
	} else {
		storageConfig = storage.ResolveObjectConfig(cfg, nil)
	}
	var form *gateway.VideoForm
	preparedAudios, audioPreparation, prepareErr := prepareVideoAudioReferences(ctx, cfg.Root, model, gateway.RawStringList(payload["audios"]), workspace, cfg.Production(), storageConfig)
	if prepareErr != nil {
		return nil, prepareErr
	}
	f.audioPreparation = audioPreparation
	gateway.ReplaceVideoAudioReferences(adapted.Payload, adapted.Family, preparedAudios)
	switch adapted.Family {
	case "veo":
		if gateway.VeoNativeBase(base) {
			prepareErr = prepareVeoNativeMedia(ctx, cfg, adapted.Payload, workspace)
		} else if gateway.RawString(payload, "ref_mode") == "extend" {
			prepareErr = prepareVeoExtension(ctx, cfg, workspace, f.claim.recordID, payload, adapted)
		}
	case "fal-omni", "fal-video", "comfly-grok-15s":
		prepareErr = prepareVideoURLMedia(ctx, adapted.Payload, workspace, cfg.Production(), storageConfig)
	case "video":
		if gateway.IsComflyKling4Model(model) {
			prepareErr = prepareVideoURLMedia(ctx, adapted.Payload, workspace, cfg.Production(), storageConfig)
		}
	case "omni-flash":
		form, prepareErr = gateway.PrepareOmniForm(ctx, *adapted, gateway.RawStringList(payload["videos"]), workspace, cfg.Production())
	case "grok-video":
		prepareErr = gateway.PrepareGrokMedia(ctx, adapted.Payload, workspace, cfg.Production())
	case "minimax":
		if gateway.MinimaxH3(model) {
			prepareErr = prepareMinimaxH3Media(ctx, cfg.Root, adapted.Payload, workspace, cfg.Production(), storageConfig)
		}
	case "vidu":
		prepareErr = prepareViduAudioReferences(ctx, cfg.Root, adapted.Payload, workspace, cfg.Production(), storageConfig)
		if prepareErr == nil {
			prepareErr = gateway.PrepareViduImageReferences(ctx, adapted.Payload, workspace, cfg.Production())
		}
	case "wan":
		prepareErr = prepareWanMediaForBase(ctx, cfg.Root, base, adapted.Payload, workspace, cfg.Production(), storageConfig)
	case "seedance":
		prepareErr = prepareSeedanceMedia(ctx, cfg.Root, base, apiKey, adapted.Payload, workspace, cfg.Production(), storageConfig, model)
	case "kling":
		prepareErr = prepareKlingMedia(ctx, adapted.Payload, workspace, cfg.Production(), storageConfig)
	}
	return form, prepareErr
}

func (f *videoSubmitFlow) rejectBeforeDispatch(ctx context.Context, message string) (int, map[string]any) {
	message = str.RedactCredential(message, f.route.APIKey)
	f.refundPreparation(ctx, message)
	f.writeReceipt(ctx, imageTaskDraft{Status: "FAILURE", FailReason: message})
	return http.StatusBadRequest, map[string]any{"success": false, "taskKey": f.key, "recordId": f.claim.recordID, "submissionOutcome": "rejected", "submissionRejected": true, "retryable": false, "error": message}
}

func (f *videoSubmitFlow) refundPreparation(ctx context.Context, message string) {
	settleRelayRoute(ctx, f.cfg, f.route, false, nil, f.estimate, 0, message)
}

type videoDispatchReceipt struct {
	query, route     string
	diagnostics      *videoSubmissionDiagnostics
	diagnosticsSaved bool
}

func (f *videoSubmitFlow) dispatch(ctx context.Context, attempt videoSubmitAttempt) (int, map[string]any) {
	// Finish the bounded receipt write even if the browser disconnects after dispatch.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	attempt.started = time.Now()
	base, apiKey, adapted := f.route.BaseURL, f.route.APIKey, f.adapted
	if err := relay.HoldForProvider(ctx, f.cfg, f.route, f.estimate); err != nil {
		message := "预扣状态未确认，请核对原操作"
		f.writeReceipt(ctx, imageTaskDraft{Status: "SUBMISSION_UNKNOWN", FailReason: message})
		return http.StatusServiceUnavailable, map[string]any{"success": false, "taskKey": f.key, "recordId": f.claim.recordID, "submissionOutcome": "unknown", "submissionUnknown": true, "retryable": false, "error": message}
	}
	result, query := gateway.DispatchVideo(ctx, base, apiKey, adapted, gateway.SubmitCommand{
		PayloadJSON: string(attempt.body), EndpointBodies: attempt.endpointBodies,
		MultipartFields: attempt.multipartFields, Form: attempt.form,
	})
	if usage := gatewaydomain.NormalizeUsage(result.Data); usage != nil {
		rememberTaskUsage(ctx, f.cfg, taskScope{workspace: f.workspace, media: "video", recordID: f.claim.recordID}, f.claim.taskID, usage)
	}
	saved := finishVideoSubmissionDiagnostics(f.cfg, f.workspace, f.claim.recordID, attempt.diagnostics, result, apiKey)
	receipt := videoDispatchReceipt{
		query: query, route: f.identity.submissionRoute(base, apiKey, adapted.ModelID, query),
		diagnostics: attempt.diagnostics, diagnosticsSaved: saved,
	}
	if result.Outcome != gateway.Accepted {
		return f.rejectProviderResult(ctx, attempt.started, result, receipt)
	}
	return f.accept(ctx, attempt, result, receipt)
}

func (f *videoSubmitFlow) pinTask(ctx context.Context, taskID, query string) {
	if err := relay.PinAsyncTask(ctx, f.cfg, f.route, taskID, query); err != nil {
		logging.From(ctx).ErrorContext(ctx, "video.submission_pin_failed", "record_id", f.claim.recordID)
	}
}

func (f *videoSubmitFlow) writeReceipt(ctx context.Context, patch imageTaskDraft) {
	if err := settleVideoSubmission(ctx, f.cfg, f.claim.recordID, patch); err != nil {
		logging.From(ctx).ErrorContext(ctx, "video.submission_receipt_failed", "record_id", f.claim.recordID)
	}
}

func (f *videoSubmitFlow) rejectProviderResult(ctx context.Context, started time.Time, result gateway.SubmitResult, receipt videoDispatchReceipt) (int, map[string]any) {
	cfg, key, claim, apiKey := f.cfg, f.key, f.claim, f.route.APIKey
	resolvedRoute, estUnits := f.route, f.estimate
	unknown := result.Outcome == gateway.Unknown
	status := http.StatusBadRequest
	message := result.Error
	if message == "" {
		message = "视频提交被拒绝"
	}
	if unknown {
		status = http.StatusServiceUnavailable
		message = "视频提交结果不确定，请核对上游任务记录：" + message
	}
	message = safeVideoSubmitReason(message, apiKey, result.UpstreamStatus, result.EndpointAttempts)
	var accounting *relaydomain.Settlement
	state := "FAILURE"
	if unknown {
		state = "SUBMISSION_UNKNOWN"
		if result.TaskID != "" {
			f.pinTask(ctx, result.TaskID, receipt.query)
		}
		if err := relay.MarkProviderUnknown(ctx, cfg, resolvedRoute); err != nil {
			logging.From(ctx).ErrorContext(ctx, "video.reconciliation_hold_update_failed", "record_id", claim.recordID)
		}
	} else {
		accounting = mediaSettlement(false, result.Data, estUnits, int(time.Since(started).Milliseconds()), message)
	}
	if _, err := saveMediaReceipt(ctx, cfg, f.workspace, claim.recordID, imageTaskDraft{TaskID: result.TaskID, Status: state, FailReason: message, RouteFingerprint: receipt.route}, resolvedRoute, accounting); err != nil {
		logging.From(ctx).ErrorContext(ctx, "video.submission_receipt_failed", "record_id", claim.recordID)
	}
	body := map[string]any{"success": false, "taskKey": key, "recordId": claim.recordID, "submissionOutcome": string(result.Outcome), "submissionUnknown": unknown, "submissionRejected": !unknown, "retryable": false, "error": message}
	attachUsage(body, result.Data)
	body["submissionDiagnostics"], body["diagnosticsSaved"] = receipt.diagnostics, receipt.diagnosticsSaved
	if unknown && result.TaskID != "" {
		body["taskId"] = result.TaskID
	}
	return status, body
}

func (f *videoSubmitFlow) accept(ctx context.Context, attempt videoSubmitAttempt, result gateway.SubmitResult, receipt videoDispatchReceipt) (int, map[string]any) {
	cfg, model, prompt, key := f.cfg, f.model, f.prompt, f.key
	base, resolvedRoute, estUnits := f.route.BaseURL, f.route, f.estimate
	adapted, route, recordID := &f.adapted, receipt.route, f.claim.recordID
	f.pinTask(ctx, result.TaskID, receipt.query)
	var accounting *relaydomain.Settlement
	created := gateway.MediaPollResult{Status: "IN_PROGRESS"}
	if (adapted.Family == "omni-flash" || gateway.MinimaxH3(model)) && gateway.VideoPollReady(result.Data) {
		created = gateway.ReadVideoPoll(result.Data)
		created.Reason = gateway.RedactProviderError(created.Reason, resolvedRoute.APIKey, adapted.Headers)
		if created.Status == "SUCCESS" || created.Status == "FAILURE" {
			accounting = mediaSettlement(created.Status == "SUCCESS", result.Data, estUnits, int(time.Since(attempt.started).Milliseconds()), created.Reason)
		}
	}
	_, err := saveMediaReceipt(ctx, cfg, f.workspace, recordID, imageTaskDraft{
		Prompt: prompt, TaskID: result.TaskID, Model: adapted.ModelID, Size: adapted.Ratio, Quality: adapted.Resolution, Status: created.Status, ResultURL: created.Result, FailReason: created.Reason, MediaType: "video", RouteFingerprint: route,
	}, resolvedRoute, accounting)
	if err != nil {
		logging.From(ctx).ErrorContext(ctx, "video.submission_receipt_failed", "record_id", recordID)
		return http.StatusInternalServerError, map[string]any{
			"success": false, "taskKey": key, "recordId": recordID, "error": "任务已提交，但本地记录保存失败，请核对原任务", "taskId": result.TaskID,
			"submissionOutcome": "accepted", "submissionUnknown": true, "retryable": false,
			"submissionDiagnostics": receipt.diagnostics, "diagnosticsSaved": receipt.diagnosticsSaved,
		}

	}
	if receipt.query != "" {
		rememberVideoQuery(base, result.TaskID, receipt.query)
	}
	body := map[string]any{
		"success": true, "taskKey": key, "submissionOutcome": "accepted", "retryable": false, "taskId": result.TaskID, "recordId": recordID, "model": adapted.ModelID, "family": adapted.Family,
		"duration": adapted.Duration, "aspect_ratio": adapted.Ratio, "resolution": adapted.Resolution, "size": adapted.Size,
		"status": created.Status, "resultUrl": created.Result, "failReason": created.Reason, "progress": created.Progress, "prompt": prompt,
		"submissionDiagnostics": receipt.diagnostics, "diagnosticsSaved": receipt.diagnosticsSaved,
		"timing": map[string]any{"parseMs": 0, "convertMs": 0, "gatewayMs": int(time.Since(attempt.started).Milliseconds()), "dbMs": 0, "totalMs": int(time.Since(attempt.started).Milliseconds()), "payloadKB": len(attempt.body) / 1024, "imageCount": len(adapted.Images), "endpointAttempts": result.EndpointAttempts, "convertCacheHits": 0},
	}
	attachUsage(body, result.Data)
	return http.StatusOK, body
}

func videoCredentials(cfg config.Config, r *http.Request, payload map[string]json.RawMessage) (string, string) {
	return videoCredentialsForHeaders(cfg, r.Header, payload)
}

func videoCredentialsForHeaders(cfg config.Config, header http.Header, payload map[string]json.RawMessage) (string, string) {
	clientBase := gateway.RawString(payload, "customBaseUrl")
	if clientBase == "" {
		clientBase = strings.TrimSpace(header.Get("x-custom-base-url"))
	}
	base := ImageDefaultBase(cfg)
	if clientBase != "" {
		base = gateway.NormalizeGatewayBaseURL(clientBase)
	}
	return base, imageKeyForHeaders(header, payload)
}
