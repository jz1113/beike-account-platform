---
name: 视频Prompt编排
description: 面向京东种草视频（jd_video）与贝壳 AIGC 平台的纯标准库视频编排技能，实现全行业 6 部位域路由、9:16 实景定妆首镜（底部 20% 小黄车避让）→ MAGI-2 15s 5 槽位差异化三段式时间轴、纯素面/固有文字硬锁、缺背禁转、闭唇画外音锁与同 SKU 人设/场景/性别/音色防重。
when_to_use: 当需要为京东视频 SKU 编排 9:16 竖版 15 秒 MAGI-2 时间轴视频提示词、规划避让底部小黄车的定妆首镜构图或执行视频时间轴防穿帮校对时自动激活
builtin_tools: [run_skill_script]
system_bins: [python3]
version: 1.1.1
---

# 视频提示词编排技能

面向 **京东竖版种草流（`9:16` / `1080×1920` / `15s`）**，消费 `16:9` 无字商品多视图与系统视觉资产快照中的 **纯文本素人骨相卡（`personaCards`）+ 实景空镜（`envSheets`，按 `style_vibe`、`camera_height_mode` 与冬季植被占比 `<=0.36` 优选）**，结合内置 6 部位域动作分镜模板，为 `MAGI-2`（`POST /v2/generations`，`enhancePrompt: false`）编排零穿帮 15 秒时间轴 Prompt。

## 六大硬约束

1. **底部 `20%` 小黄车避让锁**：主体商品与手部核心动作须落于画面中上部安全区（垂直 **`18%～76%`**），画面底部 **`20%～24%`** 仅留自然地面/桌面延伸，严禁让鞋/裤脚/器物贴底被商品卡遮挡。
2. **缺背禁转背（`has_back=false`）**：未核实背面视角时全程锁正面至 `45°` 斜侧，严禁 `180°` 转身露背。
3. **画外音闭唇锁**：默认口播模式下保持自然闭唇微笑或垂眸专注，严禁张嘴说话或对镜念词口型。
4. **零内生文字锁**：视频画面严禁 AI 直出字幕、标题花字、价格贴纸、角标或水印（字幕轨道由后端产出 `subtitles.vtt` 与安全区花字配置承载）。
5. **单状态与素面/文字真值锁**：拉链高度、衣摆、手持道具在 `0~15s` 唯一确定；纯素面触发零标硬锁，固有 Logo/瓶身文字（`<=96` 字）原位保真不改拼写。
6. **三拍物理因果时间轴（5 槽位差异化 + 6 部位路由）**：
   - 自动识别穿戴 5 区（`headwear`/`handwear`/`upper_body`/`lower_body`/`footwear`）与器物 `object`（含箱包、珠宝首饰、照明与地面/桌面/手持细分；带帽衣服不误判帽子），按室内外与发帖月份适配光线；
   - `[0.0s-3.5s]`：前 3 秒视觉钩子（随 `slot_index 1..5` 变换切入动作）；
   - `[3.5s-10.0s]`：材质/工艺微距因果特写（轻触 → 施力 → 回弹/光影变化 → 停留）；
   - `[10.0s-15.0s]`：实景自然展示与末尾 `1.0s` 平稳收势（配套口播控制在 `14.6s` 内收声，留出结尾静气余韵）。

## CLI 契约

- `python3 -B scripts/video_prompt_orchestrator.py orchestrate --json-stdin`（支持 `--json-file`）
- `python3 -B scripts/video_prompt_orchestrator.py check-timeline --json-stdin`（支持 `--json-file`）
- `python3 -B scripts/video_prompt_orchestrator.py --self-test`
