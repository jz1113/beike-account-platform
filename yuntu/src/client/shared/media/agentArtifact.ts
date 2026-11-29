import { resolveRefMediaFile, resolveRefMediaKind } from './refMediaRegistry';
import { isVideoMediaUrl } from './mediaHelper';
import type { ChatSession, GenerationTask, MediaAttachment, ProductWidgetData } from '@client/shared/media/creationTypes';
import type { DeletedAgentTurn } from '@client/shared/agent/agentHistoryTypes';
import { readAgentAttachment, type AgentFileKind } from '@client/shared/prompt-bar/agentAttachments';

export interface ParsedAttachment {
  url: string;
  name: string;
  kind: 'image' | 'video' | 'audio' | 'ppt' | 'word' | 'pdf' | 'sheet' | 'text' | 'file';
  size?: number;
  textSnippet?: string;
}

export function visibleAgentPrompt(prompt: string): string {
  if (!prompt) return '';
  return prompt.split('\n\n【附件】')[0].trim();
}

type AgentAttachmentSource = Pick<GenerationTask, 'referenceImages' | 'agentDocuments'> & Partial<Pick<GenerationTask, 'prompt'>>;

export function parseAgentAttachments(task: AgentAttachmentSource): ParsedAttachment[] {
  const list: ParsedAttachment[] = [];
  const urls = task.referenceImages || [];

  for (const url of urls) {
    if (url.startsWith('agent-file:')) {
      const saved = task.agentDocuments?.find(item => item.id === url);
      const meta = readAgentAttachment(url) || (saved ? { name: saved.name || '上传文档', kind: 'file' as const, size: saved.size, text: saved.extractedText } : undefined);
      if (meta) {
        list.push({
          url,
          name: meta.name,
          kind: meta.kind,
          size: meta.size,
          textSnippet: meta.text,
        });
      } else {
        list.push({
          url,
          name: '上传附件',
          kind: 'file',
        });
      }
    } else {
      const file = resolveRefMediaFile(url);
      const video = resolveRefMediaKind(url) === 'video' || isVideoMediaUrl(url);
      list.push({
        url,
        name: file?.name || (video ? '参考视频' : '参考图片'),
        kind: video ? 'video' : 'image',
        size: file?.size,
      });
    }
  }

  // 从 prompt 中的【附件】后文提取元信息兜底
  if (list.length === 0 && task.prompt?.includes('【附件】')) {
    const rawLines = task.prompt.split('【附件】')[1]?.split('\n') || [];
    for (const line of rawLines) {
      const match = line.match(/^-\s*(.+?)（(.+?)，(\d+)\s*字节）/);
      if (match) {
        const [, name, kindStr, sizeStr] = match;
        const kind = (kindStr as AgentFileKind) || 'file';
        list.push({
          url: `ref-${name}`,
          name,
          kind,
          size: parseInt(sizeStr, 10) || undefined,
        });
      }
    }
  }

  return list;
}

export function agentMessageAttachments(task: AgentAttachmentSource): MediaAttachment[] {
  return parseAgentAttachments(task).map((item, index) => ({
    name: item.name,
    mentionName: `附件${index + 1}`,
    type: item.kind === 'image' || item.kind === 'video' ? item.kind : 'document',
    url: item.url.startsWith('agent-file:') ? '' : item.url,
    extractedText: item.textSnippet || undefined,
  }));
}

function readAgentHistoryTurn(item: GenerationTask) {
  const content = visibleAgentPrompt(item.prompt || '');
  const attachments = agentMessageAttachments(item).filter(attachment =>
    attachment.extractedText || /^\/storage\//.test(attachment.url) || /^https?:\/\//.test(attachment.url));
  const reply = item.status === 'SUCCESS' ? item.agentTurn?.reply?.trim() || item.agentTurn?.items
    ?.filter(entry => entry.kind === 'agentMessage').map(entry => entry.content).join('\n\n').trim() : undefined;
  return { content, attachments, reply };
}

export function agentHistoryWindowEntry(item: GenerationTask): NonNullable<DeletedAgentTurn['historyWindow']> {
  const { content, attachments, reply } = readAgentHistoryTurn(item);
  return {
    hasReply: Boolean(content && reply),
    attachments: attachments.map(({ type, name }) => ({ type, name: type === 'document' ? name?.match(/\.[^.]+$/)?.[0] : undefined })),
  };
}

export function priorAgentMessages(
  state: { sessions: ChatSession[]; generationTasks: GenerationTask[] },
  task: Pick<GenerationTask, 'id' | 'sessionId' | 'createdAt' | 'agentOrigin'>,
  acceptsAttachment: (item: Pick<MediaAttachment, 'type' | 'name'>) => boolean = () => true,
  deletedTurns: readonly Pick<DeletedAgentTurn, 'id' | 'originId' | 'createdAt' | 'historyWindow'>[] = [],
) {
  if (!task.sessionId) return [];
  const tasks = new Map([...state.sessions.flatMap(session => session.tasks), ...state.generationTasks].map(item => [item.id, item]));
  const cutoff = task.agentOrigin?.createdAt ?? task.createdAt ?? 0;
  const rootId = task.agentOrigin?.id || task.id;
  const attempts = [...tasks.values()].filter(item => (item.agentOrigin?.id || item.id) !== rootId
    && (item.status === 'SUCCESS' || item.status === 'FAILURE')
    && (item.mediaType === 'agent' || item.id.startsWith('agent-task-'))
    && item.sessionId === task.sessionId
    && (task.agentOrigin ? (item.createdAt || 0) < cutoff : (item.createdAt || 0) <= cutoff))
    .sort((a, b) => (a.createdAt || 0) - (b.createdAt || 0));
  const logicalTurns = new Map<string, GenerationTask>();
  for (const item of attempts) {
    const id = item.agentOrigin?.id || item.id;
    if (item.status === 'SUCCESS' || logicalTurns.get(id)?.status !== 'SUCCESS') logicalTurns.set(id, item);
  }
  const prior = [...logicalTurns].map(([id, item]) => ({ id, time: item.agentOrigin?.createdAt ?? item.createdAt ?? 0, item, historyWindow: undefined }));
  const missing = new Map(deletedTurns.filter(turn => turn.originId !== rootId && !logicalTurns.has(turn.originId))
    .map(turn => [turn.originId, { id: turn.originId, time: turn.createdAt, item: undefined, historyWindow: turn.historyWindow }]));
  const ordered = [...prior, ...missing.values()].sort((a, b) => a.time - b.time);
  const tiedDeletionTimes = new Set(ordered.filter((entry, index) => !entry.item
    && (ordered[index - 1]?.time === entry.time || ordered[index + 1]?.time === entry.time)).map(entry => entry.time));
  const turns: Array<Array<{ id?: string; attachmentSourceId?: string; role: 'user' | 'assistant'; content: string; attachments?: MediaAttachment[]; productWidget?: ProductWidgetData; sourceTurn?: number; sourceTurnCount?: number; deletedSource?: true; ambiguousSourceTurn?: true; historyWindow?: 'excluded' | 'unknown' }>> = [];
  for (const [index, { id, item, time, historyWindow }] of ordered.entries()) {
    const position = { sourceTurn: index + 1, sourceTurnCount: ordered.length,
      ...(tiedDeletionTimes.has(time) ? { ambiguousSourceTurn: true as const } : {}) };
    if (!item) {
      const window = !historyWindow ? 'unknown'
        : !historyWindow.hasReply && !historyWindow.attachments.some(acceptsAttachment) ? 'excluded' : undefined;
      turns.push([{ id, role: 'user', content: '', deletedSource: true, ...position, historyWindow: window }]);
      continue;
    }
    const { content, attachments: readable, reply } = readAgentHistoryTurn(item);
    const attachments = readable.filter(acceptsAttachment);
    if (!attachments.length && !(reply && content)) continue;
    const messages: typeof turns[number] = [{ id, attachmentSourceId: item.id,
      role: 'user', content, attachments, ...position }];
    if (reply) messages.push({ role: 'assistant', attachmentSourceId: item.id, content: reply, productWidget: item.agentTurn?.productWidget });
    turns.push(messages);
  }
  return turns.flat();
}
