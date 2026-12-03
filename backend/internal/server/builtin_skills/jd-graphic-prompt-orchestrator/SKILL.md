---
name: 图文Prompt编排
description: 面向京东种草与贝壳 AIGC 内容管理平台的纯标准库图文 Prompt 编排技能（v3.2），基于 16:9 商品多视图与系统实拍视觉资产库，执行商品真实结构/室内专项器物感知、场景准入 SKIPPED 门禁、先选景再定姿、3 镜头眼神与朝向分化、6 大部位域精准识别、SKU 优先性别年龄段锁定、无背面禁拍锁、部位自适应色卡、拆分纯文本机位与光影规则、Scene Pack 多视角轮换与单图四镜头（4 参）编排，并支持可选 --vlm-url 多模态重审。
when_to_use: 当需要为京东图文 SKU 编排 3:4 单图四镜头或四宫格种草 Prompt、识别套头圆领/冲锋衣/室内专项器物、匹配系统实拍线稿/人设实图/Scene Pack 多视角纯净空镜、预览编排结果或输出 copywriting_input 与推荐 LoRA 参数时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
---

# 图文Prompt编排技能（jd-graphic-prompt-orchestrator · v3.2.1）

## 角色定位与架构职责

本技能专注 **Prompt 编排与系统视觉资产库联动**（**不直接调用外部付费生图 API**，生图统一交由贝壳平台 `aigateway` 执行）。支持在系统裸 `/usr/bin/python3`（零第三方包）及 `uv` 增强环境下 100% 稳定运行，同时向下兼容 v2.2 / v3.0 / v3.1 资产快照与 `mode="grid"`。

核心能力（v3.2.1 升级亮点）：
1. **人物三视图设定板防串格指令（`16:9 · 1×4` 纯白底，`<Picture 2>` 穿戴约束）**：
   - 当人设为平台内置「人物三视图」（`16:9 · 1×4` 纯白底设定板：正/侧/背全身三视图 + 正面头肩特写）时，`<Picture 2>` 明确约束：**仅从 `<Picture 2>` 第 4 格头肩特写与前 3 格全身比例抽取同一东亚素人的五官骨相、发丝肤质与体态用于自然转头，严禁在单张成图中出现 1×4 多格分割排版、纯白棚底或设定板里的基础素色T恤/休闲裤鞋**。
1. **消除硬编码场景冲突与纯空镜驱动**：
   - 当挂载实景空镜参考图（`attach_env=True`）时，完全剔除 `archetype['scene_desc']`（如硬编码的"户外公园步道与石阶"）及 `color_rule['background_desc']`，Prompt 场景描述 100% 跟随所选空镜的 `title`、`env_prompt_cn` 与 `lighting_tag`（室内飘窗绝不混入户外石阶/长椅词条）。仅在无外挂空镜参考图时启用默认回退描述。
2. **商品真实结构感知 (`detect_garment_and_object_profile`)**：
   - 精准区分 `pullover_crewneck`（圆领套头卫衣/毛衣）、`pullover_hoodie`（连帽套头卫衣）、`zip_outerwear`（拉链冲锋衣/夹克/羽绒服）、`indoor_specialty_object`（365nm 鉴玉紫光手电、泳镜等室内/专项器物）、`general_wearable`、`general_object`。
   - 对套头圆领/套头连帽上装自动将镜头 2/4 改编为"轻挽罗纹袖口/轻理圆领罗纹领缘/罗纹走线与印花微距"，**严禁出现"拉高防风立领 / 捏门襟拉链 / 撕魔术贴调节袢 / 压胶拉链头"**，并在抽取线稿池时优先剔除需要拉链/立领的线稿。
3. **语义场景准入门禁与 `status: "SKIPPED"`**：
   - 对每张候选空镜按 `product_mode`、`body_zone`、`scene_affinity_tags`、`env_variant` 语义打分排序，替代纯哈希盲选；
   - 若商品为 `indoor_specialty_object`（如 365nm 紫光鉴玉手电、泳镜）且实景空镜库无匹配专项场景时，立即返回 `{"status": "SKIPPED", "skipped": true, "skip_reason": "...", "shots_plan": [], "single_prompts": {}}`。
4. **先选景再定姿 (`has_seating` / `has_bench`) 与 3 镜头眼神朝向分化**：
   - 先选定纯净空镜 `picked_env` 再筛选线稿：当空镜无椅面（`has_seating=false`）时严格剔除 `SEATED_FULL` / `requires_seating` / `has_baked_bench` 线稿，自动改用站立/行走/半身；当有石阶无木椅（`has_seating=true, has_bench=false`）时剔除 `has_baked_bench` 线稿并注入**"仅借助实景画面中真实存在的石阶/石块自然坐姿，严禁凭空添画公园木条长椅"**。
   - 严格区分 4 镜头 `head_and_gaze` 与 `action_and_hands`（防止连出 3 张直视镜头大头照）：
     - Shot 1：正面微偏 10°~15° 自然平视镜头；
     - Shot 2：头颈侧转 35°~45° 低眸垂视袖口/帽檐/领口/步伐细节，**明确不看镜头**；
     - Shot 3：行进/驻足抓拍侧头 45°~60° 望向远景自然风光，**明确不看镜头**；
     - Shot 4：`include_persona_ref=false` 无头局部微距特写。
5. **多模态重整合上下文与可选 `--vlm-url`**：
   - `orchestrate` 返回 `version: "3.2.0"`、`skipped`、`skip_reason`、`garment_profile`、`candidate_envs`（最多 4 组）、`candidate_poses`（最多 8 条含站姿/走姿替代）、`vlm_reintegration_context`，并在 `shots_plan[i]` 中新增 `head_and_gaze` 与 `action_and_hands`。
   - `orchestrate` 与 `plan-post` 均支持可选 `--vlm-url`（标准库 `urllib.request` 调用外部多模态重审接口，断网/超时安全回退）。
6. **保留 v3.1 全套核心能力**：
   - 6 大部位域精准识别（`headwear`/`handwear`/`upper_body`/`lower_body`/`footwear`/`object`）、SKU 优先性别与年龄段人设强锁、无背面锁（`has_back=false`）、部位自适应色卡（`zone_overrides`）、拆分纯文本 `camera_rules` 与 `lighting_rules`、`--env-mode multi_angle|single` 同景多视角轮换与静物三图融合（`object-single-3ref`）。

## 调用契约

- 后端调用入口：`python3 scripts/prompt_orchestrator.py orchestrate --json-stdin [--vlm-url URL]`
- 本地调试入口：`python3 scripts/prompt_orchestrator.py plan-post --mode single --env-mode multi_angle [--vlm-url URL] ...`
