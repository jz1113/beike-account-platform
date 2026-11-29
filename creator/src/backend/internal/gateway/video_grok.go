package gateway

import (
	"context"
	"encoding/base64"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func attachGrokVoiceReferences(body map[string]any, voiceIDs []string) {
	if len(voiceIDs) == 0 {
		return
	}
	voices := make([]map[string]string, 0, len(voiceIDs))
	for _, id := range voiceIDs {
		voices = append(voices, map[string]string{"voice_id": strings.ToLower(strings.TrimSpace(id))})
	}
	body["reference_audios"] = voices
}

func RouteGrokEndpoints(base, mode string) ([]string, []string) {
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	if !IsGrokVideoBase(base) && !strings.HasSuffix(strings.ToLower(root), "/xai") {
		root += "/xai"
	}
	return []string{root + "/v1/videos/" + GrokSubmitPath(mode)}, []string{root + "/v1/videos/{taskId}"}
}

func applyComflyGrok15sRoute(base, prompt string, a *VideoRequest) {
	if VideoCapabilityModelID(a.ModelID) != "grok-1.5-video-15s" || !IsComflyVideoBase(base) {
		return
	}
	a.Family = "comfly-grok-15s"
	a.Payload = map[string]any{
		"model": a.ModelID, "prompt": prompt, "seconds": "15",
		"aspect_ratio": a.Ratio, "resolution": strings.ToUpper(a.Resolution),
	}
	if len(a.Images) > 0 {
		a.Payload["images"] = a.Images
	}
	a.Endpoints = []string{"{base}/v1/videos"}
	a.Queries = []string{"{base}/v1/videos/{taskId}"}
}

func GrokOfficialModeError(base, model, mode string) string {
	if VideoModelFamily(model) != "grok-video" {
		return ""
	}
	if IsGrokUSVideoBase(base) {
		return "Grok 美国区域端点暂不提供视频接口，请使用官方全球地址 " + GrokOfficialBaseURL
	}
	if (IsGrokVideoBase(base) || IsComflyVideoBase(base)) && strings.Contains(strings.ToLower(model), "grok-imagine-video-1.5") && (mode == "edit" || mode == "extend") {
		return "Grok 1.5 官方接口暂不支持编辑或延长，请切换生成方式；这两种方式需使用 grok-imagine-video"
	}
	return ""
}

// Grok accepts inline images and MP4 videos. Resolve local storage references
// after the submission claim so retries keep their original input fingerprint.
func PrepareGrokMedia(ctx context.Context, body map[string]any, workspace string, production bool) error {
	imageIndex := 0
	prepareImage := func(node any) error {
		err := prepareGrokMediaNode(node, func(ref string) (string, error) {
			value, err := DashscopeImageRef(ctx, NormalizeImageRef(ref), imageIndex, workspace, production)
			if err == nil && value == "" {
				err = MediaPrepareError{Message: "Grok 参考图地址为空"}
			}
			return value, err
		})
		imageIndex++
		return err
	}
	for _, key := range []string{"image", "last_frame"} {
		if node, ok := body[key]; ok {
			if err := prepareImage(node); err != nil {
				return err
			}
		}
	}
	switch refs := body["reference_images"].(type) {
	case []map[string]string:
		for _, node := range refs {
			if err := prepareImage(node); err != nil {
				return err
			}
		}
	case []any:
		for _, node := range refs {
			if err := prepareImage(node); err != nil {
				return err
			}
		}
	}
	if refs, ok := body["images"].([]string); ok {
		for index, ref := range refs {
			node := map[string]string{"url": ref}
			if err := prepareImage(node); err != nil {
				return err
			}
			refs[index] = node["url"]
		}
	}
	if node, ok := body["video"]; ok {
		return prepareGrokMediaNode(node, func(ref string) (string, error) {
			return prepareGrokVideoReference(ctx, ref, workspace, production)
		})
	}
	return nil
}

func prepareGrokMediaNode(node any, resolve func(string) (string, error)) error {
	var ref, fileID string
	switch typed := node.(type) {
	case map[string]string:
		ref, fileID = typed["url"], typed["file_id"]
	case map[string]any:
		ref, _ = typed["url"].(string)
		fileID, _ = typed["file_id"].(string)
	default:
		return MediaPrepareError{Message: "Grok 参考素材格式不正确"}
	}
	if ref == "" && strings.TrimSpace(fileID) != "" {
		return nil
	}
	resolved, err := resolve(ref)
	if err != nil {
		return err
	}
	switch typed := node.(type) {
	case map[string]string:
		typed["url"] = resolved
	case map[string]any:
		typed["url"] = resolved
	}
	return nil
}

func prepareGrokVideoReference(ctx context.Context, ref, workspace string, production bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	ref = NormalizeImageRef(ref)
	if !strings.HasPrefix(ref, "/storage/") {
		if strings.HasPrefix(strings.ToLower(ref), "data:video/mp4;base64,") {
			return ref, nil
		}
		parsed, err := url.Parse(ref)
		if err == nil && parsed.Host != "" && parsed.User == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") {
			return ref, nil
		}
		return "", MediaPrepareError{Message: "Grok 参考视频需要公网 HTTP(S) 链接、MP4 数据或当前工作区 MP4 视频"}
	}
	path, err := WorkspaceReferencePath(ctx, ref, workspace, production)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ".mp4") {
		return "", MediaPrepareError{Message: "Grok 参考视频需要 MP4 格式，请先转换视频后重试"}
	}
	file, err := os.Open(path)
	if err != nil {
		return "", MediaPrepareError{Message: "本地参考视频不存在"}
	}
	defer file.Close()
	// Keep the existing application upload limit; this is not a provider quota.
	body, err := io.ReadAll(io.LimitReader(file, 32<<20+1))
	if err != nil || len(body) == 0 || len(body) > 32<<20 {
		return "", MediaPrepareError{Message: "参考视频为空或超过当前 32MB 上传上限"}
	}
	if len(body) < 12 || string(body[4:8]) != "ftyp" {
		return "", MediaPrepareError{Message: "Grok 参考视频不是有效的 MP4 文件"}
	}
	return "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(body), nil
}
