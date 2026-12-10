---
name: 视觉素材提炼
description: 京东种草实拍数据清洗、全量视觉资产提炼与 LoRA 炼丹包构建工具（v8.0.0）：本地零费用只读初筛分桶与同质 >=3 视角切波（plan-batches）→ 云端 30 秒体检与热同步（cloud-preflight）→ 云端纯 GPU 极速生图（<48GB 默认 Qwen-Image-2.1-Turbo 6步高画质 / >=48GB FLUX.2-klein-9B 多流）→ 安全拉回清云归档（cloud-pull-close）→ 本机 M4 分片前置质检与离线 MLX VLM 精标合库推贝壳（local-finish）。
when_to_use: 当需要从电商/种草实拍图库执行零搬移只读初筛与动作/场景分文件夹梳理（prescreen --split-folders）、新类目试洗与正式微批切波（plan-batches）、云端体检与热同步（cloud-preflight）、云端纯 GPU 提炼动作线稿与 3/4 视角实景空镜、安全拉回收口（cloud-pull-close）、本机 M4 质检/离线 MLX VLM 精标并无损合库推贝壳（local-finish）或构建 LoRA 炼丹包时自动激活
builtin_tools: [run_skill_script]
python_packages: [pillow, numpy]
system_bins: [python3, swiftc]
version: 8.0.0
---

# 视觉素材提炼技能（v8.0.0）

采用「本地 `¥0` 备料切波 → 云端纯 GPU 生图 → 直连拉回清云停费 → 本机 M4 分片质检 + 离线 MLX VLM 仅扫存活图 → 无损合库入贝壳」的 7 步流水线（数据契约兼容 `v7.3.0` / `v7.2.0`）。配额放行门槛见 [试洗与微批节奏 SOP](references/washing-cadence-sop.md)，目录/JSON 契约与云端环境变量见 [契约矩阵与底层参数](references/distillation-guide.md)。

## 一、核心规则

1. **第一步初筛默认分文件夹（`--split-folders`）**：当用户要求做「第一步筛选 / 初筛」时，无需反问，默认以**只读原目录不删图 + 动作 14 段骨骼 `>=12°` & 左右镜像去重 + 场景全量保留（`--scene-mode full --min-env-views 3`）**输出至 `--out-dir`（默认 `<输入目录>_初筛/`），通过零空间克隆生成 `动作/{鞋子展示,服饰穿搭,手部与静物,其他动作}/0001.ext` 与 `场景/0001/..` 序号多视角文件夹。
2. **源头同质 `>=3` 视角（`min_scene_views=3`）**：全链路（预筛、`plan-batches`、`distill-dynamic`、`audit-scenes-local`、`merge-packs`）按 `(室内/室外, 白昼/夜晚)` 同质 `>=3` 张放行，直接在本地拦截 `1/2` 视角残组与 `2+2` 混拍伪多图帖。
3. **穿搭动作自动跳过（`skip_poses=auto`）**：主库 [种草图文资产库](file:///Volumes/H/种草图文资产库) 穿戴动作 `>=2,000` 张时，纯穿戴类目默认跳过云端动作生图，全算力跑空镜；仅手持 3C、桌面静物、落地大件或新运动姿态（滑雪/游泳等）提取动作。
4. **目录自动跳过与安全默认**：扫描自动跳过 `清洗完_原图/`、`已完成/`、`已经完成/`、`已跑完/`、`*_已完成`、`*_已清洗`；云端服务默认绑定 `127.0.0.1`（经 SSH 隧道访问），高画质档位 `<48GB` CUDA 默认 `Qwen-Image-2.1-Turbo` 6 步、`>=48GB` 默认 `FLUX.2-klein-9B` 多流。
5. **先分片 M4 质检，再 MLX VLM 仅扫存活图**：拉回分片后先执行 5A 全量本机质检并裁剪 `deferred_vlm_manifest.json`，再由 `:18777` `Qwen3-VL-4B-Instruct-4bit` 仅精标存活图，随后 `merge-packs` 无损合入主库。

---

## 二、7 步标准流水线与命令模板

```bash
PY="python3 -B"
TOOL="$HOME/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py"
```

### 模板 0：第一步初筛（动作去重 + 场景全要 + 零空间分文件夹）
```bash
$PY "$TOOL" prescreen --input-dir "/Volumes/H/待筛目录" --out-dir "/Volumes/H/待筛目录_初筛" \
  --v70-deep-rescreen --scene-mode full --min-env-views 3 --pose-dedup-angle 12.0 \
  --io-workers 12 --vision-workers 6 --split-folders
```

### 模板 1：新类目 15 分钟单卡试洗（`30` 帖）
```bash
# Step 1：本地盘点 + 切波（产出 waves/wave_001_uids.json）
$PY "$TOOL" plan-batches --input-dir "/Volumes/H/新类目原图" --work-dir "/Volumes/H/新类目_试洗工作区" \
  --library-dir "/Volumes/H/种草图文资产库" --categories "新三级类目" --mode pilot --pilot-posts 30

# Step 2：30 秒起飞体检与自动热同步脚本至云端
$PY "$TOOL" cloud-preflight --host autodl-h3

# Step 3：将 wave_001_uids.json 与原图传至云端后，云端执行纯 GPU 生图（纯穿戴可追加 SKIP_CLOUD_POSES=1）
DISTILL_BATCH_POST_UIDS_FILE="/root/autodl-tmp/waves/wave_001_uids.json" \
  SKIP_CLOUD_ANALYZE=1 MIN_SCENE_GROUP_VIEWS=3 $PY "$TOOL" distill-dynamic \
  --input-dir "/root/autodl-tmp/pilot_in" --out-dir "/root/autodl-tmp/curated_batch/out" \
  --scan-preset dedup_poses --step gen --defer-vlm --min-scene-views 3 --concurrency 8

# Step 4：直连断点拉回 + 校验 + 清云（保 models/）+ 归档原图 + 关机停费
$PY "$TOOL" cloud-pull-close --host autodl-h3 --shard-dir "/Volumes/H/新类目_试洗工作区/shard_pilot" \
  --raw-root "/Volumes/H/新类目原图" --shutdown-remote

# Step 5~7：分片 5A（audit-poses → refine → dedup → audit-scenes → prune<3）→ 5B MLX VLM（试洗不合库：--target-dir ""）
$PY "$TOOL" local-finish --shard-dir "/Volumes/H/新类目_试洗工作区/shard_pilot" \
  --input-dir "/Volumes/H/新类目原图" --target-dir ""
```

### 模板 2：正式制作微批闭环（推荐 `100~140` 帖/波，高画质单波 `<450 MB`）
```bash
$PY "$TOOL" plan-batches --input-dir "/Volumes/H/运动户外_优质" --work-dir "/Volumes/H/分片工作区" \
  --library-dir "/Volumes/H/种草图文资产库" --categories "卫衣/套头衫" --mode prod --batch-posts 120

$PY "$TOOL" cloud-preflight --host autodl-bjb2

# 云端跑完 wave_001（可用 pro6000_server/run_curated_2h_batch_pro6000.sh 或 distill-dynamic --step gen --defer-vlm）后收口合库推贝壳：
$PY "$TOOL" cloud-pull-close --host autodl-bjb2 --shard-dir "/Volumes/H/分片工作区/shard_wave_001" \
  --raw-root "/Volumes/H/运动户外_优质" --shutdown-remote
$PY "$TOOL" local-finish --shard-dir "/Volumes/H/分片工作区/shard_wave_001" \
  --input-dir "/Volumes/H/运动户外_优质" --target-dir "/Volumes/H/种草图文资产库" --cleanup-shard --push-beike
```

---

## 三、单步调试与维护子命令速查

| 分类 | 子命令 | 用途 |
| :--- | :--- | :--- |
| **校验回归** | `--self-test` / `validate-dynamic` / `audit-pack` | 离线冒烟测试、强契约与双层校验 |
| **底层预筛/推流** | `prescreen` / `distill-dynamic` / `move-curated` / `calibrate-and-clean` | 多核只读预筛、云端推流与目录迁移 |
| **M4 分步治理** | `audit-poses-local` / `refine-poses-local` / `dedup-poses-local` / `audit-scenes-local` / `optimize-scenes-local` / `prune-small-scene-groups` | 畸形线稿隔离、精修、去重、审景、场景优化与剔除 `<3` 视角 |
| **库维护与交付** | `merge-packs` / `sync-pack` / `reorganize-pack` / `compact-pack` / `export-system-zip` / `push-to-system` | 合并、同步（`sync-pack --layout auto`）、4:4:4 瘦身与推贝壳 |
| **LoRA 轨道 B** | `prepare-lora` / `export-lora-tar` | 导出零 `#HEX` 中文打标独立训练集 |
| **存量修复** | `normalize-wireframes` / `restore-poses-jpg` / `reorganize-env-groups` / `upgrade-pack` / `merge-tiers` / `move-system-cats` | 早期存量库线稿、EXIF 与老契约迁移 |
