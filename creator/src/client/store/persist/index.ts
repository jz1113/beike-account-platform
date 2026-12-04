import { apiRequest } from '@client/shared/api/apiRequest';
import type {
  AssistantMessage,
  AssistantSession,
  MediaAttachment,
} from '@client/store/appStoreTypes';
import { isProjectAutosaveEnabled } from '@client/shared/media/idbMediaCache';
import { formatUserError } from '@shared/domain/models/upstreamErrors';
import { normalizeAssistantSessions } from './assistantValidation';
import { openDB } from 'idb';

// A delayed snapshot must finish before a newer snapshot or deletion reaches the server.
let mutationQueue: Promise<unknown> = Promise.resolve();
function enqueueMutation<T>(run: () => Promise<T>): Promise<T> {
  const result = mutationQueue.then(run, run);
  mutationQueue = result.catch(() => undefined);
  return result;
}

function assistantSessionLock(id: string) {
  return `beike:assistant-session:${id}`;
}

type SessionOperationResult = 'done' | 'deleted';

export async function runAssistantSessionOperation(
  id: string, run: (signal: AbortSignal) => void | Promise<void>, signal?: AbortSignal,
): Promise<SessionOperationResult> {
  if (isAssistantSessionDeleted(id)) return 'deleted';
  const timeoutMs = 20_000;
  const expiresAt = Date.now() + timeoutMs;
  const deadline = AbortSignal.timeout(timeoutMs);
  const operationSignal = signal ? AbortSignal.any([signal, deadline]) : deadline;
  const path = '/api/assistant/threads/{threadId}/operation';
  const bytes = crypto.getRandomValues(new Uint8Array(18));
  const token = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('');
  const request = { pathParams: { threadId: id }, headers: { 'X-Assistant-Operation': token } };
  let release = false;
  try {
    release = true;
    const response = await apiRequest('POST', path, { ...request, signal: operationSignal });
    if (response.status === 410) {
      release = false;
      void markAssistantSessionDeleted(id);
      return 'deleted';
    }
    if (!response.ok || (await response.json()).success !== true) throw new Error('暂时无法确认原会话状态');
    operationSignal.throwIfAborted();
    if (Date.now() >= expiresAt) throw new Error('会话操作已超时，请重试');
    if (isAssistantSessionDeleted(id)) return 'deleted';
    await run(operationSignal);
    return 'done';
  } finally {
    if (release) await apiRequest('DELETE', path, { ...request, keepalive: true, signal: AbortSignal.timeout(3_000) }).catch(() => undefined);
  }
}

export async function runAssistantSessionAction(
  id: string, run: (signal: AbortSignal) => void | Promise<void>, signal?: AbortSignal,
): Promise<SessionOperationResult | 'busy'> {
  const locks = typeof navigator === 'undefined' ? undefined : navigator.locks;
  if (!locks) return 'busy';
  return locks.request(assistantSessionLock(id), { ifAvailable: true }, lock =>
    lock ? runAssistantSessionOperation(id, run, signal) : 'busy');
}

export async function deleteAssistantSessionRemote(id: string): Promise<{ success: boolean; error?: string; unauthorized?: boolean }> {
  try {
    const remove = () => enqueueMutation(async () => {
      const res = await apiRequest('DELETE', '/api/assistant/sessions', { search: `id=${encodeURIComponent(id)}`, signal: AbortSignal.timeout(30_000) });
      const data = await res.json().catch(() => ({}));
      if (!res.ok || data?.success !== true) {
        return { success: false, error: data?.error || `删除失败 (HTTP ${res.status})`, ...(res.status === 401 ? { unauthorized: true } : {}) };
      }
      return { success: true };
    });
    const locks = typeof navigator === 'undefined' ? undefined : navigator.locks;
    return await (locks ? locks.request(assistantSessionLock(id), remove) : remove());
  } catch (e: unknown) {
    return { success: false, error: formatUserError(e, '删除请求失败') };
  }
}

export async function putAssistantSessionsRemote(sessions: AssistantSession[], currentId?: string): Promise<void> {
  await enqueueMutation(async () => {
    // Preserve full histories across API limits. A suffix chunk is merged into
    // the stored thread, and the whole save remains ahead of any queued deletion.
    const encoder = new TextEncoder();
    const maxBatchBytes = 40_000_000;
    let batch: AssistantSession[] = [];
    let batchBytes = 0;
    const flush = async () => {
      if (!batch.length) return;
      loadAssistantTombstones();
      const ids = new Set(batch.map(session => session.id).filter(id => !assistantDeletedIds.has(id)));
      if (ids.size) {
        const deleted = await withAssistantDeletionArchive(async db => {
          const store = db.transaction('sessions').store;
          const checked = await Promise.all([...ids].map(async id => await store.get(id) === true ? id : undefined));
          return checked.filter(id => id !== undefined);
        });
        deleted?.forEach(id => assistantDeletedIds.add(id));
      }
      const visible = batch.filter(session => !assistantDeletedIds.has(session.id));
      batch = [];
      batchBytes = 0;
      if (!visible.length) return;
      const res = await apiRequest('PUT', '/api/assistant/sessions', {
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ sessions: visible, currentId: currentId && !assistantDeletedIds.has(currentId) ? currentId : undefined }),
        signal: AbortSignal.timeout(30_000),
      });
      const data = await res.json().catch(() => null);
      if (!res.ok || data?.success !== true) throw new Error(data?.error || `保存对话失败 (HTTP ${res.status})`);
    };
    const add = async (session: AssistantSession) => {
      const bytes = encoder.encode(JSON.stringify(session)).byteLength;
      if (bytes > maxBatchBytes) throw new Error('单条消息内容过大，请减少附件后重试');
      if (batch.length >= 50 || batchBytes + bytes > maxBatchBytes) await flush();
      batch.push(session); batchBytes += bytes;
    };
    for (const session of sessions) {
      let messages: AssistantSession['messages'] = [];
      let bytes = 0;
      for (const message of session.messages) {
        const messageBytes = encoder.encode(JSON.stringify(message)).byteLength;
        if (messages.length >= 500 || (messages.length && bytes + messageBytes > maxBatchBytes - 10_000)) {
          await add({ ...session, messages }); messages = []; bytes = 0;
        }
        messages.push(message); bytes += messageBytes;
      }
      if (messages.length || !session.messages.length) await add({ ...session, messages });
    }
    await flush();
  });
}

export async function fetchAssistantSessionsRemote(signal?: AbortSignal): Promise<{ sessions: AssistantSession[]; deletedIds: string[] } | null> {
  const res = await apiRequest('GET', '/api/assistant/sessions', { cache: 'no-store', signal });
  if (!res.ok) return null;
  const data = await res.json().catch(() => null);
  if (!data?.success || !Array.isArray(data.sessions)) return null;
  const deletedIds = Array.isArray(data.deletedIds)
    ? data.deletedIds.filter((id: unknown): id is string => typeof id === 'string' && Boolean(id)) : [];
  return { sessions: data.sessions, deletedIds };
}

function sanitizeAssistantAttachment(a: MediaAttachment): MediaAttachment {
  const persistableUrl = (u?: string) => {
    if (!u || typeof u !== 'string') return undefined;
    if (u.startsWith('data:')) return undefined;
    if (u.startsWith('blob:')) return undefined;
    return u;
  };
  if (a.type === 'document') {
    const text = typeof a.extractedText === 'string' ? a.extractedText.slice(0, 80000) : undefined;
    return {
      type: 'document',
      name: a.name,
      size: a.size,
      mime: a.mime,
      extractedText: text,
      url: '',
      thumbnailUrl: undefined,
    };
  }
  const url = persistableUrl(a.url);
  const thumb = persistableUrl(a.thumbnailUrl);
  return {
    ...a,
    url: url || '',
    thumbnailUrl: thumb,
  };
}

export function sanitizeAssistantSessions(sessions: AssistantSession[]): AssistantSession[] {
  return (sessions || []).map((s) => ({
    ...s,
    messages: (s.messages || []).map((m) => ({
      ...m,
      attachments: m.attachments
        ?.map(sanitizeAssistantAttachment)
        .filter((a) =>
          (a.type === 'document' && Boolean(a.extractedText))
          || (a.type === 'video' && Boolean(a.url || a.thumbnailUrl))
          || (a.type === 'image' && Boolean(a.url))
        ),
    })),
  }));
}

let assistantPersistTimer: ReturnType<typeof setTimeout> | null = null;

export const assistantDeletedIds = new Set<string>();
const ASSISTANT_TOMBSTONE_KEY = 'ai_assistant_deleted_ids';
const ASSISTANT_TOMBSTONE_FALLBACK_KEY = 'ai_assistant_deleted_ids_fallback';
let assistantDeletionChannel: BroadcastChannel | undefined;

async function withAssistantDeletionArchive<T>(run: (db: Awaited<ReturnType<typeof openDB>>) => Promise<T>): Promise<T | undefined> {
  if (typeof indexedDB === 'undefined') return;
  try {
    const db = await openDB('beike-assistant-deletions', 1, { upgrade: db => { db.createObjectStore('sessions'); } });
    try { return await run(db); } finally { db.close(); }
  } catch { /* Shared storage and broadcast can also deliver deletions. */ }
}

export async function confirmAssistantSessionDeleted(id: string): Promise<boolean> {
  if (isAssistantSessionDeleted(id)) return true;
  if (await withAssistantDeletionArchive(db => db.get('sessions', id)) === true) {
    assistantDeletedIds.add(id);
    removeDeletedAssistantSessionsFromLocalCache();
    return true;
  }
  return isAssistantSessionDeleted(id);
}

/** Browser notifications can lag the committed server deletion. Check again before a side effect. */
export async function verifyAssistantSessionDeleted(id: string, signal?: AbortSignal): Promise<boolean> {
  if (isAssistantSessionDeleted(id)) return true;
  const timeout = AbortSignal.timeout(8_000);
  const response = await apiRequest('GET', '/api/assistant/threads/{threadId}/status', {
    pathParams: { threadId: id }, cache: 'no-store', signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
  }).catch(() => undefined);
  const body = await response?.json().catch(() => undefined);
  signal?.throwIfAborted();
  if (isAssistantSessionDeleted(id)) return true;
  if (!response?.ok || body?.success !== true || typeof body.deleted !== 'boolean') {
    throw new Error('暂时无法确认原会话状态，请恢复连接后再试');
  }
  if (body.deleted) void markAssistantSessionDeleted(id);
  return body.deleted;
}

export function loadAssistantTombstones() {
  if (typeof window === 'undefined') return;
  for (const [storageName, key] of [
    ['localStorage', ASSISTANT_TOMBSTONE_KEY], ['localStorage', ASSISTANT_TOMBSTONE_FALLBACK_KEY],
    ['sessionStorage', ASSISTANT_TOMBSTONE_KEY],
  ] as const) {
    try {
      const storage = globalThis[storageName];
      const raw = storage.getItem(key);
      if (!raw) continue;
      const arr: unknown = JSON.parse(raw);
      if (Array.isArray(arr)) arr.forEach((id: unknown) => {
        if (typeof id === 'string' && id) assistantDeletedIds.add(id);
      });
    } catch {}
  }
}

export function isAssistantSessionDeleted(id: string) {
  loadAssistantTombstones();
  return assistantDeletedIds.has(id);
}

export function subscribeAssistantDeletions(callback: () => void) {
  const onStorage = ({ key }: StorageEvent) => {
    if (key === ASSISTANT_TOMBSTONE_KEY || key === ASSISTANT_TOMBSTONE_FALLBACK_KEY) callback();
  };
  window.addEventListener('storage', onStorage);
  let channel: BroadcastChannel | undefined;
  try {
    if (typeof window.BroadcastChannel === 'function') channel = new window.BroadcastChannel(ASSISTANT_TOMBSTONE_KEY);
  } catch { /* The shared storage markers still deliver deletions. */ }
  assistantDeletionChannel = channel;
  if (channel) channel.onmessage = ({ data }: MessageEvent<unknown>) => {
    if (typeof data !== 'string' || !data) return;
    assistantDeletedIds.add(data);
    removeDeletedAssistantSessionsFromLocalCache();
    callback();
  };
  return () => {
    window.removeEventListener('storage', onStorage);
    channel?.close();
    if (assistantDeletionChannel === channel) assistantDeletionChannel = undefined;
  };
}

export function markAssistantSessionDeleted(id: string) {
  return markAssistantSessionsDeleted([id]);
}

export async function markAssistantSessionsDeleted(ids: string[]) {
  if (!ids.length) return;
  loadAssistantTombstones();
  ids.forEach(id => assistantDeletedIds.add(id));
  if (typeof window === 'undefined') return;
  removeDeletedAssistantSessionsFromLocalCache();
  const raw = JSON.stringify(Array.from(assistantDeletedIds).slice(-200));
  try { sessionStorage.setItem(ASSISTANT_TOMBSTONE_KEY, raw); } catch {}
  try { localStorage.setItem(ASSISTANT_TOMBSTONE_KEY, raw); }
  catch {
    // Removing the confirmed deletion can free quota for the shared marker.
    try { localStorage.setItem(ASSISTANT_TOMBSTONE_FALLBACK_KEY, raw); }
    catch {
      await withAssistantDeletionArchive(async db => {
        const transaction = db.transaction('sessions', 'readwrite');
        await Promise.all([...ids.map(id => transaction.store.put(true, id)), transaction.done]);
      });
    }
  }
  for (const id of ids) {
    try { assistantDeletionChannel?.postMessage(id); } catch { /* The shared marker may already be committed. */ }
  }
}

export function clearAssistantPersistTimer() {
  if (assistantPersistTimer) {
    clearTimeout(assistantPersistTimer);
    assistantPersistTimer = null;
  }
}

/** Explicit deletion still removes old cached history when automatic local saving is off. */
function removeDeletedAssistantSessionsFromLocalCache(currentId?: string) {
  try {
    const raw = localStorage.getItem('ai_assistant_sessions');
    if (!raw) return;
    const cached: unknown = JSON.parse(raw);
    if (!Array.isArray(cached)) return;
    const remaining = cached.filter((session) => !session || typeof session.id !== 'string' || !assistantDeletedIds.has(session.id));
    if (remaining.length === cached.length) return;
    localStorage.setItem('ai_assistant_sessions', JSON.stringify(remaining));
    const savedId = currentId && remaining.some((session) => session?.id === currentId)
      ? currentId : remaining.find((session) => typeof session?.id === 'string')?.id;
    if (savedId) localStorage.setItem('ai_assistant_current_session_id', savedId);
    else localStorage.removeItem('ai_assistant_current_session_id');
  } catch {}
}

export function writeAssistantLocalCache(
  sessions: AssistantSession[],
  currentId?: string,
  opts?: { force?: boolean }
) {
  if (typeof window === 'undefined') return;
  try {
    if (!isProjectAutosaveEnabled()) {
      if (opts?.force) removeDeletedAssistantSessionsFromLocalCache(currentId);
      return;
    }
  } catch {
    // Storage may be blocked by the browser; server persistence can still proceed.
    return;
  }
  loadAssistantTombstones();
  const visible = sessions.filter((s) => !assistantDeletedIds.has(s.id));
  const selected = visible.find((s) => s.id === currentId);
  const lightweight = sanitizeAssistantSessions(visible);
  // An old selected thread must remain recoverable even beyond the cache's usual window.
  if (selected && !lightweight.some((s) => s.id === selected.id)) {
    lightweight.push(...sanitizeAssistantSessions([selected]));
  }
  const onlyEmpty =
    lightweight.length === 1 &&
    lightweight[0].title === '新对话' &&
    (!lightweight[0].messages || lightweight[0].messages.length === 0);
  if (onlyEmpty && !opts?.force) {
    try {
      const existing = localStorage.getItem('ai_assistant_sessions');
      if (existing) {
        const parsed = JSON.parse(existing);
        if (Array.isArray(parsed) && parsed.some((s: { messages?: unknown[] }) => Array.isArray(s.messages) && s.messages.length > 0)) {
          return;
        }
      }
    } catch {}
  }
  const prioritized = [...lightweight].sort((a, b) =>
    Number(b.id === currentId) - Number(a.id === currentId) || b.updatedAt - a.updatedAt);
  const compact = (count: number, messageCount: number) => prioritized.slice(0, count).map((s) => ({
    ...s,
    messages: s.messages.slice(-messageCount).map((m) => ({
      ...m,
      content: m.content.slice(-40000),
      thinking: undefined,
      // Preserve readable replies if a single oversized tool result exhausts the quota.
      items: m.items?.filter((item) => item.kind === 'agentMessage')
        .map((item) => ({ ...item, content: item.content.slice(-40000) })),
      toolActivity: m.deferredToolActions?.some(id => id.startsWith('legacy:'))
        ? m.toolActivity?.map((item, index) => m.deferredToolActions?.includes(`legacy:${index}`)
          ? { name: item.name, displayName: item.displayName, status: item.status, action: item.action } : { name: '', displayName: '', status: 'done' as const })
        : undefined,
      // The turn snapshot can restore results omitted from the compact cache.
      productWidgetRecoveryPending: m.productWidget && m.turnId ? true : m.productWidgetRecoveryPending,
      toolResultsRecoveryPending: m.turnId && (m.deferredToolActions?.some(id => !id.startsWith('legacy:')) || m.toolResultsRecoveryPending) ? true : undefined,
      productWidget: m.turnId ? undefined : m.productWidget,
      attachments: m.attachments?.map((a) => a.type === 'document'
        ? { ...a, extractedText: a.extractedText?.slice(0, 8000) } : a),
    })),
  }));
  for (const getCandidate of [() => lightweight, () => compact(5, 20), () => compact(1, 6)]) {
    try {
      const candidate = getCandidate();
      localStorage.setItem('ai_assistant_sessions', JSON.stringify(candidate));
      const savedId = candidate.some((s) => s.id === currentId) ? currentId : candidate[0]?.id;
      if (savedId) localStorage.setItem('ai_assistant_current_session_id', savedId);
      return;
    } catch (e: unknown) {
      const err = e as { name?: string; code?: number };
      if (err?.name !== 'QuotaExceededError' && err?.code !== 22 && err?.code !== 1014) return;
    }
  }
}

async function syncAssistantToServer(sessions: AssistantSession[], currentId?: string) {
  if (typeof window === 'undefined') return;
  try {
    loadAssistantTombstones();
    const lightweight = sanitizeAssistantSessions(sessions).filter((s) => !assistantDeletedIds.has(s.id));
    await putAssistantSessionsRemote(lightweight, currentId);
  } catch (err) {
    console.warn('[assistant] 同步服务端失败:', err);
  }
}

export function persistAssistantSessions(
  sessions: AssistantSession[],
  currentId?: string,
  opts?: { immediate?: boolean; forceLocal?: boolean }
) {
  if (typeof window === 'undefined') return;
  writeAssistantLocalCache(sessions, currentId, { force: opts?.forceLocal });

  const runSync = () => {
    assistantPersistTimer = null;
    void syncAssistantToServer(sessions, currentId);
  };

  if (opts?.immediate) {
    if (assistantPersistTimer) clearTimeout(assistantPersistTimer);
    assistantPersistTimer = null;
    runSync();
    return;
  }

  if (assistantPersistTimer) clearTimeout(assistantPersistTimer);
  assistantPersistTimer = setTimeout(runSync, 400);
}

export const getStoredAssistantState = () => {
  if (typeof window !== 'undefined') {
    loadAssistantTombstones();
    try {
      const saved = localStorage.getItem('ai_assistant_sessions');
      const savedId = localStorage.getItem('ai_assistant_current_session_id');
      if (saved) {
        const parsed = normalizeAssistantSessions(JSON.parse(saved)).filter((s) => !assistantDeletedIds.has(s.id));
        if (parsed.length > 0) {
          const currentId = savedId && parsed.some((s) => s.id === savedId) ? savedId : parsed[0].id;
          return { sessions: parsed, currentId };
        }
      }
    } catch {}
  }
  // A deleted ID is permanently tombstoned on the server, including legacy defaults.
  // A fresh local installation must not reuse that same fixed identifier.
  const defaultId = `asst-session-${globalThis.crypto?.randomUUID?.() || `${Date.now()}-${Math.random().toString(36).slice(2)}`}`;
  const now = Date.now();
  return {
    sessions: [
      {
        id: defaultId,
        title: '新对话',
        createdAt: now,
        updatedAt: now,
        messages: [] as AssistantMessage[],
      }
    ],
    currentId: defaultId
  };
};

export {
  isSessionDeleted,
  markSessionDeleted,
  isGenerationDeleted,
  loadGenerationTombstones,
  markGenerationDeleted,
  generationDeletedKeys,
  persistDrawingStateToStorage,
  getStoredDrawingSessions,
  sanitizeTaskForStorage,
  restoreDrawingArchive,
  isDrawingHistoryReady,
} from './generation';
