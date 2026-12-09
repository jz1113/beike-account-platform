export interface ModelPricingRule {
  vendor: string;
  type: 'chat' | 'vision' | 'image' | 'video' | 'audio';
  promptPer1k?: number;
  completionPer1k?: number;
  fixedPerUnit?: number;
  perSecPrice?: number;
  perSecPriceByResolution?: Record<string, number>;
}

/** 40 款主力接入模型的默认参考定价快照；实际扣费以平台定价矩阵为准。 */
export const COMFY_MODEL_PRICING: Record<string, ModelPricingRule> = {
  // Multimodal (15)
  'gpt-6.2-sol': { vendor: 'OpenAI', type: 'vision', promptPer1k: 0.0025, completionPer1k: 0.015 },
  'gpt-6.1-terra': { vendor: 'OpenAI', type: 'vision', promptPer1k: 0.0015, completionPer1k: 0.009 },
  'gpt-6.1-sol': { vendor: 'OpenAI', type: 'vision', promptPer1k: 0.002, completionPer1k: 0.012 },
  'gemini-4-neon': { vendor: 'Google', type: 'vision', promptPer1k: 0.0005, completionPer1k: 0.003 },
  'gemini-4-hydrogen': { vendor: 'Google', type: 'vision', promptPer1k: 0.001, completionPer1k: 0.006 },
  'gemini-4-argon': { vendor: 'Google', type: 'vision', promptPer1k: 0.002, completionPer1k: 0.012 },
  'claude-fable-5-2': { vendor: 'Anthropic', type: 'chat', promptPer1k: 0.006, completionPer1k: 0.03 },
  'claude-haiku-5-5': { vendor: 'Anthropic', type: 'chat', promptPer1k: 0.001, completionPer1k: 0.005 },
  'grok-4.7': { vendor: 'xAI', type: 'chat', promptPer1k: 0.002, completionPer1k: 0.006 },
  'muse-wonder-1.0': { vendor: 'Meta', type: 'chat', promptPer1k: 0.001, completionPer1k: 0.004 },
  'deepseek-v4.1-flash-1017': { vendor: 'DeepSeek', type: 'chat', promptPer1k: 0.001, completionPer1k: 0.004 },
  'kimi-k3.1-pro': { vendor: '月之暗面', type: 'chat', promptPer1k: 0.004, completionPer1k: 0.02 },
  'qwen3.8-max': { vendor: '阿里百炼', type: 'chat', promptPer1k: 0.012, completionPer1k: 0.036 },
  'glm-5.3-flash': { vendor: '智谱AI', type: 'chat', promptPer1k: 0.0008, completionPer1k: 0.003 },
  'glm-5.3': { vendor: '智谱AI', type: 'chat', promptPer1k: 0.003, completionPer1k: 0.012 },

  // Video (12)
  'gemini-omni-1.2-flash': { vendor: 'Google', type: 'video', perSecPrice: 0.60 },
  'wan3.0-video': {
    vendor: '阿里百炼',
    type: 'video',
    perSecPrice: 0.45,
    perSecPriceByResolution: { '480P': 0.45, '720P': 0.90, '1080P': 1.80 },
  },
  'wan3.0-video-prime': {
    vendor: '阿里百炼',
    type: 'video',
    perSecPrice: 0.60,
    perSecPriceByResolution: { '480P': 0.60, '720P': 1.10, '1080P': 2.00 },
  },
  'magi-2': { vendor: 'Sand AI', type: 'video', perSecPrice: 0.80 },
  'kling-4.0': { vendor: '快手可灵', type: 'video', fixedPerUnit: 2.80 },
  'minimax-h3-max': { vendor: 'MiniMax', type: 'video', fixedPerUnit: 2.20 },
  'doubao-seedance-2.5-flash': { vendor: '字节即梦', type: 'video', perSecPrice: 0.80 },
  'doubao-seedance-2.5': { vendor: '字节即梦', type: 'video', perSecPrice: 1.20 },
  'doubao-seedance-2-0-260128': { vendor: '字节即梦', type: 'video', perSecPrice: 1.00 },
  'doubao-seedance-2-0-fast-260128': { vendor: '字节即梦', type: 'video', perSecPrice: 0.90 },
  'doubao-seedance-2.0-mini': { vendor: '字节即梦', type: 'video', perSecPrice: 0.50 },
  'viduq4-preview': { vendor: '生数科技', type: 'video', fixedPerUnit: 1.80 },

  // Image (10)
  'gpt-image-2.6-flare': { vendor: 'OpenAI', type: 'image', fixedPerUnit: 0.10 },
  'gpt-image-2.6-sunburst': { vendor: 'OpenAI', type: 'image', fixedPerUnit: 0.12 },
  'gpt-image-2.5-flare': { vendor: 'OpenAI', type: 'image', fixedPerUnit: 0.08 },
  'gpt-image-2.5-sunburst': { vendor: 'OpenAI', type: 'image', fixedPerUnit: 0.08 },
  'gpt-image-2': { vendor: 'OpenAI', type: 'image', fixedPerUnit: 0.06 },
  'gemini-nano-banana-2.1': { vendor: 'Google', type: 'image', fixedPerUnit: 0.10 },
  'minimax-h3-image': { vendor: 'MiniMax', type: 'image', fixedPerUnit: 0.10 },
  'moss-image-sft': { vendor: 'OpenMOSS', type: 'image', fixedPerUnit: 0.05 },
  'seedream-v5.5': { vendor: '字节即梦', type: 'image', fixedPerUnit: 0.18 },
  'doubao-seedream-5-0-flash-260915': { vendor: '字节即梦', type: 'image', fixedPerUnit: 0.12 },
  'qwen-image-3': { vendor: '阿里百炼', type: 'image', fixedPerUnit: 0.15 },
  'qwen-image-2.1-turbo': { vendor: '阿里百炼', type: 'image', fixedPerUnit: 0.05 },
  'flux.2-klein-4b': { vendor: 'FLUX', type: 'image', fixedPerUnit: 0.04 },
};
