---
name: 图文Prompt编排
description: 面向京东种草与贝壳 AIGC 内容管理平台的纯标准库图文 Prompt 编排技能，实现 Stage A 实景首镜文字定妆 → Stage B 头肩特写锁脸并发（纯文本素人骨相定妆）、上游多视图 96 字 Logo/商品文字真值继承、同 SKU 5 槽位场景/模特/20 动作全量防重、空镜 dHash 最远点抽帧与冬季植被降权、7 大部位域室内外动态自适应、抗锯齿高清重排线稿与三段式取景预览。
when_to_use: 当需要为京东图文 SKU 编排 3:4 单图四镜头防同质化种草 Prompt、匹配系统视觉资产库、生成抗锯齿高清重排线稿与取景器预览、执行同品 5 组跨帖去重或导出 copywriting_input 与推荐 LoRA 参数时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
python_packages: [pillow, numpy]
version: 4.2.1
---

# 图文提示词编排技能

纯 Python 标准库兜底，启用 Pillow + NumPy 解锁本地像素级取景预览与线稿重排；不直接调付费生图 API，统一输出交由贝壳 `aigateway` 执行。带屏 3C 设备壁纸与 Apple 规范见 [电子屏幕壁纸与 Apple 视觉规范](references/screen-wallpaper-and-apple-rules.md)。

## 核心编排机制与铁律

1. **Stage A → Stage B 实景虚拟骨相定妆（默认零真人图进接口）**：
   - 全库人设卡（`persona_cards`）默认 `prompt_only: true`（`file_path=""`），不把原图真人脸喂给生图接口；
   - **Stage A（首镜）**：传 3 张参考图（`@图1 16:9 纯商品多视图`、`@图2 #121212 抗锯齿高清重排线稿`、`@图3 实景空镜`）+ 素人骨相文本锚点生成首镜人物；
   - **Stage B（其余 3 镜并发）**：Go 后端从 Stage A 裁取头肩特写作 `@图2` 并发后 3 镜（4 参考图），全篇 4 镜锁死同一虚拟脸。
2. **同 SKU 5 槽位 100% 防重调度（`sku_history` 硬隔离）**：
   - 剔除同 `sku_id` 已用 `scene_group_id`、`persona_id`、`pose_uid`、`space_type`；
   - `select_persona_card` 按 `sku_id + slot` 均匀轮询男女分层人设池；
   - `select_poses_and_env` 按 `slot 1..5` 强制跨地貌轮转（山野自然 / 城市街景 / 海岸水岸 / 公园步道 / 室内空间）、优先抽取 20 个不重复动作（`pose_uid`），并用 64 位空镜 `dhash` 汉明距离最远点贪心抽 4 视角。
3. **抓拍微神态、自然视线与兼容道具语义**：
   - 保留松弛微表情（`松弛浅笑`/`垂眸专注`/`随性偏头`），过滤商业假笑与冷漠硬照词；
   - 依 `pose_family`/`gaze_mode`/`expression_vibe`/`prop_tag` 对行进/整理动作优先锁 `candid_away`（至少 3/4 镜不看镜头），并挂载兼容手持/背挎细节。
4. **`#121212` 抗锯齿高清重排线稿 + `768×1664` 三段式取景预览**：
   - 自动将 `RGBA/LA/P` 透明线稿铺白底后去底框干扰线，经零膨胀抗锯齿 S 曲线加深为 `#121212`；
   - 本地合成 `768×1664` 三段式取景预览图（顶部焦段/光圈状态栏 + 中间 3:4 柔白虚线九宫格与磨砂白 AR 姿态引导 + 底部变焦拨盘与快门控件）。
5. **温感植被降权、部位色卡、8 池空镜与 7 大部位域 `SKIPPED` 门禁**：
   - 重冬装（`temp_tier == "HEAVY_WINTER"`）自动对 `green_foliage_ratio > 0.36` 的盛夏浓绿树林降权，轻夏装降权秋冬枯景；
   - 适配 `v8.0` 分层主库与 `v7.3.0` 极简资产包（`>=3` 视角 `multi_angle` 为主，兼容旧包 2 视角），按 `style_vibe` × `camera_height_mode` 优选并注入 `candid_micro_expr_cn`、`scale_anchor_cn`、`contact_physics_cn`；
   - 覆盖 **7 大部位域**（`headwear`、`handwear`、`upper_body`、`lower_body`、`footwear`、`bag`、`object`），通用色卡池按 `body_zone` × `primary_hex` 色距优选；严防地面大件（扫地机/行李箱/家电）误入桌面台面；缺乏匹配实景或专品/同形态桶线稿时触发 `SKIPPED` 拦截跨类目串图；支持 `--vlm-url`（仅 `http/https`）复核。
6. **上游多视图真值锁与缺背红线**：
   - 上游 `wupin-duoshitu` 核准的 `HasVisibleLogo` 与 `96` 字内 `LogoFact`（含 `商品文字：...`）享最高优先级，Stage-2 不得推翻；正确识别“正标+素背”复合描述并保护 `N`/`NY`/`VC`/`B5` 等字母标不被尺码正则误切；
   - Prompt 按领型/拉链/有无 Logo/`is_indoor`/7 大部位动态自适应（素面圆领不注胸标词，室内不注户外树荫词），`has_back=false` 时 Stage A/B 强锁禁拍背影背面。

## 调用契约

- `python3 -B scripts/prompt_orchestrator.py orchestrate --json-stdin [--input-file PATH] [--vlm-url URL]`：后端全量编排与资产联动 JSON
- `python3 -B scripts/prompt_orchestrator.py render-shots --json-stdin [--input-file PATH]`：已有 `shots_plan` 归一化景别与本地取景预览/抗锯齿线稿合成
- `python3 -B scripts/prompt_orchestrator.py plan-post --mode single --env-mode multi_angle [--lighting-style jd_daylight|blue_hour_flash|night_flash] [--vlm-url URL] ...`：CLI 单篇调试与 `copywriting_input.json`
- `python3 -B scripts/prompt_orchestrator.py split-grid --input <GRID_IMG> --out-dir <OUT_DIR>`：2×2 四宫格中缝智能净切（需 Pillow + NumPy）
