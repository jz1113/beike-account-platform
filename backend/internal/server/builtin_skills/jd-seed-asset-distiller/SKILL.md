---
name: 视觉素材提炼
description: 京东种草实拍数据清洗、全量素材动态提炼与 LoRA 炼丹包构建工具（jd-seed-asset-distiller · v7.0.0）。支持 `prescreen` 本机 Apple Vision 零 GPU 多核断点预筛、PRO 6000 全常驻 `Qwen-Image-2.1-Turbo`（LaMa 预擦除 + 局部肌理精修 + YOLO/VLM 双重残留门禁）、v7.0 `场景/{室内,室外}/{人物空间,桌面台面,手持近景}` 与 `动作/{通用素体4池, 手部特写/<类目>, 静物构图/<类目>}` 分层架构，以及 `reorganize-pack` / `sync-pack` 一键维护。
when_to_use: 当需要从电商/种草实拍图库执行零 GPU 多核预筛（prescreen）、按系统在产类目均衡移库、全量动态提炼统一画风动作线稿与种草语义、全视角实景空镜（含 dhash 与季节植被标签）、纯文本素人骨相特征、动态部位配色卡或构建 zero-EXIF 自然中文打标的 LoRA 炼丹包并导入贝壳平台时自动激活
builtin_tools: [run_skill_script]
python_packages: [pillow, numpy]
system_bins: [python3, swiftc]
---

# 视觉素材提炼（jd-seed-asset-distiller · v7.0.0）

## Overview

面向任意电商/种草品类的实拍图库（`/Volumes/H/运动户外` 与精品分级池 `/Volumes/H/运动户外_精品池/{在产类目, 剩余类目}`，及后续手机/电脑等 3C 品类），在**严格保持原始采集目录绝对只读**的前提下，按「**有多少合格实拍素材，就动态洗出多少资产**」的原则产出标准视觉资产包 `/Volumes/H/种草图文资产库`，并与贝壳 AIGC 内容管理平台及 Skill 2（`图文Prompt编排` / `jd-graphic-prompt-orchestrator`）闭环联动。

**五大核心视觉资产全部解除固定数量与固定模板写死（所有 `--max-*` 上限参数默认 `0` = 不限）**：

- **`01_full_corpus_db/`**：全量实拍索引与特征数据库。
- **`01_merged_sources/`（默认关闭，仅当设置环境变量 `DISTILL_MIRROR_RAW_SOURCES=1` 时生成）**：v5.0 起默认不再拷贝留存原图核对镜像库，彻底避免原图轨迹进入产线目录。
- **`lora_alchemy_pack/`（轨道 B 独立 LoRA 炼丹包 · v5.2）**：物理隔离于 `03_system_assets_pack/`，支持直连 `/Volumes/H/运动户外_精品池/在产类目` 与 `.distill_cache` 预筛缓存：经 `--accurate` OCR 二次扫文字、全图重编码为无 EXIF 的 `3:4` 纯净 JPG（`ootd_0001.jpg` / `stilllife_0001.jpg`）并配对零 `#HEX` 色号污染的自然中文 `.txt` 解耦打标，附带支持 `3:4` 分桶与 Cosine 调度的 `ai-toolkit` 配置、显存防冲突 `run_train.sh` 及 `lora_alchemy_pack.tar.gz`。
- **中文分层视觉资产包（v7.0.0 现行默认，直接落盘于 `/Volumes/H/种草图文资产库`，向下兼容 v6.x 与旧版 `03_system_assets_pack/`）**：
  1. **`动作/`（4 大通用人体素体池 + 2 大专品 `<类目>` 隔离池 · 零散 `.json` 混排）**：
     - 通用人体素体（`cat_l3: ""` 全品共享）：`动作/人物全身/全身1.jpg..`、`动作/人物坐姿/坐姿1.jpg..`、`动作/人物半身/半身1.jpg..`、`动作/下肢鞋履/鞋履1.jpg..`。
     - 专品结构线稿（按三级类目建子目录，`strict_cat_only: true` 强锁 `cat_l3`，保留原物品真实结构轮廓并彻底抹除品牌 Logo/文字/屏幕图案）：`动作/手部特写/<类目>/<类目>_手部1.jpg..`、`动作/静物构图/<类目>/<类目>_静物1.jpg..`。
  2. **`场景/`（全品类共享纯净空镜 · 室内/室外 × 3 种镜头承载空间）**：
     - 目录与命名：`场景/室内/人物空间/室景1-1.jpg..`、`场景/室内/桌面台面/室桌1-1.jpg..`、`场景/室内/手持近景/室近1-1.jpg..`、`场景/室外/人物空间/外景1-1.jpg..`、`场景/室外/桌面台面/外桌1-1.jpg..`、`场景/室外/手持近景/外近1-1.jpg..`；索引写入 `carrier_type`（`human_space | tabletop | handheld_bg`）并收拢于 `规则/场景索引.json`。
     - v7.0 空镜擦除修复：服务端统一先由 `YOLO11x + BiRefNet + OCR` 提取掩码并跑常驻 `LaMa` 像素级预擦除垫底，再局部连续性精修并仅在掩码内羽化回贴 2K 原背景，彻底根治白边留人与原鞋留桌；落盘前强过 `YOLO11x` 前景残留门禁与 `--step analyze` 默认 VLM 空镜复检。
  3. **`色卡/`（实拍校准 + 动态 HSV 聚类部位自适应色卡 · 100% 纯图无类目子目录）**：
     - 目录与命名：扁平纯图 `色卡/色卡1.png`..`色卡N.png`（`1200×900` 高清 PNG，前 5 张为通用基调色桶，其余为实拍聚类配色方案；`cat_l3: "通用基础"`, `is_universal: true`，靠 `body_zone` + `primary_hex` 色距全品通用匹配）；色卡数据矩阵收拢于 `规则/色卡矩阵.json`。
  4. **`规则/`（全库全部 JSON 索引、规则与总清单统一收纳目录，兼容旧 `cards/`）**：
     - 包含 `规则/资产清单.json`、`规则/动作索引.json`、`规则/场景索引.json`、`规则/色卡矩阵.json`、`规则/素人骨相卡.json`（纯文本素人骨相档案，`prompt_only: true`、`file_path: ""`）、`规则/机位规则.json`（`CHEST_HALF` 强制 `50mm f/2.2` 等效 2x 人像光学虚化，`FULL_BODY`/`SEATED_FULL` 采用 `26mm f/4.0` 与头顶 28%~32% 留白）及 `规则/光影规则.json`（所有场景 `lighting_tag` 100% 闭合）。
     - 平台本地网关桥（`/vlm` / `/vlm_batch`）默认 `MaxTokens: 6144`，兼容 `glm-5.3-flash` 推理思考链不截断。

v4.4 变更（在 v4.3 基础上根治男款串女体与 JSON 错标）：
- **男女性别解耦与体态硬锁**：`_build_mannequin_t2i_prompt` 与 5090 生图指令按单图 VLM 识别出的真实性别解耦——`male` 严禁使用易偏女体人台的 `croquis` 词汇，强制宽肩平胸直腰窄胯（`ZERO hourglass waist, ZERO hip flare`），并在复检中拦截 `feminine_body_or_pose`、`handheld_prop_leak` 与不协调跪姿；
- **像素几何 + VLM 逐图元数据自愈校准**：新增离线 `_analyze_pose_wireframe_geometry`（拦截无头躯干误入全身/半身槽、捕捉沙漏女体误标男款）与逐图 VLM 校对 `_calibrate_pose_record_vlm`（校对 `gender`/`age_group`/`shot_scale`/`has_back_pose`/具体纯中文动作描述）；
- **统一关节点读取与 `asset_uid` 重算**：`_joint_xy` 兼容 Apple Vision 字典结构修复背影与动作判断；汇总阶段支持淘汰残次项并严格按最终校准属性重算 `asset_uid`（不再沿用旧后缀或被空白模板覆盖）；
- **人物三视图提示词 + 按需懒生成支持**（*注：已被 v5.1 纯文本素人骨相档案替代，彻底废除 `16:9 · 1×4` 棚拍设定板及图片缓存，`validate-dynamic` 兼容空 `multiview_prompt_cn`*）。

v4.5 变更（彻底封堵特写擦除糊斑空镜与网红假人感母版）：
- **空镜源图特写过滤与像素纯度硬门禁**：`distill_dynamic_scenes` 预过滤 `MACRO_DETAIL` / `HAND_DETAIL` / `HEAD_CLOSEUP` 及 `person_area_ratio > 0.52` 的大特写源图；`_check_env_sheet_purity` 与 `_verify_env_sheet_vlm` 拦截纯散景糊斑、白昼黑洞顶（`top_luma < 36`）、大面积白斑擦除痕迹及户外场景幻觉室内水泥灰墙；
- **人设骨相去网红化**：延续自然真实普通中国街头素人微不对称骨相与原生肤质，严禁韩系磨皮网红脸与商业棚拍硬照感（*注：原 `1×4` 三视图母版逻辑已被 v5.1 纯文本素人骨相档案替代，直接注入 Stage A 实景首镜定妆*）。

v4.6 变更（剔除无人风景残留 + iPhone 随手拍光学与无假笑冷调优化）：
- **wearable 空镜强行真人出场门禁与源图景别透传**：`_is_env_suitable_source_img` 强制要求穿戴类空镜源图必须 `has_pose=True` 且 `0.075 <= person_area_ratio <= 0.52`、严禁 `MACRO_DETAIL/HAND_DETAIL/HEAD_CLOSEUP/LOW_ANGLE_SHOE`，彻底清零纯风景/动物/蚂蚁远景；并透传 `source_shot_scale`、`source_person_area_ratio` 与 `scene_tags` 内的 `src_scale:<SCALE>` 供编排器按景别配对；
- **去商业假笑与 5600K 原片肤色约束**：摒弃暖黄蜡像偏色、柔焦磨皮与营业假笑（*注：原 `16:9` 素人三视图母版渲染已被 v5.1 纯文本素人骨相档案替代*）；
- **清除商业 HDR / 影楼平光反自然词**：`camera_rules.json` 与 `lighting_rules.json` 全面替换为真实日光/树荫光比、微弱环境反射色溢、`24mm–28mm` 朋友手持三分构图及 CMOS 颗粒描述。

v4.7 变更（3D 机位俯仰透视配对 + 鲜活眼神微动作 + 50mm 半身人像镜头升级）：
- **动作线稿与空镜机位俯仰标签闭环**：离线/在线基于关节点眼耳垂差、腿躯透视比与垂直留白计算 `camera_pitch`（`low_angle_up` / `high_angle_down` / `eye_level`）与 `scale_bucket`（`wide_env` / `seated_env` / `close_half`），分别写入 `pose_singles` 与 `env_sheets` 顶层字段及 `scene_tags`（`pitch:*`、`scale_bucket:*`、`src_scale:*`、`area_ratio:*`），并为每条动作补全鲜活眼神与微动作提示 `expression_cue` / `micro_action_cue`；
- **人台 t2i 显式提取 `camera_pitch_deg` 与 3D 透视防压扁**：`_extract_clean_pose_kinematics_with_gender` 与 `_build_mannequin_t2i_prompt` 显式写入 `camera_pitch_deg` 与 `Perspective Rule`，严禁将俯仰机位压扁为 0° 正交教科书图；
- **人设姿态污染词剥离**：`_strip_persona_wearable_noise` 清除墨镜/帽子/穿搭及固化低头远望等姿态污染词（*注：原“彻底剥离笑意/微笑”及“16:9 第 4 格 0° 正对镜头特写设定板”已被 v5.1 纯文本素人骨相档案与真实种草微神态替代——日常抓拍保留松弛浅笑/垂眸专注/随性偏头等自然神态，仅禁商业假笑与夸张露齿大笑，不再输出或校验 1×4 设定板*）；
- **机位/光影规则升级**：`CHEST_HALF` 改用 `50mm`（等效 50mm–70mm 手机 2x 人像镜头）`f/2.2` 立体空间剥离浅景深；`FULL_BODY` 与 `SEATED_FULL` 采用 `26mm f/4.0` 与头顶 28%~32% 开阔空间留白；全量清除硬编码 `"周边草木地面"`，统一改为 `"周边实景地面与环境"`。

v4.8 变更（零 GPU 多核断点预筛 + 扁平目录原生支持 + PRO 6000 全常驻高速清洗）：
- **新增 `prescreen` 本机零 GPU 多核断点预筛子命令**（`scripts/corpus_prescreener.py`）：全面兼容 `<类目>/<post_id>-<view>.<ext>` 扁平母库、三级分档 `优质/普通` 与二级目录；通过 8 线程 `3:4` 比例/拼图过滤 + 6 线程 Apple Vision 并发探针（实测 ~65 张/秒），按类目落盘 `prescreen_cats/<cat_fs>.json` 原子断点缓存（支持 `--categories` 增量续跑），输出 `prescreen_report.json` / `prescreen_summary.md`、隔离鞋靴平铺无骨骼图（`zero_vision`），并生成 `v40_scanned_posts.json` / `v40_scanned_posts_curated_quota.json` / `v40_scanned_posts_core_db.json`；
- **`distill-dynamic` 新增 `--scan-preset {auto,full,curated,core}` 与千级大库免冗余拷贝**：支持零重扫直接读取预筛生成的精品配额（`curated`）或在产核心类目（`core`）缓存，`--categories` 支持从总缓存秒级内存切片，且超过 `5,000` 张图的大池自动跳过 `01_merged_sources` 物理镜像拷贝；
- **PRO 6000（96GB）全常驻方案与双向传输瘦身**（`scripts/pro6000_server/`）：集成 `MiniMax-H3-Image`（`<Picture 1>` + `1024×1376`/`1152×1536` 1:1 RoPE 网格）+ 复用常驻 32B `Qwen3-VL` 免 API 费 `/vlm` 与动作/材质并排复检 + `BiRefNet`/`YOLO11x`/`LaMa`，并对线稿（8-bit 灰度 PNG）与空镜（`JPEG q=96 subsampling=0`）及 >550KB 大图上行做传输瘦身（v5.3 起空镜直接透传落盘 `4:4:4` `.jpg`，不再二次膨胀为 PNG）。

v5.6.0 变更（先出图后分析两阶段解耦加速 + Qwen-Image-2.1-Turbo 原生多流部署）：
- **根治生图期 VLM 锁争抢（先出图后分析）**：`distill-dynamic` 新增 `--step gen`、`--step analyze` 与 `--defer-vlm`——Phase 1（`gen`）携带 `skip_vlm=1` 跳过生成链路内全部实时 VLM 同步调用（静物改走毫秒级 YOLO 判定），将原图/线稿映射暂存于 `.distill_cache/deferred_vlm_manifest.json`（绝不污染 `03_system_assets_pack/`）；Phase 2（`analyze`）集中跑满服务端微批 VLM 队列（`max_tokens` 收紧至 220~260）一次性产出 `persona_cards.json`、精校 `pose_singles/*.json` 并剔除残次图；支持 `--step all --defer-vlm` 一键串联。
- **PRO 6000 原生集成 `Qwen-Image-2.1-Turbo`**：新增 `scripts/pro6000_server/setup_qwen_image21_pro6000.sh` 一键拉取 8 步蒸馏 BF16 权重至 `/root/autodl-tmp/models/Qwen-Image-2.1-Turbo`（仅占 ~33GB 显存）；`fast_vision_server.py v6.0` 自动优先启用 `QwenImage21Pipeline`（5 路 DiT 流 + 原生 `768×1024` + TF32 + `yolo_lock/biref_lock` 解耦 + `LaMa <= 10%` 扩域与 2K 羽化回贴 + `Qwen3-VL-8B` 16 并发微批 + `FAST_VISION_LOCAL_LOOPBACK=1` 零拷贝直读），并向下兼容回退 `MiniMax-H3-Image`。
- **耗时预估与自动停机**：`prescreen` 新增 Qwen-Image-2.1 两阶段预估工时；`run_curated_2h_batch_pro6000.sh` 升级为 4 路并发 `ssh tar` 收发 + `gen -> analyze` 流水线并支持 `AUTO_SHUTDOWN_REMOTE=1` 校验通过后自动关停云端实例。

v6.2.0 变更（极简纯图目录 + 「边生成边回传」微批流水线）：
- **极简纯图直铺（`Schema v6.2.0`）**：`动作/`（`动作1.jpg`..、`静物1.jpg`..）、`场景/`（`场景1-1.jpg`..、`静物场景1-1.jpg`..）与 `色卡/`（`色卡1.png`..）100% 纯图直铺，彻底取消子目录、前导零下划线及单图 `.json` sidecar 混排；全部 7 份 JSON 索引与规则集中收纳进 `规则/`（`资产清单.json`、`动作索引.json`、`场景索引.json`、`色卡矩阵.json`、`素人骨相卡.json`、`机位规则.json`、`光影规则.json`）。
- **增量只追加不变量**：按微批追加清洗新类目时，存量动作/场景/色卡/人设文件与编号（`动作1..N`、`场景1-1..`、`色卡1..M`）原地保留不动，新增资产向后顺延追加，`deferred_vlm_manifest.json` 精准跟踪 `cat_l3` 并在 `--step analyze` 完结后自动清理消费键。
- **边生成边回传（GPU 零停顿 · `run_curated_2h_batch_pro6000.sh`）**：云端按 `BATCH_SIZE_CATS=1`（默认每 1 个类目为一批）连续执行 `--step gen` + `--step analyze`，每批完结瞬间冻结 `ready_batches/batch_${b}/READY` 与增量列表 `delta_files.txt` 后 GPU 立即继续下一批；本机后台单写者队列每 10s 自动嗅探 `READY` 并以 4 路 `ssh tar` 流并行增量拉回本批图片与 `规则/*.json`，本机渲染 `PingFang SC` 色卡与规则并实时执行 `validate-dynamic` 校验（支持 `AUTO_ARCHIVE_CLEANED=1` 自动归档至 `已经清洗/`、`AUTO_SHUTDOWN_REMOTE=1` 全部终验后自动关机）。

v6.0.0 变更（5 项线稿规则修复 + `5_pose_pools_x_3_dim_envs` 契约统一 + 6 项 PRO 6000 极速优化）：
- **5 项线稿与语义规则修复**：1）`_check_pose_limb_watertightness` / `_check_pose_limb_watertightness_srv` 升级为底边裁切封口 + 大腿（`0.48..0.68`）/小腿（`0.70..0.90`）双段逐行扫描，精准拦截单侧/双侧缺线残次稿且不误杀 7 分/坐姿裁切图；2）移除服务端 `_build_pose_prompt` 长度早退旁路，统一强制背影后脑勺无十字无耳、严禁胸肌/腹肌/内裤接缝线、`SEATED_FULL` 悬空去底座；3）PRO 6000 出图跳过客户端重复 `_normalize_wireframe_visual_style` 二次阈值劣化；4）清理 `_infer_offline_pose_phrase` 命中 `prompt_orchestrator.py` `generic_pose_markers` 黑名单的全部模板套话并统一枚举归一化；5）`validate_dynamic_pack` 完整闭环检查 `pose_pool`、`scene_usage` / `space_env` / `season_tag`、`asset_uid` 与相对 `file_path`。
- **v6.0.0 标准契约统一（兼支持 v6.1.0 中文目录结构）**：`pose_singles` 统一输出 `pose_pool`（`WEAR_FULL | WEAR_UPPER | WEAR_FOOT | STILL_PAIR | STILL_ITEM`）、`asset_uid`、`file_path`、`requires_seating`；`env_sheets` 统一输出 `scene_usage`、`space_env`、`season_tag`、`scene_group_id`、`asset_uid`、`file_path`；`asset_pack_manifest.json` 写出 `taxonomy_mode: "5_pose_pools_x_3_dim_envs"` 与对应统计汇总。
- **6 项 PRO 6000 极速优化**：`Qwen-Image-2.1-Turbo` 原生 `768×1024` 推理 + TF32、`FAST_VISION_LOCAL_LOOPBACK=1` 云端回环零拷贝路径直读、`distill_dynamic_personas_text_only` 与 `analyze_deferred_pack`（人设/动作校准/可选空镜）全面接入 12~16 并发 `/vlm_batch`、`yolo_lock` 与 `biref_lock` 锁分离、`LaMa <= 10%` 扩域与 2K 非遮挡羽化回贴、`run_curated_2h_batch_pro6000.sh` 4 路并发 `ssh tar` 传输。

v5.5.0 变更（静物手持与桌面旁侧陪衬物重构 + 跨类目防串图 + PRO 6000 异步双流加速）：
- **彻底废除静物单调长方体盒子**：`run_obj_blueprint` 与 `dynamic_distiller.py` 改为 `Qwen3-VL` 自动区分 `handheld`（手持）/ `tabletop_props`（桌面含旁侧陪衬物）/ `mounted_solo`（挂载单品）并用 H3 实景线稿重绘——手持保留带指腕关节圆环的素体抓握姿态与去标商品轮廓，桌面摆拍保留台面透视线、主品占位与旁侧包装盒/日历/配件等去标简化线稿；
- **桌面静物空镜保留生活陪衬物**：`env_sheets` 遇桌面静物摆拍时仅擦除主商品本体与人手、保留台面与去品牌化旁侧陪衬物，留出真实可放主品的桌面空位；
- **跨类目防串图与双流微批提速**：`_build_sidecar_id_to_png_map` 强制优先校验 `_local_png_path` 并按类目作用域隔离 `id` 映射（根治 `env-001-01` 等通用编号跨类目串图）；`fast_vision_server.py v5.2` 采用异步双流 CUDA Stream + VLM 微批与 OOM 自动退避重拾。

v5.4.0 变更（根治线稿糊粗与缺线 + 全库统一高清 4:4:4 JPG + 云端 2 小时批跑脚本）：
- **废除放大膨胀糊化 + 滞后保墨与高清 JPG**：`_normalize_wireframe_visual_style` 与 PRO 6000 `_postprocess_mannequin_png` 彻底废除 `2.8x` 放大、`MaxFilter(3)` 膨胀与硬截断，改用双阈值滞后保墨（保留受光侧浅灰细线）+ 连续平滑抗锯齿，直出 `4:4:4` `q=95` `.jpg`；
- **三重防缺线门禁**：PRO 6000 常驻 `BiRefNet` 对浅色肢体/背景低对比度边界做轮廓增强；Prompt 与 Qwen3-VL 复检强锁 `100% CLOSED UNBROKEN LIMB CONTOURS`；新增双侧下肢水密漫水填充检测（`_check_pose_limb_watertightness`）拦截断口并支持 `distill-dynamic --repair-broken` 原地重绘修复；
- **一键云端 2 小时极速批跑与存量恢复**：新增 `restore-poses-jpg`（从只读原始细腻备份一对一恢复并转高清 `.jpg`）与 `scripts/pro6000_server/run_curated_2h_batch_pro6000.sh`（自动上传在产核心精品池至云端本机回环并发跑完并修复缺线，总耗时约 `1.65~1.8h`）。

v5.1.0 变更（彻底废除 `1×4` 白底设定板 + 4 维动作语义 + 空镜 `dhash`/季节植被特征）：
- **纯文本素人骨相档案契约**：`cards/persona_cards.json` 彻底废除 `16:9` 白底 `1×4` 棚拍设定板，严格锁定 `prompt_only: true`、`file_path: ""`（允许 `multiview_prompt_cn` 为空或仅作 Stage A 纯文字骨相锚点），`validate-dynamic` 绝不因缺旧版 `1×4` 提示词报错；
- **4 维动作种草语义与真实微神态**：`pose_singles` 全量补齐 `pose_family` / `gaze_mode` / `expression_vibe` / `prop_tag`，配合日常自然微表情（松弛浅笑 / 垂眸专注 / 随性偏头）供编排器消除僵硬盯镜头；
- **空镜感知指纹与季节植被占比**：`env_sheets` 自动计算 64 位 `dhash` 与 `green_foliage_ratio`，并统一归入标准 `space_type` 空间分类，供编排器跨地貌轮转与冬季降权浓绿场景。

开始任何清洗与资产提炼前，必读 [实拍清洗与双轨炼丹规范](references/distillation-guide.md)。

---

## 五大执行铁律（v5.1 / v5.2）

1. **全量动态驱动，零写死配额**：5 大资产的数量完全由输入合格实拍素材的多样性决定，校验器仅检查格式契约与 `>= 1`，严禁回退硬编码固定张数。
2. **严格男/女与年龄段分层 + 静物真实姿态 + 纯文本无帽人设**：穿戴线稿与 VLM 人设必须性别对齐并动态校准配饰穿戴部位；静物线稿 `POSE-OBJ-*` 禁止泄漏原品品牌文字/Logo，但手持图必须保留关节手握持轮廓、桌面摆拍图必须保留台面边界与旁侧陪衬物简化轮廓；人设严格锁定 `prompt_only: true`（`file_path: ""`，废除 `16:9 · 1×4` 设定板），严禁描写帽子/墨镜；线稿生成彻底禁用 `pose_mannequin_style_ref.jpg`。
3. **极简无溯源 JSON 与零 `.txt`/EXIF 残留**：`03_system_assets_pack/` 下仅保存无元数据 PNG 与极简 `.json`；`pose_singles` / `env_sheets` 移除 `file_path`、`seq`、`asset_uid`、`photographer_v2*` 与原图出处描述，改用 `id: pose-001` / `env-001-01` 并由同目录同名文件自然映射；严禁 `.txt`、`.backup_*` 或本机绝对路径（`.txt` 仅用于轨道 B `02_lora_training_pack`）。
4. **纯文本光学与光影双卡拆分**：彻底移除 `CAM-*.png` 占位图，严禁生图时误传光学示范图作为参考图。
5. **双层闭环质检与目视抽检**：线稿与空镜在生图落盘前必须同时通过像素纯度与 VLM 语义门禁；交付前必须运行 `audit-pack` 与 `validate-dynamic` 并抽样 `read_file` 目视检查线稿与空镜洁净度。

---

## 标准作业流程（v5.2）

### Step 0：十万级母库本机 M4 零 GPU 极速预筛与精品分级拆分（`prescreen` + `move-curated`）
```bash
# 1) 全库多核断点预筛（三风格分流：全身人像 + 上脚/手部特写 + 无人物平铺摆拍；精准淘汰纯风景、参数表、包装吊牌、白底与糊片）
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py prescreen \
  --input-dir "/Volumes/H/运动户外/待清洗" \
  --out-dir "/Volumes/H/运动户外_精品池" \
  --dedup-threshold 0.18 \
  --max-poses-per-cat 40 \
  --max-flatlays-per-cat 15 \
  --max-scene-posts-per-cat 15

# 2) 按系统在产类目与其余类目，将精品配额原图分拆进 /Volumes/H/运动户外_精品池/{在产类目, 剩余类目}
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py move-curated \
  --prescreen-dir "/Volumes/H/运动户外_精品池" \
  --dest-dir "/Volumes/H/运动户外_精品池"
```

### Step 1：全量动态清洗与提炼（支持 PRO 6000 单卡全常驻、精品池缓存直读或双引擎并发）
```bash
# 1) 可选：先不调 GPU 预演扫描、去重与聚类产出规模
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py distill-dynamic \
  --input-dir "/Volumes/H/运动户外_精品池/在产类目" \
  --out-dir "/Volumes/H/种草图文资产库" \
  --dry-run

# 2) 单卡 PRO 6000（96GB 自动双实例 :6006+:6007 + 768×1024 局部羽化回贴 2K + 空镜 q=90 瘦身 72% + 8 路 aes128-gcm/ControlMaster 或火山 TOS 预签名高速拉回）
# ssh autodl-h3 "bash /root/autodl-tmp/fast_distill/setup_qwen_image21_pro6000.sh"
AUTO_SHUTDOWN_REMOTE=1 bash ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/pro6000_server/run_curated_2h_batch_pro6000.sh

# 3) 多云显卡按类目原图数 LPT 负载均衡分片并行（支持 PRO 6000 / L40S / 5090 混插；完跑独立自动关机 + 本机 merge-packs 秒级无损合并）
# DRY_RUN_PLAN=1 GPU_SSH_SPECS="root@host1:port1,root@host2:port2" POOL_DIR="/Volumes/H/运动户外_精品池/剩余类目" bash ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/pro6000_server/run_multigpu_sharded_pro6000.sh
# GPU_SSH_SPECS="root@host1:port1,root@host2:port2" POOL_DIR="/Volumes/H/运动户外_精品池/剩余类目" bash ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/pro6000_server/run_multigpu_sharded_pro6000.sh
# 手动断点续拉单台云端已完成类目（兼容 v7.0 全子目录 + 8 路并发）或合并分片：
# SSH_HOST=autodl-h3 bash ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/pro6000_server/pull_and_finalize_categories.sh "跑步鞋,运动板鞋"
# /Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py merge-packs --target-dir "/Volumes/H/种草图文资产库" --shard-dirs "/Volumes/H/运动户外_分片暂存/shard_1,/Volumes/H/运动户外_分片暂存/shard_2"

# 或本机直连已有 :6006 隧道按「先出图后分析」两阶段执行（支持 --step all --defer-vlm 一键串联）：
# bash ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/pro6000_server/deploy_and_tunnel_pro6000.sh
# distiller_tool.py distill-dynamic --input-dir "/Volumes/H/运动户外_精品池/在产类目" --out-dir "/Volumes/H/运动户外_动态资产库" --h3-url "http://127.0.0.1:6006" --vlm-url "http://127.0.0.1:6006" --h3-concurrency 16 --concurrency 20 --repair-broken --defer-vlm --step all
```

### Step 2：轨道 B LoRA 炼丹包构建（零 EXIF 重编码 + 自然中文解耦打标 + PRO 6000 一键训练）
```bash
# 1) 直连精品池构造 OOTD + 平铺局部质感炼丹包（支持 --arch minimax_h3 | flux | all）
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py prepare-lora \
  --input-dir "/Volumes/H/运动户外_精品池/在产类目" \
  --out-dir "/Volumes/H/种草图文资产库" \
  --arch minimax_h3 \
  --max-ootd 200 \
  --max-stilllife 100

# 2) 打包可上传 GPU 服务器的 lora_alchemy_pack.tar.gz（云端解压后运行 STOP_VISION_6006=1 bash run_train.sh）
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py export-lora-tar \
  --out-dir "/Volumes/H/种草图文资产库"
```

### Step 3：线稿画风统一、全景审计、契约校验、打包与推送系统
```bash
# 0) 存量资产包统一线稿画风（#181818 统一线重、断线提墨、双人裁切修复与同景别画幅归一）
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py normalize-wireframes \
  --out-dir "/Volumes/H/种草图文资产库"

# 0.2) 存量资产包零画质损失极速瘦身（线稿 8-bit 灰度 PNG + 空镜 4:4:4 q=96 JPG + 清理缓存图片副本与旧 zip）
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py compact-pack \
  --out-dir "/Volumes/H/种草图文资产库" --remove-zip

# 0.5) 如需迁移历史 v4.x 资产包至 v5.x 零溯源极简契约：
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py upgrade-pack \
  --out-dir "/Volumes/H/种草图文资产库"

# 1) 对存量/增量产物执行「像素纯度 + VLM 语义复检」全景审计（加 --purge-bad 可自动清坏图与对应缓存）
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py audit-pack \
  --out-dir "/Volumes/H/种草图文资产库" \
  --vlm-url "http://127.0.0.1:16008"

# 2) 契约校验、ZIP 导出与导入贝壳系统
/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py validate-dynamic \
  --out-dir "/Volumes/H/种草图文资产库"

/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py export-system-zip \
  --out-dir "/Volumes/H/种草图文资产库"

/Users/huayuzulin/.local/bin/uv run --with pillow --with numpy python3 \
  ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py push-to-system \
  --out-dir "/Volumes/H/种草图文资产库" \
  --server "http://127.0.0.1:8080" \
  --mode local
```
