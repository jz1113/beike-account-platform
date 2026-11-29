import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  focusCanvasWorkflowNode,
  getCanvasWorkflowRun,
  getCanvasWorkflowStatus,
  hasCanvasWorkflowOperation,
  registerCanvasWorkflowHost,
  startCanvasWorkflowSingle,
  stopCanvasWorkflowRun,
  type CanvasWorkflowStatus,
} from './canvasWorkspace';

const store = new Map<string, string>();
vi.stubGlobal('localStorage', {
  getItem: (key: string) => store.get(key) ?? null,
  setItem: (key: string, value: string) => { store.set(key, value); },
  removeItem: (key: string) => { store.delete(key); },
});

const readyStatus: CanvasWorkflowStatus = { kind: 'workshop', hasBrief: true, ready: true, running: false, ratio: '3:4', hasProduct: true };

describe('canvas workflow host', () => {
  beforeEach(() => store.clear());

  it('转交给已注册的工作流，同一操作只执行一次并支持停止与定位节点', async () => {
    const stop = vi.fn();
    const focus = vi.fn();
    const runSingle = vi.fn(async (_request, report: (run: object) => void) => { report({ stage: 'done', resultUrl: '/storage/cover.png' }); });
    const unregister = registerCanvasWorkflowHost({ projectId: 'p1', status: () => readyStatus, runSingle, stop, focus });
    expect(getCanvasWorkflowStatus('p1')).toEqual(readyStatus);
    expect(startCanvasWorkflowSingle('p1', { operationId: 'flow-1', title: '实力强悍', note: '科技黑金' })).toBe(true);
    await Promise.resolve();
    expect(runSingle).toHaveBeenCalledOnce();
    expect(runSingle.mock.calls[0][0]).toMatchObject({ title: '实力强悍', note: '科技黑金' });
    expect(getCanvasWorkflowRun('flow-1')).toMatchObject({ stage: 'done', resultUrl: '/storage/cover.png' });
    stopCanvasWorkflowRun('flow-1');
    expect(stop).toHaveBeenCalledOnce();
    focusCanvasWorkflowNode('p1', 'p1-image');
    expect(focus).toHaveBeenCalledWith('p1-image');
    // 断线重放或刷新恢复时不能重复提交
    expect(startCanvasWorkflowSingle('p1', { operationId: 'flow-1', title: '实力强悍' })).toBe(false);
    expect(runSingle).toHaveBeenCalledOnce();
    unregister();
    expect(getCanvasWorkflowStatus('p1')).toBeUndefined();
  });

  it('未注册、未就绪或正忙时拒绝执行且不登记回执', () => {
    expect(() => startCanvasWorkflowSingle('missing', { operationId: 'flow-2', title: '' })).toThrow('尚未就绪');
    const unregisterBusy = registerCanvasWorkflowHost({ projectId: 'p2', status: () => ({ ...readyStatus, running: true }), runSingle: vi.fn() });
    expect(() => startCanvasWorkflowSingle('p2', { operationId: 'flow-3', title: '' })).toThrow('正在运行');
    unregisterBusy();
    const unregisterIdle = registerCanvasWorkflowHost({ projectId: 'p2', status: () => ({ ...readyStatus, ready: false }), runSingle: vi.fn() });
    expect(() => startCanvasWorkflowSingle('p2', { operationId: 'flow-3', title: '' })).toThrow('节点不完整');
    unregisterIdle();
    expect(store.get('beike_canvas_workflow_ops_v1') ?? '[]').not.toContain('flow-3');
  });

  it('商品图文 copy 与商品短片 spoken 子分支可独立就绪并启动', async () => {
    const runWorkshop = vi.fn(async (_req, report: (run: object) => void) => { report({ stage: 'done', textExcerpt: '卖点文案' }); });
    const unregisterWorkshop = registerCanvasWorkflowHost({
      projectId: 'p-workshop',
      status: () => ({ kind: 'workshop', ready: false, copyReady: true, running: false, ratio: '3:4', hasProduct: false }),
      runSingle: runWorkshop,
    });
    expect(() => startCanvasWorkflowSingle('p-workshop', { operationId: 'ws-all', stage: 'all', title: '' })).toThrow('节点不完整');
    expect(startCanvasWorkflowSingle('p-workshop', { operationId: 'ws-copy', kind: 'workshop', stage: 'copy', title: '', brief: '轻量降噪耳机' })).toBe(true);
    await Promise.resolve();
    expect(runWorkshop).toHaveBeenCalledOnce();
    unregisterWorkshop();

    const runSales = vi.fn(async (_req, report: (run: object) => void) => { report({ stage: 'done', audioUrl: '/storage/voice.mp3' }); });
    const unregisterSales = registerCanvasWorkflowHost({
      projectId: 'p-sales',
      status: () => ({ kind: 'sales', ready: false, spokenReady: true, running: false, ratio: '9:16', hasProduct: false }),
      runSingle: runSales,
    });
    expect(startCanvasWorkflowSingle('p-sales', { operationId: 'sales-spoken', kind: 'sales', stage: 'spoken', title: '', brief: '三秒速热饮水机' })).toBe(true);
    await Promise.resolve();
    expect(runSales).toHaveBeenCalledOnce();
    unregisterSales();
  });

  it('宿主执行失败时记录错误', async () => {
    const unregister = registerCanvasWorkflowHost({ projectId: 'p3', status: () => readyStatus, runSingle: async () => { throw new Error('请附上一张商品图'); } });
    startCanvasWorkflowSingle('p3', { operationId: 'flow-4', title: '' });
    await new Promise(resolve => setTimeout(resolve, 0));
    expect(getCanvasWorkflowRun('flow-4')).toMatchObject({ stage: 'error', error: '请附上一张商品图' });
    unregister();
  });

  it('参数校验不通过时不提前消费 operationId，卸载宿主时自动收口未结束的运行状态', () => {
    const unregisterNoProduct = registerCanvasWorkflowHost({
      projectId: 'p-validate',
      status: () => ({ ...readyStatus, hasProduct: false }),
      runSingle: vi.fn(),
    });
    expect(() => startCanvasWorkflowSingle('p-validate', { operationId: 'op-invalid-1', title: '新品' })).toThrow('商品参考图');
    expect(hasCanvasWorkflowOperation('op-invalid-1')).toBe(false);
    unregisterNoProduct();

    const unregisterRunning = registerCanvasWorkflowHost({
      projectId: 'p-unmount',
      status: () => readyStatus,
      runSingle: () => new Promise(() => {}),
    });
    expect(startCanvasWorkflowSingle('p-unmount', { operationId: 'op-unmount-1', title: '新品' })).toBe(true);
    expect(getCanvasWorkflowRun('op-unmount-1')?.stage).toBe('queued');
    unregisterRunning();
    expect(getCanvasWorkflowRun('op-unmount-1')?.stage).toBe('stopped');
  });

  it('卸载旧宿主后仍能停止新宿主的任务', () => {
    const first = registerCanvasWorkflowHost({ projectId: 'p4', status: () => readyStatus, runSingle: vi.fn() });
    const stopSecond = vi.fn();
    const second = registerCanvasWorkflowHost({
      projectId: 'p4', status: () => readyStatus, runSingle: vi.fn(), stop: stopSecond,
    });
    first();
    expect(getCanvasWorkflowStatus('p4')).toEqual(readyStatus);
    // 模拟刷新后内存中没有 reloaded-op 的运行记录，凭 projectId 仍能停止任务
    expect(hasCanvasWorkflowOperation('reloaded-op')).toBe(false);
    stopCanvasWorkflowRun('reloaded-op', 'p4');
    expect(stopSecond).toHaveBeenCalledOnce();
    second();
  });
});
