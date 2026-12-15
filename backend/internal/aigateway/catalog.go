package aigateway

import (
	"slices"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// BuiltinCoreModels 返回平台严格收敛后的 43 款全模态主力模型目录
func BuiltinCoreModels() []model.AiModelCatalogItem {
	chatSpec := map[string]any{"supportsVision": true, "supportsTools": true, "peMode": "system_pe"}
	gptImgRes := []string{"1K", "2K", "4K"}
	imgRatios := []string{"1:1", "3:4", "4:3", "9:16", "16:9", "3:2", "2:3", "21:9"}
	cloudImgRatios := []string{"1:1", "3:4", "4:3", "9:16", "16:9", "3:2", "2:3", "21:9", "9:21"}
	vidRatios := []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"}
	vidAdaptiveRatios := []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"}

	return []model.AiModelCatalogItem{
		// ── 1. 多模态大语言模型（15 款）
		{ModelID: "gpt-6.2-sol", DisplayName: "GPT-6.2 Sol", Modality: "multimodal", Vendor: "openai", ScopeType: "global", PEEnabled: true, Aliases: []string{"gpt-6.2-sol"}, Spec: chatSpec, Enabled: true, SortOrder: 10},
		{ModelID: "gpt-6.1-terra", DisplayName: "GPT-6.1 Terra", Modality: "multimodal", Vendor: "openai", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 20},
		{ModelID: "gpt-6.1-sol", DisplayName: "GPT-6.1 Sol", Modality: "multimodal", Vendor: "openai", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 30},
		{ModelID: "gemini-4-neon", DisplayName: "Gemini 4 Neon", Modality: "multimodal", Vendor: "google", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 40},
		{ModelID: "gemini-4-hydrogen", DisplayName: "Gemini 4 Hydrogen", Modality: "multimodal", Vendor: "google", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 50},
		{ModelID: "gemini-4-argon", DisplayName: "Gemini 4 Argon", Modality: "multimodal", Vendor: "google", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 60},
		{ModelID: "claude-fable-5-2", DisplayName: "Claude Fable 5.2", Modality: "multimodal", Vendor: "anthropic", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 70},
		{ModelID: "claude-haiku-5-5", DisplayName: "Claude Haiku 5.5", Modality: "multimodal", Vendor: "anthropic", ScopeType: "global", PEEnabled: true, Aliases: []string{"claude-haiku-5.5"}, Spec: chatSpec, Enabled: true, SortOrder: 80},
		{ModelID: "grok-4.7", DisplayName: "Grok 4.7", Modality: "multimodal", Vendor: "xai", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 90},
		{ModelID: "muse-wonder-1.0", DisplayName: "Muse Wonder 1.0", Modality: "multimodal", Vendor: "meta", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 100},
		{ModelID: "deepseek-v4.1-flash-1017", DisplayName: "DeepSeek V4.1 Flash", Modality: "multimodal", Vendor: "deepseek", ScopeType: "global", PEEnabled: true, Aliases: []string{"deepseek-v4.1-flash"}, Spec: chatSpec, Enabled: true, SortOrder: 110},
		{ModelID: "kimi-k3.1-pro", DisplayName: "Kimi K3.1 Pro", Modality: "multimodal", Vendor: "moonshot", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 120},
		{ModelID: "qwen3.8-max", DisplayName: "Qwen 3.8 Max", Modality: "multimodal", Vendor: "alibaba", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 130},
		{ModelID: "glm-5.3-flash", DisplayName: "GLM-5.3-Flash", Modality: "multimodal", Vendor: "zhipu", ScopeType: "global", PEEnabled: true, Aliases: []string{"GLM-5.3-Flash"}, Spec: chatSpec, Enabled: true, SortOrder: 140},
		{ModelID: "glm-5.3", DisplayName: "GLM-5.3", Modality: "multimodal", Vendor: "zhipu", ScopeType: "global", PEEnabled: true, Spec: chatSpec, Enabled: true, SortOrder: 150},

		// ── 2. 图像生成模型（14 款）
		{
			ModelID: "gpt-image-2.6-flare", DisplayName: "GPT-Image-2.6 Flare", Modality: "image", Vendor: "openai", ScopeType: "global", PEEnabled: true,
			Spec:    map[string]any{"resolutions": gptImgRes, "defaultResolution": "4K", "aspectRatios": imgRatios, "qualities": []string{"low", "medium", "high", "xhigh", "max"}, "defaultQuality": "high", "maxPixels": 8294400, "multipleOf": 16, "peMode": "system_pe"},
			Enabled: true, SortOrder: 160,
		},
		{
			ModelID: "gpt-image-2.6-sunburst", DisplayName: "GPT-Image-2.6 Sunburst", Modality: "image", Vendor: "openai", ScopeType: "global", PEEnabled: true,
			Spec:    map[string]any{"resolutions": gptImgRes, "defaultResolution": "4K", "aspectRatios": imgRatios, "qualities": []string{"low", "medium", "high", "xhigh", "max"}, "defaultQuality": "high", "maxPixels": 8294400, "multipleOf": 16, "peMode": "system_pe"},
			Enabled: true, SortOrder: 165,
		},
		{
			ModelID: "gpt-image-2.5-flare", DisplayName: "GPT-Image-2.5 Flare", Modality: "image", Vendor: "openai", ScopeType: "global", PEEnabled: true,
			Spec:    map[string]any{"resolutions": gptImgRes, "defaultResolution": "4K", "aspectRatios": imgRatios, "qualities": []string{"low", "medium", "high", "xhigh", "max"}, "defaultQuality": "high", "maxPixels": 8294400, "multipleOf": 16, "peMode": "system_pe"},
			Enabled: true, SortOrder: 170,
		},
		{
			ModelID: "gpt-image-2.5-sunburst", DisplayName: "GPT-Image-2.5 Sunburst", Modality: "image", Vendor: "openai", ScopeType: "global", PEEnabled: true,
			Spec:    map[string]any{"resolutions": gptImgRes, "defaultResolution": "4K", "aspectRatios": imgRatios, "qualities": []string{"low", "medium", "high", "xhigh", "max"}, "defaultQuality": "high", "maxPixels": 8294400, "multipleOf": 16, "peMode": "system_pe"},
			Enabled: true, SortOrder: 175,
		},
		{
			ModelID: "gpt-image-2", DisplayName: "GPT-Image-2", Modality: "image", Vendor: "openai", ScopeType: "global", PEEnabled: true,
			Spec:    map[string]any{"resolutions": gptImgRes, "defaultResolution": "2K", "aspectRatios": imgRatios, "qualities": []string{"low", "medium", "high"}, "defaultQuality": "high", "maxPixels": 8294400, "multipleOf": 16, "peMode": "system_pe"},
			Enabled: true, SortOrder: 180,
		},
		{
			ModelID: "gemini-nano-banana-3", DisplayName: "Nano Banana 3", Modality: "image", Vendor: "google", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"nano-banana-3"},
			Spec:    map[string]any{"resolutions": []string{"1K", "2K", "4K", "8K"}, "defaultResolution": "2K", "aspectRatios": imgRatios, "qualities": []string{"low", "medium", "high"}, "peMode": "system_pe"},
			Enabled: true, SortOrder: 182,
		},
		{
			ModelID: "gemini-nano-banana-3-2k", DisplayName: "Nano Banana 3 2K", Modality: "image", Vendor: "google", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"nano-banana-3-2k"},
			Spec:    map[string]any{"resolutions": []string{"2K"}, "defaultResolution": "2K", "aspectRatios": imgRatios, "peMode": "system_pe"},
			Enabled: true, SortOrder: 183,
		},
		{
			ModelID: "gemini-nano-banana-3-4k", DisplayName: "Nano Banana 3 4K", Modality: "image", Vendor: "google", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"nano-banana-3-4k"},
			Spec:    map[string]any{"resolutions": []string{"4K"}, "defaultResolution": "4K", "aspectRatios": imgRatios, "peMode": "system_pe"},
			Enabled: true, SortOrder: 184,
		},
		{
			ModelID: "gemini-nano-banana-3-8k", DisplayName: "Nano Banana 3 8K", Modality: "image", Vendor: "google", ScopeType: "global", RegionNote: "旗舰 8K 四宫格 · 单格原生 4K", PEEnabled: true,
			Aliases: []string{"nano-banana-3-8k"},
			Spec:    map[string]any{"resolutions": []string{"8K"}, "defaultResolution": "8K", "aspectRatios": imgRatios, "peMode": "system_pe"},
			Enabled: true, SortOrder: 184,
		},
		{
			ModelID: "gemini-nano-banana-2.1", DisplayName: "Nano Banana 2.1", Modality: "image", Vendor: "google", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"nano-banana-2.1", "nano-banana-2.1-preview"},
			Spec:    map[string]any{"resolutions": []string{"1K", "2K", "4K"}, "defaultResolution": "2K", "aspectRatios": imgRatios, "qualities": []string{"low", "medium", "high"}, "peMode": "system_pe"},
			Enabled: true, SortOrder: 185,
		},
		{
			ModelID: "gemini-nano-banana-2.1-2k", DisplayName: "Nano Banana 2.1 2K", Modality: "image", Vendor: "google", ScopeType: "global", PEEnabled: true,
			Spec:    map[string]any{"resolutions": []string{"2K"}, "defaultResolution": "2K", "aspectRatios": imgRatios, "peMode": "system_pe"},
			Enabled: true, SortOrder: 186,
		},
		{
			ModelID: "gemini-nano-banana-2.1-4k", DisplayName: "Nano Banana 2.1 4K", Modality: "image", Vendor: "google", ScopeType: "global", PEEnabled: true,
			Spec:    map[string]any{"resolutions": []string{"4K"}, "defaultResolution": "4K", "aspectRatios": imgRatios, "peMode": "system_pe"},
			Enabled: true, SortOrder: 187,
		},
		{
			ModelID: "gemini-3.1-flash-image-preview", DisplayName: "Gemini 3.1 Flash Image", Modality: "image", Vendor: "google", ScopeType: "global", PEEnabled: true,
			Spec:    map[string]any{"resolutions": []string{"1K", "2K"}, "defaultResolution": "1K", "aspectRatios": imgRatios, "peMode": "system_pe"},
			Enabled: true, SortOrder: 188,
		},
		{
			ModelID: "minimax-h3-image", DisplayName: "MiniMax-H3-Image", Modality: "image", Vendor: "minimax", ScopeType: "global", RegionNote: "云卡自建 · 最多16图", PEEnabled: true,
			Aliases: []string{"MiniMax-h3-image", "MiniMax-H3-Image", "MiniMaxAI/MiniMax-H3-Image"},
			Spec:    map[string]any{"resolutions": []string{"1K", "2K", "4K"}, "defaultResolution": "2K", "aspectRatios": cloudImgRatios, "maxRefs": 16, "peMode": "prompt_optimizer"},
			Enabled: true, SortOrder: 190,
		},
		{
			ModelID: "moss-image-sft", DisplayName: "MOSS-Image-SFT", Modality: "image", Vendor: "openmoss", ScopeType: "global", RegionNote: "云卡自建 · 精排编辑", PEEnabled: true,
			Aliases: []string{"moss", "moss-image", "MOSS-Image-SFT"},
			Spec:    map[string]any{"resolutions": []string{"1K", "2K", "4K"}, "defaultResolution": "2K", "aspectRatios": cloudImgRatios, "maxRefs": 4, "peMode": "system_pe"},
			Enabled: true, SortOrder: 192,
		},
		{
			ModelID: "seedream-v5.5", DisplayName: "Seedream 5.5", Modality: "image", Vendor: "bytedance", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"doubao-seedream-5-5-261028", "doubao-seedream-5-5"},
			Spec:    map[string]any{"resolutions": []string{"1K", "2K", "4K"}, "defaultResolution": "2K", "aspectRatios": imgRatios, "peMode": "optimize_prompt_options"},
			Enabled: true, SortOrder: 195,
		},
		{
			ModelID: "doubao-seedream-5-0-flash-260915", DisplayName: "Seedream 5.0 Flash", Modality: "image", Vendor: "bytedance", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"Seedream-5.0-Flash", "seedream-v5-flash", "Dola-Seedream-5.0-Flash"},
			Spec:    map[string]any{"resolutions": []string{"1K", "2K"}, "defaultResolution": "2K", "aspectRatios": imgRatios, "peMode": "optimize_prompt_options"},
			Enabled: true, SortOrder: 200,
		},
		{
			ModelID: "qwen-image-3", DisplayName: "Qwen Image 3", Modality: "image", Vendor: "alibaba", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"alibaba/qwen-image-3/text-to-image", "alibaba/qwen-image-3/edit"},
			Spec:    map[string]any{"resolutions": []string{"1K", "2K"}, "defaultResolution": "2K", "aspectRatios": imgRatios, "peMode": "prompt_extend"},
			Enabled: true, SortOrder: 205,
		},
		{
			ModelID: "qwen-image-2.1-turbo", DisplayName: "Qwen-Image-2.1-Turbo", Modality: "image", Vendor: "alibaba", ScopeType: "global", RegionNote: "云卡自建 · 4步极速", PEEnabled: true,
			Aliases: []string{"Qwen/Qwen-Image-2.1-Turbo", "Qwen-Image-2.1-Turbo", "qwen-image-2-1-turbo", "qwen-image-2.1", "qwen21"},
			Spec:    map[string]any{"resolutions": []string{"1K", "2K", "4K"}, "defaultResolution": "2K", "aspectRatios": cloudImgRatios, "qualities": []string{"low", "medium", "standard", "high", "hd", "max"}, "defaultQuality": "standard", "maxRefs": 4, "supportsRgba": true, "peMode": "prompt_extend"},
			Enabled: true, SortOrder: 206,
		},
		{
			ModelID: "flux.2-klein-4b", DisplayName: "FLUX.2-klein-4B", Modality: "image", Vendor: "flux", ScopeType: "global", RegionNote: "云卡自建 · 4步轻量化", PEEnabled: true,
			Aliases: []string{"flux2-klein-4b", "flux-klein-4b", "FLUX.2-klein-4B"},
			Spec:    map[string]any{"resolutions": []string{"1K", "2K", "4K"}, "defaultResolution": "2K", "aspectRatios": cloudImgRatios, "maxRefs": 4, "peMode": "system_pe"},
			Enabled: true, SortOrder: 207,
		},

		// ── 3. 视频生成模型（12 款）
		{
			ModelID: "gemini-omni-1.2-flash", DisplayName: "Gemini Omni 1.2 Flash", Modality: "video", Vendor: "google", ScopeType: "global", PEEnabled: true,
			Spec:    map[string]any{"resolutions": []string{"360P", "720P", "1080P", "4K"}, "defaultResolution": "1080P", "aspectRatios": []string{"16:9", "9:16"}, "durations": []int{3, 4, 5, 6, 8, 10, 12, 15}, "minDuration": 3, "maxDuration": 15, "defaultDuration": 5, "peMode": "system_pe"},
			Enabled: true, SortOrder: 210,
		},
		{
			ModelID: "wan3.0-video", DisplayName: "Wan 3.0", Modality: "video", Vendor: "alibaba", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"wan3", "wan3.0"},
			Spec:    map[string]any{"resolutions": []string{"480P", "720P", "1080P"}, "defaultResolution": "720P", "aspectRatios": vidAdaptiveRatios, "durations": []int{2, 4, 5, 8, 10, 15, 20, 30}, "minDuration": 2, "maxDuration": 30, "defaultDuration": 5, "peMode": "prompt_extend"},
			Enabled: true, SortOrder: 220,
		},
		{
			ModelID: "wan3.0-video-prime", DisplayName: "Wan 3.0 Prime", Modality: "video", Vendor: "alibaba", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"wan3-prime"},
			Spec:    map[string]any{"resolutions": []string{"480P", "720P", "1080P"}, "defaultResolution": "720P", "aspectRatios": vidAdaptiveRatios, "durations": []int{2, 4, 5, 8, 10, 15, 20, 30}, "minDuration": 2, "maxDuration": 30, "defaultDuration": 5, "peMode": "prompt_extend"},
			Enabled: true, SortOrder: 225,
		},
		{
			ModelID: "magi-2", DisplayName: "MAGI-2", Modality: "video", Vendor: "sandai", ScopeType: "global", FixedResolution: "1080P", RegionNote: "中国站 · 仅 1080P", PEEnabled: true,
			Aliases: []string{"MAGI-2", "magi2"},
			Spec:    map[string]any{"resolutions": []string{"1080P"}, "defaultResolution": "1080P", "aspectRatios": vidRatios, "durations": []int{4, 5, 8, 10, 15, 20, 30}, "minDuration": 4, "maxDuration": 30, "defaultDuration": 5, "peMode": "enhance_prompt"},
			Enabled: true, SortOrder: 230,
		},
		{
			ModelID: "kling-4.0", DisplayName: "Kling 4.0", Modality: "video", Vendor: "kuaishou", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"Kling 4.0", "kling-video-4.0"},
			Spec:    map[string]any{"resolutions": []string{"720P", "1080P"}, "defaultResolution": "1080P", "aspectRatios": []string{"16:9", "9:16", "1:1", "21:9", "adaptive"}, "durations": []int{3, 4, 5, 8, 10, 15, 20, 30}, "minDuration": 3, "maxDuration": 30, "defaultDuration": 5, "peMode": "system_pe"},
			Enabled: true, SortOrder: 235,
		},
		{
			ModelID: "minimax-h3-max", DisplayName: "MiniMax-H3-Max", Modality: "video", Vendor: "minimax", ScopeType: "global", RegionNote: "中国站 / 聚合", PEEnabled: true,
			Aliases: []string{"MiniMax-H3-Max", "MiniMax-H3", "minimax-h3", "h3"},
			Spec:    map[string]any{"resolutions": []string{"480P", "768P", "1080P"}, "defaultResolution": "768P", "aspectRatios": vidAdaptiveRatios, "durations": []int{4, 5, 6, 8, 10, 12, 15}, "minDuration": 4, "maxDuration": 15, "defaultDuration": 6, "peMode": "prompt_optimizer"},
			Enabled: true, SortOrder: 240,
		},
		{
			ModelID: "doubao-seedance-2.5-flash", DisplayName: "Seedance 2.5 Flash", Modality: "video", Vendor: "bytedance", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"seedance-2.5-flash", "doubao-seedance-2-5-flash-261115"},
			Spec:    map[string]any{"resolutions": []string{"480P", "720P"}, "defaultResolution": "720P", "aspectRatios": vidAdaptiveRatios, "durations": []int{4, 5, 8, 10, 15, 20, 30}, "minDuration": 4, "maxDuration": 30, "defaultDuration": 5, "peMode": "system_pe"},
			Enabled: true, SortOrder: 245,
		},
		{
			ModelID: "doubao-seedance-2.5", DisplayName: "Seedance 2.5", Modality: "video", Vendor: "bytedance", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"seedance-2.5", "seedance-2-5", "doubao-seedance-2-5-260628"},
			Spec:    map[string]any{"resolutions": []string{"480P", "720P", "1080P"}, "defaultResolution": "720P", "aspectRatios": vidAdaptiveRatios, "durations": []int{4, 5, 8, 10, 15, 20, 30}, "minDuration": 4, "maxDuration": 30, "defaultDuration": 5, "peMode": "system_pe"},
			Enabled: true, SortOrder: 250,
		},
		{
			ModelID: "doubao-seedance-2-0-260128", DisplayName: "Seedance 2.0", Modality: "video", Vendor: "bytedance", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"doubao-seedance-2.0", "seedance-2.0", "seedance-2-0"},
			Spec:    map[string]any{"resolutions": []string{"480P", "720P", "1080P", "4K"}, "defaultResolution": "720P", "aspectRatios": vidAdaptiveRatios, "durations": []int{4, 5, 8, 10, 12, 15}, "minDuration": 4, "maxDuration": 15, "defaultDuration": 5, "peMode": "system_pe"},
			Enabled: true, SortOrder: 255,
		},
		{
			ModelID: "doubao-seedance-2-0-fast-260128", DisplayName: "Seedance 2.0 Fast", Modality: "video", Vendor: "bytedance", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"doubao-seedance-2.0-fast", "seedance-2.0-fast", "seedance-2-0-fast"},
			Spec:    map[string]any{"resolutions": []string{"480P", "720P"}, "defaultResolution": "720P", "aspectRatios": vidAdaptiveRatios, "durations": []int{4, 5, 8, 10, 12, 15}, "minDuration": 4, "maxDuration": 15, "defaultDuration": 5, "peMode": "system_pe"},
			Enabled: true, SortOrder: 260,
		},
		{
			ModelID: "doubao-seedance-2.0-mini", DisplayName: "Seedance 2.0 Mini", Modality: "video", Vendor: "bytedance", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"doubao-seedance-2-0-mini", "doubao-seedance-2-0-mini-260615", "seedance-2.0-mini", "seedance-2-0-mini"},
			Spec:    map[string]any{"resolutions": []string{"480P", "720P"}, "defaultResolution": "720P", "aspectRatios": vidAdaptiveRatios, "durations": []int{4, 5, 8, 10, 12, 15}, "minDuration": 4, "maxDuration": 15, "defaultDuration": 5, "peMode": "system_pe"},
			Enabled: true, SortOrder: 265,
		},
		{
			ModelID: "viduq4-preview", DisplayName: "Vidu Q4", Modality: "video", Vendor: "vidu", ScopeType: "global", PEEnabled: true,
			Aliases: []string{"vidu-q4", "viduq4", "vidu-q4-preview"},
			Spec:    map[string]any{"resolutions": []string{"540P", "720P", "1080P", "2K", "4K"}, "defaultResolution": "720P", "aspectRatios": []string{"16:9", "9:16", "1:1", "4:3", "3:4"}, "durations": []int{3, 4, 5, 6, 8, 10, 12, 16}, "minDuration": 3, "maxDuration": 16, "defaultDuration": 5, "peMode": "is_rec"},
			Enabled: true, SortOrder: 270,
		},

		// ── 4. 语音合成模型（2 款）
		{
			ModelID: "speech-2.8-hd", DisplayName: "MiniMax Speech 2.8 HD", Modality: "audio", Vendor: "minimax", ScopeType: "global", RegionNote: "Comfly / MiniMax 官方", PEEnabled: false,
			Aliases: []string{"speech-2.8-turbo", "speech-2.6-hd", "speech-2.6-turbo", "speech-02-hd", "minimax/speech-2.8-hd", "minimax/speech-2.6-hd"},
			Spec:    map[string]any{"formats": []string{"mp3", "wav", "flac"}, "defaultFormat": "mp3", "supportsSubtitle": true, "sampleRates": []int{16000, 24000, 32000, 44100}},
			Enabled: true, SortOrder: 310,
		},
		{
			ModelID: "doubao-seed-tts-2.0", DisplayName: "豆包 Seed-TTS 2.0", Modality: "audio", Vendor: "bytedance", ScopeType: "global", RegionNote: "火山引擎官方语音", PEEnabled: false,
			Aliases: []string{"seed-tts-2.0", "volcano_tts", "doubao-tts", "doubao-seed-tts"},
			Spec:    map[string]any{"formats": []string{"mp3", "wav", "ogg_opus"}, "defaultFormat": "mp3", "supportsSubtitle": true, "sampleRates": []int{16000, 24000, 32000}},
			Enabled: true, SortOrder: 320,
		},
	}
}

// EnsureBuiltinCatalog 幂等对齐内置主力模型目录，删除不在白名单内的旧版 global 模型并保留现有启用与 PE 状态
func EnsureBuiltinCatalog(st *store.Store) error {
	existing, err := st.ListAiModels()
	if err != nil {
		return err
	}
	builtin := BuiltinCoreModels()
	builtinMap := make(map[string]model.AiModelCatalogItem, len(builtin))
	for _, b := range builtin {
		builtinMap[strings.ToLower(b.ModelID)] = b
	}

	existingByLower := make(map[string]model.AiModelCatalogItem, len(existing))
	for _, cur := range existing {
		key := strings.ToLower(strings.TrimSpace(cur.ModelID))
		if _, allowed := builtinMap[key]; !allowed {
			if strings.TrimSpace(cur.ScopeType) == "" || cur.ScopeType == "global" {
				_ = st.DeleteAiModel(cur.ID)
			}
			continue
		}
		existingByLower[key] = cur
	}

	for _, b := range builtin {
		key := strings.ToLower(strings.TrimSpace(b.ModelID))
		if cur, ok := existingByLower[key]; ok {
			b.ID = cur.ID
			b.Enabled = cur.Enabled
			b.PEEnabled = cur.PEEnabled
			if strings.TrimSpace(cur.RegionNote) != "" && b.RegionNote == "" {
				b.RegionNote = cur.RegionNote
			}
			if len(cur.PreferredSiteIDs) > 0 {
				b.PreferredSiteIDs = append([]int64(nil), cur.PreferredSiteIDs...)
				b.PreferredSiteID = cur.PreferredSiteIDs[0]
			}
		}
		if _, err := st.SaveAiModel(b); err != nil {
			return err
		}
	}
	return nil
}

// CanonicalizeModelInput 根据核心目录别名解析规范 ModelID（未知模型原样透传）
func CanonicalizeModelInput(raw string, catalog []model.AiModelCatalogItem) (canonical string, item *model.AiModelCatalogItem) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	for i := range catalog {
		m := &catalog[i]
		if strings.ToLower(m.ModelID) == lower {
			return m.ModelID, m
		}
		for _, alias := range m.Aliases {
			if strings.ToLower(strings.TrimSpace(alias)) == lower {
				return m.ModelID, m
			}
		}
	}
	// 硬编码高频别名兜底
	builtinAlias := map[string]string{
		"wan3":                             "wan3.0-video",
		"wan3.0":                           "wan3.0-video",
		"wan3-prime":                       "wan3.0-video-prime",
		"seedance-2.5":                     "doubao-seedance-2.5",
		"seedance-2-5":                     "doubao-seedance-2.5",
		"doubao-seedance-2-5-260628":       "doubao-seedance-2.5",
		"seedance-2.5-flash":               "doubao-seedance-2.5-flash",
		"doubao-seedance-2-5-flash-261115": "doubao-seedance-2.5-flash",
		"seedance-2-0":                     "doubao-seedance-2-0-260128",
		"seedance-2.0":                     "doubao-seedance-2-0-260128",
		"doubao-seedance-2.0":              "doubao-seedance-2-0-260128",
		"seedance-2-0-fast":                "doubao-seedance-2-0-fast-260128",
		"seedance-2.0-fast":                "doubao-seedance-2-0-fast-260128",
		"doubao-seedance-2.0-fast":         "doubao-seedance-2-0-fast-260128",
		"seedance-2-0-mini":                "doubao-seedance-2.0-mini",
		"seedance-2.0-mini":                "doubao-seedance-2.0-mini",
		"doubao-seedance-2-0-mini":         "doubao-seedance-2.0-mini",
		"doubao-seedance-2-0-mini-260615":  "doubao-seedance-2.0-mini",
		"minimax-h3":                       "minimax-h3-max",
		"h3":                               "minimax-h3-max",
		"minimax-h3-max":                   "minimax-h3-max",
		"kling-video-4.0":                  "kling-4.0",
		"vidu-q4":                          "viduq4-preview",
		"viduq4":                           "viduq4-preview",
		"vidu-q4-preview":                  "viduq4-preview",
		"nano-banana-3":                    "gemini-nano-banana-3",
		"nano-banana-3-2k":                 "gemini-nano-banana-3-2k",
		"nano-banana-3-4k":                 "gemini-nano-banana-3-4k",
		"nano-banana-3-8k":                 "gemini-nano-banana-3-8k",
		"nano-banana-2.1":                  "gemini-nano-banana-2.1",
		"nano-banana-2.1-2k":               "gemini-nano-banana-2.1-2k",
		"nano-banana-2.1-4k":               "gemini-nano-banana-2.1-4k",
		"doubao-seedream-5-5":              "seedream-v5.5",
		"doubao-seedream-5-5-261028":       "seedream-v5.5",
		"seedream-v5-flash":                "doubao-seedream-5-0-flash-260915",
		"seedream-5.0-flash":               "doubao-seedream-5-0-flash-260915",
		"dola-seedream-5.0-flash":          "doubao-seedream-5-0-flash-260915",
		"deepseek-v4.1-flash":              "deepseek-v4.1-flash-1017",
		"magi2":                            "magi-2",
		"moss":                             "moss-image-sft",
		"moss-image":                       "moss-image-sft",
		"qwen-image-2.1":                   "qwen-image-2.1-turbo",
		"qwen21":                           "qwen-image-2.1-turbo",
		"flux2-klein-4b":                   "flux.2-klein-4b",
		"flux-klein-4b":                    "flux.2-klein-4b",
		"speech-2.8-turbo":                 "speech-2.8-hd",
		"speech-2.6-hd":                    "speech-2.8-hd",
		"speech-02-hd":                     "speech-2.8-hd",
		"minimax/speech-2.8-hd":            "speech-2.8-hd",
		"seed-tts-2.0":                     "doubao-seed-tts-2.0",
		"volcano_tts":                      "doubao-seed-tts-2.0",
		"doubao-tts":                       "doubao-seed-tts-2.0",
	}
	if mapped, ok := builtinAlias[lower]; ok {
		for i := range catalog {
			if strings.EqualFold(catalog[i].ModelID, mapped) {
				return catalog[i].ModelID, &catalog[i]
			}
		}
		return mapped, nil
	}
	return trimmed, nil
}

// IsGptImageModel 判断是否为 gpt-image 系列模型
func IsGptImageModel(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return strings.Contains(lower, "gpt-image")
}

// IsSeedream55Model 判断是否为 Seedream 5 系列模型（含 5.5 与 5.0 Flash）
func IsSeedream55Model(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return strings.Contains(lower, "seedream")
}

// ResolveGptImageSize 按分辨率档位（1K/2K/4K）与画幅比例返回 GPT-Image 安全像素尺寸（4K 严守边长<=3840、16px倍数、总像素<=8,294,400）
func ResolveGptImageSize(aspectRatio, resolution string) string {
	ar := strings.TrimSpace(aspectRatio)
	tier := strings.ToUpper(strings.TrimSpace(resolution))
	switch tier {
	case "1K", "LOW":
		table1K := map[string]string{
			"16:9": "1536x864",
			"9:16": "864x1536",
			"21:9": "1536x640",
			"9:21": "640x1536",
			"3:2":  "1536x1024",
			"2:3":  "1024x1536",
			"4:3":  "1280x960",
			"3:4":  "960x1280",
			"4:5":  "1024x1280",
			"5:4":  "1280x1024",
			"1:1":  "1024x1024",
		}
		if sz, ok := table1K[ar]; ok {
			return sz
		}
		return "1024x1024"
	case "2K", "MEDIUM":
		table2K := map[string]string{
			"16:9": "2048x1152",
			"9:16": "1152x2048",
			"21:9": "2048x864",
			"9:21": "864x2048",
			"3:2":  "2048x1360",
			"2:3":  "1360x2048",
			"4:3":  "2048x1536",
			"3:4":  "1536x2048",
			"4:5":  "1632x2048",
			"5:4":  "2048x1632",
			"1:1":  "2048x2048",
		}
		if sz, ok := table2K[ar]; ok {
			return sz
		}
		return "2048x2048"
	default:
		return ResolveGptImage4KSize(ar)
	}
}

// ResolveGptImage4KSize 返回符合 GPT-Image 4K 规格（边长<=3840、16px倍数、总像素<=8,294,400）的像素尺寸
func ResolveGptImage4KSize(aspectRatio string) string {
	table := map[string]string{
		"16:9": "3840x2160",
		"9:16": "2160x3840",
		"21:9": "3840x1648",
		"9:21": "1648x3840",
		"3:2":  "3456x2304",
		"2:3":  "2304x3456",
		"4:3":  "3200x2400",
		"3:4":  "2400x3200",
		"4:5":  "2560x3200",
		"5:4":  "3200x2560",
		"1:1":  "2880x2880",
	}
	ar := strings.TrimSpace(aspectRatio)
	if sz, ok := table[ar]; ok {
		return sz
	}
	return "2880x2880"
}

// ResolveSeedreamSize 按分辨率档位（1K / 2K / 4K）与通道类型返回 Seedream 像素尺寸
func ResolveSeedreamSize(aspectRatio, resolution string, isArkOfficial bool) string {
	ar := strings.TrimSpace(aspectRatio)
	tier := strings.ToUpper(strings.TrimSpace(resolution))
	if tier == "1K" {
		table1K := map[string]string{
			"1:1":  "1024x1024",
			"16:9": "1280x720",
			"9:16": "720x1280",
			"4:3":  "1152x864",
			"3:4":  "864x1152",
			"3:2":  "1248x832",
			"2:3":  "832x1248",
			"21:9": "1512x648",
		}
		if sz, ok := table1K[ar]; ok {
			return sz
		}
		return "1024x1024"
	}
	if tier == "4K" {
		// 4K 档位：均为 16 倍数且总像素 <= 8,294,400（满足 Seedream 5.5 4K 及 Comfly/火山方舟规范）
		table4K := map[string]string{
			"1:1":  "2880x2880",
			"16:9": "3840x2160",
			"9:16": "2160x3840",
			"4:3":  "3264x2448",
			"3:4":  "2448x3264",
			"3:2":  "3456x2304",
			"2:3":  "2304x3456",
			"21:9": "3840x1648",
		}
		if sz, ok := table4K[ar]; ok {
			return sz
		}
		return "2880x2880"
	}
	return ResolveSeedream2KSize(ar, isArkOfficial)
}

// ResolveJdFourGridImageSize 返回京东种草 2x2 四宫格满像素尺寸（3:4 主流四宫格专用，确保单切图分辨率最大化）
func ResolveJdFourGridImageSize(modelID, aspectRatio string) string {
	ar := strings.TrimSpace(aspectRatio)
	if ar == "" {
		ar = "3:4"
	}
	low := strings.ToLower(strings.TrimSpace(modelID))
	switch {
	case IsSeedream55Model(low):
		// 实测 Comfly seedream-v5-flash 锁定 2K (1728x2304)；
		// seedream-v5.5 四宫格默认锁定 ≤463万像素省钱黄金档 1856x2480（4,602,880px，单格约 924x1232，Comfly 实扣 ¥0.351 较 2448x3264 直省 42.7%）
		if strings.Contains(low, "flash") {
			if ar == "3:4" {
				return "1728x2304"
			}
			return ResolveSeedream2KSize(ar, true)
		}
		if ar == "3:4" {
			return "1856x2480"
		}
		return ResolveSeedreamSize(ar, "2K", true)
	case IsGptImageModel(low):
		if ar == "3:4" {
			// 2480*3312 = 8,213,760 <= 8,294,400，且为 16 倍数，切 4 张每张可达 ~1240x1656
			return "2480x3312"
		}
		return ResolveGptImage4KSize(ar)
	case strings.Contains(low, "gemini") || strings.Contains(low, "nano-banana"):
		// Gemini Nano Banana 4K/8K 由 aspect_ratio + image_size(4K/8K) 原生直出（4K=3504x4672，8K=7008x9344）
		return ""
	default:
		if ar == "3:4" {
			return "2448x3264"
		}
		return ResolveSeedreamSize(ar, "4K", false)
	}
}

// ResolveSeedream2KSize 返回 Seedream 5.5 的 2K 像素尺寸
func ResolveSeedream2KSize(aspectRatio string, isArkOfficial bool) string {
	ar := strings.TrimSpace(aspectRatio)
	if isArkOfficial {
		arkTable := map[string]string{
			"1:1":  "2048x2048",
			"16:9": "2560x1440",
			"9:16": "1440x2560",
			"4:3":  "2304x1728",
			"3:4":  "1728x2304",
			"3:2":  "2496x1664",
			"2:3":  "1664x2496",
			"21:9": "2940x1260",
		}
		if sz, ok := arkTable[ar]; ok {
			return sz
		}
		return "2048x2048"
	}
	// 聚合网关单边限制 <= 2048
	relayTable := map[string]string{
		"1:1":  "2048x2048",
		"16:9": "2048x1152",
		"9:16": "1152x2048",
		"4:3":  "2048x1536",
		"3:4":  "1536x2048",
		"3:2":  "2048x1360",
		"2:3":  "1360x2048",
	}
	if sz, ok := relayTable[ar]; ok {
		return sz
	}
	return "2048x2048"
}

func VideoFamily(modelID string) string {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	switch {
	case lower == "magi-2" || lower == "magi2":
		return "sandai"
	case strings.Contains(lower, "seedance"):
		return "seedance"
	case strings.Contains(lower, "wan"):
		return "wan"
	case strings.Contains(lower, "minimax") || lower == "h3":
		return "minimax"
	case strings.Contains(lower, "kling"):
		return "kling"
	case strings.Contains(lower, "vidu"):
		return "vidu"
	case strings.Contains(lower, "omni"):
		return "omni"
	default:
		return "generic_video"
	}
}

// SupportedVideoResolutions 返回视频模型支持的分辨率档位（仅 magi-2 固定 1080P，其余模型支持多档位）
func SupportedVideoResolutions(canonical string, meta *model.AiModelCatalogItem) []string {
	family := VideoFamily(canonical)
	if family == "sandai" {
		return []string{"1080P"}
	}
	if meta != nil && meta.Spec != nil {
		if rawList, ok := meta.Spec["resolutions"]; ok {
			var parsed []string
			switch v := rawList.(type) {
			case []string:
				for _, s := range v {
					if u := strings.ToUpper(strings.TrimSpace(s)); u != "" {
						parsed = append(parsed, u)
					}
				}
			case []any:
				for _, item := range v {
					if u := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(strings.Trim(strings.TrimSpace(asString(item)), `"`), " ", ""))); u != "" {
						parsed = append(parsed, u)
					}
				}
			}
			if len(parsed) > 0 {
				return parsed
			}
		}
	}
	if meta != nil && strings.TrimSpace(meta.FixedResolution) != "" {
		return []string{strings.ToUpper(strings.TrimSpace(meta.FixedResolution))}
	}
	lower := strings.ToLower(strings.TrimSpace(canonical))
	switch family {
	case "seedance":
		if strings.Contains(lower, "fast") || strings.Contains(lower, "mini") || strings.Contains(lower, "2.5-flash") {
			return []string{"480P", "720P"}
		}
		if strings.Contains(lower, "2-0-260128") || strings.Contains(lower, "2.0") {
			return []string{"480P", "720P", "1080P", "4K"}
		}
		return []string{"480P", "720P", "1080P"}
	case "wan":
		return []string{"480P", "720P", "1080P"}
	case "minimax":
		return []string{"480P", "768P", "1080P"}
	case "kling":
		return []string{"720P", "1080P"}
	case "vidu":
		return []string{"540P", "720P", "1080P", "2K", "4K"}
	case "omni":
		return []string{"360P", "720P", "1080P", "4K"}
	default:
		return []string{"480P", "720P", "1080P"}
	}
}

// NormalizeVideoResolutionForModel 根据视频模型支持的分辨率清单规整目标分辨率（magi-2 恒定 1080P）
func NormalizeVideoResolutionForModel(canonical, raw string, meta *model.AiModelCatalogItem) string {
	supported := SupportedVideoResolutions(canonical, meta)
	u := strings.ToUpper(strings.TrimSpace(raw))
	if u == "768P" && VideoFamily(canonical) == "minimax" && !slices.Contains(supported, "768P") {
		u = "720P"
	}
	if u != "" && slices.Contains(supported, u) {
		return u
	}
	if meta != nil && meta.Spec != nil {
		if defRes := strings.ToUpper(strings.TrimSpace(asString(meta.Spec["defaultResolution"]))); defRes != "" && slices.Contains(supported, defRes) {
			return defRes
		}
	}
	if slices.Contains(supported, "720P") {
		return "720P"
	}
	if len(supported) > 0 {
		return supported[0]
	}
	return "1080P"
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func AllowedVideoRatios(family string) []string {
	if family == "omni" {
		return []string{"16:9", "9:16"}
	}
	if family == "vidu" {
		return []string{"16:9", "9:16", "1:1", "4:3", "3:4"}
	}
	if family == "sandai" || family == "minimax" {
		return []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"}
	}
	return []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"}
}

func NormalizeVideoRatio(family, ratio string) string {
	r := strings.TrimSpace(ratio)
	allowed := AllowedVideoRatios(family)
	if slices.Contains(allowed, r) {
		return r
	}
	return "16:9"
}
