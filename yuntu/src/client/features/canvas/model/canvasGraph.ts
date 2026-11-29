import { buildPortraitTexturePrompt } from './canvasPortraitTexture';
import type { TranslationKey } from '@client/shared/i18n';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { drawingGeometry } from "./canvasNodeGeometry";
import { asRecord, stripStudioPrefix } from './studioNodeValues';
import type { CanvasNode, CanvasEdge, CanvasPortType, CanvasProject, CanvasVideoFrameNodes, NodeRunHistory } from '@client/features/canvas/model/types';

const isProviderTool = (node: CanvasNode) => node.studioSubType === 'rh-app' || node.studioSubType === 'rh-comfy';
const isImageTool = (node: CanvasNode) => isProviderTool(node) || node.studioSubType === 'director-3d' || node.studioSubType === 'global-perspective' || node.studioSubType === 'jimeng-super-resolution' || node.studioSubType === 'video-input' || node.studioSubType === 'image-tile';
export const isTextSource = (node: CanvasNode) => node.type === 'prompt' || (node.type === 'note' && !isImageTool(node) && node.studioSubType !== 'shot-breakdown' && node.studioSubType !== 'gen-3d');
export const canReference = (node: CanvasNode) => Boolean(node.generationKind !== 'video' && node.imageUrl && !node.missingMedia && (node.type === 'image' || node.type === 'drawing' || isImageTool(node)));
export const canReferenceVideo = (node: CanvasNode) => Boolean(node.videoUrl && !node.missingMedia && (node.type === 'video' || node.generationKind === 'video' || isProviderTool(node)));
export const canReferenceAudio = (node: CanvasNode) => Boolean(node.audioUrl && (node.type === 'audio' || isProviderTool(node) || Boolean(node.drawing?.audio)));
export const canConnect = (node: CanvasNode) =>
  node.type === 'file' || node.type === 'image' || node.type === 'video' || node.type === 'audio' ||
  node.type === 'note' || isTextSource(node) || node.type === 'drawing' || node.type === 'compare' || node.type === 'preview' ||
  canReference(node) || canReferenceVideo(node) || canReferenceAudio(node);
export const referenceReady = (node: CanvasNode) => isTextSource(node)
  ? Boolean(node.content?.trim())
  : canReference(node) || canReferenceVideo(node) || canReferenceAudio(node) || Boolean(canvasFrameImageUrl(node)) || node.type === 'compare';

export interface CanvasPortDefinition {
  id: string;
  label: TranslationKey;
  type: CanvasPortType;
  position: 'left' | 'right' | 'top' | 'bottom';
  offsetY?: number;
}

export const canvasFramePorts = { first: 'input-first-frame', last: 'input-last-frame' } as const;

export function canvasFrameRole(handle?: string): keyof CanvasVideoFrameNodes | undefined {
  return handle === canvasFramePorts.first ? 'first' : handle === canvasFramePorts.last ? 'last' : undefined;
}

export function hasCanvasFramePorts(node: CanvasNode) {
  return node.type === 'drawing' && node.generationKind === 'video' && !node.studioSubType && node.drawing?.refMode === 'first_last_frame';
}

export function isCanvasFrameSource(node: CanvasNode) {
  if (node.videoUrl) return false;
  if (canReference(node) || node.imageUrl && (node.type === 'file' || node.type === 'preview' || node.type === 'compare')) return true;
  return node.type === 'image' || node.type === 'drawing' && node.generationKind !== 'video';
}

export function canvasFrameImageUrl(node?: CanvasNode) {
  return node && !node.missingMedia && node.type !== 'video' && node.generationKind !== 'video' && isCanvasFrameSource(node)
    ? node.imageUrl : undefined;
}

export function canvasFrameCandidateUrl(
  node: CanvasNode | undefined, linkedFrames?: CanvasVideoFrameNodes, stackLeaders?: ReadonlyMap<string, CanvasNode>,
) {
  if (!node || node.layerHidden) return;
  const linked = node.id === linkedFrames?.first || node.id === linkedFrames?.last;
  if (!node.foldedInGroupId || linked || stackLeaders?.has(node.foldedInGroupId)) return canvasFrameImageUrl(node);
}

export function canvasVideoFrameNodes(node: CanvasNode, byId: ReadonlyMap<string, CanvasNode>): CanvasVideoFrameNodes | undefined {
  const refs = node.referenceNodeIds ?? [];
  if (node.videoFrameNodes) {
    const { first, last } = node.videoFrameNodes;
    return { first: first && refs.includes(first) ? first : undefined, last: last && refs.includes(last) ? last : undefined };
  }
  if (!hasCanvasFramePorts(node)) return;
  const images = refs.filter(id => {
    const source = byId.get(id);
    return source && isCanvasFrameSource(source);
  });
  const loose = node.drawing?.references.length ?? 0;
  return { first: loose ? undefined : images[0], last: loose > 1 ? undefined : images[loose ? 0 : 1] };
}

export function canvasVideoFrameImages(
  node: CanvasNode,
  byId: ReadonlyMap<string, CanvasNode>,
  frames = canvasVideoFrameNodes(node, byId) ?? {},
) {
  const first = frames.first && canvasFrameImageUrl(byId.get(frames.first));
  const last = frames.last && canvasFrameImageUrl(byId.get(frames.last));
  const uploads = node.drawing?.references.filter(url => !isVideoMediaUrl(url) && url !== first && url !== last) ?? [];
  return {
    first: frames.first ? first : uploads[0],
    last: frames.last ? last : uploads[frames.first ? 0 : 1],
  };
}

export function withCanvasVideoFrameNodes(node: CanvasNode, before: CanvasVideoFrameNodes, frames: CanvasVideoFrameNodes): Pick<CanvasNode, 'videoFrameNodes' | 'referenceNodeIds'> {
  const roleIds = [frames.first, frames.last].filter((id): id is string => Boolean(id));
  const other = (node.referenceNodeIds ?? []).filter(id => id !== before.first && id !== before.last && !roleIds.includes(id));
  return { videoFrameNodes: frames, referenceNodeIds: [...roleIds, ...other] };
}

export function assignCanvasFrameSource(frames: CanvasVideoFrameNodes, role: keyof CanvasVideoFrameNodes, sourceId: string): CanvasVideoFrameNodes {
  const other = role === 'first' ? 'last' : 'first';
  return { ...frames, [role]: sourceId, ...(frames[other] === sourceId ? { [other]: frames[role] } : {}) };
}

export function editCanvasFrameConnection(
  project: Pick<CanvasProject, 'nodes' | 'edges'>,
  edge: { from: string; to: string; role: keyof CanvasVideoFrameNodes },
  sourceId?: string,
): Pick<CanvasProject, 'nodes' | 'edges'> | { error: TranslationKey } {
  const byId = new Map(project.nodes.map(node => [node.id, node]));
  const target = byId.get(edge.to);
  const frames = target && canvasVideoFrameNodes(target, byId);
  if (!target || !isCanvasNodeVisible(target) || !hasCanvasFramePorts(target) || !frames || frames[edge.role] !== edge.from) {
    return { error: 'canvasNodes.connectionValidation.missingEdge' };
  }
  if (target.layerLocked || sourceId && byId.get(edge.from)?.layerLocked) return { error: 'canvasNodes.connectionValidation.locked' };
  if (target.status === 'generating') return { error: 'canvasNodes.connectionValidation.generating' };
  const source = sourceId ? byId.get(sourceId) : undefined;
  if (sourceId) {
    if (sourceId === edge.from) return project;
    if (!source || !canvasFrameCandidateUrl(source, frames, canvasStackLeaders(project.nodes))) return { error: 'canvasNodes.ports.frameUnavailable' };
    const error = connectionError(project.nodes, sourceId, target.id, project.edges);
    if (error) return { error };
  }
  const patch = withCanvasVideoFrameNodes(target, frames, { ...frames, [edge.role]: sourceId });
  const edges = project.edges?.flatMap(item => {
    if (item.sourceNodeId !== edge.from || item.targetNodeId !== edge.to) return [item];
    if (!source) return [];
    return [{ ...item, sourceNodeId: source.id, sourceHandle: getNodeOutputPorts(source)[0]?.id || 'output', targetHandle: canvasFramePorts[edge.role] }];
  });
  return { nodes: project.nodes.map(node => node === target ? { ...node, ...patch } : node), edges };
}

export function getNodeOutputPorts(node: CanvasNode): CanvasPortDefinition[] {
  if (node.studioSubType === 'shot-breakdown') return [];
  if (node.studioSubType === 'gen-3d') return [{id:'output-model', label: 'canvasNodes.threeD.model', type:'any', position:'right'}];
  if (isProviderTool(node)) {
    const type = node.videoUrl ? 'video' : node.audioUrl ? 'audio' : node.imageUrl ? 'image' : 'any';
    return [{id:'output-provider', label: 'canvasNodes.ports.result', type, position:'right'}];
  }
  if (isTextSource(node)) {
    return [{ id: 'output-text', label: 'canvasNodes.ports.promptText', type: 'prompt', position: 'right' }];
  }
  if (node.type === 'audio') {
    return [{ id: 'output-audio', label: 'canvasNodes.ports.audioStream', type: 'audio', position: 'right' }];
  }
  if (node.type === 'video' || node.generationKind === 'video') {
    return [
      { id: 'output-video', label: 'canvasNodes.ports.videoStream', type: 'video', position: 'right' },
      { id: 'output-video-audio', label: 'canvasNodes.ports.originalAudio', type: 'audio', position: 'bottom' },
    ];
  }
  if (node.type === 'compare') {
    return [{ id: 'output-compare', label: 'canvasNodes.ports.compareResult', type: 'image', position: 'right' }];
  }
  if (node.type === 'preview') {
    return [{ id: 'output-preview', label: 'canvasNodes.ports.passThrough', type: 'any', position: 'right' }];
  }
  if (node.type === 'save') {
    return [];
  }
  // Default image source or image drawing
  return [{ id: 'output-image', label: 'canvasNodes.tools.imageOutput', type: 'image', position: 'right' }];
}

export function getNodeInputPorts(node: CanvasNode): CanvasPortDefinition[] {
  if (isProviderTool(node) || node.studioSubType === 'gen-3d' || node.studioSubType === 'director-3d') {
    return [{id:'input-context', label: 'canvasNodes.ports.connectMedia', type:'any', position:'left'}];
  }
  if (node.studioSubType === 'global-perspective' || node.studioSubType === 'jimeng-super-resolution') {
    return [{id:'input-ref-image', label: 'canvasNodes.ports.referenceImage', type:'image', position:'left'}];
  }
  if (node.studioSubType === 'motion-control') return [
    {id:'input-ref-image', label: 'canvasNodes.ports.characterImage', type:'image', position:'left', offsetY:75},
    {id:'input-video-ref', label: 'canvasNodes.ports.motionVideo', type:'video', position:'left', offsetY:135},
    {id:'input-prompt', label: 'canvasNodes.ports.extraDescription', type:'prompt', position:'left', offsetY:195},
  ];
  if (node.studioSubType === 'video-analyze') {
    return [{id:'input-video-ref', label: 'canvasNodes.ports.referenceVideo', type:'video', position:'left'}];
  }
  if (node.studioSubType === 'video-input' || node.studioSubType === 'shot-breakdown') {
    return [{ id: 'input-video-ref', label: 'canvasNodes.ports.referenceVideo', type: 'video', position: 'left' }];
  }
  if (node.studioSubType === 'image-tile') {
    return [{ id: 'input-ref-image', label: 'canvasNodes.ports.stitchImages', type: 'image', position: 'left' }];
  }
  if (node.studioSubType === 'table-editor-node') {
    return [{ id: 'input-context', label: 'canvasNodes.ports.mediaAndText', type: 'any', position: 'left' }];
  }

  if (node.type === 'compare') {
    return [
      { id: 'input-compare-before', label: 'canvasNodes.ports.beforeImage', type: 'image', position: 'left', offsetY: 60 },
      { id: 'input-compare-after', label: 'canvasNodes.ports.afterImage', type: 'image', position: 'left', offsetY: 120 },
    ];
  }
  if (node.type === 'save') {
    return [
      { id: 'input-save-media', label: 'canvasNodes.ports.exportMedia', type: 'any', position: 'left', offsetY: 80 },
    ];
  }
  if (node.type === 'preview') {
    return [
      { id: 'input-preview-media', label: 'canvasNodes.ports.previewStream', type: 'any', position: 'left', offsetY: 80 },
    ];
  }
  if (node.type === 'prompt' || node.type === 'note') {
    return [
      { id: 'input-context', label: 'canvasNodes.ports.context', type: 'any', position: 'left', offsetY: 60 },
    ];
  }
  if (node.type === 'audio') {
    return [
      { id: 'input-script', label: 'canvasNodes.ports.voiceInput', type: 'any', position: 'left', offsetY: 60 },
    ];
  }
  if (node.type === 'image' || node.type === 'video' || node.type === 'file') {
    return [
      { id: 'input-media', label: 'canvasNodes.ports.referenceInput', type: 'any', position: 'left' },
    ];
  }
  if (node.type !== 'drawing') return [];
  if (hasCanvasFramePorts(node)) return [
    { id: canvasFramePorts.first, label: 'canvasNodes.ports.startFrame', type: 'image', position: 'left' },
    { id: canvasFramePorts.last, label: 'canvasNodes.ports.endFrame', type: 'image', position: 'left' },
    { id: 'input-prompt', label: 'promptBar.prompt', type: 'prompt', position: 'left' },
  ];
  if (node.generationKind === 'video') {
    return [
      { id: 'input-prompt', label: 'promptBar.prompt', type: 'prompt', position: 'left', offsetY: 30 },
      { id: 'input-first-frame', label: 'canvasNodes.ports.firstFrame', type: 'image', position: 'left', offsetY: 70 },
      { id: 'input-video-ref', label: 'canvasNodes.ports.referenceVideo', type: 'video', position: 'left', offsetY: 110 },
      { id: 'input-audio', label: 'canvasNodes.ports.soundtrack', type: 'audio', position: 'left', offsetY: 150 },
    ];
  }
  return [
    { id: 'input-prompt', label: 'promptBar.prompt', type: 'prompt', position: 'left', offsetY: 40 },
    { id: 'input-ref-image', label: 'canvasNodes.ports.imageInput', type: 'image', position: 'left', offsetY: 90 },
  ];
}

export function syncEdgesWithNodeReferences(nodes: CanvasNode[], existingEdges?: CanvasEdge[]): CanvasEdge[] {
  const edgeMap = new Map<string, CanvasEdge>();
  (existingEdges || []).forEach(edge => {
    edgeMap.set(`${edge.sourceNodeId}->${edge.targetNodeId}`, edge);
  });

  const synced: CanvasEdge[] = [];
  const nodeMap = new Map(nodes.map(n => [n.id, n]));

  nodes.forEach(target => {
    const frames = canvasVideoFrameNodes(target, nodeMap);
    (target.referenceNodeIds || []).forEach(sourceId => {
      const source = nodeMap.get(sourceId);
      if (!source) return;
      const key = `${sourceId}->${target.id}`;
      const existing = edgeMap.get(key);
      const role = sourceId === frames?.first ? 'first' : sourceId === frames?.last ? 'last' : undefined;
      const targetHandle = role ? canvasFramePorts[role] : frames && canvasFrameRole(existing?.targetHandle) ? 'input-prompt' : existing?.targetHandle;
      if (existing) {
        synced.push(targetHandle === existing.targetHandle ? existing : { ...existing, targetHandle });
      } else {
        const outPorts = getNodeOutputPorts(source);
        const inPorts = getNodeInputPorts(target);
        synced.push({
          id: `edge-${sourceId}-${target.id}`,
          sourceNodeId: sourceId,
          sourceHandle: outPorts[0]?.id || 'output',
          targetNodeId: target.id,
          targetHandle: role ? canvasFramePorts[role] : hasCanvasFramePorts(target) ? 'input-prompt'
            : inPorts.find(p => p.type === outPorts[0]?.type)?.id || inPorts[0]?.id || 'input',
          createdAt: Date.now(),
        });
      }
    });
  });

  return synced;
}

export function appendNodeRun(
  node: CanvasNode,
  run: Omit<NodeRunHistory, 'id' | 'createdAt'> & { id?: string; createdAt?: number },
): Partial<CanvasNode> {
  const newRun: NodeRunHistory = {
    id: run.id || `run-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
    taskId: run.taskId,
    imageUrl: run.imageUrl,
    videoUrl: run.videoUrl,
    audioUrl: run.audioUrl,
    prompt: run.prompt,
    model: run.model,
    modelRouteKey: run.modelRouteKey,
    status: run.status,
    createdAt: run.createdAt || Date.now(),
  };

  const runs = [newRun, ...(node.runs || [])].slice(0, 20);
  return {
    runs,
    activeRunIndex: 0,
    imageUrl: newRun.imageUrl ?? node.imageUrl,
    videoUrl: newRun.videoUrl ?? node.videoUrl,
    audioUrl: newRun.audioUrl ?? node.audioUrl,
  };
}

export function rollbackNodeRun(node: CanvasNode, runIndex: number): Partial<CanvasNode> | null {
  if (!node.runs || !node.runs[runIndex]) return null;
  const targetRun = node.runs[runIndex];
  const selection = stripStudioPrefix((targetRun.modelRouteKey || targetRun.model || '').trim());
  const restoreModel = node.type === 'drawing' && Boolean(selection) && !selection.startsWith('beike:depth:');
  return {
    activeRunIndex: runIndex,
    imageUrl: targetRun.imageUrl,
    videoUrl: targetRun.videoUrl,
    audioUrl: targetRun.audioUrl,
    ...(restoreModel ? {
      model: selection,
      resultModelRunId: targetRun.id,
      ...(node.drawing ? { drawing: {
        ...node.drawing,
        model: selection,
        ...(node.generationKind === 'video' && asRecord(node.studioRaw?.settings).beikeCompilerSource
          ? { videoModelOverride: selection } : {}),
      } } : {}),
    } : {}),
  };
}

export function nodeBounds(node: CanvasNode) {
  if (node.type === 'drawing' && (!node.studioSubType || node.studioSubType === 'motion-control')) {
    const size = drawingGeometry(node);
    return { x: node.x + (node.width - size.width) / 2, y: node.y, ...size };
  }
  return { x: node.x, y: node.y, width: node.width, height: node.height };
}

export function isCanvasNodeVisible(node: CanvasNode) {
  return !node.layerHidden && !node.foldedInGroupId;
}

export function canvasStackLeaders(nodes: readonly CanvasNode[]) {
  const foldedGroups = new Set(nodes.flatMap(node => !node.layerHidden && node.foldedInGroupId ? [node.foldedInGroupId] : []));
  const leaders = new Map<string, CanvasNode>();
  for (const node of nodes) {
    if (node.groupId && node.isFoldLeader && isCanvasNodeVisible(node) && foldedGroups.has(node.groupId)) {
      leaders.set(node.groupId, node);
    }
  }
  return leaders;
}

export function canvasNavigationNodes(nodes: CanvasNode[]) {
  return nodes.filter(isCanvasNodeVisible).flatMap(node => {
    const bounds = nodeBounds(node);
    return Object.values(bounds).every(Number.isFinite) && bounds.width > 0 && bounds.height > 0
      ? [{ node, bounds }] : [];
  });
}

export function connectionError(nodes: CanvasNode[], sourceId: string, targetId: string, edges?: { sourceNodeId: string; targetNodeId: string }[]): TranslationKey | '' {
  const source = nodes.find(node => node.id === sourceId);
  const target = nodes.find(node => node.id === targetId);
  const validTargetTypes = ['drawing', 'compare', 'save', 'preview', 'prompt', 'note', 'audio', 'image', 'video', 'file'];
  if (!source || !target || !canConnect(source) || !validTargetTypes.includes(target.type)) {
    return 'canvasNodes.connectionValidation.invalidTarget';
  }
  if (canReferenceVideo(source) && target.type === 'drawing' && target.generationKind !== 'video' && target.studioSubType !== 'video-timeline') {
    return 'canvasNodes.connectionValidation.videoTarget';
  }
  if (source.layerLocked || target.layerLocked) return 'canvasNodes.connectionValidation.locked';
  if (sourceId === targetId) return 'canvasNodes.connectionValidation.self';
  if (target.referenceNodeIds?.includes(sourceId)) return 'canvasNodes.connectionValidation.duplicate';
  return canvasDownstreamIds(nodes, targetId, edges).has(sourceId) ? 'canvasNodes.connectionValidation.cycle' : '';
}

export function canvasDownstreamIds(nodes: CanvasNode[], id: string, edges?: Pick<CanvasEdge, 'sourceNodeId' | 'targetNodeId'>[]) {
  const children = new Map<string, Set<string>>();
  function connect(source: string, target: string) {
    const targets = children.get(source);
    if (targets) targets.add(target);
    else children.set(source, new Set([target]));
  }
  for (const node of nodes) for (const source of node.referenceNodeIds ?? []) connect(source, node.id);
  for (const edge of edges ?? []) connect(edge.sourceNodeId, edge.targetNodeId);
  const visited = new Set<string>();
  const pending = [id];
  while (pending.length) {
    const current = pending.pop()!;
    if (visited.has(current)) continue;
    visited.add(current);
    for (const child of children.get(current) ?? []) pending.push(child);
  }
  return visited;
}

export function linkedPrompt(node: CanvasNode, nodes: CanvasNode[]) {
  const upstreamTexts = (node.referenceNodeIds || [])
    .map((id) => nodes.find((item) => item.id === id))
    .filter((item): item is CanvasNode => !!item && isTextSource(item))
    .map((item) => item.content?.trim());
  const portraitPrompt = buildPortraitTexturePrompt(node.drawing?.portraitTexture, node.content);
  return [...upstreamTexts, portraitPrompt || node.content?.trim()].filter(Boolean).join('\n\n');
}

/** 高亮或取消画布上指定的上游引用节点。 */
