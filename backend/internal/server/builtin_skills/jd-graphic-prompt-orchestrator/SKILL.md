---
name: 图文Prompt编排
description: 面向京东种草与贝壳 AIGC 内容管理平台的纯标准库图文 Prompt 编排技能（v5.0.0），实现反商业化自然语言摄影剧本（scene_recipe v1.2.1）匹配、recipe_grid 2×2 满像素四宫格直出（严格仅传 @图1 唯一 16:9 商品多视图参考图）、边缘加权 ColorDNA 五档影调保真、同 SKU 5 槽位场景/风格簇互斥与 LFU 冷却，对接三级生图容灾熔断（gpt-image-2 → seedream-v5.5 → seedream-v5-flash）、0 元手机传感器微柔化及甲方 7 项终检飞轮回写。
when_to_use: 当需要为京东图文 SKU 编排摄影剧本四宫格 Prompt（recipe_grid）、执行同 SKU 5 槽位防重调度、生成 copywriting_input 或对 2×2 四宫格成品执行无痕净切时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
python_packages: [pillow, numpy]
version: 6.2.0
---

# 图文提示词编排技能（v6.2.0 · 无性别通用实拍空镜 + 年龄段素人池 + V3 摄影导演跨性别体态/表情融合）

纯 Python 标准库兜底，启用 Pillow + NumPy 解锁 2×2 四宫格智能寻缝净切；不直接调付费生图 API，统一输出交由贝壳 `aigateway` 与 Go 流水线执行。带屏 3C 设备壁纸与 Apple 规范见 [电子屏幕壁纸与 Apple 视觉规范](references/screen-wallpaper-and-apple-rules.md)。

## 核心编排架构（`hybrid_scene_grid` 主力 + `recipe_grid` 平滑兼容）

1. **无性别通用实拍空镜四宫格 + 年龄段 16:9 人物多视图资产池主力路线（`hybrid-grid-3ref` / `hybrid-grid-2ref`）**：
   - 实拍空镜与通用日常剧本默认脱钩性别限制（`gender="unisex"`，保留 `pose_gender_affinity` 柔和排序加权），男女及不同年龄段 SKU 均可全量复用 294 套实拍空镜；
   - 当命中的 `scene_recipe` 已绑定真实去人实拍空镜母版（`场景母版.jpg` + `场景01~04.jpg`）时，自动激活实拍空镜主力路线：
     - **有人出镜（`hybrid-grid-3ref`）**：严格组装 3 参考图（`@图1` 商品 16:9 多视图 + `@图2` 2×2 实拍空镜母版 + `@图3` 按「性别/年龄段」精准匹配的 16:9 V3 浅暖灰窗光真实素人多视图），注入 **V3 物理重光照融合（地面/墙面接触暗影 AO、树荫/暗区真实覆盖人物、四格独立焦段与横滚倾角不拉平）**、**人物性别 × 年龄 × 动作体态自然适配** 与 **跨组/跨槽位 6 簇互斥鲜活微表情导演弧线**（彻底杜绝 4 格面瘫与跨组表情雷同），同步输出 4 条单格精准补绘提示词（`single_repair_prompts[0..3]`）；
     - **无人静物（`hybrid-grid-2ref`）**：严格 2 参考图（`@图1` 商品多视图 + `@图2` 实拍空镜母版），严禁误传人物图；
     - **同 SKU 5 槽位双重强互斥**：同 SKU 跨槽位同时隔离 `recipe_uid`（场景不重）与 `persona_uid`（人不重），跨品叠加 `recipe_uid|persona_uid` 组合对 LFU 冷却；
     - **平滑降级**：若剧本尚无实拍空镜或暂无同性别适配人物资产，自动无缝回落至 0 原图纯文本 `recipe-grid-1ref`。
2. **反商业化摄影剧本库（`scene_recipe` v1.3.0）四级归类 + 季节硬门禁 + 高颜值氛围编译**：
   - 支持 **`一级_二级品类 -> 季节（冬季/春秋/夏季/四季通用） -> 出镜与性别（女/男/通用/无人） -> 12大场景分类（纯色背景/街道/咖啡馆/停车场/商场店铺/水边/红墙古建/看台/公园/室内家居/商品平铺/车内）`** 精准检索，上衣类（`apparel_outerwear` / `apparel_tops`）可跨池协同且严格阻断冬装配夏季短袖/夏款配冬季厚装；
   - 取消压低颜值的“普通素人”限制，1:1 还原高颜值东亚青年博主立体骨相与神采，显式注入 `atmosphere_and_vibe` 光影戏剧情绪，并对背景店招路牌强制浅景深虚化去字防乱码；
   - 同 SKU 5 槽位强隔离已用 `recipe_id`、`style_cluster` 与 `scene_category`，并融合线上 QA 通过率（`qa_pass_rate`）与 LFU 冷却调度，优先高过审率低频剧本；
   - 当商品缺乏背面实证（`has_back=false`）时，自动锁定正面/斜侧替代动作，绝不臆造未见背面细节；
   - 自动清洗商详 SEO 冗余货号、保护嵌套括号 `logo_fact` 真值、对重度小标款自动强化第 2 格胸肩近景表现；仅对槽位 2+ 应用人物年龄/发型微变，保障万品复用不撞脸不撞图。
3. **ColorDNA 五档影调保真 + 0 元按模型微柔化 + 三级容灾熔断**：
   - `{CORE_PRODUCT}` 在 Prompt 顶部单次完整声明，分镜内用短指代减少冗余；传递原片边缘加权 `ColorDNA` 与 `tone_key`（高调通透 / 暖调实色 / 清冷高反差 / 夜景直闪 / 自然中性）至 Go 后处理；
   - Go 后端按 **主力优先 + 进程级熔断三级容灾**：`gpt-image-2`（`2480×3312` 主力）→ `seedream-v5.5`（`1856×2480` ≤463万px 省钱黄金档，单格 ~`924×1232`）→ `doubao-seedream-5-0-flash-260915`（`1728×2304` 兜底）；
   - 智能寻缝净切为 4 张 3:4 单图后，按出图模型自适应施加 0 元手机传感器微柔化（肤色 70% 与高饱和主品 60% 保护），随后经 `glm-5.3-flash` 甲方 7 项终检，失败自动换剧本重抽并把通过率反馈回剧本库加权/熔断。

## 调用契约

- `python3 -B scripts/prompt_orchestrator.py orchestrate --json-stdin [--input-file PATH] [--vlm-url URL]`：后端全量编排与摄影剧本联动 JSON（`recipe_grid` 默认路由）
- `python3 -B scripts/prompt_orchestrator.py plan-post --mode grid ...`：CLI 单篇调试与 `copywriting_input.json`
- `python3 -B scripts/prompt_orchestrator.py split-grid --input <GRID_IMG> --out-dir <OUT_DIR>`：2×2 四宫格中缝智能净切（需 Pillow + NumPy）
- `python3 -B scripts/prompt_orchestrator.py render-shots --json-stdin [--input-file PATH]`：已有 `shots_plan` 景别归一化渲染兼容入口
