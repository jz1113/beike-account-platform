package generate

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/httpx"
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/platform/storage"
	"beike.local/cloud/src/backend/internal/system"
)

// VideoSilent derives a 15s silent delivery from an owned, completed H3 task.
// It never submits media to a model or overwrites the provider's original result.
func VideoSilent(cfg config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fail := func(code int, message string) {
			httpx.WriteJSON(w, code, map[string]any{"success": false, "error": message})
		}
		var body struct {
			TaskID   string `json:"taskId"`
			RecordID string `json:"recordId"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&body) != nil || decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(body.TaskID) == "" {
			fail(400, "请提供已完成的H3任务编号")
			return
		}
		status, result := silentVideoDelivery(r.Context(), cfg, httpx.WorkspaceFrom(r), strings.TrimSpace(body.RecordID), strings.TrimSpace(body.TaskID))
		httpx.WriteJSON(w, status, result)
	}
}

func silentVideoDelivery(parent context.Context, cfg config.Config, workspace, recordID, taskID string) (int, map[string]any) {
	fail := func(code int, message string) (int, map[string]any) {
		return code, map[string]any{"success": false, "error": message}
	}
	store, err := openGenerationStore(cfg)
	if err != nil {
		return fail(503, "无法读取视频任务")
	}
	defer store.close()
	owned, recordID, _, err := store.taskOwnership(parent, taskScope{workspace: workspace, media: "video", recordID: recordID}, taskID)
	if err != nil {
		return fail(503, "无法核对原视频任务记录")
	}
	if owned > 1 {
		return fail(409, "同号视频存在多个记录，请使用原任务记录编号")
	}
	if owned == 0 {
		return fail(404, "未找到当前工作区已完成的H3视频")
	}
	source, err := store.completedH3Video(parent, workspace, recordID, taskID)
	if err != nil || source == "" {
		return fail(404, "未找到当前工作区已完成的H3视频")
	}
	binary, ok := system.FFmpegBinary(cfg.Root)
	if !ok {
		return fail(503, "FFmpeg未就绪，模型原片已保留；修复视频环境后可重新处理，无需重新生成")
	}
	rel := storage.WorkspaceKey("azhuo/generated/videos/w3-silent/"+videoDiagnosticDigest([]byte(recordID+"\x00"+source+"\x00v1"))+".mp4", workspace)
	output := storage.SafeWithin(veoStorageRoot(cfg), rel)
	if output == "" {
		return fail(500, "成片保存位置无效")
	}
	delivery := map[string]any{"success": true, "url": "/storage/" + rel, "durationSec": 15, "hasAudio": false}
	if probe, err := system.ProbeLocalVideo(parent, cfg.Root, output); err == nil && validSilentDelivery(probe) {
		return 200, delivery
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	data, err := readSilentSource(ctx, cfg, source, workspace)
	if err != nil {
		return fail(502, "模型视频读取失败，原任务已保留，请稍后重新处理，无需重新生成")
	}
	dir, err := os.MkdirTemp("", "beike-w3-silent-*")
	if err != nil {
		return fail(500, "无法准备成片临时目录")
	}
	defer os.RemoveAll(dir)
	input, temporary := filepath.Join(dir, "input.mp4"), filepath.Join(dir, "output.mp4")
	if os.WriteFile(input, data, 0600) != nil {
		return fail(500, "模型视频保存失败")
	}
	probe, err := system.ProbeLocalVideo(ctx, cfg.Root, input)
	if err != nil || probe.Duration < 15 || probe.Duration > 16 || min(probe.Width, probe.Height) != 768 {
		return fail(422, "模型返回视频不满足15秒768P要求，原任务已保留")
	}
	cmd := exec.CommandContext(ctx, binary, "-nostdin", "-v", "error", "-y", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov,matroska,webm", "-i", input,
		"-map", "0:v:0", "-an", "-t", "15", "-r", "24", "-frames:v", "360", "-c:v", "libx264", "-preset", "veryfast", "-crf", "18", "-pix_fmt", "yuv420p", "-movflags", "+faststart", temporary)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if cmd.Run() != nil {
		return fail(500, "去音轨处理失败，模型原片已保留")
	}
	finished, err := system.ProbeLocalVideo(ctx, cfg.Root, temporary)
	if err != nil || !validSilentDelivery(finished) {
		return fail(500, "成片时长、分辨率或音轨校验失败，模型原片已保留")
	}
	data, err = os.ReadFile(temporary)
	if err != nil || writeVeoFile(output, data) != nil {
		return fail(500, "无声成片保存失败，模型原片已保留")
	}
	return 200, delivery
}

func validSilentDelivery(probe system.VideoProbe) bool {
	return !probe.HasAudio && math.Abs(probe.Duration-15) < 0.001 && min(probe.Width, probe.Height) == 768
}

func readSilentSource(ctx context.Context, cfg config.Config, source, workspace string) ([]byte, error) {
	if strings.HasPrefix(source, "/storage/") {
		return readVeoMedia(ctx, cfg, source, workspace, veoVideoLimit)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := network.SafeClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Range") != "" {
		return nil, errors.New("incomplete video")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, veoVideoLimit+1))
	if err != nil || len(data) == 0 || len(data) > veoVideoLimit {
		return nil, errors.New("invalid video size")
	}
	return data, nil
}
