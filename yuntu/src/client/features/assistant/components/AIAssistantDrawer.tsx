import { useI18n } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import { useAssistantReasoning } from '@client/shared/hooks/useAssistantReasoning';
import '../assistantWorkspace.css';
import { normalizeReasoningEffort } from '@client/shared/models/reasoning';
import { useState, useRef, useEffect, useMemo, useCallback } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { useAppStore } from '@client/store';
import { COPY_FEEDBACK_DURATION_MS, useToast } from '@client/shared/hooks/useToast';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import AssistantMessageList from '@client/features/assistant/components/message/AssistantMessageList';
import AssistantInputArea, { type AssistantInputFocusHandle } from '@client/features/assistant/components/AssistantInputArea';
import { SKILL_MENTION_REGEX } from '@client/shared/prompt-bar/promptMentionDom';
import AssistantDrawerHeader from '@client/features/assistant/components/AssistantDrawerHeader';
import { assistantSessionTitle } from '@client/features/assistant/model/assistantPresentation';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useAssistantModels } from '@client/features/assistant/hooks/useAssistantModels';
import { useAssistantMediaUpload } from '@client/features/assistant/hooks/useAssistantMediaUpload';
import { useAssistantChatStream } from '@client/features/assistant/hooks/useAssistantChatStream';
import { useAssistantCanvasReferences } from '../hooks/useAssistantCanvasReferences';
import {
  clearActiveStagedCanvasBatch,
  useActiveStagedCanvasBatch,
} from '@client/shared/workspace/canvasBatchStaging';
import {
  canvasAssistantProjectId,
  useCanvasWorkflowStatus,
} from '@client/shared/workspace/canvasWorkspace';
import { visibleMarkdownText } from '@client/shared/ui/markdown/visibleMarkdownText';
import { Sparkles, UploadCloud } from 'lucide-react';
import { useAssistantNarrowViewport, AssistantMediaLightbox } from "./AssistantMediaLightbox";
import type { ChatPreviewState } from "./AssistantMediaLightbox";


export default function AIAssistantDrawer() {
  const { t } = useI18n();
  const {
    isAssistantOpen,
    setIsAssistantOpen,
    assistantSessions,
    currentAssistantSessionId,
    createAssistantSession,
    addAssistantMessage,
    updateAssistantMessage,
    assistantModel,
    setAssistantModel,
    assistantHistoryLimit,
    assistantAttachments,
    assistantInputDraft,
    setAssistantInputDraft,
    addAssistantAttachment,
    removeAssistantAttachment,
    clearAssistantAttachments,
    currentView,
    product,
    getActiveAssistantSkill,
  } = useAppStore(
    useShallow((s) => ({
      isAssistantOpen: s.isAssistantOpen,
      setIsAssistantOpen: s.setIsAssistantOpen,
      assistantSessions: s.assistantSessions,
      currentAssistantSessionId: s.currentAssistantSessionId,
      createAssistantSession: s.createAssistantSession,
      addAssistantMessage: s.addAssistantMessage,
      updateAssistantMessage: s.updateAssistantMessage,
      assistantModel: s.assistantModel,
      setAssistantModel: s.setAssistantModel,
      assistantHistoryLimit: s.assistantHistoryLimit,
      assistantAttachments: s.assistantAttachments,
      assistantInputDraft: s.assistantInputDraft,
      setAssistantInputDraft: s.setAssistantInputDraft,
      addAssistantAttachment: s.addAssistantAttachment,
      removeAssistantAttachment: s.removeAssistantAttachment,
      clearAssistantAttachments: s.clearAssistantAttachments,
      currentView: s.currentView,
      product: s.product,
      getActiveAssistantSkill: s.getActiveAssistantSkill,
    }))
  );

  const [hasClientMounted, setHasClientMounted] = useState(false);
  useEffect(() => {
    setHasClientMounted(true);
  }, []);

  // 当前会话
  const currentSession = useMemo(() => {
    return (
      assistantSessions.find((s) => s.id === currentAssistantSessionId) ||
      assistantSessions[0] || {
        id: 'default',
        title: '',
        updatedAt: 0,
        messages: [],
        createdAt: Date.now(),
        allowedTools: undefined as string[] | undefined,
      }
    );
  }, [assistantSessions, currentAssistantSessionId]);

  const messages = currentSession?.messages || [];

  // 本地 UI 状态
  const [inputContent, setInputContent] = useState(() => useAppStore.getState().assistantInputDraft || '');
  const [copiedMsgId, setCopiedMsgId] = useState<string | null>(null);
  const [chatPreview, setChatPreview] = useState<ChatPreviewState | null>(null);
  const [isHistoryMenuOpen, setIsHistoryMenuOpen] = useState(false);
  const [reasoningEffort, handleEffortChange] = useAssistantReasoning(assistantModel);

  const messagesEndRef = useRef<HTMLDivElement>(null);
  const textareaRef = useRef<AssistantInputFocusHandle>(null);
  const isNarrowViewport = useAssistantNarrowViewport();
  const drawerRef = useModalDialog(isAssistantOpen && hasClientMounted, () => {
    setIsAssistantOpen(false);
  }, { trapFocus: isNarrowViewport, initialFocusSelector: '[data-assistant-message-input]', escapeCapture: false });
  const toastTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const { message: toastMsg, show: showToast } = useToast(2600);
  const canvas = useAssistantCanvasReferences(currentSession.id, isAssistantOpen, showToast);
  const workflowStatus = useCanvasWorkflowStatus(canvas.composer?.projectId);
  const stagedBatch = useActiveStagedCanvasBatch(currentSession.id, canvas.composer?.projectId);

  // 组件卸载时清理定时器
  useEffect(() => {
    return () => {
      if (toastTimerRef.current) {
        clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  // 草稿单向同步守卫：记录最近一次已同步内容，阻断双向 Effect 引发的高频振荡与死循环
  const lastSyncedDraftRef = useRef(assistantInputDraft || '');

  const handleInputChange = useCallback((val: string) => {
    setInputContent(val);
    lastSyncedDraftRef.current = val;
    if (useAppStore.getState().assistantInputDraft !== val) {
      setAssistantInputDraft(val);
    }
  }, [setAssistantInputDraft]);

  // 当外部导入新草稿（如画板快捷提问）时，单向同步给本地并更新守卫
  useEffect(() => {
    if (assistantInputDraft !== undefined && assistantInputDraft !== lastSyncedDraftRef.current) {
      lastSyncedDraftRef.current = assistantInputDraft;
      setInputContent(assistantInputDraft);
    }
  }, [assistantInputDraft]);

  // 1. 模型列表与当前模型管理 Hook
  const {
    availableAssistantModels,
    currentModelObj,
    showModelMenu,
    setShowModelMenu,
    modelMenuRef,
  } = useAssistantModels({
    assistantModel,
    setAssistantModel,
  });

  // 2. 媒体上传与剪贴板处理 Hook
  const {
    fileInputRef,
    handleFiles,
    handleFolderFiles,
    handleSheetFiles,
    handlePaste,
    dropZoneProps,
    isDragging,
    isUploading,
  } = useAssistantMediaUpload({
    isAssistantOpen,
    sessionId: currentSession.id,
    canvasProjectId: canvas.composer?.projectId,
    workflowKind: workflowStatus?.kind,
    addAssistantAttachment,
    showToast,
  });

  // 3. 聊天流式发送与调度 Hook
  const {
    sendingSessionId,
    streamingAssistantMsgId,
    livePendingApprovals,
    setLivePendingApprovals,
    isSending,
    isSendingCurrent,
    handleSendMessage,
    handleStopGeneration,
    handleApprovalDecision,
  } = useAssistantChatStream({
    currentSession,
    assistantModel,
    assistantHistoryLimit,
    sessionAllowedTools: currentSession.allowedTools,
    reasoningEffort: normalizeReasoningEffort(assistantModel, reasoningEffort),
    assistantAttachments,
    clearAssistantAttachments,
    addAssistantMessage,
    updateAssistantMessage,
    currentView,
    product,
    getCanvasContext: canvas.getContext,
    getActiveAssistantSkill,
    showToast,
  });

  const resolveAssistantMediaSrc = useCallback((rawUrl?: string | null, asVideo = false) => {
    if (!rawUrl) return '';
    if (rawUrl.startsWith('data:') || rawUrl.startsWith('blob:') || rawUrl.startsWith('/')) {
      return rawUrl;
    }
    return proxyMediaUrl(rawUrl, asVideo ? { asVideo: true } : undefined);
  }, []);

  const submitDraft = () => {
    const activeSkill = getActiveAssistantSkill();
    const cleanedDraft = inputContent.replace(SKILL_MENTION_REGEX, '').trim();
    const stagedCount = stagedBatch
      ? stagedBatch.sourceKind === 'folder'
        ? stagedBatch.files.length
        : stagedBatch.rows.length
      : 0;
    const finalText =
      cleanedDraft ||
      (activeSkill
        ? t('assistant.executeSkillPrompt', { name: activeSkill.displayName || activeSkill.name })
        : stagedBatch
          ? t('assistant.workflowBar.defaultBatchPrompt', { name: stagedBatch.name, count: stagedCount })
          : '');
    if (isSending || isUploading || (!finalText && assistantAttachments.length === 0)) return;
    const submittedDraft = inputContent;
    const submittedSessionId = currentSession.id;
    const submittedReferences = useAppStore.getState().assistantCanvasReferences;
    void handleSendMessage(finalText, { onSubmitted: () => {
      const state = useAppStore.getState();
      if (state.currentAssistantSessionId !== submittedSessionId || state.assistantInputDraft !== submittedDraft) return;
      const currentActiveSkill = state.getActiveAssistantSkill();
      handleInputChange(
        currentActiveSkill
          ? `#[skill:${currentActiveSkill.displayName || currentActiveSkill.name}] `
          : '',
      );
      if (state.assistantCanvasReferences === submittedReferences) state.setAssistantCanvasReferences(null);
    } });
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLElement>) => {
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return;
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      if (!e.repeat) submitDraft();
    }
  };

  useEffect(() => {
    if (isAssistantOpen) return;
    setIsHistoryMenuOpen(false);
    setChatPreview(null);
    setShowModelMenu(false);
  }, [isAssistantOpen, setShowModelMenu]);

  const handleCopyText = async (content: string, id: string) => {
    try {
      await navigator.clipboard.writeText(visibleMarkdownText(content));
      setCopiedMsgId(id);
      if (toastTimerRef.current) clearTimeout(toastTimerRef.current);
      toastTimerRef.current = setTimeout(() => {
        toastTimerRef.current = null;
        setCopiedMsgId(null);
      }, COPY_FEEDBACK_DURATION_MS);
    } catch {
      showToast(t('assistant.copyFailed'));
    }
  };

  if (!hasClientMounted) return null;

  return (
    <div
      className={`agent-shell fixed inset-0 z-[75] flex justify-end select-none pointer-events-none ${
        isAssistantOpen ? '' : 'invisible opacity-0'
      }`}
      inert={isAssistantOpen ? undefined : true}
    >
      {/* 画布侧滑助手抽屉 */}
      <div
        {...(isAssistantOpen ? dropZoneProps : {})}
        className="agent-panel"
        data-canvas-assistant={Boolean(canvas.composer)}
        ref={drawerRef}
        role="dialog"
        tabIndex={-1}
        aria-modal={isNarrowViewport}
        aria-label={t('assistant.title')}
      >
        {isDragging && <div className="agent-drop-overlay"><UploadCloud size={28} /><strong>{t('assistant.dropFiles')}</strong><span>{t('assistant.acceptedFiles')}</span></div>}
        {/* 1. 顶部操作栏 */}
        <AssistantDrawerHeader
          sessionTitle={assistantSessionTitle(currentSession, t)}
          projectId={canvas.projectId}
          sessionsCount={assistantSessions.filter(session => {
            const projectId = canvasAssistantProjectId(session.id);
            return !projectId || projectId === canvas.projectId;
          }).length}
          onCreateSession={() => {
            if (isSending) handleStopGeneration();
            clearActiveStagedCanvasBatch(currentSession.id, true);
            createAssistantSession(canvas.projectId);
            handleInputChange('');
            setIsHistoryMenuOpen(false);
            setChatPreview(null);
            setCopiedMsgId(null);
            requestAnimationFrame(() => textareaRef.current?.focus());
          }}
          isCreatingDisabled={isUploading}
          isHistoryOpen={isHistoryMenuOpen}
          onToggleHistory={() => setIsHistoryMenuOpen(open => !open)}
          onCloseHistory={() => setIsHistoryMenuOpen(false)}
          isWorking={isSendingCurrent}
          onCloseAssistant={() => setIsAssistantOpen(false)}
        />

        {/* 2. 消息流列表 */}
        {isAssistantOpen && <AssistantMessageList
          isOpen={isAssistantOpen}
          sessionId={currentSession.id}
          messages={messages}
          currentSessionMessages={currentSession?.messages || []}
          isSendingCurrent={isSendingCurrent}
          sendingSessionId={sendingSessionId}
          streamingAssistantMsgId={streamingAssistantMsgId}
          livePendingApprovals={livePendingApprovals}
          onApprovalDecision={(approvalId, decision) => {
            void handleApprovalDecision(approvalId, decision, (patch) => {
              if (patch.pendingApprovals) setLivePendingApprovals(patch.pendingApprovals);
            }).catch((error: unknown) => showToast(formatServiceError(error, t, 'assistant.approvalFailed')));
          }}
          copiedMsgId={copiedMsgId}
          messagesEndRef={messagesEndRef}
          textareaRef={textareaRef}
          setInputContent={handleInputChange}
          resolveAssistantMediaSrc={resolveAssistantMediaSrc}
          handleSendMessage={handleSendMessage}
          handleCopyText={handleCopyText}
          showToast={showToast}
          setChatPreview={setChatPreview}
          addAssistantAttachment={addAssistantAttachment}
        />}

        {/* 3. 输入交互区 */}
        {isAssistantOpen && <AssistantInputArea
          key={currentSession.id}
          sessionId={currentSession.id}
          assistantAttachments={assistantAttachments}
          removeAssistantAttachment={removeAssistantAttachment}
          showToast={showToast}
          inputContent={inputContent}
          setInputContent={handleInputChange}
          textareaRef={textareaRef}
          handleKeyDown={handleKeyDown}
          handlePaste={handlePaste}
          handleSendMessage={submitDraft}
          handleStopGeneration={handleStopGeneration}
          isSending={isSending || isUploading}
          isSendingCurrent={isSendingCurrent}
          fileInputRef={fileInputRef}
          handleFiles={handleFiles}
          handleFolderFiles={handleFolderFiles}
          handleSheetFiles={handleSheetFiles}
          showModelMenu={showModelMenu}
          setShowModelMenu={setShowModelMenu}
          modelMenuRef={modelMenuRef}
          availableAssistantModels={availableAssistantModels}
          currentModelObj={currentModelObj}
          reasoningEffort={reasoningEffort}
          onReasoningEffortChange={handleEffortChange}
          assistantModel={assistantModel}
          setAssistantModel={setAssistantModel}
          resolveAssistantMediaSrc={resolveAssistantMediaSrc}
          setChatPreview={setChatPreview}
          addAssistantAttachment={addAssistantAttachment}
          canvasContext={canvas.composer}
          workflowStatus={workflowStatus}
          stagedBatch={stagedBatch}
        />}
      </div>

      {/* 4. 全屏高清附件 Lightbox */}
      <AssistantMediaLightbox
        preview={chatPreview}
        onClose={() => setChatPreview(null)}
        resolveAssistantMediaSrc={resolveAssistantMediaSrc}
      />

      {/* Toast 提示 */}
      {toastMsg && (
        <div role="status" className="fixed top-8 left-1/2 -translate-x-1/2 z-70 px-4 py-2 rounded-2xl bg-slate-900/90 backdrop-blur-md text-white text-xs font-bold shadow-xl animate-fade-in flex items-center gap-2 border border-white/10 pointer-events-none">
          <Sparkles className="w-4 h-4 text-red-400" />
          <span>{toastMsg}</span>
        </div>
      )}
    </div>
  );
}
