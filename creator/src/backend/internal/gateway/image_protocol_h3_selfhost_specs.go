package gateway

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"mime/multipart"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
)

type cloudSelfHostModelSpec struct {
	CanonicalID      string
	AlignMultiple    int
	MaxRefs          int
	SupportsPicTags  bool
	AllowOutpaintPad bool
}

var cloudSelfHostModelSpecs = map[string]cloudSelfHostModelSpec{
	"minimax-h3-image": {
		CanonicalID:      "minimax-h3-image",
		AlignMultiple:    32,
		MaxRefs:          16,
		SupportsPicTags:  true,
		AllowOutpaintPad: true,
	},
	"moss-image-sft": {
		CanonicalID:   "moss-image-sft",
		AlignMultiple: 16,
		MaxRefs:       4,
	},
	"qwen-image-2.1-turbo": {
		CanonicalID:   "qwen-image-2.1-turbo",
		AlignMultiple: 16,
		MaxRefs:       4,
	},
	"flux.2-klein-4b": {
		CanonicalID:   "flux.2-klein-4b",
		AlignMultiple: 16,
		MaxRefs:       4,
	},
}

func isMiniMaxH3SelfHostModel(model string) bool {
	low := strings.ToLower(strings.TrimSpace(model))
	return low == "minimax-h3-image" ||
		low == "minimax-h3" ||
		low == "minimax_h3" ||
		low == "minimax" ||
		low == "minimaxai/minimax-h3-image" ||
		strings.Contains(low, "minimax-h3-image") ||
		strings.Contains(low, "minimaxai/minimax-h3-image")
}

func isMossSelfHostModel(model string) bool {
	low := strings.ToLower(strings.TrimSpace(model))
	return low == "moss" ||
		low == "moss-image" ||
		low == "moss-image-sft" ||
		strings.Contains(low, "moss-image")
}

func isFluxKleinSelfHostModel(model string) bool {
	low := strings.ToLower(strings.TrimSpace(model))
	return low == "flux.2-klein-4b" ||
		low == "flux2-klein-4b" ||
		low == "flux-klein-4b" ||
		strings.Contains(low, "flux.2-klein") ||
		strings.Contains(low, "flux2-klein") ||
		strings.Contains(low, "flux-klein")
}

func isQwenSelfHostModel(model string) bool {
	low := strings.ToLower(strings.TrimSpace(model))
	return strings.Contains(low, "qwen-image-2.1") ||
		strings.Contains(low, "qwen-image-2-1") ||
		strings.Contains(low, "qwen_image_21") ||
		strings.Contains(low, "qwen21")
}

func canonicalSelfHostModelID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "minimax-h3-image"
	}
	switch {
	case isMiniMaxH3SelfHostModel(trimmed):
		return "minimax-h3-image"
	case isMossSelfHostModel(trimmed):
		return "moss-image-sft"
	case isQwenSelfHostModel(trimmed):
		return "qwen-image-2.1-turbo"
	case isFluxKleinSelfHostModel(trimmed):
		return "flux.2-klein-4b"
	default:
		return trimmed
	}
}

func lookupSelfHostModelSpec(model string) cloudSelfHostModelSpec {
	canon := canonicalSelfHostModelID(model)
	if spec, ok := cloudSelfHostModelSpecs[canon]; ok {
		return spec
	}
	return cloudSelfHostModelSpec{
		CanonicalID:   canon,
		AlignMultiple: 16,
		MaxRefs:       4,
	}
}

const (
	cloudSelfHostMaxEdge   = 3840
	cloudSelfHostMinPixels = 262144
	cloudSelfHostMaxPixels = 8294400
	cloudSelfHostMaxAspect = 3.5
)

var cloudSelfHostAspectPresets = map[string]map[string][2]int{
	"1K": {
		"3:4":  {960, 1280},
		"4:3":  {1280, 960},
		"16:9": {1536, 864},
		"9:16": {864, 1536},
		"1:1":  {1024, 1024},
		"3:2":  {1536, 1024},
		"2:3":  {1024, 1536},
		"21:9": {1536, 656},
		"9:21": {656, 1536},
	},
	"2K": {
		"3:4":  {1536, 2048},
		"4:3":  {2048, 1536},
		"16:9": {2048, 1152},
		"9:16": {1152, 2048},
		"1:1":  {2048, 2048},
		"3:2":  {2304, 1536},
		"2:3":  {1536, 2304},
		"21:9": {2560, 1088},
		"9:21": {1088, 2560},
	},
	"4K": {
		"3:4":  {2400, 3200},
		"4:3":  {3200, 2400},
		"16:9": {3840, 2160},
		"9:16": {2160, 3840},
		"1:1":  {2880, 2880},
		"3:2":  {3456, 2304},
		"2:3":  {2304, 3456},
		"21:9": {3840, 1648},
		"9:21": {1648, 3840},
	},
}

func alignCloudSelfHostDim(v, multiple int) int {
	if multiple <= 1 {
		return v
	}
	r := ((v + multiple - 1) / multiple) * multiple
	if r < multiple {
		return multiple
	}
	return r
}

func resolveSelfHostImageTier(rawSize, quality, imageQuality string) string {
	for _, cand := range []string{imageQuality, rawSize} {
		u := strings.ToUpper(strings.TrimSpace(cand))
		if u == "1K" || u == "2K" || u == "4K" {
			return u
		}
	}
	if mapped := map[string]string{"low": "1K", "medium": "2K", "high": "4K"}[strings.ToLower(strings.TrimSpace(quality))]; mapped != "" {
		return mapped
	}
	return "2K"
}

func resolveCloudSelfHostDimensions(modelID, aspect, rawSize, quality, imageQuality string) (int, int, string, error) {
	spec := lookupSelfHostModelSpec(modelID)
	multiple := spec.AlignMultiple
	if multiple <= 0 {
		multiple = 16
	}
	tier := resolveSelfHostImageTier(rawSize, quality, imageQuality)

	var w, h int
	isCustomSize := false
	if pw, ph, ok := parsePixelSize(strings.ToLower(strings.TrimSpace(rawSize))); ok {
		w, h = pw, ph
		isCustomSize = true
	} else {
		asp := strings.TrimSpace(aspect)
		if asp == "" || strings.EqualFold(asp, "auto") || strings.EqualFold(asp, "smart") {
			asp = "1:1"
		}
		tierMap := cloudSelfHostAspectPresets[tier]
		if tierMap == nil {
			tierMap = cloudSelfHostAspectPresets["2K"]
		}
		pair, ok := tierMap[asp]
		if !ok {
			pair = tierMap["1:1"]
		}
		w, h = pair[0], pair[1]
	}

	maxSide := max(w, h)
	minSide := max(1, min(w, h))
	pixels := int64(w) * int64(h)
	// 向后兼容：若旧前端在超限 4K 请求下传入 3072x4097 / 3546x4728 等同比例近似尺寸且显式附带了 aspect，自动收敛到自建预设
	if isCustomSize && (maxSide > cloudSelfHostMaxEdge || pixels > cloudSelfHostMaxPixels) {
		asp := strings.TrimSpace(aspect)
		if asp == "" || strings.EqualFold(asp, "auto") || strings.EqualFold(asp, "smart") {
			if tierMap := cloudSelfHostAspectPresets[tier]; tierMap != nil {
				asp = ""
			}
		}
		if tierMap := cloudSelfHostAspectPresets[tier]; tierMap != nil && asp != "" {
			if pair, ok := tierMap[asp]; ok && pair[1] > 0 && h > 0 {
				reqRatio := float64(w) / float64(h)
				presetRatio := float64(pair[0]) / float64(pair[1])
				diff := reqRatio - presetRatio
				if diff < 0 {
					diff = -diff
				}
				if diff/presetRatio <= 0.05 {
					return pair[0], pair[1], tier, nil
				}
			}
		}
	}
	if maxSide > cloudSelfHostMaxEdge {
		return 0, 0, tier, MediaPrepareError{fmt.Sprintf("分辨率 %dx%d 超过单边上限 %dpx", w, h, cloudSelfHostMaxEdge)}
	}
	if pixels > cloudSelfHostMaxPixels || pixels < cloudSelfHostMinPixels {
		return 0, 0, tier, MediaPrepareError{fmt.Sprintf("分辨率 %dx%d 超出有效范围 [262,144 .. 8,294,400]（1:1 最高 4K 为 2880x2880）", w, h)}
	}
	if float64(maxSide)/float64(minSide) > cloudSelfHostMaxAspect {
		return 0, 0, tier, MediaPrepareError{fmt.Sprintf("分辨率 %dx%d 长短比超过 3.5:1 限制", w, h)}
	}

	if !isCustomSize {
		return w, h, tier, nil
	}
	wAl := alignCloudSelfHostDim(w, multiple)
	hAl := alignCloudSelfHostDim(h, multiple)
	if int64(wAl)*int64(hAl) > cloudSelfHostMaxPixels {
		wAl = max(multiple, (w/multiple)*multiple)
		hAl = max(multiple, (h/multiple)*multiple)
	}
	return wAl, hAl, tier, nil
}

func resolveH3SelfHostDimensions(aspect, rawSize, quality, rawMinArea string) (int, int, *int) {
	var explicitMin *int
	if v, err := strconv.Atoi(strings.TrimSpace(rawMinArea)); err == nil && v > 0 {
		explicitMin = &v
	}
	w, h, tier, err := resolveCloudSelfHostDimensions("minimax-h3-image", aspect, rawSize, quality, "")
	if explicitMin == nil && tier == "1K" {
		v := 1048576
		explicitMin = &v
	}
	if err == nil {
		return w, h, explicitMin
	}
	return 2048, 2048, explicitMin
}

var h3SelfHostPicRe = regexp.MustCompile(`(?i)(?:@?(?:图片|图|image)\s*(\d+))`)

func normalizeH3SelfHostEditPrompt(prompt string, refCount int) string {
	trimmed := strings.TrimSpace(prompt)
	if refCount <= 0 {
		return trimmed
	}
	converted := h3SelfHostPicRe.ReplaceAllStringFunc(trimmed, func(m string) string {
		sub := h3SelfHostPicRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		idx, err := strconv.Atoi(sub[1])
		if err != nil || idx < 1 || idx > refCount {
			return m
		}
		return fmt.Sprintf("<Picture %d>", idx)
	})
	if !strings.Contains(converted, "<Picture ") {
		tags := make([]string, 0, refCount)
		for i := 1; i <= refCount; i++ {
			tags = append(tags, fmt.Sprintf("<Picture %d>", i))
		}
		if converted == "" {
			return strings.Join(tags, " ")
		}
		return strings.Join(tags, " ") + " " + converted
	}
	return converted
}

func makeH3OutpaintCanvas(raw []byte, targetW, targetH int) ([]byte, bool) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return raw, false
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 || (b.Dx() >= targetW && b.Dy() >= targetH) {
		return raw, false
	}
	canvas := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{R: 128, G: 128, B: 128, A: 255}}, image.Point{}, draw.Src)
	offX, offY := (targetW-b.Dx())/2, (targetH-b.Dy())/2
	draw.Draw(canvas, image.Rect(offX, offY, offX+b.Dx(), offY+b.Dy()), img, b.Min, draw.Over)
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return raw, false
	}
	return buf.Bytes(), true
}

func buildCloudSelfHostV1EditsBody(p selfHostSubmitParams, req ImageRequest) (*bytes.Reader, string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("model", p.modelID)
	_ = writer.WriteField("prompt", p.effectivePrompt)
	_ = writer.WriteField("size", p.sizeText)
	if p.aspectRatio != "" {
		_ = writer.WriteField("aspect_ratio", p.aspectRatio)
	}
	if p.imageSize != "" {
		_ = writer.WriteField("image_size", p.imageSize)
	}
	_ = writer.WriteField("n", strconv.Itoa(p.n))
	_ = writer.WriteField("response_format", "url")
	_ = writer.WriteField("output_format", p.outputFormat)
	_ = writer.WriteField("seed", strconv.FormatInt(p.seed, 10))
	if strings.TrimSpace(req.Negative) != "" {
		_ = writer.WriteField("negative_prompt", strings.TrimSpace(req.Negative))
	}
	if p.guidanceScale != nil {
		_ = writer.WriteField("guidance_scale", strconv.FormatFloat(*p.guidanceScale, 'f', -1, 64))
	}
	if p.numSteps != nil && *p.numSteps > 0 {
		_ = writer.WriteField("num_inference_steps", strconv.Itoa(*p.numSteps))
	}
	if p.loraForm != "" && p.loraForm != "none" {
		_ = writer.WriteField("lora", p.loraForm)
		_ = writer.WriteField("lora_scale", strconv.FormatFloat(p.loraScale, 'f', -1, 64))
	}
	for _, ref := range p.loadedRefs {
		hdr := make(textproto.MIMEHeader)
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image"; filename="%s"`, ref.Filename))
		hdr.Set("Content-Type", ref.MIME)
		part, pErr := writer.CreatePart(hdr)
		if pErr != nil {
			return nil, "", MediaPrepareError{"云卡编辑请求组装失败"}
		}
		if _, wErr := part.Write(ref.Data); wErr != nil {
			return nil, "", MediaPrepareError{"云卡编辑请求组装失败"}
		}
	}
	if p.loadedMask != nil {
		mHdr := make(textproto.MIMEHeader)
		mHdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="mask"; filename="%s"`, p.loadedMask.Filename))
		mHdr.Set("Content-Type", p.loadedMask.MIME)
		mPart, mErr := writer.CreatePart(mHdr)
		if mErr != nil {
			return nil, "", MediaPrepareError{"云卡蒙版请求组装失败"}
		}
		if _, wErr := mPart.Write(p.loadedMask.Data); wErr != nil {
			return nil, "", MediaPrepareError{"云卡蒙版请求组装失败"}
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", MediaPrepareError{"云卡编辑请求组装失败"}
	}
	return bytes.NewReader(buf.Bytes()), writer.FormDataContentType(), nil
}
