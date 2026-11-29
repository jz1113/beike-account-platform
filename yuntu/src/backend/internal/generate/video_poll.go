package generate

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
)

func pollVideoTaskResultInput(ctx context.Context, cfg config.Config, input MediaInput, taskID string) (int, map[string]any) {
	if status, body := checkTaskPollInput(ctx, cfg, input, "video", taskID); status != 0 {
		return status, body
	}
	owned := input.taskScope(ctx, "video")
	operation, storedModel, lookupErr := ownedPollOperation(ctx, cfg, owned, taskID)
	if lookupErr != nil || (storedModel == gateway.SandVideoModel && operation == "") {
		return http.StatusConflict, pollRouteUnavailable()
	}
	if storedModel == gateway.SandVideoModel && input.Query.Get("model") == "" {
		input.Query = maps.Clone(input.Query)
		input.Query.Set("model", storedModel)
	}
	var savedSandResult map[string]any
	if body, status, ok := savedTerminalInput(ctx, cfg, input, "video", taskID, "视频任务失败"); ok {
		result, _ := body["resultUrl"].(string)
		if body["status"] != "SUCCESS" || input.Query.Get("model") != gateway.SandVideoModel || !strings.HasPrefix(result, "https://") {
			return status, body
		}
		// Sand output links expire after one hour. Only re-read a remote result
		// through the checked original route; local archived results stay usable.
		savedSandResult = body
	}
	if !prepareProviderPoll(ctx, cfg, &input, owned, taskID, operation) {
		return http.StatusConflict, pollRouteUnavailable()
	}
	scope := input.taskScope(ctx, "video")
	if input.pollRoute.Mode == "platform" && storedModel != "" {
		input.Query = maps.Clone(input.Query)
		input.Query.Set("model", storedModel)
	}
	if input.Query.Get("model") == "" && strings.HasPrefix(taskID, "veo-op.") {
		if base, _, _, _ := resolvePollRouteInput(ctx, cfg, input, taskID); gateway.VeoNativeBase(base) {
			if derived := gateway.VeoOperationModel(taskID); derived != "" {
				// 先于渠道指纹校验补齐 veo-op. 的推断模型，避免无 model 参数轮询命中 409。
				query := make(url.Values, len(input.Query)+1)
				for key, values := range input.Query {
					query[key] = values
				}
				query.Set("model", derived)
				input.Query = query
			}
		}
	}
	pinnedQuery, routeStatus, routeBody := checkVideoRouteInput(ctx, cfg, input, taskID)
	if routeStatus != 0 {
		return routeStatus, routeBody
	}
	base, apiKey, routeProto, _ := resolvePollRouteInput(ctx, cfg, input, taskID)
	sandAI := gateway.IsSandAIBase(base)
	if savedSandResult != nil && !sandAI {
		return http.StatusOK, savedSandResult
	}
	model := input.Query.Get("model")
	if query, auth, ok := gateway.FalVideoPollRoute(base, routeProto, model, pinnedQuery); ok {
		if query == "" {
			return probeMissResultInput(ctx, cfg, input, "video", taskID, "视频任务失败", "无法核对 Fal 视频任务的查询地址")
		}
		if parsed, data, ok := gateway.PollFalVideo(ctx, query, apiKey, auth, taskID); ok {
			if parsed.Status == "FAILURE" {
				parsed.Reason = safeVideoSubmitReason(parsed.Reason, apiKey, 0, 0)
			}
			return http.StatusOK, polledTaskBody(ctx, cfg, scope, taskID, parsed, data, apiKey)
		}
		return probeMissResultInput(ctx, cfg, input, "video", taskID, "视频任务失败", "暂时无法查询 fal 视频任务")
	}
	if (gateway.VeoModel(input.Query.Get("model")) || strings.HasPrefix(taskID, "veo-op.")) && gateway.VeoNativeBase(base) {
		model := input.Query.Get("model")
		if model == "" {
			model = gateway.VeoOperationModel(taskID)
		}
		return pollVeoNativeResultInput(ctx, cfg, input, base, apiKey, model, taskID)

	}
	root := strings.TrimRight(gateway.NormalizeGatewayBaseURL(base), "/")
	effectiveProto := routeProto
	var urls []string
	if input.pollRoute.Mode == "platform" {
		urls = gateway.VideoPollURLsForRoute(root, taskID, model, effectiveProto, "")
	} else {
		urls = videoPollURLs(root, taskID, model, effectiveProto)
	}
	if pinnedQuery != "" {
		endpoint := strings.ReplaceAll(pinnedQuery, "{taskId}", url.QueryEscape(taskID))
		if input.pollRoute.Mode == "platform" {
			origin, originErr := url.Parse(root)
			target, targetErr := url.Parse(endpoint)
			if originErr != nil || targetErr != nil || target.Host == "" || target.User != nil || !strings.EqualFold(origin.Host, target.Host) || target.Scheme != origin.Scheme {
				return http.StatusConflict, pollRouteUnavailable()
			}
		}
		urls = []string{endpoint}
	}
	if sandAI {
		apiKey = gateway.NormalizeSandAPIKey(apiKey)
	}
	if parsed, data, ok := gateway.PollVideo(ctx, base, apiKey, taskID, urls); ok {
		if savedSandResult != nil {
			if parsed.Status == "SUCCESS" && parsed.Result != "" {
				return refreshSandResult(ctx, cfg, scope, taskID, savedSandResult, parsed.Result)
			}
		} else {
			if sandAI && data["status"] == "succeeded" && parsed.Result == "" {
				// A withheld download is not a failed generation. Keep the original
				// receipt recoverable until a fresh read yields a deliverable.
				return probeMissResultInput(ctx, cfg, input, "video", taskID, "视频任务失败", "Sand AI 已完成生成，下载地址暂不可用，请稍后查询原任务")
			}
			if gateway.VeoModel(input.Query.Get("model")) {
				parsed = finalizeVeoExtensionInput(ctx, cfg, input, parsed)
			}
			return http.StatusOK, polledTaskBody(ctx, cfg, scope, taskID, parsed, data, apiKey)
		}
	}
	if savedSandResult != nil {
		return http.StatusOK, map[string]any{"success": true, "taskId": taskID, "status": "QUERY_FAILED", "retryable": true, "error": "原 Sand AI 任务的下载地址暂时无法刷新，请稍后重查原任务"}
	}
	return probeMissResultInput(ctx, cfg, input, "video", taskID, "视频任务失败", "暂时无法查询云端视频任务状态")
}

func videoPollURLs(base, taskID, model, protocol string) []string {
	return gateway.VideoPollURLsForRoute(base, taskID, model, protocol, videoQueryTemplate(base, taskID))
}
