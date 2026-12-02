package main

import (
	"crypto/sha256"
	"encoding/hex"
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

## 二、标题标准（12～20 字，推荐 13～18 字）
1. 空格不算断句，严禁用空格代替标点；单句短标题无需强拆，双分句必须使用标准中文标点或全角「｜」。
2. 禁功效夸大词：救星、妈生底色、根源击退、消肿、样样行、弯道超车、第一、最、国家级等；功效词必须与商详备案 100% 一致。
3. 剔除过期节日、过期价、反季词（大型节日如新年最多提前 1 个月预热）；避开「冬日治愈(日治)/宝藏独立(藏独)」等跨词连读。
4. 五赛道标题公式：
   - 服饰：[季节/身材痛点] + [单品] + [显瘦/百搭效果]
   - 3C数码：[设备/场景] + [技巧/实测点] + [效率收益]
   - 商超美食：[食材特点] + [做法/场景] + [食欲感]
   - 美妆个护：[肤质/季节痛点] + [合规用法] + [真实肤感]
   - 家居母婴：[家庭成员/空间痛点] + [产品细节] + [省心感受]

## 三、正文文案标准（80～250 字，推荐 110～210 字）
1. 必加中文标点符号（无标点直接判低质）。
2. 严禁照抄商详/说明书原文；尺寸、厚度、重量、成分等参数 100% 核对商详（如 1.5mm 不可写 1.4mm，低脂不可写全脂）。
3. 去 AI 味三段式：①真实生活痛点切入（1~2句）→ ②2~4点摸得着/用得上的实物细节分点（结合实拍图细节）→ ③尺码/火候/实用贴士收尾（1~2句）。严禁「姐妹们/按头安利/闭眼冲/用过都说真香/质量杠杠的/总而言之」等套话。
4. 专项必填：3C 摄影作品必注器材型号 + 光圈参数；商超菜谱必写原材料→备菜→烹饪→成品 4 步及配料分量/时长；宠物食品可合规写商详营养消化表现（禁兽药治病）；生鲜水果严禁「抗氧化、延缓衰老、降胆固醇、保护视力、增强记忆力」等医疗保健功效。

## 四、图片规格与 12 条 QC 门禁
1. 数量与画幅：每篇 3～20 张（推荐 4～8 张），统一 1440×1920 px（3:4 竖图，≥1080P），四周预留 8%～10% 安全边距，人物出镜达时尚度「中高/高」。
2. 零盗用与专项：严禁直接用/抠商详图及借用商详模特/背景/穿搭；Apple 机身无遮挡零截断且禁他牌对比；电视/显示器屏幕严禁出现影视剧画面；组图步骤顺序与文案一致。`

func copySkillPackageFiles(srcRoot, dstDir string) ([]model.SkillFileEntry, string, error) {
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, "", err
	}
	relPaths := []string{
		"SKILL.md",
		"scripts/jd_copy_lint.py",
		"resources/jd_banned_lexicon.json",
		"references/category-copy-playbook.md",
		"references/banned-words-and-compliance.md",
	}
	entries := make([]model.SkillFileEntry, 0, len(relPaths))
	var skillPrompt string
	for _, rel := range relPaths {
		srcFile := filepath.Join(srcRoot, filepath.FromSlash(rel))
		data, err := os.ReadFile(srcFile)
		if err != nil {
			return nil, "", fmt.Errorf("读取技能文件失败 %s: %w", srcFile, err)
		}
		dstFile := filepath.Join(dstDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dstFile), 0o755); err != nil {
			return nil, "", err
		}
		if err := os.WriteFile(dstFile, data, 0o644); err != nil {
			return nil, "", err
		}
		sum := sha256.Sum256(data)
		entries = append(entries, model.SkillFileEntry{
			Path:   rel,
			Size:   int64(len(data)),
			Sha256: hex.EncodeToString(sum[:8]),
		})
		if rel == "SKILL.md" {
			rawStr := string(data)
			// 剥离 YAML frontmatter，保留完整可执行 Markdown 指令
			if strings.HasPrefix(rawStr, "---") {
				if endIdx := strings.Index(rawStr[3:], "\n---"); endIdx >= 0 {
					rawStr = strings.TrimSpace(rawStr[3+endIdx+4:])
				}
			}
			skillPrompt = rawStr
		}
	}
	return entries, skillPrompt, nil
}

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

	// 3. 幂等写入 jd-seed-copywriting 技能包（center_skills）
	var existingSkillID int64
	if skills, sErr := st.ListCenterSkills(); sErr == nil {
		for _, sk := range skills {
			if sk.SkillCode == "jd-seed-copywriting" {
				existingSkillID = sk.ID
				break
			}
		}
	}
	rawSkillDir := filepath.Join(st.DataDir(), "skills", "jd-seed-copywriting")
	absSkillDir, err := filepath.Abs(rawSkillDir)
	if err != nil {
		log.Fatalf("解析技能绝对路径失败: %v", err)
	}
	entries, skillPrompt, err := copySkillPackageFiles(*skillSrc, absSkillDir)
	if err != nil {
		log.Fatalf("复制技能文件包失败: %v", err)
	}
	skillID, err := st.SaveCenterSkill(model.CenterSkill{
		ID:                existingSkillID,
		SkillCode:         "jd-seed-copywriting",
		Name:              "标题文案生成",
		ScopeType:         "project",
		ProjectKeys:       []string{"jd_graphic"},
		Version:           "1.0.0",
		Description:       "根据商品名称、规格参数与生成后的3:4种草组图，生成符合京东SOP的12~20字高CTR标题、80~250字去AI味三段式正文及安全区花字，并执行8层违禁词与跨词连读合规质检。",
		TriggerDesc:       "当需要为京东图文SKU根据商品名称、参数和生成后图片撰写标题与种草正文、优化去AI味表达或检查违禁词时自动激活",
		AutoInvoke:        true,
		PromptContent:     skillPrompt,
		LinkedMaterialIDs: []int64{matID},
		BuiltinTools:      []string{"search_ai_database", "run_skill_script"},
		Capabilities:      []string{"multimodal", "skill_agent", "ai_databank"},
		StorageDir:        absSkillDir,
		Files:             entries,
		Enabled:           true,
		UpdatedBy:         *actor,
	})
	if err != nil {
		log.Fatalf("挂载 jd-seed-copywriting 技能失败: %v", err)
	}
	if err := st.UpdateCenterSkillEnv(
		skillID,
		"ready",
		"",
		"Python 3 标准库合规脚本（scripts/jd_copy_lint.py）校验就绪，零外部依赖；仅限京东图文项目隔离调用。",
		[]model.SkillToolSpec{{Kind: "bin", Name: "python3"}},
	); err != nil {
		log.Fatalf("更新技能运行环境状态失败: %v", err)
	}
	fmt.Printf("✅ 已幂等挂载京东图文标题文案 Skill（ID=%d, SkillCode=jd-seed-copywriting, 文件数=%d, 目录=%s, 状态=ready）\n", skillID, len(entries), absSkillDir)

	filterSkillID, fErr := server.EnsureBuiltinCenterSkills(st, *actor)
	if fErr != nil {
		log.Fatalf("挂载 jd-smart-image-filter 技能失败: %v", fErr)
	}
	fmt.Printf("✅ 已幂等挂载智能筛图 Skill（ID=%d, SkillCode=jd-smart-image-filter, 范围=jd_graphic/jd_video, 状态=ready）\n", filterSkillID)
}
