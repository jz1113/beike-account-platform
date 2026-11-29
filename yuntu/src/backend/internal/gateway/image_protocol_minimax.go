package gateway

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

func submitMiniMaxH3Image(req ImageRequest) (ImageSubmitResult, error) {
	if utf8.RuneCountInString(req.Prompt) > 32000 {
		return ImageSubmitResult{}, MediaPrepareError{"H3 Image 提示词最多支持 32000 个字符"}
	}
	if len(req.Refs) > 16 {
		return ImageSubmitResult{}, MediaPrepareError{"H3 Image 最多支持 16 张参考图"}
	}
	input := MiniMaxH3ImageRequest{Base: req.Base, Key: req.APIKey, Model: req.Model, Prompt: req.Prompt, Size: "auto"}
	if err := applyMiniMaxH3ImageSize(&input, req.Size, req.AspectRatio, req.Quality); err != nil {
		return ImageSubmitResult{}, err
	}
	refs, err := dashscopeImageRefs(req)
	if err != nil {
		return ImageSubmitResult{}, err
	}
	input.References = refs
	status, raw, err := input.Submit(req.context())
	data := map[string]any{}
	_ = json.Unmarshal(raw, &data)
	size := input.Size
	if items, ok := data["data"].([]any); ok && len(items) > 0 {
		if item, ok := items[0].(map[string]any); ok && FirstString(item, "size") != "" {
			size = FirstString(item, "size")
		}
	}
	return ImageSubmitResult{
		Status: status, Data: data, Direct: imageDirect(data),
		Adapted: imageAdapted{Family: ImageModelFamily(req.Model), ModelID: req.Model, Size: size, Endpoint: input.Path()},
	}, err
}

func applyMiniMaxH3ImageSize(input *MiniMaxH3ImageRequest, rawSize, aspect, quality string) error {
	size := strings.ToLower(strings.TrimSpace(rawSize))
	if w, h, ok := parsePixelSize(size); ok {
		short, long := min(w, h), max(w, h)
		if short > 0 && long <= 20_000_000 && long <= 3*short && int64(w)*int64(h) >= 655_360 && int64(w)*int64(h) <= 20_000_000 {
			input.Size = strconv.Itoa(w) + "x" + strconv.Itoa(h)
			return nil
		}
		return MediaPrepareError{"H3 Image 尺寸需在 655360 至 20000000 总像素之间，宽高比为 1:3 至 3:1"}
	}
	switch size {
	case "1k", "2k", "4k":
		input.Area = strings.ToUpper(size)
	case "", "auto", "smart":
	default:
		aspect = size
	}
	if aspect != "" && aspect != "auto" && aspect != "smart" {
		w, h, ok := parseColonPair(aspect)
		if !ok || w != math.Trunc(w) || h != math.Trunc(h) || min(w, h) < 1 || max(w, h) > 300 || max(w, h) > 3*min(w, h) {
			return MediaPrepareError{"H3 Image 宽高比为 1:3 至 3:1"}
		}
		input.AspectRatio = strconv.Itoa(int(w)) + ":" + strconv.Itoa(int(h))
	}
	if input.Area == "" {
		input.Area = map[string]string{"low": "1K", "medium": "2K", "high": "4K"}[quality]
	}
	return nil
}
