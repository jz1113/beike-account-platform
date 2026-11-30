package server

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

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

	items, err := s.store.ListJdSkuPoolFiltered(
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

	// 无任何筛选条件时复用主查询结果，避免近万条 SKU 下重复全表扫描
	noExtraFilters := limit == 0 && maxCountFilter == 0 &&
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
		allPool, err = s.store.ListJdSkuPoolScoped(orgID, "", "", "", "", "", "", "", "", 0)
		if err != nil {
			allPool = items
		}
	}

	scopedForStats := allPool
	if hasDateOrNodeScope {
		if noExtraFilters {
			scopedForStats = items
		} else {
			scopedForStats, err = s.store.ListJdSkuPoolRange(orgID, assignDate, startDate, endDate, nodeKey, "", "", "", "", "", "", 0)
			if err != nil {
				scopedForStats = items
			}
		}
	}

	var (
		collectedCnt       int
		pendingCollectCnt  int
		failedCollectCnt   int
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
	matchL1 := catL1Filter != "" && catL1Filter != "ALL"
	matchL2 := catL2Filter != "" && catL2Filter != "ALL"
	matchCluster := skillClusterFilter != "" && skillClusterFilter != "ALL"
	for _, it := range scopedForStats {
		isCollected := it.CollectStatus == "success" || it.CollectStatus == "manual"
		if isCollected {
			collectedCnt++
		} else {
			pendingCollectCnt++
			if it.CollectStatus == "failed" {
				failedCollectCnt++
			}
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
			if !isCollected && it.CollectStatus != "failed" {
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
		if it.CatL1 != "" {
			catL1Counts[it.CatL1]++
		}
		maxCountCounts[strconv.Itoa(it.MaxCount)]++
		if it.CatL2 != "" && (!matchL1 || it.CatL1 == catL1Filter) {
			catL2Counts[it.CatL2]++
		}
		if it.CatL3 != "" && (!matchL2 || it.CatL2 == catL2Filter) && (!matchL1 || it.CatL1 == catL1Filter) && (!matchCluster || it.SkillCluster == skillClusterFilter) {
			catL3Counts[it.CatL3]++
		} else if it.CatL3 == "" && it.CatL2 != "" && (!matchL1 || it.CatL1 == catL1Filter) && (!matchCluster || it.SkillCluster == skillClusterFilter) {
			catL3Counts[it.CatL2]++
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

	writeOK(w, map[string]any{
		"items": items,
		"summary": map[string]int{
			"totalSkus":          len(scopedForStats),
			"collectedSkus":      collectedCnt,
			"pendingCollectSkus": pendingCollectCnt,
			"failedCollectSkus":  failedCollectCnt,
			"producedSkus":       producedSkus,
			"partialSkus":        partialSkus,
			"fullSkus":           fullSkus,
			"riskOrRejectedSkus": riskOrRejectedSkus,
			"totalSlots":         totalSlots,
			"producedPosts":      producedPosts,
			"approvedPosts":      approvedPosts,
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

	res, err := s.store.GetJdSkuPoolWithItems(queryOrgID, parsedID, skuCode, assignDate, nodeKey)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询商品详情失败")
		return
	}
	// 若按 ID 未匹配而原始参数可能为 SKU 编号，尝试按 SKU 编号兜底查询
	if res == nil && parsedID > 0 && skuCode == "" {
		res, err = s.store.GetJdSkuPoolWithItems(queryOrgID, 0, rawID, assignDate, nodeKey)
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
	writeOK(w, res)
}

func (s *Server) handleSaveJdSku(w http.ResponseWriter, r *http.Request) {
	var req model.JdSkuPoolItem
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "参数解析失败")
		return
	}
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
		if err != nil || existing == nil {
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
	}

	savedID, err := s.store.SaveJdSkuPoolItem(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, _ := s.store.GetJdSkuPoolItem(savedID)
	s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "保存SKU池记录", req.SkuName, fmt.Sprintf("SKU=%s 可制作=%d", req.SkuID, store.ClampJdMaxCount(req.MaxCount)))
	writeOK(w, saved)
}

func (s *Server) handleDeleteJdSku(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	existing, _ := s.store.GetJdSkuPoolItem(id)
	if existing == nil {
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
	s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "删除SKU池记录", existing.SkuName, "SKU="+existing.SkuID)
	writeOK(w, nil)
}

type jdParsedSkuRow struct {
	Item       model.JdSkuPoolItem
	RawMax     int
	MaxChanged bool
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

func parseJdSkuRows(rows [][]string) ([]jdParsedSkuRow, int) {
	if len(rows) == 0 {
		return nil, 0
	}
	startIdx := 0
	colCatL1, colCatL2, colCatL3, colSku, colName, colMax, colDate, colSource := 0, 1, 2, 3, 4, -1, -1, -1
	header := rows[0]
	hasHeader := false
	for idx, h := range header {
		hl := strings.TrimSpace(strings.ToLower(h))
		switch {
		case strings.Contains(hl, "一级"):
			colCatL1 = idx
			hasHeader = true
		case strings.Contains(hl, "二级"):
			colCatL2 = idx
			hasHeader = true
		case strings.Contains(hl, "三级"):
			colCatL3 = idx
			hasHeader = true
		case strings.Contains(hl, "sku") && (strings.Contains(hl, "编") || strings.Contains(hl, "id") || hl == "sku"):
			colSku = idx
			hasHeader = true
		case strings.Contains(hl, "名称") || strings.Contains(hl, "商品") && !strings.Contains(hl, "分类") && !strings.Contains(hl, "sku"):
			colName = idx
			hasHeader = true
		case strings.Contains(hl, "最大") || strings.Contains(hl, "可制作") || strings.Contains(hl, "数量") || strings.Contains(hl, "条数"):
			colMax = idx
			hasHeader = true
		case strings.Contains(hl, "归属日期") || strings.Contains(hl, "所属日期") || strings.Contains(hl, "分配日期") || hl == "日期":
			colDate = idx
			hasHeader = true
		case strings.Contains(hl, "来源表") || strings.Contains(hl, "来源文件"):
			colSource = idx
			hasHeader = true
		}
	}
	if hasHeader {
		startIdx = 1
	}

	cell := func(row []string, idx int) string {
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	out := make([]jdParsedSkuRow, 0, len(rows))
	skipped := 0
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
		// 兼容仅粘贴 1~2 列（SKU[, 最大可制作]）、5 列（无数量列）或标准 6 列
		rawSku := cell(row, colSku)
		if !hasHeader && len(row) <= 3 {
			rawSku = cell(row, 0)
		}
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

		rawMax := 1
		hasExplicitMax := false
		effectiveColMax := colMax
		if !hasHeader && effectiveColMax < 0 && len(row) >= 6 {
			effectiveColMax = 5
		}
		rawMaxText := cell(row, effectiveColMax)
		if !hasHeader && len(row) == 2 {
			rawMaxText = cell(row, 1)
		}
		name := cell(row, colName)
		if !hasHeader && len(row) == 3 {
			name = cell(row, 1)
			rawMaxText = cell(row, 2)
		}
		if rawMaxText != "" {
			if n, err := strconv.Atoi(rawMaxText); err == nil {
				rawMax = n
				hasExplicitMax = true
			}
		}
		clamped := store.ClampJdMaxCount(rawMax)
		catL1 := cell(row, colCatL1)
		catL2 := cell(row, colCatL2)
		catL3 := cell(row, colCatL3)
		if !hasHeader && len(row) <= 3 {
			catL1, catL2, catL3 = "", "", ""
		}
		rowSource := cell(row, colSource)
		out = append(out, jdParsedSkuRow{
			Item: model.JdSkuPoolItem{
				SkuID:         sku,
				SkuName:       name,
				CatL1:         catL1,
				CatL2:         catL2,
				CatL3:         catL3,
				MaxCount:      clamped,
				AssignDate:    rowAssignDate,
				SourceSheet:   rowSource,
				ProductURL:    store.DefaultJdProductURL(sku),
				ForbiddenRisk: store.DetectJdForbiddenRisk(catL1, catL2, catL3, name),
			},
			RawMax:     rawMax,
			MaxChanged: hasExplicitMax && rawMax != clamped,
		})
	}
	return out, skipped
}

func (s *Server) handleImportJdSkus(w http.ResponseWriter, r *http.Request) {
	uid, orgID, orgName, actorName, _ := s.actorOrgScope(r)
	dryRun := r.URL.Query().Get("dryRun") == "1" || r.URL.Query().Get("dryRun") == "true"
	rawAssignDate := strings.TrimSpace(r.URL.Query().Get("assignDate"))
	explicitAssignDate := rawAssignDate != ""
	sourceSheet := strings.TrimSpace(r.URL.Query().Get("sourceSheet"))
	var rows [][]string
	var directItems []model.JdSkuPoolItem

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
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
		file, hdr, err := r.FormFile("file")
		if err != nil {
			writeErr(w, http.StatusBadRequest, "请选择需要导入的 .xlsx 或 .csv 文件")
			return
		}
		defer file.Close()
		if sourceSheet == "" {
			sourceSheet = strings.TrimSpace(hdr.Filename)
		}
		if rawAssignDate == "" {
			rawAssignDate = store.ExtractDateFromFilename(hdr.Filename, time.Now().Year())
		}
		ext := strings.ToLower(filepath.Ext(hdr.Filename))
		if ext == ".csv" {
			cr := csv.NewReader(file)
			cr.FieldsPerRecord = -1
			parsed, cErr := cr.ReadAll()
			if cErr != nil {
				writeErr(w, http.StatusBadRequest, "读取 CSV 文件失败: "+cErr.Error())
				return
			}
			rows = parsed
		} else {
			xl, xErr := excelize.OpenReader(file)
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
			RawText     string                `json:"rawText"`
			Items       []model.JdSkuPoolItem `json:"items"`
			DryRun      bool                  `json:"dryRun"`
			AssignDate  string                `json:"assignDate"`
			SourceSheet string                `json:"sourceSheet"`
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

	var parsedRows []jdParsedSkuRow
	skipped := 0
	if len(directItems) > 0 {
		for _, it := range directItems {
			sku := store.NormalizeJdSkuID(it.SkuID)
			if sku == "" {
				skipped++
				continue
			}
			rawMax := it.MaxCount
			if rawMax <= 0 {
				rawMax = 1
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
		parsedRows, skipped = parseJdSkuRows(rows)
	}

	if len(parsedRows) == 0 {
		writeErr(w, http.StatusBadRequest, "未解析到有效 SKU 行，请确认包含「商品sku编号」列")
		return
	}

	clampedCount := 0
	riskCount := 0
	totalSlots := 0
	itemsToSave := make([]model.JdSkuPoolItem, 0, len(parsedRows))
	for _, pr := range parsedRows {
		if explicitAssignDate || strings.TrimSpace(pr.Item.AssignDate) == "" {
			pr.Item.AssignDate = assignDate
		} else {
			pr.Item.AssignDate = store.NormalizeJdAssignDate(pr.Item.AssignDate)
		}
		if pr.Item.SourceSheet == "" {
			pr.Item.SourceSheet = sourceSheet
		}
		if pr.MaxChanged {
			clampedCount++
		}
		if pr.Item.ForbiddenRisk != "" {
			riskCount++
		}
		totalSlots += pr.Item.MaxCount
		itemsToSave = append(itemsToSave, pr.Item)
	}

	schedCfg, _ := s.store.GetJdScheduleConfig()
	anchor := schedCfg.AnchorDate
	if strings.TrimSpace(anchor) == "" {
		existingAll, _ := s.store.ListJdSkuPoolScoped(orgID, "", "", "", "", "", "", "", "", 0)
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
		existingMap := make(map[string]bool)
		if existingList, err := s.store.ListJdSkuPoolScoped(orgID, assignDate, "", "", "", "", "", "", "", 0); err == nil {
			for _, ex := range existingList {
				existingMap[ex.SkuID] = true
			}
		}
		willCreate, willUpdate := 0, 0
		preview := make([]jdImportPreviewRow, 0, 50)
		for idx, pr := range parsedRows {
			action := "create"
			if existingMap[pr.Item.SkuID] {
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
			"dryRun":       true,
			"assignDate":   assignDate,
			"sourceSheet":  sourceSheet,
			"nodeKey":      coord.NodeKey,
			"nodeIndex":    coord.NodeIndex,
			"nodeLabel":    coord.NodeLabel,
			"nodeRange":    coord.NodeRange,
			"dayInNode":    coord.DayInNode,
			"totalRows":    len(parsedRows),
			"willCreate":   willCreate,
			"willUpdate":   willUpdate,
			"skipped":      skipped,
			"clampedCount": clampedCount,
			"riskCount":    riskCount,
			"totalSlots":   totalSlots,
			"preview":      preview,
		})
		return
	}

	created, updated, err := s.store.UpsertJdSkuPoolBatch(orgID, orgName, uid, actorName, itemsToSave)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "导入 SKU 池失败: "+err.Error())
		return
	}
	s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "批量导入每日SKU表", fmt.Sprintf("日期=%s (%s·D%d) 新增 %d · 更新 %d", assignDate, coord.NodeLabel, coord.DayInNode, created, updated), sourceSheet)
	writeOK(w, map[string]any{
		"created":      created,
		"updated":      updated,
		"skipped":      skipped,
		"total":        created + updated,
		"clampedCount": clampedCount,
		"riskCount":    riskCount,
		"totalSlots":   totalSlots,
		"assignDate":   assignDate,
		"sourceSheet":  sourceSheet,
		"nodeKey":      coord.NodeKey,
		"nodeIndex":    coord.NodeIndex,
		"nodeLabel":    coord.NodeLabel,
		"nodeRange":    coord.NodeRange,
		"dayInNode":    coord.DayInNode,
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
	collected, status, err := collector.CollectEcommerceProduct(ctx, r, target, key, secret, forceRefresh)
	if err != nil {
		if markFailedOnError && !errors.Is(err, context.Canceled) && ctx.Err() == nil {
			s.markJdSkuCollectFailed(skuItem, err.Error())
		}
		return nil, status, err
	}
	if collected.ProductURL == "" {
		collected.ProductURL = skuItem.ProductURL
	}
	skipVerify := strings.EqualFold(strings.TrimSpace(collected.CollectSource), "mock-wanbang")
	collected.MainImages = s.ensureStrict800JdImages(ctx, skuItem.ID, collected.MainImages, skipVerify)
	collected.SkuImages = s.ensureStrict800JdImages(ctx, skuItem.ID, collected.SkuImages, skipVerify)
	if len(collected.MainImages) > 0 {
		collected.CoverURL = collected.MainImages[0]
	} else if strings.TrimSpace(collected.CoverURL) != "" {
		if checked := s.ensureStrict800JdImages(ctx, skuItem.ID, []string{collected.CoverURL}, skipVerify); len(checked) > 0 {
			collected.CoverURL = checked[0]
		}
	}
	if !hasValidJdSkuImages(*collected) {
		noImgErr := errors.New("该商品未获取到有效高清商品图")
		if markFailedOnError && !errors.Is(ctx.Err(), context.Canceled) && ctx.Err() == nil {
			s.markJdSkuCollectFailed(skuItem, noImgErr.Error())
		}
		return nil, http.StatusUnprocessableEntity, noImgErr
	}
	collected.CollectError = ""
	if err := s.store.UpdateJdSkuCollectResult(skuItem.ID, *collected); err != nil {
		return nil, http.StatusInternalServerError, err
	}
	updated, _ := s.store.GetJdSkuPoolItem(skuItem.ID)
	return updated, http.StatusOK, nil
}

func (s *Server) handleCollectJdSku(w http.ResponseWriter, r *http.Request) {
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
	if err != nil || item == nil {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if isSupplier && item.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权采集其他机构的 SKU")
		return
	}
	updated, status, cErr := s.collectOneJdSku(r.Context(), r, item, req.ForceRefresh)
	if cErr != nil {
		writeErr(w, status, cErr.Error())
		return
	}
	s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "商品采集", updated.SkuName, "SKU="+updated.SkuID+" · "+updated.CollectSource)
	writeOK(w, updated)
}

func (s *Server) handleCollectJdSkusBatch(w http.ResponseWriter, r *http.Request) {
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
		if err != nil || item == nil {
			continue
		}
		if isSupplier && item.OrgID != orgID {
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
	s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "批量商品采集", fmt.Sprintf("成功 %d / 总计 %d", succeeded, len(req.IDs)), "")
	writeOK(w, map[string]any{
		"succeeded": succeeded,
		"failed":    len(failures),
		"failures":  failures,
	})
}

var jdImageHTTPClient = &http.Client{
	Timeout: 20 * time.Second,
}

// handleJdProxyImage 安全代理京东商品 CDN 图片与 AI 生成样图，解决浏览器端 Referer 防盗链裂图问题。
func (s *Server) handleJdProxyImage(w http.ResponseWriter, r *http.Request) {
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		writeErr(w, http.StatusBadRequest, "缺少图片 URL")
		return
	}
	if strings.HasPrefix(rawURL, "//") {
		rawURL = "https:" + rawURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		writeErr(w, http.StatusBadRequest, "仅支持 http/https 图片地址")
		return
	}
	if sErr := ValidateSafeExternalEndpoint(rawURL, false); sErr != nil {
		writeErr(w, http.StatusBadRequest, "图片地址未通过安全校验: "+sErr.Error())
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, rawURL, nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "构造图片请求失败")
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/webp,image/png,image/jpeg,image/*,*/*;q=0.8")
	host := strings.ToLower(parsed.Hostname())
	if host == "360buyimg.com" || strings.HasSuffix(host, ".360buyimg.com") || host == "jd.com" || strings.HasSuffix(host, ".jd.com") {
		req.Header.Set("Referer", "https://www.jd.com/")
	}

	resp, err := jdImageHTTPClient.Do(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "拉取商品图片失败")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("上游图片返回异常状态 (%d)", resp.StatusCode))
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil || len(body) == 0 {
		writeErr(w, http.StatusBadGateway, "读取图片内容失败")
		return
	}
	ct := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(strings.ToLower(ct), "image/") {
		detected := http.DetectContentType(body)
		if !strings.HasPrefix(strings.ToLower(detected), "image/") {
			writeErr(w, http.StatusBadGateway, "目标地址返回的不是有效图片文件")
			return
		}
		ct = detected
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}

func (s *Server) handleExportJdSkusXlsx(w http.ResponseWriter, r *http.Request) {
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
	items, err := s.store.ListJdSkuPoolFiltered(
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
	fname := "jd-graphic-sku-pool.xlsx"
	if assignDate != "" && assignDate != "ALL" {
		fname = fmt.Sprintf("jd-graphic-sku-%s.xlsx", assignDate)
	} else if nodeKey != "" && nodeKey != "ALL" {
		fname = fmt.Sprintf("jd-graphic-node-%s.xlsx", nodeKey)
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
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	existing, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || existing == nil {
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
	detail, _ := s.store.GetJdSkuPoolWithItems(queryOrg, id, "")
	s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "人工采编商品锚点", title, fmt.Sprintf("SKU=%s · 参数=%d · 主图=%d", existing.SkuID, len(mergedProps), len(mainImgs)))
	writeOK(w, detail)
}

func (s *Server) handleUploadJdSkuRefImages(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "无效的 SKU 记录 ID")
		return
	}
	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	existing, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || existing == nil {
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
	detail, _ := s.store.GetJdSkuPoolWithItems(queryOrg, id, "")
	s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "上传SKU参考图", existing.SkuName, fmt.Sprintf("SKU=%s · 新增 %d 张", existing.SkuID, len(uploadedURLs)))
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
	if claims.Role != "admin" && (!claims.HasProject("jd_graphic") || (orgID > 1 && item.OrgID != orgID)) {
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
		writeErr(w, http.StatusNotFound, "参考图文件不存在")
		return
	}
	http.ServeFile(w, r, fullPath)
}
