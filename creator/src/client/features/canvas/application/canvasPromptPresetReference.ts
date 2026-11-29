import { buildQuickCanvasNode } from './canvasQuickNode';
import { isCanvasNodeVisible, nodeBounds, syncEdgesWithNodeReferences } from '../model/canvasGraph';
import { acceptsCanvasPromptPreset, type CanvasPromptTemplate } from '../model/canvasPromptPresets';
import { useCanvasStore } from '../store/useCanvasStore';

export function linkCanvasPromptPreset(projectId: string, targetId: string, preset: CanvasPromptTemplate): boolean {
  const state = useCanvasStore.getState();
  const project = state.projects.find(item => item.id === projectId);
  const target = project?.nodes.find(node => node.id === targetId);
  if (!project || !target || !acceptsCanvasPromptPreset(target, project.nodes) || target.layerLocked || target.status === 'generating') return false;

  const title = preset.name;
  const content = preset.prompt;
  const linked = new Set(target.referenceNodeIds);
  if (project.nodes.some(node => linked.has(node.id) && node.type === 'prompt' &&
    node.title === title && node.content === content)) return true;

  const draft = buildQuickCanvasNode('prompt', { x: 0, y: 0 });
  const gap = 48;
  const bounds = nodeBounds(target);
  const x = Math.floor(bounds.x - draft.width - gap);
  let y = Math.round(bounds.y);
  const obstacles = project.nodes.filter(isCanvasNodeVisible).map(nodeBounds)
    .filter(rect => x < rect.x + rect.width + gap && x + draft.width + gap > rect.x)
    .sort((left, right) => left.y - right.y);
  for (const rect of obstacles) {
    if (y < rect.y + rect.height + gap && y + draft.height + gap > rect.y) y = Math.ceil(rect.y + rect.height + gap);
  }

  const source = { ...draft, title, content, x, y, defaultTitleKind: null };
  const nodes = project.nodes.map(node => node.id === targetId
    ? { ...node, referenceNodeIds: [...linked, source.id] }
    : node);
  const edges = project.edges ?? syncEdgesWithNodeReferences(project.nodes);
  state.replaceGraph(projectId, [...nodes, source], [...edges, {
    id: `edge-${source.id}-${targetId}`,
    sourceNodeId: source.id,
    targetNodeId: targetId,
    sourceHandle: 'output-text',
    targetHandle: 'input-prompt',
    createdAt: source.createdAt,
  }]);
  return true;
}
