import { normalizeRetiredStudioTool } from './studioNodeImport';
import type { StudioScene } from './types';
import { isCanvasLocalTool, isCanvasPriorityTool } from "./canvasNodeDefaults";
import { studioNodeKind, studioNodeMedia } from "./studioConnections";
import type { CanvasNode } from '@client/features/canvas/model/types';
import { asRecord, asText, stripStudioPrefix } from './studioNodeValues';

type StudioNode = StudioScene['nodes'][number];

export function canvasNodeToStudioNode(node: CanvasNode, previous?: StudioNode): StudioNode {
  const raw: StudioNode = previous
    ? structuredClone(normalizeRetiredStudioTool(previous))
    : node.studioRaw
      ? structuredClone(normalizeRetiredStudioTool(node.studioRaw))
      : { id: node.id, type: 'text-node' };

  const settings: Record<string, unknown> = { ...asRecord(raw.settings) };
  const previousVideo = (raw.type === 'video-input' || raw.type === 'input-image') && studioNodeKind(raw) === 'video'
    ? studioNodeMedia(raw) : undefined;
  settings.beikeCoverSourceUrl = node.coverSourceUrl;
  settings.beikeCoverPromptOperationId = node.coverPromptOperationId;
  settings.beikeSingleCoverInputKey = node.coverPromptInputKey;
  settings.beikeOriginalFileName = node.originalFileName;
  Object.assign(raw, {
    id: node.id,
    x: node.x,
    y: node.y,
    width: node.width,
    height: node.height,
    isGenerating: node.status === 'generating',
    createdAt: node.createdAt,
    missingMedia: node.missingMedia,
  });
  if (!previous && node.studioRaw && node.studioRaw.id !== node.id) {
    for (const key of ['beikeTaskId', 'beikeLastTaskId', 'beikeTaskRecord', 'beikeTaskStopped', 'beikePromptOperationId',
      'beikePromptRecoveryRequired', 'beikeSpeechOperationId', 'beikeSpeechRecoveryRequired']) delete raw[key];
  }
  settings.beikeCanvasType = node.type;
  settings.beikeDefaultTitleKind = node.defaultTitleKind;
  settings.beikeLayerLocked = node.layerLocked;
  settings.beikeLayerHidden = node.layerHidden;
  if (node.layerTask || node.layerOperationId) {
    settings.beikeLegacyLayerTask = {
      layerTask: node.layerTask,
      layerOperationId: node.layerOperationId,
      layerRetryAllowed: node.layerRetryAllowed,
      layerPrompt: node.layerPrompt,
      layerSourceNodeId: node.layerSourceNodeId,
      referenceImageUrl: node.referenceImageUrl,
    };
  } else {
    delete settings.beikeLegacyLayerTask;
  }
  settings.beikeFoldLeader = node.isFoldLeader;
  settings.beikeFoldedInGroupId = node.foldedInGroupId;
  settings.beikeFoldedCount = node.foldedCount;
  if (node.title !== undefined) raw.nodeName = node.title;
  settings.isGenerating = node.status === 'generating';
  settings.beikeResultModelRunId = node.resultModelRunId;
  if (node.type === 'drawing' && node.runs && Array.isArray(settings.generationVersions) &&
      !Array.isArray(settings.beikeCanvasRuns) && node.runs.length < settings.generationVersions.length) {
    const kept = new Set(node.runs.map(run => run.id));
    const remaining = settings.generationVersions.flatMap((version, index) => {
      const id = asText(asRecord(version).id) || `run-${index}`;
      return kept.has(id) ? [{ ...asRecord(version), id }] : [];
    });
    if (remaining.length === node.runs.length) settings.generationVersions = remaining;
  }
  if (node.activeRunIndex !== undefined && Array.isArray(settings.generationVersions) &&
      !Array.isArray(settings.beikeCanvasRuns) && settings.generationVersions[node.activeRunIndex]) {
    settings.activeGenerationVersionIndex = node.activeRunIndex;
  }
  if (node.status === 'error') {
    // Older native nodes stored their failure in content; studio nodes retain a separate cause.
    const legacyError = node.type === 'drawing' || node.type === 'audio' ? undefined : node.content;
    const error = node.errorMessage || asText(raw.errorMsg) || asText(settings.error) || legacyError || '生成失败，请检查设置后重试';
    raw.errorMsg = error;
    settings.error = error;
  } else {
    raw.errorMsg = undefined;
    delete settings.error;
  }

  if (node.studioSubType && isCanvasPriorityTool(node.studioSubType)) {
    raw.type = node.studioSubType;
    settings.beikeSpecialized = node.specialized;
    raw.beikeTextOperationId = node.textOperationId;
    raw.beikeTextRecoveryRequired = node.textRecoveryRequired;
    settings.smartBuild = node.specialized?.smartBuild;
    settings.beikeModelUrl = node.modelUrl;
    settings.text = node.content;
    settings.textNodeChatModel = node.textModel;
    settings.audioUrl = node.audioUrl;
    raw.prompt = node.textPrompt;
    if (node.studioSubType === 'motion-control') {
      raw.prompt = node.content;
      raw.beikeTaskId = node.taskId;
      settings.model = node.drawing?.model || node.model;
      settings.resolution = node.drawing?.quality;
      settings.beikeVideoMode = 'motion_control';
      settings.beikeVideoAudio = node.drawing?.audio;
      settings.beikeMotionReferences = node.drawing?.references;
    }
    raw.imageUrl = node.imageUrl;
    raw.videoUrl = node.videoUrl;
  } else if (node.studioSubType && isCanvasLocalTool(node.studioSubType)) {
    raw.type = node.studioSubType;
    settings.beikeNativeTool = true;
    if (node.studioSubType === 'table-editor-node' && node.content !== undefined) settings.text = node.content;
    if (node.content !== undefined) settings.beikeToolContent = node.content;
    if (node.imageUrl) raw.imageUrl = node.imageUrl;
    if (node.videoUrl) raw.videoUrl = node.videoUrl;
  } else if (node.studioSubType && ['storyboard-node', 'storyboard-chart-node', 'video-timeline', 'doodle-canvas'].includes(node.studioSubType)) {
    raw.type = node.studioSubType;
    if (node.content !== undefined) raw.prompt = node.content;
    if (node.imageUrl) { raw.content = node.imageUrl; raw.imageUrl = node.imageUrl; }
    if (node.videoUrl) { raw.content = node.videoUrl; raw.videoUrl = node.videoUrl; }
    if (node.timelineSnap !== undefined) settings.timelineSnap = node.timelineSnap;
    if (node.timelineClips) settings.timelineClips = node.timelineClips;
    if (node.doodleStrokes) settings.doodleStrokes = node.doodleStrokes;
    if (node.storyboardShots) settings.storyboardShots = node.storyboardShots;
    if (node.storyboardChart) {
      settings.beikeChartColumns = node.storyboardChart.columns;
      settings.beikeChartRowHeight = node.storyboardChart.rowHeight;
    }
  } else if (['prompt', 'note', 'frame', 'group'].includes(node.type)) {
    if (raw.type === 'custom-agent' || (!previous && !node.studioRaw)) {
      raw.type = 'text-node';
    }
    if (node.studioSubType === 'cover-prompt-writer') {
      settings.beikeCoverPromptWriter = true;
      if (node.status === 'success' && !node.textRecoveryRequired) delete settings.beikeTextRunError;
    }
    if (node.studioSubType === 'video-prompt-optimizer') {
      settings.beikePromptCompiler = true;
      settings.beikeScriptOnly ??= false;
      settings.textNodeComposerOpen = true;
      if (node.drawing) {
        const previousDrawing = asRecord(settings.beikeCompilerDrawing);
        settings.beikeCompilerDrawing = node.drawing;
        if (settings.beikeScriptOnly === true) {
          const { aspect, quality, duration, audio, model } = node.drawing;
          if (model?.startsWith('beike:video:') && model !== previousDrawing.model) settings.model = model;
          if (aspect && aspect !== previousDrawing.aspect) settings.ratio = aspect;
          if (quality && quality !== previousDrawing.quality) settings.resolution = quality;
          if (duration && duration !== previousDrawing.duration) {
            settings.duration = `${duration}s`;
            settings.beikeCompilerDurationEdited = true;
          }
          if (typeof audio === 'boolean' && audio !== previousDrawing.audio) settings.beikeVideoAudio = audio;
        }
      }
      if (node.promptOptimization) raw.beikePromptOptimization = node.promptOptimization;
    }
    if (node.status !== 'error') {
      const body = node.content ?? '';
      raw.content = body;
      settings.text = body;
      if (settings.beikeTextResultRequired) settings.textNodeDisplayText = body;
    }
    if (settings.beikePromptCompiler && settings.beikeScriptOnly === true) {
      // The template owns the segment selector. The canvas textarea only stores extra directions.
      if (node.textPrompt !== undefined) settings.textNodeDraftPrompt = node.textPrompt;
      else if (settings.textNodeDraftPrompt === raw.prompt) delete settings.textNodeDraftPrompt;
    } else if (node.textPrompt !== undefined) {
      raw.prompt = node.textPrompt;
      settings.textNodeDraftPrompt = node.textPrompt;
    }
    if (node.textModel) {
      settings.textNodeChatModel = settings.beikePromptCompiler
        ? `beike:chat:${stripStudioPrefix(node.textModel)}`
        : node.textModel;
    }
    settings.beikeTextHtml = node.textHtml;
    settings.textNodeBackgroundColor = node.textBackground;
    settings.textNodeWebSearchEnabled = node.textWebSearch;
    settings.textNodeForceBase64Image = node.textBase64Image;
    settings.textNodeGeminiApiFormat = node.textApiFormat;
    settings.textNodeGeminiTier = node.textTier;
    settings.textNodeReasoningEffort = node.textReasoningEffort;
    raw.beikeTextOperationId = node.textOperationId;
    raw.beikeTextRecoveryRequired = node.textRecoveryRequired;
  } else if (node.type === 'drawing') {
    const isVideo = node.generationKind === 'video';
    raw.type = isVideo ? 'gen-video' : 'gen-image';
    if (isVideo && Object.hasOwn(node, 'promptOptimization')) raw.beikePromptOptimization = node.promptOptimization;
    settings.beikeDrawingManuallySized = node.drawingManuallySized || undefined;
    if (isVideo) settings.beikeExplicitVideoFrames = node.videoFrameNodes ? true : undefined;
    raw.beikeCanvasTaskRecord = node.generationIntent;
    raw.beikeCanvasTaskId = node.taskId !== (raw.beikeTaskId || raw.beikeLastTaskId) ? node.taskId : undefined;
    if (!raw.beikeTaskId && !raw.beikeLastTaskId || Array.isArray(settings.beikeCanvasRuns)) {
      settings.beikeCanvasRuns = node.runs;
      settings.beikeCanvasRunIndex = node.activeRunIndex;
    }
    if (node.content !== undefined) raw.prompt = node.content;
    if (node.drawing?.model || (node.resultModelRunId && node.model)) settings.model = node.drawing?.model || node.model;
    if (node.drawing) {
      const { generationQuality, backgroundMode, customWidth, customHeight, base64Output, contextIrEnabled, seedancePrecheck, portraitTexture, cinemaConfig, photography, referenceOrder } = node.drawing;
      settings.beikeDrawingExtras = { generationQuality, backgroundMode, customWidth, customHeight, base64Output, contextIrEnabled, seedancePrecheck, portraitTexture, cinemaConfig, photography, referenceOrder };
      settings.beikeDrawingReferences = node.drawing.references;
      if (node.drawing.aspect) settings.ratio = node.drawing.aspect;
      if (node.drawing.count) settings.batchCount = node.drawing.count;
      if (isVideo) {
        if (settings.beikeCompilerSource && node.drawing.videoModelOverride) {
          settings.beikeVideoModelOverride = `beike:video:${stripStudioPrefix(node.drawing.videoModelOverride)}`;
        }
        if (node.drawing.quality) settings.resolution = node.drawing.quality;
        if (node.drawing.duration) settings.duration = `${node.drawing.duration}s`;
        if (node.drawing.refMode) settings.beikeVideoMode = node.drawing.refMode;
        if (typeof node.drawing.audio === 'boolean') settings.beikeVideoAudio = node.drawing.audio;
        if (typeof node.drawing.optimizePrompt === 'boolean') settings.beikeOptimizePrompt = node.drawing.optimizePrompt;
      } else if (node.drawing.quality) {
        settings.gptImageQuality = node.drawing.quality;
      }
    }
    const mediaUrl = isVideo ? node.videoUrl : node.imageUrl;
    if (!mediaUrl && raw.beikeCanvasTaskId) {
      raw.content = undefined;
      raw.imageUrl = undefined;
      raw.videoUrl = undefined;
    }
    if (mediaUrl) {
      raw.content = mediaUrl;
      raw.previewType = isVideo ? 'video' : 'image';
      if (isVideo) raw.videoUrl = mediaUrl;
      else raw.imageUrl = mediaUrl;
    }
  } else if (node.mediaUpload && (node.type === 'image' || node.type === 'video' || node.type === 'audio')) {
    raw.type = 'input-image';
    raw.content = node.type === 'audio' ? node.audioUrl : node.type === 'video' ? node.videoUrl : node.imageUrl;
    raw.imageUrl = node.type === 'image' ? node.imageUrl : undefined;
    raw.videoUrl = node.type === 'video' ? node.videoUrl : undefined;
    raw.previewType = node.type === 'audio' ? undefined : node.type;
    settings.audioUrl = node.type === 'audio' ? node.audioUrl : undefined;
    settings.mediaType = node.type;
    settings.beikeMediaUpload = true;
  } else if (node.type === 'file' || node.type === 'image' || node.type === 'video') {
    if (!previous && !node.studioRaw) raw.type = 'input-image';
    if (raw.type === 'input-image' || raw.type === 'video-input') {
      const url = node.videoUrl || node.imageUrl || node.audioUrl || '';
      if (url) raw.content = url;
      if (node.videoUrl) {
        raw.videoUrl = node.videoUrl;
        settings.mediaType = 'video';
      } else if (node.imageUrl) {
        raw.imageUrl = node.imageUrl;
        settings.mediaType = 'image';
      }
    }
  } else if (node.type === 'audio') {
    if (!previous && !node.studioRaw) raw.type = 'gen-speech';
    settings.beikeSpecialized = node.specialized;
    if (node.model) settings.model = node.model;
    if (node.audioUrl) {
      raw.content = node.audioUrl;
      settings.audioUrl = node.audioUrl;
    }
    raw.prompt = node.content && node.content !== node.audioUrl ? node.content : undefined;
    raw.beikeSpeechOperationId = node.speechOperationId;
    raw.beikeSpeechRecoveryRequired = node.speechRecoveryRequired;
  } else if (node.type === 'preview') {
    raw.type = 'preview';
    const url = node.videoUrl || node.imageUrl || '';
    if (url) {
      raw.content = url;
      raw.previewType = node.videoUrl ? 'video' : 'image';
    }
  } else if (node.type === 'save') {
    if (!previous && !node.studioRaw) raw.type = 'local-save';
  } else if (node.type === 'compare') {
    raw.type = 'image-compare';
    if (node.compareBeforeUrl) settings.beforeUrl = node.compareBeforeUrl;
    if (node.compareAfterUrl) settings.afterUrl = node.compareAfterUrl;
  }

  raw.settings = settings;
  if (previousVideo?.assetId && studioNodeMedia(raw).url !== previousVideo.url) {
    // A replacement URL no longer identifies the video file restored from the cache.
    delete raw._contentAssetId;
    delete raw.assetId;
    delete settings._localCacheAssetId;
    delete settings._contentAssetId;
    delete settings._assetId;
  }
  return raw;
}
