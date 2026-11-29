import type { ModelPricingMatrixItem } from '@shared/contracts/admin';
import {
  APPROVED_VOICE_PRESETS,
  compareModelDisplayOrder,
  getApprovedModel,
} from '@shared/domain/models/modelCatalog';
import { getVendorDisplayName, inferVendorId, VENDOR_PRIORITY } from '@shared/domain/models/modelSorting';
import { isMainstreamPricingModel, normalizePricingModality, type PricingModalityId } from './pricingCatalogOrder';

export interface PlazaCatalogEntry {
  item: ModelPricingMatrixItem;
  modality: PricingModalityId;
  vendorId: string;
  vendorName: string;
  isArchived: boolean;
}

export interface PlazaVendorGroup {
  vendorId: string;
  vendorName: string;
  items: PlazaCatalogEntry[];
}

export interface PlazaModelProfile {
  description: string;
  badgeText?: string;
  badgeTone?: 'lime' | 'info' | 'warning' | 'neutral';
  tags: string[];
  billingSummary: string;
  inputCaps: Array<{ id: 'text' | 'image' | 'audio' | 'video' | 'edit'; label: string; supported: boolean }>;
  outputCaps: Array<{ id: 'text' | 'image' | 'video' | 'audio'; label: string; supported: boolean }>;
  specPairs: Array<{ label: string; value: string }>;
}

function softCoverGradient(glowColor: string): string {
  return `radial-gradient(ellipse 75% 85% at 50% 42%, ${glowColor}, rgba(246, 247, 249, 0.94) 76%), #F6F7F9`;
}

const VENDOR_GLOW_COLORS: Record<string, string> = {
  openai: 'rgba(16, 185, 129, 0.11)',
  google: 'rgba(59, 130, 246, 0.12)',
  bytedance: 'rgba(6, 182, 212, 0.12)',
  anthropic: 'rgba(234, 88, 12, 0.09)',
  alibaba: 'rgba(99, 102, 241, 0.11)',
  deepseek: 'rgba(37, 99, 235, 0.11)',
  xai: 'rgba(63, 63, 70, 0.08)',
  kuaishou: 'rgba(20, 184, 166, 0.11)',
  minimax: 'rgba(244, 63, 94, 0.09)',
  vidu: 'rgba(14, 165, 233, 0.11)',
  zhipu: 'rgba(79, 70, 229, 0.10)',
  moonshot: 'rgba(51, 65, 85, 0.09)',
  bfl: 'rgba(82, 82, 91, 0.08)',
  flux: 'rgba(82, 82, 91, 0.08)',
  midjourney: 'rgba(99, 102, 241, 0.10)',
  meta: 'rgba(37, 99, 235, 0.10)',
  xiaomi: 'rgba(249, 115, 22, 0.10)',
  suno: 'rgba(245, 158, 11, 0.10)',
  runway: 'rgba(24, 24, 27, 0.07)',
  luma: 'rgba(16, 185, 129, 0.09)',
  pika: 'rgba(236, 72, 153, 0.08)',
  ideogram: 'rgba(39, 39, 42, 0.07)',
  recraft: 'rgba(14, 165, 233, 0.09)',
  stability: 'rgba(139, 92, 246, 0.09)',
  hunyuan: 'rgba(37, 99, 235, 0.09)',
  elevenlabs: 'rgba(24, 24, 27, 0.07)',
  mistral: 'rgba(249, 115, 22, 0.09)',
};

const DEFAULT_GRADIENT = softCoverGradient('rgba(113, 113, 122, 0.06)');

export function vendorCoverGradient(vendorId: string): string {
  const glow = VENDOR_GLOW_COLORS[vendorId];
  return glow ? softCoverGradient(glow) : DEFAULT_GRADIENT;
}

export function unitSuffixLabel(unit?: string): string {
  if (unit === 'image') return '张';
  if (unit === 'second') return '秒';
  return '次';
}

export function modalityCapabilityLabel(item: ModelPricingMatrixItem): string {
  switch (normalizePricingModality(item.modality)) {
    case 'image':
      return '图像生成 · 按张积分';
    case 'video':
      return item.billing === 'token' ? '视频生成 · 输入/输出 Tokens' : '视频生成 · 按秒计费';
    case 'voice':
      return '音频合成 · 按次计费';
    default:
      return '多模态对话 · 输入/输出 Tokens';
  }
}

export function modalityEndpointHint(item: ModelPricingMatrixItem): {
  method: string;
  path: string;
  sampleBody: Record<string, unknown>;
  streamsEvents?: boolean;
} {
  switch (normalizePricingModality(item.modality)) {
    case 'image':
      return {
        method: 'POST',
        path: '/api/generate/image',
        sampleBody: {
          model: item.modelId,
          prompt: '极简白色工作室产品摄影，柔和自然光影',
          aspectRatio: '1:1',
        },
      };
    case 'video':
      return {
        method: 'POST',
        path: '/api/generate/video',
        sampleBody: {
          model: item.modelId,
          prompt: '镜头缓推展示画面主体细节与景深变化',
          duration: 5,
          aspectRatio: '16:9',
        },
      };
    case 'voice':
      return {
        method: 'POST',
        path: '/api/generate/audio',
        sampleBody: {
          model: item.modelId,
          text: '欢迎使用贝壳AGI统一算力调度平台。',
        },
      };
    default:
      return {
        method: 'POST',
        path: '/api/assistant/turn/start',
        streamsEvents: true,
        sampleBody: {
          model: item.modelId,
          textProtocol: 'auto',
          reasoningEffort: 'medium',
          messages: [{ role: 'user', content: '你好，请简述模型能力特点。' }],
        },
      };
  }
}

/** 结合静态注册表与动态计费模型，提取准确的模型介绍、输入/输出能力与真实规格参数。 */
export function getPlazaModelProfile(item: ModelPricingMatrixItem): PlazaModelProfile {
  const approved = getApprovedModel(item.modelId);
  const voicePreset = APPROVED_VOICE_PRESETS.find((v) => v.modelId.toLowerCase() === item.modelId.toLowerCase());
  const mod = normalizePricingModality(item.modality);

  const fallbackDesc: Record<PricingModalityId, string> = {
    multimodal: '多模态对话与推理模型，支持文本及视觉理解输入，按实际输入/输出 Tokens 结算。',
    image: approved?.supportEdits
      ? '高清图像生成与视觉编辑模型，支持文本生图与参考图重绘，按张整数积分计费。'
      : '高清图像生成模型，针对画面构图、细节与色彩表现优化，按张整数积分计费。',
    video:
      item.billing === 'token'
        ? 'AI 视频生成模型，支持文生视频与图生视频工作流，按实际输入/输出 Tokens 结算。'
        : 'AI 视频生成模型，支持文生视频与图生视频，按生成时长（秒）计费。',
    voice: voicePreset
      ? `${voicePreset.name} 语音合成模型，输出自然流畅的高保真音频流。`
      : '高自然度语音合成与音频生成模型，支持稳定输出并按调用次数计费。',
  };

  const explicitDesc = item.description?.trim() || approved?.description?.trim();
  const trimmedName = item.name?.trim() || '';
  const hasDistinctName = Boolean(trimmedName && trimmedName.toLowerCase() !== item.modelId.trim().toLowerCase());
  const description =
    explicitDesc || (hasDistinctName ? `${trimmedName} — ${fallbackDesc[mod]}` : fallbackDesc[mod]);

  let badgeText: string | undefined;
  let badgeTone: PlazaModelProfile['badgeTone'];
  const customOrApprovedBadge = item.badge?.trim() || approved?.badge;
  if (customOrApprovedBadge) {
    if (customOrApprovedBadge.toLowerCase() === 'deprecated') {
      badgeText = '旧版兼容';
      badgeTone = 'warning';
    } else {
      badgeText = customOrApprovedBadge;
      badgeTone = customOrApprovedBadge.includes('Comfly') || customOrApprovedBadge.includes('热门') ? 'info' : 'lime';
    }
  } else if (approved?.isPrimary) {
    badgeText = '主力推荐';
    badgeTone = 'lime';
  } else if (approved?.isThinking) {
    badgeText = '深度推理';
    badgeTone = 'info';
  }

  const tags: string[] = [];
  if (mod === 'multimodal') {
    tags.push('1M Tokens');
    if (approved?.isThinking) tags.push('深度思考');
    tags.push('视觉理解');
  } else if (mod === 'image') {
    tags.push('按张计费');
    if (approved?.supportEdits) tags.push('支持修图');
    if (approved?.supportedQualities?.includes('max')) tags.push('超清画质');
    else if (approved?.defaultSize) tags.push(approved.defaultSize);
  } else if (mod === 'video') {
    tags.push(item.billing === 'token' ? 'Tokens 计费' : '按秒计费');
    const res = approved?.supportedResolutions;
    if (res && res.length > 0) tags.push(`最高 ${res[res.length - 1]}`);
    const durs = approved?.supportedDurations;
    if (durs && durs.length > 0) tags.push(`${Math.min(...durs)}–${Math.max(...durs)}s`);
  } else {
    tags.push('按次计费', '语音合成');
  }

  const inputCaps: PlazaModelProfile['inputCaps'] = [
    { id: 'text', label: '文本指令', supported: true },
    { id: 'image', label: '图像参考', supported: mod === 'multimodal' || mod === 'image' || mod === 'video' },
    { id: 'edit', label: '局部编辑', supported: Boolean(approved?.supportEdits) },
    { id: 'video', label: '视频理解', supported: mod === 'video' || (mod === 'multimodal' && /gemini|gpt-6/i.test(item.modelId)) },
    { id: 'audio', label: '音频输入', supported: mod === 'voice' || (mod === 'video' && approved?.audioSupport === 'controllable') },
  ];

  const outputCaps: PlazaModelProfile['outputCaps'] = [
    { id: 'text', label: '文本流式', supported: mod === 'multimodal' },
    { id: 'image', label: '图像生成', supported: mod === 'image' },
    { id: 'video', label: '视频生成', supported: mod === 'video' },
    { id: 'audio', label: '音频输出', supported: mod === 'voice' || approved?.audioSupport === 'controllable' },
  ];

  const specPairs: Array<{ label: string; value: string }> = [];
  if (approved?.defaultSize) specPairs.push({ label: '默认尺寸', value: approved.defaultSize });
  if (approved?.supportedQualities?.length) {
    specPairs.push({ label: '支持画质', value: approved.supportedQualities.join(' / ') });
  }
  if (approved?.supportedResolutions?.length) {
    specPairs.push({ label: '分辨率', value: approved.supportedResolutions.join(' / ') });
  }
  if (approved?.supportedDurations?.length) {
    specPairs.push({ label: '时长选项', value: approved.supportedDurations.map((d) => `${d}s`).join(' · ') });
  }
  if (approved?.supportedAspectRatios?.length) {
    specPairs.push({ label: '支持比例', value: approved.supportedAspectRatios.slice(0, 6).join(' · ') });
  }
  if (approved?.audioSupport) {
    const audioMap = { controllable: '可控原生音轨', default_off: '默认静音', prompt_controlled: '提示词控音' };
    specPairs.push({ label: '音轨能力', value: audioMap[approved.audioSupport] || approved.audioSupport });
  }

  return {
    description,
    badgeText,
    badgeTone,
    tags: tags.slice(0, 3),
    billingSummary: modalityCapabilityLabel(item),
    inputCaps,
    outputCaps,
    specPairs,
  };
}

/** 构造模型广场目录条目：默认仅展示主力现役模型，支持切换显示归档/历史兼容模型。 */
export function buildPlazaCatalogEntries(
  models: readonly ModelPricingMatrixItem[],
  includeArchived = false,
): PlazaCatalogEntry[] {
  return models
    .filter((m) => includeArchived || isMainstreamPricingModel(m))
    .map((m) => {
      const mod = normalizePricingModality(m.modality);
      const vId = inferVendorId(m.modelId, m.vendor) || 'other';
      return {
        item: m,
        modality: mod,
        vendorId: vId,
        vendorName: getVendorDisplayName(vId),
        isArchived: !isMainstreamPricingModel(m),
      };
    });
}

/** 将筛选后的模型按系统厂商优先级分组，同厂商内部按推荐代际序排列。 */
export function groupPlazaEntriesByVendor(entries: readonly PlazaCatalogEntry[]): PlazaVendorGroup[] {
  const map = new Map<string, PlazaVendorGroup>();
  for (const entry of entries) {
    let group = map.get(entry.vendorId);
    if (!group) {
      group = { vendorId: entry.vendorId, vendorName: entry.vendorName, items: [] };
      map.set(entry.vendorId, group);
    }
    group.items.push(entry);
  }

  for (const group of map.values()) {
    group.items.sort((a, b) => compareModelDisplayOrder(a.item.modelId, b.item.modelId));
  }

  return Array.from(map.values()).sort((a, b) => {
    const ia = VENDOR_PRIORITY.indexOf(a.vendorId);
    const ib = VENDOR_PRIORITY.indexOf(b.vendorId);
    const ea = ia >= 0 ? ia : 999;
    const eb = ib >= 0 ? ib : 999;
    if (ea !== eb) return ea - eb;
    return b.items.length - a.items.length;
  });
}
