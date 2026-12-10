package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/server"
	"meituan-novel-backend/internal/store"
)

type lexiconDoc struct {
	SopHighFreqTraps    map[string]string `json:"sop_high_freq_traps"`
	CrossWordSubstrings []struct {
		Sub string `json:"sub"`
	} `json:"cross_word_substrings"`
	AdLawAbsolutes struct {
		Words []string `json:"words"`
	} `json:"ad_law_absolutes"`
	MedicalAndEfficacyBanned struct {
		HardBanned          []string `json:"hard_banned"`
		CosmeticsOverreach  []string `json:"cosmetics_overreach"`
		FoodHealthOverreach []string `json:"food_health_overreach"`
	} `json:"medical_and_efficacy_banned"`
	PlatformAndNegativeBanned struct {
		CompetitorsAndDiversion []string `json:"competitors_and_diversion"`
		NegativeTrolling        []string `json:"negative_trolling"`
	} `json:"platform_and_negative_banned"`
	SuperstitionAndRedshieldExtra []string `json:"superstition_and_redshield_extra"`
	AiCliches                     []string `json:"ai_cliches"`
	ForbiddenCategoriesKeywords   []string `json:"forbidden_categories_keywords"`
}

func loadForbiddenWordsCSV(lexiconPath string) (string, int, error) {
	raw, err := os.ReadFile(lexiconPath)
	if err != nil {
		return "", 0, err
	}
	var doc lexiconDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", 0, err
	}
	seen := make(map[string]bool)
	words := make([]string, 0, 512)
	addWord := func(w string) {
		t := strings.TrimSpace(w)
		if t == "" {
			return
		}
		// 跳过带括号注释类词条，防止字面匹配失效或误伤
		if strings.ContainsAny(t, "（）()") {
			return
		}
		key := strings.ToLower(t)
		if !seen[key] {
			seen[key] = true
			words = append(words, t)
		}
	}

	for k := range doc.SopHighFreqTraps {
		addWord(k)
	}
	for _, it := range doc.CrossWordSubstrings {
		addWord(it.Sub)
	}
	for _, w := range doc.AdLawAbsolutes.Words {
		addWord(w)
	}
	for _, w := range doc.MedicalAndEfficacyBanned.HardBanned {
		addWord(w)
	}
	for _, w := range doc.MedicalAndEfficacyBanned.CosmeticsOverreach {
		addWord(w)
	}
	for _, w := range doc.MedicalAndEfficacyBanned.FoodHealthOverreach {
		addWord(w)
	}
	for _, w := range doc.PlatformAndNegativeBanned.CompetitorsAndDiversion {
		addWord(w)
	}
	for _, w := range doc.PlatformAndNegativeBanned.NegativeTrolling {
		addWord(w)
	}
	for _, w := range doc.SuperstitionAndRedshieldExtra {
		addWord(w)
	}
	for _, w := range doc.AiCliches {
		addWord(w)
	}
	for _, w := range doc.ForbiddenCategoriesKeywords {
		addWord(w)
	}

	sort.Strings(words)
	return strings.Join(words, "，"), len(words), nil
}

const sopFullMaterialContent = `# 京东商品种草图文项目需求与执行 SOP（全量精炼版）

## 一、全局硬指标与禁做红线
1. SKU 挂载与产能：1 篇仅挂 1 个 SKU；1 个 SKU 最多生成 5 篇内容，严禁 5 篇同一创作方向/雷同角度。
2. 套装与关联商品：商卡/标题/文案为套装时，组图必须展示全套单品；封面核心品必须在 SKU 内。
3. 对比类边界：严禁拔草/吐槽；严禁跨品牌对比；仅可做同品牌不同型号客观对比（Apple 例外，禁任何他牌同框）。
4. 全面禁做类目：内衣类（禁上身）、蓝帽保健品、国药准字药品、一二三类医疗器械（普通健康周边仅可写生活体验）。

## 二、标题标准（12～20 字，推荐 13～17 字）
1. 12～15 字用紧凑单句，16～20 字必须用标准中文标点或全角「｜」拆双分句；严禁用空格断句、半角标点或句尾句号。
2. 服饰/家居/美食默认不生硬植入品牌名（3C 型号/相机器材/IP 联名编号可按事实自然提及）；禁功效夸大词与品控广告腔；功效词必须与商详备案 100% 一致。
3. 剔除过期节日、过期价与反季词（忽略商详“26春季新品”等货盘批次词）；避开「冬日治愈(日治)/宝藏独立(藏独)」等跨词连读。

## 三、正文文案标准（80～250 字，推荐 125～180 字）
1. 必加全角中文标点；所有自然段顶格对齐无首行缩进，段间单换行 \n 严禁空行；严禁连续 9 字照抄商详，数值参数 100% 核对商详与成图可见性。
2. 结构分流：穿戴/配饰/美妆/家居（Slot 1～4）用 2～3 个紧凑自然口语短段（禁用分点与客服选码/洗护尾巴）；3C/户外照明工具/4 步菜谱/多件套/Slot 5 用自然段开篇 + 2～3 条「· 记忆锚点｜核实参数 + 真实体感」+ 自然收尾。严禁营销套话与未出镜脑补。
3. 专项必填：3C 摄影必注器材型号 + 光圈；商超菜谱必齐 4 步及分量时长；宠物食品可合规写商详营养消化表现（禁兽药治病）；生鲜水果禁医疗保健功效。

## 四、图片规格与视觉门禁
1. 数量与画幅：每篇 3～20 张（自动生产标准 4 张），3:4 竖图（1440×1920，≥1080P），四周留 8%～10% 安全边距，禁 AI 直出大段花字。
2. 零盗用与专项：严禁直接用/抠商详原图；纯素面禁标、缺背禁拍禁写；Apple 机身完整无遮挡且禁他牌对比；电视/显示器屏幕严禁影视剧画面。`

func main() {
	dbPath := flag.String("db", "", "SQLite 数据库路径（默认自动定位主库）")
	databaseURL := flag.String("database-url", "", "PostgreSQL 连接串")
	skillSrc := flag.String("skill-dir", filepath.Join(os.Getenv("HOME"), ".gemini/config/skills/jd-seed-copywriting"), "jd-seed-copywriting 技能目录")
	actor := flag.String("actor", "金卓", "更新人名称")
	flag.Parse()

	cfg := store.RuntimeConfig(*dbPath, *databaseURL)
	st, err := store.NewWithConfig(cfg)
	if err != nil {
		log.Fatalf("打开平台数据库失败: %v", err)
	}
	defer st.Close()

	lexiconPath := filepath.Join(*skillSrc, "resources", "jd_banned_lexicon.json")
	forbiddenCSV, wordCount, err := loadForbiddenWordsCSV(lexiconPath)
	if err != nil {
		log.Fatalf("加载违禁词库失败: %v", err)
	}

	// 1. 保存 jd_graphic 完整 SOP 业务规则
	ruleCfg := model.BizRuleConfig{
		BizLine:                "jd_graphic",
		MinImageCount:          3,
		MaxImageCount:          20,
		MinTitleWords:          12,
		MaxTitleWords:          20,
		MinBodyWords:           80,
		MaxBodyWords:           250,
		MaxPostsPerSku:         5,
		ForbidTitleSpaceBreak:  true,
		RequireBodyPunctuation: true,
		EnableCrossWordScan:    true,
		RequireSkuId:           true,
		EnableDatabankDedup:    true,
		ForbiddenWords:         forbiddenCSV,
		UpdatedBy:              *actor,
	}
	if err := st.SaveBizRuleConfig(ruleCfg); err != nil {
		log.Fatalf("保存 jd_graphic 业务规则失败: %v", err)
	}
	fmt.Printf("✅ 已更新 jd_graphic 业务规则：实拍图 %d~%d 张，标题 %d~%d 字(禁空格断句)，正文 %d~%d 字(必加标点)，单SKU ≤ %d 篇，SKU必填，底库强排重+跨词连读开启，违禁词 %d 个\n",
		ruleCfg.MinImageCount, ruleCfg.MaxImageCount,
		ruleCfg.MinTitleWords, ruleCfg.MaxTitleWords,
		ruleCfg.MinBodyWords, ruleCfg.MaxBodyWords,
		ruleCfg.MaxPostsPerSku, wordCount)

	// 2. 幂等写入京东图文 SOP 知识库文档（center_materials）
	var existingMatID int64
	if mats, mErr := st.ListCenterMaterials(); mErr == nil {
		for _, m := range mats {
			if m.AssetCode == "jd-graphic-sop-full" {
				existingMatID = m.ID
				break
			}
		}
	}
	matID, err := st.SaveCenterMaterial(model.CenterMaterial{
		ID:          existingMatID,
		AssetCode:   "jd-graphic-sop-full",
		Title:       "京东商品种草图文项目需求与执行SOP（全量精炼版）",
		ScopeType:   "project",
		ProjectKeys: []string{"jd_graphic"},
		Category:    "SOP作业规范",
		Tags:        "京东图文,SOP,标题标准,正文三段式,违禁词,跨词连读,3:4竖图",
		Summary:     "包含全局禁做红线、12~20字标题与断句铁律、80~250字去AI味三段式正文、功效白名单、违禁词与跨词连读避坑及12条QC清单。",
		Content:     sopFullMaterialContent,
		FullText:    sopFullMaterialContent,
		UpdatedBy:   *actor,
	})
	if err != nil {
		log.Fatalf("写入 SOP 知识库资产失败: %v", err)
	}
	fmt.Printf("✅ 已幂等挂载 SOP 知识库资产（ID=%d, AssetCode=jd-graphic-sop-full）\n", matID)

	// 3. 统一委托 EnsureBuiltinCenterSkills 幂等挂载全部 7 大内置京东技能（杜绝旧版硬编码版本与缺失 jd_video 授权）
	firstSkillID, fErr := server.EnsureBuiltinCenterSkills(st, *actor)
	if fErr != nil {
		log.Fatalf("挂载平台内置京东 7 大技能失败: %v", fErr)
	}
	fmt.Printf("✅ 已幂等挂载全部 7 大内置京东项目 Skill（首技能 ID=%d，版本与项目授权以 builtin_skills 为唯一真源）\n", firstSkillID)
}
