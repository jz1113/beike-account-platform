export interface AiChannelPreset {
  key: string;
  name: string;
  subtitle: string;
  baseUrl: string;
  protocolMode: string;
  region: 'cn' | 'global';
  allowAnyModel: boolean;
  supportedModels: string[];
  priority: number;
  remark: string;
  alternateHosts?: string[];
}

export const AI_CHANNEL_PRESETS: readonly AiChannelPreset[] = [
  {
    key: 'comfly',
    alternateHosts: ['comfly.org', 'ai.comfly.chat', 'shop.comfly.chat'],
    name: 'Comfly',
    subtitle: '企业级大模型聚合网关',
    baseUrl: 'https://ai.comfly.org',
    protocolMode: 'openai_relay',
    region: 'cn',
    allowAnyModel: true,
    supportedModels: [],
    priority: 120,
    remark: '企业级大模型聚合网关，支持全模态模型自动调度与容灾切换',
  },
  {
    key: 'sandai',
    alternateHosts: ['api.sand.ai'],
    name: 'Sand AI',
    subtitle: 'MAGI-2 · 1080P 原生音画视频',
    baseUrl: 'https://api.sandai.cn',
    protocolMode: 'sandai_cn',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['magi-2'],
    priority: 130,
    remark: 'Sand AI 中国站原生音画同步视频生成专线（MAGI-2）',
  },
  {
    key: 'soonstudio',
    alternateHosts: ['soonstudio.ai'],
    name: 'Soon Studio',
    subtitle: 'OpenAI 兼容全模态聚合平台',
    baseUrl: 'https://api.soonstudio.ai',
    protocolMode: 'openai_relay',
    region: 'global',
    allowAnyModel: true,
    supportedModels: [],
    priority: 110,
    remark: '多模态聚合备选站，支持 GPT / Gemini / 图像与视频网关调用',
  },
  {
    key: 'openai',
    name: 'OpenAI',
    subtitle: 'OpenAI 官方直连协议',
    baseUrl: 'https://api.openai.com',
    protocolMode: 'auto',
    region: 'global',
    allowAnyModel: false,
    supportedModels: [
      'gpt-6.2-sol',
      'gpt-6.1-terra',
      'gpt-6.1-sol',
      'gpt-image-2.6-flare',
      'gpt-image-2.6-sunburst',
      'gpt-image-2.5-flare',
      'gpt-image-2.5-sunburst',
      'gpt-image-2',
    ],
    priority: 95,
    remark: 'OpenAI 官方直连网关（对话与 GPT-Image 系列）',
  },
  {
    key: 'dashscope',
    alternateHosts: [
      'dashscope-intl.aliyuncs.com',
      'dashscope-us.aliyuncs.com',
    ],
    name: '阿里云百炼',
    subtitle: '通义千问 / Qwen Image / Wan 视频',
    baseUrl: 'https://dashscope.aliyuncs.com',
    protocolMode: 'dashscope',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: [
      'qwen3.8-max',
      'qwen-image-3',
      'qwen-image-2.1-turbo',
      'wan3.0-video',
      'wan3.0-video-prime',
    ],
    priority: 95,
    remark: '阿里云百炼通义千问与万相视频官方直连通道',
  },
  {
    key: 'volc_ark',
    alternateHosts: [
      'ark.cn-shanghai.volces.com',
      'ark.ap-southeast.volces.com',
    ],
    name: '火山方舟 Ark',
    subtitle: '豆包 Seedream 生图与 Seedance 视频',
    baseUrl: 'https://ark.cn-beijing.volces.com/api/v3',
    protocolMode: 'volc_ark',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: [
      'seedream-v5.5',
      'doubao-seedream-5-0-flash-260915',
      'doubao-seedance-2.5-flash',
      'doubao-seedance-2.5',
      'doubao-seedance-2-0-260128',
      'doubao-seedance-2-0-fast-260128',
      'doubao-seedance-2.0-mini',
    ],
    priority: 95,
    remark: '字节跳动火山方舟豆包视觉与视频生成官方通道',
  },
  {
    key: 'deepseek',
    name: 'DeepSeek',
    subtitle: 'DeepSeek 对话',
    baseUrl: 'https://api.deepseek.com',
    protocolMode: 'auto',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['deepseek-v4.1-flash-1017'],
    priority: 95,
    remark: 'DeepSeek 对话接口',
  },
  {
    key: 'minimax',
    name: 'MiniMax',
    subtitle: 'MiniMax 官方生图与视频接口',
    baseUrl: 'https://api.minimaxi.com',
    alternateHosts: ['api.minimax.cn', 'api.minimax.io'],
    protocolMode: 'minimax_cn',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['minimax-h3-image', 'minimax-h3-max', 'speech-2.8-hd'],
    priority: 90,
    remark: 'MiniMax 生图与视频官方直连通道',
  },
  {
    key: 'anthropic',
    name: 'Anthropic',
    subtitle: 'Claude Fable 5.2 / Haiku 5.5 官方直连',
    baseUrl: 'https://api.anthropic.com',
    protocolMode: 'anthropic',
    region: 'global',
    allowAnyModel: false,
    supportedModels: ['claude-fable-5-2', 'claude-haiku-5-5'],
    priority: 85,
    remark: 'Anthropic Messages 官方直连通道',
  },
  {
    key: 'google',
    name: 'Google Gemini',
    subtitle: 'Gemini 4 / Nano Banana / Omni 视频官方直连',
    baseUrl: 'https://generativelanguage.googleapis.com',
    alternateHosts: ['aiplatform.googleapis.com'],
    protocolMode: 'gemini',
    region: 'global',
    allowAnyModel: false,
    supportedModels: [
      'gemini-4-neon',
      'gemini-4-hydrogen',
      'gemini-4-argon',
      'gemini-nano-banana-3-4k',
      'gemini-nano-banana-3-2k',
      'gemini-nano-banana-3',
      'gemini-nano-banana-2.1',
      'gemini-nano-banana-2.1-2k',
      'gemini-nano-banana-2.1-4k',
      'gemini-3.1-flash-image-preview',
      'gemini-omni-1.2-flash',
    ],
    priority: 85,
    remark: 'Google Gemini 官方直连通道',
  },
  {
    key: 'xai',
    name: 'xAI',
    subtitle: 'Grok 4.7 多模态对话官方直连',
    baseUrl: 'https://api.x.ai',
    protocolMode: 'auto',
    region: 'global',
    allowAnyModel: false,
    supportedModels: ['grok-4.7'],
    priority: 85,
    remark: 'xAI Grok 官方直连通道',
  },
  {
    key: 'kling',
    name: '快手可灵',
    subtitle: 'Kling 4.0 视频生成官方直连',
    baseUrl: 'https://api-beijing.klingai.com',
    alternateHosts: ['api.klingai.com', 'api-singapore.klingai.com'],
    protocolMode: 'kling',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['kling-4.0'],
    priority: 85,
    remark: '快手可灵视频生成官方直连通道',
  },
  {
    key: 'vidu',
    name: '生数 Vidu',
    subtitle: 'Vidu Q4 视频生成官方直连',
    baseUrl: 'https://api.vidu.cn',
    alternateHosts: ['api.vidu.com'],
    protocolMode: 'vidu',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['viduq4-preview'],
    priority: 85,
    remark: '生数科技 Vidu 视频生成官方直连通道',
  },
  {
    key: 'zhipu',
    name: '智谱 AI',
    subtitle: 'GLM-5.3 / GLM-5.3-Flash 官方直连',
    baseUrl: 'https://open.bigmodel.cn/api/paas/v4',
    alternateHosts: ['open.bigmodel.cn'],
    protocolMode: 'zhipu',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['glm-5.3-flash', 'glm-5.3'],
    priority: 85,
    remark: '智谱 BigModel v4 官方直连通道',
  },
  {
    key: 'moonshot',
    name: '月之暗面 Kimi',
    subtitle: 'Kimi K3.1 Pro 多模态官方直连',
    baseUrl: 'https://api.moonshot.cn',
    alternateHosts: ['api.moonshot.ai'],
    protocolMode: 'auto',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['kimi-k3.1-pro'],
    priority: 85,
    remark: '月之暗面 Moonshot Kimi 官方直连通道',
  },
  {
    key: 'meta',
    name: 'Meta AI',
    subtitle: 'Muse Wonder 1.0 多模态官方直连',
    baseUrl: 'https://api.llama.com/compat/v1',
    alternateHosts: ['api.llama.com'],
    protocolMode: 'auto',
    region: 'global',
    allowAnyModel: false,
    supportedModels: ['muse-wonder-1.0'],
    priority: 85,
    remark: 'Meta Llama / Muse 官方兼容直连通道',
  },
  {
    key: 'minimax_h3',
    name: '英伟达自建',
    subtitle:
      'AutoDL 统一云卡网关 · 4模型 OpenAI /v1 推理（支持 LoRA / 蒙版编辑）',
    baseUrl: 'http://127.0.0.1:6006',
    alternateHosts: ['seetacloud.com', 'autodl.com', 'autodl.pro'],
    protocolMode: 'minimax_h3',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: [
      'minimax-h3-image',
      'moss-image-sft',
      'qwen-image-2.1-turbo',
      'flux.2-klein-4b',
    ],
    priority: 135,
    remark:
      'AutoDL 云卡统一绘图网关（单端口 :6006 / :8443，支持 MiniMax-H3-Image、MOSS-Image-SFT、Qwen-Image-2.1-Turbo、FLUX.2-klein-4B 四模型，OpenAI /v1/images 协议、/v1/loras 原位热切换与 Bearer Key 鉴权）',
  },
];

export function providerHostname(baseUrl: string): string {
  try {
    const url = new URL(baseUrl);
    if (
      !['http:', 'https:'].includes(url.protocol) ||
      url.username ||
      url.password
    )
      return '';
    return url.hostname.toLowerCase().replace(/\.$/, '');
  } catch {
    return '';
  }
}

export function matchesProviderHost(
  baseUrl: string,
  preset: { baseUrl: string; alternateHosts?: string[] },
): boolean {
  const host = providerHostname(baseUrl);
  if (!host) return false;
  if (host === providerHostname(preset.baseUrl)) return true;
  return Boolean(
    preset.alternateHosts?.some(
      (alt) => host === alt || host.endsWith(`.${alt}`),
    ),
  );
}
