import { useEffect,useRef,useState,useSyncExternalStore } from 'react';
import type { GenerationTask,MediaAttachment } from '@client/shared/media/creationTypes';
import type {
CanvasDraftAction,
CanvasFrameReferences,
CanvasWorkflowKind,
CanvasWorkflowStage,
WorkspaceSnapshot,
} from '@shared/contracts/assistant';
import type { CoverBatchExportRatio,StagedCanvasBatch } from './canvasBatchStaging';

export const canvasReferenceLimit = 8;
export type CanvasNodeReference = { id: string; mentionName: string };
export type CanvasReferenceCandidate = {
  id: string;
  title: string;
  kind: 'text' | 'image' | 'video' | 'node';
  imageUrl?: string;
  videoUrl?: string;
};

const assistantPrefix = 'asst-canvas:';
export const canvasAssistantSessionId = (projectId: string, suffix: string) => `${assistantPrefix}${projectId}:${suffix}`;
export function canvasAssistantProjectId(sessionId: string) {
  const end = sessionId.lastIndexOf(':');
  return sessionId.startsWith(assistantPrefix) && end > assistantPrefix.length
    ? sessionId.slice(assistantPrefix.length, end) : undefined;
}

export const canvasDraftNodeId = (operationId: string, index: number) => `assistant-${operationId}-${index + 1}`;

type CanvasWorkspaceDraft = Omit<CanvasDraftAction, 'nodes'> & {
  nodes: (CanvasDraftAction['nodes'][number] & {
    videoSettings?: { model: string; aspect: string; quality: string; duration: number; audio?: boolean; contextIrEnabled?: boolean };
  })[];
};

export type CanvasGenerationPlacement = {
  nodeId: string;
  task: GenerationTask;
  referenceIds: string[];
  frameReferences?: CanvasFrameReferences;
  looseMediaUrls: string[];
  previousTaskId?: string;
};

export type CanvasFrameSlots = { firstNodeId?: string; lastNodeId?: string; editable?: boolean };
export type CanvasVideoFrameSnapshot = CanvasFrameSlots & { firstMedia?: MediaAttachment; lastMedia?: MediaAttachment };

export function nextCanvasReference(id: string, references: readonly CanvasNodeReference[]): CanvasNodeReference {
  const used = new Set(references.map(ref => ref.mentionName));
  let index = 1;
  while (used.has(`节点${index}`)) index++;
  return { id, mentionName: `节点${index}` };
}

export type CanvasWorkspaceSelection = {
  selectedNodeIds: string[];
  activeProject: {
    id: string;
    title: string;
    nodes: CanvasReferenceCandidate[];
  } | undefined;
};

type CanvasWorkspaceTurn = { snapshot: NonNullable<WorkspaceSnapshot>; attachments: MediaAttachment[] };
type CanvasWorkspaceBridge = {
  subscribe: (listener: () => void) => () => void;
  getProjectId: () => string | undefined;
  getSelection: () => CanvasWorkspaceSelection;
  getTurn: (references?: readonly CanvasNodeReference[]) => CanvasWorkspaceTurn;
  applyDrafts: (action: CanvasWorkspaceDraft, allowedReferences: readonly string[]) => Promise<void>;
  submitGeneration: (projectId: string, placements: CanvasGenerationPlacement[], publish: () => void) => Promise<void>;
  readVideoFrames?: (projectId: string, nodeId: string) => CanvasVideoFrameSnapshot | undefined;
  setVideoFrames?: (projectId: string, nodeId: string, frames: CanvasFrameSlots) => void;
};

const emptyBridge: CanvasWorkspaceBridge = {
  subscribe: () => () => {},
  getProjectId: () => undefined,
  getSelection: () => ({ selectedNodeIds: [], activeProject: undefined }),
  getTurn: () => ({ snapshot: {
    workspaceType: 'canvas',
    title: '未打开画布',
    summary: '当前没有已打开的画布项目。',
    nodeCount: 0,
  }, attachments: [] }),
  applyDrafts: async () => { throw new Error('当前画布未就绪'); },
  submitGeneration: async () => { throw new Error('当前画布未就绪'); },
};

let bridge = emptyBridge;
const bridgeListeners = new Set<() => void>();

export function registerCanvasWorkspaceBridge(next: CanvasWorkspaceBridge) {
  bridge = next;
  bridgeListeners.forEach(listener => listener());
}

export function useCanvasWorkspaceSelection(): CanvasWorkspaceSelection {
  const [selection, setSelection] = useState(() => bridge.getSelection());
  useEffect(() => {
    const update = () => setSelection(bridge.getSelection());
    let unsubscribe: (() => void) | undefined;
    const connect = () => {
      unsubscribe?.();
      unsubscribe = bridge.subscribe(update);
      update();
    };
    bridgeListeners.add(connect);
    connect();
    return () => { bridgeListeners.delete(connect); unsubscribe?.(); };
  }, []);
  return selection;
}

export function getActiveCanvasProjectId() {
  return bridge.getProjectId();
}

export function getCanvasWorkspaceTurn(references?: readonly CanvasNodeReference[]) {
  return bridge.getTurn(references);
}

export function applyCanvasWorkspaceDrafts(action: CanvasWorkspaceDraft, allowedReferences: readonly string[]) {
  return bridge.applyDrafts(action, allowedReferences);
}

export function submitCanvasWorkspaceGeneration(projectId: string, placements: CanvasGenerationPlacement[], publish: () => void) {
  return bridge.submitGeneration(projectId, placements, publish);
}

export function readCanvasVideoFrames(projectId: string, nodeId: string) {
  return bridge.readVideoFrames?.(projectId, nodeId);
}

export function setCanvasVideoFrames(projectId: string, nodeId: string, frames: CanvasFrameSlots) {
  bridge.setVideoFrames?.(projectId, nodeId, frames);
}

export function useCanvasVideoFrameSnapshot(projectId?: string, nodeIds: readonly string[] = []) {
  const snapshot = useSyncExternalStore(subscribeCanvasWorkspace, () => projectId && nodeIds.length
    ? JSON.stringify(Object.fromEntries(nodeIds.flatMap(id => {
      const frames = readCanvasVideoFrames(projectId, id);
      return frames ? [[id, frames]] : [];
    }))) : '{}', () => '{}');
  return JSON.parse(snapshot) as Record<string, CanvasVideoFrameSnapshot>;
}

function subscribeCanvasWorkspace(listener: () => void) {
  let unsubscribe = bridge.subscribe(listener);
  const connect = () => { unsubscribe(); unsubscribe = bridge.subscribe(listener); listener(); };
  bridgeListeners.add(connect);
  return () => { bridgeListeners.delete(connect); unsubscribe(); };
}

// ── 画布工作流宿主：由已挂载的工作流界面注册，助手只通过它调度，不直接写提示词 ──

export type CanvasWorkflowStatus = NonNullable<NonNullable<WorkspaceSnapshot>['workflow']>;
export type CanvasWorkflowMedia = { url: string; name?: string };
export type CanvasWorkflowRequest = {
  operationId: string;
  kind?: CanvasWorkflowKind;
  stage?: CanvasWorkflowStage;
  title: string;
  brief?: string;
  note?: string;
  product?: CanvasWorkflowMedia;
  style?: CanvasWorkflowMedia;
  clearStyle?: boolean;
  ratio?: '3:4' | '1:1';
  stagedBatch?: StagedCanvasBatch;
  folderRatio?: CoverBatchExportRatio;
};
export type CanvasWorkflowRun = {
  projectId?: string;
  kind?: CanvasWorkflowKind;
  workflowStage?: CanvasWorkflowStage;
  stage: 'queued' | 'prompting' | 'rendering' | 'done' | 'error' | 'stopped';
  title: string;
  stepLabel?: string;
  resultUrl?: string;
  videoUrl?: string;
  audioUrl?: string;
  textExcerpt?: string;
  focusNodeId?: string;
  batchTotal?: number;
  batchDone?: number;
  batchFailed?: number;
  previewUrls?: string[];
  canDownloadZip?: boolean;
  error?: string;
};
export type CanvasWorkflowHost = {
  projectId: string;
  status: () => CanvasWorkflowStatus;
  runSingle: (request: CanvasWorkflowRequest, report: (run: Partial<CanvasWorkflowRun>) => void) => Promise<void>;
  stop?: () => void;
  focus?: (nodeId?: string) => void;
  downloadBatchZip?: () => Promise<void>;
  retryBatchFailed?: (report: (run: Partial<CanvasWorkflowRun>) => void) => Promise<void>;
};

const workflowHosts = new Map<string, CanvasWorkflowHost>();
const workflowRuns = new Map<string, CanvasWorkflowRun>();
const workflowRunListeners = new Set<() => void>();
const WORKFLOW_RECEIPT_KEY = 'beike_canvas_workflow_ops_v1';

function emitWorkflowChange() {
  workflowRunListeners.forEach(listener => listener());
}

export function registerCanvasWorkflowHost(host: CanvasWorkflowHost) {
  workflowHosts.set(host.projectId, host);
  emitWorkflowChange();
  return () => {
    if (workflowHosts.get(host.projectId) === host) {
      workflowHosts.delete(host.projectId);
      for (const [opId, run] of workflowRuns.entries()) {
        if (run.projectId === host.projectId && (run.stage === 'queued' || run.stage === 'prompting' || run.stage === 'rendering')) {
          workflowRuns.set(opId, { ...run, stage: 'stopped', error: run.error || '画布已切换，已停止本轮执行' });
        }
      }
      emitWorkflowChange();
    }
  };
}

export function getCanvasWorkflowStatus(projectId: string): CanvasWorkflowStatus | undefined {
  return workflowHosts.get(projectId)?.status();
}

export function useCanvasWorkflowStatus(projectId?: string): CanvasWorkflowStatus | undefined {
  const cacheRef = useRef<{ json: string; value: CanvasWorkflowStatus | undefined }>({ json: '', value: undefined });
  return useSyncExternalStore(
    listener => {
      const unsubWorkspace = subscribeCanvasWorkspace(listener);
      const unsubRuns = subscribeCanvasWorkflowRuns(listener);
      return () => {
        unsubWorkspace();
        unsubRuns();
      };
    },
    () => {
      const next = projectId ? getCanvasWorkflowStatus(projectId) : undefined;
      const json = next ? JSON.stringify(next) : '';
      if (cacheRef.current.json === json) return cacheRef.current.value;
      cacheRef.current = { json, value: next };
      return next;
    },
    () => undefined,
  );
}

function readWorkflowReceipts(): string[] {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(WORKFLOW_RECEIPT_KEY) || '[]');
    return Array.isArray(value) ? value.filter((id): id is string => typeof id === 'string') : [];
  } catch {
    return [];
  }
}

/** 查询某个工作流操作是否已登记过提交回执（用于 SSE 重放幂等去重）。 */
export function hasCanvasWorkflowOperation(operationId: string): boolean {
  return workflowRuns.has(operationId) || readWorkflowReceipts().includes(operationId);
}

/** 同一 operationId 只能提交一次，防止断线重放或刷新恢复时重复计费。 */
function claimWorkflowOperation(operationId: string) {
  if (hasCanvasWorkflowOperation(operationId)) return false;
  const receipts = readWorkflowReceipts();
  try {
    localStorage.setItem(WORKFLOW_RECEIPT_KEY, JSON.stringify([...receipts, operationId].slice(-200)));
  } catch {
    throw new Error('无法记录工作流提交回执，已阻止执行以免重复计费');
  }
  return true;
}

function setWorkflowRun(operationId: string, patch: Partial<CanvasWorkflowRun>) {
  const current = workflowRuns.get(operationId) ?? { stage: 'queued' as const, title: '' };
  workflowRuns.set(operationId, { ...current, ...patch });
  emitWorkflowChange();
}

export function getCanvasWorkflowRun(operationId: string) {
  return workflowRuns.get(operationId);
}

export function subscribeCanvasWorkflowRuns(listener: () => void) {
  workflowRunListeners.add(listener);
  return () => { workflowRunListeners.delete(listener); };
}

function validateWorkflowRequest(status: CanvasWorkflowStatus, request: CanvasWorkflowRequest) {
  if (!request.operationId?.trim()) throw new Error('缺少工作流操作标识');
  if (request.kind && request.kind !== status.kind) throw new Error('当前画布工作流类型与请求不匹配');
  if (status.kind === 'poster') {
    if (request.stage && request.stage !== 'single') {
      if (request.stage === 'batch_import_and_run' || request.stagedBatch) {
        const staged = request.stagedBatch;
        if (!staged) throw new Error('未找到待导入的封面批次，请重新拖入图片文件夹或表格');
        if (staged.sourceKind === 'spreadsheet' && !staged.rows?.length) throw new Error('表格中没有有效的封面行');
        if (staged.sourceKind !== 'spreadsheet' && !staged.files?.length) throw new Error('文件夹中没有可导入的商品图片');
      } else if (!status.batch) {
        throw new Error('当前画布没有可处理的封面批次');
      }
    } else if (!status.hasProduct && !request.product) {
      throw new Error('请在对话中附上一张商品图');
    }
    return;
  }
  const hasBrief = Boolean(request.brief?.trim() || status.hasBrief || request.title?.trim() || request.note?.trim());
  if (!hasBrief) throw new Error('请提供商品信息与核心卖点（或在画布「商品信息与创作要求」节点中填写）');
  if (status.kind === 'workshop') {
    const stage = request.stage === 'scene' || request.stage === 'copy' ? request.stage : 'all';
    if ((stage === 'all' || stage === 'scene') && !status.hasProduct && !request.product) {
      throw new Error('请在对话中附上一张商品参考图，或在画布「商品参考图」节点上传');
    }
    return;
  }
  const stage = request.stage === 'all' || request.stage === 'spoken' ? request.stage : 'video';
  if ((stage === 'video' || stage === 'all') && !status.hasProduct && !request.product) {
    throw new Error('请在对话中附上一张商品参考图，或在画布「商品参考图」节点上传');
  }
}

/**
 * 启动一次画布工作流运行；返回 false 表示该操作已提交过。
 * 运行在后台继续，进度通过 getCanvasWorkflowRun 订阅，不阻塞助手对话流。
 */
export function startCanvasWorkflowSingle(projectId: string, request: CanvasWorkflowRequest) {
  const host = workflowHosts.get(projectId);
  if (!host) throw new Error('画布工作流尚未就绪，请先打开该画布');
  const status = host.status();
  const stageReady =
    request.stage === 'copy'
      ? Boolean(status.copyReady || status.ready)
      : request.stage === 'spoken'
        ? Boolean(status.spokenReady || status.ready)
        : status.ready;
  if (!stageReady) throw new Error('工作流节点不完整，请检查输入、技能/文本与生成节点的连线及模型选择');
  if (status.running || status.batch?.running) throw new Error('当前工作流正在运行，请等待完成或先停止');
  validateWorkflowRequest(status, request);
  if (!claimWorkflowOperation(request.operationId)) return false;
  setWorkflowRun(request.operationId, {
    projectId,
    kind: request.kind ?? status.kind,
    workflowStage: request.stage ?? 'single',
    stage: 'queued',
    title: request.title,
  });
  void host.runSingle(request, patch => setWorkflowRun(request.operationId, patch)).catch(error => {
    setWorkflowRun(request.operationId, { stage: 'error', error: error instanceof Error ? error.message : '工作流执行失败' });
  });
  return true;
}

export const startCanvasWorkflow = startCanvasWorkflowSingle;

export function stopCanvasWorkflowRun(operationId: string, projectId?: string) {
  const resolvedProjectId = workflowRuns.get(operationId)?.projectId ?? projectId;
  if (!resolvedProjectId) return;
  workflowHosts.get(resolvedProjectId)?.stop?.();
}

export function focusCanvasWorkflowNode(projectId: string, nodeId?: string) {
  workflowHosts.get(projectId)?.focus?.(nodeId);
}

export async function downloadCanvasWorkflowBatch(projectId: string) {
  const host = workflowHosts.get(projectId);
  if (!host?.downloadBatchZip) throw new Error('当前画布没有可导出的批次封面');
  await host.downloadBatchZip();
}

export async function retryCanvasWorkflowBatchFailed(operationId: string, projectId?: string) {
  const run = workflowRuns.get(operationId);
  const resolvedProjectId = run?.projectId ?? projectId;
  const host = resolvedProjectId ? workflowHosts.get(resolvedProjectId) : undefined;
  if (!host?.retryBatchFailed) throw new Error('当前批次暂不支持重试失败项');
  const status = host.status();
  if (status.running || status.batch?.running) throw new Error('当前工作流正在运行，请等待完成或先停止');
  setWorkflowRun(operationId, {
    projectId: resolvedProjectId,
    kind: run?.kind ?? status.kind,
    workflowStage: 'batch_retry_failed',
    stage: 'queued',
    title: run?.title || status.batch?.name || '',
    stepLabel: '正在准备重试失败条目…',
    error: undefined,
  });
  try {
    await host.retryBatchFailed(patch => setWorkflowRun(operationId, patch));
  } catch (error) {
    const message = error instanceof Error ? error.message : '重试失败项未能完成';
    setWorkflowRun(operationId, { stage: 'error', error: message });
    throw error;
  }
}

export const canvasLibraryDragType = 'application/x-beike-library-media';

export function openCanvasMediaLibrary(nodeId?: string) {
  window.postMessage({ kind: 'canvas:library-open', nodeId }, window.location.origin);
}

export function canvasLibraryMedia(data: unknown) {
  if (!data || typeof data !== 'object') return undefined;
  const item = data as Record<string, unknown>;
  const validUrl = (value: unknown, kind: 'image' | 'video' | 'audio'): value is string =>
    typeof value === 'string' && (/^(https?:\/\/|\/(?!\/))[^\\\s]+$/i.test(value)
      || value.toLowerCase().startsWith(`data:${kind}/`));
  if ((item.kind !== 'image' && item.kind !== 'video' && item.kind !== 'audio') || !validUrl(item.url, item.kind)) return undefined;
  const type: 'image' | 'video' | 'audio' = item.kind;
  return {
    type, title: typeof item.name === 'string' ? item.name : '素材',
    imageUrl: item.kind === 'image' ? item.url : item.kind === 'video' && validUrl(item.cover, 'image') ? item.cover : undefined,
    videoUrl: item.kind === 'video' ? item.url : undefined,
    audioUrl: item.kind === 'audio' ? item.url : undefined,
    missingMedia: false,
  };
}
