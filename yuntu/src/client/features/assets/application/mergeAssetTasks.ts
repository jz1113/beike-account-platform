import { isGenerationDeleted, markGenerationDeleted } from '@client/store/persist/generation';
import { getAspectRatioFromSize } from '@shared/domain/media/drawing';
import { getAssetTime, resolveAssetMediaType, type AssetMediaCategory } from '@client/shared/utils/assetTaskData';
import type { useAppStore } from '@client/store';
import { isPureAgentDialogue, type MergedAssetTask } from "../model/agentAssetFilter";

type AppState = ReturnType<typeof useAppStore.getState>;

function expiredImageKey(id: string, resultUrl: string) {
  return 'history-image:' + JSON.stringify([id, resultUrl]);
}

/** An archived replacement can reuse the same record ID, and a sibling can share the URL. */
export function rememberExpiredHistoryImage(id: string, resultUrl: string, localRecordId?: string) {
  const keys = [expiredImageKey(id, resultUrl)];
  if (localRecordId) keys.push(expiredImageKey(localRecordId, resultUrl));
  markGenerationDeleted(keys);
}

function isHiddenHistoryTask({ id, taskId, dbId, resultUrl }: MergedAssetTask) {
  return isGenerationDeleted(id, taskId, resultUrl, dbId)
    || Boolean(resultUrl && /^https?:\/\//i.test(resultUrl) && [id, dbId].some(key => key && isGenerationDeleted(expiredImageKey(key, resultUrl))));
}

interface MergeAssetTaskInput {
  dbTasks: MergedAssetTask[];
  generationTasks: AppState['generationTasks'];
  sessions: AppState['sessions'];
  canvasTasks: MergedAssetTask[];
  mediaCategory: AssetMediaCategory;
  searchKeyword: string;
  workspace?: string;
  serverHistoryComplete?: boolean;
  serverHistoryLoading?: boolean;
}

export function mergeAssetTasks({ dbTasks, generationTasks, sessions, canvasTasks, mediaCategory, searchKeyword, workspace, serverHistoryComplete = false, serverHistoryLoading = false }: MergeAssetTaskInput) {
  // Drafts in the global engine take precedence over archived session copies.
  const memoryTasks = new Map<string, MergedAssetTask>();
  const sessionMap = new Map<string, { sessionId: string; sessionTitle: string }>();
  const activeDbTasks = dbTasks.filter(task => !isHiddenHistoryTask(task));
  const archivedIds = new Set(activeDbTasks.map((task) => task.id));
  for (const task of generationTasks || []) {
    if ((task.historyWorkspaceId && task.historyWorkspaceId !== workspace) || isPureAgentDialogue(task)) continue;
    const key = task.id || task.dbId || task.taskId;
    if (key) memoryTasks.set(key, task);
  }
  for (const session of sessions || []) {
    for (const task of session.tasks || []) {
      if ((task.historyWorkspaceId && task.historyWorkspaceId !== workspace) || isPureAgentDialogue(task)) continue;
      const key = task.id || task.dbId || task.taskId;
      if (key && !memoryTasks.has(key)) memoryTasks.set(key, task);
      const info = { sessionId: session.id, sessionTitle: session.title };
      for (const alias of [task.id, task.dbId]) if (alias) sessionMap.set(alias, info);
    }
  }
  const memoryById = new Map<string, MergedAssetTask>();
  const memoryByResult = new Map<string, MergedAssetTask[]>();
  const memoryByTaskId = new Map<string, MergedAssetTask[]>();
  const dbByResult = new Map<string, MergedAssetTask[]>();
  const dbByTaskId = new Map<string, MergedAssetTask[]>();
  const matchedMemory = new Set<MergedAssetTask>();
  function indexMany(index: Map<string, MergedAssetTask[]>, key: string | undefined, task: MergedAssetTask) {
    if (!key) return;
    const tasks = index.get(key);
    if (tasks) tasks.push(task);
    else index.set(key, [task]);
  }
  for (const task of memoryTasks.values()) {
    if (task.id) memoryById.set(task.id, task);
    if (task.dbId) memoryById.set(task.dbId, task);
    indexMany(memoryByResult, task.resultUrl, task);
    indexMany(memoryByTaskId, task.taskId, task);
  }
  for (const task of activeDbTasks) {
    indexMany(dbByTaskId, task.taskId, task);
    indexMany(dbByResult, task.resultUrl, task);
  }

  function matchMemory(db: MergedAssetTask) {
    const exact = memoryById.get(db.id) || (db.dbId ? memoryById.get(db.dbId) : undefined);
    if (exact) return exact;
    // Old device records have no workspace stamp. Require both provider identity and
    // result to agree before using their local metadata in a signed-in workspace.
    function verifiedDraft(item: MergedAssetTask) {
      return !workspace || item.historyWorkspaceId || (db.taskId && item.taskId === db.taskId && db.resultUrl && item.resultUrl === db.resultUrl);
    }
    const sameResult = db.resultUrl ? memoryByResult.get(db.resultUrl)?.filter(item => !item.dbId) : undefined;
    if (db.resultUrl && dbByResult.get(db.resultUrl)?.length === 1 && sameResult?.length === 1) {
      const draft = sameResult[0];
      if (verifiedDraft(draft) && (!draft.taskId || !db.taskId || draft.taskId === db.taskId)) return draft;
    }
    const taskId = db.taskId;
    const candidates = taskId ? memoryByTaskId.get(taskId) : undefined;
    // A single provider request can have multiple archive rows.
    if (taskId && dbByTaskId.get(taskId)?.length === 1 && candidates?.length === 1) {
      const draft = candidates[0];
      if (!draft.dbId && verifiedDraft(draft)) return draft;
    }
  }

  function normalizeTask(db: MergedAssetTask, memory?: MergedAssetTask, archived = false) {
    // Defined database fields overlay draft metadata; drafts retain metadata absent from the archive.
    const combined = { ...memory, ...Object.fromEntries(Object.entries(db).filter(([, value]) => value != null)) };
    // The server owns terminal states. Local completion only bridges a pending archive update.
    const source = db.status === 'SUCCESS' || db.status === 'FAILURE' ? db : memory || db;
    const resultUrl = source.status === 'FAILURE' ? undefined : source.resultUrl;
    const status = resultUrl ? 'SUCCESS' : source.status || 'IN_PROGRESS';
    const sessionFor = (id?: string) => id ? sessionMap.get(id) : undefined;
    const session = sessionFor(db.id) || sessionFor(db.dbId) || sessionFor(memory?.id) || sessionFor(memory?.dbId);
    const referenceImages = db.referenceImages || memory?.referenceImages || db.images || memory?.images || combined.rawTask?.referenceImages;
    const referenceImageUrl = db.referenceImageUrl || memory?.referenceImageUrl || db.sourceImageUrl || memory?.sourceImageUrl;
    const resolvedType = resolveAssetMediaType(db.mediaType || memory?.mediaType, db.model || memory?.model, resultUrl);
    const localRecordId = memory && !memory.dbId && !archivedIds.has(memory.id)
      && memory.id !== memory.taskId && memory.id !== db.taskId ? memory.id : undefined;

    return {
      ...combined,
      id: db.id || memory?.id || db.taskId || '',
      dbId: archived ? db.id : db.dbId || memory?.dbId,
      localRecordId,
      taskId: db.taskId || memory?.taskId,
      title: db.title || memory?.title,
      prompt: db.prompt || memory?.prompt || '',
      batchId: db.batchId || memory?.batchId,
      sessionId: db.sessionId || memory?.sessionId || session?.sessionId,
      sessionTitle: db.sessionTitle || memory?.sessionTitle || session?.sessionTitle,
      status,
      resultUrl,
      progress: status === 'SUCCESS' ? '100%' : status === 'FAILURE' ? '0%' : source.progress,
      failReason: status === 'FAILURE' ? source.failReason || db.failReason || memory?.failReason : undefined,
      size: db.size || memory?.size,
      quality: db.quality || memory?.quality,
      createdAt: getAssetTime(db.createdAt ?? memory?.createdAt),
      model: db.model || memory?.model,
      mediaType: resolvedType,
      aspectRatio: db.aspectRatio || (db.size ? getAspectRatioFromSize(db.size) : memory?.aspectRatio || (memory?.size ? getAspectRatioFromSize(memory.size) : '1:1')),
      referenceImages,
      referenceImageUrl,
      images: referenceImages || combined.images,
      sourceImageUrl: referenceImageUrl || combined.sourceImageUrl,
      useReferenceImage: Boolean(referenceImages?.length || referenceImageUrl || combined.useReferenceImage),
      rawTask: { ...combined, status, resultUrl },
    };
  }

  const tasksById = new Map<string, MergedAssetTask>();
  for (const db of activeDbTasks) {
    if (isPureAgentDialogue(db)) continue;
    const memory = matchMemory(db);
    if (memory) matchedMemory.add(memory);
    const task = normalizeTask(db, memory, true);
    if (task.id) tasksById.set(task.id, task);
  }
  for (const memory of memoryTasks.values()) {
    if (isPureAgentDialogue(memory)) continue;
    if (isHiddenHistoryTask(memory)) continue;
    // A legacy draft has no account identity. Its remote archive authenticates it only
    // when it matched above. Keep the browser copy available to its original conversation.
    if (workspace && !memory.historyWorkspaceId) continue;
    // Wait for the archive before displaying cached image results, including legacy local paths.
    if (serverHistoryLoading && memory.dbId && memory.status === 'SUCCESS'
      && ['image', 'depth-image'].includes(resolveAssetMediaType(memory.mediaType, memory.model, memory.resultUrl))) continue;
    if (serverHistoryComplete && memory.dbId && !archivedIds.has(memory.dbId)
      && (memory.status === 'SUCCESS' || memory.status === 'FAILURE')) continue;
    if (matchedMemory.has(memory)) continue;
    const task = normalizeTask(memory);
    if (task.status === 'SUCCESS' && !task.resultUrl && ['image', 'depth-image'].includes(task.mediaType || '')) continue;
    if (task.id) tasksById.set(task.id, task);
  }

  let list = [...tasksById.values(), ...canvasTasks];
  if (mediaCategory !== 'all') {
    list = list.filter((task) => {
      if (mediaCategory === 'image') return task.mediaType === 'image' || task.mediaType === 'depth-image';
      if (mediaCategory === 'video') return task.mediaType === 'video' || task.mediaType === 'depth-video';
      if (mediaCategory === 'audio') return task.mediaType === 'audio';
      if (mediaCategory === 'document') return task.mediaType === 'doc' || task.mediaType === 'document';
      return true;
    });
  }
  const keyword = searchKeyword.trim().toLowerCase();
  if (keyword) {
    list = list.filter((task) => [task.prompt, task.title, task.sessionTitle, task.batchTitle, task.canvasProjectTitle, task.model]
      .some((value) => typeof value === 'string' && value.toLowerCase().includes(keyword)));
  }
  list.sort((a, b) => getAssetTime(b.createdAt) - getAssetTime(a.createdAt));
  return list;
}
