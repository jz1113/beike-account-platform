---
name: 视觉素材提炼
description: 京东种草实拍数据清洗、全量素材动态提炼与 LoRA 炼丹包构建工具。支持原文件夹零搬移只读扫描（自动解析 _json/*_parsed.json）、本机 Apple Vision 零 GPU 多核去重预筛、PRO 6000 / Colab 云端流式提炼、极简四件套输出（场景/、动作/{人物,静物}/、色卡/、规则/）、场景 1 张起留应提尽提、5 大核心真实感基因（微表情/风格/比例尺/机位高度/接触物理）及与贝壳 AIGC 平台的无缝入库闭环。
when_to_use: 当需要从电商/种草实拍图库直接执行零搬移只读预筛（prescreen）与全量动态提炼（distill-dynamic）动作线稿、实景空镜、通用色卡、纯文本素人骨相及 5 大真实感规则 JSON，或维护同步资产包（sync-pack / reorganize-pack / merge-packs）并构建 LoRA 炼丹包导入贝壳平台时自动激活
builtin_tools: [run_skill_script]
python_packages: [pillow, numpy]
system_bins: [python3, swiftc]
version: 7.3.0
---

# 视觉素材提炼技能

面向任意电商/种草品类的实拍图库，在**严格保持原始采集图库绝对只读、零目录搬移**的前提下，遵循「**有多少合格实拍素材，就动态洗出多少资产（场景 1 张起留、绝不漏提）**」（全部 `--max-*` 默认 `0` 表示不限）原则，持续生产双轨视觉资产：

1. **轨道 A（中文极简四件套视觉资产包 · `v7.3.0`）**：直铺落盘于独立新建资产库根目录（默认 `/Volumes/H/种草图文资产库` 或 `JD_ASSET_PACK_ROOT`，向下兼容旧版 `v7.2`/`03_system_assets_pack/`），与贝壳 AIGC 平台、[图文Prompt编排](../jd-graphic-prompt-orchestrator/SKILL.md) 及 [视频Prompt编排](../jd-video-prompt-orchestrator/SKILL.md) 全链路贯通；
2. **轨道 B（独立 LoRA 炼丹包 · `lora_alchemy_pack/`）**：物理隔离于系统视觉资产目录，输出无 EXIF 的 `3:4` 纯净 JPG + 零 `#HEX` 自然中文 `.txt` 解耦打标 + `ai-toolkit` 训练配置与 `lora_alchemy_pack.tar.gz`。

开始清洗前请一并参阅 [实拍清洗与双轨炼丹规范](references/distillation-guide.md)（历史版本详情已归档至 [changelog-archive.md](references/changelog-archive.md)）。

---

## 一、脚本模块架构划分

- `scripts/distiller_tool.py`：精简 CLI 统一总入口（含 `--self-test` 离线冒烟门禁）；
- `scripts/corpus_prescreener.py` + `scripts/vision_probe.swift`：Stage 0 本机 Apple Vision 零 GPU 多核断点预筛（探针按 `.swift` 内容哈希按需编译至 `~/.cache/jd-seed-asset-distiller/`，技能目录内不留存任何编译二进制与 `__pycache__`）；
- `scripts/distiller_core/`：核心领域模块化子包（`dynamic_distiller.py` 作为 100% 向后兼容重导出门面）：
  - `schema_and_recipes.py`：场景 8 池 / 动作 7 池布局、6 类桌面 `sub_surface` 与 58 个一级类目镜头配方；
  - `vision_and_cache.py`：Apple Vision 按需缓存编译、SHA-16 内容断点缓存、406 快败并发调度；
  - `corpus_scanner.py`：实拍语料扫描、拼图/锐度门禁与标尺筛选；
  - `pose_distiller.py`：动作/手部/静物/地面线稿蒸馏、水密闭合门禁与 `#181818` BJD 画风归一化；
  - `scene_distiller.py`：实景空镜擦除蒸馏、纯度校验、同质子簇拆组与 `dhash` / 绿意占比计算；
  - `rules_and_cards.py`：纯文本素人骨相、HSV 动态色卡渲染、机位/光影规则闭合与延迟 VLM 微批精校；
  - `pack_ops.py`：`validate-dynamic`、`audit-pack`、`reorganize-pack`、Finder 友好 `sync-pack`、多卡 `merge-packs`、`compact-pack` 与贝壳平台导出/直推；
  - `lora_builder.py`：轨道 B `prepare-lora` 与 `export-lora-tar`；
- `scripts/pro6000_server/` & `scripts/colab_runner/`：PRO 6000 与 Google Colab 远端引擎部署、流式微批「边生成边回传」与按类目增量拉回；
- `scripts/tools/`：离线运维辅助工具（`cloud_gpu_telemetry_daemon.py` 遥测守护与 `h3_image3_4k_preview.py` 只读 4K 抽样评测页生成器）。

---

## 二、五大执行铁律

1. **原库绝对只读零搬移、全量动态驱动**：`v7.3` 彻底取消原图物理拆池搬移，你交进去的文件夹保持原样；自动识别 `_json/*_parsed.json` 精准类目并清洗 `01_` 目录前缀；扫描缓存只写入新资产库 `.distill_cache`。
2. **极简四件套输出（提速零双倍拷贝 + 场景 1 张起留）**：
   - `场景/场景1-1.jpg, 场景1-2.jpg ... 场景2-1.jpg ...`（零子目录直铺；1 张起留、放开室内近景 <=75% 与低机位实景，仅排除纯白底棚拍与 `dHash<=4` 纯重复帧）；
   - `动作/人物/人物1.jpg ...` & `动作/静物/静物1.jpg ...`（线稿默认 100% 纯白净底防下游重排干扰，可选 `--dashed-thirds` 叠加浅灰虚线三分线）；
   - 精细分类字段（`pose_category`、`strict_cat_only`、`cat_l3`、`is_shape_archetype`、`space_env`、`carrier_type`、`sub_surface`）、**5 大核心真实感基因**（`candid_micro_expr_cn`、`style_vibe`、`scale_anchor_cn`、`camera_height_mode`、`contact_physics_cn`）与**12 类日常配饰/生活道具**（`prop_tag`/`accessory_tags`/`accessory_desc_cn`：涵盖帽子、口罩、架发/佩戴墨镜、日常眼镜、双肩/帆布/斜挎/运动包及咖啡杯/水壶运动小件）全部写进 `规则/*.json`。
3. **媒体目录零混排与零 EXIF**：`动作/`、`场景/`（无 EXIF `4:4:4` `.jpg`）与 `色卡/`（`1200×900` `.png`）内部**严禁存放 `.json`、`.txt`、`.backup_*` 或原图绝对路径**；全部 8 份索引、配方与规则集中收纳于 `规则/`。
4. **纯文本骨相与光学光影规则分离**：`规则/素人骨相卡.json` 锁定 `prompt_only: true`、`file_path: ""`（废除 `1×4` 设定板）；机位与光影规则纯文本化，彻底清除 `CAM-*.png` 占位图。
5. **双层闭环门禁与安全同步**：线稿/空镜生成前过像素纯度 + YOLO/VLM 双检；日常在 Finder 删除或跨目录拖拽/补图后，运行 `sync-pack` 无损重整（默认不删除手动新增图片）；入库前必过 `validate-dynamic`（含 `--self-test` 离线回归）。

---

## 三、6 阶段提炼全流程（Stage 0 ~ Stage 5）

```bash
# 运行脚本前缀建议始终携带 -B，避免在技能目录产生 __pycache__
PY="python3 -B"
TOOL="$HOME/.gemini/config/skills/jd-seed-asset-distiller/scripts/distiller_tool.py"
```

### Stage 0：零代码逻辑冒烟与本机零 GPU 多核预筛（`prescreen` · 原目录只读）
```bash
# 0) 零成本离线门禁自检（dry-run 蒸馏 + sync-pack 校验 PASS）
$PY "$TOOL" --self-test

# 1) 本机多核断点预筛（直接扫描只读采集根目录，自动读取 _json/*_parsed.json，去重队列写入 $OUT_DIR/.distill_cache）
$PY "$TOOL" prescreen \
  --input-dir "/Volumes/H/运动户外_优质" \
  --out-dir "/Volumes/H/清洗完_成品资产库" \
  --v70-deep-rescreen --pose-dedup-angle 12.0
```

### Stage 1：云端 / 多卡「40 帖微批边生成边回传 + 欠费实时抢救」（`distill-dynamic` + `merge-packs`）
```bash
# 方式 A-0：新租空白机 / 无卡模式预装 7 项权重（Qwen2.1-Turbo 动作 + FLUX.2-klein-9B 场景 + 3D多视角LoRA + BiRefNet + YOLO11x-seg/pose + big-lama.pt）并打通隧道
bash ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/pro6000_server/deploy_and_tunnel_pro6000.sh "ssh -p 端口号 root@机器域名"

# 方式 A：单机（含单机 1~8 卡）每 40 帖微批生成完立刻回传（支持 SCAN_PRESET=raw_all 全量零去重应提尽提：仅拦纯白底空镜/吊牌微距/拼图截图）
INPUT_DIR="/Volumes/H/运动户外_优质" OUT_ROOT="/Volumes/H/清洗完_成品资产库" SCAN_PRESET=raw_all AUTO_SHUTDOWN_REMOTE=1 \
  bash ~/.gemini/config/skills/jd-seed-asset-distiller/scripts/pro6000_server/run_curated_2h_batch_pro6000.sh

# 方式 B：直连云端服务执行两阶段提炼（可选 --scan-preset curated 精选去重 或 --scan-preset raw_all 方案 A 全量零去重）
$PY "$TOOL" distill-dynamic \
  --input-dir "/Volumes/H/运动户外_优质" \
  --out-dir "/Volumes/H/清洗完_成品资产库" \
  --scan-preset raw_all --step all --defer-vlm --concurrency 48

# 方式 C：跨多台云机分片跑完后按 SHA-256 幂等合包并保留 v7.2 全量分类字段
$PY "$TOOL" merge-packs --target-dir "/Volumes/H/种草图文资产库" --shard-dirs "/tmp/shard_1,/tmp/shard_2"
```

### Stage 2：日常结构治理、无损瘦身与 Finder 安全同步（`reorganize-pack` / `sync-pack` / `compact-pack`）
```bash
# 将历史资产库迁入 v7.2 场景 8 池 × 动作 7 池标准目录
$PY "$TOOL" reorganize-pack --src-dir "/Volumes/H/旧资产库" --dst-dir "/Volumes/H/种草图文资产库"

# Finder 删图、跨子目录拖拽重分类或手动拖入新图后一键同步（自动追踪移动图与纳管新图，仅加 --purge-unindexed 时清理孤儿图）
$PY "$TOOL" sync-pack --out-dir "/Volumes/H/种草图文资产库"

# 4:4:4 高清 JPG 无损瘦身与 .distill_cache 重复中间大图清理
$PY "$TOOL" compact-pack --out-dir "/Volumes/H/种草图文资产库"
```

### Stage 3：双层体检与强契约门禁（`audit-pack` -> `validate-dynamic`）
```bash
$PY "$TOOL" audit-pack --out-dir "/Volumes/H/种草图文资产库" --vlm-url "http://127.0.0.1:16008" --concurrency 12
$PY "$TOOL" validate-dynamic --out-dir "/Volumes/H/种草图文资产库"
```

### Stage 4：轨道 B 独立 LoRA 炼丹包（可选，`prepare-lora` -> `export-lora-tar`）
```bash
$PY "$TOOL" prepare-lora --input-dir "/Volumes/H/运动户外_精品池/在产类目" --out-dir "/Volumes/H/种草图文资产库" --arch minimax_h3
$PY "$TOOL" export-lora-tar --out-dir "/Volumes/H/种草图文资产库"
```

### Stage 5：导出与推入贝壳平台（`export-system-zip` / `push-to-system`）
```bash
# 打包 jd_visual_assets_bundle.zip（含 动作/、场景/、色卡/ 及 规则/ 类目镜头配方等全部 8 份索引）
$PY "$TOOL" export-system-zip --out-dir "/Volumes/H/种草图文资产库"

# 直推贝壳平台（--replace-all 在 zip 与 local 模式下均生效，自动覆盖刷新系统快照 index_snapshot.json）
$PY "$TOOL" push-to-system \
  --out-dir "/Volumes/H/种草图文资产库" \
  --server "http://127.0.0.1:8080" \
  --mode zip --rebuild --replace-all
```
