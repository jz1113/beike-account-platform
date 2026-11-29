import { creationHistorySnapshot, restoreCreationConversations, type DeletedAgentTurn, type GenerationBatchReceipt } from '../agentHistory';
import type { ChatSession, GenerationTask } from '@client/store/appStoreTypes';
import { isProjectAutosaveEnabled } from '@client/shared/media/idbMediaCache';
import { unregisterRefMedia } from '@client/shared/media/refMediaRegistry';
import { isImageTaskActive } from '@shared/domain/core/taskStatus';
import {
  generationDeletedKeys,
  GENERATION_TOMBSTONE_KEY,
  hasDrawingArchive,
  isGenerationDeleted,
  isSessionDeleted,
  loadGenerationTombstones,
  mapTaskMedia,
  markGenerationDeleted,
  markSessionDeleted,
  mergeDrawingSnapshots,
  normalizeDrawingSnapshot,
  persistGenerationTombstones,
  readDrawingArchive,
  restoreArchivedMedia,
  restoreDrawingReceipts,
  revokeSnapshotBlobUrls,
  saveDrawingArchive,
  type DrawingSnapshot,
} from './generationArchive';

/** 已结束任务的内存预算；进行中的任务始终保留。 */
const MAX_GENERATION_TASKS_IN_MEMORY = 200;

/** localStorage 启动恢复时首屏任务条数（不含大 resultUrl） */
const STARTUP_TASK_SUMMARY_COUNT = 20;

export function retainGenerationTasks(tasks: GenerationTask[], limit = MAX_GENERATION_TASKS_IN_MEMORY): GenerationTask[] {
  const active = tasks.filter(task => isImageTaskActive(task.status));
  const recent = new Set(tasks.filter(task => !isImageTaskActive(task.status)).slice(0, Math.max(0, limit - active.length)));
  return tasks.filter(task => isImageTaskActive(task.status) || recent.has(task));
}

export {
  generationDeletedKeys,
  isSessionDeleted,
  markSessionDeleted,
  isGenerationDeleted,
  loadGenerationTombstones,
  persistGenerationTombstones,
  markGenerationDeleted,
};

const waitingMutations: Array<() => void> = [];

/** Session mutations wait for the complete archive, so a light cache never overwrites its media. */
export function deferDrawingMutation(mutation: () => void) {
  waitingMutations.push(mutation);
}

export function finishDrawingHydration() {
  const mutations = waitingMutations.splice(0);
  mutations.forEach(mutation => mutation());
}

const SNAPSHOT_KEY = 'drawing_history_v2';
const LEGACY_KEYS = ['drawing_all_generations', 'drawing_sessions', 'drawing_current_session_id'];
let latestSnapshot: DrawingSnapshot | undefined;
let flushedLocalSnapshot: DrawingSnapshot | undefined;
let saveDrawingTimer: ReturnType<typeof setTimeout> | null = null;
let unverifiedArchiveTaskIds = new Set<string>();

export function isAgentRetryArchiveUnverified(id: string): boolean {
  return unverifiedArchiveTaskIds.has(id);
}

export function readStoredDrawingBatchReceipts(): unknown {
  if (typeof localStorage === 'undefined') return [];
  const raw = localStorage.getItem(SNAPSHOT_KEY);
  if (!raw) return [];
  const snapshot: unknown = JSON.parse(raw);
  if (!snapshot || typeof snapshot !== 'object' || Array.isArray(snapshot)) throw new Error('生成历史记录损坏，已阻止提交');
  return 'batchReceipts' in snapshot ? snapshot.batchReceipts : [];
}

export function readStoredGenerationTask(id: string): GenerationTask | undefined {
  const raw = localStorage.getItem(SNAPSHOT_KEY);
  if (!raw) return undefined;
  const snapshot = normalizeDrawingSnapshot(JSON.parse(raw));
  if (!snapshot) throw new Error('生成历史记录损坏，已阻止重试');
  return snapshot.tasks.find(task => task.id === id) || snapshot.sessions.flatMap(session => session.tasks).find(task => task.id === id);
}

export function isStoredAgentSourceDeleted(task: Pick<GenerationTask, 'id' | 'sessionId' | 'agentRetryOf' | 'agentOrigin'>): boolean {
  const deleted = readDrawingDeletions();
  return deleted.session(task.sessionId) || [task.id, task.agentRetryOf, task.agentOrigin?.id].some(id => id && deleted.task(id));
}

export function readDrawingDeletions() {
  loadGenerationTombstones();
  const shared = readStoredSnapshot();
  const sessions = new Set([...(shared.deletedSessionIds || []), ...(latestSnapshot?.deletedSessionIds || [])]);
  const tasks = new Set([...(shared.deletedTaskIds || []), ...(latestSnapshot?.deletedTaskIds || [])]);
  const agentTurns = new Map([...(latestSnapshot?.deletedAgentTurns || []), ...(shared.deletedAgentTurns || [])].map(turn => [turn.id, turn]));
  const unknownAgentTurns = [...tasks].some(id => !agentTurns.has(id)) || [...generationDeletedKeys]
    .some(key => key.startsWith('record:agent-task-') && !tasks.has(key.slice(7)) && !agentTurns.has(key.slice(7)));
  return {
    session: (id?: string) => Boolean(id && (sessions.has(id) || isSessionDeleted(id))),
    task: (id: string) => tasks.has(id) || isGenerationDeleted(id),
    agentTurns: [...agentTurns.values()],
    hasUnscopedAgentTurnDeletion: unknownAgentTurns,
  };
}

export function subscribeDrawingDeletions(callback: () => void) {
  const onStorage = ({ key }: StorageEvent) => {
    if (key === SNAPSHOT_KEY || key === GENERATION_TOMBSTONE_KEY) callback();
  };
  window.addEventListener('storage', onStorage);
  return () => window.removeEventListener('storage', onStorage);
}

export function sanitizeTaskForStorage(task: GenerationTask): GenerationTask {
  const inputMedia = [task.referenceImageUrl, task.sourceImageUrl, task.productImageUrl, task.firstFrameImage, task.lastFrameImage, ...(task.referenceImages || []), ...(task.referenceAudioUrls || []), ...(task.images || [])];
  const referenceMediaMissing = task.referenceMediaMissing || inputMedia.some(url => url && (/^(data:|blob:)/i.test(url) || url.includes('...[stripped]')));
  return { ...mapTaskMedia(task, url => /^(data:|blob:)/i.test(url) || url.includes('...[stripped]') ? undefined : url), referenceMediaMissing };
}

function sanitizeTaskForStartup(task: GenerationTask, stripMedia = true, failMissingMedia = true): GenerationTask {
  const clean = stripMedia ? sanitizeTaskForStorage(task) : task;
  if (clean.model === 'direct-collection' && isImageTaskActive(clean.status)) {
    return { ...clean, status: 'FAILURE', progress: '0%', submissionRecoveryRequired: false, failReason: '采集连接已中断，结果未确认；请检查商品库后再重试' };
  }
  if ((clean.mediaType === 'agent' || clean.id.startsWith('agent-task-')) && isImageTaskActive(clean.status)) {
    const turnId = clean.agentTurn?.turnId || clean.taskId;
    const threadId = clean.agentTurn?.threadId || clean.sessionId;
    if (turnId && threadId) return {
      ...clean, taskId: turnId, status: 'IN_PROGRESS', submissionRecoveryRequired: true,
      failReason: '正在核对原对话结果…',
      agentTurn: { ...clean.agentTurn, turnId, threadId, statusText: '正在恢复对话进度…' },
    };
    return { ...clean, status: 'FAILURE', progress: '0%', submissionRecoveryRequired: false, failReason: '对话已中断，可重试' };
  }
  // A canvas task may have reached Go immediately before this tab closed.
  // Recover its original idempotency receipt before considering another attempt.
  if ((clean.canvasProjectId || clean.id.startsWith('studio-')) && ['image','video'].includes(clean.mediaType || '')
    && isImageTaskActive(clean.status) && !clean.taskId && !clean.resultUrl) {
    return { ...clean, submissionRecoveryRequired: true, failReason: '正在核对画布原任务，请勿重复生成' };
  }
  // A missing local input cannot be resubmitted with the original operation ID.
  if (failMissingMedia && isImageTaskActive(clean.status) && !clean.submissionRecoveryRequired && !clean.taskId && (clean.useReferenceImage || clean.referenceMediaMissing || clean.referenceAudioUrls?.length)
    && (clean.referenceMediaMissing || (!clean.referenceImageUrl && !clean.referenceImages?.length && !clean.referenceAudioUrls?.length && !clean.images?.length && !clean.productImageUrl && !clean.sourceImageUrl && !clean.firstFrameImage && !clean.lastFrameImage))) {
    return { ...clean, status: 'FAILURE', failReason: '参考素材未恢复，请重新上传后再次生成' };
  }
  return clean;
}

function readStoredSnapshot(): DrawingSnapshot {
  let sessions: ChatSession[] = [];
  let currentId = 'session-default';
  let tasks: GenerationTask[] = [];
  let hasStoredSessions = false;
  if (typeof window !== 'undefined') {
    try {
      const saved = localStorage.getItem(SNAPSHOT_KEY);
      if (saved) {
        const snapshot = normalizeDrawingSnapshot(JSON.parse(saved));
        if (snapshot) return snapshot;
      }
      const rawSessions = localStorage.getItem('drawing_sessions');
      const rawTasks = localStorage.getItem('drawing_all_generations');
      const savedId = localStorage.getItem('drawing_current_session_id');
      if (rawSessions) {
        const parsed = JSON.parse(rawSessions);
        if (Array.isArray(parsed)) { sessions = parsed; hasStoredSessions = true; }
      }
      if (rawTasks) {
        const parsed = JSON.parse(rawTasks);
        if (Array.isArray(parsed)) tasks = parsed;
      }
      if (savedId && sessions.some(session => session.id === savedId)) currentId = savedId;
      else if (sessions.length) currentId = sessions[0].id;
    } catch { /* preserve the last valid in-memory state */ }
  }
  if (!sessions.length && !hasStoredSessions) {
    sessions = [{ id: currentId, title: '未命名对话', createdAt: Date.now(), tasks: [] }];
  }
  return normalizeDrawingSnapshot({ sessions, currentId, tasks, updatedAt: 0 })!;
}

export function storageError(message = '对话历史保存失败，请检查本地存储空间；当前内容仍保留在页面中') {
  window.dispatchEvent(new CustomEvent('beike:generation-storage-error', {
    detail: message,
  }));
}

export function flushDrawingStateToStorage(required = false, receipt?: { id: string; turnId: string }) {
  if (!latestSnapshot) return;
  const snapshot = creationHistorySnapshot(latestSnapshot);
  const base = flushedLocalSnapshot || snapshot;
  const lightweight = creationHistorySnapshot(mergeDrawingSnapshots(lightSnapshot(base), lightSnapshot(snapshot), readStoredSnapshot()));

  let cached = false;
  try {
    // One write commits sessions, current selection and task IDs together.
    if (receipt && ![...lightweight.tasks, ...lightweight.sessions.flatMap(session => session.tasks)]
      .some(task => task.id === receipt.id && task.taskId === receipt.turnId)) throw new Error('missing receipt');
    const encoded = JSON.stringify(lightweight);
    localStorage.setItem(SNAPSHOT_KEY, encoded);
    if (required && localStorage.getItem(SNAPSHOT_KEY) !== encoded) throw new Error('write not confirmed');
    cached = true;
    flushedLocalSnapshot = snapshot;
  } catch {
    if (required) throw new Error('无法保存生成任务与回执，已阻止提交。请检查浏览器存储空间');
  }
  if (saveDrawingTimer) clearTimeout(saveDrawingTimer);
  saveDrawingTimer = null;
  if (cached) {
    try { LEGACY_KEYS.forEach(key => localStorage.removeItem(key)); } catch { /* The new snapshot already committed. */ }
  }
  if (hasDrawingArchive()) void saveDrawingArchive(snapshot, base).then(() => {
    if (!flushedLocalSnapshot || flushedLocalSnapshot.updatedAt < snapshot.updatedAt) flushedLocalSnapshot = snapshot;
  }).catch(() => storageError(cached
    ? '参考素材归档失败，请暂时保留当前页面，刷新后可能需要重新上传素材' : undefined));
  else if (!cached) storageError();
}

function lightSnapshot(snapshot: DrawingSnapshot): DrawingSnapshot {
  return {
    ...snapshot,
    tasks: snapshot.tasks.filter(t => !isGenerationDeleted(t.id, t.taskId, t.resultUrl, t.dbId)).map(sanitizeTaskForStorage),
    sessions: snapshot.sessions.filter(s => !isSessionDeleted(s.id)).map(session => ({
      ...session,
      tasks: (session.tasks || []).filter(t => !isGenerationDeleted(t.id, t.taskId, t.resultUrl, t.dbId)).map(sanitizeTaskForStorage)
    })),
  };
}

export function persistDrawingStateToStorage(
  allGens?: GenerationTask[],
  sessions?: ChatSession[],
  currentId?: string,
  options?: { force?: boolean; immediate?: boolean; required?: boolean; receipt?: { id: string; turnId: string }; removeTaskIds?: ReadonlySet<string>; deletedTaskId?: string; deletedAgentTurn?: DeletedAgentTurn; deletedSessionId?: string; batchReceipt?: GenerationBatchReceipt },
) {
  if (typeof window === 'undefined') return;
  if (!isProjectAutosaveEnabled() && !options?.force) return;
  const previous = latestSnapshot || readStoredSnapshot();
  const incoming = new Map(allGens?.map(task => [task.id, task]));
  const tasks = previous.tasks.filter(task => !incoming.has(task.id)
    && !options?.removeTaskIds?.has(task.id)
    && !isGenerationDeleted(task.id, task.taskId, task.resultUrl, task.dbId));
  const snapshot: DrawingSnapshot = {
    ...previous,
    tasks: [...(allGens ?? []), ...tasks],
    sessions: sessions ?? previous.sessions,
    currentId: currentId ?? previous.currentId,
    updatedAt: Math.max(Date.now(), previous.updatedAt + 1),
    ...(options?.deletedTaskId ? { deletedTaskIds: [...new Set([...(previous.deletedTaskIds || []), options.deletedTaskId])] } : {}),
    ...(options?.deletedAgentTurn ? { deletedAgentTurns: [...(previous.deletedAgentTurns || []), options.deletedAgentTurn] } : {}),
    ...(options?.deletedSessionId ? { deletedSessionIds: [...new Set([...(previous.deletedSessionIds || []), options.deletedSessionId])] } : {}),
  };
  if (options?.batchReceipt || options?.required || options?.receipt) {
    if (options.batchReceipt) snapshot.batchReceipts = [...(previous.batchReceipts || []), options.batchReceipt];
    const before = latestSnapshot;
    latestSnapshot = snapshot;
    try { flushDrawingStateToStorage(true, options.receipt); }
    catch (error) { latestSnapshot = before; throw error; }
    return;
  }
  latestSnapshot = snapshot;
  if (saveDrawingTimer) clearTimeout(saveDrawingTimer);
  if (options?.force || options?.immediate) flushDrawingStateToStorage();
  else saveDrawingTimer = setTimeout(flushDrawingStateToStorage, 150);
}

function drawingState(snapshot: DrawingSnapshot, sanitize: boolean, failMissingMedia = true) {
  const prepare = (task: GenerationTask) => sanitizeTaskForStartup(task, sanitize, failMissingMedia);
  const valid = (task: GenerationTask) => !snapshot.deletedTaskIds?.includes(task.id)
    && !(task.sessionId && (snapshot.deletedSessionIds?.includes(task.sessionId) || isSessionDeleted(task.sessionId)))
    && !isGenerationDeleted(task.id, task.taskId, task.resultUrl, task.dbId);
  const history = restoreCreationConversations({ ...snapshot, tasks: snapshot.tasks.filter(valid) }, Date.now());
  const sessions = history.sessions
    .filter(session => !snapshot.deletedSessionIds?.includes(session.id) && !isSessionDeleted(session.id))
    .map(session => ({
      ...session, tasks: (session.tasks || []).filter(valid).map(prepare),
    }));
  const map = new Map<string, GenerationTask>();
  [...history.tasks, ...sessions.flatMap(session => session.tasks)].filter(valid).forEach(task => {
    const key = task.id || task.taskId;
    if (key && !map.has(key)) map.set(key, prepare(task));
  });
  const tasks = [...map.values()].sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0));
  const currentId = sessions.some(session => session.id === snapshot.currentId)
    ? snapshot.currentId : sessions[0]?.id || 'session-default';
  return { sessions, currentId, tasks: retainGenerationTasks(tasks, STARTUP_TASK_SUMMARY_COUNT),
    ...(snapshot.deletedSessionIds ? { deletedSessionIds: snapshot.deletedSessionIds } : {}),
    ...(snapshot.deletedTaskIds ? { deletedTaskIds: snapshot.deletedTaskIds } : {}) };
}

export function getStoredDrawingSessions() {
  loadGenerationTombstones();
  unverifiedArchiveTaskIds = new Set();
  latestSnapshot = readStoredSnapshot();
  flushedLocalSnapshot = latestSnapshot;
  if (!hasDrawingArchive()) return adoptDrawingView(latestSnapshot, true);
  return drawingState(latestSnapshot, true, !hasDrawingArchive());
}

/** Hydration failures are a local view, not edits that should terminate another tab's task. */
function adoptDrawingView(snapshot: DrawingSnapshot, sanitize: boolean) {
  const prepare = (task: GenerationTask) => sanitizeTaskForStartup(task, sanitize);
  latestSnapshot = {
    ...snapshot,
    tasks: snapshot.tasks.map(prepare),
    sessions: snapshot.sessions.map(session => ({ ...session, tasks: session.tasks.map(prepare) })),
  };
  flushedLocalSnapshot = latestSnapshot;
  return drawingState(latestSnapshot, false);
}

export async function restoreDrawingArchive() {
  const original = latestSnapshot;
  if (!original) return null;
  let readFailed = false;
  const archive = await readDrawingArchive(0).catch(() => {
    readFailed = true;
    return null;
  });
  // Do not replace a new session or task created while the archive was loading.
  if (latestSnapshot !== original) {
    revokeSnapshotBlobUrls(archive);
    return null;
  }
  loadGenerationTombstones();
  const shared = readStoredSnapshot();
  const local = shared.updatedAt >= original.updatedAt ? restoreDrawingReceipts(shared, original) : restoreDrawingReceipts(original, shared);
  if (readFailed) {
    unverifiedArchiveTaskIds = new Set([...local.tasks, ...local.sessions.flatMap(session => session.tasks)]
      .filter(task => !task.taskId && !task.agentTurn?.turnId).map(task => task.id));
  }
  const restored = archive && archive.updatedAt >= local.updatedAt
    ? restoreDrawingReceipts(archive, local) : archive ? restoreDrawingReceipts(restoreArchivedMedia(local, archive), archive) : local;
  if (archive) {
    const retainedBlobs = new Set<string>();
    const markRetained = (url: string) => {
      if (url.startsWith('blob:')) retainedBlobs.add(url);
      return url;
    };
    restored.tasks.forEach(task => mapTaskMedia(task, markRetained));
    restored.sessions.forEach(session => session.tasks.forEach(task => mapTaskMedia(task, markRetained)));
    const releaseUnused = (url: string) => {
      if (url.startsWith('blob:') && !retainedBlobs.has(url)) unregisterRefMedia(url);
      return url;
    };
    archive.tasks.forEach(task => mapTaskMedia(task, releaseUnused));
    archive.sessions.forEach(session => session.tasks.forEach(task => mapTaskMedia(task, releaseUnused)));
  }
  return adoptDrawingView(restored, readFailed);
}

export const isDrawingHistoryReady = () => !hasDrawingArchive();
export function attachDrawingPageLifecycle(): () => void {
  const flush = () => { if (saveDrawingTimer) flushDrawingStateToStorage(); };
  window.addEventListener('pagehide', flush);
  return () => { flush(); window.removeEventListener('pagehide', flush); };
}
