package server

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"meituan-novel-backend/internal/model"
	"meituan-novel-backend/internal/store"
)

//go:embed builtin_skills/jd-graphic-prompt-orchestrator/SKILL.md
var jdGraphicPromptOrchestratorEmbeddedSkillMD string

//go:embed builtin_skills/jd-graphic-prompt-orchestrator/resources/default_assets.json
var jdGraphicPromptOrchestratorEmbeddedAssetsJSON string

//go:embed builtin_skills/jd-graphic-prompt-orchestrator/scripts/prompt_orchestrator.py
var jdGraphicPromptOrchestratorEmbeddedScriptPy string

const (
	// SkillCodeJdSeedCopywriting 京东种草标题与文案生成 Skill 编码（仅限 jd_graphic）
	SkillCodeJdSeedCopywriting = "jd-seed-copywriting"
	// SkillCodeJdSmartImageFilter 京东商品池智能筛图 Skill 编码（仅限 jd_graphic、jd_video）
	SkillCodeJdSmartImageFilter = "jd-smart-image-filter"
	// SkillCodeJdProductMultiview 京东商品 16:9 多视图生成 Skill 编码（仅限 jd_graphic、jd_video）
	SkillCodeJdProductMultiview = "wupin-duoshitu"
	// SkillCodeJdGraphicPromptOrchestrator 京东图文 Prompt 编排与视觉资产联动 Skill 编码（仅限 jd_graphic）
	SkillCodeJdGraphicPromptOrchestrator = "jd-graphic-prompt-orchestrator"
)

var jdSmartImageFilterAllowedProjects = []string{"jd_graphic", "jd_video"}

const jdSmartImageFilterSkillMarkdown = "---\n" +
	"name: 智能筛图\n" +
	"description: 对照 SKU 事实锚点核验候选商品图，严格执行唯一同色锁并剔除场景海报与杂图，优选纯净同款主图供下游生图。\n" +
	"when_to_use: 当需要对京东图文或京东视频项目的商品候选图执行唯一同色核验、非商品杂图清零、主图优选或校验筛图 JSON 结果时自动激活\n" +
	"builtin_tools: [run_skill_script]\n" +
	"system_bins: [python3]\n" +
	"---\n\n" +
	"# 京东商品池智能筛图技能（jd-smart-image-filter v2.0.0）\n\n" +
	"## 角色定位与下游服务目标\n\n" +
	"你是京东电商 SKU 商品图精准质检专家（服务于「京东图文」与「京东视频」项目）。你的裁决结果直接决定下游『16:9 物品多视图档案板』生图质量。\n" +
	"你将收到一张按 `#1` 到 `#N` 编号拼合的候选网格图（绿色角标为当前 SKU 规格槽位采集图，红色角标为主图轮播图）以及《事实锚点》。你必须确保最终 `keep=true` 的每一张图都严格忠于当前 SKU 唯一颜色、唯一款型且主主体轮廓完整清晰。\n\n" +
	"## 五条核心裁决铁律（不可违背）\n\n" +
	"1. **【唯一同色锁 · 严禁异色与同衣架/小件配饰多色串图】**：\n" +
	"   - 以绿色角标（SKU 规格图）与《事实锚点》锁定的颜色/花色为唯一真值。凡同构图/同衣架/同模特但颜色或图案不同的图片（如目标为黑色，图中为军绿/米白/卡其；或一张图同时摆出多色合集），一律判 `keep=false`，`reason` 写明 `\"异色/多色合集串图\"`。\n" +
	"   - **小件配饰上身实拍专项严查**：当商品为冷帽/针织帽/渔夫帽、手套、鞋靴等小件配饰时，必须聚焦核查模特**头上所戴帽子、手上所戴手套或脚上所穿鞋履**自身的主色与纹理是否与主图及《事实锚点》一致，严禁被模特上身陪衬外套干扰而放行异色 SKU 图（如主图米白帽却放行黑帽上身图）。\n" +
	"2. **【废除场景海报保留规则 · 严剔非商品主体氛围图】**：\n" +
	"   - 废除旧版“保留实拍使用场景”规则。凡夜景街景、强光束/霓虹氛围海报、人物背影/半身氛围抓拍且商品占比不足 40% 或主体边缘被遮挡的图，一律判 `keep=false`（`\"非纯净主体氛围海报\"`）。\n" +
	"3. **【严剔局部碎布角/图标拼贴与促销尺码杂图】**：\n" +
	"   - 无法辨认商品整体结构轮廓的局部折布角+卖点图标拼贴图、满屏大字报、纯尺码参数表、质检报告截图、非本品赠品凑单图，一律判 `keep=false`。\n" +
	"4. **【严抓异款与规格参数冲突】**：\n" +
	"   - 核对版型、领型、容量、接口、件数与《事实锚点》是否冲突（即便该图带绿色角标亦须果断剔除）。\n" +
	"5. **【仅留同款清晰主体与真实微距，零合格必转人工回捞】**：\n" +
	"   - 仅当图片清晰呈现当前 SKU 同色同款正面、侧面、背面整件轮廓或真实无大字遮挡的工艺/材质微距时判 `keep=true`，并择优选出唯一 `1` 张正面清晰整图设为 `role=\"primary\"`，其余设为 `role=\"detail\"`。\n" +
	"   - **严禁强行保底**：若整组无任何同时满足同色同款且主体完整的图，必须全部判为 `keep=false`（转入「人工回捞池」）。\n\n" +
	"## 结构化输出契约\n\n" +
	"请保持思考简洁，严格只输出纯 JSON 对象，不要附加任何 Markdown 解释文字：\n\n" +
	"```json\n" +
	"{\"summary\":\"一句话总结筛图结果\",\"items\":[{\"index\":1,\"keep\":true,\"role\":\"primary\",\"reason\":\"12字以内理由\"}]}\n" +
	"```\n"

const jdSmartImageFilterCategoryRefMarkdown = "# 分品类候选图甄别细则与高频反例（v2.0 多视图纯净输入规范）\n\n" +
	"## 1. 服饰内衣 / 鞋靴箱包 / 运动户外\n" +
	"- **唯一同色与单件主体锁**：严格对齐《事实锚点》颜色名与绿色 SKU 首图色相；同衣架/同模特摆拍的兄弟色串图、一图多色平铺合集图全部剔除。\n" +
	"- **剔除氛围场景与局部碎布图**：夜景路灯/光束抓拍、远景人物背影氛围图、只拍一角布料叠放图标卖点字的拼贴图，一律判 `keep=false`，以免污染下游多视图结构与版型还原。\n" +
	"- **保留范围**：平铺/挂拍/无杂乱遮挡的正面、背面、侧面同色整衣图及清晰五金/车线/拉链微距；纯尺码对照表、水洗标全屏图剔除。\n\n" +
	"## 2. 3C 数码 / 家用电器 / 电脑办公\n" +
	"- **接口、屏幕尺寸与套装件数**：重点核对海报字样与实物接口（Type-C vs Lightning、单机 vs 套装、14 英寸 vs 16 英寸、有线 vs 蓝牙三模）。\n" +
	"- **外观配色冲突与大字报海报**：机身色相不符（如深空灰 vs 银色）或满屏参数卖点大字覆盖实物的图片一律剔除，仅保留白底/纯底净拍多角度与真实接口/面板特写。\n\n" +
	"## 3. 美妆护肤 / 个护健康 / 母婴宠粮\n" +
	"- **容量克重与包装规格**：核对瓶身丝印容量（50ml 正装 vs 15ml 小样、单瓶 vs 双支礼盒、1 段 vs 3 段）。\n" +
	"- **色号与纯文字对比图**：口红、粉底等核对色号一致；纯皮肤测试图表或大字承诺海报剔除，保留干净瓶身正反侧拍与真实质地特写。\n"

const jdSmartImageFilterValidatorPy = `#!/usr/bin/env python3
"""校验并归一化智能筛图 JSON 裁决结果（Python 3 纯标准库，零外部依赖）。"""
import json
import sys


def validate_decision(raw_text: str, total_slots: int = 0) -> dict:
    text = (raw_text or "").strip()
    start = text.find("{")
    end = text.rfind("}")
    if start >= 0 and end > start:
        text = text[start : end + 1]
    data = json.loads(text)
    if not isinstance(data, dict):
        raise ValueError("裁决结果必须是 JSON 对象")
    items = data.get("items")
    if not isinstance(items, list) or not items:
        raise ValueError("items 必须是非空数组")

    primary_seen = False
    normalized = []
    for raw in items:
        if not isinstance(raw, dict):
            continue
        idx = int(raw.get("index", 0))
        if idx < 1 or (total_slots > 0 and idx > total_slots):
            continue
        keep = bool(raw.get("keep", False))
        role = str(raw.get("role") or "").strip().lower()
        if not keep:
            role = ""
        elif role == "primary":
            if primary_seen:
                role = "detail"
            else:
                primary_seen = True
        else:
            role = "detail"
        reason = str(raw.get("reason") or "").strip()[:24]
        normalized.append({"index": idx, "keep": keep, "role": role, "reason": reason})

    if keep_items := [it for it in normalized if it["keep"]]:
        if not any(it["role"] == "primary" for it in keep_items):
            keep_items[0]["role"] = "primary"

    return {
        "valid": True,
        "summary": str(data.get("summary") or "").strip(),
        "keptCount": sum(1 for it in normalized if it["keep"]),
        "rejectedCount": sum(1 for it in normalized if not it["keep"]),
        "salvage": all(not it["keep"] for it in normalized),
        "items": normalized,
    }


def main() -> None:
    payload = sys.stdin.read() if not sys.argv[1:] else " ".join(sys.argv[1:])
    if not payload.strip():
        payload = '{"summary":"自检示例","items":[{"index":1,"keep":true,"role":"primary","reason":"同款正面主图"}]}'
    result = validate_decision(payload)
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    main()
`

const jdProductMultiviewSkillMarkdown = "---\n" +
	"name: 商品多视图生成\n" +
	"description: 基于 1～10 张同款商品图剥离模特与杂物，按实证视角生成纯白底 16:9 高清商业多视图与工艺材质档案板。\n" +
	"when_to_use: 当需要为京东商品生成 16:9 多视图（正/侧/背视图 + 工艺微距 + 材质纹理档案板）时自动激活\n" +
	"builtin_tools: [run_skill_script]\n" +
	"system_bins: [python3]\n" +
	"---\n\n" +
	"# 物品多视图生成规范（wupin-duoshitu）\n\n" +
	"## 核心铁律\n" +
	"1. **纯白底与 16:9 画幅锁死**：固定 16:9 横版（4K `3840x2160`），背景严格保持 `#FFFFFF` 纯白色商业展板底，上区（约 58% 高度）展示商品视角，下区（约 42% 高度）展示左组结构细节微距与右组材质纹理微距。\n" +
	"2. **零脑补实证锁与缺背禁造背面**：只还原参考图中真实存在的结构、颜色、版型、拉链、纽扣、口袋与图案；若参考图无背面图（`hasBack=false`），严禁凭空编造背面视图或虚构后贴袋/背标，必须采用正面+侧面双视图或单一正面主视图。\n" +
	"3. **商品本体固有 Logo/标识 1:1 原位保真（严禁误擦）**：即使类目台账标注为「无品牌」或处于无字净板模式，只要商品实物表面（如左胸、袖臂、鞋舌、包面、机身、瓶身）带有刺绣、印花、丝印、织唛或金属铭牌 Logo，必须在主视图按原位置、原颜色与原比例忠实保留，绝不可当成展板文字或平台水印抹除成纯色素面；微小低清标识仅在主视图原比例保留、不强行放大猜笔画。\n" +
	"4. **默认净身立体单品**：自动剥离模特人物、人手、衣架、杂乱背景与外部平台促销贴纸水印，还原为饱满自然的 3D 隐形支撑立体单品。\n" +
	"5. **默认展板排版层无字净板防串字**：默认 `labelMode=none`（展板空白处零排版文字与框线，仅保留商品本体固有 Logo），避免展板标题/标尺文字干扰下游 3:4 种草生图；仅在显式请求 `labelMode=zh` 时输出不加粗细体宋体纯汉字短标签。\n"

const jdProductMultiviewPromptTemplate = "Scene: 一张 16:9 横版高清商业商品多视图与工艺细节展示板（{resolution_text}），{canvas_divider_rule}，柔和均匀漫射棚拍照明，物品底部仅保留极轻柔自然接触阴影，四周留白呼吸感充足。\n\n" +
	"Subject: 基于上传的 {ref_count} 张商品参考图呈现同一件核心商品【{item_name}】。参考图映射：{ref_mapping_text}。{wearer_instruction} 核心外观与色彩事实严格锁定：{colors_fact}；{structure_fact}；{materials_fact}。{logo_fact_sentence}{absent_fact_sentence}{missing_back_subject_rule} 所有视图与特写框中的商品款型、比例、配色、配件位置与面料肌理保持 100% 统一，商品本体表面原有的刺绣/印花/丝印/织唛/金属铭牌等品牌标志与装饰图案必须在对应视角按原图位置、配色与原始比例 1:1 忠实保留（严禁擦除或遗漏），同时严禁在纯素面无标处凭空编造未见品牌标志或未见抽绳、拉链、口袋、纽扣、分割线。\n\n" +
	"Important Details:\n上区（占画布高度约 58%）：\n{top_title_instruction}\n{upper_views_block}\n\n" +
	"{lower_section_header}\n左组（约占宽度 {left_width_pct}）：{detail_title_instruction}\n{detail_layout_block}\n\n" +
	"右组（约占宽度 {right_width_pct}）：{texture_title_instruction}\n{texture_layout_block}\n\n" +
	"Use Case: {use_case_text}\n\n" +
	"Constraints:\n" +
	"- 严格保持 16:9 横版构图，所有主体完整入画不裁切边缘。\n" +
	"- 全图背景严格保持 #FFFFFF 纯白色；{typography_constraint}\n" +
	"- {logo_constraint}\n" +
	"- {absent_constraint}\n" +
	"- {wearer_constraint}\n" +
	"- {text_constraint}\n" +
	"- {missing_back_constraint}\n" +
	"- 严禁出现任何暖黄米灰底色、灰暗底角、引导箭头、虚线连线、标尺刻度、测量数字、价格标签、平台水印或页眉页脚截断残字。\n" +
	"- 各视图与特写框禁止颜色偏移、禁止微距框退化为整件缩小图。\n"

const jdProductMultiviewRefMarkdown = `# 16:9 商品多视图视觉版式与防脑补提示词规范

- 上区（约 58%）：按实证视角选择「正/侧/45°或背」三视图、「正/侧」双视图或「单正面立体净身主视图」；严禁缺失背面时臆造背面。
- 下区（约 42%）：左组 2～3 个真实结构微距 + 右组 1～2 个主体材质肌理微距；严禁无实物微距强行凑数。
- 商品本体固有 Logo 保真：清晰标 1:1 原位保留，远景微标按原比例保留不放大猜字；严格区分外部促销贴纸（剥离）与实物刺绣/丝印标（保留）。
- 默认展板排版层无字纯白净板（labelMode=none），杜绝任何展板排版文字、测量标尺、箭头、边框色块、价格标及外部平台水印。
`

const jdSeedCopywritingFallbackMarkdown = "---\n" +
	"name: 标题文案生成\n" +
	"description: 结合商品参数与 3:4 种草成图，按品类自适应生成真人实穿短段或精炼分点种草正文，并执行去 AI 营销腔与违禁词合规质检。\n" +
	"when_to_use: 当需要为京东图文 SKU 根据商品名称、参数和生成后图片撰写标题与种草正文、优化去 AI 味表达或检查违禁词时自动激活\n" +
	"builtin_tools: [run_skill_script]\n" +
	"system_bins: [python3]\n" +
	"---\n\n" +
	"# 京东种草标题与正文合规规范（jd-seed-copywriting）\n\n" +
	"1. **硬性字数与按品类结构**：主标题 `12～20` 字（禁空格断句与句尾句号）；正文 `80～250` 字且仅用全角中文标点。穿戴/配饰/美妆/日常类目强制使用 `2～3` 个自然口语短段落（禁用 `· 小标题｜` 说明书分点）；3C 数码/户外照明/4 步菜谱/槽位 5 对比按需使用简洁分点。\n" +
	"2. **画面可见性最高否决权**：所有描述严格忠于 4 张成图实际拍出的穿戴形态、配色搭配与 `multiview_meta` 已核实视角（`has_back=false` 时禁写背面细节），严禁照抄规格编造未出镜多穿法或配件。\n" +
	"3. **反八股去营销腔**：严禁“XX最怕…”苦情开头与“XX都能用/套上就走”口号结尾，清零“姐妹/轻到没存在感/行头瞬间/氛围感拉满”等软文词，通过 `scripts/jd_copy_lint.py` 自动质检放行。\n"

const jdGraphicPromptOrchestratorFallbackMarkdown = "---\n" +
	"name: 图文Prompt编排\n" +
	"description: 对接贝壳系统视觉资产库（index_snapshot.json）、16:9 商品多视图锚点与多模态看图重整合（gemini-4-argon/glm-5.3-flash），按 6 大部位域、商品真实结构、双场景模式及缺资产自动 SKIPPED 门禁编排 3:4 单图直出 Prompt。\n" +
	"when_to_use: 当需要为京东图文 SKU 编排 3:4 单图/四宫格生图 Prompt、匹配人物三视图设定板/静物构图稿/多视角空镜与纯文本机位光影规则，或执行多模态看图重整合预览与生产时自动激活\n" +
	"builtin_tools: [run_skill_script]\n" +
	"system_bins: [python3]\n" +
	"---\n\n" +
	"# 京东图文 Prompt 编排规范（jd-graphic-prompt-orchestrator v3.2.0）\n\n" +
	"1. **两段式闭环（硬规则初选 + 多模态看图重整合）**：Python `prompt_orchestrator.py` 执行 6 大部位域、`gender/age_group` 锁、无椅禁坐与语义准入筛查；随后 Go 端携带实际参考图调用 `promptGenModel`（`gemini-4-argon`，回退 `glm-5.3-flash`）看图核验商品款式（如圆领套头禁拉链/立领）、空镜实景与座位真实性，重写互不冲突的 4 镜 Prompt。\n" +
	"2. **缺匹配场景自动跳过（`SKIPPED`）**：遇室内专用/特殊场景且当前空镜库无匹配实景时直接输出 `SKIPPED` 与中文原因，绝不盲目错配户外图或烧 4K 绘图接口。\n" +
	"3. **静物三图（`object-single-3ref`）与双场景模式（`env_mode`）**：静物优先匹配 `POSE-OBJ-*` 通用三维几何占位构图稿；`multi_angle` 支持同景多视角 `V1→V2→V3` 轮换，`single` 固定单张空镜；单篇 3 个人像镜头强制执行转头角度与视线落点差分矩阵。\n"

func defaultJdSmartImageFilterSkillBody() string {
	fm := parseSkillMarkdown(jdSmartImageFilterSkillMarkdown)
	return strings.TrimSpace(fm.Body) + "\n\n" + strings.TrimSpace(jdSmartImageFilterCategoryRefMarkdown)
}

func resolveNormalizedSkillDir(st *store.Store, code string) string {
	rawDir := filepath.Join(st.DataDir(), "skills", code)
	absDir, err := filepath.Abs(rawDir)
	if err != nil {
		return filepath.Clean(rawDir)
	}
	return absDir
}

func hasDoubleUploadsPath(p string) bool {
	s := filepath.ToSlash(strings.TrimSpace(p))
	return strings.Contains(s, "/uploads/uploads/") || strings.HasSuffix(s, "/uploads/uploads")
}

func scanSkillDirFiles(skillDir string) ([]model.SkillFileEntry, error) {
	entries := make([]model.SkillFileEntry, 0)
	err := filepath.WalkDir(skillDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != skillDir {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		rel, rErr := filepath.Rel(skillDir, path)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		data, rdErr := os.ReadFile(path)
		if rdErr != nil {
			return nil
		}
		sum := sha256.Sum256(data)
		entries = append(entries, model.SkillFileEntry{
			Path:   relSlash,
			Size:   int64(len(data)),
			Sha256: hex.EncodeToString(sum[:8]),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Path == "SKILL.md" {
			return true
		}
		if entries[j].Path == "SKILL.md" {
			return false
		}
		return entries[i].Path < entries[j].Path
	})
	return entries, nil
}

func writeBuiltinSkillFilesIfMissing(skillDir string, fileMap map[string]string, force bool) ([]model.SkillFileEntry, error) {
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(fileMap))
	for k := range fileMap {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i] == "SKILL.md" {
			return true
		}
		if keys[j] == "SKILL.md" {
			return false
		}
		return keys[i] < keys[j]
	})

	entries := make([]model.SkillFileEntry, 0, len(keys))
	for _, rel := range keys {
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		var data []byte
		if !force {
			if existing, rErr := os.ReadFile(full); rErr == nil && len(existing) > 0 {
				data = existing
			}
		}
		if len(data) == 0 {
			data = []byte(fileMap[rel])
			mode := os.FileMode(0o644)
			if strings.HasSuffix(rel, ".py") {
				mode = 0o755
			}
			if err := os.WriteFile(full, data, mode); err != nil {
				return nil, err
			}
		}
		sum := sha256.Sum256(data)
		entries = append(entries, model.SkillFileEntry{
			Path:   rel,
			Size:   int64(len(data)),
			Sha256: hex.EncodeToString(sum[:8]),
		})
	}
	return entries, nil
}

// EnsureBuiltinCenterSkills 幂等挂载平台主控业务项目专属 Skill（智能筛图、商品多视图生成、京东种草文案），保留后台在线编辑内容不覆盖。
func EnsureBuiltinCenterSkills(st *store.Store, actor string) (int64, error) {
	if st == nil {
		return 0, nil
	}
	if strings.TrimSpace(actor) == "" {
		actor = "系统初始化"
	}
	absDir := resolveNormalizedSkillDir(st, SkillCodeJdSmartImageFilter)
	fileMap := map[string]string{
		"SKILL.md":                            jdSmartImageFilterSkillMarkdown,
		"references/category-filter-rules.md": jdSmartImageFilterCategoryRefMarkdown,
		"scripts/validate_filter_json.py":     jdSmartImageFilterValidatorPy,
	}

	allSkills, _ := st.ListCenterSkills()
	skillByCode := make(map[string]*model.CenterSkill, len(allSkills))
	for i := range allSkills {
		cp := allSkills[i]
		codeKey := strings.ToLower(strings.TrimSpace(cp.SkillCode))
		if codeKey != "" {
			skillByCode[codeKey] = &cp
		}
	}

	var filterSkillID int64
	existing := skillByCode[strings.ToLower(SkillCodeJdSmartImageFilter)]
	if existing != nil {
		targetDir := strings.TrimSpace(existing.StorageDir)
		doubleUploads := hasDoubleUploadsPath(targetDir)
		if targetDir == "" || doubleUploads {
			targetDir = absDir
		}
		needsUpgrade := existing.Version == "" || existing.Version == "1.0.0" || existing.Version == "v1.0.0"
		entries, wErr := writeBuiltinSkillFilesIfMissing(targetDir, fileMap, needsUpgrade)
		if needsUpgrade {
			fm := parseSkillMarkdown(jdSmartImageFilterSkillMarkdown)
			existing.Name = "智能筛图"
			existing.Version = "2.0.0"
			existing.Description = fm.Description
			existing.TriggerDesc = fm.TriggerDesc
			existing.PromptContent = strings.TrimSpace(fm.Body)
			existing.StorageDir = targetDir
			if wErr == nil {
				existing.Files = entries
			}
			existing.UpdatedBy = actor
			_, _ = st.SaveCenterSkill(*existing)
		} else if wErr == nil && (existing.StorageDir == "" || doubleUploads || len(existing.Files) == 0) {
			existing.StorageDir = targetDir
			existing.Files = entries
			_, _ = st.SaveCenterSkill(*existing)
		}
		if existing.EnvStatus == "" || existing.EnvStatus == "none" {
			_ = st.UpdateCenterSkillEnv(
				existing.ID,
				"ready",
				"",
				"Python 3 标准库筛图裁决校验脚本（scripts/validate_filter_json.py）已就绪，零外部依赖；仅限京东图文与京东视频项目隔离调用。",
				[]model.SkillToolSpec{{Kind: "bin", Name: "python3", Status: "installed"}},
			)
		}
		filterSkillID = existing.ID
	} else {
		entries, err := writeBuiltinSkillFilesIfMissing(absDir, fileMap, true)
		if err != nil {
			return 0, err
		}
		fm := parseSkillMarkdown(jdSmartImageFilterSkillMarkdown)
		skillID, err := st.SaveCenterSkill(model.CenterSkill{
			SkillCode:     SkillCodeJdSmartImageFilter,
			Name:          "智能筛图",
			ScopeType:     "project",
			ProjectKeys:   append([]string(nil), jdSmartImageFilterAllowedProjects...),
			Version:       "2.0.0",
			Description:   fm.Description,
			TriggerDesc:   fm.TriggerDesc,
			AutoInvoke:    true,
			PromptContent: strings.TrimSpace(fm.Body),
			BuiltinTools:  []string{"run_skill_script"},
			Capabilities:  []string{"multimodal", "skill_agent"},
			StorageDir:    absDir,
			Files:         entries,
			Enabled:       true,
			UpdatedBy:     actor,
		})
		if err != nil {
			return 0, err
		}
		_ = st.UpdateCenterSkillEnv(
			skillID,
			"ready",
			"",
			"Python 3 标准库筛图裁决校验脚本（scripts/validate_filter_json.py）已就绪，零外部依赖；仅限京东图文与京东视频项目隔离调用。",
			[]model.SkillToolSpec{{Kind: "bin", Name: "python3", Status: "installed"}},
		)
		filterSkillID = skillID
	}

	// 同步幂等挂载商品 16:9 多视图生成 Skill（wupin-duoshitu，适用 jd_graphic / jd_video）
	ensureJdProjectSkillMounted(
		st,
		skillByCode[strings.ToLower(SkillCodeJdProductMultiview)],
		actor,
		builtinSkillMountSpec{
			SkillCode:    SkillCodeJdProductMultiview,
			DefaultName:  "商品多视图生成",
			ProjectKeys:  []string{"jd_graphic", "jd_video"},
			Version:      "2.1.0",
			Capabilities: []string{"image", "multimodal"},
			FallbackFiles: map[string]string{
				"SKILL.md": jdProductMultiviewSkillMarkdown,
				"references/visual-spec-and-prompting.md": jdProductMultiviewRefMarkdown,
				"resources/prompt_template_16x9.txt":      jdProductMultiviewPromptTemplate,
			},
			EnvLog: "商品 16:9 多视图生成规范与模板已就绪（v2.1.0 含商品固有 Logo 保真锁）；供京东图文与京东视频项目生成标准档案板。",
		},
	)

	// 同步确认京东种草标题文案 Skill（jd-seed-copywriting，适用 jd_graphic）挂载状态与存储路径
	ensureJdProjectSkillMounted(
		st,
		skillByCode[strings.ToLower(SkillCodeJdSeedCopywriting)],
		actor,
		builtinSkillMountSpec{
			SkillCode:             SkillCodeJdSeedCopywriting,
			DefaultName:           "标题文案生成",
			ProjectKeys:           []string{"jd_graphic"},
			Version:               "2.0.0",
			Capabilities:          []string{"multimodal", "ai_databank"},
			MountOnlyIfDiskExists: true,
			FallbackFiles: map[string]string{
				"SKILL.md": jdSeedCopywritingFallbackMarkdown,
			},
			EnvLog: "京东种草标题文案生成规范与 Python 合规校验脚本（scripts/jd_copy_lint.py）已就绪。",
		},
	)

	// 同步幂等挂载京东图文 Prompt 编排 Skill（jd-graphic-prompt-orchestrator，适用 jd_graphic）
	ensureJdProjectSkillMounted(
		st,
		skillByCode[strings.ToLower(SkillCodeJdGraphicPromptOrchestrator)],
		actor,
		builtinSkillMountSpec{
			SkillCode:             SkillCodeJdGraphicPromptOrchestrator,
			DefaultName:           "图文Prompt编排",
			ProjectKeys:           []string{"jd_graphic"},
			Version:               "3.2.0",
			Capabilities:          []string{"multimodal", "text", "skill_agent"},
			MountOnlyIfDiskExists: false,
			FallbackFiles: map[string]string{
				"SKILL.md":                       jdGraphicPromptOrchestratorEmbeddedSkillMD,
				"resources/default_assets.json":  jdGraphicPromptOrchestratorEmbeddedAssetsJSON,
				"scripts/prompt_orchestrator.py": jdGraphicPromptOrchestratorEmbeddedScriptPy,
			},
			EnvLog: "京东图文 Prompt 编排脚本（v3.2.0 两段式多模态看图重整合 + SKIPPED 缺场景门禁）与系统视觉资产库快照联动已就绪。",
		},
	)

	return filterSkillID, nil
}

type builtinSkillMountSpec struct {
	SkillCode             string
	DefaultName           string
	ProjectKeys           []string
	Version               string
	Capabilities          []string
	MountOnlyIfDiskExists bool
	FallbackFiles         map[string]string
	EnvLog                string
}

func ensureJdProjectSkillMounted(st *store.Store, existing *model.CenterSkill, actor string, spec builtinSkillMountSpec) {
	normDir := resolveNormalizedSkillDir(st, spec.SkillCode)
	if existing != nil {
		targetDir := strings.TrimSpace(existing.StorageDir)
		doubleUploads := hasDoubleUploadsPath(targetDir)
		if targetDir == "" || doubleUploads {
			targetDir = normDir
		}
		if !spec.MountOnlyIfDiskExists {
			_, _ = writeBuiltinSkillFilesIfMissing(targetDir, spec.FallbackFiles, false)
		}
		entries, scanErr := scanSkillDirFiles(targetDir)
		if (scanErr != nil || len(entries) == 0) && !spec.MountOnlyIfDiskExists {
			entries, _ = writeBuiltinSkillFilesIfMissing(targetDir, spec.FallbackFiles, false)
		}
		needSave := existing.StorageDir == "" || doubleUploads || (len(entries) > 0 && len(existing.Files) != len(entries))
		isBuiltinMultiviewUpgrade := (spec.SkillCode == SkillCodeJdProductMultiview &&
			existing.Version != spec.Version &&
			(strings.TrimSpace(existing.PromptContent) == "" ||
				strings.Contains(existing.PromptContent, "# 物品多视图"))) ||
			(spec.SkillCode == SkillCodeJdGraphicPromptOrchestrator &&
				existing.Version != spec.Version)
		if isBuiltinMultiviewUpgrade {
			var skillRaw []byte
			if raw, rErr := os.ReadFile(filepath.Join(targetDir, "SKILL.md")); rErr == nil && len(raw) > 0 {
				skillRaw = raw
			} else {
				skillRaw = []byte(spec.FallbackFiles["SKILL.md"])
			}
			fm := parseSkillMarkdown(string(skillRaw))
			existing.Version = spec.Version
			if spec.SkillCode == SkillCodeJdGraphicPromptOrchestrator && strings.TrimSpace(fm.Description) == "" {
				fbFM := parseSkillMarkdown(spec.FallbackFiles["SKILL.md"])
				fm.Description = fbFM.Description
				fm.TriggerDesc = fbFM.TriggerDesc
			}
			existing.PromptContent = strings.TrimSpace(fm.Body)
			if strings.TrimSpace(fm.Description) != "" {
				existing.Description = fm.Description
			}
			if strings.TrimSpace(fm.TriggerDesc) != "" {
				existing.TriggerDesc = fm.TriggerDesc
			}
			if len(entries) > 0 {
				existing.Files = entries
			}
			existing.UpdatedBy = actor
			needSave = true
		} else if strings.TrimSpace(existing.PromptContent) == "" {
			if raw, rErr := os.ReadFile(filepath.Join(targetDir, "SKILL.md")); rErr == nil && len(raw) > 0 {
				fm := parseSkillMarkdown(string(raw))
				existing.PromptContent = strings.TrimSpace(fm.Body)
				if strings.TrimSpace(existing.Description) == "" {
					existing.Description = fm.Description
				}
				if strings.TrimSpace(existing.TriggerDesc) == "" {
					existing.TriggerDesc = fm.TriggerDesc
				}
				needSave = true
			}
		}
		if needSave {
			existing.StorageDir = targetDir
			if len(entries) > 0 {
				existing.Files = entries
			}
			_, _ = st.SaveCenterSkill(*existing)
		}
		// 若存量描述仍残留英文 "Use when ..."，自动回写规范中文说明与触发条件
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(existing.Description)), "use when ") {
			var zhDesc, zhTrigger string
			if raw, rErr := os.ReadFile(filepath.Join(targetDir, "SKILL.md")); rErr == nil && len(raw) > 0 {
				fm := parseSkillMarkdown(string(raw))
				if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(fm.Description)), "use when ") {
					zhDesc = strings.TrimSpace(fm.Description)
				}
				zhTrigger = strings.TrimSpace(fm.TriggerDesc)
			}
			if zhDesc == "" {
				if fbMD := spec.FallbackFiles["SKILL.md"]; fbMD != "" {
					fm := parseSkillMarkdown(fbMD)
					zhDesc = strings.TrimSpace(fm.Description)
					if zhTrigger == "" {
						zhTrigger = strings.TrimSpace(fm.TriggerDesc)
					}
				}
			}
			if zhDesc != "" {
				existing.Description = zhDesc
				if strings.TrimSpace(existing.TriggerDesc) == "" && zhTrigger != "" {
					existing.TriggerDesc = zhTrigger
				}
				existing.UpdatedBy = actor
				_, _ = st.SaveCenterSkill(*existing)
			}
		}
		if existing.EnvStatus == "" || existing.EnvStatus == "none" {
			_ = st.UpdateCenterSkillEnv(
				existing.ID,
				"ready",
				"",
				spec.EnvLog,
				[]model.SkillToolSpec{{Kind: "bin", Name: "python3", Status: "installed"}},
			)
		}
		return
	}

	if spec.MountOnlyIfDiskExists {
		if stInfo, err := os.Stat(filepath.Join(normDir, "SKILL.md")); err != nil || stInfo.IsDir() {
			return
		}
	}

	// 新建挂载：优先使用磁盘已有 Skill 文件（不覆盖已部署的完整文件包），仅缺失时写兜底文件
	if _, err := writeBuiltinSkillFilesIfMissing(normDir, spec.FallbackFiles, false); err != nil {
		return
	}
	entries, scanErr := scanSkillDirFiles(normDir)
	if scanErr != nil || len(entries) == 0 {
		entries, _ = writeBuiltinSkillFilesIfMissing(normDir, spec.FallbackFiles, false)
	}
	skillRaw, _ := os.ReadFile(filepath.Join(normDir, "SKILL.md"))
	if len(skillRaw) == 0 {
		skillRaw = []byte(spec.FallbackFiles["SKILL.md"])
	}
	fm := parseSkillMarkdown(string(skillRaw))
	name := spec.DefaultName
	if strings.TrimSpace(name) == "" {
		name = fm.Name
	}
	skillID, err := st.SaveCenterSkill(model.CenterSkill{
		SkillCode:     spec.SkillCode,
		Name:          name,
		ScopeType:     "project",
		ProjectKeys:   append([]string(nil), spec.ProjectKeys...),
		Version:       spec.Version,
		Description:   fm.Description,
		TriggerDesc:   fm.TriggerDesc,
		AutoInvoke:    true,
		PromptContent: strings.TrimSpace(fm.Body),
		BuiltinTools:  []string{"run_skill_script"},
		Capabilities:  append([]string(nil), spec.Capabilities...),
		StorageDir:    normDir,
		Files:         entries,
		Enabled:       true,
		UpdatedBy:     actor,
	})
	if err != nil {
		return
	}
	_ = st.UpdateCenterSkillEnv(
		skillID,
		"ready",
		"",
		spec.EnvLog,
		[]model.SkillToolSpec{{Kind: "bin", Name: "python3", Status: "installed"}},
	)
}

// EnsureBuiltinCenterSkills 供服务启动入口幂等挂载主控内置项目级 Skill。
func (s *Server) EnsureBuiltinCenterSkills() {
	if s == nil || s.store == nil {
		return
	}
	_, _ = EnsureBuiltinCenterSkills(s.store, "系统初始化")
}

// isSkillDisabledOrForbiddenErr 判断是否为 Skill 停用或越权拦截错误（批量任务遇到时应立即停止，避免无意义重试）。
func isSkillDisabledOrForbiddenErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "当前已停用") || strings.Contains(msg, "无权调用专属 Skill")
}

// resolveProjectSkillPrompt 统一从「Skill总控（center_skills）」按编码与业务项目上下文加载完整的运行时 Skill 指令与参考库。
func (s *Server) resolveProjectSkillPrompt(projectKey, skillCode string, allowedFallbackProjects []string, fallbackBody string) (string, *model.CenterSkill, error) {
	projectKey = strings.TrimSpace(projectKey)
	skillCode = strings.TrimSpace(skillCode)
	if s == nil || s.store == nil {
		return "", nil, fmt.Errorf("服务存储未初始化")
	}

	all, err := s.store.ListCenterSkills()
	if err != nil {
		return "", nil, fmt.Errorf("读取 Skill总控 列表失败：%w", err)
	}

	var found *model.CenterSkill
	for i := range all {
		if strings.EqualFold(strings.TrimSpace(all[i].SkillCode), skillCode) {
			cp := all[i]
			found = &cp
			break
		}
	}

	if found == nil {
		allowed := false
		for _, pk := range allowedFallbackProjects {
			if pk == projectKey {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", nil, fmt.Errorf("当前项目（%s）无权调用专属 Skill「%s」", projectKey, skillCode)
		}
		if strings.TrimSpace(fallbackBody) == "" {
			return "", nil, fmt.Errorf("未找到已挂载的 Skill「%s」", skillCode)
		}
		return strings.TrimSpace(fallbackBody), nil, nil
	}

	if !skillMatchesProjectContext(*found, projectKey) {
		return "", nil, fmt.Errorf("当前项目（%s）无权调用专属 Skill「%s」（适用范围：%s）", projectKey, found.Name, found.BizScope)
	}
	if !found.Enabled {
		return "", nil, fmt.Errorf("Skill「%s」（%s）当前已停用，请先在「Skill总控」中启用", found.Name, found.SkillCode)
	}

	body := strings.TrimSpace(found.PromptContent)
	skillDir := s.resolveSkillStorageDir(*found)
	if body == "" && skillDir != "" {
		if raw, rErr := os.ReadFile(filepath.Join(skillDir, "SKILL.md")); rErr == nil && len(raw) > 0 {
			body = strings.TrimSpace(parseSkillMarkdown(string(raw)).Body)
		}
	} else if strings.HasPrefix(body, "---") {
		body = strings.TrimSpace(parseSkillMarkdown(body).Body)
	}

	var sb strings.Builder
	sb.WriteString(body)

	// 自动加载包内 references/*.md 参考文档（按文件名稳定排序）
	if skillDir != "" && len(found.Files) > 0 {
		refPaths := make([]string, 0)
		for _, f := range found.Files {
			cleanRel := filepath.ToSlash(filepath.Clean(f.Path))
			if strings.HasPrefix(cleanRel, "references/") && strings.HasSuffix(strings.ToLower(cleanRel), ".md") {
				refPaths = append(refPaths, cleanRel)
			}
		}
		sort.Strings(refPaths)
		for _, rel := range refPaths {
			full := filepath.Clean(filepath.Join(skillDir, filepath.FromSlash(rel)))
			if !strings.HasPrefix(full, skillDir+string(filepath.Separator)) {
				continue
			}
			if raw, rErr := os.ReadFile(full); rErr == nil && len(strings.TrimSpace(string(raw))) > 0 {
				sb.WriteString("\n\n")
				sb.WriteString(strings.TrimSpace(string(raw)))
			}
		}
	}

	// 若在「Skill总控」中额外关联了 AI 知识库资产，同步注入授权范围内的规则摘要
	if len(found.LinkedMaterialIDs) > 0 {
		if mats, mErr := s.store.ListCenterMaterials(); mErr == nil {
			matMap := make(map[int64]model.CenterMaterial, len(mats))
			for _, m := range mats {
				matMap[m.ID] = m
			}
			for _, mid := range found.LinkedMaterialIDs {
				m, ok := matMap[mid]
				if !ok || !scopeMatchesProjectContext(m.ScopeType, m.ProjectKeys, projectKey) {
					continue
				}
				txt := strings.TrimSpace(m.Summary)
				if txt == "" {
					txt = strings.TrimSpace(m.Content)
				}
				if txt != "" {
					runes := []rune(txt)
					if len(runes) > 2000 {
						txt = string(runes[:2000]) + "…"
					}
					sb.WriteString(fmt.Sprintf("\n\n【关联 AI 知识库：%s】\n%s", m.Title, txt))
				}
			}
		}
	}

	return strings.TrimSpace(sb.String()), found, nil
}
