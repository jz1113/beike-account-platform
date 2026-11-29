import { formatUserError } from '@shared/domain/models/upstreamErrors';
import type { AssistantItem } from '@shared/domain/assistant/types';
import { useAppStore, type AssistantMessage } from '@client/store';
import { runAssistantSessionOperation } from '@client/store/persist/index';
import type { PendingApproval, RunTurnParams, TurnStreamState } from '../model/assistantTurnTypes';
import {
  AssistantTurnNotDispatchedError,
  deriveLegacyState,
  finishInterruptedItems,
  readAssistantTurnReceipt,
  recordAssistantChatUsage,
  saveAssistantTurnReceipt,
} from './assistantActivity';

export const assistantViewClosed = Symbol('assistant view closed');

type RunOptions = {
  input: Omit<RunTurnParams, 'onTurnPrepared' | 'onUpdate'>;
  runTurn: (params: RunTurnParams) => Promise<TurnStreamState>;
  getItems: () => AssistantItem[];
  getTurnId: () => string | null;
  updateMessage: (patch: Partial<AssistantMessage>) => void;
  setApprovals: (pending: PendingApproval[]) => void;
  saveSessionApprovals: (allowed: string[]) => void;
  stopDeletedSession: () => void;
  sharedRetryReceipt?: string;
  failedTurnId?: string;
};

/** Coalesce partial snapshots without dropping fields or delaying final state. */
function createStreamPatchBatcher(commit: RunOptions['updateMessage']) {
  let pending: Partial<AssistantMessage> | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const flush = () => {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
    const patch = pending;
    pending = null;
    if (patch) commit(patch);
  };
  return {
    push(patch: Partial<AssistantMessage>) {
      pending = { ...pending, ...patch };
      if (timer === undefined) timer = setTimeout(flush, 32);
    },
    flush,
  };
}

function patchForStream(patch: Partial<TurnStreamState>, turnId: string | null, items: AssistantItem[]) {
  const message: Partial<AssistantMessage> = { error: false, turnId: turnId || undefined };
  if (patch.task !== undefined) message.task = patch.task;
  if (patch.content !== undefined) message.content = patch.content;
  if (patch.thinking !== undefined) message.thinking = patch.thinking;
  if (patch.toolActivity !== undefined) message.toolActivity = patch.toolActivity;
  if (patch.deferredToolActions !== undefined) message.deferredToolActions = patch.deferredToolActions;
  if (patch.appliedToolActions !== undefined) message.appliedToolActions = patch.appliedToolActions;
  if (patch.productWidget !== undefined) message.productWidget = patch.productWidget;
  if (patch.modelUsed !== undefined) message.modelUsed = patch.modelUsed;
  if ('streamingStatus' in patch) message.streamingStatus = patch.streamingStatus;
  if (items) message.items = [...items];
  return message;
}

async function completeTurn(
  { input, getItems, updateMessage, stopDeletedSession }: RunOptions,
  finalState: TurnStreamState,
  preparedTurnId: string | undefined,
  flush: () => void,
) {
  const { model, sessionId, signal } = input;
  const result = await runAssistantSessionOperation(sessionId, () => {
    flush();
    const modelUsed = finalState.modelUsed || model;
    updateMessage({
      task: finalState.task,
      content: finalState.content || '抱歉，暂时未能解析出内容。',
      modelUsed,
      productWidget: finalState.productWidget,
      items: [...getItems()],
      thinking: finalState.thinking,
      toolActivity: finalState.toolActivity,
      deferredToolActions: finalState.deferredToolActions,
      appliedToolActions: finalState.appliedToolActions,
      streamingStatus: undefined,
      turnRecoveryPending: undefined,
    });
    recordAssistantChatUsage(modelUsed, finalState.usage, preparedTurnId || '');
    useAppStore.getState().persistAssistantNow();
  }, signal).catch(error => {
    signal.throwIfAborted();
    if (!preparedTurnId) throw error;
    updateMessage({ turnId: preparedTurnId, turnRecoveryPending: true, streamingStatus: undefined });
    useAppStore.getState().persistAssistantNow();
    return undefined;
  });
  if (result === 'deleted') stopDeletedSession();
}

function persistedAssistantFailure(error: unknown): string {
  const reason = formatUserError(error, '连接中断，执行结果尚未确认。点击重试将先查询原任务，避免重复扣费。');
  const details = error && typeof error === 'object' ? error as { status?: number; gatewayStatus?: number } : {};
  const status = Number(details.gatewayStatus || details.status);
  return status >= 400 && status <= 599 ? `${reason} (HTTP ${status})` : reason;
}

function settleTurnFailure({ input, updateMessage, failedTurnId }: RunOptions, error: unknown, preparedTurnId?: string) {
  const { signal, sessionId, assistantMsgId } = input;
  if (signal.reason === assistantViewClosed && preparedTurnId) {
    updateMessage({ turnId: preparedTurnId, streamingStatus: undefined, turnRecoveryPending: true });
  } else {
    const message = useAppStore.getState().assistantSessions.find(session => session.id === sessionId)
      ?.messages.find(item => item.id === assistantMsgId);
    if (signal.aborted || (error instanceof Error && error.name === 'AbortError')) {
      const items = finishInterruptedItems(message?.items || [], true);
      updateMessage({
        ...(items.length ? { items, ...deriveLegacyState(items) } : { content: (message?.content || '') + '\n\n⏹ *用户已停止生成*' }),
        turnId: preparedTurnId, streamingStatus: undefined, error: false, interruptionReason: undefined, turnRecoveryPending: undefined,
      });
    } else {
      const notDispatched = error instanceof AssistantTurnNotDispatchedError;
      updateMessage({
        content: message?.content || '',
        turnId: preparedTurnId || (notDispatched ? failedTurnId : undefined),
        submissionNotDispatched: notDispatched || undefined,
        turnRecoveryPending: Boolean(preparedTurnId && !notDispatched) || undefined,
        interruptionReason: persistedAssistantFailure(error),
        streamingStatus: undefined,
        error: true,
      });
    }
  }
  useAppStore.getState().persistAssistantNow();
}

export async function executeAssistantChatTurn(options: RunOptions) {
  const { input, runTurn, getItems, getTurnId, updateMessage, setApprovals, saveSessionApprovals, sharedRetryReceipt } = options;
  const { sessionId, assistantMsgId, signal } = input;
  const streamUpdates = createStreamPatchBatcher(updateMessage);
  let preparedTurnId: string | undefined;
  try {
    setApprovals([]);
    signal.throwIfAborted();
    const finalState = await runTurn({
      ...input,
      onTurnPrepared: async turnId => {
        try { await input.onFirstResponseDelta?.(); } catch (error) {
          throw new AssistantTurnNotDispatchedError(signal.aborted
            ? '发送已取消，本次未提交' : formatUserError(error, '暂时无法确认原会话状态，本次未提交'));
        }
        if (input.retryParentId !== undefined && readAssistantTurnReceipt(sessionId, assistantMsgId) !== sharedRetryReceipt) {
          throw new AssistantTurnNotDispatchedError('原消息已有更新的重试，请刷新后查看最新结果');
        }
        try {
          saveAssistantTurnReceipt(sessionId, assistantMsgId, turnId);
        } catch (error) {
          throw new AssistantTurnNotDispatchedError(error instanceof Error ? error.message : '原任务标识无法保存，本次未提交');
        }
        preparedTurnId = turnId;
        updateMessage({ turnId, turnRecoveryPending: true });
        useAppStore.getState().persistAssistantNow();
      },
      onUpdate: (patch, deferPublish) => {
        if (deferPublish) return;
        if (patch.pendingApprovals) setApprovals(patch.pendingApprovals);
        if (patch.sessionApprovals) saveSessionApprovals(patch.sessionApprovals);
        streamUpdates.push(patchForStream(patch, getTurnId(), getItems()));
      },
    });
    await completeTurn(options, finalState, preparedTurnId, streamUpdates.flush);
  } catch (error) {
    streamUpdates.flush();
    settleTurnFailure(options, error, preparedTurnId);
  } finally {
    streamUpdates.flush();
  }
}
