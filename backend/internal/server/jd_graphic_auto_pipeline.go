package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	imagedraw "image/draw"
	"image/jpeg"
	"image/png"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	xdraw "golang.org/x/image/draw"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const (
	jdPanelTargetWidth  = 1440
	jdPanelTargetHeight = 1920
	jdPanelJPEGQuality  = 92
	jdCopyMaxHealRetry  = 2
)

type JdAutoGeneratePostReq struct {
	SlotIndex          int           `json:"slotIndex"`
	AutoBuildMultiview bool          `json:"autoBuildMultiview"`
	CopySkillID        int64         `json:"copySkillId"`
	PromptSkillID      int64         `json:"promptSkillId"`
	UseVisualAssets    *bool         `json:"useVisualAssets"`
	Mode               string        `json:"mode"`
	EnvMode            string        `json:"envMode"`
	AspectRatio        string        `json:"aspectRatio"`
	ImageModel         string        `json:"imageModel"`
	StrictSelfHost     bool          `json:"strictSelfHost"`
	ImageSem           chan struct{} `json:"-"`
}

type jdAutoGeneratePostReq = JdAutoGeneratePostReq

type jdLifestyleArchetype struct {
	SlotIndex   int    `json:"slotIndex"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	TitleAngle  string `json:"titleAngle"`
	CopyFocus   string `json:"copyFocus"`
	VisualScene string `json:"visualScene"`
}

type jdCopyDraftOutput struct {
	Title           string   `json:"title"`
	AltTitles       []string `json:"alt_titles"`
	BodyText        string   `json:"body_text"`
	OverlayHeadline string   `json:"overlay_headline"`
	OverlayTags     []string `json:"overlay_tags"`
}

type jdCopyLintFix struct {
	Location   string `json:"location"`
	Hit        string `json:"hit"`
	Category   string `json:"category"`
	Suggestion string `json:"suggestion"`
}

type jdCopyLintReport struct {
	Status              string          `json:"status"`
	Passed              bool            `json:"passed"`
	HasErrors           bool            `json:"has_errors"`
	HasWarnings         bool            `json:"has_warnings"`
	TitleLength         int             `json:"title_length,omitempty"`
	BodyEffectiveLength int             `json:"body_effective_length,omitempty"`
	Errors              []string        `json:"errors"`
	Warnings            []string        `json:"warnings"`
	Fixes               []jdCopyLintFix `json:"fixes,omitempty"`
	AutoFixPrompt       string          `json:"auto_fix_prompt,omitempty"`
	RetryCount          int             `json:"retryCount"`
}

var jdOrthogonalArchetypes = [5]jdLifestyleArchetype{
	{
		SlotIndex:   1,
		Code:        "Dir-1",
		Name:        "痛点实测解救向",
		TitleAngle:  "[当季痛点/场景] + [颜色/品牌/材质单品] + [实测解决效果]（12～15字单句或16～20字中文逗号/｜双分句，禁空泛水词）",
		CopyFocus:   "直接从当季画面实景与全身配色切入（禁止“XX最怕…”苦情八股） → 第2段只抓2～3个成图可见细节写透体感（禁报零件菜名、禁脑补未戴帽/魔术贴） → 具体尺码正偏/搭配干货利落收尾（禁“都能兼顾”尾巴）",
		VisualScene: "Four candid real-world test shots solving an everyday pain point (commute rush, chilly breeze, humid weather, travel fatigue, or home clutter). Natural daylight or warm indoor practical light, realistic human-scale environment.",
	},
	{
		SlotIndex:   2,
		Code:        "Dir-2",
		Name:        "场景氛围穿搭/陈列向",
		TitleAngle:  "[当季生活场景] + [颜色/品牌/材质单品] + [松弛氛围质感]（12～15字单句或16～20字中文逗号/｜双分句）",
		CopyFocus:   "当季时间与生活场景代入（林间徒步/街拍/咖啡店/居家桌面） → 结合成图全身配色呼应与2～3个可见质感亮点 → 具体尺码或穿搭干货利落收尾",
		VisualScene: "Four atmospheric lifestyle scenes in one cohesive real setting (cafe terrace, clean city streetwalk, sunlit living room, or weekend park), capturing relaxed authentic editorial photography with warm candid framing.",
	},
	{
		SlotIndex:   3,
		Code:        "Dir-3",
		Name:        "硬核细节与材质拆解向",
		TitleAngle:  "[核心材质/工艺参数] + [颜色/品牌/款式] + [实测质感对比]（12～15字单句或16～20字中文逗号/｜双分句）",
		CopyFocus:   "实物上手触感切入 → 结合成图客观写透2～3个高辨识度材质工艺或参数对比（禁把所有普通零件挨个报菜名） → 日常打理或尺码建议利落收尾",
		VisualScene: "Four authentic close-up & medium lifestyle detail shots held or worn naturally in realistic ambient light: crisp macro texture, hardware/stitching craftsmanship, ergonomic grip/drape, and real-world material sheen without studio whiteboards.",
	},
	{
		SlotIndex:   4,
		Code:        "Dir-4",
		Name:        "一物多用与实操技巧向",
		TitleAngle:  "[多搭/实用技巧] + [颜色/品牌/单品] + [省心效率收益]（12～15字单句或16～20字中文逗号/｜双分句）",
		CopyFocus:   "真实搭配或使用切换引出 → 仅描述4张成图中实际拍出来的戴法/搭法（禁编未出镜穿法） → 实用干货收尾",
		VisualScene: "Four cohesive multi-way usage lifestyle frames featuring the SAME person and coherent indoor/outdoor setting demonstrating versatile pairing, styling transitions, or practical step-by-step daily routines.",
	},
	{
		SlotIndex:   5,
		Code:        "Dir-5",
		Name:        "选购对比与规格参考向",
		TitleAngle:  "[尺码/版本选购] + [颜色/品牌/单品] + [不踩坑决策建议]（12～15字单句或16～20字中文逗号/｜双分句）",
		CopyFocus:   "选购纠结切入 → 用2～3条「· 记忆锚点｜核实参数+体感」讲清版型尺码/容量/版本对照 → 一句话下单参考干脆收尾",
		VisualScene: "Four clear, honest everyday buyer-reference shots showing true-to-life scale, full-body or tabletop proportions, real pocket/capacity usage, and front/three-quarter fit angles in consistent daylight.",
	},
}

func isJdBulletStyleCategory(sku model.JdSkuPoolItem, slotIndex int) bool {
	if slotIndex == 5 {
		return true
	}
	joined := strings.Join([]string{sku.CatL1, sku.CatL2, sku.CatL3, sku.SkuName, sku.CollectedTitle}, " ")
	for _, kw := range []string{
		"数码", "手机", "电脑", "办公", "外设", "摄影", "家电", "电器",
		"户外照明", "头灯", "手电", "露营灯", "工具", "五金", "菜谱", "生鲜", "粮油", "积木", "汽车",
	} {
		if strings.Contains(joined, kw) {
			return true
		}
	}
	return false
}

func resolveJdArchetypeBySlot(slotIndex int) jdLifestyleArchetype {
	if slotIndex < 1 || slotIndex > 5 {
		slotIndex = 1
	}
	return jdOrthogonalArchetypes[slotIndex-1]
}

// compileJdFourGridPostPrompt 根据唯一 16:9 多视图事实锚点与方向槽位生成 3:4 4K 四宫格防污染提示词。
func compileJdFourGridPostPrompt(sku model.JdSkuPoolItem, mv model.JdSkuMultiview, slotIndex int) string {
	arch := resolveJdArchetypeBySlot(slotIndex)
	itemName := strings.TrimSpace(sku.SkuName)
	if itemName == "" {
		itemName = strings.TrimSpace(sku.CollectedTitle)
	}
	if itemName == "" {
		itemName = "core e-commerce product"
	}

	backRule := "All 4 panels must preserve exact front/side/back appearance verified in the reference sheet without inventing unverified accessories."
	if !mv.HasBack {
		backRule = "CRITICAL MISSING-BACK RULE: Reference multiview sheet has NO verified back view (hasBack=false). ALL 4 panels MUST capture front, 45-degree three-quarter, side-profile, or partial close-up angles ONLY — STRICTLY FORBIDDEN to generate any rear/back-facing view, back print, rear pocket, or invented back logo."
	}

	return fmt.Sprintf(
		"【参考图定序】\n"+
			"- @图1：16:9 白底商品多视图锚点（【%s】唯一实物外观、配色、材质与结构真值，摘要：%s）\n\n"+
			"【商品解包与防展板污染】\n"+
			"- 严禁把 @图1 的白底展板边框、网格线、微距框或说明文字带入成片！四格均为全画幅真实生活实拍。\n"+
			"- %s\n\n"+
			"【2×2 无缝四宫格实拍任务】\n"+
			"- 方向（Slot %d · %s）：%s\n"+
			"- 生成一张 3:4 竖构图 2×2 四宫格实拍种草组图，四格零白边、零黑框、零分割线、零文字与水印；同主体同景同光影自然连拍，35mm/50mm 自然胶片质感。",
		itemName,
		strings.TrimSpace(mv.Summary),
		backRule,
		arch.SlotIndex,
		arch.Name,
		arch.VisualScene,
	)
}

func isUniformGridDividerLine(rgba *image.RGBA, horizontal bool, fixed int, start, end int) (bool, [3]uint8) {
	length := end - start
	if length <= 0 {
		return false, [3]uint8{}
	}
	step := length / 48
	if step < 1 {
		step = 1
	}

	var sumR, sumG, sumB int
	var minR, minG, minB uint8 = 255, 255, 255
	var maxR, maxG, maxB uint8
	count := 0

	for p := start; p < end; p += step {
		var off int
		if horizontal {
			off = rgba.PixOffset(p, fixed)
		} else {
			off = rgba.PixOffset(fixed, p)
		}
		r, g, b := rgba.Pix[off], rgba.Pix[off+1], rgba.Pix[off+2]
		sumR += int(r)
		sumG += int(g)
		sumB += int(b)
		if r < minR {
			minR = r
		}
		if g < minG {
			minG = g
		}
		if b < minB {
			minB = b
		}
		if r > maxR {
			maxR = r
		}
		if g > maxG {
			maxG = g
		}
		if b > maxB {
			maxB = b
		}
		count++
	}
	if count == 0 {
		return false, [3]uint8{}
	}
	avg := [3]uint8{uint8(sumR / count), uint8(sumG / count), uint8(sumB / count)}
	// 一条纯色分割线/外框的通道极差应很小（<= 22 允许 JPEG 轻微压缩抖动）
	spreadOk := (int(maxR)-int(minR) <= 22) && (int(maxG)-int(minG) <= 22) && (int(maxB)-int(minB) <= 22)
	return spreadOk, avg
}

func colorDistAbs(a, b [3]uint8) int {
	dr := int(a[0]) - int(b[0])
	if dr < 0 {
		dr = -dr
	}
	dg := int(a[1]) - int(b[1])
	if dg < 0 {
		dg = -dg
	}
	db := int(a[2]) - int(b[2])
	if db < 0 {
		db = -db
	}
	if dg > dr {
		dr = dg
	}
	if db > dr {
		dr = db
	}
	return dr
}

func detectCenterSeamBounds(rgba *image.RGBA, horizontal bool, outerStart, outerEnd, crossStart, crossEnd int) (int, int) {
	span := outerEnd - outerStart
	mid := outerStart + span/2
	if span < 32 {
		return mid, mid
	}
	searchHalf := span * 5 / 100
	if searchHalf < 4 {
		searchHalf = 4
	}
	lo := mid - searchHalf
	if lo < outerStart+4 {
		lo = outerStart + 4
	}
	hi := mid + searchHalf
	if hi > outerEnd-4 {
		hi = outerEnd - 4
	}

	// 避开最外端 3% 采样点以免受外边框影响
	crossSpan := crossEnd - crossStart
	trimC := crossSpan * 3 / 100
	cStart, cEnd := crossStart+trimC, crossEnd-trimC
	if cEnd <= cStart {
		cStart, cEnd = crossStart, crossEnd
	}

	// 找到距离中心最近且颜色一致（且优先白/灰/黑分割线）的连续纯色带
	bestLeft, bestRight := -1, -1
	bestDist := 1 << 30
	x := lo
	for x <= hi {
		ok, col := isUniformGridDividerLine(rgba, horizontal, x, cStart, cEnd)
		if !ok {
			x++
			continue
		}
		l := x
		r := x + 1
		for l-1 >= lo {
			okL, colL := isUniformGridDividerLine(rgba, horizontal, l-1, cStart, cEnd)
			if !okL || colorDistAbs(col, colL) > 22 {
				break
			}
			l--
		}
		for r <= hi {
			okR, colR := isUniformGridDividerLine(rgba, horizontal, r, cStart, cEnd)
			if !okR || colorDistAbs(col, colR) > 22 {
				break
			}
			r++
		}
		bandW := r - l
		// 检查是否与相邻图像内容存在对比差，防止四宫格本身恰好有整列纯色误裁
		hasContrast := false
		if l-2 >= outerStart {
			okPrev, colPrev := isUniformGridDividerLine(rgba, horizontal, l-2, cStart, cEnd)
			if !okPrev || colorDistAbs(col, colPrev) > 24 {
				hasContrast = true
			}
		}
		if r+1 < outerEnd {
			okNext, colNext := isUniformGridDividerLine(rgba, horizontal, r+1, cStart, cEnd)
			if !okNext || colorDistAbs(col, colNext) > 24 {
				hasContrast = true
			}
		}
		if hasContrast && bandW >= 1 && bandW <= span*8/100 {
			bandCenter := (l + r) / 2
			d := bandCenter - mid
			if d < 0 {
				d = -d
			}
			if d < bestDist {
				bestDist = d
				bestLeft = l
				bestRight = r
			}
		}
		x = r
	}

	if bestLeft >= 0 && bestRight > bestLeft {
		// 仅向内再轻微修去 1~2px JPEG 抗锯齿边缘毛刺
		pad := span / 600
		if pad < 1 && span >= 120 {
			pad = 1
		}
		if pad > 3 {
			pad = 3
		}
		lTrim := bestLeft - pad
		rTrim := bestRight + pad
		if lTrim > outerStart+8 && rTrim < outerEnd-8 {
			return lTrim, rTrim
		}
		return bestLeft, bestRight
	}
	return mid, mid
}

func trimOuterUniformMargins(rgba *image.RGBA) image.Rectangle {
	b := rgba.Bounds()
	w, h := b.Dx(), b.Dy()
	maxTrimX := w * 4 / 100
	maxTrimY := h * 4 / 100

	isBorderTone := func(c [3]uint8) bool {
		luma := (int(c[0])*299 + int(c[1])*587 + int(c[2])*114) / 1000
		return luma >= 232 || luma <= 26
	}

	left, right := 0, w
	for left < maxTrimX {
		ok, c := isUniformGridDividerLine(rgba, false, left, h*3/100, h-h*3/100)
		if !ok || !isBorderTone(c) {
			break
		}
		left++
	}
	for w-right < maxTrimX && right > left+16 {
		ok, c := isUniformGridDividerLine(rgba, false, right-1, h*3/100, h-h*3/100)
		if !ok || !isBorderTone(c) {
			break
		}
		right--
	}

	top, bottom := 0, h
	for top < maxTrimY {
		ok, c := isUniformGridDividerLine(rgba, true, top, left, right)
		if !ok || !isBorderTone(c) {
			break
		}
		top++
	}
	for h-bottom < maxTrimY && bottom > top+16 {
		ok, c := isUniformGridDividerLine(rgba, true, bottom-1, left, right)
		if !ok || !isBorderTone(c) {
			break
		}
		bottom--
	}

	if right-left < w/2 || bottom-top < h/2 {
		return image.Rect(0, 0, w, h)
	}
	return image.Rect(left, top, right, bottom)
}

func cropToExact3x4Aspect(rect image.Rectangle) image.Rectangle {
	qw := rect.Dx()
	qh := rect.Dy()
	if qw <= 0 || qh <= 0 {
		return rect
	}
	if qw*4 > qh*3 {
		// 太宽：按高度计算目标宽并水平居中裁切
		targetW := (qh * 3) / 4
		if targetW < 1 {
			targetW = 1
		}
		dx := (qw - targetW) / 2
		return image.Rect(rect.Min.X+dx, rect.Min.Y, rect.Min.X+dx+targetW, rect.Max.Y)
	}
	if qw*4 < qh*3 {
		// 太高：按宽度计算目标高并垂直居中裁切
		targetH := (qw * 4) / 3
		if targetH < 1 {
			targetH = 1
		}
		dy := (qh - targetH) / 2
		return image.Rect(rect.Min.X, rect.Min.Y+dy, rect.Max.X, rect.Min.Y+dy+targetH)
	}
	return rect
}

// splitJdFourGridTo3x4Panels 将 2×2 四宫格图片自动探测并剔除外框与中心分割线后，精确四等分并无畸变缩放为 4 张 1440×1920（3:4）JPEG 字节流。
func splitJdFourGridTo3x4Panels(src image.Image) ([4][]byte, error) {
	var out [4][]byte
	if src == nil {
		return out, errors.New("四宫格原图为空")
	}
	srcB := src.Bounds()
	w, h := srcB.Dx(), srcB.Dy()
	if w < 32 || h < 32 {
		return out, fmt.Errorf("四宫格原图尺寸过小（%dx%d）", w, h)
	}

	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	imagedraw.Draw(rgba, rgba.Bounds(), src, srcB.Min, imagedraw.Src)

	inner := trimOuterUniformMargins(rgba)
	leftEnd, rightStart := detectCenterSeamBounds(rgba, false, inner.Min.X, inner.Max.X, inner.Min.Y, inner.Max.Y)
	topEnd, bottomStart := detectCenterSeamBounds(rgba, true, inner.Min.Y, inner.Max.Y, inner.Min.X, inner.Max.X)

	quads := [4]image.Rectangle{
		image.Rect(inner.Min.X, inner.Min.Y, leftEnd, topEnd),
		image.Rect(rightStart, inner.Min.Y, inner.Max.X, topEnd),
		image.Rect(inner.Min.X, bottomStart, leftEnd, inner.Max.Y),
		image.Rect(rightStart, bottomStart, inner.Max.X, inner.Max.Y),
	}

	for idx, q := range quads {
		if q.Dx() < 8 || q.Dy() < 8 {
			return out, fmt.Errorf("第 %d 格裁切区域异常（%dx%d）", idx+1, q.Dx(), q.Dy())
		}
		cropRect := cropToExact3x4Aspect(q)
		dst := image.NewRGBA(image.Rect(0, 0, jdPanelTargetWidth, jdPanelTargetHeight))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), rgba, cropRect, xdraw.Over, nil)

		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jdPanelJPEGQuality}); err != nil {
			return out, fmt.Errorf("编码第 %d 张 3:4 JPEG 失败：%w", idx+1, err)
		}
		out[idx] = buf.Bytes()
	}
	return out, nil
}

// resizeAndCropSingleImageTo3x4JPEG 将单镜头 3:4 成图居中无畸变裁切并等比缩放为 1440×1920 JPEG 字节流。
func resizeAndCropSingleImageTo3x4JPEG(src image.Image) ([]byte, error) {
	if src == nil {
		return nil, errors.New("单镜头生图结果为空")
	}
	sb := src.Bounds()
	if sb.Dx() < 16 || sb.Dy() < 16 {
		return nil, fmt.Errorf("单镜头生图尺寸过小（%dx%d）", sb.Dx(), sb.Dy())
	}
	cropRect := cropToExact3x4Aspect(sb)
	dst := image.NewRGBA(image.Rect(0, 0, jdPanelTargetWidth, jdPanelTargetHeight))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, cropRect, xdraw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jdPanelJPEGQuality}); err != nil {
		return nil, fmt.Errorf("编码 3:4 JPEG 失败：%w", err)
	}
	return buf.Bytes(), nil
}

func (s *Server) pickJdPostImageModel(configured string) string {
	catalog, _ := s.store.ListAiModels()
	sites, _ := s.store.ListAiProviderSites(true)
	isReady := func(modelID string) (string, bool) {
		if strings.TrimSpace(modelID) == "" || len(sites) == 0 {
			return "", false
		}
		canonical, meta := aigateway.CanonicalizeModelInput(modelID, catalog)
		var aliases []string
		var prefs []int64
		if meta != nil {
			aliases = meta.Aliases
			prefs = meta.PreferredSiteIDs
		}
		return canonical, len(aigateway.MatchSitesForModelWithPrefs(sites, canonical, aliases, 0, prefs)) > 0
	}

	// 若项目已显式配置且就绪，尊重项目配置；否则优先选用高画质 4K 绘图模型 gpt-image-2.6-sunburst
	if c := strings.TrimSpace(configured); c != "" && c != "seedream-v5.5" {
		if canon, ok := isReady(c); ok {
			return canon
		}
	}
	if canon, ok := isReady(defaultJdMultiviewModel); ok {
		return canon
	}
	if c := strings.TrimSpace(configured); c != "" {
		return c
	}
	return defaultJdMultiviewModel
}

func (s *Server) findLiveSelfHostMiniMaxSite(ctx context.Context) (*model.AiProviderSite, string) {
	sites, err := s.store.ListAiProviderSites(true)
	if err != nil {
		return nil, "查询站点列表失败"
	}
	var lastMsg string
	for _, site := range sites {
		if !aigateway.IsMiniMaxH3SelfHostSite(site) {
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		st, msg, _ := aigateway.ProbeMiniMaxH3Site(probeCtx, site.BaseURL, site.APIKey)
		cancel()
		if st == "ok" {
			picked := site
			return &picked, msg
		}
		lastMsg = fmt.Sprintf("[%s] %s", site.Name, msg)
	}
	if lastMsg == "" {
		lastMsg = "未启用任何自建 MiniMax-H3-Image 站点"
	}
	return nil, lastMsg
}

// PlanJdPostSKUs 按类目配额规划待产出首篇/下一篇种草图文的 SKU 列表（供 Batch CLI 与自动化运维复用）。
func (s *Server) PlanJdPostSKUs(categoryLevel string, perCategoryLimit int, onlyMultiviewReady bool) ([]model.JdSkuPoolItem, error) {
	list, err := s.store.ListJdSkuPoolFiltered(0, "", "", "", "", "", "", "", "", "", "collected", "", 0)
	if err != nil {
		return nil, err
	}
	level := normalizeJdMultiviewCategoryLevel(categoryLevel)
	limit := perCategoryLimit
	if limit <= 0 {
		limit = 2
	}
	buckets := make(map[string][]model.JdSkuPoolItem)
	keys := make([]string, 0)
	for _, it := range list {
		if onlyMultiviewReady && !isJdSkuMultiviewReady(it) {
			continue
		}
		if it.ProducedCount > 0 || len(it.Items) > 0 {
			continue
		}
		key := resolveJdMultiviewCategoryBucket(it, level)
		if _, ok := buckets[key]; !ok {
			keys = append(keys, key)
		}
		buckets[key] = append(buckets[key], it)
	}
	sort.Strings(keys)
	targets := make([]model.JdSkuPoolItem, 0, len(keys)*limit)
	for _, key := range keys {
		items := buckets[key]
		sort.SliceStable(items, func(i, j int) bool {
			return items[i].ID < items[j].ID
		})
		for i := 0; i < len(items) && i < limit; i++ {
			targets = append(targets, items[i])
		}
	}
	return targets, nil
}

func (s *Server) decodeImageFromGatewayURL(ctx context.Context, skuPoolID int64, rawURL string) (image.Image, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, errors.New("生图结果 URL 为空")
	}
	if strings.HasPrefix(rawURL, "/api/open/v1/files/") {
		rel := strings.TrimPrefix(rawURL, "/api/open/v1/files/")
		if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
			rel = rel[:qIdx]
		}
		safeName := filepath.Base(strings.TrimSpace(rel))
		if safeName == "" || safeName == "." || safeName == ".." || safeName != rel {
			return nil, errors.New("非法站内 AI 输出文件名")
		}
		b, rErr := os.ReadFile(filepath.Join(s.store.DataDir(), "ai-outputs", safeName))
		if rErr != nil {
			return nil, fmt.Errorf("读取站内生成图片失败：%w", rErr)
		}
		img, _, decErr := image.Decode(bytes.NewReader(b))
		return img, decErr
	}
	if strings.HasPrefix(rawURL, "data:image/") || strings.HasPrefix(rawURL, "/api/jd/") {
		_, img, err := s.loadJdCandidateImage(ctx, skuPoolID, rawURL)
		return img, err
	}
	if err := ValidateSafeExternalEndpoint(rawURL, false); err != nil {
		return nil, fmt.Errorf("生图结果 URL 安全校验失败：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := jdImageHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("下载生图结果失败：HTTP %d", resp.StatusCode)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(&buf)
	return img, err
}

func (s *Server) findJdCopyLintScriptPath(copySkill *model.CenterSkill) string {
	candidates := make([]string, 0, 3)
	if copySkill != nil {
		if dir := s.resolveSkillStorageDir(*copySkill); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "scripts", "jd_copy_lint.py"))
		}
	}
	candidates = append(candidates, filepath.Join(s.store.DataDir(), "skills", SkillCodeJdSeedCopywriting, "scripts", "jd_copy_lint.py"))
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// loadJdCopyUserPromptTemplate 优先从 jd-seed-copywriting Skill 目录加载 user_prompt_template.md。
func (s *Server) loadJdCopyUserPromptTemplate(copySkill *model.CenterSkill) string {
	candidates := make([]string, 0, 3)
	if copySkill != nil {
		if dir := s.resolveSkillStorageDir(*copySkill); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "resources", "user_prompt_template.md"))
		}
	}
	if s != nil && s.store != nil {
		candidates = append(
			candidates,
			filepath.Join(s.store.DataDir(), "uploads", "skills", SkillCodeJdSeedCopywriting, "resources", "user_prompt_template.md"),
			filepath.Join(s.store.DataDir(), "skills", SkillCodeJdSeedCopywriting, "resources", "user_prompt_template.md"),
		)
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err == nil {
			if txt := strings.TrimSpace(string(raw)); txt != "" {
				return txt
			}
		}
	}
	return ""
}

func buildJdCurrentSeasonContext(now time.Time) string {
	month := now.Month()
	seasonDesc := "春季"
	forbidHint := "严禁写出“盛夏、酷暑、寒冬、深冬、十二月、一月”等错季月份或季节词"
	switch {
	case month == time.November || month == time.December || month == time.January || month == time.February:
		seasonDesc = "冬季/初冬降温季"
		forbidHint = "严禁写出“三月、四月、五月、六月、七月、八月、九月、阳春、初春、春日、盛夏、酷暑、初秋”等错季月份或季节词"
	case month >= time.June && month <= time.August:
		seasonDesc = "夏季/盛夏高温季"
		forbidHint = "严禁写出“十一月、十二月、一月、初冬、寒冬、深冬、冬日、寒潮”等错季月份或季节词"
	case month >= time.September && month <= time.October:
		seasonDesc = "秋季/降温换季"
		forbidHint = "严禁写出“三月、四月、盛夏、酷暑、寒冬、深冬”等错季月份或季节词"
	}
	return fmt.Sprintf(
		"- 【当前发帖时令锁（一票否决）】：今日为 %s（%s），标题与正文的时间、天气与穿搭场景必须符合当季，**彻底忽略商详标题中“26春季新品/25春夏款/秋款”等电商货盘批次词**，%s！",
		now.Format("2006-01-02"),
		seasonDesc,
		forbidHint,
	)
}

func truncateJdPromptRunes(s string, maxRunes int) string {
	t := strings.TrimSpace(s)
	if t == "" || maxRunes <= 0 {
		return ""
	}
	r := []rune(t)
	if len(r) <= maxRunes {
		return t
	}
	return strings.TrimSpace(string(r[:maxRunes])) + "…"
}

func buildJdCopyVisualFactsContext(mv model.JdSkuMultiview, productVisualFacts, envVisualFacts string) string {
	var parts []string
	if s := truncateJdPromptRunes(mv.Summary, 240); s != "" {
		parts = append(parts, "16:9多视图实物摘要："+s)
	}
	if s := truncateJdPromptRunes(productVisualFacts, 280); s != "" {
		parts = append(parts, "编排器核实外观："+s)
	}
	if s := truncateJdPromptRunes(envVisualFacts, 180); s != "" {
		parts = append(parts, "成图实景环境："+s)
	}
	if len(parts) == 0 {
		return "- 【已核实视觉外观与场景事实】：严格对照传入的 4 张 3:4 成图肉眼所见撰写，严禁脑补未戴帽、未见魔术贴袖口等虚构细节。"
	}
	return "- 【已核实视觉外观与场景事实（严禁脑补未出镜细节）】：\n  " + strings.Join(parts, "\n  ")
}

// buildJdCopyBaseUserPrompt 优先使用 Skill 资源模板渲染种草文案用户提示词，模板缺失时回退内置 Go 字符串模板。
func (s *Server) buildJdCopyBaseUserPrompt(
	copySkill *model.CenterSkill,
	arch jdLifestyleArchetype,
	backConstraint, seasonContext, visualFactsContext, factText, bodyStructureRule string,
) string {
	if tpl := s.loadJdCopyUserPromptTemplate(copySkill); tpl != "" {
		replacer := strings.NewReplacer(
			"{{slot_index}}", strconv.Itoa(arch.SlotIndex),
			"{{arch_code}}", arch.Code,
			"{{arch_name}}", arch.Name,
			"{{title_angle}}", arch.TitleAngle,
			"{{copy_focus}}", arch.CopyFocus,
			"{{back_constraint}}", backConstraint,
			"{{season_context}}", seasonContext,
			"{{visual_facts_context}}", visualFactsContext,
			"{{fact_text}}", factText,
			"{{body_structure_rule}}", strings.TrimRight(bodyStructureRule, "\r\n"),
		)
		return replacer.Replace(tpl)
	}
	return fmt.Sprintf(
		"请对照上传的 4 张 3:4 成图（顺序为 01～04）、《已核实视觉与时令约束》与《商品事实锚点》，按分配好的第 %d 槽位创作方向撰写 1 篇冲刺京东「人审优质」标准的种草图文。\n\n"+
			"【创作方向（Slot %d）】%s（%s）\n"+
			"- 标题公式：%s\n"+
			"- 正文重点：%s\n"+
			"- %s\n"+
			"%s\n"+
			"%s\n"+
			"- 【看图说话防脑补锁（一票否决）】：只写 4 张成图中真实拍出的穿着形态与细节！图中模特未戴帽时严禁写“连帽戴上有型”，无袖口魔术贴特写时严禁编造“魔术贴调节带”，未拍变形穿法（如当围脖/一帽三戴/拆胆）严禁写入文案！局部未露主品的图（如仅拍鞋脚）仅作氛围呼应。\n"+
			"- 【去水词与拒绝报菜名】：严禁挨个点名 ≥4 个普通部位（主拉链顺滑/手机钥匙放进去不担心掉等套话）凑字数；严禁“XX最怕/最烦…”苦情八股开头，严禁“都能用/都能兼顾/随便搭都好看/利落又耐看”万能尾巴收尾，严禁使用“姐妹/宝子/轻到没存在感/行头瞬间/氛围感拉满/XX神器”等软文词。\n\n"+
			"%s\n\n"+
			"【输出格式铁律】\n"+
			"1. `title`：严格 12～20 字（冲优甜区 13～17 字）：12～15 字用紧凑单句，16～20 字必须用中文标点（，/！/：）或 ｜ 拆分为双分句；必须包含具体颜色/品牌/材质特征与具象体感收益，严禁零标点长句与“这件XX防风又轻便”水词，严禁空格断句、半角标点及句尾句号。\n"+
			"2. `alt_titles`：提供 2 个备选标题，分别覆盖紧凑单句式（12～15字）与双分句标点/｜式（15～18字），风格正交不重复。\n"+
			"%s"+
			"4. `overlay_headline`：6～12 字封面主花字；`overlay_tags`：2～3 个 2～5 字短标签。\n\n"+
			"请严格只输出如下 JSON 对象：\n"+
			`{"title":"","alt_titles":["",""],"body_text":"","overlay_headline":"","overlay_tags":["",""]}`,
		arch.SlotIndex,
		arch.SlotIndex,
		arch.Code,
		arch.Name,
		arch.TitleAngle,
		arch.CopyFocus,
		backConstraint,
		seasonContext,
		visualFactsContext,
		factText,
		bodyStructureRule,
	)
}

// resolveRecommendedLoraParams 从编排器推荐的 recommended_lora 字典中解析 LoRA 别名与权重缩放系数。
func resolveRecommendedLoraParams(rec map[string]any) (string, *float64) {
	if len(rec) == 0 {
		return "", nil
	}
	var loraName string
	for _, key := range []string{"lora", "alias", "lora_alias", "loraAlias"} {
		raw, ok := rec[key]
		if !ok || raw == nil {
			continue
		}
		if s := strings.TrimSpace(fmt.Sprintf("%v", raw)); s != "" && s != "<nil>" && !strings.EqualFold(s, "none") {
			loraName = s
			break
		}
	}
	var scalePtr *float64
	for _, key := range []string{"scale", "lora_scale", "loraScale", "recommended_scale", "recommendedScale"} {
		raw, ok := rec[key]
		if !ok || raw == nil {
			continue
		}
		var parsed float64
		var valid bool
		switch v := raw.(type) {
		case float64:
			parsed, valid = v, true
		case float32:
			parsed, valid = float64(v), true
		case int:
			parsed, valid = float64(v), true
		case int64:
			parsed, valid = float64(v), true
		case json.Number:
			if f, err := v.Float64(); err == nil {
				parsed, valid = f, true
			}
		case string:
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				parsed, valid = f, true
			}
		}
		if valid && parsed >= 0 {
			val := parsed
			scalePtr = &val
			break
		}
	}
	return loraName, scalePtr
}

func appendUniqueSiteID(list []int64, siteID int64) []int64 {
	if siteID <= 0 {
		return list
	}
	for _, existing := range list {
		if existing == siteID {
			return list
		}
	}
	return append(list, siteID)
}

func runJdCopyLintScript(ctx context.Context, scriptPath string, payload map[string]any) (*jdCopyLintReport, error) {
	if strings.TrimSpace(scriptPath) == "" {
		return &jdCopyLintReport{
			Status:   "SKIPPED",
			Passed:   true,
			Warnings: []string{"未在磁盘检测到 jd_copy_lint.py，跳过脚本扫描"},
			Errors:   make([]string, 0),
		}, nil
	}
	rawIn, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, "python3", scriptPath, "lint-json", "--json-stdin")
	cmd.Stdin = bytes.NewReader(rawIn)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	outBytes := bytes.TrimSpace(stdout.Bytes())
	var rep jdCopyLintReport
	if len(outBytes) > 0 && json.Unmarshal(outBytes, &rep) == nil {
		return &rep, nil
	}
	if runErr != nil {
		return nil, fmt.Errorf("jd_copy_lint.py 执行失败：%v (%s)", runErr, strings.TrimSpace(stderr.String()))
	}
	return nil, errors.New("jd_copy_lint.py 未返回合法 JSON 报告")
}

func buildJdSkuStructuredAnchor(sku model.JdSkuPoolItem, factText string) map[string]any {
	return map[string]any{
		"sku_id":          sku.SkuID,
		"sku_name":        sku.SkuName,
		"cat_l1":          sku.CatL1,
		"cat_l2":          sku.CatL2,
		"cat_l3":          sku.CatL3,
		"collected_title": sku.CollectedTitle,
		"brand":           sku.Brand,
		"shop_name":       sku.ShopName,
		"spec_text":       factText,
		"props":           sku.Props,
	}
}

var (
	reJdBulletPrefix  = regexp.MustCompile(`^[·•▪▸・∙]\s*(.+)$`)
	reJdMultiNewline  = regexp.MustCompile(`\n{3,}`)
	reJdHorizSpaces   = regexp.MustCompile(`[ \t]+`)
	reJdFullWidthPads = regexp.MustCompile(`[ \t]*([，。！？；：、｜（）])[ \t]*`)
)

func isJdBulletSymbol(r rune) bool {
	return r == '·' || r == '•' || r == '▪' || r == '▸' || r == '\u30fb' || r == '\u2219'
}

func isJdWordRune(r rune) bool {
	return (r >= 0x4e00 && r <= 0x9fff) || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func isJdSentenceEnd(r rune) bool {
	return r == '。' || r == '！' || r == '？'
}

func finalizeJdSegmentEnding(segment string, allowAddPeriod bool) string {
	s := strings.TrimRight(segment, " \t")
	if s == "" {
		return ""
	}
	last, size := utf8.DecodeLastRuneInString(s)
	if isJdSentenceEnd(last) {
		return s
	}
	if last == '，' || last == '、' || last == '；' {
		return s[:len(s)-size] + "。"
	}
	if allowAddPeriod && (isJdWordRune(last) || last == '）' || last == ')') {
		return s + "。"
	}
	return s
}

func splitJdSentences(text string) []string {
	var out []string
	var buf strings.Builder
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		buf.WriteRune(r)
		if isJdSentenceEnd(r) {
			for i+1 < len(runes) && isJdSentenceEnd(runes[i+1]) {
				i++
				buf.WriteRune(runes[i])
			}
			s := strings.TrimSpace(buf.String())
			if s != "" {
				out = append(out, s)
			}
			buf.Reset()
		}
	}
	if rest := strings.TrimSpace(buf.String()); rest != "" {
		out = append(out, rest)
	}
	return out
}

// normalizeJdSeedBodyParagraphs 将单行、粘连分点或含多余空格的种草正文归一化为「痛点导入 + 独立分点 + 场景/尺码收尾」多段换行文本。
func normalizeJdSeedBodyParagraphs(raw string) string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	normalized = reJdHorizSpaces.ReplaceAllString(normalized, " ")
	normalized = reJdFullWidthPads.ReplaceAllString(normalized, "$1")
	normalized = strings.TrimSpace(normalized)
	if normalized == "" {
		return ""
	}

	allowAddPeriod := utf8.RuneCountInString(normalized) <= 245

	// 1. 识别分点符号：
	//    (a) 任意位置「· 2~20字标签｜/|(」直接断行，且前句缺少句末标点时自动补句号；
	//    (b) 句末标点后紧跟「· 2~20字标签：」；
	//    (c) 空白分隔型「 · 3字以上内容」；不误拆词中圆点（如「阿迪达斯·三叶草」）。
	runes := []rune(normalized)
	var b strings.Builder
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if isJdBulletSymbol(r) {
			prevIsBoundary := i == 0 || runes[i-1] == '\n' || runes[i-1] == ' ' || runes[i-1] == '\t' ||
				runes[i-1] == '。' || runes[i-1] == '！' || runes[i-1] == '？' || runes[i-1] == '；'
			j := i + 1
			for j < len(runes) && (runes[j] == ' ' || runes[j] == '\t') {
				j++
			}
			hasPipeLabel := false
			hasColonLabel := false
			labelLen := 0
			for k := j; k < len(runes) && labelLen <= 20; k++ {
				rk := runes[k]
				if rk == '\n' || isJdBulletSymbol(rk) || rk == '，' || isJdSentenceEnd(rk) || rk == '；' {
					break
				}
				if rk == '｜' || rk == '|' {
					if labelLen >= 2 {
						hasPipeLabel = true
					}
					break
				}
				if rk == '：' || rk == ':' {
					if labelLen >= 2 {
						hasColonLabel = true
					}
					break
				}
				labelLen++
			}

			spacedBullet := i > 0 && (runes[i-1] == ' ' || runes[i-1] == '\t') &&
				i+1 < len(runes) && (runes[i+1] == ' ' || runes[i+1] == '\t') &&
				j+2 < len(runes) && isJdWordRune(runes[j]) && isJdWordRune(runes[j+1]) && isJdWordRune(runes[j+2])

			if hasPipeLabel || (prevIsBoundary && hasColonLabel) || spacedBullet {
				cur := strings.TrimRight(b.String(), " \t")
				b.Reset()
				if cur != "" {
					if !strings.HasSuffix(cur, "\n") {
						cur = finalizeJdSegmentEnding(cur, allowAddPeriod)
						b.WriteString(cur)
						b.WriteByte('\n')
					} else {
						b.WriteString(cur)
					}
				}
				b.WriteString("· ")
				i = j - 1
				continue
			}
		}
		b.WriteRune(r)
	}

	rawLines := strings.Split(b.String(), "\n")
	cleanedRaw := make([]string, 0, len(rawLines))
	for _, ln := range rawLines {
		t := strings.TrimSpace(ln)
		if t != "" {
			cleanedRaw = append(cleanedRaw, t)
		}
	}

	lines := make([]string, 0, len(cleanedRaw)+2)
	for i, ln := range cleanedRaw {
		m := reJdBulletPrefix.FindStringSubmatch(ln)
		if len(m) == 0 {
			lines = append(lines, ln)
			continue
		}
		cleanBullet := "· " + strings.TrimSpace(m[1])
		isLastOrFollowedByPara := i == len(cleanedRaw)-1 || !reJdBulletPrefix.MatchString(cleanedRaw[i+1])
		if isLastOrFollowedByPara && strings.ContainsAny(cleanBullet, "｜|：:") {
			splitIdx := -1
			for idx, cr := range cleanBullet {
				if isJdSentenceEnd(cr) {
					splitIdx = idx + utf8.RuneLen(cr)
					break
				}
			}
			if splitIdx > 0 && splitIdx < len(cleanBullet) {
				headPart := strings.TrimSpace(cleanBullet[:splitIdx])
				tailPart := strings.TrimSpace(cleanBullet[splitIdx:])
				if utf8.RuneCountInString(tailPart) >= 8 && !strings.ContainsAny(tailPart, "｜|") {
					lines = append(lines, headPart, tailPart)
					continue
				}
			}
		}
		lines = append(lines, cleanBullet)
	}

	hasBullets := false
	for _, ln := range lines {
		if reJdBulletPrefix.MatchString(ln) {
			hasBullets = true
			break
		}
	}
	if len(lines) == 1 && !hasBullets {
		sentences := splitJdSentences(lines[0])
		if len(sentences) >= 3 {
			switch len(sentences) {
			case 3:
				return strings.Join(sentences, "\n\n")
			case 4:
				return strings.Join([]string{sentences[0], sentences[1] + sentences[2], sentences[3]}, "\n\n")
			default:
				return strings.Join([]string{
					sentences[0] + sentences[1],
					strings.Join(sentences[2:len(sentences)-1], ""),
					sentences[len(sentences)-1],
				}, "\n\n")
			}
		}
	}

	var out strings.Builder
	for i, cur := range lines {
		if i > 0 {
			prevIsBullet := reJdBulletPrefix.MatchString(lines[i-1])
			curIsBullet := reJdBulletPrefix.MatchString(cur)
			if prevIsBullet && curIsBullet {
				out.WriteByte('\n')
			} else {
				out.WriteString("\n\n")
			}
		}
		out.WriteString(cur)
	}

	res := reJdMultiNewline.ReplaceAllString(out.String(), "\n\n")
	return strings.TrimSpace(res)
}

func (s *Server) generateAndHealJdSeedCopy(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	mv model.JdSkuMultiview,
	productVisualFacts string,
	envVisualFacts string,
	panelDataURIs []string,
	slotIndex int,
	copywritingModel string,
	copySkillID int64,
	actorName string,
) (*jdCopyDraftOutput, *jdCopyLintReport, string, error) {
	var skillPrompt string
	var copySkill *model.CenterSkill
	if copySkillID > 0 {
		skillPrompt = s.resolveJdGraphicSkillPrompt(copySkillID)
		if sk, err := s.store.GetCenterSkill(copySkillID); err == nil && sk != nil {
			copySkill = sk
		}
	} else {
		p, sk, err := s.resolveProjectSkillPrompt(
			"jd_graphic",
			SkillCodeJdSeedCopywriting,
			[]string{"jd_graphic"},
			jdSeedCopywritingFallbackMarkdown,
		)
		if err != nil {
			return nil, nil, "", err
		}
		skillPrompt = p
		copySkill = sk
	}

	arch := resolveJdArchetypeBySlot(slotIndex)
	factText := buildJdSkuFactAnchorText(&sku)
	anchorMap := buildJdSkuStructuredAnchor(sku, factText)
	mvMeta := map[string]any{
		"verified_views": mv.VerifiedViews,
		"has_side":       mv.HasSide,
		"has_back":       mv.HasBack,
	}
	catJoined := strings.TrimSpace(strings.Trim(strings.Join([]string{sku.CatL1, sku.CatL2, sku.CatL3}, "/"), "/"))

	backConstraint := "已核实包含背面视角，仅可描述图中真实可见细节。"
	if !mv.HasBack {
		backConstraint = "【铁律：has_back=false】当前商品无背面实证，且 4 张成图不含背面视图；全篇标题、正文与花字严禁出现任何后背印花、背面图案、后贴袋或背部剪裁描写！"
	}

	now := time.Now()
	seasonContext := buildJdCurrentSeasonContext(now)
	visualFactsContext := buildJdCopyVisualFactsContext(mv, productVisualFacts, envVisualFacts)

	bodyStructureRule := "3. `body_text`：80～250 字（冲优黄金甜区 125～180 字），全角中文标点，**必须写成 2～3 个紧凑自然口语短段落**（段落之间以 `\\n\\n` 空行分隔）：①当季画面配色切入 → ②第 2 段只抓 2～3 个成图可见的独占细节写透体感（严禁报零件菜名、严禁脑补未戴帽或魔术贴） → ③具体尺码/洗护干货收尾（严禁“都能兼顾”尾巴）。**严禁使用「· 小标题｜」说明书式分点**，严禁连续 9 字照抄商详原文。\n"
	if isJdBulletStyleCategory(sku, arch.SlotIndex) {
		bodyStructureRule = "3. `body_text`：80～250 字（冲优黄金甜区 125～185 字），全角中文标点，首段当季场景/需求切入后空一行（`\\n\\n`），中间使用 2～3 条精炼的「· 记忆锚点｜核实参数 + 真人实测体感」分点（单条一行，`\\n` 分隔），末段选型或尺码干货空一行（`\\n\\n`）直接收尾，严禁连续 9 字照抄商详原文。\n"
	}

	sysPrompt := strings.TrimSpace(skillPrompt) + "\n\n你现在是京东真实素人穿搭/实测笔记作者（非电商客服）。请严格对照传入的 4 张 3:4 实拍成图、《当前发帖时令锁》、《已核实视觉外观与场景事实》与《商品事实锚点》，做到：1) 标题 12～15 字用单句，16～20 字必须用中文逗号或｜拆双分句且含颜色/品牌/材质锚点；2) 严格对齐当前真实季节与月份，忽略商详“26春季新品”等货盘批次词；3) 图中未戴帽禁写“戴上有型”，未拍魔术贴禁编“魔术贴调节带”，第2段只聚焦 2～3 个可见细节写透不报菜名，结尾只留尺码/打理干货不要“都能兼顾”尾巴。输出纯 JSON，不要任何 Markdown 代码块以外的解释文字。"
	baseUserPrompt := s.buildJdCopyBaseUserPrompt(copySkill, arch, backConstraint, seasonContext, visualFactsContext, factText, bodyStructureRule)

	lintScript := s.findJdCopyLintScriptPath(copySkill)
	var draft jdCopyDraftOutput
	var lastReport *jdCopyLintReport
	currentPrompt := baseUserPrompt

	for attempt := 0; attempt <= jdCopyMaxHealRetry; attempt++ {
		resp, err := aigateway.InvokeMultimodalChat(ctx, s.store, aigateway.ChatInvokeRequest{
			Model:        copywritingModel,
			SystemPrompt: sysPrompt,
			Prompt:       currentPrompt,
			Images:       panelDataURIs,
			MaxTokens:    1600,
			ScopeType:    "project",
			ProjectKey:   "jd_graphic",
			DisablePE:    true,
			CreatedBy:    actorName,
		})
		if err != nil {
			return nil, nil, baseUserPrompt, err
		}
		jsonStr := extractJSONBlock(resp.Content)
		if jsonStr == "" || json.Unmarshal([]byte(jsonStr), &draft) != nil {
			if attempt == jdCopyMaxHealRetry {
				return nil, nil, baseUserPrompt, errors.New("文案模型未返回合法 JSON 稿件")
			}
			currentPrompt = baseUserPrompt + "\n\n【格式纠偏】上一次输出未能解析为合法 JSON，请严格仅输出合法 JSON 对象。"
			continue
		}

		draft.Title = strings.TrimSpace(draft.Title)
		draft.BodyText = normalizeJdSeedBodyParagraphs(draft.BodyText)
		if draft.Title == "" || draft.BodyText == "" {
			if attempt == jdCopyMaxHealRetry {
				return nil, nil, baseUserPrompt, errors.New("生成的种草标题或正文为空")
			}
			currentPrompt = baseUserPrompt + "\n\n【完整性纠偏】title 与 body_text 均不能为空，请重新输出完整 JSON。"
			continue
		}

		lintInput := map[string]any{
			"sku_fact_anchor":  anchorMap,
			"multiview_meta":   mvMeta,
			"cropped_4_images": []string{"01.jpg", "02.jpg", "03.jpg", "04.jpg"},
			"slot_index":       arch.SlotIndex,
			"archetype":        arch.Name,
			"category":         catJoined,
			"ref_date":         now.Format("2006-01-02"),
			"title":            draft.Title,
			"alt_titles":       draft.AltTitles,
			"body_text":        draft.BodyText,
			"overlay_headline": strings.TrimSpace(draft.OverlayHeadline),
			"overlay_tags":     draft.OverlayTags,
		}
		rep, lErr := runJdCopyLintScript(ctx, lintScript, lintInput)
		if lErr != nil {
			// 若脚本不可用则记录警告不阻断成稿
			lastReport = &jdCopyLintReport{
				Status:     "WARN",
				Passed:     true,
				Warnings:   []string{lErr.Error()},
				Errors:     make([]string, 0),
				RetryCount: attempt,
			}
			break
		}
		rep.RetryCount = attempt
		lastReport = rep
		if rep.Passed || len(rep.Errors) == 0 {
			break
		}
		if attempt < jdCopyMaxHealRetry {
			prevJSON, _ := json.Marshal(draft)
			fixPrompt := strings.TrimSpace(rep.AutoFixPrompt)
			if fixPrompt == "" {
				fixPrompt = "请清零以下错误：\n" + strings.Join(rep.Errors, "\n")
			}
			currentPrompt = fmt.Sprintf(
				"上一稿 JSON 如下：\n%s\n\n%s",
				string(prevJSON),
				fixPrompt,
			)
		}
	}

	return &draft, lastReport, baseUserPrompt, nil
}

// POST /api/jd/graphic/skus/{id}/generate-post
func (s *Server) handleGenerateJdSkuPost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
		return
	}
	var req JdAutoGeneratePostReq
	_ = decodeJSON(r, &req)

	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	sku, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || sku == nil {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	res, status, gErr := s.GenerateOneJdSkuPost(r.Context(), *sku, req, uid, orgID, orgName, actorName, extractClientIP(r), isSupplier)
	if gErr != nil {
		writeErr(w, status, gErr.Error())
		return
	}
	writeOK(w, res)
}

var personaLazyGenLocks sync.Map

func getPersonaLazyLock(uid string) *sync.Mutex {
	mu, _ := personaLazyGenLocks.LoadOrStore(uid, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

func extractPersonaUIDAndMultiviewPrompt(orchResult jdOrchestratorResult) (string, string) {
	personaMap, _ := orchResult.SelectedAssets["persona_card"].(map[string]any)
	if len(personaMap) == 0 {
		personaMap = nil
	}
	pickField := func(keys ...string) string {
		for _, k := range keys {
			if s := jsonStringField(personaMap, k); s != "" {
				return s
			}
		}
		return ""
	}
	uid := pickField("asset_uid", "assetUid", "id")
	if uid != "" && !strings.HasPrefix(uid, "persona:") {
		uid = "persona:" + uid
	}
	promptCN := pickField("multiview_prompt_cn", "multiviewPromptCn")
	if promptCN == "" {
		gender := firstNonEmptySkillText(pickField("gender"), "男")
		if strings.EqualFold(gender, "male") {
			gender = "男"
		} else if strings.EqualFold(gender, "female") {
			gender = "女"
		}
		age := firstNonEmptySkillText(pickField("age"), "25岁")
		appearance := pickField("distilled_appearance_cn", "face_bone")
		hair := pickField("hair")
		if appearance == "" {
			appearance = fmt.Sprintf("一位%s真实东亚%s性素人模特，面部骨相自然立体，素颜清透肌肤纹理真实", age, gender)
		}
		if hair == "" {
			hair = "自然日常清爽发型"
		}
		promptCN = fmt.Sprintf(
			"16:9 横幅商业角色设定板，1行×4列等宽无边框网格，四格统一纯白无缝背景，人物严禁跨格与压线。"+
				"同一位东亚%s性素人模特（%s，%s，发型：%s，全四格同一张脸、同一五官骨相与发型比例），统一身穿素净纯白基础圆领短袖T恤、深炭灰直筒休闲长裤与极简纯白运动鞋（无外搭、无墨镜、无口罩、无文字商标）。"+
				"从左到右四格固定顺序：第1格正面平视全身自然站姿，双臂自然垂落不挡腰线；第2格严格左侧90度正侧面全身完整轮廓；第3格严格180度正背面全身（背对镜头不回头，完整呈现后脑发型层次与衣裤鞋背面）；第4格正面平视头肩脸部近景特写，清晰展现干净发际线、双眼、鼻唇与真实肌肤微肌理。"+
				"日常自然实拍真人风格：大型自然窗光柔和均匀漫射，全画幅 85毫米自然人像镜头平视拍摄，真实白平衡与原生皮肤纹理，脚底保留极轻微自然接触阴影。"+
				"负面提示词：墨镜，太阳镜，口罩，多余人物，文字，字母，水印，Logo，分隔线，黑框，网格线，冲锋衣外搭，过曝美颜磨皮，塑料假脸，畸形手脚，跨格裁切。",
			gender, age, appearance, hair,
		)
	}
	return uid, promptCN
}

func (s *Server) ensureJdPersonaMultiviewCached(
	ctx context.Context,
	skuID int64,
	personaUID string,
	promptCN string,
	imageModel string,
	qualityParam string,
	targetSiteID int64,
	minGenArea *int,
	actorName string,
	clientIP string,
	acquireSem func() bool,
	releaseSem func(),
) string {
	uid := strings.TrimSpace(personaUID)
	if uid == "" || strings.TrimSpace(promptCN) == "" {
		return ""
	}
	mu := getPersonaLazyLock(uid)
	mu.Lock()
	defer mu.Unlock()

	if existing, err := s.store.GetJdVisualAssetByUID(uid); err == nil && existing != nil {
		fp := strings.TrimSpace(existing.FilePath)
		if fp != "" {
			if st, sErr := os.Stat(fp); sErr == nil && !st.IsDir() && st.Size() > 1024 {
				return fp
			}
		}
	}

	if !acquireSem() {
		return ""
	}
	task, sErr := aigateway.SubmitImageGeneration(ctx, s.store, aigateway.ImageInvokeRequest{
		Model:             imageModel,
		Prompt:            promptCN,
		AspectRatio:       "16:9",
		Resolution:        "4K",
		Quality:           qualityParam,
		MinGenerationArea: minGenArea,
		SiteID:            targetSiteID,
		ScopeType:         "project",
		ProjectKey:        "jd_graphic",
		DisablePE:         true,
		Extra: map[string]any{
			"purpose":     "jd_persona_multiview_lazy_cache",
			"persona_uid": uid,
		},
		CreatedBy: actorName,
		ClientIP:  clientIP,
	})
	var doneTask *model.AiTask
	if sErr == nil {
		doneTask, sErr = s.pollAiTaskUntilTerminal(ctx, task, 10*time.Minute)
	}
	releaseSem()
	if sErr != nil || doneTask == nil || len(doneTask.ResultURLs) == 0 {
		log.Printf("[jd-persona-lazy] 人物三视图首次懒生成失败 uid=%s err=%v", uid, sErr)
		return ""
	}
	img, dErr := s.decodeImageFromGatewayURL(ctx, skuID, doneTask.ResultURLs[0])
	if dErr != nil || img == nil {
		log.Printf("[jd-persona-lazy] 人物三视图下载解码失败 uid=%s err=%v", uid, dErr)
		return ""
	}

	var buf bytes.Buffer
	if eErr := png.Encode(&buf, img); eErr != nil {
		log.Printf("[jd-persona-lazy] 人物三视图 PNG 编码失败 uid=%s err=%v", uid, eErr)
		return ""
	}

	bareID := strings.TrimPrefix(uid, "persona:")
	safeName := sanitizeVisualAssetFileName(uid, bareID+".png")
	dstDir := filepath.Join(s.store.JdVisualAssetsDir(), model.JdVisualAssetKindPersonaCard)
	if mkErr := os.MkdirAll(dstDir, 0o755); mkErr != nil {
		log.Printf("[jd-persona-lazy] 创建人设缓存目录失败 uid=%s err=%v", uid, mkErr)
		return ""
	}
	dstPath := filepath.Join(dstDir, safeName)
	tmpPath := dstPath + ".tmp"
	if wErr := os.WriteFile(tmpPath, buf.Bytes(), 0o644); wErr != nil {
		log.Printf("[jd-persona-lazy] 写入人设缓存文件失败 uid=%s err=%v", uid, wErr)
		return ""
	}
	if rErr := os.Rename(tmpPath, dstPath); rErr != nil {
		_ = os.Remove(tmpPath)
		return ""
	}
	fileURL := buildVisualAssetFileURL(model.JdVisualAssetKindPersonaCard, safeName)
	if _, bErr := s.store.BindJdVisualPersonaCardImage(uid, dstPath, fileURL); bErr != nil {
		log.Printf("[jd-persona-lazy] 回写人设卡数据库/快照失败 uid=%s err=%v", uid, bErr)
	}
	return dstPath
}

// GenerateOneJdSkuPost 执行单条 SKU 种草图文的完整闭环（多视图锚点 + 三图/器物资产融合 + 4K去缝切图 + 文案机检自愈落库）。
func (s *Server) GenerateOneJdSkuPost(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	req JdAutoGeneratePostReq,
	uid, orgID int64,
	orgName, actorName, clientIP string,
	isSupplier bool,
) (map[string]any, int, error) {
	id := sku.ID
	if isSupplier && sku.OrgID != orgID {
		return nil, http.StatusForbidden, errors.New("无权操作其他机构的 SKU")
	}

	resolved := s.resolveJdGraphicAiConfig()
	if resolved.HasRecord && !resolved.AiEnabled {
		return nil, http.StatusForbidden, errors.New("京东图文项目尚未开启 AI 效能服务")
	}

	queryOrg := int64(0)
	if isSupplier {
		queryOrg = orgID
	}
	preDetail, err := s.store.GetJdSkuPoolWithItems(queryOrg, id, "")
	if err != nil || preDetail == nil || preDetail.Item == nil {
		return nil, http.StatusInternalServerError, errors.New("读取 SKU 现有稿件明细失败")
	}

	maxCount := store.ClampJdMaxCount(sku.MaxCount)
	if len(preDetail.Item.Items) >= maxCount {
		return nil, http.StatusBadRequest, fmt.Errorf("该 SKU 已达最大可制作篇数上限（%d 篇），请勿重复生成", maxCount)
	}

	slotIndex := req.SlotIndex
	if slotIndex <= 0 {
		usedSlots := make(map[int]bool, len(preDetail.Item.Items))
		for _, it := range preDetail.Item.Items {
			if it.SlotIndex >= 1 && it.SlotIndex <= 5 {
				usedSlots[it.SlotIndex] = true
			}
		}
		for sIdx := 1; sIdx <= maxCount; sIdx++ {
			if !usedSlots[sIdx] {
				slotIndex = sIdx
				break
			}
		}
		if slotIndex <= 0 {
			slotIndex = 1
		}
	}
	if slotIndex > maxCount {
		return nil, http.StatusBadRequest, fmt.Errorf("指定槽位（%d）超出该 SKU 最大制作上限（%d 篇）", slotIndex, maxCount)
	}

	var mv model.JdSkuMultiview
	if isJdSkuMultiviewReady(sku) {
		mv = *sku.Multiview
	} else {
		if !req.AutoBuildMultiview {
			return nil, http.StatusBadRequest, errors.New("当前 SKU 尚未生成 16:9 多视图档案板，请先生成多视图或启用 autoBuildMultiview")
		}
		built, mvErr := s.GenerateOneJdSkuMultiview(ctx, sku, jdMultiviewGenerateReq{
			LabelMode:    "none",
			ReuseIfReady: true,
		}, actorName, clientIP)
		if mvErr != nil {
			return nil, aiInvokeErrorStatus(mvErr), errors.New("自动补全 16:9 多视图失败：" + mvErr.Error())
		}
		mv = *built
		sku.Multiview = built
	}

	// 1. 严格仅取 sku.Multiview.URL 作为物理事实锚点
	mvRaw, _, err := s.loadJdCandidateImage(ctx, sku.ID, mv.URL)
	if err != nil || len(mvRaw) == 0 {
		return nil, http.StatusBadRequest, errors.New("无法读取 16:9 多视图档案板文件，请重新生成多视图后再试")
	}
	mvMime := http.DetectContentType(mvRaw)
	if !strings.HasPrefix(mvMime, "image/") {
		mvMime = "image/png"
	}
	mvRef := "data:" + mvMime + ";base64," + base64.StdEncoding.EncodeToString(mvRaw)

	// 2. 通过「图文Prompt编排」Skill + 系统视觉资产库快照构建单镜头/四宫格输入（默认 single 模式）
	useVisualAssets := true
	if req.UseVisualAssets != nil {
		useVisualAssets = *req.UseVisualAssets
	}
	runMode := strings.ToLower(strings.TrimSpace(req.Mode))
	if runMode != "grid" {
		runMode = "single"
	}
	orchResult := s.orchestrateJdPostWithSkill(ctx, sku, mv, mvRaw, mvRef, slotIndex, useVisualAssets, req.PromptSkillID, runMode, req.EnvMode, false)
	if orchResult.Skipped {
		reason := firstNonEmptySkillText(orchResult.SkipReason, "当前视觉资产库暂无匹配场景或资产，已跳过生图")
		s.store.RecordBizLog(
			"jd_graphic",
			orgID,
			orgName,
			uid,
			actorName,
			"智能跳过种草成篇",
			sku.SkuName,
			fmt.Sprintf("SKU=%s · 槽位=%d · SKIPPED: %s", sku.SkuID, slotIndex, reason),
		)
		return map[string]any{
			"status":               "SKIPPED",
			"skipped":              true,
			"skipReason":           reason,
			"skip_reason":          reason,
			"skuId":                sku.ID,
			"sku_id":               sku.ID,
			"skuCode":              sku.SkuID,
			"slotIndex":            slotIndex,
			"mode":                 runMode,
			"envMode":              orchResult.EnvMode,
			"env_mode":             orchResult.EnvMode,
			"bodyZone":             orchResult.BodyZone,
			"body_zone":            orchResult.BodyZone,
			"multimodalUsed":       orchResult.MultimodalUsed,
			"multimodal_used":      orchResult.MultimodalUsed,
			"promptGenModel":       orchResult.PromptGenModel,
			"prompt_gen_model":     orchResult.PromptGenModel,
			"productVisualFacts":   orchResult.ProductVisualFacts,
			"product_visual_facts": orchResult.ProductVisualFacts,
			"envVisualFacts":       orchResult.EnvVisualFacts,
			"env_visual_facts":     orchResult.EnvVisualFacts,
			"garmentProfile":       orchResult.GarmentProfile,
			"garment_profile":      orchResult.GarmentProfile,
		}, http.StatusOK, nil
	}
	fusion := orchResult.Input
	aspect := strings.TrimSpace(req.AspectRatio)
	if aspect == "" {
		aspect = "3:4"
	}

	// 3. 解析绘图模型与自建 MiniMax 防穿透防误扣费门禁
	wantModel := strings.TrimSpace(req.ImageModel)
	if wantModel == "" {
		wantModel = strings.TrimSpace(resolved.ImageModel)
	}
	var targetSiteID int64
	var minGenArea *int
	imageModel := ""

	if req.StrictSelfHost || strings.EqualFold(wantModel, "minimax-h3-image") {
		selfSite, probeMsg := s.findLiveSelfHostMiniMaxSite(ctx)
		if selfSite != nil {
			imageModel = "minimax-h3-image"
			targetSiteID = selfSite.ID
			area := 1024
			minGenArea = &area
		} else if req.StrictSelfHost {
			return nil, http.StatusServiceUnavailable, fmt.Errorf("已锁定仅自建 MiniMax-H3-Image（strictSelfHost=true），当前隧道未连通：%s", probeMsg)
		} else {
			imageModel = s.pickJdPostImageModel("gpt-image-2.6-sunburst")
		}
	} else if wantModel == "" || wantModel == "auto" {
		if selfSite, _ := s.findLiveSelfHostMiniMaxSite(ctx); selfSite != nil {
			imageModel = "minimax-h3-image"
			targetSiteID = selfSite.ID
			area := 1024
			minGenArea = &area
		} else {
			imageModel = s.pickJdPostImageModel(resolved.ImageModel)
		}
	} else {
		imageModel = s.pickJdPostImageModel(wantModel)
	}

	qualityParam := "high"
	if aigateway.IsGptImageModel(imageModel) {
		lowImgModel := strings.ToLower(imageModel)
		if strings.Contains(lowImgModel, "2.5") || strings.Contains(lowImgModel, "2.6") {
			qualityParam = "max"
		}
	} else if strings.TrimSpace(resolved.ImageQuality) != "" {
		qualityParam = resolved.ImageQuality
	}

	var panels [4][]byte
	var taskIDs [4]string
	var shotPersonaRefSources [4]string
	var primaryTaskID string

	acquireSem := func() bool {
		if req.ImageSem == nil {
			return true
		}
		select {
		case req.ImageSem <- struct{}{}:
			return true
		case <-ctx.Done():
			return false
		}
	}
	releaseSem := func() {
		if req.ImageSem != nil {
			<-req.ImageSem
		}
	}

	recLoraName, recLoraScale := resolveRecommendedLoraParams(orchResult.RecommendedLora)

	if runMode == "single" {
		// 首次命中无实图人设卡时：按需先生成 1 张 16:9 · 1×4 人物三视图并永久回写缓存，后续 SKU 直接复用零重绘
		if useVisualAssets && orchResult.ProductMode != "object" && strings.TrimSpace(orchResult.PersonaImagePath) == "" {
			if pUID, mvPrompt := extractPersonaUIDAndMultiviewPrompt(orchResult); pUID != "" && mvPrompt != "" {
				if cachedPath := s.ensureJdPersonaMultiviewCached(
					ctx,
					sku.ID,
					pUID,
					mvPrompt,
					imageModel,
					qualityParam,
					targetSiteID,
					minGenArea,
					actorName,
					clientIP,
					acquireSem,
					releaseSem,
				); cachedPath != "" {
					// 重新编排一次（本地脚本调用，零外部 API 开销），自动升级为 wearable-single-4ref 与 @图2 防串格提示词
					orchResult = s.orchestrateJdPostWithSkill(ctx, sku, mv, mvRaw, mvRef, slotIndex, useVisualAssets, req.PromptSkillID, runMode, req.EnvMode, false)
					fusion = orchResult.Input
					if strings.TrimSpace(orchResult.PersonaImagePath) == "" {
						orchResult.PersonaImagePath = cachedPath
					}
				}
			}
		}

		shots := orchResult.ShotsPlan
		if len(shots) < 4 {
			fbPlans, _ := compileJdSingleShotFallbackPrompts(sku, mv, slotIndex, orchResult.BodyZone)
			for len(shots) < 4 {
				shots = append(shots, fbPlans[len(shots)])
			}
		}
		shots = shots[:4]

		var personaDataURI string
		if useVisualAssets && orchResult.ProductMode != "object" && strings.TrimSpace(orchResult.PersonaImagePath) != "" {
			if uri, uErr := fileToImageDataURI(orchResult.PersonaImagePath); uErr == nil {
				personaDataURI = uri
			}
		}
		var globalEnvDataURI string
		envCache := make(map[string]string, 4)
		if useVisualAssets {
			if gp := strings.TrimSpace(orchResult.EnvSheetPath); gp != "" {
				if uri, uErr := fileToImageDataURI(gp); uErr == nil && uri != "" {
					globalEnvDataURI = uri
					envCache[gp] = uri
				}
			}
			for _, sp := range shots {
				for _, ep := range []string{strings.TrimSpace(sp.EnvPath), strings.TrimSpace(sp.ZoomedEnvPath)} {
					if ep == "" {
						continue
					}
					if _, ok := envCache[ep]; !ok {
						if uri, uErr := fileToImageDataURI(ep); uErr == nil && uri != "" {
							envCache[ep] = uri
						}
					}
				}
			}
		}

		var shotErrs [4]error
		var promptSyncMu sync.Mutex

		runSingleShot := func(shotIdx int) error {
			sp := shots[shotIdx]
			shotRefs := make([]string, 0, 4)
			shotRefs = append(shotRefs, mvRef)
			personaRefSource := ""

			if useVisualAssets {
				if orchResult.ProductMode != "object" && sp.IncludePersonaRef && personaDataURI != "" {
					shotRefs = append(shotRefs, personaDataURI)
					personaRefSource = "persona_sheet_1x4"
				}
				posePath := strings.TrimSpace(sp.RecomposedPosePath)
				if posePath == "" {
					posePath = strings.TrimSpace(sp.PosePath)
				} else if st, sErr := os.Stat(posePath); sErr != nil || st.IsDir() {
					posePath = strings.TrimSpace(sp.PosePath)
				}
				if posePath == "" && strings.TrimSpace(sp.PoseUID) != "" && shotIdx < len(orchResult.PosePaths) {
					posePath = strings.TrimSpace(orchResult.PosePaths[shotIdx])
				}
				if posePath != "" {
					if poseURI, pErr := fileToImageDataURI(posePath); pErr == nil && poseURI != "" {
						shotRefs = append(shotRefs, poseURI)
					}
				}
				shotEnvURI := ""
				if zep := strings.TrimSpace(sp.ZoomedEnvPath); zep != "" {
					shotEnvURI = envCache[zep]
				}
				if shotEnvURI == "" {
					if ep := strings.TrimSpace(sp.EnvPath); ep != "" {
						shotEnvURI = envCache[ep]
					}
				}
				if shotEnvURI == "" {
					shotEnvURI = globalEnvDataURI
				}
				if shotEnvURI != "" {
					shotRefs = append(shotRefs, shotEnvURI)
				}
			}

			shotPrompt := strings.TrimSpace(sp.Prompt)
			if shotPrompt == "" {
				promptSyncMu.Lock()
				shotPrompt = strings.TrimSpace(orchResult.SinglePrompts[fmt.Sprintf("shot_%d", shotIdx+1)])
				promptSyncMu.Unlock()
			}

			promptSyncMu.Lock()
			if shotIdx < len(orchResult.ShotsPlan) {
				orchResult.ShotsPlan[shotIdx].Prompt = shotPrompt
			}
			if orchResult.SinglePrompts == nil {
				orchResult.SinglePrompts = make(map[string]string, 4)
			}
			orchResult.SinglePrompts[fmt.Sprintf("shot_%d", shotIdx+1)] = shotPrompt
			promptSyncMu.Unlock()

			extraGateway := map[string]any{
				"asset_route_mode":  fusion.RouteMode,
				"used_orchestrator": orchResult.UsedOrchestrator,
				"mode":              "single",
				"shot_index":        shotIdx + 1,
				"shot_scale":        sp.ShotScale,
				"body_zone":         orchResult.BodyZone,
			}
			if personaRefSource != "" {
				extraGateway["persona_ref_source"] = personaRefSource
			}
			promptSyncMu.Lock()
			shotPersonaRefSources[shotIdx] = personaRefSource
			promptSyncMu.Unlock()
			if orchResult.RecommendedLora != nil {
				extraGateway["recommended_lora"] = orchResult.RecommendedLora
			}

			var lastErr error
			var excludedSites []int64
			for attempt := 0; attempt <= 2; attempt++ {
				if ctx.Err() != nil {
					lastErr = ctx.Err()
					break
				}
				if !acquireSem() {
					lastErr = ctx.Err()
					break
				}
				task, sErr := aigateway.SubmitImageGeneration(ctx, s.store, aigateway.ImageInvokeRequest{
					Model:             imageModel,
					Prompt:            shotPrompt,
					AspectRatio:       aspect,
					Resolution:        "4K",
					Quality:           qualityParam,
					Refs:              shotRefs,
					Lora:              recLoraName,
					LoraScale:         recLoraScale,
					MinGenerationArea: minGenArea,
					SiteID:            targetSiteID,
					ExcludeSiteIDs:    excludedSites,
					ScopeType:         "project",
					ProjectKey:        "jd_graphic",
					DisablePE:         true,
					Extra:             extraGateway,
					CreatedBy:         actorName,
					ClientIP:          clientIP,
				})
				var doneTask *model.AiTask
				if sErr == nil {
					doneTask, sErr = s.pollAiTaskUntilTerminal(ctx, task, 10*time.Minute)
					if sErr != nil && task != nil && task.SiteID > 0 {
						excludedSites = appendUniqueSiteID(excludedSites, task.SiteID)
					}
				}
				releaseSem()

				if sErr == nil && doneTask != nil && len(doneTask.ResultURLs) > 0 {
					img, dErr := s.decodeImageFromGatewayURL(ctx, sku.ID, doneTask.ResultURLs[0])
					if dErr == nil {
						jpgBytes, rErr := resizeAndCropSingleImageTo3x4JPEG(img)
						if rErr == nil {
							panels[shotIdx] = jpgBytes
							taskIDs[shotIdx] = doneTask.TaskID
							lastErr = nil
							break
						}
						lastErr = fmt.Errorf("镜头 %d 缩放裁切失败：%w", shotIdx+1, rErr)
					} else {
						lastErr = fmt.Errorf("镜头 %d 下载解码失败：%w", shotIdx+1, dErr)
					}
				} else {
					lastErr = fmt.Errorf("镜头 %d 生图失败：%v", shotIdx+1, sErr)
				}

				if isAiHardQuotaError(lastErr.Error()) || attempt == 2 {
					break
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(2 * time.Second):
				}
			}
			return lastErr
		}

		var wg sync.WaitGroup
		for idx := 0; idx < 4; idx++ {
			wg.Add(1)
			go func(shotIdx int) {
				defer wg.Done()
				shotErrs[shotIdx] = runSingleShot(shotIdx)
			}(idx)
		}
		wg.Wait()

		for idx, sErr := range shotErrs {
			if sErr != nil {
				return nil, aiInvokeErrorStatus(sErr), fmt.Errorf("单图直出第 %d 镜头失败：%w", idx+1, sErr)
			}
		}
		primaryTaskID = taskIDs[0]
	} else {
		extraGateway := map[string]any{
			"asset_route_mode":  fusion.RouteMode,
			"used_orchestrator": orchResult.UsedOrchestrator,
			"mode":              "grid",
		}
		if orchResult.RecommendedLora != nil {
			extraGateway["recommended_lora"] = orchResult.RecommendedLora
		}

		if !acquireSem() {
			return nil, http.StatusRequestTimeout, ctx.Err()
		}
		task, tErr := aigateway.SubmitImageGeneration(ctx, s.store, aigateway.ImageInvokeRequest{
			Model:             imageModel,
			Prompt:            fusion.Prompt,
			AspectRatio:       aspect,
			Resolution:        "4K",
			Quality:           qualityParam,
			Refs:              fusion.Refs,
			Lora:              recLoraName,
			LoraScale:         recLoraScale,
			MinGenerationArea: minGenArea,
			SiteID:            targetSiteID,
			ScopeType:         "project",
			ProjectKey:        "jd_graphic",
			DisablePE:         true,
			Extra:             extraGateway,
			CreatedBy:         actorName,
			ClientIP:          clientIP,
		})
		var doneTask *model.AiTask
		if tErr == nil {
			doneTask, tErr = s.pollAiTaskUntilTerminal(ctx, task, 10*time.Minute)
		}
		releaseSem()
		if tErr != nil {
			return nil, aiInvokeErrorStatus(tErr), errors.New("四宫格生图失败：" + tErr.Error())
		}

		gridImg, dErr := s.decodeImageFromGatewayURL(ctx, sku.ID, doneTask.ResultURLs[0])
		if dErr != nil {
			return nil, http.StatusBadGateway, errors.New("下载或解析四宫格生图结果失败：" + dErr.Error())
		}

		// 4. 纯 Go 智能去线并裁切缩放为 4 张 1440×1920 JPG
		splitPanels, sErr := splitJdFourGridTo3x4Panels(gridImg)
		if sErr != nil {
			return nil, http.StatusInternalServerError, errors.New("四宫格智能裁切失败：" + sErr.Error())
		}
		panels = splitPanels
		primaryTaskID = doneTask.TaskID
		taskIDs[0] = doneTask.TaskID
	}

	panelDataURIs := make([]string, 4)
	for i := 0; i < 4; i++ {
		panelDataURIs[i] = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(panels[i])
	}

	// 5. 看图生成种草标题文案 + jd_copy_lint.py 质检自愈（最多重试 2 次）
	copyModel := strings.TrimSpace(resolved.CopywritingModel)
	if copyModel == "" {
		copyModel = "glm-5.3-flash"
	}
	draft, lintReport, copywritingPrompt, err := s.generateAndHealJdSeedCopy(
		ctx,
		sku,
		mv,
		orchResult.ProductVisualFacts,
		orchResult.EnvVisualFacts,
		panelDataURIs,
		slotIndex,
		copyModel,
		req.CopySkillID,
		actorName,
	)
	if err != nil {
		return nil, aiInvokeErrorStatus(err), errors.New("生成或校验种草文案失败：" + err.Error())
	}

	// 6. 落盘至 <DataDir>/jd/<contentID>/01..04.jpg 并写入 jd_contents 待审记录
	arch := resolveJdArchetypeBySlot(slotIndex)
	category := strings.TrimSpace(sku.CatL3)
	if category == "" {
		category = strings.TrimSpace(sku.CatL2)
	}
	if category == "" {
		category = strings.TrimSpace(sku.CatL1)
	}
	lintSummary := fmt.Sprintf("模式=%s · 资产=%s(%s) · 模型=%s", runMode, fusion.RouteMode, fusion.PrimaryHex, imageModel)
	if lintReport != nil {
		lintSummary += fmt.Sprintf(" · 机检=%s（重试%d次）", lintReport.Status, lintReport.RetryCount)
		if len(lintReport.Errors) > 0 {
			lintSummary += " · 遗留问题：" + strings.Join(lintReport.Errors, "；")
		}
	}

	savedID, err := s.store.SaveJdContent(model.JdContentItem{
		BizType:      "graphic",
		SkuPoolID:    sku.ID,
		SkuID:        sku.SkuID,
		AssignDate:   sku.AssignDate,
		ProductName:  sku.SkuName,
		ProductURL:   sku.ProductURL,
		Category:     category,
		CatL1:        sku.CatL1,
		CatL2:        sku.CatL2,
		CatL3:        sku.CatL3,
		Title:        draft.Title,
		BodyText:     draft.BodyText,
		AspectRatio:  "3:4",
		SlotIndex:    slotIndex,
		DirectionTag: arch.Name,
		UploaderID:   uid,
		UploaderName: actorName,
		OrgID:        orgID,
		OrgName:      orgName,
		AuditStatus:  "pending",
		AuditNote:    lintSummary,
	})
	if err != nil {
		return nil, http.StatusBadRequest, errors.New("保存待审图文内容失败：" + err.Error())
	}

	itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(savedID, 10))
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		return nil, http.StatusInternalServerError, errors.New("创建图文成片存储目录失败")
	}

	mediaFiles := make([]model.JdMediaFile, 0, 4)
	for i := 0; i < 4; i++ {
		fname := fmt.Sprintf("%02d.jpg", i+1)
		fullPath := filepath.Join(itemDir, fname)
		if wErr := os.WriteFile(fullPath, panels[i], 0o644); wErr != nil {
			return nil, http.StatusInternalServerError, fmt.Errorf("保存成片 %s 失败", fname)
		}
		localURL := fmt.Sprintf("/api/jd/files/%d/%s", savedID, fname)
		finalURL, upErr := s.uploadJdAssetToObjectStore(ctx, fmt.Sprintf("posts/%d", savedID), fname, "image/jpeg", panels[i], localURL)
		if upErr != nil {
			return nil, http.StatusBadGateway, upErr
		}
		mediaFiles = append(mediaFiles, model.JdMediaFile{
			Name:       fname,
			StoredName: fname,
			URL:        finalURL,
			MimeType:   "image/jpeg",
			Size:       int64(len(panels[i])),
		})
	}
	if err := s.store.UpdateJdMediaFiles(savedID, mediaFiles[0].URL, mediaFiles); err != nil {
		return nil, http.StatusInternalServerError, errors.New("更新图文成片索引失败")
	}

	var shotsPlanForRecipe any = orchResult.ShotsPlan
	if len(orchResult.ShotsPlan) > 0 {
		if rawPlan, mErr := json.Marshal(orchResult.ShotsPlan); mErr == nil {
			var planMaps []map[string]any
			if uErr := json.Unmarshal(rawPlan, &planMaps); uErr == nil && len(planMaps) > 0 {
				for i := range planMaps {
					if i < len(shotPersonaRefSources) && shotPersonaRefSources[i] != "" {
						planMaps[i]["persona_ref_source"] = shotPersonaRefSources[i]
					}
				}
				shotsPlanForRecipe = planMaps
			}
		}
	}
	personaRefSourceMap := make(map[string]string, 4)
	for i := 0; i < len(shotPersonaRefSources); i++ {
		if shotPersonaRefSources[i] != "" {
			personaRefSourceMap[fmt.Sprintf("shot_%d", i+1)] = shotPersonaRefSources[i]
		}
	}

	recipeMeta := map[string]any{
		"version":              firstNonEmptySkillText(orchResult.Version, "3.1.0"),
		"mode":                 runMode,
		"env_mode":             orchResult.EnvMode,
		"envMode":              orchResult.EnvMode,
		"env_variant":          orchResult.EnvVariant,
		"envVariant":           orchResult.EnvVariant,
		"content_id":           savedID,
		"contentId":            savedID,
		"sku_id":               sku.ID,
		"skuId":                sku.ID,
		"sku_code":             sku.SkuID,
		"slot_index":           slotIndex,
		"slotIndex":            slotIndex,
		"body_zone":            orchResult.BodyZone,
		"bodyZone":             orchResult.BodyZone,
		"target_age_group":     orchResult.TargetAgeGroup,
		"product_mode":         orchResult.ProductMode,
		"productMode":          orchResult.ProductMode,
		"route_mode":           fusion.RouteMode,
		"routeMode":            fusion.RouteMode,
		"fusion_mode":          fusion.RouteMode,
		"fusionMode":           fusion.RouteMode,
		"image_model":          imageModel,
		"copywriting_model":    copyModel,
		"single_prompts":       orchResult.SinglePrompts,
		"shots_plan":           shotsPlanForRecipe,
		"persona_ref_source":   personaRefSourceMap,
		"personaRefSource":     personaRefSourceMap,
		"grid_prompt":          fusion.Prompt,
		"selected_assets":      orchResult.SelectedAssets,
		"color_rule":           orchResult.ColorRule,
		"sampled_color":        orchResult.SampledColor,
		"recommended_lora":     orchResult.RecommendedLora,
		"multiview_meta":       orchResult.MultiviewMeta,
		"copywriting_prompt":   copywritingPrompt,
		"copywriting_input":    orchResult.CopywritingInput,
		"used_orchestrator":    orchResult.UsedOrchestrator,
		"usedOrchestrator":     orchResult.UsedOrchestrator,
		"multimodal_used":      orchResult.MultimodalUsed,
		"multimodalUsed":       orchResult.MultimodalUsed,
		"prompt_gen_model":     orchResult.PromptGenModel,
		"promptGenModel":       orchResult.PromptGenModel,
		"product_visual_facts": orchResult.ProductVisualFacts,
		"productVisualFacts":   orchResult.ProductVisualFacts,
		"env_visual_facts":     orchResult.EnvVisualFacts,
		"envVisualFacts":       orchResult.EnvVisualFacts,
		"garment_profile":      orchResult.GarmentProfile,
		"archetype_id":         orchResult.ArchetypeID,
		"archetype_name":       orchResult.ArchetypeName,
		"orthogonal_direction": orchResult.OrthogonalDir,
		"task_id":              primaryTaskID,
		"task_ids":             taskIDs,
		"created_at":           time.Now().UnixMilli(),
	}
	if recipeBytes, rErr := json.MarshalIndent(recipeMeta, "", "  "); rErr == nil {
		recipePath := filepath.Join(itemDir, "recipe_meta.json")
		recipeTmp := recipePath + ".tmp"
		if os.WriteFile(recipeTmp, recipeBytes, 0o644) == nil {
			_ = os.Rename(recipeTmp, recipePath)
		}
	}

	contentItem, _ := s.store.GetJdContent(savedID)
	detail, _ := s.store.GetJdSkuPoolWithItems(queryOrg, id, "")
	s.store.RecordBizLog(
		"jd_graphic",
		orgID,
		orgName,
		uid,
		actorName,
		"一键生成种草图文",
		draft.Title,
		fmt.Sprintf("SKU=%s · 槽位=%d(%s) · 4张1440x1920 · %s", sku.SkuID, slotIndex, arch.Name, lintSummary),
	)

	return map[string]any{
		"detail":             detail,
		"content":            contentItem,
		"multiview":          mv,
		"draft":              draft,
		"lintReport":         lintReport,
		"mode":               runMode,
		"bodyZone":           orchResult.BodyZone,
		"body_zone":          orchResult.BodyZone,
		"imageModel":         imageModel,
		"copywritingModel":   copyModel,
		"assetRouteMode":     fusion.RouteMode,
		"primaryHex":         fusion.PrimaryHex,
		"usedOrchestrator":   orchResult.UsedOrchestrator,
		"multimodalUsed":     orchResult.MultimodalUsed,
		"promptGenModel":     orchResult.PromptGenModel,
		"productVisualFacts": orchResult.ProductVisualFacts,
		"envVisualFacts":     orchResult.EnvVisualFacts,
		"recommendedLora":    orchResult.RecommendedLora,
		"recommended_lora":   orchResult.RecommendedLora,
		"taskId":             primaryTaskID,
		"taskIds":            taskIDs,
		"recipe":             recipeMeta,
	}, http.StatusOK, nil
}
