import { canonicalToolName } from '@shared/domain/assistant/tools/resultPresentation';
import { useState, useRef, useEffect } from 'react';
import type { ReasoningEffort } from '@shared/domain/assistant/reasoning';
import type { AssistantRunMode, ReferenceScope } from '@shared/domain/assistant/taskPolicy';
import { composeSkillCatalog, composeSkillRuntime, withSkillFileTool } from '@shared/domain/assistant/skills';
import { apiFetch } from '@client/shared/api/apiClient';
import { generationBatchContext, generationPromptSources } from '@client/shared/agent/generationBatchSources';
import { t } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import type { getCanvasWorkspaceTurn } from '@client/shared/workspace/canvasWorkspace';
import { useAppStore, type AppState, type AssistantSession, type AssistantMessage, type MediaAttachment } from '@client/store';
import { isAssistantSessionDeleted, markAssistantSessionDeleted, verifyAssistantSessionDeleted } from '@client/store/persist/index';
import type { PendingApproval } from '../model/assistantTurnTypes';
import { snapshotAssistantSkill } from '../application/assistantActivity';
import { mergeCreationSkillOverridesForSubmit } from '@client/shared/skills/model/creationSkillModifiers';
import { assistantViewClosed, executeAssistantChatTurn } from '../application/assistantChatRun';
import { resolveAssistantRetry } from '../application/assistantRetry';
import { commitAssistantMessages, prepareAssistantSubmission, readAssistantDraft, saveAssistantDraftMedia } from '../application/assistantSubmission';
import { useAssistantTurn } from './useAssistantTurn';
import { useAssistantTurnRecovery } from './useAssistantTurnRecovery';

interface UseAssistantChatStreamOptions {
  currentSession: AssistantSession;
  runMode?: AssistantRunMode;
  referenceScope?: ReferenceScope;
  assistantModel: string;
  reasoningEffort?: ReasoningEffort;
  assistantHistoryLimit: number;
  sessionAllowedTools?: string[];
  assistantAttachments: MediaAttachment[];
  clearAssistantAttachments: () => void;
  addAssistantMessage: (sessionId: string, msg: AssistantMessage) => void;
  updateAssistantMessage: (sessionId: string, msgId: string, patch: Partial<AssistantMessage>) => void;
  currentView: string;
  product: AppState['product'];
  getCanvasContext?: () => ReturnType<typeof getCanvasWorkspaceTurn> | undefined;
  getActiveAssistantSkill: AppState['getActiveAssistantSkill'];
  showToast: (msg: string) => void;
}

type SendOptions = { retryAssistantId?: string; onSubmitted?: () => void };

export function useAssistantChatStream({
  currentSession,
  runMode = 'auto',
  referenceScope = 'auto',
  assistantModel,
  reasoningEffort = 'medium',
  assistantHistoryLimit,
  sessionAllowedTools,
  assistantAttachments,
  clearAssistantAttachments,
  addAssistantMessage,
  updateAssistantMessage,
  currentView,
  product,
  getCanvasContext,
  getActiveAssistantSkill,
  showToast,
}: UseAssistantChatStreamOptions) {
  const [sendingSessionId, setSendingSessionId] = useState<string | null>(null);
  const [livePendingApprovals, setLivePendingApprovals] = useState<PendingApproval[]>([]);
  const [streamingAssistantMsgId, setStreamingAssistantMsgId] = useState<string | null>(null);
  const sendingGuard = useRef(false);
  const retryVerificationGuard = useRef(false);
  const sessionApprovalsRef = useRef(new Map<string, string[]>());
  const abortControllerRef = useRef<AbortController | null>(null);
  const sendingSessionRef = useRef(sendingSessionId);
  const { runTurn, handleApprovalDecision, getItems, turnIdRef } = useAssistantTurn();

  useEffect(() => () => {
    abortControllerRef.current?.abort(assistantViewClosed);
    abortControllerRef.current = null;
  }, []);

  useEffect(() => {
    if (!sendingSessionId) return;
    const stopDeletedSession = () => {
      if (isAssistantSessionDeleted(sendingSessionId)) abortControllerRef.current?.abort();
    };
    stopDeletedSession();
    return useAppStore.subscribe((state, previous) => {
      if (state.assistantSessions !== previous.assistantSessions) stopDeletedSession();
    });
  }, [sendingSessionId]);

  const syncAssistantRecovery = useAssistantTurnRecovery(sendingSessionRef, updateAssistantMessage);

  const clearSending = () => {
    sendingGuard.current = false;
    sendingSessionRef.current = null;
    syncAssistantRecovery.current?.();
    setSendingSessionId(null);
    setStreamingAssistantMsgId(null);
    abortControllerRef.current = null;
  };

  const sendMessage = async (textToSend?: string, options?: SendOptions) => {
    if (sendingSessionId || sendingGuard.current || retryVerificationGuard.current) return;
    const sessionId = currentSession.id;
    if (isAssistantSessionDeleted(sessionId)) {
      useAppStore.getState().reconcileAssistantDeletions();
      return;
    }
    const retryAssistantId = options?.retryAssistantId;
    let retry: Awaited<ReturnType<typeof resolveAssistantRetry>>;
    if (retryAssistantId) {
      retryVerificationGuard.current = true;
      try {
        retry = await resolveAssistantRetry(sessionId, retryAssistantId, updateAssistantMessage, showToast);
      } finally {
        retryVerificationGuard.current = false;
      }
      if (!retry) return;
    }
    const { userMessage: retryUserMessage, sharedRetryReceipt, failedTurnId } = retry ?? {};
    const text = (retryUserMessage ? retryUserMessage.content || '' : textToSend || '').trim();
    if (!text && (retryUserMessage ? !retryUserMessage.attachments?.length : assistantAttachments.length === 0)) return;
    if (sendingSessionId || sendingGuard.current) return;
    if (!useAppStore.getState().assistantSessions.some(session => session.id === sessionId)) {
      showToast('当前会话已不存在，请新建对话后再发送');
      return;
    }

    const selectedSkill = getActiveAssistantSkill();
    const creationOverrides = !retryUserMessage ? useAppStore.getState().creationSkillOverrides : undefined;
    const mergedText = !retryUserMessage
      ? mergeCreationSkillOverridesForSubmit(text, selectedSkill, creationOverrides)
      : text;
    const usedSkill = retryUserMessage ? retryUserMessage.usedSkill : snapshotAssistantSkill(selectedSkill);
    const allSkills = useAppStore.getState().getAllAssistantSkills();
    const skillResources = usedSkill?.resources ?? composeSkillRuntime(
      allSkills.find(item => item.id === usedSkill?.skillId),
    )?.resources;
    const skillCatalog = composeSkillCatalog(allSkills);
    const ready = readAssistantDraft({
      sessionId, text: mergedText, retryUserMessage, skill: usedSkill, attachments: assistantAttachments, getCanvasContext, showToast,
    });
    if (!ready) return;

    sendingGuard.current = true;
    sendingSessionRef.current = sessionId;
    syncAssistantRecovery.current?.();
    const controller = new AbortController();
    const { signal } = controller;
    abortControllerRef.current = controller;
    setSendingSessionId(sessionId);
    const stopDeletedSession = () => {
      controller.abort();
      useAppStore.getState().reconcileAssistantDeletions();
    };
    const onSessionDeleted = () => {
      void markAssistantSessionDeleted(sessionId);
      stopDeletedSession();
    };
    const checkSession = async () => {
      if (await verifyAssistantSessionDeleted(sessionId, signal)) stopDeletedSession();
      signal.throwIfAborted();
    };

    try {
      try {
        await saveAssistantDraftMedia(ready, signal, checkSession, onSessionDeleted, updateAssistantMessage);
      } catch (error) {
        if (!signal.aborted) showToast(formatServiceError(error, t, 'assistant.messageUi.attachmentSaveFailed'));
        return;
      }
      let submission: ReturnType<typeof prepareAssistantSubmission>;
      try {
        submission = prepareAssistantSubmission(ready.draft);
      } catch (error) {
        showToast(formatServiceError(error, t, 'assistant.messageUi.draftNotSubmitted'));
        return;
      }
      const message = commitAssistantMessages({
        draft: ready.draft, submission, usedSkill, retryAssistantId, runMode, referenceScope, currentView,
        addMessage: addAssistantMessage, updateMessage: updateAssistantMessage,
        clearAttachments: clearAssistantAttachments, onSubmitted: options?.onSubmitted,
      });
      const { assistantMsgId } = message;
      const { canvasProjectId, workspaceSnapshot } = ready.draft;
      setStreamingAssistantMsgId(assistantMsgId);
      turnIdRef.current = null;
      const sessionTools = sessionAllowedTools?.map(canonicalToolName);
      const skillTools = usedSkill?.allowedTools?.map(canonicalToolName);
      const allowedTools = sessionTools && skillTools
        ? sessionTools.filter(name => skillTools.includes(name))
        : sessionTools ?? skillTools;
      await executeAssistantChatTurn({
        input: {
          sessionId, assistantMsgId,
          retryParentId: retryAssistantId ? sharedRetryReceipt || failedTurnId || '' : undefined,
          messages: submission.messages,
          agentInput: submission.agentInput,
          model: assistantModel, reasoningEffort, fallbackModels: [], historyLimit: assistantHistoryLimit,
          runMode: message.runMode || 'auto', referenceScope: message.referenceScope || 'auto',
          systemPrompt: usedSkill?.systemPrompt || '', skillId: usedSkill?.skillId,
          allowedTools: withSkillFileTool(allowedTools, skillResources), skillResources, skillCatalog,
          language: '中文',
          clientContext: {
            generationBatches: canvasProjectId ? undefined : generationBatchContext(generationPromptSources(useAppStore.getState(), 'assistant', sessionId, assistantMsgId)),
            currentView, productTitle: product?.title, productItemId: product?.itemId, workspaceSnapshot,
          },
          sessionApprovals: sessionApprovalsRef.current.get(sessionId) || [],
          signal, showToast, onFirstResponseDelta: checkSession, onSessionDeleted,
        },
        runTurn, getItems, getTurnId: () => turnIdRef.current,
        updateMessage: patch => updateAssistantMessage(sessionId, assistantMsgId, patch),
        setApprovals: setLivePendingApprovals,
        saveSessionApprovals: allowed => sessionApprovalsRef.current.set(sessionId, allowed),
        stopDeletedSession, sharedRetryReceipt, failedTurnId,
      });
    } finally {
      setLivePendingApprovals([]);
      clearSending();
    }
  };

  const handleSendMessage: typeof sendMessage = async (text, options) => {
    const id = options?.retryAssistantId;
    const locks = typeof navigator === 'undefined' ? undefined : navigator.locks;
    if (!id || !locks) return sendMessage(text, options);
    return locks.request(`beike:assistant-retry:${currentSession.id}:${id}`, { ifAvailable: true }, async lock => {
      if (lock) await sendMessage(text, options);
      else showToast(t('assistant.messageUi.retryInAnotherTab'));
    });
  };

  const handleStopGeneration = () => {
    if (abortControllerRef.current) {
      if (streamingAssistantMsgId && turnIdRef.current) {
        void apiFetch('/api/assistant/turn/interrupt', { method: 'POST',
          headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ turnId: turnIdRef.current }),
        }).catch(() => undefined);
      }
      abortControllerRef.current.abort();
      abortControllerRef.current = null;
    }
  };

  return {
    sendingSessionId,
    streamingAssistantMsgId,
    livePendingApprovals,
    setLivePendingApprovals,
    isSending: Boolean(sendingSessionId),
    isSendingCurrent: sendingSessionId === currentSession?.id,
    handleSendMessage,
    handleStopGeneration,
    handleApprovalDecision,
  };
}
