package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "golang.org/x/image/webp"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

const (
	defaultJdMultiviewPerCategoryLimit = 50
	defaultJdMultiviewConcurrency      = 50
	maxJdMultiviewConcurrency          = 80
	maxJdMultiviewRefs                 = 10
	defaultJdMultiviewModel            = "gpt-image-2"
)

type jdMultiviewSpecDetail struct {
	Label string `json:"label"`
	Desc  string `json:"desc"`
}

func (d *jdMultiviewSpecDetail) UnmarshalJSON(data []byte) error {
	var raw struct {
		Label string `json:"label"`
		Desc  string `json:"desc"`
		Focus string `json:"focus"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	d.Label = raw.Label
	d.Desc = strings.TrimSpace(raw.Desc)
	if d.Desc == "" {
		d.Desc = strings.TrimSpace(raw.Focus)
	}
	return nil
}

type jdMultiviewViews struct {
	Front   string `json:"front"`
	Side    string `json:"side"`
	Angle45 string `json:"angle45"`
	Back    string `json:"back"`
}

func (v *jdMultiviewViews) UnmarshalJSON(data []byte) error {
	var raw struct {
		Front   string `json:"front"`
		Side    string `json:"side"`
		Angle45 string `json:"angle45"`
		Angle45Snake string `json:"angle_45"`
		Back    string `json:"back"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v.Front = raw.Front
	v.Side = raw.Side
	v.Angle45 = strings.TrimSpace(raw.Angle45)
	if v.Angle45 == "" {
		v.Angle45 = strings.TrimSpace(raw.Angle45Snake)
	}
	v.Back = raw.Back
	return nil
}

type jdMultiviewSpec struct {
	ItemName        string                  `json:"itemName"`
	Category        string                  `json:"category"`
	Colors          string                  `json:"colors"`
	Structure       string                  `json:"structure"`
	Materials       string                  `json:"materials"`
	LogoFact        string                  `json:"logoFact"`
	ProductTextFact string                  `json:"productTextFact"`
	VerifiedAbsent  []string                `json:"verifiedAbsent"`
	RefMapping      string                  `json:"refMapping"`
	HasSide         bool                    `json:"hasSide"`
	HasBack         bool                    `json:"hasBack"`
	VerifiedViews   []string                `json:"verifiedViews"`
	Views           jdMultiviewViews        `json:"views"`
	Details         []jdMultiviewSpecDetail `json:"details"`
	Textures        []jdMultiviewSpecDetail `json:"textures"`
	CleanAnchor     string                  `json:"cleanAnchor"`
}

type jdMultiviewGenerateReq struct {
	LabelMode             string `json:"labelMode"` // "none" (默认无字净板) | "zh"
	KeepWearer            bool   `json:"keepWearer"`
	ReuseIfReady          bool   `json:"reuseIfReady"`
	ForceRegeneratePrompt bool   `json:"forceRegeneratePrompt"`
	ForceVisualQA         bool   `json:"forceVisualQA,omitempty"`
}

// JdMultiviewCLIReq 构造 CLI 运维调用的单条生成请求（默认无字净板并支持复用已有失败提示词）。
func JdMultiviewCLIReq(labelMode string) jdMultiviewGenerateReq {
	return jdMultiviewGenerateReq{
		LabelMode:    labelMode,
		ReuseIfReady: true,
	}
}

// ForceRefreshJdMultiviewReq 构造强制重刷多视图请求（当 AI 筛图更新了保留参考图时使用）。
func ForceRefreshJdMultiviewReq(labelMode string) jdMultiviewGenerateReq {
	return jdMultiviewGenerateReq{
		LabelMode:             labelMode,
		ReuseIfReady:          false,
		ForceRegeneratePrompt: true,
	}
}

// IsJdSkuMultiviewReady 判断 SKU 是否已有可用的 16:9 多视图（供 CLI 与流水线复用）。
func IsJdSkuMultiviewReady(sku model.JdSkuPoolItem) bool {
	return isJdSkuMultiviewReady(sku)
}

type jdMultiviewPlanCategory struct {
	Category         string  `json:"category"`
	TotalReady       int     `json:"totalReady"`
	AlreadyMultiview int     `json:"alreadyMultiview"`
	PendingCount     int     `json:"pendingCount"`
	RemainingQuota   int     `json:"remainingQuota"`
	PlannedCount     int     `json:"plannedCount"`
	PlannedSkuIDs    []int64 `json:"plannedSkuIds"`
}

type jdMultiviewPlanResult struct {
	CategoryLevel    string                    `json:"categoryLevel"`
	PerCategoryLimit int                       `json:"perCategoryLimit"`
	OnlyFiltered     bool                      `json:"onlyFiltered"`
	TotalReady       int                       `json:"totalReady"`
	AlreadyMultiview int                       `json:"alreadyMultiview"`
	TotalPending     int                       `json:"totalPending"`
	TotalPlanned     int                       `json:"totalPlanned"`
	CategoriesCount  int                       `json:"categoriesCount"`
	Categories       []jdMultiviewPlanCategory `json:"categories"`
	PlannedIDs       []int64                   `json:"-"`
}

type jdMultiviewJobFailure struct {
	ID    int64  `json:"id"`
	SkuID string `json:"skuId"`
	Error string `json:"error"`
}

type jdMultiviewJobStatus struct {
	JobID                string                  `json:"jobId"`
	OrgID                int64                   `json:"orgId,omitempty"`
	Running              bool                    `json:"running"`
	ScopeLabel           string                  `json:"scopeLabel"`
	CategoryLevel        string                  `json:"categoryLevel"`
	PerCategoryLimit     int                     `json:"perCategoryLimit"`
	LabelMode            string                  `json:"labelMode"`
	Model                string                  `json:"model"`
	PromptModel          string                  `json:"promptModel"`
	Concurrency          int                     `json:"concurrency"`
	EffectiveConcurrency int                     `json:"effectiveConcurrency"`
	ThrottleCount        int                     `json:"throttleCount,omitempty"`
	ThrottleNote         string                  `json:"throttleNote,omitempty"`
	Total                int                     `json:"total"`
	Done                 int                     `json:"done"`
	Succeeded            int                     `json:"succeeded"`
	Failed               int                     `json:"failed"`
	CurrentSkus          []string                `json:"currentSkus"`
	CategoriesCount      int                     `json:"categoriesCount"`
	StartedAt            int64                   `json:"startedAt"`
	FinishedAt           int64                   `json:"finishedAt"`
	StopReason           string                  `json:"stopReason"`
	Failures             []jdMultiviewJobFailure `json:"failures"`
}

type jdMultiviewJobStartReq struct {
	IDs                   []int64 `json:"ids"`
	AssignDate            string  `json:"assignDate"`
	StartDate             string  `json:"startDate"`
	EndDate               string  `json:"endDate"`
	NodeKey               string  `json:"nodeKey"`
	CatL1                 string  `json:"catL1"`
	CatL2                 string  `json:"catL2"`
	CatL3                 string  `json:"catL3"`
	SkillCluster          string  `json:"skillCluster"`
	Keyword               string  `json:"keyword"`
	CategoryLevel         string  `json:"categoryLevel"`    // "cat_l2" (默认) | "cat_l3" | "all"
	PerCategoryLimit      int     `json:"perCategoryLimit"` // 默认 50
	OnlyFiltered          *bool   `json:"onlyFiltered"`     // 默认 true
	LabelMode             string  `json:"labelMode"`        // "none" (默认) | "zh"
	KeepWearer            bool    `json:"keepWearer"`
	ForceRegeneratePrompt bool    `json:"forceRegeneratePrompt"`
	Concurrency           int     `json:"concurrency"` // 默认 50
}

// jdAdaptiveConcurrencyGate 通用自适应并发门控：默认全速执行，遇 429/超时/5xx 阶梯降速，连续稳定后平滑回升至上限。
type jdAdaptiveConcurrencyGate struct {
	mu            sync.Mutex
	cond          *sync.Cond
	maxLimit      int
	minLimit      int
	curLimit      int
	inFlight      int
	consecutiveOK int
	lastStepDown  time.Time
	cooldown      time.Duration
	recoverAfter  time.Duration
	throttleCount int
	note          string
}

func newJdAdaptiveConcurrencyGate(initial int) *jdAdaptiveConcurrencyGate {
	if initial < 1 {
		initial = 1
	}
	minLimit := 1
	if initial >= 2 {
		minLimit = initial / 10
		if minLimit < 2 {
			minLimit = 2
		}
	}
	g := &jdAdaptiveConcurrencyGate{
		maxLimit:     initial,
		minLimit:     minLimit,
		curLimit:     initial,
		cooldown:     3 * time.Second,
		recoverAfter: 15 * time.Second,
	}
	g.cond = sync.NewCond(&g.mu)
	return g
}

func (g *jdAdaptiveConcurrencyGate) Acquire(ctx context.Context) bool {
	if g == nil {
		return ctx.Err() == nil
	}
	if ctx.Err() != nil {
		return false
	}
	stop := context.AfterFunc(ctx, func() {
		g.mu.Lock()
		g.cond.Broadcast()
		g.mu.Unlock()
	})
	defer stop()

	g.mu.Lock()
	defer g.mu.Unlock()
	for g.inFlight >= g.curLimit && ctx.Err() == nil {
		g.cond.Wait()
	}
	if ctx.Err() != nil {
		return false
	}
	g.inFlight++
	return true
}

func (g *jdAdaptiveConcurrencyGate) Release() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.inFlight > 0 {
		g.inFlight--
	}
	g.cond.Broadcast()
	g.mu.Unlock()
}

func isJdAdaptiveBackoffErr(err error) (rateLimit bool, backoff bool) {
	if err == nil {
		return false, false
	}
	if isAiHardQuotaError(err.Error()) || isSkillDisabledOrForbiddenErr(err) {
		return false, false
	}
	lower := strings.ToLower(err.Error())
	for _, kw := range []string{"429", "rate", "too many", "频繁", "限流", "throttle"} {
		if strings.Contains(lower, kw) {
			return true, true
		}
	}
	for _, kw := range []string{"繁忙", "timeout", "timed out", "deadline exceeded", "500", "502", "503", "504", "eof", "connection reset", "暂时不可用", "broken pipe", "connection refused"} {
		if strings.Contains(lower, kw) {
			return false, true
		}
	}
	return false, false
}

func (g *jdAdaptiveConcurrencyGate) OnProblem(err error) (newLimit int, steppedDown bool, note string) {
	if g == nil {
		return 0, false, ""
	}
	isRateLimit, match := isJdAdaptiveBackoffErr(err)
	g.mu.Lock()
	defer g.mu.Unlock()
	if !match {
		return g.curLimit, false, g.note
	}
	g.consecutiveOK = 0
	now := time.Now()
	if !g.lastStepDown.IsZero() && now.Sub(g.lastStepDown) < g.cooldown {
		return g.curLimit, false, g.note
	}
	factor := 0.75
	reason := "接口超时/异常"
	if isRateLimit {
		factor = 0.65
		reason = "接口频控"
	}
	next := int(float64(g.curLimit) * factor)
	if next >= g.curLimit && g.curLimit > g.minLimit {
		next = g.curLimit - 1
	}
	if next < g.minLimit {
		next = g.minLimit
	}
	g.lastStepDown = now
	g.throttleCount++
	if next < g.curLimit {
		old := g.curLimit
		g.curLimit = next
		g.note = fmt.Sprintf("检测到%s，并发已从 %d 自动下调至 %d", reason, old, next)
		return g.curLimit, true, g.note
	}
	g.note = fmt.Sprintf("检测到%s，并发已维持保底值 %d", reason, g.curLimit)
	return g.curLimit, false, g.note
}

func (g *jdAdaptiveConcurrencyGate) OnSuccess() (newLimit int, steppedUp bool, note string) {
	if g == nil {
		return 0, false, ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.curLimit >= g.maxLimit {
		return g.curLimit, false, g.note
	}
	g.consecutiveOK++
	if g.consecutiveOK < g.curLimit {
		return g.curLimit, false, g.note
	}
	if !g.lastStepDown.IsZero() && time.Since(g.lastStepDown) < g.recoverAfter {
		return g.curLimit, false, g.note
	}
	step := g.curLimit / 5
	if step < 2 {
		step = 2
	}
	next := g.curLimit + step
	if next > g.maxLimit {
		next = g.maxLimit
	}
	g.curLimit = next
	g.consecutiveOK = 0
	g.lastStepDown = time.Now()
	if next >= g.maxLimit {
		g.note = fmt.Sprintf("接口已恢复稳定，并发已回升至满额 %d", g.maxLimit)
	} else {
		g.note = fmt.Sprintf("接口运行稳定，并发已平滑回升至 %d / %d", next, g.maxLimit)
	}
	g.cond.Broadcast()
	return g.curLimit, true, g.note
}

func (g *jdAdaptiveConcurrencyGate) Snapshot() (curLimit, throttleCount int, note string) {
	if g == nil {
		return 0, 0, ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.curLimit, g.throttleCount, g.note
}

type jdMultiviewJobState struct {
	mu         sync.Mutex
	status     jdMultiviewJobStatus
	cancel     context.CancelFunc
	activeSkus map[string]bool
}

var (
	jdMultiviewStatesMu    sync.Mutex
	jdMultiviewStates      = make(map[*Server]*jdMultiviewJobState)
	jdVideoMultiviewStates = make(map[*Server]*jdMultiviewJobState)
)

func (s *Server) getJdMultiviewJobState() *jdMultiviewJobState {
	return s.getJdMultiviewJobStateByBiz("graphic")
}

func (s *Server) getJdMultiviewJobStateByBiz(bizType string) *jdMultiviewJobState {
	bizType = store.NormalizeJdSkuBizType(bizType)
	jdMultiviewStatesMu.Lock()
	defer jdMultiviewStatesMu.Unlock()
	targetMap := jdMultiviewStates
	if bizType == "video" {
		targetMap = jdVideoMultiviewStates
	}
	st, ok := targetMap[s]
	if !ok {
		st = &jdMultiviewJobState{
			activeSkus: make(map[string]bool),
			status: jdMultiviewJobStatus{
				CurrentSkus: make([]string, 0),
				Failures:    make([]jdMultiviewJobFailure, 0),
			},
		}
		targetMap[s] = st
	}
	return st
}

func (st *jdMultiviewJobState) snapshot() jdMultiviewJobStatus {
	st.mu.Lock()
	defer st.mu.Unlock()
	cp := st.status
	cp.CurrentSkus = append([]string(nil), st.status.CurrentSkus...)
	cp.Failures = append([]jdMultiviewJobFailure(nil), st.status.Failures...)
	return cp
}

// filterJdMultiviewJobSnapshotForOrg 按租户归属过滤批量多视图任务快照，避免供应商窥探他机构商品名称、SKU 与报错详情。
func filterJdMultiviewJobSnapshotForOrg(snap jdMultiviewJobStatus, orgID int64, isSupplier bool) jdMultiviewJobStatus {
	if !isSupplier || jdBatchJobOwnedByOrg(snap.OrgID, orgID, isSupplier) {
		return snap
	}
	return jdMultiviewJobStatus{
		CurrentSkus: make([]string, 0),
		Failures:    make([]jdMultiviewJobFailure, 0),
	}
}

func normalizeJdMultiviewLabelMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "zh") {
		return "zh"
	}
	return "none"
}

func normalizeJdMultiviewCategoryLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "cat_l3", "l3":
		return "cat_l3"
	case "all":
		return "all"
	default:
		return "cat_l2"
	}
}

func isJdSkuMultiviewReady(sku model.JdSkuPoolItem) bool {
	return sku.Multiview != nil && sku.Multiview.Status == "ready" && strings.TrimSpace(sku.Multiview.URL) != ""
}

func isJdSkuEligibleForMultiview(sku model.JdSkuPoolItem, onlyFiltered bool) bool {
	if store.IsJdSkuManualSalvage(sku) {
		return false
	}
	if len(store.EffectiveJdSkuImages(&sku)) == 0 {
		return false
	}
	if sku.CollectStatus != "success" && sku.CollectStatus != "manual" {
		return false
	}
	if !onlyFiltered {
		return true
	}
	if sku.ImageFilter == nil {
		return false
	}
	switch sku.ImageFilter.Status {
	case "ai_filtered", "manual_verified":
		return true
	default:
		return false
	}
}

func resolveJdMultiviewCategoryBucket(sku model.JdSkuPoolItem, level string) string {
	switch level {
	case "all":
		return "全部分类"
	case "cat_l3":
		if v := strings.TrimSpace(sku.CatL3); v != "" {
			return v
		}
		if v := strings.TrimSpace(sku.CatL2); v != "" {
			return v
		}
		if v := strings.TrimSpace(sku.CatL1); v != "" {
			return v
		}
		return "未分类"
	default:
		if v := strings.TrimSpace(sku.CatL2); v != "" {
			return v
		}
		if v := strings.TrimSpace(sku.CatL3); v != "" {
			return v
		}
		if v := strings.TrimSpace(sku.CatL1); v != "" {
			return v
		}
		return "未分类"
	}
}

// PlanJdMultiviewSKUs 按类目配额筛选待生成 16:9 多视图的 SKU 列表（供 HTTP 接口与 CLI 运维工具复用）。
func (s *Server) PlanJdMultiviewSKUs(categoryLevel string, perCategoryLimit int, onlyFiltered bool) ([]model.JdSkuPoolItem, jdMultiviewPlanResult, error) {
	list, err := s.store.ListJdSkuPoolFiltered(0, "", "", "", "", "", "", "", "", "", "collected", "", 0)
	if err != nil {
		return nil, jdMultiviewPlanResult{}, err
	}
	plan := buildJdMultiviewPlan(list, categoryLevel, perCategoryLimit, onlyFiltered)
	byID := make(map[int64]model.JdSkuPoolItem, len(list))
	for _, it := range list {
		byID[it.ID] = it
	}
	targets := make([]model.JdSkuPoolItem, 0, len(plan.PlannedIDs))
	for _, id := range plan.PlannedIDs {
		if it, ok := byID[id]; ok {
			targets = append(targets, it)
		}
	}
	return targets, plan, nil
}

// buildJdMultiviewPlan 按类目维度统计已筛就绪数、已生多视图数与每类目限额待生成清单（零 AI 调用）。
func buildJdMultiviewPlan(items []model.JdSkuPoolItem, categoryLevel string, perCategoryLimit int, onlyFiltered bool) jdMultiviewPlanResult {
	level := normalizeJdMultiviewCategoryLevel(categoryLevel)
	limit := perCategoryLimit
	if limit <= 0 {
		limit = defaultJdMultiviewPerCategoryLimit
	}
	if limit > 5000 {
		limit = 5000
	}

	type bucket struct {
		category string
		ready    []model.JdSkuPoolItem
		already  int
		pending  []model.JdSkuPoolItem
	}
	bucketMap := make(map[string]*bucket)
	bucketOrder := make([]string, 0)

	for _, it := range items {
		if !isJdSkuEligibleForMultiview(it, onlyFiltered) {
			continue
		}
		key := resolveJdMultiviewCategoryBucket(it, level)
		b, ok := bucketMap[key]
		if !ok {
			b = &bucket{category: key}
			bucketMap[key] = b
			bucketOrder = append(bucketOrder, key)
		}
		b.ready = append(b.ready, it)
		if isJdSkuMultiviewReady(it) {
			b.already++
		} else {
			b.pending = append(b.pending, it)
		}
	}

	sort.Strings(bucketOrder)

	res := jdMultiviewPlanResult{
		CategoryLevel:    level,
		PerCategoryLimit: limit,
		OnlyFiltered:     onlyFiltered,
		Categories:       make([]jdMultiviewPlanCategory, 0, len(bucketOrder)),
		PlannedIDs:       make([]int64, 0),
	}

	for _, key := range bucketOrder {
		b := bucketMap[key]
		sort.SliceStable(b.pending, func(i, j int) bool {
			// 优先人工核验与 AI 筛图过的同色净图，其次按记录时间/ID 稳定排序
			pScore := func(it model.JdSkuPoolItem) int {
				if it.ImageFilter == nil {
					return 0
				}
				switch it.ImageFilter.Status {
				case "manual_verified":
					return 3
				case "ai_filtered":
					return 2
				case "rule_cleaned":
					return 1
				default:
					return 0
				}
			}
			si, sj := pScore(b.pending[i]), pScore(b.pending[j])
			if si != sj {
				return si > sj
			}
			// 优先调度已生成过失败缓存提示词的 SKU，避免重跑时漏掉既有提示词资产
			hi := b.pending[i].Multiview != nil && strings.TrimSpace(b.pending[i].Multiview.Prompt) != ""
			hj := b.pending[j].Multiview != nil && strings.TrimSpace(b.pending[j].Multiview.Prompt) != ""
			if hi != hj {
				return hi
			}
			if b.pending[i].AssignDate != b.pending[j].AssignDate {
				return b.pending[i].AssignDate > b.pending[j].AssignDate
			}
			return b.pending[i].ID < b.pending[j].ID
		})

		remainingQuota := limit - b.already
		if remainingQuota < 0 {
			remainingQuota = 0
		}
		planN := len(b.pending)
		if planN > remainingQuota {
			planN = remainingQuota
		}
		plannedIDs := make([]int64, 0, planN)
		for i := 0; i < planN; i++ {
			plannedIDs = append(plannedIDs, b.pending[i].ID)
			res.PlannedIDs = append(res.PlannedIDs, b.pending[i].ID)
		}

		res.Categories = append(res.Categories, jdMultiviewPlanCategory{
			Category:         b.category,
			TotalReady:       len(b.ready),
			AlreadyMultiview: b.already,
			PendingCount:     len(b.pending),
			RemainingQuota:   remainingQuota,
			PlannedCount:     planN,
			PlannedSkuIDs:    plannedIDs,
		})
		res.TotalReady += len(b.ready)
		res.AlreadyMultiview += b.already
		res.TotalPending += len(b.pending)
		res.TotalPlanned += planN
	}
	res.CategoriesCount = len(res.Categories)
	return res
}

func (s *Server) pickJdMultiviewImageModel(configuredModel string) string {
	return s.pickJdMultiviewImageModelForProject("jd_graphic", configuredModel)
}

func (s *Server) pickJdMultiviewImageModelForProject(projectKey, configuredModel string) string {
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

	if c := strings.TrimSpace(configuredModel); c != "" && c != "seedream-v5.5" {
		if canon, ok := isReady(c); ok {
			return canon
		}
	}
	if canon, ok := isReady(defaultJdMultiviewModel); ok {
		return canon
	}
	if canon, ok := isReady("gpt-image-2.6-sunburst"); ok {
		return canon
	}
	if strings.TrimSpace(configuredModel) != "" {
		return strings.TrimSpace(configuredModel)
	}
	return defaultJdMultiviewModel
}

func (s *Server) pickJdMultiviewVlmModel(configuredModel string) string {
	return s.pickJdMultiviewVlmModelForProject("jd_graphic", configuredModel)
}

func (s *Server) pickJdMultiviewVlmModelForProject(projectKey, configuredModel string) string {
	catalog, _ := s.store.ListAiModels()
	sites, _ := s.store.ListAiProviderSites(true)
	rctx := aigateway.ResolveRouteContextForProject(s.store, projectKey)
	candidates := []string{strings.TrimSpace(configuredModel), "glm-5.3-flash", "gpt-6.2-sol", "qwen3.8-max", "gemini-4-argon"}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if len(sites) == 0 {
			return c
		}
		canonical, meta := aigateway.CanonicalizeModelInput(c, catalog)
		var aliases []string
		var prefs []int64
		if meta != nil {
			aliases = meta.Aliases
			prefs = meta.PreferredSiteIDs
		}
		if len(aigateway.MatchSitesForModelWithContext(sites, canonical, aliases, 0, prefs, rctx)) > 0 {
			return canonical
		}
	}
	return "glm-5.3-flash"
}

func upgradeJdCandidateURLTo1440(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	lower := strings.ToLower(u)
	if !strings.Contains(lower, "360buyimg.com") {
		return ""
	}
	for _, pat := range []string{"/n1/s800x800_jfs/", "/pcpubliccms/s800x800_jfs/", "/s800x800_jfs/"} {
		if idx := strings.Index(lower, pat); idx >= 0 {
			suffix := u[idx+len(pat):]
			return u[:idx] + "/pcpubliccms/s1440x1440_jfs/" + suffix
		}
	}
	return ""
}

func (s *Server) resolveJdMultiviewRefs(ctx context.Context, sku model.JdSkuPoolItem, limit int) ([]string, error) {
	if limit <= 0 {
		limit = maxJdMultiviewRefs
	}
	urls := store.EffectiveJdSkuImages(&sku)
	if len(urls) == 0 {
		return nil, errors.New("该 SKU 暂无可用的已筛参考图，请先采集或上传参考图")
	}
	if len(urls) > limit {
		urls = urls[:limit]
	}

	refs := make([]string, 0, len(urls))
	for _, raw := range urls {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		if strings.HasPrefix(u, "data:image/") {
			refs = append(refs, u)
			continue
		}
		if strings.HasPrefix(u, "/api/jd/") {
			rawBytes, _, err := s.loadJdCandidateImage(ctx, sku.ID, u)
			if err != nil || len(rawBytes) == 0 {
				continue
			}
			mimeType := http.DetectContentType(rawBytes)
			if !strings.HasPrefix(mimeType, "image/") {
				mimeType = "image/jpeg"
			}
			refs = append(refs, "data:"+mimeType+";base64,"+base64.StdEncoding.EncodeToString(rawBytes))
			continue
		}
		if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
			if hdURL := upgradeJdCandidateURLTo1440(u); hdURL != "" {
				if hdBytes, hdImg, hdErr := s.loadJdCandidateImage(ctx, sku.ID, hdURL); hdErr == nil && hdImg != nil && len(hdBytes) > 0 {
					mimeType := http.DetectContentType(hdBytes)
					if !strings.HasPrefix(mimeType, "image/") {
						mimeType = "image/jpeg"
					}
					refs = append(refs, "data:"+mimeType+";base64,"+base64.StdEncoding.EncodeToString(hdBytes))
					continue
				}
			}
			rawBytes, _, err := s.loadJdCandidateImage(ctx, sku.ID, u)
			if err == nil && len(rawBytes) > 0 {
				mimeType := http.DetectContentType(rawBytes)
				if !strings.HasPrefix(mimeType, "image/") {
					mimeType = "image/jpeg"
				}
				refs = append(refs, "data:"+mimeType+";base64,"+base64.StdEncoding.EncodeToString(rawBytes))
				continue
			}
			refs = append(refs, u)
		}
	}
	if len(refs) == 0 {
		return nil, errors.New("未能加载有效的商品参考图（本地图片文件缺失或地址无效）")
	}
	return refs, nil
}

func containsAbsentConflict(text string, absent []string) bool {
	if strings.TrimSpace(text) == "" || len(absent) == 0 {
		return false
	}
	negWords := []string{"无", "不含", "没有", "未见", "取消", "严禁", "禁止", "不带", "并非"}
	for _, rawItem := range absent {
		item := strings.TrimSpace(rawItem)
		if len([]rune(item)) < 2 {
			continue
		}
		probeTerms := []string{item}
		core := item
		for _, pfx := range []string{"外露", "未见", "多余", "假", "新增"} {
			core = strings.TrimPrefix(core, pfx)
		}
		core = strings.TrimSpace(core)
		if len([]rune(core)) >= 2 && core != item {
			probeTerms = append(probeTerms, core)
		}
		for _, tok := range probeTerms {
			start := 0
			for {
				relIdx := strings.Index(text[start:], tok)
				if relIdx < 0 {
					break
				}
				absIdx := start + relIdx
				prefixRunes := []rune(text[:absIdx])
				if len(prefixRunes) > 16 {
					prefixRunes = prefixRunes[len(prefixRunes)-16:]
				}
				clausePrefix := string(prefixRunes)
				for _, sep := range []string{"，", ",", "。", "；", ";", "！", "!", "？", "?", "（", "(", "）", ")", "\n"} {
					if sIdx := strings.LastIndex(clausePrefix, sep); sIdx >= 0 {
						clausePrefix = clausePrefix[sIdx+len(sep):]
					}
				}
				negated := false
				for _, nw := range negWords {
					if strings.Contains(clausePrefix, nw) {
						negated = true
						break
					}
				}
				if !negated {
					return true
				}
				start = absIdx + len(tok)
			}
		}
	}
	return false
}

func resolveJdMultiviewTopTitle(category, itemName string, viewCount int) string {
	combined := category + " " + itemName
	prefix := "物品"
	if regexp.MustCompile(`(服装|服饰|衣|裤|裙|帽|鞋|袜|卫衣|夹克|羽绒|冲锋衣)`).MatchString(combined) {
		prefix = "服装"
	}
	suffix := "多视图"
	switch viewCount {
	case 3:
		suffix = "三视图"
	case 1:
		suffix = "主视图"
	}
	return prefix + suffix
}

func parseAndSanitizeJdMultiviewSpec(jsonText string) (*jdMultiviewSpec, bool) {
	if strings.TrimSpace(jsonText) == "" {
		return nil, false
	}
	var spec jdMultiviewSpec
	if err := json.Unmarshal([]byte(jsonText), &spec); err != nil {
		return nil, false
	}
	var rawMap map[string]json.RawMessage
	if json.Unmarshal([]byte(jsonText), &rawMap) == nil {
		readStr := func(m map[string]json.RawMessage, keys ...string) string {
			for _, k := range keys {
				if v, ok := m[k]; ok {
					var s string
					if json.Unmarshal(v, &s) == nil && strings.TrimSpace(s) != "" {
						return strings.TrimSpace(s)
					}
				}
			}
			return ""
		}
		if strings.TrimSpace(spec.ItemName) == "" {
			spec.ItemName = readStr(rawMap, "item_name")
		}
		if strings.TrimSpace(spec.LogoFact) == "" {
			spec.LogoFact = readStr(rawMap, "logo_fact", "logoOrMarkings", "logo_or_markings")
		}
		if strings.TrimSpace(spec.ProductTextFact) == "" {
			spec.ProductTextFact = readStr(rawMap, "product_text_fact", "productText", "product_text")
		}
		if strings.TrimSpace(spec.RefMapping) == "" {
			spec.RefMapping = readStr(rawMap, "ref_mapping")
		}
		if strings.TrimSpace(spec.CleanAnchor) == "" {
			spec.CleanAnchor = readStr(rawMap, "clean_anchor")
		}
		if !spec.HasSide {
			if v, ok := rawMap["has_side"]; ok {
				var b bool
				if json.Unmarshal(v, &b) == nil {
					spec.HasSide = b
				}
			}
		}
		if !spec.HasBack {
			if v, ok := rawMap["has_back"]; ok {
				var b bool
				if json.Unmarshal(v, &b) == nil {
					spec.HasBack = b
				}
			}
		}
		if len(spec.VerifiedAbsent) == 0 {
			if v, ok := rawMap["verified_absent"]; ok {
				var arr []string
				if json.Unmarshal(v, &arr) == nil {
					spec.VerifiedAbsent = arr
				}
			}
		}
		for _, vfKey := range []string{"visual_facts", "visualFacts"} {
			if vfRaw, ok := rawMap[vfKey]; ok {
				var vfMap map[string]json.RawMessage
				if json.Unmarshal(vfRaw, &vfMap) == nil {
					if strings.TrimSpace(spec.Colors) == "" {
						spec.Colors = readStr(vfMap, "colors")
					}
					if strings.TrimSpace(spec.Structure) == "" {
						spec.Structure = readStr(vfMap, "structure")
					}
					if strings.TrimSpace(spec.Materials) == "" {
						spec.Materials = readStr(vfMap, "materials")
					}
					if strings.TrimSpace(spec.LogoFact) == "" {
						spec.LogoFact = readStr(vfMap, "logo_or_markings", "logoFact", "logo_fact", "logo")
					}
					if strings.TrimSpace(spec.ProductTextFact) == "" {
						spec.ProductTextFact = readStr(vfMap, "product_text", "product_text_fact", "productTextFact", "productText")
					}
					if len(spec.VerifiedAbsent) == 0 {
						if vaRaw, okVA := vfMap["verified_absent"]; okVA {
							var arr []string
							if json.Unmarshal(vaRaw, &arr) == nil {
								spec.VerifiedAbsent = arr
							}
						}
					}
				}
			}
		}
	}

	spec.ItemName = sanitizeJdSkuNoiseForPrompt(spec.ItemName)
	spec.Colors = sanitizeJdSkuNoiseForPrompt(spec.Colors)
	spec.Structure = sanitizeJdSkuNoiseForPrompt(spec.Structure)
	spec.Materials = sanitizeJdSkuNoiseForPrompt(spec.Materials)
	spec.ProductTextFact = sanitizeJdSkuNoiseForPrompt(spec.ProductTextFact)
	spec.CleanAnchor = sanitizeJdSkuNoiseForPrompt(spec.CleanAnchor)
	spec.Views.Front = sanitizeJdSkuNoiseForPrompt(spec.Views.Front)
	spec.Views.Side = sanitizeJdSkuNoiseForPrompt(spec.Views.Side)
	spec.Views.Angle45 = sanitizeJdSkuNoiseForPrompt(spec.Views.Angle45)
	spec.Views.Back = sanitizeJdSkuNoiseForPrompt(spec.Views.Back)
	for i := range spec.Details {
		spec.Details[i].Desc = sanitizeJdSkuNoiseForPrompt(spec.Details[i].Desc)
	}
	for i := range spec.Textures {
		spec.Textures[i].Desc = sanitizeJdSkuNoiseForPrompt(spec.Textures[i].Desc)
	}
	return &spec, true
}

type jdMultiviewPromptData struct {
	ResText                string
	CanvasDividerRule      string
	LowerSectionHeader     string
	RefCountStr            string
	ItemName               string
	RefMapping             string
	WearerInst             string
	ColorsFact             string
	StructureFact          string
	MaterialsFact          string
	LogoSentence           string
	AbsentSentence         string
	MissingBackSubjectRule string
	TopTitleInst           string
	UpperViewsBlock        string
	LeftPct                string
	DetailTitleInst        string
	DetailLayoutBlock      string
	RightPct               string
	TextureTitleInst       string
	TextureLayoutBlock     string
	TypographyConst        string
	LogoConst              string
	AbsentConst            string
	WearerConst            string
	TextConst              string
	MissingBackConst       string
	VerifiedViews          []string
}

func prepareJdMultiviewPromptData(spec *jdMultiviewSpec, sku model.JdSkuPoolItem, labelMode string, keepWearer bool, resolution string, refCount int) (*jdMultiviewSpec, jdMultiviewPromptData) {
	if spec == nil {
		spec = &jdMultiviewSpec{}
	}
	labelMode = normalizeJdMultiviewLabelMode(labelMode)
	resText := strings.TrimSpace(resolution)
	if resText == "" {
		resText = "4K 3840x2160"
	}
	if refCount <= 0 {
		refCount = 1
	}

	itemName := sanitizeJdSkuNoiseForPrompt(spec.ItemName)
	if itemName == "" {
		itemName = sanitizeJdSkuNoiseForPrompt(sku.SkuName)
	}
	if itemName == "" {
		itemName = "核心电商商品"
	}

	// 硬性门禁：只要未实证背面图，一律清空背面描述、剥离背面视角并注入禁造背面指令
	if !spec.HasBack {
		spec.Views.Back = ""
	} else if strings.TrimSpace(spec.Views.Back) == "" {
		spec.HasBack = false
	}
	if !spec.HasSide && (strings.TrimSpace(spec.Views.Side) != "" || strings.TrimSpace(spec.Views.Angle45) != "") {
		spec.HasSide = true
	}

	verifiedViews := make([]string, 0, 3)
	verifiedViews = append(verifiedViews, "front")
	if spec.HasSide {
		if strings.TrimSpace(spec.Views.Side) != "" {
			verifiedViews = append(verifiedViews, "side")
		} else if strings.TrimSpace(spec.Views.Angle45) != "" {
			verifiedViews = append(verifiedViews, "angle_45")
		}
	}
	if spec.HasBack && strings.TrimSpace(spec.Views.Back) != "" {
		verifiedViews = append(verifiedViews, "back")
	}
	spec.VerifiedViews = verifiedViews

	colorsFact := strings.TrimSpace(spec.Colors)
	if colorsFact == "" {
		colorsFact = "严格锁定参考图中的唯一主色调与配色，禁止色差与串色"
	}
	structureFact := strings.TrimSpace(spec.Structure)
	if structureFact == "" {
		structureFact = "严格保持参考图可见款型、比例、轮廓与配件位置"
	}
	materialsFact := strings.TrimSpace(spec.Materials)
	if materialsFact == "" {
		materialsFact = "保留参考图真实可见面料或外壳材质肌理"
	}

	logoFact := sanitizeJdSkuNoiseForPrompt(spec.LogoFact)
	productTextFact := sanitizeJdSkuNoiseForPrompt(spec.ProductTextFact)
	isPlainNoLogo := isPlainJdLogoFact(logoFact)
	isPlainText := productTextFact == "" || isPlainJdLogoFact(productTextFact) || strings.Contains(productTextFact, "无核心商品文字")
	hasPositiveMarkings := (logoFact != "" && !isPlainNoLogo) || (productTextFact != "" && !isPlainText)
	allPlain := !hasPositiveMarkings && (logoFact != "" || productTextFact != "")

	var combinedMarkParts []string
	if logoFact != "" {
		combinedMarkParts = append(combinedMarkParts, logoFact)
	}
	if productTextFact != "" {
		combinedMarkParts = append(combinedMarkParts, productTextFact)
	}
	combinedMarkFacts := strings.Join(combinedMarkParts, "；")

	var logoSentence string
	if hasPositiveMarkings {
		logoSentence = fmt.Sprintf(" 【商品本体固有标识锁】%s（含商品文字逐字锁：仅在原图实证存在该标识或文字的对应视角按原位置、原颜色、逐字拼写与原比例 1:1 精准锐利保留，中文或英文字母笔画清晰不糊字；原图看不清笔画的极小密集成分说明字仅保持微缩排版块面肌理，严禁放大猜假字；实证纯素无标的侧面与背面严禁跨面复制正面胸标或正标）。", combinedMarkFacts)
	} else if allPlain {
		logoSentence = fmt.Sprintf(" 【纯素面零字硬锁】%s（全板所有视图与特写框严禁凭空造字或添加任何英文/中文商标印花）。", combinedMarkFacts)
	} else {
		logoSentence = " 【商品本体固有标识保真】参考图中商品表面原有的真实刺绣、印花、丝印、织唛或铭牌 Logo 及清晰商品品名规格字仅在对应实证视角按原位置、原颜色与原比例忠实保留，严禁当成背景水印或展板文字误擦；原图素面无标区域严禁凭空添标或跨视角复制正标。"
	}

	absentList := make([]string, 0, len(spec.VerifiedAbsent))
	for _, a := range spec.VerifiedAbsent {
		a = strings.TrimSpace(a)
		if a != "" {
			absentList = append(absentList, a)
		}
	}
	absentSentence := ""
	absentConstraint := "严格区分『外部促销贴纸水印（必须剥离）』与『商品本体固有刺绣/印花/丝印/铭牌 Logo（必须原位原比例 1:1 保留，严禁抹除）』；同时严禁凭品类刻板印象编造参考图未出现的配件、口袋、拉链、抽绳、纽扣、分割线或虚假 Logo。"
	if len(absentList) > 0 {
		joined := strings.Join(absentList, "、")
		absentSentence = fmt.Sprintf(" 已核实参考图不含以下部件：%s（所有视图必须正向呈现无上述部件）。", joined)
		absentConstraint = fmt.Sprintf("严禁凭空添画已核实不存在的部件（%s），一经缺失必须严格保持无该部件状态；同时严禁抹除参考图中商品本体表面原有的刺绣、印花、丝印或铭牌 Logo。", joined)
	}

	var missingBackSubjectRule, missingBackConstraint string
	if !spec.HasBack {
		missingBackSubjectRule = " 【无背面实证·禁造背面铁律】参考图无商品背面，严禁凭空编造背面视图（禁止生成背面视图、后贴袋、背标或背部图案）。"
		missingBackConstraint = "参考图无商品背面，严禁凭空编造背面视图；上区仅展示正面主视图（或正面+侧面双视图），严禁出现背面角度。"
	} else {
		missingBackConstraint = "背面视图必须严格还原参考图真实可见背面结构，禁止擅自添加未见后袋或印花。"
	}

	wearerInst := "彻底剥离参考图中的模特人物、人手、衣架、支架与杂乱背景水印，还原为饱满自然的 3D 隐形支撑立体净身单品。"
	wearerConstraint := "全图不得出现任何人物、人手、宠物、衣架或杂乱背景水印，仅呈现纯净立体商品本体。"
	if keepWearer {
		wearerInst = "按要求保留原始穿戴展示姿态，同时清理无关杂乱背景与水印。"
		wearerConstraint = "保持干净纯白展板底，不得保留电商水印、促销标语或边框。"
	}

	frontDesc := strings.TrimSpace(spec.Views.Front)
	if frontDesc == "" {
		frontDesc = itemName + " 正面 0° 完整立体主视图"
	}
	if hasPositiveMarkings {
		frontExplicitPlain := false
		for _, kw := range []string{"纯素", "无标", "无Logo", "无logo", "无额外文字", "无文字"} {
			if strings.Contains(frontDesc, kw) {
				frontExplicitPlain = true
				break
			}
		}
		backOnlyMark := (strings.Contains(combinedMarkFacts, "后袋") || strings.Contains(combinedMarkFacts, "后臀") || strings.Contains(combinedMarkFacts, "后背") || strings.Contains(combinedMarkFacts, "背面")) &&
			!strings.Contains(combinedMarkFacts, "前") && !strings.Contains(combinedMarkFacts, "胸") && !strings.Contains(combinedMarkFacts, "正面")
		hasLogoMention := false
		for _, kw := range []string{"Logo", "logo", "LOGO", "标", "刺绣", "印花", "丝印", "字母", "徽章", "铭牌", "字样", "品名"} {
			if strings.Contains(frontDesc, kw) {
				hasLogoMention = true
				break
			}
		}
		if !hasLogoMention && !frontExplicitPlain && !backOnlyMark {
			frontDesc += "（原位原比例清晰保留：" + combinedMarkFacts + "）"
		}
	}
	ensureAuxFaceIsolation := func(desc string) string {
		d := strings.TrimSpace(desc)
		if d == "" || !hasPositiveMarkings || strings.Contains(d, "严禁将正面") {
			return d
		}
		hasFaceMark := false
		for _, kw := range []string{"Logo", "logo", "LOGO", "标", "刺绣", "印花", "丝印", "胶印", "字", "图案", "背标", "铭牌", "字母"} {
			if strings.Contains(d, kw) {
				hasFaceMark = true
				break
			}
		}
		explicitPlain := false
		for _, kw := range []string{"纯素", "无标", "无Logo", "无logo", "无印", "素面", "无文字"} {
			if strings.Contains(d, kw) {
				explicitPlain = true
				break
			}
		}
		if explicitPlain || !hasFaceMark {
			return d + "（本视角实证无外露主标与主印字，严禁将正面Logo或正面文字镜像/复制到本视角）"
		}
		return d
	}
	sideDesc := ensureAuxFaceIsolation(spec.Views.Side)
	angle45Desc := ensureAuxFaceIsolation(spec.Views.Angle45)
	backDesc := ensureAuxFaceIsolation(spec.Views.Back)

	var upperViews []string
	if spec.HasBack {
		if spec.HasSide && sideDesc != "" {
			upperViews = []string{
				"1. 正面 0° 主视图：" + frontDesc,
				"2. 侧面 90° 视图：" + sideDesc,
				"3. 背面 180° 视图：" + backDesc,
			}
		} else if spec.HasSide && angle45Desc != "" {
			upperViews = []string{
				"1. 正面 0° 主视图：" + frontDesc,
				"2. 前侧 45° 立体侧面视图：" + angle45Desc,
				"3. 背面 180° 视图：" + backDesc,
			}
		} else {
			upperViews = []string{
				"1. 正面 0° 主视图：" + frontDesc,
				"2. 背面 180° 视图：" + backDesc,
			}
		}
	} else {
		if spec.HasSide && sideDesc != "" {
			upperViews = []string{
				"1. 正面 0° 主视图：" + frontDesc,
				"2. 侧面 90° 纯正侧视图（仅展示单一主侧面 90° 轮廓，严禁为展示后臀口袋或双侧非对称图案而旋转出背面视角，其余局部细节统一置于下区微距格）：" + sideDesc,
			}
		} else if angle45Desc != "" {
			upperViews = []string{
				"1. 正面 0° 主视图：" + frontDesc,
				"2. 前侧 45° 立体辅助视图（仅延展正面可见轮廓，严禁转入背面）：" + angle45Desc,
			}
		} else {
			upperViews = []string{
				"1. 唯一正面 0° 立体净身主视图（居中完整展示，严禁自行补充侧面或背面）：" + frontDesc,
			}
		}
	}

	// 过滤掉与 verifiedAbsent 矛盾的特写条目
	validDetails := make([]jdMultiviewSpecDetail, 0, 3)
	for _, d := range spec.Details {
		if strings.TrimSpace(d.Desc) == "" || containsAbsentConflict(d.Label+" "+d.Desc, absentList) {
			continue
		}
		validDetails = append(validDetails, d)
		if len(validDetails) >= 3 {
			break
		}
	}
	if len(validDetails) == 0 {
		validDetails = append(validDetails, jdMultiviewSpecDetail{
			Label: "主体工艺细节",
			Desc:  "聚焦参考图真实可见核心部位近景微距，清晰呈现走线、边缘处理与结构质感",
		})
	}

	validTextures := make([]jdMultiviewSpecDetail, 0, 2)
	for _, t := range spec.Textures {
		if strings.TrimSpace(t.Desc) == "" || containsAbsentConflict(t.Label+" "+t.Desc, absentList) {
			continue
		}
		validTextures = append(validTextures, t)
		if len(validTextures) >= 2 {
			break
		}
	}
	if len(validTextures) == 0 {
		validTextures = append(validTextures, jdMultiviewSpecDetail{
			Label: "材质纹理微距",
			Desc:  "1:1 真实面料或表面肌理高倍微距特写，忠实还原颜色与织纹触感",
		})
	}

	var canvasDividerRule, lowerSectionHeader string
	var topTitleInst, detailTitleInst, textureTitleInst, typographyConst, textConst string
	var detailLines, textureLines []string
	if labelMode == "zh" {
		topTitle := resolveJdMultiviewTopTitle(spec.Category, itemName, len(verifiedViews))
		canvasDividerRule = "#FFFFFF 纯白色无缝商业展板底，上下两区以极淡 #EAEAEA 水平细线优雅分隔（上区占 58% 高度，下区占 42% 高度）"
		lowerSectionHeader = "下区（占画布高度约 42%，微距特写区）："
		topTitleInst = fmt.Sprintf("分区居中上方标注不加粗常规细宋体（#333333，无底框）：%s", topTitle)
		detailTitleInst = "不加粗常规细宋体短标题：结构细节"
		textureTitleInst = "不加粗常规细宋体短标题：材质纹理"
		for i, d := range validDetails {
			lbl := strings.TrimSpace(d.Label)
			if lbl == "" {
				lbl = fmt.Sprintf("细节微距%d", i+1)
			}
			detailLines = append(detailLines, fmt.Sprintf("- 微距格%d（下方细宋体短标签「%s」）：%s", i+1, lbl, strings.TrimSpace(d.Desc)))
		}
		for i, t := range validTextures {
			lbl := strings.TrimSpace(t.Label)
			if lbl == "" {
				lbl = "材质纹理"
			}
			textureLines = append(textureLines, fmt.Sprintf("- 纹理格%d（下方细宋体短标签「%s」）：%s", i+1, lbl, strings.TrimSpace(t.Desc)))
		}
		typographyConst = "全图展板排版文字仅允许使用不加粗常规细体宋体（#333333）透明直印在 #FFFFFF 纯白底上，严禁灰色胶囊底框与边框（商品本体表面原有的刺绣/印花/丝印 Logo 按原图比例保留，不受展板文字限制）。"
		textConst = "所有微距框短标签限定 2～6 个纯汉字，禁用英文排版装饰字、数字标尺、引导箭头与外部促销水印；商品本体固有品牌 Logo 须按原位置与原比例忠实保留。"
	} else {
		canvasDividerRule = "#FFFFFF 纯白色无缝商业展板底，取消深色边框与强分割线，上下两区以极简弱分隔纯白留白自然过渡（上区占 58% 高度，下区占 42% 高度）"
		lowerSectionHeader = "下区（占画布高度约 42%，极简弱分隔纯白留白近景特写卡片）："
		topTitleInst = "无字净板模式：上区画布空白处严禁输出任何展板标题或排版说明字（商品本体表面原有的胸标/刺绣/印花/丝印/铭牌 Logo 属于实物结构，必须原位原比例保留）"
		detailTitleInst = "无字净板模式：左组结构细节微距方框之间留纯白间距，严禁绘制外框线与展板文字标签"
		textureTitleInst = "无字净板模式：右组材质纹理微距方框之间留纯白间距，严禁绘制外框线与展板文字标签"
		for i, d := range validDetails {
			detailLines = append(detailLines, fmt.Sprintf("- 无字微距格%d：%s", i+1, strings.TrimSpace(d.Desc)))
		}
		for i, t := range validTextures {
			textureLines = append(textureLines, fmt.Sprintf("- 无字纹理格%d：%s", i+1, strings.TrimSpace(t.Desc)))
		}
		typographyConst = "展板排版层严格无字纯白净板（#FFFFFF）：画布纯白背景与分格间隙不得添加任何展板标题、说明标签、尺寸数字、胶囊底框、黑色边框线或外部平台促销水印；但商品本体表面固有的品牌 Logo、字母刺绣、印花图案或机身丝印必须忠实保留，严禁误擦！"
		textConst = "展板零排版字与实物Logo保真铁律：严禁在画布空白处生成任何排版说明文字、标题、参数表或标尺；参考图中商品自身携带的刺绣标、胶印标、织唛或铭牌标识必须按原位置、原颜色与原比例精准还原，绝不可抹除成纯色空白。"
	}

	leftPct := "60%"
	rightPct := "40%"
	if len(validDetails) == 2 && len(validTextures) == 2 {
		leftPct = "50%"
		rightPct = "50%"
	}
	refMapping := strings.TrimSpace(spec.RefMapping)
	if refMapping == "" {
		refMapping = "参考上传商品实拍图"
	}

	logoConstraint := "商品本体标识与文字保真硬约束：严格区分『外部促销贴纸/店铺角落水印（必须剥离）』与『商品实物表面固有的品牌Logo/图形徽章/字母刺绣/包装品名规格字（仅在原图实证有标的对应视角按原位置、颜色、逐字拼写与比例 1:1 保留）』；实证纯素无标的侧面/背面严禁跨面克隆正面胸标或正标；微小密集说明字保持微缩排版肌理，严禁放大成大号乱码鬼画符。"
	return spec, jdMultiviewPromptData{
		ResText:                resText,
		CanvasDividerRule:      canvasDividerRule,
		LowerSectionHeader:     lowerSectionHeader,
		RefCountStr:            strconv.Itoa(refCount),
		ItemName:               itemName,
		RefMapping:             refMapping,
		WearerInst:             wearerInst,
		ColorsFact:             colorsFact,
		StructureFact:          structureFact,
		MaterialsFact:          materialsFact,
		LogoSentence:           logoSentence,
		AbsentSentence:         absentSentence,
		MissingBackSubjectRule: missingBackSubjectRule,
		TopTitleInst:           topTitleInst,
		UpperViewsBlock:        strings.Join(upperViews, "\n"),
		LeftPct:                leftPct,
		DetailTitleInst:        detailTitleInst,
		DetailLayoutBlock:      strings.Join(detailLines, "\n"),
		RightPct:               rightPct,
		TextureTitleInst:       textureTitleInst,
		TextureLayoutBlock:     strings.Join(textureLines, "\n"),
		TypographyConst:        typographyConst,
		LogoConst:              logoConstraint,
		AbsentConst:            absentConstraint,
		WearerConst:            wearerConstraint,
		TextConst:              textConst,
		MissingBackConst:       missingBackConstraint,
		VerifiedViews:          verifiedViews,
	}
}

// compileJdMultiviewPrompt 根据 wupin-duoshitu 规范编译 16:9 多视图生图提示词，并硬性执行 hasBack=false 防背面编造门禁。
func compileJdMultiviewPrompt(spec *jdMultiviewSpec, sku model.JdSkuPoolItem, labelMode string, keepWearer bool, resolution string) (string, []string) {
	_, d := prepareJdMultiviewPromptData(spec, sku, labelMode, keepWearer, resolution, 1)

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Scene: 一张 16:9 横版高清商业商品多视图与工艺细节档案展板（%s），%s，柔和均匀漫射棚拍照明，物品底部仅保留极轻柔自然接触阴影。\n\n", d.ResText, d.CanvasDividerRule))
	sb.WriteString(fmt.Sprintf("Subject: 基于上传的商品参考图呈现同一件核心商品【%s】（参考图来源：%s）。%s 核心外观与色彩事实严格锁定：%s；%s；%s。%s%s%s 所有视图与微距中的商品款型、比例、配色、固有标识与面料肌理保持 100%% 统一，仅在原图实证存在该标识或商品文字的对应视角按原位逐字 1:1 保留（纯素面或无标侧面/背面严禁跨面复制正面胸标或标签）。\n\n",
		d.ItemName, d.RefMapping, d.WearerInst, d.ColorsFact, d.StructureFact, d.MaterialsFact, d.LogoSentence, d.AbsentSentence, d.MissingBackSubjectRule))
	sb.WriteString("Important Details:\n上区（占画布高度约 58%）：\n")
	sb.WriteString(d.TopTitleInst + "\n")
	sb.WriteString(d.UpperViewsBlock + "\n\n")
	sb.WriteString(d.LowerSectionHeader + "\n")
	sb.WriteString(fmt.Sprintf("左组（约占宽度 %s）：%s\n%s\n\n", d.LeftPct, d.DetailTitleInst, d.DetailLayoutBlock))
	sb.WriteString(fmt.Sprintf("右组（约占宽度 %s）：%s\n%s\n\n", d.RightPct, d.TextureTitleInst, d.TextureLayoutBlock))
	sb.WriteString("Use Case: 电商商详与后续 AI 种草内容生成的唯一商品视觉事实档案板。\n\n")
	sb.WriteString("Constraints:\n")
	sb.WriteString("- 严格保持 16:9 横版构图，所有主体完整入画不裁切边缘。\n")
	sb.WriteString("- 全图背景严格保持 #FFFFFF 纯白色；" + d.TypographyConst + "\n")
	sb.WriteString("- " + d.AbsentConst + "\n")
	sb.WriteString("- " + d.WearerConst + "\n")
	sb.WriteString("- " + d.TextConst + "\n")
	sb.WriteString("- " + d.MissingBackConst + "\n")
	sb.WriteString("- 严禁出现任何暖黄米灰底色、灰暗底角、引导箭头、虚线连线、标尺刻度、测量数字、价格标签、平台水印或截断残字。\n")
	sb.WriteString("- 各视图与特写框禁止颜色偏移、禁止微距框退化为整件缩小图。")

	return sb.String(), d.VerifiedViews
}

// compileJdMultiviewPromptFromTemplate 优先使用 wupin-duoshitu/resources/prompt_template_16x9.txt 渲染 16:9 多视图提示词，模板缺失时自动回退 compileJdMultiviewPrompt。
func compileJdMultiviewPromptFromTemplate(spec *jdMultiviewSpec, sku model.JdSkuPoolItem, labelMode string, keepWearer bool, resolution string, refCount int, templateText string) (string, []string) {
	tpl := strings.TrimSpace(templateText)
	if tpl == "" || !strings.Contains(tpl, "{upper_views_block}") {
		return compileJdMultiviewPrompt(spec, sku, labelMode, keepWearer, resolution)
	}
	_, d := prepareJdMultiviewPromptData(spec, sku, labelMode, keepWearer, resolution, refCount)
	resText := d.ResText
	if !strings.Contains(resText, "像素") {
		resText += " 像素"
	}
	rendered := strings.NewReplacer(
		"{resolution_text}", resText,
		"{canvas_divider_rule}", d.CanvasDividerRule,
		"{ref_count}", d.RefCountStr,
		"{item_name}", d.ItemName,
		"{ref_mapping_text}", d.RefMapping,
		"{wearer_instruction}", d.WearerInst,
		"{colors_fact}", d.ColorsFact,
		"{structure_fact}", d.StructureFact,
		"{materials_fact}", d.MaterialsFact,
		"{logo_fact_sentence}", d.LogoSentence,
		"{absent_fact_sentence}", d.AbsentSentence,
		"{missing_back_subject_rule}", d.MissingBackSubjectRule,
		"{top_title_instruction}", d.TopTitleInst,
		"{upper_views_block}", d.UpperViewsBlock,
		"{lower_section_header}", d.LowerSectionHeader,
		"{left_width_pct}", d.LeftPct,
		"{detail_title_instruction}", d.DetailTitleInst,
		"{detail_layout_block}", d.DetailLayoutBlock,
		"{right_width_pct}", d.RightPct,
		"{texture_title_instruction}", d.TextureTitleInst,
		"{texture_layout_block}", d.TextureLayoutBlock,
		"{use_case_text}", "电商商详与后续 AI 种草内容生成的唯一商品视觉事实档案板。",
		"{typography_constraint}", d.TypographyConst,
		"{logo_constraint}", d.LogoConst,
		"{absent_constraint}", d.AbsentConst,
		"{wearer_constraint}", d.WearerConst,
		"{text_constraint}", d.TextConst,
		"{missing_back_constraint}", d.MissingBackConst,
	).Replace(tpl)
	return strings.TrimSpace(rendered), d.VerifiedViews
}

func jdProjectKeyForSku(sku model.JdSkuPoolItem) string {
	if store.NormalizeJdSkuBizType(sku.BizType) == "video" {
		return "jd_video"
	}
	return "jd_graphic"
}

func (s *Server) analyzeSkuForMultiviewSpec(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	refImages []string,
	promptGenModel string,
	actorName string,
) (*jdMultiviewSpec, error) {
	projectKey := jdProjectKeyForSku(sku)
	skillPrompt, multiviewSkill, err := s.resolveProjectSkillPrompt(
		projectKey,
		SkillCodeJdProductMultiview,
		jdSmartImageFilterAllowedProjects,
		jdProductMultiviewSkillMarkdown,
	)
	if err != nil {
		return nil, err
	}

	factAnchor := buildJdSkuVisualFactAnchorText(&sku)
	roleSuffix := s.loadJdSkillResourceText(multiviewSkill, SkillCodeJdProductMultiview, "resources/analyze_system_role_suffix.md")
	sysPrompt := strings.TrimSpace(strings.TrimSpace(skillPrompt) + "\n\n" + roleSuffix)

	tpl := s.loadJdSkillResourceText(multiviewSkill, SkillCodeJdProductMultiview, "resources/analyze_user_prompt.md")
	if strings.TrimSpace(tpl) == "" {
		return nil, errors.New("未找到商品多视图盘点提示词模板 resources/analyze_user_prompt.md")
	}
	userPrompt := strings.NewReplacer(
		"{{ref_count}}", strconv.Itoa(len(refImages)),
		"{{fact_anchor_text}}", factAnchor,
	).Replace(tpl)

	resolved := s.resolveJdProjectAiConfig(projectKey)
	promptSiteID := resolved.PromptGenSiteID
	if promptSiteID == 0 {
		promptSiteID = resolved.ChatSiteID
	}
	var resp *aigateway.ChatInvokeResponse
	var invokeErr error
	for attempt := 0; attempt <= 1; attempt++ {
		callModel := promptGenModel
		if attempt > 0 && !strings.EqualFold(callModel, "glm-5.3-flash") && s.isJdProjectAiModelReady(projectKey, "glm-5.3-flash") {
			callModel = "glm-5.3-flash"
		}
		resp, invokeErr = aigateway.InvokeMultimodalChat(ctx, s.store, aigateway.ChatInvokeRequest{
			Model:        callModel,
			SystemPrompt: sysPrompt,
			Prompt:       userPrompt,
			Images:       refImages,
			MaxTokens:    6144,
			SiteID:       promptSiteID,
			ScopeType:    "project",
			ProjectKey:   projectKey,
			DisablePE:    true,
			CreatedBy:    actorName,
			OwnerSubject: jdOwnerSubjectFromContext(ctx),
		})
		if invokeErr == nil && resp != nil && strings.TrimSpace(resp.Content) != "" {
			break
		}
	}
	if invokeErr != nil {
		return nil, invokeErr
	}
	if resp == nil {
		return nil, errors.New("商品多视图盘点未获得模型响应")
	}
	jsonText := extractJSONBlock(resp.Content)
	if parsedSpec, ok := parseAndSanitizeJdMultiviewSpec(jsonText); ok {
		return parsedSpec, nil
	}
	// 若文本模型未输出严格 JSON，回退为安全视觉锚点结构（严禁注入含「品牌：无品牌/价格/SKU编号」或定制印字噪音的原始台账，同时锁定固有 Logo 原位保留与 hasBack=false）
	safeName := sanitizeJdSkuNoiseForPrompt(sku.SkuName)
	if safeName == "" {
		safeName = "核心电商商品"
	}
	return &jdMultiviewSpec{
		ItemName:    safeName,
		Colors:      "严格锁定参考图首图商品主色调、拼色及表面原有标识配色",
		Structure:   "严格忠实还原参考图可见商品版型轮廓、领帽门襟口袋及走线结构",
		Materials:   "以参考图真实可见面料或外壳材质肌理为准",
		LogoFact:    "若参考图中商品本体表面（如胸口、袖口、鞋面、包面、机身）带有刺绣、印花、丝印或铭牌 Logo 标识，必须在主视图按原位置、原颜色与原比例 1:1 忠实保留，严禁擦除；仅剥离外部电商促销贴纸水印",
		HasSide:     false,
		HasBack:     false,
		CleanAnchor: safeName,
	}, nil
}

func (s *Server) pollAiTaskUntilTerminal(ctx context.Context, task *model.AiTask, timeout time.Duration) (*model.AiTask, error) {
	if task == nil {
		return nil, errors.New("AI 绘图任务为空")
	}
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	deadline := time.Now().Add(timeout)
	cur := *task
	for {
		switch cur.Status {
		case "SUCCEEDED":
			if len(cur.ResultURLs) == 0 {
				return &cur, errors.New("绘图任务完成但未返回结果图片地址")
			}
			return &cur, nil
		case "FAILED":
			msg := strings.TrimSpace(cur.ErrorMsg)
			if msg == "" {
				msg = "绘图任务执行失败"
			}
			return &cur, errors.New(msg)
		}
		if time.Now().After(deadline) {
			return &cur, fmt.Errorf("绘图任务 %s 轮询超时，请稍后刷新重试", cur.TaskID)
		}
		select {
		case <-ctx.Done():
			return &cur, ctx.Err()
		case <-time.After(2500 * time.Millisecond):
		}
		refreshed, err := aigateway.RefreshAiTask(ctx, s.store, &cur)
		if err != nil && errors.Is(err, context.Canceled) {
			return &cur, err
		}
		if refreshed != nil {
			cur = *refreshed
		}
	}
}

func (s *Server) downloadImageAsPNGBytes(ctx context.Context, skuPoolID int64, rawURL string) ([]byte, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, errors.New("结果图片地址为空")
	}
	var rawBytes []byte
	var img image.Image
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
			return nil, fmt.Errorf("读取站内生成结果图失败：%w", rErr)
		}
		decImg, _, decErr := image.Decode(bytes.NewReader(b))
		if decErr != nil {
			return nil, fmt.Errorf("解析站内生成结果图失败：%w", decErr)
		}
		rawBytes, img = b, decImg
	} else if strings.HasPrefix(rawURL, "data:image/") || strings.HasPrefix(rawURL, "/api/jd/") {
		b, decImg, err := s.loadJdCandidateImage(ctx, skuPoolID, rawURL)
		if err != nil {
			return nil, err
		}
		rawBytes, img = b, decImg
	} else {
		b, dlErr := doJdGeneratedImageDownload(ctx, rawURL, 64<<20)
		if dlErr != nil {
			return nil, dlErr
		}
		decImg, _, decErr := image.Decode(bytes.NewReader(b))
		if decErr != nil {
			return nil, fmt.Errorf("解析结果图格式失败：%w", decErr)
		}
		rawBytes, img = b, decImg
	}

	if http.DetectContentType(rawBytes) == "image/png" {
		return rawBytes, nil
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type jdMultiviewExecState struct {
	Submitted bool
	Task      *model.AiTask
	Multiview *model.JdSkuMultiview
	DoneTask  *model.AiTask
}

// GenerateOneJdSkuMultiview 为单个 SKU 执行「参考图盘点 -> 16:9 提示词门禁编译 -> 4K 绘图 -> 本地 PNG 落盘」。
func (s *Server) GenerateOneJdSkuMultiview(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	req jdMultiviewGenerateReq,
	actorName string,
	clientIP string,
) (*model.JdSkuMultiview, error) {
	mv, err, _ := s.generateOneJdSkuMultiviewTracked(ctx, sku, req, actorName, clientIP, nil)
	return mv, err
}

func (s *Server) generateOneJdSkuMultiviewTracked(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	req jdMultiviewGenerateReq,
	actorName string,
	clientIP string,
	execState *jdMultiviewExecState,
) (mvOut *model.JdSkuMultiview, errOut error, postSubmitTransient bool) {
	if execState == nil {
		execState = &jdMultiviewExecState{}
	}
	projectKey := jdProjectKeyForSku(sku)
	resolved := s.resolveJdProjectAiConfig(projectKey)
	if resolved.HasRecord && !resolved.AiEnabled {
		if projectKey == "jd_video" {
			return nil, errors.New("京东视频项目尚未开启 AI 效能服务"), false
		}
		return nil, errors.New("京东图文项目尚未开启 AI 效能服务"), false
	}

	labelMode := normalizeJdMultiviewLabelMode(req.LabelMode)
	if req.ReuseIfReady && isJdSkuMultiviewReady(sku) {
		if labelMode == "" || sku.Multiview.LabelMode == labelMode {
			cp := *sku.Multiview
			return &cp, nil, false
		}
	}

	var prevFailedPreviewURL string
	if sku.Multiview != nil && strings.EqualFold(strings.TrimSpace(sku.Multiview.Status), "failed") {
		prevFailedPreviewURL = strings.TrimSpace(sku.Multiview.URL)
	}

	var mv model.JdSkuMultiview
	if execState.Multiview != nil {
		mv = *execState.Multiview
	}

	var rawBytes []byte
	var decodedImg image.Image
	var lastCandidateBytes []byte
	var lastCandidateImg image.Image

	failAndSave := func(cause error, postTransient bool) (*model.JdSkuMultiview, error, bool) {
		candidateBytes := rawBytes
		candidateImg := decodedImg
		if len(candidateBytes) == 0 && len(lastCandidateBytes) > 0 {
			candidateBytes = lastCandidateBytes
			candidateImg = lastCandidateImg
		}
		if len(candidateBytes) > 0 {
			if previewURL := s.persistJdMultiviewFailedPreview(sku.ID, candidateBytes, candidateImg); previewURL != "" {
				mv.URL = previewURL
			}
		}
		if strings.TrimSpace(mv.URL) == "" && execState.DoneTask != nil && execState.DoneTask.Status == "SUCCEEDED" && len(execState.DoneTask.ResultURLs) > 0 {
			mv.URL = strings.TrimSpace(execState.DoneTask.ResultURLs[0])
		}
		if strings.TrimSpace(mv.URL) == "" && prevFailedPreviewURL != "" {
			mv.URL = prevFailedPreviewURL
		}
		mv.Status = "failed"
		mv.Error = cause.Error()
		mv.UpdatedAt = time.Now().UnixMilli()
		execState.Multiview = &mv
		_ = s.store.UpdateJdSkuMultiview(sku.ID, &mv)
		return nil, cause, postTransient
	}

	// 阶段 1 & 2 整合为「最多 1 次成图质检不通过后自动纠偏重绘」闭环，确保不良 Logo/文字/底色绝不流向下游
	var refImages []string
	var finalPrompt, promptGenModel, imageModel, sizeParam, qualityParam string
	var verifiedViews []string
	var hasSide, hasBack bool
	var summaryText, mvLogoFact, mvProductTextFact string
	var mvHasVisibleLogo *bool
	var qaHealedOnce bool

	desiredImageModel := s.pickJdMultiviewImageModelForProject(projectKey, resolved.MultiviewModel)
	strictRoute, isStrictSelfHost := jdStrictSelfHostRouteFromContext(ctx)
	if !isJdQuotaAlreadyReserved(ctx) {
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForOwnerSubject(ctx, jdOwnerSubjectFromContext(ctx), desiredImageModel, resolved.MultiviewSiteID, nil, "")
		if qCode != 0 {
			return nil, quotaErrorForCode(qCode, qMsg), false
		}
		defer releaseQuota()
		ctx = withJdQuotaAlreadyReserved(ctx)
		if forcedSiteID > 0 {
			strictRoute = jdStrictSelfHostRoute{
				SiteID:         forcedSiteID,
				ExcludeSiteIDs: s.nonSelfHostSiteIDs(),
			}
			isStrictSelfHost = true
			ctx = withJdStrictSelfHostRoute(ctx, forcedSiteID, strictRoute.ExcludeSiteIDs)
		}
	}
	isFailedRetryNeedingFresh := sku.Multiview != nil && strings.EqualFold(strings.TrimSpace(sku.Multiview.Status), "failed") &&
		(strings.Contains(sku.Multiview.Error, "成图质检未通过") ||
			strings.Contains(sku.Multiview.Error, "实证视角违规") ||
			strings.Contains(sku.Multiview.Error, "has_back=false") ||
			strings.Contains(strings.ToLower(sku.Multiview.Error), "content safety"))

	for qaRound := 0; qaRound < 2; qaRound++ {
		if qaRound > 0 || !execState.Submitted {
			if qaRound == 0 && !req.ForceRegeneratePrompt && !isFailedRetryNeedingFresh && sku.Multiview != nil && strings.TrimSpace(sku.Multiview.TaskID) != "" {
				if existingTask, tErr := s.store.GetAiTask(strings.TrimSpace(sku.Multiview.TaskID)); tErr == nil && existingTask != nil {
					sameEngine := strings.TrimSpace(existingTask.ModelID) == "" || strings.EqualFold(strings.TrimSpace(existingTask.ModelID), desiredImageModel)
					if sameEngine && (existingTask.Status == "RUNNING" || existingTask.Status == "PENDING" || (existingTask.Status == "SUCCEEDED" && len(existingTask.ResultURLs) > 0)) {
						mv = *sku.Multiview
						mv.Status = "generating"
						mv.Error = ""
						execState.Multiview = &mv
						execState.Task = existingTask
						execState.Submitted = true
					}
				}
			}
		}

		if qaRound > 0 || (!execState.Submitted && (execState.Task == nil || strings.TrimSpace(execState.Task.TaskID) == "")) {
			if len(refImages) == 0 {
				var rErr error
				refImages, rErr = s.resolveJdMultiviewRefs(ctx, sku, maxJdMultiviewRefs)
				if rErr != nil {
					return nil, rErr, false
				}
			}
			if qaRound == 0 {
				promptGenModel = s.pickJdMultiviewVlmModelForProject(projectKey, resolved.PromptGenModel)
				oldPromptModel := ""
				if sku.Multiview != nil {
					oldPromptModel = strings.TrimSpace(sku.Multiview.Model)
				}
				samePromptEngine := oldPromptModel == "" ||
					strings.EqualFold(oldPromptModel, desiredImageModel) ||
					(aigateway.IsGptImageModel(oldPromptModel) && aigateway.IsGptImageModel(desiredImageModel))
				canReuseFailedPrompt := !req.ForceRegeneratePrompt &&
					!isFailedRetryNeedingFresh &&
					samePromptEngine &&
					sku.Multiview != nil &&
					sku.Multiview.Status != "ready" &&
					strings.TrimSpace(sku.Multiview.Prompt) != "" &&
					normalizeJdMultiviewLabelMode(sku.Multiview.LabelMode) == labelMode &&
					!strings.Contains(sku.Multiview.Summary, "建议重新生成") &&
					!strings.Contains(sku.Multiview.Error, "实证视角违规") &&
					!strings.Contains(sku.Multiview.Error, "has_back=false") &&
					!strings.Contains(sku.Multiview.Prompt, "SKU编号：") &&
					!strings.Contains(sku.Multiview.Prompt, "全图严格无字纯白净板")

				if canReuseFailedPrompt {
					finalPrompt = stripJdMultiviewQARetrySuffix(sku.Multiview.Prompt)
					verifiedViews = append([]string(nil), sku.Multiview.VerifiedViews...)
					if len(verifiedViews) == 0 {
						verifiedViews = []string{"front"}
					}
					hasSide = sku.Multiview.HasSide
					hasBack = sku.Multiview.HasBack
					mvLogoFact = strings.TrimSpace(sku.Multiview.LogoFact)
					mvHasVisibleLogo = sku.Multiview.HasVisibleLogo
					summaryText = strings.TrimSpace(sku.Multiview.Summary)
					if pm := strings.TrimSpace(sku.Multiview.PromptModel); pm != "" {
						promptGenModel = pm
					}
				} else {
					if isStrictSelfHost {
						return nil, errQuotaInsufficient, false
					}
					spec, sErr := s.analyzeSkuForMultiviewSpec(ctx, sku, refImages, promptGenModel, actorName)
					if sErr != nil {
						return nil, sErr, false
					}
					var mvSkill *model.CenterSkill
					if _, sk, skErr := s.resolveProjectSkillPrompt(projectKey, SkillCodeJdProductMultiview, jdSmartImageFilterAllowedProjects, jdProductMultiviewSkillMarkdown); skErr == nil {
						mvSkill = sk
					}
					tplText := s.loadJdSkillResourceText(mvSkill, SkillCodeJdProductMultiview, "resources/prompt_template_16x9.txt")
					finalPrompt, verifiedViews = compileJdMultiviewPromptFromTemplate(spec, sku, labelMode, req.KeepWearer, "4K 3840x2160", len(refImages), tplText)
					hasSide = spec.HasSide
					hasBack = spec.HasBack
					rawLogoFact := sanitizeJdSkuNoiseForPrompt(spec.LogoFact)
					mvLogoFact = rawLogoFact
					mvProductTextFact = sanitizeJdSkuNoiseForPrompt(spec.ProductTextFact)
					hasValidProductText := mvProductTextFact != "" && !isPlainJdLogoFact(mvProductTextFact) && !strings.Contains(mvProductTextFact, "无核心商品文字")
					if mvLogoFact != "" || mvProductTextFact != "" {
						bLogo := (mvLogoFact != "" && !isPlainJdLogoFact(mvLogoFact)) || hasValidProductText
						mvHasVisibleLogo = &bLogo
					}
					summaryText = buildRichJdMultiviewSummary(spec, rawLogoFact)
					if hasValidProductText && !strings.Contains(mvLogoFact, mvProductTextFact) {
						if mvLogoFact == "" || isPlainJdLogoFact(mvLogoFact) {
							mvLogoFact = "商品文字：" + mvProductTextFact
						} else {
							mvLogoFact += "；商品文字：" + mvProductTextFact
						}
					}
					if summaryText == "" {
						summaryText = sanitizeJdSkuNoiseForPrompt(spec.CleanAnchor)
					}
					if summaryText == "" {
						summaryText = fmt.Sprintf("基于 %d 张参考图编译 16:9 多视图（已核实视角：%s）", len(refImages), strings.Join(verifiedViews, "/"))
					}
					if !spec.HasBack {
						summaryText += "；无背面实证，已锁定禁造背面"
					}
				}
			} else {
				if finalPrompt == "" && strings.TrimSpace(mv.Prompt) != "" {
					finalPrompt = strings.TrimSpace(mv.Prompt)
				}
				if len(verifiedViews) == 0 && len(mv.VerifiedViews) > 0 {
					verifiedViews = append([]string(nil), mv.VerifiedViews...)
					hasSide = mv.HasSide
					hasBack = mv.HasBack
				}
				if mvLogoFact == "" {
					mvLogoFact = mv.LogoFact
				}
				if mvHasVisibleLogo == nil {
					mvHasVisibleLogo = mv.HasVisibleLogo
				}
				if summaryText == "" {
					summaryText = mv.Summary
				}
				if promptGenModel == "" {
					promptGenModel = strings.TrimSpace(mv.PromptModel)
				}
			}

			if imageModel == "" {
				imageModel = desiredImageModel
				sizeParam = ""
				qualityParam = "high"
				if aigateway.IsGptImageModel(imageModel) {
					sizeParam = "3840x2160"
					lowImgModel := strings.ToLower(imageModel)
					if strings.Contains(lowImgModel, "2.5") || strings.Contains(lowImgModel, "2.6") {
						qualityParam = "max"
					} else {
						qualityParam = "high"
					}
				} else if strings.TrimSpace(resolved.ImageQuality) != "" {
					qualityParam = resolved.ImageQuality
				}
			}

			now := time.Now().UnixMilli()
			mv = model.JdSkuMultiview{
				Status:         "generating",
				Model:          imageModel,
				PromptModel:    promptGenModel,
				Resolution:     "4K",
				LabelMode:      labelMode,
				VerifiedViews:  verifiedViews,
				HasSide:        hasSide,
				HasBack:        hasBack,
				HasVisibleLogo: mvHasVisibleLogo,
				LogoFact:       mvLogoFact,
				RefCount:       len(refImages),
				Prompt:         finalPrompt,
				Summary:        summaryText,
				UpdatedAt:      now,
				UpdatedBy:      actorName,
			}
			execState.Multiview = &mv
			execState.Task = nil
			execState.DoneTask = nil
			execState.Submitted = false
			_ = s.store.UpdateJdSkuMultiview(sku.ID, &mv)

			imgReq := aigateway.ImageInvokeRequest{
				Model:              imageModel,
				Prompt:             finalPrompt,
				AspectRatio:        "16:9",
				Resolution:         "4K",
				Size:               sizeParam,
				Quality:            qualityParam,
				Refs:               refImages,
				SiteID:             resolved.MultiviewSiteID,
				ScopeType:          "project",
				ProjectKey:         projectKey,
				DisablePE:          true,
				CreatedBy:          actorName,
				OwnerSubject:       jdOwnerSubjectFromContext(ctx),
				ClientIP:           clientIP,
				AllowLocalRefPaths: true,
			}
			if isStrictSelfHost {
				imgReq.SiteID = strictRoute.SiteID
				imgReq.StrictSelfHost = true
				imgReq.ExcludeSiteIDs = strictRoute.ExcludeSiteIDs
			}
			task, subErr := aigateway.SubmitImageGeneration(ctx, s.store, imgReq)
			if subErr != nil {
				var acceptedErr *aigateway.AcceptedTaskSaveError
				if errors.As(subErr, &acceptedErr) {
					execState.Submitted = true
					return failAndSave(subErr, false)
				}
				return failAndSave(subErr, false)
			}
			execState.Task = task
			execState.Submitted = strings.TrimSpace(task.TaskID) != ""
			mv.TaskID = task.TaskID
			execState.Multiview = &mv
			_ = s.store.UpdateJdSkuMultiview(sku.ID, &mv)
		} else {
			execState.Submitted = true
		}

		// 阶段 2（已提交任务后）：仅对轮询或下载阶段的网络瞬断安全重试，绝不重发 SubmitImageGeneration
		doneTask := execState.DoneTask
		if doneTask == nil || doneTask.Status != "SUCCEEDED" {
			polled, pErr := s.pollAiTaskUntilTerminal(ctx, execState.Task, 10*time.Minute)
			if polled != nil {
				execState.Task = polled
			}
			if pErr != nil {
				canRetryPost := polled == nil || polled.Status != "FAILED"
				return failAndSave(pErr, canRetryPost)
			}
			doneTask = polled
			execState.DoneTask = doneTask
		}

		var dlErr error
		rawBytes, dlErr = s.downloadImageAsPNGBytes(ctx, sku.ID, doneTask.ResultURLs[0])
		if dlErr != nil {
			return failAndSave(dlErr, true)
		}
		lastCandidateBytes = rawBytes

		var techDefect string
		var techErr error
		decodedImg, techErr = verifyJdMultiviewOutputBytes(rawBytes)
		if decodedImg != nil {
			lastCandidateImg = decodedImg
		}
		if techErr != nil {
			techDefect = techErr.Error()
		}

		var vlmDefect string
		needVLM := !isStrictSelfHost && techDefect == "" && decodedImg != nil && (decodedImg.Bounds().Dx() >= 512 || req.ForceVisualQA)
		if needVLM {
			if len(refImages) == 0 {
				if loadedRefs, rErr := s.resolveJdMultiviewRefs(ctx, sku, maxJdMultiviewRefs); rErr == nil {
					refImages = loadedRefs
				}
			}
			auditModel := s.pickJdMultiviewVlmModelForProject(projectKey, firstNonEmptySkillText(promptGenModel, resolved.PromptGenModel))
			genDataURI, compactErr := compactRawImageForVision(rawBytes, 1440)
			if compactErr != nil || strings.TrimSpace(genDataURI) == "" {
				genMime := http.DetectContentType(rawBytes)
				if !strings.HasPrefix(genMime, "image/") {
					genMime = "image/png"
				}
				genDataURI = "data:" + genMime + ";base64," + base64.StdEncoding.EncodeToString(rawBytes)
			}
			if len(mv.VerifiedViews) > 0 && len(verifiedViews) == 0 {
				verifiedViews = mv.VerifiedViews
				hasBack = mv.HasBack
			}
			if mvLogoFact == "" {
				mvLogoFact = mv.LogoFact
			}
			passed, defectMsg, auditErr := s.auditJdMultiviewWithVLM(
				ctx,
				projectKey,
				sku,
				mvLogoFact,
				mvProductTextFact,
				verifiedViews,
				hasBack,
				labelMode,
				genDataURI,
				refImages,
				auditModel,
				actorName,
			)
			if auditErr != nil {
				return failAndSave(fmt.Errorf("成图视觉终审调用失败：%w", auditErr), true)
			}
			if !passed {
				vlmDefect = defectMsg
			}
		}

		combinedDefect := techDefect
		if vlmDefect != "" {
			if combinedDefect != "" {
				combinedDefect += "；" + vlmDefect
			} else {
				combinedDefect = vlmDefect
			}
		}
		if combinedDefect == "" {
			break
		}

		if qaRound == 0 {
			qaHealedOnce = true
			if strings.TrimSpace(finalPrompt) == "" && strings.TrimSpace(mv.Prompt) != "" {
				finalPrompt = strings.TrimSpace(mv.Prompt)
			}
			finalPrompt = stripJdMultiviewQARetrySuffix(finalPrompt) + "\n\n【成图质检纠偏重绘硬指令（必须严格修正上一版问题）】\n" + combinedDefect
			execState.Submitted = false
			execState.Task = nil
			execState.DoneTask = nil
			rawBytes = nil
			decodedImg = nil
			continue
		}
		return failAndSave(fmt.Errorf("成图质检未通过（纠偏重绘后仍不合格）：%s", combinedDefect), false)
	}
	if qaHealedOnce && mv.Summary != "" && !strings.Contains(mv.Summary, "已自动纠偏重绘通过终审") {
		mv.Summary += "；已自动纠偏重绘通过终审"
	}

	outBytes := rawBytes
	contentType := "image/png"
	fileExt := ".png"
	if decodedImg == nil {
		decodedImg, _, _ = image.Decode(bytes.NewReader(rawBytes))
	}
	if decodedImg != nil {
		if jpgBytes, encErr := encodePhotoAsHighQualityJPEG(decodedImg, DefaultJdPhotoJPEGQuality); encErr == nil && len(jpgBytes) > 0 {
			outBytes = jpgBytes
			contentType = "image/jpeg"
			fileExt = ".jpg"
		}
	}

	sum := sha256.Sum256(outBytes)
	hash8 := hex.EncodeToString(sum[:])[:8]
	fileName := fmt.Sprintf("multiview_%s%s", hash8, fileExt)
	skuDir := filepath.Join(s.store.DataDir(), "jd_sku_pool", strconv.FormatInt(sku.ID, 10))
	fullPath := filepath.Join(skuDir, fileName)
	if err := writeFileAtomicBytes(fullPath, outBytes); err != nil {
		return failAndSave(fmt.Errorf("写入本地多视图文件失败：%w", err), false)
	}
	// 清理该 SKU 目录下旧版本 multiview_* 残留文件，避免多版本并存占盘
	if oldEntries, rErr := os.ReadDir(skuDir); rErr == nil {
		for _, ent := range oldEntries {
			if !ent.IsDir() && strings.HasPrefix(ent.Name(), "multiview_") && ent.Name() != fileName {
				_ = os.Remove(filepath.Join(skuDir, ent.Name()))
			}
		}
	}

	localURL := fmt.Sprintf("/api/jd/graphic/sku-files/%d/%s", sku.ID, fileName)
	mvFolder, mvRelKey := s.resolveJdSkuMultiviewCloudLocation(sku.ID, sku.SkuID, fileName)
	finalURL, _, _, upErr := s.uploadDeterministicJdObject(ctx, mvFolder, mvRelKey, contentType, outBytes, localURL)
	if upErr != nil {
		return failAndSave(upErr, true)
	}
	s.touchJdLocalAssetCache(fullPath)
	s.maybeEnforceJdLocalAssetCacheQuotaAsync()
	mv.Status = "ready"
	mv.URL = finalURL
	mv.Error = ""
	mv.UpdatedAt = time.Now().UnixMilli()
	execState.Multiview = &mv
	if err := s.store.UpdateJdSkuMultiview(sku.ID, &mv); err != nil {
		return nil, err, false
	}
	return &mv, nil, false
}

// persistJdMultiviewFailedPreview 将质检/终审失败时已产出的候选多视图保留落盘为 multiview_failed_*.jpg，供人工回捞池直观审阅。
func (s *Server) persistJdMultiviewFailedPreview(skuID int64, rawBytes []byte, decodedImg image.Image) string {
	if s == nil || s.store == nil || skuID <= 0 || len(rawBytes) == 0 {
		return ""
	}
	if decodedImg == nil {
		decodedImg, _, _ = image.Decode(bytes.NewReader(rawBytes))
	}
	if decodedImg == nil {
		return ""
	}
	outBytes := rawBytes
	fileExt := ".png"
	if ct := strings.ToLower(http.DetectContentType(rawBytes)); strings.Contains(ct, "jpeg") {
		fileExt = ".jpg"
	} else if strings.Contains(ct, "webp") {
		fileExt = ".webp"
	}
	if jpgBytes, encErr := encodePhotoAsHighQualityJPEG(decodedImg, DefaultJdPhotoJPEGQuality); encErr == nil && len(jpgBytes) > 0 {
		outBytes = jpgBytes
		fileExt = ".jpg"
	}
	sum := sha256.Sum256(outBytes)
	hash8 := hex.EncodeToString(sum[:])[:8]
	fileName := fmt.Sprintf("multiview_failed_%s%s", hash8, fileExt)
	skuDir := filepath.Join(s.store.DataDir(), "jd_sku_pool", strconv.FormatInt(skuID, 10))
	fullPath := filepath.Join(skuDir, fileName)
	if err := writeFileAtomicBytes(fullPath, outBytes); err != nil {
		return ""
	}
	if oldEntries, rErr := os.ReadDir(skuDir); rErr == nil {
		for _, ent := range oldEntries {
			if !ent.IsDir() && strings.HasPrefix(ent.Name(), "multiview_failed_") && ent.Name() != fileName {
				_ = os.Remove(filepath.Join(skuDir, ent.Name()))
			}
		}
	}
	s.touchJdLocalAssetCache(fullPath)
	return fmt.Sprintf("/api/jd/graphic/sku-files/%d/%s", skuID, fileName)
}

// enrichOneFailedMultiviewPreviewURL 为“failed 且 url 为空但已有成功 AiTask”的历史失败记录临时补充可预览成图地址（只读不写库）。
func (s *Server) enrichOneFailedMultiviewPreviewURL(it *model.JdSkuPoolItem) {
	if s == nil || s.store == nil || it == nil || it.Multiview == nil {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(it.Multiview.Status), "failed") || strings.TrimSpace(it.Multiview.URL) != "" {
		return
	}
	taskID := strings.TrimSpace(it.Multiview.TaskID)
	if taskID == "" {
		return
	}
	task, err := s.store.GetAiTask(taskID)
	if err != nil || task == nil || task.Status != "SUCCEEDED" || len(task.ResultURLs) == 0 {
		return
	}
	u := strings.TrimSpace(task.ResultURLs[0])
	if u == "" {
		return
	}
	mvCopy := *it.Multiview
	mvCopy.URL = u
	it.Multiview = &mvCopy
}

func (s *Server) enrichFailedMultiviewPreviewURLs(items []model.JdSkuPoolItem) {
	if s == nil || s.store == nil || len(items) == 0 {
		return
	}
	for i := range items {
		if items[i].Multiview != nil &&
			strings.EqualFold(strings.TrimSpace(items[i].Multiview.Status), "failed") &&
			strings.TrimSpace(items[i].Multiview.URL) == "" &&
			strings.TrimSpace(items[i].Multiview.TaskID) != "" {
			s.enrichOneFailedMultiviewPreviewURL(&items[i])
		}
	}
}

// backfillFailedJdMultiviewPreviewsOnStartup 在后台为历史失败多视图且已有 SUCCEEDED 成图任务的记录 0 元拉回本地预览图（绝不触发重新生图）。
func (s *Server) backfillFailedJdMultiviewPreviewsOnStartup() {
	if s == nil || s.store == nil {
		return
	}
	items, err := s.store.ListAllJdSkuMultiviews()
	if err != nil {
		return
	}
	backfilled := 0
	for _, it := range items {
		if it.Multiview == nil || !strings.EqualFold(strings.TrimSpace(it.Multiview.Status), "failed") {
			continue
		}
		if strings.TrimSpace(it.Multiview.URL) != "" || strings.TrimSpace(it.Multiview.TaskID) == "" {
			continue
		}
		task, tErr := s.store.GetAiTask(strings.TrimSpace(it.Multiview.TaskID))
		if tErr != nil || task == nil || task.Status != "SUCCEEDED" || len(task.ResultURLs) == 0 {
			continue
		}
		dlCtx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		rawBytes, dlErr := s.downloadImageAsPNGBytes(dlCtx, it.ID, task.ResultURLs[0])
		cancel()
		if dlErr != nil || len(rawBytes) == 0 {
			continue
		}
		previewURL := s.persistJdMultiviewFailedPreview(it.ID, rawBytes, nil)
		if previewURL == "" {
			continue
		}
		latest, gErr := s.store.GetJdSkuPoolItem(it.ID)
		if gErr != nil || latest == nil || latest.Multiview == nil {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(latest.Multiview.Status), "failed") || strings.TrimSpace(latest.Multiview.URL) != "" {
			continue
		}
		mv := *latest.Multiview
		mv.URL = previewURL
		if uErr := s.store.UpdateJdSkuMultiview(it.ID, &mv); uErr == nil {
			backfilled++
		}
	}
	if backfilled > 0 {
		log.Printf("[jd_multiview] 启动异步 0 元回填 %d 个历史失败多视图的候选预览图", backfilled)
	}
}

// POST /api/jd/graphic/skus/{id}/multiview/accept 人工回捞采用已生成的失败多视图，置为 ready 返回制作池（0 元不重绘）。
func (s *Server) handleAcceptJdSkuMultiview(w http.ResponseWriter, r *http.Request) {
	s.acceptJdSkuMultiviewByBiz(w, r, "graphic")
}

func (s *Server) acceptJdSkuMultiviewByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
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

	queryOrg := int64(0)
	if isSupplier {
		queryOrg = orgID
	}
	if isJdSkuMultiviewReady(*sku) {
		detail, _ := s.store.GetJdSkuPoolWithItemsByBiz(bizType, queryOrg, id, "")
		writeOK(w, map[string]any{
			"multiview": sku.Multiview,
			"detail":    detail,
		})
		return
	}
	if sku.Multiview == nil {
		writeErr(w, http.StatusBadRequest, "该商品尚无多视图记录，请先生成多视图")
		return
	}

	var rawBytes []byte
	skuDir := filepath.Join(s.store.DataDir(), "jd_sku_pool", strconv.FormatInt(sku.ID, 10))
	curURL := strings.TrimSpace(sku.Multiview.URL)
	if strings.HasPrefix(curURL, "/api/jd/graphic/sku-files/") {
		localPath := filepath.Join(skuDir, filepath.Base(curURL))
		if b, rErr := os.ReadFile(localPath); rErr == nil && len(b) > 0 {
			rawBytes = b
		}
	}
	if len(rawBytes) == 0 && isHTTPURL(curURL) {
		if b, dlErr := s.downloadImageAsPNGBytes(r.Context(), sku.ID, curURL); dlErr == nil && len(b) > 0 {
			rawBytes = b
		}
	}
	if len(rawBytes) == 0 && strings.TrimSpace(sku.Multiview.TaskID) != "" {
		if task, tErr := s.store.GetAiTask(strings.TrimSpace(sku.Multiview.TaskID)); tErr == nil && task != nil && task.Status == "SUCCEEDED" && len(task.ResultURLs) > 0 {
			if b, dlErr := s.downloadImageAsPNGBytes(r.Context(), sku.ID, task.ResultURLs[0]); dlErr == nil && len(b) > 0 {
				rawBytes = b
			}
		}
	}
	if len(rawBytes) == 0 {
		writeErr(w, http.StatusBadRequest, "该商品未产出可用的多视图成图，请重新生成或放弃删除")
		return
	}

	decodedImg, _, decErr := image.Decode(bytes.NewReader(rawBytes))
	if decErr != nil || decodedImg == nil {
		writeErr(w, http.StatusBadRequest, "多视图成图文件损坏或无法解码，请重新生成或放弃删除")
		return
	}

	outBytes := rawBytes
	contentType := "image/png"
	fileExt := ".png"
	if jpgBytes, encErr := encodePhotoAsHighQualityJPEG(decodedImg, DefaultJdPhotoJPEGQuality); encErr == nil && len(jpgBytes) > 0 {
		outBytes = jpgBytes
		contentType = "image/jpeg"
		fileExt = ".jpg"
	}

	sum := sha256.Sum256(outBytes)
	hash8 := hex.EncodeToString(sum[:])[:8]
	fileName := fmt.Sprintf("multiview_%s%s", hash8, fileExt)
	fullPath := filepath.Join(skuDir, fileName)
	if err := writeFileAtomicBytes(fullPath, outBytes); err != nil {
		writeErr(w, http.StatusInternalServerError, "落盘多视图文件失败："+err.Error())
		return
	}
	if oldEntries, rErr := os.ReadDir(skuDir); rErr == nil {
		for _, ent := range oldEntries {
			if !ent.IsDir() && strings.HasPrefix(ent.Name(), "multiview_") && ent.Name() != fileName {
				_ = os.Remove(filepath.Join(skuDir, ent.Name()))
			}
		}
	}

	localURL := fmt.Sprintf("/api/jd/graphic/sku-files/%d/%s", sku.ID, fileName)
	mvFolder, mvRelKey := s.resolveJdSkuMultiviewCloudLocation(sku.ID, sku.SkuID, fileName)
	finalURL, _, _, upErr := s.uploadDeterministicJdObject(r.Context(), mvFolder, mvRelKey, contentType, outBytes, localURL)
	if upErr != nil {
		writeErr(w, http.StatusBadGateway, "上传多视图成图失败："+upErr.Error())
		return
	}
	s.touchJdLocalAssetCache(fullPath)
	s.maybeEnforceJdLocalAssetCacheQuotaAsync()

	mv := *sku.Multiview
	mv.Status = "ready"
	mv.URL = finalURL
	mv.Error = ""
	mv.UpdatedAt = time.Now().UnixMilli()
	if strings.TrimSpace(actorName) != "" {
		mv.UpdatedBy = actorName
	}
	if mv.Summary == "" {
		mv.Summary = "人工回捞核准采用"
	} else if !strings.Contains(mv.Summary, "人工回捞核准采用") {
		mv.Summary += "；人工回捞核准采用"
	}
	if err := s.store.UpdateJdSkuMultiview(sku.ID, &mv); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新多视图状态失败："+err.Error())
		return
	}

	detail, _ := s.store.GetJdSkuPoolWithItemsByBiz(bizType, queryOrg, id, "")
	s.store.RecordBizLog(
		projectKey,
		orgID,
		orgName,
		uid,
		actorName,
		"人工采用多视图",
		sku.SkuName,
		fmt.Sprintf("SKU=%s · 人工回捞核准采用返回制作池", sku.SkuID),
	)
	writeOK(w, map[string]any{
		"multiview": &mv,
		"detail":    detail,
	})
}

func stripJdMultiviewQARetrySuffix(prompt string) string {
	s := strings.TrimSpace(prompt)
	if idx := strings.Index(s, "\n\n【成图质检纠偏重绘硬指令"); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	if idx := strings.Index(s, "【成图质检纠偏重绘硬指令"); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}

func verifyJdMultiviewOutputBytes(rawBytes []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(rawBytes))
	if err != nil || img == nil {
		return nil, fmt.Errorf("成图无法解码：%w", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("成图尺寸无效")
	}
	ratio := float64(w) / float64(h)
	if math.Abs(ratio-(16.0/9.0)) > 0.04 {
		return nil, fmt.Errorf("成图比例非 16:9（%.3f）", ratio)
	}

	sampleBox := func(x0, y0, x1, y1 int) (meanLuma, meanSpread float64, cnt int) {
		var lumaSum, spreadSum float64
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				r8, g8, b8 := float64(r>>8), float64(g>>8), float64(bl>>8)
				lumaSum += 0.299*r8 + 0.587*g8 + 0.114*b8
				maxC := math.Max(r8, math.Max(g8, b8))
				minC := math.Min(r8, math.Min(g8, b8))
				spreadSum += maxC - minC
				cnt++
			}
		}
		if cnt > 0 {
			meanLuma = lumaSum / float64(cnt)
			meanSpread = spreadSum / float64(cnt)
		}
		return
	}
	cw := 16
	if w < cw {
		cw = w
	}
	ch := 16
	if h < ch {
		ch = h
	}
	yMid := int(float64(h) * 0.26)
	if yMid+ch > h {
		yMid = h - ch
	}
	if yMid < 0 {
		yMid = 0
	}
	upperBoxes := [][4]int{
		{0, 0, cw, ch},
		{w - cw, 0, w, ch},
		{0, yMid, cw, yMid + ch},
		{w - cw, yMid, w, yMid + ch},
	}
	var upperLumaSum, upperSpreadSum, upperMinLuma float64
	upperMinLuma = 255.0
	var upperCnt int
	for _, bx := range upperBoxes {
		l, sp, c := sampleBox(bx[0], bx[1], bx[2], bx[3])
		if c > 0 {
			upperLumaSum += l * float64(c)
			upperSpreadSum += sp * float64(c)
			upperCnt += c
			if l < upperMinLuma {
				upperMinLuma = l
			}
		}
	}
	upperCleanWhite := false
	if upperCnt > 0 {
		upperMeanLuma := upperLumaSum / float64(upperCnt)
		upperMeanSpread := upperSpreadSum / float64(upperCnt)
		if upperMeanLuma >= 238.0 && upperMeanSpread <= 12.0 && upperMinLuma >= 225.0 {
			upperCleanWhite = true
		}
	}

	if !upperCleanWhite {
		boxes := [][4]int{
			{0, 0, cw, ch},
			{w - cw, 0, w, ch},
			{0, h - ch, cw, h},
			{w - cw, h - ch, w, h},
		}
		var totalLuma, totalSpread float64
		var totalCnt int
		for _, bx := range boxes {
			l, sp, c := sampleBox(bx[0], bx[1], bx[2], bx[3])
			totalLuma += l * float64(c)
			totalSpread += sp * float64(c)
			totalCnt += c
		}
		if totalCnt > 0 {
			meanLuma := totalLuma / float64(totalCnt)
			meanSpread := totalSpread / float64(totalCnt)
			if meanLuma < 215.0 {
				return nil, fmt.Errorf("成图背景偏暗非纯白（luma=%.1f）", meanLuma)
			}
			if meanSpread > 22.0 {
				return nil, fmt.Errorf("成图背景偏黄或偏色（spread=%.1f）", meanSpread)
			}
		}
	}

	if w >= 512 {
		sw := 320
		sh := (h * sw) / w
		if sh < 4 {
			sh = 4
		}
		lumaGrid := make([]int, sw*sh)
		for y := 0; y < sh; y++ {
			sy := b.Min.Y + (y*h)/sh
			for x := 0; x < sw; x++ {
				sx := b.Min.X + (x*w)/sw
				r, g, bl, _ := img.At(sx, sy).RGBA()
				lumaGrid[y*sw+x] = int((299*(r>>8) + 587*(g>>8) + 114*(bl>>8)) / 1000)
			}
		}
		var diffSum int
		var diffCnt int
		for y := 0; y < sh-1; y++ {
			for x := 0; x < sw-1; x++ {
				p := lumaGrid[y*sw+x]
				d1 := p - lumaGrid[y*sw+x+1]
				if d1 < 0 {
					d1 = -d1
				}
				d2 := p - lumaGrid[(y+1)*sw+x]
				if d2 < 0 {
					d2 = -d2
				}
				diffSum += d1 + d2
				diffCnt += 2
			}
		}
		if diffCnt > 0 && float64(diffSum)/float64(diffCnt) < 0.4 {
			return nil, errors.New("成图几乎为空白画布")
		}
	}
	return img, nil
}

func (s *Server) auditJdMultiviewWithVLM(
	ctx context.Context,
	projectKey string,
	sku model.JdSkuPoolItem,
	logoFact string,
	productTextFact string,
	verifiedViews []string,
	hasBack bool,
	labelMode string,
	generatedDataURI string,
	refImages []string,
	auditModel string,
	actorName string,
) (bool, string, error) {
	var mvSkill *model.CenterSkill
	if _, sk, skErr := s.resolveProjectSkillPrompt(projectKey, SkillCodeJdProductMultiview, jdSmartImageFilterAllowedProjects, jdProductMultiviewSkillMarkdown); skErr == nil {
		mvSkill = sk
	}
	tpl := s.loadJdSkillResourceText(mvSkill, SkillCodeJdProductMultiview, "resources/qa_audit_prompt.md")
	if strings.TrimSpace(tpl) == "" {
		return false, "", errors.New("未找到多视图终审模板 resources/qa_audit_prompt.md")
	}
	if strings.TrimSpace(logoFact) == "" {
		logoFact = "以参考图实际可见为准"
	}
	if strings.TrimSpace(productTextFact) == "" {
		productTextFact = "以参考图实际可见为准"
	}
	if len(verifiedViews) == 0 {
		verifiedViews = []string{"front"}
	}
	prompt := strings.NewReplacer(
		"{{item_name}}", sanitizeJdSkuNoiseForPrompt(sku.SkuName),
		"{{logo_fact}}", logoFact,
		"{{product_text_fact}}", productTextFact,
		"{{verified_views}}", strings.Join(verifiedViews, ", "),
		"{{has_back}}", strconv.FormatBool(hasBack),
		"{{label_mode}}", normalizeJdMultiviewLabelMode(labelMode),
	).Replace(tpl)

	images := []string{generatedDataURI}
	for i := 0; i < len(refImages) && i < 2; i++ {
		images = append(images, refImages[i])
	}
	resolved := s.resolveJdProjectAiConfig(projectKey)
	auditSiteID := resolved.PromptGenSiteID
	if auditSiteID == 0 {
		auditSiteID = resolved.ChatSiteID
	}
	temp := 0.1
	resp, err := aigateway.InvokeMultimodalChat(ctx, s.store, aigateway.ChatInvokeRequest{
		Model:        auditModel,
		Prompt:       prompt,
		Images:       images,
		Temperature:  &temp,
		MaxTokens:    1024,
		SiteID:       auditSiteID,
		ScopeType:    "project",
		ProjectKey:   projectKey,
		DisablePE:    true,
		CreatedBy:    actorName,
		OwnerSubject: jdOwnerSubjectFromContext(ctx),
	})
	if err != nil {
		return false, "", err
	}
	if resp == nil || strings.TrimSpace(resp.Content) == "" {
		return false, "", errors.New("VLM 成图终审返回空响应")
	}
	jsonText := extractJSONBlock(resp.Content)
	if start := strings.Index(jsonText, "{"); start >= 0 {
		if end := strings.LastIndex(jsonText, "}"); end > start {
			jsonText = jsonText[start : end+1]
		}
	}
	var res struct {
		Pass           bool     `json:"pass"`
		Issues         []string `json:"issues"`
		FixInstruction string   `json:"fixInstruction"`
	}
	if uErr := json.Unmarshal([]byte(jsonText), &res); uErr != nil {
		return false, "", fmt.Errorf("解析 VLM 成图终审 JSON 失败：%w", uErr)
	}
	if res.Pass {
		return true, "", nil
	}
	var msgParts []string
	if len(res.Issues) > 0 {
		msgParts = append(msgParts, "视觉核验问题："+strings.Join(res.Issues, "、"))
	}
	if fix := strings.TrimSpace(res.FixInstruction); fix != "" {
		msgParts = append(msgParts, "纠偏要求："+fix)
	}
	if len(msgParts) == 0 {
		msgParts = append(msgParts, "VLM 视觉终审判定未通过")
	}
	return false, strings.Join(msgParts, "；"), nil
}

// POST /api/jd/graphic/skus/{id}/multiview
func (s *Server) handleGenerateJdSkuMultiview(w http.ResponseWriter, r *http.Request) {
	s.generateJdSkuMultiviewByBiz(w, r, "graphic")
}

func (s *Server) generateJdSkuMultiviewByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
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
	var req jdMultiviewGenerateReq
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
	if !req.ReuseIfReady && sku.Multiview != nil && sku.Multiview.Status == "ready" {
		req.ForceRegeneratePrompt = true
	}

	resolved := s.resolveJdProjectAiConfig(projectKey)
	if resolved.HasRecord && !resolved.AiEnabled {
		if projectKey == "jd_video" {
			writeErr(w, http.StatusForbidden, "京东视频项目尚未开启 AI 效能服务")
		} else {
			writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
		}
		return
	}

	mvCtx := r.Context()
	if uid > 0 {
		mvCtx = withJdOwnerSubject(mvCtx, fmt.Sprintf("user:%d", uid))
	}
	labelMode := normalizeJdMultiviewLabelMode(req.LabelMode)
	willReuseReady := req.ReuseIfReady && isJdSkuMultiviewReady(*sku) && (labelMode == "" || sku.Multiview.LabelMode == labelMode)
	if !willReuseReady {
		desiredImageModel := s.pickJdMultiviewImageModelForProject(projectKey, resolved.MultiviewModel)
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(mvCtx, r, uid, desiredImageModel, resolved.MultiviewSiteID, nil, "")
		if qCode != 0 {
			writeErr(w, qCode, qMsg)
			return
		}
		defer releaseQuota()
		mvCtx = withJdQuotaAlreadyReserved(mvCtx)
		if forcedSiteID > 0 {
			mvCtx = withJdStrictSelfHostRoute(mvCtx, forcedSiteID, s.nonSelfHostSiteIDs())
		}
	}
	mv, err := s.GenerateOneJdSkuMultiview(mvCtx, *sku, req, actorName, extractClientIP(r))
	if err != nil {
		writeErr(w, quotaOrAiInvokeErrorStatus(err), err.Error())
		return
	}

	queryOrg := int64(0)
	if isSupplier {
		queryOrg = orgID
	}
	detail, _ := s.store.GetJdSkuPoolWithItemsByBiz(bizType, queryOrg, id, "")
	s.store.RecordBizLog(
		projectKey,
		orgID,
		orgName,
		uid,
		actorName,
		"生成16:9多视图",
		sku.SkuName,
		fmt.Sprintf("SKU=%s · 模型=%s · 视角=%s", sku.SkuID, mv.Model, strings.Join(mv.VerifiedViews, "/")),
	)
	writeOK(w, map[string]any{
		"multiview": mv,
		"detail":    detail,
	})
}

// GET /api/jd/graphic/skus/multiview-plan
func (s *Server) handlePlanJdSkuMultiview(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, _ := s.actorOrgScope(r)
	q := r.URL.Query()
	catLevel := normalizeJdMultiviewCategoryLevel(q.Get("categoryLevel"))
	perLimit := defaultJdMultiviewPerCategoryLimit
	if v, err := strconv.Atoi(strings.TrimSpace(q.Get("perCategoryLimit"))); err == nil && v > 0 {
		perLimit = v
	}
	onlyFiltered := true
	if raw := strings.TrimSpace(q.Get("onlyFiltered")); raw != "" {
		onlyFiltered = raw != "0" && strings.ToLower(raw) != "false"
	}

	list, err := s.store.ListJdSkuPoolFiltered(
		orgID,
		strings.TrimSpace(q.Get("assignDate")),
		strings.TrimSpace(q.Get("startDate")),
		strings.TrimSpace(q.Get("endDate")),
		strings.TrimSpace(q.Get("nodeKey")),
		strings.TrimSpace(q.Get("catL1")),
		strings.TrimSpace(q.Get("catL2")),
		strings.TrimSpace(q.Get("catL3")),
		strings.TrimSpace(q.Get("skillCluster")),
		"",
		"collected",
		strings.TrimSpace(q.Get("keyword")),
		0,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询商品池失败")
		return
	}

	plan := buildJdMultiviewPlan(list, catLevel, perLimit, onlyFiltered)
	writeOK(w, plan)
}

// GET /api/jd/graphic/skus/multiview-job
func (s *Server) handleGetJdMultiviewJob(w http.ResponseWriter, r *http.Request) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	writeOK(w, filterJdMultiviewJobSnapshotForOrg(s.getJdMultiviewJobState().snapshot(), orgID, isSupplier))
}

// POST /api/jd/graphic/skus/multiview-job/stop
func (s *Server) handleStopJdMultiviewJob(w http.ResponseWriter, r *http.Request) {
	s.stopJdMultiviewJobByBiz(w, r, "graphic")
}

func (s *Server) stopJdMultiviewJobByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	st := s.getJdMultiviewJobStateByBiz(bizType)
	st.mu.Lock()
	if st.status.Running {
		if !jdBatchJobOwnedByOrg(st.status.OrgID, orgID, isSupplier) {
			st.mu.Unlock()
			writeErr(w, http.StatusForbidden, "无权停止其他机构的批量多视图任务")
			return
		}
		if st.cancel != nil {
			if st.status.StopReason == "" {
				st.status.StopReason = "操作员手动停止批量生成多视图"
			}
			st.cancel()
		}
	}
	st.mu.Unlock()
	writeOK(w, filterJdMultiviewJobSnapshotForOrg(st.snapshot(), orgID, isSupplier))
}

// POST /api/jd/graphic/skus/multiview-job
func (s *Server) handleStartJdMultiviewJob(w http.ResponseWriter, r *http.Request) {
	s.startJdMultiviewJobByBiz(w, r, "graphic")
}

func (s *Server) startJdMultiviewJobByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	projectKey := "jd_graphic"
	if bizType == "video" {
		projectKey = "jd_video"
	}
	var req jdMultiviewJobStartReq
	_ = decodeJSON(r, &req)
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier && orgID <= 0 {
		writeErr(w, http.StatusForbidden, "当前供应商账号未绑定有效机构")
		return
	}

	resolved := s.resolveJdProjectAiConfig(projectKey)
	if resolved.HasRecord && !resolved.AiEnabled {
		if projectKey == "jd_video" {
			writeErr(w, http.StatusForbidden, "京东视频项目尚未开启 AI 效能服务")
		} else {
			writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
		}
		return
	}
	imageModel := s.pickJdMultiviewImageModelForProject(projectKey, resolved.MultiviewModel)
	promptGenModel := s.pickJdMultiviewVlmModelForProject(projectKey, resolved.PromptGenModel)
	if qCode, qMsg, _, releasePre := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, imageModel, resolved.MultiviewSiteID, nil, ""); qCode != 0 {
		writeErr(w, qCode, qMsg)
		return
	} else {
		releasePre()
	}

	catLevel := normalizeJdMultiviewCategoryLevel(req.CategoryLevel)
	perLimit := req.PerCategoryLimit
	if perLimit <= 0 {
		perLimit = defaultJdMultiviewPerCategoryLimit
	}
	onlyFiltered := true
	if req.OnlyFiltered != nil {
		onlyFiltered = *req.OnlyFiltered
	}
	labelMode := normalizeJdMultiviewLabelMode(req.LabelMode)
	concurrency := req.Concurrency
	if concurrency <= 0 {
		concurrency = defaultJdMultiviewConcurrency
	}
	if concurrency > maxJdMultiviewConcurrency {
		concurrency = maxJdMultiviewConcurrency
	}

	var targets []model.JdSkuPoolItem
	var categoriesCount int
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
			if isSupplier && (orgID <= 0 || it.OrgID != orgID) {
				continue
			}
			if idSet[it.ID] && len(store.EffectiveJdSkuImages(&it)) > 0 && !store.IsJdSkuImageFilterSalvage(it) {
				if !req.ForceRegeneratePrompt && isJdSkuMultiviewReady(it) {
					continue
				}
				targets = append(targets, it)
			}
		}
		categoriesCount = 1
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
			0,
		)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "查询已采集 SKU 列表失败")
			return
		}
		if isSupplier {
			filteredList := make([]model.JdSkuPoolItem, 0, len(list))
			for _, it := range list {
				if orgID > 0 && it.OrgID == orgID {
					filteredList = append(filteredList, it)
				}
			}
			list = filteredList
		}
		plan := buildJdMultiviewPlan(list, catLevel, perLimit, onlyFiltered)
		categoriesCount = plan.CategoriesCount
		byID := make(map[int64]model.JdSkuPoolItem, len(list))
		for _, it := range list {
			byID[it.ID] = it
		}
		for _, id := range plan.PlannedIDs {
			if it, ok := byID[id]; ok {
				targets = append(targets, it)
			}
		}
	}

	if len(targets) == 0 {
		writeErr(w, http.StatusBadRequest, "当前筛选范围内没有需要生成 16:9 多视图的 SKU（已生满每类目限额或尚无已筛就绪图）")
		return
	}

	st := s.getJdMultiviewJobStateByBiz(bizType)
	st.mu.Lock()
	if st.status.Running {
		if !jdBatchJobOwnedByOrg(st.status.OrgID, orgID, isSupplier) {
			st.mu.Unlock()
			writeErr(w, http.StatusConflict, "当前系统已有其他批量多视图任务正在运行，请稍后再试")
			return
		}
		snap := st.status
		snap.CurrentSkus = append([]string(nil), st.status.CurrentSkus...)
		snap.Failures = append([]jdMultiviewJobFailure(nil), st.status.Failures...)
		st.mu.Unlock()
		writeOK(w, snap)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	scopeParts := []string{fmt.Sprintf("按 %s 每类目最多 %d 条", catLevel, perLimit)}
	if strings.TrimSpace(req.AssignDate) != "" {
		scopeParts = append(scopeParts, req.AssignDate)
	}
	if strings.TrimSpace(req.CatL2) != "" {
		scopeParts = append(scopeParts, req.CatL2)
	}
	if strings.TrimSpace(req.CatL3) != "" {
		scopeParts = append(scopeParts, req.CatL3)
	}
	now := time.Now().UnixMilli()
	st.cancel = cancel
	st.activeSkus = make(map[string]bool)
	st.status = jdMultiviewJobStatus{
		JobID:                fmt.Sprintf("mv_%d", now),
		OrgID:                orgID,
		Running:              true,
		ScopeLabel:           strings.Join(scopeParts, " / "),
		CategoryLevel:        catLevel,
		PerCategoryLimit:     perLimit,
		LabelMode:            labelMode,
		Model:                imageModel,
		PromptModel:          promptGenModel,
		Concurrency:          concurrency,
		EffectiveConcurrency: concurrency,
		Total:                len(targets),
		CurrentSkus:          make([]string, 0),
		CategoriesCount:      categoriesCount,
		StartedAt:            now,
		Failures:             make([]jdMultiviewJobFailure, 0),
	}
	initialSnap := st.status
	initialSnap.CurrentSkus = append([]string(nil), st.status.CurrentSkus...)
	initialSnap.Failures = append([]jdMultiviewJobFailure(nil), st.status.Failures...)
	st.mu.Unlock()

	clientIP := extractClientIP(r)
	go func() {
		defer cancel()
		s.runJdMultiviewJobForProject(ctx, st, projectKey, targets, req, uid, orgID, orgName, actorName, clientIP)
	}()
	writeOK(w, initialSnap)
}

func (s *Server) runJdMultiviewJobForProject(
	ctx context.Context,
	st *jdMultiviewJobState,
	projectKey string,
	targets []model.JdSkuPoolItem,
	req jdMultiviewJobStartReq,
	uid int64,
	orgID int64,
	orgName string,
	actorName string,
	clientIP string,
) {
	if strings.TrimSpace(projectKey) == "" {
		projectKey = "jd_graphic"
	}
	defer func() {
		st.mu.Lock()
		st.status.Running = false
		st.status.FinishedAt = time.Now().UnixMilli()
		st.status.CurrentSkus = make([]string, 0)
		st.activeSkus = make(map[string]bool)
		st.cancel = nil
		finalSnap := st.status
		st.mu.Unlock()

		s.store.RecordBizLog(
			projectKey,
			orgID,
			orgName,
			uid,
			actorName,
			"批量生成16:9多视图",
			finalSnap.ScopeLabel,
			fmt.Sprintf("计划%d / 成功%d / 失败%d", finalSnap.Total, finalSnap.Succeeded, finalSnap.Failed),
		)
	}()

	var cursor atomic.Int64
	var wg sync.WaitGroup
	targetConcurrency := st.snapshot().Concurrency
	if targetConcurrency <= 0 {
		targetConcurrency = defaultJdMultiviewConcurrency
	}
	gate := newJdAdaptiveConcurrencyGate(targetConcurrency)

	workers := targetConcurrency
	if workers > len(targets) {
		workers = len(targets)
	}
	if workers <= 0 {
		workers = 1
	}

	genReq := jdMultiviewGenerateReq{
		LabelMode:             req.LabelMode,
		KeepWearer:            req.KeepWearer,
		ForceRegeneratePrompt: req.ForceRegeneratePrompt,
	}

	syncGateStatus := func() {
		curLim, tCnt, tNote := gate.Snapshot()
		st.status.EffectiveConcurrency = curLim
		st.status.ThrottleCount = tCnt
		st.status.ThrottleNote = tNote
	}

	setActiveSku := func(label string, active bool) {
		if active {
			st.activeSkus[label] = true
		} else {
			delete(st.activeSkus, label)
		}
		curList := make([]string, 0, len(st.activeSkus))
		for k := range st.activeSkus {
			curList = append(curList, k)
		}
		sort.Strings(curList)
		st.status.CurrentSkus = curList
	}

	const maxRetryAttempts = 2

	for wIdx := 0; wIdx < workers; wIdx++ {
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
				sku := targets[idx]
				label := sku.SkuID
				if strings.TrimSpace(sku.SkuName) != "" {
					runes := []rune(strings.TrimSpace(sku.SkuName))
					if len(runes) > 12 {
						label += " " + string(runes[:12]) + "…"
					} else {
						label += " " + string(runes)
					}
				}

				execState := &jdMultiviewExecState{}
				var finalErr error

				for attempt := 0; attempt <= maxRetryAttempts; attempt++ {
					if !gate.Acquire(ctx) {
						return
					}

					st.mu.Lock()
					setActiveSku(label, true)
					syncGateStatus()
					st.mu.Unlock()

					itemCtx := ctx
					if uid > 0 {
						itemCtx = withJdOwnerSubject(itemCtx, fmt.Sprintf("user:%d", uid))
					}
					_, err, postSubmitTransient := s.generateOneJdSkuMultiviewTracked(itemCtx, sku, genReq, actorName, clientIP, execState)

					if err == nil {
						gate.OnSuccess()
						st.mu.Lock()
						syncGateStatus()
						setActiveSku(label, false)
						st.mu.Unlock()
						gate.Release()
						finalErr = nil
						break
					}

					finalErr = err
					if isAiHardQuotaError(err.Error()) || isSkillDisabledOrForbiddenErr(err) {
						st.mu.Lock()
						syncGateStatus()
						setActiveSku(label, false)
						st.mu.Unlock()
						gate.Release()
						break
					}

					_, isTransient := isJdAdaptiveBackoffErr(err)
					if isTransient {
						gate.OnProblem(err)
					}
					st.mu.Lock()
					syncGateStatus()
					setActiveSku(label, false)
					st.mu.Unlock()
					gate.Release()

					canRetry := isTransient && attempt < maxRetryAttempts && (!execState.Submitted || postSubmitTransient)
					if !canRetry {
						break
					}
					backoff := time.Duration(2+attempt) * time.Second
					if backoff > 4*time.Second {
						backoff = 4 * time.Second
					}
					select {
					case <-ctx.Done():
						return
					case <-time.After(backoff):
					}
				}

				st.mu.Lock()
				syncGateStatus()
				setActiveSku(label, false)
				st.status.Done++
				if finalErr != nil {
					st.status.Failed++
					if len(st.status.Failures) < 100 {
						st.status.Failures = append(st.status.Failures, jdMultiviewJobFailure{
							ID:    sku.ID,
							SkuID: sku.SkuID,
							Error: finalErr.Error(),
						})
					}
					if isAiHardQuotaError(finalErr.Error()) || isSkillDisabledOrForbiddenErr(finalErr) {
						if st.status.StopReason == "" {
							st.status.StopReason = finalErr.Error()
						}
						if st.cancel != nil {
							st.cancel()
						}
					}
				} else {
					st.status.Succeeded++
				}
				st.mu.Unlock()
			}
		}()
	}
	wg.Wait()
}

// recoverStuckJdMultiviewsOnStartup 在服务启动时把遗留的 generating 多视图标记为可重试失败态，完整保留 TaskID 以便 0 元断点续传。
func (s *Server) recoverStuckJdMultiviewsOnStartup() {
	if s == nil || s.store == nil {
		return
	}
	items, err := s.store.ListAllJdSkuMultiviews()
	if err != nil {
		return
	}
	recovered := 0
	now := time.Now().UnixMilli()
	for _, it := range items {
		if it.Multiview == nil || !strings.EqualFold(strings.TrimSpace(it.Multiview.Status), "generating") {
			continue
		}
		mv := *it.Multiview
		mv.Status = "failed"
		mv.Error = "服务重启导致多视图任务中断，可点击多视图重试继续（已出图任务自动断点续传，不重复计费）"
		mv.UpdatedAt = now
		if uErr := s.store.UpdateJdSkuMultiview(it.ID, &mv); uErr == nil {
			recovered++
		}
	}
	if recovered > 0 {
		log.Printf("[jd_multiview] 启动自动恢复 %d 个遗留 generating 多视图记录为可断点续传 failed 状态", recovered)
	}
}
