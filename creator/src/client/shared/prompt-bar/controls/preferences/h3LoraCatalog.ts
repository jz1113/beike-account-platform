import { apiFetch } from '@client/shared/api/apiClient';
import type { SkillItem } from '@client/shared/skills/model/skillTypes';
import { BUILTIN_LORA_SPECS, MOSS_LORA_SPECS, findLoraSpec } from './h3LoraSpecs';

export interface H3LoraOption {
  alias: string;
  filename: string;
  path: string;
  sizeMb: number;
  isActive: boolean;
  title?: string;
  badge?: string;
  description?: string;
  examplePrompt?: string;
  coverUrl?: string;
}

export interface H3LoraCardMeta {
  alias: string;
  title: string;
  badge: string;
  description: string;
  examplePrompt: string;
  usageGuide: string;
  coverUrl: string;
  gradientClass: string;
  sizeMb: number;
  isActive: boolean;
  isBuiltin: boolean;
  isPreset: boolean;
  recommendedScale: number;
  sampleRefImages?: readonly string[];
}

const FALLBACK_GRADIENT = 'from-amber-500/15 via-orange-500/10 to-slate-900/10 dark:from-amber-500/20 dark:via-orange-500/15 dark:to-white/5';

const FALLBACK_PALETTES = [
  { bg1: '#0f172a', bg2: '#1e3a8a', accent: '#38bdf8', soft: '#93c5fd' },
  { bg1: '#1e1b4b', bg2: '#6b21a8', accent: '#e879f9', soft: '#f0abfc' },
  { bg1: '#064e3b', bg2: '#0f766e', accent: '#34d399', soft: '#6ee7b7' },
  { bg1: '#451a03', bg2: '#9a3412', accent: '#fbbf24', soft: '#fcd34d' },
  { bg1: '#18181b', bg2: '#3f3f46', accent: '#a1a1aa', soft: '#e4e4e7' },
] as const;

function escapeXml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;');
}

function hashAlias(alias: string): number {
  let h = 0;
  for (let i = 0; i < alias.length; i++) {
    h = (h * 31 + alias.charCodeAt(i)) >>> 0;
  }
  return h;
}

/** 将英文下划线/连字符别名格式化为友好标题，中文目录名保持原样 */
export function formatLoraAliasTitle(alias: string): string {
  const trimmed = alias.trim();
  if (!trimmed) return '';
  if (/[\u4e00-\u9fff]/.test(trimmed)) return trimmed;
  const words = trimmed
    .split(/[_\-/]+/)
    .map((part) => part.trim())
    .filter(Boolean);
  if (words.length === 0) return trimmed;
  return words
    .map((word) => (/^v\d+$/i.test(word) ? word.toUpperCase() : word.charAt(0).toUpperCase() + word.slice(1)))
    .join(' ');
}

/** 为云端新加入但尚未提供封面图的 LoRA 生成稳定的 16:9 SVG 视觉封面 */
export function buildFallbackLoraCoverDataUrl(alias: string, title: string, sizeMb = 0): string {
  const palette = FALLBACK_PALETTES[hashAlias(alias) % FALLBACK_PALETTES.length];
  const safeTitle = escapeXml((title || alias).slice(0, 26));
  const safeAlias = escapeXml(alias.slice(0, 34));
  const sizeTag = sizeMb > 0 ? `${sizeMb.toFixed(0)} MB` : 'MiniMax-H3-Image';
  const svg = [
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 360">',
    '<defs>',
    `<linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="${palette.bg1}"/><stop offset="100%" stop-color="${palette.bg2}"/></linearGradient>`,
    `<radialGradient id="r" cx="0.78" cy="0.22" r="0.65"><stop offset="0%" stop-color="${palette.accent}" stop-opacity="0.35"/><stop offset="100%" stop-color="${palette.accent}" stop-opacity="0"/></radialGradient>`,
    '</defs>',
    '<rect width="640" height="360" fill="url(#g)"/>',
    '<rect width="640" height="360" fill="url(#r)"/>',
    '<g stroke="#ffffff" stroke-opacity="0.08" stroke-width="1">',
    '<circle cx="500" cy="96" r="76" fill="none"/>',
    '<circle cx="500" cy="96" r="122" fill="none"/>',
    '</g>',
    `<text x="40" y="236" fill="${palette.soft}" font-family="ui-monospace,SFMono-Regular,Menlo,monospace" font-size="16" font-weight="600" letter-spacing="1.2">${safeAlias} · ${escapeXml(sizeTag)}</text>`,
    `<text x="40" y="286" fill="#ffffff" font-family="system-ui,-apple-system,sans-serif" font-size="34" font-weight="700">${safeTitle}</text>`,
    '</svg>',
  ].join('');
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}

export function isMiniMaxH3SelfHostUrl(raw?: string): boolean {
  const trimmed = raw?.trim();
  if (!trimmed) return false;
  try {
    const parsed = new URL(trimmed);
    const host = parsed.hostname.toLowerCase();
    if (['6006', '16006', '6007', '16007'].includes(parsed.port) && (host === '127.0.0.1' || host === 'localhost' || host === '::1' || host === '[::1]')) {
      return true;
    }
    return ['seetacloud.com', 'autodl.com', 'autodl.pro'].some((d) => host === d || host.endsWith(`.${d}`));
  } catch {
    return false;
  }
}

function resolveCoverUrl(remoteCover: string | undefined, localCover: string | undefined, alias: string, title: string, sizeMb: number): string {
  const remote = remoteCover?.trim() || '';
  // 远端若配置了外部独立图片 URL 则优先采信；data:image/* 缩略图则优先使用本地 1280x720 Retina 对比封面
  if (remote && !remote.startsWith('data:image/')) return remote;
  if (localCover) return localCover;
  if (remote) return remote;
  return buildFallbackLoraCoverDataUrl(alias, title, sizeMb);
}

export function resolveH3LoraCardMeta(option: H3LoraOption | string): H3LoraCardMeta {
  const item: H3LoraOption = typeof option === 'string'
    ? { alias: option, filename: '', path: '', sizeMb: 0, isActive: false }
    : option;
  const alias = item.alias.trim();
  const builtin = BUILTIN_LORA_SPECS[alias];
  if (builtin) {
    const title = builtin.title || item.title?.trim() || alias;
    return {
      alias,
      title,
      badge: item.badge?.trim() || builtin.badge,
      description: item.description?.trim() || builtin.description,
      examplePrompt: item.examplePrompt?.trim() || builtin.examplePrompt,
      usageGuide: builtin.usageGuide,
      coverUrl: resolveCoverUrl(item.coverUrl, builtin.coverUrl, alias, title, item.sizeMb),
      gradientClass: builtin.gradientClass,
      sizeMb: item.sizeMb,
      isActive: item.isActive,
      isBuiltin: true,
      isPreset: false,
      recommendedScale: builtin.recommendedScale,
      sampleRefImages: builtin.sampleRefImages,
    };
  }
  const moss = MOSS_LORA_SPECS[alias];
  if (moss) {
    const title = moss.title || item.title?.trim() || alias;
    return {
      alias,
      title,
      badge: item.badge?.trim() || moss.badge,
      description: item.description?.trim() || moss.description,
      examplePrompt: item.examplePrompt?.trim() || moss.examplePrompt,
      usageGuide: moss.usageGuide,
      coverUrl: resolveCoverUrl(item.coverUrl, moss.coverUrl, alias, title, item.sizeMb),
      gradientClass: moss.gradientClass,
      sizeMb: item.sizeMb,
      isActive: item.isActive,
      isBuiltin: false,
      isPreset: Boolean(moss.isPreset || item.path.startsWith('preset:')),
      recommendedScale: moss.recommendedScale,
      sampleRefImages: moss.sampleRefImages,
    };
  }
  const title = item.title?.trim() || formatLoraAliasTitle(alias) || alias;
  const description = item.description?.trim()
    || `MiniMax-H3-Image 动态挂载 LoRA（${alias}），部署目录新增权重自动同步，可搭配参考图或文字提示词直接出图。`;
  const examplePrompt = item.examplePrompt?.trim()
    || `使用 ${alias} 风格生成高质量画面，光影细腻、主体质感突出。`;
  return {
    alias,
    title,
    badge: item.badge?.trim() || '动态 LoRA',
    description,
    examplePrompt,
    usageGuide: [
      '### 使用方式',
      `1. 当前 LoRA 来自云端部署目录自动发现（别名 \`${alias}\`${item.sizeMb > 0 ? `，权重大小 \`${item.sizeMb.toFixed(0)} MB\`` : ''}）。`,
      '2. 选中“立即使用”后将自动切换到图片生成与 `MiniMax-H3-Image` 模型。',
      '3. 可在上方调整 LoRA 强度（推荐 `0.8 ~ 1.0`），结合提示词或参考图生成画面。',
    ].join('\n'),
    coverUrl: resolveCoverUrl(item.coverUrl, undefined, alias, title, item.sizeMb),
    gradientClass: FALLBACK_GRADIENT,
    sizeMb: item.sizeMb,
    isActive: item.isActive,
    isBuiltin: false,
    isPreset: item.path.startsWith('preset:'),
    recommendedScale: 1.0,
  };
}

/** 将 LoRA 元数据映射为与技能列表完全同构的 SkillItem，统一渲染 SkillCard */
export function loraCardToSkillItem(card: H3LoraCardMeta): SkillItem {
  const category = card.isBuiltin ? '内置 LoRA' : card.isPreset ? '预设 LoRA' : '动态 LoRA';
  return {
    id: `lora:${card.alias}`,
    runtime: 'assistant',
    presentation: 'creation',
    title: card.title,
    description: card.description,
    models: '',
    category,
    genres: ['图片'],
    coverUrl: card.coverUrl,
    author: '贝壳',
    isBuiltin: true,
    defaultImageModel: 'minimax-h3-image',
    example: {
      prompt: card.examplePrompt,
      referenceImages: [...(card.sampleRefImages ?? [])],
    },
    prompt: card.usageGuide,
  };
}

export function filterH3LoraCards(cards: readonly H3LoraCardMeta[], query: string): H3LoraCardMeta[] {
  const q = query.trim().toLowerCase();
  if (!q) return [...cards];
  return cards.filter((card) =>
    card.alias.toLowerCase().includes(q)
    || card.title.toLowerCase().includes(q)
    || card.badge.toLowerCase().includes(q)
    || card.description.toLowerCase().includes(q),
  );
}

export function formatH3LoraChipLabel(alias: string, scale?: number): string {
  const trimmed = alias.trim();
  if (!trimmed) return '';
  const spec = findLoraSpec(trimmed);
  const label = spec ? (spec.shortTitle || spec.title) : formatLoraAliasTitle(trimmed) || trimmed;
  if (typeof scale === 'number' && Math.abs(scale - 1.0) >= 0.01) {
    return `${label} · ${scale.toFixed(1)}`;
  }
  return label;
}

export async function fetchH3Loras(baseUrl?: string): Promise<{
  supported: boolean;
  loras: H3LoraOption[];
  warning: string;
}> {
  const query = isMiniMaxH3SelfHostUrl(baseUrl) ? `?baseUrl=${encodeURIComponent(baseUrl!.trim())}` : '';
  const res = await apiFetch(`/api/generate/h3-loras${query}`, { method: 'GET' });
  const data = (await res.json()) as {
    supported?: boolean;
    loras?: H3LoraOption[];
    warning?: string;
  };
  return {
    supported: data?.supported !== false,
    loras: Array.isArray(data?.loras) ? data.loras : [],
    warning: typeof data?.warning === 'string' ? data.warning : '',
  };
}
