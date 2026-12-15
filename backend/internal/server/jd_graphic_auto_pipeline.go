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
	"image/jpeg"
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
	"time"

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
	SlotStrategy       string        `json:"slotStrategy"`
	AspectRatio        string        `json:"aspectRatio"`
	ImageModel         string        `json:"imageModel"`
	PreferredRecipeUID string        `json:"preferredRecipeUid,omitempty"`
	StrictSelfHost     bool          `json:"strictSelfHost"`
	ForceRegenerate    bool          `json:"forceRegenerate"`
	ImageSem           chan struct{} `json:"-"`
}

type jdOwnerSubjectCtxKey struct{}

type jdPostResolvedRouteCtxKey struct{}

type jdPostImageRoute struct {
	imageModel          string
	targetSiteID        int64
	unitPriceRMB        float64
	costRouteReason     string
	minGenArea          *int
	strictSelfHost      bool // 生图阶段锁定自建站点（包含用户显式 req.StrictSelfHost 或 0 额度强切）
	quotaForcedSelfHost bool // 仅因 0 额度触发配额门禁强切自建时为 true，用于阻断下游商业 VLM/文案穿透
	baseExcludedSites   []int64
}

func withJdOwnerSubject(ctx context.Context, ownerSubject string) context.Context {
	subj := strings.TrimSpace(ownerSubject)
	if subj == "" {
		return ctx
	}
	return context.WithValue(ctx, jdOwnerSubjectCtxKey{}, subj)
}

func jdOwnerSubjectFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(jdOwnerSubjectCtxKey{}).(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func withJdPostResolvedRoute(ctx context.Context, route jdPostImageRoute) context.Context {
	return context.WithValue(ctx, jdPostResolvedRouteCtxKey{}, route)
}

func jdPostResolvedRouteFromContext(ctx context.Context) (jdPostImageRoute, bool) {
	if ctx == nil {
		return jdPostImageRoute{}, false
	}
	v, ok := ctx.Value(jdPostResolvedRouteCtxKey{}).(jdPostImageRoute)
	return v, ok
}

func normalizeJdPostRunMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "single") {
		return "single"
	}
	return "grid"
}

func (s *Server) resolveJdPostImageModelRoute(
	ctx context.Context,
	req JdAutoGeneratePostReq,
	resolved resolvedJdGraphicAiConfig,
	runMode string,
) (jdPostImageRoute, int, error) {
	wantModel := strings.TrimSpace(req.ImageModel)
	if wantModel == "" {
		wantModel = strings.TrimSpace(resolved.ImageModel)
	}
	var route jdPostImageRoute
	route.strictSelfHost = req.StrictSelfHost
	if req.StrictSelfHost || strings.EqualFold(wantModel, "minimax-h3-image") {
		selfSite, probeMsg := s.findLiveSelfHostMiniMaxSite(ctx)
		if selfSite != nil {
			route.imageModel = "minimax-h3-image"
			route.targetSiteID = selfSite.ID
			area := 1024
			route.minGenArea = &area
		} else if req.StrictSelfHost {
			return jdPostImageRoute{}, http.StatusServiceUnavailable, fmt.Errorf("已锁定仅自建 MiniMax-H3-Image（strictSelfHost=true），当前隧道未连通：%s", probeMsg)
		} else {
			route.imageModel = s.pickJdPostImageModel("gpt-image-2")
		}
	} else if !req.StrictSelfHost && runMode == "grid" && strings.TrimSpace(req.ImageModel) == "" && strings.EqualFold(resolved.CostRoutingMode, "cheapest_ready") && s.store != nil {
		// 显式开启按渠道最低单价路由时，才在候选池中按单价升序优选（默认 primary_failover 严格以主力模型 gpt-image-2 优先）
		sites, _ := s.store.ListAiProviderSites(true)
		catalog, _ := s.store.ListAiModels()
		rctx := aigateway.RouteMatchContext{ProjectKey: "jd_graphic", TokenIsolationMode: resolved.TokenIsolationMode}
		if best, _, ok := aigateway.SelectCostAwareImageRoute(sites, catalog, resolved.CandidateImageModels, rctx); ok {
			route.imageModel = best.ModelID
			route.targetSiteID = best.SiteID
			route.unitPriceRMB = best.UnitPriceRMB
			route.costRouteReason = fmt.Sprintf("按单价优选：%s@%s (¥%.2f)", best.ModelID, best.SiteName, best.UnitPriceRMB)
		} else {
			route.imageModel = s.pickJdPostImageModel(resolved.ImageModel)
		}
	} else if wantModel == "" || wantModel == "auto" {
		if runMode == "grid" {
			// 4K 四宫格净切为 4 张 1440×1920 成图，跳过 1024 自建分流并直取高分辨率网关模型
			route.imageModel = s.pickJdPostImageModel(resolved.ImageModel)
		} else if selfSite, _ := s.findLiveSelfHostMiniMaxSite(ctx); selfSite != nil {
			route.imageModel = "minimax-h3-image"
			route.targetSiteID = selfSite.ID
			area := 1024
			route.minGenArea = &area
		} else {
			route.imageModel = s.pickJdPostImageModel(resolved.ImageModel)
		}
	} else {
		route.imageModel = s.pickJdPostImageModel(wantModel)
	}

	// 若未显式指定 imageModel 且运行在 4K 四宫格模式，将默认 -2k 模型自动升档为同系列 -4k（仅当 -4k 已启用就绪时生效）
	if runMode == "grid" && !req.StrictSelfHost && strings.TrimSpace(req.ImageModel) == "" {
		lowModel := strings.ToLower(strings.TrimSpace(route.imageModel))
		if strings.HasSuffix(lowModel, "-2k") && len(route.imageModel) > 3 {
			cand4K := route.imageModel[:len(route.imageModel)-3] + "-4k"
			promoted := s.pickJdPostImageModel(cand4K)
			if strings.EqualFold(promoted, cand4K) {
				route.imageModel = promoted
			}
		}
	}
	if route.targetSiteID == 0 && !route.strictSelfHost && resolved.ImageSiteID > 0 {
		route.targetSiteID = resolved.ImageSiteID
	}
	return route, http.StatusOK, nil
}

func (s *Server) prepareJdPostImageRouteAndQuota(
	ctx context.Context,
	req JdAutoGeneratePostReq,
	resolved resolvedJdGraphicAiConfig,
	runMode string,
	uid int64,
) (jdPostImageRoute, func(), int, error) {
	noop := func() {}
	route, status, err := s.resolveJdPostImageModelRoute(ctx, req, resolved, runMode)
	if err != nil {
		return jdPostImageRoute{}, noop, status, err
	}
	if uid > 0 {
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(ctx, nil, uid, route.imageModel, route.targetSiteID, nil, "")
		if qCode != 0 {
			return jdPostImageRoute{}, noop, qCode, quotaErrorForCode(qCode, qMsg)
		}
		if forcedSiteID > 0 {
			// 0 额度用户仅放行实时连通的自建站点，强制覆写目标站点并封堵后续重试与下游商业 VLM/文案的穿透扣费路径
			route.targetSiteID = forcedSiteID
			route.strictSelfHost = true
			route.quotaForcedSelfHost = true
			route.baseExcludedSites = s.nonSelfHostSiteIDs()
		}
		return route, releaseQuota, http.StatusOK, nil
	}
	return route, noop, http.StatusOK, nil
}

type jdAutoGeneratePostReq = JdAutoGeneratePostReq

var (
	skuAutoSlotMu        sync.Mutex
	skuInFlightAutoSlots = make(map[int64]map[int]time.Time)
)

func reserveAutoSlotIndex(skuPoolID int64, usedSlots map[int]bool, maxCount int) int {
	skuAutoSlotMu.Lock()
	defer skuAutoSlotMu.Unlock()
	now := time.Now()
	inFlight := skuInFlightAutoSlots[skuPoolID]
	for s, exp := range inFlight {
		if now.After(exp) {
			delete(inFlight, s)
		}
	}
	for sIdx := 1; sIdx <= maxCount; sIdx++ {
		if !usedSlots[sIdx] && (inFlight == nil || inFlight[sIdx].IsZero()) {
			if skuInFlightAutoSlots[skuPoolID] == nil {
				skuInFlightAutoSlots[skuPoolID] = make(map[int]time.Time)
			}
			skuInFlightAutoSlots[skuPoolID][sIdx] = now.Add(15 * time.Minute)
			return sIdx
		}
	}
	return 0
}

func isAutoSlotInFlight(skuPoolID int64, slotIndex int) bool {
	if skuPoolID <= 0 || slotIndex <= 0 {
		return false
	}
	skuAutoSlotMu.Lock()
	defer skuAutoSlotMu.Unlock()
	inFlight := skuInFlightAutoSlots[skuPoolID]
	if inFlight == nil {
		return false
	}
	exp, ok := inFlight[slotIndex]
	if !ok || exp.IsZero() {
		return false
	}
	if time.Now().After(exp) {
		delete(inFlight, slotIndex)
		if len(inFlight) == 0 {
			delete(skuInFlightAutoSlots, skuPoolID)
		}
		return false
	}
	return true
}

func tryMarkAutoSlotInFlight(skuPoolID int64, slotIndex int) bool {
	if skuPoolID <= 0 || slotIndex <= 0 {
		return false
	}
	now := time.Now()
	skuAutoSlotMu.Lock()
	defer skuAutoSlotMu.Unlock()
	inFlight := skuInFlightAutoSlots[skuPoolID]
	if inFlight != nil {
		if exp, ok := inFlight[slotIndex]; ok && !exp.IsZero() {
			if now.Before(exp) {
				return false
			}
			delete(inFlight, slotIndex)
		}
	} else {
		inFlight = make(map[int]time.Time)
		skuInFlightAutoSlots[skuPoolID] = inFlight
	}
	inFlight[slotIndex] = now.Add(15 * time.Minute)
	return true
}

func markAutoSlotInFlight(skuPoolID int64, slotIndex int) {
	if skuPoolID <= 0 || slotIndex <= 0 {
		return
	}
	skuAutoSlotMu.Lock()
	if skuInFlightAutoSlots[skuPoolID] == nil {
		skuInFlightAutoSlots[skuPoolID] = make(map[int]time.Time)
	}
	skuInFlightAutoSlots[skuPoolID][slotIndex] = time.Now().Add(15 * time.Minute)
	skuAutoSlotMu.Unlock()
}

func releaseAutoSlotInFlight(skuPoolID int64, slotIndex int) {
	if skuPoolID <= 0 || slotIndex <= 0 {
		return
	}
	skuAutoSlotMu.Lock()
	if m := skuInFlightAutoSlots[skuPoolID]; m != nil {
		delete(m, slotIndex)
		if len(m) == 0 {
			delete(skuInFlightAutoSlots, skuPoolID)
		}
	}
	skuAutoSlotMu.Unlock()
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
	if err != nil || sku == nil || store.NormalizeJdSkuBizType(sku.BizType) != "graphic" {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && sku.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的 SKU")
		return
	}
	ctx := r.Context()
	if uid > 0 {
		ctx = withJdOwnerSubject(ctx, fmt.Sprintf("user:%d", uid))
		resolved := s.resolveJdGraphicAiConfig()
		if resolved.HasRecord && !resolved.AiEnabled {
			writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
			return
		}
		runMode := normalizeJdPostRunMode(req.Mode)
		route, releaseQuota, rStatus, rErr := s.prepareJdPostImageRouteAndQuota(ctx, req, resolved, runMode, uid)
		if rErr != nil {
			writeErr(w, rStatus, rErr.Error())
			return
		}
		defer releaseQuota()
		ctx = withJdQuotaAlreadyReserved(ctx)
		if route.quotaForcedSelfHost && route.targetSiteID > 0 {
			ctx = withJdStrictSelfHostRoute(ctx, route.targetSiteID, route.baseExcludedSites)
		}
		ctx = withJdPostResolvedRoute(ctx, route)
	}
	res, status, gErr := s.GenerateOneJdSkuPost(ctx, *sku, req, uid, orgID, orgName, actorName, extractClientIP(r), isSupplier)
	if gErr != nil {
		writeErr(w, status, gErr.Error())
		return
	}
	writeOK(w, res)
}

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

	var ownerSubject string
	if uid > 0 {
		ownerSubject = fmt.Sprintf("user:%d", uid)
		ctx = withJdOwnerSubject(ctx, ownerSubject)
	}
	runMode := normalizeJdPostRunMode(req.Mode)
	route, hasPrecheckedRoute := jdPostResolvedRouteFromContext(ctx)
	if !hasPrecheckedRoute {
		var rStatus int
		var rErr error
		var releaseQuota func()
		route, releaseQuota, rStatus, rErr = s.prepareJdPostImageRouteAndQuota(ctx, req, resolved, runMode, uid)
		if rErr != nil {
			return nil, rStatus, rErr
		}
		defer releaseQuota()
		ctx = withJdQuotaAlreadyReserved(ctx)
		if route.quotaForcedSelfHost && route.targetSiteID > 0 {
			ctx = withJdStrictSelfHostRoute(ctx, route.targetSiteID, route.baseExcludedSites)
		}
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
	slotIndex := req.SlotIndex
	var replaceRejectedItem *model.JdContentItem
	if slotIndex <= 0 {
		usedSlots := make(map[int]bool, len(preDetail.Item.Items))
		for _, it := range preDetail.Item.Items {
			if it.SlotIndex >= 1 && it.SlotIndex <= 5 {
				usedSlots[it.SlotIndex] = true
			}
		}
		slotIndex = reserveAutoSlotIndex(sku.ID, usedSlots, maxCount)
		if slotIndex <= 0 {
			for i := range preDetail.Item.Items {
				if strings.EqualFold(strings.TrimSpace(preDetail.Item.Items[i].AuditStatus), "rejected") {
					itCopy := preDetail.Item.Items[i]
					candSlot := itCopy.SlotIndex
					if candSlot < 1 || candSlot > maxCount {
						for sCand := 1; sCand <= maxCount; sCand++ {
							if !usedSlots[sCand] && !isAutoSlotInFlight(sku.ID, sCand) {
								candSlot = sCand
								break
							}
						}
					}
					if candSlot >= 1 && candSlot <= maxCount && !isAutoSlotInFlight(sku.ID, candSlot) && tryMarkAutoSlotInFlight(sku.ID, candSlot) {
						replaceRejectedItem = &itCopy
						slotIndex = candSlot
						break
					}
				}
			}
		}
		if slotIndex <= 0 {
			if len(preDetail.Item.Items) >= maxCount {
				return nil, http.StatusBadRequest, fmt.Errorf("该 SKU 已达最大可制作篇数上限（%d 篇），且无空闲或可重生成的已驳回槽位", maxCount)
			}
			return nil, http.StatusConflict, errors.New("当前 SKU 剩余可生成槽位均正在并发制作中，请稍后再试")
		}
	} else {
		if slotIndex > maxCount {
			return nil, http.StatusBadRequest, fmt.Errorf("指定槽位（%d）超出该 SKU 最大制作上限（%d 篇）", slotIndex, maxCount)
		}
		if !tryMarkAutoSlotInFlight(sku.ID, slotIndex) {
			return nil, http.StatusConflict, fmt.Errorf("当前 SKU 槽位 %d 正在并发制作中，请稍后再试", slotIndex)
		}
		for i := range preDetail.Item.Items {
			if preDetail.Item.Items[i].SlotIndex == slotIndex &&
				strings.EqualFold(strings.TrimSpace(preDetail.Item.Items[i].AuditStatus), "rejected") {
				itCopy := preDetail.Item.Items[i]
				replaceRejectedItem = &itCopy
				break
			}
		}
	}
	defer func() {
		releaseAutoSlotInFlight(sku.ID, slotIndex)
		releaseSkuRecipeSlot(sku.ID, slotIndex)
	}()
	if slotIndex > maxCount {
		return nil, http.StatusBadRequest, fmt.Errorf("指定槽位（%d）超出该 SKU 最大制作上限（%d 篇）", slotIndex, maxCount)
	}
	effectiveCount := len(preDetail.Item.Items)
	if replaceRejectedItem != nil {
		effectiveCount--
	}
	if effectiveCount >= maxCount {
		return nil, http.StatusBadRequest, fmt.Errorf("该 SKU 已达最大可制作篇数上限（%d 篇），请勿重复生成", maxCount)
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
			return nil, quotaOrAiInvokeErrorStatus(mvErr), errors.New("自动补全 16:9 多视图失败：" + mvErr.Error())
		}
		mv = *built
		sku.Multiview = built
	}

	// 1. 严格仅取 sku.Multiview.URL 作为物理事实锚点（优先直读本地热缓存文件，缺失或不可读时再回退远端下载）
	var mvRaw []byte
	if mvLocalPath := s.EnsureJdSkuMultiviewLocal(ctx, sku.ID, mv.URL); mvLocalPath != "" {
		if data, rErr := os.ReadFile(mvLocalPath); rErr == nil && len(data) > 0 {
			mvRaw = data
		}
	}
	if len(mvRaw) == 0 {
		if loaded, _, lErr := s.loadJdCandidateImage(ctx, sku.ID, mv.URL); lErr == nil && len(loaded) > 0 {
			mvRaw = loaded
		}
	}
	if len(mvRaw) == 0 {
		return nil, http.StatusBadRequest, errors.New("无法读取 16:9 多视图档案板文件，请重新生成多视图后再试")
	}
	mvMime := http.DetectContentType(mvRaw)
	if !strings.HasPrefix(mvMime, "image/") {
		mvMime = "image/png"
	}
	mvRef := "data:" + mvMime + ";base64," + base64.StdEncoding.EncodeToString(mvRaw)

	// 2. 通过「图文Prompt编排」Skill + 系统视觉资产库快照构建四宫格/单镜头输入（默认 grid 4K 四宫格净切）
	useVisualAssets := true
	if req.UseVisualAssets != nil {
		useVisualAssets = *req.UseVisualAssets
	}
	orchCtx := withJdSlotStrategyOverride(ctx, req.SlotStrategy)
	if prefUID := strings.TrimSpace(req.PreferredRecipeUID); prefUID != "" {
		orchCtx = withJdPreferredRecipeUID(orchCtx, prefUID)
	}
	orchResult := s.orchestrateJdPostWithSkill(orchCtx, sku, mv, mvRaw, mvRef, slotIndex, useVisualAssets, req.PromptSkillID, runMode, req.EnvMode, false)
	if orchResult.QuotaStatusCode != 0 {
		return nil, orchResult.QuotaStatusCode, errors.New(orchResult.QuotaError)
	}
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

	// 3. 绘图模型与自建 MiniMax 路由（已于前置额度校验阶段统一解析）
	imageModel := route.imageModel
	targetSiteID := route.targetSiteID
	minGenArea := route.minGenArea
	baseExcludedSites := route.baseExcludedSites

	resParam := firstNonEmptySkillText(strings.TrimSpace(resolved.ImageResolution), "2K")
	lowImgModelForRes := strings.ToLower(imageModel)
	if strings.HasSuffix(lowImgModelForRes, "-8k") {
		resParam = "8K"
	} else if strings.HasSuffix(lowImgModelForRes, "-2k") || (aigateway.IsSeedream55Model(imageModel) && strings.Contains(lowImgModelForRes, "flash")) {
		resParam = "2K"
	} else if strings.HasSuffix(lowImgModelForRes, "-4k") || aigateway.IsGptImageModel(imageModel) || runMode == "grid" {
		resParam = "4K"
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

	stagingDir := filepath.Join(s.store.DataDir(), "jd", "_staging", fmt.Sprintf("sku_%d_slot_%d", sku.ID, slotIndex))
	type jdPostStagingMeta struct {
		ImageModel            string    `json:"image_model"`
		RunMode               string    `json:"run_mode"`
		RouteMode             string    `json:"route_mode"`
		PromptHash            string    `json:"prompt_hash,omitempty"`
		TaskIDs               [4]string `json:"task_ids"`
		PrimaryTaskID         string    `json:"primary_task_id"`
		ShotPersonaRefSources [4]string `json:"shot_persona_ref_sources"`
		StageAAnchorShot      int       `json:"stage_a_anchor_shot,omitempty"`
		CreatedAtUnix         int64     `json:"created_at_unix"`
	}
	var loraScaleVal float64
	if recLoraScale != nil {
		loraScaleVal = *recLoraScale
	}
	promptHasher := sha256.New()
	_, _ = fmt.Fprintf(promptHasher, "%s|%s|%s|%t|%s|%d|%s|%s|%s|%.3f\n",
		runMode, imageModel, aspect, useVisualAssets, strings.TrimSpace(mv.URL),
		orchResult.SnapshotUpdatedAt, fusion.RouteMode, fusion.Prompt, recLoraName, loraScaleVal,
	)
	for _, sp := range orchResult.ShotsPlan {
		_, _ = fmt.Fprintf(promptHasher, "%d|%s|%s|%s|%s|%s\n",
			sp.ShotIndex, sp.PoseUID, sp.EnvUID, sp.Prompt, sp.LiveOriginPrompt, sp.LiveAnchorPrompt,
		)
	}
	stagingPromptHash := hex.EncodeToString(promptHasher.Sum(nil))

	var stageAAnchorBytes []byte
	var gridMasterBytes []byte
	var gridMasterSize string
	stageAAnchorShot := 0
	stagingReused := false
	if !req.ForceRegenerate {
		if rawMeta, mErr := os.ReadFile(filepath.Join(stagingDir, "staging_meta.json")); mErr == nil {
			var sm jdPostStagingMeta
			if json.Unmarshal(rawMeta, &sm) == nil &&
				sm.ImageModel == imageModel &&
				sm.RunMode == runMode &&
				sm.PromptHash != "" &&
				sm.PromptHash == stagingPromptHash &&
				time.Since(time.Unix(sm.CreatedAtUnix, 0)) <= 12*time.Hour {
				allPanelsOK := true
				var cachedPanels [4][]byte
				for i := 0; i < 4; i++ {
					pBytes, pErr := os.ReadFile(filepath.Join(stagingDir, fmt.Sprintf("%02d.jpg", i+1)))
					if pErr != nil || len(pBytes) <= 1024 {
						allPanelsOK = false
						break
					}
					cachedPanels[i] = pBytes
				}
				if allPanelsOK {
					panels = cachedPanels
					taskIDs = sm.TaskIDs
					primaryTaskID = sm.PrimaryTaskID
					shotPersonaRefSources = sm.ShotPersonaRefSources
					stageAAnchorShot = sm.StageAAnchorShot
					if ab, aErr := os.ReadFile(filepath.Join(stagingDir, "live_face_anchor.jpg")); aErr == nil && len(ab) > 256 {
						stageAAnchorBytes = ab
					}
					if strings.TrimSpace(sm.RouteMode) != "" {
						fusion.RouteMode = sm.RouteMode
					}
					if runMode == "single" {
						for i := 0; i < len(orchResult.ShotsPlan) && i < 4; i++ {
							src := strings.TrimSpace(shotPersonaRefSources[i])
							var alignedPrompt string
							switch {
							case src == "stage_a_live_origin":
								alignedPrompt = firstNonEmptySkillText(strings.TrimSpace(orchResult.ShotsPlan[i].LiveOriginPrompt), strings.TrimSpace(orchResult.ShotsPlan[i].Prompt))
							case strings.Contains(src, "live_anchor"):
								alignedPrompt = firstNonEmptySkillText(strings.TrimSpace(orchResult.ShotsPlan[i].LiveAnchorPrompt), strings.TrimSpace(orchResult.ShotsPlan[i].Prompt))
							default:
								alignedPrompt = strings.TrimSpace(orchResult.ShotsPlan[i].Prompt)
							}
							if alignedPrompt != "" {
								alignedPrompt = sanitizeAndAlignShotPromptRefs(alignedPrompt, orchResult.ShotsPlan[i].RefRoles)
								orchResult.ShotsPlan[i].Prompt = alignedPrompt
								if orchResult.SinglePrompts == nil {
									orchResult.SinglePrompts = make(map[string]string, 4)
								}
								orchResult.SinglePrompts[fmt.Sprintf("shot_%d", orchResult.ShotsPlan[i].ShotIndex)] = alignedPrompt
							}
						}
					}
					stagingReused = true
				}
			}
		}
	}

	var qaReport *JdClientQAReport
	var totalGridImageCostRMB float64
	var gridGenAttempts int
	var excludedRecipeUIDs []string
	var retryFromRecipeUID string
	var lastGridFailoverFromModel string
	var lastGridCircuitSkipped []string
	var lastGridUsedModel string

	isHybridSingleRoute := strings.EqualFold(fusion.RouteMode, "hybrid-single-3ref") || strings.EqualFold(fusion.RouteMode, "hybrid-single-2ref")
	if !stagingReused && isHybridSingleRoute && len(orchResult.SingleRepairPrompts) == 4 {
		// 实拍空镜单张满画质模式（hybrid_single）：已有 16:9 人物多视图，直接 4 路并发生成 2480x3312 单图
		var wgHybrid sync.WaitGroup
		var shotErrs [4]error
		var costMu sync.Mutex
		for idx := 0; idx < 4; idx++ {
			wgHybrid.Add(1)
			go func(shotIdx int) {
				defer wgHybrid.Done()
				if !acquireSem() {
					shotErrs[shotIdx] = ctx.Err()
					return
				}
				defer releaseSem()
				pRefs := make([]string, 0, 3)
				if mvRef != "" {
					pRefs = append(pRefs, mvRef)
				}
				var panelEmptyRef string
				if shotIdx < len(orchResult.EmptyPanelPaths) && strings.TrimSpace(orchResult.EmptyPanelPaths[shotIdx]) != "" {
					if st, sErr := os.Stat(orchResult.EmptyPanelPaths[shotIdx]); sErr == nil && !st.IsDir() {
						panelEmptyRef = orchResult.EmptyPanelPaths[shotIdx]
					}
				}
				if panelEmptyRef == "" && shotIdx < len(orchResult.EmptyPanelURLs) && isHTTPURL(orchResult.EmptyPanelURLs[shotIdx]) {
					panelEmptyRef = orchResult.EmptyPanelURLs[shotIdx]
				}
				if panelEmptyRef == "" {
					panelEmptyRef = orchResult.EmptyGridPath
				}
				if panelEmptyRef != "" {
					pRefs = append(pRefs, panelEmptyRef)
				}
				if strings.EqualFold(fusion.RouteMode, "hybrid-single-3ref") && strings.TrimSpace(orchResult.PersonaImagePath) != "" {
					pRefs = append(pRefs, orchResult.PersonaImagePath)
				}
				task, sErr := aigateway.SubmitImageGeneration(ctx, s.store, aigateway.ImageInvokeRequest{
					Model:              imageModel,
					Prompt:             sanitizeJdSafetyPromptTerms(orchResult.SingleRepairPrompts[shotIdx]),
					AspectRatio:        aspect,
					Resolution:         resParam,
					Size:               aigateway.ResolveJdFourGridImageSize(imageModel, aspect),
					Quality:            qualityParam,
					Refs:               pRefs,
					SiteID:             targetSiteID,
					ExcludeSiteIDs:     baseExcludedSites,
					StrictSelfHost:     route.strictSelfHost,
					ScopeType:          "project",
					ProjectKey:         "jd_graphic",
					DisablePE:          true,
					CreatedBy:          actorName,
					OwnerSubject:       ownerSubject,
					ClientIP:           clientIP,
					AllowLocalRefPaths: true,
					Extra: map[string]any{
						"asset_route_mode": fusion.RouteMode,
						"mode":             "hybrid_single",
						"shot_index":       shotIdx + 1,
						"recipe_uid":       orchResult.RecipeUID,
					},
				})
				var doneTask *model.AiTask
				if sErr == nil {
					doneTask, sErr = s.pollAiTaskUntilTerminal(ctx, task, 10*time.Minute)
				}
				if sErr != nil || doneTask == nil || len(doneTask.ResultURLs) == 0 {
					shotErrs[shotIdx] = fmt.Errorf("实拍单张第 %d 镜生图失败：%v", shotIdx+1, sErr)
					return
				}
				img, dErr := s.decodeImageFromGatewayURL(ctx, sku.ID, doneTask.ResultURLs[0])
				if dErr != nil {
					shotErrs[shotIdx] = fmt.Errorf("实拍单张第 %d 镜下载解码失败：%w", shotIdx+1, dErr)
					return
				}
				jpgBytes, rErr := resizeAndCropSingleImageTo3x4JPEG(img)
				if rErr != nil {
					shotErrs[shotIdx] = fmt.Errorf("实拍单张第 %d 镜缩放裁切失败：%w", shotIdx+1, rErr)
					return
				}
				if resolved.EnableSensorSoften {
					if decImg, _, decErr := image.Decode(bytes.NewReader(jpgBytes)); decErr == nil && decImg != nil {
						if soft, pErr := ApplyPhoneSensorMicroFilmWithOptions(decImg, SensorMicroFilmOptions{
							SensorPreset:      orchResult.SensorPreset,
							ModelName:         imageModel,
							ColorDNA:          orchResult.ColorDNA,
							HybridSceneAnchor: true,
						}, shotIdx); pErr == nil && len(soft) > 0 {
							jpgBytes = soft
						}
					}
				}
				panels[shotIdx] = jpgBytes
				taskIDs[shotIdx] = doneTask.TaskID
				costMu.Lock()
				if doneTask.EstimatedCostRMB > 0 {
					totalGridImageCostRMB += doneTask.EstimatedCostRMB
				} else if route.unitPriceRMB > 0 {
					totalGridImageCostRMB += route.unitPriceRMB
				}
				costMu.Unlock()
			}(idx)
		}
		wgHybrid.Wait()
		for idx := 0; idx < 4; idx++ {
			if shotErrs[idx] != nil {
				return nil, aiInvokeErrorStatus(shotErrs[idx]), shotErrs[idx]
			}
		}
		primaryTaskID = taskIDs[0]
		lastGridUsedModel = imageModel
		gridGenAttempts = 4
	} else if !stagingReused && runMode == "single" {
		shots := orchResult.ShotsPlan
		if len(shots) < 4 {
			fbPlans, _ := compileJdSingleShotFallbackPrompts(sku, mv, slotIndex, orchResult.BodyZone)
			for len(shots) < 4 {
				shots = append(shots, fbPlans[len(shots)])
			}
		}
		shots = shots[:4]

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

		anchorIdx := -1
		if useVisualAssets && orchResult.ProductMode != "object" {
			anchorIdx = electStageAAnchorShotIndex(shots)
		}

		var shotErrs [4]error
		var promptSyncMu sync.Mutex

		buildShotPoseAndEnvURI := func(shotIdx int) (string, string) {
			if !useVisualAssets {
				return "", ""
			}
			sp := shots[shotIdx]
			poseURI := ""
			poseAllowed := sp.UsePoseRef == nil || *sp.UsePoseRef
			if poseAllowed {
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
					if uri, pErr := fileToImageDataURI(posePath); pErr == nil {
						poseURI = uri
					}
				}
			}
			shotEnvURI := ""
			envAllowed := sp.UseEnvRef == nil || *sp.UseEnvRef
			if envAllowed {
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
			}
			return poseURI, shotEnvURI
		}

		runSingleShot := func(shotIdx int, stageMode string, liveAnchorURI string) error {
			sp := shots[shotIdx]
			shotRefs := make([]string, 0, 4)
			shotRefs = append(shotRefs, mvRef)
			personaRefSource := ""
			refRoles := []string{"multiview"}

			poseURI, shotEnvURI := buildShotPoseAndEnvURI(shotIdx)
			if stageMode == "stage_b_anchor" && liveAnchorURI != "" {
				shotRefs = append(shotRefs, liveAnchorURI)
				refRoles = append(refRoles, "persona")
				personaRefSource = fmt.Sprintf("shot_%d_live_anchor", anchorIdx+1)
			} else if stageMode == "stage_a_origin" {
				personaRefSource = "stage_a_live_origin"
			}
			if poseURI != "" {
				shotRefs = append(shotRefs, poseURI)
				refRoles = append(refRoles, "pose")
			}
			if shotEnvURI != "" {
				shotRefs = append(shotRefs, shotEnvURI)
				refRoles = append(refRoles, "env")
			}

			var shotPrompt string
			switch stageMode {
			case "stage_a_origin":
				shotPrompt = firstNonEmptySkillText(strings.TrimSpace(sp.LiveOriginPrompt), strings.TrimSpace(sp.Prompt))
			case "stage_b_anchor":
				shotPrompt = firstNonEmptySkillText(strings.TrimSpace(sp.LiveAnchorPrompt), strings.TrimSpace(sp.Prompt))
			default:
				shotPrompt = strings.TrimSpace(sp.Prompt)
			}
			if shotPrompt == "" {
				promptSyncMu.Lock()
				shotPrompt = strings.TrimSpace(orchResult.SinglePrompts[fmt.Sprintf("shot_%d", shotIdx+1)])
				promptSyncMu.Unlock()
			}
			shotPrompt = sanitizeJdSafetyPromptTerms(sanitizeAndAlignShotPromptRefs(shotPrompt, refRoles))

			promptSyncMu.Lock()
			if shotIdx < len(orchResult.ShotsPlan) {
				orchResult.ShotsPlan[shotIdx].Prompt = shotPrompt
				orchResult.ShotsPlan[shotIdx].RefRoles = refRoles
			}
			if orchResult.SinglePrompts == nil {
				orchResult.SinglePrompts = make(map[string]string, 4)
			}
			orchResult.SinglePrompts[fmt.Sprintf("shot_%d", shotIdx+1)] = shotPrompt
			shotPersonaRefSources[shotIdx] = personaRefSource
			promptSyncMu.Unlock()

			extraGateway := map[string]any{
				"asset_route_mode":  fusion.RouteMode,
				"used_orchestrator": orchResult.UsedOrchestrator,
				"mode":              "single",
				"stage":             stageMode,
				"shot_index":        shotIdx + 1,
				"shot_scale":        sp.ShotScale,
				"body_zone":         orchResult.BodyZone,
			}
			if personaRefSource != "" {
				extraGateway["persona_ref_source"] = personaRefSource
			}
			if orchResult.RecommendedLora != nil {
				extraGateway["recommended_lora"] = orchResult.RecommendedLora
			}

			var lastErr error
			excludedSites := append([]int64(nil), baseExcludedSites...)
			curShotPrompt := shotPrompt
			curShotRefs := append([]string(nil), shotRefs...)
			curRefRoles := append([]string(nil), refRoles...)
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
					Model:              imageModel,
					Prompt:             curShotPrompt,
					AspectRatio:        aspect,
					Resolution:         resParam,
					Quality:            qualityParam,
					Refs:               curShotRefs,
					Lora:               recLoraName,
					LoraScale:          recLoraScale,
					MinGenerationArea:  minGenArea,
					SiteID:             targetSiteID,
					ExcludeSiteIDs:     excludedSites,
					StrictSelfHost:     route.strictSelfHost,
					ScopeType:          "project",
					ProjectKey:         "jd_graphic",
					DisablePE:          true,
					Extra:              extraGateway,
					CreatedBy:          actorName,
					OwnerSubject:       ownerSubject,
					ClientIP:           clientIP,
					AllowLocalRefPaths: true,
				})
				var doneTask *model.AiTask
				if sErr == nil {
					doneTask, sErr = s.pollAiTaskUntilTerminal(ctx, task, 10*time.Minute)
					if sErr != nil && task != nil && task.SiteID > 0 && !isAiContentSafetyError(sErr) {
						excludedSites = appendUniqueSiteID(excludedSites, task.SiteID)
					}
				} else if task != nil && task.SiteID > 0 && !isAiContentSafetyError(sErr) {
					excludedSites = appendUniqueSiteID(excludedSites, task.SiteID)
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
				if isAiContentSafetyError(lastErr) {
					curShotPrompt, curShotRefs, curRefRoles = downgradeSingleShotForSafety(curShotPrompt, curShotRefs, curRefRoles)
					extraGateway["safety_downgraded"] = true
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(2 * time.Second):
				}
			}
			return lastErr
		}

		// Stage A：并发生成「实景首张人物定妆锚点（3 图无棚拍白底）」以及所有非出镜/静物镜头
		var wgStageA sync.WaitGroup
		stageBIndices := make([]int, 0, 3)
		for idx := 0; idx < 4; idx++ {
			if idx == anchorIdx {
				wgStageA.Add(1)
				go func(shotIdx int) {
					defer wgStageA.Done()
					shotErrs[shotIdx] = runSingleShot(shotIdx, "stage_a_origin", "")
				}(idx)
			} else if useVisualAssets && orchResult.ProductMode != "object" && shots[idx].IncludePersonaRef && anchorIdx >= 0 {
				stageBIndices = append(stageBIndices, idx)
			} else {
				wgStageA.Add(1)
				go func(shotIdx int) {
					defer wgStageA.Done()
					shotErrs[shotIdx] = runSingleShot(shotIdx, "headless", "")
				}(idx)
			}
		}
		wgStageA.Wait()

		for idx := 0; idx < 4; idx++ {
			if shotErrs[idx] != nil {
				return nil, aiInvokeErrorStatus(shotErrs[idx]), fmt.Errorf("Stage-A 第 %d 镜头失败：%w", idx+1, shotErrs[idx])
			}
		}

		// Stage B：从 Stage A 半身高清定妆镜中精准裁切发顶至锁骨的高清人脸锚点作为 @图2，并发生成其余出镜镜头
		if anchorIdx >= 0 && len(stageBIndices) > 0 {
			stageAAnchorShot = anchorIdx + 1
			anchorBytes, anchorDataURI := cropStageAIdentityAnchorJPEG(panels[anchorIdx], shots[anchorIdx].RecomposedPosePath, shots[anchorIdx].ShotScale)
			stageAAnchorBytes = anchorBytes
			var wgStageB sync.WaitGroup
			for _, idx := range stageBIndices {
				wgStageB.Add(1)
				go func(shotIdx int) {
					defer wgStageB.Done()
					shotErrs[shotIdx] = runSingleShot(shotIdx, "stage_b_anchor", anchorDataURI)
				}(idx)
			}
			wgStageB.Wait()

			for _, idx := range stageBIndices {
				if shotErrs[idx] != nil {
					return nil, aiInvokeErrorStatus(shotErrs[idx]), fmt.Errorf("Stage-B 第 %d 镜头失败：%w", idx+1, shotErrs[idx])
				}
			}
			maxStageBRefs := 2
			for _, idx := range stageBIndices {
				if idx < len(orchResult.ShotsPlan) && len(orchResult.ShotsPlan[idx].RefRoles) > maxStageBRefs {
					maxStageBRefs = len(orchResult.ShotsPlan[idx].RefRoles)
				}
			}
			fusion.RouteMode = fmt.Sprintf("wearable-live-anchor-%dref", maxStageBRefs)
		}
		primaryTaskID = taskIDs[0]
	} else if !stagingReused {
		isManagedRecipeGrid := func(rm string) bool {
			low := strings.ToLower(strings.TrimSpace(rm))
			return low == "recipe-grid-1ref" || low == "hybrid-grid-3ref" || low == "hybrid-grid-2ref"
		}
		maxQARetries := 0
		if resolved.EnableClientQA && isManagedRecipeGrid(fusion.RouteMode) && resolved.QARetryLimit > 0 {
			maxQARetries = resolved.QARetryLimit
		}
		for qaRound := 0; qaRound <= maxQARetries; qaRound++ {
			if qaRound > 0 {
				// QA 终检 FAIL 自动换剧本重抽（最多 1 次，严格排除前一次失败剧本）
				retryCtx := withJdExcludedRecipeUIDs(orchCtx, excludedRecipeUIDs)
				reOrch := s.orchestrateJdPostWithSkill(retryCtx, sku, mv, mvRaw, mvRef, slotIndex, useVisualAssets, req.PromptSkillID, runMode, req.EnvMode, false)
				if reOrch.QuotaStatusCode != 0 || reOrch.Skipped || strings.TrimSpace(reOrch.Input.Prompt) == "" {
					break
				}
				orchResult = reOrch
				fusion = reOrch.Input
			}

			extraGateway := map[string]any{
				"asset_route_mode":  fusion.RouteMode,
				"used_orchestrator": orchResult.UsedOrchestrator,
				"mode":              "grid",
			}
			if orchResult.RecommendedLora != nil {
				extraGateway["recommended_lora"] = orchResult.RecommendedLora
			}
			if orchResult.RecipeUID != "" {
				extraGateway["recipe_uid"] = orchResult.RecipeUID
			}
			if orchResult.PersonaUID != "" {
				extraGateway["persona_uid"] = orchResult.PersonaUID
			}

			var gridImg image.Image
			var doneTask *model.AiTask
			var lastErr error
			curGridPrompt := sanitizeJdSafetyPromptTerms(fusion.Prompt)
			curGridRefs := append([]string(nil), fusion.Refs...)
			if strings.EqualFold(fusion.RouteMode, "recipe-grid-1ref") && mvRef != "" {
				// 0 原图硬约束：纯文本摄影剧本直出路径严格只传 1 张商品多视图
				curGridRefs = []string{mvRef}
			}

			// 三级容灾链 + 进程级熔断器：主用配置模型（默认 gpt-image-2） -> 瘫痪/熔断直切 seedream-v5.5 -> 最终兜底 seedream-v5-flash
			failoverModels := buildJdGraphicModelFailoverChain(imageModel, route.strictSelfHost)
			usedGridModel := imageModel
			failoverFromModel := ""
			circuitSkipped := make([]string, 0, 2)

		modelFailoverLoop:
			for tierIdx, tierModel := range failoverModels {
				hasNextTier := tierIdx+1 < len(failoverModels)
				allowed, _, openRem := jdGridModelBreaker.Allow(tierModel)
				if !allowed && hasNextTier {
					// 进程级熔断生效：0 毫秒跳过已瘫痪模型，直接进入下一级容灾模型（避免万单排队撞死）
					circuitSkipped = append(circuitSkipped, fmt.Sprintf("%s(冷却剩%ds)", tierModel, int(openRem.Seconds())))
					log.Printf("[jd-circuit] 跳过熔断中模型 %s (剩余冷却 %v)，直切下一级容灾模型", tierModel, openRem.Round(time.Second))
					continue
				}

				tierSiteID := targetSiteID
				tierStrict := route.strictSelfHost
				tierExcluded := append([]int64(nil), baseExcludedSites...)
				tierSize := strings.TrimSpace(resolved.ImageCustomSize)
				tierRes := resParam
				tierQuality := qualityParam
				if tierIdx > 0 {
					// 切入备选容灾模型时重置站点绑定、重算目标尺寸与分辨率，避免被主模型站点/尺寸限制卡死
					tierSiteID = 0
					tierStrict = false
					tierSize = aigateway.ResolveJdFourGridImageSize(tierModel, aspect)
					lowTier := strings.ToLower(tierModel)
					if aigateway.IsSeedream55Model(tierModel) && strings.Contains(lowTier, "flash") {
						tierRes = "2K"
					} else {
						tierRes = "4K"
					}
					tierQuality = "high"
					extraGateway["failover_from_model"] = imageModel
					extraGateway["failover_tier"] = tierIdx
				} else if tierSize == "" {
					tierSize = aigateway.ResolveJdFourGridImageSize(tierModel, aspect)
				}

				maxTierAttempts := 2
				if tierIdx == 0 {
					maxTierAttempts = 3 // 主力模型最多允许 3 次（含跨站重试或内容安全降级重试）
				}
				for attempt := 0; attempt < maxTierAttempts; attempt++ {
					if ctx.Err() != nil {
						lastErr = ctx.Err()
						break modelFailoverLoop
					}
					if !acquireSem() {
						lastErr = ctx.Err()
						break modelFailoverLoop
					}
					task, tErr := aigateway.SubmitImageGeneration(ctx, s.store, aigateway.ImageInvokeRequest{
						Model:              tierModel,
						Prompt:             curGridPrompt,
						AspectRatio:        aspect,
						Resolution:         tierRes,
						Size:               tierSize,
						Quality:            tierQuality,
						Refs:               curGridRefs,
						Lora:               recLoraName,
						LoraScale:          recLoraScale,
						MinGenerationArea:  minGenArea,
						SiteID:             tierSiteID,
						ExcludeSiteIDs:     tierExcluded,
						StrictSelfHost:     tierStrict,
						ScopeType:          "project",
						ProjectKey:         "jd_graphic",
						DisablePE:          true,
						Extra:              extraGateway,
						CreatedBy:          actorName,
						OwnerSubject:       ownerSubject,
						ClientIP:           clientIP,
						AllowLocalRefPaths: true,
					})
					var polledTask *model.AiTask
					if tErr == nil {
						polledTask, tErr = s.pollAiTaskUntilTerminal(ctx, task, 10*time.Minute)
						// 内容安全拒单时绝不把健康生图站点拉黑到 tierExcluded（否则重试将撞向失效主站）
						if tErr != nil && task != nil && task.SiteID > 0 && !isAiContentSafetyError(tErr) {
							tierExcluded = appendUniqueSiteID(tierExcluded, task.SiteID)
						}
					} else if task != nil && task.SiteID > 0 && !isAiContentSafetyError(tErr) {
						tierExcluded = appendUniqueSiteID(tierExcluded, task.SiteID)
					}
					releaseSem()

					if tErr == nil && polledTask != nil && len(polledTask.ResultURLs) > 0 {
						decodedImg, dErr := s.decodeImageFromGatewayURL(ctx, sku.ID, polledTask.ResultURLs[0])
						if dErr == nil {
							jdGridModelBreaker.RecordSuccess(tierModel)
							gridImg = decodedImg
							doneTask = polledTask
							lastErr = nil
							usedGridModel = tierModel
							if tierIdx > 0 {
								failoverFromModel = imageModel
							}
							break modelFailoverLoop
						}
						lastErr = fmt.Errorf("下载或解析四宫格生图结果失败：%w", dErr)
					} else {
						lastErr = fmt.Errorf("四宫格生图失败(%s)：%v", tierModel, tErr)
					}

					if isAiHardQuotaError(lastErr.Error()) {
						break modelFailoverLoop
					}
					if isAiContentSafetyError(lastErr) {
						// 内容安全拒单仅在当前主模型上降级重试，不触发熔断也不视为模型瘫痪
						curGridPrompt, curGridRefs = downgradeGridRequestForSafety(curGridPrompt, curGridRefs)
						extraGateway["safety_downgraded"] = true
						if attempt+1 >= maxTierAttempts {
							break modelFailoverLoop
						}
					} else if attempt+1 >= maxTierAttempts {
						// 本级模型全部尝试均因上游瘫痪/5xx/超时失败 -> 记入进程熔断器并切入下一级容灾模型
						if opened := jdGridModelBreaker.RecordOutageFailure(tierModel, lastErr.Error()); opened {
							log.Printf("[jd-circuit] 模型 %s 连续故障达到阈值，已触发 5 分钟熔断并切换下一级容灾模型", tierModel)
						}
						break
					}
					select {
					case <-ctx.Done():
						return nil, http.StatusRequestTimeout, ctx.Err()
					case <-time.After(2 * time.Second):
					}
				}
			}
			if lastErr != nil {
				return nil, aiInvokeErrorStatus(lastErr), lastErr
			}
			lastGridUsedModel = usedGridModel
			if failoverFromModel != "" {
				lastGridFailoverFromModel = failoverFromModel
				imageModel = usedGridModel
			}
			if len(circuitSkipped) > 0 {
				lastGridCircuitSkipped = circuitSkipped
			}
			gridGenAttempts++
			if doneTask != nil && doneTask.EstimatedCostRMB > 0 {
				totalGridImageCostRMB += doneTask.EstimatedCostRMB
			} else if route.unitPriceRMB > 0 {
				totalGridImageCostRMB += route.unitPriceRMB
			}
			gridMasterSize = fmt.Sprintf("%dx%d", gridImg.Bounds().Dx(), gridImg.Bounds().Dy())
			var masterBuf bytes.Buffer
			if mErr := jpeg.Encode(&masterBuf, gridImg, &jpeg.Options{Quality: 95}); mErr == nil {
				gridMasterBytes = masterBuf.Bytes()
			}

			// 4. 纯 Go 智能去线并裁切缩放为 4 张 1440×1920 JPG
			splitPanels, sErr := splitJdFourGridTo3x4Panels(gridImg)
			if sErr != nil {
				return nil, http.StatusInternalServerError, errors.New("四宫格智能裁切失败：" + sErr.Error())
			}
			// 4.5 0 元纯 Go 手机传感器微柔化 / 肤色与商品色保护 + 原片 ColorDNA 校色（实拍空镜锚定模式自动轻量化避免过度偏色）
			isHybridAnchor := strings.HasPrefix(strings.ToLower(strings.TrimSpace(fusion.RouteMode)), "hybrid-")
			if resolved.EnableSensorSoften && isManagedRecipeGrid(fusion.RouteMode) {
				splitPanels = ApplyPhoneSensorMicroFilmPanelsWithOptions(splitPanels, SensorMicroFilmOptions{
					SensorPreset:      orchResult.SensorPreset,
					ModelName:         usedGridModel,
					ColorDNA:          orchResult.ColorDNA,
					HybridSceneAnchor: isHybridAnchor,
				})
			}
			panels = splitPanels
			primaryTaskID = doneTask.TaskID
			taskIDs[0] = doneTask.TaskID

			// 4.6 glm-5.3-flash 甲方 7 项终检 + 局部单格精准补绘兜底 / 整组换剧本重抽飞轮
			if resolved.EnableClientQA && isManagedRecipeGrid(fusion.RouteMode) {
				qaPreviews := make([]string, 4)
				for i := 0; i < 4; i++ {
					qaPreviews[i] = encodePanelPreviewForCopyVLM(panels[i])
				}
				qaModel := strings.TrimSpace(resolved.CopywritingModel)
				if qaModel == "" {
					qaModel = "glm-5.3-flash"
				}
				rep := s.evaluateJdPostWithClientQA(ctx, sku, mv, mvRef, qaPreviews, orchResult.RecipeUID, qaModel, actorName)
				if qaRound > 0 {
					rep.Retried = true
					rep.RetryFromRecipe = retryFromRecipeUID
				}

				// 优先判定局部 1~MaxPanelRepairsPerPost 格微瑕 -> 仅花 ¥0.10/格 单张精准补绘原位替换，避免浪费整组重画
				repairPanels := selectPanelsForSurgicalRepair(rep, resolved.MaxPanelRepairsPerPost)
				if resolved.EnableSinglePanelRepair && isHybridAnchor && len(repairPanels) > 0 && len(orchResult.SingleRepairPrompts) == 4 {
					repairedOK := make([]int, 0, len(repairPanels))
					for _, pNum := range repairPanels {
						pIdx := pNum - 1
						panelEmptyRef := ""
						if pIdx >= 0 && pIdx < len(orchResult.EmptyPanelPaths) && strings.TrimSpace(orchResult.EmptyPanelPaths[pIdx]) != "" {
							if stInfo, sErr := os.Stat(orchResult.EmptyPanelPaths[pIdx]); sErr == nil && !stInfo.IsDir() {
								panelEmptyRef = orchResult.EmptyPanelPaths[pIdx]
							}
						}
						if panelEmptyRef == "" && pIdx >= 0 && pIdx < len(orchResult.EmptyPanelURLs) && isHTTPURL(orchResult.EmptyPanelURLs[pIdx]) {
							panelEmptyRef = orchResult.EmptyPanelURLs[pIdx]
						}
						if panelEmptyRef == "" {
							continue
						}
						rRefs := make([]string, 0, 3)
						if mvRef != "" {
							rRefs = append(rRefs, mvRef)
						}
						rRefs = append(rRefs, panelEmptyRef)
						if strings.EqualFold(fusion.RouteMode, "hybrid-grid-3ref") && strings.TrimSpace(orchResult.PersonaImagePath) != "" {
							rRefs = append(rRefs, orchResult.PersonaImagePath)
						}
						if !acquireSem() {
							break
						}
						rTask, rErr := aigateway.SubmitImageGeneration(ctx, s.store, aigateway.ImageInvokeRequest{
							Model:              usedGridModel,
							Prompt:             sanitizeJdSafetyPromptTerms(orchResult.SingleRepairPrompts[pIdx]),
							AspectRatio:        aspect,
							Resolution:         resParam,
							Size:               aigateway.ResolveJdFourGridImageSize(usedGridModel, aspect),
							Quality:            qualityParam,
							Refs:               rRefs,
							SiteID:             targetSiteID,
							ExcludeSiteIDs:     baseExcludedSites,
							StrictSelfHost:     route.strictSelfHost,
							ScopeType:          "project",
							ProjectKey:         "jd_graphic",
							DisablePE:          true,
							CreatedBy:          actorName,
							OwnerSubject:       ownerSubject,
							ClientIP:           clientIP,
							AllowLocalRefPaths: true,
							Extra: map[string]any{
								"asset_route_mode": fusion.RouteMode,
								"mode":             "single_panel_repair",
								"repair_panel":     pNum,
								"recipe_uid":       orchResult.RecipeUID,
							},
						})
						var rDone *model.AiTask
						if rErr == nil {
							rDone, rErr = s.pollAiTaskUntilTerminal(ctx, rTask, 8*time.Minute)
						}
						releaseSem()
						if rErr == nil && rDone != nil && len(rDone.ResultURLs) > 0 {
							if rImg, dErr := s.decodeImageFromGatewayURL(ctx, sku.ID, rDone.ResultURLs[0]); dErr == nil && rImg != nil {
								if rJpg, cErr := resizeAndCropSingleImageTo3x4JPEG(rImg); cErr == nil && len(rJpg) > 0 {
									if resolved.EnableSensorSoften {
										if decR, _, decErr := image.Decode(bytes.NewReader(rJpg)); decErr == nil && decR != nil {
											if softR, sErr := ApplyPhoneSensorMicroFilmWithOptions(decR, SensorMicroFilmOptions{
												SensorPreset:      orchResult.SensorPreset,
												ModelName:         usedGridModel,
												ColorDNA:          orchResult.ColorDNA,
												HybridSceneAnchor: true,
											}, pIdx); sErr == nil && len(softR) > 0 {
												rJpg = softR
											}
										}
									}
									panels[pIdx] = rJpg
									repairedOK = append(repairedOK, pNum)
									if rDone.EstimatedCostRMB > 0 {
										totalGridImageCostRMB += rDone.EstimatedCostRMB
										rep.RepairCostRMB += rDone.EstimatedCostRMB
									} else if route.unitPriceRMB > 0 {
										totalGridImageCostRMB += route.unitPriceRMB
										rep.RepairCostRMB += route.unitPriceRMB
									}
								}
							}
						}
					}
					if len(repairedOK) > 0 {
						rep.RepairedPanels = repairedOK
						rep.Verdict = "PASS"
						rep.Summary = strings.TrimSpace(rep.Summary) + fmt.Sprintf("（已对第 %v 格执行单张 2480×3312 精准补绘原位替换）", repairedOK)
					}
				}

				qaReport = &rep
				if strings.EqualFold(rep.Verdict, "FAIL") && qaRound < maxQARetries && orchResult.RecipeUID != "" {
					if s.store != nil {
						_, _ = s.store.RecordJdSceneRecipeQAOutcome(orchResult.RecipeUID, "FAIL", rep.Issues)
					}
					retryFromRecipeUID = orchResult.RecipeUID
					excludedRecipeUIDs = append(excludedRecipeUIDs, orchResult.RecipeUID)
					continue
				}
			}
			break
		}
	}

	if !stagingReused {
		if mkErr := os.MkdirAll(stagingDir, 0o755); mkErr == nil {
			stagingOK := true
			for i := 0; i < 4; i++ {
				if wErr := os.WriteFile(filepath.Join(stagingDir, fmt.Sprintf("%02d.jpg", i+1)), panels[i], 0o644); wErr != nil {
					stagingOK = false
					break
				}
			}
			if stagingOK {
				if len(stageAAnchorBytes) > 0 {
					_ = os.WriteFile(filepath.Join(stagingDir, "live_face_anchor.jpg"), stageAAnchorBytes, 0o644)
				}
				metaBytes, _ := json.MarshalIndent(jdPostStagingMeta{
					ImageModel:            imageModel,
					RunMode:               runMode,
					RouteMode:             fusion.RouteMode,
					PromptHash:            stagingPromptHash,
					TaskIDs:               taskIDs,
					PrimaryTaskID:         primaryTaskID,
					ShotPersonaRefSources: shotPersonaRefSources,
					StageAAnchorShot:      stageAAnchorShot,
					CreatedAtUnix:         time.Now().Unix(),
				}, "", "  ")
				_ = os.WriteFile(filepath.Join(stagingDir, "staging_meta.json"), metaBytes, 0o644)
			}
		}
	}

	panelDataURIs := make([]string, 4)
	for i := 0; i < 4; i++ {
		panelDataURIs[i] = encodePanelPreviewForCopyVLM(panels[i])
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
		return nil, quotaOrAiInvokeErrorStatus(err), errors.New("生成或校验种草文案失败：" + err.Error())
	}

	// 6. 落盘至 <DataDir>/jd/<contentID>/1..4.jpg 与 文案.txt 并写入 jd_contents 待审记录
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

	postItem := model.JdContentItem{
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
	}
	// 若本次是原地重生成已驳回槽位，在新成图与文案完全准备就绪后再替换并物理清理旧稿（含云端 TOS 旧文件），避免生成中途失败导致原稿丢失
	if replaceRejectedItem != nil && replaceRejectedItem.ID > 0 {
		_, _ = s.deleteJdContentCompletely(ctx, replaceRejectedItem, "graphic", actorName, "驳回槽位重生成替换旧稿")
	}
	savedID, err := s.store.SaveJdContent(postItem)
	if err != nil {
		return nil, http.StatusBadRequest, errors.New("保存待审图文内容失败：" + err.Error())
	}
	postItem.ID = savedID
	if savedRec, gErr := s.store.GetJdContent(savedID); gErr == nil && savedRec != nil {
		postItem = *savedRec
	}

	itemDir := filepath.Join(s.store.DataDir(), "jd", strconv.FormatInt(savedID, 10))
	obj, jdPrefix, configured, _ := s.ResolveEffectiveStorageConfig()
	cloudActive := configured && obj.Enabled
	folderPrefix := ""
	if cloudActive {
		folderPrefix = s.resolveJdPostFolderKeyPrefix(jdPrefix, postItem)
	}

	mediaFiles := make([]model.JdMediaFile, 4)
	rollbackSavedShell := func() {
		if cloudActive {
			for i := 0; i < 4; i++ {
				fname := fmt.Sprintf("%d.jpg", i+1)
				if key := s.resolveManagedObjectKeyFromURL(mediaFiles[i].URL); key != "" {
					_, _ = s.deleteJdObjectTracked(ctx, key)
				} else if folderPrefix != "" {
					_, _ = s.deleteJdObjectTracked(ctx, strings.TrimRight(folderPrefix, "/")+"/"+fname)
				}
			}
			if folderPrefix != "" {
				_, _ = s.deleteJdObjectTracked(ctx, strings.TrimRight(folderPrefix, "/")+"/文案.txt")
			}
		}
		_ = os.RemoveAll(itemDir)
		_ = s.store.DeleteJdContent(savedID, "graphic")
	}

	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		rollbackSavedShell()
		return nil, http.StatusInternalServerError, errors.New("创建图文成片存储目录失败")
	}
	uploadErrs := make([]error, 5)
	uploadStatuses := make([]int, 5)
	var upWg sync.WaitGroup

	for i := 0; i < 4; i++ {
		upWg.Add(1)
		go func(idx int) {
			defer upWg.Done()
			fname := fmt.Sprintf("%d.jpg", idx+1)
			localURL := fmt.Sprintf("/api/jd/files/%d/%s", savedID, fname)
			finalURL, upErr := s.uploadJdPostObjectWithFolderPrefix(ctx, obj, cloudActive, folderPrefix, fname, "image/jpeg", panels[idx], localURL)
			if upErr != nil {
				uploadErrs[idx] = upErr
				uploadStatuses[idx] = http.StatusBadGateway
				return
			}
			if !isHTTPURL(finalURL) {
				fullPath := filepath.Join(itemDir, fname)
				if wErr := os.WriteFile(fullPath, panels[idx], 0o644); wErr != nil {
					uploadErrs[idx] = fmt.Errorf("保存成片 %s 失败", fname)
					uploadStatuses[idx] = http.StatusInternalServerError
					return
				}
			}
			mediaFiles[idx] = model.JdMediaFile{
				Name:       fname,
				StoredName: fname,
				URL:        finalURL,
				MimeType:   "image/jpeg",
				Size:       int64(len(panels[idx])),
			}
		}(i)
	}

	upWg.Add(1)
	go func() {
		defer upWg.Done()
		copyRaw := formatJdPostCopyTxt(postItem.Title, postItem.BodyText)
		if cloudActive {
			uploadedURL, upErr := s.uploadJdPostObjectWithFolderPrefix(ctx, obj, true, folderPrefix, "文案.txt", "text/plain; charset=utf-8", copyRaw, "")
			if upErr != nil {
				uploadErrs[4] = upErr
				uploadStatuses[4] = http.StatusBadGateway
				return
			}
			if isHTTPURL(uploadedURL) {
				_ = os.Remove(filepath.Join(itemDir, "文案.txt"))
				return
			}
		}
		if wErr := os.WriteFile(filepath.Join(itemDir, "文案.txt"), copyRaw, 0o644); wErr != nil {
			uploadErrs[4] = wErr
			uploadStatuses[4] = http.StatusInternalServerError
		}
	}()
	upWg.Wait()

	for idx, uErr := range uploadErrs {
		if uErr != nil {
			stCode := uploadStatuses[idx]
			if stCode == 0 {
				stCode = http.StatusBadGateway
			}
			rollbackSavedShell()
			return nil, stCode, uErr
		}
	}
	if err := s.store.UpdateJdMediaFiles(savedID, mediaFiles[0].URL, mediaFiles); err != nil {
		rollbackSavedShell()
		return nil, http.StatusInternalServerError, errors.New("更新图文成片索引失败")
	}
	for _, mf := range mediaFiles {
		if isHTTPURL(mf.URL) {
			s.enqueueJdProxyPrewarm(mf.URL, true, true)
		}
	}

	// 将当前成片关联的摄影师构图/取景预览图归档（开启对象存储时直传火山 TOS 零本地堆积，否则落盘本地 composed/）
	for i := range orchResult.ShotsPlan {
		if archived := s.archiveJdComposedFile(ctx, savedID, orchResult.ShotsPlan[i].RecomposedPosePath, nil, ""); archived != "" {
			orchResult.ShotsPlan[i].RecomposedPoseURL = archived
		}
		if archived := s.archiveJdComposedFile(ctx, savedID, orchResult.ShotsPlan[i].ZoomedEnvPath, nil, ""); archived != "" {
			orchResult.ShotsPlan[i].ZoomedEnvURL = archived
		}
		if archived := s.archiveJdComposedFile(ctx, savedID, orchResult.ShotsPlan[i].ViewfinderPath, nil, ""); archived != "" {
			orchResult.ShotsPlan[i].ViewfinderURL = archived
		}
	}
	composePreviewDir := filepath.Join(s.store.JdVisualAssetsDir(), "composed_preview", fmt.Sprintf("sku_%d_slot_%d", sku.ID, slotIndex))
	_ = os.RemoveAll(composePreviewDir)

	personaAnchorURL := s.archiveJdComposedFile(ctx, savedID, "", stageAAnchorBytes, "live_face_anchor.jpg")
	gridMasterURL := s.archiveJdComposedFile(ctx, savedID, "", gridMasterBytes, "grid_4k_master.jpg")
	if stageAAnchorShot <= 0 {
		for i, src := range shotPersonaRefSources {
			if strings.TrimSpace(src) == "stage_a_live_origin" {
				stageAAnchorShot = i + 1
				break
			}
		}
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
	_ = os.RemoveAll(stagingDir)
	personaRefSourceMap := make(map[string]string, 4)
	for i := 0; i < len(shotPersonaRefSources); i++ {
		if shotPersonaRefSources[i] != "" {
			personaRefSourceMap[fmt.Sprintf("shot_%d", i+1)] = shotPersonaRefSources[i]
		}
	}

	recipeMeta := map[string]any{
		"version":              firstNonEmptySkillText(orchResult.Version, "4.2.1"),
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
		"pose_plan_mode":       orchResult.PosePlanMode,
		"posePlanMode":         orchResult.PosePlanMode,
		"slot_strategy":        orchResult.SlotStrategy,
		"slotStrategy":         orchResult.SlotStrategy,
		"slot_strategy_label":  orchResult.SlotStrategyLabel,
		"slotStrategyLabel":    orchResult.SlotStrategyLabel,
		"image_model":          imageModel,
		"copywriting_model":    copyModel,
		"single_prompts":       orchResult.SinglePrompts,
		"shots_plan":           shotsPlanForRecipe,
		"persona_ref_source":   personaRefSourceMap,
		"personaRefSource":     personaRefSourceMap,
		"persona_anchor_url":   personaAnchorURL,
		"personaAnchorUrl":     personaAnchorURL,
		"grid_master_url":      gridMasterURL,
		"gridMasterUrl":        gridMasterURL,
		"grid_master_size":     gridMasterSize,
		"gridMasterSize":       gridMasterSize,
		"stage_a_anchor_shot":  stageAAnchorShot,
		"stageAAnchorShot":     stageAAnchorShot,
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
	costBreakdown := map[string]any{
		"image_model":         imageModel,
		"cost_route_reason":   route.costRouteReason,
		"grid_attempts":       gridGenAttempts,
		"grid_image_cost_rmb": math.Round(totalGridImageCostRMB*1000) / 1000,
		"copy_cost_rmb":       0.004,
		"qa_cost_rmb":         0.0,
		"sensor_soften_cost":  0.0,
		"total_cost_rmb":      math.Round((totalGridImageCostRMB+0.004)*1000) / 1000,
	}
	if qaReport != nil && qaReport.EstimatedCost > 0 {
		qaCalls := 1.0
		if qaReport.Retried {
			qaCalls = 2.0
		}
		qaCost := qaReport.EstimatedCost * qaCalls
		costBreakdown["qa_cost_rmb"] = math.Round(qaCost*1000) / 1000
		costBreakdown["total_cost_rmb"] = math.Round((totalGridImageCostRMB+0.004+qaCost)*1000) / 1000
	}

	recipeMeta["recipe_uid"] = orchResult.RecipeUID
	recipeMeta["recipeUid"] = orchResult.RecipeUID
	recipeMeta["recipe_id"] = orchResult.RecipeID
	recipeMeta["recipe_title"] = orchResult.RecipeTitle
	recipeMeta["style_cluster"] = orchResult.StyleCluster
	recipeMeta["sensor_preset"] = orchResult.SensorPreset
	recipeMeta["tone_key"] = orchResult.ToneKey
	recipeMeta["toneKey"] = orchResult.ToneKey
	recipeMeta["sensor_soften_applied"] = resolved.EnableSensorSoften && (strings.EqualFold(fusion.RouteMode, "recipe-grid-1ref") || strings.HasPrefix(strings.ToLower(fusion.RouteMode), "hybrid-"))
	recipeMeta["micro_variant_applied"] = orchResult.MicroVariantApplied
	if orchResult.PersonaUID != "" {
		recipeMeta["persona_uid"] = orchResult.PersonaUID
		recipeMeta["personaUid"] = orchResult.PersonaUID
	}
	if orchResult.EmptyGridURL != "" {
		recipeMeta["empty_grid_url"] = orchResult.EmptyGridURL
		recipeMeta["emptyGridUrl"] = orchResult.EmptyGridURL
	}
	if len(orchResult.EmptyPanelURLs) > 0 {
		recipeMeta["empty_panel_urls"] = orchResult.EmptyPanelURLs
		recipeMeta["emptyPanelUrls"] = orchResult.EmptyPanelURLs
	}
	if qaReport != nil && len(qaReport.RepairedPanels) > 0 {
		recipeMeta["repaired_panels"] = qaReport.RepairedPanels
		recipeMeta["repair_cost_rmb"] = math.Round(qaReport.RepairCostRMB*1000) / 1000
	}
	if lastGridUsedModel != "" {
		recipeMeta["actual_image_model"] = lastGridUsedModel
	}
	if lastGridFailoverFromModel != "" {
		recipeMeta["failover_from_model"] = lastGridFailoverFromModel
		recipeMeta["failoverFromModel"] = lastGridFailoverFromModel
	}
	if len(lastGridCircuitSkipped) > 0 {
		recipeMeta["circuit_breaker_skipped"] = lastGridCircuitSkipped
	}
	recipeMeta["cost_breakdown"] = costBreakdown
	if qaReport != nil {
		recipeMeta["qa_report"] = qaReport
	}

	if recipeBytes, rErr := json.MarshalIndent(recipeMeta, "", "  "); rErr == nil {
		recipePath := filepath.Join(itemDir, "recipe_meta.json")
		recipeTmp := recipePath + ".tmp"
		if os.WriteFile(recipeTmp, recipeBytes, 0o644) == nil {
			_ = os.Rename(recipeTmp, recipePath)
		}
	}
	if s.store != nil && savedID > 0 {
		if strings.TrimSpace(orchResult.RecipeUID) != "" {
			if uErr := s.store.RecordJdSceneRecipeUsageForContent(
				savedID, sku.ID, sku.SkuID, slotIndex, orchResult.RecipeUID, time.Now().Unix(),
			); uErr != nil {
				log.Printf("[jd-usage] record scene_recipe usage failed content=%d err=%v", savedID, uErr)
			} else {
				releaseSkuRecipeSlot(sku.ID, slotIndex)
			}
			if qaReport != nil && (qaReport.Verdict == "PASS" || qaReport.Verdict == "WARN" || qaReport.Verdict == "FAIL") {
				_, _ = s.store.RecordJdSceneRecipeQAOutcome(orchResult.RecipeUID, qaReport.Verdict, qaReport.Issues)
			}
		} else {
			var recSceneGroup string
			recEnvUIDs := make([]string, 0, len(orchResult.ShotsPlan))
			recPoseUIDs := make([]string, 0, len(orchResult.ShotsPlan))
			for _, sp := range orchResult.ShotsPlan {
				if recSceneGroup == "" && strings.TrimSpace(sp.SceneGroupID) != "" {
					recSceneGroup = strings.TrimSpace(sp.SceneGroupID)
				}
				if eu := strings.TrimSpace(sp.EnvUID); eu != "" {
					recEnvUIDs = append(recEnvUIDs, eu)
				}
				if pu := strings.TrimSpace(sp.PoseUID); pu != "" {
					recPoseUIDs = append(recPoseUIDs, pu)
				}
			}
			if recSceneGroup == "" {
				if sg, ok := orchResult.SelectedAssets["scene_group_id"].(string); ok {
					recSceneGroup = strings.TrimSpace(sg)
				}
			}
			if uErr := s.store.RecordJdVisualAssetUsageForContent(
				savedID, sku.ID, sku.SkuID, slotIndex, recSceneGroup, recEnvUIDs, recPoseUIDs, time.Now().Unix(),
			); uErr != nil {
				log.Printf("[jd-usage] record usage failed content=%d err=%v", savedID, uErr)
			} else {
				releaseSkuRecipeSlot(sku.ID, slotIndex)
			}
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
		"recipeUid":          orchResult.RecipeUID,
		"sensorPreset":       orchResult.SensorPreset,
		"styleCluster":       orchResult.StyleCluster,
		"qaReport":           qaReport,
		"costBreakdown":      costBreakdown,
		"recipe":             recipeMeta,
	}, http.StatusOK, nil
}

const (
	defaultJdAutoProduceGraphicConcurrency = defaultJdMultiviewConcurrency
	defaultJdAutoProduceVideoConcurrency   = 4
	maxJdAutoProduceRecentItems            = 200
)

type jdAutoProduceReq struct {
	skuPoolID  int64
	skuID      string
	skuName    string
	bizType    string
	stage      string
	uid        int64
	orgID      int64
	orgName    string
	actorName  string
	clientIP   string
	isSupplier bool
	tracked    bool
	seq        uint64
}

type jdAutoProduceItemStatus struct {
	SkuPoolID  int64  `json:"skuPoolId"`
	SkuID      string `json:"skuId,omitempty"`
	SkuName    string `json:"skuName,omitempty"`
	BizType    string `json:"bizType"`
	Stage      string `json:"stage"`
	OrgID      int64  `json:"orgId,omitempty"`
	Status     string `json:"status"` // queued | running | succeeded | failed | canceled
	Error      string `json:"error,omitempty"`
	EnqueuedAt int64  `json:"enqueuedAt,omitempty"`
	StartedAt  int64  `json:"startedAt,omitempty"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
}

type jdAutoProduceSnapshot struct {
	BizType        string                    `json:"bizType"`
	Running        bool                      `json:"running"`
	QueuedCount    int                       `json:"queuedCount"`
	RunningCount   int                       `json:"runningCount"`
	SucceededCount int                       `json:"succeededCount"`
	FailedCount    int                       `json:"failedCount"`
	QueuedItems    []jdAutoProduceItemStatus `json:"queuedItems"`
	RunningItems   []jdAutoProduceItemStatus `json:"runningItems"`
	RecentItems    []jdAutoProduceItemStatus `json:"recentItems"`
}

type jdAutoProduceActiveItem struct {
	req    jdAutoProduceReq
	status jdAutoProduceItemStatus
	cancel context.CancelFunc
}

type jdAutoProduceBizRuntime struct {
	nextSeq uint64
	queued  map[int64]*jdAutoProduceActiveItem
	running map[int64]*jdAutoProduceActiveItem
	recent  []jdAutoProduceItemStatus
}

var (
	jdAutoProduceRuntimesMu sync.Mutex
	jdAutoProduceRuntimes   = make(map[*Server]map[string]*jdAutoProduceBizRuntime)
)

func (s *Server) getJdAutoProduceBizRuntime(bizType string) *jdAutoProduceBizRuntime {
	bizType = store.NormalizeJdSkuBizType(bizType)
	jdAutoProduceRuntimesMu.Lock()
	defer jdAutoProduceRuntimesMu.Unlock()
	byBiz, ok := jdAutoProduceRuntimes[s]
	if !ok {
		byBiz = make(map[string]*jdAutoProduceBizRuntime)
		jdAutoProduceRuntimes[s] = byBiz
	}
	rt, ok := byBiz[bizType]
	if !ok {
		rt = &jdAutoProduceBizRuntime{
			queued:  make(map[int64]*jdAutoProduceActiveItem),
			running: make(map[int64]*jdAutoProduceActiveItem),
			recent:  make([]jdAutoProduceItemStatus, 0),
		}
		byBiz[bizType] = rt
	}
	return rt
}

func (s *Server) snapshotJdAutoProduceByBiz(bizType string) jdAutoProduceSnapshot {
	bizType = store.NormalizeJdSkuBizType(bizType)
	s.jdAutoProduceMu.Lock()
	defer s.jdAutoProduceMu.Unlock()

	rt := s.getJdAutoProduceBizRuntime(bizType)
	queuedItems := make([]jdAutoProduceItemStatus, 0, len(rt.queued))
	for id, entry := range rt.queued {
		if _, ok := s.jdAutoProduceQueued.Load(id); !ok {
			delete(rt.queued, id)
			continue
		}
		queuedItems = append(queuedItems, entry.status)
	}
	sort.Slice(queuedItems, func(i, j int) bool {
		return queuedItems[i].SkuPoolID < queuedItems[j].SkuPoolID
	})

	runningItems := make([]jdAutoProduceItemStatus, 0, len(rt.running))
	for _, entry := range rt.running {
		runningItems = append(runningItems, entry.status)
	}
	sort.Slice(runningItems, func(i, j int) bool {
		return runningItems[i].SkuPoolID < runningItems[j].SkuPoolID
	})

	recentItems := append([]jdAutoProduceItemStatus(nil), rt.recent...)
	succeededCnt := 0
	failedCnt := 0
	for _, it := range recentItems {
		switch it.Status {
		case "succeeded":
			succeededCnt++
		case "failed":
			failedCnt++
		}
	}

	return jdAutoProduceSnapshot{
		BizType:        bizType,
		Running:        len(queuedItems) > 0 || len(runningItems) > 0,
		QueuedCount:    len(queuedItems),
		RunningCount:   len(runningItems),
		SucceededCount: succeededCnt,
		FailedCount:    failedCnt,
		QueuedItems:    queuedItems,
		RunningItems:   runningItems,
		RecentItems:    recentItems,
	}
}

// filterJdAutoProduceSnapshotForOrg 按租户归属过滤自动成片队列快照：
// 平台内部人员保留全量视图，供应商仅统计并展示本机构（item.OrgID == orgID）的排队/执行/完成/失败条目。
func filterJdAutoProduceSnapshotForOrg(snap jdAutoProduceSnapshot, orgID int64, isSupplier bool) jdAutoProduceSnapshot {
	if !isSupplier {
		return snap
	}
	queued := make([]jdAutoProduceItemStatus, 0, len(snap.QueuedItems))
	for _, it := range snap.QueuedItems {
		if jdBatchJobOwnedByOrg(it.OrgID, orgID, true) {
			queued = append(queued, it)
		}
	}
	running := make([]jdAutoProduceItemStatus, 0, len(snap.RunningItems))
	for _, it := range snap.RunningItems {
		if jdBatchJobOwnedByOrg(it.OrgID, orgID, true) {
			running = append(running, it)
		}
	}
	recent := make([]jdAutoProduceItemStatus, 0, len(snap.RecentItems))
	succeededCnt := 0
	failedCnt := 0
	for _, it := range snap.RecentItems {
		if !jdBatchJobOwnedByOrg(it.OrgID, orgID, true) {
			continue
		}
		recent = append(recent, it)
		switch it.Status {
		case "succeeded":
			succeededCnt++
		case "failed":
			failedCnt++
		}
	}
	return jdAutoProduceSnapshot{
		BizType:        snap.BizType,
		Running:        len(queued) > 0 || len(running) > 0,
		QueuedCount:    len(queued),
		RunningCount:   len(running),
		SucceededCount: succeededCnt,
		FailedCount:    failedCnt,
		QueuedItems:    queued,
		RunningItems:   running,
		RecentItems:    recent,
	}
}

func (s *Server) beginJdAutoProduceExecution(parentCtx context.Context, bizType string, req jdAutoProduceReq) (context.Context, *jdAutoProduceActiveItem, bool) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	s.jdAutoProduceMu.Lock()
	defer s.jdAutoProduceMu.Unlock()

	rt := s.getJdAutoProduceBizRuntime(bizType)
	entry, inQueued := rt.queued[req.skuPoolID]
	if req.tracked && (!inQueued || entry.req.seq != req.seq) {
		return nil, nil, false
	}
	if inQueued {
		delete(rt.queued, req.skuPoolID)
	} else {
		entry = &jdAutoProduceActiveItem{
			req: req,
			status: jdAutoProduceItemStatus{
				SkuPoolID: req.skuPoolID,
				SkuID:     req.skuID,
				SkuName:   req.skuName,
				BizType:   bizType,
				Stage:     normalizeJdAutoProduceStage(req.stage),
				OrgID:     req.orgID,
			},
		}
	}
	var batchCtx context.Context
	if bizType == "video" {
		batchCtx = s.jdAutoProduceVideoCtx
	} else {
		batchCtx = s.jdAutoProduceGraphicCtx
	}
	if batchCtx == nil {
		batchCtx = parentCtx
	}
	itemCtx, itemCancel := context.WithCancel(batchCtx)
	entry.cancel = itemCancel
	entry.status.Status = "running"
	entry.status.StartedAt = time.Now().UnixMilli()
	rt.running[req.skuPoolID] = entry
	return itemCtx, entry, true
}

func (s *Server) finishJdAutoProduceExecution(bizType string, entry *jdAutoProduceActiveItem, runErr error) {
	if entry == nil {
		return
	}
	if entry.cancel != nil {
		entry.cancel()
	}
	bizType = store.NormalizeJdSkuBizType(bizType)
	s.jdAutoProduceMu.Lock()
	defer s.jdAutoProduceMu.Unlock()

	rt := s.getJdAutoProduceBizRuntime(bizType)
	if cur, ok := rt.running[entry.req.skuPoolID]; ok && cur == entry {
		delete(rt.running, entry.req.skuPoolID)
	}
	doneStatus := entry.status
	doneStatus.FinishedAt = time.Now().UnixMilli()
	switch {
	case runErr == nil:
		doneStatus.Status = "succeeded"
	case errors.Is(runErr, context.Canceled):
		doneStatus.Status = "canceled"
		doneStatus.Error = runErr.Error()
	default:
		doneStatus.Status = "failed"
		doneStatus.Error = runErr.Error()
	}
	rt.recent = append(rt.recent, doneStatus)
	if len(rt.recent) > maxJdAutoProduceRecentItems {
		rt.recent = append([]jdAutoProduceItemStatus(nil), rt.recent[len(rt.recent)-maxJdAutoProduceRecentItems:]...)
	}
}

func normalizeJdAutoProduceStage(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "multiview":
		return "multiview"
	case "post":
		return "post"
	default:
		return "all"
	}
}

// StartJdAutoProduceWorker 启动新入池 SKU 自动制作后台队列（图文/视频隔离，绝不扫描历史存量旧数据）。
func (s *Server) StartJdAutoProduceWorker(ctx context.Context) {
	if s == nil {
		return
	}
	if ctx == nil {
		ctx = s.baseLifecycleContext()
	} else {
		s.setLifecycleContextIfEmpty(ctx)
	}
	s.jdAutoProduceOnce.Do(func() {
		s.jdAutoProduceMu.Lock()
		s.jdAutoProduceGraphic = make(chan jdAutoProduceReq, 2048)
		s.jdAutoProduceVideo = make(chan jdAutoProduceReq, 2048)
		s.jdAutoProduceGraphicCtx, s.jdAutoProduceGraphicCancel = context.WithCancel(ctx)
		s.jdAutoProduceVideoCtx, s.jdAutoProduceVideoCancel = context.WithCancel(ctx)
		s.jdAutoProduceActive.Store(true)
		s.jdAutoProduceMu.Unlock()

		graphicGate := newJdAdaptiveConcurrencyGate(defaultJdAutoProduceGraphicConcurrency)
		for i := 0; i < defaultJdAutoProduceGraphicConcurrency; i++ {
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case req := <-s.jdAutoProduceGraphic:
						itemCtx, entry, ok := s.beginJdAutoProduceExecution(ctx, "graphic", req)
						if !ok {
							continue
						}
						if graphicGate.Acquire(itemCtx) {
							pErr := s.runOneJdAutoProduce(itemCtx, req)
							graphicGate.Release()
							s.finishJdAutoProduceExecution("graphic", entry, pErr)
							if pErr != nil && !errors.Is(pErr, context.Canceled) {
								graphicGate.OnProblem(pErr)
							} else if pErr == nil {
								graphicGate.OnSuccess()
							}
						} else {
							s.jdAutoProduceQueued.Delete(req.skuPoolID)
							s.finishJdAutoProduceExecution("graphic", entry, itemCtx.Err())
						}
					}
				}
			}()
		}
		for i := 0; i < defaultJdAutoProduceVideoConcurrency; i++ {
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case req := <-s.jdAutoProduceVideo:
						itemCtx, entry, ok := s.beginJdAutoProduceExecution(ctx, "video", req)
						if !ok {
							continue
						}
						pErr := s.runOneJdAutoProduce(itemCtx, req)
						s.finishJdAutoProduceExecution("video", entry, pErr)
					}
				}
			}()
		}
	})
}

func hasAnyAutoSlotInFlight(skuPoolID int64) bool {
	if skuPoolID <= 0 {
		return false
	}
	now := time.Now()
	skuAutoSlotMu.Lock()
	defer skuAutoSlotMu.Unlock()
	inFlight := skuInFlightAutoSlots[skuPoolID]
	if len(inFlight) == 0 {
		return false
	}
	active := false
	for sl, exp := range inFlight {
		if exp.IsZero() || !now.Before(exp) {
			delete(inFlight, sl)
			continue
		}
		active = true
	}
	if len(inFlight) == 0 {
		delete(skuInFlightAutoSlots, skuPoolID)
	}
	return active
}

func hasAnyVideoSlotInFlight(skuPoolID int64) bool {
	if skuPoolID <= 0 {
		return false
	}
	now := time.Now()
	jdVideoSlotMu.Lock()
	defer jdVideoSlotMu.Unlock()
	inFlight := jdVideoInFlightSlots[skuPoolID]
	if len(inFlight) == 0 {
		return false
	}
	active := false
	for sl, exp := range inFlight {
		if exp.IsZero() || !now.Before(exp) {
			delete(inFlight, sl)
			continue
		}
		active = true
	}
	if len(inFlight) == 0 {
		delete(jdVideoInFlightSlots, skuPoolID)
	}
	return active
}

func (s *Server) isJdSkuAutoProducing(it model.JdSkuPoolItem) bool {
	if it.ID <= 0 {
		return false
	}
	if it.Multiview != nil && strings.EqualFold(strings.TrimSpace(it.Multiview.Status), "generating") {
		return true
	}
	if s != nil {
		if _, ok := s.jdAutoProduceQueued.Load(it.ID); ok {
			return true
		}
	}
	if store.NormalizeJdSkuBizType(it.BizType) == "video" {
		return hasAnyVideoSlotInFlight(it.ID)
	}
	return hasAnyAutoSlotInFlight(it.ID)
}

func (s *Server) handleGetJdGraphicAutoProduce(w http.ResponseWriter, r *http.Request) {
	s.handleGetJdAutoProduceByBiz(w, r, "graphic")
}

func (s *Server) handleGetJdVideoAutoProduce(w http.ResponseWriter, r *http.Request) {
	s.handleGetJdAutoProduceByBiz(w, r, "video")
}

func (s *Server) handleGetJdAutoProduceByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	writeOK(w, filterJdAutoProduceSnapshotForOrg(s.snapshotJdAutoProduceByBiz(bizType), orgID, isSupplier))
}

func (s *Server) handleEnqueueJdGraphicAutoProduce(w http.ResponseWriter, r *http.Request) {
	s.handleEnqueueJdAutoProduceByBiz(w, r, "graphic")
}

func (s *Server) handleStopJdGraphicAutoProduce(w http.ResponseWriter, r *http.Request) {
	s.handleStopJdAutoProduceByBiz(w, r, "graphic")
}

func (s *Server) handleEnqueueJdVideoAutoProduce(w http.ResponseWriter, r *http.Request) {
	s.handleEnqueueJdAutoProduceByBiz(w, r, "video")
}

func (s *Server) handleStopJdVideoAutoProduce(w http.ResponseWriter, r *http.Request) {
	s.handleStopJdAutoProduceByBiz(w, r, "video")
}

func (s *Server) handleEnqueueJdAutoProduceByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	var req struct {
		IDs   []int64 `json:"ids"`
		Stage string  `json:"stage"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择需要重试或补做的商品")
		return
	}
	stage := normalizeJdAutoProduceStage(req.Stage)
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if isSupplier && orgID <= 0 {
		writeErr(w, http.StatusForbidden, "当前供应商账号未绑定有效机构")
		return
	}
	var gateModel string
	var gateSiteID int64
	if bizType == "video" {
		resolved := s.resolveJdProjectAiConfig("jd_video")
		if resolved.HasRecord && !resolved.AiEnabled {
			writeErr(w, http.StatusForbidden, "京东视频项目尚未开启 AI 效能服务")
			return
		}
		if stage == "multiview" {
			gateModel = s.pickJdMultiviewImageModelForProject("jd_video", resolved.MultiviewModel)
			gateSiteID = resolved.MultiviewSiteID
		} else {
			gateModel = s.pickJdVideoModel(resolved.VideoModel)
			gateSiteID = resolved.VideoSiteID
		}
	} else {
		resolved := s.resolveJdGraphicAiConfig()
		if resolved.HasRecord && !resolved.AiEnabled {
			writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
			return
		}
		if stage == "multiview" {
			gateModel = s.pickJdMultiviewImageModelForProject("jd_graphic", resolved.MultiviewModel)
			gateSiteID = resolved.MultiviewSiteID
		} else {
			gateModel = s.pickJdPostImageModel(resolved.ImageModel)
			gateSiteID = resolved.ImageSiteID
		}
	}
	if qCode, qMsg, _, releasePre := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, gateModel, gateSiteID, nil, ""); qCode != 0 {
		writeErr(w, qCode, qMsg)
		return
	} else {
		releasePre()
	}
	if !s.jdAutoProduceActive.Load() {
		s.StartJdAutoProduceWorker(s.baseLifecycleContext())
	}

	clientIP := extractClientIP(r)
	seen := make(map[int64]bool, len(req.IDs))
	enqueued := 0
	alreadyRunning := 0
	skippedReady := 0
	skippedNoMultiview := 0
	for _, id := range req.IDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		sku, err := s.store.GetJdSkuPoolItem(id)
		if err != nil || sku == nil || store.NormalizeJdSkuBizType(sku.BizType) != bizType {
			continue
		}
		if isSupplier && (orgID <= 0 || sku.OrgID != orgID) {
			continue
		}
		if store.IsJdSkuImageFilterSalvage(*sku) {
			continue
		}
		if stage != "multiview" && store.IsJdSkuMultiviewFailedSalvage(*sku) {
			continue
		}
		if !hasJdSkuUsableImage(sku) {
			continue
		}
		mvReady := isJdSkuMultiviewReady(*sku)
		if stage == "multiview" {
			if mvReady {
				skippedReady++
				continue
			}
		} else {
			if stage == "post" && !mvReady {
				skippedNoMultiview++
				continue
			}
			maxSlots := store.ClampJdMaxCount(sku.MaxCount)
			detail, dErr := s.store.GetJdSkuPoolWithItemsByBiz(bizType, sku.OrgID, sku.ID, sku.SkuID)
			if dErr != nil || detail == nil || detail.Item == nil {
				continue
			}
			nonRejected := 0
			hasRejected := false
			for _, ct := range detail.Item.Items {
				if strings.EqualFold(strings.TrimSpace(ct.AuditStatus), "rejected") {
					hasRejected = true
				} else {
					nonRejected++
				}
			}
			if nonRejected >= maxSlots && !hasRejected {
				continue
			}
		}
		if s.isJdSkuAutoProducing(*sku) {
			alreadyRunning++
			continue
		}
		if s.enqueueJdAutoProduceWithStage(sku, uid, orgID, orgName, actorName, clientIP, isSupplier, stage) {
			enqueued++
		}
	}

	writeOK(w, map[string]any{
		"enqueued":           enqueued,
		"alreadyRunning":     alreadyRunning,
		"skippedReady":       skippedReady,
		"skippedNoMultiview": skippedNoMultiview,
		"total":              len(seen),
		"stage":              stage,
	})
}

func (s *Server) handleStopJdAutoProduceByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)

	s.jdAutoProduceMu.Lock()
	rt := s.getJdAutoProduceBizRuntime(bizType)
	var ch chan jdAutoProduceReq
	if bizType == "video" {
		ch = s.jdAutoProduceVideo
	} else {
		ch = s.jdAutoProduceGraphic
	}

	if !isSupplier {
		// 平台内部人员/超管保留全局停止与批次上下文重建能力
		if bizType == "video" {
			if s.jdAutoProduceVideoCancel != nil {
				s.jdAutoProduceVideoCancel()
			}
			s.jdAutoProduceVideoCtx, s.jdAutoProduceVideoCancel = context.WithCancel(s.baseLifecycleContext())
		} else {
			if s.jdAutoProduceGraphicCancel != nil {
				s.jdAutoProduceGraphicCancel()
			}
			s.jdAutoProduceGraphicCtx, s.jdAutoProduceGraphicCancel = context.WithCancel(s.baseLifecycleContext())
		}
		canceled := 0
		for _, entry := range rt.running {
			if entry.cancel != nil {
				entry.cancel()
			}
			canceled++
		}
		drained := 0
		if ch != nil {
			for {
				select {
				case item := <-ch:
					s.jdAutoProduceQueued.Delete(item.skuPoolID)
					delete(rt.queued, item.skuPoolID)
					drained++
				default:
					goto doneDrainAll
				}
			}
		}
	doneDrainAll:
		for id := range rt.queued {
			delete(rt.queued, id)
			if _, ok := s.jdAutoProduceQueued.LoadAndDelete(id); ok {
				drained++
			}
		}
		s.jdAutoProduceMu.Unlock()
		writeOK(w, map[string]int{"drained": drained, "canceled": canceled})
		return
	}

	// 外部供应商仅移除/取消本机构队列项与当前执行项，绝不干扰他机构正在排队或执行的任务
	drained := 0
	canceled := 0
	hasOtherActive := false

	if ch != nil {
		var others []jdAutoProduceReq
		for {
			select {
			case item := <-ch:
				if jdBatchJobOwnedByOrg(item.orgID, orgID, true) {
					s.jdAutoProduceQueued.Delete(item.skuPoolID)
					delete(rt.queued, item.skuPoolID)
					drained++
				} else {
					others = append(others, item)
					hasOtherActive = true
				}
			default:
				goto donePartition
			}
		}
	donePartition:
		for _, item := range others {
			select {
			case ch <- item:
			default:
			}
		}
	}

	for id, entry := range rt.queued {
		if _, ok := s.jdAutoProduceQueued.Load(id); !ok {
			delete(rt.queued, id)
			continue
		}
		if jdBatchJobOwnedByOrg(entry.req.orgID, orgID, true) {
			delete(rt.queued, id)
			s.jdAutoProduceQueued.Delete(id)
			drained++
		} else {
			hasOtherActive = true
		}
	}

	for _, entry := range rt.running {
		if jdBatchJobOwnedByOrg(entry.req.orgID, orgID, true) {
			if entry.cancel != nil {
				entry.cancel()
			}
			canceled++
		} else {
			hasOtherActive = true
		}
	}

	if drained == 0 && canceled == 0 && hasOtherActive {
		s.jdAutoProduceMu.Unlock()
		writeErr(w, http.StatusForbidden, "无权停止其他机构的自动成片队列任务")
		return
	}

	s.jdAutoProduceMu.Unlock()
	writeOK(w, map[string]int{"drained": drained, "canceled": canceled})
}

func hasJdSkuUsableImage(item *model.JdSkuPoolItem) bool {
	if item == nil {
		return false
	}
	if strings.TrimSpace(item.CoverURL) != "" {
		return true
	}
	for _, u := range item.SkuImages {
		if strings.TrimSpace(u) != "" {
			return true
		}
	}
	for _, u := range item.MainImages {
		if strings.TrimSpace(u) != "" {
			return true
		}
	}
	return false
}

func (s *Server) enqueueJdAutoProduce(item *model.JdSkuPoolItem, uid, orgID int64, orgName, actorName, clientIP string, isSupplier bool) bool {
	return s.enqueueJdAutoProduceWithStage(item, uid, orgID, orgName, actorName, clientIP, isSupplier, "all")
}

func (s *Server) enqueueJdAutoProduceWithStage(item *model.JdSkuPoolItem, uid, orgID int64, orgName, actorName, clientIP string, isSupplier bool, stage string) bool {
	if s == nil || !s.jdAutoProduceActive.Load() || item == nil || item.ID <= 0 {
		return false
	}
	if isSupplier && orgID <= 0 {
		return false
	}
	normalizedStage := normalizeJdAutoProduceStage(stage)
	if store.IsJdSkuImageFilterSalvage(*item) {
		return false
	}
	if normalizedStage != "multiview" && store.IsJdSkuMultiviewFailedSalvage(*item) {
		return false
	}
	if !hasJdSkuUsableImage(item) {
		return false
	}
	bizType := store.NormalizeJdSkuBizType(item.BizType)
	if _, loaded := s.jdAutoProduceQueued.LoadOrStore(item.ID, true); loaded {
		return false
	}
	req := jdAutoProduceReq{
		skuPoolID:  item.ID,
		skuID:      item.SkuID,
		skuName:    item.SkuName,
		bizType:    bizType,
		stage:      normalizedStage,
		uid:        uid,
		orgID:      orgID,
		orgName:    orgName,
		actorName:  actorName,
		clientIP:   clientIP,
		isSupplier: isSupplier,
		tracked:    true,
	}
	s.jdAutoProduceMu.Lock()
	ch := s.jdAutoProduceGraphic
	if bizType == "video" {
		ch = s.jdAutoProduceVideo
	}
	if ch == nil {
		s.jdAutoProduceMu.Unlock()
		s.jdAutoProduceQueued.Delete(item.ID)
		return false
	}
	rt := s.getJdAutoProduceBizRuntime(bizType)
	rt.nextSeq++
	req.seq = rt.nextSeq
	select {
	case ch <- req:
		rt.queued[item.ID] = &jdAutoProduceActiveItem{
			req: req,
			status: jdAutoProduceItemStatus{
				SkuPoolID:  item.ID,
				SkuID:      item.SkuID,
				SkuName:    item.SkuName,
				BizType:    bizType,
				Stage:      normalizedStage,
				OrgID:      orgID,
				Status:     "queued",
				EnqueuedAt: time.Now().UnixMilli(),
			},
		}
		s.jdAutoProduceMu.Unlock()
		return true
	default:
		s.jdAutoProduceMu.Unlock()
		s.jdAutoProduceQueued.Delete(item.ID)
		return false
	}
}

func (s *Server) runOneJdAutoProduce(ctx context.Context, req jdAutoProduceReq) error {
	defer s.jdAutoProduceQueued.Delete(req.skuPoolID)
	if s == nil || s.store == nil || ctx.Err() != nil {
		return ctx.Err()
	}
	sku, err := s.store.GetJdSkuPoolItem(req.skuPoolID)
	if err != nil || sku == nil {
		return err
	}
	if store.IsJdSkuImageFilterSalvage(*sku) {
		return nil
	}
	if normalizeJdAutoProduceStage(req.stage) != "multiview" && store.IsJdSkuMultiviewFailedSalvage(*sku) {
		return nil
	}
	if !hasJdSkuUsableImage(sku) {
		return nil
	}

	bizType := store.NormalizeJdSkuBizType(sku.BizType)
	stage := normalizeJdAutoProduceStage(req.stage)
	actorName := strings.TrimSpace(req.actorName)
	if actorName == "" {
		actorName = "系统自动流水线"
	}
	orgID := req.orgID
	if orgID <= 0 {
		orgID = sku.OrgID
	}
	orgName := strings.TrimSpace(req.orgName)
	if orgName == "" {
		orgName = sku.OrgName
	}

	if req.uid > 0 {
		ctx = withJdOwnerSubject(ctx, fmt.Sprintf("user:%d", req.uid))
	}

	if stage == "multiview" {
		projectKey := "jd_graphic"
		if bizType == "video" {
			projectKey = "jd_video"
		}
		resolvedProj := s.resolveJdProjectAiConfig(projectKey)
		if resolvedProj.HasRecord && !resolvedProj.AiEnabled {
			return nil
		}
		if isJdSkuMultiviewReady(*sku) {
			return nil
		}
		mvCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		if req.uid > 0 {
			mvModel := s.pickJdMultiviewImageModelForProject(projectKey, resolvedProj.MultiviewModel)
			qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(mvCtx, nil, req.uid, mvModel, resolvedProj.MultiviewSiteID, nil, "")
			if qCode != 0 {
				return quotaErrorForCode(qCode, qMsg)
			}
			defer releaseQuota()
			mvCtx = withJdQuotaAlreadyReserved(mvCtx)
			if forcedSiteID > 0 {
				mvCtx = withJdStrictSelfHostRoute(mvCtx, forcedSiteID, s.nonSelfHostSiteIDs())
			}
		}
		_, mvErr := s.GenerateOneJdSkuMultiview(mvCtx, *sku, jdMultiviewGenerateReq{
			LabelMode:    "none",
			ReuseIfReady: true,
		}, actorName, req.clientIP)
		return mvErr
	}

	if stage == "post" && !isJdSkuMultiviewReady(*sku) {
		return nil
	}

	maxSlots := store.ClampJdMaxCount(sku.MaxCount)

	if bizType == "video" {
		resolved := s.resolveJdProjectAiConfig("jd_video")
		if resolved.HasRecord && !resolved.AiEnabled {
			return nil
		}
		videoModel := s.pickJdVideoModel(resolved.VideoModel)
		detail, dErr := s.store.GetJdSkuPoolWithItemsByBiz("video", sku.OrgID, sku.ID, sku.SkuID)
		if dErr != nil || detail == nil || detail.Item == nil {
			return dErr
		}
		nonRejected := 0
		for _, ct := range detail.Item.Items {
			if !strings.EqualFold(strings.TrimSpace(ct.AuditStatus), "rejected") {
				nonRejected++
			}
		}
		remaining := maxSlots - nonRejected
		if remaining <= 0 {
			return nil
		}
		var lastErr error
		for i := 0; i < remaining; i++ {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var releaseSlotQuota func() = func() {}
			var forcedSiteID int64
			if req.uid > 0 {
				qCode, qMsg, fSiteID, rel := s.reserveActorAiQuotaForRequest(ctx, nil, req.uid, videoModel, resolved.VideoSiteID, nil, "")
				if qCode != 0 {
					return quotaErrorForCode(qCode, qMsg)
				}
				releaseSlotQuota = rel
				forcedSiteID = fSiteID
			}
			slotIdx, _, allocErr := s.allocateAndMarkJdVideoSlot(*sku, 0)
			if allocErr != nil {
				releaseSlotQuota()
				break
			}
			jobCode := fmt.Sprintf("JDV-A-%d-S%d-%d", sku.ID, slotIdx, time.Now().Unix()%100000)
			jdVideoReconcileMu.RLock()
			jobID, cErr := s.store.CreateJdVideoJob(model.JdVideoJob{
				JobCode:     jobCode,
				SkuPoolID:   sku.ID,
				SkuID:       sku.SkuID,
				OrgID:       sku.OrgID,
				SlotIndex:   slotIdx,
				Status:      "PENDING",
				AudioMode:   "voiceover",
				CreatorID:   req.uid,
				CreatorName: actorName,
			})
			if cErr == nil && jobID > 0 {
				markJdVideoJobInFlight(jobID)
			}
			jdVideoReconcileMu.RUnlock()
			if cErr != nil || jobID <= 0 {
				releaseSlotQuota()
				releaseVideoSlotInFlight(sku.ID, slotIdx)
				if cErr != nil {
					lastErr = cErr
				}
				break
			}
			slotCtx, cancel := context.WithTimeout(ctx, 20*time.Minute)
			if req.uid > 0 {
				slotCtx = withJdQuotaAlreadyReserved(slotCtx)
				if forcedSiteID > 0 {
					slotCtx = withJdStrictSelfHostRoute(slotCtx, forcedSiteID, s.nonSelfHostSiteIDs())
				}
			}
			_, vErr := s.ExecuteJdVideoJob(slotCtx, jobID, JdVideoExecOptions{
				AutoMultiview: stage != "post",
				ClientIP:      req.clientIP,
			})
			cancel()
			releaseSlotQuota()
			unmarkJdVideoJobInFlight(jobID)
			releaseVideoSlotInFlight(sku.ID, slotIdx)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if vErr != nil {
				lastErr = vErr
				break
			}
		}
		return lastErr
	}

	resolved := s.resolveJdGraphicAiConfig()
	if resolved.HasRecord && !resolved.AiEnabled {
		return nil
	}
	preDetail, err := s.store.GetJdSkuPoolWithItems(0, sku.ID, "")
	if err != nil || preDetail == nil || preDetail.Item == nil {
		return err
	}
	usedSlots := make(map[int]bool, len(preDetail.Item.Items))
	for _, it := range preDetail.Item.Items {
		if it.SlotIndex >= 1 && it.SlotIndex <= 5 && !strings.EqualFold(strings.TrimSpace(it.AuditStatus), "rejected") {
			usedSlots[it.SlotIndex] = true
		}
	}
	var lastErr error
	for slotIdx := 1; slotIdx <= maxSlots; slotIdx++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if usedSlots[slotIdx] {
			continue
		}
		// 每轮补产前刷新一次最新 SKU 快照，确保首槽位生成的 16:9 多视图及运行期间扩容的 MaxCount 及时生效
		if latestSku, gErr := s.store.GetJdSkuPoolItem(sku.ID); gErr == nil && latestSku != nil {
			sku = latestSku
			maxSlots = store.ClampJdMaxCount(sku.MaxCount)
			if slotIdx > maxSlots {
				break
			}
		}
		slotCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		_, gStatus, gErr := s.GenerateOneJdSkuPost(slotCtx, *sku, JdAutoGeneratePostReq{
			SlotIndex:          slotIdx,
			AutoBuildMultiview: stage != "post",
			AspectRatio:        "3:4",
			Mode:               "grid",
			EnvMode:            "multi_angle",
		}, req.uid, orgID, orgName, actorName, req.clientIP, req.isSupplier)
		cancel()
		if gErr != nil {
			if gStatus == http.StatusConflict {
				// 仅当前槽位并发占用时跳过，继续尝试补齐后续空闲槽位
				continue
			}
			lastErr = gErr
			break
		}
	}
	return lastErr
}

// isAiContentSafetyError 识别上游生图站点返回的模型内容安全/NSFW/未成年/暴力拦截错误。
func isAiContentSafetyError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, tok := range []string{
		"content safety",
		"safety policy",
		"safety filter",
		"blocked by safety",
		"content_policy",
		"unsafe",
		"nsfw",
		"prohibited",
		"moderation",
		"sexual",
		"minor",
		"gore",
		"violence",
		"安全审核",
		"内容安全",
		"安全策略",
		"违规内容",
		"敏感内容",
	} {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

var (
	safetyGridPoseGuideRe   = regexp.MustCompile(`(?:<Picture\s*\d+>|@图\d+)→[^；。\n]*?为对应格的动作走势与站位软参考（[^）]*）[；;]?`)
	safetyGridQuadPairRe    = regexp.MustCompile(`其中\s*[^，。\n]*?柔和参考对应线稿动势[，,]\s*(?:其余格|其余)?`)
	safetyGridShotPoseRefRe = regexp.MustCompile(`[，,]?\s*动作走势柔和参考\s*(?:<Picture\s*\d+>|@图\d+)（[^）]*）`)
)

// downgradeGridRequestForSafety 在触发内容安全拦截后，自动剥离全部木偶线稿降级为纯净 5ref 并重映射 @图2..@图5 空镜索引。
func downgradeGridRequestForSafety(prompt string, refs []string) (string, []string) {
	cleaned := sanitizeJdSafetyPromptTerms(prompt)
	nextRefs := append([]string(nil), refs...)
	if len(refs) > 5 {
		poseCount := len(refs) - 5
		trimmed := make([]string, 0, 5)
		trimmed = append(trimmed, refs[0])
		trimmed = append(trimmed, refs[len(refs)-4:]...)
		nextRefs = trimmed

		// 必须在空镜重编号（@图(2+poseCount+i) -> @图(2+i)）之前先剥离所有旧线稿 @图2..@图(1+poseCount) 引用，
		// 避免当 poseCount=1 时 @图2→左上格 被误保留或错指到重编号后的空镜 @图2。
		cleaned = safetyGridPoseGuideRe.ReplaceAllString(cleaned, "")
		cleaned = safetyGridQuadPairRe.ReplaceAllString(cleaned, "全组")
		cleaned = safetyGridShotPoseRefRe.ReplaceAllString(cleaned, "，自由舒展日常抓拍")
		cleaned = strings.ReplaceAll(cleaned, "柔和参考对应线稿动势", "自由生动日常抓拍")
		for k := 2; k <= 1+poseCount; k++ {
			cleaned = strings.ReplaceAll(cleaned, fmt.Sprintf("动作走势柔和参考 @图%d", k), "自由舒展日常抓拍")
		}
		cleaned = strings.ReplaceAll(cleaned, "：；", "：")
		cleaned = strings.ReplaceAll(cleaned, "。。", "。")

		// 安全完成空镜重新编号：@图(2+poseCount+i) -> @图(2+i)
		pairs := make([]string, 0, 8)
		for i := 0; i < 4; i++ {
			pairs = append(pairs, fmt.Sprintf("@图%d", 2+poseCount+i), fmt.Sprintf("@图%d", 2+i))
		}
		cleaned = strings.NewReplacer(pairs...).Replace(cleaned)
	}
	const safetyNote = "【合规安全自愈重拍】：仅呈现成年人正常得体日常穿搭生活实拍，画面松弛健康自然，不依赖骨架线稿，不含任何敏感或未成年人要素。"
	if !strings.Contains(cleaned, "【合规安全自愈重拍】") {
		cleaned = strings.TrimSpace(cleaned) + "\n" + safetyNote
	}
	return cleaned, nextRefs
}

// downgradeSingleShotForSafety 在单镜头重试触发安全拦截时剥离线稿参考并脱敏提示词。
func downgradeSingleShotForSafety(prompt string, refs []string, roles []string) (string, []string, []string) {
	cleaned := sanitizeJdSafetyPromptTerms(prompt)
	nextRefs := make([]string, 0, len(refs))
	nextRoles := make([]string, 0, len(roles))
	for i, role := range roles {
		if role == "pose" {
			continue
		}
		nextRoles = append(nextRoles, role)
		if i < len(refs) {
			nextRefs = append(nextRefs, refs[i])
		}
	}
	if len(nextRoles) == len(nextRefs) && len(nextRoles) > 0 {
		cleaned = sanitizeAndAlignShotPromptRefs(cleaned, nextRoles)
	}
	return cleaned, nextRefs, nextRoles
}

// buildJdGraphicModelFailoverChain 构造京东图文四宫格三级容灾模型链：
// 主用配置模型（默认 gpt-image-2） -> 大规模故障时自动切 seedream-v5.5 -> 最终兜底 seedream-v5-flash。
func buildJdGraphicModelFailoverChain(primaryModel string, strictSelfHost bool) []string {
	primary := strings.TrimSpace(primaryModel)
	if primary == "" {
		primary = "gpt-image-2"
	}
	if strictSelfHost {
		return []string{primary}
	}
	chain := []string{primary}
	appendIfNew := func(m string) {
		low := strings.ToLower(strings.TrimSpace(m))
		for _, cur := range chain {
			cl := strings.ToLower(strings.TrimSpace(cur))
			if cl == low {
				return
			}
			if low == "doubao-seedream-5-0-flash-260915" && (cl == "seedream-v5-flash" || cl == "seedream-5.0-flash") {
				return
			}
		}
		chain = append(chain, m)
	}
	appendIfNew("seedream-v5.5")
	appendIfNew("doubao-seedream-5-0-flash-260915")
	return chain
}
