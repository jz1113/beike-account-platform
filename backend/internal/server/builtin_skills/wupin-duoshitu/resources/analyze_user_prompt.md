请基于以下《商品视觉事实锚点》与提供的 {{ref_count}} 张参考图，按系统指令中的实证铁律与品类规范，输出唯一商品的 16:9 多视图结构化盘点 JSON。

{{fact_anchor_text}}

【盘点填表专项门禁】
1. **图 1 主品唯一同色锚定**：主品主色严格以图 1 与《事实锚点》为准；若后续配图出现模特佩戴异色同款（如主图浅米冷帽、附图黑帽），忽略异色干扰，严禁拼色或染色。
2. **视角与侧挂防冲突**：仅看清完整背面全貌（含同色正反双面同框净拍图）时 `hasBack=true` 且按独立单件分别写 `views.front` 与 `views.back`；否则 `hasBack=false` 且 `views.back=""`。当 `hasBack=false` 且存在侧挂局部露后袋或双侧非对称设计时，`views.side` 只写**单一 90° 主展示侧面**，另一侧或局部后袋标仅放入 `details`。
3. **三级 Logo/文字逐面锁定**：忽略商品名“定制印字logo/团购定制”广告词；清晰 Logo/胸标/瓶身大字/核心规格（如 `50ml`、`B5`、`22.5W`）逐字抄录进 `logoFact` 与 `productTextFact` 并在 `refMapping` 标明图号；模糊微缩密字禁猜字禁入 `details`；在 `views.*` 中**逐面写明该面是否有标**（纯素面明写 `"本面纯素无外露Logo与文字"`；全品无标时 `logoFact` 填 `"商品本体纯素面无外露Logo标识"`，`productTextFact` 填 `"无核心商品文字"`）。
4. **微距与非上装品类补充**：`verifiedAbsent` 列出原图不存在的易脑补部件；`details`（2～3 项）与 `textures`（1～2 项）标签限 2～6 纯汉字且不与 `verifiedAbsent` 矛盾。鞋靴锁单/双只对称、鞋帮高、系带结构与中底齿纹；裤装锁腰头抽绳、侧袋拉链、直筒/束脚与膝部剪裁；照明/配饰锁灯头透镜数量、金属鳍片/织带与实物正常比例。

请严格只输出纯 JSON（不要额外文字，字符串值内不要出现未转义换行符）：
{"itemName":"","category":"apparel|3c|beauty|home|general","colors":"","structure":"","materials":"","logoFact":"","productTextFact":"","verifiedAbsent":[],"refMapping":"","hasSide":false,"hasBack":false,"verifiedViews":["front"],"views":{"front":"","side":"","angle45":"","back":""},"details":[{"label":"","desc":""}],"textures":[{"label":"","desc":""}],"cleanAnchor":""}
