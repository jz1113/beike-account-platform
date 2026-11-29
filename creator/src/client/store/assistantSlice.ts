import { DEFAULT_MULTIMODAL_MODEL_ID } from '@shared/domain/models/modelCatalog';
import type { StateCreator } from 'zustand';
import type { AssistantSession, MediaAttachment } from '@client/store/appStoreTypes';
import {
  assistantDeletedIds,
  clearAssistantPersistTimer,
  deleteAssistantSessionRemote,
  fetchAssistantSessionsRemote,
  getStoredAssistantState,
  loadAssistantTombstones,
  markAssistantSessionDeleted,
  markAssistantSessionsDeleted,
  persistAssistantSessions,
  writeAssistantLocalCache,
} from './persist/index';
import type { AppState, AssistantSlice } from '@client/store/types';
import { normalizeAssistantSessions } from './persist/assistantValidation';
import { canvasAssistantProjectId, canvasAssistantSessionId } from '@client/shared/workspace/canvasWorkspace';
import { unregisterRefMedia } from '@client/shared/media/refMediaRegistry';

function createEmptySession(projectId?: string): AssistantSession {
  const now = Date.now();
  const suffix = globalThis.crypto?.randomUUID?.() || `${now}-${Math.random().toString(36).slice(2)}`;
  return {
    id: projectId ? canvasAssistantSessionId(projectId, suffix) : `asst-session-${suffix}`,
    title: '新对话',
    createdAt: now,
    updatedAt: now,
    messages: [],
  };
}

function getStoredHistoryLimit(): number {
  try {
    const limit = Number(localStorage.getItem('ai_assistant_history_limit'));
    if (Number.isInteger(limit) && limit >= 1 && limit <= 500) return limit;
  } catch {}
  return 20;
}

export const createAssistantSlice: StateCreator<AppState, [], [], AssistantSlice> = (set, get) => {
  const initial = getStoredAssistantState();
  const activeByProject = new Map<string, string>();
  const drafts = new Map<string, { input: string; attachments: MediaAttachment[]; skillId: string | null;
    skillSnapshot: AppState['activeAssistantSkillSnapshot']; references: AppState['assistantCanvasReferences'] }>();
  const rememberDraft = (state: AppState) => drafts.set(state.currentAssistantSessionId, {
    input: state.assistantInputDraft,
    attachments: state.assistantAttachments,
    skillId: state.activeAssistantSkillId,
    skillSnapshot: state.activeAssistantSkillSnapshot,
    references: state.assistantCanvasReferences,
  });
  const restoreDraft = (id: string) => {
    const draft = drafts.get(id);
    const skillId = draft?.skillId;
    return {
      assistantInputDraft: draft?.input || get().assistantSessionDrafts[id] || '',
      assistantAttachments: draft?.attachments || [],
      activeAssistantSkillId: skillId && get().getAllAssistantSkills().some((skill) => skill.id === skillId) ? skillId : null,
      activeAssistantSkillSnapshot: draft?.skillSnapshot || null,
      assistantCanvasReferences: draft?.references ?? null,
    };
  };
  const releaseUnusedAssistantBlobs = (candidates: MediaAttachment[]) => {
    const blobUrls = new Set<string>();
    for (const item of candidates) {
      if (item.url?.startsWith('blob:')) blobUrls.add(item.url);
      if (item.thumbnailUrl?.startsWith('blob:')) blobUrls.add(item.thumbnailUrl);
    }
    if (!blobUrls.size) return;
    const state = get();
    const markRetained = (list?: MediaAttachment[]) => {
      for (const item of list || []) {
        if (item.url) blobUrls.delete(item.url);
        if (item.thumbnailUrl) blobUrls.delete(item.thumbnailUrl);
      }
    };
    markRetained(state.assistantAttachments);
    for (const draft of drafts.values()) markRetained(draft.attachments);
    for (const session of state.assistantSessions) {
      for (const msg of session.messages) markRetained(msg.attachments);
    }
    blobUrls.forEach(url => unregisterRefMedia(url));
  };
  let lastStreamPersistAt = 0;
  let lastStreamPersistLen = 0;
  let lastStreamMessageId = '';
  const pendingDeletes = new Map<string, ReturnType<typeof deleteAssistantSessionRemote>>();
  let hydrationPromise: Promise<void> | null = null;
  let hydrationSignal: AbortSignal | undefined;

  const getInitialAssistantModel = (): string => {
    if (typeof window === 'undefined') return DEFAULT_MULTIMODAL_MODEL_ID;
    try {
      const saved = localStorage.getItem('beike_assistant_selected_model') || localStorage.getItem('ai_assistant_model');
      if (saved) return saved;
      const prefRaw = localStorage.getItem('beike_prompt_bar_preferences_v1');
      if (prefRaw) {
        const parsed = JSON.parse(prefRaw);
        if (parsed?.reasoning?.modelId) return parsed.reasoning.modelId;
      }
    } catch {
      // ignore
    }
    return DEFAULT_MULTIMODAL_MODEL_ID;
  };

  return {
    isAssistantOpen: false,
    assistantSessions: initial.sessions,
    currentAssistantSessionId: initial.currentId,
    assistantModel: getInitialAssistantModel(),
    assistantHistoryLimit: getStoredHistoryLimit(),
    assistantAttachments: [],
    assistantInputDraft: '',
    assistantSessionDrafts: {},
    assistantCanvasReferenceRequest: null,
    assistantCanvasReferences: null,
    setAssistantCanvasReferences: (refs) => set({ assistantCanvasReferences: refs }),
    requestAssistantCanvasReference: (projectId, nodeId) => {
      get().openCanvasAssistant(projectId);
      set({ assistantCanvasReferenceRequest: { projectId, nodeId } });
    },
    clearAssistantCanvasReferenceRequest: () => set({ assistantCanvasReferenceRequest: null }),

    setIsAssistantOpen: (isAssistantOpen) => set({ isAssistantOpen }),
    setAssistantInputDraft: (assistantInputDraft) => {
      if (get().assistantInputDraft === assistantInputDraft) return;
      set({ assistantInputDraft });
    },
    setAssistantModel: (assistantModel) => {
      if (get().assistantModel === assistantModel) return;
      if (typeof localStorage !== 'undefined') {
        try { localStorage.setItem('beike_assistant_selected_model', assistantModel); localStorage.setItem('ai_assistant_model', assistantModel); } catch { /* Model selection still works without storage. */ }
      }
      set({ assistantModel });
    },

    createAssistantSession: (projectId, persist = true) => set((state) => {
      rememberDraft(state);
      const newSession = createEmptySession(projectId);
      const newId = newSession.id;
      if (projectId) activeByProject.set(projectId, newId);
      const updatedSessions = [newSession, ...state.assistantSessions];
      if (persist) persistAssistantSessions(updatedSessions, newId);
      return {
        assistantSessions: updatedSessions,
        currentAssistantSessionId: newId,
        ...restoreDraft(newId),
        assistantSessionDrafts: { ...state.assistantSessionDrafts, [state.currentAssistantSessionId]: state.assistantInputDraft },
      };
    }),

    openCanvasAssistant: (projectId) => {
      const state = get();
      const remembered = activeByProject.get(projectId) ?? state.currentAssistantSessionId;
      const matches = state.assistantSessions.filter(session => canvasAssistantProjectId(session.id) === projectId);
      const session = matches.find(item => item.id === remembered)
        || matches.reduce<AssistantSession | undefined>((latest, item) => !latest || item.updatedAt > latest.updatedAt ? item : latest, undefined);
      if (session) state.switchAssistantSession(session.id);
      else state.createAssistantSession(projectId, false);
      set({ isAssistantOpen: true });
    },

    switchAssistantSession: (id) => {
      const state = get();
      if (id === state.currentAssistantSessionId || !state.assistantSessions.some((s) => s.id === id)) return;
      const projectId = canvasAssistantProjectId(id);
      if (projectId) activeByProject.set(projectId, id);
      rememberDraft(state);
      writeAssistantLocalCache(state.assistantSessions, id);
      set({ currentAssistantSessionId: id, ...restoreDraft(id),
        assistantSessionDrafts: { ...state.assistantSessionDrafts, [state.currentAssistantSessionId]: state.assistantInputDraft } });
    },

    deleteAssistantSession: (id) => {
      const pending = pendingDeletes.get(id);
      if (pending) return pending;
      if (!get().assistantSessions.some(session => session.id === id)) return Promise.resolve({ success: true });
      const remote = typeof window !== 'undefined' ? deleteAssistantSessionRemote(id) : Promise.resolve({ success: true });
      const request = remote.then(async result => {
        if (!result.success) return result;
        await markAssistantSessionDeleted(id);
        const state = get();
        clearAssistantPersistTimer();
        const removedDraftAttachments = drafts.get(id)?.attachments || [];
        const removedActiveAttachments = state.currentAssistantSessionId === id ? state.assistantAttachments : [];
        drafts.delete(id);
        const assistantSessionDrafts = { ...state.assistantSessionDrafts };
        delete assistantSessionDrafts[id];
        const filtered = state.assistantSessions.filter(s => s.id !== id && !assistantDeletedIds.has(s.id));
        const projectId = canvasAssistantProjectId(state.currentAssistantSessionId);
        const nextSession = filtered.find((s) => s.id === state.currentAssistantSessionId)
          || filtered.find(session => canvasAssistantProjectId(session.id) === projectId) || createEmptySession(projectId);
        const finalSessions = filtered.includes(nextSession) ? filtered : [nextSession, ...filtered];
        // 删除后强制写本地，避免「空新对话不覆盖」把旧会话留在 localStorage
        persistAssistantSessions(finalSessions, nextSession.id, { immediate: true, forceLocal: true });
        set({
          assistantSessionDrafts,
          assistantSessions: finalSessions,
          currentAssistantSessionId: nextSession.id,
          ...(state.currentAssistantSessionId === id ? restoreDraft(nextSession.id) : {}),
        });
        releaseUnusedAssistantBlobs([...removedDraftAttachments, ...removedActiveAttachments]);
        return result;
      }).finally(() => pendingDeletes.delete(id));
      pendingDeletes.set(id, request);
      return request;
    },

    reconcileAssistantDeletions: () => {
      loadAssistantTombstones();
      const released: MediaAttachment[] = [];
      set(state => {
        const sessions = state.assistantSessions.filter(session => !assistantDeletedIds.has(session.id));
        if (sessions.length === state.assistantSessions.length) return state;
        const assistantSessionDrafts = { ...state.assistantSessionDrafts };
        for (const id of assistantDeletedIds) {
          const draft = drafts.get(id);
          if (draft?.attachments.length) released.push(...draft.attachments);
          drafts.delete(id);
          delete assistantSessionDrafts[id];
        }
        const projectId = canvasAssistantProjectId(state.currentAssistantSessionId);
        const nextSession = sessions.find(session => session.id === state.currentAssistantSessionId)
          || sessions.find(session => canvasAssistantProjectId(session.id) === projectId) || createEmptySession(projectId);
        if (!sessions.includes(nextSession)) sessions.unshift(nextSession);
        const currentId = nextSession.id;
        if (currentId !== state.currentAssistantSessionId && state.assistantAttachments.length) {
          released.push(...state.assistantAttachments);
        }
        return { assistantSessions: sessions, assistantSessionDrafts, currentAssistantSessionId: currentId,
          ...(currentId !== state.currentAssistantSessionId ? restoreDraft(currentId) : {}) };
      });
      if (released.length) releaseUnusedAssistantBlobs(released);
    },

    renameAssistantSession: (id, title) => set((state) => {
      const updated = state.assistantSessions.map(s =>
        s.id === id ? { ...s, title: title.trim() || '未命名对话', updatedAt: Date.now() } : s
      );
      persistAssistantSessions(updated, state.currentAssistantSessionId);
      return { assistantSessions: updated };
    }),

    addAssistantMessage: (sessionId, message) => set((state) => {
      const updated = state.assistantSessions.map(s => {
        if (s.id === sessionId) {
          const msgs = [...s.messages.filter((m) => m.id !== message.id), message];
          let title = s.title;
          if (title === '新对话' && message.role === 'user' && message.content) {
            title = message.content.slice(0, 16);
          }
          return {
            ...s,
            title,
            updatedAt: Date.now(),
            messages: msgs
          };
        }
        return s;
      });
      persistAssistantSessions(updated, state.currentAssistantSessionId);
      return { assistantSessions: updated };
    }),

    updateAssistantMessage: (sessionId, messageId, updates) => set((state) => {
      if (assistantDeletedIds.has(sessionId) || !state.assistantSessions.some(session => session.id === sessionId)) return state;
      const updated = state.assistantSessions.map(s => {
        if (s.id === sessionId) {
          const msgs = s.messages.map(m =>
            m.id === messageId ? { ...m, ...updates } : m
          );
          return { ...s, updatedAt: Date.now(), messages: msgs };
        }
        return s;
      });

      // 流式节流落盘：每 2s 或内容增长约 800 字
      const msg = updated
        .find(s => s.id === sessionId)
        ?.messages.find(m => m.id === messageId);
      const contentLen = msg?.content?.length || 0;
      const now = Date.now();
      const dueByTime = now - lastStreamPersistAt >= 2000;
      const streamMessageId = `${sessionId}:${messageId}`;
      if (contentLen < lastStreamPersistLen) {
        lastStreamPersistLen = contentLen;
      }
      const dueByLen = contentLen - lastStreamPersistLen >= 800;
      if (dueByTime || dueByLen || streamMessageId !== lastStreamMessageId) {
        lastStreamPersistAt = now;
        lastStreamPersistLen = contentLen;
        lastStreamMessageId = streamMessageId;
        persistAssistantSessions(updated, state.currentAssistantSessionId);
      }

      return { assistantSessions: updated };
    }),

    persistAssistantNow: () => {
      const state = get();
      lastStreamPersistAt = Date.now();
      persistAssistantSessions(state.assistantSessions, state.currentAssistantSessionId, { immediate: true });
    },

    hydrateAssistantSessions: async (signal) => {
      if (typeof window === 'undefined' || signal?.aborted) return;
      if (hydrationPromise) {
        const previousSignal = hydrationSignal;
        await hydrationPromise;
        // A fresh bootstrap must recover after an older, disposed recovery
        // finishes, rather than adopting its intentionally ignored result.
        if (!signal?.aborted && previousSignal?.aborted) return get().hydrateAssistantSessions(signal);
        return;
      }
      hydrationSignal = signal;
      hydrationPromise = (async () => {
        loadAssistantTombstones();
        const baseline = new Map(get().assistantSessions.map((s) => [s.id, s]));
        let remoteSessions: AssistantSession[] = [];
        let deletedIds: string[] = [];
        try {
          const remote = await fetchAssistantSessionsRemote(signal);
          remoteSessions = normalizeAssistantSessions(remote?.sessions);
          deletedIds = remote?.deletedIds ?? [];
        } catch {}

        if (signal?.aborted) return;
        const newlyDeleted = deletedIds.filter(id => !assistantDeletedIds.has(id));
        if (newlyDeleted.length) {
          void markAssistantSessionsDeleted(newlyDeleted);
          get().reconcileAssistantDeletions();
        }
        loadAssistantTombstones();
        // Read live state after the request: sending, renaming, switching and deleting
        // are allowed while remote history loads and must win over that older snapshot.
        const state = get();
        const byId = new Map(state.assistantSessions.filter((s) => !assistantDeletedIds.has(s.id)).map((s) => [s.id, s]));
        for (const remote of remoteSessions) {
          if (assistantDeletedIds.has(remote.id)) continue;
          const local = byId.get(remote.id);
          const changedDuringLoad = local && baseline.get(local.id) !== local;
          if (!local || (!changedDuringLoad && (remote.updatedAt > local.updatedAt
            || (remote.updatedAt === local.updatedAt && remote.messages.length > local.messages.length)))) {
            byId.set(remote.id, { ...remote, allowedTools: remote.allowedTools ?? local?.allowedTools });
          }
        }
        const placeholder = byId.get('asst-session-default');
        if (byId.size > 1 && placeholder?.title === '新对话' && !placeholder.messages.length
          && (state.currentAssistantSessionId !== placeholder.id
            || (!state.assistantInputDraft && !state.assistantAttachments.length && !state.activeAssistantSkillId))) {
          byId.delete(placeholder.id);
        }
        const nextSessions = Array.from(byId.values()).sort((a, b) => b.updatedAt - a.updatedAt);
        if (!nextSessions.length) nextSessions.push(createEmptySession());
        const nextId = nextSessions.some((s) => s.id === state.currentAssistantSessionId)
          ? state.currentAssistantSessionId : nextSessions[0].id;
        set({
          assistantSessions: nextSessions,
          currentAssistantSessionId: nextId,
          ...(nextId !== state.currentAssistantSessionId ? restoreDraft(nextId) : {}),
        });
        // Recovery reads server state; echoing it back would rewrite every timestamp.
        writeAssistantLocalCache(nextSessions, nextId);
      })();
      try {
        await hydrationPromise;
      } finally {
        hydrationPromise = null;
        hydrationSignal = undefined;
      }
    },

    setAssistantAttachments: (attachments) => {
      const previous = get().assistantAttachments;
      set({ assistantAttachments: attachments });
      if (previous.length) releaseUnusedAssistantBlobs(previous);
    },
    replaceAssistantDraftAttachment: (sessionId, previous, saved) => {
      const state = get();
      if (state.currentAssistantSessionId === sessionId) {
        if (state.assistantAttachments.includes(previous)) {
          set({ assistantAttachments: state.assistantAttachments.map(item => item === previous ? saved : item) });
        }
      } else {
        const draft = drafts.get(sessionId);
        if (draft) draft.attachments = draft.attachments.map(item => item === previous ? saved : item);
      }
      if (previous !== saved) releaseUnusedAssistantBlobs([previous]);
    },

    addAssistantAttachment: (att) => set((state) => {
      if (att.url && state.assistantAttachments.some(a => a.url === att.url)) {
        return state;
      }
      if (att.type === 'document' && att.name && att.extractedText
        && state.assistantAttachments.some(a => a.type === 'document' && a.name === att.name && a.extractedText === att.extractedText)) {
        return state;
      }
      return { assistantAttachments: [...state.assistantAttachments, att] };
    }),

    removeAssistantAttachment: (index) => {
      const removed = get().assistantAttachments[index];
      set((state) => ({
        assistantAttachments: state.assistantAttachments.filter((_, i) => i !== index)
      }));
      if (removed) releaseUnusedAssistantBlobs([removed]);
    },

    clearAssistantAttachments: () => {
      const previous = get().assistantAttachments;
      set({ assistantAttachments: [] });
      if (previous.length) releaseUnusedAssistantBlobs(previous);
    },
  };
};
