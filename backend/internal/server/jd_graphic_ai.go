package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/auth"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type resolvedJdGraphicAiConfig struct {
	ProjectKey         string
	TokenIsolationMode string
	HasRecord          bool
	AiEnabled          bool
	ImageFilterModel   string
	CopywritingModel   string
	PromptGenModel     string
	MultiviewModel     string
	ImageModel         string
	ImageRatio         string
	ImageResolution    string
	ImageQuality       string
	ImageCustomSize    string
	VideoModel         string
	ChatSiteID         int64
	ImageFilterSiteID  int64
	CopywritingSiteID  int64
	PromptGenSiteID    int64
	MultiviewSiteID    int64
	ImageSiteID          int64
	VideoSiteID          int64
	GraphicPipelineMode     string
	CostRoutingMode         string
	CandidateImageModels    []string
	EnableSensorSoften      bool
	EnableClientQA          bool
	QARetryLimit            int
	EnableSinglePanelRepair bool
	MaxPanelRepairsPerPost  int
}

func (s *Server) resolveJdGraphicAiConfig() resolvedJdGraphicAiConfig {
	return s.resolveJdProjectAiConfig("jd_graphic")
}

func (s *Server) resolveJdProjectAiConfig(projectKey string) resolvedJdGraphicAiConfig {
	pk := strings.TrimSpace(projectKey)
	if pk == "" {
		pk = "jd_graphic"
	}
	cfg, _ := s.store.GetProjectAiConfig(pk)
	defaultImageModel := "gpt-image-2"
	out := resolvedJdGraphicAiConfig{
		ProjectKey:           pk,
		ImageFilterModel:     defaultJdImageFilterModel,
		CopywritingModel:     "glm-5.3-flash",
		PromptGenModel:       "glm-5.3-flash",
		MultiviewModel:       defaultJdMultiviewModel,
		ImageModel:           defaultImageModel,
		ImageRatio:           "3:4",
		ImageResolution:      "4K",
		ImageQuality:         "high",
		VideoModel:           "magi-2",
		GraphicPipelineMode:     "hybrid_scene_grid",
		CostRoutingMode:         "primary_failover",
		CandidateImageModels:    append([]string{}, aigateway.DefaultJdGraphicCandidateImageModels...),
		EnableSensorSoften:      true,
		EnableClientQA:          true,
		QARetryLimit:            1,
		EnableSinglePanelRepair: true,
		MaxPanelRepairsPerPost:  1,
	}
	if cfg == nil {
		return out
	}
	out.HasRecord = true
	out.AiEnabled = cfg.AiEnabled
	out.TokenIsolationMode = strings.ToLower(strings.TrimSpace(cfg.AiConfig.TokenIsolationMode))
	out.ChatSiteID = cfg.AiConfig.ChatSiteID
	out.ImageFilterSiteID = cfg.AiConfig.ImageFilterSiteID
	out.CopywritingSiteID = cfg.AiConfig.CopywritingSiteID
	if out.CopywritingSiteID == 0 && out.ChatSiteID > 0 {
		out.CopywritingSiteID = out.ChatSiteID
	}
	out.PromptGenSiteID = cfg.AiConfig.PromptGenSiteID
	out.MultiviewSiteID = cfg.AiConfig.MultiviewSiteID
	out.ImageSiteID = cfg.AiConfig.ImageSiteID
	out.VideoSiteID = cfg.AiConfig.VideoSiteID

	baseChat := strings.TrimSpace(cfg.AiConfig.ChatModel)
	if baseChat == "" {
		baseChat = "glm-5.3-flash"
	}
	if v := strings.TrimSpace(cfg.AiConfig.ImageFilterModel); v != "" {
		out.ImageFilterModel = v
	}
	if v := strings.TrimSpace(cfg.AiConfig.CopywritingModel); v != "" {
		out.CopywritingModel = v
	} else {
		out.CopywritingModel = baseChat
	}
	if v := strings.TrimSpace(cfg.AiConfig.PromptGenModel); v != "" {
		out.PromptGenModel = v
	}
	// 多视图锚点模型严格与正式生图 ImageModel 解耦，仅当显式配置 multiviewModel 时覆盖，默认保持 gpt-image-2
	if v := strings.TrimSpace(cfg.AiConfig.MultiviewModel); v != "" {
		out.MultiviewModel = v
	}
	if v := strings.TrimSpace(cfg.AiConfig.ImageModel); v != "" {
		out.ImageModel = v
	}
	if v := strings.TrimSpace(cfg.AiConfig.ImageAspectRatio); v != "" {
		out.ImageRatio = v
	}
	if v := strings.TrimSpace(cfg.AiConfig.ImageResolution); v != "" {
		out.ImageResolution = v
	}
	if v := strings.TrimSpace(cfg.AiConfig.ImageQuality); v != "" {
		out.ImageQuality = v
	}
	out.ImageCustomSize = strings.TrimSpace(cfg.AiConfig.ImageCustomSize)
	if v := strings.TrimSpace(cfg.AiConfig.VideoModel); v != "" {
		out.VideoModel = v
	}
	if v := strings.ToLower(strings.TrimSpace(cfg.AiConfig.GraphicPipelineMode)); v != "" {
		out.GraphicPipelineMode = v
	}
	if v := strings.ToLower(strings.TrimSpace(cfg.AiConfig.CostRoutingMode)); v != "" {
		out.CostRoutingMode = v
	}
	if len(cfg.AiConfig.CandidateImageModels) > 0 {
		cleanCands := make([]string, 0, len(cfg.AiConfig.CandidateImageModels))
		for _, m := range cfg.AiConfig.CandidateImageModels {
			if tm := strings.TrimSpace(m); tm != "" {
				cleanCands = append(cleanCands, tm)
			}
		}
		if len(cleanCands) > 0 {
			out.CandidateImageModels = cleanCands
		}
	}
	if cfg.AiConfig.EnableSensorSoften != nil {
		out.EnableSensorSoften = *cfg.AiConfig.EnableSensorSoften
	}
	if cfg.AiConfig.EnableClientQA != nil {
		out.EnableClientQA = *cfg.AiConfig.EnableClientQA
	}
	if cfg.AiConfig.QARetryLimit > 0 {
		limit := cfg.AiConfig.QARetryLimit
		if limit > 2 {
			limit = 2
		}
		out.QARetryLimit = limit
	}
	if cfg.AiConfig.EnableSinglePanelRepair != nil {
		out.EnableSinglePanelRepair = *cfg.AiConfig.EnableSinglePanelRepair
	}
	if cfg.AiConfig.MaxPanelRepairsPerPost > 0 {
		maxRep := cfg.AiConfig.MaxPanelRepairsPerPost
		if maxRep > 2 {
			maxRep = 2
		}
		out.MaxPanelRepairsPerPost = maxRep
	}
	return out
}

type jdStageRouteBinding struct {
	Stage        string `json:"stage"`
	StageLabel   string `json:"stageLabel"`
	ModelID      string `json:"modelId"`
	GroupFamily  string `json:"groupFamily"`
	BoundSiteID  int64  `json:"boundSiteId,omitempty"`
	Ready        bool   `json:"ready"`
	SiteID       int64  `json:"siteId,omitempty"`
	SiteName     string `json:"siteName,omitempty"`
	GroupName    string `json:"groupName,omitempty"`
	ScopeType    string `json:"scopeType,omitempty"`
	APIKeyMasked string `json:"apiKeyMasked,omitempty"`
}

func (s *Server) handleGetJdGraphicAiStatus(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	pk := strings.TrimSpace(r.URL.Query().Get("projectKey"))
	if pk != "jd_video" {
		pk = "jd_graphic"
	}
	resolved := s.resolveJdProjectAiConfig(pk)
	sites, _ := s.store.ListAiProviderSites(true)
	catalog, _ := s.store.ListAiModels()
	rctx := aigateway.RouteMatchContext{
		ProjectKey:         pk,
		TokenIsolationMode: resolved.TokenIsolationMode,
	}

	resolveStageRoute := func(stage, stageLabel, modelID string, stageSiteID int64) jdStageRouteBinding {
		binding := jdStageRouteBinding{
			Stage:       stage,
			StageLabel:  stageLabel,
			ModelID:     strings.TrimSpace(modelID),
			GroupFamily: aigateway.InferModelGroupFamily(modelID),
			BoundSiteID: stageSiteID,
		}
		if binding.ModelID == "" {
			return binding
		}
		canonical, meta := aigateway.CanonicalizeModelInput(binding.ModelID, catalog)
		var aliases []string
		var prefs []int64
		if meta != nil {
			aliases = meta.Aliases
			prefs = meta.PreferredSiteIDs
		}
		matched := aigateway.MatchSitesForModelWithContext(sites, canonical, aliases, stageSiteID, prefs, rctx)
		if len(matched) > 0 {
			top := matched[0]
			binding.Ready = true
			binding.SiteID = top.ID
			binding.SiteName = top.Name
			binding.GroupName = top.GroupName
			binding.ScopeType = top.ScopeType
			binding.APIKeyMasked = top.APIKeyMasked
		}
		return binding
	}

	filterBinding := resolveStageRoute("imageFilter", "智能筛图", resolved.ImageFilterModel, resolved.ImageFilterSiteID)
	multiviewBinding := resolveStageRoute("multiview", "16:9 多视图", resolved.MultiviewModel, resolved.MultiviewSiteID)
	promptBinding := resolveStageRoute("promptGen", "提示词编排", resolved.PromptGenModel, resolved.PromptGenSiteID)
	imageBinding := resolveStageRoute("image", "成图/首帧生图", resolved.ImageModel, resolved.ImageSiteID)
	copyBinding := resolveStageRoute("copywriting", "文案与质检", resolved.CopywritingModel, resolved.CopywritingSiteID)

	routeBindings := []jdStageRouteBinding{
		filterBinding,
		multiviewBinding,
		promptBinding,
		imageBinding,
		copyBinding,
	}
	var videoBinding *jdStageRouteBinding
	if pk == "jd_video" {
		vb := resolveStageRoute("video", "视频生成", resolved.VideoModel, resolved.VideoSiteID)
		videoBinding = &vb
		routeBindings = append(routeBindings, vb)
	}

	// 检测多个不同上游分组族的模型是否共用同一把非自建站点令牌，给出混用提醒
	siteFamilyBuckets := make(map[int64]map[string][]string)
	siteNamesByID := make(map[int64]string)
	siteProtoByID := make(map[int64]string)
	for _, st := range sites {
		siteNamesByID[st.ID] = st.Name
		siteProtoByID[st.ID] = aigateway.ResolveProtocol(st)
	}
	for _, rb := range routeBindings {
		if !rb.Ready || rb.SiteID <= 0 || siteProtoByID[rb.SiteID] == "minimax_h3" {
			continue
		}
		if siteFamilyBuckets[rb.SiteID] == nil {
			siteFamilyBuckets[rb.SiteID] = make(map[string][]string)
		}
		siteFamilyBuckets[rb.SiteID][rb.GroupFamily] = append(siteFamilyBuckets[rb.SiteID][rb.GroupFamily], rb.StageLabel+"("+rb.ModelID+")")
	}
	var groupMixWarnings []string
	for sid, famMap := range siteFamilyBuckets {
		if len(famMap) <= 1 {
			continue
		}
		parts := make([]string, 0, len(famMap))
		for fam, stages := range famMap {
			parts = append(parts, fmt.Sprintf("%s组[%s]", strings.ToUpper(fam), strings.Join(stages, "、")))
		}
		sort.Strings(parts)
		groupMixWarnings = append(groupMixWarnings, fmt.Sprintf("渠道「%s」当前同时承接了不同模型分组：%s。建议按上游置顶分组拆分独立令牌，防止随机串组。", siteNamesByID[sid], strings.Join(parts, " + ")))
	}
	sort.Strings(groupMixWarnings)

	allSkills, _ := s.store.ListCenterSkills()
	jdSkills := make([]map[string]any, 0)
	for _, sk := range allSkills {
		if !sk.Enabled || !canViewScopedItem(claims, sk.ScopeType, sk.ProjectKeys) {
			continue
		}
		if !skillMatchesProjectContext(sk, pk) {
			continue
		}
		jdSkills = append(jdSkills, map[string]any{
			"id":          sk.ID,
			"skillCode":   sk.SkillCode,
			"name":        sk.Name,
			"description": sk.Description,
			"scopeType":   sk.ScopeType,
			"bizScope":    sk.BizScope,
		})
	}

	engineMode := "builtin_sop_planner"
	engineLabel := "内置京东 SOP 预研引擎（后续上传清洗后正式生成 Skill 可一键接管）"
	if len(jdSkills) > 0 {
		engineMode = "skill_ready"
		engineLabel = fmt.Sprintf("已挂载 %d 个京东图文 Skill，可切换指定 Skill 驱动生成", len(jdSkills))
	}

	resp := map[string]any{
		"projectKey":         pk,
		"tokenIsolationMode": resolved.TokenIsolationMode,
		"aiEnabled":          resolved.AiEnabled,
		"chatModel":          resolved.CopywritingModel,
		"chatReady":          copyBinding.Ready,
		"imageFilterModel":   resolved.ImageFilterModel,
		"imageFilterReady":   filterBinding.Ready,
		"copywritingModel":   resolved.CopywritingModel,
		"copywritingReady":   copyBinding.Ready,
		"promptGenModel":     resolved.PromptGenModel,
		"promptGenReady":     promptBinding.Ready,
		"multiviewModel":     resolved.MultiviewModel,
		"multiviewReady":     multiviewBinding.Ready,
		"imageModel":         resolved.ImageModel,
		"imageReady":         imageBinding.Ready,
		"imageRatio":         resolved.ImageRatio,
		"imageResolution":    resolved.ImageResolution,
		"imageQuality":         resolved.ImageQuality,
		"imageCustomSize":      resolved.ImageCustomSize,
		"graphicPipelineMode":  resolved.GraphicPipelineMode,
		"costRoutingMode":      resolved.CostRoutingMode,
		"candidateImageModels": resolved.CandidateImageModels,
		"enableSensorSoften":      resolved.EnableSensorSoften,
		"enableClientQa":          resolved.EnableClientQA,
		"qaRetryLimit":            resolved.QARetryLimit,
		"enableSinglePanelRepair": resolved.EnableSinglePanelRepair,
		"maxPanelRepairsPerPost":  resolved.MaxPanelRepairsPerPost,
		"routeBindings":        routeBindings,
		"groupMixWarnings":   groupMixWarnings,
		"engineMode":         engineMode,
		"engineLabel":        engineLabel,
		"skills":             jdSkills,
	}
	if bestOpt, allOpts, ok := aigateway.SelectCostAwareImageRoute(sites, catalog, resolved.CandidateImageModels, rctx); ok {
		resp["activeCostRoute"] = bestOpt
		resp["costRouteOptions"] = allOpts
	}
	if videoBinding != nil {
		resp["videoModel"] = resolved.VideoModel
		resp["videoReady"] = videoBinding.Ready
	}
	writeOK(w, resp)
}

func (s *Server) resolveJdGraphicAssistSkill(skillID int64, defaultSkillCode, fallbackBody string) (string, *model.CenterSkill, error) {
	if s == nil || s.store == nil {
		return strings.TrimSpace(fallbackBody), nil, nil
	}
	if skillID > 0 {
		sk, err := s.store.GetCenterSkill(skillID)
		if err != nil || sk == nil {
			return "", nil, fmt.Errorf("指定的 Skill(id=%d) 不存在", skillID)
		}
		if strings.TrimSpace(sk.SkillCode) != "" {
			return s.resolveProjectSkillPrompt("jd_graphic", sk.SkillCode, []string{"jd_graphic"}, fallbackBody)
		}
		if !skillMatchesProjectContext(*sk, "jd_graphic") {
			return "", nil, fmt.Errorf("当前项目（jd_graphic）无权调用专属 Skill「%s」", sk.Name)
		}
		if !sk.Enabled {
			return "", nil, fmt.Errorf("Skill「%s」当前已停用，请先在「Skill总控」中启用", sk.Name)
		}
		body := strings.TrimSpace(sk.PromptContent)
		if strings.HasPrefix(body, "---") {
			body = strings.TrimSpace(parseSkillMarkdown(body).Body)
		}
		return body, sk, nil
	}
	return s.resolveProjectSkillPrompt("jd_graphic", defaultSkillCode, []string{"jd_graphic"}, fallbackBody)
}

func (s *Server) resolveJdGraphicSkillPrompt(skillID int64) string {
	prompt, _, err := s.resolveJdGraphicAssistSkill(skillID, SkillCodeJdSeedCopywriting, jdSeedCopywritingFallbackMarkdown)
	if err != nil {
		return ""
	}
	return prompt
}

// resolveJdDraftImages 归一化并限制传给多模态对话的组图列表（支持 dataURL / http(s) / 站内 /api/jd/files/ 与 /api/jd/graphic/sku-files/ 路径），
// 对站内私有路径严格执行当前用户业务线与供应商机构 OrgID 归属校验。
func (s *Server) resolveJdDraftImages(rawImages []string, claims *auth.Claims, orgID int64, isSupplier bool) []string {
	out := make([]string, 0, 6)
	jdRoot := filepath.Clean(filepath.Join(s.store.DataDir(), "jd"))
	for _, raw := range rawImages {
		if len(out) >= 6 {
			break
		}
		img := strings.TrimSpace(raw)
		if img == "" {
			continue
		}
		if strings.HasPrefix(img, "data:image/") || strings.HasPrefix(img, "http://") || strings.HasPrefix(img, "https://") {
			out = append(out, img)
			continue
		}
		if strings.HasPrefix(img, "/api/jd/graphic/sku-files/") {
			rel := strings.TrimPrefix(img, "/api/jd/graphic/sku-files/")
			if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
				rel = rel[:qIdx]
			}
			idStr, _, hasFile := strings.Cut(strings.TrimPrefix(rel, "/"), "/")
			skuPoolID, pErr := strconv.ParseInt(idStr, 10, 64)
			if !hasFile || pErr != nil || skuPoolID <= 0 || claims == nil {
				continue
			}
			skuItem, gErr := s.store.GetJdSkuPoolItem(skuPoolID)
			if gErr != nil || skuItem == nil || store.NormalizeJdSkuBizType(skuItem.BizType) != "graphic" {
				continue
			}
			if claims.Role != "admin" && (!claims.HasProject("jd_graphic") || (isSupplier && skuItem.OrgID != orgID)) {
				continue
			}
			skuPoolRoot := filepath.Clean(filepath.Join(s.store.DataDir(), "jd_sku_pool"))
			full := filepath.Clean(filepath.Join(skuPoolRoot, filepath.FromSlash(rel)))
			if strings.HasPrefix(full, skuPoolRoot+string(filepath.Separator)) {
				data, err := os.ReadFile(full)
				if err != nil && strings.HasSuffix(strings.ToLower(full), ".png") {
					data, err = os.ReadFile(full[:len(full)-4] + ".jpg")
				}
				if err == nil && len(data) > 0 && len(data) <= 8<<20 {
					mimeType := http.DetectContentType(data)
					if strings.HasPrefix(mimeType, "image/") {
						out = append(out, "data:"+mimeType+";base64,"+base64.StdEncoding.EncodeToString(data))
					}
				}
			}
			continue
		}
		if strings.HasPrefix(img, "/api/jd/files/") {
			rel := strings.TrimPrefix(img, "/api/jd/files/")
			if qIdx := strings.IndexByte(rel, '?'); qIdx >= 0 {
				rel = rel[:qIdx]
			}
			idStr, _, hasFile := strings.Cut(strings.TrimPrefix(rel, "/"), "/")
			contentID, pErr := strconv.ParseInt(idStr, 10, 64)
			if !hasFile || pErr != nil || contentID <= 0 || claims == nil {
				continue
			}
			content, gErr := s.store.GetJdContent(contentID)
			if gErr != nil || content == nil {
				continue
			}
			expectedBizLine, ok := jdBizLineForType(content.BizType)
			if !ok || (claims.Role != "admin" && (!claims.HasProject(expectedBizLine) || (isSupplier && content.OrgID != orgID))) {
				continue
			}
			full := filepath.Clean(filepath.Join(jdRoot, filepath.FromSlash(rel)))
			if strings.HasPrefix(full, jdRoot+string(filepath.Separator)) {
				if data, err := os.ReadFile(full); err == nil && len(data) > 0 && len(data) <= 8<<20 {
					mimeType := http.DetectContentType(data)
					if strings.HasPrefix(mimeType, "image/") {
						out = append(out, "data:"+mimeType+";base64,"+base64.StdEncoding.EncodeToString(data))
					}
				}
			}
		}
	}
	return out
}

func buildJdSkuFactAnchorText(sku *model.JdSkuPoolItem) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("SKU编号：%s\n", sku.SkuID))
	sb.WriteString(fmt.Sprintf("三级分类：%s / %s / %s\n", sku.CatL1, sku.CatL2, sku.CatL3))
	sb.WriteString(fmt.Sprintf("分配表名称：%s\n", sku.SkuName))
	if sku.CollectedTitle != "" {
		sb.WriteString(fmt.Sprintf("商详采集标题：%s\n", sku.CollectedTitle))
	}
	if sku.Brand != "" {
		sb.WriteString(fmt.Sprintf("品牌：%s\n", sku.Brand))
	}
	if sku.ShopName != "" {
		sb.WriteString(fmt.Sprintf("店铺：%s\n", sku.ShopName))
	}
	if sku.Price > 0 {
		sb.WriteString(fmt.Sprintf("当前参考价：¥%.2f\n", sku.Price))
	}
	if len(sku.Props) > 0 {
		sb.WriteString("已采集规格参数锚点（必须 100% 核对一致，严禁编造或修改数值）：\n")
		keys := make([]string, 0, len(sku.Props))
		for k := range sku.Props {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i >= 24 {
				break
			}
			sb.WriteString(fmt.Sprintf("- %s：%s\n", k, sku.Props[k]))
		}
	}
	if sku.ForbiddenRisk != "" {
		sb.WriteString("风险警示：" + sku.ForbiddenRisk + "\n")
	}
	return sb.String()
}

func isGenericWhiteLabelBrand(brand string) bool {
	b := strings.ToLower(strings.TrimSpace(brand))
	switch b {
	case "", "无品牌", "无", "白牌", "其他", "其他品牌", "其它", "其它品牌", "other", "none", "null", "n/a", "暂无":
		return true
	default:
		return false
	}
}

// buildJdSkuVisualFactAnchorText 构造专供 16:9 视觉盘点使用的商品外观事实锚点（过滤价格/毛重/店铺噪音，并防止「品牌：无品牌」台账误导视觉模型抹除实物固有刺绣/印花标）。
func buildJdSkuVisualFactAnchorText(sku *model.JdSkuPoolItem) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("三级分类：%s / %s / %s\n", sku.CatL1, sku.CatL2, sku.CatL3))
	sb.WriteString(fmt.Sprintf("商品名称：%s\n", sku.SkuName))
	if sku.CollectedTitle != "" && sku.CollectedTitle != sku.SkuName {
		sb.WriteString(fmt.Sprintf("商详采集标题：%s\n", sku.CollectedTitle))
	}

	brandVal := strings.TrimSpace(sku.Brand)
	if brandVal == "" && len(sku.Props) > 0 {
		brandVal = strings.TrimSpace(sku.Props["品牌"])
	}
	if isGenericWhiteLabelBrand(brandVal) {
		sb.WriteString("品牌台账说明：电商类目登记为「无品牌/白牌」，但商品实物表面（如左胸、袖臂、领标、鞋舌、包面、机身）常带有工厂装饰刺绣、图形徽标或字母印花，请严格以参考图肉眼实拍为准，如实保留商品本体固有标识，切勿因“无品牌”台账而忽略或抹除实物胸标/图案！\n")
	} else {
		sb.WriteString(fmt.Sprintf("品牌：%s（请核对并保留商品表面的品牌 Logo / 字母标识）\n", brandVal))
	}

	if len(sku.Props) > 0 {
		ignoredKeys := map[string]bool{
			"品牌": true, "商品分类": true, "商品毛重": true, "毛重": true, "货号": true,
			"产地": true, "上市时间": true, "商品编号": true, "店铺": true, "价格": true,
		}
		keys := make([]string, 0, len(sku.Props))
		for k := range sku.Props {
			if ignoredKeys[strings.TrimSpace(k)] {
				continue
			}
			keys = append(keys, k)
		}
		if len(keys) > 0 {
			sort.Strings(keys)
			sb.WriteString("外观参考规格：\n")
			for i, k := range keys {
				if i >= 16 {
					break
				}
				sb.WriteString(fmt.Sprintf("- %s：%s\n", k, sku.Props[k]))
			}
		}
	}
	return sb.String()
}

// sanitizeJSONStringControlChars 清洗流式模型在 JSON 字符串内部意外插入的裸换行符（保留合法转义 \n 与字符串外排版换行）。
func sanitizeJSONStringControlChars(raw string) string {
	var sb strings.Builder
	sb.Grow(len(raw))
	inString := false
	escaped := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if !inString {
			if ch == '"' {
				inString = true
			}
			sb.WriteByte(ch)
			continue
		}
		if escaped {
			escaped = false
			sb.WriteByte(ch)
			continue
		}
		if ch == '\\' {
			escaped = true
			sb.WriteByte(ch)
			continue
		}
		if ch == '"' {
			inString = false
			sb.WriteByte(ch)
			continue
		}
		if ch == '\r' || ch == '\n' {
			continue
		}
		if ch < 0x20 {
			sb.WriteByte(' ')
			continue
		}
		sb.WriteByte(ch)
	}
	return sb.String()
}

func extractJSONBlock(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "```json"); idx >= 0 {
		rest := s[idx+7:]
		if end := strings.Index(rest, "```"); end >= 0 {
			s = strings.TrimSpace(rest[:end])
		}
	} else if idx := strings.Index(s, "```"); idx >= 0 {
		rest := s[idx+3:]
		if end := strings.Index(rest, "```"); end >= 0 {
			s = strings.TrimSpace(rest[:end])
		}
	}
	if start := strings.IndexByte(s, '{'); start >= 0 {
		if end := strings.LastIndexByte(s, '}'); end > start {
			s = s[start : end+1]
		}
	}
	return sanitizeJSONStringControlChars(s)
}

func (s *Server) handlePlanJdSkuDirections(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParsePositiveInt64(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "无效的 SKU ID")
		return
	}
	var req struct {
		SkillID        int64  `json:"skillId"`
		Model          string `json:"model"`
		CustomGuidance string `json:"customGuidance"`
	}
	_ = decodeJSON(r, &req)

	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	sku, err := s.store.GetJdSkuPoolItem(id)
	if err != nil || sku == nil {
		writeErr(w, http.StatusNotFound, "SKU 记录不存在")
		return
	}
	if store.NormalizeJdSkuBizType(sku.BizType) != "graphic" {
		writeErr(w, http.StatusForbidden, "无权跨业务板块操作非京东图文 SKU")
		return
	}
	if isSupplier && sku.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的 SKU")
		return
	}

	if sku != nil {
		if store.IsJdSkuImageFilterSalvage(*sku) {
			writeErr(w, http.StatusBadRequest, "该商品尚未匹配到当前 SKU 图片，请先在「人工回捞池」挑图确认后再策划")
			return
		}
		if store.IsJdSkuMultiviewFailedSalvage(*sku) {
			writeErr(w, http.StatusBadRequest, "该商品多视图生成失败，请先在「人工回捞池」采用候选多视图或重新生成后再策划")
			return
		}
	}
	resolved := s.resolveJdGraphicAiConfig()
	if resolved.HasRecord && !resolved.AiEnabled {
		writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
		return
	}
	modelID := resolved.CopywritingModel

	targetCount := store.ClampJdMaxCount(sku.MaxCount)
	skillPrompt, copySk, skErr := s.resolveJdGraphicAssistSkill(req.SkillID, SkillCodeJdSeedCopywriting, jdSeedCopywritingFallbackMarkdown)
	if isSkillDisabledOrForbiddenErr(skErr) {
		writeErr(w, http.StatusForbidden, skErr.Error())
		return
	}

	planTpl := s.loadJdSkillResourceText(copySk, SkillCodeJdSeedCopywriting, "resources/assist_plan_directions_sys.md")
	sysPrompt := strings.TrimSpace(strings.TrimSpace(planTpl) + "\n\n" + strings.TrimSpace(skillPrompt))

	userPrompt := fmt.Sprintf("请为以下京东 SKU 策划 %d 条差异化种草图文方向（slotIndex 从 1 到 %d）：\n\n%s", targetCount, targetCount, buildJdSkuFactAnchorText(sku))
	if strings.TrimSpace(req.CustomGuidance) != "" {
		userPrompt += "\n运营补充策划要求：" + strings.TrimSpace(req.CustomGuidance)
	}

	var ownerSubject string
	if uid > 0 {
		ownerSubject = fmt.Sprintf("user:%d", uid)
	}
	qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, modelID, resolved.CopywritingSiteID, nil, "")
	if qCode != 0 {
		writeErr(w, qCode, qMsg)
		return
	}
	defer releaseQuota()

	chatReq := aigateway.ChatInvokeRequest{
		Model:        modelID,
		SystemPrompt: sysPrompt,
		Prompt:       userPrompt,
		SiteID:       resolved.CopywritingSiteID,
		ScopeType:    "project",
		ProjectKey:   "jd_graphic",
		CreatedBy:    actorName,
		OwnerSubject: ownerSubject,
		ClientIP:     extractClientIP(r),
	}
	if forcedSiteID > 0 {
		chatReq.SiteID = forcedSiteID
		chatReq.StrictSelfHost = true
		chatReq.ExcludeSiteIDs = s.nonSelfHostSiteIDs()
	}
	res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, chatReq)
	if err != nil {
		writeErr(w, aiInvokeErrorStatus(err), err.Error())
		return
	}

	jsonStr := extractJSONBlock(res.Content)
	if start := strings.Index(jsonStr, "["); start >= 0 {
		if end := strings.LastIndex(jsonStr, "]"); end > start {
			jsonStr = jsonStr[start : end+1]
		}
	}
	var dirs []model.JdDirectionSlot
	if uErr := json.Unmarshal([]byte(jsonStr), &dirs); uErr != nil || len(dirs) == 0 {
		writeErr(w, http.StatusBadGateway, "AI 返回的方向规划格式未能解析，请重试")
		return
	}
	if len(dirs) > targetCount {
		dirs = dirs[:targetCount]
	}
	for i := range dirs {
		dirs[i].SlotIndex = i + 1
	}
	if err := s.store.UpdateJdSkuDirections(sku.ID, dirs); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存 AI 方向规划失败")
		return
	}
	s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "AI选题策划", sku.SkuName, fmt.Sprintf("SKU=%s 规划=%d条 模型=%s", sku.SkuID, len(dirs), res.Model))
	updated, _ := s.store.GetJdSkuPoolItem(sku.ID)
	writeOK(w, map[string]any{
		"sku":        updated,
		"directions": dirs,
		"model":      res.Model,
		"durationMs": res.DurationMs,
	})
}

func (s *Server) handleJdGraphicAiAssist(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode          string   `json:"mode"` // draft_copy | sample_image | audit_review
		SkuPoolID     int64    `json:"skuPoolId"`
		SkuID         string   `json:"skuId"`
		ProductName   string   `json:"productName"`
		SpecText      string   `json:"specText"`
		Category      string   `json:"category"`
		Images        []string `json:"images"`
		SlotIndex     int      `json:"slotIndex"`
		DirectionTag  string   `json:"directionTag"`
		ScenePlan     string   `json:"scenePlan"`
		Title         string   `json:"title"`
		BodyText      string   `json:"bodyText"`
		MediaCount    int      `json:"mediaCount"`
		SkillID       int64    `json:"skillId"`
		Model         string   `json:"model"`
		ImagePrompt   string   `json:"imagePrompt"`
		CustomRequest string   `json:"customRequest"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数解析失败")
		return
	}

	uid, orgID, orgName, actorName, isSupplier := s.actorOrgScope(r)
	var ownerSubject string
	if uid > 0 {
		ownerSubject = fmt.Sprintf("user:%d", uid)
	}
	resolved := s.resolveJdGraphicAiConfig()
	if resolved.HasRecord && !resolved.AiEnabled {
		writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
		return
	}

	var sku *model.JdSkuPoolItem
	if req.SkuPoolID > 0 {
		sku, _ = s.store.GetJdSkuPoolItem(req.SkuPoolID)
	} else if strings.TrimSpace(req.SkuID) != "" {
		sku, _ = s.store.GetJdSkuPoolBySkuID(orgID, req.SkuID)
	}

	anchorText := "（未入池商品，请结合传入标题与规格人工复核）"
	if sku != nil {
		if store.NormalizeJdSkuBizType(sku.BizType) != "graphic" {
			writeErr(w, http.StatusForbidden, "无权跨业务板块操作非京东图文 SKU")
			return
		}
		if isSupplier && sku.OrgID != orgID {
			writeErr(w, http.StatusForbidden, "无权操作其他机构的 SKU")
			return
		}
		if store.IsJdSkuImageFilterSalvage(*sku) {
			writeErr(w, http.StatusBadRequest, "该商品尚未匹配到当前 SKU 图片，请先在「人工回捞池」挑图确认后再生成")
			return
		}
		if store.IsJdSkuMultiviewFailedSalvage(*sku) {
			writeErr(w, http.StatusBadRequest, "该商品多视图生成失败，请先在「人工回捞池」采用候选多视图或重新生成后再生成")
			return
		}
		anchorText = buildJdSkuFactAnchorText(sku)
		if strings.TrimSpace(req.SpecText) != "" {
			anchorText += "\n补充参数说明：\n" + strings.TrimSpace(req.SpecText)
		}
	} else if strings.TrimSpace(req.ProductName) != "" || strings.TrimSpace(req.SpecText) != "" {
		var sb strings.Builder
		if strings.TrimSpace(req.ProductName) != "" {
			sb.WriteString("商品名称：" + strings.TrimSpace(req.ProductName) + "\n")
		}
		if strings.TrimSpace(req.Category) != "" {
			sb.WriteString("商品类目：" + strings.TrimSpace(req.Category) + "\n")
		}
		if strings.TrimSpace(req.SpecText) != "" {
			sb.WriteString("规格参数：\n" + strings.TrimSpace(req.SpecText) + "\n")
		}
		anchorText = sb.String()
	}
	copySkillPrompt, copySk, copySkErr := s.resolveJdGraphicAssistSkill(req.SkillID, SkillCodeJdSeedCopywriting, jdSeedCopywritingFallbackMarkdown)
	orchSkillPrompt, orchSk, orchSkErr := s.resolveJdGraphicAssistSkill(0, SkillCodeJdGraphicPromptOrchestrator, jdGraphicPromptOrchestratorFallbackMarkdown)
	normalizeAssistCopyMap := func(m map[string]any) {
		if m == nil {
			return
		}
		if t, ok := m["title"].(string); ok && strings.TrimSpace(t) != "" {
			m["title"] = normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(t), true)
		}
		if b, ok := m["bodyText"].(string); ok && strings.TrimSpace(b) != "" {
			m["bodyText"] = normalizeJdSeedBodyParagraphs(jdCopyBannedTextReplacer.Replace(b))
		}
	}
	rawDraftImages := req.Images
	if len(rawDraftImages) == 0 && sku != nil {
		rawDraftImages = store.EffectiveJdSkuImages(sku)
	}
	resolvedImages := s.resolveJdDraftImages(rawDraftImages, getClaims(r), orgID, isSupplier)

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "draft_copy":
		if isSkillDisabledOrForbiddenErr(copySkErr) {
			writeErr(w, http.StatusForbidden, copySkErr.Error())
			return
		}
		copyModel := resolved.CopywritingModel
		promptModel := resolved.PromptGenModel
		rules, _ := s.store.GetBizRuleConfig("jd_graphic")
		minTitle, maxTitle := rules.MinTitleWords, rules.MaxTitleWords
		if minTitle <= 0 {
			minTitle = 12
		}
		if maxTitle <= 0 {
			maxTitle = 20
		}
		minBody, maxBody := rules.MinBodyWords, rules.MaxBodyWords
		if minBody <= 0 {
			minBody = 80
		}
		if maxBody <= 0 {
			maxBody = 250
		}

		userPrompt := fmt.Sprintf("槽位：#%d｜创作方向：%s\n场景提示：%s\n%s\n\n商品事实锚点：\n%s",
			req.SlotIndex, req.DirectionTag, req.ScenePlan, buildJdCurrentSeasonContext(time.Now()), anchorText)
		if len(resolvedImages) > 0 {
			userPrompt += fmt.Sprintf("\n\n已附带生成后的实拍/种草组图（共 %d 张），请逐张观察画面中的商品颜色、款式、套装件数、人物穿搭场景及步骤顺序，确保生成的标题、三段式正文与图片内容 100%% 一致，严禁编造图中不存在的细节或抄错参数。", len(resolvedImages))
		}
		if strings.TrimSpace(req.CustomRequest) != "" {
			userPrompt += "\n额外要求：" + strings.TrimSpace(req.CustomRequest)
		}

		buildPromptSys := func() string {
			promptTpl := s.loadJdSkillResourceText(orchSk, SkillCodeJdGraphicPromptOrchestrator, "resources/assist_visual_prompts_sys.md")
			return strings.TrimSpace(strings.TrimSpace(promptTpl) + "\n\n" + strings.TrimSpace(orchSkillPrompt))
		}
		limitReplacer := strings.NewReplacer(
			"{{min_title}}", strconv.Itoa(minTitle),
			"{{max_title}}", strconv.Itoa(maxTitle),
			"{{min_body}}", strconv.Itoa(minBody),
			"{{max_body}}", strconv.Itoa(maxBody),
		)

		// 若「标题文案模型」与「提示词生成模型」一致，合并为单次请求以节省额度
		if strings.EqualFold(copyModel, promptModel) {
			qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, copyModel, resolved.CopywritingSiteID, nil, "")
			if qCode != 0 {
				writeErr(w, qCode, qMsg)
				return
			}
			defer releaseQuota()

			mergedTpl := limitReplacer.Replace(s.loadJdSkillResourceText(copySk, SkillCodeJdSeedCopywriting, "resources/assist_draft_merged_sys.md"))
			sysPrompt := strings.TrimSpace(strings.TrimSpace(mergedTpl) + "\n\n" + strings.TrimSpace(copySkillPrompt))

			chatReq := aigateway.ChatInvokeRequest{
				Model:        copyModel,
				SystemPrompt: sysPrompt,
				Prompt:       userPrompt,
				Images:       resolvedImages,
				SiteID:       resolved.CopywritingSiteID,
				ScopeType:    "project",
				ProjectKey:   "jd_graphic",
				CreatedBy:    actorName,
				OwnerSubject: ownerSubject,
				ClientIP:     extractClientIP(r),
			}
			if forcedSiteID > 0 {
				chatReq.SiteID = forcedSiteID
				chatReq.StrictSelfHost = true
				chatReq.ExcludeSiteIDs = s.nonSelfHostSiteIDs()
			}
			res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, chatReq)
			if err != nil {
				writeErr(w, aiInvokeErrorStatus(err), err.Error())
				return
			}
			jsonStr := extractJSONBlock(res.Content)
			if start := strings.Index(jsonStr, "{"); start >= 0 {
				if end := strings.LastIndex(jsonStr, "}"); end > start {
					jsonStr = jsonStr[start : end+1]
				}
			}
			var parsed map[string]any
			if uErr := json.Unmarshal([]byte(jsonStr), &parsed); uErr != nil {
				writeOK(w, map[string]any{
					"rawContent":       res.Content,
					"model":            res.Model,
					"copywritingModel": res.Model,
					"promptGenModel":   res.Model,
					"durationMs":       res.DurationMs,
				})
				return
			}
			normalizeAssistCopyMap(parsed)
			parsed["model"] = res.Model
			parsed["copywritingModel"] = res.Model
			parsed["promptGenModel"] = res.Model
			parsed["durationMs"] = res.DurationMs
			s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "AI起稿文案", req.DirectionTag, fmt.Sprintf("模型=%s", res.Model))
			writeOK(w, parsed)
			return
		}

		if isSkillDisabledOrForbiddenErr(orchSkErr) {
			writeErr(w, http.StatusForbidden, orchSkErr.Error())
			return
		}
		qCodeCopy, qMsgCopy, forcedCopySiteID, releaseCopyQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, copyModel, resolved.CopywritingSiteID, nil, "")
		if qCodeCopy != 0 {
			writeErr(w, qCodeCopy, qMsgCopy)
			return
		}
		defer releaseCopyQuota()
		qCodePrompt, qMsgPrompt, forcedPromptSiteID, releasePromptQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, promptModel, resolved.PromptGenSiteID, nil, "")
		if qCodePrompt != 0 {
			writeErr(w, qCodePrompt, qMsgPrompt)
			return
		}
		defer releasePromptQuota()

		var nonSelfHostSites []int64
		if forcedCopySiteID > 0 || forcedPromptSiteID > 0 {
			nonSelfHostSites = s.nonSelfHostSiteIDs()
		}
		// 「标题文案模型」与「提示词生成模型」不同时，并发拆分调用并合并响应
		copyTpl := limitReplacer.Replace(s.loadJdSkillResourceText(copySk, SkillCodeJdSeedCopywriting, "resources/assist_draft_copy_sys.md"))
		copySysPrompt := strings.TrimSpace(strings.TrimSpace(copyTpl) + "\n\n" + strings.TrimSpace(copySkillPrompt))
		promptSysPrompt := buildPromptSys()

		startedAt := time.Now()
		var (
			copyRes   *aigateway.ChatInvokeResponse
			copyErr   error
			promptRes *aigateway.ChatInvokeResponse
			promptErr error
			wg        sync.WaitGroup
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			copyReq := aigateway.ChatInvokeRequest{
				Model:        copyModel,
				SystemPrompt: copySysPrompt,
				Prompt:       userPrompt,
				Images:       resolvedImages,
				SiteID:       resolved.CopywritingSiteID,
				ScopeType:    "project",
				ProjectKey:   "jd_graphic",
				CreatedBy:    actorName,
				OwnerSubject: ownerSubject,
				ClientIP:     extractClientIP(r),
			}
			if forcedCopySiteID > 0 {
				copyReq.SiteID = forcedCopySiteID
				copyReq.StrictSelfHost = true
				copyReq.ExcludeSiteIDs = nonSelfHostSites
			}
			copyRes, copyErr = aigateway.InvokeMultimodalChat(r.Context(), s.store, copyReq)
		}()
		go func() {
			defer wg.Done()
			promptReq := aigateway.ChatInvokeRequest{
				Model:        promptModel,
				SystemPrompt: promptSysPrompt,
				Prompt:       userPrompt,
				Images:       resolvedImages,
				SiteID:       resolved.PromptGenSiteID,
				ScopeType:    "project",
				ProjectKey:   "jd_graphic",
				CreatedBy:    actorName,
				OwnerSubject: ownerSubject,
				ClientIP:     extractClientIP(r),
			}
			if forcedPromptSiteID > 0 {
				promptReq.SiteID = forcedPromptSiteID
				promptReq.StrictSelfHost = true
				promptReq.ExcludeSiteIDs = nonSelfHostSites
			}
			promptRes, promptErr = aigateway.InvokeMultimodalChat(r.Context(), s.store, promptReq)
		}()
		wg.Wait()
		elapsedMs := time.Since(startedAt).Milliseconds()

		if copyErr != nil {
			writeErr(w, aiInvokeErrorStatus(copyErr), fmt.Sprintf("标题文案模型（%s）调用失败：%v", copyModel, copyErr))
			return
		}
		if promptErr != nil {
			writeErr(w, aiInvokeErrorStatus(promptErr), fmt.Sprintf("提示词生成模型（%s）调用失败：%v", promptModel, promptErr))
			return
		}

		copyJSONStr := extractJSONBlock(copyRes.Content)
		if start := strings.Index(copyJSONStr, "{"); start >= 0 {
			if end := strings.LastIndex(copyJSONStr, "}"); end > start {
				copyJSONStr = copyJSONStr[start : end+1]
			}
		}
		var parsed map[string]any
		if uErr := json.Unmarshal([]byte(copyJSONStr), &parsed); uErr != nil {
			parsed = map[string]any{
				"rawContent": copyRes.Content,
			}
		} else {
			normalizeAssistCopyMap(parsed)
		}

		promptJSONStr := extractJSONBlock(promptRes.Content)
		if start := strings.Index(promptJSONStr, "{"); start >= 0 {
			if end := strings.LastIndex(promptJSONStr, "}"); end > start {
				promptJSONStr = promptJSONStr[start : end+1]
			}
		}
		var promptParsed struct {
			ImagePrompts []string `json:"imagePrompts"`
		}
		if uErr := json.Unmarshal([]byte(promptJSONStr), &promptParsed); uErr == nil && len(promptParsed.ImagePrompts) > 0 {
			parsed["imagePrompts"] = promptParsed.ImagePrompts
		}

		combinedModel := fmt.Sprintf("%s + %s", copyRes.Model, promptRes.Model)
		parsed["model"] = combinedModel
		parsed["copywritingModel"] = copyRes.Model
		parsed["promptGenModel"] = promptRes.Model
		parsed["durationMs"] = elapsedMs
		s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "AI起稿文案", req.DirectionTag, fmt.Sprintf("文案=%s 提示词=%s", copyRes.Model, promptRes.Model))
		writeOK(w, parsed)

	case "draft_prompts":
		if isSkillDisabledOrForbiddenErr(orchSkErr) {
			writeErr(w, http.StatusForbidden, orchSkErr.Error())
			return
		}
		promptModel := resolved.PromptGenModel
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, promptModel, resolved.PromptGenSiteID, nil, "")
		if qCode != 0 {
			writeErr(w, qCode, qMsg)
			return
		}
		defer releaseQuota()

		promptTpl := s.loadJdSkillResourceText(orchSk, SkillCodeJdGraphicPromptOrchestrator, "resources/assist_visual_prompts_sys.md")
		promptSysPrompt := strings.TrimSpace(strings.TrimSpace(promptTpl) + "\n\n" + strings.TrimSpace(orchSkillPrompt))
		userPrompt := fmt.Sprintf("槽位：#%d｜创作方向：%s\n场景提示：%s\n%s\n\n商品事实锚点：\n%s",
			req.SlotIndex, req.DirectionTag, req.ScenePlan, buildJdCurrentSeasonContext(time.Now()), anchorText)
		if len(resolvedImages) > 0 {
			userPrompt += fmt.Sprintf("\n\n已附带商品实拍/参考图（共 %d 张），请确保提示词严格忠于参考图外观。", len(resolvedImages))
		}
		if strings.TrimSpace(req.CustomRequest) != "" {
			userPrompt += "\n额外要求：" + strings.TrimSpace(req.CustomRequest)
		}
		chatReq := aigateway.ChatInvokeRequest{
			Model:        promptModel,
			SystemPrompt: promptSysPrompt,
			Prompt:       userPrompt,
			Images:       resolvedImages,
			SiteID:       resolved.PromptGenSiteID,
			ScopeType:    "project",
			ProjectKey:   "jd_graphic",
			CreatedBy:    actorName,
			OwnerSubject: ownerSubject,
			ClientIP:     extractClientIP(r),
		}
		if forcedSiteID > 0 {
			chatReq.SiteID = forcedSiteID
			chatReq.StrictSelfHost = true
			chatReq.ExcludeSiteIDs = s.nonSelfHostSiteIDs()
		}
		res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, chatReq)
		if err != nil {
			writeErr(w, aiInvokeErrorStatus(err), err.Error())
			return
		}
		jsonStr := extractJSONBlock(res.Content)
		if start := strings.Index(jsonStr, "{"); start >= 0 {
			if end := strings.LastIndex(jsonStr, "}"); end > start {
				jsonStr = jsonStr[start : end+1]
			}
		}
		var promptParsed struct {
			ImagePrompts []string `json:"imagePrompts"`
		}
		if uErr := json.Unmarshal([]byte(jsonStr), &promptParsed); uErr != nil {
			writeOK(w, map[string]any{
				"rawContent":     res.Content,
				"model":          res.Model,
				"promptGenModel": res.Model,
				"durationMs":     res.DurationMs,
			})
			return
		}
		s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "AI生成生图提示词", req.DirectionTag, fmt.Sprintf("模型=%s", res.Model))
		writeOK(w, map[string]any{
			"imagePrompts":   promptParsed.ImagePrompts,
			"model":          res.Model,
			"promptGenModel": res.Model,
			"durationMs":     res.DurationMs,
		})

	case "sample_image":
		if isSkillDisabledOrForbiddenErr(orchSkErr) {
			writeErr(w, http.StatusForbidden, orchSkErr.Error())
			return
		}
		imgModel := resolved.ImageModel
		quotaUserID := uid
		if cu := getCurrentUser(r); cu != nil && cu.ID > 0 {
			quotaUserID = cu.ID
		}
		quotaOpID := ""
		if quotaUserID > 0 {
			quotaOpID = s.nextPendingQuotaOpID(quotaUserID)
		}
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, imgModel, resolved.ImageSiteID, nil, quotaOpID)
		if qCode != 0 {
			writeErr(w, qCode, qMsg)
			return
		}
		handedOffToObserver := false
		defer func() {
			if !handedOffToObserver {
				releaseQuota()
			}
		}()

		imgRatio := resolved.ImageRatio
		imgRes := resolved.ImageResolution
		imgQual := resolved.ImageQuality
		imgCustomSize := resolved.ImageCustomSize
		basePrompt := strings.TrimSpace(req.ImagePrompt)
		if basePrompt == "" {
			name := req.DirectionTag
			if sku != nil {
				name = sku.SkuName + " · " + req.DirectionTag
			}
			basePrompt = fmt.Sprintf("真实生活化电商种草实拍摄影：%s。%s", name, req.ScenePlan)
		}
		sopConstraint := s.loadJdSkillResourceText(orchSk, SkillCodeJdGraphicPromptOrchestrator, "resources/assist_sample_image_guard.txt")
		finalPrompt := strings.TrimSpace(basePrompt + "\n" + sopConstraint)

		imgReq := aigateway.ImageInvokeRequest{
			Model:        imgModel,
			Prompt:       finalPrompt,
			AspectRatio:  imgRatio,
			Resolution:   imgRes,
			Size:         imgCustomSize,
			Quality:      imgQual,
			SiteID:       resolved.ImageSiteID,
			ScopeType:    "project",
			ProjectKey:   "jd_graphic",
			CreatedBy:    actorName,
			OwnerSubject: ownerSubject,
			ClientIP:     extractClientIP(r),
		}
		if forcedSiteID > 0 {
			imgReq.SiteID = forcedSiteID
			imgReq.StrictSelfHost = true
			imgReq.ExcludeSiteIDs = s.nonSelfHostSiteIDs()
		}
		task, err := aigateway.SubmitImageGeneration(r.Context(), s.store, imgReq)
		if err != nil {
			writeErr(w, aiInvokeErrorStatus(err), err.Error())
			return
		}
		// 异步生图（PENDING/RUNNING）将预占释放权移交 InstallAiTaskBillingObserver，待终态 SUCCEEDED/FAILED 时幂等释放。
		if task != nil && quotaUserID > 0 && forcedSiteID == 0 {
			st := strings.ToUpper(strings.TrimSpace(task.Status))
			if (st == "PENDING" || st == "RUNNING") && strings.TrimSpace(task.TaskID) != "" {
				if s.rebindPendingQuotaOp(quotaUserID, quotaOpID, task.TaskID) {
					handedOffToObserver = true
				}
			}
		}
		s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "AI概念打样生图", req.DirectionTag, "TaskID="+task.TaskID)
		writeOK(w, s.signAiTaskForResponse(task))

	case "audit_review":
		if isSkillDisabledOrForbiddenErr(copySkErr) {
			writeErr(w, http.StatusForbidden, copySkErr.Error())
			return
		}
		chatModel := resolved.CopywritingModel
		qCode, qMsg, forcedSiteID, releaseQuota := s.reserveActorAiQuotaForRequest(r.Context(), r, uid, chatModel, resolved.CopywritingSiteID, nil, "")
		if qCode != 0 {
			writeErr(w, qCode, qMsg)
			return
		}
		defer releaseQuota()

		auditTpl := s.loadJdSkillResourceText(copySk, SkillCodeJdSeedCopywriting, "resources/assist_audit_review_sys.md")
		sysPrompt := strings.TrimSpace(strings.TrimSpace(auditTpl) + "\n\n" + strings.TrimSpace(copySkillPrompt))
		userPrompt := fmt.Sprintf("待审标题：%s\n待审正文（%d字）：\n%s\n\n已上传图片数：%d 张\n创作方向：%s\n\n对应商品事实锚点：\n%s",
			req.Title, len([]rune(strings.TrimSpace(req.BodyText))), req.BodyText, req.MediaCount, req.DirectionTag, anchorText)
		if lintScript := s.findJdCopyLintScriptPath(copySk); lintScript != "" && (strings.TrimSpace(req.Title) != "" || strings.TrimSpace(req.BodyText) != "") {
			lintInput := map[string]any{
				"biz_mode":   "graphic",
				"slot_index": req.SlotIndex,
				"category":   req.Category,
				"ref_date":   time.Now().Format("2006-01-02"),
				"title":      strings.TrimSpace(req.Title),
				"body_text":  strings.TrimSpace(req.BodyText),
			}
			if sku != nil {
				if strings.TrimSpace(req.Category) == "" {
					lintInput["category"] = strings.TrimSpace(strings.Trim(strings.Join([]string{sku.CatL1, sku.CatL2, sku.CatL3}, "/"), "/"))
				}
				lintInput["sku_fact_anchor"] = buildJdSkuStructuredAnchor(*sku, buildJdSkuFactAnchorText(sku))
				lintInput["multiview_meta"] = buildJdMultiviewLintMeta(sku.Multiview)
			} else {
				lintInput["sku_fact_anchor"] = map[string]any{
					"sku_name":  req.ProductName,
					"spec_text": req.SpecText,
				}
			}
			if rep, lErr := runJdCopyLintScript(r.Context(), lintScript, lintInput); lErr == nil && rep != nil {
				repBytes, _ := json.Marshal(rep)
				userPrompt += "\n\n【9层文案机检预先报告】\n" + string(repBytes)
			}
		}

		chatReq := aigateway.ChatInvokeRequest{
			Model:        chatModel,
			SystemPrompt: sysPrompt,
			Prompt:       userPrompt,
			SiteID:       resolved.CopywritingSiteID,
			ScopeType:    "project",
			ProjectKey:   "jd_graphic",
			CreatedBy:    actorName,
			OwnerSubject: ownerSubject,
			ClientIP:     extractClientIP(r),
		}
		if forcedSiteID > 0 {
			chatReq.SiteID = forcedSiteID
			chatReq.StrictSelfHost = true
			chatReq.ExcludeSiteIDs = s.nonSelfHostSiteIDs()
		}
		res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, chatReq)
		if err != nil {
			writeErr(w, aiInvokeErrorStatus(err), err.Error())
			return
		}
		writeOK(w, map[string]any{
			"review":     res.Content,
			"model":      res.Model,
			"durationMs": res.DurationMs,
		})

	default:
		writeErr(w, http.StatusBadRequest, "不支持的 AI 辅助模式，请传入 draft_copy / sample_image / audit_review")
	}
}

func (s *Server) handleGetJdGraphicAiTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("taskId")
	task, err := s.store.GetAiTask(taskID)
	if err != nil || task == nil {
		writeErr(w, http.StatusNotFound, "未找到该任务 ID")
		return
	}
	if strings.TrimSpace(task.ProjectKey) != "jd_graphic" {
		writeErr(w, http.StatusForbidden, "无权查询其他业务项目的 AI 任务")
		return
	}
	claims := getClaims(r)
	uid, orgID, _, _, isSupplier := s.actorOrgScope(r)
	if isSupplier && (claims == nil || claims.Role != "admin") {
		allowed := false
		owner := strings.TrimSpace(task.OwnerSubject)
		if uid > 0 && owner == fmt.Sprintf("user:%d", uid) {
			allowed = true
		} else if orgID > 0 && strings.HasPrefix(owner, "user:") {
			if ownerUID, pErr := strconv.ParseInt(strings.TrimPrefix(owner, "user:"), 10, 64); pErr == nil && ownerUID > 0 {
				if ownerUser, uErr := s.store.GetUserByID(ownerUID); uErr == nil && ownerUser != nil && ownerUser.OrgID == orgID {
					allowed = true
				}
			}
		}
		if !allowed {
			writeErr(w, http.StatusForbidden, "无权查询他人或其他机构的 AI 任务")
			return
		}
	}
	if r.URL.Query().Get("refresh") != "0" && (task.Status == "PENDING" || task.Status == "RUNNING") {
		if _, err := aigateway.RefreshAiTask(r.Context(), s.store, task); err != nil {
			writeAiPollError(w, task.TaskID, err)
			return
		}
	}
	writeOK(w, s.signAiTaskForResponse(task))
}

func strconvParsePositiveInt64(raw string) (int64, error) {
	var id int64
	_, err := fmt.Sscanf(strings.TrimSpace(raw), "%d", &id)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid id")
	}
	return id, nil
}
