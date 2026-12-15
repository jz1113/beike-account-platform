package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"strings"
	"sync"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
)

// ==================== 0 元纯 Go 手机传感器微柔化 / 肤色保护微胶片 + 原片 ColorDNA 校色 ====================

// RecipeColorDNA 保存从原帖 4 图离线提取的纯数值物理影调指纹（0 像素、0 版权风险），
// 供 0 元后处理对画面整体曝光、对比度、饱和度与环境冷暖分离做有界、保肤保商品色对齐。
type RecipeColorDNA struct {
	ToneKey     string  `json:"tone_key,omitempty"`
	LumaMean    float64 `json:"luma_mean,omitempty"`
	ContrastStd float64 `json:"contrast_std,omitempty"`
	SatMean     float64 `json:"sat_mean,omitempty"`
	P5Black     float64 `json:"p5_black,omitempty"`
	P95White    float64 `json:"p95_white,omitempty"`
	WbRB        float64 `json:"wb_rb,omitempty"`
	WbGM        float64 `json:"wb_gm,omitempty"`
	ShadowRB    float64 `json:"shadow_rb,omitempty"`
	HighlightRB float64 `json:"highlight_rb,omitempty"`
	SummaryCN   string  `json:"summary_cn,omitempty"`
}

// SensorMicroFilmOptions 控制手机传感器微柔化强度（按生图模型自适应）与原片 ColorDNA 校色。
type SensorMicroFilmOptions struct {
	SensorPreset      string
	ModelName         string
	ColorDNA          *RecipeColorDNA
	HybridSceneAnchor bool // 实拍空镜锚定出图时底色已高度贴合原现场，自动轻量化 ColorDNA 校色力度（0.25 系数）避免过度拉色
}

type sensorFilmPresetParams struct {
	BlurStrength float64 // 高斯微柔化混合权重 (0..1)，压低 AI 数字过锐感
	Contrast     float64 // 对比度微调
	BlackLift    float64 // 暗部微抬（保持通透不过度发灰）
	SCurveAmp    float64 // 正向胶片 S 曲线幅度（暗部略沉、高光略亮）
	RedGain      float64
	GreenGain    float64
	BlueGain     float64
	RedBias      float64
	GreenBias    float64
	BlueBias     float64
	SatScale     float64 // 饱和度系数
	VignetteAmp  float64 // 四角极轻度自然暗角
	LumaNoiseStd float64 // 亮度细颗粒标准差
	ChromaNoise  float64 // 色度细颗粒标准差
	JPEGQuality  int
}

func isNaturallyPhotographicImageModel(modelName string) bool {
	lm := strings.ToLower(strings.TrimSpace(modelName))
	if lm == "" {
		return false
	}
	return strings.Contains(lm, "gpt-image") ||
		strings.Contains(lm, "nano-banana") ||
		strings.Contains(lm, "imagen")
}

func resolveSensorFilmPreset(name string) sensorFilmPresetParams {
	return resolveSensorFilmPresetForModel(name, "")
}

func resolveSensorFilmPresetForModel(name, modelName string) sensorFilmPresetParams {
	natural := isNaturallyPhotographicImageModel(modelName)
	key := strings.ToLower(strings.TrimSpace(name))
	if natural {
		// gpt-image-2 / 2.5 / nano-banana 光学去 AI 壳（消除 CG 微对比度 + 2x2 CMOS 真实微颗粒 + 强环境白平衡回归）
		switch key {
		case "sunset_portra":
			return sensorFilmPresetParams{
				BlurStrength: 0.18,
				Contrast:     0.99,
				BlackLift:    0.004,
				SCurveAmp:    0.000,
				RedGain:      1.006,
				GreenGain:    1.000,
				BlueGain:     0.992,
				RedBias:      0.001,
				GreenBias:    0.000,
				BlueBias:     0.000,
				SatScale:     0.97,
				VignetteAmp:  0.022,
				LumaNoiseStd: 0.0105,
				ChromaNoise:  0.0024,
				JPEGQuality:  91,
			}
		case "clean_fuji":
			return sensorFilmPresetParams{
				BlurStrength: 0.16,
				Contrast:     0.99,
				BlackLift:    0.002,
				SCurveAmp:    0.000,
				RedGain:      0.996,
				GreenGain:    1.002,
				BlueGain:     1.004,
				SatScale:     0.96,
				VignetteAmp:  0.015,
				LumaNoiseStd: 0.0105,
				ChromaNoise:  0.0024,
				JPEGQuality:  91,
			}
		case "cool_ccd":
			return sensorFilmPresetParams{
				BlurStrength: 0.18,
				Contrast:     0.99,
				BlackLift:    0.002,
				SCurveAmp:    0.000,
				RedGain:      0.990,
				GreenGain:    1.000,
				BlueGain:     1.012,
				BlueBias:     0.002,
				SatScale:     0.96,
				VignetteAmp:  0.020,
				LumaNoiseStd: 0.0105,
				ChromaNoise:  0.0024,
				JPEGQuality:  91,
			}
		default: // iphone_overcast
			return sensorFilmPresetParams{
				BlurStrength: 0.18,
				Contrast:     0.99,
				BlackLift:    0.003,
				SCurveAmp:    0.000,
				RedGain:      0.998,
				GreenGain:    1.000,
				BlueGain:     1.002,
				SatScale:     0.96,
				VignetteAmp:  0.015,
				LumaNoiseStd: 0.0105,
				ChromaNoise:  0.0024,
				JPEGQuality:  91,
			}
		}
	}

	// 对偏锐模型（Seedream / Flux 等）施加适度柔化与自然颗粒，同样避免过度抬灰和洗淡色彩
	switch key {
	case "sunset_portra":
		return sensorFilmPresetParams{
			BlurStrength: 0.24,
			Contrast:     0.99,
			BlackLift:    0.010,
			SCurveAmp:    0.014,
			RedGain:      1.018,
			GreenGain:    1.000,
			BlueGain:     0.972,
			RedBias:      0.004,
			GreenBias:    0.001,
			BlueBias:     0.000,
			SatScale:     0.99,
			VignetteAmp:  0.040,
			LumaNoiseStd: 0.0068,
			ChromaNoise:  0.0026,
			JPEGQuality:  90,
		}
	case "clean_fuji":
		return sensorFilmPresetParams{
			BlurStrength: 0.20,
			Contrast:     1.00,
			BlackLift:    0.008,
			SCurveAmp:    0.012,
			RedGain:      0.994,
			GreenGain:    1.006,
			BlueGain:     1.005,
			SatScale:     1.00,
			VignetteAmp:  0.025,
			LumaNoiseStd: 0.0058,
			ChromaNoise:  0.0022,
			JPEGQuality:  90,
		}
	case "cool_ccd":
		return sensorFilmPresetParams{
			BlurStrength: 0.22,
			Contrast:     1.00,
			BlackLift:    0.008,
			SCurveAmp:    0.016,
			RedGain:      0.984,
			GreenGain:    1.000,
			BlueGain:     1.018,
			BlueBias:     0.004,
			SatScale:     0.98,
			VignetteAmp:  0.035,
			LumaNoiseStd: 0.0070,
			ChromaNoise:  0.0028,
			JPEGQuality:  90,
		}
	default: // iphone_overcast
		return sensorFilmPresetParams{
			BlurStrength: 0.24,
			Contrast:     0.98,
			BlackLift:    0.011,
			SCurveAmp:    0.010,
			RedGain:      1.003,
			GreenGain:    1.000,
			BlueGain:     0.996,
			SatScale:     0.99,
			VignetteAmp:  0.020,
			LumaNoiseStd: 0.0064,
			ChromaNoise:  0.0025,
			JPEGQuality:  90,
		}
	}
}

func clampRange(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

type measuredImageStats struct {
	lumaMean    float64
	contrastStd float64
	satMean     float64
	p5Black     float64
	p95White    float64
	wbRB        float64
	wbGM        float64
	shadowRB    float64
	highlightRB float64
}

// measureRGBAStats 快速统计当前单图影调与白平衡（边缘环境带加权 3.0x、中心衣物区降权 0.35x），
// 避免「原帖白衣换目标黑衣」等主体衣色差异拉偏背景曝光与环境色温对齐。
func measureRGBAStats(src *image.RGBA) measuredImageStats {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	var hist [256]float64
	var wSum, lumaSum, lumaSqSum, satSum, rSum, gSum, bSum, shW, hiW, shRBSum, hiRBSum float64
	step := 1
	if w*h > 600*600 {
		step = 2
	}
	cx0, cx1 := int(float64(w)*0.28), int(float64(w)*0.72)
	cy0, cy1 := int(float64(h)*0.22), int(float64(h)*0.78)
	for y := 0; y < h; y += step {
		row := y * src.Stride
		inY := y >= cy0 && y <= cy1
		for x := 0; x < w; x += step {
			pw := 3.0
			if inY && x >= cx0 && x <= cx1 {
				pw = 0.35
			}
			o := row + x*4
			rf := float64(src.Pix[o]) / 255.0
			gf := float64(src.Pix[o+1]) / 255.0
			bf := float64(src.Pix[o+2]) / 255.0
			yVal := 0.299*rf + 0.587*gf + 0.114*bf
			yi := int(yVal*255.0 + 0.5)
			if yi < 0 {
				yi = 0
			} else if yi > 255 {
				yi = 255
			}
			hist[yi] += pw
			lumaSum += yVal * pw
			lumaSqSum += yVal * yVal * pw
			mx := math.Max(rf, math.Max(gf, bf))
			mn := math.Min(rf, math.Min(gf, bf))
			if mx > 1e-6 {
				satSum += ((mx - mn) / mx) * pw
			}
			rSum += rf * pw
			gSum += gf * pw
			bSum += bf * pw
			if yVal < 0.26 {
				shRBSum += (rf - bf) * pw
				shW += pw
			} else if yVal > 0.72 {
				hiRBSum += (rf - bf) * pw
				hiW += pw
			}
			wSum += pw
		}
	}
	if wSum <= 0 {
		return measuredImageStats{lumaMean: 0.42, contrastStd: 0.20, satMean: 0.24, p5Black: 0.06, p95White: 0.80}
	}
	lumaMean := lumaSum / wSum
	variance := lumaSqSum/wSum - lumaMean*lumaMean
	if variance < 0 {
		variance = 0
	}
	pct := func(q float64) float64 {
		target := wSum * q
		acc := 0.0
		for i, c := range hist {
			acc += c
			if acc >= target {
				return float64(i) / 255.0
			}
		}
		return 1.0
	}
	wbRB := (rSum - bSum) / wSum
	wbGM := (gSum - 0.5*(rSum+bSum)) / wSum
	shRB := wbRB
	if shW >= 20 {
		shRB = shRBSum / shW
	}
	hiRB := wbRB
	if hiW >= 20 {
		hiRB = hiRBSum / hiW
	}
	return measuredImageStats{
		lumaMean:    lumaMean,
		contrastStd: math.Sqrt(variance),
		satMean:     satSum / wSum,
		p5Black:     pct(0.05),
		p95White:    pct(0.95),
		wbRB:        wbRB,
		wbGM:        wbGM,
		shadowRB:    shRB,
		highlightRB: hiRB,
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}

// hashNoiseZeroMean 基于坐标与种子的零均值近似高斯微噪点（纯整型快速计算，零锁、确定性可复现）。
func hashNoiseZeroMean(x, y int, seed uint32) float64 {
	h1 := uint32(x)*374761393 + uint32(y)*668265263 + seed*2246822519
	h1 = (h1 ^ (h1 >> 13)) * 1274126177
	h1 ^= h1 >> 16
	h2 := h1*2654435761 + 1013904223
	h2 ^= h2 >> 15
	// 两个独立均匀分布相加形成三角分布（均值为 0，标准差 ≈ 1/sqrt(6) ≈ 0.408）
	u1 := float64(h1&0xFFFF)/65535.0 - 0.5
	u2 := float64(h2&0xFFFF)/65535.0 - 0.5
	return (u1 + u2) * 2.4494897 // 归一化为标准差 ≈ 1.0
}

// ApplyPhoneSensorMicroFilm 对单张裁切后的成图执行 0 元本地手机传感器微柔化与肤色保护微胶片处理，消除 AI 过锐硬壳。
func ApplyPhoneSensorMicroFilm(img image.Image, sensorPreset string, panelIdx int) ([]byte, error) {
	return ApplyPhoneSensorMicroFilmWithOptions(img, SensorMicroFilmOptions{
		SensorPreset: sensorPreset,
	}, panelIdx)
}

// ApplyPhoneSensorMicroFilmWithOptions 执行按模型自适应的 0 元手机传感器微柔化 + 原片 ColorDNA 有界保肤/保商品色校色。
func ApplyPhoneSensorMicroFilmWithOptions(img image.Image, opts SensorMicroFilmOptions, panelIdx int) ([]byte, error) {
	if img == nil {
		return nil, errors.New("输入图片为空")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w < 16 || h < 16 {
		return nil, fmt.Errorf("输入图片尺寸过小(%dx%d)", w, h)
	}
	p := resolveSensorFilmPresetForModel(opts.SensorPreset, opts.ModelName)

	// 转为连续 RGBA 像素缓冲加速邻域访问
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		rowOff := y * src.Stride
		sy := bounds.Min.Y + y
		for x := 0; x < w; x++ {
			c := color.RGBAModel.Convert(img.At(bounds.Min.X+x, sy)).(color.RGBA)
			o := rowOff + x*4
			src.Pix[o] = c.R
			src.Pix[o+1] = c.G
			src.Pix[o+2] = c.B
			src.Pix[o+3] = 255
		}
	}

	// 0. 若剧本携带原片 ColorDNA，先统计当前图像分布并计算有界温和对齐参数（绝不破坏肤色与高饱和商品原色）
	useDNA := opts.ColorDNA != nil && opts.ColorDNA.LumaMean > 0.05 && opts.ColorDNA.LumaMean < 0.95
	dnaGamma := 1.0
	dnaBlackShift := 0.0
	dnaContrast := 1.0
	dnaSatScale := 1.0
	dnaWbRB := 0.0
	dnaWbGM := 0.0
	dnaShadowRB := 0.0
	dnaHighlightRB := 0.0
	if useDNA {
		cur := measureRGBAStats(src)
		tgt := opts.ColorDNA
		if cur.lumaMean > 0.05 && cur.lumaMean < 0.95 {
			desiredLuma := clampRange(cur.lumaMean+0.55*(tgt.LumaMean-cur.lumaMean), 0.16, 0.74)
			dnaGamma = clampRange(math.Log(desiredLuma)/math.Log(cur.lumaMean), 0.80, 1.22)
		}
		if tgt.P5Black > 0 {
			// 原片黑场扎实则禁止抬灰；若成图比原片偏灰则温和压实黑场
			diffP5 := tgt.P5Black - cur.p5Black
			dnaBlackShift = clampRange(0.40*diffP5, -0.026, 0.010)
			if tgt.P5Black <= 0.06 {
				p.BlackLift = math.Min(p.BlackLift, 0.002)
			}
		}
		if tgt.ContrastStd > 0.06 && cur.contrastStd > 0.05 {
			ratioStd := tgt.ContrastStd / cur.contrastStd
			dnaContrast = clampRange(1.0+0.35*(ratioStd-1.0), 0.95, 1.09)
		}
		if tgt.SatMean > 0.06 && cur.satMean > 0.05 {
			ratioSat := tgt.SatMean / cur.satMean
			dnaSatScale = clampRange(1.0+0.50*(ratioSat-1.0), 0.92, 1.20)
		}
		dnaWbRB = clampRange(0.72*(tgt.WbRB-cur.wbRB), -0.068, 0.068)
		dnaWbGM = clampRange(0.35*(tgt.WbGM-cur.wbGM), -0.024, 0.024)
		dnaShadowRB = clampRange(0.35*(tgt.ShadowRB-cur.shadowRB), -0.024, 0.024)
		dnaHighlightRB = clampRange(0.35*(tgt.HighlightRB-cur.highlightRB), -0.024, 0.024)
		if opts.HybridSceneAnchor {
			// 实拍空镜锚定模式已天然继承原现场色温与影调，仅施加 25% 轻度微校准防止过度偏移
			dnaGamma = 1.0 + (dnaGamma-1.0)*0.25
			dnaBlackShift *= 0.25
			dnaContrast = 1.0 + (dnaContrast-1.0)*0.25
			dnaSatScale = 1.0 + (dnaSatScale-1.0)*0.25
			dnaWbRB *= 0.25
			dnaWbGM *= 0.25
			dnaShadowRB *= 0.25
			dnaHighlightRB *= 0.25
		}
	}

	// 预计算 1025 点快速 Gamma LUT（0 分配、O(1) 查表）
	var gammaLUT [1025]float64
	hasGamma := math.Abs(dnaGamma-1.0) > 0.005
	if hasGamma {
		for i := 0; i <= 1024; i++ {
			gammaLUT[i] = math.Pow(float64(i)/1024.0, dnaGamma)
		}
	}
	applyGamma := func(v float64) float64 {
		if !hasGamma {
			return v
		}
		if v <= 0 {
			return 0
		}
		if v >= 1 {
			return 1
		}
		return gammaLUT[int(v*1024.0+0.5)]
	}

	// 1. 轻度 3x3 高斯微柔化（先横向再纵向可分离，仅柔化极轻微数字过锐边缘）
	tmp := make([]uint8, len(src.Pix))
	blur := make([]uint8, len(src.Pix))
	stride := src.Stride
	for y := 0; y < h; y++ {
		row := y * stride
		for x := 0; x < w; x++ {
			xl := x - 1
			if xl < 0 {
				xl = 0
			}
			xr := x + 1
			if xr >= w {
				xr = w - 1
			}
			ol := row + xl*4
			oc := row + x*4
			or := row + xr*4
			tmp[oc] = uint8((uint16(src.Pix[ol]) + 2*uint16(src.Pix[oc]) + uint16(src.Pix[or]) + 2) >> 2)
			tmp[oc+1] = uint8((uint16(src.Pix[ol+1]) + 2*uint16(src.Pix[oc+1]) + uint16(src.Pix[or+1]) + 2) >> 2)
			tmp[oc+2] = uint8((uint16(src.Pix[ol+2]) + 2*uint16(src.Pix[oc+2]) + uint16(src.Pix[or+2]) + 2) >> 2)
			tmp[oc+3] = 255
		}
	}
	for y := 0; y < h; y++ {
		yt := y - 1
		if yt < 0 {
			yt = 0
		}
		yb := y + 1
		if yb >= h {
			yb = h - 1
		}
		rt := yt * stride
		rc := y * stride
		rb := yb * stride
		for x := 0; x < w; x++ {
			ox := x * 4
			ot := rt + ox
			oc := rc + ox
			ob := rb + ox
			blur[oc] = uint8((uint16(tmp[ot]) + 2*uint16(tmp[oc]) + uint16(tmp[ob]) + 2) >> 2)
			blur[oc+1] = uint8((uint16(tmp[ot+1]) + 2*uint16(tmp[oc+1]) + uint16(tmp[ob+1]) + 2) >> 2)
			blur[oc+2] = uint8((uint16(tmp[ot+2]) + 2*uint16(tmp[oc+2]) + uint16(tmp[ob+2]) + 2) >> 2)
			blur[oc+3] = 255
		}
	}

	// 2. 肤色与高饱和商品保护 + ColorDNA 曝光/反差/分离色调对齐 + 正向胶片微 S 曲线 + 传感器细微颗粒
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	invW := 2.0 / float64(w)
	invH := 2.0 / float64(h)
	seedBase := uint32(panelIdx+1)*73856093 ^ 0x9E3779B9
	keepOrig := 1.0 - p.BlurStrength
	effContrast := p.Contrast * dnaContrast
	effBlackShift := p.BlackLift + dnaBlackShift
	effSatScale := p.SatScale * dnaSatScale

	for y := 0; y < h; y++ {
		ny := float64(y)*invH - 1.0
		ny2 := ny * ny
		row := y * stride
		for x := 0; x < w; x++ {
			o := row + x*4
			r := (float64(src.Pix[o])*keepOrig + float64(blur[o])*p.BlurStrength) / 255.0
			g := (float64(src.Pix[o+1])*keepOrig + float64(blur[o+1])*p.BlurStrength) / 255.0
			b := (float64(src.Pix[o+2])*keepOrig + float64(blur[o+2])*p.BlurStrength) / 255.0

			// YCbCr 肤色区保护判定（避免暖/冷偏移破坏自然人像肤色；低彩度暖灰水泥/木门 chroma 一般 <= 0.175，避免误当成皮肤锁死色温）
			mx := math.Max(r, math.Max(g, b))
			mn := math.Min(r, math.Min(g, b))
			chroma := mx - mn
			cb := 128.0 - 43.038*r - 84.426*g + 127.464*b
			cr := 128.0 + 127.464*r - 106.794*g - 20.670*b
			skinProtect := 0.0
			if chroma >= 0.175 && cb >= 77 && cb <= 127 && cr >= 133 && cr <= 173 {
				skinProtect = 0.70
			}
			// 高彩度商品像素保护：强彩色外套/商品维持原款色相，由中性/环境像素承接原片白平衡与分离色调
			vividProtect := 0.0
			if chroma > 0.28 {
				vividProtect = clampRange((chroma-0.28)/0.32, 0.0, 0.60)
			}

			// 2.1 ColorDNA 幂律曝光对齐（黑点0、白点1天然锁定，不泛灰不裁高光）
			if hasGamma {
				r = applyGamma(r)
				g = applyGamma(g)
				b = applyGamma(b)
			}

			// 2.2 围绕中灰 0.5 做温和对比度与黑场定位 + 正向胶片微 S 曲线（修复历史反向 S 曲线压灰 Bug）
			r = clamp01((r-0.5)*effContrast + 0.5 + effBlackShift)
			g = clamp01((g-0.5)*effContrast + 0.5 + effBlackShift)
			b = clamp01((b-0.5)*effContrast + 0.5 + effBlackShift)
			if p.SCurveAmp > 0 {
				r = clamp01(r + p.SCurveAmp*math.Sin(2*math.Pi*(r-0.5)))
				g = clamp01(g + p.SCurveAmp*math.Sin(2*math.Pi*(g-0.5)))
				b = clamp01(b + p.SCurveAmp*math.Sin(2*math.Pi*(b-0.5)))
			}

			// 2.3 肤色与高饱和商品双重保护下的预设色偏 + ColorDNA 环境白平衡/高低光冷暖分离
			// 注：skinProtect=0.70 表示肤色区 70% 保护、30% 仍接受轻微环境光色温；vividProtect 保护强彩度主品
			tintWeight := (1.0 - skinProtect) * (1.0 - vividProtect*0.5)
			r = clamp01(r*(1.0+(p.RedGain-1.0)*tintWeight) + p.RedBias*tintWeight)
			g = clamp01(g*(1.0+(p.GreenGain-1.0)*tintWeight) + p.GreenBias*tintWeight)
			b = clamp01(b*(1.0+(p.BlueGain-1.0)*tintWeight) + p.BlueBias*tintWeight)

			luma := 0.299*r + 0.587*g + 0.114*b
			if useDNA {
				envWeight := (1.0 - skinProtect*0.85) * (1.0 - vividProtect)
				shW := clamp01((0.35 - luma) / 0.35)
				hiW := clamp01((luma - 0.62) / 0.38)
				rbShift := (dnaWbRB + dnaShadowRB*shW + dnaHighlightRB*hiW) * envWeight
				r = clamp01(r + 0.5*rbShift)
				g = clamp01(g + dnaWbGM*envWeight)
				b = clamp01(b - 0.5*rbShift)
			}

			// 2.4 肤色保护饱和度对齐 + 极高光手机小底自然泛白滚落（模拟窗光/亮天空自然过曝去 AI HDR 黄壳）
			luma = 0.299*r + 0.587*g + 0.114*b
			sat := effSatScale + (1.0-effSatScale)*skinProtect*0.65
			r = clamp01(luma + (r-luma)*sat)
			g = clamp01(luma + (g-luma)*sat)
			b = clamp01(luma + (b-luma)*sat)
			if luma > 0.86 && skinProtect == 0 && vividProtect < 0.15 {
				hiRoll := (luma - 0.86) / 0.14
				r = clamp01(r + 0.18*hiRoll*(luma-r))
				b = clamp01(b + 0.18*hiRoll*(luma-b))
			}

			// 2.5 极轻度四角自然暗角
			if p.VignetteAmp > 0 {
				nx := float64(x)*invW - 1.0
				r2 := nx*nx + ny2
				vig := 1.0 - p.VignetteAmp*math.Min(1.0, r2*0.55)
				r *= vig
				g *= vig
				b *= vig
			}

			// 2.6 真手机 CMOS 去马赛克 2x2 半相关微团簇颗粒（中间调权重，JPEG 压缩不易抹平）
			coarse := hashNoiseZeroMean(x>>1, y>>1, seedBase)
			fine := hashNoiseZeroMean(x, y, seedBase^0x5A5A)
			midWeight := 0.30 + 0.85*4.0*luma*(1.0-luma)
			ln := (0.65*coarse + 0.35*fine) * p.LumaNoiseStd * midWeight
			cnR := hashNoiseZeroMean(x>>1, y>>1, seedBase+17) * p.ChromaNoise
			cnB := hashNoiseZeroMean(x>>1, y>>1, seedBase+31) * p.ChromaNoise
			r = clamp01(r + ln + cnR)
			g = clamp01(g + ln)
			b = clamp01(b + ln + cnB)

			dst.Pix[o] = clampByte(r * 255.0)
			dst.Pix[o+1] = clampByte(g * 255.0)
			dst.Pix[o+2] = clampByte(b * 255.0)
			dst.Pix[o+3] = 255
		}
	}

	var buf bytes.Buffer
	q := p.JPEGQuality
	if q <= 0 || q > 95 {
		q = 91
	}
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: q}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ApplyPhoneSensorMicroFilmPanels 并行处理 4 张裁切后的单图 JPEG，失败时安全回退原图。
func ApplyPhoneSensorMicroFilmPanels(panels [4][]byte, sensorPreset string) [4][]byte {
	return ApplyPhoneSensorMicroFilmPanelsWithOptions(panels, SensorMicroFilmOptions{
		SensorPreset: sensorPreset,
	})
}

// ApplyPhoneSensorMicroFilmPanelsWithOptions 并行对 4 张单图执行按模型自适应微柔化与 ColorDNA 校色。
func ApplyPhoneSensorMicroFilmPanelsWithOptions(panels [4][]byte, opts SensorMicroFilmOptions) [4][]byte {
	var out [4][]byte
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		out[i] = panels[i]
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if len(panels[idx]) == 0 {
				return
			}
			img, _, err := image.Decode(bytes.NewReader(panels[idx]))
			if err != nil || img == nil {
				return
			}
			if processed, pErr := ApplyPhoneSensorMicroFilmWithOptions(img, opts, idx); pErr == nil && len(processed) > 0 {
				out[idx] = processed
			}
		}(i)
	}
	wg.Wait()
	return out
}

// ==================== glm-5.3-flash 甲方 7 项终检与飞轮 ====================

// JdClientQAReport 记录 4 张种草成图对照多视图的甲方 7 项终检结果（支持单格精准缺陷定位与补绘回执）。
type JdClientQAReport struct {
	Enabled            bool              `json:"enabled"`
	Model              string            `json:"model,omitempty"`
	RecipeUID          string            `json:"recipe_uid,omitempty"`
	Verdict            string            `json:"verdict"` // PASS | WARN | FAIL | SKIPPED
	GarmentMatch       float64           `json:"garment_match"`
	ColorAccuracy      float64           `json:"color_accuracy"`
	LogoFidelity       float64           `json:"logo_fidelity"`
	RealismScore       float64           `json:"realism_score"`
	FaceConsistency    float64           `json:"face_consistency"`
	PhysicsClean       float64           `json:"physics_clean"`
	GridClean          float64           `json:"grid_clean"`
	OverallScore       float64           `json:"overall_score"`
	Issues             []string          `json:"issues,omitempty"`
	FailedPanelIndices []int             `json:"failed_panel_indices,omitempty"` // 1..4 存在局部手部/道具穿模/小标模糊/串边的问题格位
	PanelIssues        map[string]string `json:"panel_issues,omitempty"`         // "1".."4" 对应的具体单格问题描述
	RepairedPanels     []int             `json:"repaired_panels,omitempty"`      // 本次已触发单张 2480x3312 精准补绘替换的格位
	RepairCostRMB      float64           `json:"repair_cost_rmb,omitempty"`
	Summary            string            `json:"summary,omitempty"`
	Retried            bool              `json:"retried,omitempty"`
	RetryFromRecipe    string            `json:"retry_from_recipe,omitempty"`
	EstimatedCost      float64           `json:"estimated_cost_rmb,omitempty"`
}

// sanitizeFailedPanelIndices 清洗并去重 QA 返回的问题格号，仅保留合法的 1..4 并升序排列。
func sanitizeFailedPanelIndices(raw []int) []int {
	if len(raw) == 0 {
		return nil
	}
	seen := [5]bool{}
	for _, idx := range raw {
		if idx >= 1 && idx <= 4 {
			seen[idx] = true
		}
	}
	out := make([]int, 0, 4)
	for i := 1; i <= 4; i++ {
		if seen[i] {
			out = append(out, i)
		}
	}
	return out
}

// selectPanelsForSurgicalRepair 判断本次 QA 结果是否适合走「局部单格精准补绘」而非整组重抽。
// 规则：服装版型与主色整体正确（>=6），且异常格位数量在 1..maxRepairs 之间（绝不超出成本红线）。
func selectPanelsForSurgicalRepair(rep JdClientQAReport, maxRepairs int) []int {
	if maxRepairs <= 0 {
		return nil
	}
	if maxRepairs > 2 {
		maxRepairs = 2
	}
	if rep.GarmentMatch > 0 && rep.GarmentMatch < 6 {
		return nil
	}
	if rep.ColorAccuracy > 0 && rep.ColorAccuracy < 6 {
		return nil
	}
	clean := sanitizeFailedPanelIndices(rep.FailedPanelIndices)
	if len(clean) == 0 || len(clean) > maxRepairs {
		return nil
	}
	if strings.EqualFold(rep.Verdict, "FAIL") || strings.EqualFold(rep.Verdict, "WARN") {
		return clean
	}
	return nil
}

func (s *Server) evaluateJdPostWithClientQA(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	mv model.JdSkuMultiview,
	mvRef string,
	panelDataURIs []string,
	recipeUID string,
	qaModel string,
	actorName string,
) JdClientQAReport {
	report := JdClientQAReport{
		Enabled:   true,
		Model:     strings.TrimSpace(qaModel),
		RecipeUID: strings.TrimSpace(recipeUID),
		Verdict:   "SKIPPED",
		Issues:    []string{},
	}
	if report.Model == "" {
		report.Model = "glm-5.3-flash"
	}
	if s == nil || s.store == nil || len(panelDataURIs) == 0 || !s.isJdProjectAiModelReady("jd_graphic", report.Model) {
		report.Summary = "终检模型未就绪，已自动放行"
		return report
	}

	logoDesc := strings.TrimSpace(mv.LogoFact)
	if logoDesc == "" {
		logoDesc = "以参考图1原款为准，不得新增第三方品牌文字或虚假印花"
	}
	promptText := fmt.Sprintf(`你是京东种草图文项目的严格甲方终检官。
【图1】是目标商品的多视图真值参考（商品：%s，固有细节：%s）。
【图2~图5】是本次生成的 4 张 3:4 种草实拍成图。

请严格按以下 7 个维度逐项打分（1~10 分，10 分为满分），并给出最终 verdict（PASS / WARN / FAIL）：
1. garment_match: 款式版型、领口/连帽/门襟/长短与图1是否完全一致；
2. color_accuracy: 颜色深浅与主色调与图1是否一致（无严重色偏）；
3. logo_fidelity: 商品固有Logo是否保真、且其他内搭/帽子/配饰无乱入第三方品牌Logo；
4. realism_score: 真实手机随手拍生活感（无明显塑料磨皮、AI油腻假光、广告棚拍感）；
5. face_consistency: 出镜人物面容、发型、身形在多张图间是否连贯像同一人（若为无头/静物则给9分）；
6. physics_clean: 手指、肢体、衣褶物理结构是否自然无畸形穿模；
7. grid_clean: 画面边缘无残留拼图白边、黑框、乱码文字或畸形裁切。

判定标准：
- 若 garment_match < 6 或 color_accuracy < 6 或 logo_fidelity < 6 或 physics_clean < 5 或 grid_clean < 6，必须判 FAIL；
- 若任意单项 6~7 分或局部单张有手部/道具穿模、小标微糊、边缘轻微串边，判 WARN 或 FAIL，并在 failed_panel_indices 中准确列出有问题的图序号（图2对应1、图3对应2、图4对应3、图5对应4，无问题返回 []）；
- 其余判 PASS。

请严格仅输出一个 JSON 对象，不要包含 Markdown 代码块或任何多余文字：
{"garment_match":9,"color_accuracy":9,"logo_fidelity":9,"realism_score":8,"face_consistency":9,"physics_clean":9,"grid_clean":9,"verdict":"PASS","issues":[],"failed_panel_indices":[],"panel_issues":{},"summary":"简短中文评价"}`,
		sku.SkuName, logoDesc)

	imgs := make([]string, 0, 5)
	if strings.TrimSpace(mvRef) != "" {
		imgs = append(imgs, mvRef)
	}
	for _, uri := range panelDataURIs {
		if strings.TrimSpace(uri) != "" {
			imgs = append(imgs, uri)
		}
	}
	tempVal := 0.1
	res, err := aigateway.InvokeMultimodalChat(ctx, s.store, aigateway.ChatInvokeRequest{
		Model:       report.Model,
		Prompt:      promptText,
		Images:      imgs,
		Temperature: &tempVal,
		MaxTokens:   512,
		ScopeType:   "project",
		ProjectKey:  "jd_graphic",
		DisablePE:   true,
		CreatedBy:   actorName,
	})
	if err != nil || res == nil {
		report.Verdict = "WARN"
		if err != nil {
			report.Summary = "终检调用异常已放行：" + err.Error()
		}
		return report
	}
	report.EstimatedCost = 0.004
	rawText := strings.TrimSpace(res.Content)
	if start := strings.Index(rawText, "{"); start >= 0 {
		if end := strings.LastIndex(rawText, "}"); end > start {
			rawText = rawText[start : end+1]
		}
	}
	var parsed struct {
		GarmentMatch       float64           `json:"garment_match"`
		ColorAccuracy      float64           `json:"color_accuracy"`
		LogoFidelity       float64           `json:"logo_fidelity"`
		RealismScore       float64           `json:"realism_score"`
		FaceConsistency    float64           `json:"face_consistency"`
		PhysicsClean       float64           `json:"physics_clean"`
		GridClean          float64           `json:"grid_clean"`
		Verdict            string            `json:"verdict"`
		Issues             []string          `json:"issues"`
		FailedPanelIndices []int             `json:"failed_panel_indices"`
		PanelIssues        map[string]string `json:"panel_issues"`
		Summary            string            `json:"summary"`
	}
	if jErr := json.Unmarshal([]byte(rawText), &parsed); jErr != nil {
		report.Verdict = "WARN"
		report.Summary = "终检返回非标准 JSON，已默认放行"
		return report
	}
	report.GarmentMatch = parsed.GarmentMatch
	report.ColorAccuracy = parsed.ColorAccuracy
	report.LogoFidelity = parsed.LogoFidelity
	report.RealismScore = parsed.RealismScore
	report.FaceConsistency = parsed.FaceConsistency
	report.PhysicsClean = parsed.PhysicsClean
	report.GridClean = parsed.GridClean
	report.OverallScore = math.Round(((parsed.GarmentMatch+parsed.ColorAccuracy+parsed.LogoFidelity+parsed.RealismScore+parsed.FaceConsistency+parsed.PhysicsClean+parsed.GridClean)/7.0)*10) / 10
	report.Issues = parsed.Issues
	if report.Issues == nil {
		report.Issues = []string{}
	}
	report.FailedPanelIndices = sanitizeFailedPanelIndices(parsed.FailedPanelIndices)
	if len(parsed.PanelIssues) > 0 {
		report.PanelIssues = parsed.PanelIssues
	}
	report.Summary = strings.TrimSpace(parsed.Summary)
	v := strings.ToUpper(strings.TrimSpace(parsed.Verdict))
	if v != "PASS" && v != "WARN" && v != "FAIL" {
		if parsed.GarmentMatch < 6 || parsed.ColorAccuracy < 6 || parsed.LogoFidelity < 6 || parsed.PhysicsClean < 5 || parsed.GridClean < 6 {
			v = "FAIL"
		} else {
			v = "PASS"
		}
	}
	report.Verdict = v
	return report
}
