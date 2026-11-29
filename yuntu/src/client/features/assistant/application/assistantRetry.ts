import { apiFetch } from '@client/shared/api/apiClient';
import { useAppStore, type AssistantMessage } from '@client/store';
import { markAssistantSessionDeleted, runAssistantSessionOperation, verifyAssistantSessionDeleted } from '@client/store/persist/index';
import {
  isAssistantRetryTurn,
  readAssistantRetryDecision,
  readAssistantTurnReceipt,
  recoveredAssistantReply,
} from './assistantActivity';

type UpdateMessage = (sessionId: string, messageId: string, patch: Partial<AssistantMessage>) => void;
type RetrySnapshot = Parameters<typeof recoveredAssistantReply>[0];

type RetryReceipt = {
  sessionId: string;
  messageId: string;
  failedTurnId?: string;
  sharedRetryReceipt?: string;
};

async function retrySessionIsCurrent(sessionId: string) {
  if (await verifyAssistantSessionDeleted(sessionId)) {
    useAppStore.getState().reconcileAssistantDeletions();
    return false;
  }
  return useAppStore.getState().currentAssistantSessionId === sessionId;
}

async function restoreRetryResult(receipt: RetryReceipt, snapshot: RetrySnapshot, updateMessage: UpdateMessage) {
  const { sessionId, messageId, sharedRetryReceipt, failedTurnId } = receipt;
  let restored = false;
  const result = await runAssistantSessionOperation(sessionId, () => {
    const state = useAppStore.getState();
    if (state.currentAssistantSessionId !== sessionId || readAssistantTurnReceipt(sessionId, messageId) !== sharedRetryReceipt) return;
    const live = state.assistantSessions.find(session => session.id === sessionId)?.messages.find(message => message.id === messageId);
    if (!live || live.turnId !== failedTurnId) return;
    updateMessage(sessionId, messageId, recoveredAssistantReply(snapshot, live.turnId === snapshot.id ? live : undefined));
    state.persistAssistantNow();
    restored = true;
  });
  if (result === 'deleted') useAppStore.getState().reconcileAssistantDeletions();
  return restored;
}

async function sealMissingTurn(sessionId: string, turnId: string, showToast: (message: string) => void) {
  let sealed = false;
  const result = await runAssistantSessionOperation(sessionId, async signal => {
    if (useAppStore.getState().currentAssistantSessionId !== sessionId) return;
    const response = await apiFetch('/api/assistant/turn/seal-unclaimed', {
      method: 'POST', signal,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ turnId, threadId: sessionId }),
    });
    const body = await response.json();
    if (response.status === 410) {
      void markAssistantSessionDeleted(sessionId);
      useAppStore.getState().reconcileAssistantDeletions();
      return;
    }
    sealed = response.ok && body.sealed === true;
    if (!sealed) showToast(body.error || '原任务状态已变化，请重新核对原结果');
  });
  if (result === 'deleted') useAppStore.getState().reconcileAssistantDeletions();
  return sealed;
}

async function canRetryOriginalTurn(receipt: RetryReceipt, failed: AssistantMessage, updateMessage: UpdateMessage, showToast: (message: string) => void) {
  const { sessionId, sharedRetryReceipt, failedTurnId } = receipt;
  const notDispatched = failed.submissionNotDispatched && (!sharedRetryReceipt || sharedRetryReceipt === failedTurnId);
  const legacyUnboundReceipt = Boolean(failed.submissionNotDispatched && !failedTurnId
    && sharedRetryReceipt && !isAssistantRetryTurn(sharedRetryReceipt));
  const newerReceipt = !legacyUnboundReceipt && Boolean(sharedRetryReceipt && sharedRetryReceipt !== failedTurnId);
  const canSealMissing = legacyUnboundReceipt || (failed.turnRecoveryPending && !newerReceipt);
  const previousTurnId = notDispatched ? undefined : sharedRetryReceipt || failedTurnId;
  if (!previousTurnId) {
    if (!notDispatched) showToast('缺少原任务标识，无法核实执行结果，已阻止重复提交');
    return Boolean(notDispatched);
  }
  try {
    if (!await retrySessionIsCurrent(sessionId)) return false;
    let decision: Awaited<ReturnType<typeof readAssistantRetryDecision>> | undefined;
    const queried = await runAssistantSessionOperation(sessionId, async signal => {
      if (useAppStore.getState().currentAssistantSessionId !== sessionId) return;
      decision = await readAssistantRetryDecision(previousTurnId, sessionId, url => apiFetch(url, { signal }), canSealMissing);
    });
    if (queried === 'deleted') {
      useAppStore.getState().reconcileAssistantDeletions();
      return false;
    }
    if (!decision || !await retrySessionIsCurrent(sessionId)) return false;
    if (decision.kind === 'blocked') {
      showToast(decision.message);
      return false;
    }
    if (decision.kind === 'completed') {
      if (await restoreRetryResult(receipt, decision.snapshot, updateMessage)) showToast('已找回执行结果，没有重新调用模型');
      return false;
    }
    if (newerReceipt) {
      if (decision.kind === 'retry' && failed.submissionNotDispatched && !failedTurnId) {
        await restoreRetryResult(receipt, decision.snapshot, updateMessage);
      }
      showToast('原消息已有更新的重试，请刷新后查看最新结果');
      return false;
    }
    if (decision.kind === 'missing') return await sealMissingTurn(sessionId, previousTurnId, showToast);
    return true;
  } catch {
    showToast('暂时无法核实原任务结果，已阻止重复提交，请恢复连接后再试');
    return false;
  }
}

export async function resolveAssistantRetry(
  sessionId: string,
  messageId: string,
  updateMessage: UpdateMessage,
  showToast: (message: string) => void,
) {
  const messages = useAppStore.getState().assistantSessions.find(session => session.id === sessionId)?.messages || [];
  const index = messages.findIndex(message => message.id === messageId);
  if (index < 0) return;
  const failed = messages[index];
  const receipt: RetryReceipt = {
    sessionId, messageId, failedTurnId: failed.turnId,
    sharedRetryReceipt: readAssistantTurnReceipt(sessionId, messageId),
  };
  if (!await canRetryOriginalTurn(receipt, failed, updateMessage, showToast)) return;
  const userMessage = messages.slice(0, index).findLast(message => message.role === 'user');
  if (!userMessage) {
    showToast('找不到可重试的用户消息');
    return;
  }
  return { userMessage, failedTurnId: receipt.failedTurnId, sharedRetryReceipt: receipt.sharedRetryReceipt };
}
