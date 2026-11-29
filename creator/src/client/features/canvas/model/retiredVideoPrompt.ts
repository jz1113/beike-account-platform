import { studioEdgeSources, studioNodeKind } from './studioConnections';
import { asRecord, asText } from './studioNodeValues';
import type { CanvasNode, CanvasProject, StudioScene } from './types';

type StudioNode = StudioScene['nodes'][number];

function savedText(value: unknown): string {
  const saved = asRecord(value);
  return [saved.draft, saved.submitted, saved.approvedDraft, saved.optimized, saved.original].map(asText).find(Boolean) || '';
}

function textTitle(title: string, kind: unknown) {
  const useDefault = !title || kind === 'video-prompt-optimizer' || /^(?:07[ ·]*)?(?:视频|模型)?提示词优化(?:器|节点)?$/.test(title);
  return { title: useDefault ? '文本' : title, kind: useDefault ? 'prompt' as const : null };
}

/** 将旧优化节点转为普通文本，保留节点标识、用户命名和最后编辑的文稿。 */
export function retireStudioPromptNode(node: StudioNode): StudioNode {
  const old = asRecord(node.settings);
  if (old.beikePromptCompiler !== true) return node;
  const settings = { ...old };
  const title = textTitle(asText(node.nodeName), old.beikeDefaultTitleKind);
  const content = savedText(node.beikePromptOptimization) || asText(old.textNodeDisplayText) || asText(old.beikeCompilerApproved)
    || asText(old.text) || asText(node.content) || asText(old.textNodeDraftPrompt) || asText(node.prompt);
  for (const key of ['beikePromptCompiler', 'beikeScriptOnly', 'beikeCompilerDrawing', 'textNodeIsAnalyzing', 'error', 'beikeTextRunError']) delete settings[key];
  return { ...node, type: 'text-node', nodeName: title.title, content, isGenerating: false, beikeTaskId: undefined, errorMsg: undefined,
    beikePromptOptimizing: undefined, beikePromptReviewPending: undefined, beikePromptRecoveryRequired: undefined,
    settings: { ...settings, text: content, textNodeDisplayText: content, isGenerating: false, beikeCanvasType: 'prompt', beikeDefaultTitleKind: title.kind } };
}

export function retireCanvasPromptNode(node: CanvasNode): CanvasNode {
  if (String(node.studioSubType) !== 'video-prompt-optimizer') return node;
  const raw = node.studioRaw && retireStudioPromptNode(node.studioRaw);
  const content = savedText(node.promptOptimization) || node.content || asText(raw?.content) || node.textPrompt || '';
  const title = textTitle(node.title || '', node.defaultTitleKind);
  return { ...node, type: 'prompt', title: title.title, defaultTitleKind: title.kind, studioSubType: undefined,
    studioRaw: raw, content, status: content ? 'success' : 'idle', errorMessage: undefined, progress: undefined };
}

/** 旧版将视频参数放在上游优化节点上，升级时一并接回其媒体输入。 */
export function retireStudioVideoTools(project: CanvasProject): CanvasProject {
  if (!project.studioScene) return project;
  const scene = retireStudioVideoScene(project.studioScene);
  return scene === project.studioScene ? project : { ...project, studioScene: scene };
}

export function retireStudioVideoScene(scene: StudioScene): StudioScene {
  const hasOldTool = scene.nodes.some(node => {
    const settings = asRecord(node.settings);
    return settings.beikePromptCompiler || settings.beikeCompilerSource || settings.beikeOptimizePrompt !== undefined
      || settings.beikePromptTextModel !== undefined || node.nodeName === '07 生成视频 · 模型提示词优化';
  });
  if (!hasOldTool) return scene;
  const byId = new Map(scene.nodes.map(node => [node.id, node]));
  const connections = [...scene.connections];
  let changed = false;
  const nodes = scene.nodes.map(node => {
    const old = asRecord(node.settings);
    if (old.beikePromptCompiler) {
      changed = true;
      return retireStudioPromptNode(node);
    }
    if (node.type !== 'gen-video') return node;
    const sources = scene.connections.filter(edge => edge.to === node.id).flatMap(edge => studioEdgeSources(edge, scene));
    const inputId = asText(old.beikeCompilerSource) || sources.find(id => asRecord(byId.get(id)?.settings).beikePromptCompiler === true);
    const input = inputId ? byId.get(inputId) : undefined;
    const oldTitle = node.nodeName === '07 生成视频 · 模型提示词优化';
    if (!inputId && !oldTitle && old.beikeOptimizePrompt === undefined && old.beikePromptTextModel === undefined) return node;
    const settings = { ...old };
    if (input) {
      const source = asRecord(input.settings);
      for (const key of ['model', 'duration', 'ratio', 'resolution', 'beikeVideoAudio', 'beikeVideoMode', 'inputItemOrder', 'inputImageOrder']) {
        if (source[key] !== undefined) settings[key] = source[key];
      }
      if (old.beikeVideoModelOverride) {
        settings.model = old.beikeVideoModelOverride;
        settings.ratio = old.ratio ?? settings.ratio;
        settings.resolution = old.resolution ?? settings.resolution;
      }
      const incoming = scene.connections.filter(edge => edge.to === input.id);
      const attached = new Set(connections.filter(edge => edge.to === node.id).flatMap(edge => studioEdgeSources(edge, scene)));
      for (const edge of incoming) for (const from of studioEdgeSources(edge, scene)) {
        const media = byId.get(from);
        if (!media || !['image', 'video', 'audio'].includes(studioNodeKind(media) || '') || attached.has(from)) continue;
        connections.push({ id: from + '-retired-prompt-' + node.id, from, to: node.id });
        attached.add(from);
      }
    }
    for (const key of ['beikeCompilerSource', 'beikeVideoModelOverride', 'beikeOptimizePrompt', 'beikePromptTextModel']) delete settings[key];
    changed = true;
    return { ...node, nodeName: oldTitle ? '07 生成视频' : node.nodeName, settings };
  });
  return changed ? { ...scene, nodes, connections } : scene;
}
