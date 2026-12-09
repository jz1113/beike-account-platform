---
name: 标题文案生成
description: 对标京东种草 SOP 与万条「人审优质」样本，结合商品参数、4 张 3:4 实拍成图与同品已生成槽位，生成去营销腔、去品牌硬广、去导购说教的真实买家种草标题、顶格排版不空行正文与安全区花字，并执行 9 层合规、时令、缺视角与同品防雷同机检自愈闭环。
when_to_use: 当需要为京东图文 SKU 根据商品名称、参数、3:4 成图及同品兄弟槽位撰写不雷同的种草标题与正文、执行违禁词与参数幻觉核验或启动自愈纠偏时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
version: 2.8.0
---

# 标题文案生成技能

依据「商品名称 + 商详规格 + 4 张成图 + 同品兄弟槽位」输出京东种草 **标题 + 正文 + 安全区花字**，经 [jd_copy_lint.py](scripts/jd_copy_lint.py) 与 [jd_banned_lexicon.json](resources/jd_banned_lexicon.json) 机检闭环放行。

## 核心铁律

1. **画面可见性最高否决权（看图核参，严禁未出镜硬编）**：先逐张核验成图颜色、版型、穿戴形态、配件与参数（如 `1.5mm`、`65g`、`1200mAh` 数值零错写）。商详中“一帽三戴/正反两穿/三合一拆胆/可折叠”等用法若成图未拍出，或局部图未露出主品，严禁编进实测正文。
2. **标题规则（`12～20` 字 · 甜区 `13～17` 字）**：
   - **断句**：`12～15` 字用单句；`16～20` 字**必须**用全角中文标点（`，` `！` `：` `？`）或 `｜` 拆为前后两拍（每拍 6～10 字）。禁用 `>=16` 字零标点长句、中文间空格断句、半角标点及句尾 `。`；
   - **锚点与时令**：用「颜色/款型/材质 + 生活体感」（如 `翻衣柜总抓这一件，黑三合一真省心`），**严禁生硬塞入品牌名或“穿这件XX防风又轻便/透气又舒适/好看又百搭”水词**；时间词严格对齐《当前发帖时令锚点》，忽略商详“26春季新品”等货盘批次词。
3. **正文规则（`80～250` 字 · 甜区 `125～180` 字）**：
   - **排版**：全程中文标点，禁连续 `>=9` 字照抄商详；所有自然段**顶格无首行缩进**，段间单换行 `\n` **严禁 `\n\n` 空行**；
   - **模式 A（穿戴/配饰/美妆/家居 Slot 1～4 默认）**：写成 2～3 个紧凑自然口语短段，**禁用 `· 小标题｜` 分点**；第 2 段深写 **2～3 个成图真实可见细节与体感**，**禁挨个罗列 `>=4` 个常规部位报菜名**；
   - **模式 B（3C/户外照明工具/4 步菜谱/多件套/各品类 Slot 5）**：自然段开篇 → 2～3 条 `· 记忆锚点｜核实参数 + 体感`（单条一行） → 自然收尾；
   - **反八股与去导购腔**：禁用“XX最怕/最烦…”苦情开头、品控广告腔（`实测/扛风/不透寒/布料压手/走线密实/辨识度高`）、脑补未出镜配件（未戴帽禁写“戴上有型”、无袖口特写禁写“魔术贴”、未拍塞手机禁写“装手机不担心掉”）、客服导购收尾（除 Slot 5 外禁“175选L码/拍大一码/湿布一擦就净/都能兼顾/套上就走”）及营销套话（`姐妹/宝子/集美/按头安利/闭眼冲/轻到没存在感/行头瞬间/焊在身上/氛围感拉满/神器`）。
4. **类目与品牌红线**：内衣、蓝帽保健品、国药准字药品、一二三类医疗器械全面停做；**Apple 六禁令**（禁他牌同框/跨品牌对比/未发新品预测）；`3C 摄影` 必注器材+光圈；`商超菜谱` 必齐 4 步及分量/时长；`生鲜/食品` 禁医疗保健功效；`宠物食品` 仅可写商详营养表现（禁治病）。
5. **缺视角与素面/Logo 锁**：`multiview_meta.has_back=false` 且 4 切图无背面时，**严禁编造后背印花/字母/剪裁/贴袋/Logo**；`has_side=false` 且无侧面实证时禁编未见侧面；`plain_surface_locked=true` 时严禁编造胸标/刺绣/印花；有 `logo_fact`（含 `商品文字：...`）时仅按实证字面呼应。
6. **同 SKU 防雷同锁（第 9 层机检）**：同 SKU 多篇依据 `sibling_posts` 与 `slot_index (1..5)` 轮转切角（1 痛点 → 2 场景色搭 → 3 面料材质 → 4 动态多穿 → 5 尺码选型），拦截前 5 字相同、标题 2-gram 相似度 `>0.45` 或首句 3-gram 相似度 `>0.50`。
7. **机检放行**：所有产出必须通过 `jd_copy_lint.py` 返回 `PASS`（零 `ERROR`）方可交付。

---

## 全自动流水线模式

### 1. 机器输入契约（JSON Input）
```json
{
  "sku_fact_anchor": {
    "sku_id": "100012345678",
    "sku_name": "商品分配表名称",
    "collected_title": "商详采集标题",
    "brand": "品牌名",
    "cat_l1": "运动户外",
    "cat_l2": "运动服饰",
    "cat_l3": "卫衣/套头衫",
    "price": 199.0,
    "props": {"面料": "棉65% 聚酯纤维35%", "克重": "320g"}
  },
  "multiview_meta": {"verified_views": ["front", "side"], "has_back": false},
  "cropped_4_images": ["/abs/path/01.jpg", "/abs/path/02.jpg", "/abs/path/03.jpg", "/abs/path/04.jpg"],
  "slot_index": 1,
  "archetype": "户外街拍实测"
}
```
> `sku_fact_anchor` 兼容后端 `buildJdSkuFactAnchorText` 纯文本；`slot_index (1..5)` 与行业细则见 [赛道公式与类目模板手册](references/category-copy-playbook.md)，违禁词与功效红白名单见 [违禁词替换与合规手册](references/banned-words-and-compliance.md)。

### 2. 正反实战标杆（黑色三合一冲锋衣）
- **❌ 禁止（营销/导购/空行/硬塞品牌）**：
  - 标题：`拉链拉到顶，JEEP黑冲锋衣不透山口风`
  - 正文：`外壳布料厚实压手……走线密实不毛糙，辨识度很高……L码175上下穿正合身，想叠抓绒建议拍大一码；外壳脏了湿布一擦就干净……`
- **✅ 标杆（16 字双分句标题 + 174 字顶格三段无空行，实战同 SKU 禁复用同起手句）**：
  - 标题：`翻衣柜总抓这一件，黑三合一真省心`
  ```text
  周末去山里徒步，出门懒得琢磨穿搭随手抓了这件黑三合一配深灰长裤。本意只图耐脏省心，一降温反而成了挂在玄关常穿出门的一件。
  起风把里头的黑抓绒扣上，立领拉起来刚好护住脖子；白天走暖了拆掉内胆单穿外壳也轻快。哑光黑面耐看稳当，胸口小小白色字母标加左袖魔术贴，两个竖拉链兜随手揣手机正好。
  整件上身挺利落，黑白灰怎么搭都很顺眼，算这阵留用率很高的一件外套了。
  ```
  > 抓绒帽等单穿戴品切忌“最怕…”八股开头、硬套 `· 小标题｜`、强塞未出镜的“拉低护耳/当围脖套”或“姐妹都能用/套上就走”。

### 3. 机器输出契约（Strict JSON Output）
严禁输出 JSON 之外的任何 Markdown 文字：
```json
{
  "title": "12～20字主推合规标题",
  "alt_titles": ["12～15字单句备选", "16～19字双分句备选"],
  "body_text": "80～250字正文（甜区125～180字；顶格无缩进，段间\\n不空行）",
  "overlay_headline": "6～12字封面安全区主花字",
  "overlay_tags": ["4～8字标签1", "4～8字标签2"]
}
```

#### 3.1 15 秒短视频口播校验契约（`biz_mode="video_15s"`）
- 未传 `body_text`/`body` 时读取 `voiceover_text`；
- 人声口播模式（`audio_mode != "ambient_bgm"`）：校验 `voiceover_text` 为 **`40～68` 字**（推荐 `52～62` 字）且含中文标点，不限图文分段；
- `audio_mode="ambient_bgm"` 跳过口播字数下限；加传 `remux_relaxed_length: true` 时短标题 `6～11` 字降级为 `WARN`。

### 4. 机器终检与自动修复闭环（`lint-json`）
```bash
cat pipeline_post.json | python3 ~/.gemini/config/skills/jd-seed-copywriting/scripts/jd_copy_lint.py lint-json --json-stdin
```
返回 `FAIL`（退出码 `2`）时按 `auto_fix_prompt`、`errors`、`fixes` 定向重写（最多 2 次）至 `PASS`。

---

## 五步标准作业流程

1. **图组预检与视觉盘点**：运行 `inspect-images`（确认 `3～20` 张 `3:4` ≥1080P）并用 `read_file` 逐张核查颜色、款式、件数、Logo、顺序及安全区留白，图片踩雷先告警返修：
   ```bash
   python3 ~/.gemini/config/skills/jd-seed-copywriting/scripts/jd_copy_lint.py inspect-images --dir "/path/to/generated_images"
   ```
2. **锁定 SKU 事实与时效**：提取硬规格数值、版本属性、备案功效，过滤过期大促与错季词。
3. **匹配赛道与 5 方向矩阵**：查阅 [category-copy-playbook.md](references/category-copy-playbook.md) 分配单篇赛道或同品 5 槽位正交切角（`Dir-1..5`）。
4. **创作 3 标题 + 1 正文 + 花字**：严格按「核心铁律」与 [banned-words-and-compliance.md](references/banned-words-and-compliance.md) 撰写（封面花字 `6～12` 字 + `2～3` 条 `4～8` 字标签）。
5. **机检闭环**：
   ```bash
   # 单篇校验
   python3 ~/.gemini/config/skills/jd-seed-copywriting/scripts/jd_copy_lint.py lint \
     --title "标题" --body "正文" --overlay "花字" --product-name "品名" --spec-text "参数" --category "类目"
   # 同品批量防撞校验（含 posts 数组）
   python3 ~/.gemini/config/skills/jd-seed-copywriting/scripts/jd_copy_lint.py batch-lint --json-file "./sku_batch_posts.json"
   ```
   遇 `conditional_filing_words`（如“美白/抗皱”）须提示用户核对商详备案后保留或替换；直至输出 `"status": "PASS"`。

## 最终交付格式规范

每篇交付包含：
1. **组图与事实核查摘要**（张数/尺寸校验 + 锁死参数 + 图片告警）；
2. **主推 + 2 备选标题**（含字数与切角说明）；
3. **正文纯文本**（附有效字数）；
4. **安全区花字建议**（`--headline` 与 `--tags`）；
5. **合规质检报告**（`jd_copy_lint.py` 返回的 `PASS` 明细）。

## 配套资源清单

- **运行时 Prompt 模板（`resources/`）**：`user_prompt_template.md`、`graphic_system_role_suffix.md`、`graphic_body_narrative_rule.md`、`graphic_body_bullet_rule.md`、`video_system_role_suffix.md`、`video_user_prompt_template.md`、`assist_plan_directions_sys.md`、`assist_draft_copy_sys.md`、`assist_draft_merged_sys.md`、`assist_audit_review_sys.md`
- **分层违禁词库**：`resources/jd_banned_lexicon.json`
- **合规机检与自愈脚本**：`scripts/jd_copy_lint.py`
