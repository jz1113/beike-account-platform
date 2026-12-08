请为以下京东商品生成 14～15 秒竖版种草视频的标题、口播分段与安全区卖点花字。
- 当前槽位：{{slot_index}}（方向：{{direction_tag}}）
- 配音模式：{{audio_mode}}
{{season_context}}
- {{back_rule}}
{{visual_facts_context}}
{{sibling_hint}}
- 商品事实锚点：
{{fact_text}}

【严格输出 JSON 格式】
{
  "title": "12～20字真实种草标题（16～20字必用中文标点或｜拆双分句，去品牌硬广）",
  "voiceover_segments": [
    {"slot": "0-3.5s", "text": "前3秒生活体感钩子（12～18字）"},
    {"slot": "3.5-10s", "text": "画面可见核心卖点与真实穿戴感受（22～28字）"},
    {"slot": "10-14.6s", "text": "自然留用感受收尾（14～18字）"}
  ],
  "voiceover_text": "上述三段拼接后的完整口播稿（严格 52～62 个汉字，禁'哈喽/家人们/左下角小黄车'等叫卖词）",
  "overlay_badges": ["4～8字卖点短签1", "4～8字卖点短签2"]
}
