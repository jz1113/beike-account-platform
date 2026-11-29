import { getApprovedModel } from './modelCatalog';

/**
 * 厂商权威度与展示优先级清单
 * 核心顺序：Gemini(Google) -> GPT(OpenAI) -> Claude(Anthropic) -> Grok(xAI) -> DeepSeek -> Kimi(Moonshot) -> Qwen(Alibaba) -> Muse(Meta)
 */
export const VENDOR_PRIORITY: readonly string[] = [
  'google',
  'openai',
  'anthropic',
  'xai',
  'deepseek',
  'moonshot',
  'alibaba',
  'meta',
  'bytedance',
  'minimax',
  'sandai',
  'zhipu',
  'kuaishou',
  'flux',
  'midjourney',
  'vidu',
  'hunyuan',
  'tripo',
  'meshy',
  'xiaomi',
  'yi',
  'baidu',
  'stepfun',
  'baichuan',
  'sensenova',
  'mistral',
  'luma',
  'runway',
  'pika',
  'ideogram',
  'recraft',
  'stability',
  'suno',
  'elevenlabs',
  'topaz',
  'other',
];

const VENDOR_DISPLAY_NAMES: Record<string, string> = {
  openai: 'OpenAI',
  anthropic: 'Anthropic',
  google: 'Google',
  xai: 'xAI',
  deepseek: 'DeepSeek',
  bytedance: '字节跳动',
  alibaba: '通义千问',
  minimax: 'MiniMax',
  sandai: 'Sand AI',
  zhipu: '智谱 AI',
  kuaishou: '快手可灵',
  moonshot: '月之暗面',
  flux: 'Flux',
  midjourney: 'Midjourney',
  vidu: '生数科技',
  meta: 'Meta',
  xiaomi: '小米',
  yi: '零一万物',
  baidu: '百度文心',
  stepfun: '阶跃星辰',
  baichuan: '百川智能',
  sensenova: '商汤科技',
  mistral: 'Mistral',
  luma: 'Luma',
  runway: 'Runway',
  pika: 'Pika',
  ideogram: 'Ideogram',
  recraft: 'Recraft',
  hunyuan: '腾讯混元',
  stability: 'Stability',
  tripo: 'Tripo',
  meshy: 'Meshy',
  suno: 'Suno',
  elevenlabs: 'ElevenLabs',
  topaz: 'Topaz',
  other: '其他厂商',
};

const VENDOR_KEYWORD_RULES: Array<{ id: string; keywords: string[] }> = [
  { id: 'openai', keywords: ['gpt', 'openai', 'chatgpt', 'dall', 'sora', 'o1', 'o3', 'o4'] },
  { id: 'anthropic', keywords: ['claude', 'anthropic'] },
  { id: 'google', keywords: ['gemini', 'gemma', 'google', 'imagen', 'palm', 'veo', 'banana', 'omni_flash'] },
  { id: 'xai', keywords: ['grok', 'xai'] },
  { id: 'deepseek', keywords: ['deepseek'] },
  { id: 'bytedance', keywords: ['doubao', 'jimeng', 'bytedance', 'volc', 'skylark', 'seedream', 'seedance'] },
  { id: 'alibaba', keywords: ['qwen', 'tongyi', 'cosyvoice', 'sambert', 'wanx', 'wan', 'z-image', 'dashscope', 'alibaba'] },
  { id: 'flux', keywords: ['flux', 'bfl', 'black forest'] },
  { id: 'moonshot', keywords: ['moonshot', 'kimi'] },
  { id: 'minimax', keywords: ['minimax', 'abab', 'hailuo', 'speech-0', 'music-0'] },
  { id: 'zhipu', keywords: ['glm', 'zhipu', 'chatglm', 'cogview', 'cogvideo'] },
  { id: 'kuaishou', keywords: ['kling', 'kolors', 'keling', 'kuaishou'] },
  { id: 'midjourney', keywords: ['midjourney', 'niji', 'mj'] },
  { id: 'vidu', keywords: ['vidu', 'shengshu'] },
  { id: 'meta', keywords: ['llama', 'meta', 'muse'] },
  { id: 'xiaomi', keywords: ['xiaomi', 'mimo'] },
  { id: 'yi', keywords: ['yi-', 'yi_', '01.ai', '01ai', '01-ai', 'yi-lightning', 'yi-large'] },
  { id: 'baidu', keywords: ['ernie', 'baidu', 'wenxin', '文心'] },
  { id: 'baichuan', keywords: ['baichuan', '百川'] },
  { id: 'stepfun', keywords: ['stepfun', 'step-', 'step_'] },
  { id: 'sensenova', keywords: ['sensenova', 'sensechat', 'internlm', 'internvl', '商汤'] },
  { id: 'mistral', keywords: ['mistral', 'pixtral', 'codestral', 'mixtral'] },
  { id: 'hunyuan', keywords: ['hunyuan', 'tencent'] },
  { id: 'luma', keywords: ['luma', 'dream-machine', 'ray-2', 'ray2'] },
  { id: 'runway', keywords: ['runway', 'gen-2', 'gen-3', 'gen-4', 'gen2', 'gen3', 'gen4'] },
  { id: 'pika', keywords: ['pika'] },
  { id: 'ideogram', keywords: ['ideogram'] },
  { id: 'recraft', keywords: ['recraft'] },
  { id: 'stability', keywords: ['stability', 'stable-diffusion', 'sdxl', 'sd-3', 'stable-audio'] },
  { id: 'tripo', keywords: ['tripo'] },
  { id: 'meshy', keywords: ['meshy'] },
  { id: 'suno', keywords: ['suno', 'chirp'] },
  { id: 'elevenlabs', keywords: ['elevenlabs', 'eleven'] },
  { id: 'topaz', keywords: ['topaz', 'upscale'] },
];

const VENDOR_ALIASES: Record<string, string> = {
  gemini: 'google',
  gpt: 'openai',
  claude: 'anthropic',
  grok: 'xai',
  kling: 'kuaishou',
  qwen: 'alibaba',
  doubao: 'bytedance',
  jimeng: 'bytedance',
  bfl: 'flux',
  shengshu: 'vidu',
  kimi: 'moonshot',
  muse: 'meta',
  llama: 'meta',
  glm: 'zhipu',
  chatglm: 'zhipu',
};

function normalizeVendorId(vendor: string): string {
  const trimmed = vendor.trim().toLowerCase();
  return VENDOR_ALIASES[trimmed] || trimmed;
}

export function getVendorDisplayName(vendorId: string): string {
  const norm = normalizeVendorId(vendorId);
  return VENDOR_DISPLAY_NAMES[norm] || norm.charAt(0).toUpperCase() + norm.slice(1);
}

/**
 * 根据模型标识符及可选的提供商提示推断其归属厂商
 */
export function inferVendorId(modelId: string, providerHint?: string): string {
  const trimmedId = String(modelId || '').trim();
  if (!trimmedId) return 'other';

  // 1. 优先查官方批准模型目录
  const approved = getApprovedModel(trimmedId);
  if (approved?.vendor) {
    return normalizeVendorId(approved.vendor);
  }

  const cleanId = trimmedId.replace(/^(?:net-|fal-ai\/|openai\/)/i, '');
  if (/^speech-\d/i.test(cleanId)) return 'minimax';
  if (/^tts-\d/i.test(cleanId)) return 'openai';
  const haystack = `${providerHint || ''} ${cleanId}`.toLowerCase();

  // 2. 匹配关键字
  let bestVendor = 'other';
  let bestLength = 0;
  for (const rule of VENDOR_KEYWORD_RULES) {
    for (const kw of rule.keywords) {
      if (haystack.includes(kw) && kw.length > bestLength) {
        bestVendor = rule.id;
        bestLength = kw.length;
      }
    }
  }

  return bestVendor;
}
