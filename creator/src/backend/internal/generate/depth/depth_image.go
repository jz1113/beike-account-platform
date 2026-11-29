package depth

import (
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/system"
	"bytes"
	"context"
	"errors"
	_ "image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const depthSetupCommand = "npm run setup:depth-model"

func DepthImage(cfg config.Config) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			status, body := readDepthSubmission(cfg, r, "depth-image")
			httpx.WriteJSON(w, status, body)
			return
		}
		if !system.DepthModelReady(r.Context(), cfg) {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{
				"success": false, "submissionRejected": true,
				"error": "深度模型未就绪，请在终端执行：" + depthSetupCommand,
			})
			return
		}
		if !strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请使用 multipart/form-data 上传图片"})
			return
		}
		depthImageForm(cfg, w, r)
	})
}

func extractDepthFrames(parent context.Context, root, input, outDir string, maxWidth int, resolution string, probedFPS float64) (int, float64, error) {
	ffmpeg, ok := system.FFmpegBinary(root)
	if !ok {
		return 0, 0, errors.New("FFmpeg 不可用")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return 0, 0, err
	}
	fps := probedFPS
	if fps <= 0 {
		if probe, err := system.ProbeVideo(root, input); err == nil {
			fps = probe.FPS
		}
	}
	if maxWidth <= 0 {
		maxWidth = 1280
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	filter := "scale='min(" + strconv.Itoa(maxWidth) + ",iw)':-2"
	if resolution != "" {
		shortSide := strings.TrimSuffix(resolution, "p")
		filter = "scale='if(gte(iw,ih),-2," + shortSide + ")':'if(gte(iw,ih)," + shortSide + ",-2)':flags=lanczos"
	}
	args := []string{"-y", "-i", input, "-t", "30", "-vf", filter, "-vsync", "0", filepath.Join(outDir, "%06d.png")}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	if err := cmd.Run(); err != nil {
		return 0, 0, errors.New("抽帧失败：未生成任何帧")
	}
	count := countPNG(outDir)
	if count == 0 {
		return 0, 0, errors.New("抽帧失败：未生成任何帧")
	}
	if fps <= 0 {
		fps = 24
	}
	if _, err := holdDepthTerminalBlackFrames(outDir, fps); err != nil {
		return 0, 0, errors.New("无法核对深度参考视频的片尾帧")
	}
	return count, fps, nil
}

func encodeDepthFrames(parent context.Context, root, framesDir, output string, fps float64, crf int, preset string) error {
	ffmpeg, ok := system.FFmpegBinary(root)
	if !ok {
		return errors.New("FFmpeg 不可用")
	}
	if countPNG(framesDir) == 0 {
		return errors.New("编码失败：深度帧目录为空")
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	if fps < 1 {
		fps = 1
	}
	if preset == "" {
		preset = "veryfast"
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg,
		"-y", "-framerate", strconv.FormatFloat(fps, 'f', -1, 64), "-i", filepath.Join(framesDir, "%06d.png"),
		"-c:v", "libx264", "-crf", strconv.Itoa(crf), "-preset", preset, "-pix_fmt", "yuv420p", "-movflags", "+faststart", output)
	if err := cmd.Run(); err != nil {
		return errors.New("深度视频编码失败")
	}
	return nil
}

func countPNG(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if strings.HasSuffix(strings.ToLower(entry.Name()), ".png") {
			count++
		}
	}
	return count
}

const depthImageFileBytes = 20 * 1024 * 1024

var depthImageName = regexp.MustCompile(`(?i)\.(jpe?g|png|webp|gif)$`)

func depthImageForm(cfg config.Config, w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, depthImageFileBytes+2*1024*1024+1))
	if err != nil || len(body) > depthImageFileBytes+2*1024*1024 {
		writeDepthImageTooLarge(w)
		return
	}
	file, fields, ok := readDepthImageFile(r.Header.Get("Content-Type"), body)
	if !ok {
		httpx.WriteJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false, "submissionRejected": true, "error": "深度图片生成失败",
		})
		return
	}
	if file == nil || !file.isFile {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "缺少图片文件 image"})
		return
	}
	if !strings.HasPrefix(file.mediaType, "image/") && !depthImageName.MatchString(file.name) {
		httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{"success": false, "error": "请上传 JPG / PNG / WebP 图片文件"})
		return
	}
	if file.size > depthImageFileBytes {
		writeDepthImageTooLarge(w)
		return
	}
	runDepthImage(cfg, w, r, file, fields)
}

type depthImageFile struct {
	name      string
	mediaType string
	size      int
	isFile    bool
	data      []byte
}

func readDepthImageFile(contentType string, body []byte) (*depthImageFile, map[string]string, bool) {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil || params["boundary"] == "" {
		return nil, nil, false
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	fields := map[string]string{}
	var found *depthImageFile
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return found, fields, true
		}
		if err != nil {
			return nil, nil, false
		}
		data, err := io.ReadAll(part)
		_ = part.Close()
		if err != nil {
			return nil, nil, false
		}
		if part.FileName() == "" {
			if _, seen := fields[part.FormName()]; !seen {
				fields[part.FormName()] = string(data)
			}
			continue
		}
		if found != nil || part.FormName() != "image" {
			continue
		}
		mediaType, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		found = &depthImageFile{
			name: part.FileName(), mediaType: mediaType, size: len(data), isFile: true, data: data,
		}
	}
}

func writeDepthImageTooLarge(w http.ResponseWriter) {
	httpx.WriteJSON(w, http.StatusBadRequest, map[string]any{
		"success": false, "error": "图片过大，请控制在 20MB 以内",
	})
}

func runDepthImage(cfg config.Config, w http.ResponseWriter, r *http.Request, file *depthImageFile, fields map[string]string) {
	style := resolveDepthStyle(fields["style"], fields["colormap"])
	quality := resolveDepthQuality(fields["quality"])
	operation := strings.TrimSpace(r.Header.Get("x-idempotency-key"))
	if operation == "" {
		operation = strings.TrimSpace(fields["clientTaskId"])
	}
	fingerprint := depthFingerprint("depth-image", depthInputDigest(file.data), style, quality)
	status, body := guardDepth(r.Context(), cfg, httpx.WorkspaceFrom(r), "depth-image", operation, fingerprint, func() (int, map[string]any) {
		return executeDepthImage(r.Context(), cfg, httpx.WorkspaceFrom(r), file.data, style, quality)
	})
	httpx.WriteJSON(w, status, body)
}

func executeDepthImage(ctx context.Context, cfg config.Config, workspace string, data []byte, style, quality string) (int, map[string]any) {
	work, err := os.MkdirTemp("", "depth-image-")
	if err != nil {
		return depthFail("深度图片生成失败")
	}
	defer os.RemoveAll(work)
	input := filepath.Join(work, "input.jpg")
	output := filepath.Join(work, "output.png")
	if err := os.WriteFile(input, data, 0o600); err != nil {
		return depthFail("深度图片生成失败")
	}
	meta, err := runDepthPython(ctx, cfg, "image", style, quality, map[string]string{"input": input, "output": output}, nil, nil)
	if err != nil {
		return depthFail(err.Error())
	}
	encoded, err := os.ReadFile(output)
	if err != nil {
		return depthFail("深度图片生成失败：无输出文件")
	}
	resultURL, err := persistDepthBytes(cfg, workspace, "image/png", encoded, "")
	if err != nil {
		return depthFail("深度图片生成失败")
	}
	body := map[string]any{"success": true, "resultUrl": resultURL, "style": style, "quality": quality}
	if meta.ModelID != "" {
		body["modelId"] = meta.ModelID
		body["inferenceSizePx"] = meta.InferenceSizePx
		body["device"] = meta.Device
	}
	return http.StatusOK, body
}

func depthFail(message string) (int, map[string]any) {
	return http.StatusInternalServerError, map[string]any{"success": false, "submissionRejected": true, "error": message}
}
