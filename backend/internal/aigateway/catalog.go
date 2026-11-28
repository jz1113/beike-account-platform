package aigateway

import (
	"slices"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// BuiltinCoreModels 返回本平台默认预置的全模态核心模型目录
func BuiltinCoreModels() []model.AiModelCatalogItem {
	return []model.AiModelCatalogItem{
		// 1. 大语言多模态模型
		{
			ModelID:     "gpt-6.2-sol",
			DisplayName: "GPT-6.2 Sol",
			Modality:    "multimodal",
			Vendor:      "openai",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{"gpt-6.2-sol"},
			Spec:        map[string]any{"supportsVision": true, "supportsTools": true, "peMode": "system_pe"},
			Enabled:     true,
			SortOrder:   10,
		},
		{
			ModelID:     "claude-haiku-5-5",
			DisplayName: "Claude Haiku 5.5",
			Modality:    "multimodal",
			Vendor:      "anthropic",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{"claude-haiku-5.5"},
			Spec:        map[string]any{"supportsVision": true, "supportsTools": true, "peMode": "system_pe"},
			Enabled:     true,
			SortOrder:   20,
		},
		{
			ModelID:     "gemini-4-hydrogen",
			DisplayName: "Gemini 4 Hydrogen",
			Modality:    "multimodal",
			Vendor:      "google",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{"gemini-4-hydrogen"},
			Spec:        map[string]any{"supportsVision": true, "supportsTools": true, "peMode": "system_pe"},
			Enabled:     true,
			SortOrder:   30,
		},
		{
			ModelID:     "deepseek-v4.1-flash-1017",
			DisplayName: "DeepSeek V4.1 Flash 1017",
			Modality:    "multimodal",
			Vendor:      "deepseek",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{"deepseek-v4.1-flash"},
			Spec:        map[string]any{"supportsVision": true, "supportsTools": true, "peMode": "system_pe"},
			Enabled:     true,
			SortOrder:   40,
		},

		// 2. 绘图模型（支持 1K / 2K / 4K 多档分辨率与画幅比例配置；项目默认可选按需覆盖）
		{
			ModelID:     "gpt-image-2.6-sunburst",
			DisplayName: "GPT-Image-2.6 Sunburst",
			Modality:    "image",
			Vendor:      "openai",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{},
			Spec: map[string]any{
				"resolutions":        []string{"1K", "2K", "4K"},
				"defaultResolution":  "4K",
				"qualities":          []string{"high", "medium", "low"},
				"defaultQuality":     "high",
				"aspectRatios":       []string{"1:1", "3:4", "4:3", "9:16", "16:9", "2:3", "3:2", "4:5", "5:4", "21:9"},
				"defaultAspectRatio": "3:4",
				"supportsEdits":      true,
				"maxRefs":            16,
				"peMode":             "gateway_pe",
			},
			Enabled:   true,
			SortOrder: 110,
		},
		{
			ModelID:     "gpt-image-2.6-flare",
			DisplayName: "GPT-Image-2.6 Flare",
			Modality:    "image",
			Vendor:      "openai",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{},
			Spec: map[string]any{
				"resolutions":        []string{"1K", "2K", "4K"},
				"defaultResolution":  "4K",
				"qualities":          []string{"high", "medium", "low"},
				"defaultQuality":     "high",
				"aspectRatios":       []string{"1:1", "3:4", "4:3", "9:16", "16:9", "2:3", "3:2", "4:5", "5:4", "21:9"},
				"defaultAspectRatio": "3:4",
				"supportsEdits":      true,
				"maxRefs":            16,
				"peMode":             "gateway_pe",
			},
			Enabled:   true,
			SortOrder: 120,
		},
		{
			ModelID:     "gpt-image-2.5-sunburst",
			DisplayName: "GPT-Image-2.5 Sunburst",
			Modality:    "image",
			Vendor:      "openai",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{},
			Spec: map[string]any{
				"resolutions":        []string{"1K", "2K", "4K"},
				"defaultResolution":  "4K",
				"qualities":          []string{"high", "medium", "low"},
				"defaultQuality":     "high",
				"aspectRatios":       []string{"1:1", "3:4", "4:3", "9:16", "16:9", "2:3", "3:2", "4:5", "5:4", "21:9"},
				"defaultAspectRatio": "3:4",
				"supportsEdits":      true,
				"maxRefs":            16,
				"peMode":             "gateway_pe",
			},
			Enabled:   true,
			SortOrder: 130,
		},
		{
			ModelID:     "gpt-image-2.5-flare",
			DisplayName: "GPT-Image-2.5 Flare",
			Modality:    "image",
			Vendor:      "openai",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{},
			Spec: map[string]any{
				"resolutions":        []string{"1K", "2K", "4K"},
				"defaultResolution":  "4K",
				"qualities":          []string{"high", "medium", "low"},
				"defaultQuality":     "high",
				"aspectRatios":       []string{"1:1", "3:4", "4:3", "9:16", "16:9", "2:3", "3:2", "4:5", "5:4", "21:9"},
				"defaultAspectRatio": "3:4",
				"supportsEdits":      true,
				"maxRefs":            16,
				"peMode":             "gateway_pe",
			},
			Enabled:   true,
			SortOrder: 140,
		},
		{
			ModelID:     "gpt-image-2",
			DisplayName: "GPT-Image-2",
			Modality:    "image",
			Vendor:      "openai",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{"gpt-image-2-all"},
			Spec: map[string]any{
				"resolutions":        []string{"1K", "2K", "4K"},
				"defaultResolution":  "4K",
				"qualities":          []string{"high", "medium", "low"},
				"defaultQuality":     "high",
				"aspectRatios":       []string{"1:1", "3:4", "4:3", "9:16", "16:9", "2:3", "3:2", "4:5", "5:4", "21:9"},
				"defaultAspectRatio": "3:4",
				"supportsEdits":      true,
				"maxRefs":            16,
				"peMode":             "gateway_pe",
			},
			Enabled:   true,
			SortOrder: 150,
		},
		{
			ModelID:     "seedream-v5.5",
			DisplayName: "Seedream 5.5",
			Modality:    "image",
			Vendor:      "bytedance",
			ScopeType:   "global",
			PEEnabled:   true,
			Aliases:     []string{"doubao-seedream-5-5-261028", "doubao-seedream-5-5"},
			Spec: map[string]any{
				"resolutions":        []string{"1K", "2K"},
				"defaultResolution":  "2K",
				"aspectRatios":       []string{"1:1", "3:4", "4:3", "9:16", "16:9", "2:3", "3:2", "21:9"},
				"defaultAspectRatio": "3:4",
				"supportsEdits":      true,
				"maxRefs":            10,
				"peMode":             "optimize_prompt_options+gateway_pe",
			},
			Enabled:   true,
			SortOrder: 160,
		},

		// 3. 视频模型（仅 MAGI-2 固定 1080P，其余视频模型按官方支持 480P / 720P / 1080P / 4K 多档分辨率）
		{
			ModelID:         "magi-2",
			DisplayName:     "MAGI-2（Sand AI）",
			Modality:        "video",
			Vendor:          "sandai",
			ScopeType:       "global",
			FixedResolution: "1080P",
			RegionNote:      "中国站 (api.sandai.cn)",
			PEEnabled:       true,
			Aliases:         []string{"magi2"},
			Spec: map[string]any{
				"resolutions":        []string{"1080P"},
				"defaultResolution":  "1080P",
				"aspectRatios":       []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"},
				"defaultAspectRatio": "16:9",
				"durations":          []int{4, 5, 6, 8, 10, 12, 15, 20, 30},
				"minDuration":        4,
				"maxDuration":        30,
				"defaultDuration":    5,
				"peMode":             "enhance_prompt",
			},
			Enabled:   true,
			SortOrder: 210,
		},
		{
			ModelID:    "doubao-seedance-2.5",
			DisplayName: "Seedance 2.5",
			Modality:   "video",
			Vendor:     "bytedance",
			ScopeType:  "global",
			RegionNote: "中国站",
			PEEnabled:  true,
			Aliases:    []string{"seedance-2.5", "seedance-2-5", "doubao-seedance-2-5-260628"},
			Spec: map[string]any{
				"resolutions":        []string{"480P", "720P", "1080P"},
				"defaultResolution":  "720P",
				"aspectRatios":       []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"},
				"defaultAspectRatio": "9:16",
				"durations":          []int{4, 5, 6, 8, 10, 12, 15, 20, 30},
				"minDuration":        4,
				"maxDuration":        30,
				"defaultDuration":    5,
				"peMode":             "gateway_pe",
			},
			Enabled:   true,
			SortOrder: 220,
		},
		{
			ModelID:    "doubao-seedance-2-0-260128",
			DisplayName: "Seedance 2.0 标准版",
			Modality:   "video",
			Vendor:     "bytedance",
			ScopeType:  "global",
			RegionNote: "中国站",
			PEEnabled:  true,
			Aliases:    []string{"seedance-2-0", "seedance-2.0", "doubao-seedance-2.0"},
			Spec: map[string]any{
				"resolutions":        []string{"480P", "720P", "1080P", "4K"},
				"defaultResolution":  "720P",
				"aspectRatios":       []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"},
				"defaultAspectRatio": "9:16",
				"durations":          []int{4, 5, 6, 8, 10, 12, 15},
				"minDuration":        4,
				"maxDuration":        15,
				"defaultDuration":    5,
				"peMode":             "gateway_pe",
			},
			Enabled:   true,
			SortOrder: 230,
		},
		{
			ModelID:    "doubao-seedance-2-0-fast-260128",
			DisplayName: "Seedance 2.0 Fast",
			Modality:   "video",
			Vendor:     "bytedance",
			ScopeType:  "global",
			RegionNote: "中国站",
			PEEnabled:  true,
			Aliases:    []string{"seedance-2-0-fast", "seedance-2.0-fast"},
			Spec: map[string]any{
				"resolutions":        []string{"480P", "720P"},
				"defaultResolution":  "720P",
				"aspectRatios":       []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"},
				"defaultAspectRatio": "9:16",
				"durations":          []int{4, 5, 6, 8, 10, 12, 15},
				"minDuration":        4,
				"maxDuration":        15,
				"defaultDuration":    5,
				"peMode":             "gateway_pe",
			},
			Enabled:   true,
			SortOrder: 240,
		},
		{
			ModelID:    "doubao-seedance-2.0-mini",
			DisplayName: "Seedance 2.0 Mini",
			Modality:   "video",
			Vendor:     "bytedance",
			ScopeType:  "global",
			RegionNote: "中国站",
			PEEnabled:  true,
			Aliases:    []string{"seedance-2-0-mini", "seedance-2.0-mini", "doubao-seedance-2-0-mini-260615"},
			Spec: map[string]any{
				"resolutions":        []string{"480P", "720P"},
				"defaultResolution":  "720P",
				"aspectRatios":       []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"},
				"defaultAspectRatio": "9:16",
				"durations":          []int{4, 5, 6, 8, 10, 12, 15},
				"minDuration":        4,
				"maxDuration":        15,
				"defaultDuration":    5,
				"peMode":             "gateway_pe",
			},
			Enabled:   true,
			SortOrder: 250,
		},
		{
			ModelID:    "wan3.0-video",
			DisplayName: "Wan 3.0（通义万相）",
			Modality:   "video",
			Vendor:     "alibaba",
			ScopeType:  "global",
			RegionNote: "中国站",
			PEEnabled:  true,
			Aliases:    []string{"wan3", "wan3.0", "wan-3.0"},
			Spec: map[string]any{
				"resolutions":        []string{"480P", "720P", "1080P"},
				"defaultResolution":  "720P",
				"aspectRatios":       []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"},
				"defaultAspectRatio": "16:9",
				"durations":          []int{2, 5, 8, 10, 15, 20, 30},
				"minDuration":        2,
				"maxDuration":        30,
				"defaultDuration":    5,
				"peMode":             "prompt_extend",
			},
			Enabled:   true,
			SortOrder: 260,
		},
		{
			ModelID:    "wan3.0-video-prime",
			DisplayName: "Wan 3.0 Prime（高速版）",
			Modality:   "video",
			Vendor:     "alibaba",
			ScopeType:  "global",
			RegionNote: "中国站",
			PEEnabled:  true,
			Aliases:    []string{"wan3-prime"},
			Spec: map[string]any{
				"resolutions":        []string{"480P", "720P", "1080P"},
				"defaultResolution":  "720P",
				"aspectRatios":       []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9", "adaptive"},
				"defaultAspectRatio": "16:9",
				"durations":          []int{2, 5, 8, 10, 15, 20, 30},
				"minDuration":        2,
				"maxDuration":        30,
				"defaultDuration":    5,
				"peMode":             "prompt_extend",
			},
			Enabled:   true,
			SortOrder: 265,
		},
		{
			ModelID:    "MiniMax-H3",
			DisplayName: "MiniMax-H3",
			Modality:   "video",
			Vendor:     "minimax",
			ScopeType:  "global",
			RegionNote: "中国站",
			PEEnabled:  true,
			Aliases:    []string{"minimax-h3", "h3"},
			Spec: map[string]any{
				"resolutions":        []string{"720P", "1080P"},
				"defaultResolution":  "720P",
				"aspectRatios":       []string{"16:9", "9:16", "1:1", "4:3", "3:4", "21:9"},
				"defaultAspectRatio": "16:9",
				"durations":          []int{4, 5, 6, 8, 10, 12, 15},
				"minDuration":        4,
				"maxDuration":        15,
				"defaultDuration":    6,
				"peMode":             "prompt_optimizer",
			},
			Enabled:   true,
			SortOrder: 270,
		},
	}
}

// EnsureBuiltinCatalog 首次灌入核心模型，并将旧版硬编码单分辨率条目幂等升级为多档分辨率规格（不复活已删模型）
func EnsureBuiltinCatalog(st *store.Store) error {
	existing, err := st.ListAiModels()
	if err != nil {
		return err
	}
	builtin := BuiltinCoreModels()
	if len(existing) == 0 {
		for _, item := range builtin {
			if _, err := st.SaveAiModel(item); err != nil {
				return err
			}
		}
		return nil
	}
	builtinMap := make(map[string]model.AiModelCatalogItem, len(builtin))
	for _, b := range builtin {
		builtinMap[strings.ToLower(b.ModelID)] = b
	}
	for _, cur := range existing {
		if cur.Spec != nil && cur.Spec["resolutions"] != nil {
			continue
		}
		b, ok := builtinMap[strings.ToLower(cur.ModelID)]
		if !ok {
			continue
		}
		if cur.Modality == "image" || cur.Modality == "video" {
			cur.FixedResolution = b.FixedResolution
			cur.FixedQuality = b.FixedQuality
			if strings.TrimSpace(cur.RegionNote) == "" {
				cur.RegionNote = b.RegionNote
			}
			cur.Spec = b.Spec
			_, _ = st.SaveAiModel(cur)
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
		"wan3":                          "wan3.0-video",
		"wan3.0":                        "wan3.0-video",
		"wan3-prime":                    "wan3.0-video-prime",
		"seedance-2.5":                  "doubao-seedance-2.5",
		"seedance-2-5":                  "doubao-seedance-2.5",
		"doubao-seedance-2-5-260628":    "doubao-seedance-2.5",
		"seedance-2-0":                  "doubao-seedance-2-0-260128",
		"seedance-2.0":                  "doubao-seedance-2-0-260128",
		"seedance-2-0-fast":             "doubao-seedance-2-0-fast-260128",
		"seedance-2.0-fast":             "doubao-seedance-2-0-fast-260128",
		"seedance-2-0-mini":             "doubao-seedance-2.0-mini",
		"seedance-2.0-mini":             "doubao-seedance-2.0-mini",
		"doubao-seedance-2-0-mini-260615": "doubao-seedance-2.0-mini",
		"minimax-h3":                    "MiniMax-H3",
		"h3":                            "MiniMax-H3",
		"doubao-seedream-5-5":           "seedream-v5.5",
		"doubao-seedream-5-5-261028":    "seedream-v5.5",
		"deepseek-v4.1-flash":           "deepseek-v4.1-flash-1017",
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

// IsSeedream55Model 判断是否为 seedream-v5.5（含系列兼容）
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
	return ResolveSeedream2KSize(ar, isArkOfficial)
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
	// 聚合网关（如 Comfly）单边限制 <= 2048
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
	default:
		return "generic_video"
	}
}

// SupportedVideoResolutions 返回视频模型支持的分辨率档位（仅 magi-2 固定 1080P，其余模型支持 480P / 720P / 1080P / 4K 等多档位）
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
		if strings.Contains(lower, "fast") || strings.Contains(lower, "mini") {
			return []string{"480P", "720P"}
		}
		if strings.Contains(lower, "2-0-260128") || strings.Contains(lower, "2.0") {
			return []string{"480P", "720P", "1080P", "4K"}
		}
		return []string{"480P", "720P", "1080P"}
	case "wan":
		return []string{"480P", "720P", "1080P"}
	case "minimax":
		return []string{"720P", "1080P"}
	default:
		return []string{"480P", "720P", "1080P"}
	}
}

// NormalizeVideoResolutionForModel 根据视频模型支持的分辨率清单规整目标分辨率（magi-2 恒定 1080P）
func NormalizeVideoResolutionForModel(canonical, raw string, meta *model.AiModelCatalogItem) string {
	supported := SupportedVideoResolutions(canonical, meta)
	u := strings.ToUpper(strings.TrimSpace(raw))
	if u == "768P" && VideoFamily(canonical) == "minimax" {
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
