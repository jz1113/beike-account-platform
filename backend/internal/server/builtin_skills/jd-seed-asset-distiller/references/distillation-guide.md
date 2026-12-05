# 实拍数据清洗、全量动态资产提炼与 LoRA 炼丹规范（v5.2）

## 一、核心原则：零溯源痕迹、统一画风与全量动态驱动

1. **原图目录绝对只读**：所有清洗与提炼产物必须落盘到独立资产库（如 `/Volumes/H/运动户外_动态资产库`），绝不直接覆写原片内容。
2. **目录物理分治（v5.2 标准三库体系）**：
   - 底层母库 `/Volumes/H/运动户外`（后备原图）；
   - 精品分级池 `/Volumes/H/运动户外_精品池/{在产类目, 剩余类目}`；
   - 成品资产库 `/Volumes/H/运动户外_动态资产库`，内含：
     - `01_full_corpus_db/`：全量采集样本索引、类目归因与统计数据库；
     - `01_merged_sources/`：**v5.0 起默认不再生成**（仅当显式设置 `DISTILL_MIRROR_RAW_SOURCES=1` 时创建），避免资产库内残留原图；
     - `lora_alchemy_pack/`（轨道 B）：独立 LoRA 炼丹包（直连精品池与预筛缓存，无 EXIF `3:4` JPG + 零 `#HEX` 自然中文 `.txt` 打标 + 开启分桶与 Cosine 调度的 `ai-toolkit` YAML + 显存防冲突 `run_train.sh`）；
     - `03_system_assets_pack/`（兼 `system_assets_pack -> 03_system_assets_pack` 软链）：进系统标准视觉资产包（`schema_version: "5.0"`），**全部 PNG 均已剥离 EXIF/XMP/tEXt 块，严禁出现 `.txt` 旁路文件、`.backup_*`、嵌套 `.zip`、原图出处/路径字段（包括 `file_path`）或本机绝对路径**。
3. **有多少合格素材就洗出多少资产**：五大视觉资产全部废除固定数量写死（`--max-poses` / `--max-scene-posts` / `--max-personas` / `--max-color-clusters` 默认 `0` 表示不设上限）。

---

## 二、轨道 A：`03_system_assets_pack/` v5.0 极简零溯源契约明细

> **同目录同名映射、零溯源与统一画风铁律**：
> - **唯一线稿画风（v5.2）**：全库男女款、局部特写与平铺/静物框线 100% 统一为 **「`#FFFFFF` 纯白底 + `#181818` 均匀细黑线（约 `3px`）BJD 球形关节工业素体 / CAD 框线」**（废除 `croquis` 时装速写、肌肉解剖线与浅灰虚线），并自动执行局部提墨防断线、双人并排截断检测/修复与同景别画幅占比归一；
> - `pose_singles/` 与 `env_sheets/` 的 `.json` 与 `.png` 同目录同名存放（`冲锋衣裤_0001.png` <-> `冲锋衣裤_0001.json`），彻底移除 JSON 内的 `file_path`、`seq`、`asset_uid`、`scene_group_id`、`photographer_v2*`；全局编号统一为极简 `"id": "pose-001"` 与 `"id": "env-001-01"` / `"group_id": "env-001"`。

| 资产类型 | 目录与正序产物命名 | v5.1 / v5.2 核心字段与门禁规范（零出处、四态 `placement`、标准 `space_type`） |
| :--- | :--- | :--- |
| **动态动作与平铺/静物构图线稿库 (`pose_singles`)** | `pose_singles/<cat_fs>/<cat_fs>_<SEQ:04d>.png` (`3:4`) + 同名 `.json` + `pose_index.json` | 含 `id` (`"pose-001"`..)、`title`、`cat_l3`、`product_mode`、`placement`（`"wear_stand" \| "wear_seat" \| "wear_detail" \| "flatlay"`）、`body_zone`、`slot`、`shot_scale`、`gender`、`age_group`、`has_back_pose`、`camera_pitch`、`scene_tags`、`action_prompt_cn`（穿戴含 `expression_cue` / `micro_action_cue` 及 4 维语义字段 `pose_family` / `gaze_mode` / `expression_vibe` / `prop_tag`）。严禁 `file_path`、`unisex` 与 `实拍` 字样。 |
| **上身与平铺空镜库 (`env_sheets`)** | `env_sheets/<cat_fs>/<cat_fs>_<POST:04d>/<cat_fs>_<POST:04d>_<VIEW:02d>.png`（上身）<br>`env_sheets/<cat_fs>/<cat_fs>_平铺_<POST:04d>/...`（平铺底板） | 含 `id` (`"env-001-01"`..)、`group_id` (`"env-001"`..)、`view_index`、`total_views`、`title`（无 `· 视角 xx/yy`）、`cat_l3`、`product_mode`、`env_variant`（`"multi_angle"` `>=4` 视角 / 平铺 `"single"` 允许 `<4`）、`is_indoor`、`space_type`（`indoor_home` / `indoor_venue` / `indoor_commercial` / `outdoor_nature` / `outdoor_waterfront` / `outdoor_street` / `park_trail` / `outdoor_camp` / `outdoor_track_court`）、`placement`、`has_seating`、`lighting_tag`、`camera_pitch`、`dhash`、`green_foliage_ratio`、`suitable_zones`（仅 `flatlay` 含 `"object"`）、`scene_tags`、`palettes`、`env_prompt_cn`。 |
| **动态部位自适应色卡 (`color_harmony`)** | `通用基础色桶/<CID>.png` & `<cat_fs>/<cat_fs>_色卡_<SEQ:03d>.png` (`1200×900`) + `color_harmony_matrix.json` | 保留 `seq`、`asset_uid`、`bucket`（纯英文 `dyn_<hue>_<zone>_<NNN>`）、`title`、`label`、`cat_l3`、4 组配色 HEX/描述、`zone_overrides`、`file_path`。 |
| **纯文本素人骨相档案 (`cards/persona_cards.json`)** | `cards/persona_cards.json` | v5.1 彻底废除 `16:9` 白底 `1×4` 棚拍设定板，严格锁定 `prompt_only: true`、`file_path: ""`（允许 `multiview_prompt_cn` 为空，或仅保留 Stage A 纯文字骨相锚点）。`_strip_persona_wearable_noise` 自动清除帽子/墨镜、商业假笑与固化歪头姿态污染词，日常抓拍保留松弛自然微神态。 |
| **动态纯文本机位与光影规则 (`cards/camera_rules.json` & `lighting_rules.json`)** | `cards/camera_rules.json` + `cards/lighting_rules.json` | `CHEST_HALF` 强制 `50mm f/2.2`（2x 人像光学虚化），`FULL_BODY` / `SEATED_FULL` 采用 `26mm f/4.0` 与头顶 28%~32% 留白；`lighting_tag` 100% 闭合，无 HDR 假光与 `"周边草木地面"` 硬编码。 |
| **总清单 (`asset_pack_manifest.json`)** | `asset_pack_manifest.json` | `schema_version: "5.0"`、`dynamic_corpus_driven: true`、`naming_scheme: "category_and_sequence"`，记录各类动态产物统计数量（含 `pose_placements` / `env_placements`）与文件路径。 |

---

## 三、核心子命令速查（v5.2）

0. **`prescreen` + `move-curated`（本机零 GPU 多核断点预筛与精品分级）**：兼容扁平与多级目录，按单图划分 `human_body` / `human_closeup` / `flatlay_still` 三大风格并过滤废片，通过 `move-curated` 拆分进 `运动户外_精品池/{在产类目, 剩余类目}`。
1. **`distill-dynamic`**：v5.2 主力引擎。直连精品池与预筛缓存，统一生成 `#181818` 单一画风 BJD 素体线稿与 `flatlay` 框线、实景与平铺空镜，配合 `scripts/pro6000_server/deploy_and_tunnel_pro6000.sh` 一键拉起 PRO 6000 `:6006` 引擎。
2. **`normalize-wireframes`**：v5.2 新增命令。对存量 `03_system_assets_pack/pose_singles/` 全部线稿并发执行断线提墨、`#181818` 线重统一、双人并排裁切修复（并联动纠正 `slot`/`shot_scale`）与同景别画幅占比归一化。
3. **`prepare-lora` + `export-lora-tar`**：v5.2 升级的轨道 B LoRA 炼丹工厂。直连 `--input-dir` 精品池/预筛缓存，执行 `--accurate` OCR 二次过滤，输出无 EXIF 的 `3:4` JPG、零 `#HEX` 自然中文 `.txt` 解耦打标与开启分桶的 `ai-toolkit`（MiniMax-H3 / Flux）训练包及 `lora_alchemy_pack.tar.gz`。
4. **`audit-pack` / `validate-dynamic` / `upgrade-pack`**：双层体检、契约校验与历史资产包一键迁移。
5. **`push-to-system` / `export-system-zip`**：支持 `--mode local` 导入贝壳平台或打包 `jd_visual_assets_bundle.zip`。
