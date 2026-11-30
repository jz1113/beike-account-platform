package server

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	imagedraw "image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const (
	jdStrictImageTargetSize     = 800
	jdStrictImageMinSide        = 200
	defaultJdCollectMaxAttempts = 10
	// 经实测阶梯压测（3/5/8/10/20/40并发）：万邦测试号最高稳定并发区间为 3~5（5并发首轮成功率 91.7%，7.0条/分；8~10并发首轮跌至 50%~58%；20+/50并发直接断链雪崩）
	defaultJdCollectConcurrency = 5
	maxJdCollectConcurrency     = 6
)

// 可在单元测试中缩短以加速 10 次重试路径验证，生产默认 900ms 递增退避。
var (
	jdCollectRetryBaseDelay      = 900 * time.Millisecond
	jdCollectRateLimitExtraDelay = 1500 * time.Millisecond
	jdCollectRetryMaxDelay       = 8 * time.Second
)

var jdVerifyImageClient = &http.Client{
	Timeout: 12 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        256,
		MaxIdleConnsPerHost: 64,
		IdleConnTimeout:     90 * time.Second,
	},
}

func isJdVerifyDomain(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return h == "360buyimg.com" || strings.HasSuffix(h, ".360buyimg.com") || h == "jd.com" || strings.HasSuffix(h, ".jd.com")
}

// ensureStrict800JdImages 将采集到的商品主图/SKU图规范化为高清 800×800，自动剔除小图标脏图并对非 800×800 有效图做等比白底重采样落盘。
func (s *Server) ensureStrict800JdImages(ctx context.Context, skuPoolID int64, rawURLs []string, skipRemoteVerify bool) []string {
	normalized := store.NormalizeJdImageList(rawURLs, store.NormalizeJdImage800)
	if len(normalized) == 0 || skipRemoteVerify {
		return normalized
	}

	results := make([]string, len(normalized))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for idx, imgURL := range normalized {
		idx := idx
		imgURL := imgURL
		if strings.HasPrefix(imgURL, "/api/") || strings.HasPrefix(imgURL, "data:") || strings.HasPrefix(imgURL, "blob:") {
			results[idx] = imgURL
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = imgURL
				return
			}
			results[idx] = s.verifyOrNormalizeSingle800(ctx, skuPoolID, imgURL)
		}()
	}
	wg.Wait()

	out := make([]string, 0, len(results))
	seen := make(map[string]bool, len(results))
	for _, r := range results {
		if r == "" || seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}
	return out
}

func (s *Server) verifyOrNormalizeSingle800(ctx context.Context, skuPoolID int64, imgURL string) string {
	if sErr := ValidateSafeExternalEndpoint(imgURL, false); sErr != nil {
		return imgURL
	}
	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, imgURL, nil)
	if err != nil {
		return imgURL
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/webp,image/png,image/jpeg,image/*,*/*;q=0.8")
	if isJdVerifyDomain(imgURL) {
		req.Header.Set("Referer", "https://www.jd.com/")
	}

	resp, err := jdVerifyImageClient.Do(req)
	if err != nil || resp == nil {
		return imgURL
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return imgURL
	}
	body, rErr := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if rErr != nil || len(body) < 1024 {
		return imgURL
	}

	cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(body))
	if cfgErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return imgURL
	}
	// 小于 200px 多为角标或追踪像素脏图，直接剔除
	if cfg.Width < jdStrictImageMinSide || cfg.Height < jdStrictImageMinSide {
		return ""
	}
	// 原生已是 800×800 高清图时直接复用 CDN URL，不重复落盘
	if cfg.Width == jdStrictImageTargetSize && cfg.Height == jdStrictImageTargetSize {
		return imgURL
	}

	// 非 800×800（如非 1:1 比例图或尺寸偏差图）：使用 CatmullRom 高质量重采样居中铺于 800×800 纯白画布落盘
	if skuPoolID <= 0 || s == nil || s.store == nil {
		return imgURL
	}
	srcImg, _, decErr := image.Decode(bytes.NewReader(body))
	if decErr != nil || srcImg == nil {
		return imgURL
	}
	bounds := srcImg.Bounds()
	sw, sh := bounds.Dx(), bounds.Dy()
	if sw <= 0 || sh <= 0 {
		return imgURL
	}

	canvas := image.NewRGBA(image.Rect(0, 0, jdStrictImageTargetSize, jdStrictImageTargetSize))
	imagedraw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, imagedraw.Src)

	scale := math.Min(float64(jdStrictImageTargetSize)/float64(sw), float64(jdStrictImageTargetSize)/float64(sh))
	dw := int(math.Round(float64(sw) * scale))
	dh := int(math.Round(float64(sh) * scale))
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	dx := (jdStrictImageTargetSize - dw) / 2
	dy := (jdStrictImageTargetSize - dh) / 2
	dstRect := image.Rect(dx, dy, dx+dw, dy+dh)
	xdraw.CatmullRom.Scale(canvas, dstRect, srcImg, bounds, xdraw.Over, nil)

	sum := sha1.Sum([]byte(imgURL))
	filename := "hd800_" + hex.EncodeToString(sum[:])[:10] + ".jpg"
	skuDir := filepath.Join(s.store.DataDir(), "jd_sku_pool", fmt.Sprintf("%d", skuPoolID))
	if mkErr := os.MkdirAll(skuDir, 0o755); mkErr != nil {
		return imgURL
	}
	var outBuf bytes.Buffer
	if encErr := jpeg.Encode(&outBuf, canvas, &jpeg.Options{Quality: 95}); encErr != nil {
		return imgURL
	}
	if wErr := os.WriteFile(filepath.Join(skuDir, filename), outBuf.Bytes(), 0o644); wErr != nil {
		return imgURL
	}
	return fmt.Sprintf("/api/jd/graphic/sku-files/%d/%s", skuPoolID, filename)
}

type jdCollectJobFailure struct {
	ID    int64  `json:"id"`
	SkuID string `json:"skuId"`
	Error string `json:"error"`
}

type jdCollectJobStatus struct {
	JobID            string                `json:"jobId"`
	Running          bool                  `json:"running"`
	ScopeLabel       string                `json:"scopeLabel"`
	Concurrency      int                   `json:"concurrency"`
	MaxAttempts      int                   `json:"maxAttempts"`
	Total            int                   `json:"total"`
	Done             int                   `json:"done"`
	Succeeded        int                   `json:"succeeded"`
	Failed           int                   `json:"failed"`
	FirstPass        int                   `json:"firstPass"`
	RetriedPass      int                   `json:"retriedPass"`
	TotalRetries     int                   `json:"totalRetries"`
	RateLimitedCount int                   `json:"rateLimitedCount"`
	ElapsedMs        int64                 `json:"elapsedMs"`
	ThroughputPerMin float64               `json:"throughputPerMin"`
	CurrentSkus      []string              `json:"currentSkus"`
	StartedAt        int64                 `json:"startedAt"`
	FinishedAt       int64                 `json:"finishedAt"`
	StopReason       string                `json:"stopReason"`
	Failures         []jdCollectJobFailure `json:"failures"`
}

type jdCollectJobStartReq struct {
	IDs                 []int64 `json:"ids"`
	AssignDate          string  `json:"assignDate"`
	StartDate           string  `json:"startDate"`
	EndDate             string  `json:"endDate"`
	NodeKey             string  `json:"nodeKey"`
	CatL1               string  `json:"catL1"`
	CatL3               string  `json:"catL3"`
	SkillCluster        string  `json:"skillCluster"`
	PresetScope         string  `json:"presetScope"`
	Keyword             string  `json:"keyword"`
	OnlyPending         *bool   `json:"onlyPending"`
	ForceRefresh        bool    `json:"forceRefresh"`
	Concurrency         int     `json:"concurrency"`
	MaxAttempts         int     `json:"maxAttempts"`
	Limit               int     `json:"limit"`
	PerCategoryTarget   int     `json:"perCategoryTarget"`
	MinCategoryPoolSize int     `json:"minCategoryPoolSize"`
}

type jdCollectJobState struct {
	mu               sync.Mutex
	status           jdCollectJobStatus
	cancel           context.CancelFunc
	activeSkus       map[string]bool
	totalRetries     atomic.Int64
	rateLimitedCount atomic.Int64
}

var (
	jdCollectStatesMu sync.Mutex
	jdCollectStates   = make(map[*Server]*jdCollectJobState)
)

func (s *Server) getJdCollectJobState() *jdCollectJobState {
	jdCollectStatesMu.Lock()
	defer jdCollectStatesMu.Unlock()
	st, ok := jdCollectStates[s]
	if !ok {
		st = &jdCollectJobState{
			activeSkus: make(map[string]bool),
			status: jdCollectJobStatus{
				CurrentSkus: make([]string, 0),
				Failures:    make([]jdCollectJobFailure, 0),
			},
		}
		jdCollectStates[s] = st
	}
	return st
}

func computeJdCollectMetrics(cp *jdCollectJobStatus, totalRetries, rateLimited int) {
	cp.TotalRetries = totalRetries
	cp.RateLimitedCount = rateLimited
	if cp.StartedAt > 0 {
		endAt := cp.FinishedAt
		if endAt <= 0 {
			endAt = time.Now().UnixMilli()
		}
		elapsed := endAt - cp.StartedAt
		if elapsed < 1 {
			elapsed = 1
		}
		cp.ElapsedMs = elapsed
		cp.ThroughputPerMin = math.Round(float64(cp.Succeeded)*60000.0/float64(elapsed)*10) / 10
	}
}

func (st *jdCollectJobState) snapshot() jdCollectJobStatus {
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := st.status
	cp.CurrentSkus = make([]string, 0, len(st.activeSkus))
	for sku := range st.activeSkus {
		cp.CurrentSkus = append(cp.CurrentSkus, sku)
	}
	cp.Failures = append([]jdCollectJobFailure(nil), st.status.Failures...)
	computeJdCollectMetrics(&cp, int(st.totalRetries.Load()), int(st.rateLimitedCount.Load()))
	return cp
}

func isWanbangQuotaStopError(msg string) bool {
	return strings.Contains(msg, "4016") || strings.Contains(msg, "余额") || strings.Contains(msg, "配额不足")
}

func isWanbangHardAuthError(status int, msg string) bool {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return true
	}
	return isWanbangQuotaStopError(msg) ||
		strings.Contains(msg, "未登录账号") ||
		strings.Contains(msg, "凭证") ||
		strings.Contains(msg, "权限异常") ||
		strings.Contains(msg, "未开通") ||
		strings.Contains(msg, "已停用")
}

func isWanbangRateLimitError(status int, msg string) bool {
	if status == http.StatusTooManyRequests {
		return true
	}
	return strings.Contains(msg, "4008") || strings.Contains(msg, "4013") || strings.Contains(msg, "频控") || strings.Contains(msg, "受限") || strings.Contains(msg, "频繁")
}

func jdEffectiveCatL3(it model.JdSkuPoolItem) string {
	if v := strings.TrimSpace(it.CatL3); v != "" {
		return v
	}
	return strings.TrimSpace(it.CatL2)
}

func resolveJdSkillClusterLabelForKey(key string) string {
	switch strings.TrimSpace(key) {
	case "footwear":
		return "运动户外鞋靴"
	case "apparel":
		return "运动户外服饰穿搭"
	case "camping_outdoor":
		return "露营照明与户外装备"
	case "wearable_bags_guards":
		return "穿戴配饰·包袋·护具"
	case "sports_fitness_gear":
		return "球类与健身瑜伽器材"
	case "cycling_hardware":
		return "骑行整车与车品配件"
	default:
		return strings.TrimSpace(key)
	}
}

// buildPreset100PlusAndShoesTargets 选出「全部 >=100 条三级类目 + 全量鞋靴同族类目」的待采 SKU，
// 并按「首波每类目先采10条打样 → 100+主力全量 → <100同族鞋靴收口」三段编排优先级队列。
func buildPreset100PlusAndShoesTargets(allPool []model.JdSkuPoolItem) []model.JdSkuPoolItem {
	l3Total := make(map[string]int)
	pendingByL3 := make(map[string][]model.JdSkuPoolItem)
	isFootwearL3 := make(map[string]bool)

	for _, it := range allPool {
		if it.CollectStatus == "failed" {
			continue
		}
		effL3 := jdEffectiveCatL3(it)
		l3Total[effL3]++
		if it.SkillCluster == "footwear" {
			isFootwearL3[effL3] = true
		}
		if it.CollectStatus != "success" && it.CollectStatus != "manual" {
			pendingByL3[effL3] = append(pendingByL3[effL3], it)
		}
	}

	selectedL3s := make([]string, 0, len(pendingByL3))
	for effL3, items := range pendingByL3 {
		if len(items) == 0 {
			continue
		}
		if l3Total[effL3] >= 100 || isFootwearL3[effL3] {
			sort.Slice(items, func(i, j int) bool {
				return items[i].ID < items[j].ID
			})
			pendingByL3[effL3] = items
			selectedL3s = append(selectedL3s, effL3)
		}
	}

	sort.Slice(selectedL3s, func(i, j int) bool {
		ci, cj := l3Total[selectedL3s[i]], l3Total[selectedL3s[j]]
		if ci != cj {
			return ci > cj
		}
		return selectedL3s[i] < selectedL3s[j]
	})

	const samplePerL3 = 10
	out := make([]model.JdSkuPoolItem, 0)
	taken := make(map[string]int, len(selectedL3s))

	// 第一波：每个入选类目先采前 10 条，确保快速产出全技能簇打样锚点图
	for _, effL3 := range selectedL3s {
		items := pendingByL3[effL3]
		n := len(items)
		if n > samplePerL3 {
			n = samplePerL3
		}
		out = append(out, items[:n]...)
		taken[effL3] = n
	}

	// 第二波：所有 >=100 主力类目剩余待采 SKU
	for _, effL3 := range selectedL3s {
		if l3Total[effL3] < 100 {
			continue
		}
		items := pendingByL3[effL3]
		start := taken[effL3]
		if start < len(items) {
			out = append(out, items[start:]...)
			taken[effL3] = len(items)
		}
	}

	// 第三波：其余 <100 同族鞋靴类目剩余待采 SKU
	for _, effL3 := range selectedL3s {
		if l3Total[effL3] >= 100 || !isFootwearL3[effL3] {
			continue
		}
		items := pendingByL3[effL3]
		start := taken[effL3]
		if start < len(items) {
			out = append(out, items[start:]...)
			taken[effL3] = len(items)
		}
	}
	return out
}

func buildJdCollectScopeLabel(req jdCollectJobStartReq) string {
	preset := strings.TrimSpace(req.PresetScope)
	if preset == "head_100_with_images" {
		return "头部大类目各满100条有图"
	}
	if preset == "100plus_and_shoes" {
		return "100+主力类目与全量鞋靴"
	}
	parts := make([]string, 0, 6)
	if len(req.IDs) > 0 {
		parts = append(parts, fmt.Sprintf("已勾选 %d 条", len(req.IDs)))
	}
	if v := strings.TrimSpace(req.SkillCluster); v != "" && v != "ALL" {
		parts = append(parts, "技能簇:"+resolveJdSkillClusterLabelForKey(v))
	}
	if v := strings.TrimSpace(req.CatL3); v != "" && v != "ALL" {
		parts = append(parts, "类目:"+v)
	} else if v := strings.TrimSpace(req.CatL1); v != "" && v != "ALL" {
		parts = append(parts, "类目:"+v)
	}
	sd, ed := strings.TrimSpace(req.StartDate), strings.TrimSpace(req.EndDate)
	if sd != "" || ed != "" {
		if sd != "" && ed != "" {
			parts = append(parts, "日期:"+sd+"~"+ed)
		} else if sd != "" {
			parts = append(parts, "起始:"+sd)
		} else {
			parts = append(parts, "截止:"+ed)
		}
	} else if v := strings.TrimSpace(req.AssignDate); v != "" && v != "ALL" {
		parts = append(parts, "日期:"+v)
	} else if v := strings.TrimSpace(req.NodeKey); v != "" && v != "ALL" {
		parts = append(parts, "节点:"+v)
	}
	if v := strings.TrimSpace(req.Keyword); v != "" {
		parts = append(parts, "关键词:"+v)
	}
	if req.PerCategoryTarget > 0 {
		parts = append(parts, fmt.Sprintf("每类满%d有图", req.PerCategoryTarget))
	}
	if len(parts) == 0 {
		return "全池待采 SKU"
	}
	return strings.Join(parts, " · ")
}

type jdCollectBucket struct {
	catL3      string
	needed     int
	candidates []model.JdSkuPoolItem
	nextIdx    int
	inFlight   int
	succeeded  int
	unfillable int
}

type jdCollectCoordinator struct {
	mu              sync.Mutex
	cond            *sync.Cond
	buckets         []*jdCollectBucket
	cursor          int
	replenishOnFail bool
}

func newJdCollectCoordinator(buckets []*jdCollectBucket, replenishOnFail bool) *jdCollectCoordinator {
	c := &jdCollectCoordinator{
		buckets:         buckets,
		replenishOnFail: replenishOnFail,
	}
	c.cond = sync.NewCond(&c.mu)
	return c
}

func (c *jdCollectCoordinator) acquire(ctx context.Context, st *jdCollectJobState) (model.JdSkuPoolItem, int, bool) {
	nBuckets := len(c.buckets)
	if nBuckets == 0 {
		return model.JdSkuPoolItem{}, -1, false
	}
	for {
		c.mu.Lock()
		if ctx.Err() != nil {
			c.mu.Unlock()
			return model.JdSkuPoolItem{}, -1, false
		}
		allDone := true
		shortageSettled := 0
		for step := 0; step < nBuckets; step++ {
			idx := (c.cursor + step) % nBuckets
			b := c.buckets[idx]
			remNeeded := b.needed - (b.succeeded + b.unfillable + b.inFlight)
			if remNeeded <= 0 {
				if b.succeeded+b.unfillable < b.needed {
					allDone = false
				}
				continue
			}
			if b.nextIdx < len(b.candidates) {
				item := b.candidates[b.nextIdx]
				b.nextIdx++
				b.inFlight++
				c.cursor = (idx + 1) % nBuckets
				c.mu.Unlock()
				return item, idx, true
			}
			b.unfillable += remNeeded
			shortageSettled += remNeeded
		}
		if shortageSettled > 0 {
			c.mu.Unlock()
			st.mu.Lock()
			st.status.Done += shortageSettled
			st.mu.Unlock()
			continue
		}
		if allDone {
			c.mu.Unlock()
			return model.JdSkuPoolItem{}, -1, false
		}
		c.cond.Wait()
		c.mu.Unlock()
	}
}

func (c *jdCollectCoordinator) complete(bucketIdx int, succeeded bool) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.buckets[bucketIdx]
	if b.inFlight > 0 {
		b.inFlight--
	}
	advanceDone := 0
	if succeeded {
		b.succeeded++
		advanceDone = 1
	} else if !c.replenishOnFail {
		b.unfillable++
		advanceDone = 1
	} else {
		avail := (len(b.candidates) - b.nextIdx) + b.inFlight
		rem := b.needed - (b.succeeded + b.unfillable)
		if avail < rem {
			b.unfillable++
			advanceDone = 1
		}
	}
	c.cond.Broadcast()
	return advanceDone
}

// buildPerCategoryQuotaBuckets 为每个满足门槛的三级类目计算还需采满多少条有图商品，
// 并保留全部待采候选池，用于采集失败或无图时自动顺延替补。
func buildPerCategoryQuotaBuckets(pool []model.JdSkuPoolItem, perCategoryTarget, minCategoryPoolSize int) ([]*jdCollectBucket, int) {
	l3Total := make(map[string]int)
	l3HasImg := make(map[string]int)
	l3Pending := make(map[string][]model.JdSkuPoolItem)

	for _, it := range pool {
		if it.CollectStatus == "failed" {
			continue
		}
		effL3 := jdEffectiveCatL3(it)
		l3Total[effL3]++
		if it.CollectStatus == "success" || it.CollectStatus == "manual" {
			if hasValidJdSkuImages(it) {
				l3HasImg[effL3]++
			}
		} else {
			l3Pending[effL3] = append(l3Pending[effL3], it)
		}
	}

	keys := make([]string, 0, len(l3Total))
	for effL3, tot := range l3Total {
		if minCategoryPoolSize > 0 && tot < minCategoryPoolSize {
			continue
		}
		if perCategoryTarget-l3HasImg[effL3] <= 0 {
			continue
		}
		if len(l3Pending[effL3]) == 0 {
			continue
		}
		keys = append(keys, effL3)
	}
	sort.Slice(keys, func(i, j int) bool {
		if l3Total[keys[i]] != l3Total[keys[j]] {
			return l3Total[keys[i]] > l3Total[keys[j]]
		}
		return keys[i] < keys[j]
	})

	buckets := make([]*jdCollectBucket, 0, len(keys))
	totalSlots := 0
	for _, effL3 := range keys {
		cands := l3Pending[effL3]
		sort.Slice(cands, func(i, j int) bool {
			return cands[i].ID < cands[j].ID
		})
		need := perCategoryTarget - l3HasImg[effL3]
		if need > len(cands) {
			need = len(cands)
		}
		if need <= 0 {
			continue
		}
		buckets = append(buckets, &jdCollectBucket{
			catL3:      effL3,
			needed:     need,
			candidates: cands,
		})
		totalSlots += need
	}
	return buckets, totalSlots
}

func (s *Server) handleGetJdCollectJob(w http.ResponseWriter, r *http.Request) {
	writeOK(w, s.getJdCollectJobState().snapshot())
}

func (s *Server) handleStopJdCollectJob(w http.ResponseWriter, r *http.Request) {
	st := s.getJdCollectJobState()
	st.mu.Lock()
	if st.status.Running && st.cancel != nil {
		if st.status.StopReason == "" {
			st.status.StopReason = "操作员手动停止批量采集"
		}
		st.cancel()
	}
	st.mu.Unlock()
	writeOK(w, st.snapshot())
}

func (s *Server) handleStartJdCollectJob(w http.ResponseWriter, r *http.Request) {
	var req jdCollectJobStartReq
	_ = decodeJSON(r, &req)
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	snap, code, errMsg := s.StartJdCollectJobInternal(req, r, uid, orgID, orgName, actorName, isSupplier)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	writeOK(w, snap)
}

// StartJdCollectJobInternal 启动服务端后台并发采集任务（同时供 HTTP 接口与服务启动自动采集调用）。
func (s *Server) StartJdCollectJobInternal(
	req jdCollectJobStartReq,
	r *http.Request,
	uid int64,
	orgID int64,
	orgName string,
	actorName string,
	isSupplier bool,
) (jdCollectJobStatus, int, string) {
	onlyPending := true
	if req.OnlyPending != nil {
		onlyPending = *req.OnlyPending
	}
	concurrency := req.Concurrency
	if concurrency <= 0 {
		concurrency = defaultJdCollectConcurrency
	}
	if concurrency > maxJdCollectConcurrency {
		concurrency = maxJdCollectConcurrency
	}
	maxAttempts := req.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultJdCollectMaxAttempts
	}
	if maxAttempts > defaultJdCollectMaxAttempts {
		maxAttempts = defaultJdCollectMaxAttempts
	}

	wbKey, wbSecret, _ := s.resolveJdWanbangCredentials(r)
	if wbKey == "" || wbSecret == "" {
		return jdCollectJobStatus{}, http.StatusBadRequest, "未配置万邦 API Key 和 Secret，无法启动批量采集"
	}

	preset := strings.TrimSpace(req.PresetScope)
	perCatTarget := req.PerCategoryTarget
	minPoolSize := req.MinCategoryPoolSize
	if preset == "head_100_with_images" {
		if perCatTarget <= 0 {
			perCatTarget = 100
		}
		if minPoolSize <= 0 {
			minPoolSize = 250
		}
		req.PerCategoryTarget = perCatTarget
		req.MinCategoryPoolSize = minPoolSize
	}

	var (
		buckets         []*jdCollectBucket
		totalSlots      int
		replenishOnFail bool
	)
	switch {
	case preset == "head_100_with_images":
		allPool, lErr := s.store.ListJdSkuPoolRange(orgID, "", "", "", "", "", "", "", "", "", "", 0)
		if lErr != nil {
			return jdCollectJobStatus{}, http.StatusInternalServerError, "查询头部大类目 SKU 列表失败"
		}
		buckets, totalSlots = buildPerCategoryQuotaBuckets(allPool, perCatTarget, minPoolSize)
		replenishOnFail = true
	case preset == "100plus_and_shoes":
		allPool, lErr := s.store.ListJdSkuPoolRange(orgID, "", "", "", "", "", "", "", "", "", "", 0)
		if lErr != nil {
			return jdCollectJobStatus{}, http.StatusInternalServerError, "查询预设范围 SKU 列表失败"
		}
		targets := buildPreset100PlusAndShoesTargets(allPool)
		if req.Limit > 0 && len(targets) > req.Limit {
			targets = targets[:req.Limit]
		}
		if len(targets) > 0 {
			buckets = []*jdCollectBucket{{catL3: "_preset", needed: len(targets), candidates: targets}}
			totalSlots = len(targets)
		}
	case len(req.IDs) > 0:
		seenID := make(map[int64]bool, len(req.IDs))
		var targets []model.JdSkuPoolItem
		for _, id := range req.IDs {
			if id <= 0 || seenID[id] {
				continue
			}
			seenID[id] = true
			item, gErr := s.store.GetJdSkuPoolItem(id)
			if gErr != nil || item == nil {
				continue
			}
			if isSupplier && item.OrgID != orgID {
				continue
			}
			if onlyPending && !req.ForceRefresh && (item.CollectStatus == "success" || item.CollectStatus == "manual" || item.CollectStatus == "failed") {
				continue
			}
			targets = append(targets, *item)
		}
		if len(targets) > 0 {
			buckets = []*jdCollectBucket{{catL3: "_ids", needed: len(targets), candidates: targets}}
			totalSlots = len(targets)
		}
	case perCatTarget > 0:
		list, lErr := s.store.ListJdSkuPoolFiltered(
			orgID,
			strings.TrimSpace(req.AssignDate),
			strings.TrimSpace(req.StartDate),
			strings.TrimSpace(req.EndDate),
			strings.TrimSpace(req.NodeKey),
			strings.TrimSpace(req.CatL1),
			"",
			strings.TrimSpace(req.CatL3),
			strings.TrimSpace(req.SkillCluster),
			"",
			"",
			strings.TrimSpace(req.Keyword),
			0,
		)
		if lErr != nil {
			return jdCollectJobStatus{}, http.StatusInternalServerError, "查询定量采集 SKU 列表失败"
		}
		buckets, totalSlots = buildPerCategoryQuotaBuckets(list, perCatTarget, minPoolSize)
		replenishOnFail = true
	default:
		progressFilter := ""
		if onlyPending && !req.ForceRefresh {
			progressFilter = "pending_collect"
		}
		list, lErr := s.store.ListJdSkuPoolFiltered(
			orgID,
			strings.TrimSpace(req.AssignDate),
			strings.TrimSpace(req.StartDate),
			strings.TrimSpace(req.EndDate),
			strings.TrimSpace(req.NodeKey),
			strings.TrimSpace(req.CatL1),
			"",
			strings.TrimSpace(req.CatL3),
			strings.TrimSpace(req.SkillCluster),
			"",
			progressFilter,
			strings.TrimSpace(req.Keyword),
			req.Limit,
		)
		if lErr != nil {
			return jdCollectJobStatus{}, http.StatusInternalServerError, "查询待采集 SKU 列表失败"
		}
		if len(list) > 0 {
			buckets = []*jdCollectBucket{{catL3: "_filtered", needed: len(list), candidates: list}}
			totalSlots = len(list)
		}
	}

	if totalSlots == 0 || len(buckets) == 0 {
		return jdCollectJobStatus{}, http.StatusBadRequest, "当前筛选范围内没有需要采集的待采 SKU"
	}
	if concurrency > totalSlots {
		concurrency = totalSlots
	}

	st := s.getJdCollectJobState()
	st.mu.Lock()
	if st.status.Running {
		snap := st.status
		st.mu.Unlock()
		return jdCollectJobStatus{}, http.StatusConflict, fmt.Sprintf("已有批量采集任务正在运行（%s：%d/%d），请等待完成或先停止", snap.ScopeLabel, snap.Done, snap.Total)
	}
	ctx, cancel := context.WithCancel(context.Background())
	jobID := fmt.Sprintf("jdcol-%d", time.Now().UnixMilli())
	st.cancel = cancel
	st.activeSkus = make(map[string]bool)
	st.totalRetries.Store(0)
	st.rateLimitedCount.Store(0)
	st.status = jdCollectJobStatus{
		JobID:       jobID,
		Running:     true,
		ScopeLabel:  buildJdCollectScopeLabel(req),
		Concurrency: concurrency,
		MaxAttempts: maxAttempts,
		Total:       totalSlots,
		Done:        0,
		Succeeded:   0,
		Failed:      0,
		CurrentSkus: make([]string, 0),
		StartedAt:   time.Now().UnixMilli(),
		FinishedAt:  0,
		StopReason:  "",
		Failures:    make([]jdCollectJobFailure, 0),
	}
	st.mu.Unlock()

	var authHeader, cookieHeader string
	if r != nil {
		authHeader = strings.TrimSpace(r.Header.Get("Authorization"))
		cookieHeader = strings.TrimSpace(r.Header.Get("Cookie"))
	}
	if authHeader == "" && cookieHeader == "" && s.store != nil && strings.TrimSpace(s.jwtSecret) != "" {
		if users, uErr := s.store.ListUsers(); uErr == nil {
			for _, u := range users {
				if u.Status == 1 && u.Role == "admin" {
					if tok, tErr := auth.SignTokenWithVer(s.jwtSecret, u.ID, u.Username, u.Role, u.BizLine, u.TokenVersion); tErr == nil {
						authHeader = "Bearer " + tok
						if uid == 0 {
							uid = u.ID
						}
					}
					break
				}
			}
		}
	}
	s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "启动后台批量采集", st.status.ScopeLabel, fmt.Sprintf("共 %d 条 · 并发=%d · 失败最多采集=%d次", totalSlots, concurrency, maxAttempts))

	coord := newJdCollectCoordinator(buckets, replenishOnFail)
	go s.runJdCollectJob(ctx, cancel, st, coord, req.ForceRefresh, concurrency, maxAttempts, wbKey, wbSecret, authHeader, cookieHeader, uid, orgID, orgName, actorName)

	return st.snapshot(), http.StatusOK, ""
}

// MaybeAutoStartJdCollectJob 在服务启动时根据环境变量 JD_AUTO_COLLECT_PRESET 自动触发合规预设范围的后台采集。
func (s *Server) MaybeAutoStartJdCollectJob(ctx context.Context) {
	preset := strings.TrimSpace(os.Getenv("JD_AUTO_COLLECT_PRESET"))
	if preset == "" {
		return
	}
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
		if ctx.Err() != nil {
			return
		}
		req := jdCollectJobStartReq{
			PresetScope: preset,
			Concurrency: defaultJdCollectConcurrency,
			MaxAttempts: defaultJdCollectMaxAttempts,
		}
		snap, code, errMsg := s.StartJdCollectJobInternal(req, nil, 0, 0, "系统", "系统自动采集", false)
		if code != http.StatusOK {
			log.Printf("自动启动京东图文后台采集未触发（preset=%s, code=%d）: %s", preset, code, errMsg)
			return
		}
		log.Printf("已自动启动京东图文后台批量采集（jobId=%s, scope=%s, total=%d, concurrency=%d, maxAttempts=%d）",
			snap.JobID, snap.ScopeLabel, snap.Total, snap.Concurrency, snap.MaxAttempts)
	}()
}

func (s *Server) runJdCollectJob(
	ctx context.Context,
	cancel context.CancelFunc,
	st *jdCollectJobState,
	coord *jdCollectCoordinator,
	forceRefresh bool,
	concurrency int,
	maxAttempts int,
	wbKey string,
	wbSecret string,
	authHeader string,
	cookieHeader string,
	uid int64,
	orgID int64,
	orgName string,
	actorName string,
) {
	defer cancel()
	stopAfter := context.AfterFunc(ctx, func() {
		coord.mu.Lock()
		coord.cond.Broadcast()
		coord.mu.Unlock()
	})
	defer stopAfter()

	// 构造脱离原始 HTTP 生命周期但携带万邦凭据的内部请求对象
	synthReq := httptest.NewRequest(http.MethodPost, "/api/jd/graphic/skus/collect-job", nil)
	synthReq.Header.Set("x-wanbang-key", wbKey)
	synthReq.Header.Set("x-wanbang-secret", wbSecret)
	if authHeader != "" {
		synthReq.Header.Set("Authorization", authHeader)
	}
	if cookieHeader != "" {
		synthReq.Header.Set("Cookie", cookieHeader)
	}

	var wg sync.WaitGroup

	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func(workerIdx int) {
			defer wg.Done()
			// 小步错峰启动，控制在 2s 内铺满并发
			if workerIdx > 0 {
				stagger := time.Duration(workerIdx) * 40 * time.Millisecond
				if stagger > 2*time.Second {
					stagger = 2 * time.Second
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(stagger):
				}
			}
			for {
				target, bucketIdx, ok := coord.acquire(ctx, st)
				if !ok {
					return
				}

				st.mu.Lock()
				st.activeSkus[target.SkuID] = true
				st.mu.Unlock()

				var (
					cErr         error
					status       int
					usedAttempts int
				)
				for attempt := 1; attempt <= maxAttempts; attempt++ {
					if ctx.Err() != nil {
						if cErr == nil {
							cErr = ctx.Err()
						}
						break
					}
					usedAttempts = attempt
					itemCopy := target
					useForce := forceRefresh || attempt > 1
					_, status, cErr = s.collectOneJdSkuWithPolicy(ctx, synthReq, &itemCopy, useForce, false)
					if cErr == nil {
						break
					}
					errMsg := cErr.Error()
					rateLimited := isWanbangRateLimitError(status, errMsg)
					if rateLimited {
						st.rateLimitedCount.Add(1)
					}
					if ctx.Err() != nil || isWanbangHardAuthError(status, errMsg) {
						if isWanbangQuotaStopError(errMsg) {
							st.mu.Lock()
							st.status.StopReason = "万邦接口余额或配额不足，任务已自动中止"
							st.mu.Unlock()
							cancel()
						} else if isWanbangHardAuthError(status, errMsg) {
							st.mu.Lock()
							st.status.StopReason = "万邦接口凭证或权限异常，任务已自动中止"
							st.mu.Unlock()
							cancel()
						}
						break
					}
					if attempt >= maxAttempts {
						break
					}
					st.totalRetries.Add(1)
					backoff := time.Duration(attempt) * jdCollectRetryBaseDelay
					if rateLimited {
						backoff += jdCollectRateLimitExtraDelay
					}
					if backoff > jdCollectRetryMaxDelay {
						backoff = jdCollectRetryMaxDelay
					}
					jitter := time.Duration((workerIdx*73+attempt*137)%450) * time.Millisecond
					if jdCollectRetryMaxDelay < 500*time.Millisecond {
						jitter = 0
					}
					select {
					case <-ctx.Done():
						cErr = ctx.Err()
					case <-time.After(backoff + jitter):
					}
					if ctx.Err() != nil {
						break
					}
				}

				abortedByJobStop := cErr != nil && ctx.Err() != nil && (errors.Is(cErr, context.Canceled) || strings.Contains(cErr.Error(), "采集已取消") || isWanbangHardAuthError(status, cErr.Error()))
				if abortedByJobStop {
					// 任务被人工停止或因全局凭证/配额熔断中止时保持原 pending 状态，不将无辜商品误标为 failed
					_ = coord.complete(bucketIdx, false)
					st.mu.Lock()
					delete(st.activeSkus, target.SkuID)
					st.mu.Unlock()
					return
				}
				advanceDone := coord.complete(bucketIdx, cErr == nil)
				st.mu.Lock()
				delete(st.activeSkus, target.SkuID)
				st.status.Done += advanceDone
				if cErr == nil {
					st.status.Succeeded++
					if usedAttempts <= 1 {
						st.status.FirstPass++
					} else {
						st.status.RetriedPass++
					}
				} else {
					st.status.Failed++
					errMsg := cErr.Error()
					if usedAttempts > 1 {
						errMsg = fmt.Sprintf("%s（已采集 %d 次仍失败）", errMsg, usedAttempts)
					}
					s.markJdSkuCollectFailed(&target, errMsg)
					if len(st.status.Failures) < 30 {
						st.status.Failures = append(st.status.Failures, jdCollectJobFailure{
							ID:    target.ID,
							SkuID: target.SkuID,
							Error: errMsg,
						})
					}
				}
				st.mu.Unlock()

				select {
				case <-ctx.Done():
					return
				case <-time.After(120 * time.Millisecond):
				}
			}
		}(w)
	}

	wg.Wait()

	st.mu.Lock()
	st.activeSkus = make(map[string]bool)
	st.status.Running = false
	st.status.FinishedAt = time.Now().UnixMilli()
	if st.status.StopReason == "" && st.status.Done < st.status.Total && ctx.Err() != nil {
		st.status.StopReason = "采集任务已停止"
	}
	computeJdCollectMetrics(&st.status, int(st.totalRetries.Load()), int(st.rateLimitedCount.Load()))
	finalSnap := st.status
	st.mu.Unlock()

	s.store.RecordBizLog(
		"jd_graphic",
		orgID,
		orgName,
		uid,
		actorName,
		"后台批量采集完成",
		finalSnap.ScopeLabel,
		fmt.Sprintf("完成 %d/%d · 成功 %d（一次 %d/重试救活 %d）· 失败 %d · 并发=%d · 吞吐 %.1f/分",
			finalSnap.Done, finalSnap.Total, finalSnap.Succeeded, finalSnap.FirstPass, finalSnap.RetriedPass, finalSnap.Failed, finalSnap.Concurrency, finalSnap.ThroughputPerMin),
	)
}
