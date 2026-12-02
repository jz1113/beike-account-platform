import { getGatewayClientBaseUrl, getModelCredentials } from '@client/shared/api/gatewayClient';
import { t } from '@client/shared/i18n';
import { createGenerationAttemptId } from '@client/shared/media/generationAttempt';
import { imageCapabilities, resolveImageGenerationQuality, resolveImageInferenceStrength } from '@shared/domain/media/imageCapabilities';
import type { GenerationTask } from '@client/shared/media/creationTypes';
import {
  cleanPromptText,
  stripWorkshopPromptGuards,
  normalizeReferenceMentions,
} from '@shared/domain/media/drawing';
import {
  DEPTH_IMAGE_MODEL_ID,
  DEPTH_VIDEO_MODEL_ID,
  isDepthGenMode,
} from '@shared/domain/media/depthVideo';
import { normalizeVideoReferenceMentions } from '@client/shared/media/videoReferences';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import {
  collectEffectiveImages,
  resolvePromptBarVideoMode,
  buildOrderedMentionNames,
  validateSubmitInput,
  buildPromptBarSubjects,
  normalizeSubjectReferences,
  removePromptReferences,
  serializeSubjectMention,
  type PromptBarSubmitInput,
  type PromptBarSubmitResult,
} from './promptBarValidation';
import { formatAgentAttachmentNote, snapshotAgentDocuments } from './agentAttachments';
import { loadPromptPreferences } from './promptBarPreferencesTypes';
import { modalityPickerSelections, upstreamModalityModelId, type ModalityStorageKind } from '@client/shared/models/modalityPreferences';
import { stripSkillPromptDirectives } from '@client/shared/skills/model/creationSkillFlows';

function resolvedModel(kind: ModalityStorageKind, selection: string) {
  const trimmed = selection.trim();
  const choices = trimmed ? modalityPickerSelections(kind) : null;
  const selected = choices?.find(item => item.id === trimmed || item.entryId === trimmed)
    || choices?.find(item => item.modelId === trimmed);
  const modelId = selected?.modelId || upstreamModalityModelId(kind, trimmed);
  const route = selected?.entryId || trimmed;
  return {
    model: modelId || trimmed,
    modelRouteKey: route && (kind === 'chat' || route !== modelId) ? route : undefined,
  };
}

export type { PromptBarSubmitInput, PromptBarSubmitResult };
export { buildPromptBarSubjects, normalizeSubjectReferences, removePromptReferences, serializeSubjectMention };

/** 发送按钮 / 快捷键是否与提交校验一致 */
export function canSubmitPromptBar(
  input: PromptBarSubmitInput & { isSubmitting?: boolean },
): boolean {
  if (input.isSubmitting) return false;
  if (input.quickGenMode === 'image' && !input.hasImageModels) return false;
  if (input.quickGenMode === 'video' && input.hasVideoModels === false) return false;
  if (input.quickGenMode === 'audio' && input.hasAudioModels === false) return false;
  if (isDepthGenMode(input.quickGenMode) && input.depthModelReady === false) return false;
  const effectiveImages = collectEffectiveImages(input);
  return validateSubmitInput(input, effectiveImages) === null;
}

export function buildPromptBarGenerationTasks(
  input: PromptBarSubmitInput,
): PromptBarSubmitResult {
  const effectiveImages = collectEffectiveImages(input);
  const error = validateSubmitInput(input, effectiveImages);
  if (error) {
    return typeof error === 'string' ? { ok: false, error } : { ok: false, issue: error, error: t(error.key, error.params) };
  }

  const {
    quickGenMode,
    quickPrompt,
    quickCount,
    quickVideoCount,
    quickModel,
    quickVideoModel,
    sizeStr,
    quickQuality,
    quickVideoAspectId,
    quickVideoResolution,
    quickVideoDuration,
    quickDepthStyle,
    quickDepthQuality,
    quickVideoGenerateAudio,
    quickVideoContextIrEnabled,
  } = input;

  if (quickGenMode === 'agent' || quickGenMode === 'collect') {
    const batchTimestamp = Date.now();
    const batchId = createGenerationAttemptId('agent-batch');
    const cleaned = quickGenMode === 'agent'
      ? normalizeSubjectReferences(quickPrompt.trim(), effectiveImages.map((url, index) => ({ url, name: `附件${index + 1}` })))
      : quickPrompt.trim();
    const attachmentNote = quickGenMode === 'agent' ? formatAgentAttachmentNote(input.quickRefImages) : '';
    const prompt = attachmentNote ? `${cleaned}\n\n${attachmentNote}` : cleaned;
    const title = cleaned.slice(0, 32) || 'Agent 创作对话';
    const active = resolvedModel('chat', input.assistantModel || '');
    const task: GenerationTask = {
      id: createGenerationAttemptId('agent-task'),
      batchId,
      shotNo: 1,
      title,
      prompt,
      mediaType: 'agent',
      agentDocuments: quickGenMode === 'agent' ? snapshotAgentDocuments(effectiveImages) : undefined,
      model: quickGenMode === 'collect' ? 'direct-collection' : active.model,
      ...(quickGenMode !== 'collect' && active.modelRouteKey ? { modelRouteKey: active.modelRouteKey } : {}),
      size: '-',
      quality: 'high',
      useReferenceImage: quickGenMode === 'agent' && effectiveImages.length > 0,
      referenceImages: quickGenMode === 'agent' ? effectiveImages : [],
      status: 'IN_PROGRESS',
      progress: '15%',
      createdAt: batchTimestamp,
    };
    return {
      ok: true,
      tasks: [task],
      cleanedPrompt: cleaned,
      sessionTitle: title,
      shouldCreateNewSession: input.currentView !== 'generate' && input.currentView !== 'canvas',
    };
  }

  if (quickGenMode === 'audio') {
    const batchTimestamp = Date.now();
    const batchId = createGenerationAttemptId('audio-batch');
    const cleaned = stripSkillPromptDirectives(quickPrompt).trim();
    const title = cleaned.slice(0, 25) || '智能语音合成';
    const audio = resolvedModel('voice', input.quickAudioModel || '');
    const audioPreferences = loadPromptPreferences().audio;
    const task: GenerationTask = {
      id: createGenerationAttemptId(),
      batchId,
      shotNo: 1,
      title,
      prompt: cleaned,
      mediaType: 'audio',
      audioFormat: audioPreferences.format || 'mp3',
      audioVoice: audioPreferences.voice || 'zh-female-commercial',
      audioSpeed: audioPreferences.speed ?? 1,
      model: audio.model,
      ...(audio.modelRouteKey ? { modelRouteKey: audio.modelRouteKey } : {}),
      size: '-',
      quality: 'high',
      useReferenceImage: false,
      referenceImages: [],
      status: 'IN_PROGRESS',
      progress: '15%',
      createdAt: batchTimestamp,
    };
    return {
      ok: true,
      tasks: [task],
      cleanedPrompt: cleaned,
      sessionTitle: title,
      shouldCreateNewSession: input.currentView !== 'generate' && input.currentView !== 'canvas',
    };
  }

  if (isDepthGenMode(quickGenMode)) {
    const batchTimestamp = Date.now();
    const batchId = createGenerationAttemptId('batch');
    const isDepthVideo = quickGenMode === 'depth-video';
    const refUrl = effectiveImages[0];
    const task: GenerationTask = {
      id: createGenerationAttemptId(),
      batchId,
      shotNo: 1,
      title: isDepthVideo ? '深度动作捕捉' : '深度图片',
      prompt: isDepthVideo ? '深度动作捕捉' : '深度图片',
      mediaType: quickGenMode,
      depthStyle: quickDepthStyle,
      model: isDepthVideo ? DEPTH_VIDEO_MODEL_ID : DEPTH_IMAGE_MODEL_ID,
      size: '-',
      quality: quickDepthQuality,
      referenceImageUrl: refUrl,
      referenceImages: [refUrl],
      useReferenceImage: true,
      status: 'IN_PROGRESS',
      progress: '15%',
      createdAt: batchTimestamp,
    };
    return {
      ok: true,
      tasks: [task],
      cleanedPrompt: task.prompt,
      sessionTitle: task.title,
      shouldCreateNewSession: input.currentView !== 'generate' && input.currentView !== 'canvas',
    };
  }

  let finalPrompt = stripSkillPromptDirectives(quickPrompt).trim();
  if (effectiveImages.length > 0) {
    const orderedMentionNames = buildOrderedMentionNames(effectiveImages, input.allSubjects);
    finalPrompt = quickGenMode === 'video'
      ? normalizeVideoReferenceMentions(finalPrompt, effectiveImages, input.allSubjects)
      : normalizeReferenceMentions(
          normalizeSubjectReferences(
            finalPrompt,
            effectiveImages.map((url, index) => ({ url, name: `图片${index + 1}` })),
            input.allSubjects,
          ),
          orderedMentionNames,
        );
  }

  const cleanedPrompt = stripWorkshopPromptGuards(cleanPromptText(finalPrompt, true), true);
  const batchId = createGenerationAttemptId('batch');
  const batchTimestamp = Date.now();
  const countToGen = quickGenMode === 'video' ? quickVideoCount || 1 : quickCount || 1;
  const refImg = effectiveImages[0] || undefined;
  const imageCredentials = quickGenMode === 'image' ? getModelCredentials(quickModel) : undefined;
  const imageCaps = imageCapabilities(upstreamModalityModelId('image', quickModel), imageCredentials?.protocol, imageCredentials?.baseUrl);
  const imagePrefs = quickGenMode === 'image' ? loadPromptPreferences().image : undefined;
  const tasksToCreate: GenerationTask[] = [];

  const visual = resolvedModel(quickGenMode === 'video' ? 'video' : 'image', quickGenMode === 'video' ? quickVideoModel : quickModel);
  const videoRefMode = quickGenMode === 'video' ? resolvePromptBarVideoMode(
    visual.model, input, effectiveImages,
    getGatewayClientBaseUrl(quickVideoModel),
  ) : undefined;
  for (let i = 0; i < countToGen; i++) {
    const taskId = createGenerationAttemptId();
    tasksToCreate.push({
      id: taskId,
      batchId,
      shotNo: i + 1,
      title: cleanedPrompt.slice(0, 25) || (quickGenMode === 'video' ? '智能视频创作' : '快速商用生图'),
      prompt: cleanedPrompt,
      mediaType: quickGenMode === 'video' ? 'video' : 'image',
      model: visual.model,
      ...(visual.modelRouteKey ? { modelRouteKey: visual.modelRouteKey } : {}),
      size: quickGenMode === 'video' ? quickVideoAspectId : sizeStr,
      quality: quickGenMode === 'video' ? quickVideoResolution : quickQuality,
      imageQuality: quickGenMode === 'image' ? resolveImageGenerationQuality(input.imageQuality ?? imagePrefs?.quality, imageCaps) : undefined,
      inferenceStrength: quickGenMode === 'image' ? resolveImageInferenceStrength(imagePrefs?.inferenceStrength, imageCaps) : undefined,
      ...(quickGenMode === 'image' && imageCaps.supportsLora && imagePrefs?.lora ? { lora: imagePrefs.lora, loraScale: imagePrefs.loraScale ?? 1.0 } : {}),
      videoDuration: quickGenMode === 'video' ? quickVideoDuration : undefined,
      videoResolution: quickGenMode === 'video' ? quickVideoResolution : undefined,
      videoRefMode,
      generateAudio: quickGenMode === 'video' ? quickVideoGenerateAudio : undefined,
      videoContextIrEnabled: quickGenMode === 'video' ? quickVideoContextIrEnabled ?? true : undefined,
      referenceImageUrl: refImg,
      referenceImages: effectiveImages,
      referenceVideoUrls: effectiveImages.length ? effectiveImages.filter(isVideoMediaUrl) : undefined,
      ...(quickGenMode === 'video' && input.quickVideoAudioRefs?.length ? {referenceAudioUrls:input.quickVideoAudioRefs} : {}),
      useReferenceImage: effectiveImages.length > 0,
      status: 'IN_PROGRESS',
      progress: '15%',
      createdAt: batchTimestamp,
    });
  }

  return {
    ok: true,
    tasks: tasksToCreate,
    cleanedPrompt,
    sessionTitle: cleanedPrompt.slice(0, 25) || (quickGenMode === 'video' ? '智能视频创作' : '快速商用生图'),
    shouldCreateNewSession: input.currentView !== 'generate' && input.currentView !== 'canvas',
  };
}
