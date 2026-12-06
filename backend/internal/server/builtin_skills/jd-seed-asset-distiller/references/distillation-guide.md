# 实拍数据清洗、全量动态资产提炼与 LoRA 炼丹规范（v7.0.0）

## 一、核心原则：零溯源痕迹、统一画风与全量动态驱动

1. **原图目录绝对只读**：所有清洗与提炼产物必须落盘到独立资产库（如 `/Volumes/H/种草图文资产库`），绝不直接覆写原片内容。
2. **目录物理分治（v7.0 标准体系）**：
   - 底层母库 `/Volumes/H/运动户外`（后备原图）；
   - 精品分级池 `/Volumes/H/运动户外_精品池/{在产类目, 剩余类目}`；
   - 成品资产库 `/Volumes/H/种草图文资产库`，内含：
     - `01_full_corpus_db/`：全量采集样本索引、类目归因与统计数据库；
     - `01_merged_sources/`：**v5.0 起默认不再生成**（仅当显式设置 `DISTILL_MIRROR_RAW_SOURCES=1` 时创建），避免资产库内残留原图；
     - `lora_alchemy_pack/`（轨道 B）：独立 LoRA 炼丹包（直连精品池与预筛缓存，无 EXIF `3:4` JPG + 零 `#HEX` 自然中文 `.txt` 打标 + 开启分桶与 Cosine 调度的 `ai-toolkit` YAML + 显存防冲突 `run_train.sh`）；
     - 系统视觉资产包直接落盘于成品资产库根目录（`v7.0.0` 中文分层结构，向下兼容 `v6.x` 与旧版 `03_system_assets_pack/`）：`场景/` 按 `{室内,室外}/{人物空间,桌面台面,手持近景}` 全品类共享， `动作/` 按 `{人物全身,人物坐姿,人物半身,下肢鞋履}` 全品共享 + `{手部特写,静物构图}/<类目>/` 专品隔离，`色卡/` 直铺纯图，全部 7 份 JSON 集中收纳进 `规则/`。全部图片剥离 EXIF/XMP/tEXt，**严禁在图片目录内生成 `.json`、`.txt` 或 `.backup_*`**。
3. **有多少合格素材就洗出多少资产**：五大视觉资产全部废除固定数量写死（`--max-poses` / `--max-scene-posts` / `--max-personas` / `--max-color-clusters` 默认 `0` 表示不设上限）。

---

## 二、轨道 A：中文分层视觉资产包（v7.0.0，兼容 v6.x 与旧版 `03_system_assets_pack/`）

| 资产类型 | 新版中文目录与命名（v7.0.0） | 核心字段与门禁规范 |
| :--- | :--- | :--- |
| **动作与构图线稿库** | 通用素体：`动作/{人物全身,人物坐姿,人物半身,下肢鞋履}/*.jpg`<br>专品隔离：`动作/{手部特写,静物构图}/<类目>/*.jpg`<br>汇总：`规则/动作索引.json` | 含 `id`、`asset_uid`、`pose_pool`、`pose_category`、`strict_cat_only`、`cat_l3`（通用素体 `""`，专品池强锁真实类目名）、`product_mode`、`placement`、`body_zone`、`shot_scale`、`file_path`。 |
| **人物与静物实景空镜库** | 共享 6 池：`场景/{室内,室外}/{人物空间,桌面台面,手持近景}/*.jpg`<br>汇总：`规则/场景索引.json` | 含 `id`、`group_id`、`scene_group_id`、`carrier_type` (`human_space\|tabletop\|handheld_bg`)、`scene_usage`、`space_env`、`season_tag`、`space_type`、`lighting_tag`、`dhash`、`green_foliage_ratio`、`file_path`（全品类共享）。 |
| **部位自适应通用色卡** | 纯图直铺：`色卡/色卡1.png`..`N.png` (`1200×900`)<br>汇总：`规则/色卡矩阵.json` | 去类目化（`cat_l3: "通用基础"`, `is_universal: true`），保留 `seq`、`id`、`asset_uid`、`bucket`、`title`（无类目前缀）、`body_zone`、`base_bucket`、`primary_hex`、`color_family`、`zone_overrides`、`file_path`。 |
| **纯文本素人骨相档案** | `规则/素人骨相卡.json` | 锁定 `prompt_only: true`、`file_path: ""`，`cat_l3: ""` 去类目；保留纯中文东亚素人骨相、自然发型与自然微神态规则。 |
| **动态纯文本机位与光影规则** | `规则/机位规则.json` + `规则/光影规则.json` | `CHEST_HALF` 强制 `50mm f/2.2`（2x 人像光学虚化），`FULL_BODY` / `SEATED_FULL` 采用 `26mm f/4.0` 与头顶 28%~32% 留白；`lighting_tag` 100% 闭合。 |
| **资产总清单** | `规则/资产清单.json` | `schema_version: "7.0.0"`、`naming_scheme: "chinese_hierarchical_v7"`、`pack_type: "root_zh"`，含 `scene_matrix`、`pose_general_pools`、`pose_category_pools` 库存总账。 |

---

## 三、核心子命令速查（v5.2）

0. **`prescreen` + `move-curated`（本机零 GPU 多核断点预筛与精品分级）**：兼容扁平与多级目录，按单图划分 `human_body` / `human_closeup` / `flatlay_still` 三大风格并过滤废片，通过 `move-curated` 拆分进 `运动户外_精品池/{在产类目, 剩余类目}`。
1. **`distill-dynamic`（v6.2.0 增量微批 + 「边生成边回传」流式调度）**：直连精品池与预筛缓存，配合 `scripts/pro6000_server/setup_qwen_image21_pro6000.sh` + `deploy_and_tunnel_pro6000.sh` 一键拉起 PRO 6000 `:6006` 引擎（优先 `Qwen-Image-2.1-Turbo` 5 路 DiT 流 + 原生 `768×1024` + TF32 + `FAST_VISION_LOCAL_LOOPBACK=1` 零拷贝直读 + `LaMa <= 10%` + `yolo_lock/biref_lock` 解耦 + `/vlm_batch` 12~16 微批，向下兼容 `MiniMax-H3-Image`）。推荐使用 `run_curated_2h_batch_pro6000.sh`（默认 `BATCH_SIZE_CATS=1` 每类目为一批，云端每完成一批生成与 `--step analyze` 即发 `READY` 快照并零停顿进入下一批，本机后台 4 路并发增量拉回 + 渲染色卡 + `validate-dynamic`，传输与 GPU 计算完全重叠；支持 `AUTO_ARCHIVE_CLEANED=1` 自动归档与 `AUTO_SHUTDOWN_REMOTE=1` 自动关停）。也可通过 `pull_and_finalize_categories.sh "<类目>"` 随时按字节增量拉回；线稿执行景别适配与 3px 闭合内腔支撑水密检测、背影无十字无耳、坐姿悬空去底座及零离线黑名单套话门禁。
2. **`normalize-wireframes`**：v5.2 新增命令。对存量 `03_system_assets_pack/pose_singles/` 全部线稿并发执行断线提墨、`#181818` 线重统一、双人并排裁切修复（并联动纠正 `slot`/`shot_scale`）与同景别画幅占比归一化。
3. **`prepare-lora` + `export-lora-tar`**：v5.2 升级的轨道 B LoRA 炼丹工厂。直连 `--input-dir` 精品池/预筛缓存，执行 `--accurate` OCR 二次过滤，输出无 EXIF 的 `3:4` JPG、零 `#HEX` 自然中文 `.txt` 解耦打标与开启分桶的 `ai-toolkit`（MiniMax-H3 / Flux）训练包及 `lora_alchemy_pack.tar.gz`。
4. **`audit-pack` / `validate-dynamic` / `reorganize-pack` / `sync-pack` / `upgrade-pack`**：双层体检、契约校验、v7.0 目录迁移重组与 Finder 手动增删拖拽后的秒级索引自愈同步。
5. **`push-to-system` / `export-system-zip`**：支持 `--mode local` 导入贝壳平台或打包 `jd_visual_assets_bundle.zip`。
