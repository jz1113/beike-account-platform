---
name: 图文Prompt编排
description: 面向京东种草与贝壳 AIGC 内容管理平台的纯标准库图文 Prompt 编排技能（v3.8.0），基于 16:9 商品多视图与系统实拍视觉资产库，支持第4镜方案A满四镜不重复线稿绑定、四镜黄金景别与 50mm f/2.2 光学虚化节奏、跨帖 pitch:* 与 src_scale:* 透视标签智能配对、软壳/三合一/硬壳精准材质去串词、340~540 字零冲突摄影短指令、`pure_cn_prompts` 纯中文直出、商品真实结构感知、SKIPPED 门禁、6 大部位域识别与可选 `--vlm-url` 多模态重审。
when_to_use: 当需要为京东图文 SKU 编排 3:4 单图四镜头或四宫格种草 Prompt、导出纯中文直出提示词、识别套头圆领/软壳/三合一/冲锋衣/室内专项器物、匹配系统实拍线稿/人设实图/Scene Pack 多视角纯净空镜、预览编排结果或输出 copywriting_input 与推荐 LoRA 参数时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
---

# 图文Prompt编排技能（jd-graphic-prompt-orchestrator · v3.8.0）

## 角色定位与架构职责

本技能专注 **Prompt 编排与系统视觉资产库联动**（**不直接调用外部付费生图 API**，生图统一交由贝壳平台 `aigateway` 执行）。支持在系统裸 `/usr/bin/python3`（零第三方包）及 `uv` 增强环境下 100% 稳定运行，同时向下兼容 v2.2 / v3.0 / v3.1 / v3.2 / v3.3 / v3.4 / v3.5 / v3.6 / v3.7 资产快照与 `mode="grid"`。

核心能力（v3.8.0 升级亮点）：
- **零算力成本摄影师构图与手机倍数引擎（联动 `photographer-composition`）**：
  - 每镜自动输出 `zoom_factor`（`0.7x`/`1x`/`1.2x`/`1.5x`/`2x`/`3x`）、`focal_equiv`、`camera_pitch_label`、`composition_rule` 与 `anti_defect_guards`；
  - 传入 `compose_out_dir` 且源图宽高 `>= 128px` 时，纯本地 CPU 毫秒级执行空镜 `dHash` 去重变焦、电线割颈线避让裁切、线稿几何方盒/栏杆尺规净底与贴边防悬空重排，落盘 `recomposed_pose_path`、`zoomed_env_path` 与 `viewfinder_path`（额外生图算力费用 = 0）。
- **方案 A 满四镜不重复线稿绑定 + 精简 5 段式摄影师 Prompt（v3.8.0）**：
  - 第 4 镜在无真实局部微距线稿时（如真实冲锋衣库 `MACRO_DETAIL=0`），自动从非无头真人池无放回抽取第 4 张不重复真人线稿（优先 `CHEST_HALF -> THREE_QUARTER -> FULL_BODY -> SEATED_FULL`），同步切换 `effective_scale`、`include_persona_ref=True`、`ref_roles=["multiview","persona","pose","env"]` 与 `"侧身袖口/门襟互动半身"`，彻底消灭盲生假手；
  - 升级 `upper_body` 四镜构图节奏：Shot 1 `FULL_BODY` 全身环境穿搭封面（26mm f/4.0、人物占 22%~28%、头顶留白约 30%、露裤鞋）、Shot 2 `CHEST_HALF` 50mm f/2.2 适度光学虚化近景、Shot 3 `SEATED_FULL` 错位机位动态/坐姿全身、Shot 4 真人半身互动或真微距；允许门襟立领顺应线稿自然微调；
  - 支持跨帖 `pitch:*` + `src_scale:*` 智能配对与 Shot 3 机位俯仰错位（`low_angle_up` -> `蹲低广角仰拍 15°~22°`、`high_angle_down` -> `高处微俯拍 15°~25°`）；
  - 修复软壳/三合一/抓绒/羽绒/硬壳材质精准识别防串词，运行时剥离人设假笑与固化头姿污染词并支持动作驱动四镜鲜活眼神落点；
  - 废除默认双份 `shot_2_shot1_anchor` 生成，将单镜 `prompt` 精简为 **5 段直白清晰、零内部矛盾、340~540 字以内的纯视觉摄影指令**。
- **空镜景别 × 线稿景别透视配对 + 反 AI 假笑与反黄蜡皮一体锁（v3.7.0）**：
  - 同组抽选的 4 张实景空镜严格按 `source_shot_scale`（`FULL_BODY` / `THREE_QUARTER` / `CHEST_HALF` 等）与各分镜目标线稿景别做最优无放回配对，并注入地平线与近景比例透视锁，严禁半身人像贴进远景山峰悬崖；
  - 新增反 AI 营业假笑铁律（双唇自然轻合平直放松，严禁嘴角刻意对称上扬）与背景同色温原片肤色锁（彻底摒弃暖橘黄琥珀色蜡像皮与柔焦磨皮感）。
- **iPhone 原生手持随手拍光学物理配方 + Stage-2 VLM 看图核验模板（v3.6.0，v3.8 已升级为全 4 镜并发 `persona_sheet_1x4`）**：
  - 彻底清除「均匀包裹」「高光不溢出」「剔除环境绿植偏色」「正面阴影充分补亮」「居中呼吸留白」等商业 HDR / 影楼平光反自然词，替换为真实日光/树荫光比反差（下颌、颈窝、腋下与衣摆折痕真实压暗过渡阴影，拒绝 HDR 阴影提亮与影楼补光板）、`@图4` 天空与周边实景地面微弱环境反射色溢（Ambient Color Spill）、`26mm f/4.0` 全身与 `50mm f/2.2` 半身三分构图以及手机 CMOS 微米级原生锐化颗粒与未修原片肤质；
  - `upper_body` 在不遮挡胸前刺绣/印花与主门襟拉链的前提下解除 `"配饰仅用无"` 死锁，允许极简纯黑/深灰无字标单侧徒步背包肩带轻搭外肩压出真实受力衣褶；
  - 新增 `resources/stage2_vlm_facts_prompt.md` 供 Go 后端 Stage-2 看图核验与事实提取动态加载；自 v3.8.0 起已废除 `shot_k_shot1_anchor` 抠头锚定链，全 4 镜统一传入 `16:9` 四格 0° 正视人设设定板以允许自由转头、低头与仰拍。
- **第 4 镜强制真人线稿回退（方案 A）与 `第N张参考图（<Picture N>）` 双重序号硬锁**：无真局部微距线稿时不再回退两参无头盲生假手，而是强制从同性别年龄池抽取第 4 张不重复真人动作线稿并挂载 `@图2` 人设；对于`headwear`/`handwear`/`footwear` 等拥有真实无头/微距线稿的品类仍严格隔离微距与半身/全身线稿。支持接收后端看图提取的 `product_visual_facts`、`env_visual_facts`、`override_env_uid`、`disallow_seated` 二次确定性重编译。
1. **穿搭色卡按「三级类目 × 适用部位」精准匹配与防跨类目串卡（v3.5.0）**：
   - **同三级类目专属优先**：优先命中与 SKU 相同 `cat_l3` 且兼容 `body_zone` 的动态实拍色卡，按主品 `primary_hex` 色彩近邻叠加 `base_bucket` 选出最贴合方案；
   - **严禁跨类目串卡**：当新类目尚无专属动态色卡时，仅在 `cat_l3 = "通用基础"`（`is_universal = true`）的 5 大基础色桶内兜底，绝不借用其他业务类目的色卡。
2. **实景空镜组同质门禁与组内无放回抽 4 张（v3.4.0）**：
   - **同组同质与 `>= 4` 张硬门禁**：`multi_angle` 模式下仅允许组内同形态、同室内外、同昼夜时段且有效视角 `>= 4` 张的纯净空镜组入池，自动剔除 `< 4` 张残组与异景杂图；
   - **同组无放回抽 4 张**：锁定 1 组后，按 `seed + slot` 在该组全部同质视角（如 `V1..V10`）中确定性无放回抽取 4 张不重复视角并按序赋给 4 个镜头，避免每次死板只拿 `V1..V4`。
2. **服装、角色与动作-线稿强一致性锁（v3.3.1）**：
   - **动作 ↔ 线稿骨骼锁**：挂载线稿 `<Picture 2/3>` 时自动剥离泛化“素体线稿”词，并强制四肢关节/手掌落位 100% 贴合参考线稿，禁止编造插兜或抱胸等冲突手势；
   - **服装与陪衬确定性锁**：自动收敛陪衬裤鞋的斜杠/“或”多选词为唯一单色单款，并注入 `【全篇4图服装与穿法强一致锁】`（统一拉链高度/连帽垂后状态）；
   - **角色一致性锁**：输出 `consistency_locks` 标明当前人设模式（设定板实图 vs 纯文本锚定），无实图时不叠加单镜头随机表情以防跨镜换脸。
1. **快照相对路径自动回溯解析**：读取嵌套目录下的 `index_snapshot.json` 时，自动向祖先目录回溯 4 层解析 `data/uploads/jd_visual_assets/...` 相对路径，跨目录调用 100% 命中真实线稿与空镜资产。
2. **动态人设性别自愈与合规去遮挡**：对纯文本动态人设卡自动核验文本语义与 `gender` 标签（如正文中出现女性描述却误标 `male` 时自动纠偏），并剔除“佩戴墨镜/太阳镜/口罩”等违反京东种草露脸人审规范的遮脸词。
3. **动态蒸馏语料去噪**：自动清除内部工程编号、样本统计与英文标签（如 `视角01/10`、`基于 133 张样本归纳`、`lighting_tag=...`、重复色温），并完整透传 `exposure_rule` 光影细节；泛化动作描述由部位×服饰细类手部微交互词库接管。
4. **空镜 `palettes` 明度测光与同组昼夜一致性锁（`--lighting-style`）**：自动测算 `bg_upper` 明度识别死黑夜景与蓝调时刻；默认 `jd_daylight` 模式规避死黑夜景并锁定同组同昼夜视角，同时支持按需切换 `blue_hour_flash` / `night_flash`。
5. **标杆级三层空间纵深、De-Slop 物理微质感与 `pure_cn_prompts` 纯中文直出**：按景别注入三层空间纵深与面料折痕/压胶/大底肌理去塑料感约束，补全 `翠绿/草绿/克莱因蓝/姜黄` 色彩识别、修复 `"肩背余量"` 正则误删，并同步生成零英文、零标签的纯中文六段式提示词（`pure_cn_prompts` / `shots_plan[i].clean_prompt_cn` / `prompt_shot_*_pure_cn.txt`）。
6. **继承 v3.2.1 全套核心门禁与编排能力**：
   - 人物三视图设定板防串格指令（`<Picture 2>` 穿戴约束）、消除硬编码场景冲突、商品真实结构感知（`pullover_crewneck`/`zip_outerwear`/`indoor_specialty_object`）、语义准入 `SKIPPED` 门禁、先选景再定姿（`has_seating`/`has_bench`）、3 镜头眼神朝向分化、6 大部位域、无背面禁拍锁、部位自适应色卡与可选 `--vlm-url` 多模态重审。

## 调用契约

- 后端调用入口：`python3 scripts/prompt_orchestrator.py orchestrate --json-stdin [--vlm-url URL]`
- 本地调试入口：`python3 scripts/prompt_orchestrator.py plan-post --mode single --env-mode multi_angle [--lighting-style jd_daylight|blue_hour_flash|night_flash] [--vlm-url URL] ...`
