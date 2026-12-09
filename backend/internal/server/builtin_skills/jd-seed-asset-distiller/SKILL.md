---
name: 视觉素材提炼
description: 京东种草实拍数据清洗、全量素材动态提炼与 LoRA 炼丹包构建工具（v8.0.0）。重构为标准「7 步敏捷清洗流水线」：Step 1 本机盘点 + 源头同质 >=3 视角预拆组 + 试洗/微批切波（plan-batches）、Step 2 云端 30 秒起飞体检与自动热同步（cloud-preflight）、Step 3 云端纯 GPU 极速生图（--step gen --defer-vlm 零 VLM 打标）、Step 4 四合一安全拉回与清云归档（cloud-pull-close）、Step 5~7 分片前置质检与本地离线 MLX VLM 精标 + 无损合库与推贝壳平台（local-finish）。严禁 1/2 视角残组，支持 <45GB 4B 6 步零接缝与 >=48GB 9B 自适应、双布局无损合并（动作 7 池 × 场景 8 池主库 & v7.3 极简分片）。
when_to_use: 当需要从电商/种草实拍图库执行零搬移只读预筛、新类目 15 分钟试洗与正式微批规划（plan-batches）、云端起飞前体检与热同步（cloud-preflight）、云端纯 GPU 提炼动作线稿与 3/4 视角实景空镜、安全拉回收口（cloud-pull-close）、本机 M4 免费质检/离线 Qwen3-VL-4B 打标与合库推贝壳（local-finish）或构建 LoRA 炼丹包时自动激活
builtin_tools: [run_skill_script]
python_packages: [pillow, numpy]
system_bins: [python3, swiftc]
version: 8.0.0
---

# 视觉素材提炼技能（v8.0.0）

标准 7 步流水线：**本地 `¥0` 切波 → 云端纯 GPU 生图（`<=350 MB/波`）→ 直连秒拉清云停费 → 分片前置本机 M4 `¥0` 质检与 MLX VLM → 无损合库入贝壳**（数据契约 `v7.3.0` / `v7.2.0` 向后兼容）。详见 [试洗与微批节奏 SOP](references/washing-cadence-sop.md) ｜ [契约矩阵与底层参数](references/distillation-guide.md)。

## 一、核心规则

1. **源头同质 `>=3` 视角（`min_scene_views=3`）**：预筛、`plan-batches`、`distill-dynamic`、`audit-scenes-local`、`merge-packs` 均按 `(室内/室外, 白昼/夜晚)` 同质 `>=3` 张拦截，直接在本机淘汰 `2+2` 混拍伪多图帖。
2. **穿搭动作自动跳过（`skip_poses=auto`）**：主库 [种草图文资产库](file:///Volumes/H/种草图文资产库) 穿戴动作 `>=2,000` 张时，纯穿戴类目默认跳过云端动作生图，全算力专攻场景空镜；仅手持 3C、桌面静物、落地大件或特殊新姿态（滑雪/游泳等）提取动作。
3. **微批切波与目录跳过**：试洗 `30` 帖，正式每波 `120~250` 帖（`<=350 MB`，直连拉回 `<60s`）；扫描自动跳过 `清洗完_原图/`、`已完成/`、`已经完成/`、`已跑完/`、`*_已完成`、`*_已清洗`。
4. **先分片 M4 质检，再 MLX VLM 仅扫存活图**：先在拉回分片上跑 5A 视觉治理并裁剪 `deferred_vlm_manifest.json`，再由本机 `:18777` `Qwen3-VL-4B-Instruct-4bit` 仅对存活精品图跑 5B 细标，随后无损合库。

---

## 二、标准 7 步清洗流水线

```bash
PY="python3 -B"
TOOL="$HOME/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py"
```

1. **Step 1 · `plan-batches`（本机备料切波）**：盘点主库并决策 `skip_poses`，按同质 `>=3` 视角预拆输出 `batch_plan_v8.json` 与 `waves/wave_NNN_uids.json`（试洗 `--mode pilot --pilot-posts 30`；正式 `--mode prod --batch-posts 180`）。
2. **Step 2 · `cloud-preflight`（30 秒起飞体检与热同步）**：探测 SSH 与下行带宽（`<2 MB/s` 阻塞提示切换直连）、`ps -eo` 残流检查、GPU 显存档位（`<45GB` `4B 6步` 单流 / `>=48GB` `9B` 多流）与 `models/` 完好度，并自动 `rsync` 同步最新脚本 + 远端 `py_compile`。
3. **Step 3 · `distill-dynamic --step gen --defer-vlm`（云端纯 GPU 生图）**：设 `SKIP_CLOUD_ANALYZE=1 MIN_SCENE_GROUP_VIEWS=3`，配合 `DISTILL_BATCH_POST_UIDS_FILE` 与 `run_curated_2h_batch_pro6000.sh` 仅处理本波次。
4. **Step 4 · `cloud-pull-close`（拉回 + 校验 + 清云 + 归档停费）**：断点 `rsync` 拉回 → 核验 `本机 >= 云端` + JSON 完整 + 清理漏网 `<3` 视角 → 清空远端批次目录（严保 `models/` 与 `fast_distill/`） → 已洗原帖移入 `清洗完_原图/` → 暂停看板（支持 `--shutdown-remote`）。
5. **Step 5~7 · `local-finish`（分片前置质检 + 本地 MLX VLM + 合库推贝壳）**：
   - **5A**：在分片上（`skip_pack_validation=True`）依次执行 `refine-poses-local`（自适应极简分片）→ `dedup-poses-local` → `audit-scenes-local` → `prune-small-scene-groups`，同步裁剪 `deferred_vlm_manifest.json`；
   - **5B**：自动拉起或复用本机 `127.0.0.1:18777` `Qwen3-VL-4B-4bit` 对存活图跑 `--step analyze` 后释放内存；
   - **6 & 7**：`merge-packs` 幂等合入 动作 7 池 × 场景 8 池主库 → `validate-dynamic PASS`（加 `--cleanup-shard` 删分片、`--push-beike` 推送贝壳）。

---

## 三、标准调用模板

### 模板 1：新类目 15 分钟单卡试洗（`30` 帖）
```bash
$PY "$TOOL" plan-batches --input-dir "/Volumes/H/新类目原图" --work-dir "/Volumes/H/新类目_试洗工作区" \
  --library-dir "/Volumes/H/种草图文资产库" --categories "新三级类目" --mode pilot --pilot-posts 30

$PY "$TOOL" cloud-preflight --host autodl-h3

DISTILL_BATCH_POST_UIDS_FILE="/Volumes/H/新类目_试洗工作区/waves/wave_001_uids.json" \
  SKIP_CLOUD_ANALYZE=1 MIN_SCENE_GROUP_VIEWS=3 $PY "$TOOL" distill-dynamic \
  --input-dir "/root/autodl-tmp/pilot_in" --out-dir "/root/autodl-tmp/curated_batch/out" \
  --scan-preset dedup_poses --step gen --defer-vlm --min-scene-views 3 --concurrency 8

$PY "$TOOL" cloud-pull-close --host autodl-h3 --shard-dir "/Volumes/H/新类目_试洗工作区/shard_pilot" \
  --raw-root "/Volumes/H/新类目原图" --shutdown-remote

$PY "$TOOL" local-finish --shard-dir "/Volumes/H/新类目_试洗工作区/shard_pilot" \
  --input-dir "/Volumes/H/新类目原图" --target-dir ""
```

### 模板 2：正式制作微批 1 小时闭环（`180` 帖/波）
```bash
$PY "$TOOL" plan-batches --input-dir "/Volumes/H/运动户外_优质" --work-dir "/Volumes/H/分片工作区" \
  --library-dir "/Volumes/H/种草图文资产库" --categories "卫衣/套头衫" --mode prod --batch-posts 180

$PY "$TOOL" cloud-preflight --host autodl-bjb2

# 跑完 wave_001 纯生图后收口并合库推贝壳：
$PY "$TOOL" cloud-pull-close --host autodl-bjb2 --shard-dir "/Volumes/H/分片工作区/shard_wave_001" \
  --raw-root "/Volumes/H/运动户外_优质" --shutdown-remote
$PY "$TOOL" local-finish --shard-dir "/Volumes/H/分片工作区/shard_wave_001" \
  --input-dir "/Volumes/H/运动户外_优质" --target-dir "/Volumes/H/种草图文资产库" --cleanup-shard --push-beike
```

---

## 四、模块与单步调试命令速查

- **核心模块**：`scripts/distiller_tool.py`、`scripts/corpus_prescreener.py` + `vision_probe.swift`、`scripts/local_mac_vlm_server.py`、`scripts/distiller_core/pipeline_v8.py`、`local_mac_refiner.py`、`scene_distiller.py`、`pose_distiller.py`、`rules_and_cards.py`、`pack_ops.py`、`lora_builder.py`、`corpus_scanner.py`、`schema_and_recipes.py`、`vision_and_cache.py`、`scripts/pro6000_server/`（`deploy_and_tunnel_pro6000.sh` / `run_curated_2h_batch_pro6000.sh` / `fast_vision_server.py` / `start_fast_vision_6006.sh`）。

| 分类 | 单步 / 维护子命令 | 用途 |
| :--- | :--- | :--- |
| **校验回归** | `--self-test` / `validate-dynamic` / `audit-pack` | 离线冒烟测试、强契约与双层校验 |
| **底层预筛/推流** | `prescreen` / `distill-dynamic` / `move-curated` / `calibrate-and-clean` | 底层多核预筛（`--min-env-views 3`）与推流 |
| **M4 单步治理** | `refine-poses-local` / `dedup-poses-local` / `audit-scenes-local` / `prune-small-scene-groups` | 分步精修、去重、审景与剔除 `<3` 视角 |
| **库维护与交付** | `merge-packs` / `sync-pack` / `reorganize-pack` / `compact-pack` / `export-system-zip` / `push-to-system` | 合并、同步（`--layout auto`）、4:4:4 瘦身与推贝壳 |
| **LoRA 轨道 B** | `prepare-lora` / `export-lora-tar` | 导出无 `#HEX` 中文打标独立训练集 |
| **存量修复** | `normalize-wireframes` / `restore-poses-jpg` / `reorganize-env-groups` / `upgrade-pack` / `merge-tiers` / `move-system-cats` | 早期存量库线稿、EXIF 与老契约迁移 |
