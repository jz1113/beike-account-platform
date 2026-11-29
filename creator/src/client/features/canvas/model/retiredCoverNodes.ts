import { studioNodeMedia } from './studioConnections';
import { asRecord, asText } from './studioNodeValues';
import type { CanvasNode, CanvasProject, StudioScene } from './types';

type StudioNode = StudioScene['nodes'][number];
const batchLayer = /^cover-[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}-(?:save|\d+-(?:ref|render(?:-writer)?))$/i;

const oldDemoId = 'canvas-proj-a714dcc3-884f-4d7e-8506-75bb9f236d51';
const demoRoles = new Set(['product', 'design', 'image', 'save', 'brief', 'reference', 'cover-layout', 'cover-compare', 'cover-review']);
const demoImagePrompt = '按上游设计生成一张完整封面，精确呈现已确认标题，保持商品外观。';

/** 旧安装自动初始化的空模板退出项目列表，已有编辑或素材的同 ID 项目照常打开。 */
export function isUnusedCoverDemo(project: CanvasProject): boolean {
  if (project.id !== oldDemoId || project.title !== '封面生成' || project.updatedAt !== project.createdAt ||
      project.nativeCommerce?.kind !== 'poster' || project.nativeCommerce.legacyScene || project.thumbnail) return false;
  const scene = project.studioScene;
  if (!scene || scene.groups.length || scene.textBoxes.length || scene.strokes.length) return false;
  const isDemoNode = (id: string) => id.startsWith(oldDemoId + '-') && demoRoles.has(id.slice(oldDemoId.length + 1));
  const isStockText = (value: unknown) => !value || value === demoImagePrompt;
  return scene.nodes.every(node => {
    const settings = asRecord(node.settings);
    return isDemoNode(node.id) && !studioNodeMedia(node).url && !node.isGenerating && !node.beikeTaskId &&
      !settings.beikeCoverBatch && !settings.text && !settings.textNodeDisplayText && !settings.textNodeDraftPrompt &&
      !settings.textNodeChatModel && !settings.model && isStockText(node.prompt);
  }) && project.nodes.every(node => isDemoNode(node.id) && isStockText(node.content) && isStockText(node.textPrompt) &&
    !node.imageUrl && !node.videoUrl && !node.audioUrl && !node.runs?.length && !node.taskId);
}

function isWriter(node: StudioNode) {
  const settings = asRecord(node.settings);
  return settings.beikeCoverPromptWriter === true || settings.beikeBatchCoverWriter === true;
}

/** 按旧质检连线找到下载节点真正引用的成图。 */
function findDownloadSources(project: CanvasProject) {
  const scene = project.studioScene;
  const replacements = new Map<string, Map<string, string>>();
  const record = (id: string, type: string, settings: unknown, inputs: string[]) =>
    ({ id, type, role: asText(asRecord(settings).beikeCoverStage), inputs });
  const incoming = new Map<string, string[]>();
  for (const edge of scene?.connections ?? []) {
    const refs = incoming.get(edge.to) ?? [];
    refs.push(edge.from);
    incoming.set(edge.to, refs);
  }
  const byId = new Map((scene?.nodes ?? []).map(node => [node.id,
    record(node.id, node.type, node.settings, incoming.get(node.id) ?? [])]));
  for (const node of project.nodes) {
    if (!byId.has(node.id)) byId.set(node.id, record(node.id,
      node.studioRaw?.type ?? (node.type === 'drawing' && node.generationKind !== 'video' ? 'gen-image' : node.type),
      node.studioRaw?.settings, node.referenceNodeIds ?? []));
  }
  for (const node of byId.values()) {
    if (node.type !== 'local-save' && node.type !== 'save') continue;
    for (const id of node.inputs) {
      const review = byId.get(id);
      if (review?.role !== 'review') continue;
      const compare = review.inputs.map(ref => byId.get(ref)).find(input => input?.role === 'compare');
      const image = (compare ?? review).inputs.find(ref => byId.get(ref)?.type === 'gen-image');
      if (!image) continue;
      const mapping = replacements.get(node.id) ?? new Map<string, string>();
      mapping.set(id, image);
      replacements.set(node.id, mapping);
    }
  }
  return { replacements, incoming };
}

/** 将原来由批量工具隐藏的图层恢复到普通画布，保留素材、生成版本、原操作回执和连线。 */
export function retireCoverNodes(project: CanvasProject): CanvasProject {
  if (project.retiredCoverNodesMigrated) return project;
  const background = new Set<string>();
  const remember = (node: StudioNode) => {
    const settings = asRecord(node.settings);
    if (settings.beikeBatchCoverWriter === true) background.add(node.id);
    const ids = asRecord(settings.beikeCoverBatch).ids;
    if (Array.isArray(ids)) for (const id of ids) {
      if (typeof id !== 'string' || !id.endsWith('-render')) continue;
      background.add(id);
      background.add(id + '-writer');
      background.add(id.replace(/-render$/, '-ref'));
    }
  };
  const scene = project.studioScene;
  scene?.nodes.forEach(remember);
  project.nodes.forEach(node => { if (node.studioRaw) remember(node.studioRaw); });
  const batch = (id: string) => background.has(id) || batchLayer.test(id);
  let changed = false;
  function migrateStudio(node: StudioNode): StudioNode {
    if (!batch(node.id) && !isWriter(node)) return node;
    changed = true;
    const settings = { ...asRecord(node.settings) };
    if (batch(node.id)) delete settings.beikeLayerHidden;
    if (!isWriter(node)) return { ...node, settings };
    delete settings.beikeBatchCoverWriter;
    delete settings.beikeCoverPromptWriter;
    const body = asText(settings.textNodeDisplayText) || asText(settings.text) || asText(node.content);
    return { ...node, type: 'text-node', content: body, settings: { ...settings, text: body } };
  }
  const sceneNodes = scene?.nodes.map(migrateStudio);
  if (!changed && !project.nodes.some(node => batch(node.id) || String(node.studioSubType) === 'cover-prompt-writer' ||
      (node.studioRaw && (isWriter(node.studioRaw) || asRecord(node.studioRaw.settings).beikeCoverStage === 'review'))) &&
      !scene?.nodes.some(node => asRecord(node.settings).beikeCoverStage === 'review')) return project;
  const { replacements, incoming } = findDownloadSources(project);
  if (replacements.size) changed = true;
  const connections = scene?.connections.flatMap(edge => {
    const image = replacements.get(edge.to)?.get(edge.from);
    if (!image) return [edge];
    return incoming.get(edge.to)?.includes(image) ? [] : [{ ...edge, from: image }];
  });
  const edges = project.edges?.flatMap(edge => {
    const image = replacements.get(edge.targetNodeId)?.get(edge.sourceNodeId);
    if (!image) return [edge];
    return project.edges?.some(other => other.targetNodeId === edge.targetNodeId && other.sourceNodeId === image)
      ? [] : [{ ...edge, sourceNodeId: image, sourceHandle: 'output-image' }];
  });
  const nodes = project.nodes.map((node): CanvasNode => {
    const writer = String(node.studioSubType) === 'cover-prompt-writer' || (node.studioRaw && isWriter(node.studioRaw));
    const mapping = replacements.get(node.id);
    if (!batch(node.id) && !writer && !mapping) return node;
    changed = true;
    const raw = node.studioRaw && migrateStudio(node.studioRaw);
    return { ...node, studioRaw: raw, ...(mapping && node.referenceNodeIds && {
      referenceNodeIds: [...new Set(node.referenceNodeIds.map(id => mapping.get(id) ?? id))],
    }), ...(batch(node.id) && { layerHidden: undefined }),
      ...(writer && { type: 'prompt', studioSubType: undefined, content: node.content || asText(raw?.content) }) };
  });
  return changed ? { ...project, nodes, edges, retiredCoverNodesMigrated: true,
    ...(scene && sceneNodes && connections && { studioScene: { ...scene, nodes: sceneNodes, connections } }) } : project;
}
