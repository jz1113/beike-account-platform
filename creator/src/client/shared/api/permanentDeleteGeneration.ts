import { getSignedInWorkspace } from '@client/shared/api/workspaceClient';
import { apiFetch } from '@client/shared/api/apiClient';
import { formatUserError } from '@shared/domain/models/upstreamErrors';

type DeletedGenerationListener = (ids: string[], urls: string[], recordIds: string[]) => void;
const deletedListeners = new Set<DeletedGenerationListener>();

/** 注册服务端彻底删除确认后的本地同步回调（由 store 注入，保持 API 层独立）。 */
export function onGenerationDeletedPermanently(listener: DeletedGenerationListener): () => void {
  deletedListeners.add(listener);
  return () => {
    deletedListeners.delete(listener);
  };
}

export interface PermanentDeleteInput {
  id?: string | null;
  taskId?: string | null;
  dbId?: string | null;
  localRecordId?: string | null;
  resultUrl?: string | null;
  rawTask?: PermanentDeleteInput;
}

export interface PermanentDeleteResult {
  ok: boolean;
  count?: number;
  error?: string;
  ids: string[];
  urls: string[];
  partial?: boolean;
  mediaCleanup?: MediaCleanupResult;
  warning?: string;
}

/** Failed previews only authorize checking this exact version of a history image. */
export async function deleteExpiredHistoryImage(id: string, resultUrl: string): Promise<boolean> {
  const response = await apiFetch('/api/assets/tasks', {
    method: 'DELETE',
    signal: AbortSignal.timeout(15_000),
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ expiredImage: { id, resultUrl } }),
  });
  if (!response.ok) return false;
  const result = await response.json();
  return result.success === true && result.count === 1;
}

function isPersistableUrl(url?: string | null): boolean {
  if (!url || typeof url !== 'string') return false;
  if (url.startsWith('data:') || url.startsWith('blob:')) return false;
  return true;
}

function collectKeys(input: PermanentDeleteInput | PermanentDeleteInput[]): { ids: string[]; urls: string[]; localAliases: Map<string, string[]> } {
  const items = Array.isArray(input) ? input : [input];
  const idSet = new Set<string>();
  const urlSet = new Set<string>();
  const localAliases = new Map<string, string[]>();
  for (const item of items) {
    if (!item) continue;
    const databaseId = item.dbId || item.rawTask?.dbId;
    if (databaseId) {
      // One upstream submission can produce several database output rows.
      // A known database identity must never expand into deleting that whole submission.
      idSet.add(String(databaseId));
      const aliases = [item.id, item.rawTask?.id, item.localRecordId].filter((id): id is string => Boolean(id && id !== item.taskId && id !== item.rawTask?.taskId));
      localAliases.set(databaseId, [...(localAliases.get(databaseId) || []), ...aliases]);
      continue;
    }
    if (item.id) idSet.add(String(item.id));
    if (item.taskId) idSet.add(String(item.taskId));
    if (item.dbId) idSet.add(String(item.dbId));
    if (item.rawTask) {
      if (item.rawTask.id) idSet.add(String(item.rawTask.id));
      if (item.rawTask.taskId) idSet.add(String(item.rawTask.taskId));
      if (item.rawTask.dbId) idSet.add(String(item.rawTask.dbId));
    }
    const hasIds = Boolean(item.id || item.taskId || item.dbId || item.rawTask?.id || item.rawTask?.taskId || item.rawTask?.dbId);
    if (!hasIds && isPersistableUrl(item.resultUrl)) {
      urlSet.add(item.resultUrl!);
    }
  }
  return { ids: Array.from(idSet), urls: Array.from(urlSet), localAliases };
}

export async function permanentDeleteGeneration(
  input: PermanentDeleteInput | PermanentDeleteInput[],
  options?: DeleteTasksOptions,
): Promise<PermanentDeleteResult> {
  const { ids, urls, localAliases } = collectKeys(input);
  if (ids.length === 0 && urls.length === 0) {
    return { ok: false, error: '缺少待删除的任务标识', ids, urls };
  }

  // Commit local removal only for requests the server has acknowledged. Failed
  // requests must leave records available so the user can retry the deletion.
  const workspace = getSignedInWorkspace();
  const result = await deleteTasksFromServer(ids, urls, localAliases, workspace, options);
  const recordIds = (result.ids || []).filter(id => localAliases.has(id)).flatMap(id => [id, ...localAliases.get(id)!]);
  const confirmedIds = [...new Set([...(result.ids || []), ...recordIds])];
  const confirmedUrls = result.urls || [];
  if (workspace === getSignedInWorkspace() && (confirmedIds.length > 0 || confirmedUrls.length > 0)) {
    for (const listener of deletedListeners) {
      listener(confirmedIds, confirmedUrls, recordIds);
    }
  }
  if (!result.ok) {
    return {
      ok: false,
      error: result.error,
      count: result.count,
      ids: confirmedIds,
      urls: confirmedUrls,
      partial: confirmedIds.length > 0 || confirmedUrls.length > 0,
      mediaCleanup: result.mediaCleanup,
      warning: result.warning,
    };
  }

  return { ok: true, count: result.count, ids: confirmedIds, urls: confirmedUrls, mediaCleanup: result.mediaCleanup, warning: result.warning };
}

interface MediaCleanupResult { deleted: number; errors: number; skipped: number; deferred: number }
interface DeleteTasksOptions { protectUrls?: string[] }

interface DeleteTasksResult {
  ok: boolean;
  count?: number;
  error?: string;
  /** Keys confirmed absent by successful requests, including idempotent deletes. */
  ids?: string[];
  urls?: string[];
  mediaCleanup?: MediaCleanupResult;
  warning?: string;
}

interface DeleteResponse { success?: boolean; error?: string; count?: number; mediaCleanup?: Partial<MediaCleanupResult>; warning?: string }

function parseMediaCleanup(cleanup?: Partial<MediaCleanupResult>): MediaCleanupResult | undefined {
  if (!cleanup || typeof cleanup !== 'object') return undefined;
  const count = (value: unknown) => typeof value === 'number' && Number.isFinite(value) ? Math.max(0, Math.floor(value)) : 0;
  return { deleted: count(cleanup.deleted), errors: count(cleanup.errors), skipped: count(cleanup.skipped), deferred: count(cleanup.deferred) };
}

const CHUNK_SIZE = 50;

function gatewayErrorMessage(status: number): string {
  if (status === 502 || status === 503 || status === 504) {
    return '无法连接 API 服务，请确认已用 pnpm dev 启动，或重启当前服务';
  }
  return `删除失败 (${status})`;
}

async function parseDeleteResponse(res: Response): Promise<{
  data: DeleteResponse | null;
  rawText: string;
}> {
  const rawText = await res.text().catch(() => '');
  let data: DeleteResponse | null = null;
  try {
    data = rawText ? JSON.parse(rawText) : null;
  } catch {
    if (!res.ok && rawText) {
      console.warn('[deleteTasks] 非 JSON 响应:', res.status, rawText.slice(0, 200));
    }
  }
  return { data, rawText };
}

function chunkArray<T>(arr: T[], size: number): T[][] {
  const chunks: T[][] = [];
  for (let i = 0; i < arr.length; i += size) {
    chunks.push(arr.slice(i, i + size));
  }
  return chunks;
}

async function deleteTasksChunk(ids: string[], urls: string[], recordIds: string[], options?: DeleteTasksOptions): Promise<DeleteTasksResult> {
  const res = await apiFetch('/api/assets/tasks', {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids, urls, ...(recordIds.length ? { recordIds } : {}), protectUrls: options?.protectUrls?.filter((url) => url && !url.startsWith('data:') && !url.startsWith('blob:')) }),
  });
  const { data } = await parseDeleteResponse(res);

  if (!res.ok || !data?.success) {
    return {
      ok: false,
      error: data?.error || gatewayErrorMessage(res.status),
    };
  }

  const count = typeof data.count === 'number' ? data.count : 0;
  return { ok: true, count, ids, urls, mediaCleanup: parseMediaCleanup(data.mediaCleanup), warning: typeof data.warning === 'string' ? data.warning : undefined };
}

async function deleteTasksFromServer(
  ids: string[],
  urls: string[],
  localAliases: Map<string, string[]>,
  workspace: string | undefined,
  options?: DeleteTasksOptions,
): Promise<DeleteTasksResult> {
  let totalCount = 0;
  const confirmedIds: string[] = [];
  const confirmedUrls: string[] = [];
  const mediaCleanup: MediaCleanupResult = { deleted: 0, errors: 0, skipped: 0, deferred: 0 };
  const warnings = new Set<string>();
  try {
    const safeIds = Array.from(new Set(ids.map((id) => id.trim()).filter(Boolean)));
    const safeUrls = Array.from(new Set(urls.filter(
      (u) =>
        u &&
        !u.startsWith('data:') &&
        !u.startsWith('blob:'),
    )));

    if (safeIds.length === 0 && safeUrls.length === 0) {
      return { ok: false, error: '缺少待删除的任务 ID 或 URL' };
    }

    const idChunks = safeIds.length > 0 ? chunkArray(safeIds, CHUNK_SIZE) : [[]];
    const urlChunks = safeUrls.length > 0 ? chunkArray(safeUrls, CHUNK_SIZE) : [[]];
    const pairCount = Math.max(idChunks.length, urlChunks.length);

    for (let i = 0; i < pairCount; i++) {
      if (getSignedInWorkspace() !== workspace) throw new Error('工作区已切换，请重新选择记录');
      const chunkIds = idChunks[i] ?? [];
      const chunkUrls = urlChunks[i] ?? [];
      if (chunkIds.length === 0 && chunkUrls.length === 0) continue;

      const result = await deleteTasksChunk(chunkIds, chunkUrls, chunkIds.filter(id => localAliases.has(id)), options);
      if (!result.ok) {
        return { ...result, count: totalCount, ids: confirmedIds, urls: confirmedUrls, mediaCleanup, warning: Array.from(warnings).join('；') || undefined };
      }
      if (result.mediaCleanup) for (const key of Object.keys(mediaCleanup) as Array<keyof MediaCleanupResult>) mediaCleanup[key] += result.mediaCleanup[key];
      if (result.warning) warnings.add(result.warning);
      totalCount += result.count ?? 0;
      confirmedIds.push(...chunkIds);
      confirmedUrls.push(...chunkUrls);
    }

    // An empty match is a successful idempotent deletion. It also lets local-only
    // drafts and old browser history be removed after the server confirms absence.
    return { ok: true, count: totalCount, ids: confirmedIds, urls: confirmedUrls, mediaCleanup, warning: Array.from(warnings).join('；') || undefined };
  } catch (err: unknown) {
    return { ok: false, error: formatUserError(err, '网络异常'), count: totalCount, ids: confirmedIds, urls: confirmedUrls, mediaCleanup, warning: Array.from(warnings).join('；') || undefined };
  }
}
