/**
 * AI 视频生成模型与参数适配引擎
 * 对齐 /v2/videos/generations 规范接口与各大旗舰视频大模型
 */

import {
  canonicalModelId,
  getSelectableModel,
  VIDEO_GEN_MODELS,
  type VideoGenModel,
} from '@shared/domain/model-registry/modelRegistry';
import { isFalVideoBase,isMetasoH3 } from './videoChannels';

export interface VideoAspectRatioItem {
  id: string;
  label: string;
  ratio: string;
  iconType: string;
}

export const VIDEO_ASPECT_RATIOS: VideoAspectRatioItem[] = [
  { id: 'adaptive', label: '自动', ratio: 'adaptive', iconType: 'square' },
  { id: '3:2', label: '3:2', ratio: '3:2', iconType: 'wide43' },
  { id: '2:3', label: '2:3', ratio: '2:3', iconType: 'tall34' },
  { id: '21:9', label: '21:9', ratio: '21:9', iconType: 'ultrawide' },
  { id: '5:2', label: '5:2', ratio: '5:2', iconType: 'ultrawide' },
  { id: '16:9', label: '16:9', ratio: '16:9', iconType: 'wide169' },
  { id: '4:3', label: '4:3', ratio: '4:3', iconType: 'wide43' },
  { id: '1:1', label: '1:1', ratio: '1:1', iconType: 'square' },
  { id: '3:4', label: '3:4', ratio: '3:4', iconType: 'tall34' },
  { id: '9:16', label: '9:16', ratio: '9:16', iconType: 'tall916' }
];

export interface VideoRefModeItem {
  id: string;
  name: string;
  desc: string;
  tag?: string;
  badge?: string;
}

export const VIDEO_REF_MODES: VideoRefModeItem[] = [
  { id: 'omni', name: '全能参考', desc: '参考图片或视频的主体、场景或动作，可混合使用' },
  { id: 'first_frame', name: '首帧生视频', desc: '以一张图片作为视频第一帧' },
  { id: 'last_frame', name: '尾帧生视频', desc: '以一张图片指定视频结束画面' },
  { id: 'first_last_frame', name: '首尾帧', desc: '两张图片分别作为开始与结束画面' },
  { id: 'text', name: '文生视频', desc: '用文字描述主体、动作与镜头' },
  { id: 'edit', name: '视频编辑', desc: '描述参考视频中需要修改的内容' },
  { id: 'extend', name: '视频延长', desc: '描述原视频之后发生的内容' },
  { id: 'motion_control', name: '动作控制', desc: '用一张人物图片复现参考视频中的动作' },
];

export const VIDEO_RESOLUTIONS: ('360P' | '480P' | '540P' | '720P' | '768P' | '1080P' | '2K' | '4K')[] = ['360P', '480P', '540P', '720P', '768P', '1080P', '2K', '4K'];
type VideoResolution = (typeof VIDEO_RESOLUTIONS)[number];

/**
 * 480P，否则 720P，否则支持列表里的最低档。未知模型默认 480P。
 * @internal 仅供单测使用
 */
export function defaultVideoResolution(supported?: readonly string[]): VideoResolution {
  const allowed = new Set((supported ?? []).map((value) => value.toUpperCase()));
  if (allowed.size === 0 || allowed.has('480P')) return '480P';
  if (allowed.has('720P')) return '720P';
  return VIDEO_RESOLUTIONS.find((value) => allowed.has(value)) ?? '720P';
}

/** 当前档仍受支持时保留；否则改用该模型的默认清晰度。 */
export function resolveVideoResolution(current: string | null | undefined, supported?: readonly string[]): VideoResolution {
  const normalized = (current ?? '').toUpperCase();
  const allowed = (supported ?? []).map((value) => value.toUpperCase());
  if (normalized === '720P' && allowed.includes('768P') && !allowed.includes('720P')) return '768P';
  if ((VIDEO_RESOLUTIONS as readonly string[]).includes(normalized) && (allowed.length === 0 || allowed.includes(normalized))) {
    return normalized as VideoResolution;
  }
  return defaultVideoResolution(supported);
}

export function isSandVideoModel(model?: string): boolean {
  return canonicalModelId(model || '').toLowerCase() === 'magi-2';
}

/** 按模型 id 查找视频模型配置 */
export function getVideoModelById(modelId?: string | null, baseUrl?: string): VideoGenModel | undefined {
  if (!modelId) return undefined;
  const canonical = canonicalModelId(modelId).toLowerCase().trim();
  const veoProfile = /^veo-3\.1/.test(canonical) ? getSelectableModel(canonical, 'video')?.id : undefined;
  const profileId = canonical === 'gemini-omni-1.1-flash' && baseUrl && !isFalVideoBase(baseUrl)
    ? 'omni_flash-10s' : veoProfile ?? canonical;
  const exact = VIDEO_GEN_MODELS.find((x) => x.id.toLowerCase() === profileId);
  if (exact) return isMetasoH3(modelId, baseUrl) ? { ...exact, supportedResolutions: ['480P', '768P', '1080P', '2K'],
    supportedDurations: Array.from({ length: 12 }, (_, index) => index + 4) } : exact;
  const m = modelId.toLowerCase().trim();
  if (canonical === 'minimax-h3' || canonical === 'h3' || /^(?:[^/:]+[/:])?h3$/i.test(m)) {
    const metaso = isMetasoH3(modelId, baseUrl);
    return {
      id: 'MiniMax-H3',
      name: 'MiniMax-H3',
      shortName: 'MiniMax-H3',
      provider: 'MiniMax',
      description: 'MiniMax H3 视频生成模型',
      supportedDurations: Array.from({ length: 12 }, (_, index) => index + 4),
      supportedResolutions: metaso ? ['480P', '768P', '1080P', '2K'] : ['720P', '1080P'],
      supportedAspectRatios: ['adaptive', '21:9', '16:9', '4:3', '1:1', '3:4', '9:16'],
      audioSupport: 'controllable',
    };
  }
  if (/^veo-?3\.1/i.test(canonical) || /^veo-?3\.1/i.test(m)) {
    return {
      id: canonical || modelId,
      name: 'Veo 3.1',
      shortName: 'Veo 3.1',
      provider: 'Google',
      description: 'Google Veo 3.1 视频生成模型',
      supportedDurations: [4, 6, 8],
      supportedResolutions: ['720P', '1080P', '4K'],
      supportedAspectRatios: ['16:9', '9:16'],
      audioSupport: 'controllable',
    };
  }
  if (/grok.*video/i.test(m)) {
    return {
      id: modelId,
      name: 'Grok Video',
      shortName: 'Grok Video',
      provider: 'xAI',
      description: 'xAI Grok 视频生成模型',
      supportedDurations: Array.from({ length: 15 }, (_, index) => index + 1),
      supportedResolutions: ['480P', '720P', '1080P'],
      supportedAspectRatios: ['adaptive', '16:9', '9:16', '1:1', '4:3', '3:4', '3:2', '2:3'],
      audioSupport: 'prompt_controlled',
    };
  }
  if (/^sora-2/i.test(m)) {
    return {
      id: modelId,
      name: 'Sora 2',
      shortName: 'Sora 2',
      provider: 'OpenAI',
      description: 'OpenAI Sora 2 视频生成模型',
      supportedDurations: [4, 8, 10, 12, 15, 20],
      supportedResolutions: ['720P', '1080P'],
      supportedAspectRatios: ['16:9', '9:16', '1:1'],
    };
  }
  if (/^gemini-omni-1\.[01]-flash$/i.test(m)) {
    return {
      id: modelId,
      name: 'Gemini Omni Flash',
      shortName: 'Omni Flash',
      provider: 'Google',
      description: 'Gemini Omni Flash',
      supportedDurations: Array.from({ length: 8 }, (_, index) => index + 3),
      supportedResolutions: ['720P', '1080P'],
      supportedAspectRatios: ['16:9', '9:16', '1:1'],
      audioSupport: 'prompt_controlled',
    };
  }
  if (/^kling-(?:video-)?v[23]/i.test(m)) {
    return {
      id: modelId,
      name: 'Kling Video v3',
      shortName: 'Kling v3',
      provider: 'Kuaishou',
      description: 'Kling v3',
      supportedDurations: [5, 10],
      supportedResolutions: ['720P', '1080P'],
      supportedAspectRatios: ['16:9', '9:16', '1:1'],
    };
  }
  if (/^omni[_-]flash-10s$/i.test(m)) {
    return {
      id: modelId,
      name: 'Gemini Omni Flash 10s',
      shortName: 'Omni Flash 10s',
      provider: 'Google',
      description: 'Gemini Omni Flash 10s',
      supportedDurations: [10],
      supportedResolutions: ['720P'],
      supportedAspectRatios: ['16:9', '9:16'],
    };
  }
  if (/^viduq3/i.test(m)) {
    return {
      id: modelId,
      name: 'Vidu Q3',
      shortName: 'Vidu Q3',
      provider: 'Shengshu',
      description: '生数 Vidu Q3 视频生成模型',
      supportedDurations: Array.from({ length: 16 }, (_, index) => index + 1),
      supportedResolutions: ['540P', '720P', '1080P'],
      supportedAspectRatios: ['16:9', '9:16', '1:1', '4:3', '3:4'],
    };
  }
  if (/^(metaso-h3|秘塔h3)$/i.test(m)) {
    return {
      id: modelId,
      name: '秘塔H3',
      shortName: '秘塔H3',
      provider: 'MiniMax',
      description: '秘塔 H3 视频生成模型',
      supportedResolutions: ['480P', '768P', '1080P', '2K'],
      supportedDurations: Array.from({ length: 12 }, (_, index) => index + 4),
      supportedAspectRatios: ['adaptive', '21:9', '16:9', '4:3', '1:1', '3:4', '9:16'],
      audioSupport: 'controllable',
    };
  }
  if (/hailuo[-_.]?2/i.test(m)) {
    return {
      id: modelId,
      name: 'Hailuo 2.0',
      shortName: 'Hailuo 2.0',
      provider: 'MiniMax',
      description: 'MiniMax 海螺 2.0 视频生成模型',
      supportedDurations: [6, 10],
      supportedResolutions: ['540P', '768P', '1080P'],
      supportedAspectRatios: ['16:9', '9:16', '1:1', '4:3', '3:4'],
      audioSupport: 'default_off',
    };
  }
  if (/wan[-_.]?2[._-]?6/i.test(m)) {
    return {
      id: modelId,
      name: 'Wan 2.6',
      shortName: 'Wan 2.6',
      provider: 'Alibaba',
      description: '通义万相 2.6 视频生成模型',
      supportedDurations: [5, 10, 15],
      supportedResolutions: ['720P', '1080P'],
      supportedAspectRatios: ['16:9', '9:16', '1:1', '4:3', '3:4'],
      audioSupport: 'default_off',
    };
  }
  if (/seedance[-_.]?(v)?1[._-]?5/i.test(m)) {
    return {
      id: modelId,
      name: 'Seedance 1.5',
      shortName: 'Seedance 1.5',
      provider: 'ByteDance',
      description: '即梦 Seedance 1.5 视频生成模型',
      supportedDurations: Array.from({ length: 9 }, (_, index) => index + 4),
      supportedResolutions: ['480P', '720P', '1080P'],
      supportedAspectRatios: ['adaptive', '16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
      audioSupport: 'controllable',
    };
  }
  if (/seedance[-_.]?(v)?1[._-]?0/i.test(m)) {
    const isFast = /fast/i.test(m);
    return {
      id: modelId,
      name: isFast ? 'Seedance 1.0 Fast' : 'Seedance 1.0',
      shortName: isFast ? 'Seedance 1.0 Fast' : 'Seedance 1.0',
      provider: 'ByteDance',
      description: isFast ? '即梦 Seedance 1.0 Fast 极速视频模型' : '即梦 Seedance 1.0 视频生成模型',
      supportedDurations: Array.from({ length: 11 }, (_, index) => index + 2),
      supportedResolutions: isFast ? ['480P', '720P'] : ['480P', '720P', '1080P'],
      supportedAspectRatios: ['adaptive', '16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
      audioSupport: 'default_off',
    };
  }
  return (
    VIDEO_GEN_MODELS.find((x) => x.id.toLowerCase() === m) ||
    VIDEO_GEN_MODELS.find((x) => m.includes(x.id.toLowerCase()) || x.id.toLowerCase().includes(m)) ||
    VIDEO_GEN_MODELS.find((x) => {
      const short = x.id.replace(/^doubao-/, '').toLowerCase();
      return m.includes(short) || short.includes(m.replace(/^doubao-/, ''));
    })
  );
}
