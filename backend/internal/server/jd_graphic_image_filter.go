package server

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	imagedraw "image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math/bits"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const (
	defaultJdImageFilterModel       = "glm-5.3-flash"
	defaultJdImageFilterConcurrency = 50
	maxJdImageFilterConcurrency     = 80
	jdContactSheetCellSize          = 560
	jdContactSheetGap               = 8
	jdImageFilterMaxCandidates      = 24
)

var (
	jdAutoFilterSem       = make(chan struct{}, defaultJdImageFilterConcurrency)
	jdFilterImageFetchSem = make(chan struct{}, 64)
)

type jdFilterJobFailure struct {
	ID    int64  `json:"id"`
	SkuID string `json:"skuId"`
	Error string `json:"error"`
}

type jdFilterJobStatus struct {
	JobID                string               `json:"jobId"`
	OrgID                int64                `json:"orgId,omitempty"`
	Running              bool                 `json:"running"`
	ScopeLabel           string               `json:"scopeLabel"`
	Mode                 string               `json:"mode"` // ai | rule
	Model                string               `json:"model"`
	Concurrency          int                  `json:"concurrency"`
	EffectiveConcurrency int                  `json:"effectiveConcurrency"`
	ThrottleCount        int                  `json:"throttleCount,omitempty"`
	ThrottleNote         string               `json:"throttleNote,omitempty"`
	Total                int                  `json:"total"`
	Done                 int                  `json:"done"`
	Succeeded            int                  `json:"succeeded"`
	Failed               int                  `json:"failed"`
	KeptImages           int                  `json:"keptImages"`
	RejectedImages       int                  `json:"rejectedImages"`
	SalvageCount         int                  `json:"salvageCount"`
	CurrentSkus          []string             `json:"currentSkus"`
	StartedAt            int64                `json:"startedAt"`
	FinishedAt           int64                `json:"finishedAt"`
	StopReason           string               `json:"stopReason"`
	Failures             []jdFilterJobFailure `json:"failures"`
}

type jdFilterJobStartReq struct {
	IDs            []int64 `json:"ids"`
	AssignDate     string  `json:"assignDate"`
	StartDate      string  `json:"startDate"`
	EndDate        string  `json:"endDate"`
	NodeKey        string  `json:"nodeKey"`
	CatL1          string  `json:"catL1"`
	CatL2          string  `json:"catL2"`
	CatL3          string  `json:"catL3"`
	SkillCluster   string  `json:"skillCluster"`
	Keyword        string  `json:"keyword"`
	OnlyUnfiltered *bool   `json:"onlyUnfiltered"`
	Mode           string  `json:"mode"`  // ai | rule
	Model          string  `json:"model"` // default gemini-4-hydrogen
	Concurrency    int     `json:"concurrency"`
	Limit          int     `json:"limit"`
}

type jdFilterJobState struct {
	mu         sync.Mutex
	bizType    string
	status     jdFilterJobStatus
	cancel     context.CancelFunc
	activeSkus map[string]bool
}

var (
	jdFilterStatesMu sync.Mutex
	jdFilterStates   = make(map[*Server]map[string]*jdFilterJobState)
)

func (s *Server) getJdFilterJobState() *jdFilterJobState {
	return s.getJdFilterJobStateForBiz("graphic")
}

func (s *Server) getJdFilterJobStateForBiz(bizType string) *jdFilterJobState {
	bizType = store.NormalizeJdSkuBizType(bizType)
	jdFilterStatesMu.Lock()
	defer jdFilterStatesMu.Unlock()
	byBiz, ok := jdFilterStates[s]
	if !ok {
		byBiz = make(map[string]*jdFilterJobState)
		jdFilterStates[s] = byBiz
	}
	st, ok := byBiz[bizType]
	if !ok {
		st = &jdFilterJobState{
			bizType:    bizType,
			activeSkus: make(map[string]bool),
			status: jdFilterJobStatus{
				CurrentSkus: make([]string, 0),
				Failures:    make([]jdFilterJobFailure, 0),
			},
		}
		byBiz[bizType] = st
	}
	return st
}

func (st *jdFilterJobState) snapshot() jdFilterJobStatus {
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := st.status
	cp.CurrentSkus = append([]string(nil), st.status.CurrentSkus...)
	cp.Failures = append([]jdFilterJobFailure(nil), st.status.Failures...)
	return cp
}

// filterJdFilterJobSnapshotForOrg 按租户归属过滤批量筛图任务快照，防止供应商读取他机构 SKU、模型或报错日志。
func filterJdFilterJobSnapshotForOrg(snap jdFilterJobStatus, orgID int64, isSupplier bool) jdFilterJobStatus {
	if !isSupplier || jdBatchJobOwnedByOrg(snap.OrgID, orgID, isSupplier) {
		return snap
	}
	return jdFilterJobStatus{
		CurrentSkus: make([]string, 0),
		Failures:    make([]jdFilterJobFailure, 0),
	}
}

// computeImageDHash64 计算 9×8 灰度差异感知哈希（64-bit dHash），用于识别同图异 URL 或轻微裁剪压缩的重复商品图。
func computeImageDHash64(img image.Image) uint64 {
	if img == nil {
		return 0
	}
	bounds := img.Bounds()
	sw, sh := bounds.Dx(), bounds.Dy()
	if sw <= 0 || sh <= 0 {
		return 0
	}
	const w, h = 9, 8
	var lum [h][w]float64
	for y := 0; y < h; y++ {
		sy := bounds.Min.Y + (y*sh)/h + sh/(h*2)
		if sy >= bounds.Max.Y {
			sy = bounds.Max.Y - 1
		}
		for x := 0; x < w; x++ {
			sx := bounds.Min.X + (x*sw)/w + sw/(w*2)
			if sx >= bounds.Max.X {
				sx = bounds.Max.X - 1
			}
			r, g, b, _ := img.At(sx, sy).RGBA()
			lum[y][x] = 0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)
		}
	}
	var hash uint64
	var bit uint
	for y := 0; y < h; y++ {
		for x := 0; x < w-1; x++ {
			if lum[y][x] > lum[y][x+1] {
				hash |= 1 << bit
			}
			bit++
		}
	}
	return hash
}

func hammingDistance64(a, b uint64) int {
	return bits.OnesCount64(a ^ b)
}

func (s *Server) loadJdCandidateImage(ctx context.Context, skuPoolID int64, rawURL string) ([]byte, image.Image, error) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return nil, nil, errors.New("空图片地址")
	}
	if strings.HasPrefix(u, "//") {
		u = "https:" + u
	}

	var data []byte
	var err error

	switch {
	case strings.HasPrefix(u, "data:image/"):
		if comma := strings.IndexByte(u, ','); comma > 0 {
			data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(u[comma+1:]))
		} else {
			err = errors.New("无效 data URL")
		}
	case strings.HasPrefix(u, "/api/jd/graphic/sku-files/") || strings.HasPrefix(u, "/api/jd/video/sku-files/"):
		if s == nil || s.store == nil {
			return nil, nil, errors.New("store 未初始化")
		}
		subDir := "jd_sku_pool"
		prefix := "/api/jd/graphic/sku-files/"
		if strings.HasPrefix(u, "/api/jd/video/sku-files/") {
			subDir = "jd_video_sku_pool"
			prefix = "/api/jd/video/sku-files/"
		}
		rel := strings.TrimPrefix(u, prefix)
		if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
			rel = rel[:qIdx]
		}
		parts := strings.SplitN(rel, "/", 2)
		if len(parts) != 2 {
			return nil, nil, errors.New("无效本地 SKU 图路径")
		}
		safeName := filepath.Base(parts[1])
		idPart := parts[0]
		if idPart == "" && skuPoolID > 0 {
			idPart = strconv.FormatInt(skuPoolID, 10)
		}
		root := filepath.Clean(filepath.Join(s.store.DataDir(), subDir))
		full := filepath.Clean(filepath.Join(root, idPart, safeName))
		if !strings.HasPrefix(full, root+string(filepath.Separator)) {
			return nil, nil, errors.New("非法文件路径")
		}
		data, err = os.ReadFile(full)
		if err != nil && strings.HasSuffix(strings.ToLower(full), ".png") {
			if jpgData, jErr := os.ReadFile(full[:len(full)-4] + ".jpg"); jErr == nil {
				data, err = jpgData, nil
			}
		}
		if err != nil && skuPoolID > 0 {
			if local := s.EnsureJdSkuMultiviewLocal(ctx, skuPoolID, u); local != "" {
				if cData, cErr := os.ReadFile(local); cErr == nil {
					data, err = cData, nil
				}
			}
		}
	case strings.HasPrefix(u, "/api/jd/graphic/visual-assets/files/"):
		if s == nil || s.store == nil {
			return nil, nil, errors.New("store 未初始化")
		}
		rel := strings.TrimPrefix(u, "/api/jd/graphic/visual-assets/files/")
		if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
			rel = rel[:qIdx]
		}
		rel = strings.TrimSpace(rel)
		if rel == "" || strings.HasPrefix(rel, "/") || strings.HasSuffix(rel, "/") || strings.Contains(rel, `\`) {
			return nil, nil, errors.New("无效视觉资产路径")
		}
		segs := strings.Split(rel, "/")
		if len(segs) < 2 || len(segs) > 3 {
			return nil, nil, errors.New("无效视觉资产路径")
		}
		kind := segs[0]
		if !allowedVisualAssetFileKinds[kind] {
			return nil, nil, errors.New("非法的资产分类路径")
		}
		for i := range segs {
			if dec, dErr := url.PathUnescape(segs[i]); dErr == nil {
				segs[i] = dec
			}
			if segs[i] == "" || segs[i] == "." || segs[i] == ".." || filepath.Base(segs[i]) != segs[i] {
				return nil, nil, errors.New("非法文件路径")
			}
		}
		vaRoot := filepath.Clean(s.store.JdVisualAssetsDir())
		kindRoot := filepath.Clean(filepath.Join(vaRoot, kind))
		full := filepath.Clean(filepath.Join(append([]string{kindRoot}, segs[1:]...)...))
		if !strings.HasPrefix(full, kindRoot+string(filepath.Separator)) {
			return nil, nil, errors.New("非法文件路径")
		}
		data, err = os.ReadFile(full)
		if err != nil && strings.HasSuffix(strings.ToLower(full), ".png") {
			if jpgData, jErr := os.ReadFile(full[:len(full)-4] + ".jpg"); jErr == nil {
				data, err = jpgData, nil
			}
		}
		if err != nil {
			lookupPaths := []string{full}
			if strings.HasSuffix(strings.ToLower(full), ".png") {
				lookupPaths = append(lookupPaths, full[:len(full)-4]+".jpg")
			}
			for _, lp := range lookupPaths {
				if asset, aErr := s.store.GetJdVisualAssetByLocalPath(lp); aErr == nil && asset != nil {
					if local, lErr := s.EnsureVisualAssetLocal(ctx, *asset); lErr == nil && local != "" {
						if cData, cErr := os.ReadFile(local); cErr == nil && len(cData) > 0 {
							data, err = cData, nil
							break
						}
					}
				}
			}
		}
		if err != nil {
			tosKey := buildDeterministicJdObjectKey(s.ResolveEffectiveJdAssetsPrefix(), kind, strings.Join(segs[1:], "/"))
			if tosKey != "" {
				if cData, fErr := s.fetchJdReferenceImageBytes(ctx, tosKey, ""); fErr == nil && len(cData) > 0 {
					data, err = cData, nil
				}
			}
		}
	case strings.HasPrefix(u, "/api/jd/files/"):
		if s == nil || s.store == nil {
			return nil, nil, errors.New("store 未初始化")
		}
		rel := strings.TrimPrefix(u, "/api/jd/files/")
		if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
			rel = rel[:qIdx]
		}
		jdRoot := filepath.Clean(filepath.Join(s.store.DataDir(), "jd"))
		full := filepath.Clean(filepath.Join(jdRoot, filepath.FromSlash(rel)))
		if !strings.HasPrefix(full, jdRoot+string(filepath.Separator)) {
			return nil, nil, errors.New("非法文件路径")
		}
		data, err = os.ReadFile(full)
	case strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://"):
		if sErr := ValidateSafeExternalEndpoint(u, false); sErr != nil {
			return nil, nil, sErr
		}
		tryURLs := buildJdFastThumbFetchURLs(u)
		var lastErr error
		for _, tryURL := range tryURLs {
			parsed, pErr := url.Parse(tryURL)
			if pErr != nil {
				lastErr = pErr
				continue
			}
			tryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			req, rErr := http.NewRequestWithContext(tryCtx, http.MethodGet, parsed.String(), nil)
			if rErr != nil {
				cancel()
				lastErr = rErr
				continue
			}
			req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
			req.Header.Set("Accept", "image/jpeg,image/png,image/webp,image/*,*/*;q=0.8")
			if isJdVerifyDomain(tryURL) {
				req.Header.Set("Referer", "https://item.jd.com/")
			}
			resp, doErr := jdImageHTTPClient.Do(req)
			if doErr != nil || resp == nil {
				cancel()
				if doErr == nil {
					doErr = errors.New("下载图片失败")
				}
				lastErr = doErr
				continue
			}
			b, rErr := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
			statusCode := resp.StatusCode
			_ = resp.Body.Close()
			cancel()
			if statusCode >= 200 && statusCode < 300 && rErr == nil && len(b) > 0 {
				data = b
				err = nil
				break
			}
			if rErr != nil {
				lastErr = rErr
			} else {
				lastErr = fmt.Errorf("HTTP %d", statusCode)
			}
		}
		if len(data) == 0 && lastErr != nil {
			return nil, nil, lastErr
		}
	default:
		return nil, nil, errors.New("不支持的图片路径格式")
	}

	if err != nil || len(data) == 0 {
		if err == nil {
			err = errors.New("图片内容为空")
		}
		return nil, nil, err
	}
	img, _, decErr := image.Decode(bytes.NewReader(data))
	if decErr != nil || img == nil {
		return data, nil, decErr
	}
	return data, img, nil
}

type jdLoadedCandidate struct {
	url     string
	source  string // sku | main
	sha     [20]byte
	dhash   uint64
	img     image.Image
	loaded  bool
	loadErr error
}

func collectMergedSkuCandidates(sku *model.JdSkuPoolItem) []jdLoadedCandidate {
	if sku == nil {
		return nil
	}
	out := make([]jdLoadedCandidate, 0, len(sku.SkuImages)+len(sku.MainImages)+1)
	seen := make(map[string]bool)
	push := func(raw, source string) {
		u := store.NormalizeJdImage800(raw)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, jdLoadedCandidate{url: u, source: source})
	}
	for _, u := range sku.SkuImages {
		push(u, "sku")
	}
	for _, u := range sku.MainImages {
		push(u, "main")
	}
	if len(out) == 0 && strings.TrimSpace(sku.CoverURL) != "" {
		push(sku.CoverURL, "main")
	}
	return out
}

// buildJdFastThumbFetchURLs 为 JD 800×800 CDN 图片优先拉取 s800x800_jfs 原清图（回退 img10~img14 分片 host），保留高清晰度以便准确辨识色差与版型。
func buildJdFastThumbFetchURLs(rawURL string) []string {
	if !isJdVerifyDomain(rawURL) {
		return []string{rawURL, rawURL}
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || !strings.Contains(strings.ToLower(parsed.Host), "360buyimg.com") {
		return []string{rawURL, rawURL}
	}
	hosts := []string{
		"img10.360buyimg.com",
		"img11.360buyimg.com",
		"img12.360buyimg.com",
		"img13.360buyimg.com",
		"img14.360buyimg.com",
	}
	h := sha1.Sum([]byte(rawURL))
	idx1 := int(h[0]) % len(hosts)
	idx2 := (idx1 + 2) % len(hosts)

	out := []string{rawURL}
	seen := map[string]bool{rawURL: true}
	addShard := func(host, path string) {
		p := *parsed
		p.Scheme = "https"
		p.Host = host
		if path != "" {
			p.Path = path
		}
		u := p.String()
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}

	lowerPath := strings.ToLower(parsed.Path)
	if jfsPos := strings.Index(lowerPath, "/s800x800_jfs/"); jfsPos >= 0 {
		suffix := parsed.Path[jfsPos+len("/s800x800_jfs/"):]
		hdPath := "/n1/s800x800_jfs/" + suffix
		addShard(hosts[idx1], hdPath)
		addShard(hosts[idx2], hdPath)
		if len(out) < 3 {
			addShard(hosts[(idx2+1)%len(hosts)], hdPath)
		}
		return out
	}

	addShard(hosts[idx1], "")
	addShard(hosts[idx2], "")
	return out
}

func (s *Server) preloadJdCandidates(ctx context.Context, skuPoolID int64, items []jdLoadedCandidate) {
	if len(items) == 0 {
		return
	}
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i := range items {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			select {
			case jdFilterImageFetchSem <- struct{}{}:
				defer func() { <-jdFilterImageFetchSem }()
			case <-ctx.Done():
				return
			}
			rawBytes, img, lErr := s.loadJdCandidateImage(ctx, skuPoolID, items[idx].url)
			items[idx].loadErr = lErr
			if len(rawBytes) > 0 {
				items[idx].sha = sha1.Sum(rawBytes)
				items[idx].loaded = true
			}
			if img != nil {
				items[idx].img = img
				items[idx].dhash = computeImageDHash64(img)
			}
		}(i)
	}
	wg.Wait()
}

// applyRuleAndDHashFilter 执行规则层（兄弟变体互斥 + 字节 SHA1 + 64-bit dHash 像素去重），返回筛选方案与推荐首图。
func (s *Server) applyRuleAndDHashFilter(ctx context.Context, sku *model.JdSkuPoolItem, siblingExcludeURLs []string) (*model.JdSkuImageFilter, string) {
	f, c, _ := s.applyRuleAndDHashFilterLoaded(ctx, sku, siblingExcludeURLs)
	return f, c
}

// applyRuleAndDHashFilterLoaded 执行规则层并同时返回已解码图片及加载状态映射表供 AI 拼图直接复用，彻底避免二次下载与未加载盲放。
func (s *Server) applyRuleAndDHashFilterLoaded(ctx context.Context, sku *model.JdSkuPoolItem, siblingExcludeURLs []string) (*model.JdSkuImageFilter, string, map[string]image.Image) {
	f, c, imgs, _ := s.applyRuleAndDHashFilterWithLoadErrors(ctx, sku, siblingExcludeURLs)
	return f, c, imgs
}

func (s *Server) applyRuleAndDHashFilterWithLoadErrors(ctx context.Context, sku *model.JdSkuPoolItem, siblingExcludeURLs []string) (*model.JdSkuImageFilter, string, map[string]image.Image, map[string]error) {
	candidates := collectMergedSkuCandidates(sku)
	loadedImgs := make(map[string]image.Image, len(candidates))
	loadErrs := make(map[string]error, len(candidates))
	if len(candidates) == 0 {
		return &model.JdSkuImageFilter{
			Status:    "rule_cleaned",
			UpdatedAt: time.Now().UnixMilli(),
			Entries:   []model.JdFilteredImageEntry{},
		}, "", loadedImgs, loadErrs
	}
	s.preloadJdCandidates(ctx, sku.ID, candidates)
	for _, c := range candidates {
		if c.img != nil {
			loadedImgs[c.url] = c.img
		}
		if c.loadErr != nil {
			loadErrs[c.url] = c.loadErr
		}
	}

	siblingKeySet := make(map[string]bool, len(siblingExcludeURLs))
	var siblingHashes []uint64
	if len(siblingExcludeURLs) > 0 {
		sibCands := make([]jdLoadedCandidate, 0, len(siblingExcludeURLs))
		for _, raw := range siblingExcludeURLs {
			u := store.NormalizeJdImage800(raw)
			if u != "" {
				siblingKeySet[wbImageDedupKey(u)] = true
				sibCands = append(sibCands, jdLoadedCandidate{url: u})
			}
		}
		s.preloadJdCandidates(ctx, sku.ID, sibCands)
		for _, sc := range sibCands {
			if sc.img != nil && sc.dhash != 0 {
				siblingHashes = append(siblingHashes, sc.dhash)
			}
		}
	}

	entries := make([]model.JdFilteredImageEntry, 0, len(candidates))
	keptList := make([]jdLoadedCandidate, 0, len(candidates))
	keptCount := 0
	rejectedDup := 0
	rejectedSib := 0

	for _, c := range candidates {
		entry := model.JdFilteredImageEntry{
			URL:    c.url,
			Source: c.source,
		}

		// 1. 明确命中兄弟 SKU 变体图（仅拦截主图，不拦截已精确匹配的 sku 图）
		if c.source == "main" && len(siblingKeySet) > 0 {
			hitSibling := siblingKeySet[wbImageDedupKey(c.url)]
			if !hitSibling && c.img != nil && c.dhash != 0 {
				for _, sh := range siblingHashes {
					if hammingDistance64(c.dhash, sh) <= 2 {
						hitSibling = true
						break
					}
				}
			}
			if hitSibling {
				entry.Status = "rejected"
				entry.Reason = "采集规格比对：属于同链接其它颜色/款式变体"
				entries = append(entries, entry)
				rejectedSib++
				continue
			}
		}

		// 2. 像素级近似/字节完全一致去重
		isDup := false
		if c.loaded {
			for _, prev := range keptList {
				if prev.loaded && c.sha == prev.sha {
					isDup = true
					break
				}
				if c.img != nil && prev.img != nil && hammingDistance64(c.dhash, prev.dhash) <= 3 {
					isDup = true
					break
				}
			}
		}
		if isDup {
			entry.Status = "rejected"
			entry.Reason = "画面内容重复（同图异名或近似主图已自动去重）"
			entries = append(entries, entry)
			rejectedDup++
			continue
		}

		entry.Status = "kept"
		if keptCount == 0 {
			entry.Role = "primary"
		} else {
			entry.Role = "detail"
		}
		keptCount++
		keptList = append(keptList, c)
		entries = append(entries, entry)
	}

	// 保底至少保留 1 张
	if keptCount == 0 && len(entries) > 0 {
		entries[0].Status = "kept"
		entries[0].Role = "primary"
		entries[0].Reason = "保底保留首张商品图"
		keptCount = 1
	}

	nextCover := ""
	for _, e := range entries {
		if e.Status == "kept" {
			nextCover = e.URL
			break
		}
	}

	summary := fmt.Sprintf("规则与像素去重：保留 %d 张", keptCount)
	if rejectedDup > 0 || rejectedSib > 0 {
		summary = fmt.Sprintf("规则与像素去重：保留 %d 张，剔除重复 %d 张、异款变体 %d 张", keptCount, rejectedDup, rejectedSib)
	}

	return &model.JdSkuImageFilter{
		Status:    "rule_cleaned",
		Summary:   summary,
		UpdatedAt: time.Now().UnixMilli(),
		Entries:   entries,
	}, nextCover, loadedImgs, loadErrs
}

// 5x7 位图数字及 # 字模（纯 Go 零外部字体依赖），用于在拼图左上角清晰标注 #1..#12。
var bitmap5x7Digits = map[rune][7]uint8{
	'#': {0b01010, 0b01010, 0b11111, 0b01010, 0b11111, 0b01010, 0b01010},
	'0': {0b01110, 0b10001, 0b10011, 0b10101, 0b11001, 0b10001, 0b01110},
	'1': {0b00100, 0b01100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110},
	'2': {0b01110, 0b10001, 0b00001, 0b00110, 0b01000, 0b10000, 0b11111},
	'3': {0b11110, 0b00001, 0b00001, 0b01110, 0b00001, 0b00001, 0b11110},
	'4': {0b00010, 0b00110, 0b01010, 0b10010, 0b11111, 0b00010, 0b00010},
	'5': {0b11111, 0b10000, 0b11110, 0b00001, 0b00001, 0b10001, 0b01110},
	'6': {0b01110, 0b10000, 0b10000, 0b11110, 0b10001, 0b10001, 0b01110},
	'7': {0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b01000, 0b01000},
	'8': {0b01110, 0b10001, 0b10001, 0b01110, 0b10001, 0b10001, 0b01110},
	'9': {0b01110, 0b10001, 0b10001, 0b01111, 0b00001, 0b00001, 0b01110},
}

func drawBitmapLabel(dst *image.RGBA, x0, y0 int, text string, bg, border, fg color.RGBA) {
	const scale = 3
	const glyphW = 5 * scale
	const glyphH = 7 * scale
	const glyphGap = 3
	padX, padY := 8, 6
	totalW := padX*2 + len(text)*glyphW + (len(text)-1)*glyphGap
	totalH := padY*2 + glyphH

	rect := image.Rect(x0, y0, x0+totalW, y0+totalH)
	imagedraw.Draw(dst, rect, &image.Uniform{C: border}, image.Point{}, imagedraw.Src)
	inner := image.Rect(x0+2, y0+2, x0+totalW-2, y0+totalH-2)
	imagedraw.Draw(dst, inner, &image.Uniform{C: bg}, image.Point{}, imagedraw.Src)

	cx := x0 + padX
	cy := y0 + padY
	for _, ch := range text {
		glyph, ok := bitmap5x7Digits[ch]
		if ok {
			for row := 0; row < 7; row++ {
				bitsRow := glyph[row]
				for col := 0; col < 5; col++ {
					if (bitsRow & (1 << (4 - col))) != 0 {
						pxRect := image.Rect(cx+col*scale, cy+row*scale, cx+(col+1)*scale, cy+(row+1)*scale)
						imagedraw.Draw(dst, pxRect, &image.Uniform{C: fg}, image.Point{}, imagedraw.Src)
					}
				}
			}
		}
		cx += glyphW + glyphGap
	}
}

// buildNumberedContactSheetDataURI 将多张候选商品图合成为单张带醒目 #1..#N 编号角标的拼图，一次多模态请求完成全量比对。
func buildNumberedContactSheetDataURI(imgs []image.Image, sources []string) (string, error) {
	n := len(imgs)
	if n == 0 {
		return "", errors.New("没有可拼图的候选图片")
	}
	cols := 2
	cellSize := jdContactSheetCellSize
	if n >= 10 {
		cols = 4
		cellSize = 448
	} else if n >= 5 {
		cols = 3
		cellSize = 512
	}
	rows := (n + cols - 1) / cols
	w := cols*cellSize + (cols+1)*jdContactSheetGap
	h := rows*cellSize + (rows+1)*jdContactSheetGap

	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	bgSlate := color.RGBA{R: 235, G: 238, B: 245, A: 255}
	imagedraw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: bgSlate}, image.Point{}, imagedraw.Src)

	for i, src := range imgs {
		r := i / cols
		c := i % cols
		ox := jdContactSheetGap + c*(cellSize+jdContactSheetGap)
		oy := jdContactSheetGap + r*(cellSize+jdContactSheetGap)
		cellRect := image.Rect(ox, oy, ox+cellSize, oy+cellSize)
		imagedraw.Draw(canvas, cellRect, &image.Uniform{C: color.White}, image.Point{}, imagedraw.Src)

		if src != nil {
			b := src.Bounds()
			sw, sh := b.Dx(), b.Dy()
			if sw > 0 && sh > 0 {
				scale := float64(cellSize) / float64(sw)
				if sH := float64(cellSize) / float64(sh); sH < scale {
					scale = sH
				}
				dw := int(float64(sw)*scale + 0.5)
				dh := int(float64(sh)*scale + 0.5)
				if dw < 1 {
					dw = 1
				}
				if dh < 1 {
					dh = 1
				}
				dx := ox + (cellSize-dw)/2
				dy := oy + (cellSize-dh)/2
				dstRect := image.Rect(dx, dy, dx+dw, dy+dh)
				xdraw.CatmullRom.Scale(canvas, dstRect, src, b, xdraw.Over, nil)
			}
		}

		badgeBg := color.RGBA{R: 18, G: 22, B: 30, A: 255}
		badgeBorder := color.RGBA{R: 225, G: 29, B: 72, A: 255}
		if i < len(sources) && sources[i] == "sku" {
			badgeBg = color.RGBA{R: 6, G: 95, B: 70, A: 255}
			badgeBorder = color.RGBA{R: 52, G: 211, B: 153, A: 255}
		}
		drawBitmapLabel(canvas, ox+8, oy+8, fmt.Sprintf("#%d", i+1), badgeBg, badgeBorder, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 92}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

type jdAiImageDecisionItem struct {
	Index  int    `json:"index"`
	Keep   bool   `json:"keep"`
	Role   string `json:"role"`
	Reason string `json:"reason"`
}

func (it *jdAiImageDecisionItem) UnmarshalJSON(data []byte) error {
	var raw struct {
		Index  any    `json:"index"`
		Keep   any    `json:"keep"`
		Role   string `json:"role"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	it.Role = raw.Role
	it.Reason = raw.Reason
	switch v := raw.Index.(type) {
	case float64:
		it.Index = int(v)
	case string:
		s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "#"))
		if n, err := strconv.Atoi(s); err == nil {
			it.Index = n
		}
	}
	switch v := raw.Keep.(type) {
	case bool:
		it.Keep = v
	case float64:
		it.Keep = v != 0
	case string:
		lower := strings.ToLower(strings.TrimSpace(v))
		it.Keep = lower == "true" || lower == "1" || lower == "yes" || lower == "keep"
	}
	return nil
}

func isPermanentDeadImageErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, image.ErrFormat) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range []string{
		"http 400", "http 404", "http 410",
		"图片内容为空", "空图片地址", "无效", "不支持的图片路径格式",
		"image: unknown format", "invalid jpeg", "invalid png", "no such file",
	} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

type jdAiImageDecisionResp struct {
	Summary string                  `json:"summary"`
	Items   []jdAiImageDecisionItem `json:"items"`
}

// purgeRejectedSkuImage 彻底删除被筛除或人工删掉的 SKU 商品参考图（本地池目录 + 云端对象存储，需无其他 SKU 引用）。
func (s *Server) purgeRejectedSkuImage(ctx context.Context, sku *model.JdSkuPoolItem, rawURL string) model.JdAuditDeletedMedia {
	if s == nil || s.store == nil || sku == nil || sku.ID <= 0 {
		return model.JdAuditDeletedMedia{}
	}
	u := strings.TrimSpace(rawURL)
	cleanNoQuery := strings.SplitN(u, "?", 2)[0]
	fname := filepath.Base(cleanNoQuery)
	if fname == "." || fname == "/" {
		fname = ""
	}
	rec := model.JdAuditDeletedMedia{
		Scope:       "sku_image",
		FileName:    fname,
		OriginalURL: u,
	}

	refs := 0
	if cnt, cErr := s.store.CountJdSkuPoolURLRefs(sku.ID, u); cErr == nil {
		refs = cnt
	}

	localRemoved := true
	deletedLocalFile := false
	if refs == 0 {
		for _, pair := range []struct {
			prefix string
			dir    string
		}{
			{fmt.Sprintf("/api/jd/graphic/sku-files/%d/", sku.ID), "jd_sku_pool"},
			{fmt.Sprintf("/api/jd/video/sku-files/%d/", sku.ID), "jd_video_sku_pool"},
		} {
			if strings.HasPrefix(cleanNoQuery, pair.prefix) {
				rel := strings.TrimPrefix(cleanNoQuery, pair.prefix)
				if unesc, err := url.PathUnescape(rel); err == nil {
					rel = unesc
				}
				name := filepath.Base(rel)
				if name != "" && name != "." && name != ".." {
					rec.FileName = name
					root := filepath.Clean(filepath.Join(s.store.DataDir(), pair.dir, strconv.FormatInt(sku.ID, 10)))
					full := filepath.Clean(filepath.Join(root, name))
					if strings.HasPrefix(full, root+string(filepath.Separator)) {
						if rErr := os.Remove(full); rErr == nil || os.IsNotExist(rErr) {
							deletedLocalFile = true
						} else {
							localRemoved = false
						}
					}
				}
			}
		}
	}
	if !deletedLocalFile && localRemoved && refs == 0 {
		deletedLocalFile = true
	}
	rec.LocalDeleted = deletedLocalFile && localRemoved

	cloudAttempted := false
	cloudDeleted := false
	if objKey := s.resolveManagedObjectKeyFromURL(u); objKey != "" {
		rec.ObjectKey = objKey
		if refs == 0 {
			cloudAttempted, cloudDeleted = s.deleteJdObjectTracked(ctx, objKey)
		}
	}
	rec.CloudDeleted = cloudDeleted
	rec.PurgeConfirmed = (refs == 0) && rec.LocalDeleted && (!cloudAttempted || cloudDeleted)
	return rec
}

// mergeFullImagesForSalvage 汇总当前 SKU 全部已采集图片（SKU 规格图、商品主图与兄弟变体图），供人工回捞池完整核查。
func mergeFullImagesForSalvage(sku *model.JdSkuPoolItem, siblingExcludeURLs []string) (skuImgs, mainImgs []string, cover string) {
	if sku == nil {
		return nil, nil, ""
	}
	seen := make(map[string]bool, len(sku.SkuImages)+len(sku.MainImages)+len(siblingExcludeURLs)+1)
	addUnique := func(dst *[]string, raw string) {
		u := store.NormalizeJdImage800(raw)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		*dst = append(*dst, u)
	}
	for _, u := range sku.SkuImages {
		addUnique(&skuImgs, u)
	}
	for _, u := range sku.MainImages {
		addUnique(&mainImgs, u)
	}
	for _, u := range siblingExcludeURLs {
		addUnique(&mainImgs, u)
	}
	cover = store.NormalizeJdImage800(sku.CoverURL)
	if cover == "" {
		if len(skuImgs) > 0 {
			cover = skuImgs[0]
		} else if len(mainImgs) > 0 {
			cover = mainImgs[0]
		}
	} else if !seen[cover] {
		mainImgs = append([]string{cover}, mainImgs...)
	}
	return skuImgs, mainImgs, cover
}

// enterJdManualSalvage 在零匹配或规则全剔除时放弃自动选图，保留全部原始采集图片并转入人工回捞池。
func (s *Server) enterJdManualSalvage(sku *model.JdSkuPoolItem, modelName, actorName, summary string) (*model.JdSkuImageFilter, string, error) {
	fullSkuImgs, fullMainImgs, fullCover := mergeFullImagesForSalvage(sku, sku.SiblingExcludeURLs)
	msg := strings.TrimSpace(summary)
	if msg == "" {
		msg = "AI视觉核验未发现符合当前SKU规格的图片，已自动放弃筛图并保留全部采集图进入人工回捞池"
	}
	salvageFilter := &model.JdSkuImageFilter{
		Status:    "manual_salvage",
		Model:     strings.TrimSpace(modelName),
		Summary:   msg,
		UpdatedAt: time.Now().UnixMilli(),
		UpdatedBy: strings.TrimSpace(actorName),
		Entries:   nil,
	}
	if err := s.store.PurgeAndSaveJdSkuImages(sku.ID, fullSkuImgs, fullMainImgs, fullCover, salvageFilter); err != nil {
		return nil, "", err
	}
	return salvageFilter, fullCover, nil
}

// commitPhysicalFilteredImages 将筛选结果物理落库：从 sku_images_json / main_images_json 彻底移除剔除图并置顶主图，轻量写入元信息。
func (s *Server) commitPhysicalFilteredImages(sku *model.JdSkuPoolItem, filter *model.JdSkuImageFilter, summaryOverride string) (finalFilter *model.JdSkuImageFilter, nextCover string, keptCount, rejectedCount int, err error) {
	f, c, k, r, _, e := s.commitPhysicalFilteredImagesWithReport(context.Background(), sku, filter, summaryOverride)
	return f, c, k, r, e
}

func (s *Server) commitPhysicalFilteredImagesWithReport(ctx context.Context, sku *model.JdSkuPoolItem, filter *model.JdSkuImageFilter, summaryOverride string) (finalFilter *model.JdSkuImageFilter, nextCover string, keptCount, rejectedCount int, deletedMedia []model.JdAuditDeletedMedia, err error) {
	if sku == nil {
		return nil, "", 0, 0, nil, errors.New("SKU 记录为空")
	}
	sourceByURL := make(map[string]string, len(sku.SkuImages)+len(sku.MainImages))
	for _, u := range sku.SkuImages {
		if nu := store.NormalizeJdImage800(u); nu != "" {
			sourceByURL[nu] = "sku"
		}
	}
	for _, u := range sku.MainImages {
		if nu := store.NormalizeJdImage800(u); nu != "" && sourceByURL[nu] == "" {
			sourceByURL[nu] = "main"
		}
	}

	var primaryURL, primarySrc string
	var skuKept, mainKept []string
	seen := make(map[string]bool)
	var rejectedURLs []string
	if filter != nil {
		for _, e := range filter.Entries {
			u := store.NormalizeJdImage800(e.URL)
			if u == "" {
				continue
			}
			if e.Status == "rejected" {
				rejectedCount++
				rejectedURLs = append(rejectedURLs, u)
				continue
			}
			if seen[u] {
				continue
			}
			seen[u] = true
			src := strings.TrimSpace(e.Source)
			if src == "" {
				src = sourceByURL[u]
			}
			if e.Role == "primary" && primaryURL == "" {
				primaryURL = u
				primarySrc = src
				continue
			}
			if src == "sku" {
				skuKept = append(skuKept, u)
			} else {
				mainKept = append(mainKept, u)
			}
		}
	}
	for _, ru := range rejectedURLs {
		if !seen[ru] {
			dm := s.purgeRejectedSkuImage(ctx, sku, ru)
			if dm.FileName != "" || dm.OriginalURL != "" {
				deletedMedia = append(deletedMedia, dm)
			}
		}
	}

	if primaryURL == "" && len(skuKept) == 0 && len(mainKept) == 0 {
		if cands := collectMergedSkuCandidates(sku); len(cands) > 0 {
			primaryURL = cands[0].url
			primarySrc = cands[0].source
		}
	}
	if primaryURL != "" {
		if primarySrc == "sku" {
			skuKept = append([]string{primaryURL}, skuKept...)
		} else {
			mainKept = append([]string{primaryURL}, mainKept...)
		}
		nextCover = primaryURL
	} else if len(skuKept) > 0 {
		nextCover = skuKept[0]
	} else if len(mainKept) > 0 {
		nextCover = mainKept[0]
	}
	keptCount = len(skuKept) + len(mainKept)

	summary := strings.TrimSpace(summaryOverride)
	if summary == "" && filter != nil {
		summary = strings.TrimSpace(filter.Summary)
	}
	if summary == "" {
		summary = fmt.Sprintf("物理精简保留 %d 张，已清理 %d 张不符图", keptCount, rejectedCount)
	}
	status, modelID, updatedAt, updatedBy := "ai_filtered", "", time.Now().UnixMilli(), ""
	if filter != nil {
		if strings.TrimSpace(filter.Status) != "" {
			status = filter.Status
		}
		modelID = filter.Model
		if filter.UpdatedAt > 0 {
			updatedAt = filter.UpdatedAt
		}
		updatedBy = filter.UpdatedBy
	}
	finalFilter = &model.JdSkuImageFilter{
		Status:    status,
		Model:     modelID,
		Summary:   summary,
		UpdatedAt: updatedAt,
		UpdatedBy: updatedBy,
		Entries:   nil,
	}
	if err = s.store.PurgeAndSaveJdSkuImages(sku.ID, skuKept, mainKept, nextCover, finalFilter); err != nil {
		return nil, "", 0, 0, nil, err
	}
	return finalFilter, nextCover, keptCount, rejectedCount, deletedMedia, nil
}

func isRetryableAiVisionErr(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	msg := err.Error()
	if isAiHardQuotaError(msg) {
		return false
	}
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "429") ||
		strings.Contains(lower, "rate") ||
		strings.Contains(lower, "too many") ||
		strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "deadline exceeded") ||
		strings.Contains(lower, "502") ||
		strings.Contains(lower, "503") ||
		strings.Contains(lower, "504") ||
		strings.Contains(lower, "500") ||
		strings.Contains(lower, "eof") ||
		strings.Contains(lower, "connection reset") ||
		strings.Contains(lower, "暂时不可用") ||
		strings.Contains(lower, "繁忙")
}

func (s *Server) invokeJdImageFilterAIWithRetry(ctx context.Context, req aigateway.ChatInvokeRequest) (*aigateway.ChatInvokeResponse, error) {
	backoffs := []time.Duration{0, 1200 * time.Millisecond, 2500 * time.Millisecond, 5000 * time.Millisecond}
	var lastRes *aigateway.ChatInvokeResponse
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			wait := backoffs[attempt]
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		res, err := aigateway.InvokeMultimodalChat(ctx, s.store, req)
		if err == nil {
			return res, nil
		}
		lastRes = res
		lastErr = err
		if !isRetryableAiVisionErr(err) {
			return lastRes, lastErr
		}
	}
	return lastRes, lastErr
}

// FilterOneJdSkuWithAI 在「京东图文（jd_graphic）」上下文下激活「智能筛图」Skill 甄别候选商品图并物理清理不合格图片。
func (s *Server) FilterOneJdSkuWithAI(ctx context.Context, sku *model.JdSkuPoolItem, requestedModel, actorName, clientIP string) (*model.JdSkuImageFilter, string, int, int, int64, error) {
	return s.FilterOneJdSkuWithAIForProject(ctx, "jd_graphic", sku, requestedModel, actorName, clientIP)
}

// FilterOneJdVideoSkuWithAI 在「京东视频（jd_video）」上下文下激活「智能筛图」Skill 甄别候选商品图。
func (s *Server) FilterOneJdVideoSkuWithAI(ctx context.Context, sku *model.JdSkuPoolItem, requestedModel, actorName, clientIP string) (*model.JdSkuImageFilter, string, int, int, int64, error) {
	return s.FilterOneJdSkuWithAIForProject(ctx, "jd_video", sku, requestedModel, actorName, clientIP)
}

// FilterOneJdSkuWithAIForProject 按指定业务项目（仅限 jd_graphic / jd_video）加载「智能筛图」Skill 并执行视觉选图与物理去重。
func (s *Server) FilterOneJdSkuWithAIForProject(ctx context.Context, projectKey string, sku *model.JdSkuPoolItem, requestedModel, actorName, clientIP string) (*model.JdSkuImageFilter, string, int, int, int64, error) {
	if sku == nil {
		return nil, "", 0, 0, 0, errors.New("SKU 记录为空")
	}
	projectKey = strings.TrimSpace(projectKey)
	if projectKey == "" {
		projectKey = "jd_graphic"
	}
	sysPrompt, filterSkill, sErr := s.resolveProjectSkillPrompt(
		projectKey,
		SkillCodeJdSmartImageFilter,
		jdSmartImageFilterAllowedProjects,
		defaultJdSmartImageFilterSkillBody(),
	)
	if sErr != nil {
		return nil, "", 0, 0, 0, sErr
	}
	started := time.Now()
	ruleFilter, _, loadedImgs, loadErrs := s.applyRuleAndDHashFilterWithLoadErrors(ctx, sku, sku.SiblingExcludeURLs)

	type pendingSlot struct {
		entryIdx int
		url      string
		source   string
		img      image.Image
	}
	var keptEntries []int
	for i, e := range ruleFilter.Entries {
		if e.Status == "kept" {
			keptEntries = append(keptEntries, i)
		}
	}
	if len(keptEntries) == 0 {
		salvageF, salvageCover, sErr := s.enterJdManualSalvage(
			sku,
			"rule-only",
			actorName,
			"规则与像素去重后无可用候选图，已保留全部采集图待人工回捞",
		)
		if sErr != nil {
			return nil, "", 0, 0, 0, sErr
		}
		return salvageF, salvageCover, 0, 0, time.Since(started).Milliseconds(), nil
	}

	if len(keptEntries) > jdImageFilterMaxCandidates {
		for _, dropIdx := range keptEntries[jdImageFilterMaxCandidates:] {
			ruleFilter.Entries[dropIdx].Status = "rejected"
			ruleFilter.Entries[dropIdx].Role = ""
			ruleFilter.Entries[dropIdx].Reason = "超出单品候选上限的冗余变体图"
		}
		keptEntries = keptEntries[:jdImageFilterMaxCandidates]
	}

	slots := make([]pendingSlot, 0, len(keptEntries))
	imgs := make([]image.Image, 0, len(keptEntries))
	sources := make([]string, 0, len(keptEntries))
	deadCount := 0
	for _, eIdx := range keptEntries {
		ent := &ruleFilter.Entries[eIdx]
		img := loadedImgs[ent.URL]
		if img == nil {
			// 对漏载图片单独补拉 1 次：死链/损坏图自动标记剔除，网络超时则立即中止等待重试，杜绝未过审盲盒图放行
			_, retryImg, rErr := s.loadJdCandidateImage(ctx, sku.ID, ent.URL)
			if retryImg != nil {
				img = retryImg
				loadedImgs[ent.URL] = retryImg
			} else {
				if rErr == nil {
					rErr = loadErrs[ent.URL]
				}
				if isPermanentDeadImageErr(rErr) {
					ent.Status = "rejected"
					ent.Role = ""
					ent.Reason = "图片死链或损坏已自动剔除"
					deadCount++
					continue
				}
				return nil, "", 0, 0, 0, fmt.Errorf("商品图加载失败 (%v)，已跳过修改等待重试", rErr)
			}
		}
		// 清除规则层预置角色，确保必须经 AI 视觉明确认证才可赋予 primary/detail
		ent.Role = ""
		slots = append(slots, pendingSlot{
			entryIdx: eIdx,
			url:      ent.URL,
			source:   ent.Source,
			img:      img,
		})
		imgs = append(imgs, img)
		sources = append(sources, ent.Source)
	}

	if len(slots) == 0 {
		return nil, "", 0, 0, 0, fmt.Errorf("候选商品图全部加载失败 (0/%d，死链 %d)，已跳过修改等待重试", len(keptEntries), deadCount)
	}

	sheetDataURI, err := buildNumberedContactSheetDataURI(imgs, sources)
	if err != nil {
		return nil, "", 0, 0, 0, err
	}

	var slotDescs []string
	for i, sl := range slots {
		srcLabel := "商品主图"
		if sl.source == "sku" {
			srcLabel = "SKU规格图"
		}
		slotDescs = append(slotDescs, fmt.Sprintf("#%d(%s)", i+1, srcLabel))
	}

	factAnchor := buildJdSkuFactAnchorText(sku)
	slotCountStr := strconv.Itoa(len(slots))
	slotDescsJoined := strings.Join(slotDescs, "、")
	tpl := s.loadJdSkillResourceText(filterSkill, SkillCodeJdSmartImageFilter, "resources/user_prompt_template.md")
	if strings.TrimSpace(tpl) == "" {
		return nil, "", 0, 0, 0, errors.New("未找到智能筛图技能提示词模板 resources/user_prompt_template.md")
	}
	userPrompt := strings.NewReplacer(
		"{{slot_count}}", slotCountStr,
		"{{slot_descs}}", slotDescsJoined,
		"{{fact_anchor_text}}", factAnchor,
	).Replace(tpl)

	resolved := s.resolveJdProjectAiConfig(projectKey)
	targetModel := strings.TrimSpace(requestedModel)
	if targetModel == "" {
		targetModel = resolved.ImageFilterModel
		if targetModel == "" {
			targetModel = defaultJdImageFilterModel
		}
	}
	ownerSubject := jdOwnerSubjectFromContext(ctx)
	targetSiteID := resolved.ImageFilterSiteID
	strictRoute, isStrictSelfHost := jdStrictSelfHostRouteFromContext(ctx)
	if isStrictSelfHost {
		targetSiteID = strictRoute.SiteID
	}
	if !isJdQuotaAlreadyReserved(ctx) {
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForOwnerSubject(ctx, ownerSubject, targetModel, targetSiteID, nil, "")
		if qCode != 0 {
			return nil, "", 0, 0, 0, quotaErrorForCode(qCode, qMsg)
		}
		defer releaseQuota()
		if forcedSiteID > 0 {
			targetSiteID = forcedSiteID
			isStrictSelfHost = true
			strictRoute = jdStrictSelfHostRoute{
				SiteID:         forcedSiteID,
				ExcludeSiteIDs: s.nonSelfHostSiteIDs(),
			}
		}
	}
	temp := 0.1
	chatReq := aigateway.ChatInvokeRequest{
		Model:        targetModel,
		SystemPrompt: sysPrompt,
		Prompt:       userPrompt,
		Images:       []string{sheetDataURI},
		Temperature:  &temp,
		MaxTokens:    6144,
		SiteID:       targetSiteID,
		ScopeType:    "project",
		ProjectKey:   projectKey,
		DisablePE:    true,
		CreatedBy:    actorName,
		OwnerSubject: ownerSubject,
		ClientIP:     clientIP,
	}
	if isStrictSelfHost {
		chatReq.SiteID = strictRoute.SiteID
		chatReq.StrictSelfHost = true
		chatReq.ExcludeSiteIDs = strictRoute.ExcludeSiteIDs
	}
	callRes, callErr := s.invokeJdImageFilterAIWithRetry(ctx, chatReq)
	if callErr != nil {
		return nil, "", 0, 0, 0, callErr
	}
	if strings.TrimSpace(callRes.Content) == "" {
		return nil, "", 0, 0, 0, fmt.Errorf("视觉选图模型 %s 返回空内容", targetModel)
	}
	jsonStr := extractJSONBlock(callRes.Content)
	if start := strings.Index(jsonStr, "{"); start >= 0 {
		if end := strings.LastIndex(jsonStr, "}"); end > start {
			jsonStr = jsonStr[start : end+1]
		}
	}
	var parsed jdAiImageDecisionResp
	if uErr := json.Unmarshal([]byte(jsonStr), &parsed); uErr != nil || len(parsed.Items) == 0 {
		return nil, "", 0, 0, 0, fmt.Errorf("视觉选图模型 %s 返回的 JSON 解析失败：%v", targetModel, uErr)
	}
	chatRes := callRes

	decisionByIndex := make(map[int]jdAiImageDecisionItem, len(parsed.Items))
	for _, it := range parsed.Items {
		if it.Index >= 1 && it.Index <= len(slots) {
			if _, exists := decisionByIndex[it.Index]; !exists {
				decisionByIndex[it.Index] = it
			}
		}
	}

	hasPrimary := false
	keptCount := 0
	rejectedAI := 0
	for i, sl := range slots {
		e := &ruleFilter.Entries[sl.entryIdx]
		dec, ok := decisionByIndex[i+1]
		if !ok {
			e.Status = "rejected"
			e.Role = ""
			e.Reason = "AI核验：未命中当前SKU特征"
			rejectedAI++
			continue
		}
		if dec.Keep {
			e.Status = "kept"
			role := strings.ToLower(strings.TrimSpace(dec.Role))
			if role == "primary" && !hasPrimary {
				e.Role = "primary"
				hasPrimary = true
			} else {
				e.Role = "detail"
			}
			if strings.TrimSpace(dec.Reason) != "" {
				e.Reason = strings.TrimSpace(dec.Reason)
			} else {
				e.Reason = "AI核验：符合当前SKU"
			}
			keptCount++
		} else {
			e.Status = "rejected"
			e.Role = ""
			if strings.TrimSpace(dec.Reason) != "" {
				e.Reason = strings.TrimSpace(dec.Reason)
			} else {
				e.Reason = "AI核验：不属于当前SKU规格"
			}
			rejectedAI++
		}
	}

	// 若 AI 对所有送审图均判定不匹配，或仅保留局部细节而缺少任何完整正面主图，彻底放弃自动删图并转入人工回捞池
	aiKeptSlots := keptCount
	if aiKeptSlots == 0 || !hasPrimary {
		salvageSummary := strings.TrimSpace(parsed.Summary)
		if aiKeptSlots > 0 && !hasPrimary {
			if salvageSummary != "" {
				salvageSummary += "（AI仅保留局部细节图，缺少完整正面主图，已保留全部采集图待人工回捞）"
			} else {
				salvageSummary = "AI仅保留局部细节图，缺少完整正面主图，已保留全部采集图待人工回捞"
			}
		} else if salvageSummary != "" {
			salvageSummary += "（已放弃自动选图，保留全部采集图待人工回捞）"
		}
		salvageF, salvageCover, sErr := s.enterJdManualSalvage(sku, chatRes.Model, actorName, salvageSummary)
		if sErr != nil {
			return nil, "", 0, 0, 0, sErr
		}
		return salvageF, salvageCover, 0, 0, time.Since(started).Milliseconds(), nil
	}

	ruleFilter.Status = "ai_filtered"
	ruleFilter.Model = chatRes.Model
	ruleFilter.UpdatedAt = time.Now().UnixMilli()
	ruleFilter.UpdatedBy = actorName

	finalF, finalCover, keptC, rejC, cErr := s.commitPhysicalFilteredImages(sku, ruleFilter, parsed.Summary)
	if cErr != nil {
		return nil, "", 0, 0, 0, cErr
	}
	return finalF, finalCover, keptC, rejC, time.Since(started).Milliseconds(), nil
}

func jdFilterCounts(f *model.JdSkuImageFilter) (kept, rejected int) {
	if f == nil {
		return 0, 0
	}
	for _, e := range f.Entries {
		if e.Status == "rejected" {
			rejected++
		} else if e.Status == "kept" {
			kept++
		}
	}
	return kept, rejected
}

func (s *Server) handleFilterJdSkuImages(w http.ResponseWriter, r *http.Request) {
	s.filterJdSkuImagesByBiz(w, r, "graphic")
}

func (s *Server) filterJdSkuImagesByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	projectKey := "jd_graphic"
	if bizType == "video" {
		projectKey = "jd_video"
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
		return
	}
	var req struct {
		Mode  string `json:"mode"`  // ai | rule
		Model string `json:"model"` // default gemini-4-hydrogen
	}
	_ = decodeJSON(r, &req)

	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	sku, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || sku == nil || store.NormalizeJdSkuBizType(sku.BizType) != bizType {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && sku.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的 SKU")
		return
	}
	if !hasValidJdSkuImages(*sku) {
		writeErr(w, http.StatusBadRequest, "该 SKU 暂未采集到可筛选的商品图片")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "ai"
	}

	var (
		filter      *model.JdSkuImageFilter
		nextCover   string
		keptCnt     int
		rejectedCnt int
		durationMs  int64
	)
	if mode == "rule" {
		started := time.Now()
		rawFilter, _ := s.applyRuleAndDHashFilter(r.Context(), sku, sku.SiblingExcludeURLs)
		rawFilter.UpdatedBy = actorName
		var cErr error
		filter, nextCover, keptCnt, rejectedCnt, cErr = s.commitPhysicalFilteredImages(sku, rawFilter, "")
		if cErr != nil {
			writeErr(w, http.StatusInternalServerError, "保存图片去重结果失败")
			return
		}
		durationMs = time.Since(started).Milliseconds()
	} else {
		resolved := s.resolveJdProjectAiConfig(projectKey)
		if resolved.HasRecord && !resolved.AiEnabled {
			if projectKey == "jd_video" {
				writeErr(w, http.StatusForbidden, "京东视频项目尚未开启 AI 效能服务")
			} else {
				writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
			}
			return
		}
		targetModel := strings.TrimSpace(resolved.ImageFilterModel)
		if targetModel == "" {
			targetModel = defaultJdImageFilterModel
		}
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, targetModel, resolved.ImageFilterSiteID, nil, "")
		if qCode != 0 {
			writeErr(w, qCode, qMsg)
			return
		}
		defer releaseQuota()

		filterCtx := withJdQuotaAlreadyReserved(r.Context())
		if uid > 0 {
			filterCtx = withJdOwnerSubject(filterCtx, fmt.Sprintf("user:%d", uid))
		}
		if forcedSiteID > 0 {
			filterCtx = withJdStrictSelfHostRoute(filterCtx, forcedSiteID, s.nonSelfHostSiteIDs())
		}
		var fErr error
		filter, nextCover, keptCnt, rejectedCnt, durationMs, fErr = s.FilterOneJdSkuWithAIForProject(filterCtx, projectKey, sku, resolved.ImageFilterModel, actorName, extractClientIP(r))
		if fErr != nil {
			writeErr(w, quotaOrAiInvokeErrorStatus(fErr), fErr.Error())
			return
		}
	}

	queryOrg := int64(0)
	if isSupplier {
		queryOrg = orgID
	}
	detail, _ := s.store.GetJdSkuPoolWithItemsByBiz(bizType, queryOrg, id, "")
	logMsg := fmt.Sprintf("SKU=%s · 模式=%s · 模型=%s · 保留%d/物理清理%d", sku.SkuID, mode, filter.Model, keptCnt, rejectedCnt)
	if filter.Status == "manual_salvage" {
		logMsg = fmt.Sprintf("SKU=%s · 模式=%s · 模型=%s · 无匹配转入人工回捞池（保留全部采集图）", sku.SkuID, mode, filter.Model)
	}
	s.store.RecordBizLog(
		projectKey,
		orgID,
		orgName,
		uid,
		actorName,
		"SKU图片智能筛选",
		sku.SkuName,
		logMsg,
	)
	var itemOut *model.JdSkuPoolItem
	if detail != nil {
		itemOut = detail.Item
		s.enqueueJdSkuPrewarm(detail.Item, false, true)
	} else {
		s.enqueueJdSkuPrewarm(sku, false, true)
	}
	writeOK(w, map[string]any{
		"item":          itemOut,
		"detail":        detail,
		"imageFilter":   filter,
		"coverUrl":      nextCover,
		"keptCount":     keptCnt,
		"rejectedCount": rejectedCnt,
		"status":        filter.Status,
		"salvaged":      filter.Status == "manual_salvage",
		"model":         filter.Model,
		"durationMs":    durationMs,
	})
}

func (s *Server) handleUpdateJdSkuImageFilter(w http.ResponseWriter, r *http.Request) {
	s.updateJdSkuImageFilterByBiz(w, r, "graphic")
}

func (s *Server) updateJdSkuImageFilterByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	projectKey := "jd_graphic"
	if bizType == "video" {
		projectKey = "jd_video"
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
		return
	}
	var req struct {
		Reset   bool                         `json:"reset"`
		Entries []model.JdFilteredImageEntry `json:"entries"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数解析失败")
		return
	}

	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	sku, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || sku == nil || store.NormalizeJdSkuBizType(sku.BizType) != bizType {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && sku.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权编辑其他机构的 SKU")
		return
	}

	candidates := collectMergedSkuCandidates(sku)
	if len(candidates) == 0 {
		writeErr(w, http.StatusBadRequest, "该商品暂无可用图片")
		return
	}

	if len(req.Entries) == 0 && !req.Reset {
		writeErr(w, http.StatusBadRequest, "请提供有效的图片筛选条目")
		return
	}
	sourceByURL := make(map[string]string, len(candidates))
	for _, c := range candidates {
		sourceByURL[c.url] = c.source
	}

	var entries []model.JdFilteredImageEntry
	if req.Reset {
		entries = make([]model.JdFilteredImageEntry, 0, len(candidates))
		for i, c := range candidates {
			role := "detail"
			if i == 0 {
				role = "primary"
			}
			entries = append(entries, model.JdFilteredImageEntry{
				URL:    c.url,
				Status: "kept",
				Role:   role,
				Source: c.source,
			})
		}
	} else {
		seen := make(map[string]bool, len(req.Entries))
		entries = make([]model.JdFilteredImageEntry, 0, len(req.Entries))
		keptCount := 0
		hasPrimary := false
		for _, raw := range req.Entries {
			u := store.NormalizeJdImage800(raw.URL)
			if u == "" || seen[u] {
				continue
			}
			seen[u] = true
			status := strings.ToLower(strings.TrimSpace(raw.Status))
			if status != "rejected" {
				status = "kept"
			}
			role := strings.ToLower(strings.TrimSpace(raw.Role))
			if status == "kept" {
				if role == "primary" && !hasPrimary {
					hasPrimary = true
				} else {
					role = "detail"
				}
				keptCount++
			} else {
				role = ""
			}
			src := strings.TrimSpace(raw.Source)
			if src == "" {
				src = sourceByURL[u]
			}
			entries = append(entries, model.JdFilteredImageEntry{
				URL:    u,
				Status: status,
				Role:   role,
				Source: src,
				Reason: strings.TrimSpace(raw.Reason),
			})
		}
		for _, c := range candidates {
			if !seen[c.url] {
				entries = append(entries, model.JdFilteredImageEntry{
					URL:    c.url,
					Status: "kept",
					Role:   "detail",
					Source: c.source,
				})
				keptCount++
			}
		}
		if keptCount == 0 {
			writeErr(w, http.StatusBadRequest, "至少需要保留 1 张商品图")
			return
		}
		if !hasPrimary {
			for i := range entries {
				if entries[i].Status == "kept" {
					entries[i].Role = "primary"
					break
				}
			}
		}
	}

	wasSalvage := sku.ImageFilter != nil && strings.EqualFold(strings.TrimSpace(sku.ImageFilter.Status), "manual_salvage")
	prevModel := ""
	if sku.ImageFilter != nil {
		prevModel = sku.ImageFilter.Model
	}
	draftFilter := &model.JdSkuImageFilter{
		Status:    "manual_verified",
		Model:     prevModel,
		UpdatedAt: time.Now().UnixMilli(),
		UpdatedBy: actorName,
		Entries:   entries,
	}
	finalFilter, _, keptCnt, rejectedCnt, deletedMedia, cErr := s.commitPhysicalFilteredImagesWithReport(r.Context(), sku, draftFilter, "")
	if cErr != nil {
		writeErr(w, http.StatusInternalServerError, "保存图片调整结果失败")
		return
	}
	queryOrg := int64(0)
	if isSupplier {
		queryOrg = orgID
	}
	detail, _ := s.store.GetJdSkuPoolWithItemsByBiz(bizType, queryOrg, id, "")
	if detail != nil && detail.Item != nil {
		s.enqueueJdSkuPrewarm(detail.Item, false, true)
		if wasSalvage && finalFilter != nil && strings.EqualFold(strings.TrimSpace(finalFilter.Status), "manual_verified") {
			s.enqueueJdAutoProduce(detail.Item, uid, orgID, orgName, actorName, extractClientIP(r), isSupplier)
		}
	}
	var rejReasons []string
	for _, ent := range entries {
		if ent.Status == "rejected" && strings.TrimSpace(ent.Reason) != "" {
			rejReasons = append(rejReasons, strings.TrimSpace(ent.Reason))
		}
	}
	if len(rejReasons) == 0 && len(deletedMedia) > 0 {
		rejReasons = []string{"人工剔除SKU商品图"}
	}
	if len(deletedMedia) > 0 && bizType == "graphic" {
		_, _ = s.store.InsertJdAuditFeedback(model.JdAuditFeedback{
			SkuPoolID:    sku.ID,
			SkuID:        sku.SkuID,
			ActionType:   "sku_image_delete",
			Reasons:      rejReasons,
			CustomNote:   sku.SkuName,
			DeletedMedia: deletedMedia,
			AuditorName:  actorName,
		})
	}
	delFileNames := make([]string, 0, len(deletedMedia))
	for _, dm := range deletedMedia {
		if dm.FileName != "" {
			delFileNames = append(delFileNames, dm.FileName)
		}
	}
	logDetail := fmt.Sprintf("SKU=%s · 保留%d/物理清理%d (%s)", sku.SkuID, keptCnt, rejectedCnt, finalFilter.Status)
	if len(delFileNames) > 0 {
		logDetail += fmt.Sprintf(" · 删图=%v", delFileNames)
	}
	s.store.RecordBizLog(
		projectKey,
		orgID,
		orgName,
		uid,
		actorName,
		"人工调整SKU图片",
		sku.SkuName,
		logDetail,
	)
	writeOK(w, detail)
}

func (s *Server) handleGetJdFilterJob(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	writeOK(w, filterJdFilterJobSnapshotForOrg(s.getJdFilterJobStateForBiz("graphic").snapshot(), orgID, isSupplier))
}

func (s *Server) handleGetJdVideoFilterJob(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	writeOK(w, filterJdFilterJobSnapshotForOrg(s.getJdFilterJobStateForBiz("video").snapshot(), orgID, isSupplier))
}

func (s *Server) handleStopJdFilterJob(w http.ResponseWriter, r *http.Request) {
	s.stopJdFilterJobByBiz(w, r, "graphic")
}

func (s *Server) handleStopJdVideoFilterJob(w http.ResponseWriter, r *http.Request) {
	s.stopJdFilterJobByBiz(w, r, "video")
}

func (s *Server) stopJdFilterJobByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	st := s.getJdFilterJobStateForBiz(bizType)
	st.mu.Lock()
	if st.status.Running {
		if !jdBatchJobOwnedByOrg(st.status.OrgID, orgID, isSupplier) {
			st.mu.Unlock()
			writeErr(w, http.StatusForbidden, "无权停止其他机构的批量筛图任务")
			return
		}
		if st.cancel != nil {
			if st.status.StopReason == "" {
				st.status.StopReason = "操作员手动停止批量筛图"
			}
			st.cancel()
		}
	}
	st.mu.Unlock()
	writeOK(w, filterJdFilterJobSnapshotForOrg(st.snapshot(), orgID, isSupplier))
}

func (s *Server) handleStartJdFilterJob(w http.ResponseWriter, r *http.Request) {
	s.startJdFilterJobByBiz(w, r, "graphic")
}

func (s *Server) handleStartJdVideoFilterJob(w http.ResponseWriter, r *http.Request) {
	s.startJdFilterJobByBiz(w, r, "video")
}

func (s *Server) startJdFilterJobByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	projectKey := "jd_graphic"
	projectLabel := "京东图文"
	if bizType == "video" {
		projectKey = "jd_video"
		projectLabel = "京东视频"
	}
	var req jdFilterJobStartReq
	_ = decodeJSON(r, &req)
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier && orgID <= 0 {
		writeErr(w, http.StatusForbidden, "当前供应商账号未绑定有效机构")
		return
	}

	onlyUnfiltered := true
	if req.OnlyUnfiltered != nil {
		onlyUnfiltered = *req.OnlyUnfiltered
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "rule" {
		mode = "ai"
	}
	modelID := "rule-only"
	if mode == "ai" {
		resolved := s.resolveJdProjectAiConfig(projectKey)
		if resolved.HasRecord && !resolved.AiEnabled {
			writeErr(w, http.StatusForbidden, projectLabel+"项目尚未开启 AI 效能服务")
			return
		}
		modelID = resolved.ImageFilterModel
		targetModel := strings.TrimSpace(modelID)
		if targetModel == "" {
			targetModel = defaultJdImageFilterModel
		}
		if qCode, qMsg, _, releasePre := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, targetModel, resolved.ImageFilterSiteID, nil, ""); qCode != 0 {
			writeErr(w, qCode, qMsg)
			return
		} else {
			releasePre()
		}
	}
	concurrency := req.Concurrency
	if concurrency <= 0 {
		concurrency = defaultJdImageFilterConcurrency
	}
	if concurrency > maxJdImageFilterConcurrency {
		concurrency = maxJdImageFilterConcurrency
	}

	var targets []model.JdSkuPoolItem
	if len(req.IDs) > 0 {
		idSet := make(map[int64]bool, len(req.IDs))
		for _, id := range req.IDs {
			if id > 0 {
				idSet[id] = true
			}
		}
		list, err := s.store.ListJdSkuPoolFilteredByBiz(bizType, orgID, "", "", "", "", "", "", "", "", "", "", "", 0)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "查询目标 SKU 失败")
			return
		}
		for _, it := range list {
			if !idSet[it.ID] {
				continue
			}
			if isSupplier && (orgID <= 0 || it.OrgID != orgID) {
				continue
			}
			if !hasValidJdSkuImages(it) {
				continue
			}
			targets = append(targets, it)
		}
	} else {
		list, err := s.store.ListJdSkuPoolFilteredByBiz(
			bizType,
			orgID,
			strings.TrimSpace(req.AssignDate),
			strings.TrimSpace(req.StartDate),
			strings.TrimSpace(req.EndDate),
			strings.TrimSpace(req.NodeKey),
			strings.TrimSpace(req.CatL1),
			strings.TrimSpace(req.CatL2),
			strings.TrimSpace(req.CatL3),
			strings.TrimSpace(req.SkillCluster),
			"",
			"collected",
			strings.TrimSpace(req.Keyword),
			req.Limit,
		)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "查询已采集 SKU 列表失败")
			return
		}
		for _, it := range list {
			if isSupplier && (orgID <= 0 || it.OrgID != orgID) {
				continue
			}
			if !hasValidJdSkuImages(it) {
				continue
			}
			cands := collectMergedSkuCandidates(&it)
			if len(cands) < 1 {
				continue
			}
			if onlyUnfiltered && it.ImageFilter != nil {
				stStr := strings.ToLower(strings.TrimSpace(it.ImageFilter.Status))
				if mode == "ai" && (stStr == "ai_filtered" || stStr == "manual_verified" || stStr == "manual_salvage") {
					continue
				}
				if mode == "rule" && stStr != "" && stStr != "none" {
					continue
				}
			}
			targets = append(targets, it)
		}
	}

	if len(targets) == 0 {
		writeErr(w, http.StatusBadRequest, "当前筛选范围内没有需要筛图的商品")
		return
	}
	if concurrency > len(targets) {
		concurrency = len(targets)
	}

	st := s.getJdFilterJobStateForBiz(bizType)
	st.mu.Lock()
	if st.status.Running {
		snap := st.status
		st.mu.Unlock()
		if !jdBatchJobOwnedByOrg(snap.OrgID, orgID, isSupplier) {
			writeErr(w, http.StatusConflict, "当前系统已有其他批量筛图任务正在运行，请稍后再试")
			return
		}
		writeErr(w, http.StatusConflict, fmt.Sprintf("已有批量筛图任务正在运行（%s：%d/%d）", snap.ScopeLabel, snap.Done, snap.Total))
		return
	}

	scopeParts := []string{}
	if len(req.IDs) > 0 {
		scopeParts = append(scopeParts, fmt.Sprintf("指定 %d 个 SKU", len(targets)))
	} else {
		if strings.TrimSpace(req.CatL3) != "" && req.CatL3 != "ALL" {
			scopeParts = append(scopeParts, req.CatL3)
		} else if strings.TrimSpace(req.CatL2) != "" && req.CatL2 != "ALL" {
			scopeParts = append(scopeParts, req.CatL2)
		} else if strings.TrimSpace(req.CatL1) != "" && req.CatL1 != "ALL" {
			scopeParts = append(scopeParts, req.CatL1)
		} else {
			scopeParts = append(scopeParts, "当前筛选已采集商品")
		}
	}
	scopeLabel := strings.Join(scopeParts, " · ")

	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	st.activeSkus = make(map[string]bool)
	st.status = jdFilterJobStatus{
		JobID:                fmt.Sprintf("jdflt-%d", time.Now().UnixMilli()),
		OrgID:                orgID,
		Running:              true,
		ScopeLabel:           scopeLabel,
		Mode:                 mode,
		Model:                modelID,
		Concurrency:          concurrency,
		EffectiveConcurrency: concurrency,
		Total:                len(targets),
		CurrentSkus:          make([]string, 0),
		StartedAt:            time.Now().UnixMilli(),
		Failures:             make([]jdFilterJobFailure, 0),
	}
	st.mu.Unlock()

	clientIP := extractClientIP(r)
	s.store.RecordBizLog(
		projectKey,
		orgID,
		orgName,
		uid,
		actorName,
		"启动批量SKU图片筛选",
		scopeLabel,
		fmt.Sprintf("共 %d 条 · 模式=%s · 模型=%s · 并发=%d", len(targets), mode, modelID, concurrency),
	)

	go s.runJdFilterJob(ctx, cancel, st, targets, mode, modelID, concurrency, actorName, clientIP, uid, orgID, orgName)
	writeOK(w, st.snapshot())
}

func isAiHardQuotaError(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "insufficient_quota") ||
		strings.Contains(lower, "余额不足") ||
		strings.Contains(lower, "可用额度不足") ||
		strings.Contains(lower, "额度不足") ||
		strings.Contains(lower, "配额已用尽") ||
		strings.Contains(lower, "算力额度服务暂不可用") ||
		strings.Contains(lower, "quota exceeded") ||
		strings.Contains(lower, "未找到支持模型")
}

func (s *Server) runJdFilterJob(
	ctx context.Context,
	cancel context.CancelFunc,
	st *jdFilterJobState,
	targets []model.JdSkuPoolItem,
	mode string,
	modelID string,
	concurrency int,
	actorName string,
	clientIP string,
	uid int64,
	orgID int64,
	orgName string,
) {
	defer cancel()
	var cursor atomic.Int64
	var wg sync.WaitGroup
	gate := newJdAdaptiveConcurrencyGate(concurrency)
	syncGateStatus := func() {
		curLim, tCnt, tNote := gate.Snapshot()
		st.status.EffectiveConcurrency = curLim
		st.status.ThrottleCount = tCnt
		st.status.ThrottleNote = tNote
	}

	const maxRetryAttempts = 1

	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				idx := int(cursor.Add(1) - 1)
				if idx >= len(targets) {
					return
				}
				target := targets[idx]

				var (
					filterRes *model.JdSkuImageFilter
					keptC     int
					rejC      int
					err       error
				)
				for attempt := 0; attempt <= maxRetryAttempts; attempt++ {
					if !gate.Acquire(ctx) {
						return
					}

					st.mu.Lock()
					st.activeSkus[target.SkuID] = true
					st.status.CurrentSkus = mapKeysSlice(st.activeSkus)
					syncGateStatus()
					st.mu.Unlock()

					if mode == "rule" {
						rawFilter, _ := s.applyRuleAndDHashFilter(ctx, &target, target.SiblingExcludeURLs)
						rawFilter.UpdatedBy = actorName
						filterRes, _, keptC, rejC, err = s.commitPhysicalFilteredImages(&target, rawFilter, "")
					} else {
						projectKey := "jd_graphic"
						if store.NormalizeJdSkuBizType(st.bizType) == "video" {
							projectKey = "jd_video"
						}
						itemCtx := ctx
						if uid > 0 {
							itemCtx = withJdOwnerSubject(itemCtx, fmt.Sprintf("user:%d", uid))
						}
						filterRes, _, keptC, rejC, _, err = s.FilterOneJdSkuWithAIForProject(itemCtx, projectKey, &target, modelID, actorName, clientIP)
					}

					if err == nil {
						gate.OnSuccess()
						st.mu.Lock()
						delete(st.activeSkus, target.SkuID)
						st.status.CurrentSkus = mapKeysSlice(st.activeSkus)
						syncGateStatus()
						st.mu.Unlock()
						gate.Release()
						break
					}

					if isAiHardQuotaError(err.Error()) || isSkillDisabledOrForbiddenErr(err) {
						st.mu.Lock()
						delete(st.activeSkus, target.SkuID)
						st.status.CurrentSkus = mapKeysSlice(st.activeSkus)
						syncGateStatus()
						st.mu.Unlock()
						gate.Release()
						break
					}

					_, isTransient := isJdAdaptiveBackoffErr(err)
					if isTransient {
						gate.OnProblem(err)
					}
					st.mu.Lock()
					delete(st.activeSkus, target.SkuID)
					st.status.CurrentSkus = mapKeysSlice(st.activeSkus)
					syncGateStatus()
					st.mu.Unlock()
					gate.Release()

					if !isTransient || attempt >= maxRetryAttempts {
						break
					}
					select {
					case <-ctx.Done():
						return
					case <-time.After(2 * time.Second):
					}
				}

				st.mu.Lock()
				delete(st.activeSkus, target.SkuID)
				st.status.CurrentSkus = mapKeysSlice(st.activeSkus)
				syncGateStatus()
				st.status.Done++
				if err != nil {
					st.status.Failed++
					if len(st.status.Failures) < 50 {
						st.status.Failures = append(st.status.Failures, jdFilterJobFailure{
							ID:    target.ID,
							SkuID: target.SkuID,
							Error: err.Error(),
						})
					}
					if (isAiHardQuotaError(err.Error()) || isSkillDisabledOrForbiddenErr(err)) && st.status.StopReason == "" {
						if isSkillDisabledOrForbiddenErr(err) {
							st.status.StopReason = "「智能筛图」Skill 已停用或无权调用，批量筛图已自动中止：" + err.Error()
						} else {
							st.status.StopReason = "AI 服务配额或模型配置异常，批量筛图已自动中止：" + err.Error()
						}
						cancel()
					}
				} else {
					st.status.Succeeded++
					if filterRes != nil && filterRes.Status == "manual_salvage" {
						st.status.SalvageCount++
					} else {
						st.status.KeptImages += keptC
						st.status.RejectedImages += rejC
					}
				}
				st.mu.Unlock()
			}
		}()
	}

	wg.Wait()

	st.mu.Lock()
	syncGateStatus()
	st.status.Running = false
	st.status.FinishedAt = time.Now().UnixMilli()
	st.status.CurrentSkus = make([]string, 0)
	finalSnap := st.status
	st.mu.Unlock()

	logProjectKey := "jd_graphic"
	if store.NormalizeJdSkuBizType(st.bizType) == "video" {
		logProjectKey = "jd_video"
	}
	s.store.RecordBizLog(
		logProjectKey,
		orgID,
		orgName,
		uid,
		actorName,
		"批量SKU图片筛选结束",
		finalSnap.ScopeLabel,
		fmt.Sprintf("成功 %d（人工回捞 %d） / 失败 %d · 保留 %d 图 / 剔除 %d 图", finalSnap.Succeeded, finalSnap.SalvageCount, finalSnap.Failed, finalSnap.KeptImages, finalSnap.RejectedImages),
	)
}

func mapKeysSlice(m map[string]bool) []string {
	if len(m) == 0 {
		return make([]string, 0)
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
