package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const FalOmniPath = "/google/gemini-omni-flash"

func FalOmniEndpoint(model, mode string) string {
	version := "/v1.2/"
	if VideoCapabilityModelID(model) == FalOmni10Model {
		if mode == "text" {
			return FalOmniPath
		}
		version = "/"
	}
	return FalOmniPath + version + falOmniModePath(mode)
}

func falOmniModePath(mode string) string {
	switch mode {
	case "first_frame", "first_last_frame":
		return "image-to-video"
	case "omni":
		return "reference-to-video"
	case "edit", "extend":
		return mode
	default:
		return "text-to-video"
	}
}

func falOmniPayload(model, prompt, mode, ratio, resolution string, duration int, images, videos []string) map[string]any {
	body := map[string]any{"prompt": prompt}
	if VideoCapabilityModelID(model) == FalOmni12Model {
		body["resolution"] = strings.ToLower(resolution)
	}
	if mode != "edit" {
		body["duration"] = duration
	}
	switch mode {
	case "edit", "extend":
		if len(videos) == 1 {
			body["video_url"] = videos[0]
		}
	default:
		body["aspect_ratio"] = ratio
	}
	switch mode {
	case "first_frame", "first_last_frame":
		if len(images) > 0 {
			body["image_url"] = images[0]
		}
		if len(images) == 2 && mode == "first_last_frame" {
			body["end_image_url"] = images[1]
		}
	case "omni":
		if len(images) > 0 {
			body["image_urls"] = images
		}
		if len(videos) > 0 {
			body["reference_video_urls"] = videos
		}
	}
	return body
}

func FalVideoPollRoute(base, routeProto, model, pinnedQuery string) (string, string, bool) {
	allowComflyFal := strings.EqualFold(routeProto, "fal") || strings.Contains(pinnedQuery, "/fal/")
	if root, auth := FalQueueBase(base, allowComflyFal); root != "" {
		queuePath := FalOmniPath
		route, supported := FalVideoModelRoute(model)
		if supported {
			queuePath = route.QueuePath()
		}
		query := root + queuePath + "/requests/{taskId}"
		if (!supported && !IsFalOmniVideo(model)) || (pinnedQuery != "" && !IsFalVideoQueryForApp(pinnedQuery, query)) {
			return "", auth, true
		}
		if pinnedQuery != "" {
			query = pinnedQuery
		}
		return query, auth, true
	}
	return "", "", false
}

func PollFalVideo(ctx context.Context, query, key, auth, taskID string) (MediaPollResult, map[string]any, bool) {
	endpoint := strings.Replace(query, "{taskId}", url.PathEscape(taskID), 1)
	headers := map[string]string{"Authorization": auth + " " + key}
	read := func(endpoint string) (int, map[string]any) {
		code, raw, err := CallModelQueue(ctx, http.MethodGet, endpoint, nil, 5*time.Second, headers)
		data := map[string]any{}
		if err != nil || json.Unmarshal(raw, &data) != nil {
			return code, nil
		}
		return code, data
	}
	code, data := read(endpoint + "/status")
	parsed := MediaPollResult{Status: "IN_PROGRESS"}
	if (code == http.StatusOK || code == http.StatusAccepted) && data != nil {
		switch strings.ToUpper(FirstString(data, "status")) {
		case "IN_QUEUE", "IN_PROGRESS":
			parsed.Progress = ProgressText(data)
		case "COMPLETED":
			if message := FirstString(data, "error"); message != "" {
				parsed = MediaPollResult{Status: "FAILURE", Reason: message}
			} else {
				code, data = read(endpoint)
				if FalResultFailed(code, data) {
					parsed = MediaPollResult{Status: "FAILURE", Reason: ImageUpstreamError(data, code)}
				} else if code == http.StatusOK {
					video, _ := data["video"].(map[string]any)
					if resultURL := HTTPSMediaURL(video["url"]); resultURL != "" {
						parsed = MediaPollResult{Status: "SUCCESS", Result: resultURL, Progress: "100%"}
					} else {
						data = nil
					}
				} else {
					data = nil
				}
			}
		case "FAILED", "FAILURE", "CANCELED", "CANCELLED":
			reason := FirstString(data, "error", "message")
			if reason == "" {
				reason = "Fal 视频任务失败或已取消"
			}
			parsed = MediaPollResult{Status: "FAILURE", Reason: reason}
		default:
			data = nil
		}
		if data != nil {
			return parsed, data, true

		}
	}
	return MediaPollResult{}, nil, false
}

func PrepareVideoURLMedia(ctx context.Context, body map[string]any, workspace string, production bool, uploadVideo func(string) (string, error)) error {
	prepareImage := func(ref string, index int) (string, error) {
		converted, err := DashscopeImageRef(ctx, ref, index, workspace, production)
		if err == nil && converted == "" {
			err = errors.New("参考图地址为空")
		}
		return converted, err
	}
	prepareVideo := func(ref string, _ int) (string, error) {
		if strings.HasPrefix(ref, "/storage/") {
			return uploadVideo(ref)
		}
		u, err := url.Parse(ref)
		if err != nil || u.User != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return "", errors.New("参考视频需要可访问的 HTTP(S) 地址")
		}
		return ref, nil
	}
	for _, field := range []struct {
		name    string
		prepare func(string, int) (string, error)
	}{
		{"image_url", prepareImage}, {"start_image_url", prepareImage}, {"end_image_url", prepareImage},
		{"image_urls", prepareImage}, {"reference_image_urls", prepareImage},
		{"video_url", prepareVideo}, {"video_urls", prepareVideo}, {"reference_video_urls", prepareVideo},
		{"images", prepareImage}, {"image", prepareImage}, {"videos", prepareVideo},
	} {
		switch value := body[field.name].(type) {
		case string:
			converted, err := field.prepare(value, 0)
			if err != nil {
				return err
			}
			body[field.name] = converted
		case []string:
			result := make([]string, 0, len(value))
			for index, ref := range value {
				converted, err := field.prepare(ref, index)
				if err != nil {
					return err
				}
				result = append(result, converted)
			}
			body[field.name] = result
		}
	}
	return nil
}
