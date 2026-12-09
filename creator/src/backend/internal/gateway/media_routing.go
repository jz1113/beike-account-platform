package gateway

import "strings"

const (
	FalOmni10Model = "gemini-omni-1.0-flash"
	FalOmni12Model = "gemini-omni-1.2-flash"
)

// ResolveImageProtocol preserves the explicit native/template choices, then
// infers from the configured base. An OpenAI-compatible label allows inference.
func ResolveImageProtocol(base, explicit string) string {
	switch protocol := normalizeImageProtocol(explicit); protocol {
	case "template", "minimax_h3", "dashscope", "gemini", "fal":
		return protocol
	}
	if IsMiniMaxH3SelfHostBase(base) {
		return "minimax_h3"
	}
	if queue, _ := FalQueueBase(base, false); queue != "" {
		return "fal"
	}
	if IsDashScopeGateway(base) {
		return "dashscope"
	}
	if IsGeminiImageBase(base) {
		return "gemini"
	}
	return "openai"
}

func normalizeImageProtocol(explicit string) string {
	switch strings.ToLower(strings.TrimSpace(explicit)) {
	case "minimax_h3", "minimax-h3-selfhost", "nvidia_selfhost", "nvidia-selfhost":
		return "minimax_h3"
	case "dashscope", "qwen", "qianwen":
		return "dashscope"
	case "gemini", "google":
		return "gemini"
	case "fal":
		return "fal"
	case "template", "custom-template":
		return "template"
	case "openai", "openai-compatible":
		return "openai"
	default:
		return ""
	}
}

// ImageChannelError applies known provider restrictions to the actual route after resolution.
func ImageChannelError(base, protocol, model string) string {
	route, _ := FalImageModelRoute(model)
	queue, _ := FalQueueBase(base, protocol == "fal")
	fal := protocol == "fal" && queue != ""
	if MiniMaxH3ImageWireModel(model) != "" || route.Format == "h3" {
		if protocol == "minimax_h3" && MiniMaxH3ImageWireModel(model) != "" {
			return ""
		}
		if (protocol == "openai" && (H3ImageProvider(base, model) != "" || IsSoonStudioVideoBase(base))) || (fal && route.Format == "h3") {
			return ""
		}
		return "H3 Image 请绑定 英伟达自建、Soon Studio、秘塔海螺、模力方舟、MiniMax 直连或适用的 Fal 线路"
	}
	if IsFalQwenImage3(model) {
		if (protocol == "openai" && IsSoonStudioVideoBase(base)) || fal {
			return ""
		}
		return "Qwen Image 3 请绑定 Soon Studio 或 Fal 线路"
	}
	if (route.Format == "qwen" || route.Format == "muse") && !fal {
		return "该模型需要 Fal 生图线路，请在设置中选择 Fal 直连或明确配置的 Fal 中转"
	}
	if isMossSelfHostModel(model) || isFluxKleinSelfHostModel(model) {
		if protocol == "minimax_h3" {
			return ""
		}
		return "该模型仅支持绑定 AutoDL 云卡（英伟达自建）渠道"
	}
	if IsNativeDashScopeImageModel(model) && protocol != "dashscope" {
		if protocol == "minimax_h3" && isQwenSelfHostModel(model) {
			return ""
		}
		return "该模型需要使用千问原生生图接口。请在设置中把模型绑定到千问服务商，或将接口地址改为千问 / DashScope。"
	}
	return ""
}

// H3ImageProvider uses the same model and endpoint rules for submission and polling.
func H3ImageProvider(base, model string) string {
	wireModel := MiniMaxH3ImageWireModel(model)
	switch {
	case IsMetasoBase(base) && wireModel == MetasoImageModel:
		return "metaso"
	case IsMoarkBase(base) && strings.EqualFold(strings.TrimSpace(model), MoarkImageModel):
		return "moark"
	case IsMiniMaxH3ImageBase(base) && wireModel != "":
		return "minimax"
	default:
		return ""
	}
}

func IsNativeDashScopeImageModel(model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	if id == "" {
		return false
	}
	if strings.Contains(id, "qwen-image-3.0") || strings.Contains(id, "qwen-image-2.0") || strings.Contains(id, "qwen-image-2.1") || strings.Contains(id, "qwen-image-2-0") || strings.Contains(id, "qwen-image-2-1") {
		return true
	}
	return strings.Contains(id, "wan2.7-image") || strings.Contains(id, "wan2.6-image") || strings.Contains(id, "wan2.6-t2i")
}

func IsFalQwenImage3(model string) bool {
	id := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(model)), "alibaba/")
	switch id {
	case "qwen-image-3", "qwen-image-3/edit", "qwen-image-3/text-to-image":
		return true
	}
	return false
}

func IsGeminiImageModel(model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	if id == "" {
		return false
	}
	return strings.Contains(id, "nano-banana") || strings.Contains(id, "nanobanana") || strings.Contains(id, "gemini")
}

func ImageModelFamily(model string) string {
	id := strings.ToLower(model)
	switch {
	case strings.Contains(id, "gpt-image") || strings.Contains(id, "dall"):
		return "openai-dalle"
	case strings.Contains(id, "grok"):
		return "grok-image"
	case IsFalQwenImage3(id):
		return "fal"
	case MiniMaxH3ImageWireModel(id) != "":
		return "minimax-h3-image"
	case strings.Contains(id, "seedream") || strings.Contains(id, "doubao-seedream"):
		return "seedream"
	case id == "qwen-image-edit" || id == "qwen-image-edit-2509":
		return "qwen-edit"
	case strings.Contains(id, "flux"):
		return "flux"
	case strings.Contains(id, "midjourney"):
		return "midjourney"
	case IsGeminiImageModel(id):
		return "gemini-nano"
	default:
		return "generic"
	}
}

func VideoModelFamily(model string) string {
	id := strings.ToLower(model)
	switch {
	case id == SandVideoModel:
		return "sandai"
	case strings.Contains(id, "seedance"):
		return "seedance"
	case IsFalOmniVideo(model):
		return "fal-omni"
	case id == "minimax-h3-max":
		return "fal-video"
	case IsOmniFlashModel(model):
		return "omni-flash"
	case strings.Contains(id, "veo"):
		return "veo"
	case strings.Contains(id, "wan"):
		return "wan"
	case strings.Contains(id, "minimax") || strings.Contains(id, "hailuo") || id == "h3":
		return "minimax"
	case strings.Contains(id, "sora"):
		return "sora"
	case strings.Contains(id, "kling"):
		return "kling"
	case strings.Contains(id, "vidu"):
		return "vidu"
	case strings.Contains(id, "grok"):
		return "grok-video"
	default:
		return "video"
	}
}

func VideoCapabilityModelID(model string) string {
	id := strings.ToLower(strings.TrimSpace(model))
	id = strings.TrimPrefix(id[strings.LastIndex(id, "/")+1:], "net-")
	switch id {
	case "doubao-seedance-2-5-flash-261115", "doubao-seedance-2-5-flash", "seedance-2.5-flash":
		return Seedance25FlashModel
	}
	if IsComflyKling4Model(id) {
		return strings.Replace(id, "kling-video-", "kling-", 1)
	}
	return id
}

func IsComflyKling4Model(model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	return id == "kling-4.0" || id == "kling-video-4.0" || id == "kling-video-4.0-flash"
}

func IsOmniFlashModel(model string) bool {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "omni_flash-10s", "omni-flash-10s", "gemini-omni-1.1-flash":
		return true
	}
	return false
}

func IsFalOmniVideo(model string) bool {
	id := VideoCapabilityModelID(model)
	return id == FalOmni12Model || id == FalOmni10Model
}
