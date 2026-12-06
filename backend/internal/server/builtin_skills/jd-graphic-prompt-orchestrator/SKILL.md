---
name: 图文Prompt编排
description: 面向京东种草与贝壳 AIGC 内容管理平台的纯标准库图文 Prompt 编排技能（v4.0.0），实现 Stage A 实景首镜文字定妆 → Stage B 头肩特写锁脸并发（零真人图、彻底废除白底 1×4 棚拍人设板）、同 SKU 5 槽位场景/模特/20 动作全量防重、空镜 dHash 最远点抽帧与植被季节降权、真实抓拍视线与微神态/随身道具语义、Apple iOS 原生相机取景器重排与可选 VLM 核验。
when_to_use: 当需要为京东图文 SKU 编排 3:4 单图四镜头防同质化种草 Prompt、匹配系统视觉资产库、生成 Apple iOS 相机取景器与粗黑重排线稿、执行同品 5 组跨帖去重或导出 copywriting_input 与推荐 LoRA 参数时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
---

# 图文Prompt编排技能（jd-graphic-prompt-orchestrator · v4.0.0）

## 角色定位与核心架构

本技能专注 **多镜头真实种草编排与零重复资产调度**（纯 Python 标准库兜底，启用 Pillow + NumPy 时额外解锁本地像素级摄影师重排；不直接调用付费生图 API，统一交由贝壳平台 `aigateway` 执行）。

### v4.0.0 真实种草全链路核心升级

1. **Stage A → Stage B 实景虚拟骨相定妆闭环（彻底废除 `1×4` 白底棚拍人设板）**：
   - 全库人设卡（`persona_cards`）严格保持 `prompt_only: true`（`file_path=""`），**全程 0 张原图真人脸进入生图接口**；
   - **Stage A（首镜锚点）**：仅传 3 张无真人图（`@图1 16:9 纯商品多视图`、`@图2 #121212 粗黑重排动作线稿`、`@图3 实景空镜`），结合素人骨相与头发文字锚点直接生成真实户外抓拍人物；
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
   - 取景预览升级为 Apple iOS 原生相机取景器界面（半透明暗色顶栏 RAW 徽标 + 精细白三分线 + 苹果黄 `#FFD60A` 折角对焦框小太阳 + 底部 `0.5 / 1x / 1.5 / 2 / 3` 变焦拨盘与白色双环快门钮）。
5. **季节植被降权、部位色卡锚定与 6 大部位域 `SKIPPED` 门禁**：
   - 结合发帖月份与空镜 `green_foliage_ratio`，冬季自动降低盛夏浓绿树林权重；
   - 原生支持 `v7.0.0` 中文分层种草图文资产包（`场景/{室内,室外}/{人物空间,桌面台面,手持近景}` 全品共享、`动作/{人物全身,人物坐姿,人物半身,下肢鞋履}` 通用素体 + `动作/{手部特写,静物构图}/<类目>/` 强锁 `cat_l3` 专品隔离，`规则/` 集中收纳全部 `.json` 索引与清单，同时向下兼容 `v6.x` 与 `03_system_assets_pack/`）：去类目化通用色卡池按 `body_zone` × `primary_hex` 色距全品优选，遇缺乏匹配实景或专品静物/手部线稿的类目触发 `SKIPPED` 门禁保护算力并严防跨类目串图；支持可选 `--vlm-url` 多模态重审。

## 调用契约

- 后端调用入口：`python3 scripts/prompt_orchestrator.py orchestrate --json-stdin [--vlm-url URL]`
- 本地调试入口：`python3 scripts/prompt_orchestrator.py plan-post --mode single --env-mode multi_angle [--lighting-style jd_daylight|blue_hour_flash|night_flash] [--vlm-url URL] ...`
