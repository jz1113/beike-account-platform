import { beforeEach, expect, it, vi } from 'vitest';
import {
  applyCanvasWorkspaceDrafts, canvasDraftNodeId,
  getCanvasWorkspaceTurn, readCanvasVideoFrames, setCanvasVideoFrames, submitCanvasWorkspaceGeneration,
  type CanvasGenerationPlacement,
} from '@client/shared/workspace/canvasWorkspace';
import { syncEdgesWithNodeReferences } from "../model/canvasGraph";
import type { CanvasNode, CanvasProject } from '../model/types';
import { saveCanvasProjects, useCanvasStore } from './useCanvasStore';
import "../application/canvasAssistantWorkspace";

vi.mock('./useCanvasStore', async importOriginal => {
  const { useCanvasStore } = await importOriginal<typeof import('./useCanvasStore')>();
  const initial = useCanvasStore.getInitialState();
  return { saveCanvasProjects: vi.fn(async () => {}), useCanvasStore: {
    getInitialState: () => initial, getState: vi.fn(),
  } };
});

const image: CanvasNode = { id: 'first', title: '场景', type: 'image', imageUrl: '/storage/first.png', x: 0, y: 0, width: 200, height: 200, createdAt: 1 };
const last: CanvasNode = { ...image, id: 'last', title: '特写', imageUrl: '/storage/last.png', foldedInGroupId: 'storyboard' };
const video: CanvasNode = {
  ...image, id: 'video', type: 'drawing', generationKind: 'video', imageUrl: undefined,
  drawing: { model: 'doubao-seedance-2.0-mini', aspect: '16:9', quality: '480P', count: 1, references: [], refMode: 'first_last_frame' },
  referenceNodeIds: ['first', 'last'], videoFrameNodes: { first: 'first', last: 'last' },
};
let project: CanvasProject;
const replaceGraph = vi.fn();
const updateNode = vi.fn();

beforeEach(() => {
  vi.clearAllMocks();
  const nodes = [image, last, { ...last, id: 'unlinked', imageUrl: '/storage/unlinked.png' }, video];
  project = { id: 'project', title: '分镜', nodes, edges: syncEdgesWithNodeReferences(nodes), updatedAt: 1, createdAt: 1 };
  replaceGraph.mockImplementation((_id: string, nodes: CanvasNode[], edges?: CanvasProject['edges']) => {
    project.nodes = nodes;
    if (edges) project.edges = edges;
  });
  vi.mocked(useCanvasStore.getState).mockImplementation(() => ({
    ...useCanvasStore.getInitialState(),
    projects: [project], activeProjectId: project.id, activeNodeId: null, selectedNodeIds: [], replaceGraph, updateNode,
  }));
  vi.stubGlobal('window', new EventTarget());
  return () => vi.unstubAllGlobals();
});

it('keeps an already linked folded frame available without exposing folded images in new @ references', () => {
  expect(readCanvasVideoFrames(project.id, video.id)).toMatchObject({
    firstNodeId: image.id, lastNodeId: last.id, lastMedia: { url: last.imageUrl, name: '特写' }, editable: true,
  });
  expect(getCanvasWorkspaceTurn([{ id: last.id, mentionName: '节点1' }]).attachments).toEqual([]);
  setCanvasVideoFrames(project.id, video.id, { firstNodeId: last.id, lastNodeId: image.id });
  expect(updateNode).toHaveBeenCalledWith(project.id, video.id, {
    referenceNodeIds: [last.id, image.id], videoFrameNodes: { first: last.id, last: image.id },
  });
  expect(() => setCanvasVideoFrames(project.id, video.id, { firstNodeId: 'unlinked', lastNodeId: image.id })).toThrow('帧图片已失效');
});

it('stages both frame links in confirmed order while the referenced image is folded', async () => {
  const publish = vi.fn();
  const placement: CanvasGenerationPlacement = {
    nodeId: video.id, looseMediaUrls: [], referenceIds: [],
    frameReferences: { firstNodeId: last.id, lastNodeId: image.id },
    task: {
      id: 'task', title: '转场', prompt: '从首帧过渡到尾帧', model: video.drawing!.model,
      mediaType: 'video', size: '16:9', quality: '480P', videoRefMode: 'first_last_frame',
      status: 'IN_PROGRESS', progress: '0%', createdAt: 1, useReferenceImage: true,
      firstFrameImage: last.imageUrl, lastFrameImage: image.imageUrl,
    },
  };
  await expect(submitCanvasWorkspaceGeneration(project.id, [{ ...placement, frameReferences: {
    firstNodeId: 'unlinked', lastNodeId: image.id,
  } }], publish)).rejects.toThrow('首帧或尾帧图片已失效');
  expect(publish).not.toHaveBeenCalled();

  await submitCanvasWorkspaceGeneration(project.id, [placement], publish);
  expect(project.nodes.find(node => node.id === video.id)).toMatchObject({
    status: 'generating', referenceNodeIds: [last.id, image.id],
    videoFrameNodes: { first: last.id, last: image.id }, generationIntent: placement.task,
  });
  expect(saveCanvasProjects).toHaveBeenCalledOnce();
  expect(publish).toHaveBeenCalledOnce();
});

it('generates collision-free edge IDs even when prior middle edges were deleted', async () => {
  const secondImage: CanvasNode = { ...image, id: 'second', title: '道具', imageUrl: '/storage/second.png', x: 240 };
  const draftId = canvasDraftNodeId('op-edge-collision', 0);
  project.nodes = [image, secondImage];
  // 模拟此前已删除 0 号边、残留 `${draftId}-ref-1` 或 `${draftId}-ref-first` 的非连续边列表
  project.edges = [
    { id: `${draftId}-ref-1`, sourceNodeId: secondImage.id, targetNodeId: 'other-node' },
    { id: `${draftId}-ref-first`, sourceNodeId: image.id, targetNodeId: 'other-node' },
  ];

  await applyCanvasWorkspaceDrafts(
    {
      action: 'apply_canvas_drafts',
      operationId: 'op-edge-collision',
      projectId: project.id,
      nodes: [{ kind: 'image', title: '合成图', text: '结合场景与道具', referenceIds: [image.id, secondImage.id] }],
    },
    [image.id, secondImage.id],
  );

  const edgeIds = (project.edges ?? []).map(edge => edge.id);
  expect(new Set(edgeIds).size).toBe(edgeIds.length);
  expect((project.edges ?? []).filter(edge => edge.targetNodeId === draftId)).toHaveLength(2);
});
