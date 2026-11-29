package gateway

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

func arkSeedreamSize(model, size string) (string, int) {
	id := strings.ToLower(strings.TrimSpace(model))
	var minPixels, maxPixels int64 = 3686400, 16777216
	maxRefs := 14
	allowed := "2K 4K"
	switch {
	case id == "seedream-v5.5", id == "doubao-seedream-5-5", strings.HasPrefix(id, "doubao-seedream-5-5-"),
		strings.HasPrefix(id, "doubao-seedream-5-0-pro-"), strings.HasPrefix(id, "doubao-seedream-5-0-flash-"):
		minPixels, maxPixels, maxRefs, allowed = 921600, 4624220, 10, "1K 1.5K 2K"
	case strings.HasPrefix(id, "doubao-seedream-5-0-"):
		allowed = "2K 3K 4K"
	case strings.HasPrefix(id, "doubao-seedream-4-0-"):
		minPixels, allowed = 921600, "1K 2K 4K"
	case !strings.HasPrefix(id, "doubao-seedream-4-5-"):
		return "", 0
	}
	size = strings.ToUpper(strings.TrimSpace(size))
	if strings.Contains(" "+allowed+" ", " "+size+" ") {
		return size, maxRefs
	}
	if width, height, ok := dashscopePixelPair(strings.Replace(size, ":", "x", 1)); ok && strings.Contains(size, ":") && width > 0 && height > 0 {
		multiple := int(math.Floor(2048 / math.Sqrt(float64(width)*float64(height))))
		size = strconv.Itoa(width*multiple) + "X" + strconv.Itoa(height*multiple)
	}
	width, height, ok := dashscopePixelPair(strings.ToLower(size))
	if !ok || width < 1 || height < 1 || int64(width) > maxPixels || int64(height) > maxPixels || width > 16*height || height > 16*width {
		return "", 0
	}
	pixels := int64(width) * int64(height)
	if pixels < minPixels || pixels > maxPixels {
		return "", 0
	}
	return strings.ToLower(size), maxRefs
}

func ImageModelRuleError(payload map[string]json.RawMessage, model string, count int) string {
	id := strings.ToLower(strings.TrimSpace(model))
	if id == "qwen-image-edit" || id == "qwen-image-edit-2509" {
		if count == 0 {
			return "Qwen 图像编辑需要至少一张参考图。"
		}
		if id == "qwen-image-edit" && count > 1 {
			return "qwen-image-edit 仅支持一张参考图；多图编辑请选择 qwen-image-edit-2509。"
		}
	}
	if isGptImageModel(id) && count > 16 {
		return "GPT Image 图像编辑最多支持 16 张参考图。"
	}
	if strings.Contains(id, "2.5-flash-image") && count > 3 {
		return "gemini-2.5-flash-image 最多支持 3 张参考图。"
	}
	if IsGeminiImageModel(id) && count > geminiMaxReferenceImages {
		return "Gemini / Nano Banana 模型最多支持 14 张参考图。"
	}
	if id != "seedream-v5-pro" {
		return ""
	}
	requested := strings.TrimSpace(RawString(payload, "size"))
	if requested == "" {
		requested = strings.TrimSpace(RawString(payload, "aspectRatio"))
	}
	if requested == "" {
		requested = "2048x2048"
	}
	if regexp.MustCompile(`(?i)^[3-9]k$`).MatchString(requested) {
		return "seedream-v5-pro 仅支持 1K～2K，请调整分辨率。"
	}
	if matched := regexp.MustCompile(`(?i)^(\d+)\s*x\s*(\d+)$`).FindStringSubmatch(requested); matched != nil {
		width, _ := strconv.Atoi(matched[1])
		height, _ := strconv.Atoi(matched[2])
		if width < 1024 || width > 2048 || height < 1024 || height > 2048 {
			return "seedream-v5-pro 支持 1K～2K 尺寸，请将分辨率改为 2K 或使用支持 4K 的模型。"
		}
		return ""
	}
	if regexp.MustCompile(`(?i)^(?:1k|2k|1024|2048)$`).MatchString(requested) {
		return ""
	}
	if seedreamRatioTooNarrow(requested) {
		return "seedream-v5-pro 当前比例超出已验证的 1K～2K 尺寸范围，请选择 1:1、3:4、4:3、9:16 或 16:9。"
	}
	return ""
}

func seedreamPixelSize(size string) string {
	switch strings.ToLower(strings.TrimSpace(size)) {
	case "1k", "1024":
		return "1024x1024"
	case "2k", "2048", "":
		return "2048x2048"
	}
	if strings.Contains(strings.ToLower(size), "x") {
		return strings.ReplaceAll(strings.ToLower(size), " ", "")
	}
	parts := strings.Split(aspectRatioFromSize(size), ":")
	w, _ := strconv.Atoi(parts[0])
	h, _ := strconv.Atoi(parts[1])
	scale := 2048.0 / float64(max(w, h))
	return strconv.Itoa(int(float64(w)*scale+0.5)) + "x" + strconv.Itoa(int(float64(h)*scale+0.5))
}

// The Comfly alias accepts pixel dimensions up to 2048 per side. Ark uses
// total pixel area for its 2K tier, so a portrait preset can exceed that edge.
func fitComflySeedreamSize(size string) string {
	size = seedreamPixelSize(size)
	width, height, ok := parsePixelSize(size)
	if !ok {
		return ""
	}
	minEdge, maxEdge := min(width, height), max(width, height)
	if float64(maxEdge)/float64(minEdge) > 2 {
		return ""
	}
	if minEdge >= 1024 && maxEdge <= 2048 {
		return size
	}
	scale := 2048.0 / float64(maxEdge)
	if minEdge < 1024 {
		scale = 1024.0 / float64(minEdge)
	}
	return strconv.Itoa(int(math.Round(float64(width)*scale))) + "x" + strconv.Itoa(int(math.Round(float64(height)*scale)))
}

func seedreamRatioTooNarrow(requested string) bool {
	ratio := aspectRatioFromSize(requested)
	parts := strings.Split(ratio, ":")
	if len(parts) != 2 {
		return true
	}
	width, errW := strconv.Atoi(parts[0])
	height, errH := strconv.Atoi(parts[1])
	if errW != nil || errH != nil || width < 1 || height < 1 {
		return true
	}
	scale := 2048.0 / float64(max(width, height))
	return int(float64(width)*scale+0.5) < 1024 || int(float64(height)*scale+0.5) < 1024
}

func aspectRatioFromSize(size string) string {
	clean := strings.TrimSpace(size)
	if clean == "" || clean == "auto" {
		return "3:4"
	}
	known := map[string]struct{}{
		"3:4": {}, "4:3": {}, "9:16": {}, "16:9": {}, "1:1": {},
		"2:3": {}, "3:2": {}, "4:5": {}, "5:4": {}, "21:9": {},
		"1:4": {}, "4:1": {}, "1:8": {}, "8:1": {},
	}
	if _, ok := known[clean]; ok {
		return clean
	}
	if strings.Contains(strings.ToLower(clean), "x") {
		parts := strings.Split(strings.ToLower(clean), "x")
		if len(parts) == 2 {
			width, errW := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			height, errH := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if errW == nil && errH == nil && width > 0 && height > 0 {
				ratio := width / height
				switch {
				case imageAbs(ratio-0.125) < 0.05:
					return "1:8"
				case imageAbs(ratio-0.25) < 0.06:
					return "1:4"
				case imageAbs(ratio-4) < 0.4:
					return "4:1"
				case imageAbs(ratio-8) < 0.8:
					return "8:1"
				case imageAbs(ratio-1) < 0.08:
					return "1:1"
				case imageAbs(ratio-0.75) < 0.08:
					return "3:4"
				case imageAbs(ratio-1.333) < 0.08:
					return "4:3"
				case imageAbs(ratio-0.5625) < 0.08:
					return "9:16"
				case imageAbs(ratio-1.777) < 0.08:
					return "16:9"
				case imageAbs(ratio-0.666) < 0.08:
					return "2:3"
				case imageAbs(ratio-1.5) < 0.08:
					return "3:2"
				case imageAbs(ratio-0.8) < 0.08:
					return "4:5"
				case imageAbs(ratio-1.25) < 0.08:
					return "5:4"
				case imageAbs(ratio-2.37) < 0.1:
					return "21:9"
				}
			}
		}
	}
	return "3:4"
}

func imageAbs(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}
