package generate

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/gateway"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/platform/submission"
)

const canvasSpecializedReceipt = "canvas-specialized"

var specializedID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

type specializedInput struct {
	Kind          string                    `json:"kind"`
	Target        string                    `json:"target"`
	Fields        []gateway.RunningHubField `json:"fields"`
	Prompt        string                    `json:"prompt"`
	Image         string                    `json:"image"`
	Images        []string                  `json:"images"`
	Model         string                    `json:"model"`
	Material      string                    `json:"material"`
	SourceFileURL string                    `json:"sourceFileUrl"`
	CustomBaseURL string                    `json:"customBaseUrl"`
	CustomAPIKey  string                    `json:"customApiKey"`
	Textured      bool                      `json:"textured"`
	Resolution    string                    `json:"resolution"`
	Detail        *int                      `json:"detail"`
}

func specializedReply(f *gateway.SpecializedFailure) (int, map[string]any) {
	return f.Status, map[string]any{"success": false, "error": f.Message, "submissionRejected": f.Rejected, "submissionUnknown": !f.Rejected}
}

func specializedError(w http.ResponseWriter, status int, message string, rejected bool) {
	code, body := specializedReply(&gateway.SpecializedFailure{Status: status, Message: message, Rejected: rejected})
	httpx.WriteJSON(w, code, body)
}

func CanvasSpecialized(cfg config.Config) http.Handler {
	client := network.SafeClient()
	client.Timeout = 70 * time.Second
	// Provider credentials are scoped to fixed hosts and are never sent on redirects.
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	return canvasSpecialized(cfg, client)
}

func startSpecialized(ctx context.Context, cfg config.Config, client *http.Client, header http.Header, input specializedInput) (int, map[string]any) {
	var task gateway.SpecializedSubmission
	var binding string
	var failure *gateway.SpecializedFailure
	switch input.Kind {
	case "rh-app", "rh-comfy":
		task, failure = gateway.SubmitRunningHub(ctx, client, strings.TrimSpace(cfg.Environment("RUNNINGHUB_API_KEY")), input.Kind, input.Target, input.Fields)
	case "jimeng-super-resolution":
		access, secret := jimengCredentials(cfg)
		task, failure = gateway.SubmitJimeng(ctx, client, access, secret, input.Image, input.Resolution, input.Detail)
	case "gen-3d":
		meshyKey := strings.TrimSpace(cfg.Environment("MESHY_API_KEY"))
		if strings.TrimSpace(input.Model) == "" && meshyKey != "" &&
			strings.TrimSpace(input.CustomAPIKey) == "" && strings.TrimSpace(header.Get("x-custom-api-key")) == "" {
			task, failure = gateway.SubmitMeshy(ctx, client, meshyKey, input.Image, input.Prompt, input.Textured)
		} else {
			task, binding, failure = submitFal3D(ctx, cfg, header, client, input)
		}
	default:
		failure = &gateway.SpecializedFailure{Status: 400, Message: "未知节点类型", Rejected: true}
	}
	if failure != nil {
		return specializedReply(failure)
	}
	if !specializedID.MatchString(task.ID) {
		code := task.UpstreamStatus
		rejected := code >= 400 && code < 500 && code != 408
		return specializedReply(&gateway.SpecializedFailure{Status: 502, Message: "服务未返回任务 ID，请在提供方任务记录核对", Rejected: rejected})
	}
	reply := map[string]any{"success": true, "kind": input.Kind, "mode": task.Mode, "taskId": task.ID}
	if binding != "" {
		reply[submission.PrivateRouteBinding] = binding
	}
	if task.StatusURL != "" {
		reply["statusUrl"] = task.StatusURL
	}
	if task.ResponseURL != "" {
		reply["responseUrl"] = task.ResponseURL
	}
	return 200, reply
}

func canvasSpecialized(cfg config.Config, client *http.Client) http.Handler {
	guarded := submission.GuardWithOptions(cfg.SQLiteFile(), canvasSpecializedReceipt,
		submission.GuardOptions{MaxBytes: 12 << 20, Timeout: 3 * time.Minute},
		func(ctx context.Context, request submission.GuardInput) (int, map[string]any) {
			var input specializedInput
			if json.Unmarshal(request.Raw, &input) != nil {
				return specializedReply(&gateway.SpecializedFailure{Status: 400, Message: "节点参数格式无效", Rejected: true})
			}
			return startSpecialized(ctx, cfg, client, request.Header, input)
		})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Query().Get("status") != "1" {
			guarded.ServeHTTP(w, r)
			return
		}
		operation := r.URL.Query().Get("operationKey")
		if !specializedID.MatchString(operation) {
			specializedError(w, 400, "缺少操作标识", true)
			return
		}
		receipt, err := submission.Read(r.Context(), cfg.SQLiteFile(), httpx.WorkspaceFrom(r), canvasSpecializedReceipt, operation)
		if err != nil || receipt.Body["success"] != true {
			guarded.ServeHTTP(w, r)
			return
		}
		task, kind, mode := gateway.FirstString(receipt.Body, "taskId"), gateway.FirstString(receipt.Body, "kind"), gateway.FirstString(receipt.Body, "mode")
		if !specializedID.MatchString(task) {
			specializedError(w, 502, "任务回执缺少任务标识", false)
			return
		}
		querySpecialized(cfg, w, r, client, task, kind, mode, receipt.Body)
	})
}

func querySpecialized(cfg config.Config, w http.ResponseWriter, r *http.Request, client *http.Client, task, kind, mode string, receiptBody map[string]any) {
	if kind == "jimeng-super-resolution" {
		queryJimeng(cfg, w, r, client, task)
		return
	}
	if kind == "gen-3d" && strings.HasPrefix(mode, "fal:") {
		queryFal3D(cfg, w, r, client, task, mode, receiptBody)
		return
	}
	key := strings.TrimSpace(cfg.Environment("RUNNINGHUB_API_KEY"))
	if kind == "gen-3d" {
		key = strings.TrimSpace(cfg.Environment("MESHY_API_KEY"))
	}
	result, failure := gateway.PollSpecialized(r.Context(), client, key, task, kind, mode)
	if failure != nil {
		specializedError(w, failure.Status, failure.Message, failure.Rejected)
		return
	}
	httpx.WriteJSON(w, 200, result)
}
