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
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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

type jdAutoGeneratePostReq struct {
	SlotIndex          int    `json:"slotIndex"`
	AutoBuildMultiview bool   `json:"autoBuildMultiview"`
	CopySkillID        int64  `json:"copySkillId"`
	AspectRatio        string `json:"aspectRatio"`
}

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
		SlotIndex:  1,
		Code:       "Dir-1",
		Name:       "痛点实测解救向",
		TitleAngle: "[人群/季节痛点] + [单品核心] + [实测解决效果]",
		CopyFocus:  "具体日常痛点切入 → 2~3个看图可见的实测支撑/防护表现 → 适用人群客观建议",
		VisualScene: "Four candid real-world test shots solving an everyday pain point (commute rush, chilly breeze, humid weather, travel fatigue, or home clutter). Natural daylight or warm indoor practical light, realistic human-scale environment.",
	},
	{
		SlotIndex:  2,
		Code:       "Dir-2",
		Name:       "场景氛围穿搭/陈列向",
		TitleAngle: "[生活场景] + [单品核心] + [松弛氛围质感]",
		CopyFocus:  "时间与生活场景代入（咖啡店/街拍/居家桌面/周末出行） → 色彩与搭配质感 → 实用贴士",
		VisualScene: "Four atmospheric lifestyle scenes in one cohesive real setting (cafe terrace, clean city streetwalk, sunlit living room, or weekend park), capturing relaxed authentic editorial photography with warm candid framing.",
	},
	{
		SlotIndex:  3,
		Code:       "Dir-3",
		Name:       "硬核细节与材质拆解向",
		TitleAngle: "[核心材质/工艺参数] + [单品核心] + [耐用质感体验]",
		CopyFocus:  "挑剔细节视角 → 结合特写画面客观拆解面料克重/车线/五金/接口/纹理 → 日常打理建议",
		VisualScene: "Four authentic close-up & medium lifestyle detail shots held or worn naturally in realistic ambient light: crisp macro texture, hardware/stitching craftsmanship, ergonomic grip/drape, and real-world material sheen without studio whiteboards.",
	},
	{
		SlotIndex:  4,
		Code:       "Dir-4",
		Name:       "一物多用与实操技巧向",
		TitleAngle: "[多搭/实用技巧] + [单品核心] + [省心效率收益]",
		CopyFocus:  "实用玩法引出 → 分点说明 2~3 种真实搭配或使用方式 → 新手直接抄作业的实用贴士",
		VisualScene: "Four cohesive multi-way usage lifestyle frames featuring the SAME person and coherent indoor/outdoor setting demonstrating versatile pairing, styling transitions, or practical step-by-step daily routines.",
	},
	{
		SlotIndex:  5,
		Code:       "Dir-5",
		Name:       "选购对比与规格参考向",
		TitleAngle: "[尺码/版本选购] + [单品核心] + [不踩坑决策建议]",
		CopyFocus:  "购买纠结切入 → 上身比例/实物容量/核心规格客观说明 → 身高体型或场景下单参考",
		VisualScene: "Four clear, honest everyday buyer-reference shots showing true-to-life scale, full-body or tabletop proportions, real pocket/capacity usage, and front/three-quarter fit angles in consistent daylight.",
	},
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
		"Use ONLY the attached 16:9 white-background product multiview reference sheet as the sole source of physical truth for product [%s] (color, silhouette, trim, hardware, fabric/surface texture, and verified structure: %s).\n\n"+
			"TASK: Generate ONE single 3:4 vertical portrait-aspect 2x2 four-panel photo collage containing 4 seamless, edge-to-edge real-life lifestyle photographs arranged in 2 rows x 2 columns.\n\n"+
			"DIRECTION ARCHETYPE (Slot %d - %s): %s\n\n"+
			"STRICT VISUAL & ANTI-CONTAMINATION LOCKS:\n"+
			"1. ANTI-EXHIBITION-BOARD CONTAMINATION: STRICTLY FORBIDDEN to copy, echo, or leave ANY white studio board layout, white grid card borders, text titles, macro inset frames, or pure #FFFFFF product-sheet aesthetic from the reference image! Every single panel must be a full-bleed, real-world lifestyle photograph.\n"+
			"2. SEAMLESS 2x2 GRID & SAME-PERSON / SAME-SCENE LOCK: Arrange the 4 photos tightly as a clean 2x2 grid with ZERO white gaps, ZERO black frames, ZERO outer borders, ZERO dividing lines, ZERO text, ZERO watermarks, and ZERO UI badges. Maintain strict visual continuity across all 4 panels: same subject identity (same face, hair, body build, and coordinating outfit when a person appears), consistent natural daylight/ambient lighting, coherent realistic environment, and 100%% identical product design & color.\n"+
			"3. %s\n"+
			"4. PHOTOGRAPHIC REALISM: Shot on 35mm/50mm prime lens, natural skin and material texture, candid authentic JD seeding lifestyle tone.",
		itemName,
		strings.TrimSpace(mv.Summary),
		arch.SlotIndex,
		arch.Name,
		arch.VisualScene,
		backRule,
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

func (s *Server) generateAndHealJdSeedCopy(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	mv model.JdSkuMultiview,
	panelDataURIs []string,
	slotIndex int,
	copywritingModel string,
	copySkillID int64,
	actorName string,
) (*jdCopyDraftOutput, *jdCopyLintReport, error) {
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
			return nil, nil, err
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

	sysPrompt := strings.TrimSpace(skillPrompt) + "\n\n你现在是京东官方高转化种草图文主笔。请严格看清传入的 4 张 3:4 实拍成图与《商品事实锚点》，输出纯 JSON，不要任何 Markdown 代码块以外的解释文字。"
	baseUserPrompt := fmt.Sprintf(
		"请对照上传的 4 张 3:4 成图（顺序为 01～04）与以下《商品事实锚点》，按分配好的第 %d 槽位创作方向撰写 1 篇京东种草图文。\n\n"+
			"【创作方向（Slot %d）】%s（%s）\n"+
			"- 标题公式：%s\n"+
			"- 正文重点：%s\n"+
			"- %s\n\n"+
			"%s\n\n"+
			"【输出格式铁律】\n"+
			"1. `title`：12～20 字（黄金 13～18 字），严禁空格断句、严禁半角标点及句尾句号。\n"+
			"2. `alt_titles`：提供 2 个备选标题，风格正交不重复。\n"+
			"3. `body_text`：80～250 字（推荐 110～210 字），全角中文标点，去 AI 味活人感三段式，严禁连续 9 字照抄商详原文。\n"+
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
		factText,
	)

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
			return nil, nil, err
		}
		jsonStr := extractJSONBlock(resp.Content)
		if jsonStr == "" || json.Unmarshal([]byte(jsonStr), &draft) != nil {
			if attempt == jdCopyMaxHealRetry {
				return nil, nil, errors.New("文案模型未返回合法 JSON 稿件")
			}
			currentPrompt = baseUserPrompt + "\n\n【格式纠偏】上一次输出未能解析为合法 JSON，请严格仅输出合法 JSON 对象。"
			continue
		}

		draft.Title = strings.TrimSpace(draft.Title)
		draft.BodyText = strings.TrimSpace(draft.BodyText)
		if draft.Title == "" || draft.BodyText == "" {
			if attempt == jdCopyMaxHealRetry {
				return nil, nil, errors.New("生成的种草标题或正文为空")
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

	return &draft, lastReport, nil
}

// POST /api/jd/graphic/skus/{id}/generate-post
func (s *Server) handleGenerateJdSkuPost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
		return
	}
	var req jdAutoGeneratePostReq
	_ = decodeJSON(r, &req)

	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	sku, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || sku == nil {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && sku.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的 SKU")
		return
	}

	resolved := s.resolveJdGraphicAiConfig()
	if resolved.HasRecord && !resolved.AiEnabled {
		writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
		return
	}

	queryOrg := int64(0)
	if isSupplier {
		queryOrg = orgID
	}
	preDetail, err := s.store.GetJdSkuPoolWithItems(queryOrg, id, "")
	if err != nil || preDetail == nil || preDetail.Item == nil {
		writeErr(w, http.StatusInternalServerError, "读取 SKU 现有稿件明细失败")
		return
	}

	maxCount := store.ClampJdMaxCount(sku.MaxCount)
	if len(preDetail.Item.Items) >= maxCount {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("该 SKU 已达最大可制作篇数上限（%d 篇），请勿重复生成", maxCount))
		return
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
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("指定槽位（%d）超出该 SKU 最大制作上限（%d 篇）", slotIndex, maxCount))
		return
	}

	clientIP := extractClientIP(r)
	var mv model.JdSkuMultiview
	if isJdSkuMultiviewReady(*sku) {
		mv = *sku.Multiview
	} else {
		if !req.AutoBuildMultiview {
			writeErr(w, http.StatusBadRequest, "当前 SKU 尚未生成 16:9 多视图档案板，请先生成多视图或启用 autoBuildMultiview")
			return
		}
		built, mvErr := s.GenerateOneJdSkuMultiview(r.Context(), *sku, jdMultiviewGenerateReq{
			LabelMode:    "none",
			ReuseIfReady: true,
		}, actorName, clientIP)
		if mvErr != nil {
			writeErr(w, aiInvokeErrorStatus(mvErr), "自动补全 16:9 多视图失败："+mvErr.Error())
			return
		}
		mv = *built
		sku.Multiview = built
	}

	// 1. 严格仅取 sku.Multiview.URL 作为唯一参考输入
	mvRaw, _, err := s.loadJdCandidateImage(r.Context(), sku.ID, mv.URL)
	if err != nil || len(mvRaw) == 0 {
		writeErr(w, http.StatusBadRequest, "无法读取 16:9 多视图档案板文件，请重新生成多视图后再试")
		return
	}
	mvMime := http.DetectContentType(mvRaw)
	if !strings.HasPrefix(mvMime, "image/") {
		mvMime = "image/png"
	}
	mvRef := "data:" + mvMime + ";base64," + base64.StdEncoding.EncodeToString(mvRaw)

	// 2. 提交 3:4 4K 2×2 四宫格同人同景绘图
	aspect := strings.TrimSpace(req.AspectRatio)
	if aspect == "" {
		aspect = "3:4"
	}
	gridPrompt := compileJdFourGridPostPrompt(*sku, mv, slotIndex)
	imageModel := s.pickJdPostImageModel(resolved.ImageModel)
	qualityParam := "high"
	if aigateway.IsGptImageModel(imageModel) {
		qualityParam = "max"
	} else if strings.TrimSpace(resolved.ImageQuality) != "" {
		qualityParam = resolved.ImageQuality
	}

	task, err := aigateway.SubmitImageGeneration(r.Context(), s.store, aigateway.ImageInvokeRequest{
		Model:       imageModel,
		Prompt:      gridPrompt,
		AspectRatio: aspect,
		Resolution:  "4K",
		Quality:     qualityParam,
		Refs:        []string{mvRef},
		ScopeType:   "project",
		ProjectKey:  "jd_graphic",
		DisablePE:   true,
		CreatedBy:   actorName,
		ClientIP:    clientIP,
	})
	if err != nil {
		writeErr(w, aiInvokeErrorStatus(err), "提交四宫格生图失败："+err.Error())
		return
	}

	doneTask, err := s.pollAiTaskUntilTerminal(r.Context(), task, 4*time.Minute)
	if err != nil {
		writeErr(w, aiInvokeErrorStatus(err), "四宫格生图轮询失败："+err.Error())
		return
	}

	gridImg, err := s.decodeImageFromGatewayURL(r.Context(), sku.ID, doneTask.ResultURLs[0])
	if err != nil {
		writeErr(w, http.StatusBadGateway, "下载或解析四宫格生图结果失败："+err.Error())
		return
	}

	// 3. 纯 Go 智能去线并裁切缩放为 4 张 1440×1920 JPG
	panels, err := splitJdFourGridTo3x4Panels(gridImg)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "四宫格智能裁切失败："+err.Error())
		return
	}

	panelDataURIs := make([]string, 4)
	for i := 0; i < 4; i++ {
		panelDataURIs[i] = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(panels[i])
	}

	// 4. 看图生成种草标题文案 + jd_copy_lint.py 质检自愈（最多重试 2 次）
	copyModel := strings.TrimSpace(resolved.CopywritingModel)
	if copyModel == "" {
		copyModel = "gpt-6.2-sol"
	}
	draft, lintReport, err := s.generateAndHealJdSeedCopy(
		r.Context(),
		*sku,
		mv,
		panelDataURIs,
		slotIndex,
		copyModel,
		req.CopySkillID,
		actorName,
	)
	if err != nil {
		writeErr(w, aiInvokeErrorStatus(err), "生成或校验种草文案失败："+err.Error())
		return
	}

	// 5. 落盘至 <DataDir>/jd/<contentID>/01..04.jpg 并写入 jd_contents 待审记录
	arch := resolveJdArchetypeBySlot(slotIndex)
	category := strings.TrimSpace(sku.CatL3)
	if category == "" {
		category = strings.TrimSpace(sku.CatL2)
	}
	if category == "" {
		category = strings.TrimSpace(sku.CatL1)
	}
	lintSummary := ""
	if lintReport != nil {
		lintSummary = fmt.Sprintf("AI流水线机检=%s（重试%d次）", lintReport.Status, lintReport.RetryCount)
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
		writeErr(w, http.StatusBadRequest, "保存待审图文内容失败："+err.Error())
		return
	}

	itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(savedID, 10))
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "创建图文成片存储目录失败")
		return
	}

	mediaFiles := make([]model.JdMediaFile, 0, 4)
	for i := 0; i < 4; i++ {
		fname := fmt.Sprintf("%02d.jpg", i+1)
		fullPath := filepath.Join(itemDir, fname)
		if wErr := os.WriteFile(fullPath, panels[i], 0o644); wErr != nil {
			writeErr(w, http.StatusInternalServerError, fmt.Sprintf("保存成片 %s 失败", fname))
			return
		}
		mediaFiles = append(mediaFiles, model.JdMediaFile{
			Name:       fname,
			StoredName: fname,
			URL:        fmt.Sprintf("/api/jd/files/%d/%s", savedID, fname),
			MimeType:   "image/jpeg",
			Size:       int64(len(panels[i])),
		})
	}
	if err := s.store.UpdateJdMediaFiles(savedID, mediaFiles[0].URL, mediaFiles); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新图文成片索引失败")
		return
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

	writeOK(w, map[string]any{
		"detail":           detail,
		"content":          contentItem,
		"multiview":        mv,
		"draft":            draft,
		"lintReport":       lintReport,
		"imageModel":       imageModel,
		"copywritingModel": copyModel,
		"taskId":           doneTask.TaskID,
	})
}
