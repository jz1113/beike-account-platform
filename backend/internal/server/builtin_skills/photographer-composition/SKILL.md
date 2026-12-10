---
name: 摄影机构图总监
description: 根据空镜场景与动作线稿纯 CPU 毫秒级完成场景几何测绘、#121212 抗锯齿高清净底重排、0.5x~3x 手机焦段配对与 768×1336 Apple iOS 二段式相机取景器 HUD 渲染（零额外 API 费）。
when_to_use: 当需要离线分析场景空镜几何缺陷、计算手机焦段倍率与三分构图落位、输出 #121212 抗锯齿净底重排动作线稿或渲染仿 Apple iOS 相机取景器构图导引图时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
python_packages: [pillow, numpy]
version: 2.2.1
---

# 摄影机构图总监技能

纯本地 CPU 像素运算的独立离线/CLI 构图重排工具，基于手机焦段（`0.5x–3x`）× 机位高低 × 九宫格三分落位完成空镜测绘、净底重排与 `768×1336` iOS 二段式取景导引渲染（线上自动化流水线由 `jd-graphic-prompt-orchestrator` 内置渲染器执行 `768×1664` 三段式预览）。全焦段配方与微表情词典见 [手机焦段与动作词典](references/mobile-zoom-action-dictionary.md)。

## 核心能力与反穿帮规则

1. **自动看图配对引擎（`--scenes ... --poses ...`）**：
   - **白底加载与 `dHash` 二创**：自动将 `RGBA/LA/P` 透明线稿合成纯白底；对重复或高度雷同空镜自动切出 4 组互异四象限 `1.5x` 变焦子窗口（严格锁 3:4 输出 `1152×1536`）；
   - **几何测绘**：自动识别地面占比 `floor_y`、下半区斜向护栏、左侧白竖管杂边及 `y ∈ [0.15H, 0.60H]` 横穿黑电线（`cable_merger_y_norm`）；
   - **全焦段匹配**：覆盖 `0.7x`（低机位鞋履/地面落地）、`1x`（全身站走/大件落地）、`1.2x`（坡道/街景坐姿）、`1.5x`（七分破框/重复空镜二创）、`2x`（半身/手持）与 `2.5x~3x`（微距/桌面静物），联动 `8 场景池 × 7 动作池`（支持 `--mode auto|wearable|object`）。
2. **线稿自动净底与幂等重排（`purify_pose_wireframe` & `recompose_pose_canvas`）**：
   - 按分辨率比例阈值，**仅在坐姿或检出水平盒顶横线时擦除垂直长线**，零误伤站姿双腿与器物盒体，并用 8-邻域连通分量保主骨架；
   - 通过 `enhance_pose_wireframe_gray` 零膨胀抗锯齿 S 曲线加深为 `#121212` 高清线稿（防关节粘连）；`free_box` 锁宽高双边界防张臂裁断；`bleed_*` 贴边模式识别已有 `>=17%` 顶留白的线稿，二次重排幂等不缩水。
3. **四大摄影反穿帮求解**：
   - 深街景 `1x/1.2x` 坐姿缩至 **`47%`** 落位既有中景台阶，禁凭空砌花坛；
   - 坡道 `1.2x` 斜坐底部留 `>=15%` 坡面余量（`y_bottom <= 0.85`），防脚跟悬空路沿；
   - 护栏 `2x` 半身遇横电线时自动裁移，使脖颈与电线拉开 `>=14%` 安全间距；
   - 前景镂空护栏上收下沿（`y1 <= 0.88`）避开桥下黑柏油悬空。
4. **Apple iOS 相机取景器 HUD（`768×1336` 二段式无顶黑栏）**：基于加深前细腻原线稿渲染磨砂白 AR 轮廓，叠加九宫格三分线、头胸中心 `#FFD60A` 折角对焦框小太阳与底部 `0.5 / 1x / 1.5 / 2 / 3` 拨盘及双环快门钮。

## 快速使用

```bash
# 模式 A：自动配对重排（传入空镜与线稿）
python3 ~/.gemini/config/skills/photographer-composition/scripts/compose_layout.py \
  --scenes /path/s1.jpg /path/s2.jpg /path/s3.jpg /path/s4.jpg \
  --poses /path/p1.png /path/p2.png /path/p3.png /path/p4.png \
  --mode auto --out-dir /path/to/out_assets

# 模式 B：显式 --spec 规划文件微调
python3 ~/.gemini/config/skills/photographer-composition/scripts/compose_layout.py \
  --spec /path/to/plan.json --out-dir /path/to/out_assets
```
输出：`auto_plan.json`、`layout_manifest.json`、`shot_01..04_scene_zoomed.png`、`shot_01..04_pose_recomposed.png`、`shot_01..04_viewfinder.png`、`overview_viewfinder_2x2.png`、`overview_wireframes_before_after.png`。
