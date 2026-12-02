import { collectionInputIssue } from '@shared/domain/collection/collectionInput';
import { resolveConfiguredModalitySelection, upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import type { GenerationTask } from '@client/shared/media/creationTypes';
import {
  isDepthGenMode,
  DEPTH_IMAGE_LIMITS,
  DEPTH_VIDEO_LIMITS,
  type DepthQuality,
  type DepthVideoStyle,
  type QuickGenMode,
} from '@shared/domain/media/depthVideo';
import { formatSubjectMention } from '@shared/domain/prompts/prompt-engine/mentions';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { isVideoFile } from '@client/shared/api/mediaUpload';
import { resolveVideoMode, videoInputIssue, videoModeIds } from '@shared/domain/media/videoCapabilities';
import { t } from '@client/shared/i18n';
import type { ServiceMessage } from '@client/shared/i18n/serviceError';
import { videoInputMessage } from '@client/shared/i18n/videoModeText';
import { getGatewayClientBaseUrl, getModelCredentials } from '@client/shared/api/gatewayClient';
import { imageModelSupportsChannel } from '@shared/domain/media/imageCapabilities';
import { isPlatformCloudRoute } from '@shared/domain/models/platformRelayCatalog';
import {
  mediaReferenceSlots,
  normalizeVideoReferenceMentions,
} from '@client/shared/media/videoReferences';
import {
  normalizeReferenceMentions,
  findUnresolvedMentions,
  extractPromptMentions,
  mentionTokenToName,
  isStandardImageMention,
  isGenericSubjectMention,
  PROMPT_MENTION_REGEX,
  parseSubjectMention,
} from '@shared/domain/media/drawing';
import { resolveSubjectByMention } from './promptMentions';
import { formatSubjectName, type SubjectItem } from './promptBarConstants';
import { getRefMediaIdentity, resolveRefMediaFile, resolveRefMediaIdentity, resolveRefMediaName } from '@client/shared/media/refMediaRegistry';
import { stripSkillPromptDirectives } from '@client/shared/skills/model/creationSkillFlows';

export const IMAGE_VIDEO_REFERENCE_ERROR_KEY = 'promptBar.referenceMedia.validation.imageOnly';
export const AUDIO_UPLOAD_ERROR = '音频生成仅使用文字，无法添加参考素材。';
export const AUDIO_REFERENCE_ERROR = '音频生成仅使用文字。请移除参考素材或切换模式。';
export const AGENT_MODEL_REQUIRED = '请先配置并选择可用的对话模型';
export const SKILL_REQUIRES_AGENT_MODE_ERROR = '创作技能需在 Agent 模式下运行，请切换至 Agent 模式或输入画面描述';

export interface PromptBarSubmitInput {
  imageQuality?: GenerationTask['imageQuality'];
  quickGenMode: QuickGenMode;
  quickPrompt: string;
  quickRefImages: string[];
  quickVideoAudioRefs?: string[];
  activeSubjects: SubjectItem[];
  allSubjects: SubjectItem[];
  quickVideoRefMode: string;
  quickVideoFirstFrame: string | null;
  quickVideoLastFrame: string | null;
  quickVideoMultiFrames: string[];
  quickCount: number;
  quickVideoCount: number;
  quickModel: string;
  quickVideoModel: string;
  sizeStr: string;
  quickQuality: string;
  quickVideoAspectId: string;
  quickVideoResolution: string;
  quickVideoDuration: number;
  currentView: string;
  hasImageModels: boolean;
  hasVideoModels?: boolean;
  hasAudioModels?: boolean;
  hasAgentModel?: boolean;
  quickAudioModel?: string;
  assistantModel?: string;
  quickDepthStyle: DepthVideoStyle;
  quickDepthQuality: DepthQuality;
  quickVideoGenerateAudio?: boolean;
  quickVideoContextIrEnabled?: boolean;
  refMediaFile?: File | null;
  depthModelReady?: boolean;
}

export type PromptBarSubmitResult =
  | { ok: false; error: string; issue?: ServiceMessage }
  | {
      ok: true;
      tasks: GenerationTask[];
      cleanedPrompt: string;
      sessionTitle: string;
      shouldCreateNewSession: boolean;
    };

export function serializeSubjectMention(subject: SubjectItem): string {
  return formatSubjectMention(getRefMediaIdentity(subject.url), subject.name);
}

/** Resolve selected pills before name-based compatibility normalization. */
export function normalizeSubjectReferences(prompt: string, slots: { url: string; name: string }[], subjects?: SubjectItem[]): string {
  return prompt.replace(new RegExp(PROMPT_MENTION_REGEX.source, 'gi'), token => {
    const subject = parseSubjectMention(token);
    if (!subject) return token;
    const url = resolveRefMediaIdentity(subject.id, subjects);
    const slot = slots.find(item => item.url === url);
    return slot ? `@${slot.name}` : token;
  });
}

export function removeVideoAudioMention(prompt: string, index: number, count: number): string {
  return prompt.replace(new RegExp(PROMPT_MENTION_REGEX.source, 'gi'), token => {
    const slot = Number(/^音频([1-9]\d*)$/.exec(mentionTokenToName(token))?.[1]) - 1;
    if (slot === index) return '';
    return slot > index && slot < count ? `@音频${slot}` : token;
  }).replace(/[ \t]{2,}/g, ' ').trim();
}

/** Bind remaining numbered aliases to their original target before indices change. */
export function removePromptReferences(prompt: string, oldUrls: string[], removedUrls: Set<string>, subjects: SubjectItem[], removedAudioCount = 0): string {
  if (removedAudioCount) prompt = prompt.replace(/@音频([1-9]\d*)/g, (token, number) => Number(number) <= removedAudioCount ? '' : token);
  return prompt.replace(new RegExp(PROMPT_MENTION_REGEX.source, 'gi'), token => {
    const audioIndex = Number(/^音频([1-9]\d*)$/.exec(mentionTokenToName(token))?.[1]);
    if (audioIndex <= removedAudioCount) return '';
    const subject = resolveSubjectByMention(token, subjects, oldUrls);
    if (!subject) return token;
    if (removedUrls.has(subject.url)) return '';
    return serializeSubjectMention(subject);
  }).replace(/[ \t]{2,}/g, ' ').trim();
}

export function buildPromptBarSubjects(opts: {
  customSubjects: SubjectItem[];
  quickRefImages: string[];
  refImageNames: Record<string, string>;
  images?: { url: string; type?: string; title?: string; name?: string }[];
}): SubjectItem[] {
  const ordered: { id: string; url: string; defaultName?: string }[] = [];
  const seen = new Set<string>();

  const pushUnique = (id: string, url: string, defaultName?: string) => {
    if (!url || seen.has(url)) return;
    seen.add(url);
    ordered.push({ id, url, defaultName });
  };

  opts.quickRefImages.forEach((url, idx) => {
    if (url.startsWith('agent-file:')) return;
    pushUnique(`ref-${idx}`, url, opts.refImageNames[url]);
  });

  if (ordered.length === 0 && opts.images && opts.images.length > 0) {
    opts.images.forEach((img, idx) => {
      pushUnique(`prod-${idx}`, img.url, img.title || img.name);
    });
  }

  opts.customSubjects.forEach((s) => {
    pushUnique(s.id, s.url, s.name);
  });

  return ordered.map((item, idx) => {
    const rawName =
      opts.refImageNames[item.url] ||
      resolveRefMediaName(item.url) ||
      resolveRefMediaFile(item.url)?.name ||
      item.defaultName ||
      opts.customSubjects.find((s) => s.id === item.id || s.url === item.url)?.name;

    const cleanName = rawName?.replace(/\.[^/.]+$/, '').trim();

    return {
      id: item.id,
      url: item.url,
      name: cleanName || formatSubjectName(idx),
    };
  });
}

type PromptBarReferenceDraft = Pick<PromptBarSubmitInput,
  'quickGenMode' | 'quickPrompt' | 'quickRefImages' | 'allSubjects' | 'quickVideoRefMode'
  | 'quickVideoFirstFrame' | 'quickVideoLastFrame' | 'quickVideoMultiFrames' | 'quickVideoAudioRefs'>;

export function collectEffectiveImages(input: PromptBarReferenceDraft): string[] {
  const {
    quickGenMode,
    quickPrompt,
    quickRefImages,
    allSubjects,
    quickVideoRefMode,
    quickVideoFirstFrame,
    quickVideoLastFrame,
    quickVideoMultiFrames,
  } = input;

  const visualQuickRefs = quickGenMode === 'agent' ? quickRefImages : quickRefImages.filter((url) => !url.startsWith('agent-file:'));
  if (isDepthGenMode(quickGenMode)) {
    return visualQuickRefs.length > 0 ? [visualQuickRefs[0]] : [];
  }

  const referencedImages: string[] = [];
  const mentionRegex = new RegExp(PROMPT_MENTION_REGEX.source, 'gi');
  const allMatches = Array.from(quickPrompt.matchAll(mentionRegex));

  allMatches.forEach((m) => {
    const tag = m[0];
    const resolved = resolveSubjectByMention(tag, allSubjects, quickRefImages);
    if (resolved && !referencedImages.includes(resolved.url)) {
      referencedImages.push(resolved.url);
    }
  });

  if (quickGenMode === 'video') {
    if (quickVideoRefMode === 'first_last_frame') {
      const frames: string[] = [];
      if (quickVideoFirstFrame) frames.push(quickVideoFirstFrame);
      if (quickVideoLastFrame) frames.push(quickVideoLastFrame);
      return frames;
    }
    if (quickVideoRefMode === 'multi_frame') {
      return [...quickVideoMultiFrames];
    }
    return Array.from(new Set([...visualQuickRefs, ...referencedImages]));
  }

  return Array.from(new Set([...visualQuickRefs, ...referencedImages]));
}

export function buildOrderedMentionNames(
  effectiveImages: string[],
  allSubjects: SubjectItem[],
): string[] {
  return effectiveImages.map((url, idx) => {
    const subject = allSubjects.find((s) => s.url === url);
    return subject?.name || `图片${idx + 1}`;
  });
}

function validatePromptMentions(
  prompt: string,
  allSubjects: SubjectItem[],
  quickRefImages: string[],
  orderedMentionNames: string[],
  effectiveImages: string[],
): ServiceMessage | null {
  if (!prompt.trim()) return null;

  const slots = effectiveImages.map((url, index) => ({ url, name: `图片${index + 1}` }));
  const normalizedPrompt = normalizeReferenceMentions(
    normalizeSubjectReferences(prompt, slots, allSubjects),
    orderedMentionNames,
  );
  const unresolvedByName = findUnresolvedMentions(normalizedPrompt, orderedMentionNames);
  if (unresolvedByName.length > 0) {
    return { key: 'promptBar.referenceMedia.mentions.unavailable', params: { name: unresolvedByName[0] } };
  }

  for (const token of extractPromptMentions(normalizedPrompt)) {
    const name = mentionTokenToName(token);
    if (!name || isStandardImageMention(name) || isGenericSubjectMention(name)) continue;
    const seqMatch = name.match(/^(?:主体|模特|参考图|商品图|主图|图片|图|insp_|insp)(\d+)$/i);
    if (seqMatch) {
      const idx = parseInt(seqMatch[1], 10) - 1;
      if (idx >= 0 && (allSubjects[idx] || quickRefImages[idx])) continue;
    }
    const resolved = resolveSubjectByMention(token, allSubjects, quickRefImages);
    if (!resolved) {
      return { key: 'promptBar.referenceMedia.mentions.unavailable', params: { name } };
    }
  }

  return null;
}

export function resolvePromptBarVideoMode(model: string, draft: PromptBarReferenceDraft, references: string[], baseUrl?: string) {
  const mode = draft.quickVideoRefMode;
  const modes = videoModeIds(model, baseUrl);
  if (!references.length && !draft.quickVideoAudioRefs?.length && modes.includes('text')
    && !collectEffectiveImages({ ...draft, quickVideoRefMode: 'omni' }).length) return 'text';
  const preferred = mode === 'text' ? (modes.includes('omni') ? 'omni' : undefined) : mode;
  const videos = references.filter(isVideoMediaUrl).length;
  return resolveVideoMode(model, preferred, references.length - videos, videos, baseUrl);
}

export function audioDraftHasReferences(input: PromptBarSubmitInput, effectiveImages: string[]): boolean {
  return input.quickGenMode === 'audio' && Boolean(effectiveImages.length || input.quickRefImages.length
    || input.quickVideoAudioRefs?.length || input.quickVideoFirstFrame || input.quickVideoLastFrame || input.quickVideoMultiFrames.length);
}

export function collectionValidationMessage(prompt: string) {
  const issue = collectionInputIssue(prompt);
  return issue ? t(`resultTools.collection.${issue}`) : null;
}

export function validateSubmitInput(
  input: PromptBarSubmitInput,
  effectiveImages: string[],
): string | ServiceMessage | null {
  const { quickGenMode, quickPrompt, quickVideoRefMode, hasImageModels, hasVideoModels, refMediaFile } = input;

  if (quickGenMode === 'image' && effectiveImages.some(isVideoMediaUrl)) return { key: IMAGE_VIDEO_REFERENCE_ERROR_KEY };
  if (audioDraftHasReferences(input, effectiveImages)) return AUDIO_REFERENCE_ERROR;

  if (input.quickVideoAudioRefs?.length && quickGenMode !== 'video') {
    return { key: 'promptBar.referenceMedia.validation.audioForVideo' };
  }

  if (quickGenMode === 'collect') return collectionValidationMessage(quickPrompt);

  if (quickGenMode === 'agent') {
    if (!input.assistantModel?.trim() || input.hasAgentModel === false) return AGENT_MODEL_REQUIRED;
    if (!quickPrompt.trim() && effectiveImages.length === 0) {
      return '请输入与 Agent 助手交流的内容';
    }
    return null;
  }

  if (!isDepthGenMode(quickGenMode)
    && /#\[skill:[^\]]+\]/i.test(quickPrompt) && !stripSkillPromptDirectives(quickPrompt).trim()) {
    return SKILL_REQUIRES_AGENT_MODE_ERROR;
  }

  if (isDepthGenMode(quickGenMode)) {
    if (effectiveImages.length === 0) {
      return quickGenMode === 'depth-image' ? '请上传一张图片' : '请上传一段视频';
    }
    if (!refMediaFile) {
      return '无法读取上传文件，请重新上传';
    }
    if (quickGenMode === 'depth-image' && refMediaFile.size > DEPTH_IMAGE_LIMITS.maxBytes) {
      return `图片过大，请控制在 ${Math.round(DEPTH_IMAGE_LIMITS.maxBytes / 1024 / 1024)}MB 以内`;
    }
    if (quickGenMode === 'depth-video' && refMediaFile.size > DEPTH_VIDEO_LIMITS.maxDataUrlBytes) {
      return `视频过大，请控制在 ${Math.round(DEPTH_VIDEO_LIMITS.maxDataUrlBytes / 1024 / 1024)}MB 以内`;
    }
    if (quickGenMode === 'depth-image' && isVideoFile(refMediaFile)) {
      return '深度图片模式请上传图片文件';
    }
    if (quickGenMode === 'depth-video' && !isVideoFile(refMediaFile)) {
      return '深度视频模式请上传视频文件';
    }
    if (input.depthModelReady === false) {
      return '深度模型未就绪，请先安装深度模型';
    }
    return null;
  }

  if (quickGenMode === 'image' && !hasImageModels) {
    return '请先在设置中从网关拉取生图模型';
  }
  if (quickGenMode === 'image' && input.quickModel && !isPlatformCloudRoute(input.quickModel)) {
    const route = resolveConfiguredModalitySelection('image', input.quickModel);
    const credentials = getModelCredentials(input.quickModel);
    if (route === null || !imageModelSupportsChannel(upstreamModalityModelId('image', input.quickModel),
      credentials.baseUrl || getGatewayClientBaseUrl(input.quickModel), credentials.protocol)) {
      return { key: 'serviceErrors.imageChannelMismatch' };
    }
  }

  if (quickGenMode === 'video' && hasVideoModels === false) {
    return '请先在设置中从网关拉取视频模型';
  }

  if (quickGenMode === 'audio') {
    if (input.hasAudioModels === false) {
      return '请先在设置中配置音频模型';
    }
    if (!input.quickAudioModel?.trim()) {
      return '请先选择已同步的音频模型';
    }
    if (!quickPrompt.trim()) {
      return '请输入你想朗读或合成的音频文本内容';
    }
    return null;
  }

  if (!quickPrompt.trim() && effectiveImages.length === 0) {
    if (quickGenMode === 'video' && quickVideoRefMode === 'first_last_frame') {
      return { key: 'promptBar.referenceMedia.validation.missingFrameInput' };
    }
    if (quickGenMode === 'video' && quickVideoRefMode === 'multi_frame') {
      return { key: 'promptBar.referenceMedia.validation.missingMultiFrameInput' };
    }
    return { key: quickGenMode === 'video'
      ? 'promptBar.referenceMedia.validation.missingVideoInput'
      : 'promptBar.referenceMedia.validation.missingImageInput' };
  }

  if (quickGenMode === 'video') {
    if (!quickPrompt.trim()) return { key: 'promptBar.referenceMedia.validation.missingVideoPrompt' };
    const mediaError = videoInputIssue({
      model: upstreamModalityModelId('video', input.quickVideoModel),
      baseUrl: getGatewayClientBaseUrl(input.quickVideoModel),
      refMode: resolvePromptBarVideoMode(upstreamModalityModelId('video', input.quickVideoModel), input,
        effectiveImages, getGatewayClientBaseUrl(input.quickVideoModel)),
      images: effectiveImages.filter((url) => !isVideoMediaUrl(url)),
      videos: effectiveImages.filter(isVideoMediaUrl),
      audios: input.quickVideoAudioRefs, audio: input.quickVideoGenerateAudio,
      duration: input.quickVideoDuration,
      resolution: input.quickVideoResolution,
      aspectRatio: input.quickVideoAspectId,
    });
    if (mediaError) {
      return videoInputMessage(mediaError);
    }
    const normalized = normalizeVideoReferenceMentions(quickPrompt, effectiveImages, input.allSubjects);
    const slots = new Set(mediaReferenceSlots(effectiveImages).map((slot) => slot.name));
    input.quickVideoAudioRefs?.forEach((_,index)=>slots.add(`音频${index+1}`));
    for (const token of extractPromptMentions(normalized)) {
      const name = mentionTokenToName(token);
      if (parseSubjectMention(token) || !slots.has(name)) {
        return { key: 'promptBar.referenceMedia.mentions.unavailable', params: { name } };
      }
    }
  }

  if (quickGenMode === 'image' && quickPrompt.trim()) {
    const orderedMentionNames = buildOrderedMentionNames(effectiveImages, input.allSubjects);
    const mentionError = validatePromptMentions(
      quickPrompt,
      input.allSubjects,
      input.quickRefImages,
      orderedMentionNames,
      effectiveImages,
    );
    if (mentionError) return mentionError;
  }

  return null;
}
