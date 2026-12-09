package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	imagedraw "image/draw"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func (s *Server) archiveJdComposedFile(ctx context.Context, savedID int64, srcPath string, rawFallback []byte, fallbackName string) string {
	if s == nil || s.store == nil {
		return ""
	}
	var rawBytes []byte
	fname := strings.TrimSpace(fallbackName)
	cleanSrc := strings.TrimSpace(srcPath)
	if cleanSrc != "" {
		if b, rErr := os.ReadFile(cleanSrc); rErr == nil && len(b) > 0 {
			rawBytes = b
			fname = filepath.Base(cleanSrc)
		}
	}
	if len(rawBytes) == 0 && len(rawFallback) > 0 {
		rawBytes = rawFallback
	}
	if len(rawBytes) == 0 || fname == "" || fname == "." || fname == ".." {
		return ""
	}
	uploadBytes, uploadName, contentType := convertComposedImageToJPEGIfNeeded(rawBytes, fname, 88)
	localFallbackURL := fmt.Sprintf("/api/jd/files/%d/composed/%s", savedID, uploadName)
	objCfg, _, objConfigured, _ := s.ResolveEffectiveStorageConfig()
	if objConfigured && objCfg.Enabled {
		if cloudURL, _, uploaded, upErr := s.uploadDeterministicJdObject(
			ctx,
			"构图取景预览",
			fmt.Sprintf("%d/%s", savedID, uploadName),
			contentType,
			uploadBytes,
			localFallbackURL,
		); upErr == nil && uploaded && isHTTPURL(cloudURL) {
			if strings.Contains(uploadName, "_viewfinder_v2.") && !strings.Contains(cloudURL, "vf=") {
				sep := "?"
				if strings.Contains(cloudURL, "?") {
					sep = "&"
				}
				return cloudURL + sep + "vf=3"
			}
			return cloudURL
		}
	}
	composedArchiveDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(savedID, 10), "composed")
	_ = os.MkdirAll(composedArchiveDir, 0o755)
	if wErr := os.WriteFile(filepath.Join(composedArchiveDir, uploadName), uploadBytes, 0o644); wErr != nil {
		return ""
	}
	return localFallbackURL
}

func convertComposedImageToJPEGIfNeeded(raw []byte, origName string, quality int) ([]byte, string, string) {
	lower := strings.ToLower(strings.TrimSpace(origName))
	if strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg") {
		return raw, origName, "image/jpeg"
	}
	if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
		var buf bytes.Buffer
		if jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}) == nil && buf.Len() > 0 {
			stem := strings.TrimSuffix(origName, filepath.Ext(origName))
			return buf.Bytes(), stem + ".jpg", "image/jpeg"
		}
	}
	return raw, origName, "image/png"
}

// compileJdFourGridPostPrompt 根据唯一 16:9 多视图事实锚点与方向槽位生成 3:4 4K 四宫格防污染提示词。
func compileJdFourGridPostPrompt(sku model.JdSkuPoolItem, mv model.JdSkuMultiview, slotIndex int) string {
	arch := resolveJdArchetypeBySlot(slotIndex)
	itemName := sanitizeJdSkuNoiseForPrompt(sku.SkuName)
	if itemName == "" {
		itemName = sanitizeJdSkuNoiseForPrompt(sku.CollectedTitle)
	}
	if itemName == "" {
		itemName = "core e-commerce product"
	}

	backRule := "All 4 panels must preserve exact front/side/back appearance verified in the reference sheet without inventing unverified accessories."
	if !mv.HasBack {
		backRule = "CRITICAL MISSING-BACK RULE: Reference multiview sheet has NO verified back view (hasBack=false). ALL 4 panels MUST capture front, 45-degree three-quarter, side-profile, or partial close-up angles ONLY — STRICTLY FORBIDDEN to generate any rear/back-facing view, back print, rear pocket, or invented back logo."
	}
	logoRule := buildJdFallbackLogoLockLine(mv)

	return fmt.Sprintf(
		"【参考图定序】\n"+
			"- @图1：16:9 白底商品多视图锚点（【%s】唯一实物外观、配色、材质与结构真值，摘要：%s）\n\n"+
			"【商品解包与防展板污染】\n"+
			"- 严禁把 @图1 的白底展板边框、网格线、微距框或说明文字带入成片！四格均为全画幅真实生活实拍。\n"+
			"- %s\n"+
			"- %s\n\n"+
			"【2×2 无缝四宫格实拍任务】\n"+
			"- 方向（Slot %d · %s）：%s\n"+
			"- 生成一张 3:4 竖构图 2×2 四宫格实拍种草组图，四格零白边、零黑框、零分割线、零文字与水印；同主体同景同光影自然连拍，35mm/50mm 自然胶片质感。",
		itemName,
		sanitizeJdSkuNoiseForPrompt(mv.Summary),
		backRule,
		logoRule,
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

// encodePanelPreviewForCopyVLM 为看图写文案生成轻量化 600×800 预览 DataURI，减小 4 图并发请求体积并显著加速多模态响应（正式落盘仍使用 1440×1920 原图）。
func encodePanelPreviewForCopyVLM(rawBytes []byte) string {
	if len(rawBytes) == 0 {
		return ""
	}
	fallback := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(rawBytes)
	src, _, err := image.Decode(bytes.NewReader(rawBytes))
	if err != nil || src == nil {
		return fallback
	}
	const previewW, previewH = 600, 800
	dst := image.NewRGBA(image.Rect(0, 0, previewW, previewH))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	var buf bytes.Buffer
	if eErr := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); eErr != nil || buf.Len() == 0 {
		return fallback
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func (s *Server) isJdAiModelReady(modelID string) bool {
	return s.isJdProjectAiModelReady("jd_graphic", modelID)
}

func (s *Server) isJdProjectAiModelReady(projectKey, modelID string) bool {
	if s == nil || s.store == nil || strings.TrimSpace(modelID) == "" {
		return false
	}
	sites, _ := s.store.ListAiProviderSites(true)
	if len(sites) == 0 {
		return false
	}
	catalog, _ := s.store.ListAiModels()
	canonical, meta := aigateway.CanonicalizeModelInput(modelID, catalog)
	var aliases []string
	var prefs []int64
	if meta != nil {
		aliases = meta.Aliases
		prefs = meta.PreferredSiteIDs
	}
	rctx := aigateway.ResolveRouteContextForProject(s.store, projectKey)
	return len(aigateway.MatchSitesForModelWithContext(sites, canonical, aliases, 0, prefs, rctx)) > 0
}

func (s *Server) pickJdPostImageModel(configured string) string {
	return s.pickJdPostImageModelForProject("jd_graphic", configured)
}

func (s *Server) pickJdPostImageModelForProject(projectKey, configured string) string {
	catalog, _ := s.store.ListAiModels()
	sites, _ := s.store.ListAiProviderSites(true)
	rctx := aigateway.ResolveRouteContextForProject(s.store, projectKey)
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
		return canonical, len(aigateway.MatchSitesForModelWithContext(sites, canonical, aliases, 0, prefs, rctx)) > 0
	}

	// 若项目已显式配置且就绪，尊重项目配置；否则优先选用高画质且自然融合的 gemini-nano-banana-2.1-4k，再回退 2k 与 defaultJdMultiviewModel
	if c := strings.TrimSpace(configured); c != "" && c != "seedream-v5.5" {
		if canon, ok := isReady(c); ok {
			return canon
		}
	}
	if canon, ok := isReady("gemini-nano-banana-2.1-4k"); ok {
		return canon
	}
	if canon, ok := isReady("gemini-nano-banana-2.1-2k"); ok {
		return canon
	}
	if canon, ok := isReady(defaultJdMultiviewModel); ok {
		return canon
	}
	if c := strings.TrimSpace(configured); c != "" {
		return c
	}
	return "gemini-nano-banana-2.1-4k"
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
		activeCnt := it.ApprovedCount + it.PendingCount
		if activeCnt >= store.ClampJdMaxCount(it.MaxCount) && it.RejectedCount == 0 {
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
	b, dlErr := doJdGeneratedImageDownload(ctx, rawURL, 64<<20)
	if dlErr != nil {
		return nil, dlErr
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

// electStageAAnchorShotIndex 从四镜头中推举最适合作为 Stage A 虚拟素人定妆源的镜头下标：
// 优先选择 CHEST_HALF / HEAD_CLOSEUP（人脸像素充沛）且无遮挡、非正侧/背影的镜头。
func electStageAAnchorShotIndex(shots []JdOrchestratorShotPlan) int {
	bestIdx := -1
	bestScore := -1 << 30
	for i, sp := range shots {
		if !sp.IncludePersonaRef {
			continue
		}
		scale := strings.ToUpper(strings.TrimSpace(sp.ShotScale))
		score := 30
		switch scale {
		case "CHEST_HALF":
			score = 100
		case "HEAD_CLOSEUP":
			score = 95
		case "THREE_QUARTER":
			score = 65
		case "SEATED_FULL":
			score = 25
		case "FULL_BODY":
			score = 20
		}
		gaze := strings.ToLower(strings.TrimSpace(sp.GazeMode))
		switch gaze {
		case "natural_glance":
			score += 20
		case "candid_away":
			score += 15
		case "focus_detail":
			score -= 35
		}
		ctxTxt := sp.HeadAndGaze + " " + sp.ActionAndHands + " " + sp.ShotLabel
		for _, tok := range []string{"背影", "背面", "后背", "背对", "正侧面", "90°"} {
			if strings.Contains(ctxTxt, tok) {
				score -= 80
				break
			}
		}
		for _, tok := range []string{"护领", "颌前", "挡脸", "遮脸", "捂", "拉高防风立领"} {
			if strings.Contains(ctxTxt, tok) {
				score -= 30
				break
			}
		}
		if bestIdx < 0 || score > bestScore {
			bestIdx = i
			bestScore = score
		}
	}
	return bestIdx
}

func clampFloat64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// cropStageAIdentityAnchorJPEG 从 Stage A 成片中联合线稿头球 + YCbCr 肤色框精定位，
// 紧致裁切发顶至锁骨上方的 3:4 高清面部锚点图（最低缩放至 768×1024），并返回 JPEG 字节与 Data URI。
func cropStageAIdentityAnchorJPEG(panelJPEG []byte, recomposedPosePath string, shotScale string) ([]byte, string) {
	if len(panelJPEG) == 0 {
		return nil, ""
	}
	fallbackURI := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(panelJPEG)
	img, _, err := image.Decode(bytes.NewReader(panelJPEG))
	if err != nil || img == nil {
		return panelJPEG, fallbackURI
	}
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w < 120 || h < 160 {
		return panelJPEG, fallbackURI
	}

	// 1. 先从重排线稿读取人体外框与顶部 18% 头球区位置作为初定位
	wCx, wTopY, bodyH := 0.50, 0.08, 0.72
	poseDetected := false
	if posePath := strings.TrimSpace(recomposedPosePath); posePath != "" {
		if pf, oErr := os.Open(posePath); oErr == nil {
			pImg, _, pErr := image.Decode(pf)
			_ = pf.Close()
			if pErr == nil && pImg != nil {
				pb := pImg.Bounds()
				pw, ph := pb.Dx(), pb.Dy()
				if pw > 16 && ph > 16 {
					minX, minY, maxX, maxY := pw, ph, -1, -1
					for y := pb.Min.Y; y < pb.Max.Y; y++ {
						for x := pb.Min.X; x < pb.Max.X; x++ {
							r, g, bl, _ := pImg.At(x, y).RGBA()
							if r>>8 < 200 || g>>8 < 200 || bl>>8 < 200 {
								rx, ry := x-pb.Min.X, y-pb.Min.Y
								if rx < minX {
									minX = rx
								}
								if ry < minY {
									minY = ry
								}
								if rx > maxX {
									maxX = rx
								}
								if ry > maxY {
									maxY = ry
								}
							}
						}
					}
					if maxY > minY+10 {
						poseDetected = true
						headLimitY := minY + int(math.Max(12, float64(maxY-minY)*0.18))
						hMinX, hMaxX := pw, -1
						for y := pb.Min.Y + minY; y <= pb.Min.Y+headLimitY && y < pb.Max.Y; y++ {
							for x := pb.Min.X; x < pb.Max.X; x++ {
								r, g, bl, _ := pImg.At(x, y).RGBA()
								if r>>8 < 200 || g>>8 < 200 || bl>>8 < 200 {
									rx := x - pb.Min.X
									if rx < hMinX {
										hMinX = rx
									}
									if rx > hMaxX {
										hMaxX = rx
									}
								}
							}
						}
						if hMaxX <= hMinX {
							hMinX, hMaxX = minX, maxX
						}
						wCx = float64(hMinX+hMaxX) / (2.0 * float64(pw))
						wTopY = float64(minY) / float64(ph)
						bodyH = float64(maxY-minY) / float64(ph)
					}
				}
			}
		}
	}

	// 2. 在成片头部搜索窗内检测 YCbCr 自然肤色像素，采用 5%~95% 分位定位紧致人脸框
	winX0 := b.Min.X + int(math.Round(clampFloat64(wCx-0.22, 0.0, 1.0)*float64(w)))
	winX1 := b.Min.X + int(math.Round(clampFloat64(wCx+0.22, 0.0, 1.0)*float64(w)))
	winY0Norm := clampFloat64(wTopY-0.06, 0.0, 0.85)
	winY1Norm := clampFloat64(wTopY+math.Max(0.15, bodyH*0.24), 0.12, 0.58)
	if !poseDetected {
		winX0 = b.Min.X + int(math.Round(0.18*float64(w)))
		winX1 = b.Min.X + int(math.Round(0.82*float64(w)))
		winY0Norm, winY1Norm = 0.02, 0.62
	}
	winY0 := b.Min.Y + int(math.Round(winY0Norm*float64(h)))
	winY1 := b.Min.Y + int(math.Round(winY1Norm*float64(h)))
	if winX1 <= winX0+8 {
		winX0, winX1 = b.Min.X, b.Max.X
	}
	if winY1 <= winY0+8 {
		winY0, winY1 = b.Min.Y, b.Min.Y+h/2
	}

	step := 2
	if w >= 1200 {
		step = 3
	}
	skinXs := make([]int, 0, 2048)
	skinYs := make([]int, 0, 2048)
	sampledTotal := 0
	for y := winY0; y < winY1; y += step {
		for x := winX0; x < winX1; x += step {
			sampledTotal++
			r16, g16, b16, _ := img.At(x, y).RGBA()
			r8, g8, b8 := uint8(r16>>8), uint8(g16>>8), uint8(b16>>8)
			if r8 <= g8 || r8 <= b8 {
				continue
			}
			yy, cb, cr := color.RGBToYCbCr(r8, g8, b8)
			if yy >= 55 && yy <= 242 && cb >= 77 && cb <= 129 && cr >= 131 && cr <= 176 {
				skinXs = append(skinXs, x-b.Min.X)
				skinYs = append(skinYs, y-b.Min.Y)
			}
		}
	}

	var faceCx, ny0, ny1 float64
	if sampledTotal > 0 && len(skinXs) >= 24 && float64(len(skinXs))/float64(sampledTotal) >= 0.008 {
		sort.Ints(skinXs)
		sort.Ints(skinYs)
		loIdx := int(float64(len(skinXs)) * 0.05)
		hiIdx := int(float64(len(skinXs)-1) * 0.95)
		skinMinX := float64(skinXs[loIdx]) / float64(w)
		skinMaxX := float64(skinXs[hiIdx]) / float64(w)
		skinMinY := float64(skinYs[loIdx]) / float64(h)
		skinMaxY := float64(skinYs[hiIdx]) / float64(h)
		faceCx = (skinMinX + skinMaxX) / 2.0
		faceH := clampFloat64(skinMaxY-skinMinY, 0.06, 0.26)
		ny0 = math.Max(0.0, skinMinY-0.58*faceH)
		ny1 = math.Min(1.0, skinMaxY+0.40*faceH)
	} else {
		// 线稿紧致兜底框（按景别收敛头肩高度，避免把大面积背景与手臂带入 @图2）
		normScale := strings.ToUpper(strings.TrimSpace(shotScale))
		var cropH float64
		if normScale == "CHEST_HALF" || normScale == "HEAD_CLOSEUP" {
			cropH = clampFloat64(bodyH*0.30, 0.18, 0.30)
		} else {
			cropH = clampFloat64(bodyH*0.22, 0.13, 0.22)
		}
		faceCx = wCx
		ny0 = clampFloat64(wTopY-0.04, 0.0, 1.0-cropH)
		ny1 = math.Min(1.0, ny0+cropH)
	}

	// 3. 围绕 faceCx 计算严格 3:4（宽 = 0.75 * 高）整数裁切框并高保真导出
	y0 := b.Min.Y + int(math.Round(ny0*float64(h)))
	y1 := b.Min.Y + int(math.Round(ny1*float64(h)))
	ch := y1 - y0
	if ch < 72 {
		ch = 72
		y1 = b.Max.Y
		if y0+ch < y1 {
			y1 = y0 + ch
		}
		y0 = b.Min.Y
		if y1-ch > y0 {
			y0 = y1 - ch
		}
		ch = y1 - y0
	}
	cw := int(math.Round(float64(ch) * 0.75))
	if cw > w {
		cw = w
		ch = int(math.Round(float64(cw) / 0.75))
		y1 = b.Max.Y
		if y0+ch < y1 {
			y1 = y0 + ch
		}
		y0 = b.Min.Y
		if y1-ch > y0 {
			y0 = y1 - ch
		}
	}
	cxPx := b.Min.X + int(math.Round(faceCx*float64(w)))
	x0 := cxPx - cw/2
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if x0+cw > b.Max.X {
		x0 = b.Max.X - cw
	}
	x1 := x0 + cw
	if x1 <= x0+48 || y1 <= y0+48 {
		return panelJPEG, fallbackURI
	}

	srcRect := image.Rect(x0, y0, x1, y1)
	var dstImg image.Image
	if cw < 768 {
		targetW, targetH := 768, 1024
		scaled := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
		xdraw.BiLinear.Scale(scaled, scaled.Bounds(), img, srcRect, xdraw.Src, nil)
		dstImg = scaled
	} else {
		cropped := image.NewRGBA(image.Rect(0, 0, cw, ch))
		imagedraw.Draw(cropped, cropped.Bounds(), img, srcRect.Min, imagedraw.Src)
		dstImg = cropped
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dstImg, &jpeg.Options{Quality: 95}); err != nil {
		return panelJPEG, fallbackURI
	}
	raw := out.Bytes()
	return raw, "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw)
}

// cropStageAIdentityAnchorDataURI 为向后兼容包装器（默认按全身兜底框裁切并返回 Data URI）。
func cropStageAIdentityAnchorDataURI(panelJPEG []byte, recomposedPosePath string) string {
	_, uri := cropStageAIdentityAnchorJPEG(panelJPEG, recomposedPosePath, "FULL_BODY")
	return uri
}
