package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func VideoPollURLsForRoute(base, taskID, model, protocol, cachedQuery string) []string {
	if IsMoarkBase(base) {
		return ExpandVideoURLs(base, []string{"{base}" + MoarkTaskPath}, url.PathEscape(taskID))
	}
	var urls []string
	if IsSandAIBase(base) {
		if cached := cachedQuery; cached != "" {
			return []string{strings.ReplaceAll(cached, "{taskId}", url.PathEscape(taskID))}
		}
		return []string{strings.TrimRight(strings.TrimSpace(base), "/") + SandGenerationPath("text") + "/" + url.PathEscape(taskID)}
	}
	if provider := NativeVideoProvider(base); provider != "" && provider == VideoModelFamily(model) {
		var queries []string
		if provider == "kling" {
			parsed, _ := url.Parse(base)
			root := parsed.Scheme + "://" + parsed.Host + "/v1/videos/"
			queries = append(queries, parsed.Scheme+"://"+parsed.Host+"/tasks?task_ids={taskId}")
			if !Kling4Model(model) {
				paths := []string{"text2video", "image2video"}
				if strings.Contains(strings.ToLower(model), "omni") {
					paths = []string{"omni-video"}
				}
				for _, path := range paths {
					queries = append(queries, root+path+"/{taskId}")
				}
			}
		} else {
			a := VideoRequest{Family: provider, ModelID: model}
			ApplyNativeVideoRoute(base, "text", "", &a)
			queries = a.Queries
		}
		if template := cachedQuery; template != "" {
			urls = append(urls, replaceTaskIDTemplate(template, taskID))
		}
		return uniqueStrings(append(urls, expandVideoPollURLs(base, queries, taskID)...))
	}
	if template := cachedQuery; template != "" && !(MinimaxH3(model) && IsMetasoVideoBase(base)) {
		urls = append(urls, replaceTaskIDTemplate(template, taskID))
	}
	var queries []string
	if MinimaxH3(model) {
		_, queries = MinimaxH3Route(base)
	} else if VideoModelFamily(model) == "wan" {
		_, queries = RouteWanEndpoints(base, protocol)
	} else if VideoModelFamily(model) == "grok-video" {
		_, queries = RouteGrokEndpoints(base, "")
	} else {
		_, queries, _ = videoEndpointSet(VideoModelFamily(model), model, "", nil)
	}
	if VideoModelFamily(model) == "kling" && IsComflyVideoBase(base) && (model == "kling-video-v3" || model == "kling-video-v2-6") {
		queries = append([]string{"{base}/kling/v1/videos/motion-control/{taskId}"}, queries...)
	}
	urls = append(urls, expandVideoPollURLs(base, queries, taskID)...)
	if (model == "wan3.0-video" || model == "wan3.0-video-prime") && IsComflyVideoBase(base) {
		urls = append(urls, base+"/v1/videos/"+url.PathEscape(taskID))
	}
	if IsOmniFlashModel(model) {
		return uniqueStrings(urls)
	}
	if VideoModelFamily(model) != "wan" && !(VideoModelFamily(model) == "grok-video" && IsGrokVideoBase(base)) && !(MinimaxH3(model) && minimaxDedicatedHost(base)) {
		escaped := url.PathEscape(taskID)
		urls = append(urls, base+"/v1/videos/"+escaped, base+"/v2/videos/generations/"+escaped, base+"/seedance/v3/contents/generations/tasks/"+escaped)
	}
	return uniqueStrings(urls)
}

func replaceTaskIDTemplate(template, taskID string) string {
	pathPart, queryPart, hasQuery := strings.Cut(template, "?")
	pathPart = strings.ReplaceAll(pathPart, "{taskId}", url.PathEscape(taskID))
	if !hasQuery {
		return pathPart
	}
	return pathPart + "?" + strings.ReplaceAll(queryPart, "{taskId}", url.QueryEscape(taskID))
}

func expandVideoPollURLs(base string, templates []string, taskID string) []string {
	root := strings.TrimRight(NormalizeGatewayBaseURL(base), "/")
	out := make([]string, 0, len(templates))
	for _, template := range templates {
		endpoint := strings.ReplaceAll(template, "{base}", root)
		out = append(out, replaceTaskIDTemplate(endpoint, taskID))
	}
	return out
}

func VideoErrorMessage(data map[string]any) string {
	switch err := data["error"].(type) {
	case string:
		return PresentUpstreamError(err)
	case map[string]any:
		return PresentUpstreamError(FirstString(err, "message"))
	default:
		return ""
	}
}

func VideoPollReady(data map[string]any) bool {
	task := videoPollTaskData(data)
	// A query error alone says nothing about the original generation task.
	return FirstString(task, "task_status", "status", "state") != "" ||
		FirstString(data, "task_status", "status", "state") != "" || extractVideoResult(data, task) != ""
}

func videoPollTaskData(data map[string]any) map[string]any {
	for _, key := range []string{"task", "data", "output"} {
		if nested, ok := data[key].(map[string]any); ok {
			return nested
		}
	}
	return data
}

func ReadVideoPoll(data map[string]any) MediaPollResult {
	task := videoPollTaskData(data)
	raw := strings.ToUpper(FirstString(task, "task_status", "status", "state"))
	if raw == "" {
		raw = strings.ToUpper(FirstString(data, "task_status", "status", "state"))
	}
	done := raw == "SUCCESS" || raw == "SUCCEEDED" || raw == "COMPLETED" || raw == "FINISHED" || raw == "DONE" || raw == "SUCCEED"
	progress := ProgressText(task)
	if progress == "" {
		progress = ProgressText(data)
	}
	if done {
		progress = "100%"
	}
	result := extractVideoResult(data, task)
	if done && result == "" {
		// The Seedance gateway's unified query uses a string at data.output.
		if nested, ok := data["data"].(map[string]any); ok {
			candidate := FirstString(nested, "output")
			if parsed, err := url.ParseRequestURI(candidate); err == nil && parsed.Hostname() != "" && parsed.User == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") {
				result = candidate
			}
		}
	}
	state := "IN_PROGRESS"
	reason := ""
	if IsFailure(raw) || raw == "FAILED" {
		state = "FAILURE"
		progress = "0%"
		reason = FirstString(task, "fail_reason", "message")
		if reason == "" {
			reason = FirstString(data, "fail_reason", "message")
		}
		if reason == "" {
			reason = FirstString(task, "err_code")
		}
		if reason == "" {
			reason = VideoErrorMessage(task)
		}
		if reason == "" {
			reason = VideoErrorMessage(data)
		}
		if reason == "" {
			reason = "视频生成失败"
		}
		reason = PresentVideoError(reason)
		result = ""
	} else if IsOngoing(raw) {
		result = ""
	} else if result != "" {
		state = "SUCCESS"
		progress = "100%"
	} else if done {
		progress = "90%"
		reason = "成片地址尚未返回"
	}
	return MediaPollResult{Status: state, Result: result, Reason: reason, Progress: progress}
}

func extractVideoResult(roots ...map[string]any) string {
	for _, root := range roots {
		if root == nil {
			continue
		}
		if url := FirstString(root, "video_url", "url"); url != "" {
			return url
		}
		if outputs, ok := root["outputs"].([]any); ok {
			for _, item := range outputs {
				if output, ok := item.(map[string]any); ok && output["type"] == "video" {
					if value := FirstString(output, "url"); value != "" {
						return value
					}
				}
			}
		}
		if video, ok := root["video"].(map[string]any); ok {
			if url := FirstString(video, "url", "video_url"); url != "" {
				return url
			}
		}
		if content, ok := root["content"].(map[string]any); ok {
			if url := FirstString(content, "video_url", "url"); url != "" {
				return url
			}
		}
		if output, ok := root["output"].(map[string]any); ok {
			if url := FirstString(output, "videoUrl", "video_url", "url"); url != "" {
				return url
			}
			if url := firstMediaURL(output["results"]); url != "" {
				return url
			}
		}
		if url := firstMediaURL(root["creations"]); url != "" {
			return url
		}
		if url := firstMediaURL(root["videos"]); url != "" {
			return url
		}
		if result, ok := root["task_result"].(map[string]any); ok {
			if url := firstMediaURL(result["videos"]); url != "" {
				return url
			}
			if url := FirstString(result, "video_url", "url"); url != "" {
				return url
			}
		}
	}
	return ""
}

func firstMediaURL(value any) string {
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if url := FirstString(obj, "video_url", "url"); url != "" {
				return url
			}
		}
	case map[string]any:
		return FirstString(items, "video_url", "url")
	}
	return ""
}

func uniqueStrings(items []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func PollVideo(ctx context.Context, base, apiKey, taskID string, urls []string) (MediaPollResult, map[string]any, bool) {
	sandAI := IsSandAIBase(base)
	if sandAI {
		ctx = WithModelHTTP(ctx, ModelQueueClient(ctx))
	}
	for _, endpoint := range urls {
		headers := map[string]string{}
		if NativeVideoProvider(base) == "vidu" {
			headers["Authorization"] = "Token " + apiKey
		}
		status, raw, err := PostModelHeaders(ctx, http.MethodGet, endpoint, apiKey, nil, 5*time.Second, headers)
		if err != nil || status < 200 || status >= 300 {
			continue
		}
		var data map[string]any
		if json.Unmarshal(raw, &data) != nil {
			continue
		}
		if sandAI && SandGenerationID(data) != taskID {
			continue
		}
		if IsMoarkBase(base) {
			if FirstString(data, "task_id") != taskID {
				continue
			}
			if output, ok := data["output"].(map[string]any); ok {
				output["video_url"] = FirstString(output, "video_url", "file_url")
			}
		}
		if NativeVideoProvider(base) == "kling" {
			data = SelectKlingTask(data, taskID)
		}
		if !VideoPollReady(data) {
			continue
		}
		return ReadVideoPoll(data), data, true

	}
	return MediaPollResult{}, nil, false
}
