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

面向单品或大批量电商商品，将每个商品零散提交的 **1～10 张** 不同角度/细节参考图，系统化整理为统一事实锚点，生成 **16:9（默认 4K `3840×2160`）** 商业展板：上区依据参考图**动态实证渲染 1 / 2 / 3 个立体视角**（绝不乱造未见背面），下区左 `2～3` 细节微距 + 右 `1～2` 材质纹理微距；默认直出常规细体宋体中文短标签，亦支持 `--clean-anchor` 防展板串字净板模式（供京东图文下游作为 Picture 1 唯一视觉锚点）。

所有 CLI 操作通过 [multiview_tool.py](scripts/multiview_tool.py) 执行，执行前必须先完成网关探测（`doctor`）。

## 六大执行铁律（不可违背）

1. **画幅与纯白背景锁死**：成品严格锁定 **16:9 横版**，默认 `4k`（`3840×2160`）；仅调试降档可用 `2k`（`2048×1152`）或 `1k`（`1536×864`）。画布底色统一锁定 **纯白色无缝商业展板底（`#FFFFFF`，不发黄偏灰）**，58%:42% 高度处默认以极细浅银灰水平线（`#EAEAEA`）分隔（`--clean-anchor` 净板模式下改为极简弱分隔纯白留白）。
2. **先盘点归类，再整理出图**：无论单品还是大批量文件夹，先运行 `scan` 清点并隔离至独立工作目录（`generate`/`batch` 省略 `--work-dir` 时默认使用 `<out_dir>/.multiview_work/`），严禁跨商品混图或漏项；超过 10 张图时严格剔除长条尺码表/模糊小图并优选至多 **10 张**。
3. **无背面绝不乱造背面 · 零脑补视觉实证锁（严禁自己造东西）**：
   - **废除“缺背面极简净面顺延”与强制三视图**：上区视角严格遵循「有多少实证角度画多少视角」：`views.front` 必填，`views.side`（或 `views.angle_45`）可选，`views.back` 可选（允许 `null`/空字符串/省略）。
   - **参考图实证门禁**：若 `views.back` 非空，但 `reference_images` 中没有任何 `role == "BACK"`（且未显式传入 `allow_back_from_multi_angle: true`），`compile-prompt` 会直接报错拦截！
   - **同款同色正反双面同框图实证拆解**：若参考图含上游筛图保留的「同款同色正反双面同框净拍图」，其中完整可见的背面即构成有效背面实证——离线需将该图设为 `role == "BACK"` 或开启 `allow_back_from_multi_angle: true`，线上盘点置 `hasBack=true`；但上区各视角必须拆解还原为**独立的单件正面与单件背面**，严禁在一个视角位里照抄画出两件并排商品。
   - **动态版式自动切换**：
     * **3 视角（正+侧/45°斜侧+背）**：水平等距并排展示三视图，上区标题默认 `"物品三视图"` / `"服装三视图"`；
     * **2 视角（如正+侧、正+45°斜侧无背面；或正+背）**：水平居中舒展并排展示 2 个实证视角，上区标题自动切换 `"物品多视图"` / `"服装多视图"`；若无背面，必须在 `Subject` 与 `Constraints` 双重锁定「【无背面实证·禁造背面铁律】参考图未提供商品背面，上区仅展示已实证的 2 个视角，严禁猜测、镜像或凭空编造背面视图！」；
     * **1 视角（仅有正面图）**：上区居中展示 1 个高清正面 3D 净身立体主视图，标题自动切换 `"物品主视图"` / `"服装主视图"`，严禁捏造未见侧面与背面！
   - **部件防脑补与不凑数**：严禁凭品类刻板印象编造抽绳、拉链、纽扣、帽绳、后贴袋、育克分割线或蝴蝶结，必须在 `visual_facts.verified_absent` 中显式列出已核实不含的部件；下区 `details` 支持 **2～3 项**真实可见结构细节（自动渲染 2 框或 3 框），`textures` 支持 **1～2 项**，基础极简款优先 `2+1` 或 `3+1`，严禁凑数造假。
   - **商品本体固有 Logo/徽章/文字三级实证还原与逐面防串扰铁律（严禁净板误擦、禁跨面克隆、禁编乱码）**：
     * **一级（清晰标识/品名/大字/核心规格 · 逐字精确锁死）**：参考图商品表面（如胸口、袖臂、鞋舌、包面、机身、瓶罐包装）带有清晰刺绣、印花、丝印、织唛、铭牌、品名大字或核心规格数字（如 `50ml`、`B5`、`22.5W`）时，必须逐字精确抄录原文至 `visual_facts.logo_or_markings` 与 `visual_facts.product_text`（并指认最清晰参考图编号如 `依据图2`），严格按原位置、颜色与比例 1:1 还原；
     * **二级（原图看不清的极小密集说明字/微小标 · 保持微缩肌理禁造乱码）**：看不清笔画的极小 Logo 或瓶身背面密集成分表/小字说明，严禁猜笔画或选入下区微距框强行放大，仅在主视图按原图微缩排版块面与微小比例保留，绝不可擦除成空白，也绝不可放大成大号鬼画符乱码；
     * **三级（有高清特写支撑的核心标 · 引导微距锚定）**：当参考图提供了清晰的刺绣章、皮牌、金属铭牌或瓶身主标特写时，可选入 `1` 个下区 `details` 细节框做高精度锚定；
     * **逐面分面防串扰 & 真实纯素判定**：必须在 `views.front/side/angle_45/back` 逐面写明该面是有标/有背标还是纯素无标；**正面有标而背面/侧面实证纯素时，严禁把正面胸标或正标复制到纯素背面/侧面**，且仅当全品各面均无任何标识/文字时才允许声明纯素面无标；严格剥离外部平台促销水印（如“京喜自营 包邮”），严禁误删商品自身 Logo 与商品文字。
4. **默认净身立体单品**：即使输入图含模特上身、宠物穿戴、人手拿持、衣架或杂乱背景水印，默认必须彻底剥离人物/宠物/手部/衣架/水印，还原为饱满自然的 3D 隐形支撑立体单品。仅当用户明确要求保留穿戴载体时加 `--keep-wearer`。
5. **AI 原生直出字体与 `--clean-anchor` 防展板串字净板**：
   - 默认中文标注模式（`label_mode="zh"`）：**全图所有标题与短标签 100% 统一为不加粗常规细体宋体（Regular Songti，深炭灰 `#333333`，绝不加粗或混用粗黑体），直接透明排印在 `#FFFFFF` 纯白背景上，严禁任何灰色胶囊底框、色块衬底或按钮边框**；特写框短标签**严格控制在 2～6 个纯汉字**（禁用英文与数字），禁用引导箭头、标尺数字及空泛废话词（`masterpiece` / `stunning` / `epic` 等）。
   - 纯净无字模式：传 `--no-text` 关闭展板排版文字；传 **`--clean-anchor`** 启用防展板串字净板模式（等价强制 `label_mode="none"` 且强化**展板排版层零文字**、极简弱分隔留白，同时严禁误擦商品本体固有的刺绣/印花/丝印 Logo），专门供京东图文下游作为 Picture 1 唯一视觉锚点使用，防止展板框线与排版文字串扰下游图生图。
6. **纯净交付与防重复扣费**：用户的最终成品目录 `--out-dir` 内**每个商品只允许落盘一张 `<output_name>.png`**，过程 JSON/TXT 一律留在 `.multiview_work`；异步接口 `task_id` 持久化至 `submit.json`，严禁对在途或轮询超时任务重复 POST 提交。

---

## 四阶段标准工作流

### Stage 0：环境与网关预检
```bash
python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py doctor
```
确认 `active_source` 正常且 `gpt-image-2.6-sunburst` 可用（脚本自动兼容 `ai-media.env` 与 `platform.env` 双凭证容灾，且全程脱敏不暴露明文 Key）。

### Stage 1：1–10 张参考图清点与筛选
- **单品模式**：
  ```bash
  python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py scan \
    --images /abs/img1.jpg /abs/img2.jpg \
    --sku-id sku_001 \
    --work-dir /abs/out/.multiview_work
  ```
- **大批量模式**（每个子目录对应一个独立商品）：
  ```bash
  python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py scan \
    --input-dir /abs/raw_products_root \
    --work-dir /abs/out/.multiview_work
  ```
查看生成的 `scan.json` 与 `batch_manifest.json`，剔除损坏图与超长条商详文字图（`aspect_ratio > 3.2`），确认每个 SKU 保留 `1～10` 张有效参考图。

### Stage 2：实证视角整理与门禁编译
1. 编写提示词前，必读 [16:9 视觉版式与提示词规范](references/visual-spec-and-prompting.md) 与 [批量调度与验收门禁](references/batch-and-qa-gate.md)。
2. 人工视觉查看该 SKU 的 1–10 张参考图，在 `<work_dir>/<sku_id>/spec.json` 中整理唯一确定的视觉事实：
   - **归类参考图角色**：按 `FRONT` / `SIDE` / `BACK` / `DETAIL` / `TEXTURE` 绑定 `reference_images`（正视图放首位作为 `图1`）；
   - **锁死视觉事实、固有标识与缺失部件（零脑补锁）**：在 `visual_facts.logo_or_markings` 显式锁定商品表面原有的 Logo/刺绣/印花/丝印位置与比例（无标款写明纯素面无外露标识），在 `visual_facts.verified_absent` 列出原图确认不含的易脑补部件（如 `"外露抽绳"`、`"口袋拉链"`、`"后贴袋"`），并在 `structure` 正向声明无上述部件；
   - **实证视角绑定（无背面绝不造背面）**：`views.front` 必填；若参考图有侧面/45°斜侧则填 `views.side` 或 `views.angle_45`，无则省略；若参考图有明确 `role == "BACK"` 背面图（或显式多角拼接可确认并置 `allow_back_from_multi_angle: true`）才填 `views.back`，否则必须留空或 `null`/省略；
   - **提炼特写卖点**：左组 `2～3` 个原图 100% 真实可见的结构/工艺细节 + 右组 `1～2` 个材质/面料纹理（基础极简款优先 `2+1` 或 `3+1`，严禁凑数造配件）；每格标签限定 **2～6 个纯汉字**（`--clean-anchor` / `--no-text` 时可省略标签展示）。
3. 运行门禁编译生成 `prompt.txt`（渲染自 [prompt_template_16x9.txt](resources/prompt_template_16x9.txt)）：
   ```bash
   python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py compile-prompt \
     --work-dir /abs/out/.multiview_work \
     --sku-id sku_001
   ```
   可选开关：`--resolution 4k|2k|1k`、`--no-text`、`--clean-anchor`、`--keep-wearer`。

### Stage 3：4K 16:9 生成与分批调度
- **单品生成**：
  ```bash
  python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py generate \
    --work-dir /abs/out/.multiview_work \
    --sku-id sku_001 \
    --out-dir /abs/out
  ```
  （供京东图文下游作 Picture 1 视觉锚点时加 `--clean-anchor`）
- **大批量分批生成**（每批上限 **50 个**，默认并发 **50**，允许范围 `1..80`，内置自适应限流降速/平滑回升门控）：
  ```bash
  python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py batch \
    --work-dir /abs/out/.multiview_work \
    --out-dir /abs/out \
    --batch-size 50 \
    --concurrency 50
  ```
  **自适应并发调度**：`cmd_batch` 默认满额 50 并发，遇 `429`/限流/`5xx`/超时自动阶梯下调有效并发许可数（并在进度日志打印有效并发与降速提示），连续稳定成功后平滑回升至目标上限。
  **批次关口铁律**：上一批全部任务终态下载并完成 Stage 4 视觉验收前，**不得启动下一批**（建议先仅编译当前批次 SKU，或用 `--sku-ids` 限定本批补跑范围，防止补跑失败项时拉入下一批）；若某批出现共性问题（如残余衣架或某标签错字），先修正后续 `spec.json` 或局部描述后再投下一批。

### Stage 4：技术校验与逐张视觉验收
1. 运行技术预检与可选 VLM 视觉终审（可加 `--expected-resolution 4k` 强校验像素与纯白底，加 `--vlm-audit` 启动多模态对照原图核查 Logo/文字/防串标，单次不通过自动纠偏重绘 1 次）：
   ```bash
   python3 ~/.gemini/config/skills/wupin-duoshitu/scripts/multiview_tool.py verify --dir /abs/out --expected-resolution 4k
   ```
2. **逐张看图验收 7 项指标**（详见 `batch-and-qa-gate.md`）：零脑补与固有标识保真度（**无背面绝不凭空画出背面，且商品本体原有刺绣/印花/丝印 Logo 1:1 保留不被净板误擦**）、16:9 纯白底 `#FFFFFF` 无偏黄发灰与残字水印、净身剥离彻底、实证视角比例一致非镜像、细节框真实微距不跑色、全图文字统一不加粗常规细宋体且纯白底直印无灰色胶囊底框（`--clean-anchor` 模式下展板排版层严格零文字）、无箭头标尺数字。
3. 不合格时修改对应 `spec.json` 重编译，并加 `--force-resubmit` 最多整板重试 **1 次**；最终确认 `/abs/out` 目录中仅包含合格的 `<output_name>.png` 文件后交付。

---

## 命令速查表

| 子命令 | 核心职责 | 关键产物 |
| :--- | :--- | :--- |
| `doctor` | 探测双配置源与 `gpt-image-2.6-sunburst` 连通性 | 脱敏 JSON 状态报告 |
| `scan` | 盘点单品/多商品目录 1–10 图并评分筛选 | `<work_dir>/<sku>/scan.json`、`<work_dir>/batch_manifest.json` |
| `compile-prompt` | 校验 `spec.json` 实证门禁/标签字数并渲染（支持 `--clean-anchor`） | `<work_dir>/<sku>/prompt.txt`、`<work_dir>/<sku>/compile_meta.json` |
| `generate` | 幂等异步调用 `/v1/images/edits` 并落盘 PNG（支持 `--clean-anchor`） | `<work_dir>/<sku>/submit.json`、`<out_dir>/<output_name>.png` |
| `batch` | 每批 `<=50` 默认 `50` 并发（`1..80` 自适应降速/回升，支持 `--sku-ids` / `--clean-anchor`） | `<work_dir>/batch_status.json`、`<out_dir>/<output_name>.png` |
| `verify` | 批量检验 16:9 比例、像素规格、底色与目录纯净度 | 预检通过/失败明细 JSON |
