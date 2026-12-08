---
name: 摄影机构图总监
description: 根据空镜场景与动作线稿纯 CPU 毫秒级完成场景几何测绘、#121212 粗黑净底重排、0.5x~3x 手机焦段配对与 Apple iOS 原生相机取景器 HUD 渲染（零额外 API 费）。
when_to_use: 当需要分析场景空镜几何缺陷、计算手机焦段倍率与三分构图落位、输出 #121212 净底重排动作线稿或渲染仿 Apple iOS 原生相机取景器构图导引图时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
python_packages: [pillow, numpy]
version: 2.2.0
---

# 摄影机构图总监技能

融合 GitHub 开源摄影光学参数体系（`KunLabAI/photodesign-skill`）、电影场面调度语法（`TimTsung/cinematic-composition-skill`："走位先于构图"与景别阶梯）以及手机人像实拍法则（`0.5x–3x` 摄像倍数 × 机位高低 × 九宫格三分落位），解决「有场景 + 有动作，却不知如何确定焦段、站位和画幅比例」的痛点，且**全程纯本地 CPU 毫秒级像素运算，额外算力费用为 0**。

详细全焦段词典、松弛感微表情与反穿帮规则见：[手机焦段与动作词典](references/mobile-zoom-action-dictionary.md)。

---

## 核心能力与反穿帮铁律

1. **全自动看图配对引擎（`--scenes ... --poses ...` 免手写 JSON）**：
   - **安全白底加载与 `dHash` 去重二创**：自动将透明底 `RGBA/LA/P` 线稿合成纯白底避免全黑报废；自动识别重复或高度雷同空镜，为重复镜头切出 4 组互异四象限 `1.5x` 局部变焦子窗口；
   - **场景几何测绘**：自动识别地面占比 `floor_y`、下半区斜向护栏纹理、左侧白竖管杂边，以及 `y ∈ [0.15H, 0.60H]` 横穿黑电线（`cable_merger_y_norm` 割颈线检测）；
   - **全焦段最优匹配**：覆盖 `0.7x`（低机位鞋履/地面落地单品）、`1x`（全身站走/大件空间落地）、`1.2x`（坡道/街景坐姿）、`1.5x`（七分破框/重复空镜二创）、`2x`（黄金半身/手部上手）与 `2.5x~3x`（局部微距/器物桌面静物），配合 v7.1 `8 场景池 × 7 动作构图池`（含 `地面落地` / `地面构图` 与 `_通用形态桶`）支持 `--mode auto|wearable|object`。
2. **线稿像素级自动净底与幂等重排（`purify_pose_wireframe` & `recompose_pose_canvas`）**：
   - 采用分辨率比例自适应阈值，**仅在坐姿或同时检出水平盒顶横线时才擦除垂直长线**，零误伤站姿笔直双腿与器物盒体，并用 8-邻域连通分量保护人体主骨架；
   - `free_box` 同时锁定宽高双边界防止张臂动作右侧裁断；`bleed_*` 贴边模式自动识别已具备 `>=17%` 顶留白的线稿，保证二次重排幂等不缩水。
3. **四大摄影反穿帮自动求解**：
   - 深街景 `1x/1.2x` 坐姿严格缩至 **`47%`** 锚定真实中景台阶，禁凭空砌高花坛；
   - 坡道 `1.2x` 斜坐底部强制留 `>=15%` 坡面安全余量（`y_bottom <= 0.85`），防脚跟悬卡路沿棱；
   - 护栏 `2x` 半身遇电线割颈线时自动裁剪并校准头部高度，使脖颈与电线拉开 `>=14%` 安全间距；
   - 前景镂空护栏自动上收下沿裁切（`y1 <= 0.88`）避开桥下黑柏油悬空感。
4. **Apple iOS 原生相机取景器 HUD 导引渲染**：
   - 基于加粗前的细腻原线稿渲染清透磨砂白 AR 轮廓，消除粗黑脏边伪影；完整渲染顶栏 `RAW` 徽标、九宫格三分线、主体头胸中心苹果黄 `#FFD60A` 折角对焦框与小太阳曝光滑轨、底部 `0.5 / 1x / 1.5 / 2 / 3` 变焦拨盘与白色双环快门钮。

---

## 快速使用（零配置全自动模式 vs 指定 JSON 模式）

### 模式 A：全自动配对重排（推荐，直接传入乱序空镜与线稿）
```bash
python3 ~/.gemini/config/skills/photographer-composition/scripts/compose_layout.py \
  --scenes /path/scene1.jpg /path/scene2.jpg /path/scene3.jpg /path/scene4.jpg \
  --poses /path/pose1.png /path/pose2.png /path/pose3.png /path/pose4.png \
  --mode auto \
  --out-dir /path/to/out_assets
```
自动输出：
- `auto_plan.json` & `layout_manifest.json`（含每镜焦段倍数、等效焦距、反穿帮守卫词、净底信息）
- `shot_01..04_scene_zoomed.png`（光学变焦裁切后的 `3:4` 空镜）
- `shot_01..04_pose_recomposed.png`（净底且三分落位/贴边防悬空后的 `3:4` 构图线稿）
- `shot_01..04_viewfinder.png`（Apple iOS 取景器 HUD + `#FFD60A` 对焦框小太阳 + 磨砂白 AR 导引轮廓）
- `overview_viewfinder_2x2.png` & `overview_wireframes_before_after.png`

### 模式 B：显式 `--spec plan.json` 手工微调模式
```bash
python3 ~/.gemini/config/skills/photographer-composition/scripts/compose_layout.py \
  --spec /path/to/plan.json \
  --out-dir /path/to/out_assets
```
