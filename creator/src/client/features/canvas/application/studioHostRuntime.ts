import { studioChannels } from '@client/features/canvas/application/studioGeneration';
import { startBlobDataUrlRead } from '@client/shared/media/image-utils';
import { compilerSettings, restoreStudioReference, studioNodeMedia } from "../model/studioConnections";
import { recordStudioResultVersion,syncStudioPreviews } from './studioPreview';
import { recoverStudioPromptOperationNode } from './studioPromptOperation';
import { recoverStudioSpeechNode } from './studioSpeech';
import {
recoverStudioIdleNode,
recoverStudioPromptReview,
restoreStudioTaskResult,
} from './studioTaskState';
import type { StudioScene } from "../model/types";
import { asRecord, asText, stripStudioPrefix } from '../model/studioNodeValues';
import { recoverStudioTextNode } from './videoWorkflowRecovery';


type StudioNode = StudioScene['nodes'][number];

const kindForNode: Record<string, 'image' | 'video' | 'chat' | 'voice'> = {
  'gen-image': 'image',
  'gen-video': 'video',
  'text-node': 'chat',
  'gen-speech': 'voice',
};

export function selectStudioModelFor(
  type: string,
  previous?: unknown,
  channels = studioChannels(),
): string {
  const targetKind = kindForNode[type];
  if (!targetKind) return '';
  const options = channels.filter((ch) => ch.kind === targetKind);
  const norm = (s: unknown) =>
    String(s || '')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '');
  const prevStr = typeof previous === 'string' ? previous : '';
  const match =
    options.find((ch) => ch.id === prevStr) ||
    options.find(
      (ch) =>
        prevStr &&
        [ch.route, ch.modelId, ch.name].some((id) => norm(id) === norm(prevStr)),
    );
  return (match || options.find((ch) => ch.preferred) || options[0])?.id || '';
}

export function selectStudioResultModel(node: StudioNode, channels = studioChannels()) {
  const settings = compilerSettings(node);
  const versions = Array.isArray(settings.beikeCanvasRuns) ? settings.beikeCanvasRuns : settings.generationVersions;
  const run = Array.isArray(versions) ? versions.map(asRecord).find((version, index) =>
    (asText(version.id) || `run-${index}`) === settings.beikeResultModelRunId) : undefined;
  const selection = stripStudioPrefix(asText(settings.model));
  const route = stripStudioPrefix(asText(run?.modelRouteKey));
  const expectedModel = route && stripStudioPrefix(asText(run?.model));
  const options = channels.filter(channel => channel.kind === kindForNode[node.type] &&
    (!expectedModel || channel.modelId === expectedModel));
  return (options.find(channel => route
    ? ('entryId' in channel ? channel.entryId : channel.route) === selection
    : channel.route === selection || ('entryId' in channel && channel.entryId === selection)) ||
    (!route ? options.find(channel => channel.modelId === selection) : undefined))?.id || '';
}

export function normalizeStudioNode(
  node: StudioNode,
  channels = studioChannels(),
): StudioNode {
  const restored = restoreStudioReference(recoverStudioIdleNode(node));
  const settings = (restored.settings as Record<string, unknown>) || {};
  if (settings.beikeOperation === 'depth-video') {
    return { ...restored, settings: { ...settings, model: 'beike:depth:video' } };
  }
  if (settings.beikePromptCompiler) {
    return {
      ...restored,
      settings: {
        ...settings,
        textNodeChatModel: selectStudioModelFor('text-node', settings.textNodeChatModel, channels),
        model: selectStudioModelFor('gen-video', settings.model, channels),
      },
    };
  }
  if (!kindForNode[restored.type]) return restored;
  const field = restored.type === 'text-node' ? 'textNodeChatModel' : 'model';
  if (field === 'model' && settings.beikeResultModelRunId) return restored;
  const model =
    settings.beikeVideoWorkflow === 'w3-copy'
      ? (
          channels.find(
            (ch) => ch.kind === 'video' && 'metasoH3' in ch && ch.metasoH3 && ch.id === settings[field],
          ) ||
          channels.find((ch) => ch.kind === 'video' && 'metasoH3' in ch && ch.metasoH3)
        )?.id || ''
      : selectStudioModelFor(restored.type, settings[field], channels);

  const errText = String(restored.errorMsg || settings.error || '');
  if (!restored.isGenerating && /请先配置\s*API\s*Key/i.test(errText)) {
    return {
      ...restored,
      errorMsg: undefined,
      settings: { ...settings, [field]: model, error: undefined },
    };
  }
  return model === settings[field]
    ? restored
    : { ...restored, settings: { ...settings, [field]: model } };
}

function clearSavedMediaFailure(node: StudioNode): StudioNode {
  if (node.type !== 'gen-image' && node.type !== 'gen-video') return node;
  const settings = compilerSettings(node);
  if (!(node.errorMsg || settings.error) || node.missingMedia || node.isGenerating ||
    node.beikeTaskId || node.beikeTaskRecord || node.beikeCanvasTaskId || node.beikePromptRecoveryRequired ||
    node.beikePromptOptimizing || node.beikePromptOptimizationError || settings.beikeOperation || settings.beikeCoverExportRatio) return node;
  if (!studioNodeMedia(node).url) return node;

  // Reopen on the retained result without changing task history.
  return { ...node, errorMsg: undefined, settings: { ...settings, error: undefined } };
}

export function recoverLoadedStudioScene(
  projectId: string,
  scene: StudioScene,
  channels = studioChannels(),
): StudioScene {
  return syncStudioPreviews({
    ...scene,
    nodes: scene.nodes.map((original) => {
      const promptRecovered = recoverStudioPromptOperationNode(
        recoverStudioPromptReview({ ...clearSavedMediaFailure(original), beikeCompilerRunning: undefined }),
      );
      const textRecovered = recoverStudioTextNode(projectId, promptRecovered);
      const settings = (textRecovered.settings as Record<string, unknown>) || {};
      const next =
        textRecovered.type === 'gen-speech'
          ? recoverStudioSpeechNode(projectId, textRecovered)
          : settings.beikeOperation === 'compose-original' && textRecovered.isGenerating
            ? {
                ...textRecovered,
                isGenerating: false,
                beikeTaskId: undefined,
                errorMsg: '上次本地处理已中断，请检查已有结果后继续。',
              }
            : textRecovered;
      return normalizeStudioNode(next, channels);
    }),
  });
}

export async function resolveStableStudioReference(
  item: { url: string; type: 'image' | 'video' | 'audio'; assetId?: string },
  loadAsset?: (url: string, localId: string | null) => Promise<Blob | undefined>,
  origin = typeof window !== 'undefined' ? window.location.origin : 'http://localhost',
): Promise<{ type: 'image' | 'video' | 'audio'; url: string }> {
  const { url, type, assetId } = item;
  if (typeof url !== 'string' || !url) throw new Error('参考素材缺少地址');
  const localId = assetId || (url.startsWith('local-asset://') ? decodeURIComponent(url.slice('local-asset://'.length)) : null);
  let blob: Blob | undefined;
  if (type === 'image' && !url.startsWith('data:') && loadAsset) {
    try {
      blob = await loadAsset(url, localId);
    } catch {
      /* Public URL remains usable */
    }
  }
  if (!blob && /^(https?:\/\/|\/storage\/)/i.test(url)) {
    const media = new URL(url, origin);
    return {
      type,
      url:
        media.origin === origin && media.pathname.startsWith('/storage/')
          ? media.pathname + media.search + media.hash
          : url,
    };
  }
  if (!blob && url.startsWith(`data:${type}/`)) return { type, url };
  if (url.startsWith('blob:')) {
    try {
      const response = await fetch(url);
      if (response.ok) blob = await response.blob();
    } catch {
      /* Fall back to persistent cache */
    }
  }
  if (!blob && localId && loadAsset) {
    blob = await loadAsset(url, localId);
  }
  const fallbackMime = type === 'video' ? 'video/mp4' : type === 'audio' ? 'audio/mpeg' : 'image/png';
  const blobType = blob?.type && blob.type !== 'application/octet-stream' ? blob.type : fallbackMime;
  if (!blob?.size || !blobType.startsWith(`${type}/`)) {
    throw new Error('参考素材已失效或类型不匹配，请重新导入');
  }
  const data = await new Promise<string>((resolve, reject) => {
    startBlobDataUrlRead(blob, reader => {
      const url = String(reader.result || '').replace(
        /^data:(?:application\/octet-stream|);base64,/i,
        `data:${fallbackMime};base64,`,
      );
      resolve(url);
    }, () => reject(new Error('无法读取参考素材')));
  });
  return { type, url: data };
}

export function applyStudioTaskResult(
  node: StudioNode,
  taskId: string,
  url?: string,
  error?: string,
): StudioNode {
  if (node.beikeTaskId !== taskId || !node.isGenerating) return node;
  const rawSettings = (node.settings as Record<string, unknown>) || {};
  const settings: Record<string, unknown> = {
    ...rawSettings,
    _preGenerateSnapshot: undefined,
    isGenerating: false,
    progress: url ? 100 : 0,
    error,
    ...(url && rawSettings.beikeCoverReviewTaskId === taskId ? { beikeCoverReviewUrl: url } : {}),
  };
  const update: Partial<StudioNode> = {
    beikeTaskId: undefined,
    beikeTaskRecord: undefined,
    beikePromptReviewPending: false,
    beikePromptOptimizing: false,
    beikePromptOptimizationError: undefined,
    isGenerating: false,
    errorMsg: error,
    settings,
  };
  if (!url) {
    return { ...restoreStudioTaskResult(node), ...update };
  }
  const previousVersions = Array.isArray(rawSettings.generationVersions)
    ? (rawSettings.generationVersions as Record<string, unknown>[])
    : [];
  if (node.type === 'gen-video') {
    return recordStudioResultVersion(
      node,
      {
        ...node,
        ...update,
        content: url,
        videoUrl: url,
        previewType: 'video',
        settings: { ...settings, generatedImages: [] },
      },
      previousVersions,
    );
  }
  const images = [{ id: taskId, fullUrl: url, thumbUrl: url, createdAt: Date.now() }];
  return recordStudioResultVersion(
    node,
    {
      ...node,
      ...update,
      content: url,
      imageUrl: url,
      previewType: 'image',
      generatedImages: images,
      settings: { ...settings, generatedImages: images, selectedImageIndex: 0 },
    },
    previousVersions,
  );
}
