import { assistantMessageSchema, workspaceSnapshotSchema } from '@shared/contracts/assistant';
import { prepareAgentMediaRequest } from '@shared/domain/assistant/mediaAnalysis';
import type { AssistantRunMode, ReferenceScope } from '@shared/domain/assistant/taskPolicy';
import { persistAssistantMedia } from '@client/shared/api/persistAssistantMedia';
import { t } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import { canvasAssistantProjectId, getActiveCanvasProjectId, type getCanvasWorkspaceTurn } from '@client/shared/workspace/canvasWorkspace';
import { useAppStore, type AssistantMessage, type MediaAttachment } from '@client/store';

type DraftOptions = {
  sessionId: string;
  text: string;
  attachments: MediaAttachment[];
  retryUserMessage?: AssistantMessage;
  skill?: AssistantMessage['usedSkill'];
  getCanvasContext?: () => ReturnType<typeof getCanvasWorkspaceTurn> | undefined;
  showToast: (message: string) => void;
};

type AssistantDraft = {
  sessionId: string;
  text: string;
  messageId: string;
  history: AssistantMessage[];
  attachments: MediaAttachment[];
  submittedAttachments: Set<MediaAttachment>;
  retryUserMessage?: AssistantMessage;
  skillId?: string;
  canvasProjectId?: string;
  workspaceSnapshot?: AssistantMessage['workspaceSnapshot'];
};

function submissionIssue(content: string, attachments: MediaAttachment[], systemPrompt = ''): string | undefined {
  if (content.length > 100_000) return '单条消息最多 100000 字符，请缩短内容或作为文档上传；草稿已保留';
  if (attachments.length > 50) return '每条消息最多 50 个附件，请分批发送；草稿已保留';
  if (systemPrompt.length > 100_000) return '技能与品牌指令过长，请缩短配置后再发送；草稿已保留';
  const parsed = assistantMessageSchema.safeParse({ role: 'user', content, attachments });
  return parsed.success ? undefined : '附件名称、地址或正文超出支持范围，请调整后再发送；草稿已保留';
}

function analyzeDraft({ history, messageId, text, attachments, skillId, retryUserMessage }: AssistantDraft) {
  return prepareAgentMediaRequest([
    ...history.slice(-499),
    { id: messageId, role: 'user', content: text, timestamp: Date.now(), attachments },
  ], skillId, false, undefined, retryUserMessage?.agentInput);
}

export function readAssistantDraft({ sessionId, text, attachments, retryUserMessage, skill, getCanvasContext, showToast }: DraftOptions) {
  const canvasProjectId = canvasAssistantProjectId(sessionId);
  let workspaceSnapshot: AssistantMessage['workspaceSnapshot'];
  let workspaceAttachments: MediaAttachment[] = [];
  try {
    if (canvasProjectId && getActiveCanvasProjectId() !== canvasProjectId) {
      throw new Error('请返回原画布后继续对话');
    }
    if (retryUserMessage) workspaceSnapshot = retryUserMessage.workspaceSnapshot;
    else if (canvasProjectId) {
      const context = getCanvasContext?.();
      if (!context) throw new Error('画布引用尚未就绪，请稍后再发送');
      workspaceSnapshot = workspaceSnapshotSchema.parse(context.snapshot);
      workspaceAttachments = context.attachments;
    }
  } catch (error) {
    showToast(formatServiceError(error, t, 'assistant.messageUi.referencesUnavailable'));
    return;
  }
  const submittedAttachments = new Set(attachments);
  const attachmentsToSend = retryUserMessage
    ? [...(retryUserMessage.attachments || [])]
    : [...workspaceAttachments, ...attachments.filter(attachment => !workspaceAttachments.some(candidate =>
      candidate.url === attachment.url && !attachment.mentionName))];
  const issue = submissionIssue(text, attachmentsToSend, skill?.systemPrompt || '');
  if (issue) {
    showToast(issue);
    return;
  }
  const messageId = retryUserMessage?.id || `msg-${Date.now()}-user`;
  const messages = useAppStore.getState().assistantSessions.find(session => session.id === sessionId)?.messages || [];
  const retryIndex = retryUserMessage ? messages.findIndex(message => message.id === retryUserMessage.id) : -1;
  const draft: AssistantDraft = {
    sessionId, text, messageId, history: retryIndex >= 0 ? messages.slice(0, retryIndex) : messages,
    attachments: attachmentsToSend, submittedAttachments, retryUserMessage, skillId: skill?.skillId,
    canvasProjectId, workspaceSnapshot,
  };
  const media = analyzeDraft(draft);
  if (media.issue) {
    showToast(media.issue);
    return;
  }
  return { draft, uploadSlots: media.uploadSlots };
}

type UpdateMessage = (sessionId: string, messageId: string, patch: Partial<AssistantMessage>) => void;

export async function saveAssistantDraftMedia(
  { draft, uploadSlots }: NonNullable<ReturnType<typeof readAssistantDraft>>,
  signal: AbortSignal,
  checkSession: () => Promise<void>,
  onDeleted: () => void,
  updateMessage: UpdateMessage,
) {
  const { sessionId, attachments, retryUserMessage, submittedAttachments, canvasProjectId } = draft;
  await persistAssistantMedia(uploadSlots.map(slot => attachments[slot]), signal, (saved, index) => {
    const slot = uploadSlots[index];
    const previous = attachments[slot];
    if (saved === previous) return;
    attachments[slot] = saved;
    if (retryUserMessage) {
      updateMessage(sessionId, retryUserMessage.id, { attachments: [...attachments] });
    } else {
      submittedAttachments.add(saved);
      useAppStore.getState().replaceAssistantDraftAttachment(sessionId, previous, saved);
    }
  }, { id: sessionId, check: checkSession, onDeleted });
  await checkSession();
  signal.throwIfAborted();
  const state = useAppStore.getState();
  if (state.currentAssistantSessionId !== sessionId || !state.assistantSessions.some(session => session.id === sessionId)
    || (canvasProjectId && getActiveCanvasProjectId() !== canvasProjectId)) {
    throw new Error('会话已切换，原草稿已保留，请返回原会话发送');
  }
}

function buildAssistantRequestMessages(messages: AssistantMessage[]) {
  const requestMessages = messages.slice(-500).map(message => ({
    id: message.id, timestamp: message.timestamp, error: message.error,
    role: message.role, content: message.content || '',
    productWidget: message.role === 'assistant' ? message.productWidget : undefined,
    attachments: message.attachments?.length ? message.attachments.map(attachment => ({
      type: attachment.type, url: attachment.type === 'document' ? undefined : attachment.url,
      name: attachment.name, mentionName: attachment.mentionName, extractedText: attachment.extractedText,
    })) : undefined,
  }));
  for (const message of requestMessages) {
    if (!assistantMessageSchema.safeParse(message).success) throw new Error('历史消息超出支持范围，请新建会话或调整对应附件；本次草稿已保留');
  }
  if (new TextEncoder().encode(JSON.stringify(requestMessages)).byteLength > 31_000_000) {
    throw new Error('当前对话素材过多，请新建会话并引用所需文件；本次草稿已保留');
  }
  return requestMessages;
}

export function prepareAssistantSubmission(draft: AssistantDraft) {
  let { text, attachments } = draft;
  if (!text && attachments.some(item => item.type === 'document')) {
    text = '请阅读附件文档，总结核心要点，并提取可执行建议。';
  } else if (!text && attachments.length > 0) {
    text = '请分析附带的素材。';
  }
  const media = analyzeDraft({ ...draft, text });
  if (media.issue) throw new Error(media.issue);
  let agentInput: AssistantMessage['agentInput'];
  if (media.input?.mediaExclusionsResolved || media.input?.selectedDocumentSources?.length || media.input?.selectedVisualSources?.length) {
    agentInput = { ...media.input, attachments: media.input.attachments as MediaAttachment[] };
    attachments = media.uploadSlots.map(slot => attachments[slot]);
  }
  const messages = buildAssistantRequestMessages([
    ...draft.history,
    { id: draft.messageId, role: 'user', content: text, attachments, timestamp: Date.now() },
  ]);
  return { messages, text, attachments, agentInput };
}

type MessageOptions = {
  draft: AssistantDraft;
  submission: ReturnType<typeof prepareAssistantSubmission>;
  retryAssistantId?: string;
  usedSkill?: AssistantMessage['usedSkill'];
  runMode: AssistantRunMode;
  referenceScope: ReferenceScope;
  currentView: string;
  addMessage: (sessionId: string, message: AssistantMessage) => void;
  updateMessage: UpdateMessage;
  clearAttachments: () => void;
  onSubmitted?: () => void;
};

export function commitAssistantMessages(options: MessageOptions) {
  const { draft, submission, retryAssistantId, usedSkill, runMode, referenceScope, currentView, addMessage, updateMessage, clearAttachments, onSubmitted } = options;
  const { sessionId, retryUserMessage } = draft;
  const { text, attachments, agentInput } = submission;
  if (retryAssistantId && retryUserMessage) {
    updateMessage(sessionId, retryUserMessage.id, { attachments, agentInput });
    updateMessage(sessionId, retryAssistantId, {
      content: '',
      error: false,
      submissionNotDispatched: undefined,
      turnRecoveryPending: undefined,
      interruptionReason: undefined,
      items: undefined,
      task: undefined,
      thinking: undefined,
      streamingStatus: undefined,
      modelUsed: undefined,
      toolActivity: undefined,
      turnId: undefined,
      productWidget: undefined,
      productWidgetRecoveryPending: undefined,
      toolResultsRecoveryPending: undefined,
      deferredToolActions: undefined,
      appliedToolActions: undefined,
      timestamp: Date.now(),
    });
    return { assistantMsgId: retryAssistantId, runMode: retryUserMessage.runMode, referenceScope: retryUserMessage.referenceScope };
  }
  addMessage(sessionId, {
    id: draft.messageId, role: 'user', usedSkill, runMode, referenceScope, content: text,
    attachments: attachments.length > 0 ? attachments : undefined,
    agentInput, workspaceSnapshot: draft.workspaceSnapshot, timestamp: Date.now(),
  });
  const remaining = useAppStore.getState().assistantAttachments.filter(attachment => !draft.submittedAttachments.has(attachment));
  if (remaining.length) useAppStore.getState().setAssistantAttachments(remaining);
  else clearAttachments();
  onSubmitted?.();
  // Keep any skill selected while the attachments were uploading.
  if (usedSkill && useAppStore.getState().getActiveAssistantSkill()?.id === usedSkill.skillId) {
    useAppStore.getState().setActiveAssistantSkillId(null);
  }
  const assistantMsgId = `msg-${Date.now()}-asst`;
  addMessage(sessionId, {
    id: assistantMsgId, role: 'assistant', content: '',
    streamingStatus: currentView === 'canvas' ? '正在读取当前画布，准备回应…' : '正在准备回应…',
    timestamp: Date.now(),
  });
  return { assistantMsgId, runMode, referenceScope };
}
