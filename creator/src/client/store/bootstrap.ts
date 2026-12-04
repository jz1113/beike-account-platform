import type { StoreApi } from 'zustand';
import type { AppState } from './types';
import { isImageTaskActive } from '@shared/domain/core/taskStatus';
import { CONVERSATION_LIFETIME_MS } from './agentHistory';
import { canvasAssistantProjectId } from '@client/shared/workspace/canvasWorkspace';
import {
  loadGenerationTombstones, restoreDrawingArchive, subscribeAssistantDeletions,
} from './persist/index';
import { isGenerationDeleted, isSessionDeleted, revokeSnapshotBlobUrls } from './persist/generationArchive';
import { attachDrawingPageLifecycle, finishDrawingHydration, readDrawingDeletions, subscribeDrawingDeletions } from './persist/generation';
import { EMPTY_COMPOSER_MEDIA, mergeAndSortTasks, mergeRestoredSessions, resolveSessionsAfterDelete } from './generateSliceHelpers';

function scheduleAssistant(callback: () => void): () => void {
  if ('requestIdleCallback' in window) {
    const id = window.requestIdleCallback(callback, { timeout: 2000 });
    return () => window.cancelIdleCallback(id);
  }
  const id = setTimeout(callback, 0);
  return () => clearTimeout(id);
}

const browserServices = {
  prepare: () => {
    loadGenerationTombstones();
  },
  restoreArchive: restoreDrawingArchive,
  finishHydration: finishDrawingHydration,
  attachPageLifecycle: attachDrawingPageLifecycle,
  subscribeDeletions: subscribeDrawingDeletions,
  subscribeAssistantDeletions,
  scheduleAssistant,
  reportError: (error: unknown) => console.error('[store] 恢复未完成', error),
};

export interface AppStoreBootstrap {
  ready: Promise<void>;
  dispose: () => void;
}

type BootstrapServices = typeof browserServices;
const active = new WeakMap<StoreApi<AppState>, AppStoreBootstrap>();
const initialized = new WeakSet<StoreApi<AppState>>();
const pausedAssistantExpiryIds = new WeakMap<StoreApi<AppState>, Set<string>>();

function getPausedAssistantExpiryIds(store: StoreApi<AppState>): Set<string> {
  let paused = pausedAssistantExpiryIds.get(store);
  if (!paused) {
    paused = new Set<string>();
    pausedAssistantExpiryIds.set(store, paused);
  }
  return paused;
}

/** Expire chat history, leaving canvas sessions and generated assets intact. */
export function expireConversations(store: StoreApi<AppState>, now = Date.now()) {
  const state = store.getState();
  const expired = (createdAt: number) => Number.isFinite(createdAt) && createdAt > 0 && now - createdAt >= CONVERSATION_LIFETIME_MS;
  for (const session of state.sessions || []) {
    if (!session.canvasProjectId && !session.id.startsWith('canvas-session:') && expired(session.createdAt)
      && !session.tasks.some(task => isImageTaskActive(task.status))) state.deleteSession(session.id, { preserveGenerations: true });
  }
  const pausedIds = getPausedAssistantExpiryIds(store);
  for (const session of state.assistantSessions || []) {
    if (canvasAssistantProjectId(session.id) || pausedIds.has(session.id) || !expired(session.createdAt)) continue;
    const pending = state.deleteAssistantSession(session.id);
    if (pending && typeof pending.then === 'function') {
      void pending.then(result => {
        if (result?.unauthorized) pausedIds.add(session.id);
      }, () => undefined);
    }
  }
}

/** Called by the application entry before rendering, outside React effects.
 * Repeated starts share one subscription; dispose invalidates late results. */
export function bootstrapAppStore(store: StoreApi<AppState>, services: BootstrapServices = browserServices): AppStoreBootstrap {
  const current = active.get(store);
  if (current) return current;
  if (typeof window === 'undefined') return { ready: Promise.resolve(), dispose: () => {} };
  const controller = new AbortController();
  if (!initialized.has(store)) {
    services.prepare();
    initialized.add(store);
  }
  const detachPage = services.attachPageLifecycle();
  const detachAssistantDeletions = services.subscribeAssistantDeletions(() => store.getState().reconcileAssistantDeletions());
  const detachDeletions = services.subscribeDeletions(() => {
    const deleted = readDrawingDeletions();
    store.setState(state => {
      const sessionRemoved = deleted.session(state.currentSessionId);
      const taskVisible = (task: AppState['generationTasks'][number]) => !deleted.session(task.sessionId) && !deleted.task(task.id);
      const remaining = state.sessions.filter(session => !deleted.session(session.id));
      const generationTasks = state.generationTasks.filter(taskVisible);
      const sessions = remaining.map(session => {
        const tasks = session.tasks.filter(taskVisible);
        return tasks.length === session.tasks.length ? session : { ...session, tasks };
      });
      const previewRemoved = Boolean(state.previewTask && !taskVisible(state.previewTask));
      const previewQueue = state.previewQueue.filter(taskVisible);
      if (!sessionRemoved && sessions.length === state.sessions.length && sessions.every((session, index) => session === state.sessions[index])
        && generationTasks.length === state.generationTasks.length && !previewRemoved && previewQueue.length === state.previewQueue.length) return state;
      const selection = sessionRemoved ? resolveSessionsAfterDelete(sessions, true, state.currentSessionId)
        : { sessions, currentSessionId: state.currentSessionId };
      return { ...selection, generationTasks, previewQueue, previewTask: previewRemoved ? null : state.previewTask,
        ...(sessionRemoved ? EMPTY_COMPOSER_MEDIA : {}) };
    });
  });
  const cancelAssistant = services.scheduleAssistant(() => {
    if (!controller.signal.aborted) void store.getState().hydrateAssistantSessions(controller.signal).then(() => {
      if (!controller.signal.aborted && store.getState().generationHistoryReady) expireConversations(store);
    }).catch(services.reportError);
  });
  const ready = Promise.resolve().then(() => services.restoreArchive()).then(restored => {
    if (controller.signal.aborted) {
      revokeSnapshotBlobUrls(restored);
      return;
    }
    const state = store.getState();
    const deletedSessions = new Set(restored?.deletedSessionIds);
    const deletedTasks = new Set(restored?.deletedTaskIds);
    const sessionVisible = (id?: string) => !id || (!deletedSessions.has(id) && !isSessionDeleted(id));
    const taskVisible = (task: AppState['generationTasks'][number]) => !deletedTasks.has(task.id)
      && sessionVisible(task.sessionId) && !isGenerationDeleted(task.id, task.taskId, task.resultUrl, task.dbId);
    store.setState({
      ...(restored ? {
        sessions: mergeRestoredSessions(state.sessions.filter(session => sessionVisible(session.id))
          .map(session => ({ ...session, tasks: session.tasks.filter(taskVisible) })), restored.sessions),
        currentSessionId: restored.sessions.some(session => session.id === restored.currentId && !session.canvasProjectId)
          ? restored.currentId : restored.sessions.find(session => !session.canvasProjectId)?.id || 'session-default',
        generationTasks: mergeAndSortTasks(state.generationTasks.filter(taskVisible), restored.tasks),
      } : {}),
      generationHistoryReady: true,
    });
    services.finishHydration();
    expireConversations(store);
  }).catch(error => {
    if (controller.signal.aborted) return;
    services.reportError(error);
    store.setState({ generationHistoryReady: true });
    services.finishHydration();
  });
  const expiryTimer = setInterval(() => {
    if (store.getState().generationHistoryReady) expireConversations(store);
  }, 60_000);
  const handle: AppStoreBootstrap = { ready, dispose: () => {
    if (controller.signal.aborted) return;
    controller.abort();
    detachPage();
    detachDeletions();
    detachAssistantDeletions();
    cancelAssistant();
    clearInterval(expiryTimer);
    pausedAssistantExpiryIds.delete(store);
    active.delete(store);
  } };
  active.set(store, handle);
  return handle;
}
