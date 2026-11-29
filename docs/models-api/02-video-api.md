# 02. 视频生成模型 API 规范（12 款）

全部 12 款视频模型默认开启 **PE 提示词增强**，并统一支持文生、图生（首帧/首尾帧）及各自官方允许的多模态参考参数。

---

## 一、模型参数矩阵与渠道映射

| # | 标准 Model ID | 展示名称 | Wire ID / 别名 | 分辨率 (`supportedResolutions`) | 时长 (`duration`) | 画幅 (`aspectRatio`) | 原生音频参数 | PE 参数 | 渠道 |
|---:|---|---|---|---|---|---|---|---|---|
| 1 | `gemini-omni-1.2-flash` | Gemini Omni 1.2 Flash | `gemini-omni-1.2-flash` | `360P / 720P / 1080P / 4K` | `3–15s`（默认 8s） | `16:9, 9:16` | 提示词控制 | 系统 PE | Soon Studio / Fal |
| 2 | `wan3.0-video` | Wan 3.0 | `wan3`, `wan3.0` | `480P / 720P / 1080P` | `2–30s`（Fal `-1` 智能时长） | `16:9, 9:16, 1:1, 4:3, 3:4, 21:9, adaptive` | `audio: bool` | `parameters.prompt_extend` | Comfly / Soon Studio |
| 3 | `wan3.0-video-prime` | Wan 3.0 Prime | `wan3-prime` | `480P / 720P / 1080P` | `2–30s` | `16:9, 9:16, 1:1, 4:3, 3:4, 21:9, adaptive` | `audio: bool` | `parameters.prompt_extend` | Comfly / Soon Studio |
| 4 | `magi-2` | MAGI-2 | `MAGI-2`, `magi2` | **固定 `1080P`** | `4–30s` | `16:9, 9:16, 1:1, 4:3, 3:4, 21:9` | `generateAudio` / `generate_audio` | `enhancePrompt` / `enhance_prompt` | **Sand AI** |
| 5 | `kling-4.0` | Kling 4.0 | `kling-video-4.0` | `720P / 1080P` | `3–30s` | `16:9, 9:16, 1:1, 21:9, adaptive` | `settings.audio` / `sound` | 系统 PE | Soon Studio / Fal |
| 6 | `minimax-h3-max` | MiniMax-H3-Max | `MiniMax-H3-Max`, `MiniMax-H3` | `480P / 768P / 1080P` | `4–15s` | `16:9, 9:16, 1:1, 4:3, 3:4, 21:9, adaptive` | 提示词控制 | `prompt_optimizer: true` | Soon Studio / Fal |
| 7 | `doubao-seedance-2.5-flash` | Seedance 2.5 Flash | `seedance-2.5-flash` | `480P / 720P` | `4–30s` | `16:9, 9:16, 1:1, 4:3, 3:4, 21:9, adaptive` | `generate_audio: bool` | 系统 PE | Soon Studio / Fal |
| 8 | `doubao-seedance-2.5` | Seedance 2.5 | `seedance-2.5` | `480P / 720P / 1080P` | `4–30s` | `16:9, 9:16, 1:1, 4:3, 3:4, 21:9, adaptive` | `generate_audio: bool` | 系统 PE | Comfly / Soon Studio |
| 9 | `doubao-seedance-2-0-260128` | Seedance 2.0 | `doubao-seedance-2.0`, `seedance-2.0` | `480P / 720P / 1080P / 4K` | `4–15s` | `16:9, 9:16, 1:1, 4:3, 3:4, 21:9, adaptive` | `generate_audio: bool` | 系统 PE | Comfly / Soon Studio |
| 10 | `doubao-seedance-2-0-fast-260128` | Seedance 2.0 Fast | `doubao-seedance-2.0-fast` | `480P / 720P` | `4–15s` | `16:9, 9:16, 1:1, 4:3, 3:4, 21:9, adaptive` | `generate_audio: bool` | 系统 PE | Comfly / Soon Studio |
| 11 | `doubao-seedance-2.0-mini` | Seedance 2.0 Mini | `doubao-seedance-2-0-mini-260615` | `480P / 720P` | `4–15s` | `16:9, 9:16, 1:1, 4:3, 3:4, 21:9, adaptive` | `generate_audio: bool` | 系统 PE | Comfly / Soon Studio |
| 12 | `viduq4-preview` | Vidu Q4 | `vidu-q4`, `viduq4` | `540P / 720P / 1080P / 2K / 4K` | `3–16s` | `16:9, 9:16, 1:1, 4:3, 3:4` | `audio: bool` | `is_rec: true` | Comfly / Soon Studio |

---

## 二、重点协议与参数细节

1. **Sand AI MAGI-2 (`magi-2`)**
   - 文生 & 多模态参考：`POST /v2/generations`，使用 `parts` 数组（`text`、`reference_image`、`reference_video`、`reference_audio`）、`aspectRatio`、`generateAudio`、`enhancePrompt`、`seed`（`-1` 或 `0–4294967295`）。
   - 首帧 / 首尾帧：`POST /compatible/ark/api/v3/contents/generations/tasks`，使用 `content`（`first_frame`、`last_frame`）、`ratio`、`generate_audio`、`enhance_prompt`。
   - **强制 1080P**：`resolution = "1080p"`。
   - **本地资产上传**：`data:` 与工作区素材自动上传至 `POST /v1/assets` 换取 `asset://<id>` 或 `assetId`。
2. **通义万相 Wan 3.0 / Prime**
   - 端点：`POST /wan/api/v1/services/aigc/video-generation/video-synthesis`（需 Header `X-DashScope-Async: enable`）。
   - 支持 `parameters.prompt_extend`（PE）、`parameters.audio`、`parameters.seed`（`-1` 或 `0–2147483647`）、`parameters.watermark`。
3. **即梦 Seedance 2.5 / 2.5 Flash / 2.0 系列**
   - 聚合主端点：`POST /seedance/v3/contents/generations/tasks`（回退 `/v2/videos/generations`），火山方舟公式端点：`/api/v3/contents/generations/tasks`。
   - `2.5` 系列进入首尾帧、编辑、延长模式时 `ratio` 自动锁定 `"adaptive"`。
4. **生数 Vidu Q4 (`viduq4-preview`)**
   - 端点：`POST /vidu/v2/{img2video | start-end2video | text2video | reference2video}`，查询：`/vidu/v2/tasks/{taskId}/creations`。
   - 支持 `is_rec: true` 提示词改写、`audio` 音频开关及 `seed` 透传。
5. **可灵 Kling 4.0 (`kling-4.0`)**
   - `contents` 多模态结构（支持 `@image_1` / `@video_1` 引用自动转换）、`settings.resolution`、`settings.duration`、`settings.audio`/`sound` 音频控制与 `watermark_info`。
6. **MiniMax-H3-Max (`minimax-h3-max`)**
   - 官方与 Soon Studio Wire ID：`MiniMax-H3-Max`，支持 `prompt_optimizer: true`、`resolution`（`480P / 768P / 1080P`）与多模态参考角色（`first_frame / last_frame / reference_image / reference_video`）。
