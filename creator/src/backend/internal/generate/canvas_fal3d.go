package generate

import (
	"context"
	"net/http"

	"beike.local/cloud/src/backend/internal/gateway"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/relay"
)

func submitFal3D(ctx context.Context, cfg config.Config, header http.Header, client *http.Client, input specializedInput) (gateway.SpecializedSubmission, string, *gateway.SpecializedFailure) {
	route, falPrefix, key, errStatus, errMsg := resolveFal3DRelay(ctx, cfg, header, input)
	if errMsg != "" {
		return gateway.SpecializedSubmission{}, "", &gateway.SpecializedFailure{Status: errStatus, Message: errMsg, Rejected: true}
	}
	modelPath, body, validationErr := gateway.BuildFal3DRequest(gateway.Fal3DInput{Model: input.Model, Material: input.Material, Textured: input.Textured, Images: input.Images, Image: input.Image, Prompt: input.Prompt, SourceFileURL: input.SourceFileURL})
	if validationErr != "" {
		settleRelayRoute(ctx, cfg, route, false, nil, 1, 0, validationErr)
		return gateway.SpecializedSubmission{}, "", &gateway.SpecializedFailure{Status: http.StatusBadRequest, Message: validationErr, Rejected: true}
	}
	if err := relay.HoldForProvider(ctx, cfg, route, 1); err != nil {
		return gateway.SpecializedSubmission{}, "", &gateway.SpecializedFailure{Status: http.StatusServiceUnavailable, Message: "原预扣暂时无法核对，请查询原操作", Rejected: false}
	}
	task, result := gateway.SubmitFal3D(ctx, client, falPrefix, key, modelPath, body)
	if specializedID.MatchString(task.ID) {
		if err := relay.PinAsyncTask(ctx, cfg, route, task.ID, task.StatusURL); err != nil {
			logging.From(ctx).ErrorContext(ctx, "generate.specialized_receipt_write_failed", "task_id", task.ID)
			markFal3DUnknown(ctx, cfg, route)
		}
	} else if status := task.UpstreamStatus; status >= 400 && status < 500 && status != http.StatusRequestTimeout {
		settleRelayRoute(ctx, cfg, route, false, result, 1, 0, "Fal 3D 拒绝提交")
	} else {
		markFal3DUnknown(ctx, cfg, route)
	}
	binding := fal3DBinding(httpx.WorkspaceIn(ctx), header.Get("x-idempotency-key"), falPrefix, key, route.Mode)
	return task, binding, nil
}

func queryFal3D(cfg config.Config, w http.ResponseWriter, r *http.Request, client *http.Client, task, mode string, receiptBody map[string]any) {
	pinnedRoute, falPrefix, key, ok := fal3DPollRoute(cfg, r, task, receiptBody)
	if !ok {
		httpx.WriteJSON(w, http.StatusConflict, pollRouteUnavailable())
		return
	}
	observation, failure := gateway.PollFal3D(r.Context(), client, falPrefix, key, task, mode, receiptBody)
	if observation.Unknown {
		markFal3DUnknown(r.Context(), cfg, pinnedRoute)
	}
	if failure != nil {
		specializedError(w, failure.Status, failure.Message, failure.Rejected)
		return
	}
	if observation.State == "done" || observation.State == "failed" {
		settleRelayRoute(r.Context(), cfg, pinnedRoute, observation.State == "done", observation.Data, 1, 0, observation.Reason)
	}
	httpx.WriteJSON(w, http.StatusOK, observation.Result)
}
