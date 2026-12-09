import { listSelectableModels } from '@shared/domain/models/modelCatalog';
import { modelSelectionLeaf } from '@shared/domain/model-registry/modelRegistry';
import { type Translator } from '@client/shared/i18n';
import type { ModalityStorageKind, StoredModalityModelItem } from '@shared/domain/models/modalityDefaults';
import { isModelAvailableForModality } from '@shared/domain/models/modelAvailability';

export type ModalityKind = ModalityStorageKind;
export interface ModalityModelItem extends StoredModalityModelItem {
  vendor: string;
}

export interface ModalityGlobalConfig {
  baseUrl: string;
  apiKey: string;
  baseUrlHistory: string[];
  apiKeyHistory: string[];
}

export interface ModalityVendorOption {
  id: string;
  name: string;
  logoKey: string;
  keywords: string[];
}

export function groupModalityModels<T extends Pick<StoredModalityModelItem, 'modelId'>>(kind: ModalityKind, models: readonly T[]): Map<string, T[]> {
  const groups = new Map<string, T[]>();
  for (const model of models) {
    const id = model.modelId.trim();
    if (!id || !isModelAvailableForModality(kind, id)) continue;
    const routes = groups.get(id);
    if (routes) routes.push(model);
    else groups.set(id, [model]);
  }
  return groups;
}

const localizableVendorIds = [
  'bytedance', 'alibaba', 'zhipu', 'kuaishou', 'moonshot', 'vidu', 'xiaomi', 'yi',
  'baidu', 'stepfun', 'baichuan', 'sensenova', 'hunyuan', 'siliconflow', 'topaz', 'other',
] as const;
type LocalizableVendorId = typeof localizableVendorIds[number];
const localizableVendors = new Set<string>(localizableVendorIds);

export function localizedModalityVendorName(t: Translator, vendorId: string, name: string): string {
  return localizableVendors.has(vendorId) ? t(`settings.modality.vendors.${vendorId as LocalizableVendorId}`) : name;
}

const sandVendor = { id: 'sandai', name: 'Sand AI', logoKey: 'sandai', keywords: ['magi-2', 'sandai'] };

const GLOBAL_ALL_VENDORS: ModalityVendorOption[] = [
  sandVendor,
  { id: 'google', name: 'Google', logoKey: 'google', keywords: ['gemini', 'gemma', 'google', 'imagen', 'palm', 'veo', 'banana', 'omni_flash'] },
  { id: 'openai', name: 'OpenAI', logoKey: 'openai', keywords: ['gpt', 'openai', 'chatgpt', 'dall', 'sora'] },
  { id: 'anthropic', name: 'Anthropic', logoKey: 'claude', keywords: ['claude', 'anthropic'] },
  { id: 'xai', name: 'xAI', logoKey: 'grok', keywords: ['grok', 'xai'] },
  { id: 'deepseek', name: 'DeepSeek', logoKey: 'deepseek', keywords: ['deepseek'] },
  { id: 'moonshot', name: 'Moonshot', logoKey: 'moonshot', keywords: ['moonshot', 'kimi'] },
  { id: 'qwen', name: 'Qwen', logoKey: 'qwen', keywords: ['qwen', 'tongyi', 'cosyvoice', 'wanx', 'wan', 'z-image', 'dashscope'] },
  { id: 'meta', name: 'Meta', logoKey: 'meta', keywords: ['llama', 'meta', 'muse'] },
  { id: 'bytedance', name: '字节', logoKey: 'bytedance', keywords: ['doubao', 'jimeng', 'bytedance', 'volc', 'skylark', 'seedream', 'seedance'] },
  { id: 'flux', name: 'Flux', logoKey: 'flux', keywords: ['flux', 'bfl'] },
  { id: 'minimax', name: 'MiniMax', logoKey: 'minimax', keywords: ['minimax', 'abab', 'hailuo'] },
  { id: 'openmoss', name: 'OpenMOSS', logoKey: 'openmoss', keywords: ['openmoss', 'moss'] },
  { id: 'glm', name: 'GLM', logoKey: 'zhipu', keywords: ['glm', 'zhipu', 'chatglm', 'cogview'] },
  { id: 'kling', name: 'Kling', logoKey: 'kling', keywords: ['kling', 'kolors', 'keling', 'kuaishou'] },
  { id: 'midjourney', name: 'MJ', logoKey: 'midjourney', keywords: ['midjourney', 'niji', 'mj'] },
  { id: 'vidu', name: 'Vidu', logoKey: 'vidu', keywords: ['vidu', 'shengshu'] },
  { id: 'xiaomi', name: '小米', logoKey: 'xiaomi', keywords: ['xiaomi', 'mimo'] },
  { id: 'yi', name: '零一万物', logoKey: 'yi', keywords: ['yi-', 'yi_', '01.ai', '01ai', '01-ai', 'yi-lightning', 'yi-large'] },
  { id: 'baidu', name: '百度文心', logoKey: 'baidu', keywords: ['ernie', 'baidu', 'wenxin', '文心'] },
  { id: 'baichuan', name: '百川智能', logoKey: 'baichuan', keywords: ['baichuan', '百川'] },
  { id: 'stepfun', name: '阶跃星辰', logoKey: 'stepfun', keywords: ['stepfun', 'step-', 'step_'] },
  { id: 'sensenova', name: '商汤', logoKey: 'sensenova', keywords: ['sensenova', 'sensechat', 'internlm', 'internvl', '商汤'] },
  { id: 'mistral', name: 'Mistral', logoKey: 'mistral', keywords: ['mistral', 'pixtral', 'codestral', 'mixtral'] },
  { id: 'hunyuan', name: '混元', logoKey: 'hunyuan', keywords: ['hunyuan'] },
  { id: 'luma', name: 'Luma', logoKey: 'luma', keywords: ['luma', 'dream-machine'] },
  { id: 'runway', name: 'Runway', logoKey: 'runway', keywords: ['runway', 'gen-2', 'gen-3', 'gen2', 'gen3'] },
  { id: 'pika', name: 'Pika', logoKey: 'pika', keywords: ['pika'] },
  { id: 'recraft', name: 'Recraft', logoKey: 'recraft', keywords: ['recraft'] },
  { id: 'elevenlabs', name: 'ElevenLabs', logoKey: 'elevenlabs', keywords: ['eleven', 'elevenlabs'] },
  { id: 'topaz', name: 'Topaz 超分', logoKey: 'topaz', keywords: ['topaz', 'upscale'] },
  { id: 'fal', name: 'Fal.ai', logoKey: 'fal', keywords: ['fal-ai', 'fal.ai', 'fal'] },
  { id: 'siliconflow', name: '硅基流动', logoKey: 'siliconflow', keywords: ['siliconflow', 'siliconcloud', 'silicon'] },
  { id: 'together', name: 'Together', logoKey: 'together', keywords: ['together'] },
  { id: 'groq', name: 'Groq', logoKey: 'groq', keywords: ['groq'] },
  { id: 'cohere', name: 'Cohere', logoKey: 'cohere', keywords: ['cohere', 'command-r'] },
  { id: 'openrouter', name: 'OpenRouter', logoKey: 'openrouter', keywords: ['openrouter'] },
];

const MODALITY_VENDORS_BY_KIND: Record<ModalityKind, ModalityVendorOption[]> = {
  chat: [
    { id: 'google', name: 'Google', logoKey: 'google', keywords: ['gemini', 'gemma', 'google', 'imagen', 'palm', 'omni_flash'] },
    { id: 'openai', name: 'OpenAI', logoKey: 'openai', keywords: ['gpt', 'openai', 'chatgpt', 'dall-e', 'dalle'] },
    { id: 'anthropic', name: 'Anthropic', logoKey: 'claude', keywords: ['claude', 'anthropic'] },
    { id: 'xai', name: 'xAI', logoKey: 'grok', keywords: ['grok', 'xai'] },
    { id: 'deepseek', name: 'DeepSeek', logoKey: 'deepseek', keywords: ['deepseek'] },
    { id: 'moonshot', name: 'Moonshot', logoKey: 'moonshot', keywords: ['moonshot', 'kimi'] },
    { id: 'qwen', name: 'Qwen', logoKey: 'qwen', keywords: ['qwen', 'tongyi', 'cosyvoice'] },
    { id: 'meta', name: 'Meta', logoKey: 'meta', keywords: ['llama', 'meta', 'muse'] },
    { id: 'minimax', name: 'MiniMax', logoKey: 'minimax', keywords: ['minimax', 'abab'] },
    { id: 'glm', name: 'GLM', logoKey: 'zhipu', keywords: ['glm', 'zhipu', 'chatglm'] },
    { id: 'bytedance', name: '字节', logoKey: 'bytedance', keywords: ['doubao', 'jimeng', 'bytedance', 'volc', 'skylark', 'seedream', 'seedance'] },
    { id: 'xiaomi', name: '小米', logoKey: 'xiaomi', keywords: ['xiaomi', 'mimo'] },
    { id: 'yi', name: '零一万物', logoKey: 'yi', keywords: ['yi-', 'yi_', '01.ai', '01ai', '01-ai', 'yi-lightning', 'yi-large'] },
    { id: 'baidu', name: '百度文心', logoKey: 'baidu', keywords: ['ernie', 'baidu', 'wenxin', '文心'] },
    { id: 'baichuan', name: '百川智能', logoKey: 'baichuan', keywords: ['baichuan', '百川'] },
    { id: 'stepfun', name: '阶跃星辰', logoKey: 'stepfun', keywords: ['stepfun', 'step-', 'step_'] },
    { id: 'sensenova', name: '商汤', logoKey: 'sensenova', keywords: ['sensenova', 'sensechat', 'internlm', 'internvl', '商汤'] },
    { id: 'mistral', name: 'Mistral', logoKey: 'mistral', keywords: ['mistral', 'pixtral'] },
  ],
  image: [
    { id: 'google', name: 'Google', logoKey: 'google', keywords: ['imagen', 'gemini', 'banana', 'google'] },
    { id: 'openai', name: 'OpenAI', logoKey: 'openai', keywords: ['gpt-image', 'dall', 'openai', 'gpt'] },
    { id: 'flux', name: 'Flux', logoKey: 'flux', keywords: ['flux', 'bfl'] },
    { id: 'minimax', name: 'MiniMax', logoKey: 'minimax', keywords: ['minimax', 'abab', 'hailuo'] },
    { id: 'openmoss', name: 'OpenMOSS', logoKey: 'openmoss', keywords: ['openmoss', 'moss'] },
    { id: 'meta', name: 'Meta', logoKey: 'meta', keywords: ['llama', 'meta', 'muse'] },
    { id: 'midjourney', name: 'MJ', logoKey: 'midjourney', keywords: ['midjourney', 'niji'] },
    { id: 'bytedance', name: '字节', logoKey: 'bytedance', keywords: ['seedream', 'jimeng', 'doubao', 'bytedance'] },
    { id: 'xai', name: 'xAI', logoKey: 'grok', keywords: ['grok', 'xai'] },
    { id: 'kling', name: 'Kling', logoKey: 'kling', keywords: ['kling', 'kolors'] },
    { id: 'qwen', name: 'Qwen', logoKey: 'qwen', keywords: ['qwen', 'wanx', 'wan', 'z-image'] },
    { id: 'glm', name: 'GLM', logoKey: 'zhipu', keywords: ['glm', 'zhipu', 'cogview'] },
    { id: 'recraft', name: 'Recraft', logoKey: 'recraft', keywords: ['recraft'] },
  ],
  video: [
    sandVendor,
    { id: 'bytedance', name: '字节', logoKey: 'bytedance', keywords: ['seedance', 'doubao', 'jimeng', 'bytedance', 'volc'] },
    { id: 'openai', name: 'OpenAI', logoKey: 'openai', keywords: ['sora', 'openai'] },
    { id: 'google', name: 'Google', logoKey: 'google', keywords: ['veo', 'gemini', 'google'] },
    { id: 'flux', name: 'Flux', logoKey: 'flux', keywords: ['flux', 'bfl'] },
    { id: 'xai', name: 'xAI', logoKey: 'grok', keywords: ['grok', 'xai'] },
    { id: 'minimax', name: 'MiniMax', logoKey: 'minimax', keywords: ['minimax', 'hailuo', 'video-01'] },
    { id: 'qwen', name: 'Qwen', logoKey: 'qwen', keywords: ['wan', 'qwen'] },
    { id: 'kling', name: 'Kling', logoKey: 'kling', keywords: ['kling'] },
    { id: 'vidu', name: 'Vidu', logoKey: 'vidu', keywords: ['vidu', 'shengshu'] },
    { id: 'luma', name: 'Luma', logoKey: 'luma', keywords: ['luma', 'dream-machine'] },
    { id: 'runway', name: 'Runway', logoKey: 'runway', keywords: ['runway', 'gen-2', 'gen-3', 'gen2', 'gen3'] },
    { id: 'pika', name: 'Pika', logoKey: 'pika', keywords: ['pika'] },
    { id: 'midjourney', name: 'MJ', logoKey: 'midjourney', keywords: ['midjourney', 'niji'] },
    { id: 'topaz', name: 'Topaz 超分', logoKey: 'topaz', keywords: ['topaz', 'upscale'] },
  ],
  voice: [
    { id: 'qwen', name: 'Qwen', logoKey: 'qwen', keywords: ['qwen', 'cosyvoice'] },
    { id: 'minimax', name: 'MiniMax', logoKey: 'minimax', keywords: ['minimax', 'speech', 't2a'] },
    { id: 'elevenlabs', name: 'ElevenLabs', logoKey: 'elevenlabs', keywords: ['eleven', 'elevenlabs'] },
    { id: 'bytedance', name: '字节', logoKey: 'bytedance', keywords: ['doubao', 'bytedance', 'volc', 'seed-tts'] },
    { id: 'openai', name: 'OpenAI', logoKey: 'openai', keywords: ['openai', 'tts'] },
    { id: 'xai', name: 'xAI', logoKey: 'grok', keywords: ['grok', 'xai'] },
    { id: 'google', name: 'Google', logoKey: 'google', keywords: ['gemini', 'google'] },
  ],
};

const LEGACY_VENDOR_IDS: Record<string, string> = {
  gemini: 'google',
  claude: 'anthropic',
  grok: 'xai',
  kimi: 'moonshot',
  zhipu: 'glm',
  doubao: 'bytedance',
  jimeng: 'bytedance',
  sora: 'openai',
  cosyvoice: 'qwen',
  dashscope: 'qwen',
  kuaishou: 'kling',
  shengshu: 'vidu',
  'fal-ai': 'fal',
  siliconcloud: 'siliconflow',
};

export function orderedModalityVendors(kind: ModalityKind): ModalityVendorOption[] {
  const vendors = MODALITY_VENDORS_BY_KIND[kind];
  const catalogVendors = [
    ...vendors,
    ...GLOBAL_ALL_VENDORS.filter(vendor => !vendors.some(item => item.id === vendor.id)),
    { id: 'other', name: '其他', logoKey: 'unknown', keywords: [] },
  ];
  if (kind === 'voice') return catalogVendors;
  const order = [...new Set(listSelectableModels(kind === 'chat' ? 'multimodal' : kind)
    .map(model => inferVendorFromModelId(model.id, kind)))];
  const rank = (id: string) => {
    const index = order.indexOf(id);
    return index < 0 ? order.length : index;
  };
  return catalogVendors.toSorted((a, b) => rank(a.id) - rank(b.id));
}

function keywordHit(haystack: string, keyword: string): boolean {
  const key = keyword.toLowerCase();
  if (!key) return false;
  if (key.length <= 2) {
    return new RegExp(`(?:^|[^a-z0-9])${key}(?:[^a-z0-9]|$)`).test(haystack);
  }
  return haystack.includes(key);
}

function matchBestVendor(haystack: string, candidates: ModalityVendorOption[]): { id: string; length: number } {
  let bestId = '';
  let bestLength = 0;
  for (const vendor of candidates) {
    for (const keyword of vendor.keywords) {
      if (keywordHit(haystack, keyword) && keyword.length > bestLength) {
        bestLength = keyword.length;
        bestId = vendor.id;
      }
    }
  }
  return { id: bestId, length: bestLength };
}

export function inferVendorFromModelId(rawModelId: string, kind?: ModalityKind): string {
  const findVendor = (value: string) => {
    const local = kind ? matchBestVendor(value, MODALITY_VENDORS_BY_KIND[kind]).id : '';
    return local || matchBestVendor(value, GLOBAL_ALL_VENDORS).id;
  };
  const raw = rawModelId.trim().toLowerCase().replace(/^net-/, '');
  if (!raw) return '';
  const leaf = modelSelectionLeaf(raw);
  return findVendor(leaf) || findVendor(raw.replace(/^fal-ai\//, '').replace(/^openai\//, ''));
}

export function modalityVendorId(kind: ModalityKind, model: Pick<ModalityModelItem, 'modelId' | 'vendor'>): string {
  const inferred = inferVendorFromModelId(model.modelId, kind);
  if (inferred) return inferred;
  const stored = LEGACY_VENDOR_IDS[model.vendor] || model.vendor;
  return GLOBAL_ALL_VENDORS.some(vendor => vendor.id === stored) ? stored : 'other';
}

export function normalizeModelVendor(kind: ModalityKind, model: ModalityModelItem): ModalityModelItem {
  const vendor = modalityVendorId(kind, model);
  return vendor === model.vendor ? model : { ...model, vendor };
}
