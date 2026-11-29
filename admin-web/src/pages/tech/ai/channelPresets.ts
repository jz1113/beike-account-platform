import type { AiProviderSite } from '@/services/novel/types';

export type ChannelCapability = 'text' | 'image' | 'video' | 'audio';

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
  capabilities: ChannelCapability[];
  remark: string;
}

export const AI_CHANNEL_PRESETS: readonly AiChannelPreset[] = [
  {
    key: 'comfly',
    name: 'Comfly',
    subtitle: '企业级大模型聚合网关',
    baseUrl: 'https://ai.comfly.org',
    protocolMode: 'openai_relay',
    region: 'cn',
    allowAnyModel: true,
    supportedModels: [],
    priority: 120,
    capabilities: ['text', 'image', 'video', 'audio'],
    remark: '企业级大模型聚合网关，支持全模态模型自动调度与容灾切换',
  },
  {
    key: 'sandai',
    name: 'Sand AI',
    subtitle: 'MAGI-2 · 1080P 原生音画视频',
    baseUrl: 'https://api.sandai.cn',
    protocolMode: 'sandai_cn',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['magi-2'],
    priority: 130,
    capabilities: ['video'],
    remark: 'Sand AI 中国站原生音画同步视频生成专线（MAGI-2）',
  },
  {
    key: 'soonstudio',
    name: 'Soon Studio',
    subtitle: 'OpenAI 兼容全模态聚合平台',
    baseUrl: 'https://api.soonstudio.ai',
    protocolMode: 'openai_relay',
    region: 'global',
    allowAnyModel: true,
    supportedModels: [],
    priority: 110,
    capabilities: ['text', 'image', 'video', 'audio'],
    remark: '多模态聚合备选站，支持 GPT / Gemini / 图像与视频网关调用',
  },
  {
    key: 'fal',
    name: 'Fal',
    subtitle: 'Fal 视觉与视频队列网关',
    baseUrl: 'https://queue.fal.run',
    protocolMode: 'openai_relay',
    region: 'global',
    allowAnyModel: true,
    supportedModels: [],
    priority: 100,
    capabilities: ['image', 'video'],
    remark: 'Fal 异步队列视觉与视频生成通道',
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
    capabilities: ['text', 'image', 'audio'],
    remark: 'OpenAI 官方直连网关（对话与 GPT-Image 系列）',
  },
  {
    key: 'qianwen',
    name: '千问创作',
    subtitle: '通义千问 / Qwen Image / Wan 视频',
    baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode',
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
    capabilities: ['text', 'image', 'video'],
    remark: '阿里云百炼通义千问与万相视频官方直连通道',
  },
  {
    key: 'moark',
    name: '模力方舟',
    subtitle: 'Gitee AI 对话、生图与视频',
    baseUrl: 'https://ai.gitee.com',
    protocolMode: 'openai_relay',
    region: 'cn',
    allowAnyModel: true,
    supportedModels: [],
    priority: 90,
    capabilities: ['text', 'image', 'video'],
    remark: '模力方舟 Serverless 多模态推理网关',
  },
  {
    key: 'metaso',
    name: '秘塔海螺 H3',
    subtitle: 'MiniMax-H3 视频与参考图编辑',
    baseUrl: 'https://metaso.cn/api',
    protocolMode: 'minimax_cn',
    region: 'cn',
    allowAnyModel: false,
    supportedModels: ['minimax-h3-max', 'minimax-h3-image'],
    priority: 90,
    capabilities: ['image', 'video'],
    remark: 'MiniMax-H3 中国站直连通道（视频生成与图像参考编辑）',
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
    capabilities: ['text', 'image', 'video'],
    remark: '字节跳动火山方舟豆包视觉与视频生成官方通道',
  },
];

export function matchPresetForSite(
  site: Pick<AiProviderSite, 'name' | 'baseUrl'>,
): AiChannelPreset | undefined {
  const lowName = site.name.trim().toLowerCase();
  const lowUrl = site.baseUrl.trim().toLowerCase();
  return AI_CHANNEL_PRESETS.find((preset) => {
    try {
      const host = new URL(preset.baseUrl).hostname.toLowerCase();
      if (lowUrl.includes(host)) return true;
    } catch {
      // 忽略异常 URL
    }
    return (
      lowName === preset.name.toLowerCase() || lowName.includes(preset.key)
    );
  });
}

export function inferSiteCapabilities(
  site: AiProviderSite,
): ChannelCapability[] {
  const matched = matchPresetForSite(site);
  if (matched) return matched.capabilities;
  if (site.protocolMode === 'sandai_cn' || site.protocolMode === 'minimax_cn') {
    return site.protocolMode === 'sandai_cn' ? ['video'] : ['image', 'video'];
  }
  if (site.protocolMode === 'openai_relay' || site.allowAnyModel) {
    return ['text', 'image', 'video', 'audio'];
  }
  if (site.protocolMode === 'anthropic' || site.protocolMode === 'gemini') {
    return ['text'];
  }
  return ['text', 'image', 'video'];
}
