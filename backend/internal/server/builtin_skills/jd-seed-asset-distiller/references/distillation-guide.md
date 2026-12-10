# 双布局契约矩阵与云端运行参数规范（v8.0.0）

## 一、双布局目录规范（`v7.3.0` / `v7.2.0` 契约）

- **分层主库（`hierarchical` · 动作 7 池 × 场景 8 池）**：
  - `动作/` 7 池：`人物上半身/上半身N.jpg`、`人物下半身/下半身N.jpg`、`人物全身/全身N.jpg`、`人物坐姿/坐姿N.jpg`、`手部特写/<类目或_通用形态桶>/手部N.jpg`、`静物平铺/<类目或_通用形态桶>/静物N.jpg`、`地面构图/<类目或_通用形态桶>/地面N.jpg`（另兼容 `细节展示/` 共享池）；
  - `场景/` 8 池：`{人物空间,桌面台面,手持近景,地面落地}/{室内,室外}/`，前缀依次为 `室景`/`外景`/`室桌`/`外桌`/`室近`/`外近`/`室地`/`外地` + `G-V.jpg`；
- **极简分片（`minimal` · `chinese_minimal_v73`）**：`场景/场景G-V.jpg` 与 `动作/{人物,静物}/`；
- **合并、同步与纯净约束**：
  - `sync-pack` 支持 `--layout auto|hierarchical|minimal`（默认 `auto`）；`merge-packs` 自动识别并保留目标库布局前缀不拍平；
  - `色卡/色卡1.png..N.png`（`1200×900`）；`规则/*.json` 集中收纳 8 份索引与规则 JSON；图片目录内**严禁 `.json`、`.txt`、残留 EXIF 或 `.backup_*`**；
  - `distill-dynamic` 下 `--max-*` 默认 `0`（全量不设上限）；`prescreen` 与 `prepare-lora` 保留各自单类目采样默认上限（详见 `--help`）。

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

## 三、云端显存自适应、安全边界与传输参数

- **`<48GB` CUDA（32GB 5090 / 24GB 4090）**：默认统一复用已常驻的 `Qwen-Image-2.1-Turbo` 跑空镜与线稿（免 phase-swap 与多卡宿主机内存压力，`FAST_VISION_SCENE_BACKEND=qwen`；极限提速可显式传 `flux2_klein_4b`）；默认 `FAST_VISION_FAST_MASK=0`（YOLO+BiRefNet 连通域补边）、`FAST_VISION_LAMA_MAX_RATIO=0.035`、`FAST_VISION_ENV_FULL_RES=1056x1408` 4:4:4 `q=94` + 掩码外拉普拉斯高频回贴；线稿默认 `1024×1344`、`QWEN_IMAGE_POSE_STEPS=6`（重试 `8` 步）、`FAST_VISION_POSE_EAGER_BIREF=1`、去飞墨后处理与上身+下肢全水密检测；`<36GB` 默认 `FAST_VISION_BIREF_DEVICE=cpu`、`dit_streams=1`、`FAST_VISION_VAE_TILING=1`。
- **`>=48GB` CUDA（PRO 6000 / A800）**：默认 `FLUX.2-klein-9B` 多流常驻（2~5 流）。
- **服务安全与热重启**：`start_fast_vision_6006.sh` 默认仅绑定 `VISION_BIND_HOST=127.0.0.1`（经 SSH 隧道转发），支持 `VISION_API_TOKEN` Bearer 鉴权与 `ALLOWED_LOCAL_IMAGE_DIRS` 路径白名单；脚本哈希变更（`fast_vision_server.sha`）自动触发无感重启。
- **省钱双热开关**：
  - `SKIP_CLOUD_ANALYZE=1`（或 `.skip_cloud_analyze`）：跳过云端 `--step analyze` 生成 `deferred_vlm_manifest`，由本机 MLX VLM 接管；
  - `SKIP_CLOUD_POSES=1`（或 `.skip_cloud_poses`）：跳过云端动作生图，全算力跑空镜（显式 `--step poses` 除外）。
- **防死锁与 NVMe 微块回传**：SSH 上传异步写 `stdin` 实时排 `stderr`，`_GLOBAL_TAR_SSH_SEM` 限流；回传暂存本机 NVMe（`~/.cache/jd-seed-asset-distiller/pull_stage/${ssh_host}`，可用 `PULL_NVME_STAGE_ROOT` 覆盖），支持 `>512B` 跳过与 `100` 图微块断点续传。
- **轨道 B & 平台推送**：`prepare-lora` / `export-lora-tar` 导出零 `#HEX` 中文打标包；`export-system-zip` / `push-to-system`（`--mode zip|local`）支持 `--replace-all` 原子导入贝壳并刷新 `index_snapshot.json`。
