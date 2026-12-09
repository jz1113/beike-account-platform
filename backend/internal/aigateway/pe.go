package aigateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"meituan-novel-backend/internal/model"
)

const multimodalPESystemPrefix = `【全局提示词增强（PE）已开启】
请严格遵循以下执行准则处理本次多模态请求：
1. 全面理解输入文本与附带图片/上下文的语义关系，不遗漏关键约束条件；
2. 对复杂任务先在内部做好结构化拆解，输出严谨、准确、直接可落地的专业结果；
3. 严禁编造未提供的事实或虚构字段，遇到信息不足时明确指出边界。`

// EnhanceChatMessages 为所有多模态对话请求默认注入 PE 系统增强指令
func EnhanceChatMessages(messages []map[string]any, peEnabled bool) ([]map[string]any, string) {
	if !peEnabled {
		return messages, "disabled"
	}
	out := make([]map[string]any, 0, len(messages)+1)
	injected := false
	for _, msg := range messages {
		role, _ := msg["role"].(string)
		if !injected && role == "system" {
			cp := make(map[string]any, len(msg))
			for k, v := range msg {
				cp[k] = v
			}
			if content, ok := cp["content"].(string); ok {
				if !strings.Contains(content, "全局提示词增强（PE）") {
					cp["content"] = multimodalPESystemPrefix + "\n\n" + content
				}
			}
			out = append(out, cp)
			injected = true
			continue
		}
		out = append(out, msg)
	}
	if !injected {
		out = append([]map[string]any{{"role": "system", "content": multimodalPESystemPrefix}}, out...)
	}
	return out, "system_pe"
}

// EnhanceMediaPrompt 为绘图与视频生成执行全局 PE（优先调轻量多模态网关扩写，失败则回退结构化 PE 模板）
func EnhanceMediaPrompt(ctx context.Context, sites []model.AiProviderSite, modality, modelID, rawPrompt string, aspectRatio string, duration int, peEnabled bool) (finalPrompt string, peMode string) {
	return EnhanceMediaPromptWithContext(ctx, sites, modality, modelID, rawPrompt, aspectRatio, duration, peEnabled, RouteMatchContext{})
}

// EnhanceMediaPromptWithContext 按项目隔离与分组上下文为绘图/视频生成执行网关 PE（严禁偷跑其他项目或混合令牌）
func EnhanceMediaPromptWithContext(ctx context.Context, sites []model.AiProviderSite, modality, modelID, rawPrompt string, aspectRatio string, duration int, peEnabled bool, rctx RouteMatchContext) (finalPrompt string, peMode string) {
	trimmed := strings.TrimSpace(rawPrompt)
	if !peEnabled || trimmed == "" {
		return trimmed, "disabled"
	}

	// 若用户本身已写了很长的结构化时间戳分镜或专业多段提示词，做轻度规范补全即可避免破坏细节
	runeCount := len([]rune(trimmed))
	if runeCount >= 320 {
		return trimmed, nativePEModeHint(modality, modelID, "structured_preserved")
	}

	// 尝试调用当前可用多模态极速模型做网关级 PE 扩写（10s 超时，绝不阻塞主流程）
	peSys := buildMediaPESystemPrompt(modality, modelID, aspectRatio, duration)
	peModelOrder := []string{"glm-5.3-flash", "deepseek-v4.1-flash-1017"}
	for _, candidateModel := range peModelOrder {
		matched := MatchSitesForModelWithContext(sites, candidateModel, nil, 0, nil, rctx)
		if len(matched) == 0 {
			continue
		}
		site := matched[0]
		if ResolveProtocol(site) == "sandai_cn" {
			continue
		}
		peCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		expanded, err := callFastLLMForPE(peCtx, site, ResolveWireModel(site, candidateModel), peSys, trimmed)
		cancel()
		if err == nil && strings.TrimSpace(expanded) != "" {
			return strings.TrimSpace(expanded), nativePEModeHint(modality, modelID, "llm_pe:"+candidateModel)
		}
	}

	// 兜底：无可用 LLM 或超时时采用内置高质量结构化 PE 增强模板
	return fallbackMediaPE(modality, modelID, trimmed), nativePEModeHint(modality, modelID, "template_pe")
}

func nativePEModeHint(modality, modelID, baseMode string) string {
	if modality == "image" && IsSeedream55Model(modelID) {
		return baseMode + "+optimize_prompt_options"
	}
	if modality == "video" {
		switch VideoFamily(modelID) {
		case "sandai":
			return baseMode + "+enhance_prompt"
		case "wan":
			return baseMode + "+prompt_extend"
		case "minimax":
			return baseMode + "+prompt_optimizer"
		}
	}
	return baseMode
}

func buildMediaPESystemPrompt(modality, modelID, aspectRatio string, duration int) string {
	if modality == "image" {
		return `你是顶级商业视觉提示词优化专家（Prompt Enhancer）。请将用户的简短生图描述扩写为高精度、可直接用于文生图的单段专业提示词（保留用户原本要求的主体、文字内容、语言与核心构图，不要添加水印/乱码要求）。
要求补充：具体场景光照（如柔和棚拍漫反射光、自然黄金时刻光线）、材质纹理细节、镜头景深与质感描述。只输出优化后的提示词正文，不要输出解释、标题或引号。`
	}
	return `你是专业商业视频分镜与运镜提示词优化专家（Prompt Enhancer）。请将用户的简短视频描述扩写为连贯、画面感极强的单段或时序分镜视频提示词（严格保留用户原本的主体、动作意图、时长与画面比例，不要自行篡改时长数字）。
要求补充：明确的主体动作动态、专业镜头运动（如缓慢推镜/跟拍/环绕）、环境光影层次与声音氛围细节。只输出优化后的提示词正文，不要输出解释或多余前缀。`
}

func fallbackMediaPE(modality, modelID, prompt string) string {
	if modality == "image" {
		return prompt + "，商业级高清摄影质感，自然真实光影层次，精细材质纹理与清晰主体轮廓，构图均衡干净，无多余杂物与水印"
	}
	if VideoFamily(modelID) == "sandai" {
		return prompt + "，画面主体动作连贯流畅，电影级自然光影与细腻纹理，稳定平滑运镜推进，同步真实细腻的环境声效"
	}
	return prompt + "，电影级镜头语言与稳定流畅运镜，丰富光影层次与真实动态细节，画面清晰稳定"
}

func callFastLLMForPE(ctx context.Context, site model.AiProviderSite, wireModel, systemPrompt, userPrompt string) (string, error) {
	endpoint := normalizeRootURL(site.BaseURL) + "/v1/chat/completions"
	if ResolveProtocol(site) == "volc_ark" {
		endpoint = normalizeRootURL(site.BaseURL) + "/api/v3/chat/completions"
	} else if ResolveProtocol(site) == "dashscope" {
		endpoint = normalizeRootURL(site.BaseURL) + "/compatible-mode/v1/chat/completions"
	}
	payload := map[string]any{
		"model": wireModel,
		"messages": []map[string]any{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"temperature": 0.4,
		"max_tokens":  600,
	}
	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+site.APIKey)

	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", io.EOF
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return "", err
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &parsed) != nil || len(parsed.Choices) == 0 {
		return "", io.EOF
	}
	return parsed.Choices[0].Message.Content, nil
}
