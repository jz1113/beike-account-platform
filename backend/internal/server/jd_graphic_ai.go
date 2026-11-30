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

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

func (s *Server) handleGetJdGraphicAiStatus(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	cfg, _ := s.store.GetProjectAiConfig("jd_graphic")
	sites, _ := s.store.ListAiProviderSites(true)
	catalog, _ := s.store.ListAiModels()

	chatModel := ""
	imageModel := ""
	imageRatio := "3:4"
	imageRes := "2K"
	imageQual := "high"
	aiEnabled := false
	if cfg != nil {
		aiEnabled = cfg.AiEnabled
		chatModel = strings.TrimSpace(cfg.AiConfig.ChatModel)
		imageModel = strings.TrimSpace(cfg.AiConfig.ImageModel)
		if strings.TrimSpace(cfg.AiConfig.ImageAspectRatio) != "" {
			imageRatio = strings.TrimSpace(cfg.AiConfig.ImageAspectRatio)
		}
		if strings.TrimSpace(cfg.AiConfig.ImageResolution) != "" {
			imageRes = strings.TrimSpace(cfg.AiConfig.ImageResolution)
		}
		if strings.TrimSpace(cfg.AiConfig.ImageQuality) != "" {
			imageQual = strings.TrimSpace(cfg.AiConfig.ImageQuality)
		}
	}

	isModelReady := func(modelID string) bool {
		if modelID == "" {
			return false
		}
		canonical, meta := aigateway.CanonicalizeModelInput(modelID, catalog)
		var aliases []string
		if meta != nil {
			aliases = meta.Aliases
		}
		return len(aigateway.MatchSitesForModel(sites, canonical, aliases, 0)) > 0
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

	writeOK(w, map[string]any{
		"aiEnabled":       aiEnabled,
		"chatModel":       chatModel,
		"chatReady":       isModelReady(chatModel),
		"imageModel":      imageModel,
		"imageReady":      isModelReady(imageModel),
		"imageRatio":      imageRatio,
		"imageResolution": imageRes,
		"imageQuality":    imageQual,
		"engineMode":      engineMode,
		"engineLabel":     engineLabel,
		"skills":          jdSkills,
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
		// 未显式指定 Skill 时，自动选用已启用的首个京东图文专属 Skill
		for i := range all {
			if all[i].Enabled && skillMatchesProjectContext(all[i], "jd_graphic") {
				chosen = &all[i]
				break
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

func extractJSONBlock(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.Index(s, "```json"); idx >= 0 {
		rest := s[idx+7:]
		if end := strings.Index(rest, "```"); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
	}
	if idx := strings.Index(s, "```"); idx >= 0 {
		rest := s[idx+3:]
		if end := strings.Index(rest, "```"); end >= 0 {
			return strings.TrimSpace(rest[:end])
		}
	}
	return s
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

	cfg, _ := s.store.GetProjectAiConfig("jd_graphic")
	if cfg != nil && !cfg.AiEnabled {
		writeErr(w, http.StatusForbidden, "京东图文项目尚未开启 AI 效能服务")
		return
	}
	modelID := strings.TrimSpace(req.Model)
	if modelID == "" && cfg != nil {
		modelID = strings.TrimSpace(cfg.AiConfig.ChatModel)
	}
	if modelID == "" {
		modelID = "gpt-6.2-sol"
	}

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
	cfg, _ := s.store.GetProjectAiConfig("jd_graphic")
	if cfg != nil && !cfg.AiEnabled {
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
	resolvedImages := s.resolveJdDraftImages(req.Images)

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "draft_copy":
		chatModel := strings.TrimSpace(req.Model)
		if chatModel == "" && cfg != nil {
			chatModel = strings.TrimSpace(cfg.AiConfig.ChatModel)
		}
		if chatModel == "" {
			chatModel = "gpt-6.2-sol"
		}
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
		sysPrompt := fmt.Sprintf(`你是京东种草图文高优质率文案主笔，严格遵守《京东商品种草图文项目需求与执行 SOP》：
1. 标题（title）：严格 %d～%d 字（黄金甜区 13～18 字），直击痛点或实测场景；空格不算断句，严禁用空格代标点；双分句用中文逗号或“｜”；禁用“救星、根源、消肿、样样行、弯道超车、妈生底色”等违禁夸大词。
2. 正文（bodyText）：严格 %d～%d 字标准三段式（①真实生活痛点切入 → ②2～4点可摸得着/测得出的细节体验与参数，可用简短符号分点增强“活人感” → ③尺码/接口/选型实用贴士收尾），必带标准中文标点。
3. 去 AI 味与防驳回：严禁出现“姐妹们、按头安利、不管干皮还是油皮、用过都说真香、质量杠杠的、总而言之”等万能套话；严禁照抄商详文案；所有规格数值必须 100%% 与事实锚点一致；避开“冬日治愈/宝藏独立/私服/御用/万能/清仓/小熊/蟹肉棒/悄咪咪”等高危敏感词与跨词连读；严禁提淘宝/小红书/抖音等外站。
4. 仅输出纯 JSON 对象，字段：
   {"title": "...", "bodyText": "...", "overlayTags": ["封面短花字1", "卖点短标签2"], "imagePrompts": ["第1张封面图中文提示词(3:4竖图，预留10%%安全负空间，无文字花字)", "第2张细节实拍提示词", "第3张使用场景提示词"], "complianceNote": "核对提示"}`, minTitle, maxTitle, minBody, maxBody)
		if skillPrompt != "" {
			sysPrompt += "\n\n" + skillPrompt
		}
		userPrompt := fmt.Sprintf("槽位：#%d｜创作方向：%s\n场景提示：%s\n\n商品事实锚点：\n%s",
			req.SlotIndex, req.DirectionTag, req.ScenePlan, anchorText)
		if len(resolvedImages) > 0 {
			userPrompt += fmt.Sprintf("\n\n已附带生成后的实拍/种草组图（共 %d 张），请逐张观察画面中的商品颜色、款式、套装件数、人物穿搭场景及步骤顺序，确保生成的标题、三段式正文与图片内容 100%% 一致，严禁编造图中不存在的细节或抄错参数。", len(resolvedImages))
		}
		if strings.TrimSpace(req.CustomRequest) != "" {
			userPrompt += "\n额外要求：" + strings.TrimSpace(req.CustomRequest)
		}

		res, err := aigateway.InvokeMultimodalChat(r.Context(), s.store, aigateway.ChatInvokeRequest{
			Model:        chatModel,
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
				"rawContent": res.Content,
				"model":      res.Model,
				"durationMs": res.DurationMs,
			})
			return
		}
		parsed["model"] = res.Model
		parsed["durationMs"] = res.DurationMs
		s.store.RecordBizLog("jd_graphic", orgID, orgName, uid, actorName, "AI起稿文案", req.DirectionTag, fmt.Sprintf("模型=%s", res.Model))
		writeOK(w, parsed)

	case "sample_image":
		imgModel := strings.TrimSpace(req.Model)
		imgRes := "2K"
		imgQual := "high"
		if cfg != nil {
			if imgModel == "" {
				imgModel = strings.TrimSpace(cfg.AiConfig.ImageModel)
			}
			if strings.TrimSpace(cfg.AiConfig.ImageResolution) != "" {
				imgRes = strings.TrimSpace(cfg.AiConfig.ImageResolution)
			}
			if strings.TrimSpace(cfg.AiConfig.ImageQuality) != "" {
				imgQual = strings.TrimSpace(cfg.AiConfig.ImageQuality)
			}
		}
		if imgModel == "" {
			imgModel = "seedream-v5.5"
		}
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
			AspectRatio: "3:4",
			Resolution:  imgRes,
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
		chatModel := strings.TrimSpace(req.Model)
		if chatModel == "" && cfg != nil {
			chatModel = strings.TrimSpace(cfg.AiConfig.ChatModel)
		}
		if chatModel == "" {
			chatModel = "gpt-6.2-sol"
		}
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
