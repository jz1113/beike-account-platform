请对照上传的 4 张 3:4 成图（01～04）、《已核实视觉与时令约束》与《商品事实锚点》，按分配的第 {{slot_index}} 槽位方向撰写 1 篇真实买家口吻的京东种草图文。

【创作方向（Slot {{slot_index}}）】{{arch_code}}（{{arch_name}}）
- 标题公式：{{title_angle}}
- 正文重点：{{copy_focus}}
- {{back_constraint}}
{{season_context}}
{{visual_facts_context}}
{{sibling_dedup_context}}
- 【开篇防雷同轮换】：严禁多篇套用“十二月初/初冬林间/周末在林间步道…”固定起手，请依当前槽位与 4 张成图真实线索在「图内具体景物光线 / 上身第一直观体感 / 细节做工微距 / 色彩穿搭反差」间自然轮换，并严格遵循「看图核参、去品牌硬广、去营销导购腔、顶格单换行不空行」总纲铁律。

{{fact_text}}

【输出 JSON 格式】
1. `title`：12～20 字（甜区 13～17 字；12～15 字单句，16～20 字必用全角中文标点或 `｜` 拆双分句，禁空格断句与句尾句号）。
2. `alt_titles`：2 个风格正交备选标题（1 个单句式 12～15 字 + 1 个双分句式 16～19 字）。
{{body_structure_rule}}
4. `overlay_headline`：6～12 字封面主花字；`overlay_tags`：2～3 个 4～8 字卖点短标签。

请严格只输出纯 JSON 对象：
{"title":"","alt_titles":["",""],"body_text":"","overlay_headline":"","overlay_tags":["",""]}
