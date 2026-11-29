package depth

import (
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/platform/storage"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/system"
)

type depthRuntime struct {
	Progress  string
	Stage     string
	Meta      depthMeta
	UpdatedAt time.Time
}

const maxDepthVideoQueueSize = 16
const depthRuntimeRetainTTL = 10 * time.Minute

type depthVideoJob struct {
	ctx        context.Context
	cfg        config.Config
	workspace  string
	recordID   string
	spoolPath  string
	data       []byte
	dataURL    string
	videoURL   string
	style      string
	quality    string
	resolution string
}

var (
	depthVideoMu       sync.Mutex
	depthVideoQueue    []depthVideoJob
	depthVideoRunning  bool
	depthVideoShutdown bool
	depthVideoCurrent  chan struct{}
	depthVideoCancel   context.CancelFunc
	depthVideoState    sync.Map
)

func acceptDepthVideoResult(ctx context.Context, cfg config.Config, data []byte, dataURL, videoURL, style, quality, resolution, operation, projectID string) (int, map[string]any) {
	if resolution != "" && resolution != "480p" && resolution != "720p" {
		return http.StatusBadRequest, map[string]any{"success": false, "submissionRejected": true, "error": "深度视频分辨率须为 480p 或 720p"}

	}
	style = resolveDepthStyle(style, "")
	quality = resolveDepthQuality(quality)
	fingerprint := depthFingerprint("depth-video", depthInputDigest(append(append([]byte{}, data...), []byte(dataURL+videoURL)...)), style, quality)
	if resolution != "" {
		fingerprint = depthFingerprint(fingerprint, resolution)
	}
	status, body := guardDepth(ctx, cfg, httpx.WorkspaceIn(ctx), "depth-video", operation, fingerprint, func() (int, map[string]any) {
		depthVideoMu.Lock()
		full := len(depthVideoQueue) >= maxDepthVideoQueueSize
		depthVideoMu.Unlock()
		if full {
			return http.StatusTooManyRequests, map[string]any{"success": false, "submissionRejected": true, "error": "深度动作捕捉队列已满，请稍后再试"}
		}
		recordID, err := createDepthVideoRecord(ctx, cfg, httpx.WorkspaceIn(ctx), quality, projectID)
		if err != nil {
			return http.StatusInternalServerError, map[string]any{"success": false, "submissionRejected": true, "error": "深度动作捕捉任务提交失败"}
		}
		var spoolPath string
		if len(data) > 0 {
			tmp, err := os.CreateTemp("", "depth-video-spool-*.mp4")
			if err != nil {
				return http.StatusInternalServerError, map[string]any{"success": false, "submissionRejected": true, "error": "深度动作捕捉任务提交失败"}
			}
			spoolPath = tmp.Name()
			_, writeErr := tmp.Write(data)
			closeErr := tmp.Close()
			if writeErr != nil || closeErr != nil {
				_ = os.Remove(spoolPath)
				return http.StatusInternalServerError, map[string]any{"success": false, "submissionRejected": true, "error": "深度动作捕捉任务提交失败"}
			}
		}
		enqueueDepthVideo(depthVideoJob{ctx: context.WithoutCancel(ctx), cfg: cfg, workspace: httpx.WorkspaceIn(ctx), recordID: recordID, spoolPath: spoolPath, dataURL: dataURL, videoURL: videoURL, style: style, quality: quality, resolution: resolution})
		return http.StatusOK, map[string]any{"success": true, "taskId": recordID, "recordId": recordID, "status": "IN_PROGRESS", "style": style, "quality": quality}
	})
	return status, body
}

func enqueueDepthVideo(job depthVideoJob) {
	depthVideoMu.Lock()
	defer depthVideoMu.Unlock()
	if depthVideoShutdown {
		if job.spoolPath != "" {
			_ = os.Remove(job.spoolPath)
		}
		return
	}
	setDepthRuntime(job.recordID, "queued", "5%", depthMeta{})
	depthVideoQueue = append(depthVideoQueue, job)
	if !depthVideoRunning {
		depthVideoRunning = true
		go processDepthVideoQueue()
	}
}

func processDepthVideoQueue() {
	for {
		depthVideoMu.Lock()
		if depthVideoShutdown || len(depthVideoQueue) == 0 {
			depthVideoRunning = false
			depthVideoMu.Unlock()
			return
		}
		job := depthVideoQueue[0]
		depthVideoQueue = depthVideoQueue[1:]
		done := make(chan struct{})
		parent, cancel := context.WithCancel(job.ctx)
		job.ctx = parent
		depthVideoCurrent, depthVideoCancel = done, cancel
		depthVideoMu.Unlock()
		runDepthVideoJob(job)
		cancel()
		close(done)
		depthVideoMu.Lock()
		depthVideoCurrent, depthVideoCancel = nil, nil
		depthVideoMu.Unlock()
	}
}

func DrainDepthVideo(timeout time.Duration) {
	depthVideoMu.Lock()
	depthVideoShutdown = true
	queued := depthVideoQueue
	depthVideoQueue = nil
	current, cancel := depthVideoCurrent, depthVideoCancel
	depthVideoMu.Unlock()
	for _, job := range queued {
		if job.spoolPath != "" {
			_ = os.Remove(job.spoolPath)
		}
	}
	if current == nil {
		return
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-current:
	case <-timer.C:
		cancel()
	}
}

func runDepthVideoJob(job depthVideoJob) {
	if job.spoolPath != "" {
		defer os.Remove(job.spoolPath)
	}
	work, err := os.MkdirTemp("", "depth-video-")
	if err != nil {
		failDepthVideo(job, "深度动作捕捉任务提交失败")
		return
	}
	defer os.RemoveAll(work)
	setDepthRuntime(job.recordID, "probing", "8%", depthMeta{})
	input, err := writeDepthVideoInput(work, job)
	if err != nil {
		failDepthVideo(job, err.Error())
		return
	}
	probe, err := system.ProbeVideo(job.cfg.Root, input)
	if err != nil {
		failDepthVideo(job, err.Error())
		return
	}
	if probe.Duration > 30 {
		failDepthVideo(job, "视频时长超过 30s 限制")
		return
	}
	profile := depthQualityProfile(job.quality)
	frames := filepath.Join(work, "frames")
	depthDir := filepath.Join(work, "depth")
	output := filepath.Join(work, "output.mp4")
	setDepthRuntime(job.recordID, "extracting", "15%", depthMeta{})
	count, fps, err := extractDepthFrames(job.ctx, job.cfg.Root, input, frames, profile.maxWidthPx, job.resolution, probe.FPS)
	if err != nil {
		failDepthVideo(job, err.Error())
		return
	}
	setDepthRuntime(job.recordID, "inferring", "25%", depthMeta{})
	var meta depthMeta
	parsed, err := runDepthPython(job.ctx, job.cfg, "frames", job.style, job.quality, map[string]string{"frames": frames, "depth": depthDir}, func(frame, total int) {
		setDepthRuntime(job.recordID, "inferring", formatDepthProgress(frame, total), meta)
	}, func(next depthMeta) {
		meta = next
		setDepthRuntime(job.recordID, "inferring", "25%", next)
	})
	if err != nil {
		failDepthVideo(job, err.Error())
		return
	}
	if parsed.ModelID != "" {
		meta = parsed
	}
	if countPNG(depthDir) != count {
		failDepthVideo(job, "深度帧数量不匹配")
		return
	}
	setDepthRuntime(job.recordID, "encoding", "92%", meta)
	if err := encodeDepthFrames(job.ctx, job.cfg.Root, depthDir, output, fps, profile.videoCrf, profile.preset); err != nil {
		failDepthVideo(job, err.Error())
		return
	}
	setDepthRuntime(job.recordID, "uploading", "96%", meta)
	encoded, err := os.ReadFile(output)
	if err != nil {
		failDepthVideo(job, "深度视频生成失败：无输出文件")
		return
	}
	resultURL, err := persistDepthBytes(job.cfg, job.workspace, "video/mp4", encoded, "depth_"+job.recordID+".mp4")
	if err != nil {
		failDepthVideo(job, "深度视频生成失败")
		return
	}
	if !markDepthVideo(job, "SUCCESS", resultURL, "") {
		return
	}
	setDepthRuntime(job.recordID, "done", "100%", meta)
}

func writeDepthVideoInput(work string, job depthVideoJob) (string, error) {
	target := filepath.Join(work, "input.mp4")
	if job.spoolPath != "" {
		raw, err := os.ReadFile(job.spoolPath)
		if err != nil {
			return "", errors.New("深度原片读取失败")
		}
		return target, os.WriteFile(target, raw, 0o600)
	}
	if len(job.data) > 0 {
		return target, os.WriteFile(target, job.data, 0o600)
	}
	if strings.HasPrefix(job.dataURL, "data:") {
		comma := strings.Index(job.dataURL, ",")
		if comma < 0 {
			return "", errors.New("无效的视频 data URL")
		}
		raw, err := base64.StdEncoding.DecodeString(job.dataURL[comma+1:])
		if err != nil {
			return "", errors.New("无效的视频 data URL")
		}
		if len(raw) > depthVideoFileBytes {
			return "", errors.New("视频过大，请控制在 35MB 以内")
		}
		return target, os.WriteFile(target, raw, 0o600)
	}
	if strings.HasPrefix(job.videoURL, "/storage/") {
		rel := strings.TrimPrefix(job.videoURL, "/storage/")
		if !storage.WorkspaceRel(rel, job.workspace, false) {
			return "", errors.New("深度动作原片不属于当前工作区")
		}
		f, err := os.Open(storage.StoredFileAt(job.cfg.StorageRoot(), rel))
		if err != nil {
			return "", errors.New("深度动作原片已失效")
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, int64(depthVideoFileBytes)+1))
		if err != nil || len(raw) == 0 || len(raw) > depthVideoFileBytes {
			return "", errors.New("深度原片不可读或超过 35 MB")
		}
		return target, os.WriteFile(target, raw, 0600)
	}
	if job.videoURL != "" {
		ctx, cancel := context.WithTimeout(job.ctx, 60*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, job.videoURL, nil)
		if err != nil {
			return "", errors.New("下载视频失败")
		}
		resp, err := network.SafeClient().Do(req)
		if err != nil {
			return "", errors.New("下载视频失败")
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", errors.New("下载视频失败 (HTTP " + strconv.Itoa(resp.StatusCode) + ")")
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, int64(depthVideoFileBytes)+1))
		if err != nil {
			return "", errors.New("下载视频失败")
		}
		if len(body) > depthVideoFileBytes {
			return "", errors.New("视频过大，请控制在 35MB 以内")
		}
		return target, os.WriteFile(target, body, 0o600)
	}
	return "", errors.New("缺少视频输入")
}

func failDepthVideo(job depthVideoJob, message string) {
	markDepthVideo(job, "FAILURE", "", message)
	setDepthRuntime(job.recordID, "failed", "0%", depthMeta{})
}

func markDepthVideo(job depthVideoJob, status, resultURL, reason string) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(job.ctx), job.cfg.Budget("BEIKE_MEDIA_JOB_FINALIZE_TIMEOUT"))
	defer cancel()
	logger := logging.From(ctx).With("task_id", job.recordID, "status", status)
	store, err := openDepthVideoStore(job.cfg)
	if err != nil {
		logger.ErrorContext(ctx, "depth.video_terminal_write_failed")
		return false
	}
	defer store.close()
	err = store.update(ctx, job.recordID, status, resultURL, reason)
	if err != nil {
		logger.ErrorContext(ctx, "depth.video_terminal_write_failed")
	}
	return err == nil
}

func setDepthRuntime(id, stage, progress string, meta depthMeta) {
	now := time.Now()
	prev, _ := depthVideoState.Load(id)
	if meta.ModelID == "" {
		if old, ok := prev.(depthRuntime); ok {
			meta = old.Meta
		}
	}
	depthVideoState.Store(id, depthRuntime{Progress: progress, Stage: stage, Meta: meta, UpdatedAt: now})
	if stage == "done" || stage == "failed" {
		depthVideoState.Range(func(key, value any) bool {
			if item, ok := value.(depthRuntime); ok && (item.Stage == "done" || item.Stage == "failed") && now.Sub(item.UpdatedAt) > depthRuntimeRetainTTL {
				depthVideoState.Delete(key)
			}
			return true
		})
	}
}
