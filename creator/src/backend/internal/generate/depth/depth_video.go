package depth

import (
	"context"

	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/generate"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/system"
)

func DepthVideoResult(ctx context.Context, cfg config.Config, input generate.MediaInput) (int, map[string]any) {
	if input.Poll {
		return depthVideoPollResult(ctx, cfg, input)

	}
	if !system.FFmpegReady(cfg.Root) {
		return http.StatusServiceUnavailable, map[string]any{
			"success": false, "submissionRejected": true,
			"error": "深度动作捕捉服务未就绪：请重启 API 服务（npm run dev:api）或执行 npm run setup:depth-env",
		}

	}
	if !system.DepthModelReady(ctx, cfg) {
		return http.StatusServiceUnavailable, map[string]any{
			"success": false, "submissionRejected": true,
			"error": "深度模型未就绪，请在终端执行：" + depthSetupCommand,
		}

	}
	return depthVideoSubmitResult(ctx, cfg, input)
}

func persistDepthBytes(cfg config.Config, workspace, contentType string, data []byte, filename string) (string, error) {
	ext := "png"
	folder := "generated/images"
	if strings.Contains(contentType, "mp4") || strings.Contains(contentType, "video") {
		ext = "mp4"
		folder = "generated/videos"
	}
	if filename == "" {
		filename = "depth_" + time.Now().UTC().Format("20060102150405") + "." + ext
	}
	relative := workspace + "/azhuo/" + folder + "/" + time.Now().UTC().Format("200601") + "/" + filename
	root := depthStorageRoot(cfg)
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return "", err
	}
	return "/storage/" + relative, nil
}

func depthStorageRoot(cfg config.Config) string {
	return cfg.StorageRoot()
}

func depthTaskID() string {
	var buf [4]byte
	_, _ = rand.Read(buf[:])
	return "depth_" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "_" + hex.EncodeToString(buf[:])
}

const depthVideoFileBytes = 35 * 1024 * 1024

var depthVideoName = regexp.MustCompile(`(?i)\.(mp4|webm|mov|m4v)$`)

func depthVideoFormResult(ctx context.Context, cfg config.Config, input generate.MediaInput) (int, map[string]any) {
	if headerInt(input.Header.Get("Content-Length")) > depthVideoMaxBytes {
		return depthVideoTooLargeResult()

	}
	body, err := io.ReadAll(io.LimitReader(input.Body, depthVideoMaxBytes+1))
	if err != nil || int64(len(body)) > depthVideoMaxBytes {
		return depthVideoTooLargeResult()

	}
	file, ok := readDepthVideoFile(input.Header.Get("Content-Type"), body)
	if !ok {
		return http.StatusBadRequest, map[string]any{
			"success": false,
			"error":   "视频上传解析失败，请检查视频文件完整性或控制视频大小",
		}

	}
	if file == nil || !file.isFile {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "缺少视频文件 video"}

	}
	if !strings.HasPrefix(file.mediaType, "video/") && !depthVideoName.MatchString(file.name) {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "请上传 MP4 / WebM / MOV 视频文件"}

	}
	if file.size > depthVideoFileBytes {
		return depthVideoTooLargeResult()

	}
	operation := strings.TrimSpace(input.Header.Get("x-idempotency-key"))
	if operation == "" {
		operation = strings.TrimSpace(file.fields["clientTaskId"])
	}
	return acceptDepthVideoResult(ctx, cfg, file.data, "", "", file.fields["style"], file.fields["quality"], file.fields["resolution"], operation, file.fields["canvasProjectId"])
}

type depthVideoFile struct {
	name      string
	mediaType string
	size      int
	isFile    bool
	data      []byte
	fields    map[string]string
}

func readDepthVideoFile(contentType string, body []byte) (*depthVideoFile, bool) {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil || params["boundary"] == "" {
		return nil, false
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	fields := map[string]string{}
	var found *depthVideoFile
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			if found != nil {
				found.fields = fields
			}
			return found, true
		}
		if err != nil {
			return nil, false
		}
		data, err := io.ReadAll(part)
		_ = part.Close()
		if err != nil {
			return nil, false
		}
		if part.FileName() == "" {
			if _, seen := fields[part.FormName()]; !seen {
				fields[part.FormName()] = string(data)
			}
			continue
		}
		if found != nil || part.FormName() != "video" {
			continue
		}
		mediaType, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		found = &depthVideoFile{
			name: part.FileName(), mediaType: mediaType, size: len(data), isFile: true, data: data, fields: fields,
		}
	}
}

func depthVideoTooLargeResult() (int, map[string]any) {
	return http.StatusBadRequest, map[string]any{
		"success": false,
		"error":   "视频过大，请控制在 35MB 以内",
	}
}

func depthVideoPollResult(ctx context.Context, cfg config.Config, input generate.MediaInput) (int, map[string]any) {
	query := input.Query
	if query.Get("taskId") == "" && query.Has("taskKey") {
		status, body := readDepthSubmissionFor(httpx.WorkspaceIn(ctx), cfg, input.Query, "depth-video")
		return status, body

	}
	taskID := query.Get("taskId")
	if taskID == "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": "缺少 taskId 参数"}

	}
	record, found, err := depthVideoRecord(ctx, cfg, httpx.WorkspaceIn(ctx), taskID)
	if err != nil {
		return http.StatusInternalServerError, map[string]any{"success": false, "error": "查询深度动作捕捉任务失败"}

	}
	if !found {
		return http.StatusNotFound, map[string]any{"success": false, "error": "任务不存在"}

	}
	runtime, hasRuntime := depthVideoState.Load(record.id)
	status := record.status
	if status == "" {
		status = "IN_PROGRESS"
	}
	failReason := record.failReason
	if !hasRuntime && status == "IN_PROGRESS" && time.Since(record.createdAt) > 45*time.Second {
		status = "FAILURE"
		failReason = "任务执行已超时或已中断"
		markDepthVideo(depthVideoJob{ctx: ctx, cfg: cfg, recordID: record.id}, "FAILURE", "", failReason)
	}
	progress := "10%"
	body := map[string]any{
		"success": true, "taskId": taskID, "status": status, "resultUrl": record.resultURL,
		"failReason": nil, "quality": record.quality,
	}
	if failReason != "" {
		body["failReason"] = failReason
	}
	if hasRuntime {
		state := runtime.(depthRuntime)
		progress = state.Progress
		body["stage"] = state.Stage
		if state.Meta.ModelID != "" {
			body["modelId"] = state.Meta.ModelID
			body["inferenceSizePx"] = state.Meta.InferenceSizePx
			body["device"] = state.Meta.Device
		}
		if state.Meta.Quality != "" {
			body["quality"] = state.Meta.Quality
		}
	} else if status == "SUCCESS" {
		progress = "100%"
	} else if status == "FAILURE" {
		progress = "0%"
	}
	body["progress"] = progress
	return http.StatusOK, body
}

const depthVideoMaxBytes = 35*1024*1024 + 2*1024*1024

func depthVideoSubmitResult(ctx context.Context, cfg config.Config, input generate.MediaInput) (int, map[string]any) {
	if strings.Contains(input.Header.Get("Content-Type"), "multipart/form-data") {
		return depthVideoFormResult(ctx, cfg, input)

	}
	body, err := io.ReadAll(io.LimitReader(input.Body, 48<<20))
	if err != nil || !json.Valid(body) {
		return http.StatusInternalServerError, map[string]any{
			"success": false, "submissionRejected": true, "error": "请求数据格式异常",
		}

	}
	if message := depthVideoJSONError(body); message != "" {
		return http.StatusBadRequest, map[string]any{"success": false, "error": message}

	}
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	operation := strings.TrimSpace(input.Header.Get("x-idempotency-key"))
	if operation == "" {
		operation, _ = payload["clientTaskId"].(string)
	}
	dataURL, _ := payload["videoDataUrl"].(string)
	videoURL, _ := payload["videoUrl"].(string)
	style, _ := payload["style"].(string)
	quality, _ := payload["quality"].(string)
	resolution, _ := payload["resolution"].(string)
	projectID, _ := payload["canvasProjectId"].(string)
	return acceptDepthVideoResult(ctx, cfg, nil, dataURL, videoURL, style, quality, resolution, strings.TrimSpace(operation), projectID)
}

func depthVideoJSONError(body []byte) string {
	var raw any
	if json.Unmarshal(body, &raw) != nil {
		return "请求参数无效"
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return "Expected object, received " + generate.ZodReceived(raw)
	}
	if message := optionalMinString(obj, "videoDataUrl"); message != "" {
		return message
	}
	if message := optionalMinString(obj, "videoUrl"); message != "" {
		return message
	}
	if message := generate.OptionalEnum(obj, "style", "'mocap' | 'turbo' | 'raw'", "mocap", "turbo", "raw"); message != "" {
		return message
	}
	if message := generate.OptionalEnum(obj, "colormap", "'gray' | 'turbo'", "gray", "turbo"); message != "" {
		return message
	}
	if message := generate.OptionalEnum(obj, "resolution", "'480p' | '720p'", "480p", "720p"); message != "" {
		return message
	}
	if message := generate.OptionalEnum(obj, "quality", "'fast' | 'standard' | 'high'", "fast", "standard", "high"); message != "" {
		return message
	}
	if !trimmedPresent(obj, "videoDataUrl") && !trimmedPresent(obj, "videoUrl") {
		return "请提供 videoDataUrl 或 videoUrl"
	}
	return ""
}

func optionalMinString(obj map[string]any, key string) string {
	value, ok := obj[key]
	if !ok {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return "Expected string, received " + generate.ZodReceived(value)
	}
	if text == "" {
		return "String must contain at least 1 character(s)"
	}
	return ""
}

func trimmedPresent(obj map[string]any, key string) bool {
	text, ok := obj[key].(string)
	return ok && strings.TrimSpace(text) != ""
}

func headerInt(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	end := 0
	for end < len(raw) && raw[end] >= '0' && raw[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	parsed, err := strconv.ParseInt(raw[:end], 10, 64)
	if err != nil {
		return 0
	}
	return parsed
}
func DepthVideo(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body := DepthVideoResult(r.Context(), cfg, generate.MediaInputFrom(r))
		httpx.WriteJSON(w, status, body)
	})
}
