import { creationHistorySnapshot, type DeletedAgentTurn, type DrawingSnapshot } from '../agentHistory';
import { openDB } from 'idb';
import type { ChatSession, GenerationTask } from '@client/store/appStoreTypes';
import { registerRefMedia, resolveRefMediaFile, unregisterRefMedia } from '@client/shared/media/refMediaRegistry';

export type { DrawingSnapshot };

export const generationDeletedKeys = new Set<string>();
export const GENERATION_TOMBSTONE_KEY = 'drawing_deleted_keys';

export function isSessionDeleted(sessionId?: string | null): boolean {
  return Boolean(sessionId && generationDeletedKeys.has(`session:${sessionId}`));
}

export function markSessionDeleted(sessionId?: string | null) {
  if (!sessionId) return;
  loadGenerationTombstones();
  generationDeletedKeys.add(`session:${sessionId}`);
  persistGenerationTombstones();
}

export function isGenerationDeleted(
  id?: string | null,
  taskId?: string | null,
  resultUrl?: string | null,
  dbId?: string | null,
): boolean {
  return [id, dbId].some(k => k && generationDeletedKeys.has(`record:${k}`))
    || [id, taskId, resultUrl, dbId].some(k => k && generationDeletedKeys.has(k));
}

export function loadGenerationTombstones() {
  if (typeof window === 'undefined') return;
  try {
    const rawLocal = localStorage.getItem(GENERATION_TOMBSTONE_KEY);
    const rawSession = sessionStorage.getItem(GENERATION_TOMBSTONE_KEY);
    const raw = rawLocal || rawSession;
    if (!raw) return;
    const arr = JSON.parse(raw);
    if (Array.isArray(arr)) arr.forEach((k: string) => k && generationDeletedKeys.add(k));
  } catch {}
}

export function persistGenerationTombstones() {
  if (typeof window === 'undefined') return;
  try {
    const payload = JSON.stringify(Array.from(generationDeletedKeys).slice(-400));
    localStorage.setItem(GENERATION_TOMBSTONE_KEY, payload);
    sessionStorage.setItem(GENERATION_TOMBSTONE_KEY, payload);
  } catch {}
}

export function markGenerationDeleted(ids: string[], urls?: string[], options?: { recordIdentity?: boolean }) {
  loadGenerationTombstones();
  (ids || []).filter(Boolean).forEach(k => generationDeletedKeys.add(options?.recordIdentity ? `record:${k}` : k));
  (urls || []).filter(Boolean).forEach((k) => generationDeletedKeys.add(k));
  persistGenerationTombstones();
}

function changedFields<T extends object>(base: T, next: T, remote: T, skip: Array<keyof T> = []): T {
  const merged = { ...remote };
  for (const key of new Set([...Object.keys(base), ...Object.keys(next)])) {
    const field = key as keyof T;
    if (skip.includes(field) || base[field] === next[field]) continue;
    if (JSON.stringify(base[field]) !== JSON.stringify(next[field])) merged[field] = next[field];
  }
  return merged;
}

/** Apply only this tab's edits; unseen additions survive and remote deletions cannot be resurrected. */
function mergeRows<T extends { id: string }>(base: T[], next: T[], remote: T[], merge: (base: T, next: T, remote: T) => T): T[] {
  const before = new Map(base.map(row => [row.id, row]));
  const after = new Map(next.map(row => [row.id, row]));
  const saved = new Set(remote.map(row => row.id));
  const rows: T[] = [];
  for (const row of remote) {
    const local = after.get(row.id);
    const previous = before.get(row.id);
    if (local) rows.push(previous ? merge(previous, local, row) : { ...row, ...local });
    else if (!previous) rows.push(row);
  }
  for (const row of next) if (!saved.has(row.id) && !before.has(row.id)) rows.push(row);
  return rows;
}

function agentReceipt(task: GenerationTask) {
  return (task.mediaType === 'agent' || task.id.startsWith('agent-task-')) ? task.agentTurn?.turnId || task.taskId : undefined;
}

function agentReceiptRank(task: GenerationTask) {
  if (task.submissionRecoveryRequired) return 0;
  return task.status === 'SUCCESS' ? 2 : task.status === 'FAILURE' ? 1 : 0;
}

function mergeAgentReceipt(task: GenerationTask, supplemental: GenerationTask, localStatus = task): GenerationTask {
  const receipt = agentReceipt(supplemental);
  const existing = agentReceipt(task);
  if (!receipt || (existing && (existing !== receipt || agentReceiptRank(localStatus) >= agentReceiptRank(supplemental)))) return task;
  const { taskId, agentTurn, status, progress, failReason, submissionRecoveryRequired, usageScope, model, modelRouteKey, agentInput, agentUploadedRefs } = supplemental;
  return {
    ...task, taskId, agentTurn, status, progress, failReason, submissionRecoveryRequired, usageScope, model, modelRouteKey, agentInput, agentUploadedRefs,
    ...(!supplemental.referenceMediaMissing && supplemental.referenceImages
      ? { referenceImages: supplemental.referenceImages, referenceMediaMissing: false } : {}),
  };
}

function mergeTask(base: GenerationTask, next: GenerationTask, remote: GenerationTask): GenerationTask {
  const merged = mergeAgentReceipt(changedFields(base, next, remote), remote, next);
  if (remote.status === 'SUCCESS' && remote.resultUrl) {
    // Late progress/query patches must not revive recovery on an already completed receipt.
    const resultUrl = merged.status === 'SUCCESS' && merged.resultUrl ? merged.resultUrl : remote.resultUrl;
    return { ...merged, status: 'SUCCESS', resultUrl, progress: '100%', failReason: undefined, submissionRecoveryRequired: false };
  }
  return merged;
}

function mergeSession(base: ChatSession, next: ChatSession, remote: ChatSession): ChatSession {
  return { ...changedFields(base, next, remote, ['tasks']), tasks: mergeRows(base.tasks, next.tasks, remote.tasks, mergeTask) };
}

function mergeDeletedAgentTurns(first: DrawingSnapshot, second: DrawingSnapshot) {
  const turns = new Map([...(first.deletedAgentTurns || []), ...(second.deletedAgentTurns || [])].map(turn => [turn.id, turn]));
  return turns.size ? { deletedAgentTurns: [...turns.values()] } : {};
}

export function mergeDrawingSnapshots(base: DrawingSnapshot, next: DrawingSnapshot, remote: DrawingSnapshot): DrawingSnapshot {
  const deleted = new Set([...(remote.deletedTaskIds || []), ...(next.deletedTaskIds || [])]);
  const deletedSessions = new Set([...(remote.deletedSessionIds || []), ...(next.deletedSessionIds || [])]);
  const visible = (task: GenerationTask) => !deleted.has(task.id) && !(task.sessionId && deletedSessions.has(task.sessionId))
    && !isGenerationDeleted(task.id, task.taskId, task.resultUrl, task.dbId);
  const rawSessions = mergeRows(base.sessions, next.sessions, remote.sessions, mergeSession);
  const sessions = rawSessions
    .filter((session) => !deletedSessions.has(session.id) && !isSessionDeleted(session.id))
    .map(session => ({ ...session, tasks: session.tasks.filter(visible) }))
    .sort((a, b) => Number(Boolean(b.isPinned)) - Number(Boolean(a.isPinned)) || b.createdAt - a.createdAt);
  const rawTasks = mergeRows(base.tasks, next.tasks, remote.tasks, mergeTask);
  const tasks = rawTasks.filter(visible);
  const selected = base.currentId !== next.currentId ? next.currentId : remote.currentId;
  const batchReceipts = new Map([...(remote.batchReceipts || []), ...(next.batchReceipts || [])]
    .map(receipt => [receipt.batchId, receipt]));
  return {
    sessions,
    tasks,
    currentId: sessions.some(session => session.id === selected) ? selected : sessions[0]?.id || 'session-default',
    updatedAt: Math.max(next.updatedAt, remote.updatedAt + 1),
    ...(batchReceipts.size ? { batchReceipts: [...batchReceipts.values()] } : {}),
    ...(deleted.size ? { deletedTaskIds: [...deleted] } : {}),
    ...(deletedSessions.size ? { deletedSessionIds: [...deletedSessions] } : {}),
    ...mergeDeletedAgentTurns(remote, next),
  };
}

const MEDIA_FIELDS = ['resultUrl', 'productImageUrl', 'referenceImageUrl', 'sourceImageUrl', 'firstFrameImage', 'lastFrameImage'] as const;
const MEDIA_ARRAY_FIELDS = ['referenceImages', 'referenceVideoUrls', 'referenceAudioUrls', 'images'] as const;
type Archive = { snapshot: DrawingSnapshot; files: Array<[string, File]> };

function storedObject(value: unknown): Record<string, unknown> | undefined {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
    ? value as Record<string, unknown> : undefined;
}

export function normalizeDrawingSnapshot(value: unknown): DrawingSnapshot | null {
  const snapshot = storedObject(value);
  if (!snapshot || !Array.isArray(snapshot.tasks) || !Array.isArray(snapshot.sessions)) return null;
  const tasks = (rows: unknown[]): GenerationTask[] => rows.flatMap(raw => {
    const row = storedObject(raw);
    if (!row || typeof row.id !== 'string' || !row.id) return [];
    const task = { ...row } as unknown as GenerationTask;
    for (const field of MEDIA_FIELDS) if (typeof task[field] !== 'string') delete task[field];
    for (const field of MEDIA_ARRAY_FIELDS) {
      const values = row[field];
      task[field] = Array.isArray(values) ? values.filter((url): url is string => typeof url === 'string') : undefined;
    }
    return [task];
  });
  return {
    tasks: tasks(snapshot.tasks),
    sessions: snapshot.sessions.flatMap(raw => {
      const row = storedObject(raw);
      if (!row || typeof row.id !== 'string' || !row.id) return [];
      return [{ ...row, title: typeof row.title === 'string' ? row.title : '未命名对话',
        tasks: Array.isArray(row.tasks) ? tasks(row.tasks) : [] } as ChatSession];
    }),
    currentId: typeof snapshot.currentId === 'string' ? snapshot.currentId : 'session-default',
    updatedAt: typeof snapshot.updatedAt === 'number' && Number.isFinite(snapshot.updatedAt) ? snapshot.updatedAt : 0,
    ...(Array.isArray(snapshot.batchReceipts) ? { batchReceipts: snapshot.batchReceipts } : {}),
    ...(Array.isArray(snapshot.deletedTaskIds) ? {
      deletedTaskIds: snapshot.deletedTaskIds.filter((id): id is string => typeof id === 'string' && Boolean(id)),
    } : {}),
    ...(Array.isArray(snapshot.deletedSessionIds) ? {
      deletedSessionIds: snapshot.deletedSessionIds.filter((id): id is string => typeof id === 'string' && Boolean(id)),
    } : {}),
    ...(Array.isArray(snapshot.deletedAgentTurns) ? {
      deletedAgentTurns: snapshot.deletedAgentTurns.filter((turn): turn is DeletedAgentTurn => {
        const row = storedObject(turn);
        const historyWindow = storedObject(row?.historyWindow);
        return Boolean(row && typeof row.id === 'string' && typeof row.originId === 'string' && typeof row.sessionId === 'string'
          && typeof row.createdAt === 'number' && Number.isFinite(row.createdAt) && typeof row.deletedAt === 'number' && Number.isFinite(row.deletedAt)
          && (row.attemptCreatedAt === undefined || (typeof row.attemptCreatedAt === 'number' && Number.isFinite(row.attemptCreatedAt)))
          && (row.wasHistorical === undefined || typeof row.wasHistorical === 'boolean')
          && (row.historyWindow === undefined || (typeof historyWindow?.hasReply === 'boolean'
            && Array.isArray(historyWindow.attachments) && historyWindow.attachments.every((item: unknown) => {
              const attachment = storedObject(item);
              return attachment && ['image', 'video', 'document'].includes(String(attachment.type))
                && (attachment.name === undefined || typeof attachment.name === 'string');
            }))));
      }),
    } : {}),
  };
}

export function revokeSnapshotBlobUrls(snapshot: Pick<DrawingSnapshot, 'tasks' | 'sessions'> | null | undefined): void {
  if (!snapshot) return;
  const seen = new Set<string>();
  const revoke = (url: string) => {
    if (url.startsWith('blob:') && !seen.has(url)) {
      seen.add(url);
      unregisterRefMedia(url);
      URL.revokeObjectURL(url);
    }
    return url;
  };
  snapshot.tasks.forEach(task => mapTaskMedia(task, revoke));
  snapshot.sessions.forEach(session => session.tasks.forEach(task => mapTaskMedia(task, revoke)));
}
const database = () => openDB('beike-generation-history', 1, {
  upgrade(db) { db.createObjectStore('snapshots'); },
});
type PendingWrite = {
  snapshot: DrawingSnapshot;
  base?: DrawingSnapshot;
  waiters: Array<{ resolve: () => void; reject: (error: unknown) => void }>;
};
let pendingWrite: PendingWrite | null = null;
let writing = false;

export function hasDrawingArchive(): boolean {
  return typeof indexedDB !== 'undefined';
}

export function mapTaskMedia(task: GenerationTask, map: (url: string) => string | undefined): GenerationTask {
  const next = { ...task };
  for (const field of MEDIA_FIELDS) {
    if (task[field]) next[field] = map(task[field]);
  }
  for (const field of MEDIA_ARRAY_FIELDS) {
    if (task[field]) next[field] = task[field].map(map).filter((url): url is string => Boolean(url));
  }
  return next;
}

async function writeArchive(snapshot: DrawingSnapshot, base?: DrawingSnapshot): Promise<void> {
  const files = new Map<string, File>();
  const collect = (url: string) => {
    const file = resolveRefMediaFile(url);
    if (file && url.startsWith('blob:')) files.set(url, file);
    return url;
  };
  snapshot.tasks.forEach(task => mapTaskMedia(task, collect));
  snapshot.sessions.forEach(session => session.tasks.forEach(task => mapTaskMedia(task, collect)));
  const db = await database();
  try {
    // A read/write transaction serializes writers from every tab, including simultaneous cache writes.
    const tx = db.transaction('snapshots', 'readwrite');
    const saved = await tx.store.get('current') as Archive | undefined;
    const savedSnapshot = normalizeDrawingSnapshot(saved?.snapshot);
    const merged = creationHistorySnapshot(base && savedSnapshot ? mergeDrawingSnapshots(base, snapshot, savedSnapshot) : snapshot);
    const available = new Map([...(saved?.files || []), ...files]);
    const needed = new Set<string>();
    const collectNeeded = (url: string) => { needed.add(url); return url; };
    merged.tasks.forEach(task => mapTaskMedia(task, collectNeeded));
    merged.sessions.forEach(session => session.tasks.forEach(task => mapTaskMedia(task, collectNeeded)));
    await tx.store.put({ snapshot: merged, files: [...available].filter(([url]) => needed.has(url)) } satisfies Archive, 'current');
    await tx.done;
  } finally { db.close(); }
}

async function drainArchiveWrites() {
  if (writing) return;
  writing = true;
  try {
    while (pendingWrite) {
      const current = pendingWrite;
      pendingWrite = null;
      try {
        await writeArchive(current.snapshot, current.base);
        current.waiters.forEach(waiter => waiter.resolve());
      } catch (error) { current.waiters.forEach(waiter => waiter.reject(error)); }
    }
  } finally { writing = false; }
}

/** Coalesce waiting edits into one archive write; the earliest base retains all intervening changes. */
export function saveDrawingArchive(snapshot: DrawingSnapshot, base?: DrawingSnapshot): Promise<void> {
  if (!hasDrawingArchive()) return Promise.reject(new Error('当前浏览器不支持本地历史归档'));
  return new Promise((resolve, reject) => {
    if (pendingWrite) {
      pendingWrite.snapshot = snapshot;
      pendingWrite.waiters.push({ resolve, reject });
    } else pendingWrite = { snapshot, base, waiters: [{ resolve, reject }] };
    queueMicrotask(() => { void drainArchiveWrites(); });
  });
}

const MAX_HYDRATED_ARCHIVE_FILES = 32;

function selectHydratableArchiveUrls(snapshot: DrawingSnapshot, archivedFiles: Map<string, File>): string[] {
  const selected: string[] = [];
  const seen = new Set<string>();
  const considerTask = (task: GenerationTask) => {
    mapTaskMedia(task, (url) => {
      if (selected.length < MAX_HYDRATED_ARCHIVE_FILES && !seen.has(url) && archivedFiles.has(url)) {
        seen.add(url);
        selected.push(url);
      }
      return url;
    });
  };
  const currentSession = snapshot.sessions.find(session => session.id === snapshot.currentId);
  const allTasks = [...snapshot.tasks, ...snapshot.sessions.flatMap(session => session.tasks)];
  allTasks.filter(task => task.status === 'IN_PROGRESS').forEach(considerTask);
  currentSession?.tasks.slice().sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0)).forEach(considerTask);
  allTasks.slice().sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0)).forEach(considerTask);
  return selected;
}

export async function readDrawingArchive(minUpdatedAt: number): Promise<DrawingSnapshot | null> {
  if (!hasDrawingArchive()) return null;
  const db = await database();
  let archive: Archive | undefined;
  try { archive = await db.get('snapshots', 'current'); } finally { db.close(); }
  const snapshot = normalizeDrawingSnapshot(archive?.snapshot);
  if (!archive || !snapshot || snapshot.updatedAt < minUpdatedAt) return null;
  const archivedFiles = new Map(archive.files);
  const urls = new Map<string, string>();
  for (const previousUrl of selectHydratableArchiveUrls(snapshot, archivedFiles)) {
    const file = archivedFiles.get(previousUrl);
    if (!file) continue;
    const url = URL.createObjectURL(file);
    registerRefMedia(url, file);
    urls.set(previousUrl, url);
  }
  const restore = (task: GenerationTask) => {
    const inputs = [task.referenceImageUrl, task.productImageUrl, task.sourceImageUrl, task.firstFrameImage, task.lastFrameImage, ...(task.referenceImages || []), ...(task.referenceAudioUrls || []), ...(task.images || [])];
    const referenceMediaMissing = task.referenceMediaMissing || inputs.some(url => url?.startsWith('blob:') && !urls.has(url));
    return { ...mapTaskMedia(task, url => urls.get(url) || (url.startsWith('blob:') ? undefined : url)), referenceMediaMissing };
  };
  return {
    ...snapshot,
    tasks: snapshot.tasks.map(restore),
    sessions: snapshot.sessions.map(session => ({ ...session, tasks: session.tasks.map(restore) })),
  };
}

/** A newer lightweight snapshot owns state; an older archive can still supply its unchanged task media. */
export function restoreArchivedMedia(snapshot: DrawingSnapshot, archive: DrawingSnapshot): DrawingSnapshot {
  const archivedTasks = new Map([...archive.tasks, ...archive.sessions.flatMap(session => session.tasks)].map(task => [task.id, task]));
  const restore = (task: GenerationTask) => {
    const archived = archivedTasks.get(task.id);
    if (!archived || archived.prompt !== task.prompt || archived.model !== task.model || archived.useReferenceImage !== task.useReferenceImage) return task;
    const next = { ...task };
    for (const field of MEDIA_FIELDS) if ((!next[field] || next[field]?.startsWith('blob:')) && archived[field]) next[field] = archived[field];
    // Attempts have immutable input IDs. Restore the full slot order when the light cache omitted local media.
    for (const field of MEDIA_ARRAY_FIELDS) {
      if ((archived[field]?.length || 0) > (next[field]?.length || 0)) next[field] = archived[field];
    }
    if (next.agentUploadedRefs && next.referenceImages && next.referenceImages === archived.referenceImages) {
      const references = [...next.referenceImages];
      for (const [index, url] of Object.entries(next.agentUploadedRefs)) {
        const slot = Number(index);
        if (Number.isInteger(slot) && slot >= 0 && slot < references.length) references[slot] = url;
      }
      next.referenceImages = references;
    }
    next.referenceMediaMissing = archived.referenceMediaMissing;
    return next;
  };
  return { ...snapshot, tasks: snapshot.tasks.map(restore), sessions: snapshot.sessions.map(session => ({ ...session, tasks: session.tasks.map(restore) })) };
}

/** An archive can advance through an unrelated edit while missing an already committed Agent receipt. */
export function restoreDrawingReceipts(preferred: DrawingSnapshot, supplemental: DrawingSnapshot): DrawingSnapshot {
  const deleted = new Set([...(preferred.deletedTaskIds || []), ...(supplemental.deletedTaskIds || [])]);
  const deletedSessions = new Set([...(preferred.deletedSessionIds || []), ...(supplemental.deletedSessionIds || [])]);
  const sessionVisible = (id?: string) => !id || (!deletedSessions.has(id) && !isSessionDeleted(id));
  const visible = (task: GenerationTask) => !deleted.has(task.id) && sessionVisible(task.sessionId)
    && !isGenerationDeleted(task.id, task.taskId, task.resultUrl, task.dbId);
  const receipts = new Map([...supplemental.sessions.flatMap(session => session.tasks), ...supplemental.tasks]
    .filter(task => agentReceipt(task) && visible(task))
    .map(task => [task.id, task]));
  const mergeRows = (rows: GenerationTask[], eligible: GenerationTask[]) => {
    const existing = new Set(rows.map(task => task.id));
    const restored = rows.filter(visible).map(task => {
      const supplementalTask = receipts.get(task.id);
      return supplementalTask ? mergeAgentReceipt(task, supplementalTask) : task;
    });
    return [...restored, ...eligible.filter(task => !existing.has(task.id))];
  };
  const sessions = preferred.sessions.filter(session => sessionVisible(session.id)).map(session => ({
    ...session, tasks: mergeRows(session.tasks, [...receipts.values()].filter(task => task.sessionId === session.id)),
  }));
  const sessionIds = new Set(sessions.map(session => session.id));
  for (const session of supplemental.sessions) {
    if (sessionIds.has(session.id) || !sessionVisible(session.id)) continue;
    const tasks = [...receipts.values()].filter(task => task.sessionId === session.id);
    if (tasks.length) sessions.push({ ...session, tasks });
  }
  return {
    ...preferred, sessions, tasks: mergeRows(preferred.tasks, [...receipts.values()]),
    ...(deleted.size ? { deletedTaskIds: [...deleted] } : {}),
    ...(deletedSessions.size ? { deletedSessionIds: [...deletedSessions] } : {}),
    ...mergeDeletedAgentTurns(supplemental, preferred),
  };
}
