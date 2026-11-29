import type { CanvasNode, StudioScene } from './types';
import { asRecord, asText } from './studioNodeValues';

type StudioNode = StudioScene['nodes'][number];

function savedScriptText(content: string, draft: string, specialized: unknown) {
  if (content.trim()) return content;
  const rows = asRecord(specialized).scriptRows;
  if (Array.isArray(rows)) {
    const summary = rows.flatMap((item, index) => {
      const row = asRecord(item);
      const [scene, image, video] = [row.scene, row.imagePrompt, row.videoPrompt].map(asText);
      if (!scene && !image && !video) return [];
      return [`镜头 ${index + 1} · ${scene}\n静帧：${image}\n视频：${video}`];
    }).join('\n\n');
    if (summary) return summary;
  }
  return draft;
}

export function normalizeRetiredStudioScriptParse(node: StudioNode): StudioNode {
  if (node.type !== 'script-parse') return node;
  const settings = { ...asRecord(node.settings) };
  const error = asText(node.errorMsg) || asText(settings.error) || asText(settings.beikeTextRunError);
  const recorded = asText(settings.text) || asText(node.content);
  const content = savedScriptText(recorded === error ? '' : recorded, asText(node.prompt), settings.beikeSpecialized);
  if (node.beikeTextOperationId || error) {
    settings.beikeRetiredScriptOperation = { id: node.beikeTextOperationId, error: error || undefined };
  }
  delete settings.error;
  delete settings.progress;
  delete settings.isGenerating;
  delete settings.textNodeIsAnalyzing;
  delete settings.beikeTextRunError;
  const title = asText(node.nodeName) || asText(node.title);
  const defaultTitle = settings.beikeDefaultTitleKind === 'script-parse' || !title || title === '脚本解析';
  return {
    ...node,
    type: 'text-node',
    ...(defaultTitle ? { nodeName: '文本' } : {}),
    content,
    isGenerating: false,
    errorMsg: undefined,
    beikeTextOperationId: undefined,
    beikeTextRecoveryRequired: undefined,
    settings: { ...settings, beikeCanvasType: 'prompt', beikeDefaultTitleKind: defaultTitle ? 'prompt' : null, text: content },
  };
}

export function normalizeRetiredCanvasScriptParse(node: CanvasNode): CanvasNode {
  if (String(node.studioSubType) !== 'script-parse') return node;
  const raw = node.studioRaw;
  const settings = asRecord(raw?.settings);
  const content = node.content && node.content !== node.errorMessage ? node.content : asText(settings.text) || asText(raw?.content);
  const textPrompt = node.textPrompt ?? (asText(raw?.prompt) || undefined);
  const studioRaw = normalizeRetiredStudioScriptParse({
    ...raw,
    id: node.id,
    type: 'script-parse',
    nodeName: node.title ?? raw?.nodeName,
    content,
    prompt: textPrompt,
    beikeTextOperationId: node.textOperationId || raw?.beikeTextOperationId,
    errorMsg: node.errorMessage || raw?.errorMsg,
    settings: {
      ...settings,
      text: content,
      beikeDefaultTitleKind: node.defaultTitleKind ?? settings.beikeDefaultTitleKind,
      beikeSpecialized: node.specialized ?? settings.beikeSpecialized,
    },
  });
  const text = asText(studioRaw.content);
  return {
    ...node,
    type: 'prompt',
    studioSubType: undefined,
    studioRaw,
    title: asText(studioRaw.nodeName) || asText(studioRaw.title) || undefined,
    defaultTitleKind: asRecord(studioRaw.settings).beikeDefaultTitleKind === 'prompt' ? 'prompt' : null,
    content: text,
    textPrompt,
    status: text.trim() ? 'success' : 'idle',
    progress: undefined,
    errorMessage: undefined,
    textOperationId: undefined,
    textRecoveryRequired: undefined,
  };
}
