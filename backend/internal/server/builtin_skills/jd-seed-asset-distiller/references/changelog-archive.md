# 视觉素材提炼版本演进归档（v4.4 ~ v7.1）

本文档归档 `jd-seed-asset-distiller` 从 `v4.4` 至 `v7.1` 的关键架构与规则演进明细，供追溯历史字段兼容策略使用。现行规范请以 [SKILL.md](../SKILL.md) 与 [distillation-guide.md](distillation-guide.md)（`v7.2.0`）为准。

---

## v7.1.0（场景 8 池 × 动作 7 池 × 类目镜头配方）
- **场景 8 池与 `sub_surface` 防串场**：在 `场景/{室内,室外}/` 下新增 `地面落地/`（`carrier_type: "floor_surface"`），与 `人物空间` / `桌面台面` / `手持近景` 构成 8 大共享池；为 `tabletop` 空镜自动归纳 `sub_surface`（`desk_office` / `kitchen_dining` / `vanity_bath` / `tea_living` / `bed_fabric` / `outdoor_table`）。
- **动作 7 池与 `_通用形态桶`**：新增 `动作/地面构图/`（`floor_layout`，`placement: "floor_stand"`）与 `动作/{手部特写,静物构图,地面构图}/_通用形态桶/`（`is_shape_archetype: true`、`shape_archetype`、`strict_cat_only: false`），全 58 个京东一级类目通过 `规则/类目镜头配方.json` 驱动。

## v7.0.0（中文分层根目录架构与 14 段骨骼角度去重）
- 全量视觉资产直接落盘于资产库根目录下的纯中文目录体系（`动作/`、`场景/`、`色卡/`、`规则/`），废弃固定模板与双份镜像 `01_merged_sources/`；
- Apple Vision 预筛引入 `--v70-deep-rescreen`，支持手部骨骼/前景掩码补测与跨类目 14 段骨骼夹角去重（默认 `12.0` 度）。

## v6.2.0 ~ v6.3.0（极简纯图与「边生成边回传」流式调度 + 多卡合并）
- **极简纯图目录**：废除媒体目录内单图 `.json` sidecar 混排，全部 8 份索引与规则收拢至 `规则/`，按微批增量只追加不改既有文件与编号；
- **多卡分片合并与无损瘦身**：新增 `merge-packs`（SHA-256 幂等去重 + 本机 PingFang SC 色卡渲染）与 `compact-pack`（`4:4:4` JPG 瘦身），支持 `run_curated_2h_batch_pro6000.sh` / `run_multigpu_sharded_pro6000.sh` 边生成边回传。

## v6.0.0（5 项线稿门禁修复与 `5_pose_pools_x_3_dim_envs` 契约）
- 升级 `_check_pose_limb_watertightness` 为底边封口 + 大腿/小腿双段逐行扫描；背影强制无十字无耳；禁胸腹/内裤接缝线与坐姿底座；统一 `pose_pool`（`WEAR_FULL | WEAR_UPPER | WEAR_FOOT | STILL_PAIR | STILL_ITEM`）与空镜三维度（`scene_usage`, `space_env`, `season_tag`）。

## v5.1.0 ~ v5.6.0（两阶段并发加速、纯文本骨相、双流保墨与双层体检）
- **先出图后分析（`--step gen` -> `--step analyze`）**：消除生图期 VLM 锁争抢，支持 `Qwen-Image-2.1-Turbo`（PRO 6000 5 路 DiT 流 + LaMa 预擦除 + YOLO/VLM 门禁）并兼容 `MiniMax-H3-Image`；
- **废除 `1×4` 白底设定板与 `CAM-*.png` 占位图**：人设全面转向纯文本东亚素人骨相档案（`prompt_only: true`, `file_path: ""`）；新增 `pose_family`/`gaze_mode`/`expression_vibe`/`prop_tag` 四维语义、空镜 64 位 `dhash`/`green_foliage_ratio`、双阈值滞后保墨及 `audit-pack` / `upgrade-pack` / `normalize-wireframes` / `restore-poses-jpg`。

## v4.4 ~ v4.8（性别解耦、3D 俯仰透视与本机零 GPU 预筛）
- 性别与体态解耦防男款穿女体；基于眼耳/leg-torso 比例推导 `camera_pitch` 与 `50mm f/2.2` 半身镜头规格；引入 `prescreen` 本机 Apple Vision 多核断点预筛与三风格分流。
