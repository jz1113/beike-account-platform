---
name: 图文Prompt编排
description: 面向京东种草与贝壳 AIGC 内容管理平台的纯标准库图文 Prompt 编排技能，实现 Stage A 实景首镜文字定妆 → Stage B 头肩特写锁脸并发（零真人图、彻底废除白底 1×4 棚拍人设板）、上游多视图 96 字 Logo/商品文字真值继承、同 SKU 5 槽位场景/模特/20 动作全量防重、空镜 dHash 最远点抽帧与植被季节降权、全品类室内外动态自适应、Apple iOS 原生相机取景器重排与可选 VLM 核验。
when_to_use: 当需要为京东图文 SKU 编排 3:4 单图四镜头防同质化种草 Prompt、匹配系统视觉资产库、生成 Apple iOS 相机取景器与粗黑重排线稿、执行同品 5 组跨帖去重或导出 copywriting_input 与推荐 LoRA 参数时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
python_packages: [pillow, numpy]
version: 4.2.0
---

# 图文提示词编排技能

## 角色定位与核心架构

本技能专注 **多镜头真实种草编排与零重复资产调度**（纯 Python 标准库兜底，启用 Pillow + NumPy 时额外解锁本地像素级摄影师重排；不直接调用付费生图 API，统一交由贝壳平台 `aigateway` 执行）。

### 核心编排机制与防错铁律

1. **Stage A → Stage B 实景虚拟骨相定妆闭环（彻底废除 `1×4` 白底棚拍人设板）**：
   - 全库人设卡（`persona_cards`）严格保持 `prompt_only: true`（`file_path=""`），**全程 0 张原图真人脸进入生图接口**；
   - **Stage A（首镜锚点）**：仅传 3 张无真人图（`@图1 16:9 纯商品多视图`、`@图2 #121212 粗黑重排动作线稿`、`@图3 实景空镜`），结合素人骨相与头发文字锚点直接生成真实户外/室内抓拍人物；
   - **Stage B（其余出镜镜头并发）**：Go 后端从 Stage A 首镜动态裁切头肩特写作为 `@图2`，并发生成其余 3 镜（4 张参考图），全篇 4 镜锁死同一张虚拟脸且绝不传染白色棚拍底。
2. **同 SKU 5 槽位 100% 防重调度（`sku_history` 跨帖硬隔离）**：
   - 接收后端传来的 `sku_history`（同 `sku_id` 已产帖子用过的 `scene_group_id`、`persona_id`、`pose_uid` 及 `space_type`）；
   - `select_persona_card` 取消对已缓存旧模的排他偏向，按 `sku_id + slot` 均匀轮询全部男女分层人设池并剔除历史模特；
   - `select_poses_and_env` 优先排除历史场景组，并按槽位 `slot 1..5` 强制跨地貌空间轮转（山野自然 / 城市街景 / 海岸水岸 / 公园步道 / 室内空间）；跨槽位优先抽取未用过的 `pose_uid`（5 篇 × 4 镜 = 20 个不同动作），并按 64 位空镜 `dhash` 汉明距离做最远点贪心抽 4 视角，杜绝同角度克隆。
3. **真实抓拍微神态、自然视线与兼容道具语义**：
   - 保留日常真实微表情（如 `松弛浅笑`、`垂眸专注`、`随性偏头`），仅过滤商业假笑与冷漠硬照词，摆脱全店僵硬面瘫感；
   - 基于动作语义（`pose_family`、`gaze_mode`、`expression_vibe`、`prop_tag`）对攀爬/行走/侧身整理门襟等抓拍动作优先锁定 **不看镜头抓拍感（`candid_away`）**（至少 3/4 镜不盯相机），并在兼容道具标签下补充自然手持/背挎细节。
4. **Apple iOS 原生相机取景器 HUD + `#121212` 粗黑重排线稿**：
   - `recompose_pose_canvas` 先剔除底座框线与干扰辅助线，加粗压黑为 `#121212` 高对比线条以稳固骨架控形；
   - 取景预览升级为 Apple iOS 原生相机取景器界面（半透明暗色顶栏 RAW 徽标 + **柔白虚线九宫格三分线** + 苹果黄 `#FFD60A` 折角对焦框小太阳 + 底部 `0.5 / 1x / 1.5 / 2 / 3` 变焦拨盘与白色双环快门钮）。
5. **季节植被降权、部位色卡锚定与 6 大部位域 `SKIPPED` 门禁**：
   - 结合发帖月份与空镜 `green_foliage_ratio`，冬季自动降低盛夏浓绿树林权重；
   - 原生支持 `v7.3.0`（`chinese_minimal_v73`）极简种草视觉资产包（`场景/场景G-V.jpg`、`动作/{人物,静物}/`、`色卡/`、`规则/8份JSON`；兼容 `v7.1/v7.2` 分层目录与旧版 `03_system_assets_pack/`）：允许 1~3 视角 `single` 稀缺室内/风格场景组平滑补位，按 `style_vibe` × `camera_height_mode` 同频优选并注入 `candid_micro_expr_cn`（抓拍微表情）、`scale_anchor_cn`（比例尺锁）与 `contact_physics_cn`（接触压痕暗影）干净真实感锚点；去类目化通用色卡池按 `body_zone` × `primary_hex` 色距全品优选，严防地面大件（如扫地机/行李箱/家电）误入桌面台面，遇缺乏匹配实景或专品/同形态桶线稿的类目触发 `SKIPPED` 门禁保护算力并严防跨类目串图；支持可选 `--vlm-url` 多模态重审。
6. **上游多视图真值优先锁、分部位/室内外自适应与缺背红线**：
   - 上游 `02_商品多视图生成` 基于高清原图核准的 `HasVisibleLogo` 与逐字 `LogoFact`（含 `商品文字：...`）享最高优先级真值保护，Stage-2 缩略图看图不得反向推翻；支持 `96` 字完整标识与商品文字保真锁，正确识别“正标+素背”复合描述并保护 `N`/`NY`/`VC`/`B5` 等真实字母标不被尺码正则误切；
   - 提示词按领型/拉链/有无 Logo/室内外空镜（`is_indoor`）/6 大部位动词动态自适应切换（纯素面圆领绝不注入“立领胸标”词，室内场景不混入户外树荫词），并在 `has_back=false` 时于 Stage A/B 全量强锁禁拍背影与背面。

## 调用契约

- 后端全量编排入口：`python3 scripts/prompt_orchestrator.py orchestrate --json-stdin [--input-file PATH] [--vlm-url URL]`（接收 Stdin 或文件 JSON 并输出完整 Prompt 编排与资产联动 JSON）
- 已有方案本地合成入口：`python3 scripts/prompt_orchestrator.py render-shots --json-stdin [--input-file PATH]`（为已有 `shots_plan` 归一化景别并纯本地合成 Apple iOS 取景器与 `#121212` 重排构图资源）
- 本地调试入口：`python3 scripts/prompt_orchestrator.py plan-post --mode single --env-mode multi_angle [--lighting-style jd_daylight|blue_hour_flash|night_flash] [--vlm-url URL] ...`（CLI 模式规划单篇图文 Prompt 与 `copywriting_input.json`）
- 2×2 四宫格智能净切入口：`python3 scripts/prompt_orchestrator.py split-grid --input <GRID_IMG> --out-dir <OUT_DIR>`（对已生成 2×2 四宫格图执行 RGB 中缝智能净切，需 Pillow + NumPy 环境）
