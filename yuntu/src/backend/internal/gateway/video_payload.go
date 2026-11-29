package gateway

import (
	"encoding/json"
	"strings"
)

type VideoRequest struct {
	Family, ModelID, Ratio, Resolution, Size string
	Duration                                 int
	Images                                   []string

	Payload            map[string]any
	Endpoints, Queries []string
	Headers            map[string]string
}

func BuildVideoPayload(model, prompt string, payload map[string]json.RawMessage) VideoRequest {
	family := VideoModelFamily(model)
	ratio := RawString(payload, "aspect_ratio")
	if ratio == "" {
		ratio = "16:9"
	}
	resolution := strings.ToLower(RawString(payload, "resolution"))
	if resolution == "" {
		resolution = strings.ToLower(DefaultVideoResolution(model))
	}
	duration := int(RawNumber(payload, "duration"))
	if duration == 0 {
		duration = 5
		if VideoCapabilityModelID(model) == "grok-1.5-video-15s" {
			duration = 15
		}
	}
	images := VideoFrameList(payload)
	videos := RawStringList(payload["videos"])
	mode := ResolveVideoMode(model, VideoRefMode(payload), len(images), len(videos))
	if family == "grok-video" && mode == "extend" && payload["duration"] == nil {
		duration = 6
	}
	audio, audioSet := RawBoolPresent(payload, "audio")
	watermark := RawBool(payload, "watermark")
	var body map[string]any
	switch family {
	case "sandai":
		body = SandVideoSettings(prompt, mode, ratio, resolution, duration, images, videos, payload).Payload()
	case "fal-omni":
		if payload["duration"] == nil {
			duration = 8
		}
		body = falOmniPayload(model, prompt, mode, ratio, resolution, duration, images, videos)
	case "omni-flash":
		wireModel := "omni_flash-10s"
		duration = 10
		body = map[string]any{"model": wireModel, "prompt": omniFlashRolePrompt(prompt, mode, len(images), len(videos)), "size": videoPixelSize(ratio, "720P")}
		if len(images) > 0 {
			body["images"] = images
		}
	case "vidu":
		body = viduOfficialPayload(model, prompt, mode, ratio, resolution, duration, images, audio, audioSet)
		resolution = viduResolution(resolution)
	case "grok-video":
		body = grokOfficialPayload(model, prompt, mode, ratio, resolution, duration, images, videos)
		resolution = grokResolution(resolution)
	case "wan":
		body = WanOfficialPayload(model, prompt, mode, ratio, resolution, duration, images, videos, audio, audioSet, watermark)
		resolution = wanResolution(resolution)
	case "seedance":
		body = seedanceOfficialPayload(model, prompt, mode, ratio, resolution, duration, images, videos, audio, audioSet, watermark)
	case "kling":
		if Kling4Model(model) {
			body = kling4Payload(prompt, mode, ratio, resolution, duration, images, videos, audio, audioSet, watermark)
		} else if mode == "motion_control" {
			body = klingMotionPayload(prompt, resolution, images, videos, audio, audioSet, watermark)
		} else {
			body = klingOfficialPayload(model, prompt, mode, ratio, resolution, duration, images, audio, audioSet, watermark)
			attachKlingVideos(body, mode, videos, audio, audioSet)
		}
	case "minimax":
		body = minimaxOfficialPayload(model, prompt, mode, ratio, resolution, duration, images, videos, audio, audioSet, watermark)
	case "veo":
		body = VeoOfficialPayload(model, prompt, mode, ratio, resolution, duration, images, videos, audio, audioSet, watermark)
	default:
		body = flatVideoPayload(model, prompt, ratio, resolution, duration, images, videos, audio, audioSet, watermark)
	}
	attachVideoAudioReferences(body, family, RawStringList(payload["audios"]))
	attachVideoSeed(body, family, payload)
	if family == "grok-video" {
		attachGrokVoiceReferences(body, RawStringList(payload["voice_ids"]))
	}
	if RawBool(payload, "preserve_prompt") {
		preserveVideoPrompt(body, family, model, mode, prompt)
	}
	endpoints, queries, headers := videoEndpoints(family, model, mode, images)
	return VideoRequest{Family: family, ModelID: model, Ratio: ratio, Resolution: resolution, Size: videoPixelSize(ratio, resolution), Duration: duration, Images: images, Payload: body, Endpoints: endpoints, Queries: queries, Headers: headers}
}

// Managed workflows opt out of adapter-written text and upstream prompt rewriting.
func preserveVideoPrompt(body map[string]any, family, model, mode, prompt string) {
	switch family {
	case "vidu":
		if ViduQ4Preview(model) && mode == "first_frame" {
			body["is_rec"] = false
		}
	case "minimax":
		body["prompt_optimizer"] = false
		if MinimaxH3(model) {
			body["content"].([]map[string]any)[0]["text"] = prompt
		} else {
			body["prompt"] = prompt
		}
	case "wan":
		body["parameters"].(map[string]any)["prompt_extend"] = false
	case "seedance":
		content, _ := body["content"].([]map[string]any)
		if len(content) > 0 && content[0]["type"] == "text" {
			content[0]["text"] = prompt
		}
	}
}

func videoEndpoints(family, model, mode string, images []string) ([]string, []string, map[string]string) {
	return videoEndpointSet(family, model, mode, images)
}

func VeoOfficialPayload(model, prompt, mode, ratio, resolution string, duration int, images, videos []string, audio, audioSet, watermark bool) map[string]any {
	body := flatVideoPayload(model, prompt, ratio, resolution, duration, images, videos, audio, audioSet, watermark)
	body["enable_upsample"] = true
	switch mode {
	case "first_frame":
		if len(images) > 0 {
			body["first_frame_image"] = images[0]
			body["images"] = []string{images[0]}
		}
	case "first_last_frame":
		if len(images) >= 2 {
			first, last := images[0], images[len(images)-1]
			body["first_frame_image"] = first
			body["last_frame_image"] = last
			body["end_frame_image"] = last
			body["image_tail"] = last
			body["images"] = []string{first, last}
		}
	case "omni", "edit", "extend":
		if len(images) > 0 {
			body["reference_images"] = images
		}
		delete(body, "image")
		if !strings.Contains(strings.ToLower(model), "omni") {
			delete(body, "images")
		}
	}
	return body
}
