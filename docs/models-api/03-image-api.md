# 03. 图像生成与编辑模型 API 规范（10 款）

平台收敛后的 10 款图像生成模型均支持文生图与参考图编辑（`supportEdits = true`），且默认启用 PE。

---

## 一、模型参数矩阵与渠道映射

| # | 标准 Model ID | 展示名称 | Wire ID / 别名 | 支持画质 (`quality`) | 支持分辨率 (`resolution`) | 默认尺寸 | PE 参数 | 渠道 |
|---:|---|---|---|---|---|---|---|---|
| 1 | `gpt-image-2.6-flare` | GPT-Image-2.6 Flare | `gpt-image-2.6-flare` | `low / medium / high / xhigh / max` | `1K / 2K / 4K` | `1024x1024` | 系统 PE | Comfly / Soon Studio / OpenAI |
| 2 | `gpt-image-2.6-sunburst` | GPT-Image-2.6 Sunburst | `gpt-image-2.6-sunburst` | `low / medium / high / xhigh / max` | `1K / 2K / 4K` | `1024x1024` | 系统 PE | Comfly / Soon Studio / OpenAI |
| 3 | `gpt-image-2.5-flare` | GPT-Image-2.5 Flare | `gpt-image-2.5-flare` | `low / medium / high / xhigh / max` | `1K / 2K / 4K` | `1024x1024` | 系统 PE | Comfly / Soon Studio / OpenAI |
| 4 | `gpt-image-2.5-sunburst` | GPT-Image-2.5 Sunburst | `gpt-image-2.5-sunburst` | `low / medium / high / xhigh / max` | `1K / 2K / 4K` | `1024x1024` | 系统 PE | Comfly / Soon Studio / OpenAI |
| 5 | `gpt-image-2` | GPT-Image-2 | `gpt-image-2` | `low / medium / high` | `1K / 2K / 4K` | `1024x1536` | 系统 PE | Comfly / Soon Studio / OpenAI |
| 6 | `gemini-nano-banana-2.1` | Nano Banana 2.1 | `nano-banana-2.1` | `low / medium / high` | `1K / 2K / 4K` | `2048x2048` | 系统 PE | Comfly / Soon Studio |
| 7 | `minimax-h3-image` | MiniMax-H3-Image | `MiniMax-h3-image` | — | `1K / 2K` | `2048x2048` | `prompt_optimizer: true` | Soon Studio / Fal |
| 8 | `seedream-v5.5` | Seedream 5.5 | `doubao-seedream-5-5-261028` | — | `1K / 2K / 4K` | `2048x2048` | `optimize_prompt_options: {"mode":"standard"}` | Comfly / Soon Studio |
| 9 | `doubao-seedream-5-0-flash-260915` | Seedream 5.0 Flash | Comfly: `seedream-v5-flash`<br>Soon Studio: `Dola-Seedream-5.0-Flash` | — | `1K / 2K` | `2048x2048` | `optimize_prompt_options: {"mode":"standard"}` | Comfly / Soon Studio |
| 10 | `qwen-image-3` | Qwen Image 3 | `alibaba/qwen-image-3/...` | — | `1K / 2K` | `1024x1024` | `prompt_extend: true` | Soon Studio / Fal |

---

## 二、GPT-Image 4K 像素硬性约束红线

`gpt-image-2.6-*` / `2.5-*` / `2` 自定义与 4K 档位严格满足：
1. 长宽均为 **16 的倍数**，单边 `<= 3840`。
2. 总像素上限 `width * height <= 8,294,400`（最低 `>= 655,360`）。
3. 官方 4K 映射表（**1:1 为 `2880x2880`，不可使用 `3840x3840`**）：
   - `1:1` → `2880x2880`（8,294,400）
   - `3:4` → `2400x3200` / `4:3` → `3200x2400`
   - `16:9` → `3840x2160` / `9:16` → `2160x3840`
   - `3:2` → `3456x2304` / `2:3` → `2304x3456`
   - `21:9` → `3840x1648` / `9:21` → `1648x3840`

---

## 三、生图/编辑端点规范

- **文生图**：`POST /v1/images/generations?async=true`（回退同步 `/v1/images/generations`），查询 `GET /v1/images/tasks/{taskId}`。
- **参考图编辑**：
  - `gpt-image-2.6-*` / `gpt-image-2.5-*`：JSON 优先提交 `/v1/images/edits?async=true`（最多 16 张参考图），若上游返回 `multipart` 解析拒绝自动回退 `multipart/form-data`。
  - `gpt-image-2`：使用 `multipart/form-data` 提交 `/v1/images/edits`。
  - `seedream-v5.5` / `doubao-seedream-5-0-flash-260915`：参考图以 `image: refs[]` 数组直入 `/v1/images/generations` 并附带 `response_format: "url"` 与 `optimize_prompt_options`。
  - `gemini-nano-banana-2.1`：透传 `aspect_ratio`（支持 14 种比例）与 `image_size`（`1K / 2K / 4K`），同时兼容 Gemini `/v1beta/models/...` 回退。
