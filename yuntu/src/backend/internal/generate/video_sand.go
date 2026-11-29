package generate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/system"
)

// Local uploads happen after the stable generation claim. Replaying a receipt
// therefore reuses the original asset upload and generation.
func (f *videoSubmitFlow) prepareSandReferences(ctx context.Context) error {
	a := &f.adapted
	videos := gateway.RawStringList(f.payload["videos"])
	mode := gateway.ResolveVideoMode(f.model, gateway.VideoRefMode(f.payload), len(a.Images), len(videos))
	spec := gateway.SandVideoSettings(f.prompt, mode, a.Ratio, a.Resolution, a.Duration, append([]string(nil), a.Images...), videos, f.payload)
	if err := f.checkSandReferenceDurations(ctx, "视频", spec.Videos, sandLocalVideoDuration); err != nil {
		return err
	}
	if err := f.checkSandReferenceDurations(ctx, "音频", spec.Audios, system.ProbeAudioDuration); err != nil {
		return err
	}
	for _, group := range []struct {
		kind string
		refs []string
	}{{"image", spec.Images}, {"video", spec.Videos}, {"audio", spec.Audios}} {
		for index, ref := range group.refs {
			resolved, err := f.sandReference(ctx, group.kind, ref)
			if err != nil {
				return err
			}
			group.refs[index] = resolved
		}
	}
	a.Payload = spec.Payload()
	return nil
}

// Check both media budgets before the first upload. Public and Sand-managed
// references are checked upstream. Repeated local references count each time.
func (f *videoSubmitFlow) checkSandReferenceDurations(ctx context.Context, kind string, refs []string, probe func(context.Context, string, string) (float64, error)) error {
	var total float64
	for i, source := range refs {
		ref := gateway.LocalEditStorageReference(strings.TrimSpace(source))
		if gateway.ValidSandReference(ref) {
			continue
		}
		if !strings.HasPrefix(ref, "/storage/") {
			return errors.New("Sand AI 参考素材需要当前工作区文件、公开 HTTPS 链接或有效的 asset:// 标识")
		}
		path, err := gateway.WorkspaceReferencePath(ctx, ref, f.workspace, f.cfg.Production())
		if err != nil {
			return fmt.Errorf("无法读取当前工作区的参考%s %d", kind, i+1)
		}
		seconds, err := probe(ctx, f.cfg.Root, path)
		if err != nil {
			return fmt.Errorf("无法核对 Sand AI 参考%s %d 的时长：%w", kind, i+1, err)
		}
		if !(seconds >= 2 && seconds <= 30) {
			return fmt.Errorf("Sand AI 参考%s %d 的时长须为 2–30 秒，当前为 %g 秒", kind, i+1, seconds)
		}
		total += seconds
	}
	// FFprobe reports decimal seconds; allow only floating-point summation error.
	if total > 30+1e-9 {
		return fmt.Errorf("Sand AI 参考%s总时长不能超过 30 秒，当前为 %g 秒", kind, total)
	}
	return nil
}

func sandLocalVideoDuration(ctx context.Context, root, path string) (float64, error) {
	probe, err := system.ProbeLocalVideo(ctx, root, path)
	if probe.Duration > 0 {
		return probe.Duration, err
	}
	return probe.VideoDuration, err
}

func (f *videoSubmitFlow) sandReference(ctx context.Context, kind, source string) (string, error) {
	ref := gateway.LocalEditStorageReference(strings.TrimSpace(source))
	if gateway.ValidSandReference(ref) {
		return ref, nil
	}
	if kind == "image" && strings.HasPrefix(ref, "data:image/") {
		file, err := gateway.DecodeDataImage(ctx, ref)
		if err != nil {
			return "", err
		}
		return gateway.UploadSandAsset(ctx, f.route.BaseURL, f.route.APIKey, kind, file.Filename, bytes.NewReader(file.Data), int64(len(file.Data)))
	}
	if !strings.HasPrefix(ref, "/storage/") {
		return "", errors.New("Sand AI 参考素材需要当前工作区文件、公开 HTTPS 链接或有效的 asset:// 标识")
	}
	path, err := gateway.WorkspaceReferencePath(ctx, ref, f.workspace, f.cfg.Production())
	if err != nil {
		return "", errors.New("无法读取当前工作区的参考素材")
	}
	if kind == "audio" {
		body, ext, _, err := prepareLocalReferenceAudio(ctx, f.cfg.Root, path)
		if err != nil {
			return "", err
		}
		return gateway.UploadSandAsset(ctx, f.route.BaseURL, f.route.APIKey, kind, "reference."+ext, bytes.NewReader(body), int64(len(body)))
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errors.New("本地参考素材不存在")
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return "", errors.New("本地参考素材无法读取")
	}
	return gateway.UploadSandAsset(ctx, f.route.BaseURL, f.route.APIKey, kind, filepath.Base(path), file, stat.Size())
}

// Refresh only the download location on an already settled receipt. Never
// settle billing again or overwrite a local archival URL saved concurrently.
func refreshSandResult(ctx context.Context, cfg config.Config, scope taskScope, taskID string, body map[string]any, result string) (int, map[string]any) {
	oldURL, _ := body["resultUrl"].(string)
	if oldURL != result {
		store, err := openGenerationStore(cfg)
		if err == nil {
			defer store.close()
			err = store.replaceCompletedResultURL(ctx, scope, taskID, oldURL, result)
		}
		if err != nil {
			logging.From(ctx).WarnContext(ctx, "generate.sand_download_url_write_failed", "record_id", scope.recordID)
		}
		body["resultUrl"] = result
	}
	return http.StatusOK, body
}
