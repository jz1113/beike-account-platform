package generate

import (
	"encoding/json"
	"regexp"
	"strings"

	"beike.local/cloud/src/backend/internal/gateway"
)

func videoInputError(payload map[string]json.RawMessage, model string, bases ...string) string {
	if message := gateway.VideoPromptInputError(payload, model); message != "" {
		return message
	}
	if message := gateway.VideoSeedInputError(payload, model); message != "" {
		return message
	}
	base := gateway.RawStringValue(payload["customBaseUrl"])
	if len(bases) > 0 {
		base = bases[0]
	}
	images := gateway.VideoFrameList(payload)
	videos := gateway.RawStringList(payload["videos"])
	mode := gateway.ResolveVideoMode(model, gateway.VideoRefMode(payload), len(images), len(videos))
	falRoute, falSupported := gateway.FalVideoModelRoute(model)
	if gateway.IsFalImageBase(base) && !falSupported && !gateway.IsFalOmniVideo(model) {
		return "该视频模型尚未接入 Fal 队列"
	}
	if model == "minimax-h3-max" && !gateway.IsFalImageBase(base) {
		return "当前模型需要绑定 Fal 队列渠道"
	}
	if falSupported && gateway.IsFalImageBase(base) {
		if mode == "omni" && len(images)+len(videos)+len(gateway.RawStringList(payload["audios"])) == 0 {
			return "全能参考需要至少一项素材"
		}
		if strings.HasPrefix(falRoute.Path, "alibaba/") {
			if gateway.RawString(payload, "aspect_ratio") == "21:9" {
				return "Fal 万相当前不支持 21:9"
			}
		} else if audio, supplied := gateway.RawBoolPresent(payload, "audio"); falRoute.Model != gateway.Seedance25FlashModel && supplied && !audio {
			return "所选 Fal 模型不提供静音开关"
		}
		if falRoute.Model == gateway.Seedance25FlashModel {
			audios := gateway.RawStringList(payload["audios"])
			if len(images) > 10 || len(videos) > 5 || len(audios) > 5 {
				return "Fal Seedance 2.5 Flash 最多支持 10 张图片、5 段视频和 5 段音频"
			}
			if mode == "extend" && len(videos) != 1 {
				return "Fal Seedance 2.5 Flash 延长需要一段源视频"
			}
		}
		if model == "gemini-omni-1.1-flash" && (len(images) > 10 || len(videos) > 3 || mode == "edit" && (len(videos) != 1 || len(images) > 0)) {
			return "Gemini Omni Flash 1.1 的参考素材或编辑输入超出支持范围"
		}
		if model == "minimax-h3-max" && (len(images) > 9 || len(videos) > 3 || len(images)+len(videos)+len(gateway.RawStringList(payload["audios"])) > 12) {
			return "H3 Max 最多支持 9 张参考图和 3 段参考视频，参考素材合计最多 12 项"
		}
	}
	if gateway.IsFalOmniVideo(model) {
		if !gateway.IsFalImageBase(base) {
			return "Gemini Omni Flash 需要绑定 fal 队列渠道"
		}
		if gateway.VideoCapabilityModelID(model) == gateway.FalOmni10Model && mode == "omni" && len(videos) > 0 {
			return "Omni Flash 1.0 的全能参考只支持图片"
		}
		if mode == "omni" && len(images)+len(videos) == 0 {
			return "全能参考需要至少一项素材，纯文字请切换文生视频"
		}
		if len(images) > 10 || len(videos) > 3 {
			return "Gemini Omni Flash 1.2 最多支持 10 张参考图和 3 段参考视频"
		}
		if (mode == "edit" || mode == "extend") && (len(videos) != 1 || len(images) != 0) {
			return "Gemini Omni Flash 1.2 的编辑和延长需要一段视频，不混用参考图"
		}
		if audio, supplied := gateway.RawBoolPresent(payload, "audio"); supplied && !audio {
			return "Gemini Omni Flash 1.2 的 fal 接口使用原生音频，不提供静音开关"
		}
	}

	if gateway.Kling4Model(model) {
		if gateway.NativeVideoProvider(base) != "kling" && !(gateway.IsFalImageBase(base) && falSupported) && !(gateway.IsComflyVideoBase(base) && gateway.IsComflyKling4Model(model)) {
			return "可灵 4.0 需要选择对应的可灵官方、Fal 或 Comfly 渠道"
		}
		if !gateway.IsFalImageBase(base) && gateway.IsComflyVideoBase(base) && mode != "text" && mode != "first_frame" {
			return "Comfly 常规可灵 4.0 目前支持文生和首帧图生，请切换生成方式"
		}
		if len(images) > 10 || len(videos) > 5 || len(images)+len(videos) > 15 {
			return "可灵 4.0 系列最多支持 10 张图片、5 段视频，合计最多 15 项"
		}
		if mode == "text" && gateway.RawString(payload, "aspect_ratio") == "adaptive" {
			return "可灵 4.0 文生视频需要指定宽高比"
		}
		if mode == "first_frame" || mode == "first_last_frame" {
			if ratio := gateway.RawString(payload, "aspect_ratio"); ratio != "" && ratio != "adaptive" {
				return "可灵 4.0 图生视频的宽高比跟随关键帧，请选择自动比例"
			}
		}
	}
	if gateway.VeoModel(model) {
		if model == "veo3.1-components" && (!gateway.IsComflyVideoBase(base) || mode != "omni" || len(images) == 0 || len(videos) != 0) {
			return "Veo 3.1 Components 需要绑定 Comfly 并提供参考图片"
		}
		if gateway.VeoNativeBase(base) {
			if _, err := gateway.VeoNativeURL(base, model); err != nil {
				return err.Error()
			}
		}
		if mode == "extend" && (len(videos) != 1 || len(images) > 0 || len(gateway.RawStringList(payload["audios"])) > 0) {
			return "Veo 延长需要且仅接受一段视频，不混用参考图片或音频"
		}
	}
	if message := gateway.GrokOfficialModeError(base, model, mode); message != "" {
		return message
	}
	if message := grokVoiceInputError(payload, model, mode); message != "" {
		return message
	}
	if model == gateway.SandVideoModel {
		audios := gateway.RawStringList(payload["audios"])
		if len(images) > 10 || len(videos) > 3 || len(audios) > 3 {
			return "Magi-2 最多支持 10 张参考图片、3 段参考视频和 3 段参考音频"
		}
		if gateway.RawBool(payload, "watermark") {
			return "Magi-2 不支持水印选项"
		}
	}
	if message := videoAudioInputError(payload, model, mode, len(images)+len(videos)); message != "" {
		return message
	}
	nativeTail := mode == "last_frame" && gateway.MinimaxH3(model) && (gateway.IsMiniMaxVideoBase(base) || gateway.IsMetasoVideoBase(base))
	nativeMotion := mode == "motion_control" && (gateway.NativeVideoProvider(base) == "kling" || gateway.IsComflyVideoBase(base)) && (model == "kling-video-v3" || model == "kling-video-v2-6")
	seedanceLegacyTask := (mode == "edit" || mode == "extend") &&
		((gateway.NativeVideoProvider(base) == "seedance" && !gateway.Seedance25(model) && gateway.VideoModelFamily(model) == "seedance") ||
			(gateway.IsComflyVideoBase(base) && regexp.MustCompile(`^doubao-seedance-2[.-]0-mini(?:-[0-9]{6})?$`).MatchString(gateway.VideoCapabilityModelID(model))))
	if seedanceLegacyTask || (!gateway.VideoModeAllowed(model, mode) && !nativeTail && !nativeMotion && !(model == "gemini-omni-1.1-flash" && mode == "extend" && !gateway.IsFalImageBase(base))) {
		return "当前模型尚未接入这种生成方式，请切换模式"
	}
	if mode == "text" && (len(images) > 0 || len(videos) > 0) {
		return "文生视频不使用参考素材，请移除素材或切换生成方式"
	}
	if mode == "first_frame" && (len(images) != 1 || len(videos) > 0) {
		return "首帧模式需要一张图片"
	}
	if mode == "last_frame" && (len(images) != 1 || len(videos) > 0) {
		return "尾帧模式需要一张图片作为结束画面"
	}
	if mode == "first_last_frame" && (len(images) != 2 || len(videos) > 0) {
		return "首尾帧模式需要两张图片，分别作为首帧和尾帧"
	}
	if (mode == "edit" || mode == "extend") && len(videos) == 0 {
		return "请添加需要编辑或延长的参考视频"
	}
	grokClip := regexp.MustCompile(`(?i)grok`).MatchString(model) && (mode == "edit" || mode == "extend")
	if mode == "motion_control" && (len(images) != 1 || len(videos) != 1) {
		return "动作控制需要一张人物图片和一段动作参考视频"
	}
	if len(videos) > 0 && !gateway.ReferenceVideoAllowed(model) && !grokClip && !nativeMotion && !(gateway.VeoModel(model) && mode == "extend") {
		return "当前模型的参考视频尚未接入，请使用图片或文字"
	}
	if regexp.MustCompile(`(?i)^vidu`).MatchString(model) && (regexp.MustCompile(`(?i)^viduq3(?:-mix)?$`).MatchString(model) || gateway.ViduQ4Preview(model) || mode == "omni") && len(images) == 0 {
		return "该模型需要参考图片，请添加素材"
	}
	if regexp.MustCompile(`(?i)^vidu`).MatchString(model) {
		maxViduImages := 7
		if gateway.ViduQ4Preview(model) {
			maxViduImages = 15
		}
		if len(images) > maxViduImages {
			return "Vidu 最多支持 " + Itoa(maxViduImages) + " 张参考图片"
		}
	}
	if gateway.IsOmniFlashModel(model) && !gateway.IsFalImageBase(base) && len(images)+len(videos) > 7 {
		return "Omni Flash 最多支持 7 项参考素材（图片与视频合计）"
	}
	if regexp.MustCompile(`(?i)^veo-?3\.1`).MatchString(model) && mode == "omni" && len(images) > 3 {
		return "Veo 最多支持 3 张参考图片"
	}
	if regexp.MustCompile(`^wan3`).MatchString(model) && (len(images) > 10 || len(videos) > 5) {
		return "万相最多支持 10 张参考图、5 个参考视频"
	}
	if gateway.MinimaxH3(model) && (len(images) > 9 || len(videos) > 3 || len(images)+len(videos) > 12) {
		return "H3 最多支持 9 张参考图、3 个参考视频，合计不超过 12 个素材"
	}
	if regexp.MustCompile(`(?i)grok-imagine-video`).MatchString(model) && mode == "omni" && len(images) > 14 {
		return "Grok 最多支持 14 张参考图片"
	}
	if regexp.MustCompile(`(?i)grok`).MatchString(model) && (mode == "edit" || mode == "extend") && (len(videos) != 1 || len(images) > 0) {
		return "请添加一段需要编辑或延长的视频"
	}
	if regexp.MustCompile(`(?i)kling.*omni`).MatchString(model) {
		if len(videos) > 1 {
			return "可灵 Omni 最多支持 1 个参考视频"
		}
		maxImages := 7
		if len(videos) > 0 {
			maxImages = 4
		}
		if len(images) > maxImages {
			return "可灵 Omni 最多支持 " + Itoa(maxImages) + " 张参考图片"
		}
	}
	if regexp.MustCompile(`(?i)seedance`).MatchString(model) {
		maxImages, maxVideos := 9, 3
		if regexp.MustCompile(`(?i)seedance-2[.-]5`).MatchString(model) {
			maxImages, maxVideos = 30, 10
		}
		if len(images) > maxImages || len(videos) > maxVideos {
			return "当前模型最多支持 " + Itoa(maxImages) + " 张参考图、" + Itoa(maxVideos) + " 个参考视频"
		}
	}
	resolution := gateway.DefaultVideoResolution(model)
	metasoH3 := gateway.MinimaxH3(model) && gateway.IsMetasoVideoBase(base)
	if metasoH3 {
		resolution = "480P"
	}
	if value := gateway.RawStringValue(payload["resolution"]); value != "" {
		resolution = strings.ToUpper(value)
	}
	aspect := "16:9"
	if value := gateway.RawStringValue(payload["aspect_ratio"]); value != "" {
		aspect = value
	}
	if gateway.MinimaxH3(model) && (gateway.IsMiniMaxVideoBase(base) || metasoH3 || gateway.IsComflyVideoBase(base)) && (mode == "first_frame" || mode == "last_frame" || mode == "first_last_frame") && aspect == "adaptive" {
		aspect = "16:9"
	}
	if (gateway.IsFalOmniVideo(model) || falSupported && gateway.IsFalImageBase(base) && falRoute.Edit) && (mode == "edit" || mode == "extend") && aspect == "adaptive" {
		aspect = "16:9"
	}
	if model == "minimax-h3-max" && mode == "text" && aspect == "adaptive" {
		return "H3 Max 文生视频需要指定宽高比"
	}
	duration := 5.0
	if raw, ok := payload["duration"]; ok {
		if json.Unmarshal(raw, &duration) != nil {
			return ""
		}
	} else if gateway.IsFalOmniVideo(model) || (model == "gemini-omni-1.1-flash" && gateway.IsFalImageBase(base)) {
		duration = 8
	} else if gateway.IsOmniFlashModel(model) {
		duration = 10
	} else if gateway.VideoCapabilityModelID(model) == "grok-1.5-video-15s" {
		duration = 15
	} else if regexp.MustCompile(`(?i)grok`).MatchString(model) && mode == "extend" {
		duration = 6
	}
	if gateway.VeoModel(model) && gateway.VeoNativeBase(base) && strings.Contains(strings.ToLower(model), "fast") && resolution == "4K" {
		return "Veo Fast 官方渠道最高支持 1080P"
	}
	if gateway.VeoModel(model) && mode == "extend" {
		seconds := 8
		if gateway.VeoNativeBase(base) {
			seconds = 7
		}
		if duration != float64(seconds) {
			return "当前 Veo 延长方式需要新增 " + Itoa(seconds) + " 秒"
		}
		if strings.Contains(strings.ToLower(model), "fast") && gateway.VeoNativeBase(base) && resolution == "4K" {
			return "Veo Fast 官方渠道最高支持 1080P"
		}
		return gateway.VideoSpecError(model, mode, resolution, aspect, float64(seconds))
	}
	if metasoH3 {
		return gateway.MinimaxMetasoSpecError(resolution, aspect, duration)
	}
	if message := gateway.VideoSpecError(model, mode, resolution, aspect, duration); message != "" {
		return message
	}
	if model == gateway.SandVideoModel {
		if err := gateway.ValidateSandPromptFormat(gateway.RawString(payload, "prompt"), int(duration), aspect); err != nil {
			return err.Error()
		}
	}
	return ""
}
