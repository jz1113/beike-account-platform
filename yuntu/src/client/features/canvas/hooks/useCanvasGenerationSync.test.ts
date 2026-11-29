import { beforeEach, expect, it, vi } from 'vitest';
import { enqueueCanvasImageTool, retryCanvasGeneration } from './useCanvasGenerationSync';
import type { CanvasNode } from '../model/types';

const fixture = vi.hoisted(() => ({
  addGenerationTask: vi.fn(),
  prepareRetry: vi.fn(),
  tasks: [] as { id: string }[],
  save: vi.fn(),
  addNode: vi.fn(),
  deleteNode: vi.fn(),
  nodes: [] as CanvasNode[],
}));

vi.mock('@client/store', () => ({ useAppStore: { getState: () => ({
  generationHistoryReady: true, generationTasks: fixture.tasks, sessions: [], quickModel: 'gpt-image-2', addGenerationTask: fixture.addGenerationTask,
}) } }));
vi.mock('../application/studioTaskState', () => ({ prepareStudioRetry: fixture.prepareRetry }));
vi.mock('../store/useCanvasStore', () => ({
  saveCanvasProjects: fixture.save,
  useCanvasStore: { getState: () => ({
    updateNode: (_project: string, id: string, patch: Partial<CanvasNode>) => {
      fixture.nodes = fixture.nodes.map(node => node.id === id ? { ...node, ...patch } : node);
    },
    projects: [{ id: 'project', title: '测试', nodes: fixture.nodes }], addNode: fixture.addNode, deleteNode: fixture.deleteNode,
  }) },
}));
vi.mock('@shared/domain/models/workflowModels', () => ({
  readWorkflowModelsFromStorage: () => ({}),
  getEnabledImageModelsFromSettings: () => [{ id: 'gpt-image-2' }],
}));

const drawing = {
  type: 'drawing' as const, referenceImageUrl: '/image.png', content: '调整光线',
  x: 0, y: 0, width: 300, height: 200,
  drawing: { model: 'gpt-image-2', aspect: '1:1', quality: 'high', count: 1, references: ['/image.png'] },
};

beforeEach(() => {
  vi.resetAllMocks();
  fixture.nodes.length = 0;
  fixture.tasks.length = 0;
  fixture.addNode.mockImplementation((_project, node) => fixture.nodes.push(node));
  fixture.deleteNode.mockImplementation((_project, id) => {
    const index = fixture.nodes.findIndex(node => node.id === id);
    if (index >= 0) fixture.nodes.splice(index, 1);
  });
});

it('saves the attempt before registering a derived image task', async () => {
  let finishSave!: () => void;
  fixture.save.mockImplementation(() => new Promise<void>(resolve => { finishSave = resolve; }));
  const pending = enqueueCanvasImageTool('project', drawing);
  expect(fixture.nodes[0].generationIntent?.id).toBe(fixture.nodes[0].taskId);
  expect(fixture.addGenerationTask).not.toHaveBeenCalled();
  finishSave();
  await pending;
  expect(fixture.addGenerationTask).toHaveBeenCalledWith(fixture.nodes[0].generationIntent, false);
});

it('restores a legacy failed node without an intent when saving its retry fails', async () => {
  const node: CanvasNode = {
    ...drawing, id: 'original', createdAt: 1, taskId: 'old', status: 'error', errorMessage: '上次失败',
    imageUrl: '/previous.png',
  };
  fixture.nodes.push(node);
  fixture.tasks.push({ id: 'old' });
  fixture.prepareRetry.mockResolvedValue({ id: 'new' });
  fixture.save.mockRejectedValue(new Error('保存失败'));
  await expect(retryCanvasGeneration('project', node)).rejects.toThrow('保存失败');
  expect(fixture.nodes).toEqual([node]);
  expect(fixture.addGenerationTask).not.toHaveBeenCalled();
});

it('rolls back a derived node without dispatching if project storage fails', async () => {
  fixture.save.mockRejectedValue(new Error('存储空间不足'));
  await expect(enqueueCanvasImageTool('project', drawing)).rejects.toThrow('存储空间不足');
  expect(fixture.nodes).toHaveLength(0);
  expect(fixture.addGenerationTask).not.toHaveBeenCalled();
});


import { reconcileCanvasProjectNodes } from './useCanvasGenerationSync';

it('heals generating nodes without taskId or missing tasks back to error when original keys exist', () => {
  const updateNode = vi.fn();
  const originalKeys = new Set(['node-no-task', 'task-orphan']);
  reconcileCanvasProjectNodes({
    projectId: 'project',
    nodes: [
      { id: 'node-no-task', type: 'drawing', x: 0, y: 0, width: 100, height: 100, status: 'generating', generationIntent: {} as never, createdAt: 1 },
      { id: 'node-orphan', taskId: 'task-orphan', type: 'drawing', x: 0, y: 0, width: 100, height: 100, status: 'generating', runs: [{ id: 'r1', imageUrl: '/prev.png', status: 'success', createdAt: 1 }], activeRunIndex: 0, createdAt: 1 },
    ],
    generationTasks: [],
    sessionTasks: [],
    originalKeys,
    addGenerationTask: fixture.addGenerationTask,
    updateNode,
  });

  expect(fixture.addGenerationTask).not.toHaveBeenCalled();
  expect(updateNode).toHaveBeenCalledWith('project', 'node-no-task', expect.objectContaining({ status: 'error', progress: 0 }));
  expect(updateNode).toHaveBeenCalledWith('project', 'node-orphan', expect.objectContaining({ status: 'error', imageUrl: '/prev.png', progress: 0 }));
  expect(originalKeys.size).toBe(0);
});

it('recovers missing task into submission check when node has matching generationIntent', () => {
  const updateNode = vi.fn();
  const originalKeys = new Set(['task-recover']);
  const intent = {
    id: 'task-recover',
    title: '恢复',
    model: 'gpt-image-2',
    prompt: 'test',
    size: '1:1',
    quality: 'high',
    aspectRatio: '1:1',
    useReferenceImage: false,
    progress: '0%',
    createdAt: 1,
    status: 'IN_PROGRESS' as const,
  };
  reconcileCanvasProjectNodes({
    projectId: 'project',
    nodes: [
      { id: 'node-recover', taskId: 'task-recover', type: 'drawing', x: 0, y: 0, width: 100, height: 100, status: 'generating', generationIntent: intent, createdAt: 1 },
    ],
    generationTasks: [],
    sessionTasks: [],
    originalKeys,
    addGenerationTask: fixture.addGenerationTask,
    updateNode,
  });

  expect(fixture.addGenerationTask).toHaveBeenCalledWith(expect.objectContaining({
    id: 'task-recover',
    canvasProjectId: 'project',
    submissionRecoveryRequired: true,
  }), false);
  expect(updateNode).not.toHaveBeenCalled();
});
