package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"meituan-novel-backend/internal/aigateway"
	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

type jdLifestyleArchetype struct {
	SlotIndex   int    `json:"slotIndex"`
	Code        string `json:"code"`
	Name        string `json:"name"`
	TitleAngle  string `json:"titleAngle"`
	CopyFocus   string `json:"copyFocus"`
	VisualScene string `json:"visualScene"`
}

type jdCopyDraftOutput struct {
	Title           string   `json:"title"`
	AltTitles       []string `json:"alt_titles"`
	BodyText        string   `json:"body_text"`
	OverlayHeadline string   `json:"overlay_headline"`
	OverlayTags     []string `json:"overlay_tags"`
}

type jdCopyLintFix struct {
	Location   string `json:"location"`
	Hit        string `json:"hit"`
	Category   string `json:"category"`
	Suggestion string `json:"suggestion"`
}

type jdCopyLintReport struct {
	Status              string          `json:"status"`
	Passed              bool            `json:"passed"`
	HasErrors           bool            `json:"has_errors"`
	HasWarnings         bool            `json:"has_warnings"`
	TitleLength         int             `json:"title_length,omitempty"`
	BodyEffectiveLength int             `json:"body_effective_length,omitempty"`
	Errors              []string        `json:"errors"`
	Warnings            []string        `json:"warnings"`
	Fixes               []jdCopyLintFix `json:"fixes,omitempty"`
	AutoFixPrompt       string          `json:"auto_fix_prompt,omitempty"`
	RetryCount          int             `json:"retryCount"`
}

var jdOrthogonalArchetypes = [5]jdLifestyleArchetype{
	{
		SlotIndex:   1,
		Code:        "Dir-1",
		Name:        "痛点实测解救向",
		TitleAngle:  "[日常出行/气温切入] + [颜色/款型] + [真实穿着体感]（12～15字单句或16～20字中文逗号/｜双分句，不硬塞品牌与“实测”广告词）",
		CopyFocus:   "从真实随手抓穿或生活场景起手（禁止“XX最怕…”苦情八股、禁硬塞品牌） → 第2段只抓2～3个成图可见细节写透真实体验 → 以个人日常穿后感自然收尾（禁报身高体重拍大一码等客服说教）",
		VisualScene: "Four candid real-world test shots solving an everyday pain point (commute rush, chilly breeze, humid weather, travel fatigue, or home clutter). Natural daylight or warm indoor practical light, realistic human-scale environment.",
	},
	{
		SlotIndex:   2,
		Code:        "Dir-2",
		Name:        "场景氛围穿搭/陈列向",
		TitleAngle:  "[生活场景] + [颜色/款型] + [松弛上身质感]（12～15字单句或16～20字中文逗号/｜双分句，去品牌硬植入）",
		CopyFocus:   "真实出门或周末场景代入（街道/草坡/湖边/咖啡店/桌面） → 结合成图全身配色呼应与2～3个真实质感细节 → 以自然留用率或搭配效果收尾",
		VisualScene: "Four atmospheric lifestyle scenes in one cohesive real setting (cafe terrace, clean city streetwalk, sunlit living room, or weekend park), capturing relaxed authentic editorial photography with warm candid framing.",
	},
	{
		SlotIndex:   3,
		Code:        "Dir-3",
		Name:        "硬核细节与材质拆解向",
		TitleAngle:  "[面料/做工印象] + [颜色/款型] + [上身自然体感]（12～15字单句或16～20字中文逗号/｜双分句，去“压手/走线密实”报告词）",
		CopyFocus:   "上手或上身第一印象切入 → 结合成图用大白话写透2～3个有记忆点的细节或穿法（禁把常规部件挨个报菜名） → 自然日常穿搭收尾",
		VisualScene: "Four authentic close-up & medium lifestyle detail shots held or worn naturally in realistic ambient light: crisp macro texture, hardware/stitching craftsmanship, ergonomic grip/drape, and real-world material sheen without studio whiteboards.",
	},
	{
		SlotIndex:   4,
		Code:        "Dir-4",
		Name:        "一物多用与实操技巧向",
		TitleAngle:  "[一衣多穿/实用切换] + [颜色/单品] + [省心好搭感受]（12～15字单句或16～20字中文逗号/｜双分句，不硬塞品牌）",
		CopyFocus:   "真实日常搭法或温差穿法切换引出 → 仅描述4张成图中实际拍出来的穿法细节（禁编未出镜穿法） → 自然上身感受收尾",
		VisualScene: "Four cohesive multi-way usage lifestyle frames featuring the SAME person and coherent indoor/outdoor setting demonstrating versatile pairing, styling transitions, or practical step-by-step daily routines.",
	},
	{
		SlotIndex:   5,
		Code:        "Dir-5",
		Name:        "选购对比与规格参考向",
		TitleAngle:  "[版型/版本对照] + [颜色/单品] + [真实对比感受]（12～15字单句或16～20字中文逗号/｜双分句）",
		CopyFocus:   "入手原因切入 → 用2～3条「· 记忆锚点｜核实参数+体感」讲清版型/版本差异 → 自然选购心得收尾",
		VisualScene: "Four clear, honest everyday buyer-reference shots showing true-to-life scale, full-body or tabletop proportions, real pocket/capacity usage, and front/three-quarter fit angles in consistent daylight.",
	},
}

func isJdBulletStyleCategory(sku model.JdSkuPoolItem, slotIndex int) bool {
	if slotIndex == 5 {
		return true
	}
	joined := strings.Join([]string{sku.CatL1, sku.CatL2, sku.CatL3, sku.SkuName, sku.CollectedTitle}, " ")
	for _, kw := range []string{
		"数码", "手机", "电脑", "办公", "外设", "摄影", "家电", "电器",
		"户外照明", "头灯", "手电", "露营灯", "工具", "五金", "菜谱", "生鲜", "粮油", "积木", "汽车",
	} {
		if strings.Contains(joined, kw) {
			return true
		}
	}
	return false
}

func resolveJdArchetypeBySlot(slotIndex int) jdLifestyleArchetype {
	if slotIndex < 1 || slotIndex > 5 {
		slotIndex = 1
	}
	return jdOrthogonalArchetypes[slotIndex-1]
}

func (s *Server) findJdCopyLintScriptPath(copySkill *model.CenterSkill) string {
	candidates := make([]string, 0, 6)
	if copySkill != nil {
		if dir := s.resolveSkillStorageDir(*copySkill); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "scripts", "jd_copy_lint.py"))
		}
	}
	if s != nil && s.store != nil {
		candidates = append(
			candidates,
			filepath.Join(s.store.DataDir(), "uploads", "skills", SkillCodeJdSeedCopywriting, "scripts", "jd_copy_lint.py"),
			filepath.Join(s.store.DataDir(), "skills", SkillCodeJdSeedCopywriting, "scripts", "jd_copy_lint.py"),
		)
	}
	candidates = append(
		candidates,
		filepath.Join("builtin_skills", SkillCodeJdSeedCopywriting, "scripts", "jd_copy_lint.py"),
		filepath.Join("internal", "server", "builtin_skills", SkillCodeJdSeedCopywriting, "scripts", "jd_copy_lint.py"),
		filepath.Join("backend", "internal", "server", "builtin_skills", SkillCodeJdSeedCopywriting, "scripts", "jd_copy_lint.py"),
	)
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	// 若运行时尚未挂载技能文件，从内置 embed.FS 兜底释放脚本及违禁词库至 DataDir
	if s != nil && s.store != nil {
		if raw := mustReadEmbeddedSkillFile(SkillCodeJdSeedCopywriting, "scripts/jd_copy_lint.py"); raw != "" {
			baseDir := filepath.Join(s.store.DataDir(), "skills", SkillCodeJdSeedCopywriting)
			dst := filepath.Join(baseDir, "scripts", "jd_copy_lint.py")
			if lex := mustReadEmbeddedSkillFile(SkillCodeJdSeedCopywriting, "resources/jd_banned_lexicon.json"); lex != "" {
				lexDst := filepath.Join(baseDir, "resources", "jd_banned_lexicon.json")
				if _, sErr := os.Stat(lexDst); sErr != nil {
					_ = os.MkdirAll(filepath.Dir(lexDst), 0o755)
					_ = os.WriteFile(lexDst, []byte(lex), 0o644)
				}
			}
			if os.MkdirAll(filepath.Dir(dst), 0o755) == nil && os.WriteFile(dst, []byte(raw), 0o755) == nil {
				return dst
			}
		}
	}
	return ""
}

// loadJdCopyUserPromptTemplate 优先从 jd-seed-copywriting Skill 目录加载 user_prompt_template.md（缺失回退内置 embed）。
func (s *Server) loadJdCopyUserPromptTemplate(copySkill *model.CenterSkill) string {
	return s.loadJdSkillResourceText(copySkill, SkillCodeJdSeedCopywriting, "resources/user_prompt_template.md")
}

func buildJdCurrentSeasonContext(now time.Time) string {
	month := now.Month()
	seasonDesc := "春季"
	forbidHint := "严禁写出“盛夏、酷暑、寒冬、深冬、十二月、一月”等错季月份或季节词"
	extraNote := ""
	switch {
	case month == time.November || month == time.December || month == time.January || month == time.February:
		seasonDesc = "冬季/初冬降温季"
		forbidHint = "严禁写出“三月、四月、五月、六月、七月、八月、九月、阳春、初春、春日、盛夏、酷暑、初秋”等错季月份或季节词"
		extraNote = "（注：南方秋冬户外常绿林木属正常实景，请聚焦微凉/降温体感与防风穿搭，切勿写春夏秋字眼）"
	case month >= time.June && month <= time.August:
		seasonDesc = "夏季/盛夏高温季"
		forbidHint = "严禁写出“十一月、十二月、一月、初冬、寒冬、深冬、冬日、寒潮”等错季月份或季节词"
	case month >= time.September && month <= time.October:
		seasonDesc = "秋季/降温换季"
		forbidHint = "严禁写出“三月、四月、盛夏、酷暑、寒冬、深冬”等错季月份或季节词"
	}
	return fmt.Sprintf(
		"- 【当前发帖时令锁（一票否决）】：今日为 %s（%s），标题与正文的时间、天气与穿搭场景必须符合当季，**彻底忽略商详标题中“26春季新品/25春夏款/秋款”等电商货盘批次词**，%s！%s",
		now.Format("2006-01-02"),
		seasonDesc,
		forbidHint,
		extraNote,
	)
}

func truncateJdPromptRunes(s string, maxRunes int) string {
	t := strings.TrimSpace(s)
	if t == "" || maxRunes <= 0 {
		return ""
	}
	r := []rune(t)
	if len(r) <= maxRunes {
		return t
	}
	return strings.TrimSpace(string(r[:maxRunes])) + "…"
}

func isJdPlainSurfaceLogoFact(hasVisibleLogo *bool, logoFact string) bool {
	if hasVisibleLogo != nil && *hasVisibleLogo {
		return false
	}
	fact := strings.TrimSpace(logoFact)
	if hasVisibleLogo != nil && !*hasVisibleLogo {
		if fact == "" {
			return true
		}
		for _, kw := range []string{"纯素面", "无外露", "无Logo", "无logo", "无标", "无印花"} {
			if strings.Contains(fact, kw) {
				return true
			}
		}
		return false
	}
	if fact == "" {
		return false
	}
	for _, kw := range []string{"纯素面", "无外露", "无Logo", "无logo", "无标", "无印花"} {
		if strings.Contains(fact, kw) {
			return true
		}
	}
	return false
}

func buildJdMultiviewLintMeta(mv *model.JdSkuMultiview) map[string]any {
	if mv == nil {
		return map[string]any{
			"verified_views": []string{},
			"has_side":       false,
			"has_back":       false,
		}
	}
	views := mv.VerifiedViews
	if views == nil {
		views = []string{}
	}
	meta := map[string]any{
		"verified_views":       views,
		"has_side":             mv.HasSide,
		"has_back":             mv.HasBack,
		"plain_surface_locked": isJdPlainSurfaceLogoFact(mv.HasVisibleLogo, mv.LogoFact),
	}
	if mv.HasVisibleLogo != nil {
		meta["has_visible_logo"] = *mv.HasVisibleLogo
	}
	if s := strings.TrimSpace(mv.LogoFact); s != "" {
		meta["logo_fact"] = s
	}
	if s := strings.TrimSpace(mv.Summary); s != "" {
		meta["summary"] = s
	}
	return meta
}

func buildJdCopyVisualFactsContext(mv model.JdSkuMultiview, productVisualFacts, envVisualFacts string) string {
	var parts []string
	if s := truncateJdPromptRunes(mv.Summary, 240); s != "" {
		parts = append(parts, "16:9多视图实物摘要："+s)
	}
	logoFact := truncateJdPromptRunes(mv.LogoFact, 140)
	if mv.HasVisibleLogo != nil && *mv.HasVisibleLogo && logoFact != "" {
		parts = append(parts, "实物固有标识/商品文字真值（严禁改写拼写或张冠李戴）："+logoFact)
	} else if isJdPlainSurfaceLogoFact(mv.HasVisibleLogo, mv.LogoFact) {
		desc := logoFact
		if desc == "" {
			desc = "纯素面无外露标识"
		}
		parts = append(parts, "纯素面无标硬锁（上游多视图已核实纯素面无外露Logo/胸标/印花，严禁编造“胸口小标/字母印花/Logo”）："+desc)
	} else if logoFact != "" {
		parts = append(parts, "表面标识事实："+logoFact)
	}
	if s := truncateJdPromptRunes(productVisualFacts, 280); s != "" {
		parts = append(parts, "编排器核实外观："+s)
	}
	if s := truncateJdPromptRunes(envVisualFacts, 180); s != "" {
		parts = append(parts, "成图实景环境："+s)
	}
	if len(parts) == 0 {
		return "- 【已核实视觉外观与场景事实】：严格对照传入的 4 张 3:4 成图肉眼所见撰写，严禁脑补未戴帽、未见魔术贴袖口或纯素面衣服上不存在的胸标等虚构细节。"
	}
	return "- 【已核实视觉外观与场景事实（严禁脑补未出镜细节）】：\n  " + strings.Join(parts, "\n  ")
}

// collectJdSkuSiblingCopyContext 查询同 SKU 已产其他槽位的标题与首句，驱动多篇标题句式轮转并向 Lint 传入 sibling_posts 防止同品撞车。
func (s *Server) collectJdSkuSiblingCopyContext(sku model.JdSkuPoolItem, currentSlot int) ([]map[string]any, string) {
	siblings := make([]map[string]any, 0, 4)
	usedTitleLines := make([]string, 0, 4)
	usedPrefixesMap := make(map[string]struct{})

	if s != nil && s.store != nil && (sku.ID > 0 || strings.TrimSpace(sku.SkuID) != "") {
		if items, err := s.store.ListJdContents("graphic", "ALL", "", "ALL", strings.TrimSpace(sku.SkuID), 30); err == nil {
			normSKU := store.NormalizeJdSkuID(sku.SkuID)
			for _, it := range items {
				if sku.ID > 0 && it.SkuPoolID > 0 && it.SkuPoolID != sku.ID {
					continue
				}
				if it.SkuPoolID == 0 && normSKU != "" && store.NormalizeJdSkuID(it.SkuID) != normSKU {
					continue
				}
				if currentSlot > 0 && it.SlotIndex == currentSlot {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(it.AuditStatus), "rejected") {
					continue
				}
				t := strings.TrimSpace(it.Title)
				b := strings.TrimSpace(it.BodyText)
				if t == "" && b == "" {
					continue
				}
				siblings = append(siblings, map[string]any{
					"slot_index": it.SlotIndex,
					"title":      t,
					"body_text":  b,
				})
				if t != "" {
					usedTitleLines = append(usedTitleLines, fmt.Sprintf("槽位#%d「%s」", it.SlotIndex, t))
					// 提取首 5 个字符作为禁用前缀提示
					cleanRunes := make([]rune, 0, 8)
					for _, r := range t {
						if (r >= '\u4e00' && r <= '\u9fff') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
							cleanRunes = append(cleanRunes, r)
						}
					}
					if len(cleanRunes) >= 5 {
						usedPrefixesMap[string(cleanRunes[:5])] = struct{}{}
					}
				}
			}
		}
	}

	effSlot := currentSlot
	if effSlot < 1 {
		effSlot = 1
	}
	rotSeed := int(sku.ID) + effSlot - 1
	if rotSeed < 0 {
		rotSeed = -rotSeed
	}
	styleIdx := (rotSeed % 5) + 1
	slotOpeningDirective := map[int]string{
		1: fmt.Sprintf("【本槽位(Slot %d · 句式轮转#%d)强制起头句式】：用具体户外/通勤体感痛点或瞬时风感情景直接起头（严禁以品牌名+商品名作为标题开头词，避免再用“初冬/十二月初”千篇一律起手）", effSlot, styleIdx),
		2: fmt.Sprintf("【本槽位(Slot %d · 句式轮转#%d)强制起头句式】：用色彩搭配视觉反差或人物实景穿搭第一眼质感起头（严禁与其它槽位共用相同品牌前缀，正文首句直接从配色/质感切入）", effSlot, styleIdx),
		3: fmt.Sprintf("【本槽位(Slot %d · 句式轮转#%d)强制起头句式】：用面料/版型/工艺实测触感或真实动作对比体验起头（把品牌或品名放到后半句或自然融入中段，正文首句从摸得到的面料/版型细节切入）", effSlot, styleIdx),
		4: fmt.Sprintf("【本槽位(Slot %d · 句式轮转#%d)强制起头句式】：用具体动作抓拍情景（迈步/迎风/出行路况）切入起头，突出松弛感实穿效果（正文首句直接写出发动作或实地步态）", effSlot, styleIdx),
		5: fmt.Sprintf("【本槽位(Slot %d · 句式轮转#%d)强制起头句式】：用身型尺码适配或冬日叠穿实用结论切入起头，避免与其他同品类笔记复述相同形容词（正文首句从实穿尺码/叠穿体验切入）", effSlot, styleIdx),
	}[styleIdx]
	if slotOpeningDirective == "" {
		slotOpeningDirective = "【多篇去重起头铁律】：变换标题开头词与第一句角度，禁止与已有同品笔记共用前 5 字"
	}

	var peerAvoidLines []string
	if s != nil && s.store != nil && strings.TrimSpace(sku.CatL3) != "" {
		if peers, pErr := s.store.ListRecentJdCategoryCopyPeers("graphic", strings.TrimSpace(sku.CatL3), sku.ID, strings.TrimSpace(sku.SkuID), 6); pErr == nil && len(peers) > 0 {
			for _, peer := range peers {
				pt := strings.TrimSpace(peer.Title)
				firstSent := ""
				if sents := splitJdSentences(strings.TrimSpace(peer.BodyText)); len(sents) > 0 {
					firstSent = truncateJdPromptRunes(sents[0], 28)
				}
				if pt == "" && firstSent == "" {
					continue
				}
				peerDesc := ""
				if pt != "" {
					peerDesc = fmt.Sprintf("标题「%s」", pt)
				}
				if firstSent != "" {
					if peerDesc != "" {
						peerDesc += " / "
					}
					peerDesc += fmt.Sprintf("首句「%s」", firstSent)
				}
				peerAvoidLines = append(peerAvoidLines, peerDesc)
			}
		}
	}

	lines := make([]string, 0, 4)
	if len(usedTitleLines) > 0 {
		lines = append(lines, "- 【同 SKU 已产笔记标题（严禁同前缀/严禁撞角度）】：当前商品已有 "+strings.Join(usedTitleLines, "、"))
		prefixes := make([]string, 0, len(usedPrefixesMap))
		for p := range usedPrefixesMap {
			prefixes = append(prefixes, "「"+p+"…」")
		}
		sort.Strings(prefixes)
		if len(prefixes) > 0 {
			lines = append(lines, "- 【禁用雷同前缀】：本篇主标题与备选标题严禁再以 "+strings.Join(prefixes, "/")+" 开头！")
		}
	}
	if len(peerAvoidLines) > 0 {
		lines = append(lines, "- 【同三级类目其他 SKU 近期已发参考（软性避让引导）】：请主动避开以下标题开头词与正文起手句式，换用全新场景词或细节词起头："+strings.Join(peerAvoidLines, "；"))
	}
	lines = append(lines, "- "+slotOpeningDirective)
	return siblings, strings.Join(lines, "\n")
}

// buildJdCopyBaseUserPrompt 从 Skill 资源模板 resources/user_prompt_template.md 渲染种草文案用户提示词。
func (s *Server) buildJdCopyBaseUserPrompt(
	copySkill *model.CenterSkill,
	arch jdLifestyleArchetype,
	backConstraint, seasonContext, visualFactsContext, siblingDedupContext, factText, bodyStructureRule string,
) string {
	tpl := s.loadJdCopyUserPromptTemplate(copySkill)
	replacer := strings.NewReplacer(
		"{{slot_index}}", strconv.Itoa(arch.SlotIndex),
		"{{arch_code}}", arch.Code,
		"{{arch_name}}", arch.Name,
		"{{title_angle}}", arch.TitleAngle,
		"{{copy_focus}}", arch.CopyFocus,
		"{{back_constraint}}", backConstraint,
		"{{season_context}}", seasonContext,
		"{{visual_facts_context}}", visualFactsContext,
		"{{sibling_dedup_context}}", siblingDedupContext,
		"{{fact_text}}", factText,
		"{{body_structure_rule}}", strings.TrimRight(bodyStructureRule, "\r\n"),
	)
	return replacer.Replace(tpl)
}

func runJdCopyLintScript(ctx context.Context, scriptPath string, payload map[string]any) (*jdCopyLintReport, error) {
	if strings.TrimSpace(scriptPath) == "" {
		return &jdCopyLintReport{
			Status:   "SKIPPED",
			Passed:   true,
			Warnings: []string{"未在磁盘检测到 jd_copy_lint.py，跳过脚本扫描"},
			Errors:   make([]string, 0),
		}, nil
	}
	rawIn, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, "python3", "-B", scriptPath, "lint-json", "--json-stdin")
	cmd.Stdin = bytes.NewReader(rawIn)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	outBytes := bytes.TrimSpace(stdout.Bytes())
	var rep jdCopyLintReport
	if len(outBytes) > 0 && json.Unmarshal(outBytes, &rep) == nil {
		return &rep, nil
	}
	if runErr != nil {
		return nil, fmt.Errorf("jd_copy_lint.py 执行失败：%v (%s)", runErr, strings.TrimSpace(stderr.String()))
	}
	return nil, errors.New("jd_copy_lint.py 未返回合法 JSON 报告")
}

func buildJdSkuStructuredAnchor(sku model.JdSkuPoolItem, factText string) map[string]any {
	return map[string]any{
		"sku_id":          sku.SkuID,
		"sku_name":        sku.SkuName,
		"cat_l1":          sku.CatL1,
		"cat_l2":          sku.CatL2,
		"cat_l3":          sku.CatL3,
		"collected_title": sku.CollectedTitle,
		"brand":           sku.Brand,
		"shop_name":       sku.ShopName,
		"spec_text":       factText,
		"props":           sku.Props,
	}
}

var (
	reJdBulletPrefix  = regexp.MustCompile(`^[·•▪▸・∙]\s*(.+)$`)
	reJdMultiNewline  = regexp.MustCompile(`\n{3,}`)
	reJdHorizSpaces   = regexp.MustCompile(`[ \t]+`)
	reJdFullWidthPads = regexp.MustCompile(`[ \t]*([，。！？；：、｜（）])[ \t]*`)
)

func isJdBulletSymbol(r rune) bool {
	return r == '·' || r == '•' || r == '▪' || r == '▸' || r == '\u30fb' || r == '\u2219'
}

func isJdWordRune(r rune) bool {
	return (r >= 0x4e00 && r <= 0x9fff) || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func isJdSentenceEnd(r rune) bool {
	return r == '。' || r == '！' || r == '？'
}

func finalizeJdSegmentEnding(segment string, allowAddPeriod bool) string {
	s := strings.TrimRight(segment, " \t")
	if s == "" {
		return ""
	}
	last, size := utf8.DecodeLastRuneInString(s)
	if isJdSentenceEnd(last) {
		return s
	}
	if last == '，' || last == '、' || last == '；' {
		return s[:len(s)-size] + "。"
	}
	if allowAddPeriod && (isJdWordRune(last) || last == '）' || last == ')') {
		return s + "。"
	}
	return s
}

func splitJdSentences(text string) []string {
	var out []string
	var buf strings.Builder
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		buf.WriteRune(r)
		if isJdSentenceEnd(r) {
			for i+1 < len(runes) && isJdSentenceEnd(runes[i+1]) {
				i++
				buf.WriteRune(runes[i])
			}
			s := strings.TrimSpace(buf.String())
			if s != "" {
				out = append(out, s)
			}
			buf.Reset()
		}
	}
	if rest := strings.TrimSpace(buf.String()); rest != "" {
		out = append(out, rest)
	}
	return out
}

func formatJdSeedParagraphIndent(line string) string {
	return strings.TrimSpace(strings.TrimLeft(line, " \t　"))
}

// cleanJdGraphicExportBody 清洗用于前端展示、人工保存及导出的图文正文，保证 100% 所见即所得：
// - 单行未分段或粘连分点文本，委托 normalizeJdSeedBodyParagraphs 自动拆行；
// - 已含换行（含历史缩进稿件或人工调好的空行/分段），剥离首行全角缩进空格与规范项目符号后保留实际换行。
func cleanJdGraphicExportBody(raw string) string {
	unescaped := strings.ReplaceAll(strings.ReplaceAll(raw, `\r\n`, "\n"), `\n`, "\n")
	normalized := strings.ReplaceAll(strings.ReplaceAll(unescaped, "\r\n", "\n"), "\r", "\n")
	normalized = strings.Trim(normalized, " \t　\n")
	if normalized == "" {
		return ""
	}
	if !strings.Contains(normalized, "\n") {
		return normalizeJdSeedBodyParagraphs(normalized)
	}
	rawLines := strings.Split(normalized, "\n")
	outLines := make([]string, 0, len(rawLines))
	for _, rawLn := range rawLines {
		ln := strings.Trim(rawLn, " \t　")
		if ln == "" {
			outLines = append(outLines, "")
			continue
		}
		if m := reJdBulletPrefix.FindStringSubmatch(ln); len(m) > 1 {
			outLines = append(outLines, "· "+strings.TrimSpace(m[1]))
		} else {
			outLines = append(outLines, ln)
		}
	}
	res := reJdMultiNewline.ReplaceAllString(strings.Join(outLines, "\n"), "\n\n")
	return strings.Trim(res, "\n")
}

// normalizeJdSeedBodyParagraphs 将单行、粘连分点或含多余空格的种草正文归一化为「自然段顶格无首行缩进 + 段间单换行不空行」文本。
func normalizeJdSeedBodyParagraphs(raw string) string {
	// 先还原模型偶发输出的字面量转义换行（\r\n / \n），再执行标准换行归一
	unescaped := strings.ReplaceAll(strings.ReplaceAll(raw, `\r\n`, "\n"), `\n`, "\n")
	normalized := strings.ReplaceAll(strings.ReplaceAll(unescaped, "\r\n", "\n"), "\r", "\n")
	normalized = reJdHorizSpaces.ReplaceAllString(normalized, " ")
	normalized = reJdFullWidthPads.ReplaceAllString(normalized, "$1")
	normalized = strings.TrimSpace(strings.TrimLeft(normalized, " \t　"))
	if normalized == "" {
		return ""
	}

	allowAddPeriod := utf8.RuneCountInString(normalized) <= 245

	// 1. 识别分点符号：
	//    (a) 任意位置「· 2~20字标签｜/|(」直接断行，且前句缺少句末标点时自动补句号；
	//    (b) 句末标点后紧跟「· 2~20字标签：」；
	//    (c) 空白分隔型「 · 3字以上内容」；不误拆词中圆点（如「阿迪达斯·三叶草」）。
	runes := []rune(normalized)
	var b strings.Builder
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if isJdBulletSymbol(r) {
			prevIsBoundary := i == 0 || runes[i-1] == '\n' || runes[i-1] == ' ' || runes[i-1] == '\t' ||
				runes[i-1] == '。' || runes[i-1] == '！' || runes[i-1] == '？' || runes[i-1] == '；'
			j := i + 1
			for j < len(runes) && (runes[j] == ' ' || runes[j] == '\t') {
				j++
			}
			hasPipeLabel := false
			hasColonLabel := false
			labelLen := 0
			for k := j; k < len(runes) && labelLen <= 20; k++ {
				rk := runes[k]
				if rk == '\n' || isJdBulletSymbol(rk) || rk == '，' || isJdSentenceEnd(rk) || rk == '；' {
					break
				}
				if rk == '｜' || rk == '|' {
					if labelLen >= 2 {
						hasPipeLabel = true
					}
					break
				}
				if rk == '：' || rk == ':' {
					if labelLen >= 2 {
						hasColonLabel = true
					}
					break
				}
				labelLen++
			}

			spacedBullet := i > 0 && (runes[i-1] == ' ' || runes[i-1] == '\t') &&
				i+1 < len(runes) && (runes[i+1] == ' ' || runes[i+1] == '\t') &&
				j+2 < len(runes) && isJdWordRune(runes[j]) && isJdWordRune(runes[j+1]) && isJdWordRune(runes[j+2])

			if hasPipeLabel || (prevIsBoundary && hasColonLabel) || spacedBullet {
				cur := strings.TrimRight(b.String(), " \t")
				b.Reset()
				if cur != "" {
					if !strings.HasSuffix(cur, "\n") {
						cur = finalizeJdSegmentEnding(cur, allowAddPeriod)
						b.WriteString(cur)
						b.WriteByte('\n')
					} else {
						b.WriteString(cur)
					}
				}
				b.WriteString("· ")
				i = j - 1
				continue
			}
		}
		b.WriteRune(r)
	}

	rawLines := strings.Split(b.String(), "\n")
	cleanedRaw := make([]string, 0, len(rawLines))
	for _, ln := range rawLines {
		t := strings.TrimSpace(strings.TrimLeft(ln, " \t　"))
		if t != "" {
			cleanedRaw = append(cleanedRaw, t)
		}
	}

	lines := make([]string, 0, len(cleanedRaw)+2)
	for i, ln := range cleanedRaw {
		m := reJdBulletPrefix.FindStringSubmatch(ln)
		if len(m) == 0 {
			lines = append(lines, ln)
			continue
		}
		cleanBullet := "· " + strings.TrimSpace(m[1])
		isLastOrFollowedByPara := i == len(cleanedRaw)-1 || !reJdBulletPrefix.MatchString(cleanedRaw[i+1])
		if isLastOrFollowedByPara && strings.ContainsAny(cleanBullet, "｜|：:") {
			splitIdx := -1
			for idx, cr := range cleanBullet {
				if isJdSentenceEnd(cr) {
					splitIdx = idx + utf8.RuneLen(cr)
					break
				}
			}
			if splitIdx > 0 && splitIdx < len(cleanBullet) {
				headPart := strings.TrimSpace(cleanBullet[:splitIdx])
				tailPart := strings.TrimSpace(cleanBullet[splitIdx:])
				if utf8.RuneCountInString(tailPart) >= 8 && !strings.ContainsAny(tailPart, "｜|") {
					lines = append(lines, headPart, tailPart)
					continue
				}
			}
		}
		lines = append(lines, cleanBullet)
	}

	hasBullets := false
	for _, ln := range lines {
		if reJdBulletPrefix.MatchString(ln) {
			hasBullets = true
			break
		}
	}
	if len(lines) == 1 && !hasBullets {
		sentences := splitJdSentences(lines[0])
		if len(sentences) >= 3 {
			switch len(sentences) {
			case 3:
				return strings.Join([]string{
					formatJdSeedParagraphIndent(sentences[0]),
					formatJdSeedParagraphIndent(sentences[1]),
					formatJdSeedParagraphIndent(sentences[2]),
				}, "\n")
			case 4:
				return strings.Join([]string{
					formatJdSeedParagraphIndent(sentences[0]),
					formatJdSeedParagraphIndent(sentences[1] + sentences[2]),
					formatJdSeedParagraphIndent(sentences[3]),
				}, "\n")
			default:
				return strings.Join([]string{
					formatJdSeedParagraphIndent(sentences[0] + sentences[1]),
					formatJdSeedParagraphIndent(strings.Join(sentences[2:len(sentences)-1], "")),
					formatJdSeedParagraphIndent(sentences[len(sentences)-1]),
				}, "\n")
			}
		}
	}

	var out strings.Builder
	for i, cur := range lines {
		if i > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(formatJdSeedParagraphIndent(cur))
	}

	res := reJdMultiNewline.ReplaceAllString(out.String(), "\n")
	return strings.TrimRight(res, " \t\r\n")
}

var jdCopyBannedTextReplacer = strings.NewReplacer(
	"象牙白", "暖米白",
	"军工级", "户外通勤级",
	"军工", "户外",
	"特供", "常穿",
	"定制工作服印字l", "",
	"定制工作服印字", "",
	"定制印字", "",
	"神器", "好装备",
	"最优选", "省心选",
	"首选", "省心选",
	"顶级", "扎实",
	"天花板", "代表款",
	"绝对", "确实",
	"100%", "妥妥",
	"冬日治愈", "冬日温暖治愈感",
	"穿上这", "上身这",
	"穿上", "上身",
	"私服", "日常穿搭",
)

func sanitizeJdCopyFactTextForPrompt(factText string) string {
	cleaned := jdCopyBannedTextReplacer.Replace(factText)
	return strings.TrimSpace(cleaned)
}

func normalizeJdCopyPunctuation(text string, isTitle bool) string {
	s := strings.TrimSpace(text)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, ",", "，")
	s = strings.ReplaceAll(s, "!", "！")
	s = strings.ReplaceAll(s, "?", "？")
	s = strings.ReplaceAll(s, "|", "｜")
	if isTitle {
		s = strings.ReplaceAll(s, ":", "：")
		s = strings.ReplaceAll(s, ";", "；")
		s = strings.ReplaceAll(s, " ", "")
		s = strings.TrimRight(s, "。.")
	}
	return strings.TrimSpace(s)
}

func isJdCopyTitleCompliant(t string) bool {
	s := strings.TrimSpace(t)
	if s == "" || strings.ContainsAny(s, " ,!?;:.|") || strings.HasSuffix(s, "。") {
		return false
	}
	n := utf8.RuneCountInString(s)
	if n < 12 || n > 20 {
		return false
	}
	if n >= 16 && !strings.ContainsAny(s, "，｜：！？") {
		return false
	}
	return true
}

func splitLongJdTitleForCompliance(t string) string {
	s := normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(t), true)
	runes := []rune(s)
	if len(runes) < 16 || len(runes) > 20 || strings.ContainsAny(s, "，｜：！？") {
		return s
	}
	for _, kw := range []string{"穿这件", "试了", "选这件", "出门", "防风", "通勤", "爬山", "徒步"} {
		if idx := strings.Index(s, kw); idx > 0 {
			leftRunes := utf8.RuneCountInString(s[:idx])
			if leftRunes >= 5 && len(runes)-leftRunes >= 6 {
				return s[:idx] + "｜" + s[idx:]
			}
		}
	}
	mid := len(runes) / 2
	if mid < 6 {
		mid = 6
	}
	return string(runes[:mid]) + "｜" + string(runes[mid:])
}

func localAutoHealJdCopyDraft(draft *jdCopyDraftOutput) {
	if draft == nil {
		return
	}
	draft.Title = normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(draft.Title), true)
	draft.BodyText = jdCopyBannedTextReplacer.Replace(draft.BodyText)
	draft.BodyText = normalizeJdSeedBodyParagraphs(draft.BodyText)
	draft.OverlayHeadline = normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(draft.OverlayHeadline), true)

	candidates := make([]string, 0, 1+len(draft.AltTitles))
	if draft.Title != "" {
		candidates = append(candidates, draft.Title)
	}
	for _, alt := range draft.AltTitles {
		cleanAlt := normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(alt), true)
		if cleanAlt != "" {
			candidates = append(candidates, cleanAlt)
		}
	}
	if !isJdCopyTitleCompliant(draft.Title) {
		picked := ""
		for _, c := range candidates {
			if isJdCopyTitleCompliant(c) {
				picked = c
				break
			}
		}
		if picked == "" {
			picked = splitLongJdTitleForCompliance(draft.Title)
		}
		draft.Title = picked
	}
	cleanAlts := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if c != draft.Title && isJdCopyTitleCompliant(c) {
			cleanAlts = append(cleanAlts, c)
		}
	}
	draft.AltTitles = cleanAlts

	cleanTags := make([]string, 0, len(draft.OverlayTags))
	for _, tag := range draft.OverlayTags {
		t := normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(tag), true)
		if n := utf8.RuneCountInString(t); n >= 2 && n <= 8 {
			cleanTags = append(cleanTags, t)
		}
	}
	if len(cleanTags) > 3 {
		cleanTags = cleanTags[:3]
	}
	draft.OverlayTags = cleanTags
}

func (s *Server) generateAndHealJdSeedCopy(
	ctx context.Context,
	sku model.JdSkuPoolItem,
	mv model.JdSkuMultiview,
	productVisualFacts string,
	envVisualFacts string,
	panelDataURIs []string,
	slotIndex int,
	copywritingModel string,
	copySkillID int64,
	actorName string,
) (*jdCopyDraftOutput, *jdCopyLintReport, string, error) {
	// 0 额度严格自建模式下禁止穿透调用商业文案模型，返回额度不足交由上层按 402 处理
	if _, isStrictSelfHost := jdStrictSelfHostRouteFromContext(ctx); isStrictSelfHost {
		return nil, nil, "", errQuotaInsufficient
	}
	var skillPrompt string
	var copySkill *model.CenterSkill
	if copySkillID > 0 {
		if sk, err := s.store.GetCenterSkill(copySkillID); err == nil && sk != nil {
			copySkill = sk
			if strings.TrimSpace(sk.SkillCode) != "" {
				p, loadedSk, pErr := s.resolveProjectSkillPrompt("jd_graphic", sk.SkillCode, []string{"jd_graphic"}, "")
				if pErr != nil {
					return nil, nil, "", pErr
				}
				skillPrompt = p
				if loadedSk != nil {
					copySkill = loadedSk
				}
			}
		}
		if strings.TrimSpace(skillPrompt) == "" {
			skillPrompt = s.resolveJdGraphicSkillPrompt(copySkillID)
		}
	} else {
		p, sk, err := s.resolveProjectSkillPrompt(
			"jd_graphic",
			SkillCodeJdSeedCopywriting,
			[]string{"jd_graphic"},
			jdSeedCopywritingFallbackMarkdown,
		)
		if err != nil {
			return nil, nil, "", err
		}
		skillPrompt = p
		copySkill = sk
	}

	arch := resolveJdArchetypeBySlot(slotIndex)
	factText := buildJdSkuFactAnchorText(&sku)
	factTextForPrompt := sanitizeJdCopyFactTextForPrompt(factText)
	anchorMap := buildJdSkuStructuredAnchor(sku, factText)
	mvMeta := buildJdMultiviewLintMeta(&mv)
	catJoined := strings.TrimSpace(strings.Trim(strings.Join([]string{sku.CatL1, sku.CatL2, sku.CatL3}, "/"), "/"))

	backConstraint := "已核实包含背面视角，仅可描述图中真实可见细节。"
	if !mv.HasBack {
		backConstraint = "【铁律：has_back=false】当前商品无背面实证，且 4 张成图不含背面视图；全篇标题、正文与花字严禁出现任何后背印花、背面图案、后贴袋或背部剪裁描写！"
	}
	if !mv.HasSide && len(mv.VerifiedViews) > 0 {
		hasSideView := false
		for _, v := range mv.VerifiedViews {
			nv := strings.ToLower(strings.TrimSpace(v))
			if nv == "side" || nv == "angle_45" || nv == "angle45" {
				hasSideView = true
				break
			}
		}
		if !hasSideView {
			backConstraint += " 同时当前无侧面实证（has_side=false），严禁臆造侧边大贴袋、侧袖臂章等未出镜侧面结构。"
		}
	}

	now := time.Now()
	seasonContext := buildJdCurrentSeasonContext(now)
	visualFactsContext := buildJdCopyVisualFactsContext(mv, productVisualFacts, envVisualFacts)
	siblingPosts, siblingDedupContext := s.collectJdSkuSiblingCopyContext(sku, arch.SlotIndex)

	bodyStructureRule := s.loadJdSkillResourceText(copySkill, SkillCodeJdSeedCopywriting, "resources/graphic_body_narrative_rule.md")
	if isJdBulletStyleCategory(sku, arch.SlotIndex) {
		bodyStructureRule = s.loadJdSkillResourceText(copySkill, SkillCodeJdSeedCopywriting, "resources/graphic_body_bullet_rule.md")
	}

	roleSuffix := s.loadJdSkillResourceText(copySkill, SkillCodeJdSeedCopywriting, "resources/graphic_system_role_suffix.md")
	sysPrompt := strings.TrimSpace(strings.TrimSpace(skillPrompt) + "\n\n" + roleSuffix)
	baseUserPrompt := s.buildJdCopyBaseUserPrompt(copySkill, arch, backConstraint, seasonContext, visualFactsContext, siblingDedupContext, factTextForPrompt, bodyStructureRule)

	lintScript := s.findJdCopyLintScriptPath(copySkill)
	var draft jdCopyDraftOutput
	var lastReport *jdCopyLintReport
	resolved := s.resolveJdGraphicAiConfig()
	currentPrompt := baseUserPrompt
	needFallbackModel := false

	for attempt := 0; attempt <= 2; attempt++ {
		callModel := copywritingModel
		if attempt > 0 && needFallbackModel && !strings.EqualFold(callModel, "glm-5.3-flash") && s.isJdAiModelReady("glm-5.3-flash") {
			// 若上一轮模型返回空/非 JSON 且 glm-5.3-flash 有可用站点，次轮自动切至 glm-5.3-flash 兜底直出 JSON
			callModel = "glm-5.3-flash"
		}
		resp, err := aigateway.InvokeMultimodalChat(ctx, s.store, aigateway.ChatInvokeRequest{
			Model:        callModel,
			SystemPrompt: sysPrompt,
			Prompt:       currentPrompt,
			Images:       panelDataURIs,
			MaxTokens:    12288,
			SiteID:       resolved.CopywritingSiteID,
			ScopeType:    "project",
			ProjectKey:   "jd_graphic",
			DisablePE:    true,
			CreatedBy:    actorName,
			OwnerSubject: jdOwnerSubjectFromContext(ctx),
		})
		if err != nil {
			return nil, nil, baseUserPrompt, err
		}
		jsonStr := extractJSONBlock(resp.Content)
		if jsonStr == "" || json.Unmarshal([]byte(jsonStr), &draft) != nil {
			if attempt >= 2 {
				return nil, nil, baseUserPrompt, errors.New("文案模型未返回合法 JSON 稿件")
			}
			needFallbackModel = true
			currentPrompt = baseUserPrompt + "\n\n【格式纠偏】上一次输出未能解析为合法 JSON，请严格仅输出合法 JSON 对象。"
			continue
		}

		draft.Title = strings.TrimSpace(draft.Title)
		draft.BodyText = normalizeJdSeedBodyParagraphs(draft.BodyText)
		if draft.Title == "" || draft.BodyText == "" {
			if attempt >= 2 {
				return nil, nil, baseUserPrompt, errors.New("生成的种草标题或正文为空")
			}
			needFallbackModel = true
			currentPrompt = baseUserPrompt + "\n\n【完整性纠偏】title 与 body_text 均不能为空，请重新输出完整 JSON。"
			continue
		}
		needFallbackModel = false

		localAutoHealJdCopyDraft(&draft)

		lintInput := map[string]any{
			"sku_fact_anchor":  anchorMap,
			"multiview_meta":   mvMeta,
			"cropped_4_images": []string{"01.jpg", "02.jpg", "03.jpg", "04.jpg"},
			"slot_index":       arch.SlotIndex,
			"archetype":        arch.Name,
			"category":         catJoined,
			"ref_date":         now.Format("2006-01-02"),
			"title":            draft.Title,
			"alt_titles":       draft.AltTitles,
			"body_text":        draft.BodyText,
			"overlay_headline": strings.TrimSpace(draft.OverlayHeadline),
			"overlay_tags":     draft.OverlayTags,
			"sibling_posts":    siblingPosts,
		}
		rep, lErr := runJdCopyLintScript(ctx, lintScript, lintInput)
		if lErr != nil {
			// 若脚本不可用则记录警告不阻断成稿
			lastReport = &jdCopyLintReport{
				Status:     "WARN",
				Passed:     true,
				Warnings:   []string{lErr.Error()},
				Errors:     make([]string, 0),
				RetryCount: attempt,
			}
			break
		}
		rep.RetryCount = attempt
		lastReport = rep
		if len(rep.Errors) > 0 && attempt < 2 {
			// 若命中违禁词、字数超限或同 SKU 标题撞前缀，自动带 AutoFixPrompt 触发定向自愈重写（最多重试 2 次）
			fixPrompt := strings.TrimSpace(rep.AutoFixPrompt)
			if fixPrompt == "" {
				fixPrompt = "请修复以下质检错误并严格输出合法 JSON：\n- " + strings.Join(rep.Errors, "\n- ")
			}
			currentPrompt = baseUserPrompt + "\n\n" + fixPrompt + fmt.Sprintf("\n\n【上轮待修改原稿】\ntitle: %s\nbody_text: %s", draft.Title, draft.BodyText)
			continue
		}
		break
	}

	if lastReport != nil && len(lastReport.Errors) > 0 {
		return &draft, lastReport, baseUserPrompt, fmt.Errorf("种草文案经 %d 次自愈仍未通过合规质检（严禁带病入库）：%s", lastReport.RetryCount, strings.Join(lastReport.Errors, "；"))
	}

	return &draft, lastReport, baseUserPrompt, nil
}
