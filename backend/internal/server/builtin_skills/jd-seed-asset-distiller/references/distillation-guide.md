# 实拍数据清洗、全量动态资产提炼与 LoRA 炼丹规范（v7.3.0）

## 一、核心原则：零搬移只读、极简目录与全量真实感驱动

1. **原图目录默认只读预筛 + 回传后双「清洗完」清晰隔离**：离线预筛与扫描绝不破坏原目录；云端每跑完并安全拉回一微批（默认 40 帖 ≈ 1~2 分钟回传 + 每 20 秒热同步防欠费），成品落盘至 `/Volumes/H/清洗完_成品资产库`（附 `已清洗进度清单.json`），对应已洗原图子文件夹自动归档至 `/Volumes/H/运动户外_优质/清洗完_原图/` 方便一眼区分，下次扫描自动跳过 `清洗完_原图/`。
2. **极简四件套资产包结构（`v7.3.0` · `chinese_minimal_v73`）**：
   - `场景/`：`场景1-1.jpg .. 场景2-1.jpg` 直铺（1 张起留、绝不漏提，`>=4` 张标 `multi_angle`，`1~3` 张标 `single`）；
   - `动作/`：`人物/人物1.jpg ...` 与 `静物/静物1.jpg ...`（默认纯白净底 `#181818` 线稿，可选 `--dashed-thirds` 叠加浅灰虚线三分线）；
   - `色卡/`：纯图直铺 `色卡1.png`..`N.png` (`1200×900`)；
   - `规则/`：集中收纳全部 8 份 JSON（含 `类目镜头配方.json`、`动作索引.json`、`场景索引.json` 等，写入 `style_vibe`、`camera_height_mode`、`contact_physics_cn`、`scale_anchor_cn`、`candid_micro_expr_cn` 5 大真实感基因）。图片目录内**严禁出现 `.json`、`.txt`、残留 EXIF 或 `.backup_*`**。
3. **有多少合格素材就洗出多少资产**：全部 `--max-*` 参数默认为 `0`（不限上限）。

---

## 二、轨道 A：中文极简视觉资产包契约矩阵（v7.3.0）

| 资产类型 | 中文目录与文件结构 | 核心字段与门禁要求 |
| :--- | :--- | :--- |
| **动作与构图线稿** | `动作/人物/人物1.jpg ...`<br>`动作/静物/静物1.jpg ...`<br>索引：`规则/动作索引.json` | 含 `id`、`asset_uid`、`pose_pool`、`pose_category`（7 枚举）、`strict_cat_only`、`cat_l3`、`is_shape_archetype`、`shape_archetype`、`product_mode`、`placement`、`body_zone`、`shot_scale`、`style_vibe`、`camera_height_mode`、`contact_physics_cn`、`scale_anchor_cn`、**表情 4 维**（`gaze_mode`、`expression_vibe`、`expression_cue`、`candid_micro_expr_cn`）、**构图 4 维**（`thirds_anchor`、`subject_height_ratio`、`headroom_ratio`、`composition_cn`）、**配饰与生活道具**（`prop_tag`、`prop_generic_desc`、`accessory_tags`、`accessory_desc_cn`：覆盖帽子/口罩/墨镜/眼镜/4 类包袋/咖啡水壶运动件，多选组合）、`file_path`。 |
| **人物与静物实景空镜** | `场景/场景1-1.jpg, 场景1-2.jpg ...`<br>索引：`规则/场景索引.json` | 1 张起留（`>=4` 张标 `multi_angle`、`1~3` 张标 `single`）；含 `id`、`group_id`、`scene_group_id`、`carrier_type`（4 枚举）、`sub_surface`（6 类桌面细分）、`scene_usage`、`space_env`、`season_tag`、`space_type`、`lighting_tag`、`style_vibe`、`camera_height_mode`、`floor_y`、`composition_cn`、`dhash`、`green_foliage_ratio`、`file_path`。 |
| **部位自适应通用色卡** | `色卡/色卡1.png`..`N.png` (`1200×900`)<br>索引：`规则/色卡矩阵.json` | `cat_l3: "通用基础"`, `is_universal: true`，靠 `body_zone` + `primary_hex` 通用匹配，含 `zone_overrides`（>= 5 个部位）。 |
| **纯文本素人骨相档案** | `规则/素人骨相卡.json` | 强制 `prompt_only: true`、`file_path: ""`、`cat_l3: ""`；含 `face_bone`、`hair`、`expression`、`expression_management`、`prompt_anchor`（禁帽子/墨镜与 `1×4` 设定板）。 |
| **纯文本机位与光影规则** | `规则/机位规则.json` + `规则/光影规则.json` | `CHEST_HALF` 使用 `50mm f/2.2`，`FULL_BODY`/`SEATED_FULL` 使用 `26mm f/4.0` 与头顶 28%~32% 留白；机位规则双键输出 `composition_rule` 与 `framing_rule`；全部空镜 `lighting_tag` 100% 闭合。 |
| **类目镜头配方与总清单** | `规则/类目镜头配方.json` + `规则/资产清单.json` | `schema_version: "7.3.0"`、`naming_scheme: "chinese_minimal_v73"`、`pack_type: "root_zh"`；包含 `recipes`、58 类目 `l1_category_map`、`l2_l3_overrides`、`tabletop_sub_surfaces`、`shape_archetypes` 与 `stats` 统计。 |

---

## 三、核心子命令与全流程保障（v7.3.0）

0. **`prescreen`（Stage 0 · 原目录只读）**：Apple Vision 探针按 `vision_probe.swift` 内容哈希按需编译缓存至 `~/.cache/jd-seed-asset-distiller/`；自动识别 `_json/*_parsed.json`，把去重与精选队列写到输出资产库 `.distill_cache/`。
1. **`distill-dynamic`（Stage 1）**：支持 `--step gen` -> `--step analyze` 两阶段解耦加速与 `--repair-broken` 原地重绘修复；配合 `scripts/pro6000_server/run_curated_2h_batch_pro6000.sh` 或 `scripts/colab_runner/run_colab_streaming_batch.py` 自动携带 `scripts/distiller_core/` 上云微批提炼并边生成边回传。
2. **`sync-pack` / `reorganize-pack` / `merge-packs` / `compact-pack`（Stage 2）**：
   - `sync-pack` 默认 **不误删未索引新图**（仅当显式传入 `--purge-unindexed` 时才删），在 Finder 跨目录拖拽改分类时自动按同名/同干名无损找回文件并重算 `pose_category` / `carrier_type` / `sub_surface` / `strict_cat_only`，新拖入的图片自动剥离 EXIF、计算几何与 `dhash` 并纳入对应索引；
   - `merge-packs` 在多显卡分片合并时完整保留 `pose_category`、`_通用形态桶`、`floor_surface` 与 `sub_surface` 字段。
3. **`audit-pack` + `validate-dynamic` + `--self-test`（Stage 3）**：执行像素纯度 + VLM 双层复检，并在 `validate-dynamic` 中闭合校验 `carrier_type` 4 枚举、`sub_surface` 6 枚举、`pose_category` 7 枚举及 `规则/类目镜头配方.json`。
4. **`prepare-lora` + `export-lora-tar`（Stage 4）**：轨道 B 独立导出无 EXIF `3:4` 训练集与打标配置。
5. **`export-system-zip` + `push-to-system`（Stage 5）**：`--mode zip` 与 `--mode local` 均支持 `--replace-all` 原子清空覆写导入贝壳平台，并完整写入系统数据库与 `index_snapshot.json`（供 `jd-graphic-prompt-orchestrator` 与 `jd-video-prompt-orchestrator` 实时消费）。
