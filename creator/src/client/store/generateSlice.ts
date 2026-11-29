/** 生图会话与进行中任务：UI 草稿 + 本地缓存；服务端列表由 TanStack Query 持有 */
import type { StateCreator } from 'zustand';
import { getSignedInWorkspace } from '@client/shared/api/workspaceClient';
import { onGenerationDeletedPermanently } from '@client/shared/api/permanentDeleteGeneration';
import { agentHistoryWindowEntry } from '@client/shared/media/agentArtifact';
import type { ChatSession, GenerationTask } from '@client/store/appStoreTypes';
import {
  getStoredDrawingSessions,
  markGenerationDeleted,
  markSessionDeleted,
  persistDrawingStateToStorage,
  isDrawingHistoryReady,
} from './persist/index';
import { deferDrawingMutation, retainGenerationTasks, storageError } from './persist/generation';
import type { AppState, GenerateSlice } from '@client/store/types';
import {
  pruneEmptySessions,
  resolveSessionsAfterDelete,
  collectSessionDeletion,
  omitDeletedGenerationTasks,
  deriveSessionTitleFromTasks,
  filterOutDeletedGenerations,
  EMPTY_COMPOSER_MEDIA,
  createBatchGenerationTasksPayload,
} from './generateSliceHelpers';

/** Keep canvas turns durable without changing the ordinary conversation selection. */
function canvasGenerationPayload(
  tasks: GenerationTask[],
  state: { sessions: ChatSession[]; generationTasks: GenerationTask[] },
) {
  const projectId = tasks.find(task => task.canvasProjectId)?.canvasProjectId;
  if (!projectId) return;
  if (tasks.some(task => task.canvasProjectId !== projectId)) throw new Error('同一批任务必须属于同一个画布项目');
  const sessionId = `canvas-session:${projectId}`;
  const existing = state.sessions.find(session => session.id === sessionId);
  const title = tasks[0].sessionTitle || existing?.title || '画布创作';
  const linked = tasks.map(task => ({ ...task, sessionId, sessionTitle: title }));
  const ids = new Set(linked.map(task => task.id));
  const remoteIds = new Set(linked.flatMap(task => task.taskId ? [task.taskId] : []));
  const keep = (task: GenerationTask) => !ids.has(task.id) && (!task.taskId || !remoteIds.has(task.taskId));
  const session: ChatSession = { ...existing, id: sessionId, canvasProjectId: projectId, title,
    createdAt: existing?.createdAt ?? Date.now(), tasks: [...linked, ...(existing?.tasks || []).filter(keep)] };
  // A recovered legacy task may still live in its old conversation. Move its
  // aliases as well, or deleting that conversation would delete the canvas task.
  const sessions = state.sessions.map(item => {
    if (item.id === sessionId) return session;
    const tasks = item.tasks.filter(keep);
    return tasks.length === item.tasks.length ? item : { ...item, tasks };
  });
  if (!existing) sessions.unshift(session);
  return {
    generationTasks: retainGenerationTasks([...linked, ...state.generationTasks.filter(keep)]),
    sessions,
  };
}

let lastReplyPersistAt = 0;

const initialDrawing = getStoredDrawingSessions();
const sanitizedInitialSessions = (initialDrawing.sessions || []).map((session) => {
  const isDefaultTitle = !session.title || session.title === '新创作对话' || session.title === '未命名对话';
  if (isDefaultTitle && session.tasks && session.tasks.length > 0) {
    return {
      ...session,
      title: deriveSessionTitleFromTasks(session.tasks, session.title || '新创作对话'),
    };
  }
  return session;
});
const initialPrunedSessions = sanitizedInitialSessions.length > 0
  ? pruneEmptySessions(sanitizedInitialSessions, initialDrawing.currentId)
  : sanitizedInitialSessions;
const initialCurrentId = initialPrunedSessions.some(s => s.id === initialDrawing.currentId && !s.canvasProjectId)
  ? initialDrawing.currentId
  : initialPrunedSessions.find(s => !s.canvasProjectId)?.id || 'session-default';

let unsubscribeDeletedListener: (() => void) | null = null;

export const createGenerateSlice: StateCreator<AppState, [], [], GenerateSlice> = (set, get) => {
  unsubscribeDeletedListener?.();
  unsubscribeDeletedListener = onGenerationDeletedPermanently((ids, urls, records) => {
    get().deleteGenerationPermanently(ids, urls, records);
  });
  const setDrawing = (update: Partial<AppState> | ((state: AppState) => Partial<AppState>)) => {
    if (get().generationHistoryReady === false) deferDrawingMutation(() => set(update));
    else set(update);
  };
  const addDrawingTasks = (incoming: GenerationTask[], update: (state: AppState, tasks: GenerationTask[]) => Partial<AppState>) => {
    const workspace = getSignedInWorkspace();
    const tasks = incoming.map(task => workspace && !task.historyWorkspaceId ? { ...task, historyWorkspaceId: workspace } : task);
    setDrawing(state => update(state, tasks));
  };
  return ({
  generationHistoryReady: isDrawingHistoryReady(),
  sessions: initialPrunedSessions,
  currentSessionId: initialCurrentId,
  previewTask: null,
  previewQueue: [],
  generationTasks: initialDrawing.tasks,

  createSession: () => {
    get().invalidatePromptAttachments();
    setDrawing((state) => {
    const prunedSessions = pruneEmptySessions(state.sessions, state.currentSessionId);
    const current = prunedSessions.find(s => s.id === state.currentSessionId);
    if (current && (!current.tasks || current.tasks.length === 0)) {
      if (prunedSessions.length !== state.sessions.length) {
        persistDrawingStateToStorage(undefined, prunedSessions, current.id);
        return { sessions: prunedSessions, currentSessionId: current.id, ...EMPTY_COMPOSER_MEDIA };
      }
      return { currentSessionId: current.id, ...EMPTY_COMPOSER_MEDIA };
    }

    const existingEmpty = prunedSessions.find(s => !s.tasks || s.tasks.length === 0);
    if (existingEmpty) {
      persistDrawingStateToStorage(undefined, prunedSessions, existingEmpty.id);
      return { sessions: prunedSessions, currentSessionId: existingEmpty.id, ...EMPTY_COMPOSER_MEDIA };
    }

    const newSessionId = `session-${Date.now()}-${Math.random().toString(36).slice(2, 9)}`;
    const newSession: ChatSession = {
      id: newSessionId,
      title: '新创作对话',
      createdAt: Date.now(),
      tasks: []
    };
    const updatedSessions = [newSession, ...prunedSessions];
    persistDrawingStateToStorage(undefined, updatedSessions, newSessionId);
    return { sessions: updatedSessions, currentSessionId: newSessionId, ...EMPTY_COMPOSER_MEDIA };
    });
  },

  switchSession: (id) => {
    const { currentView, currentSessionId, invalidatePromptAttachments } = get();
    const replacesDraft = currentSessionId !== id || currentView !== 'generate';
    if (replacesDraft) invalidatePromptAttachments();
    setDrawing((state) => {
      const prunedSessions = pruneEmptySessions(state.sessions, id);
      persistDrawingStateToStorage(undefined, prunedSessions.length !== state.sessions.length ? prunedSessions : undefined, id);
      return {
        ...(prunedSessions.length !== state.sessions.length ? { sessions: prunedSessions } : {}),
        currentSessionId: id,
        ...(replacesDraft ? EMPTY_COMPOSER_MEDIA : {}),
      };
    });
  },

  deleteSession: (id, options) => setDrawing((state) => {
    const sessionTasks = state.sessions.find(session => session.id === id)?.tasks || [];
    const preserved = options?.preserveGenerations
      ? new Map([...sessionTasks, ...state.generationTasks.filter(task => task.sessionId === id)]
        .filter(task => task.mediaType !== 'agent' && !task.id.startsWith('agent-task-'))
        .map(task => [task.id, { ...task, sessionId: undefined }]))
      : new Map<string, GenerationTask>();
    const ids = collectSessionDeletion(state.sessions, state.generationTasks, id);
    const remainingTasks = omitDeletedGenerationTasks(state.generationTasks, id, ids);
    const updatedGenTasks = preserved.size
      ? [...remainingTasks, ...preserved.values()].sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0))
      : remainingTasks;
    const wasCurrent = state.currentSessionId === id;
    const resolved = resolveSessionsAfterDelete(
      state.sessions.filter((session) => session.id !== id),
      wasCurrent,
      state.currentSessionId,
    );
    const nextSessions = resolved.sessions;
    const nextSessionId = resolved.currentSessionId;

    try {
      persistDrawingStateToStorage(updatedGenTasks, nextSessions, nextSessionId, {
        force: true, required: true, deletedSessionId: id, removeTaskIds: ids,
      });
    } catch {
      storageError('删除对话失败，请检查浏览器存储空间后重试');
      return state;
    }
    markSessionDeleted(id);
    if (!options?.preserveGenerations) markGenerationDeleted([...ids], undefined, { recordIdentity: true });

    return {
      sessions: nextSessions,
      currentSessionId: nextSessionId,
      generationTasks: preserved.size ? retainGenerationTasks(updatedGenTasks) : updatedGenTasks,
      previewTask: wasCurrent ? null : state.previewTask,
      previewQueue: wasCurrent ? [] : state.previewQueue,
      ...(wasCurrent ? EMPTY_COMPOSER_MEDIA : {}),
    };
  }),

  renameSession: (id, newTitle) => setDrawing((state) => {
    const trimmed = newTitle.trim() || '未命名对话';
    const updated = state.sessions.map(s => s.id === id ? {
      ...s,
      title: trimmed,
      tasks: s.tasks.map(t => ({ ...t, sessionTitle: trimmed }))
    } : s);
    const updatedGenTasks = state.generationTasks.map(t => t.sessionId === id ? { ...t, sessionTitle: trimmed } : t);
    persistDrawingStateToStorage(updatedGenTasks, updated);
    return { sessions: updated, generationTasks: updatedGenTasks };
  }),

  pinSession: (id) => setDrawing((state) => {
    const updated = state.sessions.map(s => s.id === id ? { ...s, isPinned: !s.isPinned } : s);
    // 置顶项排在最前面
    updated.sort((a, b) => {
      if (a.isPinned && !b.isPinned) return -1;
      if (!a.isPinned && b.isPinned) return 1;
      return b.createdAt - a.createdAt;
    });
    persistDrawingStateToStorage(undefined, updated);
    return { sessions: updated };
  }),

  setPreviewTask: (previewTask, queue) => setDrawing((state) => ({
    previewTask,
    previewQueue: queue !== undefined ? queue : (previewTask === null ? [] : state.previewQueue)
  })),

  addGenerationTask: (task, isNewSession = false, requireCommit = false) => addDrawingTasks([task], (state, [task]) => {
    const persistOptions = requireCommit ? { force: true, required: true } : undefined;
    const canvas = canvasGenerationPayload([task], state);
    if (canvas) {
      persistDrawingStateToStorage(canvas.generationTasks, canvas.sessions, undefined, persistOptions);
      return canvas;
    }
    let sessions = pruneEmptySessions(state.sessions, state.currentSessionId);
    let targetSessionId = state.currentSessionId;
    let currentSessionTitle = deriveSessionTitleFromTasks([task], task.mediaType === 'video' ? '智能视频创作' : 'AI 生图创作');

    const matched = sessions.find(s => s.id === targetSessionId);
    const reuseEmpty = Boolean(matched && (!matched.tasks || matched.tasks.length === 0));
    const shouldCreateNew = !reuseEmpty && (isNewSession || targetSessionId === '__all__' || !matched);

    if (shouldCreateNew) {
      targetSessionId = `session-${Date.now()}-${Math.random().toString(36).slice(2, 9)}`;
    } else if (matched && matched.tasks && matched.tasks.length > 0 && matched.title && matched.title !== '新创作对话' && matched.title !== '未命名对话') {
      currentSessionTitle = matched.title;
    }

    const taskWithSession: GenerationTask = {
      ...task,
      sessionId: task.sessionId || targetSessionId,
      sessionTitle: task.sessionTitle || currentSessionTitle
    };

    const updatedGenTasks = retainGenerationTasks([taskWithSession, ...state.generationTasks.filter(g => g.id !== taskWithSession.id && (!taskWithSession.taskId || g.taskId !== taskWithSession.taskId))]);

    if (shouldCreateNew) {
      const newSession: ChatSession = {
        id: targetSessionId,
        title: currentSessionTitle,
        createdAt: Date.now(),
        tasks: [taskWithSession]
      };
      sessions = [newSession, ...sessions];
    } else {
      sessions = sessions.map(s => {
        if (s.id === targetSessionId) {
          const isDefaultTitle = !s.title || s.title === '新创作对话' || s.title === '未命名对话';
          return {
            ...s,
            title: (!s.tasks || s.tasks.length === 0 || isDefaultTitle) ? currentSessionTitle : s.title,
            tasks: [taskWithSession, ...(s.tasks || []).filter(t => t.id !== taskWithSession.id && (!taskWithSession.taskId || t.taskId !== taskWithSession.taskId))]
          };
        }
        return s;
      });
    }

    persistDrawingStateToStorage(updatedGenTasks, sessions, targetSessionId, persistOptions);

    return {
      generationTasks: updatedGenTasks,
      sessions,
      currentSessionId: targetSessionId
    };
  }),

  addBatchGenerationTasks: (tasks, customTitle, isNewSession = true) => addDrawingTasks(tasks, (state, tasks) => {
    const canvas = canvasGenerationPayload(tasks, state);
    if (canvas) {
      persistDrawingStateToStorage(canvas.generationTasks, canvas.sessions);
      return canvas;
    }
    const { updatedGenTasks, sessions, targetSessionId } = createBatchGenerationTasksPayload(
      tasks,
      customTitle,
      isNewSession,
      state
    );
    persistDrawingStateToStorage(updatedGenTasks, sessions, targetSessionId);

    return {
      generationTasks: updatedGenTasks,
      sessions,
      currentSessionId: targetSessionId
    };
  }),

  updateGenerationTask: (id, updates, opts) => setDrawing((state) => {
    const matches = (task: GenerationTask) => task.id === id || task.taskId === id;
    const current = state.generationTasks.find(matches) || state.sessions.flatMap(session => session.tasks).find(matches);
    if (opts?.requireReceipt && (!current || !updates.taskId)) throw new Error('原任务已移除，本次未提交');
    // A late timeout/failure cannot downgrade a completed task. Retry creates a new task.
    if (current?.status === 'SUCCESS' && current.resultUrl && updates.status && updates.status !== 'SUCCESS') return state;
    if (current?.status === 'SUCCESS' && current.resultUrl) {
      updates = { ...updates, resultUrl: updates.resultUrl || current.resultUrl, progress: '100%', failReason: undefined, submissionRecoveryRequired: false };
    }
    let updatedGenTasks = state.generationTasks.map(g => matches(g) ? { ...g, ...updates } : g);
    if (current && !state.generationTasks.some(matches) && updates.status === 'IN_PROGRESS') {
      updatedGenTasks = retainGenerationTasks([{ ...current, ...updates }, ...updatedGenTasks]);
    }
    const updatedSessions = state.sessions.map(s => ({
      ...s,
      tasks: s.tasks.map(g => (g.id === id || g.taskId === id) ? { ...g, ...updates } : g)
    }));

    const shouldPersist = opts?.persist !== false;
    const isTerminal = updates.status === 'SUCCESS' || updates.status === 'FAILURE';
    const linked = Boolean(updates.taskId && updates.taskId !== current?.taskId) || Boolean(updates.dbId && updates.dbId !== current?.dbId);
    const productWidgetAdded = Boolean(updates.agentTurn?.productWidget && !current?.agentTurn?.productWidget);
    const statusChanged = Boolean(updates.status && updates.status !== current?.status);
    const recoveryChanged = updates.submissionRecoveryRequired !== undefined && updates.submissionRecoveryRequired !== current?.submissionRecoveryRequired;
    const confirmationChanged = updates.submissionUnconfirmed !== undefined && updates.submissionUnconfirmed !== current?.submissionUnconfirmed;
    const nextReply = updates.agentTurn?.reply?.trim() || '';
    const previousReply = current?.agentTurn?.reply?.trim() || '';
    const now = Date.now();
    const replyDue = Boolean(nextReply) && nextReply !== previousReply && (!previousReply || now - lastReplyPersistAt >= 1000);
    const uploaded = Boolean(updates.agentUploadedRefs);
    if (opts?.requireReceipt && updates.taskId) {
      persistDrawingStateToStorage(updatedGenTasks, updatedSessions, undefined, { force: true, receipt: { id, turnId: updates.taskId } });
    } else if (shouldPersist && (isTerminal || linked || statusChanged || recoveryChanged || confirmationChanged || replyDue || productWidgetAdded || uploaded)) {
      if (replyDue) lastReplyPersistAt = now;
      const closesAgentReceipt = isTerminal && Boolean(current?.agentTurn?.turnId || (current?.mediaType === 'agent' && current.taskId));
      persistDrawingStateToStorage(updatedGenTasks, updatedSessions, undefined, {
        force: closesAgentReceipt, immediate: linked || isTerminal || recoveryChanged || confirmationChanged || replyDue || productWidgetAdded || uploaded,
      });
    }
    if (shouldPersist && isTerminal) {
      if (typeof window !== 'undefined') {
        window.dispatchEvent(new CustomEvent('azhuo:generation-completed', { detail: { id, updates } }));
      }
    }

    return {
      generationTasks: updatedGenTasks,
      sessions: updatedSessions,
      previewTask: (state.previewTask && (state.previewTask.id === id || state.previewTask.taskId === id))
        ? ({ ...state.previewTask, ...updates } as GenerationTask)
        : state.previewTask
    };
  }),

  // 此操作只解除会话中的任务引用，资产和服务端记录仍可使用。
  deleteGenerationTask: (id) => setDrawing((state) => {
    const agent = state.generationTasks.find(task => task.id === id) || state.sessions.flatMap(session => session.tasks).find(task => task.id === id);
    const isAgent = agent?.mediaType === 'agent' || id.startsWith('agent-task-');
    const updatedGenTasks = state.generationTasks.filter(g => g.id !== id);
    const updatedSessions = state.sessions.map(s => ({
      ...s,
      tasks: s.tasks.filter(g => g.id !== id)
    }));

    persistDrawingStateToStorage(updatedGenTasks, updatedSessions, undefined, {
      force: isAgent, required: isAgent, deletedTaskId: isAgent ? id : undefined, removeTaskIds: new Set([id]),
      ...(isAgent && agent?.sessionId && typeof agent.createdAt === 'number' ? {
        deletedAgentTurn: { id, originId: agent.agentOrigin?.id || id, sessionId: agent.sessionId,
          createdAt: agent.agentOrigin?.createdAt ?? agent.createdAt, attemptCreatedAt: agent.createdAt, deletedAt: Date.now(),
          wasHistorical: agent.status === 'SUCCESS' || agent.status === 'FAILURE',
          historyWindow: agentHistoryWindowEntry(agent) },
      } : {}),
    });
    if (isAgent) markGenerationDeleted([id], undefined, { recordIdentity: true });

    return {
      generationTasks: updatedGenTasks,
      sessions: updatedSessions,
      previewTask: state.previewTask?.id === id ? null : state.previewTask
    };
  }),

  // 永久删除时同步清理会话、生成历史和本地缓存中的引用。
  deleteGenerationPermanently: (ids, urls, recordIds = []) => setDrawing((state) => {
    const recordSet = new Set(recordIds);
    const idSet = new Set(ids.filter(id => id && !recordSet.has(id)));
    const urlSet = new Set((urls || []).filter(Boolean));

    if (idSet.size || urlSet.size) markGenerationDeleted(Array.from(idSet), Array.from(urlSet));
    if (recordSet.size) markGenerationDeleted([...recordSet], [], { recordIdentity: true });

    const { generationTasks: updatedGenTasks, sessions: updatedSessions } = filterOutDeletedGenerations(
      state.generationTasks,
      state.sessions,
      idSet,
      urlSet,
      recordSet,
    );

    persistDrawingStateToStorage(updatedGenTasks, updatedSessions);

    const isPreviewDeleted = state.previewTask && (
      recordSet.has(state.previewTask.dbId || state.previewTask.id) || recordSet.has(state.previewTask.id) || idSet.has(state.previewTask.id) ||
      (state.previewTask.taskId && idSet.has(state.previewTask.taskId)) ||
      (state.previewTask.resultUrl && urlSet.has(state.previewTask.resultUrl))
    );

    return {
      generationTasks: updatedGenTasks,
      sessions: updatedSessions,
      previewTask: isPreviewDeleted ? null : state.previewTask
    };
  }),

  });
};
