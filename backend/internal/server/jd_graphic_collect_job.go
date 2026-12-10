package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "golang.org/x/image/webp"

	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const (
	jdStrictImageMinSide        = 200
	defaultJdCollectMaxAttempts = 10
	// 采用 5 网关池（api-gw, api-1~api-4.onebound.cn）轮询调度 + 并发 5 + 频控 2^n 指数退避；上限保留 50 供升级商业凭证扩流
	defaultJdCollectConcurrency = 5
	maxJdCollectConcurrency     = 50
)

// 可在单元测试中缩短以加速 10 次重试路径验证，生产默认 900ms 递增退避。
var (
	jdCollectRetryBaseDelay      = 900 * time.Millisecond
	jdCollectRateLimitExtraDelay = 1500 * time.Millisecond
	jdCollectRetryMaxDelay       = 8 * time.Second
)

var jdVerifyImageClient = &http.Client{
	Timeout:       8 * time.Second,
	Transport:     jdDefaultImageHTTPTransport,
	CheckRedirect: jdSafeImageCheckRedirect,
}

// jdGlobalImageVerifySem 控制高并发采集时对京东图片 CDN 的全局并发连接数，避免瞬时拥塞。
var jdGlobalImageVerifySem = make(chan struct{}, 64)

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
	sem := make(chan struct{}, 8)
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
			select {
			case jdGlobalImageVerifySem <- struct{}{}:
				defer func() { <-jdGlobalImageVerifySem }()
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

// normalizeCollectedJdSkuImages 单波并发去重校验并落盘商品主图、SKU 图及封面图，消除主图与 SKU 图串行等待瓶颈。
func (s *Server) normalizeCollectedJdSkuImages(ctx context.Context, skuPoolID int64, collected *model.JdSkuPoolItem, skipRemoteVerify bool) {
	if collected == nil {
		return
	}
	mainNorm := store.NormalizeJdImageList(collected.MainImages, store.NormalizeJdImage800)
	skuNorm := store.NormalizeJdImageList(collected.SkuImages, store.NormalizeJdImage800)
	var coverNorm []string
	if len(mainNorm) == 0 && strings.TrimSpace(collected.CoverURL) != "" {
		coverNorm = store.NormalizeJdImageList([]string{collected.CoverURL}, store.NormalizeJdImage800)
	}
	if skipRemoteVerify {
		collected.MainImages = mainNorm
		collected.SkuImages = skuNorm
		if len(mainNorm) > 0 {
			collected.CoverURL = mainNorm[0]
		} else if len(coverNorm) > 0 {
			collected.CoverURL = coverNorm[0]
		}
		return
	}

	uniqueRemote := make([]string, 0, len(mainNorm)+len(skuNorm)+len(coverNorm))
	verifiedMap := make(map[string]string, len(mainNorm)+len(skuNorm)+len(coverNorm))
	collectCandidates := func(urls []string) {
		for _, u := range urls {
			if _, ok := verifiedMap[u]; ok {
				continue
			}
			if strings.HasPrefix(u, "/api/") || strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "blob:") {
				verifiedMap[u] = u
				continue
			}
			verifiedMap[u] = u
			uniqueRemote = append(uniqueRemote, u)
		}
	}
	collectCandidates(mainNorm)
	collectCandidates(skuNorm)
	collectCandidates(coverNorm)

	if len(uniqueRemote) > 0 {
		var mu sync.Mutex
		sem := make(chan struct{}, 10)
		var wg sync.WaitGroup
		for _, rawURL := range uniqueRemote {
			rawURL := rawURL
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					return
				}
				select {
				case jdGlobalImageVerifySem <- struct{}{}:
					defer func() { <-jdGlobalImageVerifySem }()
				case <-ctx.Done():
					return
				}
				resolved := s.verifyOrNormalizeSingle800(ctx, skuPoolID, rawURL)
				mu.Lock()
				verifiedMap[rawURL] = resolved
				mu.Unlock()
			}()
		}
		wg.Wait()
	}

	buildOut := func(src []string) []string {
		if len(src) == 0 {
			return nil
		}
		out := make([]string, 0, len(src))
		seen := make(map[string]bool, len(src))
		for _, u := range src {
			r := verifiedMap[u]
			if r == "" || seen[r] {
				continue
			}
			seen[r] = true
			out = append(out, r)
		}
		return out
	}

	collected.MainImages = buildOut(mainNorm)
	collected.SkuImages = buildOut(skuNorm)
	if len(collected.MainImages) > 0 {
		collected.CoverURL = collected.MainImages[0]
	} else if checked := buildOut(coverNorm); len(checked) > 0 {
		collected.CoverURL = checked[0]
	} else {
		collected.CoverURL = ""
	}
}

// verifyOrNormalizeSingle800 仅在内存中探测远端图片像素与格式，过滤极小角标脏图，不落盘写入本地磁盘，直接保留京东 CDN 链接。
func (s *Server) verifyOrNormalizeSingle800(ctx context.Context, _ int64, imgURL string) string {
	if strings.HasPrefix(imgURL, "/api/") || strings.HasPrefix(imgURL, "data:") || strings.HasPrefix(imgURL, "blob:") {
		return imgURL
	}
	if sErr := ValidateSafeExternalEndpoint(imgURL, false); sErr != nil {
		return imgURL
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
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
	return imgURL
}

type jdCollectJobFailure struct {
	ID    int64  `json:"id"`
	SkuID string `json:"skuId"`
	Error string `json:"error"`
}

type jdCollectJobStatus struct {
	JobID            string                `json:"jobId"`
	OrgID            int64                 `json:"orgId,omitempty"`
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
	IDs                      []int64 `json:"ids"`
	AssignDate               string  `json:"assignDate"`
	StartDate                string  `json:"startDate"`
	EndDate                  string  `json:"endDate"`
	NodeKey                  string  `json:"nodeKey"`
	CatL1                    string  `json:"catL1"`
	CatL2                    string  `json:"catL2"`
	CatL3                    string  `json:"catL3"`
	SkillCluster             string  `json:"skillCluster"`
	PresetScope              string  `json:"presetScope"`
	Keyword                  string  `json:"keyword"`
	OnlyPending              *bool   `json:"onlyPending"`
	ForceRefresh             bool    `json:"forceRefresh"`
	Concurrency              int     `json:"concurrency"`
	MaxAttempts              int     `json:"maxAttempts"`
	Limit                    int     `json:"limit"`
	PerCategoryTarget        int     `json:"perCategoryTarget"`
	MinCategoryPoolSize      int     `json:"minCategoryPoolSize"`
	PruneUncollectedOnFinish bool    `json:"pruneUncollectedOnFinish"`
}

type jdCollectJobState struct {
	mu                   sync.Mutex
	bizType              string
	status               jdCollectJobStatus
	cancel               context.CancelFunc
	activeSkus           map[string]bool
	totalRetries         atomic.Int64
	rateLimitedCount     atomic.Int64
	consecutiveConnDrops atomic.Int32
	cooldownUntilMs      atomic.Int64
	recheckPending       atomic.Bool
}

var (
	jdCollectStatesMu sync.Mutex
	jdCollectStates   = make(map[*Server]map[string]*jdCollectJobState)
)

func (s *Server) getJdCollectJobState() *jdCollectJobState {
	return s.getJdCollectJobStateForBiz("graphic")
}

func (s *Server) getJdCollectJobStateForBiz(bizType string) *jdCollectJobState {
	bizType = store.NormalizeJdSkuBizType(bizType)
	jdCollectStatesMu.Lock()
	defer jdCollectStatesMu.Unlock()
	byBiz, ok := jdCollectStates[s]
	if !ok {
		byBiz = make(map[string]*jdCollectJobState)
		jdCollectStates[s] = byBiz
	}
	st, ok := byBiz[bizType]
	if !ok {
		st = &jdCollectJobState{
			bizType:    bizType,
			activeSkus: make(map[string]bool),
			status: jdCollectJobStatus{
				CurrentSkus: make([]string, 0),
				Failures:    make([]jdCollectJobFailure, 0),
			},
		}
		byBiz[bizType] = st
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

// jdBatchJobOwnedByOrg 判断请求方是否有权查看或操作归属 jobOrgID 的批量任务：
// 平台内部人员（!isSupplier）保留全局视图与管控权限；
// 外部供应商（isSupplier）仅在自身 orgID > 0 且任务归属本机构（jobOrgID == actorOrgID）时允许访问或停止。
func jdBatchJobOwnedByOrg(jobOrgID, actorOrgID int64, isSupplier bool) bool {
	if !isSupplier {
		return true
	}
	return actorOrgID > 0 && jobOrgID == actorOrgID
}

// filterJdCollectJobSnapshotForOrg 按租户归属过滤批量采集任务快照，避免供应商读取他机构 SKU、范围或报错明细。
func filterJdCollectJobSnapshotForOrg(snap jdCollectJobStatus, orgID int64, isSupplier bool) jdCollectJobStatus {
	if !isSupplier || jdBatchJobOwnedByOrg(snap.OrgID, orgID, isSupplier) {
		return snap
	}
	return jdCollectJobStatus{
		CurrentSkus: make([]string, 0),
		Failures:    make([]jdCollectJobFailure, 0),
	}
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
		if it.CollectStatus == "failed" || it.CollectAttempts >= store.MaxJdSkuCollectAttempts {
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
	if preset == "demo_clean_100_and_5" {
		return "Demo精简补采（头部100条·其余5条）"
	}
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
	} else if v := strings.TrimSpace(req.CatL2); v != "" && v != "ALL" {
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
	catL3       string
	wave        int
	needed      int
	candidates  []model.JdSkuPoolItem
	nextIdx     int
	inFlight    int
	succeeded   int
	unfillable  int
	doneCleaned bool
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

		// 波次调度：优先派发 wave == 1 桶（消灭 0 成功与不足 5 条类目），其次再派发其余波次桶
		minAvailWave := 0
		for _, b := range c.buckets {
			remNeeded := b.needed - (b.succeeded + b.unfillable + b.inFlight)
			if remNeeded <= 0 {
				continue
			}
			if b.nextIdx < len(b.candidates) {
				w := b.wave
				if w <= 0 {
					w = 2
				}
				if minAvailWave == 0 || w < minAvailWave {
					minAvailWave = w
				}
			}
		}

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
				w := b.wave
				if w <= 0 {
					w = 2
				}
				if minAvailWave > 0 && w != minAvailWave {
					allDone = false
					continue
				}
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

// drainCompletedCategories 返回已彻底收口、且尚未触发实时清理的真实三级类目名列表。
func (c *jdCollectCoordinator) drainCompletedCategories() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, b := range c.buckets {
		if b.doneCleaned {
			continue
		}
		if b.inFlight == 0 && (b.succeeded+b.unfillable >= b.needed || b.nextIdx >= len(b.candidates)) {
			b.doneCleaned = true
			if !strings.HasPrefix(b.catL3, "_") && strings.TrimSpace(b.catL3) != "" {
				out = append(out, b.catL3)
			}
		}
	}
	return out
}

// buildPerCategoryQuotaBuckets 为每个满足门槛的三级类目计算还需采满多少条有图商品，
// 并保留全部待采候选池，用于采集失败或无图时自动顺延替补。
func buildPerCategoryQuotaBuckets(pool []model.JdSkuPoolItem, perCategoryTarget, minCategoryPoolSize int) ([]*jdCollectBucket, int) {
	l3Total := make(map[string]int)
	l3HasImg := make(map[string]int)
	l3Pending := make(map[string][]model.JdSkuPoolItem)

	for _, it := range pool {
		if it.CollectStatus == "failed" || it.CollectAttempts >= store.MaxJdSkuCollectAttempts {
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
			wave:       1,
			needed:     need,
			candidates: cands,
		})
		totalSlots += need
	}
	return buckets, totalSlots
}

// jdDemoHead100Categories 固定识别 11 个头部大类目（>=250 条级池），确保预清理裁减及服务重启后幂等保持 100 条上限。
var jdDemoHead100Categories = map[string]bool{
	"跑步鞋":     true,
	"冲锋衣裤":    true,
	"运动羽绒服":   true,
	"运动夹克/风衣": true,
	"羽绒服/棉服":  true,
	"户外配饰":    true,
	"运动板鞋":    true,
	"运动长裤":    true,
	"户外照明":    true,
	"其它运动休闲鞋": true,
	"卫衣/套头衫":  true,
}

// buildDemoClean100And5Plan 生成「头部 100 条 · 其余中小类目 5 条」两波采集与缓冲清理方案：
// Wave 1 优先消灭所有当前已采成功 < 5 的三级类目；Wave 2 补齐其余头部大类目至 100 条。
func buildDemoClean100And5Plan(pool []model.JdSkuPoolItem) ([]*jdCollectBucket, int, map[string]int) {
	l3Total := make(map[string]int)
	l3HasImg := make(map[string]int)
	l3Pending := make(map[string][]model.JdSkuPoolItem)

	for _, it := range pool {
		if it.CollectStatus == "failed" || it.CollectAttempts >= store.MaxJdSkuCollectAttempts {
			continue
		}
		effL3 := jdEffectiveCatL3(it)
		if effL3 == "" {
			continue
		}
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
	for effL3 := range l3Total {
		keys = append(keys, effL3)
	}
	// Wave1（l3HasImg == 0 最前 -> 0 < l3HasImg < 5 次之）-> Wave2（头部补100），同类目按体量从高到低
	sort.Slice(keys, func(i, j int) bool {
		ki, kj := keys[i], keys[j]
		rank := func(k string) int {
			h := l3HasImg[k]
			if h == 0 {
				return 0
			}
			if h < 5 {
				return 1
			}
			return 2
		}
		ri, rj := rank(ki), rank(kj)
		if ri != rj {
			return ri < rj
		}
		if l3Total[ki] != l3Total[kj] {
			return l3Total[ki] > l3Total[kj]
		}
		return ki < kj
	})

	pendingBufferByL3 := make(map[string]int, len(keys))
	buckets := make([]*jdCollectBucket, 0)
	totalSlots := 0

	for _, effL3 := range keys {
		target := 5
		if jdDemoHead100Categories[effL3] || l3Total[effL3] >= 250 {
			target = 100
		}
		hasImg := l3HasImg[effL3]
		cands := l3Pending[effL3]
		if hasImg >= target || len(cands) == 0 {
			pendingBufferByL3[effL3] = 0
			continue
		}
		sort.Slice(cands, func(i, j int) bool {
			return cands[i].ID < cands[j].ID
		})
		need := target - hasImg
		if need > len(cands) {
			need = len(cands)
		}
		spare := 15
		if target >= 100 {
			half := need / 2
			if half > 30 {
				spare = half
			} else {
				spare = 30
			}
		}
		bufCap := need + spare
		if bufCap > len(cands) {
			bufCap = len(cands)
		}
		pendingBufferByL3[effL3] = bufCap

		wave := 2
		if hasImg < 5 {
			wave = 1
		}
		buckets = append(buckets, &jdCollectBucket{
			catL3:      effL3,
			wave:       wave,
			needed:     need,
			candidates: append([]model.JdSkuPoolItem(nil), cands[:bufCap]...),
		})
		totalSlots += need
	}
	return buckets, totalSlots, pendingBufferByL3
}

func (s *Server) handleGetJdCollectJob(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	writeOK(w, filterJdCollectJobSnapshotForOrg(s.getJdCollectJobStateForBiz("graphic").snapshot(), orgID, isSupplier))
}

func (s *Server) handleGetJdVideoCollectJob(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	writeOK(w, filterJdCollectJobSnapshotForOrg(s.getJdCollectJobStateForBiz("video").snapshot(), orgID, isSupplier))
}

func (s *Server) handleStopJdCollectJob(w http.ResponseWriter, r *http.Request) {
	s.stopJdCollectJobByBiz(w, r, "graphic")
}

func (s *Server) handleStopJdVideoCollectJob(w http.ResponseWriter, r *http.Request) {
	s.stopJdCollectJobByBiz(w, r, "video")
}

func (s *Server) stopJdCollectJobByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	st := s.getJdCollectJobStateForBiz(bizType)
	st.mu.Lock()
	if st.status.Running {
		if !jdBatchJobOwnedByOrg(st.status.OrgID, orgID, isSupplier) {
			st.mu.Unlock()
			writeErr(w, http.StatusForbidden, "无权停止其他机构的批量采集任务")
			return
		}
		if st.cancel != nil {
			if st.status.StopReason == "" {
				st.status.StopReason = "操作员手动停止批量采集"
			}
			st.cancel()
		}
	}
	st.mu.Unlock()
	writeOK(w, filterJdCollectJobSnapshotForOrg(st.snapshot(), orgID, isSupplier))
}

func (s *Server) handleStartJdCollectJob(w http.ResponseWriter, r *http.Request) {
	s.startJdCollectJobHandlerByBiz(w, r, "graphic")
}

func (s *Server) handleStartJdVideoCollectJob(w http.ResponseWriter, r *http.Request) {
	s.startJdCollectJobHandlerByBiz(w, r, "video")
}

func (s *Server) startJdCollectJobHandlerByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	var req jdCollectJobStartReq
	_ = decodeJSON(r, &req)
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	snap, code, errMsg := s.StartJdCollectJobByBizInternal(bizType, req, r, uid, orgID, orgName, actorName, isSupplier)
	if code != http.StatusOK {
		writeErr(w, code, errMsg)
		return
	}
	writeOK(w, snap)
}

// StartJdCollectJobInternal 启动图文服务端后台并发采集任务（同时供 HTTP 接口与服务启动自动采集调用）。
func (s *Server) StartJdCollectJobInternal(
	req jdCollectJobStartReq,
	r *http.Request,
	uid int64,
	orgID int64,
	orgName string,
	actorName string,
	isSupplier bool,
) (jdCollectJobStatus, int, string) {
	return s.StartJdCollectJobByBizInternal("graphic", req, r, uid, orgID, orgName, actorName, isSupplier)
}

// StartJdCollectJobByBizInternal 按业务线（graphic | video）启动服务端后台并发采集任务。
func (s *Server) StartJdCollectJobByBizInternal(
	bizType string,
	req jdCollectJobStartReq,
	r *http.Request,
	uid int64,
	orgID int64,
	orgName string,
	actorName string,
	isSupplier bool,
) (jdCollectJobStatus, int, string) {
	if isSupplier && orgID <= 0 {
		return jdCollectJobStatus{}, http.StatusForbidden, "当前供应商账号未绑定有效机构"
	}
	preset := strings.TrimSpace(req.PresetScope)
	if isSupplier && preset == "demo_clean_100_and_5" {
		return jdCollectJobStatus{}, http.StatusForbidden, "仅平台内部人员有权执行 Demo 预清理采集预设"
	}
	bizType = store.NormalizeJdSkuBizType(bizType)
	projectKey := "jd_graphic"
	if bizType == "video" {
		projectKey = "jd_video"
	}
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
	case preset == "demo_clean_100_and_5":
		allPool, lErr := s.store.ListJdSkuPoolRange(orgID, "", "", "", "", "", "", "", "", "", "", 0)
		if lErr != nil {
			return jdCollectJobStatus{}, http.StatusInternalServerError, "查询 Demo 精简采集 SKU 列表失败"
		}
		var pendingBufferByL3 map[string]int
		buckets, totalSlots, pendingBufferByL3 = buildDemoClean100And5Plan(allPool)
		replenishOnFail = true
		req.PruneUncollectedOnFinish = true
		pruneRes, pErr := s.store.PruneJdSkuDemoPool(orgID, 100, totalSlots == 0, pendingBufferByL3)
		if pErr != nil {
			return jdCollectJobStatus{}, http.StatusInternalServerError, "预清理超额 Demo SKU 数据失败: " + pErr.Error()
		}
		s.store.RecordBizLog(
			"jd_graphic",
			orgID,
			orgName,
			uid,
			actorName,
			"Demo预清理超额数据",
			"头部100条·其余5条",
			fmt.Sprintf("删超额成功 %d · 删待采 %d · 删失败 %d · 留存成功 %d · 待补采缓冲 %d",
				pruneRes.DeletedExcessSuccess, pruneRes.DeletedPending, pruneRes.DeletedFailed, pruneRes.RemainingSuccess, pruneRes.RemainingPending),
		)
		if totalSlots == 0 {
			_, _, _, _ = s.store.ShuffleJdSkuMaxCounts(orgID, nil, "", "", "", "", "", "", "", "", 1, 5)
			return jdCollectJobStatus{
				Running:    false,
				ScopeLabel: buildJdCollectScopeLabel(req),
				StopReason: "已完成 Demo 数据精简与 1~5 条随机重排，无需额外补采",
			}, http.StatusOK, ""
		}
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
			if gErr != nil || item == nil || store.NormalizeJdSkuBizType(item.BizType) != bizType {
				continue
			}
			if isSupplier && (orgID <= 0 || item.OrgID != orgID) {
				continue
			}
			if item.CollectStatus == "failed" || item.CollectAttempts >= store.MaxJdSkuCollectAttempts {
				continue
			}
			if onlyPending && !req.ForceRefresh && (item.CollectStatus == "success" || item.CollectStatus == "manual") {
				continue
			}
			targets = append(targets, *item)
		}
		if len(targets) > 0 {
			buckets = []*jdCollectBucket{{catL3: "_ids", needed: len(targets), candidates: targets}}
			totalSlots = len(targets)
		}
	case perCatTarget > 0:
		list, lErr := s.store.ListJdSkuPoolFilteredByBiz(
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
		list, lErr := s.store.ListJdSkuPoolFilteredByBiz(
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

	st := s.getJdCollectJobStateForBiz(bizType)
	st.mu.Lock()
	if st.status.Running {
		snap := st.status
		st.mu.Unlock()
		if !jdBatchJobOwnedByOrg(snap.OrgID, orgID, isSupplier) {
			return jdCollectJobStatus{}, http.StatusConflict, "当前系统已有其他批量采集任务正在运行，请稍后再试"
		}
		return jdCollectJobStatus{}, http.StatusConflict, fmt.Sprintf("已有批量采集任务正在运行（%s：%d/%d），请等待完成或先停止", snap.ScopeLabel, snap.Done, snap.Total)
	}
	ctx, cancel := context.WithCancel(context.Background())
	jobID := fmt.Sprintf("jdcol-%d", time.Now().UnixMilli())
	scopeLabel := buildJdCollectScopeLabel(req)
	st.cancel = cancel
	st.activeSkus = make(map[string]bool)
	st.totalRetries.Store(0)
	st.rateLimitedCount.Store(0)
	st.consecutiveConnDrops.Store(0)
	st.cooldownUntilMs.Store(0)
	st.status = jdCollectJobStatus{
		JobID:       jobID,
		OrgID:       orgID,
		Running:     true,
		ScopeLabel:  scopeLabel,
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
	s.store.RecordBizLog(projectKey, orgID, orgName, uid, actorName, "启动后台批量采集", scopeLabel, fmt.Sprintf("共 %d 条 · 并发=%d · 失败最多采集=%d次", totalSlots, concurrency, maxAttempts))

	coord := newJdCollectCoordinator(buckets, replenishOnFail)
	go s.runJdCollectJob(ctx, cancel, st, coord, req.ForceRefresh, req.PruneUncollectedOnFinish, concurrency, maxAttempts, wbKey, wbSecret, authHeader, cookieHeader, uid, orgID, orgName, actorName, isSupplier)

	return st.snapshot(), http.StatusOK, ""
}

// MaybeAutoStartJdCollectJob 在服务启动时根据环境变量 JD_AUTO_COLLECT_PRESET 自动触发合规预设范围的后台采集。
func (s *Server) MaybeAutoStartJdCollectJob(ctx context.Context) {
	preset := strings.TrimSpace(os.Getenv("JD_AUTO_COLLECT_PRESET"))
	if preset == "" || strings.EqualFold(preset, "off") || preset == "0" || strings.EqualFold(preset, "false") {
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

// computeJdCollectExponentialBackoff 计算按错误类型分级的标准 2^n 指数退避时长（含随机抖动）。
func computeJdCollectExponentialBackoff(attempt, workerIdx, status int, rateLimited bool) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	shift := attempt - 1
	if jdCollectRetryMaxDelay < 500*time.Millisecond {
		if shift > 6 {
			shift = 6
		}
		base := jdCollectRetryBaseDelay
		if rateLimited {
			base += jdCollectRateLimitExtraDelay
		}
		backoff := base * time.Duration(1<<shift)
		if backoff > jdCollectRetryMaxDelay {
			backoff = jdCollectRetryMaxDelay
		}
		return backoff
	}
	if rateLimited {
		if shift > 5 {
			shift = 5
		}
		backoff := 1000 * time.Millisecond * time.Duration(1<<shift)
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
		jitter := time.Duration((workerIdx*73+attempt*137)%500) * time.Millisecond
		return backoff + jitter
	}
	if status == http.StatusNotFound {
		if shift > 3 {
			shift = 3
		}
		backoff := 250 * time.Millisecond * time.Duration(1<<shift)
		if backoff > 1500*time.Millisecond {
			backoff = 1500 * time.Millisecond
		}
		jitter := time.Duration((workerIdx*53+attempt*97)%150) * time.Millisecond
		return backoff + jitter
	}
	if shift > 5 {
		shift = 5
	}
	backoff := 600 * time.Millisecond * time.Duration(1<<shift)
	if backoff > 16*time.Second {
		backoff = 16 * time.Second
	}
	jitter := time.Duration((workerIdx*61+attempt*113)%350) * time.Millisecond
	return backoff + jitter
}

func (s *Server) runJdCollectJob(
	ctx context.Context,
	cancel context.CancelFunc,
	st *jdCollectJobState,
	coord *jdCollectCoordinator,
	forceRefresh bool,
	pruneOnFinish bool,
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
	isSupplier bool,
) {
	defer cancel()
	stopAfter := context.AfterFunc(ctx, func() {
		coord.mu.Lock()
		coord.cond.Broadcast()
		coord.mu.Unlock()
	})
	defer stopAfter()

	collectRoute := "/api/jd/graphic/skus/collect-job"
	logProjectKey := "jd_graphic"
	if store.NormalizeJdSkuBizType(st.bizType) == "video" {
		collectRoute = "/api/jd/video/skus/collect-job"
		logProjectKey = "jd_video"
	}

	// 构造脱离原始 HTTP 生命周期但携带万邦凭据的内部请求对象
	synthReq := httptest.NewRequest(http.MethodPost, collectRoute, nil)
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
			// 错峰启动，生产环境以 250ms 梯次散开（上限 1s），使 5 个 worker 顺滑铺满 5 台网关
			if workerIdx > 0 {
				stepDelay := 40 * time.Millisecond
				maxStagger := 2 * time.Second
				if jdCollectRetryMaxDelay >= 500*time.Millisecond {
					stepDelay = 250 * time.Millisecond
					maxStagger = 1 * time.Second
				}
				stagger := time.Duration(workerIdx) * stepDelay
				if stagger > maxStagger {
					stagger = maxStagger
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
					cErr             error
					status           int
					usedAttempts     int
					lastFormattedErr string
					abandonedNow     bool
				)
				isAlreadyReady := target.CollectStatus == "success" || target.CollectStatus == "manual"
				attemptCap := maxAttempts
				if !isAlreadyReady {
					rem := store.MaxJdSkuCollectAttempts - target.CollectAttempts
					if rem <= 0 {
						rem = 0
					}
					if attemptCap <= 0 || rem < attemptCap {
						attemptCap = rem
					}
				}
				attemptCtx := withJdSingleWanbangAttempt(ctx)
				if uid > 0 {
					attemptCtx = withJdOwnerSubject(attemptCtx, fmt.Sprintf("user:%d", uid))
				}
				for attempt := 1; attempt <= attemptCap; attempt++ {
					if ctx.Err() != nil {
						if cErr == nil {
							cErr = ctx.Err()
						}
						break
					}
					if jdCollectRetryMaxDelay >= 500*time.Millisecond {
						if until := st.cooldownUntilMs.Load(); until > 0 {
							if waitMs := until - time.Now().UnixMilli(); waitMs > 0 {
								select {
								case <-ctx.Done():
									cErr = ctx.Err()
								case <-time.After(time.Duration(waitMs) * time.Millisecond):
								}
								if ctx.Err() != nil {
									break
								}
							}
						}
					}
					usedAttempts = attempt
					itemCopy := target
					useForce := forceRefresh || attempt > 1
					_, status, cErr = s.collectOneJdSkuWithPolicy(attemptCtx, synthReq, &itemCopy, useForce, false)
					if cErr == nil {
						st.consecutiveConnDrops.Store(0)
						break
					}
					errMsg := cErr.Error()
					if status == http.StatusNotFound {
						st.consecutiveConnDrops.Store(0)
					} else if jdCollectRetryMaxDelay >= 500*time.Millisecond && status == http.StatusBadGateway && strings.Contains(errMsg, "连接万邦采集接口失败") {
						if drops := st.consecutiveConnDrops.Add(1); drops >= 15 {
							st.consecutiveConnDrops.Store(0)
							st.cooldownUntilMs.Store(time.Now().UnixMilli() + 20000)
							log.Printf("万邦网关集群连续断链 %d 次，触发全局静默冷却 20s 以释放上游滑动窗口护盾", drops)
						}
					}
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
					if !isAlreadyReady && s.store != nil {
						totalAttempts, abandoned, fmtErr, recErr := s.store.RecordJdSkuCollectFailure(target.ID, 1, errMsg)
						if recErr == nil {
							target.CollectAttempts = totalAttempts
							lastFormattedErr = fmtErr
							abandonedNow = abandoned
							if abandoned {
								s.store.RecordBizLog(
									logProjectKey,
									target.OrgID,
									target.OrgName,
									uid,
									actorName,
									"商详采集超限放弃",
									target.SkuName,
									fmt.Sprintf("SKU=%s · 归属=%s · 累计采集 %d 次均失败，已自动放弃并移出待采池 · %s", target.SkuID, target.AssignDate, totalAttempts, errMsg),
								)
								break
							}
						}
					}
					if attempt >= attemptCap {
						break
					}
					st.totalRetries.Add(1)
					delay := computeJdCollectExponentialBackoff(attempt, workerIdx, status, rateLimited)
					select {
					case <-ctx.Done():
						cErr = ctx.Err()
					case <-time.After(delay):
					}
					if ctx.Err() != nil {
						break
					}
				}

				if attemptCap == 0 && !isAlreadyReady && cErr == nil {
					abandonedNow = true
					cErr = fmt.Errorf("累计采集已达 %d 次上限，已自动放弃", store.MaxJdSkuCollectAttempts)
					lastFormattedErr = cErr.Error()
				}

				abortedByJobStop := cErr != nil && (ctx.Err() != nil || errors.Is(cErr, context.Canceled) || strings.Contains(cErr.Error(), "采集已取消") || isWanbangHardAuthError(status, cErr.Error()) || isWanbangQuotaStopError(cErr.Error()))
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
					errMsg := lastFormattedErr
					if errMsg == "" {
						errMsg = cErr.Error()
						if usedAttempts > 1 {
							errMsg = fmt.Sprintf("%s（累计尝试 %d 次）", errMsg, usedAttempts)
						}
					}
					if abandonedNow {
						target.CollectStatus = "failed"
					}
					if len(st.status.Failures) < 30 {
						st.status.Failures = append(st.status.Failures, jdCollectJobFailure{
							ID:    target.ID,
							SkuID: target.SkuID,
							Error: errMsg,
						})
					}
				}
				st.mu.Unlock()

				if pruneOnFinish && ctx.Err() == nil && s.store != nil {
					for _, doneCat := range coord.drainCompletedCategories() {
						_, _ = s.store.DeletePendingAndFailedByCatL3(orgID, doneCat)
					}
				}

				select {
				case <-ctx.Done():
					return
				case <-time.After(40 * time.Millisecond):
				}
			}
		}(w)
	}

	wg.Wait()

	st.mu.Lock()
	stopReasonSnapshot := st.status.StopReason
	if stopReasonSnapshot == "" && st.status.Done < st.status.Total && ctx.Err() != nil {
		stopReasonSnapshot = "采集任务已停止"
		st.status.StopReason = stopReasonSnapshot
	}
	scopeLabel := st.status.ScopeLabel
	st.mu.Unlock()

	if pruneOnFinish && ctx.Err() == nil && stopReasonSnapshot == "" && s.store != nil {
		pruneRes, pErr := s.store.PruneJdSkuDemoPool(orgID, 100, true, nil)
		_, _, _, _ = s.store.ShuffleJdSkuMaxCounts(orgID, nil, "", "", "", "", "", "", "", "", 1, 5)
		if pErr == nil {
			s.store.RecordBizLog(
				"jd_graphic",
				orgID,
				orgName,
				uid,
				actorName,
				"完成Demo数据精简与补采",
				scopeLabel,
				fmt.Sprintf("最终留存成功 %d（覆盖 %d 个类目）· 清理待采 %d · 清理失败 %d · 清理超额 %d",
					pruneRes.RemainingSuccess, pruneRes.CategoriesCount, pruneRes.DeletedPending, pruneRes.DeletedFailed, pruneRes.DeletedExcessSuccess),
			)
		}
	}

	st.mu.Lock()
	st.activeSkus = make(map[string]bool)
	st.status.Running = false
	st.status.FinishedAt = time.Now().UnixMilli()
	computeJdCollectMetrics(&st.status, int(st.totalRetries.Load()), int(st.rateLimitedCount.Load()))
	finalSnap := st.status
	st.mu.Unlock()

	s.store.RecordBizLog(
		logProjectKey,
		orgID,
		orgName,
		uid,
		actorName,
		"后台批量采集完成",
		finalSnap.ScopeLabel,
		fmt.Sprintf("完成 %d/%d · 成功 %d（一次 %d/重试救活 %d）· 失败/超10次放弃 %d · 并发=%d · 吞吐 %.1f/分",
			finalSnap.Done, finalSnap.Total, finalSnap.Succeeded, finalSnap.FirstPass, finalSnap.RetriedPass, finalSnap.Failed, finalSnap.Concurrency, finalSnap.ThroughputPerMin),
	)

	if st.recheckPending.Swap(false) && ctx.Err() == nil && stopReasonSnapshot == "" && !pruneOnFinish {
		go func() {
			_, _, _ = s.StartJdCollectJobByBizInternal(st.bizType, jdCollectJobStartReq{
				Concurrency: concurrency,
				MaxAttempts: maxAttempts,
			}, nil, uid, orgID, orgName, actorName, isSupplier)
		}()
	}
}
