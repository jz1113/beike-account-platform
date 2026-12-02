import { gatewayFetch } from '@client/shared/api/modelRequests';
import { getGatewayClientBaseUrl, getGatewayClientHeaders, getModelCredentials } from '@client/shared/api/gatewayClient';
import {
clearDepthSubmit,
peekDepthSubmit,
resolveDepthSubmit,
submitDepthImage,
submitDepthVideo,
} from '@client/shared/api/generation/depthGeneration';
import { GENERATION_CANCELLED_MESSAGE,isGenerationCancelled,throwIfGenerationAborted } from '@client/shared/api/generation/generationAbort';
import { requiresGenerationRecovery,SUBMISSION_RECOVERY_HINT } from '@client/shared/api/generation/generationRecovery';
import { readClientStorageConfig,storageConfigHeaders } from '@client/shared/api/storagePreferences';
import { isDepthImageTask, isDepthVideoTask } from '@client/shared/media/generationAttempt';
import { isTaskVideoReference } from '@client/shared/media/mediaHelper';
import { resolveConfiguredModalitySelection } from '@client/shared/models/modalityPreferences';
import { logLatencyAudit } from '@client/shared/telemetry/latencyAudit';
import { createUsageScope,operationUsageScope } from '@client/shared/utils/usageScope';
import { useAppStore,type GenerationTask } from '@client/store';
import { isImageTaskActive } from '@shared/domain/core/taskStatus';
import { isDepthQuality } from '@shared/domain/media/depthVideo';
import { getAspectRatioFromSize, normalizeImageUrlToStandardJpg } from '@shared/domain/media/drawing';
import { imageCapabilities,resolveImageGenerationQuality,resolveImageInferenceStrength } from '@shared/domain/media/imageCapabilities';
import { isSandVideoModel } from '@shared/domain/media/video';
import { isPlatformCloudRoute,stripPlatformCloudPrefix } from '@shared/domain/models/platformRelayCatalog';
import { formatUserError } from '@shared/domain/models/upstreamErrors';
import type { TaskUpdater } from './recoverAgentTurn';
import { submitAgentTask } from './submitAgentTask';
import { rememberSubmissionRequestError, claimSubmissionFlight, getGatewayBaseUrl, isVideoTask, prepareVideoSubmissionInput, prepareVideoReferences, prepareMotionImageReferences, prepareImageSubmission, prepareAudioReferences, recordSubmissionUsage, releaseSubmissionFlight } from "./prepareGenerationSubmission";

export { SLOW_POLL_HINT, isVideoTask, getMaxPollCount, getGatewayBaseUrl, claimSubmissionFlight, releaseSubmissionFlight, isSubmissionInFlight, SUBMISSION_RECOVERY_TIMEOUT, rememberSubmissionRequestError, submissionRequestError, forgetSubmissionRequestError, nextSubmissionRecovery, IMAGE_SUBMISSION_MAX_BYTES, prepareImageSubmission, prepareVideoReferences, prepareAudioReferences, prepareMotionImageReferences, prepareVideoSubmissionInput, recordSubmissionUsage } from "./prepareGenerationSubmission";

export type { SubmissionRecoveryObservation } from "./prepareGenerationSubmission";

export async function submitSingleGenerationTask(
  t: GenerationTask,
  updateGenerationTask: TaskUpdater,
  pollCounts: Record<string, number>,
  slowPollIds: Set<string>,
  signal?: AbortSignal,
) {
  if (t.submissionRecoveryRequired) return;
  if (signal?.aborted) {
    updateGenerationTask(t.id, {
      status: 'FAILURE',
      failReason: GENERATION_CANCELLED_MESSAGE,
      submissionRecoveryRequired: false,
    });
    return;
  }

  const currentTask = () => {
    const state = useAppStore.getState();
    return state.generationTasks.find(task => task.id === t.id) ||
      state.sessions?.flatMap(session => session.tasks).find(task => task.id === t.id);
  };
  const requireRecovery = (cause?: unknown) => {
    const current = currentTask();
    // A concurrent receipt query may have already linked or resolved this operation.
    if (current?.taskId || current?.resultUrl ||
      (current?.status === 'FAILURE' && current.submissionRecoveryRequired === false)) return;
    if (cause !== undefined && !isGenerationCancelled(cause, signal)) {
      rememberSubmissionRequestError(t.id, formatUserError(cause, '网络连接异常，请检查网络后重试'));
    }
    updateGenerationTask(t.id, {
      status: 'IN_PROGRESS', progress: '15%', submissionRecoveryRequired: true,
      failReason: SUBMISSION_RECOVERY_HINT,
    });
  };
  let claimedFlight = false;
  const claimSubmission = () => {
    const current = currentTask();
    if (!current || !isImageTaskActive(current.status) || current.taskId || current.resultUrl || current.submissionRecoveryRequired) return false;
    if (!claimSubmissionFlight(t.id)) return false;
    claimedFlight = true;
    return true;
  };

  try {
  if (t.mediaType === 'agent') {
    await submitAgentTask(t, updateGenerationTask, signal);
    return;
  }

  if (isDepthImageTask(t) || isDepthVideoTask(t)) {
    updateGenerationTask(t.id, { usageScope: t.usageScope || operationUsageScope(t.id, isDepthVideoTask(t) ? 'depth-video' : 'depth-image', t.model) });
    let payload = peekDepthSubmit(t.id);
    if (!payload) {
      const refUrl = t.referenceImages?.[0] || t.referenceImageUrl;
      payload = await resolveDepthSubmit(t.id, refUrl, {
        style: t.depthStyle || 'mocap',
        quality: isDepthQuality(t.quality) ? t.quality : 'standard',
        mode: isDepthVideoTask(t) ? 'depth-video' : 'depth-image',
      }, signal);
    }

    if (!payload) {
      updateGenerationTask(t.id, {
        status: 'FAILURE',
        failReason: '无法读取上传文件，请重新提交',
      });
      return;
    }

    throwIfGenerationAborted(() => Boolean(signal?.aborted));
    if (!claimSubmission()) return;

    try {
      if (isDepthImageTask(t)) {
        const { resultUrl } = await submitDepthImage(payload.file, payload.style, payload.quality, signal, t.id);
        clearDepthSubmit(t.id);
        updateGenerationTask(t.id, {
          status: 'SUCCESS', progress: '100%', resultUrl, submissionRecoveryRequired: false,
        });
      } else {
        const resolution = t.size === '480p' || t.size === '720p' ? t.size : undefined;
        const { taskId, recordId } = await submitDepthVideo(payload.file, payload.style, payload.quality, signal, t.id, resolution, t.canvasProjectId);
        delete pollCounts[t.id];
        slowPollIds.delete(t.id);
        updateGenerationTask(t.id, {
          status: 'IN_PROGRESS', progress: '25%', taskId, dbId: recordId, submissionRecoveryRequired: false,
        });
      }
    } catch (error) {
      if (requiresGenerationRecovery(error)) {
        requireRecovery();
        return;
      }
      updateGenerationTask(t.id, {
        status: 'FAILURE', submissionRecoveryRequired: false,
        failReason: formatUserError(error, '深度任务提交失败'),
      });
    }
    return;
  }

  const localUrl = getGatewayBaseUrl();
  const selection = t.modelRouteKey || t.model;
  const kind = isVideoTask(t) ? 'video' : t.mediaType === 'audio' ? 'voice' : 'image';
  const motionControlBaseUrl = kind === 'video' && t.videoRefMode === 'motion_control' ? getGatewayClientBaseUrl : undefined;
  const route = () => resolveConfiguredModalitySelection(kind, selection, t.modelRouteKey ? t.model : undefined, motionControlBaseUrl);
  const originalRoute = route();
  const readHeaders = () => getGatewayClientHeaders(originalRoute || selection, kind === 'image' ? 'image' : undefined);
  const gatewayHeaders = originalRoute === null ? {} : readHeaders();
  const checkRoute = () => {
    if (originalRoute === null || route() !== originalRoute
      || JSON.stringify(readHeaders()) !== JSON.stringify(gatewayHeaders)) {
      throw new Error('原生成线路已停用、移除或变更，请恢复原线路或重新选择后生成');
    }
  };
  const usageScope = t.usageScope || createUsageScope(t.mediaType || (isVideoTask(t) ? 'video' : 'image'), t.modelRouteKey || t.model, gatewayHeaders);
  updateGenerationTask(t.id, { usageScope });
  const isPlatformRelay = gatewayHeaders['x-relay-mode'] === 'platform_only' || isPlatformCloudRoute(selection);
  const resolvedWireModel = stripPlatformCloudPrefix(t.model) || t.model;
  const resolvedBaseUrl = gatewayHeaders['x-custom-base-url'] || (isPlatformRelay || isSandVideoModel(resolvedWireModel) ? undefined : localUrl);
  const capabilityBaseUrl = resolvedBaseUrl || (isPlatformRelay ? getGatewayClientBaseUrl(originalRoute || selection) : undefined);
  const video = isVideoTask(t);
  const isAudio = t.mediaType === 'audio';
  const clientT0 = Date.now();
  const refCount = Array.isArray(t.referenceImages)
    ? t.referenceImages.length
    : Array.isArray(t.images)
      ? t.images.length
      : t.referenceImageUrl
        ? 1
        : 0;

  let submissionDispatched = false;
  let res: Response;
  try {
    checkRoute();
    if (isAudio) {
      throwIfGenerationAborted(() => Boolean(signal?.aborted));
      if (!claimSubmission()) return;
      submissionDispatched = true;
      res = await gatewayFetch('/api/generate/audio', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'x-idempotency-key': t.id,
          ...gatewayHeaders,
          ...storageConfigHeaders(),
        },
        body: JSON.stringify({
          clientTaskId: t.id,
          canvasProjectId: t.canvasProjectId,
          prompt: t.prompt,
          text: t.prompt,
          model: resolvedWireModel || 'speech-2.8-hd',
          format: t.audioFormat || 'mp3',
          voice: t.audioVoice || 'zh-female-commercial',
          speed: t.audioSpeed ?? 1,
          ...(resolvedBaseUrl ? { customBaseUrl: resolvedBaseUrl } : {}),
          storageConfig: readClientStorageConfig(),
        }),
        signal,
      });
    } else if (video) {
      const rawRefs: string[] =
        Array.isArray(t.referenceImages) && t.referenceImages.length > 0
          ? t.referenceImages.filter(Boolean)
          : t.referenceImageUrl
            ? [t.referenceImageUrl]
            : [];

      const videoRefs = rawRefs.filter((u) => isTaskVideoReference(t, u));
      const imageRefs = rawRefs
        .filter((u) => !isTaskVideoReference(t, u))
        .map((img) => normalizeImageUrlToStandardJpg(img))
        .filter(Boolean) as string[];

      const videoBaseUrl = capabilityBaseUrl;
      const { backendReadable, ...videoInput } = prepareVideoSubmissionInput(t, videoBaseUrl, imageRefs, videoRefs);
      const finalVideoRefs = await prepareVideoReferences(videoRefs, signal, backendReadable);
      const finalImageRefs = t.videoRefMode === 'motion_control' ? await prepareMotionImageReferences(imageRefs, signal) : imageRefs;

      const videoBody = await prepareImageSubmission({
          clientTaskId: t.id,
          canvasProjectId: t.canvasProjectId,
          prompt: t.prompt,
          model: resolvedWireModel || 'doubao-seedance-2.5',
          duration: t.videoDuration || 5,
          aspect_ratio: t.size || '16:9',
          ...videoInput,
          ...(t.videoPreservePrompt ? { preserve_prompt: true } : {}),
          ref_mode: t.videoRefMode || 'omni',
          images: finalImageRefs,
          videos: finalVideoRefs,
          ...(t.referenceAudioUrls?.length ? {audios:await prepareAudioReferences(t.referenceAudioUrls, signal)} : {}),
          first_frame_image:
            t.videoRefMode === 'first_frame' || t.videoRefMode === 'first_last_frame'
              ? (('firstFrameImage' in t && typeof t.firstFrameImage === 'string' ? t.firstFrameImage : '') || imageRefs[0] || undefined)
              : undefined,
          last_frame_image:
            t.videoRefMode === 'first_last_frame'
              ? (('lastFrameImage' in t && typeof t.lastFrameImage === 'string' ? t.lastFrameImage : '') || (imageRefs.length >= 2 ? imageRefs[imageRefs.length - 1] : undefined))
              : undefined,
          camera_motion: 'cameraMotion' in t && typeof t.cameraMotion === 'string' ? t.cameraMotion : undefined,
          audio: 'generateAudio' in t && typeof t.generateAudio === 'boolean' ? t.generateAudio : undefined,
          ...(isSandVideoModel(resolvedWireModel) ? {} : { watermark: false }),
          ...(resolvedBaseUrl ? { customBaseUrl: resolvedBaseUrl } : {}),
          storageConfig: readClientStorageConfig(),
        }, signal);

      throwIfGenerationAborted(() => Boolean(signal?.aborted));
      checkRoute();
      if (!claimSubmission()) return;
      submissionDispatched = true;
      res = await gatewayFetch('/api/generate/video', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'x-idempotency-key': t.id,
          ...gatewayHeaders,
          ...storageConfigHeaders(),
        },
        body: videoBody,
        signal,
      });
    } else {
      const normalizeRef = (url: string) => normalizeImageUrlToStandardJpg(url) || url;
      const imgList = t.images?.length ? t.images : t.referenceImages?.length ? t.referenceImages : [];
      const refUrl = t.referenceImageUrl ? normalizeRef(t.referenceImageUrl) : undefined;
      // Keep numbered array slots intact; a primary alias must not add a duplicate first slot.
      const combinedImages = imgList.filter(Boolean).map(normalizeRef);
      if (refUrl && !combinedImages.includes(refUrl)) combinedImages.unshift(refUrl);
      const primaryRefUrl = refUrl || combinedImages[0] || undefined;
      const isWorkshop = t.source === 'workshop' || Boolean(t.workshopMode);
      const modelCreds = getModelCredentials(originalRoute || selection);
      const imageCaps = imageCapabilities(resolvedWireModel || t.model, gatewayHeaders['x-custom-protocol'] || modelCreds.protocol, capabilityBaseUrl);
      const imageQuality = resolveImageGenerationQuality(t.imageQuality, imageCaps);
      const inferenceStrength = resolveImageInferenceStrength(t.inferenceStrength, imageCaps);
      const imgBody: Record<string, unknown> = {
        prompt: t.prompt,
        model: resolvedWireModel || 'gpt-image-2',
        size: t.size || '2448x3264',
        aspectRatio: t.size === 'auto' || t.size === 'smart' ? 'auto' : t.aspectRatio || getAspectRatioFromSize(t.size),
        quality: t.quality || 'medium',
        ...(t.imageQuality && imageQuality ? { imageQuality } : {}),
        ...(t.imageBackground && imageCaps.supportsTransparentBackground ? { imageBackground: t.imageBackground } : {}),
        ...(inferenceStrength ? { inferenceStrength } : {}),
        ...(t.lora && imageCaps.supportsLora ? { lora: t.lora, loraScale: t.loraScale ?? 1.0 } : {}),
        ...(typeof t.seed === 'number' ? { seed: t.seed } : {}),
        referenceImageUrl: primaryRefUrl,
        useReferenceImage: t.useReferenceImage ?? Boolean(primaryRefUrl || combinedImages.length),
        source: 'home',
        ...(resolvedBaseUrl ? { customBaseUrl: resolvedBaseUrl } : {}),
        ...(t.taskType ? { taskType: t.taskType } : {}),
        ...(t.angleName ? { angleName: t.angleName } : {}),
        ...(t.sourceImageUrl ? { sourceImageUrl: t.sourceImageUrl } : {}),
        ...(isWorkshop
          ? { productImageUrl: primaryRefUrl, productTitle: t.title, workshopMode: t.workshopMode }
          : {}),
      };
      if (gatewayHeaders['x-custom-api-key']) {
        imgBody.customApiKey = gatewayHeaders['x-custom-api-key'];
      }
      if (gatewayHeaders['x-custom-protocol']) {
        imgBody.customProtocol = gatewayHeaders['x-custom-protocol'];
      }
      if (gatewayHeaders['x-custom-protocol'] === 'template' && modelCreds.requestTemplate) {
        imgBody.requestTemplate = modelCreds.requestTemplate;
      }
      if (combinedImages.length > 0) {
        imgBody.images = combinedImages;
        // The server accepts images as the canonical array; do not send the same base64 list twice.
      }
      imgBody.clientTaskId = t.id;
      imgBody.canvasProjectId = t.canvasProjectId;
      imgBody.storageConfig = readClientStorageConfig();
      const imgBodyStr = await prepareImageSubmission(imgBody, signal);
      throwIfGenerationAborted(() => Boolean(signal?.aborted));
      checkRoute();
      if (!claimSubmission()) return;
      updateGenerationTask(t.id, { submissionRecoveryRequired: true });
      submissionDispatched = true;
      res = await gatewayFetch('/api/generate/image', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'x-idempotency-key': t.id,
          ...gatewayHeaders,
          ...storageConfigHeaders(),
        },
        body: imgBodyStr,
        signal,
      });
    }
  } catch (networkErr: unknown) {
    // Once dispatch started, a lost or cancelled response may hide an accepted task.
    if (submissionDispatched) {
      requireRecovery(networkErr);
      return;
    }
    if (isGenerationCancelled(networkErr, signal)) {
      updateGenerationTask(t.id, {
        status: 'FAILURE',
        failReason: GENERATION_CANCELLED_MESSAGE,
        submissionRecoveryRequired: false,
      });
      return;
    }
    console.warn(`[generationEngine] 网络连接异常:`, (networkErr instanceof Error ? networkErr.message : String(networkErr)));
    logLatencyAudit({
      hypothesisId: 'H4',
      location: 'useGenerationEngine.ts:submit-network',
      message: 'client submit network error',
      data: { taskLocalId: t.id, video, model: t.model, refCount, clientMs: Date.now() - clientT0, error: String((networkErr instanceof Error ? networkErr.message : String(networkErr)) || networkErr) },
    });
    updateGenerationTask(t.id, {
      status: 'FAILURE',
      failReason: formatUserError(networkErr, '网络连接异常，请检查网络后重试'),
    });
    return;
  }

  if (signal?.aborted) {
    requireRecovery();
    return;
  }

  const clientSubmitMs = Date.now() - clientT0;
  const data = await res.json().catch(() => null);
  if (data?.usage) recordSubmissionUsage({ ...t, usageScope }, data);
  if (signal?.aborted) {
    requireRecovery();
    return;
  }
  logLatencyAudit({
    hypothesisId: 'H4',
    location: 'useGenerationEngine.ts:submit-done',
    message: 'client submit roundtrip',
    data: { taskLocalId: t.id, video, model: t.model, refCount, clientSubmitMs, httpStatus: res.status, ok: Boolean(data?.success), serverTiming: data?.timing || null, anomaly: clientSubmitMs > 45000 },
  });

  if (!data?.taskId && !data?.resultUrl && (data?.submissionUnknown === true || (res.ok && !data) || (res.status >= 500 && data?.submissionRejected !== true))) {
    requireRecovery(typeof data?.error === 'string' ? data.error : undefined);
    return;
  }

  // 服务端明确拒绝（包括参数错误、未配置密钥、上游拒绝）时，直接置为 FAILURE，避免误入恢复死循环
  if (data?.submissionRejected || ((!res.ok || data?.success === false) && data?.error && !data?.taskId && !data?.submissionUnknown)) {
    updateGenerationTask(t.id, {
      status: 'FAILURE',
      submissionRecoveryRequired: false,
      failReason: formatUserError(data?.error || `生成任务已被拒绝 (HTTP ${res.status})`),
    });
    return;
  }

  if ((!res.ok || !data?.success) && !data?.taskId) {
    updateGenerationTask(t.id, {
      status: 'FAILURE', submissionRecoveryRequired: false,
      failReason: formatUserError(data?.error || `生成任务提交失败 (HTTP ${res.status})`),
    });
    return;
  }

  pollCounts[`_start_${t.id}`] = Date.now();

  const finalResultUrl = data.resultUrl || data.audioUrl;
  recordSubmissionUsage({ ...t, usageScope }, data, Boolean(finalResultUrl));
  if (isAudio && data.submissionUnknown && !finalResultUrl) {
    requireRecovery(typeof data.error === 'string' ? data.error : '音频提交结果待核对，不会重新生成');
    return;
  }
  if (finalResultUrl) {
    delete pollCounts[`_start_${t.id}`];
    updateGenerationTask(t.id, {
      status: 'SUCCESS',
      progress: '100%',
      resultUrl: finalResultUrl,
      taskId: data.taskId,
      submissionRecoveryRequired: false,
      ...(data.model ? { model: data.model } : {}),
      ...(data.recordId ? { dbId: data.recordId } : {}),
    });
  } else if (data.taskId) {
    delete pollCounts[t.id];
    slowPollIds.delete(t.id);
    updateGenerationTask(t.id, {
      status: 'IN_PROGRESS',
      progress: '25%',
      taskId: data.taskId,
      submissionRecoveryRequired: false,
      ...(data.model ? { model: data.model } : {}),
      ...(data.recordId ? { dbId: data.recordId } : {}),
    });
  } else {
    requireRecovery('接口未返回任务 ID 或结果');
  }
  } finally {
    if (claimedFlight) releaseSubmissionFlight(t.id);
  }
}

export { isDepthImageTask, isDepthVideoTask };
