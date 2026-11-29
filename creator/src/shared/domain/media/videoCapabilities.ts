import { canonicalModelId } from '@shared/domain/model-registry/modelRegistry';
import { getVideoModelById,isSandVideoModel,resolveVideoResolution } from './video';
import {
  isFalOmniVideoModel,
  isFalVideoBase,
  isMetasoBase,
  isMetasoH3,
  isMiniMaxOfficialBase,
  isSoonStudioBase,
  isComflyVideoBase,
  officialVideoProvider,
} from './videoChannels';
import { isVeoNativeBase,veoNativeModelUrl,veoExtensionKind } from './veoChannels';

function grokPresetVoicesAllowed(model: string) {
  return /^grok-imagine-video-1[.-]5(?:-preview)?$/i.test(canonicalModelId(model));
}

const VIDEO_GENERATION_MODES = ['omni', 'first_frame', 'last_frame', 'first_last_frame', 'text', 'edit', 'extend', 'motion_control'] as const;

export interface VideoModeOption {
  id: (typeof VIDEO_GENERATION_MODES)[number];
  hint?: 'hailuoMultimodal' | 'hailuoVisual' | 'seedance' | 'geminiImages' | 'geminiMixed' | 'omniMixed'
    | 'veoReferences' | 'grok' | 'kling4' | 'klingOmni' | 'veoNative' | 'veoLastFrame';
}

export const isSeedance25 = (id: string) => /seedance-2[.-]5/i.test(id);
export const isSeedance = (id: string) => /seedance/i.test(id);
const isKling4 = (id: string) => /^kling-(?:video-)?4\.0(?:-flash)?$/i.test(id);
const isLegacyH3 = (id: string) => id === 'minimax-h3' || id === 'h3';

/**
 * Reference audio input is distinct from a model's generated-audio switch.
 * @internal 仅供单测使用
 */
export function referenceAudioAllowed(model: string) {
  const id = canonicalModelId(model).toLowerCase();
  return /seedance-2[.-](?:0|5)(?:\D|$)/.test(id) || /^wan3\.0-video(?:-prime)?$/.test(id)
    || ['viduq4-preview', 'minimax-h3', 'h3', 'minimax-h3-max', 'magi-2'].includes(id);
}

const FAL_OMNI_VIDEO_MODEL = 'gemini-omni-1.2-flash';

const FULL_MODES = ['omni', 'first_frame', 'first_last_frame', 'text'];
const FRAME_MODES = ['first_frame', 'first_last_frame', 'text'];
const SEEDANCE_MODES = ['omni', 'first_frame', 'first_last_frame', 'text', 'edit', 'extend'];

/** Expose modes with an implemented payload path, not every vendor marketing feature. */
export function videoModeIds(model: string, baseUrl?: string) {
  const id = canonicalModelId(model).toLowerCase();
  if (/seedance/.test(id)) {
    if (/seedance[-_.]?v?1[.-][05]/.test(id)) return FRAME_MODES;
    if ((!isSeedance25(id) && officialVideoProvider(baseUrl) === 'seedance')
      || (id === 'doubao-seedance-2.0-mini' && isComflyVideoBase(baseUrl))) return FULL_MODES;
    return SEEDANCE_MODES;
  }
  if (id === 'viduq3' || id === 'viduq3-mix') return ['omni'];
  if (id === 'viduq3-pro') return FRAME_MODES;
  if (id === 'viduq3-turbo') return FULL_MODES;
  if (id === 'viduq4-preview') return ['omni', 'first_frame'];
  if (id === 'gemini-omni-1.0-flash') return ['omni', 'first_frame', 'text', 'edit'];
  if (id === 'gemini-omni-1.1-flash') return [...FULL_MODES, 'edit'];
  if (id === 'minimax-h3-max' || id === 'magi-2') return FULL_MODES;
  if (id === 'veo3.1-components') return ['omni'];
  if (id === 'grok-1.5-video-15s') return ['text', 'first_frame'];
  if (id === 'omni_flash-10s' || id === FAL_OMNI_VIDEO_MODEL) return SEEDANCE_MODES;
  if (id === 'veo3.1-pro') return FRAME_MODES;
  if (/^veo-?3\.1/.test(id)) return [...(isComflyVideoBase(baseUrl) ? FRAME_MODES : FULL_MODES), 'extend'];
  if (/sora/.test(id)) return ['first_frame', 'text'];
  if (/grok/.test(id)) return (officialVideoProvider(baseUrl) === 'grok' || isComflyVideoBase(baseUrl)) && grokPresetVoicesAllowed(model) ? FULL_MODES : [...FULL_MODES, 'edit', 'extend'];
  if (isKling4(model) && isComflyVideoBase(baseUrl) && !isFalVideoBase(baseUrl)) return ['first_frame', 'text'];
  if (id === 'kling-4.0-flash') return ['omni', 'first_frame', 'text', 'edit'];
  if (id === 'kling-4.0') return [...FULL_MODES, 'edit'];
  if (/kling/.test(id)) return id.includes('omni') ? [...FULL_MODES, 'edit', 'extend'] : (officialVideoProvider(baseUrl) === 'kling' || isComflyVideoBase(baseUrl)) && /^kling-video-(?:v3|v2-6)$/.test(id) ? [...FRAME_MODES, 'motion_control'] : FRAME_MODES;
  if (/wan/.test(id)) return FULL_MODES;
  if (/minimax|hailuo/.test(id) || id === 'h3') return isLegacyH3(id) && (isMetasoH3(model, baseUrl) || isMiniMaxOfficialBase(baseUrl)) ? ['omni', 'first_frame', 'last_frame', 'first_last_frame', 'text'] : FULL_MODES;
  return ['first_frame', 'text'];
}

export function videoModes(model: string, baseUrl?: string): VideoModeOption[] {
  const id = canonicalModelId(model).toLowerCase();
  const allowed = videoModeIds(model, baseUrl);
  return VIDEO_GENERATION_MODES.filter(mode => allowed.includes(mode)).map(mode => {
    if (mode === 'extend') return { id: mode, hint: veoExtensionKind(model, mode, baseUrl) };
    if (mode !== 'omni') return { id: mode };
    if (isLegacyH3(id) || id === 'minimax-h3-max' || id === 'magi-2') return { id: mode, hint: 'hailuoMultimodal' };
    if (/minimax|hailuo/.test(id)) return { id: mode, hint: 'hailuoVisual' };
    if (isSeedance(id)) return { id: mode, hint: 'seedance' };
    if (id === 'gemini-omni-1.0-flash') return { id: mode, hint: 'geminiImages' };
    if (id === FAL_OMNI_VIDEO_MODEL || id === 'gemini-omni-1.1-flash' && isFalVideoBase(baseUrl)) return { id: mode, hint: 'geminiMixed' };
    if (/omni[_-]flash|gemini-omni/.test(id)) return { id: mode, hint: 'omniMixed' };
    if (/^veo3\.1/.test(id)) return { id: mode, hint: 'veoReferences' };
    if (/grok/.test(id)) return { id: mode, hint: 'grok' };
    if (isKling4(id)) return { id: mode, hint: 'kling4' };
    if (/kling.*omni/.test(id)) return { id: mode, hint: 'klingOmni' };
    return { id: mode };
  });
}

export function resolveVideoMode(model: string, mode: string | undefined = undefined, imageCount = 0, videoCount = 0, baseUrl?: string) {
  if (!mode || mode === 'auto') {
    const modes = videoModeIds(model, baseUrl);
    const preferred = videoCount && /^veo3\.1/i.test(canonicalModelId(model)) ? 'extend' : videoCount || imageCount > 2 ? 'omni' : imageCount === 2 ? 'first_last_frame' : imageCount === 1 ? 'first_frame' : 'text';
    return modes.includes(preferred) ? preferred : modes[0];
  }
  const normalized = ['multi_frame', 'reference_image'].includes(mode) ? 'omni' : mode;
  // An explicit Veo reference must be rejected when the selected channel has no reference route.
  if (normalized === 'omni' && /^veo-?3\.1/i.test(canonicalModelId(model)) && isComflyVideoBase(baseUrl)) return normalized;
  // Old sessions used omni for every model, including models with only text / first-frame inputs.
  if (normalized === 'omni' && !videoModeIds(model, baseUrl).includes('omni') && !videoCount && imageCount <= 1) return imageCount ? 'first_frame' : 'text';
  return normalized;
}

export function videoResolutionLabel(model: string, resolution: string, baseUrl?: string) {
  return isLegacyH3(canonicalModelId(model).toLowerCase()) && !isMetasoH3(model, baseUrl)
    ? ({ '720P': '768P', '1080P': '2K' }[resolution] || resolution) : resolution;
}

export function videoRatioLocked(model: string, mode: string, baseUrl?: string) {
  const canonical = canonicalModelId(model);
  return isFalOmniVideoModel(canonical) && (canonical !== 'gemini-omni-1.1-flash' || isFalVideoBase(baseUrl)) && ['edit', 'extend'].includes(mode)
    || isKling4(model) && ['first_frame', 'first_last_frame'].includes(mode)
    || canonical === 'minimax-h3-max' && ['first_frame', 'first_last_frame'].includes(mode)
    || isSeedance25(model) && ['first_frame', 'first_last_frame', 'edit', 'extend'].includes(mode)
    || isLegacyH3(canonical.toLowerCase()) && (isMiniMaxOfficialBase(baseUrl) || isMetasoH3(model, baseUrl) || isComflyVideoBase(baseUrl)) && ['first_frame', 'last_frame', 'first_last_frame'].includes(mode);
}

export function videoRatioOptions(model: string, mode: string, baseUrl?: string): string[] {
  if (videoRatioLocked(model, mode, baseUrl)) return ['adaptive'];
  const ratios = getVideoModelById(model, baseUrl)?.supportedAspectRatios || [];
  const canonical = canonicalModelId(model);
  if (isFalVideoBase(baseUrl) && /^wan3\.0-video/.test(canonical)) return ratios.filter(ratio => ratio !== '21:9');
  return (isKling4(model) || canonical === 'minimax-h3-max') && mode === 'text'
    ? ratios.filter(ratio => ratio !== 'adaptive') : ratios;
}

export function videoDurationOptions(model: string, resolution: string, mode = 'text', baseUrl?: string) {
  const canonical = canonicalModelId(model).toLowerCase();
  if (canonical === FAL_OMNI_VIDEO_MODEL && mode === 'extend') return Array.from({ length: 8 }, (_, index) => index + 3);
  if (/^veo-?3\.1/.test(canonical) && mode==='extend') return [isVeoNativeBase(baseUrl)?7:8];
  if (isMetasoH3(model, baseUrl)) return Array.from({ length: 12 }, (_, index) => index + 4);
  if (/^veo-?3\.1/.test(canonical) && (resolution !== '720P' || mode === 'omni' || mode === 'first_last_frame')) return [8];
  const durations = getVideoModelById(model, baseUrl)?.supportedDurations || [5];
  if (/grok/i.test(model) && mode === 'extend') return durations.filter(value => value >= 2 && value <= 10);
  return /^vidu/.test(model) && mode === 'omni' ? durations.filter(value => value >= 3) : durations;
}

export function videoDurationFollowsSource(model: string, mode: string): boolean {
  const canonical = canonicalModelId(model).toLowerCase();
  return mode === 'motion_control' || (
    mode === 'edit' && !isKling4(model) && (isFalOmniVideoModel(canonical) || !/omni[_-]flash|gemini-omni/.test(canonical))
  );
}

export function videoResolutionOptions(model: string, mode: string, baseUrl?: string, hasVoiceReferences = false) {
  const resolutions = getVideoModelById(model, baseUrl)?.supportedResolutions;
  if (/^veo-?3\.1.*fast/i.test(canonicalModelId(model)) && isVeoNativeBase(baseUrl)) return resolutions?.filter(resolution=>resolution!=='4K');
  if (mode === 'motion_control') return resolutions?.filter(resolution => resolution === '720P' || resolution === '1080P');
  return /grok/i.test(model) && (['omni', 'first_last_frame'].includes(mode) || hasVoiceReferences)
    ? resolutions?.filter((resolution) => resolution === '480P' || resolution === '720P') : resolutions;
}

export function resolveVideoDuration(model: string, options: number[], requested: number) {
  // Older drafts may carry an automatic duration sentinel from a different model.
  const target = isSandVideoModel(model) && (!Number.isFinite(requested) || requested <= 0) ? 5 : requested;
  return options.reduce((best, value) => Math.abs(value - target) < Math.abs(best - target) ? value : best, options[0] ?? 5);
}

/** Resolve the controls in dependency order: mode, resolution, then duration. */
export function resolveVideoParameters(
  model: string,
  input: { mode?: string; aspect?: string; resolution?: string; duration?: number },
  baseUrl?: string,
  references: { images?: number; videos?: number; voices?: boolean } = {},
) {
  const { images = 0, videos = 0, voices = false } = references;
  const preferred = resolveVideoMode(model, input.mode, images, videos, baseUrl);
  const mode = videoModeIds(model, baseUrl).includes(preferred)
    ? preferred
    : resolveVideoMode(model, undefined, images, videos, baseUrl);
  const ratios = videoRatioOptions(model, mode, baseUrl);
  const requestedAspect = ['smart', 'auto'].includes(input.aspect || '') ? 'adaptive' : input.aspect;
  const aspect = requestedAspect && (!ratios.length || ratios.includes(requestedAspect))
    ? requestedAspect
    : ratios.includes('16:9') ? '16:9' : ratios[0] ?? '16:9';
  const requestedResolution = isLegacyH3(canonicalModelId(model).toLowerCase()) && !isMetasoH3(model, baseUrl)
    ? ({ '768P': '720P', '2K': '1080P' }[input.resolution?.toUpperCase() || ''] ?? input.resolution)
    : input.resolution;
  const resolution = resolveVideoResolution(requestedResolution, videoResolutionOptions(model, mode, baseUrl, voices));
  const durations = videoDurationOptions(model, resolution, mode, baseUrl);
  const requestedDuration = input.duration ?? (isFalOmniVideoModel(canonicalModelId(model)) ? 8 : 5);
  const duration = resolveVideoDuration(model, durations, requestedDuration);
  return { mode, aspect, resolution, duration };
}

interface VideoInput {
  model: string; refMode?: string; images?: string[]; videos?: string[]; audios?: string[]; audio?: boolean;
  duration?: number; resolution?: string; aspectRatio?: string; baseUrl?: string; voiceIds?: readonly string[];
}

function videoIssue<Key extends string>(key: Key, params?: Readonly<Record<string, string | number>>) {
  return { key, params };
}

export function videoInputIssue(input: VideoInput) {
  const { model, images = [], videos = [], audios = [], refMode = 'omni' } = input;
  const canonical = canonicalModelId(model).toLowerCase();
  const config = getVideoModelById(model, input.baseUrl);
  const mode = resolveVideoMode(model, refMode, images.length, videos.length, input.baseUrl);
  if(/^veo-?3\.1/i.test(canonicalModelId(model))) {
    if(input.baseUrl && isVeoNativeBase(input.baseUrl)) {
      try { veoNativeModelUrl(input.baseUrl, model); } catch { return videoIssue('veoUrl'); }
    }
    if(isVeoNativeBase(input.baseUrl) && canonicalModelId(model).toLowerCase().includes('fast') && input.resolution==='4K')return videoIssue('veoFast');
    if(mode==='extend' && (videos.length!==1 || images.length || audios.length))return videoIssue('veoExtend');
  }
  if (/grok/i.test(model) && input.baseUrl) {
    let host = '';
    try { host = new URL(input.baseUrl).hostname.toLowerCase(); } catch { /* Gateway URL validation reports malformed addresses. */ }
    if (host === 'us.api.x.ai') return videoIssue('grokRegion');
    if ((host === 'api.x.ai' || host.endsWith('.api.x.ai') || isComflyVideoBase(input.baseUrl)) && grokPresetVoicesAllowed(model) && ['edit', 'extend'].includes(mode)) {
      return videoIssue('grokEdit');
    }
  }
  if (input.voiceIds?.length) {
    if (!grokPresetVoicesAllowed(model)) return videoIssue('grokVoice');
    if (['edit', 'extend'].includes(mode)) return videoIssue('grokVoiceEdit');
    if (audios.length) return videoIssue('grokVoiceMix');
    if (input.voiceIds.length > 3 || input.voiceIds.some((id) => !id.trim() || id.length > 64)) return videoIssue('grokVoiceLimit');
    if (input.audio === false) return videoIssue('grokVoiceAudio');
  }
  if (audios.length) {
    if (/grok/i.test(model)) return videoIssue('grokCustomAudio');
    if (!referenceAudioAllowed(model)) return videoIssue('audioUnavailable');
    if (mode !== 'omni') return videoIssue('audioMode');
    if (input.audio === false && canonical !== 'magi-2') return videoIssue('audioRequired');
    if (isSeedance(model)) {
      const maxMaterials = isSeedance25(model) ? 50 : 12;
      if (images.length + videos.length + audios.length > maxMaterials) return videoIssue('totalLimit', { count: maxMaterials });
    }
    const maxAudios = isSeedance25(model) ? 10 : isSeedance(model) || ['viduq4-preview', 'minimax-h3', 'h3', 'minimax-h3-max', 'magi-2'].includes(canonical) ? 3 : 5;
    if (audios.length > maxAudios) return videoIssue('audioLimit', { count: maxAudios });
    if (isSeedance(model) && !isSeedance25(model) && !images.length && !videos.length) return videoIssue('seedanceAudio');
  }
  if (!videoModes(model, input.baseUrl).some(item => item.id === mode)) return videoIssue('modeUnavailable');
  if (mode === 'text' && (images.length || videos.length)) return videoIssue('textReferences');
  if (mode === 'first_frame' && (images.length !== 1 || videos.length)) return videoIssue('firstFrame');
  if (mode === 'last_frame' && (images.length !== 1 || videos.length)) return videoIssue('lastFrame');
  if (mode === 'first_last_frame' && (images.length !== 2 || videos.length)) return videoIssue('firstLast');
  if ((mode === 'edit' || mode === 'extend') && !videos.length) return videoIssue('editVideo');
  const grokClip = /grok/i.test(model) && (mode === 'edit' || mode === 'extend');
  if (mode === 'motion_control' && (images.length !== 1 || videos.length !== 1)) return videoIssue('motion');
  if (videos.length && !referenceVideoAllowed(model) && !grokClip && mode !== 'motion_control' && !(/^veo-?3\.1/i.test(model) && mode==='extend')) return videoIssue('videoUnavailable');
  if (canonical === 'magi-2' && (images.length > 10 || videos.length > 3)) return videoIssue('imageVideoLimit', { model: 'MAGI-2', images: 10, videos: 3 });
  if ((/^viduq3(?:-mix)?$/.test(canonical) || canonical === 'viduq4-preview' || mode === 'omni') && /^vidu/.test(canonical) && !images.length) return videoIssue('imageRequired');
  if (/^vidu/.test(canonical)) {
    const maxViduImages = canonical === 'viduq4-preview' ? 15 : 7;
    if (images.length > maxViduImages) return videoIssue('imageLimit', { model: 'Vidu', count: maxViduImages });
  }
  if (isFalOmniVideoModel(canonical)) {
    if (input.baseUrl && !isFalVideoBase(input.baseUrl) && !isSoonStudioBase(input.baseUrl)) return videoIssue('geminiFal');
    if (canonical === 'gemini-omni-1.0-flash' && mode === 'omni' && videos.length) return videoIssue('geminiImagesOnly');
    if (mode === 'omni' && !images.length && !videos.length) return videoIssue('omniReferenceRequired');
    if (images.length > 10 || videos.length > 3) return videoIssue('imageVideoLimit', { model: 'Gemini Omni Flash', images: 10, videos: 3 });
    if (['edit', 'extend'].includes(mode) && (videos.length !== 1 || images.length)) return videoIssue('editSingleVideo');
    if (input.audio === false) return videoIssue('geminiAudio');
  } else if (/omni[_-]flash|gemini-omni/.test(canonical) && images.length + videos.length > 7) return videoIssue('omniCombinedLimit');
  if (/^veo-?3\.1/.test(canonical) && mode === 'omni' && images.length > 3) return videoIssue('imageLimit', { model: 'Veo', count: 3 });
  if (/^wan3/.test(model) && (images.length > 10 || videos.length > 5)) return videoIssue('imageVideoLimit', { model: 'Wan', images: 10, videos: 5 });
  if (canonical === 'minimax-h3-max' && input.baseUrl && !isFalVideoBase(input.baseUrl) && !isSoonStudioBase(input.baseUrl) && !isMiniMaxOfficialBase(input.baseUrl) && !isMetasoBase(input.baseUrl)) return videoIssue('h3Fal');
  if (['minimax-h3', 'h3', 'minimax-h3-max'].includes(canonical) && (images.length > 9 || videos.length > 3 || images.length + videos.length + audios.length > 12)) return videoIssue('h3Limit');
  if (/grok-imagine-video/i.test(model) && mode === 'omni' && images.length > 14) return videoIssue('imageLimit', { model: 'Grok', count: 14 });
  if (grokClip && (videos.length !== 1 || images.length)) return videoIssue('editSingleVideo');
  if (isKling4(model)) {
    const comfly = isComflyVideoBase(input.baseUrl) && /^kling-video-4\.0/i.test(model);
    const fal = isFalVideoBase(input.baseUrl) && canonical === 'kling-4.0';
    if (input.baseUrl && officialVideoProvider(input.baseUrl) !== 'kling' && !comfly && !fal && !isSoonStudioBase(input.baseUrl)) return videoIssue('klingRoute');
    if (images.length > 10 || videos.length > 5 || images.length + videos.length > 15) return videoIssue('klingLimit');
  } else if (/kling.*omni/i.test(model)) {
    if (videos.length > 1) return videoIssue('klingVideoLimit');
    if (images.length > (videos.length ? 4 : 7)) return videos.length ? videoIssue('klingMixedLimit') : videoIssue('imageLimit', { model: 'Kling Omni', count: 7 });
  }
  if (isSeedance(model)) {
    const maxImages = isSeedance25(model) ? 30 : 9;
    const maxVideos = isSeedance25(model) ? 10 : 3;
    if (images.length > maxImages || videos.length > maxVideos) return videoIssue('imageVideoLimit', { model: isSeedance25(model) ? 'Seedance 2.5' : 'Seedance 2.0', images: maxImages, videos: maxVideos });
  }
  const resolution = isLegacyH3(canonical)
    ? isMetasoH3(model, input.baseUrl)
      ? input.resolution?.toUpperCase() === '720P' ? '768P' : input.resolution
      : ({ '768P': '720P', '2K': '1080P' }[input.resolution?.toUpperCase() || ''] || input.resolution)
    : input.resolution;
  if (/grok/i.test(model) && (['omni', 'first_last_frame'].includes(mode) || input.voiceIds?.length) && resolution?.toUpperCase() === '1080P') return videoIssue('grokResolution');
  if (resolution && config && !config.supportedResolutions.some(value => value === resolution.toUpperCase())) return videoIssue('resolution');
  if (input.aspectRatio && config) {
    const ratios = isKling4(model) || isFalVideoBase(input.baseUrl)
      ? videoRatioOptions(model, mode, input.baseUrl) : config.supportedAspectRatios;
    if (!ratios.includes(input.aspectRatio) && !(input.aspectRatio === 'adaptive' && videoRatioLocked(model, mode, input.baseUrl))) return videoIssue('aspect');
  }
  if (mode === 'motion_control' && input.resolution?.toUpperCase() === '4K') return videoIssue('motionResolution');
  if (input.duration !== undefined && !videoDurationFollowsSource(model, mode) && !(input.duration === -1 && (isSeedance(model) || /^wan3/.test(model)))
    && !videoDurationOptions(model, input.resolution?.toUpperCase() || '720P', mode, input.baseUrl).includes(input.duration)) return videoIssue('duration');
  return null;
}

function referenceVideoAllowed(model: string) {
  const id = canonicalModelId(model).toLowerCase();
  return isKling4(id) || isSeedance(id) || /^wan3/.test(id) || ['minimax-h3', 'h3', 'minimax-h3-max', 'magi-2'].includes(id) || /kling.*omni|omni[_-]flash|gemini-omni/i.test(id);
}
