package generate

import (
	"context"
	"strings"

	"beike.local/cloud/src/backend/internal/gateway"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func pollRouteUnavailable() map[string]any {
	return map[string]any{"success": false, "code": "task_route_unavailable", "submissionUnknown": true, "error": "无法核对原任务的提交记录和渠道，请稍后查询原任务"}
}

// Only the local record supplies the operation ID that can identify a platform
// reservation. The provider task ID alone can recur on different accounts.
func prepareProviderPoll(ctx context.Context, cfg config.Config, input *MediaInput, scope taskScope, taskID, operation string) bool {
	var route relaydomain.ResolvedRoute
	if scope.recordID != "" {
		submission := ""
		if operation != "" {
			prefix := "vid:"
			if scope.media == "image" {
				prefix = "img:"
			}
			submission = prefix + operation
		}
		var err error
		route, err = relay.CheckedPinnedRoute(ctx, cfg, submission, taskID, scope.recordID)
		if err != nil || (route.Mode == "platform" && (submission == "" || route.Modality != scope.media)) {
			logging.From(ctx).WarnContext(ctx, "generate.original_poll_route_unavailable", "record_id", scope.recordID)
			return false
		}
		// Images submitted before a shared default operation ID used the
		// record nonce locally and an unrelated random relay submission ID.
		if route.Mode == "" && scope.media == "image" && operation != "" && strings.HasPrefix(scope.recordID, "image_"+operation+"_") {
			legacy, err := relay.CheckedPinnedRoute(ctx, cfg, "", taskID, scope.recordID)
			if err != nil || legacy.Mode == "platform" {
				return false
			}
		}
	}
	input.pollRoute = &route
	if scope.media == "image" {
		base, _, protocol, _ := resolvePollRouteInput(ctx, cfg, *input, taskID)
		if route.Mode == "platform" && gateway.ImageAdapterFor(base, protocol).ID() == "template" {
			return false
		}
		input.imagePollTemplate = imageTemplateForPoll(scope.recordID, input.Header.Get("x-request-template"))
	}
	return true
}
