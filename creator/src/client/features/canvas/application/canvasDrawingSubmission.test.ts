import { beforeEach, expect, it, vi } from 'vitest';
import { buildQuickCanvasNode } from './canvasQuickNode';
import { submitCanvasDrawingNode } from './canvasDrawingSubmission';
import { linkCanvasPromptPreset } from './canvasPromptPresetReference';
import { useCanvasStore } from '../store/useCanvasStore';
import type { CanvasNode } from '../model/types';

const { save, enqueue } = vi.hoisted(() => ({ save: vi.fn(), enqueue: vi.fn() }));
vi.mock('../store/useCanvasStore', async importOriginal => ({
  ...await importOriginal<typeof import('../store/useCanvasStore')>(), saveCanvasProjects: save,
}));
vi.mock('../store/canvasProjectDefaults', async importOriginal => ({
  ...await importOriginal<typeof import('../store/canvasProjectDefaults')>(),
  canvasProjectStorage: { getItem: () => null, setItem: () => {}, removeItem: () => {} },
}));
vi.mock('@client/store', () => ({ useAppStore: { getState: () => ({ addBatchGenerationTasks: enqueue }) } }));

const model = 'gpt-image-2';
function imageDrawing(): CanvasNode {
  const node = buildQuickCanvasNode('image-generation', { x: 0, y: 0 });
  return { ...node, content: '保留暖色光线。', drawing: { ...node.drawing!, model } };
}

const projectId = 'project';
function setNodes(...nodes: CanvasNode[]) {
  useCanvasStore.setState({ projects: [{ id: projectId, title: '测试', createdAt: 1, updatedAt: 1, nodes }] });
}
const project = () => useCanvasStore.getState().projects[0];
function submit(node: CanvasNode) {
  const updateNode = useCanvasStore.getState().updateNode;
  return submitCanvasDrawingNode({
    node, nodes: project().nodes, projectId, lock: { current: false }, busy: false, isCoverDrawing: false,
    studioCommands: null, recovering: false, setError: vi.fn(), optimizationRequest: { current: null },
    setOptimizing: vi.fn(), updateNode, promptContext: () => { throw new Error('unexpected optimizer'); },
    linkedNodes: [], models: [{ id: model, name: model }], selectedModel: model, isVideo: false,
    videoSubmitIssue: undefined, config: node.drawing!, refs: [], submitVideoMode: 'text', frameNodes: undefined,
    firstFrame: undefined, lastFrame: undefined, audioRefs: [], videoAspect: '16:9', duration: 5, motion: false,
    setSubmitting: vi.fn(), optimizerNodes: [], videoModel: '', setReviewing: vi.fn(), requestReview: vi.fn(),
  });
}

beforeEach(() => { save.mockReset(); enqueue.mockReset(); });

it.each([false, true])('rolls back failed durable submissions and keeps the node immediately retryable (previous result %s)', async hadResult => {
  const node = imageDrawing();
  node.drawing!.count = 2;
  if (hadResult) Object.assign(node, { imageUrl: '/old.webp', status: 'success', taskId: 'old', progress: 100, resultWidth: 123 });
  setNodes(node);
  save.mockImplementationOnce(async () => {
    expect(project().nodes.length).toBeGreaterThan(1);
    expect(project().nodes[0].generationIntent?.id).toBe(project().nodes[0].taskId);
    useCanvasStore.getState().updateNode(projectId, node.id, { x: 140 });
    throw new Error('项目保存失败');
  });
  await submit(node);
  expect(save).toHaveBeenCalledOnce();
  expect(enqueue).not.toHaveBeenCalled();
  expect(project().nodes).toEqual([{ ...node, x: 140 }]);
  await submit(project().nodes[0]);
  expect(enqueue).toHaveBeenCalledOnce();
});

it('keeps an intervening generation attempt when a stale save rejects', async () => {
  const node = imageDrawing();
  setNodes(node);
  save.mockImplementationOnce(async () => {
    useCanvasStore.getState().updateNode(projectId, node.id, { taskId: 'other-attempt', progress: 43 });
    throw new Error('项目保存失败');
  });
  await submit(node);
  expect(enqueue).not.toHaveBeenCalled();
  expect(project().nodes[0]).toMatchObject({ taskId: 'other-attempt', status: 'generating', progress: 43 });
});

it('honors explicit portrait off/on for a legacy portrait-titled node in the submitted prompt', async () => {
  for (const active of [undefined, false, true]) {
    const node = imageDrawing();
    node.title = '人像质感调节';
    if (active !== undefined) node.drawing!.portraitTexture = { isActive: active };
    setNodes(node);
    await submit(node);
    const prompt = enqueue.mock.lastCall?.[0][0].prompt;
    expect(prompt).toContain(node.content);
    expect(prompt.includes('人像质感调节')).toBe(active !== false);
  }
});

it('rejects multi-hop and in-batch cycles while preserving pre-linked handles and ordinary references', () => {
  const [a, b, c] = ['a', 'b', 'c'].map(id => ({ ...imageDrawing(), id }));
  setNodes(a, b, { ...c, referenceNodeIds: [b.id] });
  const edge = (sourceNodeId: string, targetNodeId: string) => ({ sourceNodeId, targetNodeId });
  const store = useCanvasStore.getState();
  store.addEdges(projectId, [edge('a', 'b'), edge('b', 'a'), { ...edge('b', 'c'), sourceHandle: 'output-image' }]);
  store.addEdge(projectId, edge('c', 'a'));
  expect(project().nodes[0].referenceNodeIds ?? []).toEqual([]);
  expect(project().nodes[1].referenceNodeIds).toEqual(['a']);
  expect(project().edges).toHaveLength(2);
  expect(project().edges?.[1]).toMatchObject({ sourceNodeId: 'b', targetNodeId: 'c', sourceHandle: 'output-image' });
});

it('prevents orphan preset nodes for batch covers and linked cover writers, and allows normal image drawings', () => {
  const node = imageDrawing();
  const writer = buildQuickCanvasNode('cover-prompt-writer', { x: 10, y: 20 });
  const preset = { id: 'style', name: '冷光', prompt: '保持冷光。' };
  for (const cover of [
    { ...node, studioRaw: { id: node.id, type: 'gen-image', settings: { beikeCoverExportRatio: '3:4' } } },
    { ...node, referenceNodeIds: [writer.id] },
    { ...node, studioRaw: { id: node.id, type: 'gen-image', settings: { beikeRequiredInputs: [writer.id] } } },
  ]) {
    setNodes(writer, cover);
    expect(linkCanvasPromptPreset(projectId, node.id, preset)).toBe(false);
    expect(project().nodes).toHaveLength(2);
  }
  setNodes(node);
  expect(linkCanvasPromptPreset(projectId, node.id, preset)).toBe(true);
  expect(project().nodes[0].referenceNodeIds).toEqual([project().nodes[1].id]);
});
