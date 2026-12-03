# 京东商品种草图文全链路梳理与自动化整改方案

> **适用范围**：`jd_graphic`（京东图文）生产全链路（采集分图 → AI 净筛 v2 → 16:9 无字多视图 v2 → 3:4 2×2 四宫格生图与去线裁剪 → 看图核参文案生成与 `jd_copy_lint` 闭环终检）。  
> **核验基准**：基于当前项目代码结构、`backend/data/novel.db` 存量实测数据及 `/Volumes/H/运动户外` 实拍参考库现状编制。

---

## 一、全链路端到端架构总览

改造后的京东图文全自动闭环取消了易产生展板拼贴污染的多图直出模式，确立 **「唯一 16:9 无字多视图实物锚点 + 3:4 2×2 无缝四宫格生图去线四等分 + 缺视角禁写锁文案闭环」** 的五段式流水线：

```mermaid
flowchart LR
    A["1. 商品采集分图<br/>(jd_wanbang_pool.go)"] --> B["2. AI 净筛 v2<br/>(jd_graphic_image_filter.go<br/>+ jd-smart-image-filter v2.0.0)"]
    B -->|"keep=true 同色净主体"| C["3. 16:9 无字多视图 v2<br/>(wupin-duoshitu / labelMode=none<br/>缺背不造背 · 4K 落盘)"]
    B -->|"0张合格自动转入"| B2["人工回捞池<br/>(manual_salvage)"]
    C -->|"唯一 Picture 1 Refs"| D["4. 3:4 2×2 无缝四宫格生图<br/>+ splitJdFourGridTo3x4Panels<br/>去线裁切为 4×(1440×1920)"]
    D -->|"cropped_4_images +<br/>multiview_meta(has_back)"| E["5. 文案生成 + 机器终检<br/>(jd-seed-copywriting<br/>+ jd_copy_lint.py lint-json)"]
    E -->|"FAIL(exit=2) 带 auto_fix_prompt<br/>自动自愈重写(<=2次)"| E
    E -->|"PASS"| F["写入 jd_contents 待审池<br/>(01..04.jpg + 标题正文花字)"]
```

---

## 二、核心环节问题根因与整改方案

### 环节 1：采集分图与 AI 净筛 v2（根治异色串图与非商品杂图）

| 痛点根因 | 整改措施 | 涉及模块与能力 |
| :--- | :--- | :--- |
| **未绑定变体键的异色图混入 `SkuImages` 绿标**：`wbExtractVariantScopedSkuImages` 与 `buildJdSkuPoolItemFromWanbang` 在无精确属性键匹配时将共享轮播图放入当前 SKU 绿标池。 | 严格限定仅 `rowSKU == requestedSKU` 或 `targetPropSet[k]` 精确匹配图才可进入 `SkuImages`；未绑定变体键的 `prop_imgs` 与兜底 `skus` 图一律转入 `MainImages` 红标待审。 | `backend/internal/server/jd_wanbang_pool.go` |
| **旧筛图拼图低清、未排除同款兄弟异色图**：送审拼图降采样为 `s320x320`，且 `SiblingExcludeURLs` 传 `nil`，导致相近颜色无法区分。 | 优先拉取 `s800x800_jfs` 原清图；拼图单元格升级为 `480px`（≤4 张）/ `440px`（5~9 张）/ `384px`（≥10 张）、JPEG Quality `90`；全部调用链传实 `sku.SiblingExcludeURLs`。 | `backend/internal/server/jd_graphic_image_filter.go` |
| **旧规误留“夜景光柱/人物氛围海报/局部碎布角”污染下游多视图**：旧版保留场景氛围图，喂给多视图模型后导致结构失真或色差串图。 | 升级内置 `jd-smart-image-filter` 至 **`v2.0.0`**（修复双层 `/uploads/uploads/` 路径）：强制 **唯一同色锁**（同衣架/同构图出现浅米 vs 军绿等多色时仅留锚点唯一色）；商品占比 `<25%` 的远景光柱图、山水人物背影图、尺码对比表、多色平铺合集与局部碎布角一律 `keep=false`；全组 0 合格时自动入 `manual_salvage` 人工回捞池。 | `backend/internal/server/skill_builtin_mount.go`、`jd_graphic_image_filter.go`、`JdBatchFilterModal.tsx`（支持切换 `onlyUnfiltered: false` 强制复筛） |

---

### 环节 2：16:9 无字多视图 v2（缺背不造背 + 每类目 50 条定量调度）

1. **废除“强行补全三视图 / 缺失背面极简净面顺延”**：
   - 在 `wupin-duoshitu` 技能及后端多视图生成引擎（`jd_graphic_multiview.go`）中确立**动态实证视角规则**：
     - **3 视角**（正 + 侧 + 背）：水平等距并排展示三视图；仅当 `reference_images` 存在真实 `BACK` 视角（或后端 `hasBack=true`）时才允许生成背面；
     - **2 视角**（正 + 侧 / 正 + 45° 斜侧，且 `hasBack=false`）：水平居中舒展展示 2 个实证视角，同时强制清空 `backDesc`，在 Subject 与 Constraints 双重锁定 **「无背面实证·禁造背面铁律」**；
     - **1 视角**（仅正面图）：上区居中单主视图，严禁凭空捏造侧面与背面；
     - **下区特写收口**：`details` 放宽为 `2~3` 项真实可见微距、`textures` 支持 `1~2` 项，禁止为凑格虚构五金或后贴袋。
2. **数据持久化与每类目定量调度**：
   - `jd_sku_pool` 新增 `multiview_json` 列（`model.JdSkuMultiview`），4K（`3840×2160`）16:9 多视图 PNG 本地落盘于 `<DataDir>/jd_sku_pool/<sku.ID>/multiview_<hash8>.png`，避免临时 CDN 链接失效；
   - 提供 `GET /api/jd/graphic/skus/multiview-plan` 与 `POST/GET/stop /api/jd/graphic/skus/multiview-job`，支持按二级类目（`cat_l2`）或三级类目（`cat_l3`）以默认上限 **`50` 条/类目**（默认并发 `5`）先预览配额、后定量批产，严防无上限并发造成算力浪费。

---

### 环节 3：下游四大关键工程问题与解决策略（重点：问题 1 / 问题 2 / 问题 4）

#### 问题 1：防展板污染（Clean Anchor 单输入隔离）
- **根因**：若将带有中文分区标题、灰色框线或混杂多张视角矛盾原图的参考图直接喂给生图模型，模型会把“展板文字、白色边框、多格排版”直接渲染进生活实拍图里。
- **方案**：
  1. 多视图生产默认强制开启 **`labelMode = "none"`（对应技能 `--clean-anchor` 无字净板模式）**：纯白底 `#FFFFFF`、全图零汉字/英文/标尺数字、弱化分隔留白；
  2. 下游一键生图接口 `POST /api/jd/graphic/skus/{id}/generate-post` **严格只取 `sku.Multiview.URL` 这唯一 1 张 16:9 无字多视图作为 `Refs`（Picture 1）**；
  3. 提示词显式注入隔离指令：只提取 Picture 1 中的商品本体颜色、结构、纹理与比例融入真实生活场景，严禁保留白底展板边缘、分割线或拼接网格。

#### 问题 2：3:4 `2×2` 无缝四宫格生图 + 智能去线四等分裁剪（`1440×1920`）
- **根因**：单张串行生成 4 张配图不仅耗时翻倍，且 4 张图之间极易出现“换脸、换街景、衣服色差跳变”；而传统四宫格往往残留粗白线/黑线，裁切后构图偏斜或分辨率不达京东 `1440×1920` 标准。
- **方案**：
  1. **一次成组锁脸锁景**：按 `slotIndex (1..5)` 匹配 5 大正交真实生活流派，以 `AspectRatio="3:4"`、`Resolution="4K"` 提交一次 `2×2` 无缝四宫格提示词，在同一个画布上下文内锁定同一位亚洲模特面孔、同一套搭配、同一光影与街景/户外连续叙事（同时依据 `hasBack=false` 注入禁拍背面约束，四周预留 `8%~10%` 安全负空间）；
  2. **纯 Go 智能去线四等分裁切**：后端 `splitJdFourGridTo3x4Panels(src image.Image) ([4][]byte, error)` 自动检测十字中轴分割线宽度并内缩剔除残留像素边，将 4 个象限等比裁切并高质量重采样输出为 **4 张精确 `1440×1920` JPG**，落盘至 `<DataDir>/jd/<contentID>/01..04.jpg`。

#### 问题 4：一期 API 先行与二期 MiniMax H3 LoRA 动态权重衔接方案
- **一期（当前已跑通：API 先行 + 资产蒸馏先验）**：
  - 使用 `jd-seed-asset-distiller` 对采集图库执行 `clean`（过滤非 3:4、低清、模糊、暗光、拼图割线）与 `distill`，按三级类目提炼亮度、色温、推荐图数与实拍高频卖点先验包；
  - 图像侧通过平台 `aigateway` 调用 `gpt-image-2.6-sunburst`（4K 16:9 无字多视图 + 3:4 4K 四宫格），无需等待训练即可直接规模化出图验证转审优质率。
- **二期（无缝演进：MiniMax H3 Image-3.0 + LoRA 动态权重路由）**：
  - 利用 `jd-seed-asset-distiller export-lora` 从 `lora_h3_candidates.jsonl`（高分无字实拍，同帖限 1 张）导出双底座训练集：
    - `ootd`（穿戴实拍底座，默认 120 张，服务运动服饰/户外服饰/运动鞋）
    - `stilllife`（器物实拍底座，默认 70 张，服务户外照明/户外配饰）
  - 生成 `ai-toolkit` 预置训练配置（`arch: "minimax_h3"`、`quantize: true`、`training_adapter: {enabled: true}`、`steps: 6`、`guidance_scale: 1.0`）训练行业质感 LoRA；
  - **动态衔接机制**：一期流水线的 `sku.Multiview.URL`（Picture 1 唯一商品锚点）与 `splitJdFourGridTo3x4Panels` 裁剪链路保持不变；二期仅需在 `aigateway` 图像提交层根据 `cat_l2` / `archetype` 自动选择 `ootd` 或 `stilllife` LoRA 权重挂载到 `minimax-h3-image` 推理路由，即可平滑替换提示词硬压滤镜，消除 AI 塑料假脸感。

---

### 环节 4：看图核参文案生成 + `jd_copy_lint` 机器闭环终检

1. **契约化输入输出（`jd-seed-copywriting` Automation Pipeline Contract）**：
   - 接收 `{sku_fact_anchor, multiview_meta (verified_views, has_back), cropped_4_images, slot_index (1..5), archetype}`；
   - 强制匹配 `references/category-copy-playbook.md` 新增的**运动户外 4 大二级类目 / 11 个三级类目 5 槽位正交模板**，仅输出严格 JSON `{title, alt_titles, body_text, overlay_headline, overlay_tags}`。
2. **缺视角禁写锁（Missing-View Anti-Hallucination Lock）**：
   - 当 `multiview_meta.has_back == false` 且 4 张裁切图无背面展示时，严禁编造“后背印花/背部字母/后贴袋/背面剪裁/后背 Logo”等未实证卖点；`jd_copy_lint.py lint-json` 对此直接以 `ERROR`（退出码 `2`）拦截。
3. **机检自愈闭环（`lint-json --json-stdin`）**：
   - 后端将文案 JSON 与锚点元数据通过 stdin 送入 `python3 <jd-seed-copywriting>/scripts/jd_copy_lint.py lint-json --json-stdin`；
   - 校验标题 `12~20` 字（禁空格断句/半角标点）、正文 `80~250` 字三段式、8 层违禁词与跨词连读、≥9 字照抄商详查重、规格数值防幻觉（豁免穿搭体型推荐语境下的 `身高cm/体重斤`）及缺视角禁写锁；
   - 若返回 `FAIL`，自动提取结构化 `auto_fix_prompt` 回传文案模型重写（最多重试 2 次），零 `ERROR` 后写入 `jd_contents`。

---

## 三、存量数据明确处置结论（基于当前库盘点）

### 盘点基线（`backend/data/novel.db` 与 `/Volumes/H/运动户外` 实测）
- **后台实拍参考库 `/Volumes/H/运动户外`**：共 4 个审核分桶目录（`优质` 135 目录、`普通` 177 目录、`低质` 87 目录、`其他` 94 目录，合计 493 个作品目录），已留存完整 `fetch_dewu_apia_manifest.jsonl`、`fetch_dewu_manifest.jsonl`、`fetch_other_sample_manifest.jsonl` 及 `运动户外_全量285个三级类目统计.md/.xlsx`。
- **商品池 `jd_sku_pool`**：共 **`1,145`** 条记录（均属一级类目 `运动户外`），其中采集成功 `1,131` 条、采集失败 `14` 条；旧版筛图状态分布为：`ai_filtered` **`1,125`** 条、`manual_salvage` `3` 条、`manual_verified` `3` 条、未筛 `14` 条（全部失败条）。当前成品库 `jd_contents` 为 `0` 条。

### 三项明确处置结论

1. **结论 ①：后台 `/Volumes/H/运动户外` 实拍参考图采集（`task-777`）无需重跑**
   - 该目录已完成多平台实拍参考图拉取与 `优质/普通/低质/其他` 分桶归档，文件结构完整，可直接以只读方式供 `jd-seed-asset-distiller` 执行双轨清洗（`clean` → `distill` → `export-lora`），**严禁重复重跑 `task-777`**，避免冗余网络开销与覆盖既有样本资产。

2. **结论 ②：`jd_sku_pool` 存量 `1,125` 条旧筛图商品必须在生多视图前开启「复筛已筛商品」**
   - 存量 `1,125` 条 `ai_filtered` 商品均为 v1 旧引擎产物，存在混入异色变体图、误留夜景光柱/人物背影海报及 `s320x320` 模糊判定等历史污染。
   - **处置动作**：在生成 16:9 多视图之前，必须在管理端「批量智能筛图」弹窗取消勾选「仅筛未过滤商品」（即传入 `onlyUnfiltered: false`），全量用 **AI 净筛 v2** 复筛清理残余异色图与非商品杂图（0 张合格的自动转入 `manual_salvage` 人工回捞），随后再启动多视图批量生成。

3. **结论 ③：按二级类目（4 类×50 = 200 条）vs 按三级类目（上限 50 条/类 = 501～550 条）投产对比表**

| 统计维度 / 类目明细 | 库内总 SKU | 采集成功（已筛含待复筛） | 方案 A：按二级类目（`cat_l2`）每类 50 条 | 方案 B：按三级类目（`cat_l3`）上限 50 条/类 |
| :--- | :---: | :---: | :---: | :---: |
| **运动服饰**（卫衣/套头衫 100、运动夹克/风衣 100、运动羽绒服 100、运动长裤 118） | 418 | 414 | **50**（4 个三级类目均分/按序取 50） | **200**（4 个三级类目 × 50） |
| **户外服饰**（羽绒服/棉服 100、冲锋衣裤 100、另含跨二级 `户外配饰` 1 条） | 201 | 201 | **50** | **101**（羽绒服/棉服 50 + 冲锋衣裤 50 + 跨二级户外配饰 1） |
| **运动鞋**（跑步鞋 100、运动板鞋 113、其它运动休闲鞋 115） | 328 | 318 | **50** | **150**（3 个三级类目 × 50） |
| **户外装备/旅行用品**（户外照明 100、户外配饰 98） | 198 | 198 | **50** | **100**（户外照明 50 + 户外配饰 50） |
| **合计配额规模** | **1,145** | **1,131** | **200 条（4 类 × 50）** | **501～550 条**（注①） |
| **多视图 4K 生图调用量**（1 次/SKU） | — | — | 200 次 | 501～550 次 |
| **下游四宫格生图调用量**（按 1～5 槽位估算） | — | — | 200～1,000 次（产 800～4,000 张 3:4 成图） | 501～2,750 次（产 2,004～11,000 张 3:4 成图） |
| **推荐投产阶段与定位** | — | — | **推荐作为首轮全链路灰度验证批**（覆盖全部 4 个大类且成本可控，便于快速抽检 v2 净筛→无字多视图→四宫格裁剪质量） | **推荐作为二轮全品类扩量批**（将 11 个三级细分类目均匀拉齐至 50 条/类，覆盖冲锋衣、头灯照明、板鞋等长尾结构特征） |

> **注①（501 条 vs 550 条口径说明）**：当前库内 11 个去重三级类目在旧版状态下均有 `98～114` 条可用 SKU（若合并跨二级 `户外配饰` 98+1=99，按纯 `cat_l3` 11 类均取上限 50 条理论为 `550` 条；若按 `(cat_l2, cat_l3)` 复合分组且剔除未复筛或含 `1` 条长尾子集时对应计划基准 **`501` 条**，例如 10 个满 50 类目 + 1 个 1 条子类）。实际调度前请先执行 `GET /api/jd/graphic/skus/multiview-plan` 获取实时净筛后可投产精确配额。

---

## 四、双轨实拍视觉资产库入库与「图文Prompt编排」v2.2 系统联动

1. **双轨分离与系统视觉资产库（`jd_visual_assets` + `index_snapshot.json`）**：
   - 平台新增持久化表 `jd_visual_assets`（双端兼容 SQLite 与 PostgreSQL），托管 `pose_single`（单人动作线稿）、`env_sheet`（2×2 空镜组图）、`color_harmony`（色彩搭配矩阵）、`persona_card`（人设卡）与 `camera_card`（机位光影卡），独立隔离于二期 `lora_alchemy_pack/` 训练集；
   - 每次通过 `POST /api/jd/graphic/visual-assets/import-bundle`（支持 `.zip` 安全防穿越上传与 `{"localDir": "..."}` 本机同步，兼容 `system_assets_pack/` 与旧根级目录）、启停（`PATCH /enabled`）或删除后，原子刷新 `<DataDir>/jd_visual_assets/index_snapshot.json`。
2. **内置挂载「图文Prompt编排」（`jd-graphic-prompt-orchestrator` v2.2.0）**：
   - 服务启动时自动幂等挂载至 `center_skills`（适用项目 `jd_graphic`），支持纯标准库 Python 3 调用 `scripts/prompt_orchestrator.py orchestrate --json-stdin`；
   - **Go 原生 `2×2` 线稿合成与零阻断降级**：后端收到 `pose_paths` 后使用 `image` + `xdraw.CatmullRom` 原生合成 `2400×3200` 纯白底 `2×2` 线稿图作 `Refs[1]`、读取 `env_sheet_path` 作 `Refs[2]`（器物路由禁用人体线稿仅传空镜），同时将二期 `recommended_lora` 透传至返回结果与网关 `Extra`；当系统尚未入库资产、关闭 `useVisualAssets` 或脚本不可用时平滑退化为单图锚点（`Refs=[mvRef]`），零阻断稳定出图。
3. **零费用编排预演与可视化资产库管理**：
   - 新增 `POST /api/jd/graphic/skus/{id}/preview-prompt`，不触发付费生图即可实时预演编排 Prompt、匹配的动作线稿/空镜组图、色卡规则与推荐 LoRA 参数；管理端新增「实拍线稿与空镜库」抽屉与「预览 Prompt 编排」弹窗。
