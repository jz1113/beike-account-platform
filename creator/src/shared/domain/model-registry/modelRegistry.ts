/**
 * 零上层业务依赖的只读模型注册表底座：
 * 承载批准模型元数据表、ID 规整、DeepSeek / Fal 基础路由标识及生图/生视频静态预设派生，
 * 供 domain/models 与 domain/media 单向依赖，严禁反向引用上层模块。
 */
import { z } from 'zod';
import catalogData from '@shared/data/modelCatalog.json';

export type ModelCapability = 'image' | 'video' | 'multimodal';

type ModelVendorId =
  | 'openai'
  | 'google'
  | 'bytedance'
  | 'alibaba'
  | 'midjourney'
  | 'bfl'
  | 'kuaishou'
  | 'xai'
  | 'minimax'
  | 'sandai'
  | 'anthropic'
  | 'deepseek'
  | 'moonshot'
  | 'vidu'
  | 'zhipu'
  | 'xiaomi'
  | 'meta'
  | 'openmoss';

type VideoAudioSupportType = 'controllable' | 'default_off' | 'prompt_controlled';

interface ApprovedModel {
  id: string;
  capability: ModelCapability;
  vendor: ModelVendorId;
  name: string;
  shortName: string;
  adapter: string;
  docs: string;
  badge?: string;
  description?: string;
  isPrimary?: boolean;
  isThinking?: boolean;
  supportedQualities?: Array<'max' | 'xhigh' | 'high' | 'medium' | 'low'>;
  defaultSize?: string;
  supportEdits?: boolean;
  supportedDurations?: number[];
  supportedResolutions?: Array<'360P' | '480P' | '540P' | '720P' | '768P' | '1080P' | '2K' | '4K'>;
  supportedAspectRatios?: string[];
  audioSupport?: VideoAudioSupportType;
}

const approvedModelSchema: z.ZodType<ApprovedModel> = z.object({
  id: z.string().min(1), capability: z.enum(['image', 'video', 'multimodal']),
  vendor: z.enum(['openai', 'google', 'bytedance', 'alibaba', 'midjourney', 'bfl', 'kuaishou', 'xai', 'minimax', 'sandai', 'anthropic', 'deepseek', 'moonshot', 'vidu', 'zhipu', 'xiaomi', 'meta', 'openmoss']),
  name: z.string().min(1), shortName: z.string().min(1), adapter: z.string().min(1), docs: z.string().min(1),
  badge: z.string().optional(), description: z.string().optional(), isPrimary: z.boolean().optional(), isThinking: z.boolean().optional(),
  supportedQualities: z.array(z.enum(['max', 'xhigh', 'high', 'medium', 'low'])).optional(),
  defaultSize: z.string().optional(), supportEdits: z.boolean().optional(),
  supportedDurations: z.array(z.number().positive()).optional(),
  supportedResolutions: z.array(z.enum(['360P', '480P', '540P', '720P', '768P', '1080P', '2K', '4K'])).optional(),
  supportedAspectRatios: z.array(z.string()).optional(),
  audioSupport: z.enum(['controllable', 'default_off', 'prompt_controlled']).optional(),
}).strict();

const modelCatalogSchema = z.object({
  retiredImageModels: z.array(z.string().regex(/^[a-z0-9]+[a-z0-9.-]*$/)),
  retiredVideoModels: z.array(z.string().regex(/^[a-z0-9]+[a-z0-9._-]*$/)),
  retiredMultimodalModels: z.array(z.string().regex(/^[a-z0-9]+[a-z0-9.-]*$/)),
  models: z.array(approvedModelSchema).min(1),
  aliases: z.record(z.string().min(1)),
  submissionAliases: z.record(z.string().min(1)),
  voice: z.array(z.object({
    id: z.string().min(1), name: z.string().min(1), modality: z.literal('voice'), vendor: z.string().min(1),
    modelId: z.string().min(1), isInfrequent: z.boolean(), isDefault: z.boolean().optional(),
  }).strict()),
  selectionRules: z.array(z.object({ profile: z.string().min(1), pattern: z.string().min(1) }).strict()),
}).strict().superRefine((parsedCatalog, ctx) => {
  const ids = new Set<string>();
  const retired = [...parsedCatalog.retiredMultimodalModels, ...parsedCatalog.retiredImageModels, ...parsedCatalog.retiredVideoModels];
  if (new Set(retired).size !== retired.length) {
    ctx.addIssue({ code: z.ZodIssueCode.custom, message: 'Duplicate retired model ID' });
  }
  for (const model of parsedCatalog.models) {
    const id = model.id.toLowerCase();
    if (ids.has(id)) ctx.addIssue({ code: z.ZodIssueCode.custom, message: `Duplicate model: ${model.id}` });
    ids.add(id);
  }
  for (const target of Object.values(parsedCatalog.aliases)) {
    if (!ids.has(target.toLowerCase())) ctx.addIssue({ code: z.ZodIssueCode.custom, message: `Unknown alias target: ${target}` });
  }
  for (const rule of parsedCatalog.selectionRules) {
    if (rule.profile !== 'voice' && !ids.has(rule.profile.toLowerCase())) ctx.addIssue({ code: z.ZodIssueCode.custom, message: `Unknown profile: ${rule.profile}` });
    try { new RegExp(`^(?:${rule.pattern})$`, 'i'); }
    catch { ctx.addIssue({ code: z.ZodIssueCode.custom, message: `Invalid profile expression: ${rule.profile}` }); }
  }
});

export const DEFAULT_MULTIMODAL_MODEL_ID = 'gpt-6.2-sol';
export const DEFAULT_ASSISTANT_MODEL_ID = DEFAULT_MULTIMODAL_MODEL_ID;

const catalog = modelCatalogSchema.parse(catalogData);
const retiredMultimodalModels = new Set(catalog.retiredMultimodalModels);
const retiredImageModels = new Set(catalog.retiredImageModels);
const retiredVideoModels = new Set(catalog.retiredVideoModels);
export const APPROVED_MODELS: readonly ApprovedModel[] = catalog.models.filter(model => !isRetiredModel(model.id));
const selectionRules = catalog.selectionRules;
export const APPROVED_VOICE_PRESETS = catalog.voice;

const BY_ID = new Map(catalog.models.map((m) => [m.id.toLowerCase(), m]));
const SELECTION_RULES = selectionRules.map(({ profile, pattern }) => ({
  voice: profile === 'voice',
  profile: BY_ID.get(profile.toLowerCase()),
  pattern: new RegExp(`^(?:${pattern})$`, 'i'),
}));

export const DEEPSEEK_BASE_URL = 'https://api.deepseek.com';
const DEEPSEEK_ROUTE_PREFIX = 'deepseek-official:';
const DEEPSEEK_MODELS = [
  { id: 'deepseek-flash', name: 'DeepSeek-V4.1-Flash', vision: true },
  { id: 'deepseek-v4-pro', name: 'DeepSeek-V4-Pro', vision: false },
] as const;
export const deepSeekRouteId = (id: string) => `${DEEPSEEK_ROUTE_PREFIX}${id}`;
export const isDeepSeekRoute = (id: string) => id.startsWith(DEEPSEEK_ROUTE_PREFIX);
export const deepSeekModelId = (id: string) => (isDeepSeekRoute(id) ? id.slice(DEEPSEEK_ROUTE_PREFIX.length) : id);
export const deepSeekModel = (id: string) => DEEPSEEK_MODELS.find((model) => model.id === deepSeekModelId(id));
function approvedDeepSeekModel(route: string): ApprovedModel | undefined {
  const model = isDeepSeekRoute(route) ? deepSeekModel(route) : undefined;
  return model
    ? {
        id: route,
        name: model.name,
        shortName: model.name,
        vendor: 'deepseek',
        capability: 'multimodal',
        adapter: 'chat-completions',
        isThinking: true,
        docs: 'https://api-docs.deepseek.com/api/create-chat-completion/',
      }
    : undefined;
}

function stripCatalogRoutePrefix(id: string): string {
  return id.trim().replace(/^(?:(?:cloud|openai-responses|deepseek(?:-official)?):)+/i, '');
}

export function modelSelectionLeaf(id: string): string {
  const raw = stripCatalogRoutePrefix(id);
  return raw.slice(raw.lastIndexOf('/') + 1).replace(/^net-/i, '');
}

export function isRetiredModel(id: string): boolean {
  const normalized = stripCatalogRoutePrefix(id).toLowerCase();
  const route = normalized.replace(/\/(?:edit|text-to-image)$/, '');
  const leaf = (route.split(/[/:]/).at(-1) ?? '').replace(/^net-/, '');
  const textModel = leaf.replace(/^fal-vision-/, '');
  if (retiredMultimodalModels.has(textModel) || retiredMultimodalModels.has(catalog.aliases[textModel] ?? '')) return true;
  const videoModel = leaf.replace(/-(?:2k|4k)$/, '');
  if (retiredVideoModels.has(videoModel) || retiredVideoModels.has(catalog.aliases[videoModel] ?? '')
    || retiredVideoModels.has(catalog.aliases[normalized] ?? '')) return true;
  const imageModel = leaf.replace(/-(?:512px|1k|2k|4k|hd)$/, '');
  return retiredImageModels.has(imageModel) || retiredImageModels.has(catalog.aliases[imageModel] ?? '');
}

/** 按家族与代际规则返回展示排序序号。 */
export function modelDisplayRank(id: string): number {
  const leaf = modelSelectionLeaf(id);
  const index = SELECTION_RULES.findIndex((rule) => !rule.voice && rule.profile && rule.pattern.test(leaf));
  return index < 0 ? SELECTION_RULES.length : index;
}

export function compareModelDisplayOrder(a: string, b: string): number {
  return modelDisplayRank(a) - modelDisplayRank(b);
}

/** 筛选当前可选模型；历史档案仍可通过 getApprovedModel 读取。 */
export function getSelectableModel(id: string, cap?: ModelCapability): ApprovedModel | undefined {
  if (isRetiredModel(id)) return undefined;
  const leaf = modelSelectionLeaf(id);
  const profile = selectionProfile(leaf, cap);
  if (!profile) return undefined;
  return BY_ID.get(leaf.toLowerCase()) ?? (isRetiredModel(profile.id)
    ? { ...profile, id: leaf, name: leaf, shortName: leaf }
    : profile);
}

function selectionProfile(leaf: string, capability?: ModelCapability): ApprovedModel | undefined {
  return SELECTION_RULES.find((item) => item.profile && item.pattern.test(leaf) &&
    (!capability || item.profile.capability === capability))?.profile;
}
export function isSelectableVoiceModel(id: string): boolean {
  const leaf = id.trim().split('/').at(-1) || '';
  return SELECTION_RULES.some((rule) => rule.voice && rule.pattern.test(leaf));
}

export function listSelectableModels(cap?: ModelCapability): ApprovedModel[] {
  return APPROVED_MODELS.filter((item) => (!cap || item.capability === cap) && getSelectableModel(item.id, item.capability))
    .sort((a, b) => compareModelDisplayOrder(a.id, b.id));
}

export function canonicalModelId(id: string): string {
  const route = stripCatalogRoutePrefix(String(id || ''));
  const leaf = modelSelectionLeaf(route);
  return catalog.aliases[route.toLowerCase()] ?? catalog.aliases[leaf.toLowerCase()] ?? leaf;
}

export function legacyGptImageProfile(id: string): ApprovedModel | undefined {
  const leaf = modelSelectionLeaf(id);
  const match = /^(gpt-image-2(?:\.[56])?)(?:-(flare|sunburst|pro|fast))?(?:-20[0-9]{2}-[0-9]{2}-[0-9]{2})?(?:-(?:2k|4k|all|vip))?$/i.exec(leaf);
  if (leaf.toLowerCase() === 'image2-4k') return BY_ID.get('gpt-image-2');
  if (!match) return undefined;
  const variant = match[2] && BY_ID.get(`${match[1]}-${match[2]}`.toLowerCase());
  return variant || BY_ID.get('gpt-image-2');
}

export function getApprovedModel(id: string): ApprovedModel | undefined {
  if (isDeepSeekRoute(id)) return approvedDeepSeekModel(id);
  const canonical = canonicalModelId(id);
  if (!canonical) return undefined;
  const exact = BY_ID.get(id.trim().toLowerCase()) || BY_ID.get(canonical.toLowerCase());
  if (exact) return exact;
  const profile = selectionProfile(modelSelectionLeaf(id)) ?? legacyGptImageProfile(canonical);
  return profile && { ...profile, id: canonical, name: canonical, shortName: canonical };
}

export function isApprovedModel(id: string, cap?: ModelCapability): boolean {
  const found = getApprovedModel(id);
  if (!found) return false;
  return cap ? found.capability === cap : true;
}

/** @internal 仅供单测使用 */
export function listApprovedModels(cap?: ModelCapability): ApprovedModel[] {
  return catalog.models.filter((m) => (cap ? m.capability === cap : true));
}

export function vendorLabel(vendor: ModelVendorId): string {
  const labels: Record<ModelVendorId, string> = {
    openai: 'OpenAI',
    google: 'Google',
    bytedance: 'Bytedance',
    alibaba: 'Alibaba',
    midjourney: 'Midjourney',
    bfl: 'Black Forest Labs',
    kuaishou: 'Kuaishou',
    xai: 'xAI',
    minimax: 'MiniMax',
    sandai: 'Sand AI',
    anthropic: 'Anthropic',
    deepseek: 'DeepSeek',
    moonshot: 'Moonshot',
    vidu: 'Shengshu',
    zhipu: 'Zhipu',
    xiaomi: 'Xiaomi',
    meta: 'Meta',
    openmoss: 'OpenMOSS',
  };
  return labels[vendor];
}

interface ImageGenModel {
  id: string;
  name: string;
  shortName: string;
  provider: string;
  isPrimary?: boolean;
  supportedQualities: ('max' | 'xhigh' | 'high' | 'medium' | 'low')[];
  defaultSize: string;
  supportEdits: boolean;
  badge?: string;
  description?: string;
}

export const IMAGE_GEN_MODELS: ImageGenModel[] = listSelectableModels('image').map((m) => ({
  id: m.id,
  name: m.name,
  shortName: m.shortName,
  provider: vendorLabel(m.vendor),
  isPrimary: m.isPrimary,
  supportedQualities: m.supportedQualities || ['high', 'medium', 'low'],
  defaultSize: m.defaultSize || '1024x1024',
  supportEdits: m.supportEdits ?? true,
  badge: m.badge,
  description: m.description,
}));

export interface VideoGenModel {
  id: string;
  name: string;
  shortName: string;
  provider: string;
  isPrimary?: boolean;
  isNew?: boolean;
  isVip?: boolean;
  badge?: string;
  description: string;
  supportedDurations: number[];
  supportedResolutions: ('360P' | '480P' | '540P' | '720P' | '768P' | '1080P' | '2K' | '4K')[];
  supportedAspectRatios: string[];
  audioSupport?: VideoAudioSupportType;
}

export const VIDEO_GEN_MODELS: VideoGenModel[] = listApprovedModels('video').map((m) => ({
  id: m.id,
  name: m.name,
  shortName: m.shortName,
  provider: vendorLabel(m.vendor),
  isPrimary: m.isPrimary,
  badge: m.badge,
  description: m.description || m.name,
  supportedDurations: m.supportedDurations || [4, 5, 8, 10],
  supportedResolutions: m.supportedResolutions || ['720P', '1080P'],
  supportedAspectRatios: m.supportedAspectRatios || ['16:9', '9:16', '1:1'],
  audioSupport: m.audioSupport,
}));

export function isFalDirectBase(baseUrl?: string): boolean {
  try {
    const url = new URL(baseUrl || '');
    return url.protocol === 'https:' && !url.username && !url.password && !url.port && !url.search && !url.hash
      && ['queue.fal.run', 'fal.run'].includes(url.hostname) && /^\/(?:v1\/*)?$/i.test(url.pathname);
  } catch {
    return false;
  }
}

function isComflyFalBase(baseUrl?: string): boolean {
  try {
    const url = new URL(baseUrl || '');
    const path = url.pathname.replace(/\/+$/, '').replace(/\/v1$/i, '');
    return url.protocol === 'https:' && !url.username && !url.password && !url.port && !url.search && !url.hash
      && ['ai.comfly.org', 'comfly.org'].includes(url.hostname) && (path === '' || path === '/fal');
  } catch {
    return false;
  }
}

export function falRelayBase(baseUrl?: string, explicit = false): string | undefined {
  if (!isComflyFalBase(baseUrl)) return;
  const url = new URL(baseUrl!);
  if (explicit || /^\/fal(?:\/v1)?\/*$/i.test(url.pathname)) return `${url.origin}/fal`;
}

export function isFalVideoBase(baseUrl?: string): boolean {
  return isFalDirectBase(baseUrl) || Boolean(falRelayBase(baseUrl));
}

export function isFalOmniVideoModel(model: string): boolean {
  return /^gemini-omni-1\.[012]-flash$/i.test(model.trim());
}
