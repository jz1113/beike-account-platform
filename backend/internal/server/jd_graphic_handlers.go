package server

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha1"
	"crypto/tls"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/net/http/httpproxy"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

// JdProductCollector 由 YuntuBridge（或测试替身）实现，桥接云图万邦电商采集接口。
type JdProductCollector interface {
	CollectEcommerceProduct(ctx context.Context, srcReq *http.Request, skuOrURL, wanbangKey, wanbangSecret string, forceRefresh bool) (*model.JdSkuPoolItem, int, error)
}

func maskSecretPreview(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	n := utf8.RuneCountInString(s)
	if n <= 4 {
		return "****"
	}
	runes := []rune(s)
	return string(runes[:2]) + "****" + string(runes[n-2:])
}

func (s *Server) resolveJdWanbangCredentials(r *http.Request) (key, secret, source string) {
	if r != nil {
		hk := strings.TrimSpace(r.Header.Get("x-wanbang-key"))
		hs := strings.TrimSpace(r.Header.Get("x-wanbang-secret"))
		if hk != "" && hs != "" {
			return hk, hs, "request_header"
		}
	}
	if cfg, err := s.store.GetJdWanbangConfig(); err == nil {
		if strings.TrimSpace(cfg.APIKey) != "" && strings.TrimSpace(cfg.APISecret) != "" {
			return strings.TrimSpace(cfg.APIKey), strings.TrimSpace(cfg.APISecret), "server_config"
		}
	}
	ek := strings.TrimSpace(os.Getenv("WANBANG_API_KEY"))
	es := strings.TrimSpace(os.Getenv("WANBANG_API_SECRET"))
	if ek != "" && es != "" {
		return ek, es, "env"
	}
	return "", "", "none"
}

func (s *Server) handleGetJdWanbangConfig(w http.ResponseWriter, r *http.Request) {
	key, secret, source := s.resolveJdWanbangCredentials(nil)
	cfg, _ := s.store.GetJdWanbangConfig()
	writeOK(w, map[string]any{
		"configured":   key != "" && secret != "",
		"source":       source,
		"maskedKey":    maskSecretPreview(key),
		"maskedSecret": maskSecretPreview(secret),
		"updatedBy":    cfg.UpdatedBy,
		"updatedAt":    cfg.UpdatedAt,
	})
}

func (s *Server) handleSaveJdWanbangConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIKey    string `json:"apiKey"`
		APISecret string `json:"apiSecret"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	req.APIKey = strings.TrimSpace(req.APIKey)
	req.APISecret = strings.TrimSpace(req.APISecret)
	if req.APIKey == "" || req.APISecret == "" {
		writeErr(w, http.StatusBadRequest, "请填写完整的万邦 API Key 和 API Secret")
		return
	}
	_, _, _, actorName, _ := s.actorOrgScope(r)
	if err := s.store.SaveJdWanbangConfig(store.JdWanbangConfig{
		APIKey:    req.APIKey,
		APISecret: req.APISecret,
		UpdatedBy: actorName,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存万邦采集配置失败")
		return
	}
	s.store.RecordBizLog("jd_graphic", 0, "", 0, actorName, "配置万邦采集凭据", "OneBound API", maskSecretPreview(req.APIKey))
	writeOK(w, map[string]any{
		"configured":   true,
		"source":       "server_config",
		"maskedKey":    maskSecretPreview(req.APIKey),
		"maskedSecret": maskSecretPreview(req.APISecret),
	})
}

func (s *Server) handleListJdSkus(w http.ResponseWriter, r *http.Request) {
	s.listJdSkusByBiz(w, r, "graphic")
}

func (s *Server) listJdSkusByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if !isSupplier {
		if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
			orgID = qOrg
		}
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	maxCountFilter, _ := strconv.Atoi(q.Get("maxCount"))
	assignDate := strings.TrimSpace(q.Get("assignDate"))
	startDate := strings.TrimSpace(q.Get("startDate"))
	endDate := strings.TrimSpace(q.Get("endDate"))
	nodeKey := strings.TrimSpace(q.Get("nodeKey"))
	catL1Filter := strings.TrimSpace(q.Get("catL1"))
	catL2Filter := strings.TrimSpace(q.Get("catL2"))
	catL3Filter := strings.TrimSpace(q.Get("catL3"))
	skillClusterFilter := strings.TrimSpace(q.Get("skillCluster"))
	collectStatusFilter := strings.TrimSpace(q.Get("collectStatus"))
	progressFilter := strings.TrimSpace(q.Get("progress"))
	keywordFilter := strings.TrimSpace(q.Get("keyword"))
	onlyMultiviewReady := strings.TrimSpace(q.Get("onlyMultiviewReady")) == "1" || strings.TrimSpace(q.Get("onlyMultiviewReady")) == "true"

	items, err := s.store.ListJdSkuPoolFilteredByBiz(
		bizType,
		orgID,
		assignDate,
		startDate,
		endDate,
		nodeKey,
		catL1Filter,
		catL2Filter,
		catL3Filter,
		skillClusterFilter,
		collectStatusFilter,
		progressFilter,
		keywordFilter,
		limit,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询京东 SKU 采集池失败")
		return
	}
	if maxCountFilter >= 1 && maxCountFilter <= 5 {
		filtered := make([]model.JdSkuPoolItem, 0, len(items))
		for _, it := range items {
			if it.MaxCount == maxCountFilter {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}
	if onlyMultiviewReady {
		filtered := make([]model.JdSkuPoolItem, 0, len(items))
		for _, it := range items {
			if IsJdSkuMultiviewReady(it) {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}

	// 无任何筛选条件时复用主查询结果，避免近万条 SKU 下重复全表扫描
	noExtraFilters := limit == 0 && maxCountFilter == 0 && !onlyMultiviewReady &&
		(catL1Filter == "" || catL1Filter == "ALL") &&
		(catL2Filter == "" || catL2Filter == "ALL") &&
		(catL3Filter == "" || catL3Filter == "ALL") &&
		(skillClusterFilter == "" || skillClusterFilter == "ALL") &&
		(collectStatusFilter == "" || collectStatusFilter == "ALL") &&
		progressFilter == "" && keywordFilter == ""
	hasDateOrNodeScope := (assignDate != "" && assignDate != "ALL") ||
		(startDate != "" && startDate != "ALL") ||
		(endDate != "" && endDate != "ALL") ||
		(nodeKey != "" && nodeKey != "ALL")

	var allPool []model.JdSkuPoolItem
	if noExtraFilters && !hasDateOrNodeScope {
		allPool = items
	} else {
		allPool, err = s.store.ListJdSkuPoolRangeByBiz(bizType, orgID, "", "", "", "", "", "", "", "", "", "", 0)
		if err != nil {
			allPool = items
		}
	}

	scopedForStats := allPool
	if hasDateOrNodeScope {
		if noExtraFilters {
			scopedForStats = items
		} else {
			scopedForStats, err = s.store.ListJdSkuPoolRangeByBiz(bizType, orgID, assignDate, startDate, endDate, nodeKey, "", "", "", "", "", "", 0)
			if err != nil {
				scopedForStats = items
			}
		}
	}

	var (
		collectedCnt       int
		manualSalvageCnt   int
		pendingCollectCnt  int
		failedCollectCnt   int
		multiviewReadyCnt  int
		producedSkus       int
		partialSkus        int
		fullSkus           int
		riskOrRejectedSkus int
		totalSlots         int
		producedPosts      int
		approvedPosts      int
		excellentPosts     int
		pendingAuditPosts  int
	)
	catL1Counts := map[string]int{}
	catL2Counts := map[string]int{}
	catL3Counts := map[string]int{}
	maxCountCounts := map[string]int{}
	clusterMap := map[string]*model.JdSkillClusterOption{}
	for _, it := range scopedForStats {
		if IsJdSkuMultiviewReady(it) {
			multiviewReadyCnt++
		}
		isCollected := it.CollectStatus == "success" || it.CollectStatus == "manual"
		isSalvage := isCollected && store.IsJdSkuManualSalvage(it)
		if isCollected {
			if isSalvage {
				manualSalvageCnt++
			} else {
				collectedCnt++
			}
		} else if it.CollectStatus == "failed" || it.CollectAttempts >= store.MaxJdSkuCollectAttempts {
			failedCollectCnt++
		} else {
			pendingCollectCnt++
		}
		if it.SkillCluster != "" {
			opt, ok := clusterMap[it.SkillCluster]
			if !ok {
				opt = &model.JdSkillClusterOption{
					Key:   it.SkillCluster,
					Label: it.SkillClusterLabel,
				}
				clusterMap[it.SkillCluster] = opt
			}
			opt.Total++
			if !isCollected && it.CollectStatus != "failed" && it.CollectAttempts < store.MaxJdSkuCollectAttempts {
				opt.Pending++
			}
		}
		if it.ProducedCount > 0 {
			producedSkus++
			if it.ProducedCount >= it.MaxCount {
				fullSkus++
			} else {
				partialSkus++
			}
		}
		if it.RejectedCount > 0 || strings.TrimSpace(it.ForbiddenRisk) != "" {
			riskOrRejectedSkus++
		}
		totalSlots += it.MaxCount
		producedPosts += it.ProducedCount
		approvedPosts += it.ApprovedCount
		excellentPosts += it.ExcellentCount
		pendingAuditPosts += it.PendingCount
	}

	hasNonFacetFilter := (collectStatusFilter != "" && collectStatusFilter != "ALL") ||
		progressFilter != "" ||
		keywordFilter != "" ||
		onlyMultiviewReady
	noFacetFilter := (catL1Filter == "" || catL1Filter == "ALL") &&
		(catL2Filter == "" || catL2Filter == "ALL") &&
		(catL3Filter == "" || catL3Filter == "ALL") &&
		(skillClusterFilter == "" || skillClusterFilter == "ALL") &&
		maxCountFilter == 0 && limit == 0

	categoryScope := scopedForStats
	if hasNonFacetFilter {
		if noFacetFilter {
			categoryScope = items
		} else if cs, csErr := s.store.ListJdSkuPoolRangeByBiz(bizType, orgID, assignDate, startDate, endDate, nodeKey, "", "", "", collectStatusFilter, progressFilter, keywordFilter, 0); csErr == nil {
			if onlyMultiviewReady {
				filtered := make([]model.JdSkuPoolItem, 0, len(cs))
				for _, it := range cs {
					if IsJdSkuMultiviewReady(it) {
						filtered = append(filtered, it)
					}
				}
				categoryScope = filtered
			} else {
				categoryScope = cs
			}
		} else {
			categoryScope = items
		}
	}

	matchL1 := catL1Filter != "" && catL1Filter != "ALL"
	matchL2 := catL2Filter != "" && catL2Filter != "ALL"
	matchL3 := catL3Filter != "" && catL3Filter != "ALL"
	matchCluster := skillClusterFilter != "" && skillClusterFilter != "ALL"
	for _, it := range categoryScope {
		if it.CatL1 != "" {
			catL1Counts[it.CatL1]++
		}
		itemMatchL1 := !matchL1 || it.CatL1 == catL1Filter
		if it.CatL2 != "" && itemMatchL1 {
			catL2Counts[it.CatL2]++
		}
		itemMatchL2 := !matchL2 || it.CatL2 == catL2Filter
		itemMatchCluster := !matchCluster || it.SkillCluster == skillClusterFilter
		effL3 := it.CatL3
		if effL3 == "" {
			effL3 = it.CatL2
		}
		if effL3 != "" && itemMatchL1 && itemMatchL2 && itemMatchCluster {
			catL3Counts[effL3]++
		}
		itemMatchL3 := !matchL3 || effL3 == catL3Filter
		if itemMatchL1 && itemMatchL2 && itemMatchL3 && itemMatchCluster {
			maxCountCounts[strconv.Itoa(it.MaxCount)]++
		}
	}

	skillClusters := make([]model.JdSkillClusterOption, 0, len(clusterMap))
	for _, opt := range clusterMap {
		skillClusters = append(skillClusters, *opt)
	}
	sort.Slice(skillClusters, func(i, j int) bool {
		if skillClusters[i].Total != skillClusters[j].Total {
			return skillClusters[i].Total > skillClusters[j].Total
		}
		return skillClusters[i].Key < skillClusters[j].Key
	})

	toSortedByCount := func(m map[string]int) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		sort.Slice(out, func(i, j int) bool {
			if m[out[i]] != m[out[j]] {
				return m[out[i]] > m[out[j]]
			}
			return out[i] < out[j]
		})
		return out
	}

	schedCfg, _ := s.store.GetJdScheduleConfig()
	effectiveAnchor, cycleNodes := store.BuildJdCycleNodes(allPool, schedCfg.AnchorDate)
	if nodeKey == "" || nodeKey == "ALL" {
		if abCnt := s.store.CountAbandonedJdSkusScopedByBiz(bizType, orgID, assignDate, startDate, endDate); abCnt > failedCollectCnt {
			failedCollectCnt = abCnt
		}
	}

	for i := range items {
		items[i].AutoProducing = s.isJdSkuAutoProducing(items[i])
	}
	s.enrichFailedMultiviewPreviewURLs(items)
	s.enqueueJdSkuListPrewarm(items)

	writeOK(w, map[string]any{
		"items": items,
		"summary": map[string]int{
			"totalSkus":          len(scopedForStats),
			"collectedSkus":      collectedCnt,
			"manualSalvageSkus":  manualSalvageCnt,
			"pendingCollectSkus": pendingCollectCnt,
			"failedCollectSkus":  failedCollectCnt,
			"multiviewReadySkus": multiviewReadyCnt,
			"producedSkus":       producedSkus,
			"partialSkus":        partialSkus,
			"fullSkus":           fullSkus,
			"riskOrRejectedSkus": riskOrRejectedSkus,
			"totalSlots":         totalSlots,
			"producedPosts":      producedPosts,
			"producedVideos":     producedPosts,
			"approvedPosts":      approvedPosts,
			"approvedVideos":     approvedPosts,
			"excellentPosts":     excellentPosts,
			"pendingAuditPosts":  pendingAuditPosts,
		},
		"categories": map[string][]string{
			"catL1": toSortedByCount(catL1Counts),
			"catL2": toSortedByCount(catL2Counts),
			"catL3": toSortedByCount(catL3Counts),
		},
		"categoryCounts": map[string]map[string]int{
			"catL1":    catL1Counts,
			"catL2":    catL2Counts,
			"catL3":    catL3Counts,
			"maxCount": maxCountCounts,
		},
		"skillClusters": skillClusters,
		"schedule": map[string]any{
			"anchorDate":          schedCfg.AnchorDate,
			"effectiveAnchorDate": effectiveAnchor,
			"nodes":               cycleNodes,
		},
	})
}

func (s *Server) handleGetJdSkuDetail(w http.ResponseWriter, r *http.Request) {
	s.getJdSkuDetailByBiz(w, r, "graphic")
}

func (s *Server) getJdSkuDetailByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	queryOrgID := orgID
	if !isSupplier {
		if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
			queryOrgID = qOrg
		} else {
			queryOrgID = 0
		}
	}

	rawID := strings.TrimSpace(r.PathValue("id"))
	parsedID, _ := strconv.ParseInt(rawID, 10, 64)
	skuCode := strings.TrimSpace(r.URL.Query().Get("skuId"))
	if parsedID <= 0 && skuCode == "" {
		skuCode = rawID
	}
	assignDate := strings.TrimSpace(r.URL.Query().Get("assignDate"))
	nodeKey := strings.TrimSpace(r.URL.Query().Get("nodeKey"))

	res, err := s.store.GetJdSkuPoolWithItemsByBiz(bizType, queryOrgID, parsedID, skuCode, assignDate, nodeKey)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询商品详情失败")
		return
	}
	// 若按 ID 未匹配而原始参数可能为 SKU 编号，尝试按 SKU 编号兜底查询
	if res == nil && parsedID > 0 && skuCode == "" {
		res, err = s.store.GetJdSkuPoolWithItemsByBiz(bizType, queryOrgID, 0, rawID, assignDate, nodeKey)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "查询商品详情失败")
			return
		}
	}
	if res == nil || res.Item == nil {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在或无权查看")
		return
	}
	if isSupplier && res.Item.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权查看其他机构的 SKU 详情")
		return
	}
	res.Item.AutoProducing = s.isJdSkuAutoProducing(*res.Item)
	s.enrichOneFailedMultiviewPreviewURL(res.Item)
	s.enqueueJdSkuDetailPrewarm(res)
	writeOK(w, res)
}

func (s *Server) handleSaveJdSku(w http.ResponseWriter, r *http.Request) {
	s.saveJdSkuByBiz(w, r, "graphic")
}

func (s *Server) saveJdSkuByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	projectKey := "jd_graphic"
	if bizType == "video" {
		projectKey = "jd_video"
	}
	var req model.JdSkuPoolItem
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	req.BizType = bizType
	if rawID := r.PathValue("id"); rawID != "" {
		parsed, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || parsed <= 0 {
			writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
			return
		}
		req.ID = parsed
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	if req.ID > 0 {
		existing, err := s.store.GetJdSkuPoolItem(req.ID)
		if err != nil || existing == nil || store.NormalizeJdSkuBizType(existing.BizType) != bizType {
			writeErr(w, http.StatusNotFound, "SKU 记录不存在")
			return
		}
		if isSupplier && existing.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权编辑其他机构的 SKU 资料")
			return
		}
		// 若仅修改名称/类目/maxCount，保留原有所属日期、采集锚点与方向
		if req.SkuID == "" {
			req.SkuID = existing.SkuID
		}
		if req.AssignDate == "" {
			req.AssignDate = existing.AssignDate
		}
		if req.SourceSheet == "" {
			req.SourceSheet = existing.SourceSheet
		}
		if req.SkuName == "" {
			req.SkuName = existing.SkuName
		}
		if req.CatL1 == "" {
			req.CatL1 = existing.CatL1
		}
		if req.CatL2 == "" {
			req.CatL2 = existing.CatL2
		}
		if req.CatL3 == "" {
			req.CatL3 = existing.CatL3
		}
		if req.MaxCount <= 0 {
			req.MaxCount = existing.MaxCount
		}
		if req.CollectedTitle == "" {
			req.CollectedTitle = existing.CollectedTitle
		}
		if req.CoverURL == "" {
			req.CoverURL = existing.CoverURL
		}
		if req.Price == 0 {
			req.Price = existing.Price
		}
		if req.Brand == "" {
			req.Brand = existing.Brand
		}
		if req.ShopName == "" {
			req.ShopName = existing.ShopName
		}
		if req.MainImages == nil {
			req.MainImages = existing.MainImages
		}
		if req.SkuImages == nil {
			req.SkuImages = existing.SkuImages
		}
		if req.DetailImages == nil {
			req.DetailImages = existing.DetailImages
		}
		if req.Props == nil {
			req.Props = existing.Props
		}
		if req.SkuSpecs == nil {
			req.SkuSpecs = existing.SkuSpecs
		}
		if req.Directions == nil {
			req.Directions = existing.Directions
		}
		if req.ImageFilter == nil {
			req.ImageFilter = existing.ImageFilter
		}
		if req.CollectStatus == "" {
			req.CollectStatus = existing.CollectStatus
		}
		if req.CollectSource == "" {
			req.CollectSource = existing.CollectSource
		}
		if req.CollectedAt == 0 {
			req.CollectedAt = existing.CollectedAt
		}
		req.OrgID = existing.OrgID
		req.OrgName = existing.OrgName
	} else {
		req.OrgID = orgID
		req.OrgName = orgName
		req.CreatorID = uid
		req.CreatorName = actorName
		if len(req.MainImages) > 0 && (req.CollectStatus == "" || req.CollectStatus == "pending") {
			req.CollectStatus = "manual"
			if req.CollectSource == "" {
				req.CollectSource = "手工建档录入"
			}
			if req.CollectedAt == 0 {
				req.CollectedAt = time.Now().UnixMilli()
			}
		}
	}

	savedID, err := s.store.SaveJdSkuPoolItem(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, _ := s.store.GetJdSkuPoolItem(savedID)
	s.store.RecordBizLog(projectKey, orgID, orgName, uid, actorName, "保存SKU池记录", req.SkuName, fmt.Sprintf("SKU=%s 可制作=%d", req.SkuID, store.ClampJdMaxCount(req.MaxCount)))
	writeOK(w, saved)
}

func (s *Server) handleDeleteJdSku(w http.ResponseWriter, r *http.Request) {
	s.deleteJdSkuByBiz(w, r, "graphic")
}

func (s *Server) deleteJdSkuByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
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
	if isSupplier {
		writeErr(w, http.StatusForbidden, "外部供应商无权删除公共 SKU 池记录")
		return
	}
	existing, _ := s.store.GetJdSkuPoolItem(id)
	if existing == nil || store.NormalizeJdSkuBizType(existing.BizType) != bizType {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权删除其他机构的 SKU 记录")
		return
	}
	if err := s.store.DeleteJdSkuPoolItem(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "删除 SKU 失败")
		return
	}
	cloudSeen := make(map[string]bool)
	var candidateURLs []string
	candidateURLs = append(candidateURLs, existing.SkuImages...)
	candidateURLs = append(candidateURLs, existing.MainImages...)
	if strings.TrimSpace(existing.CoverURL) != "" {
		candidateURLs = append(candidateURLs, existing.CoverURL)
	}
	if existing.Multiview != nil && strings.TrimSpace(existing.Multiview.URL) != "" {
		candidateURLs = append(candidateURLs, existing.Multiview.URL)
	}
	var deletedMedia []model.JdAuditDeletedMedia
	cloudDeletedCnt := 0
	for _, rawU := range candidateURLs {
		u := strings.TrimSpace(rawU)
		if u == "" {
			continue
		}
		k := s.resolveManagedObjectKeyFromURL(u)
		if k == "" || cloudSeen[k] {
			continue
		}
		cloudSeen[k] = true
		if cnt, cErr := s.store.CountJdSkuPoolURLRefs(id, u); cErr == nil && cnt == 0 {
			attempted, okDel := s.deleteJdObjectTracked(r.Context(), k)
			if okDel {
				cloudDeletedCnt++
			}
			deletedMedia = append(deletedMedia, model.JdAuditDeletedMedia{
				Scope:          "sku_image",
				FileName:       filepath.Base(strings.SplitN(u, "?", 2)[0]),
				OriginalURL:    u,
				ObjectKey:      k,
				LocalDeleted:   true,
				CloudDeleted:   okDel,
				PurgeConfirmed: !attempted || okDel,
			})
		}
	}
	if bizType == "graphic" && len(deletedMedia) > 0 {
		_, _ = s.store.InsertJdAuditFeedback(model.JdAuditFeedback{
			SkuPoolID:    existing.ID,
			SkuID:        existing.SkuID,
			ActionType:   "sku_image_delete",
			Reasons:      []string{"彻底放弃并删除SKU"},
			CustomNote:   existing.SkuName,
			DeletedMedia: deletedMedia,
			AuditorName:  actorName,
		})
	}
	s.store.RecordBizLog(projectKey, orgID, orgName, uid, actorName, "删除SKU池记录", existing.SkuName,
		fmt.Sprintf("SKU=%s · 云端清理=%d", existing.SkuID, cloudDeletedCnt))
	writeOK(w, nil)
}

type jdParsedSkuRow struct {
	Item                model.JdSkuPoolItem
	RawMax              int
	MaxChanged          bool
	IsExplicitShortfall bool
}

type jdImportPreviewRow struct {
	RowNo         int    `json:"rowNo"`
	SkuID         string `json:"skuId"`
	SkuName       string `json:"skuName"`
	CatL1         string `json:"catL1"`
	CatL2         string `json:"catL2"`
	CatL3         string `json:"catL3"`
	RawMaxCount   int    `json:"rawMaxCount"`
	MaxCount      int    `json:"maxCount"`
	Action        string `json:"action"`
	Clamped       bool   `json:"clamped"`
	ForbiddenRisk string `json:"forbiddenRisk"`
}

var jdShortfallDigitsRe = regexp.MustCompile(`-?\d+`)

// parseJdCountCell 解析分配表中的条数/缺口单元格，支持整数、浮点（"3.0"）、全角数字及短带单位文本（如 "3条"、"缺2篇"），同时防止误把长 SKU 编号当成条数。
func parseJdCountCell(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	var normBuf strings.Builder
	normBuf.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= '０' && r <= '９':
			normBuf.WriteRune('0' + (r - '０'))
		case r == '－':
			normBuf.WriteRune('-')
		default:
			normBuf.WriteRune(r)
		}
	}
	s = strings.TrimSpace(normBuf.String())
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && math.Abs(f) <= 100000 {
		return int(math.Round(f)), true
	}
	low := strings.ToLower(s)
	if len(s) <= 32 && !strings.Contains(low, "http") {
		matches := jdShortfallDigitsRe.FindAllString(s, -1)
		if len(matches) == 1 {
			m := matches[0]
			digitsOnly := strings.TrimPrefix(m, "-")
			if len(digitsOnly) > 0 && len(digitsOnly) <= 4 {
				if n, err := strconv.Atoi(m); err == nil {
					return n, true
				}
			}
		}
	}
	return 0, false
}

func isExcludedJdQuotaHeader(hl string) bool {
	for _, kw := range []string{
		"主图", "图片", "参数", "过审", "优质", "驳回", "失败",
		"价格", "金额", "字数", "阅读", "点击", "互动", "曝光",
		"天数", "时间", "日期", "排名", "编号", "编码", "url",
		"链接", "状态", "规格", "品牌", "店铺", "sku",
	} {
		if strings.Contains(hl, kw) {
			return true
		}
	}
	return false
}

func isJdProducedHeader(hl string) bool {
	for _, kw := range []string{
		"已制作", "已产出", "已生产", "已生成", "已提报",
		"已发布", "已完成", "已有", "已投", "produced_count",
	} {
		if strings.Contains(hl, kw) {
			return true
		}
	}
	return hl == "produced"
}

func isJdShortfallHeader(hl string) bool {
	for _, kw := range []string{
		"缺", "差额", "待补", "需补", "补量",
		"待制作", "待生产", "待生成", "待产",
		"需制作", "需生产", "需生成", "剩余",
		"shortfall", "missing", "remaining", "need_count", "gap",
	} {
		if strings.Contains(hl, kw) {
			return true
		}
	}
	return false
}

func isJdMaxQuotaHeader(hl string) bool {
	for _, kw := range []string{
		"最大", "可制作", "可制数", "可生产", "可生成",
		"可提报", "可投", "配额", "分配数", "分配条",
		"分配篇", "目标", "需求", "上限", "篇数",
		"条数", "数量", "max_count", "maxcount", "quota",
	} {
		if strings.Contains(hl, kw) {
			return true
		}
	}
	return hl == "count"
}

func parseJdSkuRows(rows [][]string) ([]jdParsedSkuRow, int) {
	out, skipped, _ := parseJdSkuRowsWithStats(rows, 1)
	return out, skipped
}

func parseJdSkuRowsWithStats(rows [][]string, defaultMax int) ([]jdParsedSkuRow, int, int) {
	if len(rows) == 0 {
		return nil, 0, 0
	}
	if defaultMax <= 0 {
		defaultMax = 1
	}
	defaultMax = store.ClampJdMaxCount(defaultMax)

	startIdx := 0
	hCatL1, hCatL2, hCatL3, hSku, hName := -1, -1, -1, -1, -1
	hShortfall, hMax, hProduced, hDate, hSource := -1, -1, -1, -1, -1
	header := rows[0]
	hasHeader := false
	for idx, h := range header {
		hl := strings.TrimSpace(strings.ToLower(h))
		if hl == "" {
			continue
		}
		switch {
		case strings.Contains(hl, "一级") || strings.Contains(hl, "first_cate") || strings.Contains(hl, "cat_l1") || hl == "cate1":
			hCatL1 = idx
			hasHeader = true
		case strings.Contains(hl, "二级") || strings.Contains(hl, "second_cate") || strings.Contains(hl, "cat_l2") || hl == "cate2":
			hCatL2 = idx
			hasHeader = true
		case strings.Contains(hl, "三级") || strings.Contains(hl, "third_cate") || strings.Contains(hl, "cat_l3") || hl == "cate3":
			hCatL3 = idx
			hasHeader = true
		case (strings.Contains(hl, "sku") && (strings.Contains(hl, "编") || strings.Contains(hl, "id") || strings.Contains(hl, "号") || strings.Contains(hl, "码") || hl == "sku")) || hl == "商品编号" || hl == "商品编码" || hl == "商品id":
			hSku = idx
			hasHeader = true
		case hl == "sku_name" || hl == "skuname" || strings.Contains(hl, "名称") || strings.Contains(hl, "商品名") || strings.Contains(hl, "商品标题") ||
			(strings.Contains(hl, "商品") && !strings.Contains(hl, "分类") && !strings.Contains(hl, "类目") && !strings.Contains(hl, "sku") && !strings.Contains(hl, "编") && !strings.Contains(hl, "id") && !strings.Contains(hl, "状态") && !strings.Contains(hl, "链接")):
			hName = idx
			hasHeader = true
		case strings.Contains(hl, "归属日期") || strings.Contains(hl, "所属日期") || strings.Contains(hl, "分配日期") || hl == "日期":
			hDate = idx
			hasHeader = true
		case strings.Contains(hl, "来源表") || strings.Contains(hl, "来源文件"):
			hSource = idx
			hasHeader = true
		case !isExcludedJdQuotaHeader(hl) && isJdProducedHeader(hl):
			if hProduced < 0 {
				hProduced = idx
			}
			hasHeader = true
		case !isExcludedJdQuotaHeader(hl) && isJdShortfallHeader(hl):
			if hShortfall < 0 || strings.Contains(hl, "缺") {
				hShortfall = idx
			}
			hasHeader = true
		case !isExcludedJdQuotaHeader(hl) && isJdMaxQuotaHeader(hl):
			if hMax < 0 {
				hMax = idx
			}
			hasHeader = true
		}
	}

	colCatL1, colCatL2, colCatL3, colSku, colName := 0, 1, 2, 3, 4
	colShortfall, colMax, colProduced, colDate, colSource := -1, -1, -1, -1, -1
	if hasHeader {
		startIdx = 1
		colCatL1, colCatL2, colCatL3, colSku, colName = hCatL1, hCatL2, hCatL3, hSku, hName
		colShortfall, colMax, colProduced, colDate, colSource = hShortfall, hMax, hProduced, hDate, hSource
		if colSku < 0 && len(header) >= 4 && colCatL1 != 3 && colCatL2 != 3 && colCatL3 != 3 && colName != 3 {
			colSku = 3
		}
		if colShortfall < 0 && colMax < 0 && len(header) >= 6 &&
			colCatL1 >= 0 && colCatL2 >= 0 && colSku >= 0 && colName >= 0 &&
			colDate != 5 && colSource != 5 && colProduced != 5 {
			hl5 := strings.TrimSpace(strings.ToLower(header[5]))
			if !isExcludedJdQuotaHeader(hl5) {
				colMax = 5
			}
		}
	}

	cell := func(row []string, idx int) string {
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	out := make([]jdParsedSkuRow, 0, len(rows))
	skipped := 0
	zeroShortfallSkipped := 0
	seen := make(map[string]bool, len(rows))
	for _, row := range rows[startIdx:] {
		if len(row) == 0 {
			continue
		}
		hasNonEmptyCell := false
		for _, c := range row {
			if strings.TrimSpace(c) != "" {
				hasNonEmptyCell = true
				break
			}
		}
		if !hasNonEmptyCell {
			continue
		}
		// 兼容无表头：1~2 列（SKU[, 数量]）、3 列（SKU, 名称, 数量）、4 列（贝壳英文或三分类+SKU）、5 列、6+ 列
		rCatL1, rCatL2, rCatL3 := cell(row, colCatL1), cell(row, colCatL2), cell(row, colCatL3)
		rSkuIdx := colSku
		rName := cell(row, colName)
		effectiveColMax := colMax
		if !hasHeader {
			switch len(row) {
			case 1, 2:
				rSkuIdx = 0
				rCatL1, rCatL2, rCatL3 = "", "", ""
				rName = ""
				if len(row) == 2 {
					effectiveColMax = 1
				}
			case 3:
				rSkuIdx = 0
				rCatL1, rCatL2, rCatL3 = "", "", ""
				rName = cell(row, 1)
				effectiveColMax = 2
			case 4:
				if store.NormalizeJdSkuID(cell(row, 3)) != "" && store.NormalizeJdSkuID(cell(row, 0)) == "" {
					// 贝壳英文 4 列顺序：sku_name, l1, l2, sku_id
					rName = cell(row, 0)
					rCatL1 = cell(row, 1)
					rCatL2 = cell(row, 2)
					rCatL3 = ""
					rSkuIdx = 3
				} else if store.NormalizeJdSkuID(cell(row, 2)) != "" {
					rCatL1 = cell(row, 0)
					rCatL2 = cell(row, 1)
					rCatL3 = ""
					rSkuIdx = 2
					rName = cell(row, 3)
				}
			default:
				if effectiveColMax < 0 && len(row) >= 6 {
					effectiveColMax = 5
				}
			}
		}

		rawSku := cell(row, rSkuIdx)
		sku := store.NormalizeJdSkuID(rawSku)
		if sku == "" {
			skipped++
			continue
		}
		rowAssignDate := ""
		if rawD := cell(row, colDate); rawD != "" {
			rowAssignDate = store.NormalizeJdAssignDate(rawD)
		}
		dedupKey := rowAssignDate + ":" + sku
		if seen[dedupKey] {
			skipped++
			continue
		}
		seen[dedupKey] = true

		rawMax := defaultMax
		hasExplicitMax := false
		isExplicitShortfall := false
		explicitZero := false

		if colShortfall >= 0 {
			if sfVal, ok := parseJdCountCell(cell(row, colShortfall)); ok {
				if sfVal <= 0 {
					explicitZero = true
				} else {
					rawMax = sfVal
					hasExplicitMax = true
					isExplicitShortfall = true
				}
			}
		}
		if !explicitZero && !hasExplicitMax && effectiveColMax >= 0 {
			if mVal, ok := parseJdCountCell(cell(row, effectiveColMax)); ok {
				if colProduced >= 0 {
					if pVal, pOK := parseJdCountCell(cell(row, colProduced)); pOK && pVal >= 0 {
						diff := mVal - pVal
						if diff <= 0 {
							explicitZero = true
						} else {
							rawMax = diff
							hasExplicitMax = true
						}
					} else if mVal <= 0 {
						explicitZero = true
					} else {
						rawMax = mVal
						hasExplicitMax = true
					}
				} else if mVal <= 0 {
					explicitZero = true
				} else {
					rawMax = mVal
					hasExplicitMax = true
				}
			}
		}
		if explicitZero {
			skipped++
			zeroShortfallSkipped++
			continue
		}

		clamped := store.ClampJdMaxCount(rawMax)
		rowSource := cell(row, colSource)
		out = append(out, jdParsedSkuRow{
			Item: model.JdSkuPoolItem{
				SkuID:         sku,
				SkuName:       rName,
				CatL1:         rCatL1,
				CatL2:         rCatL2,
				CatL3:         rCatL3,
				MaxCount:      clamped,
				AssignDate:    rowAssignDate,
				SourceSheet:   rowSource,
				ProductURL:    store.DefaultJdProductURL(sku),
				ForbiddenRisk: store.DetectJdForbiddenRisk(rCatL1, rCatL2, rCatL3, rName),
			},
			RawMax:              rawMax,
			MaxChanged:          hasExplicitMax && rawMax != clamped,
			IsExplicitShortfall: isExplicitShortfall,
		})
	}
	return out, skipped, zeroShortfallSkipped
}

func (s *Server) handleImportJdSkus(w http.ResponseWriter, r *http.Request) {
	s.importJdSkusByBiz(w, r, "graphic")
}

func (s *Server) importJdSkusByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	projectKey := "jd_graphic"
	if bizType == "video" {
		projectKey = "jd_video"
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	dryRun := r.URL.Query().Get("dryRun") == "1" || r.URL.Query().Get("dryRun") == "true"
	rawAssignDate := strings.TrimSpace(r.URL.Query().Get("assignDate"))
	explicitAssignDate := rawAssignDate != ""
	sourceSheet := strings.TrimSpace(r.URL.Query().Get("sourceSheet"))
	defaultMaxCount := 0
	if rawDef := strings.TrimSpace(r.URL.Query().Get("defaultMaxCount")); rawDef != "" {
		if n, err := strconv.Atoi(rawDef); err == nil && n > 0 {
			defaultMaxCount = store.ClampJdMaxCount(n)
		}
	}
	var rows [][]string
	var directItems []model.JdSkuPoolItem

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(MaxMultipartMemoryBytes); err != nil {
			writeErr(w, http.StatusBadRequest, "解析上传文件失败")
			return
		}
		if v := strings.TrimSpace(r.FormValue("dryRun")); v == "1" || v == "true" {
			dryRun = true
		}
		if v := strings.TrimSpace(r.FormValue("assignDate")); v != "" {
			rawAssignDate = v
			explicitAssignDate = true
		}
		if v := strings.TrimSpace(r.FormValue("sourceSheet")); v != "" {
			sourceSheet = v
		}
		if v := strings.TrimSpace(r.FormValue("defaultMaxCount")); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				defaultMaxCount = store.ClampJdMaxCount(n)
			}
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "请选择需要导入的 .xlsx 或 .csv 文件")
			return
		}
		defer file.Close()
		rawBytes, code, errMsg := readUploadedFileBytes(file, MaxTabularUploadBytes)
		if errMsg != "" {
			writeErr(w, code, errMsg)
			return
		}
		if sourceSheet == "" {
			sourceSheet = strings.TrimSpace(hdr.Filename)
		}
		if rawAssignDate == "" {
			rawAssignDate = store.ExtractDateFromFilename(hdr.Filename, time.Now().Year())
		}
		ext := strings.ToLower(filepath.Ext(hdr.Filename))
		if ext == ".csv" {
			cr := csv.NewReader(bytes.NewReader(rawBytes))
			cr.FieldsPerRecord = -1
			parsed, cErr := cr.ReadAll()
			if cErr != nil {
				writeErr(w, http.StatusBadRequest, "读取 CSV 文件失败: "+cErr.Error())
				return
			}
			rows = parsed
		} else {
			xl, xErr := excelize.OpenReader(bytes.NewReader(rawBytes), excelize.Options{UnzipSizeLimit: MaxXlsxUnzipBytes})
			if xErr != nil {
				writeErr(w, http.StatusBadRequest, "读取 Excel 文件失败，请使用标准 .xlsx 或 .csv 表格")
				return
			}
			defer xl.Close()
			sheets := xl.GetSheetList()
			if len(sheets) == 0 {
				writeErr(w, http.StatusBadRequest, "Excel 工作簿为空")
				return
			}
			rowIter, rErr := xl.Rows(sheets[0])
			if rErr != nil {
				writeErr(w, http.StatusBadRequest, "读取工作表行失败")
				return
			}
			for rowIter.Next() {
				cols, cErr := rowIter.Columns()
				if cErr != nil {
					_ = rowIter.Close()
					writeErr(w, http.StatusBadRequest, "读取工作表单元格失败")
					return
				}
				hasVal := false
				for _, c := range cols {
					if strings.TrimSpace(c) != "" {
						hasVal = true
						break
					}
				}
				if hasVal {
					rows = append(rows, cols)
				}
			}
			if iterErr := rowIter.Error(); iterErr != nil {
				_ = rowIter.Close()
				writeErr(w, http.StatusBadRequest, "流式读取 Excel 失败: "+iterErr.Error())
				return
			}
			_ = rowIter.Close()
		}
	} else {
		var req struct {
			RawText         string                `json:"rawText"`
			Items           []model.JdSkuPoolItem `json:"items"`
			DryRun          bool                  `json:"dryRun"`
			AssignDate      string                `json:"assignDate"`
			SourceSheet     string                `json:"sourceSheet"`
			DefaultMaxCount int                   `json:"defaultMaxCount"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, "参数解析失败")
			return
		}
		if req.DryRun {
			dryRun = true
		}
		if strings.TrimSpace(req.AssignDate) != "" {
			rawAssignDate = strings.TrimSpace(req.AssignDate)
			explicitAssignDate = true
		}
		if strings.TrimSpace(req.SourceSheet) != "" {
			sourceSheet = strings.TrimSpace(req.SourceSheet)
		}
		if req.DefaultMaxCount > 0 {
			defaultMaxCount = store.ClampJdMaxCount(req.DefaultMaxCount)
		}
		if sourceSheet == "" {
			sourceSheet = "粘贴文本导表"
		}
		if len(req.Items) > 0 {
			directItems = req.Items
		} else {
			for _, line := range strings.Split(req.RawText, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				if strings.Contains(line, "\t") {
					rows = append(rows, strings.Split(line, "\t"))
				} else {
					cr := csv.NewReader(strings.NewReader(line))
					cr.FieldsPerRecord = -1
					if rec, rErr := cr.Read(); rErr == nil && len(rec) > 0 {
						rows = append(rows, rec)
					} else {
						rows = append(rows, strings.Split(line, ","))
					}
				}
			}
		}
	}

	assignDate := store.NormalizeJdAssignDate(rawAssignDate)
	if defaultMaxCount <= 0 {
		defaultMaxCount = 1
	}

	var parsedRows []jdParsedSkuRow
	skipped := 0
	zeroShortfallSkipped := 0
	if len(directItems) > 0 {
		for _, it := range directItems {
			sku := store.NormalizeJdSkuID(it.SkuID)
			if sku == "" {
				skipped++
				continue
			}
			rawMax := it.MaxCount
			if rawMax <= 0 {
				rawMax = defaultMaxCount
			}
			clamped := store.ClampJdMaxCount(rawMax)
			it.SkuID = sku
			it.MaxCount = clamped
			if explicitAssignDate || strings.TrimSpace(it.AssignDate) == "" {
				it.AssignDate = assignDate
			} else {
				it.AssignDate = store.NormalizeJdAssignDate(it.AssignDate)
			}
			if strings.TrimSpace(it.SourceSheet) == "" {
				it.SourceSheet = sourceSheet
			}
			it.ForbiddenRisk = store.DetectJdForbiddenRisk(it.CatL1, it.CatL2, it.CatL3, it.SkuName)
			parsedRows = append(parsedRows, jdParsedSkuRow{
				Item:       it,
				RawMax:     rawMax,
				MaxChanged: it.MaxCount != rawMax,
			})
		}
	} else {
		parsedRows, skipped, zeroShortfallSkipped = parseJdSkuRowsWithStats(rows, defaultMaxCount)
	}

	if len(parsedRows) == 0 {
		if zeroShortfallSkipped > 0 {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("表格中 %d 条 SKU 缺口均为 0 条，无需导入或生成", zeroShortfallSkipped))
			return
		}
		writeErr(w, http.StatusBadRequest, "未解析到有效 SKU 行，请确认包含「商品sku编号」列")
		return
	}

	minDate, maxDate := "", ""
	for i := range parsedRows {
		if explicitAssignDate || strings.TrimSpace(parsedRows[i].Item.AssignDate) == "" {
			parsedRows[i].Item.AssignDate = assignDate
		} else {
			parsedRows[i].Item.AssignDate = store.NormalizeJdAssignDate(parsedRows[i].Item.AssignDate)
		}
		if parsedRows[i].Item.SourceSheet == "" {
			parsedRows[i].Item.SourceSheet = sourceSheet
		}
		d := parsedRows[i].Item.AssignDate
		if minDate == "" || d < minDate {
			minDate = d
		}
		if maxDate == "" || d > maxDate {
			maxDate = d
		}
	}

	existingByKey := make(map[string]model.JdSkuPoolItem)
	if existingList, err := s.store.ListJdSkuPoolRangeByBiz(bizType, orgID, "", minDate, maxDate, "", "", "", "", "", "", "", 0); err == nil {
		for _, ex := range existingList {
			k := store.NormalizeJdAssignDate(ex.AssignDate) + ":" + store.NormalizeJdSkuID(ex.SkuID)
			if _, exists := existingByKey[k]; !exists {
				existingByKey[k] = ex
			}
		}
	}

	clampedCount := 0
	riskCount := 0
	totalSlots := 0
	itemsToSave := make([]model.JdSkuPoolItem, 0, len(parsedRows))
	for i := range parsedRows {
		k := parsedRows[i].Item.AssignDate + ":" + parsedRows[i].Item.SkuID
		if ex, exists := existingByKey[k]; exists {
			activeProduced := ex.ApprovedCount + ex.PendingCount
			if activeProduced > 0 {
				if parsedRows[i].IsExplicitShortfall {
					desired := activeProduced + parsedRows[i].RawMax
					clamped := store.ClampJdMaxCount(desired)
					parsedRows[i].RawMax = desired
					parsedRows[i].Item.MaxCount = clamped
					parsedRows[i].MaxChanged = desired != clamped
				} else if activeProduced > parsedRows[i].Item.MaxCount {
					parsedRows[i].Item.MaxCount = store.ClampJdMaxCount(activeProduced)
				}
			}
		}
		if parsedRows[i].MaxChanged {
			clampedCount++
		}
		if parsedRows[i].Item.ForbiddenRisk != "" {
			riskCount++
		}
		totalSlots += parsedRows[i].Item.MaxCount
		itemsToSave = append(itemsToSave, parsedRows[i].Item)
	}

	schedCfg, _ := s.store.GetJdScheduleConfig()
	anchor := schedCfg.AnchorDate
	if strings.TrimSpace(anchor) == "" {
		existingAll, _ := s.store.ListJdSkuPoolRangeByBiz(bizType, orgID, "", "", "", "", "", "", "", "", "", "", 0)
		for _, ex := range existingAll {
			if ex.AssignDate != "" && (anchor == "" || ex.AssignDate < anchor) {
				anchor = ex.AssignDate
			}
		}
		if anchor == "" || assignDate < anchor {
			anchor = assignDate
		}
	}
	coord := store.ComputeJdThreeDayNode(assignDate, anchor)

	if dryRun {
		willCreate, willUpdate := 0, 0
		preview := make([]jdImportPreviewRow, 0, 50)
		for idx, pr := range parsedRows {
			action := "create"
			k := pr.Item.AssignDate + ":" + pr.Item.SkuID
			if _, exists := existingByKey[k]; exists {
				action = "update"
				willUpdate++
			} else {
				willCreate++
			}
			if idx < 50 {
				preview = append(preview, jdImportPreviewRow{
					RowNo:         idx + 1,
					SkuID:         pr.Item.SkuID,
					SkuName:       pr.Item.SkuName,
					CatL1:         pr.Item.CatL1,
					CatL2:         pr.Item.CatL2,
					CatL3:         pr.Item.CatL3,
					RawMaxCount:   pr.RawMax,
					MaxCount:      pr.Item.MaxCount,
					Action:        action,
					Clamped:       pr.MaxChanged,
					ForbiddenRisk: pr.Item.ForbiddenRisk,
				})
			}
		}
		writeOK(w, map[string]any{
			"dryRun":               true,
			"assignDate":           assignDate,
			"sourceSheet":          sourceSheet,
			"nodeKey":              coord.NodeKey,
			"nodeIndex":            coord.NodeIndex,
			"nodeLabel":            coord.NodeLabel,
			"nodeRange":            coord.NodeRange,
			"dayInNode":            coord.DayInNode,
			"totalRows":            len(parsedRows),
			"willCreate":           willCreate,
			"willUpdate":           willUpdate,
			"skipped":              skipped,
			"zeroShortfallSkipped": zeroShortfallSkipped,
			"clampedCount":         clampedCount,
			"riskCount":            riskCount,
			"totalSlots":           totalSlots,
			"preview":              preview,
		})
		return
	}

	created, updated, err := s.store.UpsertJdSkuPoolBatchByBiz(bizType, orgID, orgName, uid, actorName, itemsToSave)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "导入 SKU 池失败: "+err.Error())
		return
	}
	s.store.RecordBizLog(projectKey, orgID, orgName, uid, actorName, "批量导入每日SKU表", fmt.Sprintf("日期=%s (%s·D%d) 新增 %d · 更新 %d · 合计槽位 %d", assignDate, coord.NodeLabel, coord.DayInNode, created, updated, totalSlots), sourceSheet)

	// 导入图文或视频表格后自动触发后台采集（已配置万邦凭据时生效；若正在采集中则登记待补采）
	autoCollectStarted := false
	if (bizType == "graphic" || bizType == "video") && created+updated > 0 {
		if wbKey, wbSecret, _ := s.resolveJdWanbangCredentials(r); wbKey != "" && wbSecret != "" {
			_, colCode, _ := s.StartJdCollectJobByBizInternal(bizType, jdCollectJobStartReq{
				Concurrency: defaultJdCollectConcurrency,
				MaxAttempts: defaultJdCollectMaxAttempts,
			}, r, uid, orgID, orgName, actorName, isSupplier)
			if colCode == http.StatusOK {
				autoCollectStarted = true
			} else if colCode == http.StatusConflict {
				s.getJdCollectJobStateForBiz(bizType).recheckPending.Store(true)
				autoCollectStarted = true
			}
		}
	}

	// 已采集就绪的存量 SKU 在二次导表扩容缺口后，自动排入后台按缺口补齐生成
	autoProduceEnqueued := 0
	if (bizType == "graphic" || bizType == "video") && created+updated > 0 && s.jdAutoProduceActive.Load() {
		importedKeys := make(map[string]bool, len(itemsToSave))
		for _, it := range itemsToSave {
			importedKeys[store.NormalizeJdAssignDate(it.AssignDate)+":"+store.NormalizeJdSkuID(it.SkuID)] = true
		}
		if refreshedList, lErr := s.store.ListJdSkuPoolRangeByBiz(bizType, orgID, "", minDate, maxDate, "", "", "", "", "", "", "", 0); lErr == nil {
			clientIP := extractClientIP(r)
			for _, it := range refreshedList {
				k := store.NormalizeJdAssignDate(it.AssignDate) + ":" + store.NormalizeJdSkuID(it.SkuID)
				if !importedKeys[k] {
					continue
				}
				ready := (it.CollectStatus == "success" || it.CollectStatus == "manual") &&
					!store.IsJdSkuManualSalvage(it) &&
					hasJdSkuUsableImage(&it)
				if !ready {
					continue
				}
				activeProduced := it.ApprovedCount + it.PendingCount
				targetSlots := store.ClampJdMaxCount(it.MaxCount)
				if activeProduced < targetSlots || it.RejectedCount > 0 {
					itCopy := it
					if s.enqueueJdAutoProduce(&itCopy, uid, orgID, orgName, actorName, clientIP, isSupplier) {
						autoProduceEnqueued++
					}
				}
			}
		}
	}

	writeOK(w, map[string]any{
		"created":              created,
		"updated":              updated,
		"skipped":              skipped,
		"zeroShortfallSkipped": zeroShortfallSkipped,
		"total":                created + updated,
		"clampedCount":         clampedCount,
		"riskCount":            riskCount,
		"totalSlots":           totalSlots,
		"assignDate":           assignDate,
		"sourceSheet":          sourceSheet,
		"nodeKey":              coord.NodeKey,
		"nodeIndex":            coord.NodeIndex,
		"nodeLabel":            coord.NodeLabel,
		"nodeRange":            coord.NodeRange,
		"dayInNode":            coord.DayInNode,
		"autoCollectStarted":   autoCollectStarted,
		"autoProduceEnqueued":  autoProduceEnqueued,
	})
}

func (s *Server) handleJdSkuTemplateXlsx(w http.ResponseWriter, _ *http.Request) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := "SKU分配表"
	f.SetSheetName("Sheet1", sheet)
	headers := []string{"商品一级分类名称", "商品二级分类名称", "商品三级分类名称", "商品sku编号", "Sku名称", "最大可制作"}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
	}
	sample := []any{"电脑、办公", "外设产品", "扩展坞", "100007751145", "华为（HUAWEI）MateDock 3 扩展坞（白色）", 2}
	for i, v := range sample {
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		_ = f.SetCellValue(sheet, cell, v)
	}
	_ = f.SetColWidth(sheet, "A", "F", 22)
	buf, err := f.WriteToBuffer()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成模板失败")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="jd-graphic-sku-template.xlsx"`)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) markJdSkuCollectFailed(skuItem *model.JdSkuPoolItem, errMsg string) {
	if skuItem == nil || skuItem.ID <= 0 {
		return
	}
	_ = s.store.UpdateJdSkuCollectResult(skuItem.ID, model.JdSkuPoolItem{
		CollectedTitle: skuItem.CollectedTitle,
		ProductURL:     skuItem.ProductURL,
		CoverURL:       skuItem.CoverURL,
		Price:          skuItem.Price,
		Brand:          skuItem.Brand,
		ShopName:       skuItem.ShopName,
		MainImages:     skuItem.MainImages,
		SkuImages:      skuItem.SkuImages,
		DetailImages:   skuItem.DetailImages,
		Props:          skuItem.Props,
		SkuSpecs:       skuItem.SkuSpecs,
		ImageFilter:    skuItem.ImageFilter,
		CollectStatus:  "failed",
		CollectSource:  skuItem.CollectSource,
		CollectError:   errMsg,
		CollectedAt:    skuItem.CollectedAt,
	})
}

func (s *Server) handleShuffleJdSkuMaxCount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs          []int64 `json:"ids"`
		AssignDate   string  `json:"assignDate"`
		StartDate    string  `json:"startDate"`
		EndDate      string  `json:"endDate"`
		NodeKey      string  `json:"nodeKey"`
		CatL1        string  `json:"catL1"`
		SkillCluster string  `json:"skillCluster"`
		CatL3        string  `json:"catL3"`
		Keyword      string  `json:"keyword"`
		MinCount     int     `json:"minCount"`
		MaxCount     int     `json:"maxCount"`
	}
	_ = decodeJSON(r, &req)
	uid, orgID, orgName, actorName, _ := s.actorOrgScope(r)
	updated, dist, totalSlots, err := s.store.ShuffleJdSkuMaxCounts(
		orgID,
		req.IDs,
		strings.TrimSpace(req.AssignDate),
		strings.TrimSpace(req.StartDate),
		strings.TrimSpace(req.EndDate),
		strings.TrimSpace(req.NodeKey),
		strings.TrimSpace(req.CatL1),
		strings.TrimSpace(req.SkillCluster),
		strings.TrimSpace(req.CatL3),
		strings.TrimSpace(req.Keyword),
		req.MinCount,
		req.MaxCount,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "批量乱序分配可制作条数失败: "+err.Error())
		return
	}
	if updated == 0 {
		writeErr(w, http.StatusBadRequest, "当前筛选范围内没有可调整配额的 SKU")
		return
	}
	distJSON := make(map[string]int, len(dist))
	for k, v := range dist {
		distJSON[strconv.Itoa(k)] = v
	}
	s.store.RecordBizLog(
		"jd_graphic",
		orgID,
		orgName,
		uid,
		actorName,
		"批量乱序分配可制作条数",
		fmt.Sprintf("共 %d 条 · 总槽位 %d", updated, totalSlots),
		fmt.Sprintf("1条=%d / 2条=%d / 3条=%d / 4条=%d / 5条=%d", dist[1], dist[2], dist[3], dist[4], dist[5]),
	)
	writeOK(w, map[string]any{
		"updated":      updated,
		"distribution": distJSON,
		"totalSlots":   totalSlots,
	})
}

func (s *Server) handlePruneJdDemoSkus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MaxPerCategory int  `json:"maxPerCategory"`
		DeletePending  bool `json:"deletePending"`
	}
	_ = decodeJSON(r, &req)
	if req.MaxPerCategory <= 0 {
		req.MaxPerCategory = 100
	}
	uid, orgID, orgName, actorName, _ := s.actorOrgScope(r)
	res, err := s.store.PruneJdSkuDemoPool(orgID, req.MaxPerCategory, req.DeletePending, nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "清理测试 Demo 数据失败: "+err.Error())
		return
	}
	s.store.RecordBizLog(
		"jd_graphic",
		orgID,
		orgName,
		uid,
		actorName,
		"清理Demo SKU池",
		fmt.Sprintf("每类上限 %d · 清待采=%v", req.MaxPerCategory, req.DeletePending),
		fmt.Sprintf("留存成功 %d（%d类目）· 删超额 %d · 删待采 %d · 删失败 %d",
			res.RemainingSuccess, res.CategoriesCount, res.DeletedExcessSuccess, res.DeletedPending, res.DeletedFailed),
	)
	writeOK(w, res)
}

func hasValidJdSkuImages(it model.JdSkuPoolItem) bool {
	return len(it.MainImages) > 0 || len(it.SkuImages) > 0 || strings.TrimSpace(it.CoverURL) != ""
}

func (s *Server) collectOneJdSku(ctx context.Context, r *http.Request, skuItem *model.JdSkuPoolItem, forceRefresh bool) (*model.JdSkuPoolItem, int, error) {
	return s.collectOneJdSkuWithPolicy(ctx, r, skuItem, forceRefresh, true)
}

func (s *Server) collectOneJdSkuWithPolicy(ctx context.Context, r *http.Request, skuItem *model.JdSkuPoolItem, forceRefresh bool, markFailedOnError bool) (*model.JdSkuPoolItem, int, error) {
	collector, ok := s.yuntuHook.(JdProductCollector)
	if !ok || collector == nil {
		return nil, http.StatusServiceUnavailable, errors.New("商品采集服务尚未就绪（请确认嵌入式云图引擎已启动）")
	}
	key, secret, _ := s.resolveJdWanbangCredentials(r)
	target := skuItem.SkuID
	if target == "" {
		target = skuItem.ProductURL
	}
	logProjectKey := "jd_graphic"
	if store.NormalizeJdSkuBizType(skuItem.BizType) == "video" {
		logProjectKey = "jd_video"
	}
	collected, status, err := collector.CollectEcommerceProduct(ctx, r, target, key, secret, forceRefresh)
	if err != nil {
		if markFailedOnError && !errors.Is(err, context.Canceled) && ctx.Err() == nil && !isWanbangHardAuthError(status, err.Error()) && !isWanbangQuotaStopError(err.Error()) {
			totalAttempts, abandoned, fmtErr, recErr := s.store.RecordJdSkuCollectFailure(skuItem.ID, 1, err.Error())
			if recErr == nil {
				if abandoned {
					s.store.RecordBizLog(
						logProjectKey,
						skuItem.OrgID,
						skuItem.OrgName,
						0,
						"系统",
						"商详采集超限放弃",
						skuItem.SkuName,
						fmt.Sprintf("SKU=%s · 归属=%s · 累计采集 %d 次均失败，已自动放弃并移出待采池 · %s", skuItem.SkuID, skuItem.AssignDate, totalAttempts, err.Error()),
					)
				}
				return nil, status, errors.New(fmtErr)
			}
		}
		return nil, status, err
	}
	if collected.ProductURL == "" {
		collected.ProductURL = skuItem.ProductURL
	}
	skipVerify := strings.EqualFold(strings.TrimSpace(collected.CollectSource), "mock-wanbang")
	if len(collected.MainImages) == 0 && len(collected.SkuImages) == 0 && len(collected.SiblingExcludeURLs) > 0 {
		collected.MainImages = append([]string(nil), collected.SiblingExcludeURLs...)
	}
	s.normalizeCollectedJdSkuImages(ctx, skuItem.ID, collected, skipVerify)
	if !hasValidJdSkuImages(*collected) {
		noImgErr := errors.New("该商品未获取到有效高清商品图")
		if markFailedOnError && !errors.Is(ctx.Err(), context.Canceled) && ctx.Err() == nil {
			totalAttempts, abandoned, fmtErr, recErr := s.store.RecordJdSkuCollectFailure(skuItem.ID, 1, noImgErr.Error())
			if recErr == nil {
				if abandoned {
					s.store.RecordBizLog(
						logProjectKey,
						skuItem.OrgID,
						skuItem.OrgName,
						0,
						"系统",
						"商详采集超限放弃",
						skuItem.SkuName,
						fmt.Sprintf("SKU=%s · 归属=%s · 累计采集 %d 次均失败，已自动放弃并移出待采池 · %s", skuItem.SkuID, skuItem.AssignDate, totalAttempts, noImgErr.Error()),
					)
				}
				return nil, http.StatusUnprocessableEntity, errors.New(fmtErr)
			}
		}
		return nil, http.StatusUnprocessableEntity, noImgErr
	}
	collected.CollectAttempts = skuItem.CollectAttempts + 1
	collected.CollectError = ""
	if err := s.store.UpdateJdSkuCollectResult(skuItem.ID, *collected); err != nil {
		return nil, http.StatusInternalServerError, err
	}
	var (
		actorUID        int64
		actorOrgID      int64
		actorOrgName    string
		actorName       string
		actorIsSupplier bool
	)
	if r != nil {
		actorUID, actorOrgID, actorOrgName, actorName, actorIsSupplier = s.actorOrgScope(r)
	}
	if actorUID <= 0 {
		actorUID = jdOwnerUserIDFromContext(ctx)
	}
	filterCtx := ctx
	if actorUID > 0 {
		filterCtx = withJdOwnerSubject(filterCtx, fmt.Sprintf("user:%d", actorUID))
	}

	updated, _ := s.store.GetJdSkuPoolItem(skuItem.ID)
	if !skipVerify && updated != nil && len(collectMergedSkuCandidates(updated)) >= 1 {
		updated.SiblingExcludeURLs = collected.SiblingExcludeURLs
		projectKey := "jd_graphic"
		if store.NormalizeJdSkuBizType(updated.BizType) == "video" {
			projectKey = "jd_video"
		}
		aiCfg := s.resolveJdProjectAiConfig(projectKey)
		filteredOK := false
		if !aiCfg.HasRecord || aiCfg.AiEnabled {
			select {
			case jdAutoFilterSem <- struct{}{}:
				filterActor := "系统自动筛图"
				if actorUID > 0 && strings.TrimSpace(actorName) != "" {
					filterActor = actorName
				}
				_, _, _, _, _, fErr := s.FilterOneJdSkuWithAIForProject(filterCtx, projectKey, updated, aiCfg.ImageFilterModel, filterActor, extractClientIP(r))
				<-jdAutoFilterSem
				if fErr == nil {
					filteredOK = true
				}
			case <-ctx.Done():
			}
		}
		if !filteredOK {
			rawFilter, _ := s.applyRuleAndDHashFilter(ctx, updated, collected.SiblingExcludeURLs)
			rawFilter.UpdatedBy = "系统自动去重"
			_, _, _, _, _ = s.commitPhysicalFilteredImages(updated, rawFilter, "")
		}
		if reloaded, gErr := s.store.GetJdSkuPoolItem(skuItem.ID); gErr == nil && reloaded != nil {
			updated = reloaded
		}
	}
	if updated != nil && (updated.ImageFilter == nil || !strings.EqualFold(strings.TrimSpace(updated.ImageFilter.Status), "manual_salvage")) {
		enqueueOrgID := updated.OrgID
		enqueueOrgName := updated.OrgName
		enqueueActorName := "系统自动流水线"
		if actorUID > 0 {
			if actorOrgID > 0 {
				enqueueOrgID = actorOrgID
			}
			if strings.TrimSpace(actorOrgName) != "" {
				enqueueOrgName = actorOrgName
			}
			if strings.TrimSpace(actorName) != "" {
				enqueueActorName = actorName
			}
		}
		canEnqueue := true
		if actorUID > 0 {
			gateProject := "jd_graphic"
			if store.NormalizeJdSkuBizType(updated.BizType) == "video" {
				gateProject = "jd_video"
			}
			aiCfg := s.resolveJdProjectAiConfig(gateProject)
			var gateModel string
			var gateSiteID int64
			if gateProject == "jd_video" {
				gateModel = s.pickJdVideoModel(aiCfg.VideoModel)
				gateSiteID = aiCfg.VideoSiteID
			} else {
				gateModel = s.pickJdPostImageModel(aiCfg.ImageModel)
				gateSiteID = aiCfg.ImageSiteID
			}
			if qCode, _, _, releasePre := s.reserveActorAiQuotaForRequest(ctx, r, actorUID, gateModel, gateSiteID, nil, ""); qCode != 0 {
				canEnqueue = false
			} else {
				releasePre()
			}
		}
		if canEnqueue {
			s.enqueueJdAutoProduce(updated, actorUID, enqueueOrgID, enqueueOrgName, enqueueActorName, extractClientIP(r), actorIsSupplier)
		}
	}
	return updated, http.StatusOK, nil
}

func (s *Server) handleCollectJdSku(w http.ResponseWriter, r *http.Request) {
	s.collectJdSkuByBiz(w, r, "graphic")
}

func (s *Server) collectJdSkuByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	projectKey := "jd_graphic"
	if bizType == "video" {
		projectKey = "jd_video"
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU ID")
		return
	}
	var req struct {
		ForceRefresh bool `json:"forceRefresh"`
	}
	_ = decodeJSON(r, &req)

	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	item, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || item == nil || store.NormalizeJdSkuBizType(item.BizType) != bizType {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && item.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权采集其他机构的 SKU")
		return
	}
	if item.CollectStatus == "failed" || item.CollectAttempts >= store.MaxJdSkuCollectAttempts {
		writeErr(w, http.StatusBadRequest, "该 SKU 累计采集失败已达 10 次上限并自动放弃，不再重复采集；如需使用请点击人工建档")
		return
	}
	updated, status, cErr := s.collectOneJdSku(r.Context(), r, item, req.ForceRefresh)
	if cErr != nil {
		writeErr(w, status, cErr.Error())
		return
	}
	s.store.RecordBizLog(projectKey, orgID, orgName, uid, actorName, "商品采集", updated.SkuName, "SKU="+updated.SkuID+" · "+updated.CollectSource)
	writeOK(w, updated)
}

func (s *Server) handleCollectJdSkusBatch(w http.ResponseWriter, r *http.Request) {
	s.collectJdSkusBatchByBiz(w, r, "graphic")
}

func (s *Server) collectJdSkusBatchByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	projectKey := "jd_graphic"
	if bizType == "video" {
		projectKey = "jd_video"
	}
	var req struct {
		IDs          []int64 `json:"ids"`
		ForceRefresh bool    `json:"forceRefresh"`
	}
	if err := decodeJSON(r, &req); err != nil || len(req.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择需要批量采集的 SKU")
		return
	}
	if len(req.IDs) > 20 {
		writeErr(w, http.StatusBadRequest, "为防止触发上游限流，单批最多采集 20 个 SKU")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	type batchFail struct {
		ID    int64  `json:"id"`
		SkuID string `json:"skuId"`
		Error string `json:"error"`
	}
	succeeded := 0
	failures := make([]batchFail, 0)
	for idx, id := range req.IDs {
		item, err := s.store.GetJdSkuPoolItem(id)
		if err != nil || item == nil || store.NormalizeJdSkuBizType(item.BizType) != bizType {
			continue
		}
		if isSupplier && item.OrgID != orgID {
			continue
		}
		if item.CollectStatus == "failed" || item.CollectAttempts >= store.MaxJdSkuCollectAttempts {
			continue
		}
		if idx > 0 {
			select {
			case <-r.Context().Done():
				writeErr(w, http.StatusRequestTimeout, "批量采集已取消")
				return
			case <-time.After(120 * time.Millisecond):
			}
		}
		_, _, cErr := s.collectOneJdSku(r.Context(), r, item, req.ForceRefresh)
		if cErr != nil {
			failures = append(failures, batchFail{ID: item.ID, SkuID: item.SkuID, Error: cErr.Error()})
			continue
		}
		succeeded++
	}
	s.store.RecordBizLog(projectKey, orgID, orgName, uid, actorName, "批量商品采集", fmt.Sprintf("成功 %d / 总计 %d", succeeded, len(req.IDs)), "")
	writeOK(w, map[string]any{
		"succeeded": succeeded,
		"failed":    len(failures),
		"failures":  failures,
	})
}

var jdDirectBypassDomains = []string{
	"360buyimg.com",
	"jd.com",
	"alicdn.com",
	"tbcdn.cn",
	"xhscdn.com",
	"byteimg.com",
	"volces.com",
	"volccdn.com",
	"aliyuncs.com",
	"myqcloud.com",
	"qiniucdn.com",
	"clouddn.com",
	"qiniup.com",
}

func jdProxyFunc(req *http.Request) (*url.URL, error) {
	if req == nil || req.URL == nil {
		return nil, nil
	}
	host := strings.ToLower(strings.TrimSpace(req.URL.Hostname()))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "127.0.0.1" || host == "::1" {
		return nil, nil
	}
	for _, d := range jdDirectBypassDomains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return nil, nil
		}
	}
	return httpproxy.FromEnvironment().ProxyFunc()(req.URL)
}

func newJdHTTPTransport() *http.Transport {
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	dialer := &net.Dialer{
		Timeout:   6 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr.Proxy = jdProxyFunc
	tr.DialContext = aigateway.NewSafeDialContext(dialer, false)
	// 强制纯 HTTP/1.1 多连接并发，避免单域名 30 张图挤在单条 HTTP/2 连接上队头阻塞超时
	tr.ForceAttemptHTTP2 = false
	tr.TLSNextProto = make(map[string]func(authority string, c *tls.Conn) http.RoundTripper)
	if tr.TLSClientConfig != nil {
		cfg := tr.TLSClientConfig.Clone()
		cfg.NextProtos = []string{"http/1.1"}
		tr.TLSClientConfig = cfg
	} else {
		tr.TLSClientConfig = &tls.Config{
			NextProtos: []string{"http/1.1"},
		}
	}
	tr.MaxIdleConns = 256
	tr.MaxIdleConnsPerHost = 64
	tr.IdleConnTimeout = 90 * time.Second
	tr.TLSHandshakeTimeout = 10 * time.Second
	tr.ResponseHeaderTimeout = 22 * time.Second
	return tr
}

func jdSafeImageCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("图片请求重定向次数过多")
	}
	if req == nil || req.URL == nil {
		return errors.New("重定向目标地址无效")
	}
	if err := ValidateSafeExternalEndpoint(req.URL.String(), false); err != nil {
		return fmt.Errorf("图片重定向目标未通过安全校验: %w", err)
	}
	if len(via) > 0 && via[0] != nil && via[0].URL != nil &&
		(!strings.EqualFold(via[0].URL.Scheme, req.URL.Scheme) || !strings.EqualFold(via[0].URL.Host, req.URL.Host)) {
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
	}
	return nil
}

var jdDefaultImageHTTPTransport = newJdHTTPTransport()

var jdImageHTTPClient = &http.Client{
	Timeout:       30 * time.Second,
	Transport:     jdDefaultImageHTTPTransport,
	CheckRedirect: jdSafeImageCheckRedirect,
}

func newJdGeneratedImageHTTPTransport() *http.Transport {
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr.Proxy = jdProxyFunc
	tr.DialContext = aigateway.NewSafeDialContext(dialer, false)
	tr.ForceAttemptHTTP2 = false
	tr.TLSNextProto = make(map[string]func(authority string, c *tls.Conn) http.RoundTripper)
	if tr.TLSClientConfig != nil {
		cfg := tr.TLSClientConfig.Clone()
		cfg.NextProtos = []string{"http/1.1"}
		tr.TLSClientConfig = cfg
	} else {
		tr.TLSClientConfig = &tls.Config{
			NextProtos: []string{"http/1.1"},
		}
	}
	tr.MaxIdleConns = 64
	tr.MaxIdleConnsPerHost = 16
	tr.IdleConnTimeout = 90 * time.Second
	tr.TLSHandshakeTimeout = 25 * time.Second
	tr.ResponseHeaderTimeout = 60 * time.Second
	return tr
}

var (
	jdGeneratedImageTransport   = newJdGeneratedImageHTTPTransport()
	jdGeneratedImageDownloadSem = make(chan struct{}, 8)
)

// doJdGeneratedImageDownload 为 50 并发 4K AI 成图下载提供 8 路并发上限、长超时及瞬断自动退避重试，并兼容测试 mock Transport。
func doJdGeneratedImageDownload(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	if err := ValidateSafeExternalEndpoint(rawURL, false); err != nil {
		return nil, fmt.Errorf("结果图 URL 安全校验失败：%w", err)
	}
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	var transport http.RoundTripper = jdGeneratedImageTransport
	if jdImageHTTPClient.Transport != nil && jdImageHTTPClient.Transport != jdDefaultImageHTTPTransport {
		transport = jdImageHTTPClient.Transport
	}
	client := &http.Client{
		Timeout:       180 * time.Second,
		Transport:     transport,
		CheckRedirect: jdImageHTTPClient.CheckRedirect,
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var (
			bodyBytes []byte
			retryable bool
			callErr   error
		)
		func() {
			select {
			case jdGeneratedImageDownloadSem <- struct{}{}:
				defer func() { <-jdGeneratedImageDownloadSem }()
			case <-ctx.Done():
				callErr = ctx.Err()
				return
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
			if err != nil {
				callErr = err
				return
			}
			resp, err := client.Do(req)
			if err != nil {
				callErr = err
				retryable = ctx.Err() == nil
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode >= 400 {
				callErr = fmt.Errorf("下载结果图失败：HTTP %d", resp.StatusCode)
				retryable = resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError
				return
			}
			b, rErr := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
			if rErr != nil {
				callErr = rErr
				retryable = ctx.Err() == nil
				return
			}
			bodyBytes = b
		}()

		if callErr == nil {
			return bodyBytes, nil
		}
		lastErr = callErr
		if !retryable || ctx.Err() != nil || attempt >= 2 {
			break
		}
		backoff := time.Duration(attempt+1) * 1500 * time.Millisecond
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backoff):
		}
	}
	return nil, lastErr
}

type jdProxyMemEntry struct {
	key       string
	body      []byte
	ct        string
	expiresAt time.Time
}

const (
	jdProxyMemCacheMaxBytes    = 192 << 20 // 192MB 有界纯内存缓存，绝不落盘
	jdProxyMemCacheMaxItems    = 6000
	jdProxyMemCacheMaxItemSize = 4 << 20 // 单图超过 4MB 不入内存缓存
	jdProxyMemCacheTTL         = 12 * time.Hour
)

var (
	jdProxyMemCacheMu    sync.Mutex
	jdProxyMemCacheMap   = make(map[string]*list.Element)
	jdProxyMemCacheLRU   = list.New()
	jdProxyMemCacheBytes int
)

func getJdProxyMemCache(key string) (body []byte, ct string, ok bool) {
	now := time.Now()
	jdProxyMemCacheMu.Lock()
	defer jdProxyMemCacheMu.Unlock()
	elem, found := jdProxyMemCacheMap[key]
	if !found {
		return nil, "", false
	}
	entry := elem.Value.(*jdProxyMemEntry)
	if !now.Before(entry.expiresAt) {
		jdProxyMemCacheLRU.Remove(elem)
		delete(jdProxyMemCacheMap, key)
		jdProxyMemCacheBytes -= len(entry.body)
		return nil, "", false
	}
	jdProxyMemCacheLRU.MoveToFront(elem)
	return entry.body, entry.ct, true
}

func putJdProxyMemCache(key string, body []byte, ct string) {
	if len(body) == 0 || len(body) > jdProxyMemCacheMaxItemSize {
		return
	}
	expiresAt := time.Now().Add(jdProxyMemCacheTTL)
	jdProxyMemCacheMu.Lock()
	defer jdProxyMemCacheMu.Unlock()
	if elem, found := jdProxyMemCacheMap[key]; found {
		old := elem.Value.(*jdProxyMemEntry)
		jdProxyMemCacheBytes -= len(old.body)
		old.body = body
		old.ct = ct
		old.expiresAt = expiresAt
		jdProxyMemCacheBytes += len(body)
		jdProxyMemCacheLRU.MoveToFront(elem)
	} else {
		entry := &jdProxyMemEntry{
			key:       key,
			body:      body,
			ct:        ct,
			expiresAt: expiresAt,
		}
		elem := jdProxyMemCacheLRU.PushFront(entry)
		jdProxyMemCacheMap[key] = elem
		jdProxyMemCacheBytes += len(body)
	}
	for jdProxyMemCacheBytes > jdProxyMemCacheMaxBytes || jdProxyMemCacheLRU.Len() > jdProxyMemCacheMaxItems {
		tail := jdProxyMemCacheLRU.Back()
		if tail == nil {
			break
		}
		evicted := tail.Value.(*jdProxyMemEntry)
		jdProxyMemCacheLRU.Remove(tail)
		delete(jdProxyMemCacheMap, evicted.key)
		jdProxyMemCacheBytes -= len(evicted.body)
	}
}

func clearJdProxyMemCache() {
	jdProxyMemCacheMu.Lock()
	jdProxyMemCacheMap = make(map[string]*list.Element)
	jdProxyMemCacheLRU = list.New()
	jdProxyMemCacheBytes = 0
	jdProxyMemCacheMu.Unlock()
}

type jdProxyInflightCall struct {
	wg   sync.WaitGroup
	body []byte
	ct   string
	code int
	err  string
}

var (
	jdProxyInflightMu sync.Mutex
	jdProxyInflight   = make(map[string]*jdProxyInflightCall)
)

func doFetchRemoteJdImageOnce(ctx context.Context, host, targetURL string) (body []byte, ct string, statusCode int, errMsg string, retryable bool) {
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, rErr := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if rErr != nil {
		return nil, "", http.StatusBadRequest, "构造图片请求失败", false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/webp,image/png,image/jpeg,image/*,*/*;q=0.8")
	if host == "360buyimg.com" || strings.HasSuffix(host, ".360buyimg.com") || host == "jd.com" || strings.HasSuffix(host, ".jd.com") {
		req.Header.Set("Referer", "https://item.jd.com/")
	}

	resp, doErr := jdImageHTTPClient.Do(req)
	if doErr != nil || resp == nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(ctx.Err(), context.Canceled) {
			return nil, "", http.StatusGatewayTimeout, "拉取商品图片超时", false
		}
		return nil, "", http.StatusBadGateway, "拉取商品图片失败", true
	}
	b, readErr := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	sc := resp.StatusCode
	respCT := strings.TrimSpace(resp.Header.Get("Content-Type"))
	_ = resp.Body.Close()

	if sc < 200 || sc >= 300 {
		msg := fmt.Sprintf("上游图片返回异常状态 (%d)", sc)
		return nil, "", sc, msg, sc >= 500 || sc == http.StatusTooManyRequests
	}
	if readErr != nil || len(b) == 0 {
		return nil, "", http.StatusBadGateway, "读取图片内容失败", true
	}
	mime := respCT
	if !strings.HasPrefix(strings.ToLower(mime), "image/") {
		detected := http.DetectContentType(b)
		if !strings.HasPrefix(strings.ToLower(detected), "image/") {
			return nil, "", http.StatusBadGateway, "目标地址返回的不是有效图片文件", false
		}
		mime = detected
	}
	return b, mime, http.StatusOK, "", false
}

func appendJdWebpSuffix(p string) string {
	lower := strings.ToLower(p)
	if strings.HasSuffix(lower, ".webp") {
		return p
	}
	if strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg") || strings.HasSuffix(lower, ".png") {
		return p + ".webp"
	}
	return p
}

func buildJdThumbURL(parsed *url.URL) (string, bool) {
	if parsed == nil {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "360buyimg.com" && !strings.HasSuffix(host, ".360buyimg.com") {
		return "", false
	}
	if !strings.Contains(parsed.Path, "/s800x800_jfs/") {
		return "", false
	}
	thumbParsed := *parsed
	thumbParsed.Path = appendJdWebpSuffix(strings.Replace(parsed.Path, "/s800x800_jfs/", "/s360x360_jfs/", 1))
	if thumbParsed.RawPath != "" {
		thumbParsed.RawPath = appendJdWebpSuffix(strings.Replace(parsed.RawPath, "/s800x800_jfs/", "/s360x360_jfs/", 1))
	}
	return thumbParsed.String(), true
}

func isVolcTosHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "volces.com" ||
		strings.HasSuffix(h, ".volces.com") ||
		h == "volccdn.com" ||
		strings.HasSuffix(h, ".volccdn.com")
}

func isProcessableRasterImagePath(p string) bool {
	lower := strings.ToLower(strings.TrimSpace(p))
	return strings.HasSuffix(lower, ".jpg") ||
		strings.HasSuffix(lower, ".jpeg") ||
		strings.HasSuffix(lower, ".png") ||
		strings.HasSuffix(lower, ".webp")
}

// buildVolcTosProcessURL 为火山 TOS 对象地址构造实时 WebP 缩放处理参数：
// 历史存量 768x1664 _viewfinder_v2（未携带 vf=3）自动触发云端无损裁切掉顶底黑框，精准输出图2比例 768x1336；
// 其余普通图片：preferThumb=true 返回 480px 轻量卡片缩略图；preferThumb=false 返回 1920px 高清预览 WebP。
func buildVolcTosProcessURL(parsed *url.URL, preferThumb bool) (string, bool) {
	if parsed == nil || !isVolcTosHost(parsed.Hostname()) {
		return "", false
	}
	if !isProcessableRasterImagePath(parsed.Path) {
		return "", false
	}
	q := parsed.Query()
	if q.Has("x-tos-process") {
		return "", false
	}
	isLegacyV2Viewfinder := strings.Contains(parsed.Path, "_viewfinder_v2.") && q.Get("vf") != "3"
	proc := *parsed
	q.Del("v")
	q.Del("vf")
	q.Del("layout")
	switch {
	case isLegacyV2Viewfinder && preferThumb:
		q.Set("x-tos-process", "image/crop,x_0,y_208,w_768,h_1336/resize,w_480/quality,q_78/format,webp")
	case isLegacyV2Viewfinder:
		q.Set("x-tos-process", "image/crop,x_0,y_208,w_768,h_1336/quality,q_90/format,webp")
	case preferThumb:
		q.Set("x-tos-process", "image/resize,w_480/quality,q_75/format,webp")
	default:
		q.Set("x-tos-process", "image/resize,w_1920/quality,q_88/format,webp")
	}
	proc.RawQuery = q.Encode()
	return proc.String(), true
}

func jdProxyCacheKey(rawURL string, preferThumb bool) string {
	thumbFlag := "0"
	if preferThumb {
		thumbFlag = "1"
	}
	sum := sha1.Sum([]byte(rawURL + "|thumb=" + thumbFlag + "|vf3"))
	return hex.EncodeToString(sum[:])
}

func fetchRemoteJdImageWithRetry(ctx context.Context, parsed *url.URL, rawURL string, preferThumb bool) (body []byte, ct string, code int, errMsg string) {
	host := strings.ToLower(parsed.Hostname())
	// 当启用 thumb=1 且命中 360buyimg /s800x800_jfs/ 路径时，首轮优先请求 s360x360 WebP 缩略图；非 200 则立即无缝回退原始 rawURL
	if preferThumb {
		if thumbURL, ok := buildJdThumbURL(parsed); ok {
			b, mime, sc, _, _ := doFetchRemoteJdImageOnce(ctx, host, thumbURL)
			if sc == http.StatusOK && len(b) > 0 {
				return b, mime, http.StatusOK, ""
			}
			if ctx.Err() != nil {
				return nil, "", http.StatusGatewayTimeout, "拉取商品图片超时"
			}
		}
	}
	// 火山 TOS 源站按场景优先请求原生 WebP 缩放（卡片 640px / 预览 1920px），失败时无缝回退原始 rawURL
	if isVolcTosHost(host) {
		if tosURL, ok := buildVolcTosProcessURL(parsed, preferThumb); ok {
			b, mime, sc, _, _ := doFetchRemoteJdImageOnce(ctx, host, tosURL)
			if sc == http.StatusOK && len(b) > 0 {
				return b, mime, http.StatusOK, ""
			}
			if ctx.Err() != nil {
				return nil, "", http.StatusGatewayTimeout, "拉取商品图片超时"
			}
		}
	}

	jdMirrors := []string{"img11.360buyimg.com", "img12.360buyimg.com", "img13.360buyimg.com", "img14.360buyimg.com"}
	const maxTries = 3
	for attempt := 1; attempt <= maxTries; attempt++ {
		if attempt > 1 {
			select {
			case <-ctx.Done():
				return nil, "", http.StatusGatewayTimeout, "拉取商品图片超时"
			case <-time.After(300 * time.Millisecond):
			}
		}
		targetURL := rawURL
		if attempt > 1 && (host == "360buyimg.com" || strings.HasSuffix(host, ".360buyimg.com")) {
			alt := *parsed
			alt.Host = jdMirrors[(attempt-2)%len(jdMirrors)]
			targetURL = alt.String()
		}
		b, mime, sc, msg, retryable := doFetchRemoteJdImageOnce(ctx, host, targetURL)
		if sc == http.StatusOK && len(b) > 0 {
			return b, mime, http.StatusOK, ""
		}
		errMsg = msg
		if sc == http.StatusBadRequest || sc == http.StatusGatewayTimeout {
			return nil, "", sc, errMsg
		}
		if !retryable {
			return nil, "", http.StatusBadGateway, errMsg
		}
	}
	if errMsg == "" {
		errMsg = "拉取商品图片失败"
	}
	return nil, "", http.StatusBadGateway, errMsg
}

func loadJdProxyImageCachedOrFetch(ctx context.Context, rawURL string, preferThumb bool) (body []byte, ct string, cacheState string, code int, errMsg string) {
	if strings.HasPrefix(rawURL, "//") {
		rawURL = "https:" + rawURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, "", "", http.StatusBadRequest, "仅支持 http/https 图片地址"
	}

	keyHex := jdProxyCacheKey(rawURL, preferThumb)
	// 优先命中纯内存有界 LRU 缓存（<1ms 返回，省去重复 DNS/SSRF 校验与回源延迟）
	if cachedBody, cachedCT, hit := getJdProxyMemCache(keyHex); hit {
		return cachedBody, cachedCT, "HIT", http.StatusOK, ""
	}

	if sErr := ValidateSafeExternalEndpoint(rawURL, false); sErr != nil {
		return nil, "", "", http.StatusBadRequest, "图片地址未通过安全校验: " + sErr.Error()
	}

	jdProxyInflightMu.Lock()
	if existing, ok := jdProxyInflight[keyHex]; ok {
		jdProxyInflightMu.Unlock()
		existing.wg.Wait()
		if existing.err != "" || len(existing.body) == 0 {
			c := existing.code
			if c == 0 {
				c = http.StatusBadGateway
			}
			msg := existing.err
			if msg == "" {
				msg = "拉取商品图片失败"
			}
			return nil, "", "", c, msg
		}
		return existing.body, existing.ct, "SHARED", http.StatusOK, ""
	}
	call := &jdProxyInflightCall{}
	call.wg.Add(1)
	jdProxyInflight[keyHex] = call
	jdProxyInflightMu.Unlock()

	func() {
		defer func() {
			call.wg.Done()
			jdProxyInflightMu.Lock()
			delete(jdProxyInflight, keyHex)
			jdProxyInflightMu.Unlock()
		}()
		baseCtx := ctx
		if baseCtx == nil {
			baseCtx = context.Background()
		}
		// 单飞拉取使用独立可控超时上下文，避免首个请求断连影响同批其余等待者
		fetchCtx, fetchCancel := context.WithTimeout(context.WithoutCancel(baseCtx), 40*time.Second)
		defer fetchCancel()
		b, mime, sc, msg := fetchRemoteJdImageWithRetry(fetchCtx, parsed, rawURL, preferThumb)
		call.body = b
		call.ct = mime
		call.code = sc
		call.err = msg
		if msg == "" && sc == http.StatusOK && len(b) > 0 {
			putJdProxyMemCache(keyHex, b, mime)
		}
	}()

	if call.err != "" || len(call.body) == 0 {
		c := call.code
		if c == 0 {
			c = http.StatusBadGateway
		}
		msg := call.err
		if msg == "" {
			msg = "拉取商品图片失败"
		}
		return nil, "", "", c, msg
	}
	return call.body, call.ct, "MISS", http.StatusOK, ""
}

type jdProxyPrewarmReq struct {
	rawURL      string
	preferThumb bool
}

// StartJdImagePrewarmer 启动双优先级纯内存图片预热池：
// 1. 优先响应当前列表页/详情页触发的高优先级预热；
// 2. 启动后静默将已采集 SKU 缩略图预热至纯内存 LRU（零磁盘写入）。
func (s *Server) StartJdImagePrewarmer(ctx context.Context) {
	if s == nil {
		return
	}
	s.jdPrewarmOnce.Do(func() {
		s.jdPrewarmHighCh = make(chan jdProxyPrewarmReq, 2048)
		s.jdPrewarmLowCh = make(chan jdProxyPrewarmReq, 4096)
		s.jdPrewarmActive.Store(true)

		runTask := func(req jdProxyPrewarmReq) {
			raw := strings.TrimSpace(req.rawURL)
			if raw == "" {
				return
			}
			if strings.HasPrefix(raw, "//") {
				raw = "https:" + raw
			}
			if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
				return
			}
			keyHex := jdProxyCacheKey(raw, req.preferThumb)
			if _, _, hit := getJdProxyMemCache(keyHex); hit {
				return
			}
			_, _, _, _, _ = loadJdProxyImageCachedOrFetch(ctx, raw, req.preferThumb)
		}

		for i := 0; i < 32; i++ {
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case req := <-s.jdPrewarmHighCh:
						runTask(req)
					default:
						select {
						case <-ctx.Done():
							return
						case req := <-s.jdPrewarmHighCh:
							runTask(req)
						case req := <-s.jdPrewarmLowCh:
							runTask(req)
						}
					}
				}
			}()
		}

		pushLowBlocking := func(rawURL string, preferThumb bool) {
			if ctx.Err() != nil || !s.jdPrewarmActive.Load() || s.jdPrewarmLowCh == nil {
				return
			}
			u := strings.TrimSpace(rawURL)
			if u == "" {
				return
			}
			if strings.HasPrefix(u, "//") {
				u = "https:" + u
			}
			if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
				return
			}
			if _, _, hit := getJdProxyMemCache(jdProxyCacheKey(u, preferThumb)); hit {
				return
			}
			req := jdProxyPrewarmReq{rawURL: u, preferThumb: preferThumb}
			select {
			case <-ctx.Done():
				return
			case s.jdPrewarmLowCh <- req:
			}
		}

		go func() {
			// 1. 优先全量高优预热全部待审图文成品（CoverURL + 全部 MediaFiles），确保打开审核页首屏与全队列翻页秒出
			if pendingPosts, pErr := s.store.ListJdContentsScoped("graphic", "pending", "", "", "", 0, 0); pErr == nil {
				for i := range pendingPosts {
					if ctx.Err() != nil {
						return
					}
					p := &pendingPosts[i]
					if isHTTPURL(p.CoverURL) {
						s.enqueueJdProxyPrewarm(p.CoverURL, true, true)
					}
					for _, mf := range p.MediaFiles {
						if !isHTTPURL(mf.URL) {
							continue
						}
						s.enqueueJdProxyPrewarm(mf.URL, true, true)
					}
				}
			}

			// 2. 补充其余已审/历史图文成品缩略图
			if posts, pErr := s.store.ListJdContentsScoped("graphic", "", "", "", "", 0, 0); pErr == nil {
				for i := range posts {
					if ctx.Err() != nil {
						return
					}
					p := &posts[i]
					if strings.EqualFold(strings.TrimSpace(p.AuditStatus), "pending") {
						continue
					}
					if isHTTPURL(p.CoverURL) {
						pushLowBlocking(p.CoverURL, true)
					}
					for _, mf := range p.MediaFiles {
						if isHTTPURL(mf.URL) {
							pushLowBlocking(mf.URL, true)
						}
					}
				}
			}

			// 3. 预热 SKU 采集图与视觉资产库缩略图（阻塞入队不丢弃）
			items, err := s.store.ListJdSkuPoolScoped(0, "", "", "", "", "", "", "", "", 0)
			if err == nil {
				for i := range items {
					if ctx.Err() != nil {
						return
					}
					it := &items[i]
					if it.CollectStatus != "success" && it.CollectStatus != "manual" {
						continue
					}
					for _, u := range extractJdSkuPrewarmURLs(it) {
						pushLowBlocking(u, true)
					}
				}
			}
			if assets, _, aErr := s.store.ListJdVisualAssets(model.JdVisualAssetFilter{}); aErr == nil {
				for i := range assets {
					if ctx.Err() != nil {
						return
					}
					if isHTTPURL(assets[i].FileURL) {
						pushLowBlocking(assets[i].FileURL, true)
					}
				}
			}
		}()
	})
}

func extractJdSkuPrewarmURLs(item *model.JdSkuPoolItem) []string {
	if item == nil {
		return nil
	}
	seen := make(map[string]bool, 12)
	out := make([]string, 0, 12)
	push := func(raw string) {
		u := strings.TrimSpace(raw)
		if u == "" {
			return
		}
		if strings.HasPrefix(u, "//") {
			u = "https:" + u
		}
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return
		}
		if seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}

	if item.ImageFilter != nil && len(item.ImageFilter.Entries) > 0 {
		rejected := make(map[string]bool, len(item.ImageFilter.Entries))
		for _, e := range item.ImageFilter.Entries {
			if strings.EqualFold(strings.TrimSpace(e.Status), "rejected") {
				rejected[strings.TrimSpace(e.URL)] = true
			}
		}
		if item.CoverURL != "" && !rejected[strings.TrimSpace(item.CoverURL)] {
			push(item.CoverURL)
		}
		for _, e := range item.ImageFilter.Entries {
			if !strings.EqualFold(strings.TrimSpace(e.Status), "rejected") {
				push(e.URL)
			}
		}
		for _, u := range item.SkuImages {
			if !rejected[strings.TrimSpace(u)] {
				push(u)
			}
		}
		for _, u := range item.MainImages {
			if !rejected[strings.TrimSpace(u)] {
				push(u)
			}
		}
		if item.Multiview != nil && isHTTPURL(item.Multiview.URL) {
			push(item.Multiview.URL)
		}
		return out
	}

	push(item.CoverURL)
	for _, u := range item.SkuImages {
		push(u)
	}
	for _, u := range item.MainImages {
		push(u)
	}
	if item.Multiview != nil && isHTTPURL(item.Multiview.URL) {
		push(item.Multiview.URL)
	}
	return out
}

func (s *Server) enqueueJdProxyPrewarm(rawURL string, preferThumb, highPriority bool) {
	if s == nil || !s.jdPrewarmActive.Load() {
		return
	}
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return
	}
	if strings.HasPrefix(u, "//") {
		u = "https:" + u
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return
	}
	if _, _, hit := getJdProxyMemCache(jdProxyCacheKey(u, preferThumb)); hit {
		return
	}
	req := jdProxyPrewarmReq{rawURL: u, preferThumb: preferThumb}
	if highPriority && s.jdPrewarmHighCh != nil {
		select {
		case s.jdPrewarmHighCh <- req:
		default:
		}
		return
	}
	if s.jdPrewarmLowCh != nil {
		select {
		case s.jdPrewarmLowCh <- req:
		default:
		}
	}
}

func (s *Server) enqueueJdSkuPrewarm(item *model.JdSkuPoolItem, includeFull, highPriority bool) {
	if s == nil || !s.jdPrewarmActive.Load() || item == nil {
		return
	}
	urls := extractJdSkuPrewarmURLs(item)
	for _, u := range urls {
		s.enqueueJdProxyPrewarm(u, true, highPriority)
	}
	if includeFull {
		limit := len(urls)
		if limit > 6 {
			limit = 6
		}
		for i := 0; i < limit; i++ {
			s.enqueueJdProxyPrewarm(urls[i], false, highPriority)
		}
	}
}

func (s *Server) enqueueJdSkuListPrewarm(items []model.JdSkuPoolItem) {
	if s == nil || !s.jdPrewarmActive.Load() || len(items) == 0 {
		return
	}
	limit := len(items)
	if limit > 48 {
		limit = 48
	}
	// 1. 最先高优预热列表中含待审成品的成片缩略图，确保点击「去审核」或商品卡时右栏秒出
	for i := 0; i < limit; i++ {
		it := &items[i]
		for j := range it.Items {
			post := &it.Items[j]
			if !strings.EqualFold(strings.TrimSpace(post.AuditStatus), "pending") {
				continue
			}
			if isHTTPURL(post.CoverURL) {
				s.enqueueJdProxyPrewarm(post.CoverURL, true, true)
			}
			for _, mf := range post.MediaFiles {
				if isHTTPURL(mf.URL) {
					s.enqueueJdProxyPrewarm(mf.URL, true, true)
				}
			}
		}
	}
	// 2. 仅前 24 条商品的 1 张列表封面缩略图走高优，其余内页采集图全部走低优通道，防止挤占待审成品通道
	coverLimit := limit
	if coverLimit > 24 {
		coverLimit = 24
	}
	for i := 0; i < coverLimit; i++ {
		it := &items[i]
		if it.CollectStatus != "success" && it.CollectStatus != "manual" {
			continue
		}
		if it.CoverURL != "" {
			s.enqueueJdProxyPrewarm(it.CoverURL, true, true)
		}
	}
	for i := 0; i < limit; i++ {
		it := &items[i]
		if it.CollectStatus != "success" && it.CollectStatus != "manual" {
			continue
		}
		s.enqueueJdSkuPrewarm(it, false, false)
	}
}

func (s *Server) enqueueJdContentItemsPrewarm(items []model.JdContentItem, highPriorityLimit int) {
	if s == nil || !s.jdPrewarmActive.Load() || len(items) == 0 {
		return
	}
	if highPriorityLimit < 0 {
		highPriorityLimit = 0
	}
	highCount := highPriorityLimit
	if highCount > len(items) {
		highCount = len(items)
	}
	pushItem := func(p *model.JdContentItem, high bool) {
		if p == nil {
			return
		}
		if isHTTPURL(p.CoverURL) {
			s.enqueueJdProxyPrewarm(p.CoverURL, true, high)
		}
		for _, mf := range p.MediaFiles {
			if isHTTPURL(mf.URL) {
				s.enqueueJdProxyPrewarm(mf.URL, true, high)
			}
		}
	}
	for i := 0; i < highCount; i++ {
		pushItem(&items[i], true)
	}
	if len(items) > highCount && s.jdPrewarmLowCh != nil {
		rest := append([]model.JdContentItem(nil), items[highCount:]...)
		go func() {
			for i := range rest {
				if !s.jdPrewarmActive.Load() {
					return
				}
				p := &rest[i]
				enqueueLow := func(rawURL string) {
					u := strings.TrimSpace(rawURL)
					if u == "" {
						return
					}
					if strings.HasPrefix(u, "//") {
						u = "https:" + u
					}
					if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
						return
					}
					if _, _, hit := getJdProxyMemCache(jdProxyCacheKey(u, true)); hit {
						return
					}
					req := jdProxyPrewarmReq{rawURL: u, preferThumb: true}
					select {
					case s.jdPrewarmLowCh <- req:
					case <-time.After(500 * time.Millisecond):
					}
				}
				if isHTTPURL(p.CoverURL) {
					enqueueLow(p.CoverURL)
				}
				for _, mf := range p.MediaFiles {
					if isHTTPURL(mf.URL) {
						enqueueLow(mf.URL)
					}
				}
			}
		}()
	}
}

func (s *Server) enqueueJdSkuDetailPrewarm(res *store.JdSkuPoolDetailResult) {
	if s == nil || !s.jdPrewarmActive.Load() || res == nil {
		return
	}
	if res.Item != nil {
		// 优先高优预热当前 SKU 名下所有槽位的成片缩略图，确保审核与画廊切槽位秒出
		for i := range res.Item.Items {
			post := &res.Item.Items[i]
			if isHTTPURL(post.CoverURL) {
				s.enqueueJdProxyPrewarm(post.CoverURL, true, true)
			}
			for _, mf := range post.MediaFiles {
				if isHTTPURL(mf.URL) {
					s.enqueueJdProxyPrewarm(mf.URL, true, true)
				}
			}
		}
		// 左栏采集参考图走低优，不抢占高优成片缩略图通道
		s.enqueueJdSkuPrewarm(res.Item, false, false)
	}
	prevID, nextID := res.PrevID, res.NextID
	if prevID > 0 || nextID > 0 {
		go func() {
			prewarmNeighbor := func(item *model.JdSkuPoolItem) {
				if item == nil {
					return
				}
				for i := range item.Items {
					post := &item.Items[i]
					if isHTTPURL(post.CoverURL) {
						s.enqueueJdProxyPrewarm(post.CoverURL, true, true)
					}
					for _, mf := range post.MediaFiles {
						if isHTTPURL(mf.URL) {
							s.enqueueJdProxyPrewarm(mf.URL, true, true)
						}
					}
				}
				s.enqueueJdSkuPrewarm(item, false, false)
			}
			if prevID > 0 {
				if prevItem, err := s.store.GetJdSkuPoolItem(prevID); err == nil && prevItem != nil {
					prewarmNeighbor(prevItem)
				}
			}
			if nextID > 0 {
				if nextItem, err := s.store.GetJdSkuPoolItem(nextID); err == nil && nextItem != nil {
					prewarmNeighbor(nextItem)
				}
			}
		}()
	}
}

// handleJdProxyImage 纯内存流式安全代理京东商品 CDN 图片（有界内存 LRU + 单飞去重 + 浏览器强缓存 + 零本地落盘）。
func (s *Server) handleJdProxyImage(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		writeErr(w, http.StatusBadRequest, "缺少图片 URL")
		return
	}
	if strings.HasPrefix(rawURL, "//") {
		rawURL = "https:" + rawURL
	}
	preferThumb := strings.TrimSpace(r.URL.Query().Get("thumb")) == "1"
	// 优先命中本机 2.7GB 视觉资产 SSD 副本 + 内存缩略图 LRU，避免回源北京 TOS 实时转码（TTFB 从 1.2s+ 降至 <10ms）
	if s != nil && s.store != nil {
		if asset, aErr := s.store.GetJdVisualAssetByFileURL(rawURL); aErr == nil && asset != nil {
			localPath := s.resolveVisualAssetCachePath(*asset)
			if localPath != "" {
				if st, sErr := os.Stat(localPath); sErr == nil && !st.IsDir() {
					serveLocalJdImageWithMemThumb(w, r, localPath, st, preferThumb, "LOCAL")
					return
				}
			}
		}
	}
	etag := `"` + jdProxyCacheKey(rawURL, preferThumb) + `"`

	body, ct, cacheState, code, errMsg := loadJdProxyImageCachedOrFetch(context.Background(), rawURL, preferThumb)
	if errMsg != "" || code != http.StatusOK || len(body) == 0 {
		if code == 0 {
			code = http.StatusBadGateway
		}
		if errMsg == "" {
			errMsg = "拉取商品图片失败"
		}
		writeErr(w, code, errMsg)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Proxy-Cache", cacheState)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(body)
}

func (s *Server) handleExportJdSkusXlsx(w http.ResponseWriter, r *http.Request) {
	s.exportJdSkusXlsxByBiz(w, r, "graphic")
}

func (s *Server) exportJdSkusXlsxByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
	bizType = store.NormalizeJdSkuBizType(bizType)
	_, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if !isSupplier {
		if qOrg, _ := strconv.ParseInt(r.URL.Query().Get("orgId"), 10, 64); qOrg > 0 {
			orgID = qOrg
		}
	}
	q := r.URL.Query()
	maxCountFilter, _ := strconv.Atoi(q.Get("maxCount"))
	assignDate := strings.TrimSpace(q.Get("assignDate"))
	startDate := strings.TrimSpace(q.Get("startDate"))
	endDate := strings.TrimSpace(q.Get("endDate"))
	nodeKey := strings.TrimSpace(q.Get("nodeKey"))
	items, err := s.store.ListJdSkuPoolFilteredByBiz(
		bizType,
		orgID,
		assignDate,
		startDate,
		endDate,
		nodeKey,
		strings.TrimSpace(q.Get("catL1")),
		strings.TrimSpace(q.Get("catL2")),
		strings.TrimSpace(q.Get("catL3")),
		strings.TrimSpace(q.Get("skillCluster")),
		strings.TrimSpace(q.Get("collectStatus")),
		strings.TrimSpace(q.Get("progress")),
		strings.TrimSpace(q.Get("keyword")),
		0,
	)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询 SKU 导出数据失败")
		return
	}

	f := excelize.NewFile()
	defer f.Close()
	sheet := "京东图文SKU采集池"
	filePrefix := "jd-graphic"
	if bizType == "video" {
		sheet = "京东视频SKU采集池"
		filePrefix = "jd-video"
	}
	f.SetSheetName("Sheet1", sheet)
	headers := []string{
		"所属日期", "所属三天节点",
		"商品一级分类", "商品二级分类", "商品三级分类", "技能训练归类", "商品sku编号", "Sku名称",
		"商详采集标题", "品牌", "价格(元)", "采集状态", "最大可制作",
		"已产出篇数", "已过审篇数", "优质篇数", "驳回篇数", "主图数量", "参数项数", "SOP风险提示",
	}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheet, cell, h)
	}

	collectLabel := func(st string) string {
		switch st {
		case "success":
			return "万邦已采集"
		case "manual":
			return "人工已建档"
		case "failed":
			return "采集异常"
		default:
			return "待采集"
		}
	}

	rowNo := 2
	for _, it := range items {
		if maxCountFilter >= 1 && maxCountFilter <= 5 && it.MaxCount != maxCountFilter {
			continue
		}
		nodeText := fmt.Sprintf("%s (%s · D%d)", it.NodeLabel, it.NodeRange, it.DayInNode)
		vals := []any{
			it.AssignDate, nodeText,
			it.CatL1, it.CatL2, it.CatL3, it.SkillClusterLabel, it.SkuID, it.SkuName,
			it.CollectedTitle, it.Brand, it.Price, collectLabel(it.CollectStatus), it.MaxCount,
			it.ProducedCount, it.ApprovedCount, it.ExcellentCount, it.RejectedCount,
			len(it.MainImages), len(it.Props), it.ForbiddenRisk,
		}
		for cIdx, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, rowNo)
			_ = f.SetCellValue(sheet, cell, v)
		}
		rowNo++
	}
	_ = f.SetColWidth(sheet, "A", "T", 18)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		writeErr(w, http.StatusInternalServerError, "导出 SKU Excel 失败")
		return
	}
	fname := filePrefix + "-sku-pool.xlsx"
	if assignDate != "" && assignDate != "ALL" {
		fname = fmt.Sprintf("%s-sku-%s.xlsx", filePrefix, assignDate)
	} else if nodeKey != "" && nodeKey != "ALL" {
		fname = fmt.Sprintf("%s-node-%s.xlsx", filePrefix, nodeKey)
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fname))
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleGetJdScheduleConfig(w http.ResponseWriter, _ *http.Request) {
	cfg, err := s.store.GetJdScheduleConfig()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询排期节点配置失败")
		return
	}
	writeOK(w, cfg)
}

func (s *Server) handleSaveJdScheduleConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AnchorDate string `json:"anchorDate"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
	_, orgID, orgName, actorName, _ := s.actorOrgScope(r)
	nextAnchor := ""
	if strings.TrimSpace(req.AnchorDate) != "" {
		nextAnchor = store.NormalizeJdAssignDate(req.AnchorDate)
	}
	if err := s.store.SaveJdScheduleConfig(store.JdScheduleConfig{
		AnchorDate: nextAnchor,
		UpdatedBy:  actorName,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存三天节点起始日期失败")
		return
	}
	s.store.RecordBizLog("jd_graphic", orgID, orgName, 0, actorName, "校准三天节点起始日", nextAnchor, "3-Day Cycle Anchor")
	cfg, _ := s.store.GetJdScheduleConfig()
	writeOK(w, cfg)
}

func (s *Server) handleTestJdWanbangConfig(w http.ResponseWriter, r *http.Request) {
	collector, ok := s.yuntuHook.(JdProductCollector)
	if !ok || collector == nil {
		writeErr(w, http.StatusServiceUnavailable, "商品采集服务尚未就绪（请确认嵌入式云图引擎已启动）")
		return
	}
	var req struct {
		APIKey    string `json:"apiKey"`
		APISecret string `json:"apiSecret"`
		SkuID     string `json:"skuId"`
	}
	_ = decodeJSON(r, &req)

	key := strings.TrimSpace(req.APIKey)
	secret := strings.TrimSpace(req.APISecret)
	source := "form_input"
	if key == "" || secret == "" {
		key, secret, source = s.resolveJdWanbangCredentials(r)
	}
	if key == "" || secret == "" {
		writeErr(w, http.StatusBadRequest, "请先填写万邦 API Key 和 Secret，或确认服务端/浏览器已完成配置")
		return
	}
	target := store.NormalizeJdSkuID(req.SkuID)
	if target == "" {
		target = "100007751145"
	}
	collected, status, err := collector.CollectEcommerceProduct(r.Context(), r, target, key, secret, false)
	if err != nil {
		writeErr(w, status, err.Error())
		return
	}
	writeOK(w, map[string]any{
		"ok":             true,
		"source":         source,
		"testedSku":      target,
		"collectedTitle": collected.CollectedTitle,
		"brand":          collected.Brand,
		"price":          collected.Price,
		"mainImageCount": len(collected.MainImages),
		"propsCount":     len(collected.Props),
		"collectSource":  collected.CollectSource,
	})
}

func (s *Server) handleManualCollectJdSku(w http.ResponseWriter, r *http.Request) {
	s.manualCollectJdSkuByBiz(w, r, "graphic")
}

func (s *Server) manualCollectJdSkuByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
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
	existing, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || existing == nil || store.NormalizeJdSkuBizType(existing.BizType) != bizType {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权编辑其他机构的 SKU 采集锚点")
		return
	}

	var req struct {
		CollectedTitle string            `json:"collectedTitle"`
		Brand          string            `json:"brand"`
		ShopName       string            `json:"shopName"`
		Price          float64           `json:"price"`
		ProductURL     string            `json:"productUrl"`
		MainImages     []string          `json:"mainImages"`
		RawSpecText    string            `json:"rawSpecText"`
		Props          map[string]string `json:"props"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数解析失败")
		return
	}

	mergedProps := make(map[string]string)
	for k, v := range existing.Props {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			mergedProps[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	parsedSpec := store.ParseJdSpecText(req.RawSpecText)
	if len(req.Props) > 0 {
		// 显式提交的参数表覆盖旧参数，再合并本次粘贴的文本参数
		mergedProps = make(map[string]string)
		for k, v := range req.Props {
			if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
				mergedProps[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
	for k, v := range parsedSpec {
		mergedProps[k] = v
	}

	brand := strings.TrimSpace(req.Brand)
	if brand == "" {
		brand = strings.TrimSpace(mergedProps["品牌"])
	}
	if brand == "" {
		brand = existing.Brand
	}
	title := strings.TrimSpace(req.CollectedTitle)
	if title == "" {
		title = existing.CollectedTitle
	}
	if title == "" {
		title = existing.SkuName
	}
	shopName := strings.TrimSpace(req.ShopName)
	if shopName == "" {
		shopName = existing.ShopName
	}
	price := req.Price
	if price <= 0 {
		price = existing.Price
	}
	pURL := strings.TrimSpace(req.ProductURL)
	if pURL == "" {
		pURL = existing.ProductURL
	}
	if pURL == "" {
		pURL = store.DefaultJdProductURL(existing.SkuID)
	}
	mainImgs := existing.MainImages
	if req.MainImages != nil {
		clean := make([]string, 0, len(req.MainImages))
		for _, u := range req.MainImages {
			if tu := strings.TrimSpace(u); tu != "" {
				clean = append(clean, tu)
			}
		}
		mainImgs = clean
	}
	cover := existing.CoverURL
	if len(mainImgs) > 0 {
		cover = mainImgs[0]
	}

	if err := s.store.UpdateJdSkuCollectResult(id, model.JdSkuPoolItem{
		CollectedTitle: title,
		ProductURL:     pURL,
		CoverURL:       cover,
		Price:          price,
		Brand:          brand,
		ShopName:       shopName,
		MainImages:     mainImgs,
		SkuImages:      existing.SkuImages,
		DetailImages:   existing.DetailImages,
		Props:          mergedProps,
		SkuSpecs:       existing.SkuSpecs,
		ImageFilter:    existing.ImageFilter,
		CollectStatus:  "manual",
		CollectSource:  "人工采编建档",
		CollectError:   "",
		CollectedAt:    time.Now().UnixMilli(),
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存人工采编事实锚点失败")
		return
	}

	queryOrg := int64(0)
	if isSupplier {
		queryOrg = orgID
	}
	detail, _ := s.store.GetJdSkuPoolWithItemsByBiz(bizType, queryOrg, id, "")
	if detail != nil && detail.Item != nil {
		s.enqueueJdAutoProduce(detail.Item, uid, orgID, orgName, actorName, extractClientIP(r), isSupplier)
	}
	s.store.RecordBizLog(projectKey, orgID, orgName, uid, actorName, "人工采编商品锚点", title, fmt.Sprintf("SKU=%s · 参数=%d · 主图=%d", existing.SkuID, len(mergedProps), len(mainImgs)))
	writeOK(w, detail)
}

func (s *Server) handleUploadJdSkuRefImages(w http.ResponseWriter, r *http.Request) {
	s.uploadJdSkuRefImagesByBiz(w, r, "graphic")
}

func (s *Server) uploadJdSkuRefImagesByBiz(w http.ResponseWriter, r *http.Request, bizType string) {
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
	existing, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || existing == nil || store.NormalizeJdSkuBizType(existing.BizType) != bizType {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && existing.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权向其他机构的 SKU 上传参考图")
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析图片上传表单失败")
		return
	}
	fileHeaders := r.MultipartForm.File["files"]
	if len(fileHeaders) == 0 {
		writeErr(w, http.StatusBadRequest, "请先选择需要上传的商品参考图片")
		return
	}
	for _, fh := range fileHeaders {
		ext := strings.ToLower(filepath.Ext(fh.Filename))
		if !isAllowedJdExt("graphic", ext) {
			writeErr(w, http.StatusBadRequest, "商品参考图仅支持 JPG/PNG/WEBP/GIF 图片格式")
			return
		}
	}

	skuDir := filepath.Join(s.store.DataDir(), "jd_sku_pool", strconv.FormatInt(id, 10))
	if err := os.MkdirAll(skuDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "创建商品参考图目录失败")
		return
	}

	mainImgs := append([]string(nil), existing.MainImages...)
	uploadedURLs := make([]string, 0, len(fileHeaders))
	for idx, fh := range fileHeaders {
		mf, sErr := saveJdUploadedFile(skuDir, fh, "ref", idx+1)
		if sErr != nil {
			writeErr(w, http.StatusInternalServerError, "保存商品参考图失败")
			return
		}
		imgURL := fmt.Sprintf("/api/jd/graphic/sku-files/%d/%s", id, mf.StoredName)
		if rawBytes, rErr := os.ReadFile(filepath.Join(skuDir, mf.StoredName)); rErr == nil {
			uploadedURL, upErr := s.uploadJdSkuRefToObjectStore(r.Context(), id, mf.StoredName, mf.MimeType, rawBytes, imgURL)
			if upErr != nil {
				writeErr(w, http.StatusBadGateway, upErr.Error())
				return
			}
			if isHTTPURL(uploadedURL) && strings.TrimSpace(os.Getenv("STORAGE_FALLBACK_LOCAL")) != "1" {
				_ = os.Remove(filepath.Join(skuDir, mf.StoredName))
			}
			imgURL = uploadedURL
		}
		mainImgs = append(mainImgs, imgURL)
		uploadedURLs = append(uploadedURLs, imgURL)
	}
	cover := strings.TrimSpace(existing.CoverURL)
	if cover == "" && len(mainImgs) > 0 {
		cover = mainImgs[0]
	}
	collectStatus := existing.CollectStatus
	collectSource := existing.CollectSource
	if collectStatus == "" || collectStatus == "pending" || collectStatus == "failed" {
		collectStatus = "manual"
		collectSource = "本地上传参考图"
	}
	collectedAt := existing.CollectedAt
	if collectedAt == 0 {
		collectedAt = time.Now().UnixMilli()
	}

	if err := s.store.UpdateJdSkuCollectResult(id, model.JdSkuPoolItem{
		CollectedTitle: existing.CollectedTitle,
		ProductURL:     existing.ProductURL,
		CoverURL:       cover,
		Price:          existing.Price,
		Brand:          existing.Brand,
		ShopName:       existing.ShopName,
		MainImages:     mainImgs,
		SkuImages:      existing.SkuImages,
		DetailImages:   existing.DetailImages,
		Props:          existing.Props,
		SkuSpecs:       existing.SkuSpecs,
		ImageFilter:    existing.ImageFilter,
		CollectStatus:  collectStatus,
		CollectSource:  collectSource,
		CollectError:   "",
		CollectedAt:    collectedAt,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "更新 SKU 参考图索引失败")
		return
	}
	queryOrg := int64(0)
	if isSupplier {
		queryOrg = orgID
	}
	detail, _ := s.store.GetJdSkuPoolWithItemsByBiz(bizType, queryOrg, id, "")
	s.store.RecordBizLog(projectKey, orgID, orgName, uid, actorName, "上传SKU参考图", existing.SkuName, fmt.Sprintf("SKU=%s · 新增 %d 张", existing.SkuID, len(uploadedURLs)))
	writeOK(w, map[string]any{
		"uploaded": uploadedURLs,
		"detail":   detail,
	})
}

func (s *Server) handleServeJdSkuRefImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
		return
	}
	item, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || item == nil {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	claims := getClaims(r)
	_, orgID, _, _, _ := s.actorOrgScope(r)
	needProject := "jd_graphic"
	if store.NormalizeJdSkuBizType(item.BizType) == "video" {
		needProject = "jd_video"
	}
	if claims.Role != "admin" && (!claims.HasProject(needProject) || (orgID > 1 && item.OrgID != orgID)) {
		writeErr(w, http.StatusForbidden, "无权查看该商品参考图")
		return
	}
	rawName := strings.TrimSpace(r.PathValue("name"))
	safeName := filepath.Base(rawName)
	if safeName == "" || safeName == "." || safeName == ".." || safeName != rawName {
		writeErr(w, http.StatusBadRequest, "无效的文件名")
		return
	}
	fullPath := filepath.Join(s.store.DataDir(), "jd_sku_pool", strconv.FormatInt(id, 10), safeName)
	st, err := os.Stat(fullPath)
	if err != nil || st.IsDir() {
		// 兼容旧 .png 链接访问已瘦身为 .jpg 的多视图文件
		if strings.HasSuffix(strings.ToLower(fullPath), ".png") {
			jpgPath := fullPath[:len(fullPath)-4] + ".jpg"
			if jSt, jErr := os.Stat(jpgPath); jErr == nil && !jSt.IsDir() {
				s.touchJdLocalAssetCache(jpgPath)
				w.Header().Set("Cache-Control", "private, max-age=86400")
				http.ServeFile(w, r, jpgPath)
				return
			}
		}
		// 若本地多视图或参考图已被 LRU/瘦身清理且库内记录了云端 URL，302 重定向到对象存储/CDN
		if strings.HasPrefix(safeName, "multiview_") && !strings.HasPrefix(safeName, "multiview_failed_") && item.Multiview != nil && isHTTPURL(item.Multiview.URL) {
			http.Redirect(w, r, item.Multiview.URL, http.StatusFound)
			return
		}
		if redirectURL := findJdSkuCloudRedirectURL(item, safeName); redirectURL != "" {
			http.Redirect(w, r, redirectURL, http.StatusFound)
			return
		}
		writeErr(w, http.StatusNotFound, "参考图文件不存在")
		return
	}
	s.touchJdLocalAssetCache(fullPath)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, fullPath)
}

func findJdSkuCloudRedirectURL(item *model.JdSkuPoolItem, safeName string) string {
	if item == nil || safeName == "" {
		return ""
	}
	matchURL := func(raw string) string {
		u := strings.TrimSpace(raw)
		if !isHTTPURL(u) {
			return ""
		}
		if parsed, err := url.Parse(u); err == nil {
			if parsed.Path == safeName || strings.HasSuffix(parsed.Path, "/"+safeName) {
				return u
			}
		}
		return ""
	}
	if hit := matchURL(item.CoverURL); hit != "" {
		return hit
	}
	for _, list := range [][]string{item.SkuImages, item.MainImages, item.DetailImages} {
		for _, raw := range list {
			if hit := matchURL(raw); hit != "" {
				return hit
			}
		}
	}
	if item.ImageFilter != nil {
		for _, entry := range item.ImageFilter.Entries {
			if hit := matchURL(entry.URL); hit != "" {
				return hit
			}
		}
	}
	return ""
}
