package generate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/common/str"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	gatewaydomain "beike.local/cloud/src/backend/internal/gateway/domain"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"beike.local/cloud/src/backend/internal/system"
)

func submitImage(cfg config.Config, w http.ResponseWriter, r *http.Request, payload map[string]json.RawMessage) {
	if r.Context().Err() != nil {
		httpx.WriteJSON(w, http.StatusRequestTimeout, map[string]any{"success": false, "submitted": false, "submissionRejected": true, "retryable": true, "error": "请求已断开，尚未提交生图"})
		return
	}
	// Reloading the browser must not discard an accepted provider response. Keep
	// this HTTP submission bounded and persist its receipt for task-key recovery.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Minute)
	defer cancel()
	status, body := executeImageSubmission(ctx, cfg, r.Header, payload)
	httpx.WriteJSON(w, status, body)
}

func executeImageSubmission(ctx context.Context, cfg config.Config, headers http.Header, payload map[string]json.RawMessage) (int, map[string]any) {
	model := "gpt-image-2"
	if raw, exists := payload["model"]; exists {
		model = jsString(raw)
	}
	idempotencyKey, err := mediaSubmissionKey(headers, payload)
	if err != nil {
		return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "retryable": false, "error": err.Error()}
	}
	aspectRatio := gateway.RawString(payload, "aspectRatio")
	if aspectRatio == "" {
		aspectRatio = gateway.RawString(payload, "aspect_ratio")
	}
	if aspectRatio == "" {
		aspectRatio = gateway.RawString(payload, "ar")
	}
	size := gateway.RawString(payload, "size")
	if size == "" {
		size = aspectRatio
	}
	quality := gateway.RawString(payload, "quality")
	if quality == "" {
		if gateway.RawString(payload, "source") == "hub" {
			quality = "medium"
		} else {
			quality = "high"
		}
	}
	imageQuality := gateway.NormalizeImageQuality(gateway.RawString(payload, "imageQuality"))
	estUnits := relaydomain.ImageSpecUnits(size, imageQuality, quality, 1)

	subID := "img:" + idempotencyKey
	routing := rawRouteForHeaders(ctx, headers, "image", model, payload)
	routing.ReceiptFingerprint = mediaReceiptFingerprint(routing, payload, requestTemplateHeader(headers.Get("x-request-template")))
	route, routeStatus, routeErrBody := resolvePreparedGenerateRoute(ctx, cfg, routing, subID, estUnits)
	if routeStatus != 0 {
		if routeErrBody["code"] == "ORIGINAL_MEDIA_RECEIPT" {
			row, err := lookupImageTaskByKey(ctx, cfg, strings.TrimSpace(idempotencyKey))
			if err == nil && row.found && row.recordID != "" && row.recordID == routeErrBody["recordId"] {
				return reusedImageSubmission(imageClaim{recordID: row.recordID, key: strings.TrimSpace(idempotencyKey), row: row, reused: true})
			}
			return pendingMediaReceipt(idempotencyKey)
		}
		return routeStatus, routeErrBody
	}
	refundRoute := func(reason string) {
		settleRelayRoute(ctx, cfg, route, false, nil, estUnits, 0, reason)
	}
	base, apiKey := route.BaseURL, route.APIKey
	execModel := effectiveUpstreamModel(model, route)
	prompt := strings.TrimSpace(gateway.RawString(payload, "prompt"))
	refs := imageReferences(payload)
	if size == "" {
		size = "2448x3264"
		if gateway.MiniMaxH3ImageWireModel(execModel) != "" && gateway.IsMiniMaxH3ImageBase(base) {
			size = "auto"
		}
		if model == "seedream-v5-pro" {
			size = "2048x2048"
		}
		if gateway.IsFalQwenImage3(model) || (gateway.ImageModelFamily(model) == "seedream" && gateway.NativeVideoProvider(base) == "seedance") {
			size = "2048x2048"
		}
		estUnits = relaydomain.ImageSpecUnits(size, imageQuality, quality, 1)
	}
	protoOverride := imageProtocolName(payload, headers.Get("x-custom-protocol"))
	if route.Mode == "platform" && strings.TrimSpace(route.Protocol) != "" {
		protoOverride = route.Protocol
	}
	protocol := gateway.ImageAdapterFor(base, protoOverride)
	if route.Mode == "platform" && protocol.ID() == "template" {
		refundRoute("平台渠道须使用服务端配置的模型协议")
		return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "error": "平台渠道请选择服务端模型协议，自定义请求模板仅支持自有渠道"}
	}
	if protocol.ID() == "fal" && gateway.RawString(payload, "imageQuality") == "512px" {
		imageQuality = "512px"
	}
	for _, routedModel := range []string{model, execModel} {
		if message := gateway.ImageChannelError(base, protocol.ID(), routedModel); message != "" {
			refundRoute(message)
			return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "error": message}
		}
	}
	imageBackground := gateway.RawString(payload, "imageBackground")
	if imageBackground != "" && (imageBackground != "transparent" || !gateway.SupportsTransparentImageBackground(protocol.ID(), execModel)) {
		message := "当前图像模型或渠道不支持该背景选项"
		refundRoute(message)
		return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "error": message}
	}
	template := imageRequestTemplate(payload)
	routeFP := imageRouteFingerprint(base, apiKey, protoOverride, template)
	claim, statusCode, message := claimImageSubmissionWithRoute(ctx, cfg, headers, payload, model, prompt, quality, size, idempotencyKey, routeFP)
	if statusCode != 0 {
		refundRoute(message)
		return statusCode, map[string]any{"success": false, "error": message}
	}
	if claim.reused {
		if route.Mode == "platform" {
			message := "此任务标识已有其他提交记录，请查询原任务"
			refundRoute(message)
			return http.StatusConflict, map[string]any{"success": false, "error": message}
		}
		return reusedImageSubmission(claim)
	}
	if err := relay.BindMediaRecord(ctx, cfg, route, claim.recordID); err != nil {
		message := "无法保存原预扣与本地任务关联，尚未提交至上游"
		refundRoute(message)
		failImageSubmission(ctx, cfg, claim.recordID, message)
		return http.StatusServiceUnavailable, map[string]any{"success": false, "error": message, "submissionRejected": true, "recordId": claim.recordID}
	}
	if holdErr := relay.HoldForProvider(ctx, cfg, route, estUnits); holdErr != nil {
		message := "预扣状态未确认，请核对原操作"
		unknownImageSubmission(ctx, cfg, claim.recordID, "", message)
		return http.StatusServiceUnavailable, map[string]any{"success": false, "submissionUnknown": true, "submissionOutcome": "unknown", "taskKey": claim.key, "recordId": claim.recordID, "error": message}
	}
	markUnknown := func() {
		if err := relay.MarkProviderUnknown(ctx, cfg, route); err != nil {
			logging.From(ctx).ErrorContext(ctx, "image.reconciliation_hold_update_failed", "record_id", claim.recordID)
		}
	}
	started := time.Now()
	submitCtx := ctx
	if protocol.ID() == "minimax_h3" && !cfg.Production() {
		submitCtx = gateway.WithModelHTTP(ctx, network.LoopbackOrSafeClient(true))
	}
	optNumOrStr := func(key string) string {
		v := jsString(payload[key])
		if v == "null" {
			return ""
		}
		return v
	}
	var guidanceScalePtr *float64
	if gsStr := optNumOrStr("guidanceScale"); gsStr != "" {
		if gs, pErr := strconv.ParseFloat(gsStr, 64); pErr == nil {
			guidanceScalePtr = &gs
		}
	}
	var numStepsPtr *int
	if stStr := optNumOrStr("numInferenceSteps"); stStr != "" {
		if stVal, pErr := strconv.Atoi(stStr); pErr == nil && stVal > 0 {
			numStepsPtr = &stVal
		}
	}
	nCount, _ := strconv.Atoi(optNumOrStr("n"))
	result, err := protocol.Submit(gateway.ImageRequest{
		Ctx: submitCtx, Base: base, APIKey: apiKey, Model: execModel, EndpointOverride: route.EndpointOverride, Prompt: prompt, Size: size, AspectRatio: aspectRatio, Quality: quality, ImageQuality: imageQuality, ImageBackground: imageBackground,
		OperationID: claim.recordID,
		Strength:    gateway.RawString(payload, "inferenceStrength"), Negative: gateway.RawString(payload, "negativePrompt"),
		GuidanceScale: guidanceScalePtr, NumInferenceSteps: numStepsPtr, OutputFormat: gateway.RawString(payload, "outputFormat"), N: nCount,
		Lora: gateway.RawString(payload, "lora"), LoraScale: optNumOrStr("loraScale"), Seed: optNumOrStr("seed"), MinGenerationArea: optNumOrStr("minGenerationArea"), TaskType: gateway.RawString(payload, "taskType"),
		Refs: refs, Mask: gateway.RawString(payload, "mask"), Workspace: httpx.WorkspaceIn(ctx), Production: cfg.Production(), Template: template,
	})
	latencyMs := int(time.Since(started).Milliseconds())
	adapted := result.Adapted
	status, data := result.Status, result.Data
	recordRejection := func(reason string) {
		accounting := mediaSettlement(false, data, estUnits, latencyMs, reason)
		if _, err := saveMediaReceipt(ctx, cfg, httpx.WorkspaceIn(ctx), claim.recordID, imageTaskDraft{Status: "FAILURE", FailReason: reason}, route, accounting); err != nil {
			logging.From(ctx).ErrorContext(ctx, "generate.image_rejection_write_failed", "record_id", claim.recordID)
		}
	}
	failureReceipt := func(body map[string]any) map[string]any {
		body["recordId"] = claim.recordID
		if usage := gatewaydomain.NormalizeUsage(data); usage != nil {
			body["usage"] = usage
			rememberTaskUsage(ctx, cfg, taskScope{workspace: httpx.WorkspaceIn(ctx), media: "image", recordID: claim.recordID}, claim.row.taskID, usage)
		}
		return body
	}

	if err != nil {
		var prepare gateway.MediaPrepareError
		if errors.As(err, &prepare) {
			message := str.RedactCredential(prepare.Error(), apiKey)
			recordRejection(message)
			return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "submissionOutcome": "rejected", "error": message}
		}
		transportErr := str.RedactCredential(gateway.ImageSubmitTransportError(err), apiKey)
		// 网络不确定态保留预扣，等待异步查询确认结果；仅确认失败后全额退回。
		markUnknown()
		unknownImageSubmission(ctx, cfg, claim.recordID, "", transportErr)
		return http.StatusInternalServerError, failureReceipt(map[string]any{"success": false, "submissionUnknown": true, "submissionOutcome": "unknown", "taskKey": claim.key, "error": transportErr})
	}
	taskID, direct := result.TaskID, result.Direct
	if taskID != "" {
		rememberImageTemplate(claim.recordID, template)
		receipt, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Budget("BEIKE_SETTLEMENT_TIMEOUT"))
		if err := relay.PinAsyncTask(receipt, cfg, route, taskID, ""); err != nil {
			logging.From(receipt).WarnContext(receipt, "generate.image_task_pin_failed", "task_id", taskID, "record_id", claim.recordID)
		}
		cancel()
	}
	if status < 200 || status >= 300 || (taskID == "" && direct == "") {
		upstreamErr := str.RedactCredential(gateway.ImageUpstreamError(data, status), apiKey)
		if result.Rejection != "" {
			upstreamErr = result.Rejection
		}
		rejected := result.Rejection != "" || (status >= 400 && status < 500 && status != http.StatusRequestTimeout) ||
			(taskID == "" && direct == "" && gateway.ImageGatewayRouteRejected(upstreamErr))
		if rejected {
			recordRejection(upstreamErr)
		} else {
			markUnknown()
			unknownImageSubmission(ctx, cfg, claim.recordID, taskID, upstreamErr)
		}
		outStatus := http.StatusBadGateway
		outcome := "unknown"
		if rejected {
			outStatus = http.StatusBadRequest
			outcome = "rejected"
		}
		body := map[string]any{
			"success":           false,
			"submissionOutcome": outcome,
			"error":             upstreamErr,
		}
		body["taskKey"] = claim.key
		if rejected {
			body["submissionRejected"] = true
		} else {
			body["submissionUnknown"] = true
			if taskID != "" {
				body["taskId"] = taskID
			}
		}
		return outStatus, failureReceipt(body)
	}
	if taskID == "" {
		nonce, nonceErr := str.RandomHexID()
		if nonceErr != nil {
			return http.StatusInternalServerError, map[string]any{"success": false, "error": "任务持久化失败: " + nonceErr.Error()}
		}
		taskID = "direct_" + Itoa(int(time.Now().UnixMilli())) + "_" + nonce
	}
	receivedUsage := gatewaydomain.NormalizeUsage(data)
	if receivedUsage != nil {
		rememberTaskUsage(ctx, cfg, taskScope{workspace: httpx.WorkspaceIn(ctx), media: "image", recordID: claim.recordID}, taskID, receivedUsage)
	}
	if adapted.Size != "" {
		size = adapted.Size
	}
	actualUnits := relaydomain.ImageSpecUnits(size, imageQuality, quality, 1)
	var accounting *relaydomain.Settlement
	state := "IN_PROGRESS"
	if direct != "" {
		state = "SUCCESS"
		accounting = mediaSettlement(true, data, actualUnits, latencyMs, "")
	}
	if _, err := saveMediaReceipt(ctx, cfg, httpx.WorkspaceIn(ctx), claim.recordID, imageTaskDraft{
		TaskID: taskID, Status: state, ResultURL: direct, Model: adapted.ModelID, Prompt: adapted.Prompt, Size: size,
	}, route, accounting); err != nil {
		return http.StatusInternalServerError, map[string]any{"success": false, "error": "任务持久化失败: " + err.Error(), "taskId": taskID, "recordId": claim.recordID, "usage": receivedUsage}
	}
	body := map[string]any{
		"success": true, "taskId": taskID, "taskKey": claim.key, "recordId": claim.recordID, "model": adapted.ModelID,
		"requestedModel": model, "size": adapted.Size, "family": adapted.Family,
		"usedEndpoint": adapted.Endpoint, "status": "IN_PROGRESS", "prompt": adapted.Prompt,
		"timing": map[string]any{"parseMs": 0, "convertMs": 0, "gatewayMs": 0, "dbMs": 0, "totalMs": 0, "payloadKB": 0, "imageCount": len(refs), "convertCacheHits": 0},
	}
	if direct != "" {
		body["status"] = "SUCCESS"
		direct = archiveSettledImage(ctx, cfg, taskScope{workspace: httpx.WorkspaceIn(ctx), recordID: claim.recordID}, taskID, direct)
		body["resultUrl"] = direct
		body["temporaryUrl"] = strings.HasPrefix(direct, "http://") || strings.HasPrefix(direct, "https://")
	}
	if receivedUsage != nil {
		body["usage"] = receivedUsage
	}
	return http.StatusOK, body
}

func workshopProductImageError(payload map[string]json.RawMessage) string {
	if gateway.RawString(payload, "workshopMode") != "storyboard_generate" {
		return ""
	}
	if strings.TrimSpace(gateway.RawString(payload, "productImageUrl")) == "" {
		return "原创生图缺少商品垫图（@图片1）。请在素材步选好商品图并开启「强制跟商品图」。"
	}
	return ""
}

func Itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

const ImageGatewayMismatch = "当前接口地址与服务器允许的视觉网关不一致。请在设置 → 服务接口配置中改为服务器配置的网关地址，或联系管理员配置该网关；密钥未发送到其他网关。"

func imageGatewayError(ctx context.Context, cfg config.Config, headers http.Header, payload map[string]json.RawMessage, model string) (int, map[string]any) {
	_ = model
	clientBase := gateway.RawString(payload, "customBaseUrl")
	if clientBase == "" {
		clientBase = strings.TrimSpace(headers.Get("x-custom-base-url"))
	}
	format := gateway.RawString(payload, "apiFormat")
	allowHTTP := gateway.RawBool(payload, "allowInsecureHttp")
	if clientBase != "" && !system.AllowCustomBase(cfg) && !system.SafeHTTPSGateway(clientBase) && !(format == "openai-responses" && allowHTTP && system.PublicHTTPGateway(clientBase)) {
		return http.StatusBadRequest, map[string]any{"success": false, "error": ImageGatewayMismatch, "code": "gateway_base_url"}
	}
	if imageKeyForHeaders(headers, payload) == "" && httpx.UserIDFrom(ctx) == "" && !(!cfg.Production() && gateway.IsMiniMaxH3SelfHostBase(clientBase)) {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "未配置算力接入凭证。请前往「设置 → API 接入」绑定平台专属 Key 或填入自有 API 凭证后使用。", "missingConfig": "apiKey"}
	}
	return 0, nil
}

func imageKeyForHeaders(headers http.Header, payload map[string]json.RawMessage) string {
	key := gateway.RawString(payload, "customApiKey")
	if key == "" {
		key = strings.TrimSpace(headers.Get("x-custom-api-key"))
	}
	if key == "" {
		if token := httpx.HeaderToken(headers); strings.HasPrefix(strings.TrimSpace(token), "sk-"+"bk-") {
			key = strings.TrimSpace(token)
		}
	}
	return key
}

func ImageDefaultBase(cfg config.Config) string {
	for _, key := range []string{"AI_DRAWING_BASE_URL", "AI_DRAWING_API_BASE_URL", "AI_API_BASE", "AI_BASE_URL"} {
		if value := strings.TrimSpace(cfg.Environment(key)); value != "" {
			return value
		}
	}
	return config.DefaultGatewayURL
}
