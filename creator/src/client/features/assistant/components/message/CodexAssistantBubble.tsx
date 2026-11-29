import { useState, type ReactNode } from 'react';
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import type { ApprovalRequestItem } from '@shared/domain/assistant/types';
import { useAppStore, type AssistantMessage, type MediaAttachment } from '@client/store';
import { Check, Copy, RotateCcw } from 'lucide-react';
import { getModelIcon } from '@client/shared/ui/ModelIcons';
import { useI18n, type Translator } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import GenerationBatchPanel from '@client/shared/agent/GenerationBatchPanel';
import { assistantPromptSource } from '@client/shared/agent/generationBatchSources';
import AssistantTurnList from './AssistantTurnList';
import { getAssistantProductIdeaPrompt } from '../../model/assistantPresentation';
import type { PendingApproval, ApprovalDecision } from '../../model/assistantTurnTypes';
import { executeClientToolAction } from '../../api/assistantClientActions';
import { assistantToolActionId } from "../../application/assistantActivity";
import { canvasDraftActionSchema } from '@shared/contracts/assistant';
import { CanvasWorkflowRunCards } from "./AssistantCanvasWorkflowRuns";

/** Match the text actually displayed by the item renderer, including multiple reply segments. */
export function getAssistantMessageText(message: AssistantMessage): string {
  if (message.role === 'assistant') {
    const replies = message.items?.flatMap((item) => (item.kind === 'agentMessage' && item.content.trim() ? [item.content] : []));
    if (replies?.length) return replies.join('\n\n');
  }
  return message.content || '';
}

export function canRetryAssistantMessage(message: AssistantMessage): boolean {
  return Boolean(
    message.error ||
      message.task?.status === 'failed' ||
      message.task?.status === 'cancelled' ||
      message.content.startsWith('⚠️ 请求失败') ||
      // Old cached conversations have only this terminal marker; prose mentioning the status is not a failure.
      /⏹\s*\*?用户已停止生成\*?\s*$/.test(message.content),
  );
}

export function assistantFailureText(message: AssistantMessage, t: Translator): string {
  const reason = message.interruptionReason;
  if (reason?.startsWith('暂未查到原任务')) return t('assistant.messageUi.receiptMissing');
  if (reason?.startsWith('连接中断，执行结果尚未确认')) return t('assistant.execution.retryInterrupted');
  return formatServiceError(reason, t, message.turnRecoveryPending ? 'assistant.execution.retryInterrupted' : 'assistant.execution.requestFailed');
}

export function DeferredAssistantTools({ sessionId, message, showToast }: {
  sessionId: string;
  message: AssistantMessage;
  showToast: (message: string) => void;
}) {
  const { t } = useI18n();
  const [applying, setApplying] = useState(false);
  const actions = new Map<string, { action?: Record<string, unknown>; displayName: string; name: string }>(message.items?.flatMap(item => {
    if (item.kind !== 'toolCall' && item.kind !== 'toolResult') return [];
    const id = assistantToolActionId(item);
    return id && message.deferredToolActions?.includes(id) ? [[id, item] as const] : [];
  }));
  message.toolActivity?.forEach((item, index) => {
    const id = `legacy:${index}`;
    if (item.status === 'done' && item.action && message.deferredToolActions?.includes(id)) actions.set(id, item);
  });
  const apply = async (id: string, item: { action?: Record<string, unknown> }) => {
    if (applying) return;
    setApplying(true);
    try {
      const state = useAppStore.getState();
      const history = state.assistantSessions.find(session => session.id === sessionId)?.messages || [];
      const index = history.findIndex(entry => entry.id === message.id);
      const userText = index < 0 ? '' : history.slice(0, index).findLast(entry => entry.role === 'user')?.content || '';
      if (index < 0 || !await executeClientToolAction(item.action, showToast, sessionId, userText, undefined, true, message.id)) return;
      const latest = useAppStore.getState();
      const current = latest.assistantSessions.find(session => session.id === sessionId)?.messages.find(entry => entry.id === message.id);
      if (current?.turnId !== message.turnId || !current?.deferredToolActions?.includes(id)) return;
      latest.updateAssistantMessage(sessionId, message.id, {
        deferredToolActions: current.deferredToolActions.filter(entry => entry !== id),
        appliedToolActions: [...(current.appliedToolActions || []), id],
      });
      latest.persistAssistantNow();
    } finally {
      setApplying(false);
    }
  };
  return [...actions].map(([id, item]) => {
    const canvas = canvasDraftActionSchema.safeParse(item.action);
    if (!canvas.success) {
      if (item.action?.action === 'apply_canvas_drafts') return null;
      return <button key={id} type="button" className="inline-flex rounded px-2 py-1 text-sm text-indigo-600 hover:bg-indigo-50 disabled:opacity-50" disabled={applying}
        onClick={() => void apply(id, item)}>{t('assistant.execution.applyResult', { name: item.displayName || item.name })}</button>;
    }
    const kinds = { text: t('canvas.nodeMenu.text.label'), image: t('promptBar.modes.image'), video: t('promptBar.modes.video') };
    return <section key={id} aria-label={t('assistant.execution.drafts')} className="agent-canvas-draft">
      <div><strong>{t('assistant.execution.draftCount', { count: canvas.data.nodes.length })}</strong><span>{t('assistant.execution.editDrafts')}</span></div>
      <ol>{canvas.data.nodes.map((node, index) => (
        <li key={index}><details>
          <summary><span>{kinds[node.kind]}</span>{node.title}{node.referenceIds?.length ? <small>{t('assistant.execution.draftReferences', { count: node.referenceIds.length })}</small> : null}</summary>
          <p>{node.text}</p>
        </details></li>
      ))}</ol>
      <button type="button" disabled={applying} onClick={() => void apply(id, item)}>{t('assistant.execution.addToCanvas')}</button>
    </section>;
  });
}

/** Stable message identity replaces the old body-text lookup. */
export function AssistantImageBatch({
  sessionId,
  replyId,
  disabled = false,
}: {
  sessionId: string;
  replyId: string;
  disabled?: boolean;
}) {
  const session = useAppStore((state) => state.assistantSessions.find((item) => item.id === sessionId));
  const message = session?.messages.find((item) => item.id === replyId);
  if (!session || !message) return null;
  const source = assistantPromptSource(session.messages, message, sessionId);
  return <GenerationBatchPanel key={source.sourceId} source={source} disabled={disabled || Boolean(message.error)} />;
}

export function AssistantReplyFooter({
  model,
  timestamp,
  copied,
  onCopy,
  canCopy = true,
  children,
}: {
  canCopy?: boolean;
  model?: string;
  timestamp: number;
  copied: boolean;
  onCopy: () => void;
  children?: ReactNode;
}) {
  const { t, locale } = useI18n();
  const date = new Date(timestamp);
  const validTime = Number.isFinite(date.getTime());
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 pt-2 text-[11px] leading-5 text-zinc-500">
      {model && (
        <span className="inline-flex min-w-0 max-w-full items-center gap-1.5" title={model}>
          {model !== 'direct-collection' && getModelIcon(model, 'h-3.5 w-3.5 shrink-0 opacity-80', true)}
          <span className="truncate">
            {model === 'direct-collection' ? t('assistant.execution.direct') : model.replace('-preview-thinking-high', '').replace('-preview', '')}
          </span>
        </span>
      )}
      {canCopy && (
        <button
          type="button"
          onClick={onCopy}
          aria-label={t(copied ? 'assistant.execution.replyCopied' : 'assistant.execution.copyReply')}
          title={t(copied ? 'assistant.execution.replyCopied' : 'assistant.execution.copyReply')}
          className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded transition-colors hover:text-zinc-900 focus-visible:outline focus-visible:outline-2 focus-visible:outline-violet-500"
        >
          {copied ? <Check className="h-3.5 w-3.5 text-emerald-600" /> : <Copy className="h-3.5 w-3.5" />}
        </button>
      )}
      {validTime && (
        <time dateTime={date.toISOString()} title={date.toLocaleString(locale)} className="shrink-0 tabular-nums text-zinc-400">
          {date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit', hour12: false })}
        </time>
      )}
      {children}
    </div>
  );
}

/**
 * CodexAssistantBubble — assistant 消息的 item-based 渲染壳。
 *
 * 旧 AssistantMessageList 仍负责头像、商品挂件、操作栏与气泡的"用户视角"层；
 * AssistantTurnList 负责把 items[] 渲染为多段 agentMessage / 工具时间线 / 思考 / 审批。
 */
export default function CodexAssistantBubble({
  onAnalyzeImages,
  sessionId,
  msg,
  referenceMedia,
  isSendingCurrent,
  livePendingApprovals,
  onApprovalDecision,
  handleSendMessage,
  sendingSessionId,
  handleCopyText,
  copiedMsgId,
  addAssistantAttachment,
  setChatPreview,
  showToast,
}: {
  onAnalyzeImages?: () => void;
  sessionId: string;
  msg: AssistantMessage;
  referenceMedia: MediaAttachment[];
  isSendingCurrent: boolean;
  livePendingApprovals: PendingApproval[];
  onApprovalDecision?: (approvalId: string, decision: ApprovalDecision) => void;
  handleSendMessage: (overrideContent?: string, options?: { retryAssistantId?: string }) => void;
  sendingSessionId: string | null;
  handleCopyText: (content: string, id: string) => void;
  copiedMsgId: string | null;
  addAssistantAttachment: (att: MediaAttachment) => void;
  setChatPreview: (v: { url: string; type: 'image' | 'video'; poster?: string } | null) => void;
  showToast: (msg: string) => void;
}) {
  const { t } = useI18n();
  const replyText = getAssistantMessageText(msg);
  // 把当前会话中的 approvalRequest 通过 legacy pendingApprovals 注入（覆盖）
  const approvalOverrides = msg.items?.filter(
    (it): it is ApprovalRequestItem => it.kind === 'approvalRequest' && it.status === 'pending',
  );
  const livePending = livePendingApprovals.length > 0
    ? livePendingApprovals
    : (approvalOverrides || []).map((ap) => ({
        turnId: msg.turnId || '',
        approvalId: ap.approvalId,
        toolName: ap.toolName,
        displayName: ap.displayName,
        args: ap.args || {},
      }));

  return (
    <div className="agent-message flex items-start gap-3 flex-row animate-fade-in group">
      <div className="w-full min-w-0 space-y-2 flex flex-col items-start">
        {msg.error && msg.interruptionReason && (msg.turnRecoveryPending
          ? <p role="status" className="text-sm text-slate-500">{assistantFailureText(msg, t)}</p>
          : <ErrorNotice size="generation" reason={assistantFailureText(msg, t)} className="min-h-24 w-full max-w-md" />)}
        {msg.turnRecoveryPending && !msg.error && !isSendingCurrent && <p role="status" className="text-sm text-slate-500">{t('assistant.recovery')}</p>}
        <AssistantTurnList
          items={msg.items || []}
          task={msg.task}
          startedAt={msg.timestamp}
          livePendingApprovals={livePending}
          referenceMedia={referenceMedia}
          streamingStatus={msg.streamingStatus}
          isSending={isSendingCurrent}
          modelUsed={msg.modelUsed}
          productWidget={msg.productWidget}
          onApprovalDecision={(id, d) => onApprovalDecision?.(id, d)}
          onSetAsReference={(imgUrl) => {
            addAssistantAttachment({
              type: 'image',
              url: imgUrl,
              name: `商品实物图_${Date.now()}.jpg`,
            });
            showToast(t('assistant.attachedImage'));
          }}
          onAnalyzeImages={onAnalyzeImages}
          onGenerateShotsForProduct={(title) =>
            handleSendMessage(getAssistantProductIdeaPrompt(title))
          }
          onPreviewImage={(imgUrl) => setChatPreview({ url: imgUrl, type: 'image' })}
        />
        {!isSendingCurrent && !msg.turnRecoveryPending ? <AssistantImageBatch sessionId={sessionId} replyId={msg.id} /> : null}
        <CanvasWorkflowRunCards
          message={msg}
          showToast={showToast}
          onPreviewMedia={(url, type) => setChatPreview({ url, type })}
        />
        {!isSendingCurrent && msg.deferredToolActions?.length ? <DeferredAssistantTools sessionId={sessionId} message={msg} showToast={showToast} /> : null}
        {/* 底部操作栏：模型标签 + 复制 + 重新执行 */}
        {!isSendingCurrent && (replyText || msg.error || canRetryAssistantMessage(msg)) && <AssistantReplyFooter
                      canCopy={Boolean(replyText.trim())}
                      model={msg.modelUsed}
                      timestamp={msg.timestamp}
                      copied={copiedMsgId === msg.id}
                      onCopy={() => handleCopyText(replyText, msg.id)}
                    >
                      {canRetryAssistantMessage(msg) && (
                        <button type="button" disabled={Boolean(sendingSessionId)}
                          onClick={() => handleSendMessage(undefined, { retryAssistantId: msg.id })}
                          className="inline-flex items-center gap-1 text-indigo-600 hover:text-indigo-700 disabled:opacity-50">
                          <RotateCcw className="h-3 w-3" />{t('assistant.retry')}
                        </button>
                      )}
                    </AssistantReplyFooter>}

      </div>
    </div>
  );
}
