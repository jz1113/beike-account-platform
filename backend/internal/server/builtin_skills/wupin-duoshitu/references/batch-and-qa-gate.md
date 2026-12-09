# 1–10 图盘点归类、大批量调度与视觉验收门禁

## 一、1–10 张参考图归类规则

运行 `multiview_tool.py scan` 后逐张人工查看，按实证角色绑定 `reference_images`：
- **视角绑定**：`FRONT` 必配；有真实侧面/45°斜侧配 `SIDE`（写 `views.side` / `views.angle_45`）；仅具备 `role=="BACK"`（或同色正反同框净拍图开启 `allow_back_from_multi_angle: true`）才允许写 `views.back`（并拆成单件独立视角），否则必须置 `null`/省略。
- **超 10 张筛选**：自动剔除损坏图、长条商详图（`max_side_ratio > 3.2`）、模糊小图（`<240px`），人工剔除纯文字尺码表；按「正/侧/背视角互补 > 清晰细节 > 纹理微距」优选 `<=10` 张，严禁混款。
- **事实锁与去噪**：`visual_facts.logo_or_markings` 声明固有标识（微标按原比例保真禁误擦；全品无标写纯素面）；`verified_absent` 列出原图不存在的易脑补部件（与 `structure` 正向“无XX”互锁）；`exclude_artifacts` 列出外部价格/促销水印（如“京喜自营 包邮”）及模特/猫狗/衣架/杂物以待剥离。

---

## 二、`spec.json` Schema 与核心校验

```json
{
  "sku_id": "pet-bee-vest-01",
  "output_name": "小蜜蜂条纹宠物马甲_多视图",
  "item_name": "黄黑条纹珊瑚绒小蜜蜂宠物马甲",
  "category": "宠物服饰",
  "visual_facts": {
    "colors": "明黄色与黑色横向宽条纹为主体，领口、袖口与下摆为浅明黄色毛绒包边",
    "structure": "无袖套头马甲廓形，头顶带黑色发箍式双触角（顶端黄色绒球），背部正中缝制一对半透明白色纱质蜜蜂翅膀，后下摆中央带椭圆形开尾洞",
    "materials": "主体为蓬松细密短毛绒面料，翅膀为轻薄半透明硬纱伴白色脉络纹",
    "exclude_artifacts": "参考图中的橘白猫咪模特、家居地面与边框水印",
    "verified_absent": ["外露抽绳", "拉链", "纽扣", "后贴袋"]
  },
  "keep_wearer": false,
  "label_mode": "zh",
  "titles": {"top": "服装三视图", "detail": "饰品细节", "texture": "面料纹理"},
  "views": {
    "front": "正面0°立体展示，明黄色罗纹领口上方延伸黑色双触角与黄色绒球，可见均匀黄黑横条纹与双侧袖笼包边",
    "side": "纯侧面90°轮廓展示（朝向左侧），呈现左侧圆弧袖笼包边、侧面黄黑条纹衔接、顶部触角与背部斜立半透明蜜蜂翅膀",
    "back": "背面180°立体展示，背部中央对称展开一对半透明白纱蜜蜂翅膀（黑色固定带束中），下摆正中呈现圆形包边开洞"
  },
  "details": [
    {"label": "触角细节", "focus": "顶部黑色发箍支架与顶端明黄色立体毛绒圆球特写"},
    {"label": "翅膀细节", "focus": "半透明白色硬纱蜜蜂翅膀表面细腻网状脉络与弧形包边特写"},
    {"label": "领口包边", "focus": "明黄色加厚短毛绒圆领自然褶皱与整齐锁边工艺特写"}
  ],
  "textures": [
    {"label": "翅膀连接", "focus": "背部黑色束带固定半透明双翅的立体缝制连接结构特写"},
    {"label": "面料纹理", "focus": "黄黑相间蓬松细密短毛绒近景微距，绒毛根根分明且色彩过渡利落"}
  ],
  "reference_images": [
    {"path": "/abs/path/01_front.jpg", "role": "FRONT", "note": "正面穿着参考"},
    {"path": "/abs/path/02_back.jpg", "role": "BACK", "note": "背面翅膀与尾洞结构参考"},
    {"path": "/abs/path/03_detail.jpg", "role": "DETAIL", "note": "面料绒毛近景参考"}
  ]
}
```
> **2 视角无背面写法**：设 `"titles": {"top": "服装多视图", "detail": "结构细节", "texture": "面料纹理"}`、`"views": {"front": "...", "angle_45": "...", "back": null}`（兼容 `focus`/`desc` 与 `angle_45`/`angle45`）。
>
> **`compile-prompt` 7 项强校验**：① `reference_images` `1..10` 张且文件存在；② `views.front` 必填，`views.back` 非空必有 `BACK` 参考（或 `allow_back_from_multi_angle: true`）；③ `details` `2～3` 项、`textures` `1～2` 项；④ `label_mode="zh"` 时 `titles.detail`/`texture`（2～8 纯汉字）及各项 `label`（2～6 纯汉字）必填，`titles.top` 随视角数自动切换；⑤ `verified_absent` 禁在正向结构或 `details`/`textures` 矛盾出现；⑥ 禁 `masterpiece/stunning/epic/best quality/8k ultra`；⑦ `--clean-anchor`（或 `"clean_anchor": true`）强制 `label_mode="none"` 与全图展板零排版字。

---

## 三、批量调度纪律

1. **分批与并发**：每批 `<=50` SKU，并发默认 `50`（允许 `1..80`，遇 `429`/`5xx`/超时自动降阶并在连续稳定后回升）。
2. **批次关口**：上一批未终态下载并完成人工视觉验收前，严禁提交下一批。
3. **幂等防重提与重试上限**：`submit.json` 持久化 `task_id`，中断重跑仅 GET 轮询，仅 `FAILURE` 或传 `--force-resubmit` 时重提；每个 SKU 视觉纠偏整板最多重试 **1 次**。
4. **交付纯净**：`--out-dir` 每个 SKU 仅留 1 张 `<output_name>.png`，过程文件隔离在 `.multiview_work/<sku_id>/`。

---

## 四、7 项视觉验收清单与对症修复

先运行 `multiview_tool.py verify`，再逐张核对：

| 项 | 验收维度 | 合格标准 | 翻车现象 → 对症修复 |
| :---: | :--- | :--- | :--- |
| 0 | **零脑补 / Logo 保真 / 无背不造背** | 无虚构抽绳/拉链/贴袋；无背图不画背面；固有 Logo 按原位置比例保留 | 强加配件/误擦 Logo/凭空画背面 → 补全 `logo_or_markings` 与 `verified_absent`，清空 `views.back` 切 2/1 视图，取消糊标微距 |
| 1 | **画幅与纯白底** | `16:9`（`3840×2160`）、`#FFFFFF` 纯白底、四角无水印残字 | 发黄偏灰或带残字 → `Scene`/`Constraints` 强化 `#FFFFFF` 与禁装饰字水印 |
| 2 | **净身剥离度** | 默认无人脸/手部/宠物/衣架/杂物，呈饱满 3D 支撑 | 残留载体或衣架 → `exclude_artifacts` 点名原图载体并在 `Subject` 显式声明移除 |
| 3 | **多视角一致性** | 各实证视角颜色/条纹/配件 100% 一致，非正面镜像 | 背面画成正面或条纹漂移 → 在 `views.*` 明确数量与位置关系 |
| 4 | **细节与纹理焦点** | 下区各框为真实局部放大且色质与主图一致 | 框内重复画整件或偏色 → 把 `focus` 改为具体 `2厘米微距` 局部描述 |
| 5 | **细宋体 / 净板零排版字** | 中文模式全为常规细宋体纯白直印无灰底框；`--clean-anchor` 展板排版零文字且保固有 Logo | 出现粗黑体/灰胶囊底框或净板残字 → 精简短标签为 2～4 字；Picture 1 加 `--clean-anchor` + `logo_or_markings` |
| 6 | **零多余符号** | 无引导箭头、虚线标尺、测量数字或多余英文 | 出现箭头或 `DETAIL` → `Constraints` 强化禁用箭头标尺与英文标签 |
