package gateway

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

func videoEndpointSet(family, model, mode string, images []string) ([]string, []string, map[string]string) {
	root := "{base}"
	var submit, query []string
	headers := map[string]string{}
	switch family {
	case "sandai":
		path := SandGenerationPath(mode)
		submit, query = []string{root + path}, []string{root + path + "/{taskId}"}
	case "omni-flash":
		submit = []string{root + "/v1/videos"}
		query = []string{root + "/v1/videos/{taskId}"}
	case "seedance":
		submit = []string{root + "/seedance/v3/contents/generations/tasks", root + "/v2/videos/generations"}
		query = []string{root + "/seedance/v3/contents/generations/tasks/{taskId}", root + "/v2/videos/generations/{taskId}"}
	case "wan":
		submit = []string{
			root + "/wan/api/v1/services/aigc/video-generation/video-synthesis",
			root + "/qwen/api/v1/services/aigc/video-generation/video-synthesis",
			root + "/api/v1/services/aigc/video-generation/video-synthesis",
		}
		query = []string{
			root + "/wan/api/v1/tasks/{taskId}",
			root + "/qwen/api/v1/tasks/{taskId}",
			root + "/api/v1/tasks/{taskId}",
		}
		headers["X-DashScope-Async"] = "enable"
	case "kling":
		mode := "text2video"
		if strings.Contains(strings.ToLower(model), "omni") {
			mode = "omni-video"
		} else if len(images) > 0 {
			mode = "image2video"
		}
		submit = []string{root + "/kling/v1/videos/" + mode}
		query = []string{root + "/kling/v1/videos/" + mode + "/{taskId}"}
	case "vidu":
		path := viduSubmitPath(mode)
		submit = []string{root + "/vidu/v2/" + path, root + "/vidu/ent/v2/" + path}
		query = []string{root + "/vidu/v2/tasks/{taskId}/creations", root + "/vidu/ent/v2/tasks/{taskId}/creations"}
	case "grok-video":
		submit = []string{root + "/xai/v1/videos/" + GrokSubmitPath(mode)}
		query = []string{root + "/xai/v1/videos/{taskId}"}
	case "minimax":
		if MinimaxH3(model) {
			submit = []string{root + "/v2/video_generation"}
			query = []string{root + "/v2/query/video_generation/{taskId}"}
		} else if strings.Contains(strings.ToLower(model), "t2v-01") {
			submit = []string{root + "/minimax/v1/video_generation"}
			query = []string{root + "/minimax/v1/query/video_generation?task_id={taskId}"}
		} else {
			submit = []string{root + "/v1/videos", root + "/v2/videos/generations", root + "/minimax/v1/video_generation"}
			query = []string{root + "/v1/videos/{taskId}", root + "/v2/videos/generations/{taskId}", root + "/minimax/v1/query/video_generation?task_id={taskId}"}
		}
	case "veo":
		submit = []string{root + "/v2/videos/generations", root + "/v1/videos", root + "/v1/video/generations"}
		query = []string{root + "/v2/videos/generations/{taskId}", root + "/v1/videos/{taskId}", root + "/v1/video/generations/{taskId}"}
	case "sora":
		submit = []string{root + "/v2/videos/generations", root + "/v1/videos", root + "/v1/video/generations", root + "/xai/v1/videos/generations"}
		query = []string{root + "/v2/videos/generations/{taskId}", root + "/v1/videos/{taskId}", root + "/v1/video/generations/{taskId}"}
	default:
		submit = []string{root + "/v2/videos/generations", root + "/v1/videos", root + "/v1/video/generations"}
		query = []string{root + "/v2/videos/generations/{taskId}", root + "/v1/videos/{taskId}", root + "/v1/video/generations/{taskId}"}
	}
	return submit, query, headers
}

func viduSubmitPath(mode string) string {
	switch mode {
	case "first_frame":
		return "img2video"
	case "first_last_frame":
		return "start-end2video"
	case "text":
		return "text2video"
	default:
		return "reference2video"
	}
}

func GrokSubmitPath(mode string) string {
	switch mode {
	case "edit":
		return "edits"
	case "extend":
		return "extensions"
	default:
		return "generations"
	}
}

func dashscopeVideoRoute(base, protocol string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "dashscope", "qwen", "qianwen":
		return true
	}
	return IsDashScopeGateway(base)
}

// RouteWanEndpoints chooses the native DashScope or compatible gateway URLs.
func RouteWanEndpoints(base, protocol string) (submit, query []string) {
	if IsQianwenCreateBase(base) {
		root := DashScopeRoot(base)
		return []string{root + QianwenCreateTaskPath}, []string{root + QianwenCreateQueryPath}
	}
	const submitPath = "/api/v1/services/aigc/video-generation/video-synthesis"
	const queryPath = "/api/v1/tasks/{taskId}"
	if dashscopeVideoRoute(base, protocol) {
		root := DashScopeRoot(base)
		return []string{root + submitPath}, []string{root + queryPath}
	}
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	parsed, _ := url.Parse(root)
	if parsed != nil && IsComflyRootOrAIHost(parsed.Hostname()) {
		return []string{root + "/qwen" + submitPath}, []string{root + "/qwen" + queryPath}
	}
	return []string{
			root + "/wan" + submitPath,
			root + "/qwen" + submitPath,
			root + submitPath,
		}, []string{
			root + "/wan" + queryPath,
			root + "/qwen" + queryPath,
			root + queryPath,
		}
}

func ExpandVideoURLs(base string, templates []string, taskID string) []string {
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	out := make([]string, 0, len(templates))
	for _, template := range templates {
		endpoint := strings.ReplaceAll(template, "{base}", root)
		endpoint = strings.ReplaceAll(endpoint, "{taskId}", taskID)
		out = append(out, endpoint)
	}
	return out
}

// Reject oversized prompts before uploading references or starting a paid task.
func VideoPromptInputError(payload map[string]json.RawMessage, model string) string {
	limit := 0
	label := ""
	switch {
	case model == SandVideoModel:
		limit, label = 15000, "Magi-2"
	case MinimaxH3(model):
		limit, label = 7000, "MiniMax-H3"
	case strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "wan3"):
		limit, label = 20000, "万相 3.0"
	default:
		return ""
	}
	prompt := strings.TrimSpace(RawString(payload, "prompt"))
	if RawBool(payload, "preserve_prompt") {
		_ = json.Unmarshal(payload["prompt"], &prompt)
	} else if MinimaxH3(model) {
		audio, set := RawBoolPresent(payload, "audio")
		body := minimaxH3Payload(model, prompt, "text", "16:9", "768P", 5, nil, nil, audio, set, false)
		prompt, _ = body["content"].([]map[string]any)[0]["text"].(string)
	}
	if count := utf8.RuneCountInString(prompt); count > limit {
		return fmt.Sprintf("%s 视频提示词最多 %d 个字符，当前 %d 个；请精简提示词后重试，保留商品、场景、动作与声音要求", label, limit, count)
	}
	return ""
}

func VideoSeedInputError(payload map[string]json.RawMessage, model string) string {
	if model == SandVideoModel && payload["seed"] != nil {
		if seed := RawNumber(payload, "seed"); seed < -1 || seed > 4294967295 {
			return "Magi-2 随机种子须为 -1 或 0～4294967295 的整数"
		}
	}
	if VideoModelFamily(model) != "wan" || payload["seed"] == nil {
		return ""
	}
	seed := RawNumber(payload, "seed")
	if seed < -1 || seed > 2147483647 {
		return "万相随机种子须为 -1 或 0～2147483647 的整数"
	}
	return ""
}

func attachVideoSeed(body map[string]any, family string, payload map[string]json.RawMessage) {
	if payload["seed"] == nil {
		return
	}
	seed := int64(RawNumber(payload, "seed"))
	switch family {
	case "wan":
		body["parameters"].(map[string]any)["seed"] = seed
	case "seedance", "vidu", "kling":
		if seed >= 0 {
			body["seed"] = seed
		}
	}
}

func RawNumber(payload map[string]json.RawMessage, key string) float64 {
	var value float64
	if json.Unmarshal(payload[key], &value) != nil {
		return 0
	}
	return value
}

func ReadVideoTaskID(data map[string]any, family string) string {
	if family == "sandai" {
		return SandGenerationID(data)
	}
	if data == nil || data["error"] != nil {
		return ""
	}
	if family == "fal-omni" || family == "fal-video" {
		return strings.TrimSpace(FirstString(data, "request_id"))
	}
	if family == "veo" {
		if name := FirstString(data, "name"); veoOperationPath.MatchString(name) {
			return EncodeVeoOperation(name)
		}
	}
	if family == "minimax" {
		if task, ok := data["task"].(map[string]any); ok {
			if id := FirstString(task, "id", "task_id"); id != "" {
				return id
			}
		}
	}
	if text, ok := data["task_id"].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if nested, ok := data["data"].(map[string]any); ok {
		if text := FirstString(nested, "task_id", "id"); text != "" {
			return text
		}
	}
	if output, ok := data["output"].(map[string]any); ok {
		if text, ok := output["task_id"].(string); ok && text != "" {
			return text
		}
	}
	if text, ok := data["id"].(string); ok && text != "" {
		return text
	}
	if text, ok := data["data"].(string); ok && text != "" {
		return text
	}
	if family == "grok-video" {
		if text, ok := data["request_id"].(string); ok {
			return text
		}
	}
	return ""
}

// Fallback bodies must preserve all inputs supported by the initial route.
func VideoAlternateBodies(base string, a *VideoRequest, mode string, nativeH3 map[string]any) map[string]string {
	if a.Family == "veo" && VeoNativeBase(base) {
		return nil
	}
	if NativeVideoProvider(base) == a.Family {
		return nil
	}
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	var body map[string]any
	var endpoint string
	switch a.Family {
	case "seedance":
		body = unifiedSeedanceBody(a.Payload, mode)
		if body == nil {
			a.Endpoints = a.Endpoints[:1]
			a.Queries = a.Queries[:1]
			return nil
		}
		endpoint = root + "/v2/videos/generations"
	case "wan":
		if !IsComflyVideoBase(base) || (a.ModelID != "wan3.0-video" && a.ModelID != "wan3.0-video-prime") {
			return nil
		}
		input := a.Payload["input"].(map[string]any)
		body = map[string]any{"model": a.ModelID, "prompt": input["prompt"]}
		for k, v := range a.Payload["parameters"].(map[string]any) {
			if k == "ratio" {
				k = "aspect_ratio"
			}
			body[k] = v
		}
		if refs, ok := input["media"]; ok {
			body["media"] = refs
		}
	case "grok-video":
		if !IsComflyVideoBase(base) || !strings.EqualFold(a.ModelID, "grok-imagine-video-1.5") || mode == "edit" || mode == "extend" || a.Payload["reference_audios"] != nil {
			return nil
		}
		body = map[string]any{"model": a.ModelID, "prompt": a.Payload["prompt"], "aspect_ratio": a.Ratio, "seconds": strconv.Itoa(a.Duration), "resolution": a.Resolution}
		if image, ok := a.Payload["image"].(map[string]string); ok {
			body["images"] = []string{image["url"]}
		}
		if last, ok := a.Payload["last_frame"].(map[string]string); ok {
			body["last_frame"] = last["url"]
		}
		if refs, ok := a.Payload["reference_images"].([]map[string]string); ok {
			urls := make([]string, 0, len(refs))
			for _, ref := range refs {
				urls = append(urls, ref["url"])
			}
			body["reference_images"] = urls
		}
	case "minimax":
		if nativeH3 == nil || minimaxDedicatedHost(base) {
			return nil
		}
		encoded, _ := json.Marshal(nativeH3)
		payload := string(encoded)
		return map[string]string{
			root + "/minimax/v2/video_generation": payload,
			root + "/minimax/v1/video_generation": payload,
		}
	default:
		return nil
	}
	if endpoint == "" {
		endpoint = root + "/v1/videos"
		a.Endpoints = append(a.Endpoints, endpoint)
		a.Queries = append(a.Queries, endpoint+"/{taskId}")
	}
	encoded, _ := json.Marshal(body)
	return map[string]string{endpoint: string(encoded)}
}

func unifiedSeedanceBody(native map[string]any, mode string) map[string]any {
	body := map[string]any{}
	for _, k := range []string{"model", "duration", "resolution", "ratio", "generate_audio", "seed", "watermark"} {
		if value, ok := native[k]; ok {
			body[k] = value
		}
	}
	if task, ok := native["omni_reference_task_type"]; ok {
		body["task_type"] = task
	}
	images := []string{}
	for _, item := range native["content"].([]map[string]any) {
		switch item["type"] {
		case "text":
			body["prompt"] = item["text"]
		case "image_url":
			images = append(images, item["image_url"].(map[string]string)["url"])
		case "video_url":
			if body["video"] != nil {
				return nil
			}
			body["video"] = item["video_url"].(map[string]string)["url"]
		default:
			return nil
		}
	}
	// One or two images alone imply frame roles on the unified endpoint.
	if mode == "omni" && len(images) > 0 && len(images) <= 2 && body["video"] == nil {
		return nil
	}
	if len(images) > 0 {
		body["images"] = images
	}
	return body
}
