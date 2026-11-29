package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var veoResourcePath = regexp.MustCompile(`^(.*?/v1/projects/[\w.-]+/locations/[\w-]+/publishers/google)(?:/models(?:/[^/:]+(?::predictLongRunning|:fetchPredictOperation)?)?)?/?$`)
var veoOperationPath = regexp.MustCompile(`^projects/[\w.-]+/locations/[\w-]+/publishers/google/models/veo-3\.1-(?:fast-)?generate-001/operations/[\w-]+$`)

func VeoModel(model string) bool {
	return regexp.MustCompile(`(?i)^veo-?3\.1`).MatchString(VideoCapabilityModelID(model))
}

func VeoNativeBase(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	return IsVertexAIHost(u.Hostname()) || veoResourcePath.MatchString(u.Path)
}

func VeoNativeURL(base, model string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("Veo 官方渠道地址不正确")
	}
	match := veoResourcePath.FindStringSubmatch(u.Path)
	if len(match) < 2 {
		return "", errors.New("Veo 官方渠道需要包含项目和区域的 Base URL：…/v1/projects/项目ID/locations/区域/publishers/google")
	}
	id := "veo-3.1-generate-001"
	if strings.Contains(strings.ToLower(model), "fast") {
		id = "veo-3.1-fast-generate-001"
	}
	return u.Scheme + "://" + u.Host + match[1] + "/models/" + id, nil
}

func EncodeVeoOperation(name string) string {
	return "veo-op." + base64.RawURLEncoding.EncodeToString([]byte(name))
}

func DecodeVeoOperation(id, base, model string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(id, "veo-op."))
	if err != nil || !strings.HasPrefix(id, "veo-op.") || !veoOperationPath.Match(raw) {
		return "", errors.New("Veo 操作编号无效")
	}
	endpoint, err := VeoNativeURL(base, model)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(endpoint)
	start := strings.Index(u.Path, "/v1/projects/")
	prefix := strings.TrimPrefix(u.Path[start:], "/v1/") + "/operations/"
	if !strings.HasPrefix(string(raw), prefix) {
		return "", errors.New("Veo 操作不属于当前渠道的项目、区域或模型")
	}
	return string(raw), nil
}

func ApplyVeoNativeRoute(base string, payload map[string]json.RawMessage, a *VideoRequest) error {
	if a.Family != "veo" || !VeoNativeBase(base) {
		return nil
	}
	endpoint, err := VeoNativeURL(base, a.ModelID)
	if err != nil {
		return err
	}
	images, videos := VideoFrameList(payload), RawStringList(payload["videos"])
	mode := ResolveVideoMode(a.ModelID, VideoRefMode(payload), len(images), len(videos))
	instance := map[string]any{"prompt": RawString(payload, "prompt")}
	media := func(ref, mime string) map[string]string {
		if strings.HasPrefix(ref, "gs://") {
			if mime == "image/png" && (strings.HasSuffix(strings.ToLower(ref), ".jpg") || strings.HasSuffix(strings.ToLower(ref), ".jpeg")) {
				mime = "image/jpeg"
			}
			return map[string]string{"gcsUri": ref, "mimeType": mime}
		}
		return map[string]string{"url": ref, "mimeType": mime}
	}
	switch mode {
	case "extend":
		if len(videos) > 0 {
			instance["video"] = media(videos[0], "video/mp4")
		}
	case "first_frame", "first_last_frame":
		if len(images) > 0 {
			instance["image"] = media(images[0], "image/png")
		}
		if mode == "first_last_frame" && len(images) > 1 {
			instance["lastFrame"] = media(images[1], "image/png")
		}
	case "omni":
		refs := []map[string]any{}
		for _, ref := range images {
			refs = append(refs, map[string]any{"image": media(ref, "image/png"), "referenceType": "asset"})
		}
		instance["referenceImages"] = refs
	}
	parameters := map[string]any{"sampleCount": 1, "aspectRatio": a.Ratio, "resolution": strings.ToLower(a.Resolution), "generateAudio": true, "enhancePrompt": !RawBool(payload, "preserve_prompt")}
	if mode != "extend" {
		parameters["durationSeconds"] = a.Duration
	}
	if audio, set := RawBoolPresent(payload, "audio"); set {
		parameters["generateAudio"] = audio
	}
	if payload["seed"] != nil {
		parameters["seed"] = RawNumber(payload, "seed")
	}
	a.Payload = map[string]any{"instances": []map[string]any{instance}, "parameters": parameters}
	a.Endpoints = []string{endpoint + ":predictLongRunning"}
	a.Queries = []string{endpoint + ":fetchPredictOperation"}
	return nil
}

func VeoOperationModel(taskID string) string {
	if !strings.HasPrefix(taskID, "veo-op.") {
		return ""
	}
	model := "veo3.1"
	raw, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(taskID, "veo-op."))
	if strings.Contains(string(raw), "/veo-3.1-fast-generate-001/") {
		model = "veo3.1-fast"
	}
	return model
}

func NormalizeVeoBindID(id string) (string, bool) {
	if veoOperationPath.MatchString(id) {
		return EncodeVeoOperation(id), true
	}
	if !strings.HasPrefix(id, "veo-op.") || len(id) > 768 {
		return id, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(id, "veo-op."))
	return id, err == nil && veoOperationPath.Match(raw)
}

// Comfly handles ordinary frames and extension on Veo's standard route.
func ApplyVeoComflyChannel(base string, input map[string]json.RawMessage, a *VideoRequest) error {
	if a.Family != "veo" || !IsComflyVideoBase(base) {
		return nil
	}
	mode := ResolveVideoMode(a.ModelID, VideoRefMode(input), len(a.Images), len(RawStringList(input["videos"])))
	if mode == "omni" && len(a.Images) > 0 {
		return errors.New("Comfly 的 Veo 参考图线路已下线，请选择首帧、首尾帧或改用支持参考图的渠道")
	}
	if strings.EqualFold(a.ModelID, "veo3.1-fast") {
		a.Payload["model"] = "veo3.1"
	}
	a.Payload["enhance_prompt"] = !RawBool(input, "preserve_prompt")
	delete(a.Payload, "enable_upsample")
	return nil
}

var ErrVeoInvalidMP4 = errors.New("Veo 操作已完成，但返回的成片不是有效 MP4")

const veoResultLimit = 128 << 20

func FetchVeoOperation(ctx context.Context, base, key, model, taskID string) (map[string]any, bool, string) {
	operation, err := DecodeVeoOperation(taskID, base, model)
	if err != nil {
		return nil, true, err.Error()

	}
	endpoint, _ := VeoNativeURL(base, model)
	raw, _ := json.Marshal(map[string]string{"operationName": operation})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+":fetchPredictOperation", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := ModelHTTP(req.Context()).Do(req)
	if err != nil {
		return nil, false, "暂时无法查询 Veo 官方操作"

	}
	defer res.Body.Close()
	dataBytes, err := io.ReadAll(io.LimitReader(res.Body, 180<<20))
	var data map[string]any
	if err != nil || res.StatusCode < 200 || res.StatusCode >= 300 || json.Unmarshal(dataBytes, &data) != nil {
		return nil, false, "Veo 官方查询未返回有效状态，请检查令牌是否过期"

	}

	return data, false, ""
}

func DecodeVeoResult(ctx context.Context, key string, data map[string]any) (MediaPollResult, []byte, error) {
	if failure, ok := data["error"].(map[string]any); ok {
		return MediaPollResult{Status: "FAILURE", Reason: PresentUpstreamError(FirstString(failure, "message")), Progress: "0%"}, nil, nil
	}
	response, _ := data["response"].(map[string]any)
	videos, _ := response["videos"].([]any)
	if len(videos) == 0 {
		return MediaPollResult{Status: "FAILURE", Reason: "Veo 未返回视频，可能被内容过滤", Progress: "0%"}, nil, nil
	}
	video, ok := videos[0].(map[string]any)
	if !ok {
		return MediaPollResult{}, nil, errors.New("Veo 成片格式无效，尚未保存")
	}
	var body []byte
	if inline := FirstString(video, "bytesBase64Encoded"); inline != "" {
		if len(inline) > base64.StdEncoding.EncodedLen(veoResultLimit) {
			return MediaPollResult{}, nil, errors.New("Veo 成片超过 128 MB 保存上限")
		}
		var err error
		body, err = base64.StdEncoding.DecodeString(inline)
		if err != nil {
			return MediaPollResult{}, nil, errors.New("Veo 成片编码无效，尚未保存")
		}
	} else if uri := FirstString(video, "gcsUri"); uri != "" {
		var err error
		body, err = readVeoGCS(ctx, uri, key)
		if err != nil {
			return MediaPollResult{}, nil, err
		}
	}
	if len(body) < 12 || string(body[4:8]) != "ftyp" {
		return MediaPollResult{}, nil, ErrVeoInvalidMP4
	}

	return MediaPollResult{}, body, nil
}

func readVeoGCS(ctx context.Context, uri, key string) ([]byte, error) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "gs" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path == "" {
		return nil, errors.New("Veo Cloud Storage 结果地址无效")
	}
	endpoint := GoogleStorageMediaURL(u.Host, strings.TrimPrefix(u.Path, "/"))
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Authorization", "Bearer "+key)
	client := *ModelHTTP(ctx)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("Veo 存储下载不能重定向") }
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Veo Cloud Storage 下载失败")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("无法读取 Veo Cloud Storage 结果，请检查该令牌的存储读取权限")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, veoResultLimit+1))
	if err != nil || len(body) > veoResultLimit {
		return nil, errors.New("Veo Cloud Storage 视频读取失败或超过 128 MB")
	}
	return body, nil
}

func PrepareVeoNativeMedia(body map[string]any, read func(string, int64) ([]byte, error), validateClip func([]byte) error) error {
	instances, _ := body["instances"].([]map[string]any)
	prepare := func(node map[string]string, video bool) error {
		if node["gcsUri"] != "" {
			return nil
		}
		limit := int64(20 << 20)
		if video {
			limit = veoResultLimit
		}
		data, err := read(node["url"], limit)
		if err != nil {
			return err
		}
		mime := http.DetectContentType(data)
		if video {
			if len(data) < 12 || string(data[4:8]) != "ftyp" {
				return errors.New("Veo 原生延长需要 MP4 视频")
			}
			if err := validateClip(data); err != nil {
				return err
			}
			mime = "video/mp4"
		} else if mime != "image/png" && mime != "image/jpeg" {
			return errors.New("Veo 官方首帧和参考图片需要 PNG 或 JPEG")
		}
		node["bytesBase64Encoded"] = base64.StdEncoding.EncodeToString(data)
		node["mimeType"] = mime
		delete(node, "url")
		return nil
	}
	for _, instance := range instances {
		for _, key := range []string{"image", "lastFrame", "video"} {
			if node, ok := instance[key].(map[string]string); ok {
				if err := prepare(node, key == "video"); err != nil {
					return err
				}
			}
		}
		if refs, ok := instance["referenceImages"].([]map[string]any); ok {
			for _, ref := range refs {
				if err := prepare(ref["image"].(map[string]string), false); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
