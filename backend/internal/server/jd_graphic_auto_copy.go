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
	)
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// loadJdCopyUserPromptTemplate 优先从 jd-seed-copywriting Skill 目录加载 user_prompt_template.md。
func (s *Server) loadJdCopyUserPromptTemplate(copySkill *model.CenterSkill) string {
	candidates := make([]string, 0, 3)
	if copySkill != nil {
		if dir := s.resolveSkillStorageDir(*copySkill); dir != "" {
			candidates = append(candidates, filepath.Join(dir, "resources", "user_prompt_template.md"))
		}
	}
	if s != nil && s.store != nil {
		candidates = append(
			candidates,
			filepath.Join(s.store.DataDir(), "uploads", "skills", SkillCodeJdSeedCopywriting, "resources", "user_prompt_template.md"),
			filepath.Join(s.store.DataDir(), "skills", SkillCodeJdSeedCopywriting, "resources", "user_prompt_template.md"),
		)
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err == nil {
			if txt := strings.TrimSpace(string(raw)); txt != "" {
				return txt
			}
		}
	}
	return ""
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

func buildJdCopyVisualFactsContext(mv model.JdSkuMultiview, productVisualFacts, envVisualFacts string) string {
	var parts []string
	if s := truncateJdPromptRunes(mv.Summary, 240); s != "" {
		parts = append(parts, "16:9多视图实物摘要："+s)
	}
	if s := truncateJdPromptRunes(productVisualFacts, 280); s != "" {
		parts = append(parts, "编排器核实外观："+s)
	}
	if s := truncateJdPromptRunes(envVisualFacts, 180); s != "" {
		parts = append(parts, "成图实景环境："+s)
	}
	if len(parts) == 0 {
		return "- 【已核实视觉外观与场景事实】：严格对照传入的 4 张 3:4 成图肉眼所见撰写，严禁脑补未戴帽、未见魔术贴袖口等虚构细节。"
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
			for _, it := range items {
				if sku.ID > 0 && it.SkuPoolID > 0 && it.SkuPoolID != sku.ID {
					continue
				}
				if it.SkuPoolID == 0 && strings.TrimSpace(sku.SkuID) != "" && it.SkuID != sku.SkuID {
					continue
				}
				if currentSlot > 0 && it.SlotIndex == currentSlot {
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

// buildJdCopyBaseUserPrompt 优先使用 Skill 资源模板渲染种草文案用户提示词，模板缺失时回退内置 Go 字符串模板。
func (s *Server) buildJdCopyBaseUserPrompt(
	copySkill *model.CenterSkill,
	arch jdLifestyleArchetype,
	backConstraint, seasonContext, visualFactsContext, siblingDedupContext, factText, bodyStructureRule string,
) string {
	if tpl := s.loadJdCopyUserPromptTemplate(copySkill); tpl != "" {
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
	return fmt.Sprintf(
		"请对照上传的 4 张 3:4 成图（顺序为 01～04）、《已核实视觉与时令约束》与《商品事实锚点》，按分配好的第 %d 槽位创作方向撰写 1 篇冲刺京东「人审优质」标准的种草图文。\n\n"+
			"【创作方向（Slot %d）】%s（%s）\n"+
			"- 标题公式：%s\n"+
			"- 正文重点：%s\n"+
			"- %s\n"+
			"%s\n"+
			"%s\n"+
			"%s\n"+
			"- 【看图说话防脑补锁（一票否决）】：只写 4 张成图中真实拍出的穿着形态与细节！图中模特未戴帽时严禁写“连帽戴上有型”，无袖口魔术贴特写时严禁编造“魔术贴调节带”，未拍变形穿法（如当围脖/一帽三戴/拆胆）严禁写入文案！局部未露主品的图（如仅拍鞋脚）仅作氛围呼应。\n"+
			"- 【去水词与拒绝报菜名】：严禁挨个点名 ≥4 个普通部位（主拉链顺滑/手机钥匙放进去不担心掉等套话）凑字数；严禁“XX最怕/最烦…”苦情八股开头，严禁“都能用/都能兼顾/随便搭都好看/利落又耐看”万能尾巴收尾，严禁使用“姐妹/宝子/轻到没存在感/行头瞬间/氛围感拉满/XX神器”等软文词。\n\n"+
			"%s\n\n"+
			"【输出格式铁律】\n"+
			"1. `title`：严格 12～20 字（冲优甜区 13～17 字）：12～15 字用紧凑单句，16～20 字必须用中文标点（，/！/：）或 ｜ 拆分为双分句；以生活切片＋颜色款型真实表达，不硬塞品牌名、禁“实测/扛风/不透寒”广告腔，严禁空格断句、半角标点及句尾句号。\n"+
			"2. `alt_titles`：提供 2 个备选标题，分别覆盖紧凑单句式（12～15字）与双分句标点/｜式（15～18字），风格正交且不硬塞品牌。\n"+
			"%s"+
			"   - 排版硬规范：每个自然段首行缩进 2 个全角中文空格（　　），段与段之间严格单换行 \\n，严禁空行（\\n\\n）。\n"+
			"4. `overlay_headline`：6～12 字封面主花字；`overlay_tags`：2～3 个 2～5 字短标签。\n\n"+
			"请严格只输出如下 JSON 对象：\n"+
			`{"title":"","alt_titles":["",""],"body_text":"","overlay_headline":"","overlay_tags":["",""]}`,
		arch.SlotIndex,
		arch.SlotIndex,
		arch.Code,
		arch.Name,
		arch.TitleAngle,
		arch.CopyFocus,
		backConstraint,
		seasonContext,
		visualFactsContext,
		siblingDedupContext,
		factText,
		bodyStructureRule,
	)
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

	cmd := exec.CommandContext(ctx, "python3", scriptPath, "lint-json", "--json-stdin")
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
	trimmed := strings.TrimSpace(strings.TrimLeft(line, " \t　"))
	if trimmed == "" || reJdBulletPrefix.MatchString(trimmed) {
		return trimmed
	}
	return "　　" + trimmed
}

// normalizeJdSeedBodyParagraphs 将单行、粘连分点或含多余空格的种草正文归一化为「自然段首行缩进两字符（　　）+ 段间单换行不空行」文本。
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
		s = strings.ReplaceAll(s, " ", "")
		s = strings.TrimRight(s, "。.")
	}
	return strings.TrimSpace(s)
}

func isJdCopyTitleCompliant(t string) bool {
	s := strings.TrimSpace(t)
	if s == "" || strings.ContainsAny(s, " ,!?.|") || strings.HasSuffix(s, "。") {
		return false
	}
	n := utf8.RuneCountInString(s)
	if n < 12 || n > 20 {
		return false
	}
	if n >= 16 && !strings.ContainsAny(s, "，｜：！；、") {
		return false
	}
	return true
}

func splitLongJdTitleForCompliance(t string) string {
	s := normalizeJdCopyPunctuation(jdCopyBannedTextReplacer.Replace(t), true)
	runes := []rune(s)
	if len(runes) < 16 || len(runes) > 20 || strings.ContainsAny(s, "，｜：！；、") {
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
	var skillPrompt string
	var copySkill *model.CenterSkill
	if copySkillID > 0 {
		skillPrompt = s.resolveJdGraphicSkillPrompt(copySkillID)
		if sk, err := s.store.GetCenterSkill(copySkillID); err == nil && sk != nil {
			copySkill = sk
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
	mvMeta := map[string]any{
		"verified_views": mv.VerifiedViews,
		"has_side":       mv.HasSide,
		"has_back":       mv.HasBack,
	}
	catJoined := strings.TrimSpace(strings.Trim(strings.Join([]string{sku.CatL1, sku.CatL2, sku.CatL3}, "/"), "/"))

	backConstraint := "已核实包含背面视角，仅可描述图中真实可见细节。"
	if !mv.HasBack {
		backConstraint = "【铁律：has_back=false】当前商品无背面实证，且 4 张成图不含背面视图；全篇标题、正文与花字严禁出现任何后背印花、背面图案、后贴袋或背部剪裁描写！"
	}

	now := time.Now()
	seasonContext := buildJdCurrentSeasonContext(now)
	visualFactsContext := buildJdCopyVisualFactsContext(mv, productVisualFacts, envVisualFacts)
	siblingPosts, siblingDedupContext := s.collectJdSkuSiblingCopyContext(sku, arch.SlotIndex)

	bodyStructureRule := "3. `body_text`：80～250 字（冲优黄金甜区 125～180 字），全角中文标点，**必须写成 2～3 个自然口语短段落（每段首行缩进 2 个全角中文空格 `　　`，段间单换行 `\\n` 不空行）**：①真实生活切片切入（不硬塞品牌） → ②第 2 段只抓 2～3 个成图可见细节写透真实体验（禁报零件菜名、禁“压手/走线密实”等报告词） → ③真实穿后感或留用感受自然收尾（严禁客服报身高体重拍大一码与擦洗说教，严禁“都能兼顾”尾巴）。**严禁使用「· 小标题｜」说明书式分点**，严禁连续 9 字照抄商详原文。\n"
	if isJdBulletStyleCategory(sku, arch.SlotIndex) {
		bodyStructureRule = "3. `body_text`：80～250 字（冲优黄金甜区 125～185 字），全角中文标点，首段自然场景切入（首行 `　　` 缩进），单换行 `\\n` 后使用 2～3 条精炼的「· 记忆锚点｜核实参数 + 真实体感」分点（单条一行），末段用个人真实使用体会（首行 `　　` 缩进）单换行收尾，段间不空行，严禁连续 9 字照抄商详原文。\n"
	}

	sysPrompt := strings.TrimSpace(skillPrompt) + "\n\n你现在是京东真实素人穿搭/生活买家笔记作者（非电商客服、非广告文案）。请严格对照传入的 4 张 3:4 实拍成图、《当前发帖时令锁》、《已核实视觉外观与场景事实》与《商品事实锚点》，做到：1) 标题 12～15 字用单句，16～20 字必须用中文逗号或｜拆双分句，以生活体感+颜色款型自然表达，**绝不生硬植入品牌名**；2) 同商品多篇必须错开标题前 5 字开头词与正文首句角度；3) 严格对齐当前真实季节与月份，忽略商详“26春季新品”等货盘批次词；4) 每段首行缩进 2 个全角中文空格（　　），段间单换行不空行；5) 严禁使用“实测/扛风/不透寒/压手/走线密实/辨识度高”等营销品控腔，除明确分配的 Slot 5 外绝不在末尾硬写身高体重码数与湿纸巾保养说教。内部思考请高度精炼（不超过150字，不要用英文逐张复述画面背景），直接快速输出纯 JSON，不要任何 Markdown 代码块以外的解释文字。"
	baseUserPrompt := s.buildJdCopyBaseUserPrompt(copySkill, arch, backConstraint, seasonContext, visualFactsContext, siblingDedupContext, factTextForPrompt, bodyStructureRule)

	lintScript := s.findJdCopyLintScriptPath(copySkill)
	var draft jdCopyDraftOutput
	var lastReport *jdCopyLintReport
	currentPrompt := baseUserPrompt

	for attempt := 0; attempt <= 1; attempt++ {
		callModel := copywritingModel
		if attempt > 0 && !strings.EqualFold(callModel, "gemini-4-argon") && s.isJdAiModelReady("gemini-4-argon") {
			// 若首轮思考型模型因推理过长被截断返回空 JSON 且 gemini-4-argon 有可用站点，次轮自动切至非长思考 VLM 兜底直出 JSON
			callModel = "gemini-4-argon"
		}
		resp, err := aigateway.InvokeMultimodalChat(ctx, s.store, aigateway.ChatInvokeRequest{
			Model:        callModel,
			SystemPrompt: sysPrompt,
			Prompt:       currentPrompt,
			Images:       panelDataURIs,
			MaxTokens:    12288,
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
			if attempt >= 1 {
				return nil, nil, baseUserPrompt, errors.New("文案模型未返回合法 JSON 稿件")
			}
			currentPrompt = baseUserPrompt + "\n\n【格式纠偏】上一次输出未能解析为合法 JSON，请严格仅输出合法 JSON 对象。"
			continue
		}

		draft.Title = strings.TrimSpace(draft.Title)
		draft.BodyText = normalizeJdSeedBodyParagraphs(draft.BodyText)
		if draft.Title == "" || draft.BodyText == "" {
			if attempt >= 1 {
				return nil, nil, baseUserPrompt, errors.New("生成的种草标题或正文为空")
			}
			currentPrompt = baseUserPrompt + "\n\n【完整性纠偏】title 与 body_text 均不能为空，请重新输出完整 JSON。"
			continue
		}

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
		if len(rep.Errors) > 0 && attempt == 0 {
			// 若命中违禁词、字数超限或同 SKU 标题撞前缀，自动带 AutoFixPrompt 触发一次定向自愈重写
			fixPrompt := strings.TrimSpace(rep.AutoFixPrompt)
			if fixPrompt == "" {
				fixPrompt = "请修复以下质检错误并严格输出合法 JSON：\n- " + strings.Join(rep.Errors, "\n- ")
			}
			currentPrompt = baseUserPrompt + "\n\n" + fixPrompt + fmt.Sprintf("\n\n【上轮待修改原稿】\ntitle: %s\nbody_text: %s", draft.Title, draft.BodyText)
			continue
		}
		break
	}

	return &draft, lastReport, baseUserPrompt, nil
}
