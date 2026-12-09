---
name: 商品多视图生成
description: 基于 1～10 张同款商品图剥离模特与杂物，按实证视角（绝不臆造未见背面，1:1 原位保真商品固有 Logo）生成纯白底 16:9 4K 商业多视图与工艺材质档案板，覆盖服饰、鞋靴、裤装、户外配饰及照明装备。
when_to_use: 当需要为京东商品（single 或批量 SKU）生成 16:9 多视图（正/侧/背实证视角 + 工艺微距 + 材质纹理档案板），或需要生成供下游种草流水线使用的 --clean-anchor 无字净板时自动激活
builtin_tools: [run_skill_script]
python_packages: [pillow]
system_bins: [python3]
version: 2.5.0
---

# 商品多视图生成技能

将单品 `1～10` 张不同角度/细节参考图整理为 **16:9（默认 4K `3840×2160`）** 纯白底展板：上区按参考图动态渲染 `1 / 2 / 3` 个实证视角，下区左 `2～3` 细节微距 + 右 `1～2` 材质纹理微距；支持默认细体宋体短标签与 `--clean-anchor` 防串字净板模式。版式与批产验收细则见 [16:9 视觉版式与提示词规范](references/visual-spec-and-prompting.md) 与 [批量调度与验收门禁](references/batch-and-qa-gate.md)。

## 六大执行铁律

1. **画幅与纯白底**：严格 **16:9 横版**（`4k: 3840×2160`，调试可选 `2k: 2048×1152` / `1k: 1536×864`）、纯白 `#FFFFFF` 底，58%:42% 高度处默认细银灰线 `#EAEAEA`（`--clean-anchor` 改极简弱分隔留白）。
2. **先 `scan` 后编排**：独立工作目录默认 `<out_dir>/.multiview_work/`，严禁跨品混图；>10 张时剔除 `aspect_ratio > 3.2` 拼图与模糊小图，优选至多 10 张。
3. **动态实证视角、零脑补与固有 Logo 分级保真**：
   - **视角实证**：`views.front` 必填，`views.side` / `views.angle_45` / `views.back` 仅按实证填写；`views.back` 非空但 `reference_images` 无 `role == "BACK"`（且未传 `allow_back_from_multi_angle: true`）时 `compile-prompt` 直接报错；若参考图含同款同色「正反双面同框净拍图」，可设 `role == "BACK"` 或 `allow_back_from_multi_angle: true`（线上 `hasBack=true`），上区仍拆为单件正/背，禁画并排两件；
   - **动态切换**：3 视角（正+侧/斜侧+背）→ `"物品/服装三视图"`；2 视角（正+侧 / 正+斜侧无背，或正+背）→ `"物品/服装多视图"`（无背面须在 `Subject` 与 `Constraints` 双锁禁造背面）；1 视角（仅正）→ `"物品/服装主视图"`；
   - **部件防脑补**：在 `visual_facts.verified_absent` 列出原图不存在的部件（如抽绳/拉链/纽扣/帽绳/后贴袋）；下区 `details` 选 `2～3` 项、`textures` 选 `1～2` 项（基础极简款优先 `2+1` 或 `3+1`）；
   - **Logo / 商品文字三级实证锁**：① 清晰刺绣/印花/丝印/铭牌/品名/规格（`50ml`、`22.5W` 等）逐字写入 `logo_or_markings` 与 `product_text` 并标明图号，1:1 原位还原；② 极小看不清笔画的小标或背面密字**仅保留微缩肌理**，禁止猜字、禁放大入微距框、禁误擦成纯素面；③ 高清特写主标可选入 1 个 `details` 框；须逐面写明各面有无标识（禁把正标复制到纯素背面/侧面），剥离外部平台促销水印（如“京喜自营 包邮”）。
4. **默认净身 3D 单品**：彻底剥离模特、宠物、手部、衣架、支架与背景水印，呈现 3D 隐形支撑立体单品；仅显式加 `--keep-wearer` 时保留统一穿戴载体。
5. **字体规范与 `--clean-anchor` 净板**：
   - 默认 `label_mode="zh"`：全图文字统一为**不加粗常规细体宋体 `#333333`**，纯白底透明直印（**禁粗黑体、禁灰色胶囊底框/色块**）；特写短标签限 **2～6 个纯汉字**，禁用引导箭头、标尺数字及 `masterpiece/stunning/epic` 等空泛词；
   - `--no-text` 关闭展板字；`--clean-anchor` 强制 `label_mode="none"` 且展板排版层严格零文字，供下游作 Picture 1 锚点（严禁误擦商品固有 Logo）。
6. **纯净交付与幂等防重提**：`--out-dir` 每个商品仅落盘 1 张 `<output_name>.png`，过程文件隔离在 `.multiview_work`；异步 `task_id` 持久化至 `submit.json`，严禁对超时未决任务重复 POST 提交。

---

## 四阶段标准工作流

全部 CLI 通过 [multiview_tool.py](scripts/multiview_tool.py) 执行：

```bash
# Stage 0：网关与双凭证源检测
python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py doctor

# Stage 1：清点参考图（单品用 --images ... --sku-id；批量用 --input-dir）
python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py scan \
  --input-dir /abs/raw_products_root --work-dir /abs/out/.multiview_work

# Stage 2：视觉审图填 spec.json 后门禁编译（可选 --resolution 4k|2k|1k --no-text --clean-anchor --keep-wearer）
python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py compile-prompt \
  --work-dir /abs/out/.multiview_work --sku-id sku_001

# Stage 3：生图（单品 generate / 批量 batch，每批 <=50、并发默认 50 可设 1..80）
python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py generate \
  --work-dir /abs/out/.multiview_work --sku-id sku_001 --out-dir /abs/out --clean-anchor
python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py batch \
  --work-dir /abs/out/.multiview_work --out-dir /abs/out --batch-size 50 --concurrency 50

# Stage 4：预检与可选 VLM 复核（--vlm-audit 失败自动纠偏重绘 1 次；单 SKU 最多 --force-resubmit 1 次）
python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py verify \
  --dir /abs/out --expected-resolution 4k
```

> 上一批未完成下载与视觉验收前，**不得启动下一批**（建议按批编译或加 `--sku-ids` 限定范围）。

---

## 命令速查表

| 子命令 | 核心职责 | 关键产物 |
| :--- | :--- | :--- |
| `doctor` | 探测 `ai-media.env`/`platform.env` 与 `gpt-image-2.6-sunburst` | 脱敏 JSON 状态 |
| `scan` | 盘点 1～10 图并剔除超长条/小图 | `scan.json`、`batch_manifest.json` |
| `compile-prompt` | 校验实证视角/`verified_absent`/标签字数并渲染模板 | `prompt.txt`、`compile_meta.json` |
| `generate` | 幂等异步调用 `/v1/images/edits` 落盘 PNG | `submit.json`、`<output_name>.png` |
| `batch` | 每批 `<=50` 默认 `50` 并发自适应限流调度 | `batch_status.json`、`<output_name>.png` |
| `verify` | 检验 16:9 比例、像素、纯白底与交付纯净度 | 校验明细 JSON |
