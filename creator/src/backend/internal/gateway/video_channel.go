package gateway

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	catalogclient "beike.local/cloud/src/backend/internal/gateway/client"
)

// ApplyNativeVideoRoute selects official endpoints without gateway prefixes.
func ApplyNativeVideoRoute(base, mode, apiKey string, a *VideoRequest) {
	if a.Family == "kling" && mode == "motion_control" && IsComflyVideoBase(base) {
		root := strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1")
		a.Endpoints = []string{root + "/kling/v1/videos/motion-control"}
		a.Queries = []string{root + "/kling/v1/videos/motion-control/{taskId}"}
		return
	}
	provider := NativeVideoProvider(base)
	if provider == "" || provider != a.Family {
		return
	}
	parsed, _ := url.Parse(base)
	root := parsed.Scheme + "://" + parsed.Host
	switch provider {
	case "seedance":
		a.Endpoints = []string{root + "/api/v3/contents/generations/tasks"}
		a.Queries = []string{root + "/api/v3/contents/generations/tasks/{taskId}"}
		if a.Payload != nil {
			switch a.ModelID {
			case "doubao-seedance-2.0-mini":
				a.Payload["model"] = "doubao-seedance-2-0-mini-260615"
			case Seedance25FlashModel, "doubao-seedance-2-5-flash", "seedance-2.5-flash":
				a.Payload["model"] = "doubao-seedance-2-5-flash-261115"
			case "doubao-seedance-2.5":
				a.Payload["model"] = "doubao-seedance-2-5-260628"
			}
		}
	case "vidu":
		a.Endpoints = []string{root + "/ent/v2/" + viduSubmitPath(mode)}
		a.Queries = []string{root + "/ent/v2/tasks/{taskId}/creations"}
		if a.Headers == nil {
			a.Headers = map[string]string{}
		}
		a.Headers["Authorization"] = "Token " + apiKey
	case "kling":
		if Kling4Model(a.ModelID) {
			path := "omni-video"
			switch mode {
			case "text":
				path = "text-to-video"
			case "first_frame", "first_last_frame":
				path = "image-to-video"
			}
			a.Endpoints = []string{root + "/" + path + "/" + a.ModelID}
			a.Queries = []string{root + "/tasks?task_ids={taskId}"}
			return
		}
		if mode == "motion_control" {
			version := "2.6"
			if a.ModelID == "kling-video-v3" {
				version = "3.0"
			}
			a.Endpoints = []string{root + "/motion-control/kling-" + version}
			a.Queries = []string{root + "/tasks?task_ids={taskId}"}
			return
		}
		path := "text2video"
		if strings.Contains(strings.ToLower(a.ModelID), "omni") {
			path = "omni-video"
		} else if mode == "first_frame" || mode == "first_last_frame" {
			path = "image2video"
		}
		a.Endpoints = []string{root + "/v1/videos/" + path}
		a.Queries = []string{root + "/v1/videos/" + path + "/{taskId}"}
	}
}

type VideoChannel struct {
	BaseURL, APIKey, Protocol, EndpointOverride, UpstreamModel string
	Platform                                                   bool
}

func ResolveVideoSubmitProtocol(adapted VideoRequest, model, prompt, preferredProtocol string, payload map[string]json.RawMessage, route VideoChannel) (VideoRequest, error) {
	base, apiKey := route.BaseURL, route.APIKey
	upstreamModel := route.UpstreamModel
	if IsMoarkBase(base) {
		if MoarkVideoModel(upstreamModel) == "" || (adapted.Family != "minimax" && adapted.Family != "wan") {
			return VideoRequest{}, errors.New("模力方舟视频渠道支持 MiniMax-H3 和 wan3.0-video")
		}
		adapted.Payload["model"] = MoarkVideoModel(upstreamModel)
		adapted.Endpoints = []string{"{base}" + MoarkVideoPath}
		adapted.Queries = []string{"{base}" + MoarkTaskPath}
		adapted.Headers = nil
		return adapted, nil
	}
	if adapted.Family == "sandai" || IsSandAIBase(base) {
		if adapted.Family != "sandai" || !IsSandAIBase(base) {
			return VideoRequest{}, errors.New("Magi-2 需要绑定 Sand AI 官方渠道")
		}
		return adapted, nil
	}
	routeProto := strings.ToLower(strings.TrimSpace(route.Protocol))
	ApplyMinimaxH3Channel(base, payload, &adapted)
	ApplyFalVideoRoute(base, apiKey, routeProto, model, prompt, payload, &adapted)
	if adapted.Family != "fal-video" && IsComflyKling4Model(model) && IsComflyVideoBase(base) {
		adapted.Family = "video"
		adapted.Payload = map[string]any{
			"model": model, "prompt": prompt, "duration": adapted.Duration,
			"resolution": strings.ToUpper(adapted.Resolution), "watermark": RawBool(payload, "watermark"),
		}
		if len(adapted.Images) == 1 {
			adapted.Payload["images"] = adapted.Images
		} else {
			adapted.Payload["aspect_ratio"] = adapted.Ratio
		}
		adapted.Endpoints = []string{"{base}/v2/videos/generations"}
		adapted.Queries = []string{"{base}/v2/videos/generations/{taskId}"}
	}
	if adapted.Family == "fal-omni" {
		mode := ResolveVideoMode(model, VideoRefMode(payload), len(adapted.Images), len(RawStringList(payload["videos"])))
		root, headers := falImageRoute(base, apiKey)
		endpoint := root + FalOmniEndpoint(model, mode)
		adapted.Endpoints = []string{endpoint}
		adapted.Queries = []string{root + FalOmniPath + "/requests/{taskId}"}
		adapted.Headers = headers
	}

	if adapted.Family == "omni-flash" && VideoCapabilityModelID(model) == "gemini-omni-1.1-flash" {
		return VideoRequest{}, errors.New("Gemini Omni Flash 1.1 需要使用 Fal 渠道")
	}
	if adapted.Family == "grok-video" {
		mode := ResolveVideoMode(model, VideoRefMode(payload), len(adapted.Images), len(RawStringList(payload["videos"])))
		adapted.Endpoints, adapted.Queries = RouteGrokEndpoints(base, mode)
		applyComflyGrok15sRoute(base, prompt, &adapted)
	}
	protocol := preferredProtocol
	if route.Platform && routeProto != "" {
		protocol = routeProto
	}
	if adapted.Family == "wan" {
		adapted.Endpoints, adapted.Queries = RouteWanEndpoints(base, protocol)
		if IsQianwenCreateBase(base) {
			delete(adapted.Headers, "X-DashScope-Async")
			if params, ok := adapted.Payload["parameters"].(map[string]any); ok {
				delete(params, "prompt_extend")
				delete(params, "watermark")
			}
		}
	}
	if adapted.Family != "fal-video" {
		ApplyNativeVideoRoute(base, ResolveVideoMode(model, VideoRefMode(payload), len(adapted.Images), len(RawStringList(payload["videos"]))), apiKey, &adapted)
		if err := ApplyVeoNativeRoute(base, payload, &adapted); err != nil {
			return VideoRequest{}, err
		}
	}
	if override := ResolveEndpointOverride(base, route.EndpointOverride); override != "" {
		adapted.Endpoints = append([]string{override}, adapted.Endpoints...)
		if len(adapted.Queries) > 0 {
			adapted.Queries = append([]string{adapted.Queries[0]}, adapted.Queries...)
		}
	}
	if upstreamModel != "" && upstreamModel != model {
		if _, hasModel := adapted.Payload["model"]; hasModel || route.Platform {
			adapted.Payload["model"] = upstreamModel
		}
	}
	if err := ApplyVeoComflyChannel(base, payload, &adapted); err != nil {
		return VideoRequest{}, err
	}
	if wireModel, ok := adapted.Payload["model"].(string); ok && catalogclient.IsRetiredModel(wireModel) {
		return VideoRequest{}, errors.New("该上游视频模型已下线，请选择其他模型或渠道")
	}
	return adapted, nil
}
