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
      'gpt-image-2.6-sunburst',
      'gpt-image-2.6-flare',
      'gpt-image-2',
    ],
    priority: 95,
    remark: 'OpenAI 官方直连网关（对话与 GPT-Image 系列）',
  },
  {
    key: 'dashscope',
    name: '阿里云百炼',
    subtitle: '通义千问 / Qwen Image / Wan 视频',
    baseUrl: 'https://dashscope.aliyuncs.com',
    protocolMode: 'dashscope',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: [
      'qwen3.8-max',
      'qwen-image-3',
      'wan3.0-video',
      'wan3.0-video-prime',
    ],
    priority: 95,
    remark: '阿里云百炼通义千问与万相视频官方直连通道',
  },
  {
    key: 'volc_ark',
    name: '火山方舟 Ark',
    subtitle: '豆包 Seedream 生图与 Seedance 视频',
    baseUrl: 'https://ark.cn-beijing.volces.com/api/v3',
    protocolMode: 'volc_ark',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: [
      'seedream-v5.5',
      'doubao-seedream-5-0-flash-260915',
      'doubao-seedance-2.5',
      'doubao-seedance-2.5-flash',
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
    supportedModels: ['deepseek-flash', 'deepseek-v4-pro'],
    priority: 95,
    remark: 'DeepSeek 对话接口',
  },
  {
    key: 'minimax',
    name: 'MiniMax',
    subtitle: 'MiniMax 官方视频接口',
    baseUrl: 'https://api.minimaxi.com',
    alternateHosts: ['api.minimax.cn', 'api.minimax.io'],
    protocolMode: 'minimax_cn',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['minimax-h3-max'],
    priority: 90,
    remark: 'MiniMax 视频生成',
  },
  {
    key: 'minimax_h3',
    name: 'MiniMax-H3 自建推理',
    subtitle: 'AutoDL / SSH 隧道 · 支持自训 LoRA 热切换',
    baseUrl: 'http://127.0.0.1:6006',
    alternateHosts: ['127.0.0.1', 'localhost'],
    protocolMode: 'minimax_h3',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['minimax-h3-image'],
    priority: 135,
    remark: 'AutoDL 云端自建 MiniMax-H3-Image v2.0 推理服务，支持 LoRA 热切换与多图编辑（免 API Key）',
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
  return Boolean(
    host &&
      (host === providerHostname(preset.baseUrl) ||
        preset.alternateHosts?.includes(host)),
  );
}
