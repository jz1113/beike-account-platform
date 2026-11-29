package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

type SpecializedSubmission struct {
	ID, Mode, StatusURL, ResponseURL string
	UpstreamStatus                   int
}

type SpecializedFailure struct {
	Status   int
	Message  string
	Rejected bool
}

var specializedID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
var runningHubID = regexp.MustCompile(`^[0-9]{1,32}$`)

func providerString(data map[string]any, key string) string {
	value, _ := data[key].(string)
	return value
}
func specializedJSON(ctx context.Context, client *http.Client, method, endpoint, key, contentType string, body io.Reader) (map[string]any, int) {
	r, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, 0
	}
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	response, err := client.Do(r)
	if err != nil {
		return nil, 0
	}
	defer response.Body.Close()
	var data map[string]any
	if json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&data) != nil {
		return nil, response.StatusCode
	}
	return data, response.StatusCode
}

func specializedPost(ctx context.Context, client *http.Client, endpoint, key string, body map[string]any) (map[string]any, int) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, 0
	}
	return specializedJSON(ctx, client, http.MethodPost, endpoint, key, "application/json", bytes.NewReader(raw))
}

func specializedMedia(raw string, imageOnly bool) ([]byte, string) {
	meta, encoded, ok := strings.Cut(raw, ",")
	formats := map[string]string{
		"data:image/png;base64": "png", "data:image/jpeg;base64": "jpg", "data:image/webp;base64": "webp",
		"data:video/mp4;base64": "mp4", "data:video/webm;base64": "webm", "data:video/quicktime;base64": "mov",
		"data:audio/mpeg;base64": "mp3", "data:audio/wav;base64": "wav", "data:audio/ogg;base64": "ogg",
	}
	ext := formats[meta]
	if imageOnly && !strings.HasPrefix(meta, "data:image/") {
		return nil, ""
	}
	if !ok || ext == "" || len(encoded) > base64.StdEncoding.EncodedLen(6<<20) {
		return nil, ""
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return nil, ""
	}
	return data, ext
}

type RunningHubField struct {
	NodeID string `json:"nodeId"`
	Name   string `json:"fieldName"`
	Value  string `json:"fieldValue"`
}

func uploadRunningHubMedia(ctx context.Context, client *http.Client, key, raw string) string {
	data, ext := specializedMedia(raw, false)
	if ext == "" {
		return ""
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if form.WriteField("apiKey", key) != nil || form.WriteField("fileType", "input") != nil {
		return ""
	}
	part, err := form.CreateFormFile("file", "canvas."+ext)
	if err != nil {
		return ""
	}
	if _, err = part.Write(data); err != nil {
		return ""
	}
	if form.Close() != nil {
		return ""
	}
	result, code := specializedJSON(ctx, client, http.MethodPost, RunningHubBaseURL+"/task/openapi/upload", "", form.FormDataContentType(), &body)
	if code != 200 || result["code"] != float64(0) {
		return ""
	}
	value, _ := result["data"].(map[string]any)
	return providerString(value, "fileName")
}

func SubmitRunningHub(ctx context.Context, client *http.Client, key, kind, target string, fields []RunningHubField) (SpecializedSubmission, *SpecializedFailure) {
	if key == "" {
		return SpecializedSubmission{}, &SpecializedFailure{503, "服务器尚未配置 RUNNINGHUB_API_KEY", true}
	}
	if !runningHubID.MatchString(target) || len(fields) > 32 {
		return SpecializedSubmission{}, &SpecializedFailure{400, "请填写有效的 RunningHub ID，最多 32 个参数", true}
	}
	for _, field := range fields {
		if !specializedID.MatchString(field.NodeID) || !specializedID.MatchString(field.Name) || (len(field.Value) > 32000 && !strings.HasPrefix(field.Value, "data:")) {
			return SpecializedSubmission{}, &SpecializedFailure{400, "RunningHub 节点参数无效", true}
		}
	}
	uploads := map[string]string{}
	for index := range fields {
		value := fields[index].Value
		if strings.HasPrefix(value, "data:") {
			name := uploads[value]
			if name == "" {
				name = uploadRunningHubMedia(ctx, client, key, value)
				if name == "" {
					return SpecializedSubmission{}, &SpecializedFailure{422, "RunningHub 素材上传失败，请检查素材格式、大小及账号权限", true}
				}
				uploads[value] = name
			}
			fields[index].Value = name
		}
	}
	path, field := "/task/openapi/ai-app/run", "webappId"
	if kind == "rh-comfy" {
		path, field = "/task/openapi/create", "workflowId"
	}
	if fields == nil {
		fields = []RunningHubField{}
	}
	result, status := specializedPost(ctx, client, RunningHubBaseURL+path, key, map[string]any{"apiKey": key, field: target, "nodeInfoList": fields})
	if status == 200 && result["code"] != nil && result["code"] != float64(0) {
		return SpecializedSubmission{}, &SpecializedFailure{422, "RunningHub 拒绝任务，请检查 ID、参数及账号权限", true}
	}
	data, _ := result["data"].(map[string]any)
	return SpecializedSubmission{ID: providerString(data, "taskId"), UpstreamStatus: status}, nil
}

func SubmitMeshy(ctx context.Context, client *http.Client, meshyKey, image, prompt string, textured bool) (SpecializedSubmission, *SpecializedFailure) {
	mode := "/openapi/v2/text-to-3d"
	body := map[string]any{"target_formats": []string{"glb"}}
	if image != "" {
		if _, ext := specializedMedia(image, true); ext == "" {
			return SpecializedSubmission{}, &SpecializedFailure{400, "请连接 PNG、JPEG 或 WebP 图片（最多 6 MB）", true}
		}
		mode = "/openapi/v1/image-to-3d"
		body["image_url"], body["should_texture"] = image, textured
	} else {
		prompt := strings.TrimSpace(prompt)
		if prompt == "" || utf8.RuneCountInString(prompt) > 800 {
			return SpecializedSubmission{}, &SpecializedFailure{400, "请输入 1–800 字的 3D 描述", true}
		}
		body["mode"], body["prompt"] = "preview", prompt
	}
	result, status := specializedPost(ctx, client, MeshyBaseURL+mode, meshyKey, body)
	return SpecializedSubmission{ID: providerString(result, "result"), Mode: mode, UpstreamStatus: status}, nil
}

func PollSpecialized(ctx context.Context, client *http.Client, key, task, kind, mode string) (map[string]any, *SpecializedFailure) {
	result := map[string]any{"success": true, "taskId": task, "status": "pending"}
	var data map[string]any
	var code int
	if kind == "gen-3d" {
		if key == "" || (mode != "/openapi/v1/image-to-3d" && mode != "/openapi/v2/text-to-3d") {
			return nil, &SpecializedFailure{503, "3D 服务配置不可用", false}
		}
		data, code = specializedJSON(ctx, client, http.MethodGet, MeshyBaseURL+mode+"/"+task, key, "", nil)
		if data["status"] == "SUCCEEDED" {
			urls, _ := data["model_urls"].(map[string]any)
			result["modelUrl"] = HTTPSMediaURL(urls["glb"])
			result["imageUrl"] = HTTPSMediaURL(data["thumbnail_url"])
			if result["modelUrl"] != "" {
				result["status"] = "done"
			}
		}
	} else {
		if key == "" {
			return nil, &SpecializedFailure{503, "RunningHub 服务配置不可用", false}
		}
		data, code = specializedPost(ctx, client, RunningHubBaseURL+"/openapi/v2/query", key, map[string]any{"taskId": task})
		if data["status"] == "SUCCESS" {
			var outputs []map[string]string
			items, _ := data["results"].([]any)
			for _, item := range items {
				value, _ := item.(map[string]any)
				if link := HTTPSMediaURL(value["url"]); link != "" {
					outputs = append(outputs, map[string]string{"url": link, "extension": providerString(value, "outputType")})
				}
			}
			if len(outputs) > 0 {
				result["status"], result["outputs"] = "done", outputs
			}
		}
	}
	if code != 200 || data == nil {
		return nil, &SpecializedFailure{502, "查询服务暂不可用，可继续查询原任务", false}
	}
	switch data["status"] {
	case "FAILED", "CANCELED", "CANCELLED":
		result["status"] = "failed"
	case "SUCCESS", "SUCCEEDED":
		if result["status"] != "done" {
			return nil, &SpecializedFailure{502, "任务完成但没有可用的输出文件", false}
		}
	}
	return result, nil
}
