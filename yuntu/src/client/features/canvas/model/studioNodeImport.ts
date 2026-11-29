import { coverSizes } from '@client/features/canvas/model/coverBatch';
import { CANVAS_LOCAL_TOOLS, CANVAS_PRIORITY_TOOLS, isCanvasLocalTool, isCanvasPriorityTool } from "./canvasNodeDefaults";
import { studioEdgeSources, studioNodeKind, studioNodeMedia } from "./studioConnections";
import type { CanvasNode, CanvasStudioGroup, NodeRunHistory, StudioScene } from '@client/features/canvas/model/types';
import { asRecord, asText, asNumber, stripStudioPrefix } from './studioNodeValues';
import { normalizeRetiredStudioScriptParse } from './retiredScriptParse';

type StudioNode = StudioScene['nodes'][number];

function mapStudioVersionsToRuns(settings: Record<string, unknown>, kind: ReturnType<typeof studioNodeKind>): {
  runs?: NodeRunHistory[];
  activeRunIndex?: number;
} {
  const rawVersions = settings.generationVersions;
  if (!Array.isArray(rawVersions) || !rawVersions.length) return {};
  const runs: NodeRunHistory[] = rawVersions.map((item, idx) => {
    const ver = asRecord(item);
    const recipe = asRecord(ver.recipe);
    const recipeSettings = asRecord(recipe.settings);
    const mediaType = asText(ver.mediaType) || kind;
    const url = asText(ver.originalUrl) || asText(ver.content);
    return {
      id: asText(ver.id) || `run-${idx}`,
      taskId: asText(ver.id) || undefined,
      imageUrl: mediaType === 'video' || mediaType === 'audio' ? undefined : url || undefined,
      videoUrl: mediaType === 'video' ? url || undefined : undefined,
      audioUrl: mediaType === 'audio' ? url || undefined : undefined,
      prompt: asText(recipe.prompt) || undefined,
      ...(mediaType === 'video' && ver.promptOptimization && typeof ver.promptOptimization === 'object'
        ? { promptOptimization: ver.promptOptimization as NodeRunHistory['promptOptimization'] }
        : {}),
      model: stripStudioPrefix(asText(ver.model) || asText(recipeSettings.model) || asText(recipeSettings.beikeVideoModelOverride)) || undefined,
      modelRouteKey: stripStudioPrefix(asText(ver.modelRouteKey)) || undefined,
      status: 'success',
      createdAt: asNumber(ver.createdAt, Date.now()),
    };
  });
  const activeIdx = asNumber(settings.activeGenerationVersionIndex, runs.length - 1);
  return { runs, activeRunIndex: Math.max(0, Math.min(runs.length - 1, activeIdx)) };
}

// Retired tools are loaded as ordinary nodes without discarding their saved output.
export function normalizeRetiredStudioTool(node: StudioNode): StudioNode {
  if (node.type !== 'inpaint-crop' && node.type !== 'inpaint-stitch') return normalizeRetiredStudioScriptParse(node);
  const imageUrl = asText(node.imageUrl) || studioNodeMedia(node).url;
  const settings = { ...asRecord(node.settings) };
  const content = asText(node.prompt) || asText(settings.text) || asText(settings.beikeToolContent);
  delete settings.beikeNativeTool;
  delete settings.beikeToolContent;
  if (imageUrl) return { ...node, type: 'input-image', content: imageUrl, imageUrl, prompt: content, settings };
  return { ...node, type: 'text-node', content, settings: { ...settings, text: content } };
}

export function studioNodeToCanvasNode(saved: StudioNode, scene: StudioScene, now = Date.now()): CanvasNode {
  const group = (scene.groups as CanvasStudioGroup[]).find(item => Array.isArray(item?.nodeIds) && item.nodeIds.includes(saved.id));
  const references = new Set(scene.connections.filter(edge => edge.to === saved.id).flatMap(edge => studioEdgeSources(edge, scene)));
  return projectStudioNode(saved, references, group, now);
}

export function projectStudioNode(saved: StudioNode, references: Set<string> | undefined, group: CanvasStudioGroup | undefined, now: number): CanvasNode {
  const node = normalizeRetiredStudioTool(saved);
  const settings = asRecord(node.settings);
  const media = studioNodeMedia(node);
  const mediaKind = studioNodeKind(node);
  const isGenerating = Boolean(node.isGenerating || settings.isGenerating || settings.textNodeIsAnalyzing);
  const approvedPrompt = asText(settings.beikeCompilerApproved);
  const hasSavedCompilerResult = settings.beikePromptCompiler === true && Boolean(approvedPrompt) && approvedPrompt === asText(settings.text);
  const currentError = asText(node.errorMsg);
  const mirroredError = asText(settings.error);
  // Older compiler saves could preserve a resolved error in both renderer fields.
  const errorText = hasSavedCompilerResult && currentError === mirroredError
    ? '' : currentError || (hasSavedCompilerResult ? '' : mirroredError || asText(settings.beikeTextRunError));
  const status: CanvasNode['status'] = isGenerating
    ? 'generating'
    : errorText
      ? 'error'
      : media.url || asText(settings.text) || asText(node.content)
        ? 'success'
        : 'idle';

  const legacyLayer = asRecord(settings.beikeLegacyLayerTask);
  const base: CanvasNode = {
    id: node.id,
    coverSourceUrl: asText(settings.beikeCoverSourceUrl) || undefined,
    coverPromptOperationId: asText(settings.beikeCoverPromptOperationId) || undefined,
    coverPromptInputKey: asText(settings.beikeSingleCoverInputKey) || undefined,
    originalFileName: asText(settings.beikeOriginalFileName) || undefined,
    studioRaw: structuredClone(node),
    type: 'note',
    title: asText(node.nodeName) || asText(node.title) || undefined,
    defaultTitleKind: settings.beikeDefaultTitleKind === null ? null : typeof settings.beikeDefaultTitleKind === 'string'
      ? settings.beikeDefaultTitleKind as CanvasNode['defaultTitleKind'] : undefined,
    x: asNumber(node.x, 80),
    y: asNumber(node.y, 100),
    width: asNumber(node.width, 340),
    height: asNumber(node.height, 300),
    status,
    errorMessage: errorText || undefined,
    progress: asNumber(settings.progress, 0) || undefined,
    taskId: asText(node.beikeCanvasTaskId) || asText(node.beikeTaskId) || asText(node.beikeLastTaskId) || undefined,
    generationIntent: node.beikeCanvasTaskRecord as CanvasNode['generationIntent'],
    layerLocked: settings.beikeLayerLocked === true || undefined,
    layerHidden: settings.beikeLayerHidden === true || undefined,
    ...(legacyLayer.layerTask === true || typeof legacyLayer.layerOperationId === 'string' ? {
      layerTask: legacyLayer.layerTask === true,
      layerOperationId: asText(legacyLayer.layerOperationId) || undefined,
      layerRetryAllowed: typeof legacyLayer.layerRetryAllowed === 'boolean' ? legacyLayer.layerRetryAllowed : undefined,
      layerPrompt: typeof legacyLayer.layerPrompt === 'string' ? legacyLayer.layerPrompt : undefined,
      layerSourceNodeId: asText(legacyLayer.layerSourceNodeId) || undefined,
      referenceImageUrl: asText(legacyLayer.referenceImageUrl) || undefined,
    } : {}),
    isFoldLeader: settings.beikeFoldLeader === true || undefined,
    foldedInGroupId: asText(settings.beikeFoldedInGroupId) || undefined,
    foldedCount: asNumber(settings.beikeFoldedCount, 0) || undefined,
    promptOperationId: asText(node.beikePromptOperationId) || undefined,
    promptRecoveryRequired: Boolean(node.beikePromptRecoveryRequired) || undefined,
    textOperationId: asText(node.beikeTextOperationId) || undefined,
    textRecoveryRequired: Boolean(node.beikeTextRecoveryRequired) || undefined,
    speechOperationId: asText(node.beikeSpeechOperationId) || undefined,
    speechRecoveryRequired: Boolean(node.beikeSpeechRecoveryRequired) || undefined,
    missingMedia: Boolean(node.missingMedia) || undefined,
    groupId: group?.id,
    groupColor: group?.color,
    referenceNodeIds: references?.size ? [...references] : undefined,
    createdAt: asNumber(node.createdAt, now),
    ...mapStudioVersionsToRuns(settings, mediaKind),
    resultModelRunId: asText(settings.beikeResultModelRunId) || undefined,
    ...(Array.isArray(settings.beikeCanvasRuns) ? {
      runs: settings.beikeCanvasRuns as NodeRunHistory[],
      activeRunIndex: typeof settings.beikeCanvasRunIndex === 'number' ? settings.beikeCanvasRunIndex : undefined,
    } : {}),
  };

  if (isCanvasPriorityTool(node.type)) {
    const tool = CANVAS_PRIORITY_TOOLS[node.type];
    return {
      ...base,
      type: node.type === 'video-analyze' ? 'prompt' : node.type === 'motion-control' ? 'drawing' : 'note',
      ...(node.type === 'motion-control' ? {generationKind:'video' as const, drawing:{ model:stripStudioPrefix(asText(settings.model)), quality:asText(settings.resolution) || '720P', aspect:'1:1', count:1, references:Array.isArray(settings.beikeMotionReferences) ? settings.beikeMotionReferences.filter((value): value is string => typeof value === 'string') : [], refMode:'motion_control' as const, audio:settings.beikeVideoAudio !== false, optimizePrompt:false }} : {}),
      title: base.title || tool.title,
      width: asNumber(node.width, tool.width),
      height: asNumber(node.height, tool.height),
      studioSubType: node.type,
      specialized: {
        ...asRecord(settings.beikeSpecialized),
        ...(settings.smartBuild === true ? {smartBuild: true} : {}),
      },
      content: asText(settings.text) || (node.type === 'motion-control' ? asText(node.prompt) : node.type === 'video-analyze' ? asText(node.content) : undefined),
      textPrompt: asText(node.prompt) || undefined,
      textModel: stripStudioPrefix(asText(settings.textNodeChatModel)) || undefined,
      modelUrl: asText(settings.beikeModelUrl) || undefined,
      imageUrl: asText(node.imageUrl) || undefined,
      videoUrl: asText(node.videoUrl) || undefined,
      audioUrl: asText(settings.audioUrl) || undefined,
    };
  }

  if (isCanvasLocalTool(node.type)) {
    const tool = CANVAS_LOCAL_TOOLS[node.type];
    return {
      ...base,
      title: base.title || tool.title,
      width: asNumber(node.width, tool.width),
      height: asNumber(node.height, tool.height),
      studioSubType: node.type,
      content: asText(settings.beikeToolContent) || undefined,
      imageUrl: asText(node.imageUrl) || undefined,
      videoUrl: node.type === 'video-input' ? asText(node.videoUrl) || (!settings.beikeNativeTool ? media.url : '') || undefined : undefined,
    };
  }

  if (node.type === 'text-node' || node.type === 'custom-agent') {
    const bodyText = asText(settings.textNodeDisplayText) || asText(settings.text) || asText(node.content);
    const subType = node.type === 'text-node' && settings.beikeCoverPromptWriter ? 'cover-prompt-writer' : node.type === 'text-node' && settings.beikePromptCompiler ? 'video-prompt-optimizer' : undefined;
    const draft = asText(settings.textNodeDraftPrompt);
    const instruction = asText(node.prompt);
    const separateDraft = subType === 'video-prompt-optimizer' && settings.beikeScriptOnly === true;
    const promptInstruction = separateDraft ? (draft === instruction ? '' : draft) : draft || instruction;
    return {
      ...base,
      type: settings.beikeCanvasType === 'note' || settings.beikeCanvasType === 'frame' || settings.beikeCanvasType === 'group'
        ? settings.beikeCanvasType : 'prompt',
      ...(subType === 'cover-prompt-writer' || settings.beikeBatchCoverWriter === true
        ? { width: 250, height: 250 } : {}),
      studioSubType: subType,
      content: bodyText === errorText && status === 'error' ? '' : bodyText,
      textPrompt: promptInstruction || undefined,
      textModel: stripStudioPrefix(asText(settings.textNodeChatModel) || asText(settings.model)) || undefined,
      textHtml: asText(settings.beikeTextHtml) || undefined,
      textBackground: asText(settings.textNodeBackgroundColor) || undefined,
      textWebSearch: settings.textNodeWebSearchEnabled === true,
      textBase64Image: settings.textNodeForceBase64Image === true,
      textApiFormat: ['openai-compatible', 'gemini-official'].includes(asText(settings.textNodeGeminiApiFormat))
        ? settings.textNodeGeminiApiFormat as CanvasNode['textApiFormat'] : undefined,
      textTier: ['Pro', 'Flash'].includes(asText(settings.textNodeGeminiTier))
        ? settings.textNodeGeminiTier as CanvasNode['textTier'] : undefined,
      textReasoningEffort: ['auto','low','medium','high','xhigh','max'].includes(asText(settings.textNodeReasoningEffort))
        ? settings.textNodeReasoningEffort as CanvasNode['textReasoningEffort'] : undefined,
      ...(subType === 'video-prompt-optimizer' && settings.beikeCompilerDrawing && typeof settings.beikeCompilerDrawing === 'object'
        ? { drawing: settings.beikeCompilerDrawing as CanvasNode['drawing'] }
        : {}),
      ...(node.beikePromptOptimization && typeof node.beikePromptOptimization === 'object'
        ? { promptOptimization: node.beikePromptOptimization as CanvasNode['promptOptimization'] }
        : {}),
    };
  }

  if (node.type === 'storyboard-node' || node.type === 'storyboard-chart-node' || node.type === 'video-timeline' || node.type === 'doodle-canvas') {
    return {
      ...base,
      type: node.type === 'storyboard-node' || node.type === 'storyboard-chart-node' ? 'prompt' : 'drawing',
      studioSubType: node.type,
      generationKind: node.type === 'video-timeline' ? 'video' : 'image',
      content: asText(node.prompt) || asText(settings.text),
      imageUrl: mediaKind !== 'video' ? media.url || undefined : undefined,
      videoUrl: mediaKind === 'video' ? media.url || undefined : undefined,
      timelineSnap: typeof settings.timelineSnap === 'boolean' ? settings.timelineSnap : undefined,
      timelineClips: Array.isArray(settings.timelineClips) ? (settings.timelineClips as CanvasNode['timelineClips']) : node.type === 'video-timeline' ? legacyTimelineClips(settings) : undefined,
      doodleStrokes: Array.isArray(settings.doodleStrokes) ? (settings.doodleStrokes as CanvasNode['doodleStrokes']) : undefined,
      storyboardChart: node.type === 'storyboard-chart-node' ? {
        columns: Math.max(2, Math.min(5, Math.round(Number(settings.beikeChartColumns) || 3))),
        rowHeight: Math.max(72, Math.min(160, Math.round(Number(settings.beikeChartRowHeight) || 96))),
      } : undefined,
      storyboardShots: Array.isArray(settings.storyboardShots) ? (settings.storyboardShots as CanvasNode['storyboardShots']) : undefined,
    };
  }

  if (node.type === 'gen-image' || node.type === 'gen-video') {
    const isVideo = node.type === 'gen-video';
    const parsedDuration = parseInt(asText(settings.duration) || '5s', 10);
    const duration = Number.isFinite(parsedDuration) && parsedDuration > 0 ? parsedDuration : 5;
    const rawModel = stripStudioPrefix(asText(settings.model));
    const quality = isVideo ? asText(settings.resolution) || '768P' : asText(settings.gptImageQuality) || 'medium';
    const aspect = asText(settings.ratio) || (isVideo ? '16:9' : '1:1');
    const coverRatio = settings.beikeCoverOutputRatio ?? settings.beikeCoverExportRatio;
    const squareSize = asNumber(settings.beikeCoverOutputWidth, 0);
    let dimensions: readonly [number, number] | undefined;
    if (media.url && settings.beikeSizedCoverUrl === media.url) {
      if (coverRatio === '1:1' && squareSize > 0) dimensions = [squareSize, squareSize];
      else if (coverRatio === '3:4' || coverRatio === '4:3') dimensions = coverSizes[coverRatio];
    }
    return {
      ...base,
      type: 'drawing',
      ...(dimensions ? { resultWidth: dimensions[0], resultHeight: dimensions[1] } : {}),
      ...(settings.beikeDrawingManuallySized === true ? { drawingManuallySized: true } : {}),
      generationKind: isVideo ? 'video' : 'image',
      content: asText(node.prompt),
      ...(isVideo && node.beikePromptOptimization && typeof node.beikePromptOptimization === 'object'
        ? { promptOptimization: node.beikePromptOptimization as CanvasNode['promptOptimization'] }
        : {}),
      model: rawModel || undefined,
      aspectRatio: aspect,
      imageUrl: !isVideo ? media.url || undefined : undefined,
      videoUrl: isVideo ? media.url || undefined : undefined,
      drawing: {
        model: rawModel,
        ...(isVideo && settings.beikeCompilerSource && typeof settings.beikeVideoModelOverride === 'string'
          ? { videoModelOverride: stripStudioPrefix(settings.beikeVideoModelOverride) } : {}),
        quality,
        aspect,
        count: asNumber(settings.batchCount, 1),
        ...asRecord(settings.beikeDrawingExtras),
        references: Array.isArray(settings.beikeDrawingReferences) ? settings.beikeDrawingReferences : [],
        duration: isVideo ? duration : undefined,
        refMode: isVideo ? asText(settings.beikeVideoMode) || undefined : undefined,
        optimizePrompt: settings.beikeOptimizePrompt !== false,
        audio: typeof settings.beikeVideoAudio === 'boolean' ? settings.beikeVideoAudio : undefined,
      },
    };
  }

  if (node.type === 'gen-speech' || node.type === 'gen-music') {
    return {
      ...base,
      type: 'audio',
      content: asText(node.prompt) || asText(settings.text),
      audioUrl: media.url || undefined,
      specialized: asRecord(settings.beikeSpecialized),
      model: stripStudioPrefix(asText(settings.model)) || undefined,
    };
  }

  if (node.type === 'input-image' || node.type === 'video-input') {
    if (!media.url) {
      const retiredLayerTask = node.type === 'input-image' && (base.layerTask || node.id.startsWith('layer-task-'));
      return { ...base, type: retiredLayerTask ? 'image' : 'file' };
    }
    const mediaUpload = (node.type === 'input-image' || settings.beikeMediaUpload === true) || undefined;
    if (mediaKind === 'video' || node.type === 'video-input') return { ...base, type: 'video', videoUrl: media.url, mediaUpload };
    if (mediaKind === 'audio') return { ...base, type: 'audio', audioUrl: media.url, mediaUpload };
    return { ...base, type: 'image', imageUrl: media.url, mediaUpload };
  }

  if (node.type === 'preview') {
    const isVideo = node.previewType === 'video' || mediaKind === 'video';
    return {
      ...base,
      type: 'preview',
      imageUrl: !isVideo ? media.url || undefined : undefined,
      videoUrl: isVideo ? media.url || undefined : undefined,
    };
  }

  if (node.type === 'local-save' || node.type === 'save') return { ...base, type: 'save' };

  if (node.type === 'image-compare') {
    return {
      ...base,
      type: 'compare',
      compareBeforeUrl: asText(settings.beforeUrl) || undefined,
      compareAfterUrl: asText(settings.afterUrl) || undefined,
    };
  }

  return {
    ...base,
    type: media.url ? (mediaKind === 'video' ? 'video' : 'image') : 'note',
    content: asText(node.prompt) || asText(settings.text) || asText(node.type),
    imageUrl: mediaKind !== 'video' ? media.url || undefined : undefined,
    videoUrl: mediaKind === 'video' ? media.url || undefined : undefined,
  };
}

function legacyTimelineClips(settings: Record<string, unknown>): CanvasNode['timelineClips'] {
  if (!Array.isArray(settings.videoTimelineSources) || !Array.isArray(settings.videoTimelineClips)) return undefined;
  const sources = new Map(settings.videoTimelineSources.flatMap(source => {
    if (!source || typeof source.id !== 'string' || typeof source.url !== 'string' || !Number.isFinite(source.duration)) return [];
    return [[source.id, { url: String(source.url), duration: Number(source.duration), title: typeof source.fileName === 'string' ? source.fileName : undefined }] as const];
  }));
  return settings.videoTimelineClips.flatMap(clip => {
    const source = clip && sources.get(clip.sourceId);
    if (!source || typeof clip.id !== 'string' || !Number.isFinite(clip.sourceStart) || !Number.isFinite(clip.sourceEnd)) return [];
    return [{ ...source, id: clip.id, trimStart: clip.sourceStart, trimEnd: clip.sourceEnd }];
  });
}
