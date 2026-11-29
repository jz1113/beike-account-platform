import { useAppStore } from '@client/store';
import type { MediaAttachment } from '@client/store/appStoreTypes';
import { translate } from '@client/shared/i18n';
import { LocalizedServiceError } from '@client/shared/i18n/serviceError';
import {
  getActiveStagedCanvasBatch,
  toStagedBatchSnapshot,
} from '@client/shared/workspace/canvasBatchStaging';
import {
  canvasDraftNodeId, canvasReferenceLimit, getCanvasWorkflowStatus, nextCanvasReference, registerCanvasWorkspaceBridge,
  type CanvasNodeReference, type CanvasReferenceCandidate,
} from '@client/shared/workspace/canvasWorkspace';
import { getAspectRatioFromSize } from '@shared/domain/media/drawing';
import type { CanvasFrameReferences } from '@shared/contracts/assistant';
import { canvasFrameCandidateUrl, canvasVideoFrameNodes, connectionError, hasCanvasFramePorts, isCanvasNodeVisible, nodeBounds, withCanvasVideoFrameNodes } from "../model/canvasGraph";
import { buildQuickCanvasNode } from "./canvasQuickNode";
import { formatCanvasNodeReadableTitle } from '@client/features/canvas/application/canvasNodeTitle';
import type { CanvasEdge, CanvasNode, CanvasProject, CanvasVideoFrameNodes } from '@client/features/canvas/model/types';
import { saveCanvasProjects, useCanvasStore } from '@client/features/canvas/store/useCanvasStore';

function canvasState() {
  const state = useCanvasStore.getState();
  const project = state.projects.find(item => item.id === state.activeProjectId);
  const visible = project?.nodes.filter(isCanvasNodeVisible) ?? [];
  const visibleIds = new Set(visible.map(node => node.id));
  const selected = (state.selectedNodeIds?.length ? state.selectedNodeIds : state.activeNodeId ? [state.activeNodeId] : [])
    .filter(id => visibleIds.has(id));
  return { project, visible, selected };
}

function mediaOf(node: CanvasNode) {
  if (node.missingMedia) return undefined;
  if (node.videoUrl) return { type: 'video' as const, url: node.videoUrl, thumbnailUrl: node.imageUrl };
  if (node.imageUrl && node.type !== 'video' && node.generationKind !== 'video') {
    return { type: 'image' as const, url: node.imageUrl };
  }
}

function nodeText(node: CanvasNode) {
  if (node.content?.trim() && node.content !== node.imageUrl && node.content !== node.videoUrl && node.content !== node.audioUrl
    && !/^\s*(?:https?:\/\/|data:|blob:|local-asset:\/\/|\/storage\/)/i.test(node.content)) return node.content;
  return node.textPrompt;
}

function resolveCandidateKind(node: CanvasNode): CanvasReferenceCandidate['kind'] {
  return mediaOf(node)?.type || (nodeText(node)?.trim() ? 'text' : 'node');
}

function candidate(node: CanvasNode, kindIndex?: number): CanvasReferenceCandidate {
  const media = mediaOf(node);
  const kind = resolveCandidateKind(node);
  return {
    id: node.id,
    title: formatCanvasNodeReadableTitle(node.title, kind, kindIndex),
    kind,
    imageUrl: media?.type === 'image' ? media.url : media?.type === 'video' ? media.thumbnailUrl : undefined,
    videoUrl: media?.type === 'video' ? media.url : undefined,
  };
}

function buildIndexedCandidates(nodes: readonly CanvasNode[]): Map<string, CanvasReferenceCandidate> {
  const kindCounters: Record<CanvasReferenceCandidate['kind'], number> = {
    text: 0,
    image: 0,
    video: 0,
    node: 0,
  };
  const map = new Map<string, CanvasReferenceCandidate>();
  for (const node of nodes) {
    const kind = resolveCandidateKind(node);
    kindCounters[kind] += 1;
    map.set(node.id, candidate(node, kindCounters[kind]));
  }
  return map;
}

function nodeSummary(node: CanvasNode, indexed?: ReadonlyMap<string, CanvasReferenceCandidate>) {
  const resolved = indexed?.get(node.id) ?? candidate(node);
  return { id: node.id, title: resolved.title, type: node.type, status: node.status };
}

function draftGrid(nodes: CanvasNode[]) {
  const bounds = nodes.map(nodeBounds).filter(box => Object.values(box).every(Number.isFinite));
  const startX = bounds.length ? bounds.reduce((right, box) => Math.max(right, box.x + box.width), -Infinity) + 80 : 140;
  const startY = bounds.length ? bounds.reduce((top, box) => Math.min(top, box.y), Infinity) : 120;
  return (index: number) => ({ x: startX + index % 3 * 500, y: startY + Math.floor(index / 3) * 490 });
}

function buildDraftNode(kind: 'prompt' | 'image-generation' | 'video-generation', id: string, position: { x: number; y: number }) {
  return { ...buildQuickCanvasNode(kind, position, { id }), ...position };
}

function linkDraftReferences(nodes: CanvasNode[], edges: CanvasEdge[], target: CanvasNode, ids: readonly string[], allowed: ReadonlySet<string>) {
  const usedEdgeIds = new Set(edges.map(edge => edge.id));
  for (const id of new Set(ids)) {
    if (!allowed.has(id)) throw new Error('草稿引用的节点已不在当前画布，请重新引用后生成草稿');
    const error = connectionError(nodes, id, target.id, edges);
    if (error) throw new Error(`${nodes.find(node => node.id === id)?.title || '引用节点'}：${translate('zh-CN', error)}`);
    const baseEdgeId = `${target.id}-ref-${id}`;
    const edgeId = usedEdgeIds.has(baseEdgeId) ? `${baseEdgeId}-${crypto.randomUUID().slice(0, 8)}` : baseEdgeId;
    usedEdgeIds.add(edgeId);
    edges.push({ id: edgeId, sourceNodeId: id, targetNodeId: target.id });
    target.referenceNodeIds = [...(target.referenceNodeIds || []), id];
  }
}

function frameReferenceOrder(nodes: ReadonlyMap<string, CanvasNode>, allowed: ReadonlySet<string>, frames: CanvasFrameReferences, context: readonly string[], existingFrames?: CanvasVideoFrameNodes) {
  const { firstNodeId, lastNodeId } = frames;
  const valid = (id: string) => Boolean(canvasFrameCandidateUrl(nodes.get(id), existingFrames)) &&
    (allowed.has(id) || id === existingFrames?.first || id === existingFrames?.last);
  if (firstNodeId === lastNodeId || !valid(firstNodeId) || !valid(lastNodeId)) {
    throw new Error('首帧或尾帧图片已失效，请在画布中重新引用');
  }
  return [firstNodeId, lastNodeId, ...context.filter(id => {
    const source = nodes.get(id);
    return !source || !mediaOf(source);
  })];
}

function focusCanvasNode(projectId: string, nodeId: string) {
  if (useCanvasStore.getState().activeProjectId === projectId) {
    window.dispatchEvent(new CustomEvent('canvas:focus-node', { detail: { projectId, nodeId } }));
  }
}

function rollbackStagedNodes(project: CanvasProject, staged: CanvasNode[]) {
  const state = useCanvasStore.getState();
  const latest = state.projects.find(item => item.id === project.id);
  if (!latest) return;
  const ids = new Set(staged.filter(node => latest.nodes.some(item => item.id === node.id && item.taskId === node.taskId)).map(node => node.id));
  if (!ids.size) return;
  const original = new Map(project.nodes.map(node => [node.id, node]));
  const nodes = latest.nodes.flatMap(node => ids.has(node.id) ? (original.has(node.id) ? [original.get(node.id)!] : []) : [node]);
  const edges = [...(latest.edges ?? []).filter(edge => !ids.has(edge.targetNodeId)), ...(project.edges ?? []).filter(edge => ids.has(edge.targetNodeId))];
  state.replaceGraph(project.id, nodes, edges);
}

registerCanvasWorkspaceBridge({
  getProjectId: () => useCanvasStore.getState().activeProjectId ?? undefined,
  subscribe: listener => useCanvasStore.subscribe((state, previous) => {
    if (state.activeProjectId !== previous.activeProjectId || state.selectedNodeIds !== previous.selectedNodeIds || state.activeNodeId !== previous.activeNodeId) {
      listener();
    } else if (state.projects !== previous.projects) {
      const before = previous.projects.find(project => project.id === state.activeProjectId);
      const after = state.projects.find(project => project.id === state.activeProjectId);
      if (before?.nodes !== after?.nodes || before?.title !== after?.title) listener();
    }
  }),
  getSelection: () => {
    const { project, visible, selected } = canvasState();
    const indexed = buildIndexedCandidates(visible);
    return {
      selectedNodeIds: selected,
      activeProject: project ? {
        id: project.id,
        title: project.title,
        nodes: visible.map(node => indexed.get(node.id) ?? candidate(node)),
      } : undefined,
    };
  },
  getTurn: references => {
    const { project, visible, selected } = canvasState();
    if (!project) {
      return { snapshot: { workspaceType: 'canvas', title: '未打开画布', nodeCount: 0 }, attachments: [] };
    }
    const indexed = buildIndexedCandidates(visible);
    const refs = (references ?? selected.slice(0, canvasReferenceLimit).reduce<CanvasNodeReference[]>((list, id) =>
      [...list, nextCanvasReference(id, list)], [])).slice(0, canvasReferenceLimit);
    const byId = new Map(visible.map(node => [node.id, node]));
    const included = new Set(refs.map(ref => ref.id));
    const nodes = visible.filter(node => !included.has(node.id)).slice(-8).map(node => nodeSummary(node, indexed));
    const attachments: MediaAttachment[] = [];
    const referencedNodes = refs.flatMap(ref => {
      const node = byId.get(ref.id);
      if (!node) return [];
      const summary = nodeSummary(node, indexed);
      const media = mediaOf(node);
      if (media) attachments.push({ ...media, id: `canvas-node-${node.id}`, name: summary.title, mentionName: ref.mentionName });
      return [{ ...summary, mentionName: ref.mentionName, text: nodeText(node)?.trim().slice(0, 3000) || undefined,
        ...(media ? { mediaType: media.type } : {}),
      }];
    });
    const contextIds = new Set([...nodes.map(node => node.id), ...referencedNodes.map(node => node.id)]);
    const nodeTypes = visible.reduce<Record<string, number>>((counts, node) => {
      counts[node.type] = (counts[node.type] || 0) + 1;
      return counts;
    }, {});
    const baseWorkflow = getCanvasWorkflowStatus(project.id);
    const stagedBatch =
      baseWorkflow?.kind === 'poster'
        ? toStagedBatchSnapshot(getActiveStagedCanvasBatch(useAppStore.getState().currentAssistantSessionId, project.id))
        : undefined;
    const workflow = baseWorkflow
      ? { ...baseWorkflow, ...(stagedBatch ? { stagedBatch } : {}) }
      : undefined;
    return {
      snapshot: {
        workspaceType: 'canvas',
        projectId: project.id,
        title: project.title.slice(0, 160),
        summary: `画布中有 ${visible.length} 个可见节点。`,
        nodeCount: Math.min(visible.length, 10000),
        nodeTypes,
        references: referencedNodes,
        nodes,
        connections: (project.edges || []).filter(edge => contextIds.has(edge.sourceNodeId) && contextIds.has(edge.targetNodeId))
          .slice(0, 24).map(edge => ({ from: edge.sourceNodeId, to: edge.targetNodeId })),
        ...(workflow ? { workflow } : {}),
      },
      attachments,
    };
  },
  readVideoFrames: (projectId, nodeId) => {
    const { project } = canvasState();
    if (project?.id !== projectId) return;
    const byId = new Map(project.nodes.map(item => [item.id, item]));
    const node = byId.get(nodeId);
    if (!node) return;
    if (!isCanvasNodeVisible(node) || !hasCanvasFramePorts(node)) return { editable: false };
    const frames = canvasVideoFrameNodes(node, byId);
    const image = (id?: string): MediaAttachment | undefined => {
      const source = id ? byId.get(id) : undefined;
      const url = canvasFrameCandidateUrl(source, frames);
      return source && url ? { type: 'image', url, name: candidate(source).title } : undefined;
    };
    const firstMedia = image(frames?.first);
    const lastMedia = image(frames?.last);
    return {
      firstNodeId: firstMedia ? frames?.first : undefined, lastNodeId: lastMedia ? frames?.last : undefined,
      firstMedia, lastMedia, editable: !node.layerLocked && node.status !== 'generating',
    };
  },
  setVideoFrames: (projectId, nodeId, frames) => {
    const { project, visible } = canvasState();
    if (project?.id !== projectId) return;
    const node = visible.find(item => item.id === nodeId);
    if (!node) return;
    if (!hasCanvasFramePorts(node) || node.layerLocked || node.status === 'generating') throw new Error('请在可编辑的首尾帧视频节点中修改连线');
    const byId = new Map(project.nodes.map(item => [item.id, item]));
    const before = canvasVideoFrameNodes(node, byId) ?? {};
    const ids = [frames.firstNodeId, frames.lastNodeId].filter((id): id is string => Boolean(id));
    if (new Set(ids).size !== ids.length) throw new Error('首帧和尾帧需要不同的图片');
    for (const id of ids) {
      if (!canvasFrameCandidateUrl(byId.get(id), before)) throw new Error('画布上的帧图片已失效，请重新引用');
      const issue = node.referenceNodeIds?.includes(id) ? '' : connectionError(project.nodes, id, node.id, project.edges);
      if (issue) throw new LocalizedServiceError({ key: issue });
    }
    useCanvasStore.getState().updateNode(projectId, nodeId, withCanvasVideoFrameNodes(node, before, { first: frames.firstNodeId, last: frames.lastNodeId }));
  },
  applyDrafts: async (action, allowedReferences) => {
    const state = useCanvasStore.getState();
    const { project, visible } = canvasState();
    if (!project || state.activeProjectId !== action.projectId) throw new Error('请返回生成这份草稿的画布');
    const existing = new Set(project.nodes.map(node => node.id));
    const visibleIds = new Set(visible.map(node => node.id));
    const allowed = new Set(allowedReferences.filter(id => visibleIds.has(id)));
    const position = draftGrid(visible);
    const edges: CanvasEdge[] = [...(project.edges || [])];
    const drafts = action.nodes.flatMap((entry, index) => {
      const id = canvasDraftNodeId(action.operationId, index);
      if (existing.has(id)) return [];
      const kind = entry.kind === 'text' ? 'prompt' : entry.kind === 'image' ? 'image-generation' : 'video-generation';
      const node = { ...buildDraftNode(kind, id, position(index)), title: entry.title, defaultTitleKind: null, content: entry.text };
      if (entry.frameReferences && node.drawing) node.drawing = { ...node.drawing, ...entry.videoSettings, refMode: 'first_last_frame' };
      return [{ entry, node }];
    });
    if (drafts.length) {
      const nodes = [...project.nodes, ...drafts.map(({ node }) => node)];
      const byId = new Map(visible.map(node => [node.id, node]));
      for (const { entry, node } of drafts) {
        const context = entry.referenceIds ?? [];
        const refs = entry.frameReferences ? frameReferenceOrder(byId, allowed, entry.frameReferences, context) : context;
        linkDraftReferences(nodes, edges, node, refs, allowed);
        if (entry.frameReferences) node.videoFrameNodes = { first: entry.frameReferences.firstNodeId, last: entry.frameReferences.lastNodeId };
      }
      state.replaceGraph(project.id, nodes, edges);
    }
    await saveCanvasProjects();
    if (drafts.length) focusCanvasNode(project.id, drafts[0].node.id);
  },
  submitGeneration: async (projectId, placements, publish) => {
    const state = useCanvasStore.getState();
    const { project, visible } = canvasState();
    if (!project || project.id !== projectId) throw new Error('请返回生成这份清单的画布');
    const allowed = new Set(visible.map(node => node.id));
    const position = draftGrid(visible);
    const originalNodes = new Map(project.nodes.map(node => [node.id, node]));
    const staged = placements.map(({ nodeId, task, looseMediaUrls, previousTaskId }, index): CanvasNode => {
      const prior = originalNodes.get(nodeId);
      if (previousTaskId && (prior?.taskId !== previousTaskId || prior.status !== 'error')) throw new Error(`「${task.title}」的原任务节点已变化`);
      if (prior && (prior.type !== 'drawing' || !allowed.has(nodeId) || prior.layerLocked || prior.status === 'generating' ||
        (prior.taskId && prior.taskId !== previousTaskId) || prior.imageUrl || prior.videoUrl)) {
        throw new Error(`「${task.title}」已有生成记录或暂时不可编辑`);
      }
      const video = task.mediaType === 'video';
      const base = buildDraftNode(video ? 'video-generation' : 'image-generation', nodeId, position(index));
      return {
        ...base, ...prior, generationKind: video ? 'video' : 'image',
        title: task.title, defaultTitleKind: null, content: task.prompt, referenceNodeIds: [], videoFrameNodes: undefined,
        taskId: task.id, generationIntent: task, generationSize: task.size, status: 'generating', progress: 0, errorMessage: undefined,
        drawing: {
          ...base.drawing!, model: task.modelRouteKey || task.model, quality: task.quality,
          aspect: video ? task.size : task.size === 'auto' ? 'smart' : getAspectRatioFromSize(task.size), references: looseMediaUrls,
          generationQuality: task.imageQuality as NonNullable<CanvasNode['drawing']>['generationQuality'],
          duration: task.videoDuration, refMode: task.videoRefMode, audio: task.generateAudio, contextIrEnabled: task.videoContextIrEnabled,
        },
      };
    });
    const byId = new Map(staged.map(node => [node.id, node]));
    const existingIds = new Set(project.nodes.map(node => node.id));
    const nodes = [...project.nodes.map(node => byId.get(node.id) ?? node), ...staged.filter(node => !existingIds.has(node.id))];
    const edges = (project.edges ?? []).filter(edge => !byId.has(edge.targetNodeId));
    for (const [index, placement] of placements.entries()) {
      const { referenceIds, frameReferences } = placement;
      const prior = originalNodes.get(placement.nodeId);
      const existingFrames = frameReferences && prior ? canvasVideoFrameNodes(prior, originalNodes) : undefined;
      const refs = frameReferences ? frameReferenceOrder(originalNodes, allowed, frameReferences, referenceIds, existingFrames) : referenceIds;
      const allowedReferences = frameReferences ? new Set([...allowed, frameReferences.firstNodeId, frameReferences.lastNodeId]) : allowed;
      linkDraftReferences(nodes, edges, staged[index], refs, allowedReferences);
      if (frameReferences) staged[index].videoFrameNodes = { first: frameReferences.firstNodeId, last: frameReferences.lastNodeId };
    }
    state.replaceGraph(projectId, nodes, edges);
    try {
      await saveCanvasProjects();
      const latest = useCanvasStore.getState().projects.find(item => item.id === projectId);
      if (staged.some(node => !latest?.nodes.some(item => item.id === node.id && item.taskId === node.taskId && item.status === 'generating'
        && item.videoFrameNodes?.first === node.videoFrameNodes?.first && item.videoFrameNodes?.last === node.videoFrameNodes?.last))) {
        throw new Error('画布节点已修改，请核对后重新提交');
      }
      publish();
    } catch (error) {
      rollbackStagedNodes(project, staged);
      await saveCanvasProjects().catch(() => {});
      throw error;
    }
    focusCanvasNode(projectId, staged[0].id);
  },
});
