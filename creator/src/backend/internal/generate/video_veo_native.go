package generate

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/common/str"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/system"
)

func isVeoPermanentResultError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return errors.Is(err, gateway.ErrVeoInvalidMP4) || strings.Contains(msg, "格式无效") ||
		strings.Contains(msg, "超过 128 MB 保存上限") ||
		strings.Contains(msg, "编码无效") ||
		strings.Contains(msg, "地址无效") ||
		strings.Contains(msg, "不能重定向") ||
		strings.Contains(msg, "存储读取权限")
}

type veoExtensionPlan struct {
	Version int               `json:"version"`
	Source  system.VideoProbe `json:"source"`
}

func veoExtensionDir(cfg config.Config, workspace, recordID string) string {
	root := cfg.DataDir()
	if root == "" {
		root = filepath.Join(cfg.Root, ".local")
	}
	return filepath.Join(root, "submission-receipts", "video-extension", videoDiagnosticDigest([]byte(workspace+"\x00"+recordID)))
}

// Persist the original clip before the paid submission so polling can resume after a restart.
func prepareVeoExtension(ctx context.Context, cfg config.Config, workspace, recordID string, input map[string]json.RawMessage, a *gateway.VideoRequest) error {
	binary, ok := system.FFmpegBinary(cfg.Root)
	if !ok {
		return errors.New("视频延长需要可用的 FFmpeg，请修复本机视频环境后重试")
	}
	refs := gateway.RawStringList(input["videos"])
	if len(refs) != 1 {
		return errors.New("视频延长需要一段视频")
	}
	body, err := readVeoMedia(ctx, cfg, refs[0], workspace, veoVideoLimit)
	if err != nil {
		return err
	}
	dir := veoExtensionDir(cfg, workspace, recordID)
	source := filepath.Join(dir, "source.mp4")
	if err = writeVeoFile(source, body); err != nil {
		return errors.New("延长原片保存失败，尚未提交生成")
	}
	probe, err := system.ProbeVideo(cfg.Root, source)
	if err != nil {
		return err
	}
	if probe.Duration < 1 || probe.Duration > 30.1 || probe.Width <= 0 || probe.Height <= 0 {
		return errors.New("Veo 延长原片需要 1–30 秒的有效视频")
	}
	ratio := float64(probe.Width) / float64(probe.Height)
	target := 16.0 / 9
	if a.Ratio == "9:16" {
		target = 9.0 / 16
	}
	if math.Abs(ratio-target) > 0.04 {
		return errors.New("延长比例需要与原视频一致，请选择 16:9 或 9:16")
	}
	frame := filepath.Join(dir, "last.png")
	frameCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(frameCtx, binary, "-nostdin", "-v", "error", "-y", "-sseof", "-1", "-i", source, "-an", "-vf", "reverse,scale='min(1920,iw)':'min(1920,ih)':force_original_aspect_ratio=decrease", "-frames:v", "1", frame)
	if err = cmd.Run(); err != nil {
		return errors.New("无法提取原视频末帧，尚未提交生成")
	}
	image, err := os.ReadFile(frame)
	if err != nil {
		return err
	}
	plan, _ := json.Marshal(veoExtensionPlan{Version: 1, Source: probe})
	if err = writeVeoFile(filepath.Join(dir, "plan.json"), plan); err != nil {
		return err
	}
	a.Duration = 8
	audio, set := gateway.RawBoolPresent(input, "audio")
	a.Payload = gateway.VeoOfficialPayload(a.ModelID, gateway.RawString(input, "prompt"), "first_frame", a.Ratio, a.Resolution, 8, []string{"data:image/png;base64," + base64.StdEncoding.EncodeToString(image)}, nil, audio, set, gateway.RawBool(input, "watermark"))
	return nil
}

func finalizeVeoExtensionInput(ctx context.Context, cfg config.Config, input MediaInput, parsed gateway.MediaPollResult) gateway.MediaPollResult {
	scope := input.taskScope(ctx, "video")
	if parsed.Status != "SUCCESS" || scope.recordID == "" {
		return parsed
	}
	dir := veoExtensionDir(cfg, scope.workspace, scope.recordID)
	raw, err := os.ReadFile(filepath.Join(dir, "plan.json"))
	if os.IsNotExist(err) {
		diagnostic := readVideoSubmissionDiagnostics(cfg, scope.workspace, scope.recordID)
		if diagnostic != nil && diagnostic.ExtensionStrategy == "frame-continuation" {
			return gateway.MediaPollResult{Status: "IN_PROGRESS", Progress: "95%", Reason: "延长原片记录缺失，请恢复原片记录后继续拼接，无需重新生成"}
		}
		return parsed
	}
	if err != nil {
		return gateway.MediaPollResult{Status: "IN_PROGRESS", Progress: "95%", Reason: "延长续段已生成，等待读取原片记录"}
	}
	var plan veoExtensionPlan
	if json.Unmarshal(raw, &plan) != nil || plan.Version != 1 {
		// 损坏的延长计划无法自愈，转为终态失败并清理临时目录，避免前端死循环轮询和磁盘泄漏。
		_ = os.RemoveAll(dir)
		return gateway.MediaPollResult{Status: "FAILURE", Progress: "0%", Reason: "延长原片记录已损坏，无法完成自动拼接"}
	}
	joined := queueVeoJoin(ctx, cfg, scope.workspace, scope.recordID, parsed.Result, plan)
	if joined.Status == "SUCCESS" || joined.Status == "FAILURE" {
		// 拼接进入终态后异步进程已退出，可安全清理 source.mp4 等延长缓存。
		_ = os.RemoveAll(dir)
	}
	return joined
}

func pollVeoNativeResultInput(ctx context.Context, cfg config.Config, input MediaInput, base, key, model, taskID string) (int, map[string]any) {
	upstream, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	data, invalid, problem := gateway.FetchVeoOperation(upstream, base, key, model, taskID)
	if invalid {
		return http.StatusBadRequest, map[string]any{"success": false, "error": problem}
	}
	if problem != "" {
		return probeMissResultInput(ctx, cfg, input, "video", taskID, "视频任务失败", problem)
	}
	parsed := gateway.MediaPollResult{Status: "IN_PROGRESS", Progress: "30%"}
	if done, _ := data["done"].(bool); done {
		scope := input.taskScope(ctx, "video")
		storageID := scope.recordID
		if storageID == "" {
			storageID = taskID
		}
		observed, err := readVeoNativeResult(upstream, cfg, scope.workspace, storageID, key, data)
		parsed = observed
		if err != nil {
			if !isVeoPermanentResultError(err) {
				return http.StatusOK, map[string]any{"success": true, "taskId": taskID, "status": "IN_PROGRESS", "progress": "95%", "failReason": str.RedactCredential(err.Error(), key)}

			}
			parsed = gateway.MediaPollResult{Status: "FAILURE", Progress: "0%", Reason: err.Error()}
		}
	}
	if parsed.Status == "FAILURE" {
		if recordID := input.taskScope(ctx, "video").recordID; recordID != "" {
			_ = os.RemoveAll(veoExtensionDir(cfg, httpx.WorkspaceIn(ctx), recordID))
		}
	}
	return http.StatusOK, polledTaskBody(ctx, cfg, input.taskScope(ctx, "video"), taskID, parsed, data, key)
}

func readVeoNativeResult(ctx context.Context, cfg config.Config, workspace, taskID, key string, data map[string]any) (gateway.MediaPollResult, error) {
	parsed, body, err := gateway.DecodeVeoResult(ctx, key, data)
	if err != nil || parsed.Status == "FAILURE" {
		return parsed, err
	}
	path, stored, err := veoResultLocation(cfg, workspace, taskID)
	if err != nil {
		return gateway.MediaPollResult{}, err
	}
	if err := writeVeoFile(path, body); err != nil {
		return gateway.MediaPollResult{}, errors.New("Veo 成片保存失败，原操作仍可继续查询，无需重新生成")
	}
	return gateway.MediaPollResult{Status: "SUCCESS", Progress: "100%", Result: stored}, nil
}
