---
name: 摄影机构图总监
description: 摄影师构图与手机焦段总监技能（photographer-composition · v2.1.0）：根据空镜场景与动作线稿纯 CPU 毫秒级完成场景几何测绘、#121212 粗黑净底重排、0.5x~3x 手机焦段配对与 Apple iOS 原生相机取景器 HUD 渲染（零额外 API 费）。
when_to_use: 当需要分析场景空镜几何缺陷、计算手机焦段倍率与三分构图落位、输出 #121212 净底重排动作线稿或渲染仿 Apple iOS 原生相机取景器构图导引图时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
python_packages: [pillow, numpy]
---

# 摄影师构图与手机焦段总监（`photographer-composition · v2.1.0`）

融合 GitHub 开源摄影光学参数体系（`KunLabAI/photodesign-skill`）、电影场面调度语法（`TimTsung/cinematic-composition-skill`："走位先于构图"与景别阶梯）以及手机人像实拍法则（`0.5x–3x` 摄像倍数 × 机位高低 × 九宫格三分落位），解决「有场景 + 有动作，却不知如何确定焦段、站位和画幅比例」的痛点，且**全程纯本地 CPU 毫秒级像素运算，额外算力费用为 0**。

详细全焦段词典、松弛感微表情与反穿帮规则见：[手机焦段与动作词典](references/mobile-zoom-action-dictionary.md)。

---

## v2.1.0 核心能力

1. **全自动看图配对引擎（`--scenes ... --poses ...` 免手写 JSON）**：
   - **`dHash` 感知哈希去重二创**：自动识别重复或高度雷同空镜，为第 2 张自动切出 `1.5x` 高纹理局部子窗口作为独立新机位；
   - **场景几何测绘**：自动识别地平线/地面占比、下半区斜向护栏纹理、左侧白竖管杂边，以及 `y ∈ [0.15H, 0.60H]` 横穿黑电线（`cable_merger_y_norm` 割颈线检测）；
   - **最优二分图匹配**：自动把 4 张空镜与 4 张动作线稿按物理支点契合度最优配对，并按 `1x → 1.2x → 1.5x → 2x` 焦段阶梯排布。
2. **线稿像素级自动净底（`purify_pose_wireframe`）**：
   - 缩放重排前自动剥离几何方盒底座（长垂直/水平尺规线 + 底部脱离人体主骨架连通域的孤立折线块）与右侧多余水平辅助栏杆线，同时用 8-邻域连通分量保护人体与五官线条零损伤。
3. **四大摄影反穿帮自动求解**：
   - 深街景 `1x` 坐姿缩回 `47%` 锚定真实中景台阶，禁凭空砌高花坛；
   - 坡道 `1.2x` 斜坐底部强制留 `>=15%` 坡面安全余量（`y_bottom <= 0.85`），防脚跟悬卡路沿棱；
   - 护栏 `2x` 半身遇电线割颈线时自动裁剪并校准头部高度，使脖颈与电线拉开 `>=14%` 安全间距；
   - 前景镂空护栏自动上收下沿裁切（`y1 <= 0.88`）避开桥下黑柏油悬空感。

---

## 快速使用（零配置全自动模式 vs 指定 JSON 模式）

### 模式 A：全自动配对重排（推荐，直接传入乱序空镜与线稿）
```bash
python3 ~/.gemini/config/skills/photographer-composition/scripts/compose_layout.py \
  --scenes /path/scene1.jpg /path/scene2.jpg /path/scene3.jpg /path/scene4.jpg \
  --poses /path/pose1.jpg /path/pose2.jpg /path/pose3.jpg /path/pose4.jpg \
  --out-dir /path/to/out_assets
```
自动输出：
- `auto_plan.json` & `layout_manifest.json`（含每镜焦段倍数、等效焦距、反穿帮守卫词、净底信息）
- `shot_01..04_scene_zoomed.png`（光学变焦裁切后的 `3:4` 空镜）
- `shot_01..04_pose_recomposed.png`（净底且三分落位/贴边防悬空后的 `3:4` 构图线稿）
- `shot_01..04_viewfinder.png`（手机取景器九宫格 + `0.5x..3x` 焦段拨盘 + 半透明人物预览图）
- `overview_viewfinder_2x2.png` & `overview_wireframes_before_after.png`

### 模式 B：显式 `--spec plan.json` 手工微调模式
```bash
python3 ~/.gemini/config/skills/photographer-composition/scripts/compose_layout.py \
  --spec /path/to/plan.json \
  --out-dir /path/to/out_assets
```
