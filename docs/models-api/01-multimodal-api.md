# 01. 多模态大语言模型 API 规范（15 款）

平台默认多模态主机模型为 **`gpt-6.2-sol`**，全部 15 款模型均支持图文视觉理解与工具调用，并兼容 OpenAI Chat Completions / Responses、Anthropic Messages 与 Google Gemini Native 三种上行协议转换。

---

## 一、完整模型清单与渠道分布

| # | 标准 Model ID | 展示名称 | 所属厂商 | 深度思考 (`isThinking`) | Thinking 档位 / 模式 | Comfly | Soon Studio | OpenAI 直连 |
|---:|---|---|---|---|---|---:|---:|---:|
| 1 | `gpt-6.2-sol` | GPT-6.2 Sol（系统默认） | OpenAI | 是 | `low / medium / high / xhigh / max` | ✓ | ✓ | ✓ |
| 2 | `gpt-6.1-terra` | GPT-6.1 Terra | OpenAI | 是 | `low / medium / high / xhigh / max` | ✓ | ✓ | ✓ |
| 3 | `gpt-6.1-sol` | GPT-6.1 Sol | OpenAI | 是 | `low / medium / high / xhigh / max` | ✓ | ✓ | ✓ |
| 4 | `gemini-4-neon` | Gemini 4 Neon | Google | 是 | `level`: `low / medium / high` | ✗ | ✓ | ✗ |
| 5 | `gemini-4-hydrogen` | Gemini 4 Hydrogen | Google | 是 | `level`: `low / medium / high` | ✓ | ✓ | ✗ |
| 6 | `gemini-4-argon` | Gemini 4 Argon | Google | 是 | `level`: `low / medium / high` | ✓ | ✓ | ✗ |
| 7 | `claude-fable-5-2` | Claude Fable 5.2 | Anthropic | 是 | `adaptive`: `low / medium / high / xhigh / max` | ✓ | ✓ | ✗ |
| 8 | `claude-haiku-5-5` | Claude Haiku 5.5 | Anthropic | 是 | `adaptive`: `low / medium / high / xhigh / max` | ✓ | ✓ | ✗ |
| 9 | `grok-4.7` | Grok 4.7 | xAI | 否 | 标准多模态（支持 reasoning 变体） | ✓ | ✓ | ✗ |
| 10 | `muse-wonder-1.0` | Muse Wonder 1.0 | Meta | 否 | 标准多模态 | ✓ | ✓ | ✗ |
| 11 | `deepseek-v4.1-flash-1017` | DeepSeek V4.1 Flash | DeepSeek | 是 | 推理思维链 | ✓ | ✓ | ✗ |
| 12 | `kimi-k3.1-pro` | Kimi K3.1 Pro | 月之暗面 | 是 | 长上下文思考推理 | ✓ | ✓ | ✗ |
| 13 | `qwen3.8-max` | Qwen 3.8 Max | 阿里百炼 | 是 | 通义旗舰视觉与推理 | ✓ | ✓ | ✗ |
| 14 | `glm-5.3-flash` | GLM-5.3-Flash | 智谱 AI | 是 | 高速多模态思考 | ✓ | ✓ | ✗ |
| 15 | `glm-5.3` | GLM-5.3 | 智谱 AI | 是 | 旗舰全能多模态思考 | ✓ | ✓ | ✗ |

---

## 二、标准请求参数核对

- **端点**：`POST /v1/chat/completions`（聚合渠道/OpenAI Chat）或 `POST /v1/responses`（OpenAI Responses）/ `POST /v1/messages`（Anthropic）/ `POST /v1beta/models/{model}:generateContent`（Gemini）。
- **常用核心参数**：
  - `model`: 标准模型 ID
  - `messages`: 多模态消息数组（支持 `text` 与 `image_url`）
  - `stream`: `true | false`（SSE 流式输出）
  - `reasoning_effort` / `thinking`: 根据 `textModelCapabilities.json` 自动映射（Gemini 为 `thinkingLevel`；Claude 5 系列为 `adaptive` effort）
  - `max_tokens` / `max_completion_tokens`、`temperature`
- **别名规整说明**：
  - `GLM-5.3-Flash`（大小写差异）自动归一化至 `glm-5.3-flash`；保持与 `glm-5.3` 各自独立，不合并。
  - `deepseek-v4.1-flash` 历史别名按系统规则映射/退网拦截，`deepseek-v4.1-flash-1017` 为唯一现役标识。
