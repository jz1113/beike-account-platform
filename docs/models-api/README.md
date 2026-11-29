# 平台 37 款主力模型 API 接入与参数总览

本文档为**贝壳 AIGC 内容管理平台**与**贝壳 AGI 创作空间**的唯一模型核对清单，对应全局严格收敛后的 **37 款旗舰模型**（多模态对话 **15** 款 + 视频生成 **12** 款 + 图像生成 **10** 款）。

> 所有未接入的旧代或冗余模型（如 GPT-4o / GPT-5 / Claude 3.x-4.x / Sora / Veo / FLUX / DALL-E 3 / Midjourney / Seedream 3.0~4.5 / Suno 等）已从前后端目录、`yuntu.db` 与 `novel.db` 彻底移除。

---

## 一、实测已接入上游渠道与路由优先级

| 优先级 | 渠道名称 | Base URL | 协议模式 (`protocol_mode`) | 覆盖模型数 | 核心 Wire ID 映射与说明 |
|---:|---|---|---|---:|---|
| 120 | **Sand AI 中国官方站** | `https://api.sandai.cn` | `sandai_cn` | 1 | `magi-2`（专走 Sand AI 原生 `/v2/generations` 与 `/compatible/ark/api/v3/contents/generations/tasks`，素材通过 `/v1/assets` 上传） |
| 100 | **Comfly 聚合渠道** | `https://ai.comfly.org` | `openai_relay` | 29 | 缺省模型：`gemini-4-neon`、`gemini-omni-1.2-flash`、`kling-4.0`、`minimax-h3-max`、`doubao-seedance-2.5-flash`、`minimax-h3-image`、`qwen-image-3`、`magi-2`；映射：`doubao-seedream-5-0-flash-260915` → `seedream-v5-flash` |
| 90 | **Soon Studio 聚合渠道** | `https://api.soonstudio.ai` | `openai_relay` | 36 | 覆盖除 `magi-2` 外的全部 36 款模型；映射：`doubao-seedream-5-0-flash-260915` → `Dola-Seedream-5.0-Flash`、`minimax-h3-max` → `MiniMax-H3-Max`、`minimax-h3-image` → `MiniMax-h3-image` |
| 85 | **OpenAI 官方直连** | `https://api.openai.com` | `auto` | 8 | `gpt-6.2-sol`、`gpt-6.1-terra`、`gpt-6.1-sol`、`gpt-image-2.6-flare`、`gpt-image-2.6-sunburst`、`gpt-image-2.5-flare`、`gpt-image-2.5-sunburst`、`gpt-image-2` |

> 所有 4 大渠道均设置 `allow_any_model = false`，严格按平台 37 模型白名单与 Wire Mapping 精准路由。

---

## 二、提示词增强（PE）全链路控制

1. **配置源**：管理端「API → 模型与定价 / AI 接口」每个模型均拥有持久化开关 `pe_enabled`（默认 `true`），编辑弹窗支持独立开关。
2. **双网关同步**：管理端保存模型状态或渠道配置时，自动通过 `YuntuBridge.SyncChannels` → `SyncEnterpriseChannels` 将 `PEEnabled` 映射同步写入 Yuntu 创作空间内存调度表 `gateway.SetModelPEStates`。
3. **底层请求生效规则**（仅当 `PEEnabled == true` 且调用方未传 `preserve_prompt: true` / `disablePe: true`）：
   - **MAGI-2**：`/v2/generations` 注入 `"enhancePrompt": true`；`/compatible/ark/api/v3/contents/generations/tasks` 注入 `"enhance_prompt": true`
   - **Wan 3.0 / Wan 3.0 Prime**：`parameters.prompt_extend = true`
   - **Vidu Q4 (`viduq4-preview`)**：`is_rec = true`
   - **MiniMax-H3-Max / MiniMax-H3-Image**：`prompt_optimizer = true`
   - **Seedream 5.5 / Seedream 5.0 Flash**：`optimize_prompt_options = {"mode": "standard"}`
   - **Qwen Image 3**：`prompt_extend = true`
   - **多模态 & 通用图像/视频（GPT-Image / Nano Banana / Seedance / Kling / Omni）**：管理网关通过 `EnhanceMediaPrompt` 自动使用已配置视觉/对话站点扩写英文/分镜提示词（对话模型注入系统提示词优化）。

---

## 三、分模态 API 核对明细

- [01. 多模态大语言模型 API 规范（15 款）](./01-multimodal-api.md)
- [02. 视频生成模型 API 规范（12 款）](./02-video-api.md)
- [03. 图像生成与编辑模型 API 规范（10 款）](./03-image-api.md)
