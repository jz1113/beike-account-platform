---
name: 标题文案生成
description: 对标京东种草 SOP 与万条「人审优质」样本，结合商品参数、4 张 3:4 实拍成图与同品已生成槽位，生成去营销腔、去品牌硬广、去导购说教的真实买家种草标题、顶格排版不空行正文与安全区花字，并执行 9 层合规、时令、缺视角与同品防雷同机检自愈闭环。
when_to_use: 当需要为京东图文或京东视频 SKU 根据商品名称、参数、成图及同品兄弟槽位撰写不雷同的种草标题与正文/口播、执行违禁词与参数幻觉核验或启动自愈纠偏时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
version: 2.8.1
---

# 标题文案生成技能

依据「商品事实锚点 + 实拍成图 + 同品兄弟槽位」输出真实买家口吻的京东种草 **标题 + 正文/口播 + 安全区花字**，经 9 层合规与防雷同机检闭环放行。赛道标杆与类目要点见 [赛道公式与类目模板手册](references/category-copy-playbook.md)，字数精算、跨词连读与功效红白名单见 [违禁词替换与合规手册](references/banned-words-and-compliance.md)。

## 七条核心铁律

1. **画面可见性最高否决权（看图核参，严禁未出镜硬编）**：逐张核验成图颜色、版型、穿戴形态、配件与硬参数（如 `1.5mm`、`65g`、`1200mAh` 零错写）。商详中“一帽三戴/正反两穿/三合一拆胆/可折叠”等用法若成图未拍出，或局部图未露出主品，严禁编进正文。
2. **标题规则（`12～20` 字 · 甜区 `13～17` 字）**：
   - `12～15` 字用紧凑单句；`16～20` 字**必须**用全角中文标点（`，` `！` `：` `？`）或 `｜` 拆为前后两拍（每拍 6～10 字）。严禁 `>=16` 字零标点连句、空格断句、半角标点及句尾 `。`；
   - 以「生活体感 + 颜色/款型/材质」自然锚定，**服饰/家居/美食默认不生硬塞品牌名**（3C 型号、相机器材、IP 联名编号及同牌参数对比可按事实自然提及）；严禁“防风又轻便/透气又舒适/好看又百搭”水词；时令词严格对齐《当前发帖时令锚点》，忽略商详“26春季新品”等货盘批次词。
3. **正文与排版规则（图文 `80～250` 字 · 甜区 `125～180` 字；短视频口播 `40～68` 字 · 推荐 `52～62` 字）**：
   - 全程全角中文标点，禁连续 `>=9` 字照抄商详；所有自然段**顶格对齐（无首行缩进）**，段间严格单换行 `\n`，**严禁 `\n\n` 空行**；
   - **模式 A（穿戴/配饰/美妆/家居 Slot 1～4 默认）**：2～3 个紧凑自然口语短段，**禁用 `· 小标题｜` 分点**；第 2 段深写 **2～3 个成图真实可见细节与体感**，禁挨个罗列 `>=4` 个常规部位报菜名；
   - **模式 B（3C/户外照明工具/4 步菜谱/多件套/各品类 Slot 5）**：自然段开篇 → 2～3 条 `· 记忆锚点｜核实参数 + 体感`（单条一行） → 自然收尾；
   - **反八股与去营销/导购腔**：禁用“XX最怕/最烦…”苦情开头、穿戴品控报告腔（`扛风/不透寒/布料压手/走线密实/辨识度高` 与服饰硬拗“XX实测”）、脑补未出镜细节（未戴帽禁写戴上有型、无特写禁编魔术贴或塞手机）、客服导购尾巴（除 Slot 5 外禁报身高体重选码/拍大一码/湿布擦净/都能兼顾/套上就走）及营销套话（`姐妹/宝子/集美/按头安利/闭眼冲/轻到没存在感/行头瞬间/焊在身上/氛围感拉满/神器`）。
4. **类目与品牌红线**：内衣、蓝帽保健品、国药准字药品、一二三类医疗器械全面停做；**Apple 六禁令**（禁他牌同框/跨品牌对比/未发新品预测/切边遮挡）；`3C 摄影` 必注器材+光圈；`商超菜谱` 必齐 4 步及分量/时长；`生鲜/食品` 禁医疗保健功效；`宠物食品` 仅可写商详营养消化表现（禁治病）。
5. **缺视角与素面/Logo 锁**：`has_back=false` 且成图无背面时，**严禁编造后背印花/字母/剪裁/贴袋/Logo**；`has_side=false` 且无侧面实证时禁编未见侧面；`plain_surface_locked=true` 时严禁编造胸标/刺绣/印花；有 `logo_fact`（含 `商品文字：...`）时仅按实证字面呼应。
6. **同 SKU 防雷同锁（第 9 层机检）**：同 SKU 多篇依据 `sibling_posts` 与 `slot_index (1..5)` 正交轮转切角（1 痛点体感 → 2 场景色搭 → 3 材质工艺 → 4 动态多穿 → 5 尺码选型），拦截前 5 字相同、标题 2-gram 相似度 `>0.45` 或首句 3-gram 相似度 `>0.50`。
7. **结构化输出契约**：严禁输出 JSON 之外的任何 Markdown 文字，具体 JSON 字段以本次任务指令为准：
   - **图文模式**：`{"title","alt_titles","body_text","overlay_headline","overlay_tags"}`（主花字 `6～12` 字，标签 `2～3` 条各 `4～8` 字）；
   - **15 秒短视频（`biz_mode="video_15s"`）**：`{"title","voiceover_segments","voiceover_text","overlay_badges"}`（人声口播 `40～68` 字推荐 `52～62` 字，三段总长控制在 `14.6s` 内收声；`audio_mode="ambient_bgm"` 跳过口播字数下限；`remux_relaxed_length=true` 时 `6～11` 字短标题降级为 `WARN`）。

---

### 4. 机器终检与自动修复闭环（`lint-json`）
```bash
cat pipeline_post.json | python3 -B ~/.gemini/config/skills/jd-seed-copywriting/scripts/jd_copy_lint.py lint-json --json-stdin
```
返回 `FAIL`（退出码 `2`）时按 `auto_fix_prompt`、`errors`、`fixes` 定向重写（最多 2 次）至 `PASS`。

---

## 五步标准作业流程

1. **图组预检与视觉盘点**：运行 `inspect-images`（确认 `3～20` 张 `3:4` ≥1080P）并逐张核查颜色、款式、件数、Logo、顺序及安全区留白：
   ```bash
   python3 -B ~/.gemini/config/skills/jd-seed-copywriting/scripts/jd_copy_lint.py inspect-images --dir "/path/to/generated_images"
   ```
2. **锁定 SKU 事实与时效**：提取硬规格数值、版本属性、备案功效，过滤过期大促与错季词。
3. **匹配赛道与 5 方向矩阵**：查阅 `references/category-copy-playbook.md` 分配单篇赛道或同品 5 槽位正交切角（`Dir-1..5`）。
4. **创作 3 标题 + 1 正文 + 花字**：严格按七条核心铁律与 `references/banned-words-and-compliance.md` 撰写。
5. **机检闭环**：
   ```bash
   # 单篇校验
   python3 -B ~/.gemini/config/skills/jd-seed-copywriting/scripts/jd_copy_lint.py lint \
     --title "标题" --body "正文" --overlay "花字" --product-name "品名" --spec-text "参数" --category "类目"
   # 同品批量防撞校验（含 posts 数组）
   python3 -B ~/.gemini/config/skills/jd-seed-copywriting/scripts/jd_copy_lint.py batch-lint --json-file "./sku_batch_posts.json"
   ```
   遇 `conditional_filing_words`（如“美白/抗皱”）须核对商详备案后保留或替换；直至输出 `"status": "PASS"`。

## 最终交付格式规范

每篇交付包含：1) 组图与事实核查摘要；2) 主推 + 2 备选标题（含字数与切角）；3) 正文纯文本（附有效字数）；4) 安全区花字建议；5) `jd_copy_lint.py` 返回的 `PASS` 合规报告。

## 配套资源清单

- **运行时 Prompt 模板（`resources/`）**：`user_prompt_template.md`、`graphic_system_role_suffix.md`、`graphic_body_narrative_rule.md`、`graphic_body_bullet_rule.md`、`video_system_role_suffix.md`、`video_user_prompt_template.md`、`assist_plan_directions_sys.md`、`assist_draft_copy_sys.md`、`assist_draft_merged_sys.md`、`assist_audit_review_sys.md`
- **分层违禁词库**：`resources/jd_banned_lexicon.json`
- **合规机检与自愈脚本**：`scripts/jd_copy_lint.py`
