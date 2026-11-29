import { expect, it, vi } from 'vitest';
import type { CanvasNode } from '../model/types';

vi.mock("../application/studioTaskState", () => ({ stopStudioTask: vi.fn() }));
vi.mock('../store/useCanvasStore', () => ({ useCanvasStore: { getState: () => ({ projects: [] }) } }));
vi.mock('../store/canvasProjectDefaults', () => ({ isCanvasRuntimeProjection: () => false }));

it('collects task ids only for removed generating nodes', async () => {
  const { collectRemovedGeneratingTaskIds } = await import('./useCanvasHistory');
  const currentNodes: CanvasNode[] = [
    { id: 'n1', taskId: 't1', type: 'drawing', x: 0, y: 0, width: 100, height: 100, status: 'generating', createdAt: 1 },
    { id: 'n2', type: 'drawing', x: 0, y: 0, width: 100, height: 100, status: 'generating', createdAt: 1 },
    { id: 'n3', taskId: 't3', type: 'drawing', x: 0, y: 0, width: 100, height: 100, status: 'success', createdAt: 1 },
    { id: 'n4', taskId: 't4', type: 'drawing', x: 0, y: 0, width: 100, height: 100, status: 'generating', createdAt: 1 },
  ];
  expect(collectRemovedGeneratingTaskIds(currentNodes, new Set(['n4']))).toEqual(['t1', 'n2']);
});
