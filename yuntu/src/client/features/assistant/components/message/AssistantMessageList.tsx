import { useI18n } from '@client/shared/i18n';
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { getAssistantProductIdeaPrompt } from '../../model/assistantPresentation';
import { getReplyReferenceMedia } from '@client/shared/agent/batchReferences';
import { useAssistantAutoScroll } from '../../hooks/useAssistantAutoScroll';
import React, { useState, useMemo, useRef, useLayoutEffect } from 'react';
import { Eye, FileText, Play, RotateCcw, Shield } from 'lucide-react';
import { AssistantMessage, MediaAttachment } from '@client/store';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { normalizeImageUrlToStandardJpg } from '@shared/domain/media/drawing';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { FormattedMarkdown } from './AssistantTurnList';
import ProductCardWidget from '@client/shared/agent/ProductCardWidget';
import CodexAssistantBubble, {
  AssistantImageBatch,
  assistantFailureText,
  AssistantReplyFooter,
  canRetryAssistantMessage,
  DeferredAssistantTools,
} from './CodexAssistantBubble';
import type { PendingApproval, ApprovalDecision } from '@client/features/assistant/model/assistantTurnTypes';
import { duplicateCollectionCards, AssistantWelcome, TurnTimeline, UserMessageRichContent, AssistantLiveStatus } from "./AssistantTurnContent";

function AssistantApprovalNotice({ count, onView }: { count: number; onView: () => void }) {
  const { t } = useI18n();
  if (!count) return null;
  return <div role="status" className="agent-approval-notice">
    <Shield className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
    <span className="flex-1">{t('assistant.approvals', { count })}</span>
    <button type="button" onClick={onView} className="rounded underline underline-offset-2">{t('assistant.reviewApprovals')}</button>
  </div>;
}

export interface AssistantMessageListProps {
  isOpen?: boolean;
  sessionId?: string;
  messages: AssistantMessage[];
  currentSessionMessages: AssistantMessage[];
  isSendingCurrent: boolean;
  sendingSessionId: string | null;
  streamingAssistantMsgId?: string | null;
  livePendingApprovals?: PendingApproval[];
  onApprovalDecision?: (approvalId: string, decision: ApprovalDecision) => void;
  copiedMsgId: string | null;
  messagesEndRef: React.RefObject<HTMLDivElement | null>;
  textareaRef: React.RefObject<{ focus: () => void } | null>;
  setInputContent: (v: string) => void;
  resolveAssistantMediaSrc: (rawUrl?: string | null, asVideo?: boolean) => string;
  handleSendMessage: (overrideContent?: string, options?: { retryAssistantId?: string }) => void;
  handleCopyText: (content: string, id: string) => void;
  showToast: (msg: string) => void;
  setChatPreview: (v: { url: string; type: 'image' | 'video'; poster?: string } | null) => void;
  addAssistantAttachment: (att: MediaAttachment) => void;
}

export default function AssistantMessageList({
  resolveAssistantMediaSrc,
  isOpen = true,
  sessionId = 'default',
  messages,
  currentSessionMessages,
  isSendingCurrent,
  sendingSessionId,
  streamingAssistantMsgId,
  livePendingApprovals = [],
  onApprovalDecision,
  copiedMsgId,
  messagesEndRef,
  textareaRef,
  setInputContent,
  handleSendMessage,
  handleCopyText,
  showToast,
  setChatPreview,
  addAssistantAttachment,
}: AssistantMessageListProps) {
  const { t } = useI18n();
  const { scrollRef, onScroll, releaseFollow } = useAssistantAutoScroll(isOpen, sessionId, messages);
  const [messageWindow, setMessageWindow] = useState(80);
  const historyAnchor = useRef<{ sessionId: string; height: number; top: number } | null>(null);
  useLayoutEffect(() => {
    const anchor = historyAnchor.current;
    historyAnchor.current = null;
    const list = scrollRef.current;
    if (anchor?.sessionId === sessionId && list) {
      list.scrollTop = anchor.top + list.scrollHeight - anchor.height;
    }
  }, [messageWindow, sessionId, scrollRef]);
  const displayMessages = useMemo(() => {
    if (messages.length <= messageWindow) return messages;
    return messages.slice(-messageWindow);
  }, [messages, messageWindow]);
  const hiddenMessageCount = Math.max(0, messages.length - displayMessages.length);

  const hiddenCollectionCards = useMemo(() => duplicateCollectionCards(currentSessionMessages), [currentSessionMessages]);
  return (
    <>
      <div ref={scrollRef} onScroll={onScroll} data-empty={messages.length === 0} className="agent-messages flex-1 overflow-y-auto p-4 sm:p-5 space-y-5 min-h-0 scrollbar-thin">
        {messages.length === 0 ? (
          <AssistantWelcome key={sessionId} />
        ) : (
            /* 消息列表 */
            <>
            {hiddenMessageCount > 0 && (
              <button
                type="button"
                onClick={() => {
                  releaseFollow();
                  const list = scrollRef.current;
                  if (list) {
                    historyAnchor.current = { sessionId, height: list.scrollHeight, top: list.scrollTop };
                  }
                  setMessageWindow((n) => n + 40);
                }}
                className="w-full py-2 rounded-xl text-xs font-bold text-slate-500 hover:bg-slate-100 cursor-pointer dark:text-slate-400 dark:hover:bg-white/10"
              >
                {t('assistant.earlier', { count: hiddenMessageCount })}
              </button>
            )}
            {displayMessages.map((msg) => {
            const isUser = msg.role === 'user';
            // A collection is an entry point, not an instruction to restart after every reply.
            const messageIndex = currentSessionMessages.findIndex((item) => item.id === msg.id);
            const hasFollowup = currentSessionMessages.slice(messageIndex + 1).some((item) => item.role === 'user');
            const canAnalyzeCollection = msg.modelUsed === 'direct-collection' && !hasFollowup;
            const referenceMedia = getReplyReferenceMedia(currentSessionMessages, msg.id);
            // ── Codex-style 渲染：若 assistant 消息携带 items[]，直接交给 AssistantTurnList
            if (!isUser && msg.items && msg.items.length > 0) {
              return (
                <CodexAssistantBubble
                  key={msg.id}
                  sessionId={sessionId}
                  msg={hiddenCollectionCards.has(msg.id) ? { ...msg, productWidget: undefined } : msg}
                  onAnalyzeImages={
                    canAnalyzeCollection
                      ? () => {
                          setInputContent('请从这组图片中挑选符合当前用途的素材，并标明编号、来源和理由。');
                          textareaRef.current?.focus();
                        }
                      : undefined
                  }
                  referenceMedia={referenceMedia}
                  isSendingCurrent={isSendingCurrent && streamingAssistantMsgId === msg.id}
                  livePendingApprovals={streamingAssistantMsgId === msg.id ? livePendingApprovals : []}
                  onApprovalDecision={onApprovalDecision}
                  handleSendMessage={handleSendMessage}
                  sendingSessionId={sendingSessionId}
                  handleCopyText={handleCopyText}
                  copiedMsgId={copiedMsgId}
                  addAssistantAttachment={addAssistantAttachment}
                  setChatPreview={setChatPreview}
                  showToast={showToast}
                />
              );
            }
            return (
              <div
                key={msg.id}
                className={`agent-message flex items-start gap-3 ${isUser ? 'flex-row-reverse' : 'flex-row'} animate-fade-in group`}
              >
                <div className={`min-w-0 space-y-2 flex flex-col ${isUser ? 'agent-message-user max-w-[88%] items-end ml-auto' : 'w-full items-start'}`}>
                  {/* 智能体工具调用状态条 */}
                  {!isUser && (msg.task || msg.thinking || (msg.toolActivity && msg.toolActivity.length > 0) || (isSendingCurrent && streamingAssistantMsgId === msg.id)) && (
                    <TurnTimeline
                      task={msg.task}
                      startedAt={msg.timestamp}
                      streamingStatus={msg.streamingStatus}
                      hasReply={Boolean(msg.content)}
                      thinking={msg.thinking}
                      toolActivity={msg.toolActivity || []}
                      pendingApprovals={streamingAssistantMsgId === msg.id ? livePendingApprovals : []}
                      onApprovalDecision={(id, d) => onApprovalDecision?.(id, d)}
                      isSending={isSendingCurrent && streamingAssistantMsgId === msg.id}
                    />
                  )}

                  {/* 附件展示 (图片或视频 - 单行水平排列 + 智能角标) */}
                  {msg.attachments && msg.attachments.length > 0 && (
                    <div className={`flex items-center gap-2 my-1 overflow-x-auto max-w-full pb-0.5 scrollbar-none ${
                      isUser ? 'ml-auto justify-end' : 'mr-auto justify-start'
                    }`}>
                      {msg.attachments.map((att, attIdx) => (
                        <div 
                          key={attIdx} 
                          onClick={() => {
                            if (att.type === 'document') {
                              const preview = (att.extractedText || '').slice(0, 800);
                              showToast(preview ? `📄 ${att.name || t('assistant.document')}: ${preview}${(att.extractedText || '').length > 800 ? '…' : ''}` : `📄 ${att.name || t('assistant.document')}`);
                              return;
                            }
                            if (att.type === 'video' && att.url) {
                              setChatPreview({
                                url: att.url,
                                type: 'video',
                                poster: att.thumbnailUrl,
                              });
                              return;
                            }
                            const imgUrl = att.url || att.thumbnailUrl;
                            if (imgUrl) setChatPreview({ url: imgUrl, type: 'image' });
                          }}
                          className="relative w-20 h-20 sm:w-22 sm:h-22 rounded-xl overflow-hidden border border-slate-200/90 shadow-2xs aspect-square bg-slate-100 group/att cursor-pointer hover:border-red-500 transition-all hover:scale-102 flex-shrink-0 dark:bg-white/10 dark:border-white/10"
                          title={att.type === 'document' ? (att.name || t('assistant.document')) : att.type === 'video' ? t('assistant.previewVideo') : t('assistant.previewAttachment', { name: `@图片${msg.attachments!.slice(0, attIdx + 1).filter((item) => item.type !== 'document').length}` })}
                        >
                          {att.type === 'document' ? (
                            <div className="w-full h-full flex flex-col items-center justify-center gap-1 bg-slate-50 px-1 dark:bg-white/5">
                              <FileText className="w-6 h-6 text-indigo-600" />
                              <span className="text-[9px] text-slate-600 font-medium truncate max-w-full px-0.5 dark:text-slate-300">{att.name || t('assistant.document')}</span>
                            </div>
                          ) : att.type === 'video' ? (
                            <div className="relative w-full h-full bg-slate-900">
                              {att.thumbnailUrl && !isVideoMediaUrl(att.thumbnailUrl) ? (
                                <img
                                  src={resolveAssistantMediaSrc(att.thumbnailUrl, false)}
                                  alt={t('assets.video')}
                                  referrerPolicy="no-referrer"
                                  onError={(e) => {
                                    const target = e.currentTarget;
                                    if (!target.dataset.hasRetried && att.thumbnailUrl) {
                                      target.dataset.hasRetried = 'true';
                                      target.src = proxyMediaUrl(att.thumbnailUrl);
                                    }
                                  }}
                                  className="w-full h-full object-cover"
                                />
                              ) : (
                                <video
                                  src={resolveAssistantMediaSrc(att.url, true)}
                                  muted
                                  playsInline
                                  preload="metadata"
                                  className="w-full h-full object-cover pointer-events-none"
                                />
                              )}
                              <div className="absolute inset-0 bg-black/40 flex items-center justify-center">
                                <Play className="w-4 h-4 text-white fill-white" />
                              </div>
                            </div>
                          ) : (
                            <img 
                              src={att.url?.startsWith('data:') || att.url?.startsWith('blob:') ? att.url : (normalizeImageUrlToStandardJpg(att.url) || att.url)} 
                              alt={t('assistant.imageReference', { index: msg.attachments!.slice(0, attIdx + 1).filter((item) => item.type !== 'document').length })}
                              referrerPolicy="no-referrer"
                              onError={(e) => {
                                const target = e.currentTarget;
                                if (!target.dataset.hasRetried && att.url && !att.url.startsWith('data:') && !att.url.startsWith('blob:')) {
                                  target.dataset.hasRetried = 'true';
                                  target.src = proxyMediaUrl(att.url);
                                }
                              }}
                              className="w-full h-full object-cover" 
                            />
                          )}

                          <span className="absolute top-1 left-1 px-1.5 py-0.2 rounded-md bg-black/75 backdrop-blur-xs text-[10px] font-mono font-bold text-white z-10 shadow-xs">
                            {att.type === 'document' ? t('assistant.document') : att.mentionName ? `@${att.mentionName}` : att.type === 'video' ? t('assets.video') : `@图片${msg.attachments!.slice(0, attIdx + 1).filter((item) => item.type !== 'document').length}`}
                          </span>

                          {att.type !== 'document' && (
                            <div className="absolute inset-0 bg-black/40 opacity-0 group-hover/att:opacity-100 transition-opacity flex items-center justify-center text-white z-20">
                              <Eye className="w-4 h-4" />
                            </div>
                          )}
                        </div>
                      ))}
                    </div>
                  )}

                  {/* 文字内容气泡（普通 Markdown，代码块可一键复制） */}
                  {msg.content && (
                    <div className={`text-[13px] leading-7 select-text text-left ${
                      isUser
                        ? 'px-4 py-3 rounded-2xl bg-zinc-200/60 text-zinc-800 font-normal break-words dark:bg-[#303034] dark:text-zinc-100'
                        : 'py-1 text-zinc-800 font-normal w-full'
                    }`}>
                      {isUser ? (
                        <UserMessageRichContent msg={msg} resolveAssistantMediaSrc={resolveAssistantMediaSrc} />
                      ) : (
                        <div className="space-y-3">
                          <FormattedMarkdown content={msg.content} referenceMedia={referenceMedia} accentColor="slate" />
                          <AssistantImageBatch sessionId={sessionId} replyId={msg.id} disabled={isSendingCurrent && streamingAssistantMsgId === msg.id} />
                          {isSendingCurrent && streamingAssistantMsgId === msg.id && (
                            <span className="inline-block w-1.5 h-3.5 bg-zinc-500 animate-pulse ml-1 align-middle rounded-xs" />
                          )}
                        </div>
                      )}
                    </div>
                  )}

                  {msg.error && msg.interruptionReason && (msg.turnRecoveryPending
                    ? <p role="status" className="text-sm text-slate-500">{assistantFailureText(msg, t)}</p>
                    : <ErrorNotice size="generation" reason={assistantFailureText(msg, t)} className="min-h-24 w-full max-w-md" />)}
                  {msg.turnRecoveryPending && !msg.error && !isSendingCurrent && <p role="status" className="text-sm text-slate-500">{t('assistant.recovery')}</p>}
                  {msg.productWidget && !hiddenCollectionCards.has(msg.id) && (
                    <ProductCardWidget
                      product={msg.productWidget}
                      onSetAsReference={(imgUrl) => {
                        addAssistantAttachment({
                          type: 'image',
                          url: imgUrl,
                          name: `商品实物图_${Date.now()}.jpg`
                        });
                        showToast(t('assistant.attachedImage'));
                      }}
                      onAnalyzeImages={
                        canAnalyzeCollection
                          ? () => {
                              setInputContent('请从这组图片中挑选符合当前用途的素材，并标明编号、来源和理由。');
                              textareaRef.current?.focus();
                            }
                          : undefined
                      }
                      onGenerateShotsForProduct={(title) => {
                        handleSendMessage(getAssistantProductIdeaPrompt(title));
                      }}
                      onPreviewImage={(imgUrl) => {
                        setChatPreview({ url: imgUrl, type: 'image' });
                      }}
                    />
                  )}

                  {!isUser && !(isSendingCurrent && streamingAssistantMsgId === msg.id) && msg.deferredToolActions?.length
                    ? <DeferredAssistantTools sessionId={sessionId} message={msg} showToast={showToast} /> : null}
                  {/* 底部微小操作栏 (复制、重新执行、模型标签) */}
                  {!isUser && !(isSendingCurrent && streamingAssistantMsgId === msg.id) && (msg.content || msg.error) && (
                    <AssistantReplyFooter
                      canCopy={Boolean(msg.content?.trim())}
                      model={msg.modelUsed}
                      timestamp={msg.timestamp}
                      copied={copiedMsgId === msg.id}
                      onCopy={() => handleCopyText(msg.content, msg.id)}
                    >
                      {canRetryAssistantMessage(msg) && (
                        <button
                          type="button"
                          disabled={Boolean(sendingSessionId)}
                          onClick={() => handleSendMessage(undefined, { retryAssistantId: msg.id })}
                          className="inline-flex items-center gap-1 text-indigo-600 hover:text-indigo-700 disabled:opacity-50"
                        >
                          <RotateCcw className="h-3 w-3" />
                          {t('assistant.retry')}
                        </button>
                      )}
                    </AssistantReplyFooter>
                  )}
                </div>
              </div>
            );
          })}
            </>
        )}

        {/* 兜底：若发送中但消息列表中尚未包含助理消息（初始瞬间） */}
        {isSendingCurrent && !displayMessages.some((m) => m.role === 'assistant' && (m.id === streamingAssistantMsgId || !m.content)) && (
          <AssistantLiveStatus />
        )}

        <div ref={messagesEndRef} />
      </div>
      <AssistantApprovalNotice
        count={isSendingCurrent ? livePendingApprovals.length : 0}
        onView={() => {
          const card = scrollRef.current?.querySelector<HTMLElement>('[data-pending-approval]');
          card?.scrollIntoView({ block: 'center' });
          card?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus({ preventScroll: true });
        }}
      />
    </>
  );
}
