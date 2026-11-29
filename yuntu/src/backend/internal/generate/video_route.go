package generate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"beike.local/cloud/src/backend/internal/common/str"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/submission"
)

func VideoResult(ctx context.Context, cfg config.Config, input MediaInput) (int, map[string]any) {
	if input.Poll {
		return videoPollResult(ctx, cfg, input)

	}
	body, err := io.ReadAll(io.LimitReader(input.Body, 8<<20))
	if err != nil || json.Valid(body) == false {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "请求格式不正确"}

	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(body, &payload) != nil {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "请求格式不正确"}

	}
	if message := videoBodyError(payload); message != "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": message, "retryable": false}

	}
	if message := videoModelError(payload); message != "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": message}

	}
	base, _ := videoCredentialsForHeaders(cfg, input.Header, payload)
	model := videoRequestedModel(payload)
	protocol := rawRouteForHeaders(ctx, input.Header, "video", model, payload).CustomProtocol
	if queue, _ := gateway.FalQueueBase(base, strings.EqualFold(protocol, "fal")); queue != "" {
		base = queue
	}
	if message := videoInputError(payload, model, base); message != "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": message}

	}
	return submitVideoInput(ctx, cfg, input.Header, payload)
}

func videoRequestedModel(payload map[string]json.RawMessage) string {
	model := "doubao-seedance-2.0-mini"
	if raw, ok := payload["model"]; ok {
		if json.Unmarshal(raw, &model) != nil {
			return "doubao-seedance-2.0-mini"
		}
	}
	if strings.EqualFold(strings.TrimSpace(model), gateway.SandVideoModel) {
		return gateway.SandVideoModel
	}
	return model
}

func videoModelError(payload map[string]json.RawMessage) string {
	model := strings.TrimSpace(videoRequestedModel(payload))
	if model == "" {
		return "模型名称不能为空"
	}
	return ""
}

func videoPollResult(ctx context.Context, cfg config.Config, input MediaInput) (int, map[string]any) {
	query := input.Query
	if query.Get("taskId") == "" && query.Has("taskKey") {
		return pollVideoSubmissionResultInput(ctx, cfg, input, query.Get("taskKey"))

	}
	if query.Get("taskId") == "" && !query.Has("taskKey") {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "缺少 taskId 参数"}

	}
	return pollVideoTaskResultInput(ctx, cfg, input, query.Get("taskId"))
}

func videoBodyError(payload map[string]json.RawMessage) string {
	steps := []func() string{
		func() string { return requiredString(payload, "prompt", 100_000, "视频提示词不能为空") },
		func() string { return optionalString(payload, "model", 200, true) },
		func() string { return optionalNumber(payload, "duration", false, false) },
		func() string { return optionalString(payload, "aspect_ratio", 32, false) },
		func() string { return optionalString(payload, "resolution", 32, false) },
		func() string { return stringList(payload, "images", 30) },
		func() string { return stringList(payload, "videos", 10) },
		func() string { return stringList(payload, "audios", 10) },
		func() string { return grokVoiceBodyError(payload) },
		func() string { return optionalBool(payload, "watermark") },
		func() string { return optionalString(payload, "productId", 256, false) },
		func() string { return optionalString(payload, "referenceImageUrl", 0, false) },
		func() string { return optionalString(payload, "first_frame_image", 0, false) },
		func() string { return optionalString(payload, "last_frame_image", 0, false) },
		func() string { return optionalString(payload, "ref_mode", 64, false) },
		func() string { return optionalString(payload, "camera_motion", 200, false) },
		func() string { return optionalString(payload, "camera_control", 200, false) },
		func() string { return optionalBool(payload, "audio") },
		func() string { return optionalBool(payload, "preserve_prompt") },
		func() string { return optionalBool(payload, "context_ir_enabled") },
		func() string { return optionalNumber(payload, "fps", true, false) },
		func() string { return optionalNumber(payload, "seed", false, true) },
		func() string { return optionalString(payload, "character", 2000, false) },
		func() string { return optionalString(payload, "character_id", 256, false) },
		func() string { return optionalString(payload, "customBaseUrl", 2048, false) },
		func() string { return optionalString(payload, "customApiKey", 4096, false) },
		func() string { return optionalString(payload, "clientTaskId", 256, false) },
		func() string { return optionalString(payload, "idempotencyKey", 256, false) },
		func() string { return optionalObject(payload, "storageConfig") },
	}
	for _, step := range steps {
		if message := step(); message != "" {
			return message
		}
	}
	return ""
}

func requiredString(payload map[string]json.RawMessage, key string, max int, empty string) string {
	raw, ok := payload[key]
	if !ok {
		return "Required"
	}
	return boundedString(raw, max, true, empty)
}

func optionalString(payload map[string]json.RawMessage, key string, max int, minOne bool) string {
	raw, ok := payload[key]
	if !ok {
		return ""
	}
	return boundedString(raw, max, minOne, "")
}

func boundedString(raw json.RawMessage, max int, minOne bool, empty string) string {
	kind := str.RawJSONKind(raw)
	if kind != "string" {
		return "Expected string, received " + kind
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return "Expected string, received string"
	}
	if minOne && len(value) == 0 {
		if empty != "" {
			return empty
		}
		return "String must contain at least 1 character(s)"
	}
	value = strings.TrimSpace(value)
	if minOne && value == "" {
		if empty != "" {
			return empty
		}
		return "String must contain at least 1 character(s)"
	}
	if max > 0 && utf8.RuneCountInString(value) > max {
		return "String must contain at most " + Itoa(max) + " character(s)"
	}
	return ""
}

func stringList(payload map[string]json.RawMessage, key string, max int) string {
	raw, ok := payload[key]
	if !ok {
		return ""
	}
	if str.RawJSONKind(raw) != "array" {
		return "Expected array, received " + str.RawJSONKind(raw)
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return "Expected array, received array"
	}
	if len(items) > max {
		return "Array must contain at most " + Itoa(max) + " element(s)"
	}
	for _, item := range items {
		if message := boundedString(item, 0, true, ""); message != "" {
			return message
		}
	}
	return ""
}

func optionalBool(payload map[string]json.RawMessage, key string) string {
	raw, ok := payload[key]
	if !ok {
		return ""
	}
	if str.RawJSONKind(raw) != "boolean" {
		return "Expected boolean, received " + str.RawJSONKind(raw)
	}
	return ""
}

func optionalNumber(payload map[string]json.RawMessage, key string, positive bool, integer bool) string {
	raw, ok := payload[key]
	if !ok {
		return ""
	}
	kind := str.RawJSONKind(raw)
	if kind != "number" {
		return "Expected number, received " + kind
	}
	var value float64
	if json.Unmarshal(raw, &value) != nil {
		return "Number must be finite"
	}
	if integer && value != float64(int64(value)) {
		return "Expected integer, received float"
	}
	if positive && value <= 0 {
		return "Number must be greater than 0"
	}
	return ""
}

func optionalObject(payload map[string]json.RawMessage, key string) string {
	raw, ok := payload[key]
	if !ok || str.RawJSONKind(raw) == "null" {
		return ""
	}
	if str.RawJSONKind(raw) != "object" {
		return "Expected object, received " + str.RawJSONKind(raw)
	}
	return ""
}

type videoTaskRoute struct {
	Digest string `json:"digest"`
	Query  string `json:"query,omitempty"`
}

type videoRouteIdentity struct {
	protocol, template string
}

func videoIdentityForHeaders(header http.Header) videoRouteIdentity {
	return videoRouteIdentity{protocol: header.Get("x-custom-protocol"), template: requestTemplateHeader(header.Get("x-request-template"))}
}

func (identity videoRouteIdentity) digest(base, key, model string) string {
	// These documented Metaso base aliases resolve to the same native routes.
	if gateway.MinimaxH3(model) && gateway.IsMetasoVideoBase(base) {
		if parsed, err := url.Parse(base); err == nil {
			base = parsed.Scheme + "://" + parsed.Host
		}
	}
	return submission.Hash([]string{gateway.NormalizeGatewayBaseURL(base), key, model, strings.ToLower(strings.TrimSpace(identity.protocol)), identity.template})
}

func (identity videoRouteIdentity) submissionRoute(base, key, model, query string) string {
	raw, _ := json.Marshal(videoTaskRoute{Digest: identity.digest(base, key, model), Query: query})
	return string(raw)
}

func checkVideoRouteInput(ctx context.Context, cfg config.Config, input MediaInput, taskID string) (string, int, map[string]any) {
	db, err := openTaskDB(cfg)
	if err != nil {
		return "", 503, map[string]any{"success": false, "submissionUnknown": true, "error": "原视频渠道暂时无法核对"}
	}
	defer db.Close()
	var raw string
	err = db.QueryRowContext(ctx, `SELECT "routeFingerprint" FROM "ImageTask" WHERE "workspaceId"=? AND "mediaType"='video' AND "taskId"=? AND (?='' OR "id"=?) LIMIT 1`, httpx.WorkspaceIn(ctx), taskID, input.Header.Get("x-task-record-id"), input.Header.Get("x-task-record-id")).Scan(&raw)
	if err == nil && input.hasBoundPlatformRecord() {
		return input.pollRoute.PinnedQuery, 0, nil
	}
	var route videoTaskRoute
	if err == nil && json.Unmarshal([]byte(raw), &route) == nil && route.Digest != "" {
		base, key, _, pinned := resolvePollRouteInput(ctx, cfg, input, taskID)
		if route.Digest == videoIdentityForHeaders(input.Header).digest(base, key, input.Query.Get("model")) {
			if pinned.Mode == "platform" {
				return pinned.PinnedQuery, 0, nil
			}
			return route.Query, 0, nil
		}
	}
	code, message := "task_route_changed", "当前视频渠道、模型或密钥与原任务不一致，请恢复原配置后核对；不会向其他渠道查询"
	if err != nil || raw == "" {
		code, message = "task_route_unavailable", "旧视频任务缺少可验证的渠道记录，请核对原渠道任务；不会猜测渠道或重新生成"
	}
	return "", 409, map[string]any{"success": false, "code": code, "submissionUnknown": true, "error": message}
}
func Video(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body := VideoResult(r.Context(), cfg, MediaInputFrom(r))
		httpx.WriteJSON(w, status,
			body)
	})
}
