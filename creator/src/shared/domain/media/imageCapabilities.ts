import {
  GEMINI_MAX_REFERENCE_IMAGES,
  geminiSupportedAspectRatios,
  geminiSupportedResolutions,
  geminiSupports512px,
  isDedicated4kModelId,
  isGeminiImageModel,
  isSuffix2kModelId,
} from '@shared/domain/model-registry/imageModelSpecs';
import { falRelayBase, isFalDirectBase } from '@shared/domain/model-registry/modelRegistry';
import { isMetasoBase, isMiniMaxH3SelfHostBase, isMiniMaxOfficialBase, isMoarkBase, isSoonStudioBase } from './videoChannels';

export type ImageCapabilityResolution = '512px' | '1K' | '2K' | '4K';
/** Legacy storage uses quality names for pixel tiers; output quality is a separate field. */
export type ImageOutputTier = '512px' | 'low' | 'medium' | 'high';
type ImageCapabilityQuality = 'low' | 'medium' | 'high' | 'xhigh' | 'max';

export interface ImageCapability {
  resolutions: ImageCapabilityResolution[];
  strength: 'quality' | 'prompt-extend' | 'none';
  sendsQuality: boolean;
  supportsTransparentBackground?: boolean;
  supportsCustomSize?: boolean;
  supportsLora?: boolean;
  qualities?: ImageCapabilityQuality[];
  rewrite?: 'toggle' | 'thinking' | 'rewrite-and-thinking';
  aspectRatios?: string[];
  maxReferenceImages?: number;
}

const DEFAULT_IMAGE_RATIOS = ['smart', '1:1', '9:16', '16:9', '3:4', '4:3', '3:2', '2:3', '5:4', '4:5', '21:9'];
const GPT_IMAGE_STANDARD_RATIOS = ['smart', '1:1', '3:2', '2:3'];
const GROK_GATEWAY_RATIOS = ['1:1', '2:3', '3:2', '9:16', '16:9'];
const ALL_RESOLUTIONS: ImageCapabilityResolution[] = ['1K', '2K', '4K'];
const SEEDREAM_GATEWAY_PRO_RATIOS = ['1:1', '16:9', '9:16', '4:3', '3:4', '3:2', '2:3'];
const SEEDREAM_RATIOS = ['21:9', '16:9', '3:2', '4:3', '1:1', '3:4', '2:3', '9:16'];
const OUTPUT_RESOLUTIONS = { '512px': '512px', low: '1K', medium: '2K', high: '4K' } as const;

export function imageOutputResolution(tier: string): ImageCapabilityResolution {
  return OUTPUT_RESOLUTIONS[tier as ImageOutputTier] ?? '4K';
}

export function imageOutputTier(resolution: ImageCapabilityResolution): ImageOutputTier {
  return resolution === '512px' ? '512px' : resolution === '1K' ? 'low' : resolution === '2K' ? 'medium' : 'high';
}

export function resolveImageOutputTier(tier: ImageOutputTier, caps: ImageCapability): ImageOutputTier {
  if (!caps.resolutions.length || caps.resolutions.includes(imageOutputResolution(tier))) return tier;
  return imageOutputTier(caps.resolutions.includes('2K') ? '2K' : caps.resolutions.at(-1)!);
}

export function isRetiredImageAspect(value: unknown): boolean {
  return value === '1:2' || value === '2:1' || value === '9:21';
}

export function imageAspectChoices(caps: ImageCapability): string[] {
  const available = caps.aspectRatios ?? DEFAULT_IMAGE_RATIOS;
  return [...DEFAULT_IMAGE_RATIOS.filter(id => available.includes(id)), ...available.filter(id => !DEFAULT_IMAGE_RATIOS.includes(id))];
}

export function resolveImageAspect(aspect: string, caps: ImageCapability): string {
  const ratios = imageAspectChoices(caps);
  const id = aspect === 'auto' ? 'smart' : aspect;
  if (ratios.includes(id)) return id;
  return ratios.includes('3:4') ? '3:4' : ratios[0];
}

export function resolveImageGenerationQuality(quality: string | undefined, caps: ImageCapability) {
  if (caps.strength !== 'quality') return undefined;
  return caps.qualities?.find(value => value === quality)
    ?? (caps.qualities?.includes('high') ? 'high' : caps.qualities?.at(-1));
}

function isFalQwenImage3(model = ''): boolean {
  return /^(?:alibaba\/)?qwen-image-3(?:\/(?:text-to-image|edit)|-(?:1k|2k|4k|hd|preview))?$/i.test(model.trim());
}

function isH3Image(model: string): boolean {
  return /^(?:(?:minimax-)?h3-image(?:-highspeed)?|minimax\/h3-image(?:\/(?:text-to-image|edit))?)$/i.test(model.trim());
}

/** Known models require an implemented channel protocol, including manually entered routes. */
function isSelfHostImageRoute(protocol?: string, baseUrl?: string): boolean {
  const kind = protocol?.trim().toLowerCase();
  return (
    kind === 'minimax_h3' ||
    kind === 'minimax-h3-selfhost' ||
    kind === 'nvidia_selfhost' ||
    kind === 'nvidia-selfhost' ||
    isMiniMaxH3SelfHostBase(baseUrl)
  );
}

function isSelfHostQwenImage21(model: string): boolean {
  return /^(?:qwen-image-2[.-]1(?:-turbo)?|qwen21)$/i.test(model.trim());
}

function isSelfHostMossImage(model: string): boolean {
  return /^(?:moss-image-sft|moss-image|moss)$/i.test(model.trim());
}

function isSelfHostFluxKlein(model: string): boolean {
  return /^(?:flux\.?2-klein-4b|flux-klein-4b)$/i.test(model.trim());
}

export function imageModelSupportsChannel(model: string, baseUrl?: string, protocol?: string): boolean {
  const kind = protocol?.trim().toLowerCase();
  const soon = isSoonStudioBase(baseUrl) || !baseUrl?.trim();
  const fal = !['dashscope', 'qwen', 'qianwen', 'gemini', 'google', 'template', 'custom-template'].includes(kind ?? '')
    && (isFalDirectBase(baseUrl) || Boolean(falRelayBase(baseUrl, kind === 'fal')) || soon);
  if (isFalQwenImage3(model) || /^(?:(?:meta|fal-ai)\/)?muse-image(?:\/(?:text-to-image|edit)|-(?:1k|2k|4k|hd|preview))?$/i.test(model.trim())) return fal;
  if (isH3Image(model)) {
    if (isSelfHostImageRoute(kind, baseUrl)) {
      return !/-highspeed$/i.test(model.trim());
    }
    const official = !kind || ['openai', 'openai-compatible', 'custom'].includes(kind);
    const moark = isMoarkBase(baseUrl) && model.trim().toLowerCase() === 'minimax-h3-image';
    const standard = !/-highspeed$/i.test(model.trim());
    return (official && (isMiniMaxOfficialBase(baseUrl) || moark || (standard && (isMetasoBase(baseUrl) || soon)))) || (fal && standard);
  }
  if (isSelfHostMossImage(model) || isSelfHostFluxKlein(model)) {
    return isSelfHostImageRoute(kind, baseUrl) || !baseUrl?.trim();
  }
  if (isSelfHostQwenImage21(model) && isSelfHostImageRoute(kind, baseUrl)) return true;
  if (isNativeDashscopeImageModel(model)) return kind === 'dashscope' || isDashScopeBase(baseUrl);
  return true;
}

const CLOUD_SELFHOST_PRESETS: Record<'low' | 'medium' | 'high', Record<string, string>> = {
  low: {
    '3:4': '960x1280', '4:3': '1280x960', '16:9': '1536x864', '9:16': '864x1536',
    '1:1': '1024x1024', '3:2': '1536x1024', '2:3': '1024x1536', '21:9': '1536x656', '9:21': '656x1536',
  },
  medium: {
    '3:4': '1536x2048', '4:3': '2048x1536', '16:9': '2048x1152', '9:16': '1152x2048',
    '1:1': '2048x2048', '3:2': '2304x1536', '2:3': '1536x2304', '21:9': '2560x1088', '9:21': '1088x2560',
  },
  high: {
    '3:4': '2400x3200', '4:3': '3200x2400', '16:9': '3840x2160', '9:16': '2160x3840',
    '1:1': '2880x2880', '3:2': '3456x2304', '2:3': '2304x3456', '21:9': '3840x1648', '9:21': '1648x3840',
  },
};

export function resolveProviderImageSize(model: string, ratio: string, tier: string): string | undefined {
  const id = model.toLowerCase();
  const isQwen = isFalQwenImage3(id);
  const isH3 = isH3Image(id);
  const isSelfHost = isH3 || isSelfHostMossImage(id) || isSelfHostFluxKlein(id) || isSelfHostQwenImage21(id);
  const isGatewayPro = id === 'seedream-v5-pro';
  if (!isQwen && !isSelfHost && !isGatewayPro && !/^doubao-seedream-(?:4-[05]|5-0)-/.test(id)) return;
  if (isSelfHost) {
    const tierKey: 'low' | 'medium' | 'high' = tier === 'low' || tier === 'medium' || tier === 'high' ? tier : 'medium';
    const normRatio = ratio === 'smart' || ratio === 'auto' || !/^\d+:\d+$/.test(ratio) ? '1:1' : ratio;
    const preset = CLOUD_SELFHOST_PRESETS[tierKey][normRatio];
    if (preset) return preset;
    const [rw, rh] = normRatio.split(':').map(Number);
    if (rw <= 0 || rh <= 0) return CLOUD_SELFHOST_PRESETS[tierKey]['1:1'];
    const align = isH3 ? 32 : 16;
    const targetPixels = tierKey === 'high' ? 7_680_000 : tierKey === 'low' ? 1_228_800 : 3_145_728;
    const scale = Math.min(Math.sqrt(targetPixels / (rw * rh)), 3840 / Math.max(rw, rh));
    let outW = Math.max(align, Math.floor((rw * scale) / align) * align);
    let outH = Math.max(align, Math.floor((rh * scale) / align) * align);
    while (outW * outH > 8_294_400 && (outW > align || outH > align)) {
      if (outW >= outH && outW > align) outW -= align;
      else if (outH > align) outH -= align;
    }
    return `${outW}x${outH}`;
  }
  const liteOr45 = /seedream-(?:5-0-(?:lite-)?260128|4-5-)/.test(id);
  const smallMaximum = isQwen || /seedream-5-0-(?:pro|flash)-/.test(id);
  const [w, h] = (/^\d+:\d+$/.test(ratio) ? ratio : '3:4').split(':').map(Number);
  if (w <= 0 || h <= 0) return;
  if (isGatewayPro) {
    const minimum = Math.ceil(1024 / Math.min(w, h));
    const maximum = Math.floor(2048 / Math.max(w, h));
    if (minimum > maximum) return;
    const multiple = tier === 'low' ? minimum : maximum;
    return `${w * multiple}x${h * multiple}`;
  }
  const edge = tier === 'high' && !smallMaximum ? 4096 : tier === 'low' && !liteOr45 ? 1024 : 2048;
  const multiple = Math.max(1, Math.floor(edge / Math.sqrt(w * h)));
  return `${w * multiple}x${h * multiple}`;
}

function isQianwenCreateBase(baseUrl?: string): boolean {
  const raw = baseUrl?.trim();
  if (!raw) return false;
  try {
    const host = new URL(raw).hostname.toLowerCase();
    return host === 'open-api-create.qianwen.com' || host.endsWith('.open-api-create.qianwen.com');
  } catch {
    return /open-api-create\.qianwen\.com/i.test(raw);
  }
}

/** 千问和 DashScope 域名走原生生图，即使服务商协议仍保存为 OpenAI 兼容。 */
export function isDashScopeBase(baseUrl?: string): boolean {
  const raw = baseUrl?.trim();
  if (!raw) return false;
  try {
    const host = new URL(raw).hostname.toLowerCase();
    if (host === 'open-api-create.qianwen.com' || host.endsWith('.open-api-create.qianwen.com')) return true;
    if (host === 'qianwenaiapi.com' || host.endsWith('.qianwenaiapi.com') || host.endsWith('.maas.aliyuncs.com')) return true;
    return host.includes('dashscope') && (host === 'aliyuncs.com' || host.endsWith('.aliyuncs.com'));
  } catch {
    return /open-api-create\.qianwen\.com|qianwenaiapi\.com|dashscope[\w.-]*\.aliyuncs\.com/i.test(raw);
  }
}

/** 带版本号的千问图像模型和万相 2.6/2.7 只走原生生图。qwen-image、qwen-image-edit、qwen-image-max 仍走聚合网关。 */
export function isNativeDashscopeImageModel(model = ''): boolean {
  const id = model.toLowerCase();
  if (!id) return false;
  if (id.includes('qwen-image-3.0') || id.includes('qwen-image-2.0') || id.includes('qwen-image-2.1') || id.includes('qwen-image-2-0') || id.includes('qwen-image-2-1')) return true;
  return id.includes('wan2.7-image') || id.includes('wan2.6-image') || id.includes('wan2.6-t2i');
}

function baseImageCapabilities(model = '', protocol?: string, baseUrl?: string): ImageCapability {
  const id = model.toLowerCase();
  if (isFalQwenImage3(id)) return { resolutions: ['1K', '2K'], strength: 'none', sendsQuality: false, aspectRatios: SEEDREAM_GATEWAY_PRO_RATIOS, maxReferenceImages: 3 };
  if (isH3Image(id)) {
    const resolutions: ImageCapabilityResolution[] = (!baseUrl || isSelfHostImageRoute(protocol, baseUrl)) ? ALL_RESOLUTIONS : ['1K', '2K'];
    return { resolutions, strength: 'none', sendsQuality: false, aspectRatios: SEEDREAM_RATIOS, maxReferenceImages: 16 };
  }
  if ((isSelfHostQwenImage21(id) && isSelfHostImageRoute(protocol, baseUrl)) || isSelfHostMossImage(id) || isSelfHostFluxKlein(id)) {
    return { resolutions: ALL_RESOLUTIONS, strength: 'none', sendsQuality: false, aspectRatios: SEEDREAM_RATIOS, maxReferenceImages: 4 };
  }
  if (/seedream-(?:5-0-(?:lite-)?260128|4-5-)/.test(id)) return { resolutions: ['2K', '4K'], strength: 'none', sendsQuality: false, aspectRatios: SEEDREAM_RATIOS, maxReferenceImages: 14 };
  if (/^(?:seedream-v5[.]5|doubao-seedream-5-5(?:-261028)?)$/.test(id) || /seedream-5-0-(?:pro|flash)-/.test(id)) return { resolutions: ['1K', '2K'], strength: 'none', sendsQuality: false, aspectRatios: SEEDREAM_RATIOS, maxReferenceImages: 10 };
  if (id.includes('grok')) return { resolutions: [], strength: 'none', sendsQuality: false, aspectRatios: GROK_GATEWAY_RATIOS, ...(id === 'grok-imagine-image-2.0' ? { maxReferenceImages: 5 } : {}) };
  if (isDedicated4kModelId(id) || id.includes('gpt-image-2-4k')) return { resolutions: ['4K'], strength: 'none', sendsQuality: false, maxReferenceImages: 16 };
  if (isSuffix2kModelId(id) || id.includes('gpt-image-2-2k')) return { resolutions: ['2K'], strength: 'none', sendsQuality: false, maxReferenceImages: 16 };
  if (/gpt-image-1(?:[.-]|$)/.test(id)) return {
    resolutions: [], strength: 'quality', sendsQuality: true, qualities: ['low', 'medium', 'high'],
    aspectRatios: GPT_IMAGE_STANDARD_RATIOS, maxReferenceImages: 16,
  };
  if (/midjourney|^mj|z-image|gpt-4o-image|sora[_-]image/i.test(id) && protocol !== 'template') {
    return { resolutions: [], strength: 'none', sendsQuality: false };
  }
  if (/gpt-image-2\.[56]/.test(id)) {
    return {
      resolutions: ALL_RESOLUTIONS,
      strength: 'quality',
      sendsQuality: true,
      qualities: ['low', 'medium', 'high', 'xhigh', 'max'],
      maxReferenceImages: 16,
    };
  }
  if (id.includes('gpt-image')) {
    return {
      resolutions: ALL_RESOLUTIONS,
      strength: 'quality',
      sendsQuality: true,
      qualities: ['low', 'medium', 'high'],
      maxReferenceImages: 16,
    };
  }
  if (id === 'seedream-v5-pro') return { resolutions: ['1K', '2K'], strength: 'none', sendsQuality: false, aspectRatios: SEEDREAM_GATEWAY_PRO_RATIOS };
  if (isGeminiImageModel(id)) {
    const resolutions: ImageCapabilityResolution[] = geminiSupportedResolutions(id);
    return {
      resolutions: geminiSupports512px(id) && resolutions.length > 1 ? ['512px', ...resolutions] : resolutions,
      strength: 'none',
      sendsQuality: false,
      aspectRatios: ['smart', ...geminiSupportedAspectRatios(id)],
      maxReferenceImages: id.includes('2.5-flash-image') ? 3 : GEMINI_MAX_REFERENCE_IMAGES,
    };
  }
  if (protocol === 'template') return { resolutions: ALL_RESOLUTIONS, strength: 'none', sendsQuality: false };
  const dashscope = protocol === 'dashscope' || isDashScopeBase(baseUrl) || isNativeDashscopeImageModel(model);
  if (!dashscope) return { resolutions: ALL_RESOLUTIONS, strength: 'none', sendsQuality: false };
  if (id.includes('wan2.7-image-pro')) return { resolutions: ALL_RESOLUTIONS, strength: 'prompt-extend', sendsQuality: false, rewrite: 'thinking' };
  if (id.includes('wan2.7-image')) return { resolutions: ['1K', '2K'], strength: 'prompt-extend', sendsQuality: false, rewrite: 'thinking' };
  if (id.includes('wan2.6')) return { resolutions: ['1K'], strength: 'prompt-extend', sendsQuality: false, rewrite: 'toggle' };
  return {
    resolutions: ['1K', '2K'], strength: 'prompt-extend', sendsQuality: false,
    rewrite: /qwen-image-(?:3|2[.-]1-pro)/.test(id) && !isQianwenCreateBase(baseUrl) ? 'rewrite-and-thinking' : 'toggle',
  };
}

export function imageCapabilities(model = '', protocol?: string, baseUrl?: string): ImageCapability {
  const capability = baseImageCapabilities(model, protocol, baseUrl);
  const id = model.toLowerCase();
  if (/gpt-image-2(?!.*(?:-2k|-4k))/.test(id)) capability.supportsCustomSize = true;
  const backgroundModel = id.startsWith('gpt-image-1.5') || (id.startsWith('gpt-image-2') && capability.supportsCustomSize);
  const openAI = !protocol || ['openai', 'openai-compatible', 'custom'].includes(protocol);
  if (backgroundModel && openAI && !isFalDirectBase(baseUrl) && !falRelayBase(baseUrl) && !isDashScopeBase(baseUrl)
    && !/^https?:\/\/(?:[a-z0-9-]+\.)+googleapis\.com(?:[/:?#]|$)/i.test(baseUrl ?? '')) capability.supportsTransparentBackground = true;
  if (id === 'minimax-h3-image' && isMoarkBase(baseUrl)) capability.maxReferenceImages = 1;
  if (isH3Image(id) && isMetasoBase(baseUrl)) capability.maxReferenceImages = 3;
  if (isH3Image(id) && (!baseUrl || isSelfHostImageRoute(protocol, baseUrl))) {
    capability.supportsLora = true;
    capability.supportsCustomSize = true;
  }
  if (isSelfHostMossImage(id) || isSelfHostFluxKlein(id) || (isSelfHostQwenImage21(id) && isSelfHostImageRoute(protocol, baseUrl))) {
    capability.supportsLora = true;
    capability.supportsCustomSize = true;
  }
  if (id.includes('qwen-image') && capability.maxReferenceImages === undefined) capability.maxReferenceImages = id === 'qwen-image-edit' ? 1 : /qwen-image-2[.-]1/.test(id) ? 10 : 3;
  return capability;
}

export function resolveImageInferenceStrength(value: string | undefined, caps: Pick<ImageCapability, 'strength' | 'rewrite'>): ImageCapabilityQuality | undefined {
  if (caps.strength !== 'prompt-extend' || !value) return undefined;
  if (value === 'low') return 'low';
  if (caps.rewrite === 'thinking') return 'high';
  if (caps.rewrite === 'toggle' || value === 'medium') return 'medium';
  return 'high';
}
