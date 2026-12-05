package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type resolvedJdGraphicAiConfig struct {
	HasRecord        bool
	AiEnabled        bool
	ImageFilterModel string
	CopywritingModel string
	PromptGenModel   string
	ImageModel       string
	ImageRatio       string
	ImageResolution  string
	ImageQuality     string
	ImageCustomSize  string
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
	out := resolvedJdGraphicAiConfig{
		ImageFilterModel: defaultJdImageFilterModel,
		CopywritingModel: "glm-5.3-flash",
		PromptGenModel:   "gemini-4-argon",
		ImageModel:       "gpt-image-2",
		ImageRatio:       "3:4",
		ImageResolution:  "4K",
		ImageQuality:     "high",
	}
	if cfg == nil {
		return out
	}
	out.HasRecord = true
	out.AiEnabled = cfg.AiEnabled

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
	return out
}

func (s *Server) handleGetJdGraphicAiStatus(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	resolved := s.resolveJdGraphicAiConfig()
	sites, _ := s.store.ListAiProviderSites(true)
	catalog, _ := s.store.ListAiModels()

	isModelReady := func(modelID string) bool {
		if modelID == "" {
			return false
		}
		canonical, meta := aigateway.CanonicalizeModelInput(modelID, catalog)
		var aliases []string
		var prefs []int64
		if meta != nil {
			aliases = meta.Aliases
			prefs = meta.PreferredSiteIDs
		}
		return len(aigateway.MatchSitesForModelWithPrefs(sites, canonical, aliases, 0, prefs)) > 0
	}

	allSkills, _ := s.store.ListCenterSkills()
	jdSkills := make([]map[string]any, 0)
	for _, sk := range allSkills {
		if !sk.Enabled || !canViewScopedItem(claims, sk.ScopeType, sk.ProjectKeys) {
			continue
		}
		if !skillMatchesProjectContext(sk, "jd_graphic") {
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

	copyReady := isModelReady(resolved.CopywritingModel)
	writeOK(w, map[string]any{
		"aiEnabled":        resolved.AiEnabled,
		"chatModel":        resolved.CopywritingModel,
		"chatReady":        copyReady,
		"imageFilterModel": resolved.ImageFilterModel,
		"imageFilterReady": isModelReady(resolved.ImageFilterModel),
		"copywritingModel": resolved.CopywritingModel,
		"copywritingReady": copyReady,
		"promptGenModel":   resolved.PromptGenModel,
		"promptGenReady":   isModelReady(resolved.PromptGenModel),
		"imageModel":       resolved.ImageModel,
		"imageReady":       isModelReady(resolved.ImageModel),
		"imageRatio":       resolved.ImageRatio,
		"imageResolution":  resolved.ImageResolution,
		"imageQuality":     resolved.ImageQuality,
		"imageCustomSize":  resolved.ImageCustomSize,
		"engineMode":       engineMode,
		"engineLabel":      engineLabel,
		"skills":           jdSkills,
	})
}

func (s *Server) resolveJdGraphicSkillPrompt(skillID int64) string {
	all, err := s.store.ListCenterSkills()
	if err != nil {
		return ""
	}
	var chosen *model.CenterSkill
	if skillID > 0 {
		for i := range all {
			if all[i].ID == skillID && all[i].Enabled && skillMatchesProjectContext(all[i], "jd_graphic") {
				chosen = &all[i]
				break
			}
		}
	} else {
		// 未显式指定 Skill 时，优先选用京东图文标题文案专属 Skill，避免混入跨流程筛图技能
		for i := range all {
			if all[i].Enabled && all[i].SkillCode == SkillCodeJdSeedCopywriting && skillMatchesProjectContext(all[i], "jd_graphic") {
				chosen = &all[i]
				break
			}
		}
		if chosen == nil {
			for i := range all {
				if all[i].Enabled &&
					all[i].SkillCode != SkillCodeJdSmartImageFilter &&
					all[i].SkillCode != SkillCodeJdProductMultiview &&
					all[i].SkillCode != SkillCodeJdGraphicPromptOrchestrator &&
					skillMatchesProjectContext(all[i], "jd_graphic") {
					chosen = &all[i]
					break
				}
			}
		}
	}
	if chosen == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("【已启用外部生成 Skill 规范】\n")
	sb.WriteString("Skill名称：" + chosen.Name + "\n")
	if strings.TrimSpace(chosen.Description) != "" {
		sb.WriteString("说明：" + strings.TrimSpace(chosen.Description) + "\n")
	}
	if strings.TrimSpace(chosen.PromptContent) != "" {
		sb.WriteString(strings.TrimSpace(chosen.PromptContent))
	}
	return sb.String()
}

// resolveJdDraftImages 归一化并限制传给多模态对话的组图列表（支持 dataURL / http(s) / 站内 /api/jd/files/ 路径）
func (s *Server) resolveJdDraftImages(rawImages []string) []string {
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
	if isSupplier && sku.OrgID != orgID {
		writeErr(w, http.StatusForbidden, "无权操作其他机构的 SKU")
		return
	}

	if sku != nil && store.IsJdSkuManualSalvage(*sku) {
		writeErr(w, http.StatusBadRequest, "该商品尚未匹配到当前 SKU 图片，请先在「人工回捞池」挑图确认后再策划")
		return
	}
	resolved := s.resolveJdGraphicAiConfig()
	if resolved.HasRecord && !resolved.AiEnabled {
		writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
		return
	}
	modelID := resolved.CopywritingModel

	targetCount := store.ClampJdMaxCount(sku.MaxCount)
	skillPrompt := s.resolveJdGraphicSkillPrompt(req.SkillID)

	sysPrompt := `你是京东种草图文资深内容策划总监，严格遵守《京东商品种草图文项目需求与执行 SOP》：
1. 必须为指定 SKU 规划恰好 N 条「完全不雷同」的创作方向（切入场景、人群痛点、视觉构图必须差异化，严禁同质化降优质率）。
2. 推荐标题必须为 12～20 字，严禁使用空格充当断句；双分句必须用标准中文逗号/感叹号或“｜”；严禁广告法违禁词（救星、根源、消肿、样样行、第一、最、国家级等）和跨词连读敏感词（如“冬日治愈/宝藏独立”）。
3. 视觉方案锁定 1440×1920（3:4 竖图），预留四周 8%～10% 安全边距防止头顶/商品/花字截断；严禁直接盗用或抠改商详图。
4. 3C 数码及带屏设备屏幕禁止出现影视剧画面（只能使用静态艺术/自然壁纸或极简办公界面）；Apple 产品机身禁止遮挡截断与他牌同框对比；复杂小家电提醒实拍防 AI 失真。
5. 严格只输出纯 JSON 数组，不要附加任何解释性文字，数组长度为 N，每项字段：
   {"slotIndex": 1, "directionTag": "4-8字短标签", "titleSuggestion": "12-20字合规标题", "scenePlan": "3:4画面构图、光影与出镜方案", "sellingPoints": "基于事实锚点的具体卖点", "complianceTip": "品类专项避坑提醒"}`

	if skillPrompt != "" {
		sysPrompt += "\n\n" + skillPrompt
	}

	userPrompt := fmt.Sprintf("请为以下京东 SKU 策划 %d 条差异化种草图文方向（slotIndex 从 1 到 %d）：\n\n%s", targetCount, targetCount, buildJdSkuFactAnchorText(sku))
	if strings.TrimSpace(req.CustomGuidance) != "" {
		userPrompt += "\n运营补充策划要求：" + strings.TrimSpace(req.CustomGuidance)
	}

	res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
		Model:        modelID,
		SystemPrompt: sysPrompt,
		Prompt:       userPrompt,
		ScopeType:    "project",
		ProjectKey:   "jd_graphic",
		CreatedBy:    actorName,
		ClientIP:     extractClientIP(r),
	})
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

	uid, orgID, orgName, actorName, _ := s.actorOrgScope(r)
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
		if store.IsJdSkuManualSalvage(*sku) {
			writeErr(w, http.StatusBadRequest, "该商品尚未匹配到当前 SKU 图片，请先在「人工回捞池」挑图确认后再生成")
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
	skillPrompt := s.resolveJdGraphicSkillPrompt(req.SkillID)
	rawDraftImages := req.Images
	if len(rawDraftImages) == 0 && sku != nil {
		rawDraftImages = store.EffectiveJdSkuImages(sku)
	}
	resolvedImages := s.resolveJdDraftImages(rawDraftImages)

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "draft_copy":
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
			promptSys := `你是京东种草图文 3:4 视觉分镜提示词专家，严格遵守《京东商品种草图文项目需求与执行 SOP》：
1. 锁定 1440×1920 竖构图（3:4），主体完整居中，四周预留 8%～10% 安全负空间，绝对禁止人物头顶或商品被边缘裁切；画面内严禁生成任何中文长句花字或扭曲文字。
2. 电子屏幕若出现，仅允许静态自然风景、艺术画廊或极简办公界面，严禁影视剧画面；严禁直接盗用或抠改官方商详图。
3. 商品颜色、款式、套装件数、材质细节必须与事实锚点及参考图 100% 一致，真实生活光影与白平衡，无浓重滤镜偏色。
4. 仅输出纯 JSON 对象，字段：
   {"imagePrompts": ["第1张封面图中文提示词(3:4竖图，预留10%安全负空间，无文字花字)", "第2张细节实拍提示词", "第3张使用场景提示词"]}`
			if skillPrompt != "" {
				promptSys += "\n\n" + skillPrompt
			}
			return promptSys
		}

		// 若「标题文案模型」与「提示词生成模型」一致，合并为单次请求以节省额度
		if strings.EqualFold(copyModel, promptModel) {
			sysPrompt := fmt.Sprintf(`你是京东种草图文高优质率文案主笔，严格遵守《京东商品种草图文项目需求与执行 SOP》：
1. 标题（title）：严格 %d～%d 字（冲优甜区 13～17 字），12～15 字用紧凑单句，16～20 字必须用中文逗号/感叹号或“｜”拆为前后两拍双分句（严禁 ≥16 字零标点硬连，严禁空格断句）；必须带具体颜色/品牌/材质特征，严禁“这件XX防风又轻便”水词；禁用“救星、根源、消肿、样样行、弯道超车、妈生底色”等违禁夸大词。
2. 正文（bodyText）：严格 %d～%d 字（甜区 125～180 字），穿戴/美妆/日常用 2～3 个自然短段落（禁用“· 小标题｜”）；3C/硬核参数装备/菜谱/槽位 5 用“· 记忆锚点｜参数+实测体感”分点。第 2 段聚焦 2～3 个成图可见细节写透，严禁挨个报零件菜名、严禁脑补图中未戴帽或未见魔术贴，时间词严格对齐当前时令（忽略商详“26春季新品”等批次词）。
3. 去 AI 味与干货收尾：严禁“XX最怕…”苦情开头、“都能兼顾/都能用/套上就走/利落又耐看”万能尾巴，结尾给具体尺码正偏或洗护建议后直接收笔；严禁“姐妹们、按头安利、手机钥匙放进去不担心掉、用过都说真香”等套话；所有数值 100%% 对齐事实锚点；避开“冬日治愈/宝藏独立/私服/御用/万能/清仓/小熊/蟹肉棒/悄咪咪”等高危词与外站名。
4. 仅输出纯 JSON 对象，字段：
   {"title": "...", "bodyText": "...", "overlayTags": ["封面短花字1", "卖点短标签2"], "imagePrompts": ["第1张封面图中文提示词(3:4竖图，预留10%%安全负空间，无文字花字)", "第2张细节实拍提示词", "第3张使用场景提示词"], "complianceNote": "核对提示"}`, minTitle, maxTitle, minBody, maxBody)
			if skillPrompt != "" {
				sysPrompt += "\n\n" + skillPrompt
			}

			res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
				Model:        copyModel,
				SystemPrompt: sysPrompt,
				Prompt:       userPrompt,
				Images:       resolvedImages,
				ScopeType:    "project",
				ProjectKey:   "jd_graphic",
				CreatedBy:    actorName,
				ClientIP:     extractClientIP(r),
			})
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
			parsed["model"] = res.Model
			parsed["copywritingModel"] = res.Model
			parsed["promptGenModel"] = res.Model
			parsed["durationMs"] = res.DurationMs
			s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "AI起稿文案", req.DirectionTag, fmt.Sprintf("模型=%s", res.Model))
			writeOK(w, parsed)
			return
		}

		// 「标题文案模型」与「提示词生成模型」不同时，并发拆分调用并合并响应
		copySysPrompt := fmt.Sprintf(`你是京东种草图文高优质率文案主笔，严格遵守《京东商品种草图文项目需求与执行 SOP》：
1. 标题（title）：严格 %d～%d 字（冲优甜区 13～17 字），12～15 字用紧凑单句，16～20 字必须用中文逗号/感叹号或“｜”拆为前后两拍双分句（严禁 ≥16 字零标点硬连，严禁空格断句）；必须带具体颜色/品牌/材质特征，严禁“这件XX防风又轻便”水词；禁用“救星、根源、消肿、样样行、弯道超车、妈生底色”等违禁夸大词。
2. 正文（bodyText）：严格 %d～%d 字（甜区 125～180 字），穿戴/美妆/日常用 2～3 个自然短段落（禁用“· 小标题｜”）；3C/硬核参数装备/菜谱/槽位 5 用“· 记忆锚点｜参数+实测体感”分点。第 2 段聚焦 2～3 个成图可见细节写透，严禁挨个报零件菜名、严禁脑补图中未戴帽或未见魔术贴，时间词严格对齐当前时令（忽略商详“26春季新品”等批次词）。
3. 去 AI 味与干货收尾：严禁“XX最怕…”苦情开头、“都能兼顾/都能用/套上就走/利落又耐看”万能尾巴，结尾给具体尺码正偏或洗护建议后直接收笔；严禁“姐妹们、按头安利、手机钥匙放进去不担心掉、用过都说真香”等套话；所有数值 100%% 对齐事实锚点；避开“冬日治愈/宝藏独立/私服/御用/万能/清仓/小熊/蟹肉棒/悄咪咪”等高危词与外站名。
4. 仅输出纯 JSON 对象（不要生成 imagePrompts），字段：
   {"title": "...", "bodyText": "...", "overlayTags": ["封面短花字1", "卖点短标签2"], "complianceNote": "核对提示"}`, minTitle, maxTitle, minBody, maxBody)
		if skillPrompt != "" {
			copySysPrompt += "\n\n" + skillPrompt
		}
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
			copyRes, copyErr = aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
				Model:        copyModel,
				SystemPrompt: copySysPrompt,
				Prompt:       userPrompt,
				Images:       resolvedImages,
				ScopeType:    "project",
				ProjectKey:   "jd_graphic",
				CreatedBy:    actorName,
				ClientIP:     extractClientIP(r),
			})
		}()
		go func() {
			defer wg.Done()
			promptRes, promptErr = aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
				Model:        promptModel,
				SystemPrompt: promptSysPrompt,
				Prompt:       userPrompt,
				Images:       resolvedImages,
				ScopeType:    "project",
				ProjectKey:   "jd_graphic",
				CreatedBy:    actorName,
				ClientIP:     extractClientIP(r),
			})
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
		promptModel := resolved.PromptGenModel
		promptSysPrompt := `你是京东种草图文 3:4 视觉分镜提示词专家，严格遵守《京东商品种草图文项目需求与执行 SOP》：
1. 锁定 1440×1920 竖构图（3:4），主体完整居中，四周预留 8%～10% 安全负空间，绝对禁止人物头顶或商品被边缘裁切；画面内严禁生成任何中文长句花字或扭曲文字。
2. 电子屏幕若出现，仅允许静态自然风景、艺术画廊或极简办公界面，严禁影视剧画面；严禁直接盗用或抠改官方商详图。
3. 商品颜色、款式、套装件数、材质细节必须与事实锚点及参考图 100% 一致，真实生活光影与白平衡，无浓重滤镜偏色。
4. 仅输出纯 JSON 对象，字段：
   {"imagePrompts": ["第1张封面图中文提示词(3:4竖图，预留10%安全负空间，无文字花字)", "第2张细节实拍提示词", "第3张使用场景提示词"]}`
		if skillPrompt != "" {
			promptSysPrompt += "\n\n" + skillPrompt
		}
		userPrompt := fmt.Sprintf("槽位：#%d｜创作方向：%s\n场景提示：%s\n%s\n\n商品事实锚点：\n%s",
			req.SlotIndex, req.DirectionTag, req.ScenePlan, buildJdCurrentSeasonContext(time.Now()), anchorText)
		if len(resolvedImages) > 0 {
			userPrompt += fmt.Sprintf("\n\n已附带商品实拍/参考图（共 %d 张），请确保提示词严格忠于参考图外观。", len(resolvedImages))
		}
		if strings.TrimSpace(req.CustomRequest) != "" {
			userPrompt += "\n额外要求：" + strings.TrimSpace(req.CustomRequest)
		}
		res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
			Model:        promptModel,
			SystemPrompt: promptSysPrompt,
			Prompt:       userPrompt,
			Images:       resolvedImages,
			ScopeType:    "project",
			ProjectKey:   "jd_graphic",
			CreatedBy:    actorName,
			ClientIP:     extractClientIP(r),
		})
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
		imgModel := resolved.ImageModel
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
		// 强制注入京东图文 SOP 视觉红线约束
		sopConstraint := "【画面合规硬要求】3:4竖构图(1440x1920)，主体完整居中，四周预留8%～10%干净安全负空间，绝对禁止人物头顶或商品被边缘裁切；画面内严禁生成任何中文长句花字或扭曲文字；自然真实生活光影与白平衡，无浓重滤镜偏色；如有真人出镜必须为自然亚洲素颜/淡妆高颜值面孔；若画面出现电脑/平板/显示器/电视屏幕，屏幕仅显示极简静态自然风景或几何艺术壁纸，严禁任何影视剧画面。"
		finalPrompt := basePrompt + "\n" + sopConstraint

		task, err := aigateway.SubmitImageGeneration(r.Context(), s.store, aigateway.ImageInvokeRequest{
			Model:       imgModel,
			Prompt:      finalPrompt,
			AspectRatio: imgRatio,
			Resolution:  imgRes,
			Size:        imgCustomSize,
			Quality:     imgQual,
			ScopeType:   "project",
			ProjectKey:  "jd_graphic",
			CreatedBy:   actorName,
			ClientIP:    extractClientIP(r),
		})
		if err != nil {
			writeErr(w, aiInvokeErrorStatus(err), err.Error())
			return
		}
		s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "AI概念打样生图", req.DirectionTag, "TaskID="+task.TaskID)
		writeOK(w, task)

	case "audit_review":
		chatModel := resolved.CopywritingModel
		sysPrompt := `你是京东种草图文质检专家，请对照《SKU 事实锚点》与京东图文 SOP 进行严格审核，输出简明结构化中文报告：
1. 【建议定档】：优质 / 普通通过 / 低质打回 / 违规驳回（四选一及核心理由）
2. 【参数与事实核对】：逐项比对正文中的型号、尺寸、容量、接口、品牌等数值是否与事实锚点 100% 一致，是否存在虚构参数或照抄商详；
3. 【标题与正文合规】：检查 12～20 字断句、80～250 字三段式、AI 万能套话、广告法违禁词、敏感词与跨词连读；
4. 【视觉与图数核查提醒】：提示审核员重点核查 3:4 竖图、8%~10% 四周零截断、电子屏幕无影视内容、未盗用商详图；
5. 【一键修改建议】：如存在问题，给出可直接替换的合规标题与正文片段。`
		userPrompt := fmt.Sprintf("待审标题：%s\n待审正文（%d字）：\n%s\n\n已上传图片数：%d 张\n创作方向：%s\n\n对应商品事实锚点：\n%s",
			req.Title, len([]rune(strings.TrimSpace(req.BodyText))), req.BodyText, req.MediaCount, req.DirectionTag, anchorText)

		res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
			Model:        chatModel,
			SystemPrompt: sysPrompt,
			Prompt:       userPrompt,
			ScopeType:    "project",
			ProjectKey:   "jd_graphic",
			CreatedBy:    actorName,
			ClientIP:     extractClientIP(r),
		})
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
	if task.ProjectKey != "" && task.ProjectKey != "jd_graphic" {
		writeErr(w, http.StatusForbidden, "无权查询其他业务项目的 AI 任务")
		return
	}
	if r.URL.Query().Get("refresh") != "0" && (task.Status == "PENDING" || task.Status == "RUNNING") {
		if _, err := aigateway.RefreshAiTask(r.Context(), s.store, task); err != nil {
			writeAiPollError(w, task.TaskID, err)
			return
		}
	}
	writeOK(w, task)
}

func strconvParsePositiveInt64(raw string) (int64, error) {
	var id int64
	_, err := fmt.Sscanf(strings.TrimSpace(raw), "%d", &id)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid id")
	}
	return id, nil
}
