# 双布局契约矩阵与云端运行参数规范（v8.0.0）

## 一、双布局自适应目录规范（`v7.3.0` / `v7.2.0` 契约）

- **分层主库（`hierarchical` · 动作 7 池 × 场景 8 池）**：
  - `动作/` 7 池：`人物上半身/上半身N.jpg`、`人物下半身/下半身N.jpg`、`人物全身/全身N.jpg`、`人物坐姿/坐姿N.jpg`、`手部特写/<类目或_通用形态桶>/手部N.jpg`、`静物构图/<类目或_通用形态桶>/静物N.jpg`、`地面构图/<类目或_通用形态桶>/地面N.jpg`；
  - `场景/` 8 池：`{室内,室外}/{人物空间,桌面台面,手持近景,地面落地}/`，前缀分别为 `室景`/`室桌`/`室近`/`室地`/`外景`/`外桌`/`外近`/`外地` + `G-V.jpg`；
- **极简分片（`minimal` · `chinese_minimal_v73`）**：`场景/场景G-V.jpg` 与 `动作/{人物,静物}/`；
- **自适应合并与纯净约束**：`merge-packs`/`sync-pack` 支持 `--layout auto|hierarchical|minimal`（默认 `auto`），保留分层前缀不拍平；`色卡/色卡1.png..N.png`（`1200×900`）；`规则/*.json` 集中收纳 8 份 JSON；图片目录内**严禁 `.json`、`.txt`、残留 EXIF 或 `.backup_*`**；全部 `--max-*` 默认 `0`（不限上限）。

---

## 二、轨道 A：中文视觉资产包 JSON 契约矩阵

| 资产类型 | 目录与索引 | 必填字段与门禁 |
| :--- | :--- | :--- |
| **动作与构图线稿** | 主库 7 池 / 分片 `动作/{人物,静物}/`<br>索引：`规则/动作索引.json` | `id`、`asset_uid`、`pose_pool`、`pose_category`（7 枚举）、`strict_cat_only`、`cat_l3`、`is_shape_archetype`、`shape_archetype`、`product_mode`、`placement`、`body_zone`、`shot_scale`、`style_vibe`、`camera_height_mode`、`contact_physics_cn`、`scale_anchor_cn`、表情 4 维（`gaze_mode`、`expression_vibe`、`expression_cue`、`candid_micro_expr_cn`）、构图 4 维（`thirds_anchor`、`subject_height_ratio`、`headroom_ratio`、`composition_cn`）、道具配饰（`prop_tag`、`prop_generic_desc`、`accessory_tags`、`accessory_desc_cn`）、`file_path`。 |
| **人物与静物实景空镜** | 主库 8 池 / 分片 `场景/场景G-V.jpg`<br>索引：`规则/场景索引.json` | **严格 `>=3` 视角起留（禁 `1/2` 视角，`>=3` 标 `multi_angle`）**；`id`、`group_id`、`scene_group_id`、`carrier_type`（4 枚举）、`sub_surface`（6 类桌面细分）、`scene_usage`、`space_env`、`season_tag`、`space_type`、`lighting_tag`、`style_vibe`、`camera_height_mode`、`floor_y`、`composition_cn`、`dhash`、`green_foliage_ratio`、`file_path`。 |
| **部位自适应通用色卡** | `色卡/色卡1.png..N.png`<br>索引：`规则/色卡矩阵.json` | `cat_l3: "通用基础"`、`is_universal: true`，含 `body_zone`、`primary_hex`、`zone_overrides`（`>=5` 部位）。 |
| **纯文本素人骨相档案** | `规则/素人骨相卡.json` | 强制 `prompt_only: true`、`file_path: ""`、`cat_l3: ""`；含 `face_bone`、`hair`、`expression`、`expression_management`、`prompt_anchor`（禁帽子/墨镜与 `1×4` 设定板）。 |
| **机位与光影规则** | `规则/机位规则.json` + `规则/光影规则.json` | `CHEST_HALF` 用 `50mm f/2.2`，`FULL_BODY`/`SEATED_FULL` 用 `26mm f/4.0`（顶留白 28%~32%）；双键 `composition_rule` + `framing_rule`；全部空镜 `lighting_tag` 闭合。 |
| **类目镜头配方与总清单** | `规则/类目镜头配方.json` + `规则/资产清单.json` | `schema_version`、`naming_scheme`、`pack_type: "root_zh"`；含 `recipes`、58 类目 `l1_category_map`、`l2_l3_overrides`、`tabletop_sub_surfaces`、`shape_archetypes`、`stats`。 |

---

## 三、云端显存自适应、热开关与断点传输参数

- **`<45GB` CUDA（32GB 5090 / 24GB 4090）**：`FLUX.2-klein-4B` + 6 步整帧零接缝（`FLUX2_KLEIN_STEPS=6`、`FAST_VISION_FLUX2_COMPOSITE=0`、`FAST_VISION_LAMA_MAX_RATIO=0.10`）；默认 `FAST_VISION_SCENE_PHASE_SWAP=1` 单流切换（`dit_streams=1`、`scene_dit_streams=1`、`FAST_VISION_VAE_CONCURRENCY=1`、`FAST_VISION_VAE_TILING=1`），`<36GB` 默认 `FAST_VISION_BIREF_DEVICE=cpu`。
- **`>=48GB` CUDA（PRO 6000 / A800）**：`FLUX.2-klein-9B` 多流常驻（2~5 流）。
- **省钱双热开关**：
  - `SKIP_CLOUD_ANALYZE=1`（或 `.skip_cloud_analyze`）：跳过云端 `--step analyze` 生成 `deferred_vlm_manifest`（提速 `+30.8%`），由本机 MLX VLM 接管；
  - `SKIP_CLOUD_POSES=1`（或 `.skip_cloud_poses`）：跳过云端动作生图，全算力跑空镜（显式 `--step poses` 除外）。
- **防死锁与 NVMe 微块回传**：SSH 上传异步写 `stdin` 实时排 `stderr`，`_GLOBAL_TAR_SSH_SEM` 限流防 `>64KB` 阻塞与 `MaxStartups` 丢连接；回传暂存本机 NVMe（`~/.cache/jd-seed-asset-distiller/pull_stage/${ssh_host}`，可用 `PULL_NVME_STAGE_ROOT` 覆盖），结合 `>512B` 跳过与 `100` 图微块（`--no-mac-metadata`）断点续传。
- **轨道 B & 平台推送**：`prepare-lora` / `export-lora-tar` 导出零 `#HEX` 中文打标包；`export-system-zip` / `push-to-system`（`--mode zip|local`）支持 `--replace-all` 原子导入贝壳并刷新 `index_snapshot.json`。
