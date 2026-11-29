import { useEffect, useRef, type RefObject } from 'react';
import { apiFetch } from '@client/shared/api/apiClient';
import { useAppStore, type AssistantMessage } from '@client/store';
import { confirmAssistantSessionDeleted, runAssistantSessionOperation, verifyAssistantSessionDeleted } from '@client/store/persist/index';
import { readAssistantRetryDecision, readAssistantTurnReceipt, recoveredAssistantReply } from '../application/assistantActivity';

function needsTurnRecovery(message: AssistantMessage) {
  return message.role === 'assistant' && !message.error && !message.submissionNotDispatched && Boolean(
    message.turnRecoveryPending || (message.turnId && !message.content.trim() && !message.items?.length),
  );
}

function needsTurnDetailsRecovery(message: AssistantMessage) {
  return message.role === 'assistant' && Boolean(message.turnId
    && (message.toolResultsRecoveryPending || (message.productWidgetRecoveryPending && !message.productWidget)));
}

export function useAssistantTurnRecovery(
  sendingSessionRef: RefObject<string | null>,
  updateAssistantMessage: (sessionId: string, messageId: string, patch: Partial<AssistantMessage>) => void,
) {
  const syncAssistantRecovery = useRef<() => void>(undefined);
  useEffect(() => {
    const jobKey = (sessionId: string, messageId: string) => JSON.stringify([sessionId, messageId]);
    const readMessages = (sessionId: string) => useAppStore.getState().assistantSessions.find(session => session.id === sessionId)?.messages || [];
    const recoveryTarget = (sessionId: string, message: AssistantMessage) => {
      if (needsTurnRecovery(message)) {
        const turnId = readAssistantTurnReceipt(sessionId, message.id) || message.turnId;
        if (turnId) return { turnId, widget: false };
      } else if (needsTurnDetailsRecovery(message) && message.turnId) {
        return { turnId: message.turnId, widget: true };
      }
    };
    type Recovery = NonNullable<ReturnType<typeof recoveryTarget>> & {
      sessionId: string;
      messageId: string;
      controller: AbortController;
      timer?: ReturnType<typeof setTimeout>;
      due?: number;
      missing: number;
      failures: number;
      snapshot?: Extract<Awaited<ReturnType<typeof readAssistantRetryDecision>>, { kind: 'completed' | 'retry' }>;
    };
    const jobs = new Map<string, Recovery>();
    const sessionDeleted = async (sessionId: string, remote = false, signal?: AbortSignal) => {
      if (!await (remote ? verifyAssistantSessionDeleted(sessionId, signal) : confirmAssistantSessionDeleted(sessionId))) return false;
      useAppStore.getState().reconcileAssistantDeletions();
      return true;
    };
    const stop = (job: Recovery) => {
      job.controller.abort();
      clearTimeout(job.timer);
    };
    const recover = async (job: Recovery) => {
      const { sessionId, messageId, turnId, widget, controller } = job;
      if (controller.signal.aborted || await sessionDeleted(sessionId) || controller.signal.aborted) return;
      let decision: Awaited<ReturnType<typeof readAssistantRetryDecision>> | undefined = job.snapshot;
      try {
        if (await sessionDeleted(sessionId, true, controller.signal)) return;
        if (!decision) {
          decision = await readAssistantRetryDecision(turnId, sessionId, url => apiFetch(url, {
            signal: AbortSignal.any([controller.signal, AbortSignal.timeout(15_000)]),
          }), true);
          if (decision.kind === 'completed' || decision.kind === 'retry') job.snapshot = decision;
          if (await sessionDeleted(sessionId, true, controller.signal)) return;
        }
      } catch { decision = undefined; }
      if (controller.signal.aborted) return;
      const current = readMessages(sessionId).find(message => message.id === messageId);
      const target = current && recoveryTarget(sessionId, current);
      if (!target || target.turnId !== turnId || target.widget !== widget) {
        syncRecovery();
        return;
      }
      const apply = (patch: Partial<AssistantMessage>) => {
        updateAssistantMessage(sessionId, messageId, patch);
        useAppStore.getState().persistAssistantNow();
      };
      const applyWhileCurrent = async (patch: Partial<AssistantMessage>) => {
        try {
          const applied = await runAssistantSessionOperation(sessionId, () => {
            const live = readMessages(sessionId).find(message => message.id === messageId);
            const next = live && recoveryTarget(sessionId, live);
            if (next?.turnId === turnId && next.widget === widget) apply(patch);
          }, controller.signal);
          if (applied === 'deleted') useAppStore.getState().reconcileAssistantDeletions();
          return true;
        } catch { return controller.signal.aborted; }
      };
      if (decision?.kind === 'completed' || decision?.kind === 'retry') {
        const result = recoveredAssistantReply(decision.snapshot, current?.turnId === turnId ? current : undefined);
        if (!widget) {
          if (await applyWhileCurrent(result)) return;
        } else {
          const restoredItems = result.items?.length ? result.items : current?.items;
          const restoredAction = restoredItems?.some(item => (item.kind === 'toolResult' || item.kind === 'toolCall') && item.action);
          if (!current?.toolResultsRecoveryPending || restoredAction) {
            const patch: Partial<AssistantMessage> = {
              productWidget: result.productWidget || current?.productWidget, productWidgetRecoveryPending: undefined,
              ...(current?.toolResultsRecoveryPending ? {
                items: restoredItems, toolResultsRecoveryPending: undefined, deferredToolActions: result.deferredToolActions,
              } : {}),
            };
            if (await applyWhileCurrent(patch)) return;
          } else job.snapshot = undefined;
        }
      }
      if (decision && !widget) {
        if (decision.kind === 'missing') job.missing++;
        if (job.missing >= 3) {
          if (await applyWhileCurrent({
            turnId, turnRecoveryPending: true, error: true, streamingStatus: undefined,
            interruptionReason: '暂未查到原任务。点击继续重试，会先核对原结果再决定是否提交。',
          })) return;
        }
      }
      const delay = widget ? Math.min(30_000, 3000 * 2 ** Math.max(0, ++job.failures - 2)) : 3000;
      job.due = Date.now() + delay;
      schedule(job);
    };
    const schedule = (job: Recovery) => {
      if (job.timer !== undefined || sendingSessionRef.current === job.sessionId || useAppStore.getState().currentAssistantSessionId !== job.sessionId) return;
      job.timer = setTimeout(() => {
        job.timer = undefined;
        job.due = undefined;
        void recover(job);
      }, Math.max(0, (job.due ?? Date.now()) - Date.now()));
    };
    const syncRecovery = () => {
      const currentId = useAppStore.getState().currentAssistantSessionId;
      for (const [key, job] of jobs) {
        const message = readMessages(job.sessionId).find(item => item.id === job.messageId);
        const target = message && recoveryTarget(job.sessionId, message);
        if (!target || target.turnId !== job.turnId || target.widget !== job.widget || (!job.widget && sendingSessionRef.current === job.sessionId)) {
          stop(job);
          jobs.delete(key);
        } else if (job.sessionId !== currentId || (sendingSessionRef.current === job.sessionId && job.due !== undefined)) {
          clearTimeout(job.timer);
          job.timer = undefined;
        } else if (job.due !== undefined) {
          schedule(job);
        }
      }
      if (!currentId || sendingSessionRef.current === currentId) return;
      for (const message of readMessages(currentId)) {
        const target = recoveryTarget(currentId, message);
        const key = jobKey(currentId, message.id);
        if (!target || jobs.has(key)) continue;
        const job = { ...target, sessionId: currentId, messageId: message.id, controller: new AbortController(), missing: 0, failures: 0 };
        jobs.set(key, job);
        void recover(job);
      }
    };
    syncAssistantRecovery.current = syncRecovery;
    const unsubscribe = useAppStore.subscribe((state, previous) => {
      if (state.assistantSessions !== previous.assistantSessions || state.currentAssistantSessionId !== previous.currentAssistantSessionId) syncRecovery();
    });
    syncRecovery();
    return () => { syncAssistantRecovery.current = undefined; unsubscribe(); jobs.forEach(stop); };
  }, [sendingSessionRef, updateAssistantMessage]);

  return syncAssistantRecovery;
}
