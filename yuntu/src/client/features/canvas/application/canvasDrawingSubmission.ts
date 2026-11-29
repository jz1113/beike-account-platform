import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { type VideoPromptContext } from '@client/shared/agent/videoPromptOperation';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { mediaReferenceSlots } from '@client/shared/media/videoReferences';
import { appendPhotographyPrompt, photographyPrompt } from '../model/canvasPhotography';
import { canvasGenerationRollback } from './canvasTaskState';
import { applyCanvasImageBackground } from './canvasImageBackground';
import { usesStudioDrawingRunner } from '../model/studioGeneration';
import { drawingGeometry } from "../model/canvasNodeGeometry";
import { useAppStore } from '@client/store';
import { saveCanvasProjects, useCanvasStore } from '../store/useCanvasStore';
import { resolveConfiguredModalitySelection, upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { buildPromptBarGenerationTasks } from '@client/shared/prompt-bar/promptBarSubmit';
import { calculateImageDimensions } from '@client/shared/prompt-bar/promptBarDisplay';
import { ALL_IMAGE_RATIO_ITEMS } from '@client/shared/prompt-bar/promptBarConstants';
import type { CanvasNode } from '../model/types';
import { appendNodeRun, referenceReady, linkedPrompt } from "../model/canvasGraph";
import { DEFAULT_PORTRAIT_TEXTURE, portraitTextureEnabled } from "../model/canvasPortraitTexture";
import { recoverVideoPromptOptimization, optimizeVideoPrompt, type VideoPromptOptimization } from '@client/shared/agent/videoPromptOptimizer';
import { videoPromptSkill } from '@shared/domain/assistant/skills/videoPromptSkills';
import { approveVideoPrompt, reusableVideoPromptDraft, reviewVideoPrompt, videoPromptReviewKey } from "../application/studioPromptOperation";

import type { StudioTaskCommands } from './studioTaskState';
import type { CanvasGenerationModel } from './canvasNodeFactory';

interface CanvasDrawingSubmission {
  node: CanvasNode;
  nodes: CanvasNode[];
  projectId: string;
  lock: { current: boolean };
  busy: boolean;
  isCoverDrawing: boolean;
  studioCommands: StudioTaskCommands | null;
  recovering: boolean;
  setError: (error?: ServiceMessage | Array<{ name: string; message: ServiceMessage }>) => void;
  optimizationRequest: { current: AbortController | null };
  setOptimizing: (active: boolean) => void;
  updateNode: (projectId: string, nodeId: string, patch: Partial<CanvasNode>) => void;
  promptContext: () => VideoPromptContext;
  linkedNodes: CanvasNode[];
  models: CanvasGenerationModel[];
  selectedModel: string;
  isVideo: boolean;
  videoSubmitIssue: ServiceMessage | undefined;
  config: NonNullable<CanvasNode['drawing']>;
  refs: string[];
  submitVideoMode: string;
  frameNodes: CanvasNode['videoFrameNodes'];
  firstFrame: string | undefined;
  lastFrame: string | undefined;
  audioRefs: string[];
  videoAspect: string;
  duration: number;
  motion: boolean;
  setSubmitting: (active: boolean) => void;
  optimizerNodes: CanvasNode[];
  videoModel: string;
  setReviewing: (active: boolean) => void;
  requestReview: Parameters<typeof reviewVideoPrompt>[2];
  optimizeOnly?: boolean;
}

export async function submitCanvasDrawingNode({
  node, nodes, projectId, lock, busy, isCoverDrawing,
  studioCommands, recovering, setError, optimizationRequest, setOptimizing, updateNode,
  promptContext, linkedNodes, models, selectedModel, isVideo, videoSubmitIssue,
  config, refs, submitVideoMode, frameNodes, firstFrame, lastFrame,
  audioRefs, videoAspect, duration, motion, setSubmitting, optimizerNodes,
  videoModel, setReviewing, requestReview, optimizeOnly,
}: CanvasDrawingSubmission) {
  if (node.layerLocked || lock.current || busy) return;
  if (node.resultModelRunId && !selectedModel && !recovering) {
    setError({ key: 'serviceErrors.missingModel' });
    return;
  }
  const project = useCanvasStore.getState().projects.find(item => item.id === projectId);
  const studioNode = project?.studioScene?.nodes.find(item => item.id === node.id);
  const workflow = studioNode?.settings as Record<string, unknown> | undefined;
  if (isCoverDrawing || usesStudioDrawingRunner(workflow)) {
    if (!studioCommands) { setError({ key: 'canvasMedia.runnerUnavailable' }); return; }
    lock.current = true;
    setError(undefined);
    try {
      if (!await studioCommands.run(node.id, undefined, optimizeOnly ? { optimizeOnly:true } : undefined)) {
        const result = studioCommands.read().nodes.find(item => item.id === node.id);
        if (result?.errorMsg) setError(describeServiceError(result.errorMsg,
          result.beikePromptOptimizationError ? 'canvasNodes.optimizer.skillFailed' : 'serviceErrors.canvasGenerationFailed'));
      }
    } catch (cause) {
      setError(describeServiceError(cause, optimizeOnly ? 'canvasNodes.optimizer.skillFailed' : 'serviceErrors.canvasGenerationFailed'));
    } finally { lock.current = false; }
    return;
  }
  if (recovering) {
    if (lock.current || busy) return;
    lock.current = true; setOptimizing(true); setError(undefined);
    const controller = new AbortController();
    optimizationRequest.current = controller;
    try {
      const value = await recoverVideoPromptOptimization(promptContext(), controller.signal);
      if (value) {
        updateNode(projectId, node.id, { promptOptimization: value, promptRecoveryRequired: false });
        try { await saveCanvasProjects(); } catch (err) { updateNode(projectId, node.id, { promptRecoveryRequired: true }); throw err; }
        setError({ key: 'canvasMedia.optimizationRecovered' });
      }
    } catch (err) {
      if (!controller.signal.aborted) setError(describeServiceError(err, 'serviceErrors.receiptPending'));
    } finally {
      lock.current = false; optimizationRequest.current = null; setOptimizing(false);
    }
    return;
  }

  if (linkedNodes.some((item) => !referenceReady(item))) { setError({ key: 'canvasMedia.referencesNotReady' }); return; }
  if (lock.current || busy || useCanvasStore.getState().projects.find((project) => project.id === projectId)?.nodes.find((item) => item.id === node.id)?.status === 'generating') return;
  if (!isVideo && resolveConfiguredModalitySelection('image', selectedModel) === null) {
    setError({ key: 'serviceErrors.imageChannelMismatch' });
    return;
  }
  if (!models.some((model) => model.id === selectedModel)) { setError({ key: 'serviceErrors.missingModel' }); return; }
  if (isVideo && videoSubmitIssue) {
    setError(videoSubmitIssue);
    return;
  }

  const ratio = ALL_IMAGE_RATIO_ITEMS.find((item) => item.id === config.aspect) || ALL_IMAGE_RATIO_ITEMS[0];
  const imageSize = config.quality === 'custom' || config.aspect === 'custom'
    ? `${config.customWidth || 1024}x${config.customHeight || 1024}`
    : calculateImageDimensions({ quickModel: upstreamModalityModelId('image', selectedModel), quickAspectId: config.aspect, quickQuality: config.quality, baseRatio: ratio }).sizeStr;
  const isPortraitTexture = !isVideo && portraitTextureEnabled(node);
  const pt = { ...DEFAULT_PORTRAIT_TEXTURE, ...(config.portraitTexture || {}) };
  const portraitPromptPrefix = isPortraitTexture
    ? `人像质感调节（人景融合：${pt.subject_scene_fusion}，光影融合：${pt.lighting_fusion}，皮肤：${pt.skin_texture}，纹理：${pt.surface_texture}，锐度：${pt.sharpness}）`
    : '';
  const baseLinkedPrompt = linkedPrompt(node, nodes);
  const rawEffectivePrompt = isPortraitTexture
    ? [portraitPromptPrefix, baseLinkedPrompt].filter(Boolean).join('，')
    : baseLinkedPrompt || (motion ? '将参考视频中的动作迁移到角色图，保持角色外观一致。' : '');
  const guidance = motion ? '' : photographyPrompt(config);
  const result = buildPromptBarGenerationTasks({
    quickGenMode: isVideo ? 'video' : 'image', quickPrompt: rawEffectivePrompt || guidance,
    quickRefImages: refs, activeSubjects: [],
    allSubjects: mediaReferenceSlots(refs).flatMap(slot => linkedNodes
      .filter(linked => linked.imageUrl === slot.url || linked.videoUrl === slot.url)
      .map(linked => ({ ...slot, id: `canvas-node:${linked.id}` }))),
    quickModel: selectedModel, quickQuality: config.quality, quickCount: config.count,
    sizeStr: imageSize, imageQuality: config.generationQuality ?? 'high',
    currentView: 'canvas', hasImageModels: models.some((model) => model.id === selectedModel),
    quickVideoRefMode: submitVideoMode, quickVideoFirstFrame: (frameNodes ? firstFrame : refs[0]) || null, quickVideoLastFrame: (frameNodes ? lastFrame : refs[1]) || null, quickVideoMultiFrames: refs, quickVideoAudioRefs: audioRefs,
    quickVideoCount: config.count, quickVideoModel: selectedModel, quickVideoAspectId: videoAspect, quickVideoResolution: config.quality,
    quickVideoDuration: duration, quickVideoGenerateAudio: config.audio, quickVideoContextIrEnabled: config.contextIrEnabled ?? true,
    quickDepthStyle: 'mocap', quickDepthQuality: 'standard',
  });
  if (!result.ok) { setError(result.issue ?? describeServiceError(result.error, 'canvasMedia.checkGenerationInput')); return; }
  for (const task of result.tasks) {
    if (guidance) task.prompt = appendPhotographyPrompt(task.prompt, guidance);
    if (!isVideo) {
      applyCanvasImageBackground(task, config.backgroundMode, refs.length > 0);
      if (/^\d+:\d+$/.test(config.aspect)) task.aspectRatio = config.aspect;
    }
  }
  lock.current = true;
  setSubmitting(true);
  setError(undefined);
  const addedNodes: string[] = [];
  let undoPending: (() => void) | undefined;
  const store = useCanvasStore.getState();
  try {
    let optimization: VideoPromptOptimization | undefined;
    const videoTask = result.tasks[0];
    if (isVideo && (optimizeOnly || config.optimizePrompt !== false || node.promptOptimization?.approvedDraft) &&
        optimizerNodes.length === 0 && videoPromptSkill(videoModel, videoTask.videoRefMode)) {
      const before = useCanvasStore.getState().projects.find((project) => project.id === projectId);
      const originalNode = before?.nodes.find((item) => item.id === node.id);
      const inputSignature = (item: CanvasNode | undefined) => JSON.stringify({ drawing: item?.drawing, content: item?.content, refs: item?.referenceNodeIds, frames: item?.videoFrameNodes });
      const linked = before?.nodes.filter((item) => node.referenceNodeIds?.includes(item.id));
      const controller = new AbortController();
      optimizationRequest.current = controller;
      setOptimizing(true);
      const visualRefs = videoTask.referenceImages || [];
      const audioReferences = videoTask.referenceAudioUrls || [];
      const submittedReferences = [...visualRefs, ...audioReferences];
      const input = {
        model: videoModel, prompt: videoTask.prompt, mode: videoTask.videoRefMode, duration: videoTask.videoDuration,
        aspect: videoTask.size, resolution: videoTask.videoResolution, audio: videoTask.generateAudio,
        images: visualRefs.filter((url) => !isVideoMediaUrl(url)).length, videos: visualRefs.filter(isVideoMediaUrl).length, audios: audioReferences.length,
      };
      const inputKey = videoPromptReviewKey(input, submittedReferences, selectedModel);
      const cached = originalNode?.promptOptimization;
      const reusable = reusableVideoPromptDraft(cached, input, submittedReferences, selectedModel);
      optimization = optimizeOnly || config.optimizePrompt !== false
        ? reusable ?? await optimizeVideoPrompt(input, controller.signal, { ...promptContext(), inputKey })
        : reusable?.approvedDraft ? reusable : undefined;
      if (optimization?.operationId && optimization.inputKey !== inputKey) {
        await promptContext().onResolved?.();
        throw new Error('原优化已完成，但输入已修改；原稿已保留，请核对后按当前输入重新优化');
      }
      if (optimization) optimization = { ...optimization, inputKey };
      controller.signal.throwIfAborted();
      const after = useCanvasStore.getState().projects.find((project) => project.id === projectId);
      if (inputSignature(after?.nodes.find((item) => item.id === node.id)) !== inputSignature(originalNode) || linked?.some((item) => after?.nodes.find((next) => next.id === item.id) !== item)) {
        throw new Error('节点或上游内容已修改，视频尚未提交，请重新生成');
      }
      if (optimization) {
        const expected = inputSignature(originalNode);
        setOptimizing(false); setReviewing(true);
        updateNode(projectId, node.id, { promptOptimization: optimization, promptRecoveryRequired: false });
        try { await saveCanvasProjects(); } catch (err) { updateNode(projectId, node.id, { promptRecoveryRequired: true }); throw err; }
        const approved = !optimizeOnly && optimization.approvedDraft ? approveVideoPrompt(optimization, optimization.approvedDraft, guidance) :
          await reviewVideoPrompt(optimization, controller.signal, requestReview, (draft) => {
          if (controller.signal.aborted) return;
          optimization = { ...optimization!, draft };
          updateNode(projectId, node.id, { promptOptimization: optimization });
        }, optimizeOnly, guidance);
        controller.signal.throwIfAborted();
        if (!approved) return;
        const latest = useCanvasStore.getState().projects.find((project) => project.id === projectId);
        const current = latest?.nodes.find((item) => item.id === node.id);
        if (upstreamModalityModelId('video', selectedModel) !== videoModel || !current || current.status === 'generating' || inputSignature(current) !== expected || linked?.some((item) => latest?.nodes.find((next) => next.id === item.id) !== item)) {
          throw new Error('节点或上游内容已修改，请重新检查提示词后生成');
        }
        if (optimizeOnly) {
          updateNode(projectId, node.id, { promptOptimization: {...approved, approvedDraft:guidance ? approved.draft : approved.submitted, submitted:undefined} });
          await saveCanvasProjects();
          return;
        }
        optimization = approved;
        result.tasks.forEach((task) => { task.prompt = approved.submitted!; task.videoPreservePrompt = true; });
      }
    }
    if (optimizeOnly) return;
    const previous = useCanvasStore.getState().projects.find(project => project.id === projectId)?.nodes.find(item => item.id === node.id);
    if (!previous || previous.layerLocked || previous.status === 'generating') return;
    let priorRunPatch: Partial<CanvasNode> = {};
    if (node.imageUrl || node.videoUrl) {
      const currentMediaUrl = isVideo ? node.videoUrl : node.imageUrl;
      const alreadyInRuns = (node.runs || []).some(
        (r) => (isVideo ? r.videoUrl : r.imageUrl) === currentMediaUrl,
      );
      if (!alreadyInRuns && currentMediaUrl) {
        priorRunPatch = appendNodeRun(node, {
          taskId: node.taskId,
          imageUrl: isVideo ? undefined : node.imageUrl,
          videoUrl: isVideo ? node.videoUrl : undefined,
          prompt: node.content,
          status: 'success',
        });
      }
      if (!isCoverDrawing) {
        const priorId = crypto.randomUUID();
        addedNodes.push(priorId);
        store.addNode(projectId, {
          id: priorId, type: isVideo ? 'video' : 'image', title: `${node.title || (isVideo ? '视频' : '图片')} · 上一版`,
          imageUrl: node.imageUrl, videoUrl: node.videoUrl, content: node.content, referenceNodeIds: node.referenceNodeIds,
          x: node.x - 360, y: node.y, width: 280, height: drawingGeometry(node).height, status: 'success',
        });
      }
    }
    const pending: Partial<CanvasNode> = {
      ...priorRunPatch,
      originalFileName: undefined, resultModelRunId: undefined,
      promptOptimization: optimization, taskId: result.tasks[0].id, generationIntent: result.tasks[0], status: 'generating',
      errorMessage: undefined,
      imageUrl: undefined, videoUrl: undefined, resultWidth: undefined, resultHeight: undefined,
      generationSize: isVideo ? videoAspect : imageSize,
      progress: 0, drawing: { ...config, model: selectedModel },
    };
    undoPending = () => {
      const current = useCanvasStore.getState().projects.find(project => project.id === projectId)?.nodes.find(item => item.id === node.id);
      const rollback = canvasGenerationRollback(current, previous, pending);
      if (rollback) updateNode(projectId, node.id, rollback);
    };
    updateNode(projectId, node.id, pending);
    result.tasks.slice(1).forEach((task, index) => {
      const id = crypto.randomUUID();
      addedNodes.push(id);
      store.addNode(projectId, {
        id, type: 'drawing', promptOptimization: optimization, generationKind: node.generationKind,
        drawing: { ...config, model: selectedModel }, taskId: task.id, generationIntent: task, title: `${isVideo ? '视频' : '图片'} ${index + 2}`,
        content: node.content, referenceNodeIds: node.referenceNodeIds, videoFrameNodes: frameNodes, status: 'generating',
        x: node.x + (index + 1) * (node.width + 32), y: node.y, width: node.width, height: node.height,
      });
    });
    await saveCanvasProjects();
    const current = useCanvasStore.getState().projects.find(project => project.id === projectId)?.nodes.find(item => item.id === node.id);
    if (current?.taskId !== result.tasks[0].id || current.status !== 'generating') {
      addedNodes.forEach(id => store.deleteNode(projectId, id));
      return;
    }
    useAppStore.getState().addBatchGenerationTasks(
      result.tasks.map((task) => ({ ...task, canvasProjectId: projectId })),
      result.sessionTitle, result.shouldCreateNewSession,
    );
  } catch (cause) {
    undoPending?.();
    addedNodes.forEach(id => store.deleteNode(projectId, id));
    if (optimizationRequest.current?.signal.aborted) return;
    const issue = describeServiceError(cause, optimizationRequest.current ? 'canvasNodes.optimizer.skillFailed' : 'serviceErrors.canvasGenerationFailed');
    setError(optimizationRequest.current ? { ...issue, titleKey: 'canvasNodes.optimizer.failed' } : issue);
  } finally {
    lock.current = false; optimizationRequest.current = null; setOptimizing(false); setReviewing(false); setSubmitting(false);
  }
}
