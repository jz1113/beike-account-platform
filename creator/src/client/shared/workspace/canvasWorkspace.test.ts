import JSZip from 'jszip';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  focusCanvasWorkflowNode,
  getCanvasWorkflowRun,
  getCanvasWorkflowStatus,
  hasCanvasWorkflowOperation,
  registerCanvasWorkflowHost,
  retryCanvasWorkflowBatchFailed,
  startCanvasWorkflowSingle,
  stopCanvasWorkflowRun,
  type CanvasWorkflowStatus,
} from './canvasWorkspace';
import {
  clearActiveStagedCanvasBatch,
  consumeStagedCanvasBatch,
  getActiveStagedCanvasBatch,
  parseCoverBatchSpreadsheet,
  peekStagedCanvasBatch,
  setStagedCanvasFolderRatio,
  stageCanvasFolderBatch,
  stageCanvasSpreadsheetBatch,
  toStagedBatchSnapshot,
} from './canvasBatchStaging';

const store = new Map<string, string>();
vi.stubGlobal('localStorage', {
  getItem: (key: string) => store.get(key) ?? null,
  setItem: (key: string, value: string) => { store.set(key, value); },
  removeItem: (key: string) => { store.delete(key); },
});

const readyStatus: CanvasWorkflowStatus = { kind: 'poster', ready: true, running: false, ratio: '3:4', hasProduct: true, hasStyle: false };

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
      status: () => ({ kind: 'workshop', ready: false, copyReady: true, running: false, ratio: '3:4', hasProduct: false, hasStyle: false }),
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
      status: () => ({ kind: 'sales', ready: false, spokenReady: true, running: false, ratio: '9:16', hasProduct: false, hasStyle: false }),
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
    expect(() => startCanvasWorkflowSingle('p-validate', { operationId: 'op-invalid-1', title: '新品' })).toThrow('商品图');
    expect(hasCanvasWorkflowOperation('op-invalid-1')).toBe(false);
    unregisterNoProduct();

    const unregisterRunning = registerCanvasWorkflowHost({
      projectId: 'p-unmount',
      status: () => readyStatus,
      runSingle: () => new Promise(() => {}),
    });
    expect(startCanvasWorkflowSingle('p-unmount', { operationId: 'op-unmount-1', title: '封面' })).toBe(true);
    expect(getCanvasWorkflowRun('op-unmount-1')?.stage).toBe('queued');
    unregisterRunning();
    expect(getCanvasWorkflowRun('op-unmount-1')?.stage).toBe('stopped');
  });

  it('工程卸载后旧宿主的注销不会移除新宿主，且刷新后可凭 projectId 重试失败项与停止', async () => {
    const first = registerCanvasWorkflowHost({ projectId: 'p4', status: () => readyStatus, runSingle: vi.fn() });
    const stopSecond = vi.fn();
    const retryBatchFailed = vi.fn(async (report: (patch: object) => void) => {
      report({ stage: 'done', batchTotal: 3, batchDone: 3, batchFailed: 0, canDownloadZip: true });
    });
    const second = registerCanvasWorkflowHost({
      projectId: 'p4',
      status: () => ({
        ...readyStatus,
        ratio: '1:1',
        batch: { name: '批次A', total: 3, preflighted: 2, completed: 2, failed: 1, running: false },
      }),
      runSingle: vi.fn(),
      stop: stopSecond,
      retryBatchFailed,
    });
    first();
    expect(getCanvasWorkflowStatus('p4')?.ratio).toBe('1:1');
    // 模拟刷新后内存中没有 reloaded-op 的运行记录，凭 projectId 仍能停止与重试失败项
    expect(hasCanvasWorkflowOperation('reloaded-op')).toBe(false);
    stopCanvasWorkflowRun('reloaded-op', 'p4');
    expect(stopSecond).toHaveBeenCalledOnce();
    await retryCanvasWorkflowBatchFailed('reloaded-op', 'p4');
    expect(retryBatchFailed).toHaveBeenCalledOnce();
    expect(getCanvasWorkflowRun('reloaded-op')).toMatchObject({
      projectId: 'p4',
      stage: 'done',
      batchTotal: 3,
      batchDone: 3,
      batchFailed: 0,
      canDownloadZip: true,
    });
    second();
  });
});

describe('canvasBatchStaging', () => {
  it('解析 CSV 与 XLSX 表格时严格保留各行 3:4 / 4:3 画幅，且不允许被文件夹画幅覆盖', async () => {
    const csv = [
      '标题,图片链接,横竖屏',
      '"秋季新品, 首发",https://cdn.example.com/1.jpg,竖版',
      'https://cdn.example.com/2.png,旗舰性能强悍,4:3',
    ].join('\r\n');
    const csvFile = new File([csv], '封面清单.csv', { type: 'text/csv' });
    const csvRows = await parseCoverBatchSpreadsheet(csvFile);
    expect(csvRows).toEqual([
      { row: 2, title: '秋季新品, 首发', url: 'https://cdn.example.com/1.jpg', ratio: '3:4' },
      { row: 3, title: '旗舰性能强悍', url: 'https://cdn.example.com/2.png', ratio: '4:3' },
    ]);

    const zip = new JSZip();
    zip.file(
      'xl/sharedStrings.xml',
      '<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>标题</t></si><si><t>图片</t></si><si><t>画幅</t></si><si><t>超轻云感耳机</t></si><si><t>https://cdn.example.com/earbuds.jpg</t></si><si><t>3:4</t></si><si><t>机械键盘 Pro</t></si><si><t>https://cdn.example.com/kbd.jpg</t></si><si><t>横屏</t></si></sst>',
    );
    zip.file(
      'xl/worksheets/sheet1.xml',
      '<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>' +
        '<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>' +
        '<row r="2"><c r="A2" t="s"><v>3</v></c><c r="B2" t="s"><v>4</v></c><c r="C2" t="s"><v>5</v></c></row>' +
        '<row r="3"><c r="A3" t="s"><v>6</v></c><c r="B3" t="s"><v>7</v></c><c r="C3" t="s"><v>8</v></c></row>' +
        '</sheetData></worksheet>',
    );
    const xlsxBytes = await zip.generateAsync({ type: 'arraybuffer' });
    const xlsxFile = new File([xlsxBytes], '双十一封面.xlsx', {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    });
    const stagedSheet = await stageCanvasSpreadsheetBatch('proj-cover', 'sess-1', xlsxFile);
    expect(stagedSheet.sourceKind).toBe('spreadsheet');
    expect(stagedSheet.ratioMode).toBe('follow_sheet');
    if (stagedSheet.sourceKind === 'spreadsheet') {
      expect(stagedSheet.rows).toEqual([
        { row: 2, title: '超轻云感耳机', url: 'https://cdn.example.com/earbuds.jpg', ratio: '3:4' },
        { row: 3, title: '机械键盘 Pro', url: 'https://cdn.example.com/kbd.jpg', ratio: '4:3' },
      ]);
    }
    // 尝试用文件夹画幅修改表格批次时必须忽略，保持 follow_sheet
    setStagedCanvasFolderRatio('sess-1', '4:3');
    expect(getActiveStagedCanvasBatch('sess-1', 'proj-cover')?.ratioMode).toBe('follow_sheet');
    expect(toStagedBatchSnapshot(getActiveStagedCanvasBatch('sess-1', 'proj-cover'))).toMatchObject({
      sourceKind: 'spreadsheet',
      count: 2,
      ratioMode: 'follow_sheet',
    });
    clearActiveStagedCanvasBatch('sess-1');
  });

  it('文件夹批次支持 3:4 / 4:3 画幅切换，发送消息隐藏胶囊后仍可由客户端动作消费一次', () => {
    const f1 = new File(['img1'], '01-耳机.png', { type: 'image/png' });
    const f2 = new File(['img2'], '02-充电仓.jpg', { type: 'image/jpeg' });
    const ignored = new File(['ignore'], '.DS_Store', { type: 'application/octet-stream' });
    const staged = stageCanvasFolderBatch('proj-cover', 'sess-folder', '秋季新品图包', [f2, ignored, f1]);
    expect(staged.sourceKind).toBe('folder');
    expect(staged.ratioMode).toBe('3:4');
    if (staged.sourceKind === 'folder') {
      expect(staged.files.map((item) => item.name)).toEqual(['01-耳机.png', '02-充电仓.jpg']);
    }

    setStagedCanvasFolderRatio('sess-folder', '4:3');
    expect(getActiveStagedCanvasBatch('sess-folder', 'proj-cover')?.ratioMode).toBe('4:3');
    expect(peekStagedCanvasBatch(staged.id, 'proj-cover')?.ratioMode).toBe('4:3');
    expect(peekStagedCanvasBatch(staged.id, 'other-project')).toBeUndefined();

    // 同会话再次暂存新批次时自动清理旧暂存，防止残留泄漏
    const replacement = stageCanvasFolderBatch('proj-cover', 'sess-folder', '冬季图包', [f1]);
    expect(peekStagedCanvasBatch(staged.id, 'proj-cover')).toBeUndefined();

    // 发送瞬间解绑输入栏胶囊，但保留载荷供客户端动作消费
    clearActiveStagedCanvasBatch('sess-folder', false);
    expect(getActiveStagedCanvasBatch('sess-folder', 'proj-cover')).toBeUndefined();

    const consumed = consumeStagedCanvasBatch(replacement.id, 'proj-cover');
    expect(consumed?.name).toBe('冬季图包');
    expect(consumeStagedCanvasBatch(replacement.id, 'proj-cover')).toBeUndefined();
  });
});
