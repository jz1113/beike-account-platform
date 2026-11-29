import { useI18n } from '@client/shared/i18n';
import { describeServiceError, LocalizedServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { videoInputMessage } from '@client/shared/i18n/videoModeText';
import { coverReviewSource, coverWorkflowRole } from '../model/coverBatch';
import { NativeStudioCommandsContext } from '../hooks/useNativeStudioCommands';
import { hasVideoPromptRecovery, type VideoPromptContext } from '@client/shared/agent/videoPromptOperation';
import { mediaReferenceSlots } from '@client/shared/media/videoReferences';
import { resolveVideoParameters, videoInputIssue, videoModeIds } from '@shared/domain/media/videoCapabilities';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { drawingGeometry } from "../model/canvasNodeGeometry";
import { loadCanvasGenerationModels, persistCanvasMedia, selectCanvasDrawingModel } from "../application/canvasNodeFactory";
import { useContext, useEffect, useRef, useState } from 'react';
import { useAppStore } from '@client/store';
import { saveCanvasProjects, useCanvasStore } from '../store/useCanvasStore';
import { getVideoModelById } from '@shared/domain/media/video';
import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import type { CanvasNode } from '../model/types';
import { asRecord, asText, stripStudioPrefix } from '../model/studioNodeValues';
import { canReference, canvasVideoFrameImages, canvasVideoFrameNodes, isTextSource, linkedPrompt, withCanvasVideoFrameNodes } from "../model/canvasGraph";
import { remapPromptMediaMentions } from "../application/canvasReferenceRemap";
import { useCanvasImagePreview } from "./useCanvasImagePreview";
import { videoPromptSkill } from '@shared/domain/assistant/skills/videoPromptSkills';
import { useVideoPromptReview } from '../hooks/useCanvasSelectionActions';
import { videoPromptBindingMatches } from "../application/studioPromptOperation";

import { submitCanvasDrawingNode } from '../application/canvasDrawingSubmission';

export function useCanvasDrawingNodeActions({ node, projectId, nodes, resolveCanvasImageConfig }: {
  node: CanvasNode; projectId: string; nodes: CanvasNode[];
  resolveCanvasImageConfig: (config: NonNullable<CanvasNode['drawing']>, model: string, selection?: string) => NonNullable<CanvasNode['drawing']>;
}) {
  const { t } = useI18n();
  const editorAnchor = useRef<HTMLDivElement>(null);
  const updateNode = useCanvasStore((s) => s.updateNode);
  const initial = useAppStore.getState();
  const isVideo = node.generationKind === 'video';
  const { preview: imagePreview, ready: imagePreviewReady } = useCanvasImagePreview(isVideo ? undefined : node.imageUrl);
  const localConfig: NonNullable<CanvasNode['drawing']> = node.drawing || {
    model: node.model || (isVideo ? initial.quickVideoModel : initial.quickModel),
    quality: isVideo ? initial.quickVideoResolution : initial.quickQuality,
    aspect: isVideo ? initial.quickVideoAspectId : initial.quickAspectId,
    ...(isVideo ? { refMode: 'omni', duration: initial.quickVideoDuration } : {}),
    count: 1, references: [],
  };
  const workflowSettings = asRecord(node.studioRaw?.settings);
  const inlineVideoPrompt = workflowSettings.beikeInlineVideoPrompt === true;
  const compilerId = asText(workflowSettings.beikeCompilerSource);
  const compilerSettings = compilerId && asRecord(nodes.find(item => item.id === compilerId)?.studioRaw?.settings);
  const storedConfig = compilerSettings ? {
    ...localConfig,
    model: localConfig.videoModelOverride || stripStudioPrefix(asText(compilerSettings.model)) || localConfig.model,
    ...(localConfig.videoModelOverride ? {} : {
      quality: asText(compilerSettings.resolution) || localConfig.quality,
      aspect: asText(compilerSettings.ratio) || localConfig.aspect,
    }),
    refMode: asText(compilerSettings.beikeVideoMode) || localConfig.refMode,
    duration: parseFloat(asText(compilerSettings.duration)) || localConfig.duration,
    audio: typeof compilerSettings.beikeVideoAudio === 'boolean' ? compilerSettings.beikeVideoAudio : localConfig.audio,
  } : localConfig;
  const studioCommands = useContext(NativeStudioCommandsContext);
  const motion = node.studioSubType === 'motion-control';
  const [allModels, setModels] = useState(() => loadCanvasGenerationModels(isVideo, motion));
  const [error, setError] = useState<ServiceMessage | Array<{ name: string; message: ServiceMessage }>>();
  const [failedImageUrl, setFailedImageUrl] = useState<string>();
  const imageLoadFailed = Boolean(node.imageUrl && failedImageUrl === node.imageUrl);
  const lock = useRef(false);
  const optimizationRequest = useRef<AbortController | null>(null);
  const [optimizing, setOptimizing] = useState(false);
  const [reviewing, setReviewing] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const { requestReview, review } = useVideoPromptReview();
  useEffect(() => () => optimizationRequest.current?.abort(), []);
  const uploadLock = useRef(false);
  const [uploading, setUploading] = useState(false);

  useEffect(() => {
    const refresh = () => setModels(loadCanvasGenerationModels(isVideo, motion));
    window.addEventListener('models_updated', refresh);
    window.addEventListener('modality_models_updated', refresh);
    return () => { window.removeEventListener('models_updated', refresh); window.removeEventListener('modality_models_updated', refresh); };
  }, [isVideo, motion]);

  const change = (patch: Partial<typeof config>) => {
    const linkedEntries = (node.referenceNodeIds || []).flatMap((id) => {
      const target = nodes.find((item) => item.id === id);
      if (!target) return [];
      const url = target[isVideo && target.videoUrl ? 'videoUrl' : 'imageUrl'];
      return [{ id, url, isText: isTextSource(target) }];
    });
    const linkedUrls = linkedEntries.flatMap((entry) => (entry.url ? [entry.url] : []));
    const nextConfig = { ...config, ...(inlineVideoPrompt ? { audio: storedConfig.audio } : {}), ...patch };
    const nextAspect = nextConfig.aspect || (isVideo ? '16:9' : '1:1');
    const size = drawingGeometry({ ...node, drawing: { ...nextConfig, aspect: nextAspect } });
    const nextContent = patch.references && node.content ? remapPromptMediaMentions(node.content, refs, patch.references) : undefined;
    let nextReferenceNodeIds: string[] | undefined;
    if (patch.references) {
      const keptMedia = linkedEntries
        .filter((entry) => !entry.isText && (!entry.url || patch.references!.includes(entry.url)))
        .sort((a, b) => {
          const ia = a.url ? patch.references!.indexOf(a.url) : Number.MAX_SAFE_INTEGER;
          const ib = b.url ? patch.references!.indexOf(b.url) : Number.MAX_SAFE_INTEGER;
          return ia - ib;
        })
        .map((entry) => entry.id);
      const keptTexts = linkedEntries.filter((entry) => entry.isText).map((entry) => entry.id);
      nextReferenceNodeIds = [...keptMedia, ...keptTexts];
    }
    updateNode(projectId, node.id, {
      ...(patch.model !== undefined ? { resultModelRunId: undefined } : {}),
      ...(nextContent !== undefined && nextContent !== node.content ? { content: nextContent } : {}),
      ...(patch.aspect && !node.imageUrl && !node.videoUrl ? { width: Math.round(size.width), height: Math.round(size.height) } : {}),
      drawing: {
        ...nextConfig,
        ...(compilerId && patch.model ? { videoModelOverride: patch.model } : {}),
        ...(patch.references
          ? {
              references: patch.references.filter((url) => !linkedUrls.includes(url)),
              referenceOrder: patch.references,
            }
          : {}),
      },
      ...(nextReferenceNodeIds ? { referenceNodeIds: nextReferenceNodeIds } : {}),
    });
  };

  const models = allModels;
  const busy = node.status === 'generating' || submitting || optimizing || reviewing;
  const selectedModel = selectCanvasDrawingModel(node, storedConfig.model, models);
  const videoModel = upstreamModalityModelId('video', selectedModel);
  const videoBaseUrl = getGatewayClientBaseUrl(selectedModel);

  const linkedNodes = (node.referenceNodeIds || []).map((id) => nodes.find((item) => item.id === id)).filter((item): item is CanvasNode => Boolean(item));
  const isCoverDrawing = linkedNodes.some(item => item.studioSubType === 'cover-prompt-writer');
  const hasCoverReview = Boolean((node.studioRaw?.settings as Record<string, unknown> | undefined)?.beikeCoverReviewTaskId);
  const hasReviewNode = hasCoverReview && nodes.some(item => !item.layerHidden && !item.foldedInGroupId &&
    coverWorkflowRole(item) === 'review' && coverReviewSource(item, nodes)?.id === node.id);
  const linkedTextNodes = linkedNodes.filter(isTextSource);
  const optimizerNodes = linkedNodes.filter((item) => item.studioSubType === 'video-prompt-optimizer');
  const optimizerMediaUrls = optimizerNodes.flatMap((optNode) => {
    const optUpstream = (optNode.referenceNodeIds || [])
      .map((id) => nodes.find((item) => item.id === id))
      .filter((item): item is CanvasNode => Boolean(item));
    return [
      ...(optNode.drawing?.references || []),
      ...optUpstream
        .filter((item) => canReference(item) || (isVideo && item.videoUrl && !item.missingMedia))
        .map((item) => (isVideo ? item.videoUrl || item.imageUrl! : item.imageUrl!)),
    ];
  });
  const rawUnorderedRefs = [
    ...new Set([
      ...storedConfig.references,
      ...linkedNodes.filter((item) => canReference(item) || (isVideo && item.videoUrl && !item.missingMedia)).map((item) => (isVideo ? item.videoUrl || item.imageUrl! : item.imageUrl!)),
      ...optimizerMediaUrls,
    ]),
  ];
  const savedOrder = storedConfig.referenceOrder?.filter((url) => rawUnorderedRefs.includes(url));
  const unorderedRefs = savedOrder?.length
    ? [...savedOrder, ...rawUnorderedRefs.filter((url) => !savedOrder.includes(url))]
    : rawUnorderedRefs;
  const audioRefs = [...new Set([...linkedNodes, ...optimizerNodes.flatMap(optimizer =>
    (optimizer.referenceNodeIds || []).flatMap(id => nodes.filter(item => item.id === id))
  )].flatMap(item => item.audioUrl && !item.missingMedia ? [item.audioUrl] : []))];
  const videoParams = resolveVideoParameters(videoModel, {
    mode: motion ? 'motion_control' : storedConfig.refMode || 'omni',
    aspect: storedConfig.aspect, resolution: storedConfig.quality, duration: storedConfig.duration,
  }, videoBaseUrl, {
    images: unorderedRefs.filter(url => !isVideoMediaUrl(url)).length, videos: unorderedRefs.filter(isVideoMediaUrl).length,
  });
  const { mode: videoMode, aspect: videoAspect, duration } = videoParams;
  const frameNodesById = videoMode === 'first_last_frame' && (node.videoFrameNodes || storedConfig.refMode === 'first_last_frame')
    ? new Map(nodes.map(item => [item.id, item])) : undefined;
  const frameNodes = frameNodesById && canvasVideoFrameNodes(node, frameNodesById);
  const { first: firstFrame, last: lastFrame } = frameNodes && frameNodesById ? canvasVideoFrameImages(node, frameNodesById, frameNodes) : {};
  const refs = frameNodes ? [...new Set([firstFrame, lastFrame].filter((url): url is string => Boolean(url)).concat(unorderedRefs))] : unorderedRefs;
  const referenceNames = mediaReferenceSlots(refs).map(item => item.name);
  const config = isVideo
    ? { ...storedConfig, refMode: videoMode, aspect: videoAspect, duration, quality: videoParams.resolution,
        audio: motion || getVideoModelById(videoModel, videoBaseUrl)?.audioSupport === 'controllable'
          ? storedConfig.audio ?? (inlineVideoPrompt ? linkedTextNodes.some(item => item.id.endsWith('-analysis') && /【声音模式[：:]\s*生成声音】/.test(item.content || '')) : true)
          : undefined }
    : resolveCanvasImageConfig(storedConfig, upstreamModalityModelId('image', selectedModel), selectedModel);
  const submitVideoMode =
    isVideo &&
    videoMode === 'omni' &&
    refs.length === 0 &&
    audioRefs.length === 0 &&
    videoModeIds(videoModel, videoBaseUrl).includes('text')
      ? 'text'
      : videoMode;
  const preparationSignature = JSON.stringify({ model: selectedModel, videoModel, videoMode, config, prompt: linkedPrompt(node, nodes), refs, audioRefs });
  useEffect(() => {
    optimizationRequest.current?.abort();
    setError((prev) => (Array.isArray(prev) ? prev : undefined));
  }, [preparationSignature]);

  const specialExecution = Boolean(workflowSettings.beikeOperation || workflowSettings.beikeCompilerSource || workflowSettings.beikeVideoWorkflow);
  const missingFrame = frameNodes && (!firstFrame || !lastFrame || firstFrame === lastFrame);
  const validationIssue = isVideo && !specialExecution
    ? videoInputIssue({ model: videoModel, baseUrl: videoBaseUrl, refMode: submitVideoMode, images: refs.filter((url) => !isVideoMediaUrl(url)), videos: refs.filter(isVideoMediaUrl), audios: audioRefs, audio: config.audio, duration, resolution: config.quality, aspectRatio: videoAspect })
    : null;
  const validationMessage = validationIssue ? videoInputMessage(validationIssue) : undefined;
  const videoSubmitIssue: ServiceMessage | undefined = isVideo
    ? (missingFrame ? { key: 'canvasNodes.drawing.connectBothFrames' } : validationMessage)
    : undefined;
  const errorText = Array.isArray(error)
    ? error.map(({ name, message }) => t('canvasMedia.fileIssue', { name, error: t(message.key, message.params) })).join(' · ')
    : error ? t(error.key, error.params) : '';

  const uploadReferences = async (files: File[]) => {
    if (uploadLock.current || !files.length) return;
    uploadLock.current = true; setUploading(true); setError(undefined);
    const failures: Array<{ name: string; message: ServiceMessage }> = [];
    try {
      for (const file of files) {
        try {
          if (!(isVideo && (file.type.startsWith('video/') || isVideoMediaUrl(file.name))) && !file.type.startsWith('image/') && !/\.(png|jpe?g|webp|gif|avif)$/i.test(file.name)) {
            throw new LocalizedServiceError({ key: 'canvasMedia.chooseImage' });
          }
          const media = await persistCanvasMedia(file, 0, 0);
          const mediaUrl = isVideo ? media.videoUrl || media.imageUrl : media.imageUrl;
          if (!mediaUrl) throw new LocalizedServiceError({ key: 'canvasMedia.chooseImageVideo' });
          const current = useCanvasStore.getState().projects.find((project) => project.id === projectId)?.nodes.find((item) => item.id === node.id);
          if (!current) break;
          const drawing = current.drawing || config;
          updateNode(projectId, node.id, { drawing: { ...drawing, references: [...new Set([...drawing.references, mediaUrl])] } });
        } catch (cause) {
          failures.push({ name: file.name, message: describeServiceError(cause, 'canvasNodes.optimizer.uploadFailed') });
        }
      }
      if (failures.length) setError(failures);
    } finally {
      uploadLock.current = false; setUploading(false);
    }
  };

  const handleReorderMediaRef = (fromIndex: number, toIndex: number) => {
    if (fromIndex === toIndex || fromIndex < 0 || toIndex < 0 || fromIndex >= refs.length || toIndex >= refs.length) return;
    const nextRefs = [...refs];
    const [movedUrl] = nextRefs.splice(fromIndex, 1);
    nextRefs.splice(toIndex, 0, movedUrl);
    if (frameNodes && firstFrame && lastFrame && fromIndex < 2 && toIndex < 2) {
      if (node.layerLocked || busy) return;
      const remappedContent = node.content ? remapPromptMediaMentions(node.content, refs, nextRefs) : undefined;
      updateNode(projectId, node.id, {
        ...(remappedContent !== undefined && remappedContent !== node.content ? { content: remappedContent } : {}),
        ...withCanvasVideoFrameNodes(node, frameNodes, { first: frameNodes.last, last: frameNodes.first }),
        ...(!frameNodes.first && !frameNodes.last ? { drawing: { ...config, references: [lastFrame, firstFrame, ...config.references.filter(url => url !== firstFrame && url !== lastFrame)] } } : {}),
      });
      return;
    }
    change({ references: nextRefs });
  };

  const handleMoveMediaRef = (index: number, direction: -1 | 1) => {
    handleReorderMediaRef(index, index + direction);
  };
  const promptContext = (): VideoPromptContext => {
    const current = useCanvasStore.getState().projects.find((p) => p.id === projectId)?.nodes.find((n) => n.id === node.id);
    if (!current) throw new Error('原节点已不存在');
    return {
      projectId, nodeId: node.id, stage: 'video', runId: crypto.randomUUID(),
      readAssistantModel: () => useAppStore.getState().assistantModel,
      previousOperationId: current.promptOperationId, recoveryOnly: current.promptRecoveryRequired,
      onOperation: async (id) => { updateNode(projectId, node.id, { promptOperationId: id, promptRecoveryRequired: true }); await saveCanvasProjects(); },
      onResolved: async () => { updateNode(projectId, node.id, { promptRecoveryRequired: false }); await saveCanvasProjects(); },
    };
  };

  const recovering = isVideo && hasVideoPromptRecovery({ projectId, nodeId: node.id, stage: 'video', recoveryOnly: node.promptRecoveryRequired });

  const generate = (optimizeOnly = false) => submitCanvasDrawingNode({
    node, nodes, projectId, lock, busy, isCoverDrawing,
    studioCommands, recovering, setError: (issue) => setError(
      optimizeOnly && issue && !Array.isArray(issue) ? { ...issue, titleKey: 'canvasNodes.optimizer.failed' } : issue,
    ), optimizationRequest, setOptimizing, updateNode,
    promptContext, linkedNodes, models, selectedModel, isVideo, videoSubmitIssue,
    config, refs, submitVideoMode, frameNodes, firstFrame, lastFrame,
    audioRefs, videoAspect, duration, motion, setSubmitting, optimizerNodes,
    videoModel, setReviewing, requestReview, optimizeOnly,
  });

  const generateRef = useRef(generate);
  generateRef.current = generate;
  useEffect(() => {
    const onTriggerGenerate = (event: Event) => {
      const detail = (event as CustomEvent<{ nodeId?: string }>).detail;
      if (detail?.nodeId === node.id) {
        void generateRef.current();
      }
    };
    window.addEventListener('canvas:trigger-node-generate', onTriggerGenerate);
    return () => window.removeEventListener('canvas:trigger-node-generate', onTriggerGenerate);
  }, [node.id]);

  const switchNodeRun = useCanvasStore((s) => s.switchNodeRun);

  const geometry = drawingGeometry(node);
  const promptSkill = !motion && config.optimizePrompt !== false ? videoPromptSkill(videoModel, videoMode) : undefined;
  const promptRoute = inlineVideoPrompt ? `beike:video:${selectedModel}` : selectedModel;
  const matchingOptimization = promptSkill && videoPromptBindingMatches(node.promptOptimization, { model: videoModel, mode: videoMode }, promptRoute) ? node.promptOptimization : undefined;
  const promptSkillName = promptSkill?.displayName || promptSkill?.name || '视频提示词技能';
  const promptSkillLabel = !promptSkill
    ? config.optimizePrompt === false ? '提示词技能：未启用' : '提示词技能：暂无匹配'
    : (reviewing || node.studioRaw?.beikePromptReviewPending === true) && matchingOptimization ? `待确认 · ${promptSkillName}`
    : optimizing || node.studioRaw?.beikePromptOptimizing === true ? `优化中 · ${promptSkillName}`
    : matchingOptimization ? `${matchingOptimization.submitted ? '已用' : '已优化'} · ${promptSkillName}` : `待用 · ${promptSkillName}`;
  const showGeneration = submitting || node.status === 'generating';
  const hasMedia = !showGeneration && Boolean(node.imageUrl || node.videoUrl);
  const activeUrl = isVideo ? node.videoUrl : node.imageUrl;
  const resultRuns = isCoverDrawing ? [] : (node.runs ?? []).flatMap((run, index) => {
    const url = isVideo ? run.videoUrl : run.imageUrl;
    return url ? [{ id: run.id, index, url }] : [];
  });
  const storedRun = resultRuns.find(run => run.index === node.activeRunIndex);
  const activeRun = storedRun?.url === activeUrl ? storedRun : resultRuns.find(run => run.url === activeUrl) ?? storedRun;
  const activeRunIdx = activeRun?.index ?? node.activeRunIndex ?? 0;

  return {
    t, studioCommands, submitting, editorAnchor, motion, isVideo, review, imagePreview,
    imagePreviewReady, setFailedImageUrl, imageLoadFailed, geometry, showGeneration, hasMedia,
    promptSkill, promptSkillLabel, matchingOptimization, hasCoverReview, hasReviewNode,
    resultRuns, activeRunIdx, switchNodeRun,
    updateNode, config, models, selectedModel, videoModel,
    videoMode, duration, busy, uploading, recovering, optimizing,
    nodeIssue: Array.isArray(error) ? errorText : error, errorText, refs, referenceNames, frameNodes, firstFrame, lastFrame,
    linkedNodes, linkedTextNodes, change, uploadReferences, handleMoveMediaRef, handleReorderMediaRef,
    optimizationRequest, generate,
  };
}
