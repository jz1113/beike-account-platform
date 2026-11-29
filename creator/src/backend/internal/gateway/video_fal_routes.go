package gateway

import (
	"encoding/json"
	"strconv"
	"strings"
)

func ApplyFalVideoRoute(base, key, routeProto, model, prompt string, input map[string]json.RawMessage, a *VideoRequest) {
	route, ok := FalVideoModelRoute(model)
	allowComflyRoot := strings.EqualFold(strings.TrimSpace(routeProto), "fal")
	if !ok {
		return
	}
	root, headers := FalRouteForProtocol(base, key, allowComflyRoot)
	if root == "" {
		return
	}
	images, videos := a.Images, RawStringList(input["videos"])
	mode := ResolveVideoMode(model, VideoRefMode(input), len(images), len(videos))
	ratio, resolution, duration := a.Ratio, a.Resolution, a.Duration
	if strings.HasPrefix(route.Path, "alibaba/") && RawNumber(input, "duration") == -1 {
		duration = -1
	}
	if route.Model == "gemini-omni-1.1-flash" {
		duration = 8
		if input["duration"] != nil {
			duration = int(RawNumber(input, "duration"))
		}
	}
	body := map[string]any{"prompt": prompt, "resolution": strings.ToLower(resolution)}
	if route.Model == Seedance25FlashModel {
		a.Family, a.ModelID, a.Duration = "fal-video", model, duration
		a.Payload = falSeedanceFlashInput(body, mode, ratio, duration, images, videos, input)
		a.Endpoints = []string{root + route.SubmitPath(mode)}
		a.Queries = []string{root + route.QueuePath() + "/requests/{taskId}"}
		a.Headers = headers
		return
	}
	isKling := route.Model == "kling-4.0"
	if mode != "edit" || isKling && input["duration"] != nil {
		if duration == -1 {
			// Wan 3.0 的 Fal 渠道以 JSON null 表示“智能时长”。
			if strings.HasPrefix(route.Path, "alibaba/") {
				body["duration"] = nil
			}
		} else {
			body["duration"] = duration
		}
	}
	isH3 := route.Model == "minimax-h3-max"
	isWan := strings.HasPrefix(route.Path, "alibaba/")
	peEnabled := IsModelPEEnabled(model) && !RawBool(input, "preserve_prompt")
	switch {
	case isH3:
		body["resolution"] = strings.ToUpper(resolution)
		body["prompt_expansion_mode"] = "balanced"
		body["prompt_optimizer"] = peEnabled
	case isWan:
		body["prompt_extend"] = peEnabled
		if audio, supplied := RawBoolPresent(input, "audio"); supplied {
			body["audio"] = audio
		}
	}
	if mode == "text" || mode == "omni" || (mode != "edit" && isWan) ||
		route.Model == "gemini-omni-1.1-flash" && mode != "edit" || isKling && mode == "edit" && input["aspect_ratio"] != nil {
		if isKling && ratio == "adaptive" {
			ratio = "auto"
		}
		body["aspect_ratio"] = ratio
	}
	switch mode {
	case "first_frame", "first_last_frame":
		field := "image_url"
		if isWan || isKling {
			field = "start_image_url"
		}
		if len(images) > 0 {
			body[field] = images[0]
		}
		if mode == "first_last_frame" && len(images) > 1 {
			body["end_image_url"] = images[1]
		}
	case "omni", "edit":
		if mode == "edit" && len(videos) > 0 {
			body["video_url"], videos = videos[0], videos[1:]
		}
		imageField, videoField := "image_urls", "reference_video_urls"
		if isKling {
			videoField = "video_urls"
		} else if isH3 || isWan {
			imageField = "reference_image_urls"
		}
		if len(images) > 0 {
			body[imageField] = images
		}
		if len(videos) > 0 {
			body[videoField] = videos
		}
	}
	if (isH3 || isWan) && input["seed"] != nil {
		body["seed"] = RawNumber(input, "seed")
	}
	a.Family, a.ModelID, a.Payload, a.Duration = "fal-video", model, body, duration
	a.Endpoints = []string{root + route.SubmitPath(mode)}
	a.Queries = []string{root + route.QueuePath() + "/requests/{taskId}"}
	a.Headers = headers
}

func falSeedanceFlashInput(body map[string]any, mode, ratio string, duration int, images, videos []string, input map[string]json.RawMessage) map[string]any {
	body["duration"] = strconv.Itoa(duration)
	if ratio == "adaptive" {
		ratio = "auto"
	}
	body["aspect_ratio"] = ratio
	if audio, supplied := RawBoolPresent(input, "audio"); supplied {
		body["generate_audio"] = audio
	}
	switch mode {
	case "first_frame", "first_last_frame":
		body["aspect_ratio"] = "auto"
		if len(images) > 0 {
			body["image_url"] = images[0]
		}
		if mode == "first_last_frame" && len(images) > 1 {
			body["end_image_url"] = images[1]
		}
	case "omni", "edit", "extend":
		if mode == "edit" {
			body["task"] = "editing"
			body["duration"] = "auto"
		} else if mode == "extend" {
			body["task"] = "extension"
		}
		if mode != "omni" {
			body["aspect_ratio"] = "auto"
		}
		if len(images) > 0 {
			body["image_urls"] = images
		}
		if len(videos) > 0 {
			body["video_urls"] = videos
		}
		if audios := RawStringList(input["audios"]); len(audios) > 0 {
			body["audio_urls"] = audios
		}
	}
	return body
}
